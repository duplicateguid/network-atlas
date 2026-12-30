package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// cliTimeout is how long a request may wait for the agent CLI, which takes
// longer to answer than the server's timeouts allow.
const cliTimeout = 2 * time.Minute

func (h *handler) enrichRoutes(mux *http.ServeMux) {
	mux.HandleFunc(getRoute+apiPrefix+"ai/models", awaitCLI(respond(h, h.models)))
	mux.HandleFunc(postRoute+apiPrefix+"enrich", awaitCLI(respond(h, h.enrich)))
}

// awaitCLI gives a route cliTimeout in place of the timeouts of the server.
func awaitCLI(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		control, deadline := http.NewResponseController(w), time.Now().Add(cliTimeout+writeTimeout)
		// These fail for a ResponseWriter without deadlines, which has no
		// timeout to replace.
		_ = control.SetReadDeadline(deadline)
		_ = control.SetWriteDeadline(deadline)
		ctx, cancel := context.WithTimeout(r.Context(), cliTimeout)
		defer cancel()
		next(w, r.WithContext(ctx))
	}
}

// models answers GET /api/ai/models?cli=&refresh=. Listing may run the CLI, so
// another site may not ask.
func (h *handler) models(r *http.Request) (model.ModelList, error) {
	if !fromThisSite(r) {
		return model.ModelList{}, errOrigin
	}
	query := r.URL.Query()
	refresh := false
	if value := query.Get("refresh"); value != "" {
		var err error
		if refresh, err = strconv.ParseBool(value); err != nil {
			return model.ModelList{}, model.ErrInvalid
		}
	}
	if refresh {
		if err := h.allowRefresh(r); err != nil {
			return model.ModelList{}, err
		}
	}
	list, err := h.backend.CLI.Models(r.Context(), query.Get("cli"), refresh)
	list.Models = orEmpty(list.Models)
	return list, cliError(err)
}

// allowRefresh refuses to read the models again unless a client on this machine
// asks and AI is on.
func (h *handler) allowRefresh(r *http.Request) error {
	if !fromLoopback(r) {
		return errRemote
	}
	if r.Header.Get(clientHeader) != clientHeaderValue {
		return errClient
	}
	return h.requireAI(r.Context())
}

// requireAI returns ErrDisabled while AI is off, when nothing may connect
// outward.
func (h *handler) requireAI(ctx context.Context) error {
	settings, err := h.backend.Settings.Settings(ctx)
	if err != nil {
		return err
	}
	if !settings.AI.Enabled {
		return model.ErrDisabled
	}
	return nil
}

// enrich answers POST /api/enrich with an AIStatus after starting a request, or
// with a CLICheck after a test of the CLI.
func (h *handler) enrich(r *http.Request) (any, error) {
	command, err := decode[model.EnrichCommand](r)
	if err != nil {
		return nil, err
	}
	switch command.Action {
	case model.EnrichRun:
		return h.enrichNow(r.Context(), command.DeviceID)
	case model.EnrichTest:
		return h.testCLI(r.Context())
	default:
		return nil, model.ErrInvalid
	}
}

// testCLI runs one test of the CLI at a time.
func (h *handler) testCLI(ctx context.Context) (model.CLICheck, error) {
	if err := h.requireAI(ctx); err != nil {
		return model.CLICheck{}, err
	}
	if !h.testing.CompareAndSwap(false, true) {
		return model.CLICheck{}, model.ErrBusy
	}
	defer h.testing.Store(false)
	check, err := h.backend.CLI.Check(ctx)
	return check, cliError(err)
}

// cliError says that the CLI took longer than a request may wait for it.
func cliError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return errCLITimeout
	}
	return err
}

// enrichNow asks about one device, or about those waiting when deviceID is empty.
func (h *handler) enrichNow(ctx context.Context, deviceID string) (model.AIStatus, error) {
	run := h.backend.Queue.RunNow
	if deviceID != "" {
		run = func(ctx context.Context) error { return h.backend.Queue.RunDevice(ctx, deviceID) }
	}
	if err := run(ctx); err != nil {
		return model.AIStatus{}, err
	}
	status, err := h.aiStatus(ctx)
	// The preview of the next request is for the scans view.
	status.Preview = nil
	return status, err
}
