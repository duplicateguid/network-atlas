package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"udit.ca/network-atlas/internal/server"
	localtls "udit.ca/network-atlas/internal/tls"
)

func TestHostnames(t *testing.T) {
	// Without mkcert on PATH the certificate is made in this process.
	fakeTools(t, nil)
	certificates := t.TempDir()
	if _, err := localtls.EnsureCerts(certificates); err != nil {
		t.Fatal(err)
	}
	paths := localtls.Paths(certificates)
	host, err := os.Hostname()
	must(t, err)
	short, _, _ := strings.Cut(host, ".")
	tests := []struct {
		name    string
		options server.Options
		names   []string
	}{
		{"without TLS", server.Options{}, []string{short, short + localSuffix}},
		{"generated certificate", server.Options{TLSEnabled: true, TLSDir: certificates},
			[]string{short + localSuffix, "localhost", "network-atlas", "127.0.0.1", "::1"}},
		{"configured certificate", server.Options{TLSEnabled: true, CertFile: paths.ServerCert},
			[]string{short + localSuffix, "localhost"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := hostnames(test.options)
			for _, name := range test.names {
				if !slices.Contains(got, name) {
					t.Errorf("hostnames() = %v, without %s", got, name)
				}
			}
		})
	}
}

func TestCertificateNamesOfNoCertificate(t *testing.T) {
	file := func(content string) string {
		path := filepath.Join(t.TempDir(), "cert.pem")
		write(t, path, content)
		return path
	}
	for name, path := range map[string]string{
		"missing":     filepath.Join(t.TempDir(), "none"),
		"not PEM":     file("hello"),
		"another key": file("-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n"),
		"broken":      file("-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"),
	} {
		t.Run(name, func(t *testing.T) {
			if got := certificateNames(path); got != nil {
				t.Errorf("certificateNames() = %v", got)
			}
		})
	}
}

func TestOpenFails(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	write(t, file, "")
	if _, err := Open(t.Context(), Options{DataRoot: file}); err == nil {
		t.Error("opened a store below a file")
	}
}
