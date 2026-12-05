package cmd

import (
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/config"
	localtls "github.com/duplicateguid/network-atlas/projects/network-atlas/internal/tls"
	"github.com/spf13/cobra"
)

func execute(t *testing.T, cmd *cobra.Command, args ...string) string {
	t.Helper()
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetErr(&output)
	cmd.SetArgs(args)
	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	return output.String()
}

func isolateConfig(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	return root
}

func TestSnapshotCommands(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PATH", t.TempDir())
	output := execute(t, newCollectCmd(), "--output-root", root)
	if !strings.Contains(output, "Structured snapshot:") {
		t.Fatalf("unexpected collect output: %s", output)
	}
	output = execute(t, newGenerateCmd(), "--output-root", root, "--publish")
	if !strings.Contains(output, "snapshot.json") {
		t.Fatalf("unexpected generate output: %s", output)
	}
	output = execute(t, newValidateCmd(), filepath.Join(root, "latest.json"))
	if !strings.Contains(output, "Valid 1.0.0 snapshot") {
		t.Fatalf("unexpected validation output: %s", output)
	}
	if output := execute(t, newSchemaCmd()); !strings.Contains(output, "Network Atlas snapshot") {
		t.Fatalf("unexpected schema output: %s", output)
	}
}

func TestRootAndCommandConstruction(t *testing.T) {
	isolateConfig(t)
	root := newRootCmd()
	for _, name := range []string{"collect", "generate", "validate", "schema", "daemon", "tls", "serve", "restart", "stop", "status", "update"} {
		if command, _, err := root.Find([]string{name}); err != nil || command.Name() != name {
			t.Errorf("missing command %s: %v", name, err)
		}
	}
	cfg := config.Default()
	disabled := false
	cfg.AutoUpdate = &disabled
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	root = newRootCmd()
	if command, _, _ := root.Find([]string{"update"}); command.Name() == "update" {
		t.Fatal("update command should be omitted when auto updates are disabled")
	}
	_ = newDaemonCmd()
	_ = newServeCmd()
	_ = newTLSCmd()
	_ = newLifecycleCmd("status")
}

func TestDaemonCommandsWithServiceBoundariesStubbed(t *testing.T) {
	isolateConfig(t)
	originalStart, originalStop, originalRestart := daemonStart, daemonStop, daemonRestart
	originalStatus, originalRemove, originalLogs := daemonStatus, daemonRemove, daemonLogs
	originalInstall, originalLinger, originalBootstrap := daemonInstall, daemonLinger, tlsBootstrap
	originalHostEnsure, originalBarePort := hostEnsure, barePortFn
	t.Cleanup(func() {
		daemonStart, daemonStop, daemonRestart = originalStart, originalStop, originalRestart
		daemonStatus, daemonRemove, daemonLogs = originalStatus, originalRemove, originalLogs
		daemonInstall, daemonLinger, tlsBootstrap = originalInstall, originalLinger, originalBootstrap
		hostEnsure, barePortFn = originalHostEnsure, originalBarePort
	})
	daemonStart = func() error { return nil }
	daemonStop = func() error { return nil }
	daemonRestart = func() error { return nil }
	daemonStatus = func(out io.Writer) error { _, err := io.WriteString(out, "active"); return err }
	daemonRemove = func() error { return nil }
	daemonLogs = func(out io.Writer, lines int, follow bool) error {
		_, err := io.WriteString(out, "log line")
		return err
	}
	installedRoot := ""
	daemonInstall = func(root string) error { installedRoot = root; return nil }
	daemonLinger = func() bool { return true }
	hostEnsure = func() error { return nil }
	barePortCalls := 0
	barePortFn = func(int) (int, error) {
		barePortCalls++
		return 45678, nil
	}
	tlsBootstrap = func(string) (*localtls.BootstrapResult, error) {
		return &localtls.BootstrapResult{Trust: &localtls.TrustResult{LinuxTrusted: true}}, nil
	}
	for _, action := range []string{"start", "stop", "restart", "status"} {
		if output := execute(t, newDaemonActionCmd(action)); !strings.Contains(output, map[string]string{"start": "complete", "stop": "complete", "restart": "complete", "status": "active"}[action]) {
			t.Fatalf("unexpected %s output: %s", action, output)
		}
	}
	parent := newDaemonCmd()
	if output := execute(t, parent, "logs", "--lines", "2"); !strings.Contains(output, "log line") {
		t.Fatalf("unexpected logs output: %s", output)
	}
	parent = newDaemonCmd()
	if output := execute(t, parent, "remove"); !strings.Contains(output, "removed") {
		t.Fatalf("unexpected remove output: %s", output)
	}
	if output := execute(t, newDaemonInstallCmd(), "--root", "."); !strings.Contains(output, "Network Atlas is active") || installedRoot != "." {
		t.Fatalf("unexpected install output %q root %q", output, installedRoot)
	}
	cfg, err := config.Load()
	if err != nil || cfg.BarePort != 45678 || barePortCalls != 1 {
		t.Fatalf("random bare port not saved: cfg=%#v calls=%d err=%v", cfg, barePortCalls, err)
	}
	cfg.BarePort = 49001
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	_ = execute(t, newDaemonInstallCmd(), "--root", ".")
	cfg, err = config.Load()
	if err != nil || cfg.BarePort != 49001 || barePortCalls != 1 {
		t.Fatalf("configured bare port was replaced: cfg=%#v calls=%d err=%v", cfg, barePortCalls, err)
	}
	printTrustResult(io.Discard, &localtls.BootstrapResult{Trust: &localtls.TrustResult{WindowsTrusted: true, Errors: []string{"warning"}}})
}

func TestRandomBarePort(t *testing.T) {
	port, err := randomBarePort(8000)
	if err != nil || port <= 0 || port == 8000 {
		t.Fatalf("randomBarePort()=%d, err=%v", port, err)
	}
}

func TestTLSCommands(t *testing.T) {
	isolateConfig(t)
	if output := execute(t, newTLSCmd(), "status"); !strings.Contains(output, "not generated") {
		t.Fatalf("unexpected initial TLS status: %s", output)
	}
	if _, err := localtls.EnsureCerts(config.TLSDir()); err != nil {
		t.Fatal(err)
	}
	if output := execute(t, newTLSCmd(), "status"); !strings.Contains(output, "Certificate expires") {
		t.Fatalf("unexpected TLS status: %s", output)
	}
	if output := execute(t, newTLSCmd(), "export-ca"); !strings.Contains(output, "BEGIN CERTIFICATE") {
		t.Fatalf("unexpected CA output: %s", output)
	}
	exported := filepath.Join(t.TempDir(), "ca.pem")
	_ = execute(t, newTLSCmd(), "export-ca", exported)
	if _, err := os.Stat(exported); err != nil {
		t.Fatal(err)
	}
	originalBootstrap, originalRegenerate := tlsBootstrap, tlsRegenerate
	t.Cleanup(func() { tlsBootstrap, tlsRegenerate = originalBootstrap, originalRegenerate })
	tlsBootstrap = func(string) (*localtls.BootstrapResult, error) { return &localtls.BootstrapResult{}, nil }
	tlsRegenerate = func(directory string) (*localtls.CertPaths, error) { return localtls.Paths(directory), nil }
	_ = execute(t, newTLSCmd(), "trust")
	if output := execute(t, newTLSCmd(), "regenerate"); !strings.Contains(output, "regenerated") {
		t.Fatalf("unexpected regenerate output: %s", output)
	}
}

func TestForegroundServerCommands(t *testing.T) {
	isolateConfig(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cmd := newServeCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--root", t.TempDir(), "--port", "0"})
	cfg := config.Default()
	enabled := false
	cfg.TLS.Enabled = &enabled
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	if err := cmd.ExecuteContext(ctx); err != nil {
		t.Fatal(err)
	}
	foreground := &cobra.Command{}
	foreground.SetOut(io.Discard)
	foreground.SetErr(io.Discard)
	foreground.SetContext(ctx)
	if err := runDaemonForeground(foreground, freeCommandPort(t)); err != nil {
		t.Fatal(err)
	}
}

func freeCommandPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	return port
}

func TestExecute(t *testing.T) {
	isolateConfig(t)
	originalArgs := os.Args
	os.Args = []string{"network-atlas", "schema"}
	t.Cleanup(func() { os.Args = originalArgs })
	if err := Execute(); err != nil {
		t.Fatal(err)
	}
}
