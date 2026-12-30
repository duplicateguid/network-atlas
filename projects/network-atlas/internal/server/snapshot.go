package server

import (
	"errors"
	"net/http"

	"udit.ca/network-atlas/internal/export"
)

// serveSnapshot answers GET /network-data/latest.json from the store, or from
// the published file when there is no store.
func (h *handler) serveSnapshot(w http.ResponseWriter, r *http.Request) {
	if h.backend == nil {
		h.serveStoredSnapshot(w, r)
		return
	}
	snapshot, err := export.Snapshot(r.Context(), h.backend.Store, h.now())
	switch {
	case errors.Is(err, export.ErrEmpty):
		http.NotFound(w, r)
	case err != nil:
		h.fail(w, r, err)
	default:
		h.writeJSON(w, r, http.StatusOK, snapshot)
	}
}
