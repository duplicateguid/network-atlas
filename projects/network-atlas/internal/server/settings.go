package server

import (
	"context"
	"net/http"
	"net/netip"
	"slices"

	"udit.ca/network-atlas/internal/config"
	"udit.ca/network-atlas/internal/model"
)

const settingsPath = apiPrefix + "settings"

func (h *handler) settingsRoutes(mux *http.ServeMux) {
	mux.HandleFunc(getRoute+settingsPath, respond(h, h.settings))
	mux.HandleFunc(patchRoute+settingsPath, respond(h, h.updateSettings))
	mux.HandleFunc(postRoute+apiPrefix+"subnets", respond(h, h.approveSubnet))
	mux.HandleFunc(postRoute+scansPath, respond(h, h.scanNow))
}

// settings answers GET /api/settings.
func (h *handler) settings(r *http.Request) (model.Settings, error) {
	return h.backend.Settings.Settings(r.Context())
}

// updateSettings answers PATCH /api/settings.
func (h *handler) updateSettings(r *http.Request) (model.Settings, error) {
	patch, err := decode[model.SettingsPatch](r)
	if err != nil {
		return model.Settings{}, err
	}
	ctx := r.Context()
	settings, err := h.backend.Settings.UpdateSettings(ctx, patch)
	if err != nil {
		return model.Settings{}, err
	}
	if patch.AI != nil {
		h.publishAIStatus(ctx)
	}
	if err := h.reload(ctx); err != nil {
		h.log.Printf("applying the saved settings: %v", err)
		return model.Settings{}, errNotApplied
	}
	return settings, nil
}

// approveSubnet answers POST /api/subnets. It does not start a scan: the subnet
// is probed from the next run on, which POST /api/scans can start. Each run
// reads the stored approval, so a failed reload does not fail the request.
func (h *handler) approveSubnet(r *http.Request) (model.Settings, error) {
	approval, err := decode[model.SubnetApproval](r)
	if err != nil {
		return model.Settings{}, err
	}
	ctx := r.Context()
	cidr, err := h.eligibleSubnet(ctx, approval.CIDR)
	if err != nil {
		return model.Settings{}, err
	}
	settings, err := h.backend.Settings.ApproveSubnet(ctx, cidr)
	if err != nil {
		return model.Settings{}, err
	}
	if err := h.reload(ctx); err != nil {
		h.log.Printf("reloading after approving %s: %v", cidr, err)
	}
	return settings, nil
}

// eligibleSubnet returns the usual spelling of a subnet that may be approved.
func (h *handler) eligibleSubnet(ctx context.Context, cidr string) (string, error) {
	if _, err := netip.ParsePrefix(cidr); err != nil {
		return "", model.ErrInvalid
	}
	prefix, err := config.ParseSubnet(cidr)
	if err != nil {
		return "", model.ErrNotEligible // a subnet, but not a private one
	}
	connected, err := h.backend.Scheduler.Subnets(ctx)
	if err != nil {
		return "", err
	}
	cidr = prefix.String()
	if !slices.ContainsFunc(connected, func(subnet model.Subnet) bool { return subnet.CIDR == cidr }) {
		return "", model.ErrNotEligible
	}
	return cidr, nil
}

// reload applies stored settings to the schedule, even if the client has left.
func (h *handler) reload(ctx context.Context) error {
	return h.backend.Scheduler.Reload(context.WithoutCancel(ctx))
}

// scanNow answers POST /api/scans with the run that it started.
func (h *handler) scanNow(r *http.Request) (model.ScanRun, error) {
	request, err := decode[model.ScanNow](r)
	if err != nil {
		return model.ScanRun{}, err
	}
	return h.backend.Scheduler.ScanNow(r.Context(), request.Tier)
}
