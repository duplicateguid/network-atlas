package server

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	apiPrefix    = "/api/"
	healthPath   = apiPrefix + "health"
	snapshotPath = "/network-data/latest.json"
	latestFile   = "latest.json"

	jsonType          = "application/json; charset=utf-8"
	contentTypeHeader = "Content-Type"
)

// The dashboard has no inline script or style, so neither is allowed.
const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'none'"

// securityHeaders are set on every response.
var securityHeaders = map[string]string{
	"Cache-Control":           "no-store",
	"X-Content-Type-Options":  "nosniff",
	"X-Frame-Options":         "DENY",
	"Referrer-Policy":         "no-referrer",
	"Content-Security-Policy": contentSecurityPolicy,
}

type handler struct {
	version  string
	dataRoot string
	backend  *Backend
	names    map[string]bool // see servedNames
	now      func() time.Time
	log      *log.Logger
	api      *http.ServeMux
	// streams ends when endStreams is called, and the open event streams with it.
	streams    context.Context
	endStreams context.CancelFunc
	// streamSlots holds one value for each open event stream.
	streamSlots chan struct{}
	// editing serialises the edit routes, each until its events are published, so
	// that of two edits the later one is published last. The merger publishes
	// without it, so the events of a scan may come between or after those of an
	// edit.
	editing sync.Mutex
	// testing is true while a test of the CLI runs.
	testing atomic.Bool
}

// Handler serves the dashboard, the health check and the snapshot file in
// dataRoot, without a store behind it.
func Handler(dataRoot, version string) http.Handler {
	return newHandler(Options{DataRoot: dataRoot, Version: version})
}

// NewHandler serves what options describe. Without a Backend the /api routes
// other than the health check are absent, and the snapshot is read from the
// data root.
func NewHandler(options Options) http.Handler { return newHandler(options) }

func newHandler(options Options) *handler {
	out := options.Log
	if out == nil {
		out = io.Discard
	}
	h := &handler{
		version: options.Version, dataRoot: options.DataRoot, backend: options.Backend,
		names: servedNames(options),
		now:   time.Now, log: log.New(out, "", log.LstdFlags),
		streamSlots: make(chan struct{}, maxEventStreams),
	}
	h.streams, h.endStreams = context.WithCancel(context.Background())
	h.api = h.apiRoutes()
	return h
}

// ServeHTTP checks every request, then hands /api to the router and everything else to the files. Routes
// get the server's own ResponseWriter, so one that streams can lift the write
// timeout with http.NewResponseController(w).SetWriteDeadline.
func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	for name, value := range securityHeaders {
		w.Header().Set(name, value)
	}
	if err := h.guard(w, r); err != nil {
		h.fail(w, r, err)
		return
	}
	if strings.HasPrefix(r.URL.Path, apiPrefix) {
		h.serveAPI(w, r)
		return
	}
	h.serveFile(w, r)
}

// serveFile answers for the snapshot and the dashboard, which are read only.
func (h *handler) serveFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Path == snapshotPath {
		h.serveSnapshot(w, r)
		return
	}
	content, contentType, found := dashboardFile(r.URL.Path)
	if !found {
		http.NotFound(w, r)
		return
	}
	write(w, r, http.StatusOK, contentType, content)
}

// serveStoredSnapshot serves the snapshot file that the collector published.
func (h *handler) serveStoredSnapshot(w http.ResponseWriter, r *http.Request) {
	content, err := os.ReadFile(filepath.Join(h.dataRoot, latestFile))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	write(w, r, http.StatusOK, jsonType, content)
}

func (h *handler) health(w http.ResponseWriter, r *http.Request) {
	h.writeJSON(w, r, http.StatusOK, map[string]string{"status": "ok", "service": "network-atlas", "version": h.version})
}

// write sends a whole response. A HEAD request gets the headers only.
func write(w http.ResponseWriter, r *http.Request, status int, contentType string, content []byte) {
	w.Header().Set(contentTypeHeader, contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(content)))
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(content)
	}
}

func (h *handler) writeJSON(w http.ResponseWriter, r *http.Request, status int, value any) {
	content, err := json.Marshal(value)
	if err != nil {
		h.log.Printf("%s %s: encoding the answer: %v", r.Method, r.URL.Path, err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	write(w, r, status, jsonType, append(content, '\n'))
}
