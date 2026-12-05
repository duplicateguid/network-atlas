package health

import (
	cryptotls "crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/config"
	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/hostsetup"
	localtls "github.com/duplicateguid/network-atlas/projects/network-atlas/internal/tls"
)

const Path = "/api/health"

var (
	hostCheckFn = hostsetup.Check
	probeURLFn  = ProbeURL
)

func Client(cfg *config.Config) *http.Client {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	for _, path := range []string{filepath.Join(config.TLSDir(), "ca.pem"), filepath.Join(config.TLSDir(), "rootCA.pem"), cfg.TLS.CertFile} {
		if path == "" {
			continue
		}
		if data, err := os.ReadFile(path); err == nil {
			pool.AppendCertsFromPEM(data)
		}
	}
	return &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{TLSClientConfig: &cryptotls.Config{
		RootCAs: pool, MinVersion: cryptotls.VersionTLS12,
	}}}
}

func OK(client *http.Client, url string) bool {
	response, err := client.Get(url)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return false
	}
	var body struct {
		Status  string `json:"status"`
		Service string `json:"service"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&body); err != nil {
		return false
	}
	return body.Status == "ok" && body.Service == "network-atlas"
}

func Probe(cfg *config.Config) bool { return ProbeURL(cfg, BaseURL(cfg)) }

func ProbeURL(cfg *config.Config, baseURL string) bool {
	client := Client(cfg)
	deadline := time.Now().Add(6 * time.Second)
	for {
		if OK(client, baseURL+Path) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func BaseURL(cfg *config.Config) string {
	scheme := "http"
	if cfg.TLS.ResolveEnabled(localtls.IsWSL()) {
		scheme = "https"
	}
	return scheme + "://" + net.JoinHostPort(Host(cfg), strconv.Itoa(cfg.ServerPort))
}

func Host(cfg *config.Config) string {
	switch cfg.ListenAddress {
	case "", "0.0.0.0", "::", "[::]":
		return "127.0.0.1"
	}
	return cfg.ListenAddress
}

func DisplayURL(cfg *config.Config) string {
	fallback := fmt.Sprintf("%s/network-map.html", BaseURL(cfg))
	enabled := cfg.TLS.ResolveEnabled(localtls.IsWSL())
	host := hostCheckFn()
	if !host.Ready() || cfg.BarePort == 0 || !ServesLoopback(cfg.ListenAddress) {
		return fallback
	}
	scheme := "http"
	if enabled {
		scheme = "https"
	}
	bare := scheme + "://" + net.JoinHostPort(hostsetup.Hostname, strconv.Itoa(cfg.BarePort))
	if probeURLFn(cfg, bare) {
		return bare + "/network-map.html"
	}
	return fallback
}

func ServesLoopback(address string) bool {
	switch strings.TrimSpace(address) {
	case "", "0.0.0.0", "::", "[::]", "127.0.0.1", "localhost":
		return true
	}
	return false
}
