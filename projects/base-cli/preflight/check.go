package preflight

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

// annotationKey holds the comma-separated tool names a command requires.
const annotationKey = "basecli.preflight/requires"

// Require declares the tools cmd (and, by inheritance, its subcommands) needs.
// Repeated calls accumulate.
func Require(cmd *cobra.Command, tools ...string) {
	if len(tools) == 0 {
		return
	}
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	existing := splitNames(cmd.Annotations[annotationKey])
	cmd.Annotations[annotationKey] = strings.Join(appendUnique(existing, tools...), ",")
}

// Required returns the tools cmd needs: its own plus those of every ancestor,
// de-duplicated, ancestors first.
func Required(cmd *cobra.Command) []string {
	var chain []*cobra.Command
	for c := cmd; c != nil; c = c.Parent() {
		chain = append(chain, c)
	}
	var names []string
	for i := len(chain) - 1; i >= 0; i-- {
		names = appendUnique(names, splitNames(chain[i].Annotations[annotationKey])...)
	}
	return names
}

func splitNames(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}

func appendUnique(dst []string, add ...string) []string {
	for _, a := range add {
		found := false
		for _, d := range dst {
			if d == a {
				found = true
				break
			}
		}
		if !found {
			dst = append(dst, a)
		}
	}
	return dst
}

// Options configures Check.
type Options struct {
	// Checker evaluates the tools; required.
	Checker *Checker
	// Out receives warnings; default os.Stderr.
	Out io.Writer
	// Getenv reads the environment; default os.Getenv.
	Getenv func(string) string
	// SkipEnv, when set, names an environment variable that disables the check
	// when truthy (e.g. "MYCLI_SKIP_PREFLIGHT").
	SkipEnv string
	// Exempt reports commands that must always work, whatever they declare.
	Exempt func(*cobra.Command) bool
}

func (o Options) getenv(k string) string {
	if o.Getenv != nil {
		return o.Getenv(k)
	}
	return os.Getenv(k)
}

func (o Options) out() io.Writer {
	if o.Out != nil {
		return o.Out
	}
	return os.Stderr
}

// IsCI reports whether the CI environment variable is set to a truthy value.
func (o Options) IsCI() bool { return truthy(o.getenv("CI")) }

func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "0", "false", "no", "off":
		return false
	default:
		return true
	}
}

// Error is returned by Check in CI when a required tool is missing or out of
// range. A CLI maps it to its own exit code with errors.As.
type Error struct {
	// Failed are the blocking results.
	Failed []Result
}

// Error lists each failure with its fix hint.
func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString("preflight failed:")
	for _, r := range e.Failed {
		b.WriteString("\n  " + r.Message())
		if r.Hint != "" {
			b.WriteString("\n    → " + r.Hint)
		}
	}
	return b.String()
}

// Check verifies the tools cmd requires. Locally it prints a warning (with the
// OS-specific fix) per problem and returns nil; when CI is set it returns a
// *Error if any required tool is missing or out of range.
func Check(ctx context.Context, cmd *cobra.Command, opts Options) error {
	if opts.Checker == nil || (opts.Exempt != nil && opts.Exempt(cmd)) {
		return nil
	}
	if opts.SkipEnv != "" && truthy(opts.getenv(opts.SkipEnv)) {
		return nil
	}
	names := Required(cmd)
	if len(names) == 0 {
		return nil
	}
	results := opts.Checker.CheckAll(ctx, names...)
	var failed []Result
	for _, r := range results {
		if r.Blocking() {
			failed = append(failed, r)
		}
		warn(opts.out(), r)
	}
	if len(failed) > 0 && opts.IsCI() {
		return &Error{Failed: failed}
	}
	return nil
}

func warn(w io.Writer, r Result) {
	if r.Clean() || (r.Optional && r.Status == Missing) {
		return
	}
	_, _ = fmt.Fprintf(w, "⚠️  preflight: %s\n", r.Message())
	if r.Hint != "" {
		_, _ = fmt.Fprintf(w, "   → %s\n", r.Hint)
	}
}
