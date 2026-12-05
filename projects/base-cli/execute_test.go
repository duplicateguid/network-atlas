package basecli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"charm.land/fang/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const (
	testUse     = "mycli"
	testFailCmd = "fail"
	testJSON    = "json"
	escape      = "\x1b"
)

var errBoom = errors.New("boom")

// newTestRoot builds a base-cli root with a failing command and a --json flag,
// wired to in-memory streams.
func newTestRoot(out, errOut io.Writer) *cobra.Command {
	root := New(Options{
		Use:    testUse,
		Short:  "a test CLI",
		Build:  BuildInfo{Version: "1.2.3", GitCommit: "abc1234", BuildDate: "2024-01-01"},
		Update: UpdateOptions{Disabled: true},
		Out:    out,
		Err:    errOut,
		PersistentFlags: func(fs *pflag.FlagSet) {
			fs.Bool(testJSON, false, "emit JSON")
		},
		Commands: []*cobra.Command{{
			Use:   testFailCmd,
			Short: "always fails",
			RunE:  func(*cobra.Command, []string) error { return errBoom },
		}},
	})
	root.SetOut(out)
	root.SetErr(errOut)
	return root
}

func runExecute(t *testing.T, args []string, opts ...ExecuteOption) (stdout, stderr string, err error) {
	t.Helper()
	var out, errOut bytes.Buffer
	root := newTestRoot(&out, &errOut)
	root.SetArgs(args)
	err = Execute(context.Background(), root, opts...)
	return out.String(), errOut.String(), err
}

func TestExecute_Outcomes(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantErr    error
		wantStdout string
		wantStderr string
	}{
		{name: "success prints nothing to stderr", args: []string{CommandVersion},
			wantStdout: "mycli 1.2.3 (commit: abc1234, built: 2024-01-01)\n"},
		{name: "command error is printed once, plainly", args: []string{testFailCmd},
			wantErr: errBoom, wantStderr: "error: boom\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stdout, stderr, err := runExecute(t, tt.args, WithPlainFlag(testJSON))
			if !errors.Is(err, tt.wantErr) || (tt.wantErr == nil) != (err == nil) {
				t.Fatalf("Execute() error = %v, want %v", err, tt.wantErr)
			}
			if stdout != tt.wantStdout {
				t.Errorf("stdout = %q, want %q", stdout, tt.wantStdout)
			}
			if stderr != tt.wantStderr {
				t.Errorf("stderr = %q, want %q", stderr, tt.wantStderr)
			}
		})
	}
}

func TestExecute_UsageErrorIsReturned(t *testing.T) {
	_, stderr, err := runExecute(t, []string{"--bogus"})
	if err == nil {
		t.Fatal("Execute() error = nil, want an unknown-flag error")
	}
	if want := "error: unknown flag: --bogus\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestExecute_HelpIsStyledLayoutWithoutEscapesOffTTY(t *testing.T) {
	stdout, stderr, err := runExecute(t, []string{"--help"})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	for _, want := range []string{"USAGE", "COMMANDS", testFailCmd, CommandVersion} {
		if !strings.Contains(stdout, want) {
			t.Errorf("help output missing %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, escape) {
		t.Errorf("help output to a non-terminal contains escape sequences: %q", stdout)
	}
	if strings.Contains(stdout, "\n  "+CommandMan+" ") {
		t.Errorf("hidden man command is listed in help:\n%s", stdout)
	}
}

func TestExecute_CustomErrorHandlerCalledOnce(t *testing.T) {
	calls := 0
	var got error
	handler := func(_ io.Writer, _ fang.Styles, err error) {
		calls++
		got = err
	}
	_, stderr, err := runExecute(t, []string{testFailCmd}, WithErrorHandler(handler))
	if !errors.Is(err, errBoom) {
		t.Fatalf("Execute() error = %v, want %v", err, errBoom)
	}
	if calls != 1 || !errors.Is(got, errBoom) {
		t.Errorf("handler called %d times with %v, want once with %v", calls, got, errBoom)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want nothing printed besides the handler", stderr)
	}
}

func TestExecute_NoFangVersionFlagOrDuplicateCommands(t *testing.T) {
	var out, errOut bytes.Buffer
	root := newTestRoot(&out, &errOut)
	root.SetArgs([]string{CommandVersion})
	if err := Execute(context.Background(), root); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if root.Version != "" || root.Flags().Lookup(CommandVersion) != nil {
		t.Errorf("fang added a version flag (root.Version = %q)", root.Version)
	}
	counts := map[string]int{}
	for _, c := range root.Commands() {
		counts[c.Name()]++
	}
	for name, n := range counts {
		if n != 1 {
			t.Errorf("command %q registered %d times", name, n)
		}
	}
	if counts[CommandMan] != 1 || counts[CommandCompletion] != 1 {
		t.Errorf("want exactly one man and one completion command, got %v", counts)
	}
}

func TestExecute_CompletionRequestsAreByteIdentical(t *testing.T) {
	args := []string{cobra.ShellCompRequestCmd, ""}

	var plainOut, plainErr bytes.Buffer
	plain := newTestRoot(&plainOut, &plainErr)
	plain.SetArgs(args)
	if err := plain.Execute(); err != nil {
		t.Fatalf("cobra Execute() error = %v", err)
	}

	stdout, _, err := runExecute(t, args)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if stdout != plainOut.String() {
		t.Errorf("__complete output changed under fang:\ngot  %q\nwant %q", stdout, plainOut.String())
	}
	if strings.Contains(stdout, escape) {
		t.Errorf("__complete output contains escape sequences: %q", stdout)
	}
}

func TestExecute_PassesContext(t *testing.T) {
	type key struct{}
	var got any
	root := New(Options{Use: testUse, Update: UpdateOptions{Disabled: true}, Commands: []*cobra.Command{{
		Use:  "ctx",
		RunE: func(cmd *cobra.Command, _ []string) error { got = cmd.Context().Value(key{}); return nil },
	}}})
	root.SetArgs([]string{"ctx"})
	root.SetOut(io.Discard)
	if err := Execute(context.WithValue(context.Background(), key{}, "v"), root); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if got != "v" {
		t.Errorf("context value = %v, want %q", got, "v")
	}
}

func TestDefaultErrorHandler(t *testing.T) {
	tests := []struct {
		name      string
		profile   colorprofile.Profile
		plain     bool
		noColor   string
		wantPlain bool
	}{
		{name: "colour terminal is styled", profile: colorprofile.TrueColor},
		{name: "plain flag forces plain", profile: colorprofile.TrueColor, plain: true, wantPlain: true},
		{name: "NO_COLOR forces plain", profile: colorprofile.TrueColor, noColor: "yes", wantPlain: true},
		{name: "ASCII profile is plain", profile: colorprofile.ASCII, wantPlain: true},
		{name: "NoTTY profile is plain", profile: colorprofile.NoTTY, wantPlain: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("NO_COLOR", tt.noColor)
			var buf bytes.Buffer
			w := &colorprofile.Writer{Forward: &buf, Profile: tt.profile}
			plain := func() bool { return tt.plain || tt.noColor != "" }
			handler := defaultErrorHandler(plain)
			handler(w, fang.Styles{}, errBoom)

			got := buf.String()
			if tt.wantPlain {
				if got != "error: boom\n" {
					t.Errorf("output = %q, want the plain error line", got)
				}
				return
			}
			if !strings.Contains(got, "boom") || got == "error: boom\n" {
				t.Errorf("output = %q, want fang's styled error block", got)
			}
		})
	}
}

func TestDefaultErrorHandler_PlainWriterWithoutProfile(t *testing.T) {
	var buf bytes.Buffer
	defaultErrorHandler(func() bool { return false })(&buf, fang.Styles{}, errBoom)
	if got := buf.String(); got != "error: boom\n" {
		t.Errorf("output = %q, want the plain error line", got)
	}
}

func TestColorSchemeFunc(t *testing.T) {
	ld := lipgloss.LightDark(true)

	plainScheme := colorSchemeFunc(func() bool { return true })(ld)
	if plainScheme != colorlessScheme() {
		t.Errorf("plain scheme = %+v, want the colourless scheme", plainScheme)
	}
	styled := colorSchemeFunc(func() bool { return false })(ld)
	if styled.Title == (lipgloss.NoColor{}) {
		t.Error("styled scheme has no title colour")
	}
}

func TestFlagIsTrue(t *testing.T) {
	root := &cobra.Command{Use: testUse}
	root.PersistentFlags().Bool("persist", true, "")
	root.Flags().Bool("local", true, "")
	root.Flags().Bool("off", false, "")
	root.Flags().String("text", "value", "")

	tests := []struct {
		flag string
		want bool
	}{
		{"persist", true},
		{"local", true},
		{"off", false},
		{"text", false},
		{"missing", false},
	}
	for _, tt := range tests {
		t.Run(tt.flag, func(t *testing.T) {
			if got := flagIsTrue(root, tt.flag); got != tt.want {
				t.Errorf("flagIsTrue(%q) = %v, want %v", tt.flag, got, tt.want)
			}
		})
	}
	if !anyFlagSet(root, []string{"missing", "local"}) {
		t.Error("anyFlagSet() = false, want true when one named flag is set")
	}
	if anyFlagSet(root, nil) {
		t.Error("anyFlagSet(nil) = true, want false")
	}
}
