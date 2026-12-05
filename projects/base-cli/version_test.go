package basecli

import (
	"bytes"
	"strings"
	"testing"
)

func TestDefaultVersionLine(t *testing.T) {
	b := BuildInfo{Version: "1.2.3", GitCommit: "abcdef1", BuildDate: "2024-01-01"}
	got := defaultVersionLine("mycli", b)
	want := "mycli 1.2.3 (commit: abcdef1, built: 2024-01-01)"
	if got != want {
		t.Errorf("defaultVersionLine() = %q, want %q", got, want)
	}
}

func TestNewVersionCmd(t *testing.T) {
	a := &app{opts: Options{
		Use:   "mycli",
		Build: BuildInfo{Version: "1.0.0", GitCommit: "abc", BuildDate: "2024-01-01"},
	}.normalize()}

	cmd := a.newVersionCmd()
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("RunE() error = %v", err)
	}
	if got := buf.String(); !strings.Contains(got, "1.0.0") {
		t.Errorf("version output = %q, want it to contain %q", got, "1.0.0")
	}
}

func TestNewVersionCmd_CustomVersionLine(t *testing.T) {
	a := &app{opts: Options{
		Use:         "mycli",
		VersionLine: func(name string, b BuildInfo) string { return "custom:" + name },
	}.normalize()}

	cmd := a.newVersionCmd()
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("RunE() error = %v", err)
	}
	if got := strings.TrimSpace(buf.String()); got != "custom:mycli" {
		t.Errorf("version output = %q, want %q", got, "custom:mycli")
	}
}
