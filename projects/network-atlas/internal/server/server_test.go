package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/hostsetup"
	localtls "github.com/duplicateguid/network-atlas/projects/network-atlas/internal/tls"
)

func TestRoutes(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "latest.json"), []byte(`{"snapshotId":"test"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(Handler(root, "test"))
	defer server.Close()
	for _, route := range []string{"/", "/network-map.html?reload=1"} {
		response, err := http.Get(server.URL + route)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != 200 || !strings.Contains(string(body), "Network Atlas") || response.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected map response: %s %s", response.Status, body)
		}
	}
	response, err := http.Get(server.URL + "/network-data/latest.json")
	if err != nil {
		t.Fatal(err)
	}
	var snapshot map[string]string
	if err := json.NewDecoder(response.Body).Decode(&snapshot); err != nil || snapshot["snapshotId"] != "test" {
		t.Fatalf("unexpected snapshot: %#v %v", snapshot, err)
	}
	response.Body.Close()
	request, _ := http.NewRequest(http.MethodHead, server.URL+"/network-map.html", nil)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.ContentLength <= 0 || len(body) != 0 {
		t.Fatalf("unexpected HEAD response: %d %q", response.ContentLength, body)
	}
	for _, route := range []string{"/README.md", "/network-data/raw.txt", "/missing"} {
		response, err := http.Get(server.URL + route)
		if err != nil || response.StatusCode != http.StatusNotFound {
			t.Fatalf("route %s was not rejected: %v %v", route, response, err)
		}
		response.Body.Close()
	}
	response, err = http.Get(server.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	var health map[string]string
	_ = json.NewDecoder(response.Body).Decode(&health)
	response.Body.Close()
	if health["status"] != "ok" || health["service"] != "network-atlas" {
		t.Fatalf("unexpected health response: %#v", health)
	}
}

func TestHTTPSGracefulShutdown(t *testing.T) {
	certDir := filepath.Join(t.TempDir(), "tls")
	paths, err := localtls.EnsureCerts(certDir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	port := freePort(t)
	go func() {
		done <- Serve(ctx, Options{DataRoot: t.TempDir(), ListenAddress: "127.0.0.1", Port: port, Version: "test", TLSEnabled: true, TLSDir: certDir, CertFile: paths.ServerCert, KeyFile: paths.ServerKey})
	}()
	client, err := localtls.HTTPClient(certDir)
	if err != nil {
		t.Fatal(err)
	}
	url := "https://127.0.0.1:" + portString(port) + "/api/health"
	deadline := time.Now().Add(3 * time.Second)
	for {
		response, requestErr := client.Get(url)
		if requestErr == nil {
			response.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(requestErr)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not stop")
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	return port
}

func portString(port int) string { return strconv.Itoa(port) }

func TestRejectsMethodsAndServeErrors(t *testing.T) {
	server := httptest.NewServer(Handler(t.TempDir(), "test"))
	defer server.Close()
	request, _ := http.NewRequest(http.MethodPost, server.URL+"/api/health", nil)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusMethodNotAllowed || response.Header.Get("Allow") != "GET, HEAD" {
		t.Fatalf("unexpected method response: %s", response.Status)
	}
	response, err = http.Get(server.URL + "/network-data/latest.json")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("missing snapshot returned %s", response.Status)
	}
	if err := Serve(context.Background(), Options{ListenAddress: "not a valid address", Port: 8000}); err == nil {
		t.Fatal("expected listen error")
	}
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Serve(context.Background(), Options{ListenAddress: "127.0.0.1", Port: 0, TLSEnabled: true, TLSDir: filepath.Join(blocked, "tls")}); err == nil {
		t.Fatal("expected certificate error")
	}
}

func TestBareHostnameListener(t *testing.T) {
	originalListen, originalCheck := listenBareFn, hostCheckFn
	t.Cleanup(func() { listenBareFn, hostCheckFn = originalListen, originalCheck })
	hostCheckFn = func(bool) hostsetup.Result {
		return hostsetup.Result{HostsEntryPresent: true, CanBindPrivileged: true, PrivilegedPort: 443}
	}
	listenBareFn = func(string, string) (net.Listener, error) { return net.Listen("tcp", "127.0.0.1:0") }
	httpServer := &http.Server{Handler: Handler(t.TempDir(), "test")}
	var log bytes.Buffer
	options := Options{ListenAddress: "127.0.0.1", Port: 8000, BareHostname: hostsetup.Hostname, Log: &log}
	startBareListener(httpServer, options, "", "", "http", &log)
	if !strings.Contains(log.String(), "http://network-atlas/network-map.html") {
		t.Fatalf("bare URL not reported: %s", log.String())
	}
	if err := httpServer.Close(); err != nil {
		t.Fatal(err)
	}
	listenBareFn = func(string, string) (net.Listener, error) { return nil, errors.New("denied") }
	log.Reset()
	startBareListener(httpServer, options, "", "", "http", &log)
	if !strings.Contains(log.String(), "could not bind") {
		t.Fatalf("bind failure not reported: %s", log.String())
	}
	options.Port = 443
	log.Reset()
	startBareListener(httpServer, options, "", "", "http", &log)
	if !strings.Contains(log.String(), "also serving") {
		t.Fatal("existing port 443 listener was not reported")
	}
	options.ListenAddress = "192.168.1.2"
	log.Reset()
	startBareListener(httpServer, options, "", "", "http", &log)
	if log.Len() != 0 {
		t.Fatal("bare listener enabled for non-loopback address")
	}
}
