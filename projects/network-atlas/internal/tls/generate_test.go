package tls

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func forceGoCrypto(t *testing.T) {
	t.Helper()
	original := lookMkcertFn
	lookMkcertFn = func(string) (string, error) { return "", errors.New("not installed") }
	t.Cleanup(func() { lookMkcertFn = original })
}

func TestEnsureCertsAndVerifiedClient(t *testing.T) {
	forceGoCrypto(t)
	directory := filepath.Join(t.TempDir(), "tls")
	paths, err := EnsureCerts(directory)
	if err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(paths.ServerCert)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureCerts(directory); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(paths.ServerCert)
	if string(first) != string(second) {
		t.Fatal("valid certificates were regenerated")
	}
	for _, path := range []string{paths.CAKey, paths.ServerKey} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("private key permissions for %s: %v %v", path, info, err)
		}
	}
	data, _ := os.ReadFile(paths.ServerCert)
	block, _ := pem.Decode(data)
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"localhost", "network-atlas"} {
		if err := cert.VerifyHostname(name); err != nil {
			t.Errorf("certificate does not cover %s: %v", name, err)
		}
	}
	if err := cert.VerifyHostname("127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	client, err := HTTPClient(directory)
	if err != nil || client.Transport.(*http.Transport).TLSClientConfig.InsecureSkipVerify {
		t.Fatalf("client does not verify certificates: %#v %v", client, err)
	}
	if _, err := Regenerate(directory); err != nil {
		t.Fatal(err)
	}
	third, _ := os.ReadFile(paths.ServerCert)
	if string(second) == string(third) {
		t.Fatal("regenerate retained old certificate")
	}
}

func TestTrustUsesMkcertWithoutRealPrivileges(t *testing.T) {
	originalLook, originalRun := lookMkcertFn, runTrustCmd
	lookMkcertFn = func(string) (string, error) { return "/bin/mkcert", nil }
	var arguments []string
	runTrustCmd = func(_ []string, name string, args ...string) error {
		arguments = append([]string{name}, args...)
		return nil
	}
	t.Cleanup(func() { lookMkcertFn, runTrustCmd = originalLook, originalRun })
	result := InstallCATrust(t.TempDir())
	if !result.LinuxTrusted || len(result.Errors) != 0 || len(arguments) != 2 || arguments[1] != "-install" {
		t.Fatalf("unexpected trust result: %#v %v", result, arguments)
	}
}
