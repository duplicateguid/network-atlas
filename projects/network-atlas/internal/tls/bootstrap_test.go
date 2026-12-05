package tls

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureMkcertAndBootstrapFallback(t *testing.T) {
	originalLook, originalApt := lookPathFn, runAptFn
	originalSudo, originalTrust := sudoWriteFile, runTrustCmd
	t.Cleanup(func() {
		lookPathFn, runAptFn = originalLook, originalApt
		sudoWriteFile, runTrustCmd = originalSudo, originalTrust
	})
	forceGoCrypto(t)
	sudoWriteFile = func(string, []byte) error { return nil }
	runTrustCmd = func([]string, string, ...string) error { return nil }
	lookPathFn = func(name string) (string, error) {
		if name == "mkcert" {
			return "/bin/mkcert", nil
		}
		return "", errors.New("missing")
	}
	aptCalled := false
	runAptFn = func(...string) error { aptCalled = true; return nil }
	if path, installed, err := EnsureMkcert(); err != nil || installed || path != "/bin/mkcert" || !aptCalled {
		t.Fatalf("EnsureMkcert=%q %t %v apt=%t", path, installed, err, aptCalled)
	}
	lookPathFn = func(string) (string, error) { return "", errors.New("missing") }
	runAptFn = func(...string) error { return errors.New("unavailable") }
	result, err := Bootstrap(filepath.Join(t.TempDir(), "tls"))
	if err != nil || result.UsedMkcert || result.Paths == nil || result.Trust == nil {
		t.Fatalf("unexpected bootstrap result: %#v %v", result, err)
	}
	if _, _, err := EnsureMkcert(); err == nil {
		t.Fatal("expected unavailable mkcert error")
	}
}

func TestGenerateWithMkcertAndExport(t *testing.T) {
	forceGoCrypto(t)
	source := filepath.Join(t.TempDir(), "source")
	sourcePaths, err := EnsureCerts(source)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "target")
	targetPaths := Paths(target)
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	originalRun := runMkcertFn
	runMkcertFn = func(_ []string, _ string, _ ...string) error {
		for _, item := range []struct{ from, to string }{
			{sourcePaths.CACert, filepath.Join(target, "rootCA.pem")},
			{sourcePaths.CAKey, filepath.Join(target, "rootCA-key.pem")},
			{sourcePaths.ServerCert, targetPaths.ServerCert},
			{sourcePaths.ServerKey, targetPaths.ServerKey},
		} {
			data, err := os.ReadFile(item.from)
			if err != nil {
				return err
			}
			if err := os.WriteFile(item.to, data, 0o600); err != nil {
				return err
			}
		}
		return nil
	}
	t.Cleanup(func() { runMkcertFn = originalRun })
	if err := generateWithMkcert("/bin/mkcert", targetPaths, target); err != nil {
		t.Fatal(err)
	}
	exported := filepath.Join(t.TempDir(), "exported.pem")
	if err := ExportCA(target, exported); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(exported); err != nil {
		t.Fatal(err)
	}
	if !needsRenewal(filepath.Join(t.TempDir(), "missing")) {
		t.Fatal("missing certificate should need renewal")
	}
}

func TestTrustAndCertificateErrors(t *testing.T) {
	originalLook, originalRun := lookMkcertFn, runTrustCmd
	t.Cleanup(func() { lookMkcertFn, runTrustCmd = originalLook, originalRun })
	lookMkcertFn = func(string) (string, error) { return "/bin/mkcert", nil }
	runTrustCmd = func([]string, string, ...string) error { return errors.New("denied") }
	result := InstallCATrust(t.TempDir())
	if result.LinuxTrusted || len(result.Errors) != 1 {
		t.Fatalf("unexpected trust failure: %#v", result)
	}
	lookMkcertFn = func(string) (string, error) { return "", errors.New("missing") }
	result = InstallCATrust(filepath.Join(t.TempDir(), "missing"))
	if len(result.Errors) == 0 {
		t.Fatal("missing CA should be reported")
	}
	if _, err := HTTPClient(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("expected missing CA error")
	}
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "ca.pem"), []byte("invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := HTTPClient(directory); err == nil {
		t.Fatal("expected malformed CA error")
	}
	if !needsRenewal(filepath.Join(directory, "ca.pem")) {
		t.Fatal("malformed certificate should need renewal")
	}
}

func TestEnsureMkcertInstallsWhenRequested(t *testing.T) {
	originalLook, originalApt := lookPathFn, runAptFn
	t.Cleanup(func() { lookPathFn, runAptFn = originalLook, originalApt })
	calls := 0
	lookPathFn = func(string) (string, error) {
		calls++
		if calls == 1 {
			return "", errors.New("missing")
		}
		return "/bin/mkcert", nil
	}
	runAptFn = func(...string) error { return nil }
	path, installed, err := EnsureMkcert()
	if err != nil || !installed || path != "/bin/mkcert" {
		t.Fatalf("path=%q installed=%t err=%v", path, installed, err)
	}
}

func TestRemainingTLSFallbacks(t *testing.T) {
	paths := Paths(t.TempDir())
	if err := copyCAFiles(paths.CACert, paths.CAKey, paths); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	if err := runAptImpl("mkcert"); err == nil {
		t.Fatal("expected missing package-manager error")
	}
	originalLook, originalApt := lookPathFn, runAptFn
	t.Cleanup(func() { lookPathFn, runAptFn = originalLook, originalApt })
	lookPathFn = func(string) (string, error) { return "", errors.New("missing") }
	runAptFn = func(...string) error { return nil }
	if _, _, err := EnsureMkcert(); err == nil {
		t.Fatal("expected mkcert to remain unavailable")
	}
}
