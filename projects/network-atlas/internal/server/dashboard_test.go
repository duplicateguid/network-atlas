package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDashboardFiles(t *testing.T) {
	handler := Handler(t.TempDir(), "test")
	const html = "text/html; charset=utf-8"
	for _, test := range []struct {
		path        string
		status      int
		contentType string
	}{
		{"/", http.StatusOK, html},
		{"/network-map.html", http.StatusOK, html},
		{"/ui/index.html", http.StatusOK, html},
		{"/ui/console.css", http.StatusOK, "text/css; charset=utf-8"},
		{"/ui/views/devices.js", http.StatusOK, "text/javascript; charset=utf-8"},
		{"/ui/icon.svg", http.StatusOK, "image/svg+xml"},
		{"/ui/fonts/oxanium-latin.woff2", http.StatusOK, "font/woff2"},
		{"/ui/fonts/OFL-Oxanium.txt", http.StatusOK, "text/plain; charset=utf-8"},
		{"/ui/", http.StatusNotFound, ""},
		{"/ui/views", http.StatusNotFound, ""},
		{"/ui/missing.js", http.StatusNotFound, ""},
		{"/ui/../network-snapshot.schema.json", http.StatusNotFound, ""},
		{"/ui/../resources.js", http.StatusNotFound, ""},
		{"/console.css", http.StatusNotFound, ""},
	} {
		t.Run(test.path, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/", nil)
			request.URL.Path = test.path
			handler.ServeHTTP(recorder, request)
			if recorder.Code != test.status {
				t.Fatalf("status=%d, want %d", recorder.Code, test.status)
			}
			if test.status == http.StatusOK && (recorder.Header().Get("Content-Type") != test.contentType || recorder.Body.Len() == 0) {
				t.Fatalf("type=%q, %d bytes", recorder.Header().Get("Content-Type"), recorder.Body.Len())
			}
		})
	}
}

func TestDashboardSecurityHeaders(t *testing.T) {
	recorder := httptest.NewRecorder()
	Handler(t.TempDir(), "test").ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	header := recorder.Header()
	for name, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "no-referrer",
		"Cache-Control":          "no-store",
	} {
		if got := header.Get(name); got != want {
			t.Errorf("%s=%q, want %q", name, got, want)
		}
	}
	policy := header.Get("Content-Security-Policy")
	if !strings.Contains(policy, "default-src 'self'") || strings.Contains(policy, "unsafe") || strings.Contains(policy, "http") {
		t.Errorf("policy is too loose: %q", policy)
	}
}
