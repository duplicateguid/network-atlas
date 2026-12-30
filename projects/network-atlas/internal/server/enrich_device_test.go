package server

import (
	"net/http"
	"slices"
	"testing"
)

func TestEnrichOneDeviceOrThoseWaiting(t *testing.T) {
	e := newEditing(t)
	send(t, e.h, pageRequest(http.MethodPost, enrichRoute, `{"action":"run","deviceId":"d1"}`), http.StatusOK)
	if !slices.Equal(e.queue.asked, []string{"d1"}) || e.queue.runs != 0 {
		t.Errorf("asked about %v, with %d runs for those waiting", e.queue.asked, e.queue.runs)
	}
	send(t, e.h, pageRequest(http.MethodPost, enrichRoute, `{"action":"run"}`), http.StatusOK)
	if len(e.queue.asked) != 1 || e.queue.runs != 1 {
		t.Errorf("asked about %v, with %d runs for those waiting", e.queue.asked, e.queue.runs)
	}
}
