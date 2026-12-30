package server

import (
	"context"
	"errors"
	"maps"
	"net/http"

	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/schedule"
)

// Backend is what the /api routes and the snapshot export work with. Every
// field is required.
type Backend struct {
	Store     model.Store
	Scheduler model.Scheduler
	Queue     model.EnrichQueue
	CLI       model.AgentCLI
	Events    model.EventBus
	Settings  model.SettingsStore
	Remover   DeviceRemover
}

// getRoute starts the pattern of a route that reads. It serves HEAD too.
const getRoute = http.MethodGet + " "

// apiRoutes is the router of everything under /api. Each group of routes
// registers itself here. Patterns name their method, so that a group can add
// routes with other methods to the same paths.
func (h *handler) apiRoutes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc(getRoute+healthPath, h.health)
	if h.backend != nil {
		h.deviceRoutes(mux)
		h.changeRoutes(mux)
		h.scanRoutes(mux)
		h.eventRoutes(mux)
		h.editRoutes(mux)
		h.settingsRoutes(mux)
		h.enrichRoutes(mux)
	}
	return mux
}

func (h *handler) serveAPI(w http.ResponseWriter, r *http.Request) {
	route, pattern := h.api.Handler(r)
	if pattern != "" {
		h.api.ServeHTTP(w, r)
		return
	}
	// The router answers 404 or 405 in plain text; keep its status and headers,
	// but answer in the shape of every other /api error.
	probe := &statusProbe{header: http.Header{}, status: http.StatusOK}
	route.ServeHTTP(probe, r)
	maps.Copy(w.Header(), probe.header)
	h.writeJSON(w, r, probe.status, model.ErrorResponse{Error: http.StatusText(probe.status)})
}

// statusProbe records the status and headers of a response and drops its body.
type statusProbe struct {
	header http.Header
	status int
}

func (p *statusProbe) Header() http.Header            { return p.header }
func (p *statusProbe) WriteHeader(status int)         { p.status = status }
func (p *statusProbe) Write(body []byte) (int, error) { return len(body), nil }

// errorStatuses are the statuses of the errors that callers can tell apart. Any other error is a
// fault of the server.
var errorStatuses = []struct {
	err    error
	status int
}{
	{model.ErrNotFound, http.StatusNotFound},
	{model.ErrInvalid, http.StatusBadRequest},
	{model.ErrBusy, http.StatusConflict},
	{model.ErrDisabled, http.StatusConflict},
	{model.ErrDailyLimit, http.StatusTooManyRequests},
	{model.ErrNotEligible, http.StatusUnprocessableEntity},
	{schedule.ErrNotRunning, http.StatusServiceUnavailable},
}

// fail answers with an ErrorResponse. A requestError and the errors listed in
// errorStatuses are sent as their own message without what wraps them, and the detail of a fault of the server is
// logged and not sent. A request that the client gave up on gets no answer.
func (h *handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(r.Context().Err(), context.Canceled) {
		return
	}
	if refused := (*requestError)(nil); errors.As(err, &refused) {
		h.writeJSON(w, r, refused.status, model.ErrorResponse{Error: refused.message})
		return
	}
	for _, known := range errorStatuses {
		if errors.Is(err, known.err) {
			h.writeJSON(w, r, known.status, model.ErrorResponse{Error: known.err.Error()})
			return
		}
	}
	h.log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
	status := http.StatusInternalServerError
	h.writeJSON(w, r, status, model.ErrorResponse{Error: http.StatusText(status)})
}

// respond makes a route of a function that builds the answer to a request.
func respond[T any](h *handler, answer func(*http.Request) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		value, err := answer(r)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		h.writeJSON(w, r, http.StatusOK, value)
	}
}
