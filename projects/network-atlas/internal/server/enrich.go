package server

import (
	"context"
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

// models answers GET /api/ai/models?cli=&refresh=. A refresh runs the CLI, so
// another site may not ask for one.
func (h *handler) models(r *http.Request) (model.ModelList, error) {
	query := r.URL.Query()
	refresh := false
	if value := query.Get("refresh"); value != "" {
		var err error
		if refresh, err = strconv.ParseBool(value); err != nil {
			return model.ModelList{}, model.ErrInvalid
		}
	}
	if refresh && fromOtherSite(r) {
		return model.ModelList{}, errOrigin
	}
	list, err := h.backend.CLI.Models(r.Context(), query.Get("cli"), refresh)
	list.Models = orEmpty(list.Models)
	return list, err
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
		return h.enrichNow(r.Context())
	case model.EnrichTest:
		return h.backend.CLI.Check(r.Context())
	default:
		return nil, model.ErrInvalid
	}
}

func (h *handler) enrichNow(ctx context.Context) (model.AIStatus, error) {
	if err := h.backend.Queue.RunNow(ctx); err != nil {
		return model.AIStatus{}, err
	}
	status, err := h.aiStatus(ctx)
	// The preview of the next request is for the scans view.
	status.Preview = nil
	return status, err
}
