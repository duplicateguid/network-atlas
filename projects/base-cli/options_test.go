package basecli

import (
	"bytes"
	"io"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func TestOptions_normalize(t *testing.T) {
	t.Run("defaults are applied when nothing is set", func(t *testing.T) {
		out := Options{Use: "mycli"}.normalize()
		if out.Out == nil || out.Err == nil {
			t.Fatal("Out/Err must default to non-nil writers")
		}
		if out.VersionLine == nil {
			t.Fatal("VersionLine must default to a non-nil function")
		}
		if out.Update.Exempt.isZero() {
			t.Error("Update.Exempt must default to DefaultUpdateExempt, not zero")
		}
	})

	t.Run("explicit Out/Err/VersionLine are preserved", func(t *testing.T) {
		var outBuf, errBuf bytes.Buffer
		custom := func(name string, b BuildInfo) string { return "x" }
		out := Options{Use: "mycli", Out: &outBuf, Err: &errBuf, VersionLine: custom}.normalize()
		if out.Out != io.Writer(&outBuf) {
			t.Error("explicit Out was not preserved")
		}
		if out.Err != io.Writer(&errBuf) {
			t.Error("explicit Err was not preserved")
		}
	})
}

func TestUpdateOptions_normalize(t *testing.T) {
	tests := []struct {
		name       string
		in         UpdateOptions
		use        string
		wantRepo   string
		wantBinary string
	}{
		{
			name:       "empty Repo/BinaryName default from DefaultRepo and use",
			in:         UpdateOptions{},
			use:        "mycli",
			wantRepo:   DefaultRepo,
			wantBinary: "mycli",
		},
		{
			name:       "explicit Repo/BinaryName are preserved",
			in:         UpdateOptions{Repo: "owner/repo", BinaryName: "other"},
			use:        "mycli",
			wantRepo:   "owner/repo",
			wantBinary: "other",
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			out := tt.in.normalize(tt.use)
			if out.Repo != tt.wantRepo {
				t.Errorf("Repo = %q, want %q", out.Repo, tt.wantRepo)
			}
			if out.BinaryName != tt.wantBinary {
				t.Errorf("BinaryName = %q, want %q", out.BinaryName, tt.wantBinary)
			}
			if out.StateDir == nil {
				t.Fatal("StateDir must default to a non-nil function")
			}
			if out.CompletionDest == nil {
				t.Fatal("CompletionDest must default to a non-nil function")
			}
			if out.Exempt.isZero() {
				t.Error("Exempt must default to DefaultUpdateExempt")
			}
		})
	}

	t.Run("explicit StateDir/CompletionDest/Exempt are preserved", func(t *testing.T) {
		stateDir := func() string { return "/custom/state" }
		completionDest := func() string { return "/custom/completion" }
		exempt := Exemption{Commands: []string{"custom"}, AnyDepth: true}
		out := UpdateOptions{StateDir: stateDir, CompletionDest: completionDest, Exempt: exempt}.normalize("mycli")
		if out.StateDir() != "/custom/state" {
			t.Errorf("StateDir() = %q, want %q", out.StateDir(), "/custom/state")
		}
		if out.CompletionDest() != "/custom/completion" {
			t.Errorf("CompletionDest() = %q, want %q", out.CompletionDest(), "/custom/completion")
		}
		if !out.Exempt.Matches(&cobra.Command{Use: "custom"}) {
			t.Error("explicit Exempt was not preserved")
		}
	})
}

func TestDefaultWriter(t *testing.T) {
	fallback := io.Discard
	var custom bytes.Buffer

	if got := defaultWriter(nil, fallback); got != fallback {
		t.Errorf("defaultWriter(nil, fallback) = %v, want fallback", got)
	}
	if got := defaultWriter(&custom, fallback); got != io.Writer(&custom) {
		t.Errorf("defaultWriter(custom, fallback) = %v, want custom", got)
	}
}

func TestOptions_PersistentFlagsInvoked(t *testing.T) {
	var seen *pflag.FlagSet
	root := New(Options{
		Use:                "mycli",
		Update:             UpdateOptions{Disabled: true},
		PersistentFlags:    func(fs *pflag.FlagSet) { seen = fs; fs.String("global", "", "a global flag") },
		OmitVersionCommand: true,
	})
	if seen == nil {
		t.Fatal("PersistentFlags was not invoked")
	}
	if f := root.PersistentFlags().Lookup("global"); f == nil {
		t.Error("expected the global flag registered by PersistentFlags to be present on root")
	}
}

func TestOptions_ConfigureInvoked(t *testing.T) {
	var seen *cobra.Command
	root := New(Options{
		Use:    "mycli",
		Update: UpdateOptions{Disabled: true},
		Configure: func(r *cobra.Command) {
			seen = r
		},
	})
	if seen != root {
		t.Fatal("Configure was not invoked with the constructed root")
	}
}
