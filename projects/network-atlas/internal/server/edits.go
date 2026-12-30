package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	devicePath        = apiPrefix + "devices/{" + deviceIDParameter + "}"
	suggestionsPath   = apiPrefix + "suggestions"
	factIDParameter   = "factId"
	patchRoute        = http.MethodPatch + " "
	postRoute         = http.MethodPost + " "
	deleteRoute       = http.MethodDelete + " "
	suggestionPattern = devicePath + "/suggestions/{" + factIDParameter + "}"
)

// DeviceRemover forgets a device and publishes that it is gone.
// (*identity.Merger).DeleteDevice does so between two rounds of merging, which
// the Store's method does not.
type DeviceRemover interface {
	DeleteDevice(ctx context.Context, id string) error
}

func (h *handler) editRoutes(mux *http.ServeMux) {
	mux.HandleFunc(patchRoute+devicePath, respond(h, h.editDevice))
	mux.HandleFunc(deleteRoute+devicePath, h.forgetDevice)
	mux.HandleFunc(postRoute+suggestionPattern, respond(h, h.decideSuggestion))
	mux.HandleFunc(deleteRoute+suggestionsPath, respond(h, h.clearSuggestions))
}

// editDevice answers PATCH /api/devices/{id}. The Store keeps what the user
// says at LevelYours.
func (h *handler) editDevice(r *http.Request) (model.DeviceResponse, error) {
	edit, err := decode[model.DeviceEdit](r)
	if err != nil {
		return model.DeviceResponse{}, err
	}
	if edit, err = cleanEdit(edit); err != nil {
		return model.DeviceResponse{}, err
	}
	ctx, id := r.Context(), r.PathValue(deviceIDParameter)
	h.editing.Lock()
	defer h.editing.Unlock()
	at := h.now()
	if _, err := h.backend.Store.EditDevice(ctx, id, edit, at); err != nil {
		return model.DeviceResponse{}, err
	}
	h.publishDevice(ctx, id)
	h.publishEdits(ctx, id, at)
	return h.deviceResponse(ctx, id, h.now())
}

// forgetDevice answers DELETE /api/devices/{id}. The DeviceRemover publishes
// the event.
func (h *handler) forgetDevice(w http.ResponseWriter, r *http.Request) {
	h.editing.Lock()
	defer h.editing.Unlock()
	if err := h.backend.Remover.DeleteDevice(r.Context(), r.PathValue(deviceIDParameter)); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// decideSuggestion answers POST /api/devices/{id}/suggestions/{factId}.
func (h *handler) decideSuggestion(r *http.Request) (model.DeviceResponse, error) {
	decision, err := decode[model.SuggestionDecision](r)
	if err != nil {
		return model.DeviceResponse{}, err
	}
	switch decision.Action {
	case model.SuggestionAccept, model.SuggestionDismiss:
	default:
		return model.DeviceResponse{}, model.ErrInvalid
	}
	ctx, id := r.Context(), r.PathValue(deviceIDParameter)
	h.editing.Lock()
	defer h.editing.Unlock()
	at := h.now()
	_, err = h.backend.Store.ResolveSuggestion(ctx, id, r.PathValue(factIDParameter), decision.Action, at)
	if err != nil {
		return model.DeviceResponse{}, err
	}
	h.publishDevice(ctx, id)
	h.publishEdits(ctx, id, at)
	h.publishAIStatus(ctx)
	return h.deviceResponse(ctx, id, h.now())
}

// clearSuggestions answers DELETE /api/suggestions, and publishes the devices
// that had a suggestion.
func (h *handler) clearSuggestions(r *http.Request) (model.ClearedSuggestions, error) {
	ctx := r.Context()
	h.editing.Lock()
	defer h.editing.Unlock()
	devices, err := h.backend.Store.Devices(ctx)
	if err != nil {
		return model.ClearedSuggestions{}, err
	}
	cleared, err := h.backend.Store.ClearSuggestions(ctx)
	if err != nil {
		return model.ClearedSuggestions{}, err
	}
	for _, device := range devices {
		if slices.ContainsFunc(device.Facts, isSuggested) {
			h.publishDevice(ctx, device.ID)
		}
	}
	h.publishAIStatus(ctx)
	return model.ClearedSuggestions{Cleared: cleared}, nil
}

func isSuggested(fact model.Fact) bool { return fact.Level == model.LevelSuggested }

// publishDevice reports an edited device as the Store now holds it. The edit is
// stored even if the client has left or the device cannot be read again, so
// neither fails the request.
func (h *handler) publishDevice(ctx context.Context, id string) {
	device, err := h.backend.Store.Device(context.WithoutCancel(ctx), id)
	if err != nil {
		if !errors.Is(err, model.ErrNotFound) {
			h.log.Printf("reading device %s to publish it: %v", id, err)
		}
		return
	}
	h.backend.Events.Publish(model.Event{
		Type: model.EventDeviceChanged, At: h.now(), DeviceID: device.ID, Device: &device,
	})
}

// publishEdits reports the history that an edit made at a time recorded, oldest
// first. Like publishDevice, it does not fail the request.
func (h *handler) publishEdits(ctx context.Context, id string, at time.Time) {
	changes, err := h.backend.Store.Changes(context.WithoutCancel(ctx), model.ChangeFilter{
		DeviceID: id, Kinds: []model.ChangeKind{model.ChangeEdited}, Since: at, Until: at,
	})
	if err != nil {
		h.log.Printf("reading the changes of device %s to publish them: %v", id, err)
		return
	}
	for _, change := range slices.Backward(changes) {
		h.backend.Events.Publish(model.Event{
			Type: model.EventChangeRecorded, At: h.now(), DeviceID: id, Change: &change,
		})
	}
}

// publishAIStatus reports the standing of enrichment after an edit changed it.
// The event carries neither the CLI nor the preview.
func (h *handler) publishAIStatus(ctx context.Context) {
	status, err := h.backend.Queue.Status(context.WithoutCancel(ctx))
	if err != nil {
		h.log.Printf("reading the AI status to publish it: %v", err)
		return
	}
	status.CLI, status.Preview = nil, nil
	h.backend.Events.Publish(model.Event{Type: model.EventAIStatus, At: h.now(), AI: &status})
}
