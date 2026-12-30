package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/hostsetup"
	"udit.ca/network-atlas/internal/model"
)

const (
	pageHost   = "localhost:8000"
	pageOrigin = "http://" + pageHost
	foreign    = "atlas.attacker.example"
)

// pageRequest is a request from the page of the server on this machine. As in a
// browser, only one that is not a GET or HEAD has an Origin.
func pageRequest(method, target, body string) *http.Request {
	var content io.Reader
	if body != "" {
		content = strings.NewReader(body)
	}
	request := httptest.NewRequest(method, target, content)
	request.Host, request.RemoteAddr = pageHost, "127.0.0.1:50000"
	if method != http.MethodGet && method != http.MethodHead {
		request.Header.Set(originHeader, pageOrigin)
	}
	if body != "" {
		request.Header.Set(contentTypeHeader, jsonMediaType)
	}
	return request
}

// send answers a request and fails unless it gets the status.
func send(t *testing.T, h http.Handler, request *http.Request, status int) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	h.ServeHTTP(recorder, request)
	if recorder.Code != status {
		t.Fatalf("%s %s: status %d, want %d: %s", request.Method, request.URL, recorder.Code, status, recorder.Body)
	}
	return recorder
}

func expectError(t *testing.T, recorder *httptest.ResponseRecorder, want error) {
	t.Helper()
	var response model.ErrorResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil || response.Error != want.Error() {
		t.Fatalf("got %q, want %q", recorder.Body, want)
	}
}

// edits are one valid request for each route that writes.
var edits = []struct{ method, target, body string }{
	{http.MethodPatch, "/api/devices/d3", `{"name":"Desk"}`},
	{http.MethodDelete, "/api/devices/d3", ""},
	{http.MethodPost, "/api/devices/d3/suggestions/f1", `{"action":"accept"}`},
	{http.MethodDelete, "/api/suggestions", ""},
	{http.MethodPost, "/api/scans", `{"tier":"sweep"}`},
	{http.MethodPost, "/api/subnets", `{"cidr":"192.168.50.0/24"}`},
	{http.MethodPatch, "/api/settings", `{}`},
	{http.MethodPost, "/api/enrich", `{"action":"run"}`},
}

// expectUntouched fails if a refused edit reached a part of the backend.
func expectUntouched(t *testing.T, fake fakes, devices int) {
	t.Helper()
	if len(fake.store.devices) != devices || len(fake.store.edits) != 0 || len(fake.scheduler.scanned) != 0 ||
		len(fake.settings.approved) != 0 || len(fake.settings.patches) != 0 || fake.queue.runs != 0 {
		t.Fatal("a refused edit was carried out")
	}
}

func TestEditsAreRefused(t *testing.T) {
	data := loadFixture(t)
	for _, test := range []struct {
		name   string
		change func(*http.Request)
		want   *requestError
	}{
		{"foreign host", func(r *http.Request) {
			r.Host = foreign
			r.Header.Set(originHeader, "http://"+foreign)
		}, errHost},
		{"no host", func(r *http.Request) { r.Host = "" }, errHost},
		{"no origin", func(r *http.Request) { r.Header.Del(originHeader) }, errOrigin},
		{"foreign origin", func(r *http.Request) { r.Header.Set(originHeader, "https://"+foreign) }, errOrigin},
		{"opaque origin", func(r *http.Request) { r.Header.Set(originHeader, "null") }, errOrigin},
		{"another port", func(r *http.Request) { r.Header.Set(originHeader, "http://localhost:3000") }, errOrigin},
		{"another scheme", func(r *http.Request) { r.TLS = &tls.ConnectionState{} }, errOrigin},
		{"two origins", func(r *http.Request) { r.Header.Add(originHeader, pageOrigin) }, errOrigin},
		{"another machine", func(r *http.Request) { r.RemoteAddr = "192.168.50.9:50000" }, errRemote},
		{"no address", func(r *http.Request) { r.RemoteAddr = "" }, errRemote},
	} {
		for _, edit := range edits {
			t.Run(test.name+" "+edit.method+" "+edit.target, func(t *testing.T) {
				fake := newFakes(data)
				h, _ := newTestHandler(t, data, fake)
				request := pageRequest(edit.method, edit.target, edit.body)
				test.change(request)
				recorder := send(t, h, request, test.want.status)
				expectError(t, recorder, test.want)
				assertSecurityHeaders(t, recorder)
				expectUntouched(t, fake, len(data.Devices.Devices))
			})
		}
	}
}

func TestBodiesAreRefused(t *testing.T) {
	data := loadFixture(t)
	for _, test := range []struct {
		name, body, contentType string
		want                    *requestError
	}{
		{"form", "name=Desk", "application/x-www-form-urlencoded", errMediaType},
		{"plain text", `{}`, "text/plain", errMediaType},
		{"no type", `{}`, "", errMediaType},
		{"too large", `{}` + strings.Repeat(" ", maxBody), jsonMediaType, errTooLarge},
		{"no body", "", jsonMediaType, errBody},
		{"not JSON", "{", jsonMediaType, errBody},
		{"two values", "{}{}", jsonMediaType, errBody},
		{"null", "null", jsonMediaType, errBody},
		{"wrong shape", "[]", jsonMediaType, errBody},
		{"unknown field", `{"fullMac":true}`, jsonMediaType, errBody},
	} {
		for _, edit := range edits {
			if edit.body == "" {
				continue
			}
			t.Run(test.name+" "+edit.target, func(t *testing.T) {
				fake := newFakes(data)
				h, _ := newTestHandler(t, data, fake)
				request := pageRequest(edit.method, edit.target, test.body)
				request.Header.Set(contentTypeHeader, test.contentType)
				expectError(t, send(t, h, request, test.want.status), test.want)
				expectUntouched(t, fake, len(data.Devices.Devices))
			})
		}
	}
}

func TestAValueThatIsTooLarge(t *testing.T) {
	data := loadFixture(t)
	fake := newFakes(data)
	h, _ := newTestHandler(t, data, fake)
	request := pageRequest(http.MethodPatch, "/api/devices/d3", `{"name":"`+strings.Repeat("x", maxBody)+`"}`)
	expectError(t, send(t, h, request, http.StatusRequestEntityTooLarge), errTooLarge)
	expectUntouched(t, fake, len(data.Devices.Devices))
}

func TestAJSONTypeMayHaveParameters(t *testing.T) {
	data := loadFixture(t)
	h, _ := newTestHandler(t, data, newFakes(data))
	request := pageRequest(http.MethodPatch, "/api/devices/d3", `{}`)
	request.Header.Set(contentTypeHeader, jsonType)
	send(t, h, request, http.StatusOK)
}

var reads = []string{
	"/", "/ui/console.css", snapshotPath, healthPath, "/api/devices", "/api/devices/d3", "/api/changes",
	"/api/scans", "/api/collectors", "/api/settings", "/api/ai/models", eventsPath, "/api/nope",
}

func TestReadsNeedAServedHost(t *testing.T) {
	data := loadFixture(t)
	h, _ := newTestHandler(t, data, newFakes(data))
	for _, target := range reads {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			request := pageRequest(method, target, "")
			request.Host = foreign
			recorder := send(t, h, request, http.StatusForbidden)
			if method == http.MethodGet {
				expectError(t, recorder, errHost)
			}
		}
	}
}

func TestReadsNeedNoOrigin(t *testing.T) {
	data := loadFixture(t)
	h, _ := newTestHandler(t, data, newFakes(data))
	for _, target := range reads {
		if target == eventsPath || target == "/api/nope" {
			continue // the stream needs a connection; see TestEventsOverAConnection
		}
		request := pageRequest(http.MethodGet, target, "")
		// Another machine may read when the server listens on the network.
		request.RemoteAddr = "192.168.50.9:50000"
		send(t, h, request, http.StatusOK)
	}
}

// The guard leaves the connection within reach of the stream.
func TestEventsOverAConnection(t *testing.T) {
	data := loadFixture(t)
	h, _ := newTestHandler(t, data, newFakes(data))
	server := httptest.NewServer(h)
	t.Cleanup(func() {
		h.endStreams()
		server.Close()
	})
	for host, status := range map[string]int{"": http.StatusOK, foreign: http.StatusForbidden} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+eventsPath, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Host = host
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != status {
			t.Errorf("host %q: %s", host, response.Status)
		}
	}
}

func TestServedHosts(t *testing.T) {
	const everywhere = "0.0.0.0"
	machine, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		host    string
		options Options
		local   string
		served  bool
	}{
		{"localhost", Options{}, "", true},
		{"LOCALHOST:8000", Options{}, "", true},
		{"127.0.0.1:8000", Options{}, "", true},
		{"[::1]:8000", Options{}, "", true},
		{"[::1]", Options{}, "", true},
		{hostsetup.Hostname + ":45678", Options{}, "", true},
		{machine + ":8000", Options{}, "", true},
		{"atlas:1", Options{BareHostname: "atlas"}, "", true},
		{"nas.lan", Options{Hostnames: []string{"NAS.lan"}}, "", true},
		{"192.168.50.2:8000", Options{ListenAddress: "192.168.50.2"}, "", true},
		{"192.168.50.2:8000", Options{ListenAddress: everywhere}, "192.168.50.2:8000", true},
		{"192.168.50.2:8000", Options{ListenAddress: "::"}, "[::ffff:192.168.50.2]:8000", true},
		{"192.168.50.3:8000", Options{ListenAddress: everywhere}, "192.168.50.2:8000", false},
		{"192.168.50.2:8000", Options{}, "", false},
		{"nas.lan", Options{ListenAddress: everywhere}, "192.168.50.2:8000", false},
		{"localhost." + foreign, Options{}, "", false},
		{"", Options{}, "", false},
	} {
		request := pageRequest(http.MethodGet, "/", "")
		request.Host = test.host
		if test.local != "" {
			address, err := net.ResolveTCPAddr("tcp", test.local)
			if err != nil {
				t.Fatal(err)
			}
			request = request.WithContext(context.WithValue(t.Context(), http.LocalAddrContextKey, net.Addr(address)))
		}
		if got := newHandler(test.options).servesHost(request); got != test.served {
			t.Errorf("host %q with %+v on %q: served %t", test.host, test.options, test.local, got)
		}
	}
}

func TestEditsOverTLS(t *testing.T) {
	data := loadFixture(t)
	h, _ := newTestHandler(t, data, newFakes(data))
	server := httptest.NewTLSServer(h)
	defer server.Close()
	request, err := http.NewRequest(http.MethodPatch, server.URL+"/api/devices/d3", strings.NewReader(`{"known":true}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set(originHeader, server.URL)
	request.Header.Set(contentTypeHeader, jsonMediaType)
	client := server.Client()
	client.Timeout = 10 * time.Second
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status %s", response.Status)
	}
}

// A dual stack listener gives an IPv4 client an IPv4-mapped address.
func TestEditsFromMappedLoopback(t *testing.T) {
	e := newEditing(t)
	request := pageRequest(http.MethodPatch, editedPath, `{}`)
	request.RemoteAddr = "[::ffff:127.0.0.1]:50000"
	send(t, e.h, request, http.StatusOK)
}

// A chunked body has no length, and must be JSON too.
func TestAChunkedBodyMustBeJSON(t *testing.T) {
	data := loadFixture(t)
	fake := newFakes(data)
	h, _ := newTestHandler(t, data, fake)
	request := pageRequest(http.MethodPatch, editedPath, `{}`)
	request.ContentLength = -1
	request.Header.Set(contentTypeHeader, "text/plain")
	expectError(t, send(t, h, request, errMediaType.status), errMediaType)
	expectUntouched(t, fake, len(data.Devices.Devices))
}
