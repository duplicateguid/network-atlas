package health

import (
	cryptotls "crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/config"
	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/hostsetup"
	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/server"
	localtls "github.com/duplicateguid/network-atlas/projects/network-atlas/internal/tls"
)

func TestClientProbeAndRoutes(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	paths, err := localtls.EnsureCerts(config.TLSDir())
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := cryptotls.LoadX509KeyPair(paths.ServerCert, paths.ServerKey)
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewUnstartedServer(server.Handler(t.TempDir(), "test"))
	httpServer.TLS = &cryptotls.Config{Certificates: []cryptotls.Certificate{certificate}, MinVersion: cryptotls.VersionTLS12}
	httpServer.StartTLS()
	defer httpServer.Close()
	cfg := config.Default()
	if !OK(Client(cfg), httpServer.URL+Path) {
		t.Fatal("verified local health endpoint was rejected")
	}
	parsed, _ := url.Parse(httpServer.URL)
	port, _ := strconv.Atoi(parsed.Port())
	cfg.ServerPort = port
	if !Probe(cfg) {
		t.Fatal("health probe did not succeed")
	}
	if OK(Client(cfg), httpServer.URL+"/") || OK(&http.Client{}, "://bad") {
		t.Fatal("invalid health response was accepted")
	}
}

func TestDisplayPrefersVerifiedBareHostname(t *testing.T) {
	originalCheck, originalProbe := hostCheckFn, probeURLFn
	t.Cleanup(func() { hostCheckFn, probeURLFn = originalCheck, originalProbe })
	hostCheckFn = func(bool) hostsetup.Result {
		return hostsetup.Result{HostsEntryPresent: true, CanBindPrivileged: true, PrivilegedPort: 443}
	}
	probeURLFn = func(_ *config.Config, base string) bool { return base == "https://network-atlas" }
	cfg := config.Default()
	enabled := true
	cfg.TLS.Enabled = &enabled
	if DisplayURL(cfg) != "https://network-atlas/network-map.html" {
		t.Fatalf("unexpected display URL: %s", DisplayURL(cfg))
	}
	cfg.ListenAddress = "192.168.1.2"
	if DisplayURL(cfg) != "https://192.168.1.2:8000/network-map.html" {
		t.Fatal("non-loopback listener advertised the bare hostname")
	}
	probeURLFn = func(*config.Config, string) bool { return false }
	cfg.ListenAddress = "127.0.0.1"
	if DisplayURL(cfg) != "https://127.0.0.1:8000/network-map.html" {
		t.Fatal("unverified bare hostname was advertised")
	}
}

func TestProbeHTTPAndURLs(t *testing.T) {
	httpServer := httptest.NewServer(server.Handler(t.TempDir(), "test"))
	defer httpServer.Close()
	if !OK(httpServer.Client(), httpServer.URL+Path) {
		t.Fatal("HTTP health endpoint failed")
	}
	cfg := config.Default()
	enabled := false
	cfg.TLS.Enabled = &enabled
	for _, test := range []struct{ address, host string }{
		{"", "127.0.0.1"}, {"0.0.0.0", "127.0.0.1"}, {"::", "127.0.0.1"}, {"::1", "::1"}, {"192.168.1.2", "192.168.1.2"},
	} {
		cfg.ListenAddress = test.address
		if Host(cfg) != test.host {
			t.Errorf("Host(%q)=%q, want %q", test.address, Host(cfg), test.host)
		}
	}
	cfg.ListenAddress = "127.0.0.1"
	if BaseURL(cfg) != "http://127.0.0.1:8000" || DisplayURL(cfg) != "http://127.0.0.1:8000/network-map.html" {
		t.Fatalf("unexpected URL: %s", DisplayURL(cfg))
	}
	enabled = true
	cfg.TLS.Enabled = &enabled
	if BaseURL(cfg) != "https://127.0.0.1:8000" {
		t.Fatalf("unexpected HTTPS URL: %s", BaseURL(cfg))
	}
}
