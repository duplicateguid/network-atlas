package server

import (
	"context"
	"net/http"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	deviceIDParameter = "id"
	// historyLimit is how many of a device's newest changes are served.
	historyLimit = 200
)

func (h *handler) deviceRoutes(mux *http.ServeMux) {
	mux.HandleFunc(getRoute+apiPrefix+"devices", read(h, h.devices))
	mux.HandleFunc(getRoute+apiPrefix+"devices/{"+deviceIDParameter+"}", read(h, h.device))
}

// devices answers GET /api/devices.
func (h *handler) devices(r *http.Request) (model.DevicesResponse, error) {
	ctx, now := r.Context(), h.now()
	var response model.DevicesResponse
	devices, err := h.backend.Store.Devices(ctx)
	if err != nil {
		return response, err
	}
	period := periodEnding(now, presenceBlockHours, listPresenceDays)
	sightings, err := h.backend.Store.Sightings(ctx, model.SightingFilter{Since: period.start})
	if err != nil {
		return response, err
	}
	byDevice := map[string][]model.Sighting{}
	for _, sighting := range sightings {
		byDevice[sighting.DeviceID] = append(byDevice[sighting.DeviceID], sighting)
	}
	response.Devices = make([]model.DeviceView, 0, len(devices))
	for _, device := range devices {
		response.Devices = append(response.Devices, deviceView(device, now, period, byDevice[device.ID]))
	}
	response.Counts = countDevices(response.Devices, now)
	if response.Network, err = h.networkStatus(ctx, now); err != nil {
		return response, err
	}
	response.AI, err = h.aiStatus(ctx)
	// The preview of the next request is for the scans view.
	response.AI.Preview = nil
	return response, err
}

// device answers GET /api/devices/{id}.
func (h *handler) device(r *http.Request) (model.DeviceResponse, error) {
	return h.deviceResponse(r.Context(), r.PathValue(deviceIDParameter), h.now())
}

// deviceResponse is one device with its evidence and history. The routes that
// edit a device answer with it too.
func (h *handler) deviceResponse(ctx context.Context, id string, now time.Time) (model.DeviceResponse, error) {
	var response model.DeviceResponse
	device, err := h.backend.Store.Device(ctx, id)
	if err != nil {
		return response, err
	}
	period := periodEnding(now, presenceBlockHours, devicePresenceDays)
	sightings, err := h.backend.Store.Sightings(ctx, model.SightingFilter{DeviceID: id, Since: period.start})
	if err != nil {
		return response, err
	}
	response.Device = deviceView(device, now, period, sightings)
	evidence, err := h.backend.Store.Evidence(ctx, id)
	if err != nil {
		return response, err
	}
	response.Evidence = orEmpty(evidence)
	history, err := h.backend.Store.Changes(ctx, model.ChangeFilter{DeviceID: id, Limit: historyLimit})
	if err != nil {
		return response, err
	}
	response.History = orEmpty(history)
	response.Network, err = h.networkStatus(ctx, now)
	return response, err
}

// deviceView adds what is worked out when a device is served.
func deviceView(device model.Device, now time.Time, p period, sightings []model.Sighting) model.DeviceView {
	return model.DeviceView{
		Device: device, New: isNew(device, now),
		Presence: presenceOf(p, device.FirstSeen, sightings),
	}
}

func isNew(device model.Device, now time.Time) bool {
	return !device.Known && now.Sub(device.FirstSeen) < model.NewWindow
}

func isUnidentified(device model.Device) bool {
	return device.Type == "" || device.Type == model.TypeUnknown
}

// awayWindow is how recently an away device must have been seen to be counted
// or to need a look.
const awayWindow = 7 * 24 * time.Hour

func awayRecently(device model.Device, now time.Time) bool {
	return device.State == model.StateAway && now.Sub(device.LastSeen) <= awayWindow
}

func countDevices(devices []model.DeviceView, now time.Time) model.Counts {
	counts := model.Counts{Total: len(devices)}
	for _, device := range devices {
		if device.State == model.StateOnline {
			counts.Online++
		}
		if device.New {
			counts.New++
		}
		if isUnidentified(device.Device) {
			counts.Unidentified++
		}
		if awayRecently(device.Device, now) {
			counts.Away++
		}
	}
	return counts
}
