package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"udit.ca/network-atlas/internal/model"
)

const (
	devicePath        = apiPrefix + "devices/{" + deviceIDParameter + "}"
	suggestionsPath   = apiPrefix + "suggestions"
	factIDParameter   = "factId"
	tagSeparator      = ","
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
	if _, err := h.backend.Store.EditDevice(ctx, id, edit, h.now()); err != nil {
		return model.DeviceResponse{}, err
	}
	h.publishDevice(ctx, id)
	return h.deviceResponse(ctx, id, h.now())
}

// cleanEdit trims what the user typed, so that a blank value removes an edit as
// an empty one does. The tags are stored as one comma separated list, which a
// tag that is blank or holds a comma would not survive.
func cleanEdit(edit model.DeviceEdit) (model.DeviceEdit, error) {
	edit.Name, edit.Type, edit.Note = trimmed(edit.Name), trimmed(edit.Type), trimmed(edit.Note)
	if edit.Tags == nil {
		return edit, nil
	}
	tags := make([]string, 0, len(*edit.Tags))
	for _, tag := range *edit.Tags {
		tag = strings.TrimSpace(tag)
		if tag == "" || strings.Contains(tag, tagSeparator) {
			return edit, model.ErrInvalid
		}
		if !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}
	edit.Tags = &tags
	return edit, nil
}

func trimmed[T ~string](value *T) *T {
	if value == nil {
		return nil
	}
	result := T(strings.TrimSpace(string(*value)))
	return &result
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
	_, err = h.backend.Store.ResolveSuggestion(ctx, id, r.PathValue(factIDParameter), decision.Action, h.now())
	if err != nil {
		return model.DeviceResponse{}, err
	}
	h.publishDevice(ctx, id)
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
