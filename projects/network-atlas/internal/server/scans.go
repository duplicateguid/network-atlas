package server

import (
	"context"
	"net/http"
	"slices"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	scansPath      = apiPrefix + "scans"
	recentRunLimit = 20
	// listenLookback is how far back the listen tier looks for its last event.
	listenLookback = 7 * 24 * time.Hour
)

func (h *handler) scanRoutes(mux *http.ServeMux) {
	mux.HandleFunc(getRoute+scansPath, respond(h, h.scans))
	mux.HandleFunc(getRoute+apiPrefix+"collectors", respond(h, h.collectors))
}

// collectors answers GET /api/collectors.
func (h *handler) collectors(r *http.Request) (model.CollectorsResponse, error) {
	states, err := h.backend.Store.CollectorStates(r.Context())
	return model.CollectorsResponse{Collectors: orEmpty(states)}, err
}

// scans answers GET /api/scans.
func (h *handler) scans(r *http.Request) (model.ScansResponse, error) {
	ctx, now := r.Context(), h.now()
	var response model.ScansResponse
	var err error
	if response.Tiers, err = h.tiers(ctx, now); err != nil {
		return response, err
	}
	if response.Runs, err = h.recentRuns(ctx); err != nil {
		return response, err
	}
	subnets, err := h.backend.Scheduler.Subnets(ctx)
	if err != nil {
		return response, err
	}
	response.Subnets = orEmpty(subnets)
	if response.Storage, err = h.backend.Store.Stats(ctx); err != nil {
		return response, err
	}
	response.Storage.RawCaptureBytes = rawCaptureBytes(h.dataRoot)
	if response.AI, err = h.aiStatus(ctx); err != nil {
		return response, err
	}
	response.Network, err = h.networkStatus(ctx, now)
	return response, err
}

// recentRuns lists the newest runs, with the progress of the running one as it
// stands now.
func (h *handler) recentRuns(ctx context.Context) ([]model.ScanRun, error) {
	stored, err := h.backend.Store.ScanRuns(ctx, model.ScanFilter{Limit: recentRunLimit})
	if err != nil {
		return nil, err
	}
	runs := orEmpty(slices.Clone(stored))
	current, running := h.backend.Scheduler.Current()
	if !running {
		return runs, nil
	}
	if index := slices.IndexFunc(runs, func(run model.ScanRun) bool { return run.ID == current.ID }); index >= 0 {
		runs[index] = current
		return runs, nil
	}
	return slices.Insert(runs, 0, current), nil
}

// tiers lists the listen, sweep and inventory tiers in that order.
func (h *handler) tiers(ctx context.Context, now time.Time) ([]model.TierStatus, error) {
	listen, err := h.listenTier(ctx, now)
	if err != nil {
		return nil, err
	}
	scheduled, err := h.backend.Scheduler.Tiers(ctx)
	if err != nil {
		return nil, err
	}
	tiers := []model.TierStatus{listen}
	for _, tier := range []model.Tier{model.TierSweep, model.TierInventory} {
		if status, found := tierOf(scheduled, tier); found {
			tiers = append(tiers, status)
		}
	}
	return tiers, nil
}

// listenTier is worked out here: the sightings say what was heard today and
// when, and the collector states whether a listener is up.
func (h *handler) listenTier(ctx context.Context, now time.Time) (model.TierStatus, error) {
	status := model.TierStatus{Tier: model.TierListen}
	year, month, day := now.Date()
	sightings, err := h.heard(ctx, time.Date(year, month, day, 0, 0, 0, 0, now.Location()))
	if err != nil {
		return status, err
	}
	status.EventsToday = len(sightings)
	if len(sightings) == 0 {
		if sightings, err = h.heard(ctx, now.Add(-listenLookback)); err != nil {
			return status, err
		}
	}
	for _, sighting := range sightings {
		if sighting.At.After(status.LastAt) {
			status.LastAt = sighting.At
		}
	}
	states, err := h.backend.Store.CollectorStates(ctx)
	status.Running = slices.ContainsFunc(states, listening)
	return status, err
}

// heard lists what the listeners noticed since a time.
func (h *handler) heard(ctx context.Context, since time.Time) ([]model.Sighting, error) {
	return h.backend.Store.Sightings(ctx, model.SightingFilter{Tier: model.TierListen, Since: since})
}

func listening(state model.CollectorState) bool {
	return state.Tier == model.TierListen &&
		(state.Status == model.CollectorOK || state.Status == model.CollectorRunning)
}
