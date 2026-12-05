package preflight

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func tree() (root, parent, leaf, other *cobra.Command) {
	root = &cobra.Command{Use: "root"}
	parent = &cobra.Command{Use: "cluster"}
	leaf = &cobra.Command{Use: "list"}
	other = &cobra.Command{Use: "version"}
	parent.AddCommand(leaf)
	root.AddCommand(parent, other)
	return
}

func TestRequireAndRequired(t *testing.T) {
	root, parent, leaf, other := tree()
	Require(root)
	Require(parent, "gh", "kubectl")
	Require(parent, "gh", "helm")
	Require(leaf, "flux")
	tests := []struct {
		name string
		cmd  *cobra.Command
		want []string
	}{
		{"leaf inherits", leaf, []string{"gh", "kubectl", "helm", "flux"}},
		{"parent", parent, []string{"gh", "kubectl", "helm"}},
		{"none", other, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Required(tt.cmd); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v want %v", got, tt.want)
			}
		})
	}
}

func opts(t *testing.T, env map[string]string, c *Checker) (Options, *bytes.Buffer) {
	t.Helper()
	var out bytes.Buffer
	return Options{Checker: c, Out: &out, Getenv: func(k string) string { return env[k] }, SkipEnv: "X_SKIP"}, &out
}

func checker() *Checker {
	return &Checker{
		Tools: []Tool{
			{Name: "gh", Version: []string{"--version"}, Range: ">=2.40.0", Hints: Hints{Linux: "install gh"}},
			{Name: "kubectl", Hints: Hints{Linux: "install kubectl"}},
			{Name: "flux", Optional: true, Hints: Hints{Linux: "install flux"}},
			{Name: "weird", Version: []string{"v"}, Range: ">=1.0.0"},
		},
		LookPath: lookIn(map[string]string{"gh": "/bin/gh", "weird": "/bin/weird"}),
		Runner:   &fakeRunner{out: map[string]string{"/bin/gh --version": "gh 2.10.0", "/bin/weird v": "nope"}},
		GOOS:     "linux",
	}
}

func TestCheckLocalWarnsAndContinues(t *testing.T) {
	_, _, leaf, _ := tree()
	Require(leaf, "gh", "kubectl", "flux", "weird")
	o, out := opts(t, nil, checker())
	if err := Check(context.Background(), leaf, o); err != nil {
		t.Fatalf("local must not fail: %v", err)
	}
	got := out.String()
	for _, want := range []string{
		"⚠️  preflight: kubectl not found", "→ install kubectl",
		"⚠️  preflight: gh 2.10.0 is outside the supported range >=2.40.0", "→ install gh",
		"⚠️  preflight: weird version output not recognised",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "flux") {
		t.Errorf("optional missing tool must be silent:\n%s", got)
	}
}

func TestCheckCIFailsWithTypedError(t *testing.T) {
	_, _, leaf, _ := tree()
	Require(leaf, "gh", "kubectl", "flux")
	for _, ci := range []string{"true", "1", "yes"} {
		t.Run("CI="+ci, func(t *testing.T) {
			o, _ := opts(t, map[string]string{"CI": ci}, checker())
			err := Check(context.Background(), leaf, o)
			var pe *Error
			if !errors.As(err, &pe) {
				t.Fatalf("want *Error, got %v", err)
			}
			if len(pe.Failed) != 2 {
				t.Errorf("failed = %+v", pe.Failed)
			}
			msg := pe.Error()
			if !strings.Contains(msg, "preflight failed:") || !strings.Contains(msg, "kubectl not found") || !strings.Contains(msg, "→ install kubectl") {
				t.Errorf("message: %s", msg)
			}
		})
	}
}

func TestCheckPassesAndSkips(t *testing.T) {
	_, _, leaf, other := tree()
	Require(leaf, "kubectl")
	allOK := &Checker{Tools: []Tool{{Name: "kubectl"}}, LookPath: lookIn(map[string]string{"kubectl": "/k"})}
	tests := []struct {
		name string
		cmd  *cobra.Command
		env  map[string]string
		mod  func(*Options)
	}{
		{"all present in CI", leaf, map[string]string{"CI": "true"}, func(o *Options) { o.Checker = allOK }},
		{"CI false", leaf, map[string]string{"CI": "false"}, nil},
		{"no requirements", other, map[string]string{"CI": "true"}, nil},
		{"skip env", leaf, map[string]string{"CI": "true", "X_SKIP": "1"}, nil},
		{"exempt", leaf, map[string]string{"CI": "true"}, func(o *Options) { o.Exempt = func(*cobra.Command) bool { return true } }},
		{"nil checker", leaf, map[string]string{"CI": "true"}, func(o *Options) { o.Checker = nil }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o, _ := opts(t, tt.env, checker())
			if tt.mod != nil {
				tt.mod(&o)
			}
			if err := Check(context.Background(), tt.cmd, o); err != nil {
				t.Errorf("unexpected: %v", err)
			}
		})
	}
}

func TestOptionsDefaults(t *testing.T) {
	var o Options
	t.Setenv("CI", "")
	if o.IsCI() || o.out() == nil {
		t.Error("defaults")
	}
	t.Setenv("CI", "1")
	if !o.IsCI() {
		t.Error("CI env not read")
	}
}

func TestWarnHealthMessage(t *testing.T) {
	var b bytes.Buffer
	warn(&b, Result{Name: "gh", Status: InRange, Warning: "`gh auth status` failed", Hint: "run: gh auth login"})
	if !strings.Contains(b.String(), "gh: `gh auth status` failed") || !strings.Contains(b.String(), "→ run: gh auth login") {
		t.Errorf("%q", b.String())
	}
}
