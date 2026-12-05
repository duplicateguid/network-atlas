package basecli

import (
	"context"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// DefaultCompletionTimeout bounds a single dynamic completion call when
// SilentCompletion is given no timeout of its own: short enough that Tab
// still feels instant, long enough for one cached read or one narrow live
// query.
const DefaultCompletionTimeout = 2 * time.Second

// CompletionFunc is the signature cobra requires of both
// RegisterFlagCompletionFunc and ValidArgsFunction.
type CompletionFunc = func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective)

// BoundedCompletionFunc is a CompletionFunc that also receives the bounded
// context SilentCompletion created for it. It must honour ctx for every
// network or disk read, and must report failure by returning no candidates —
// never by printing.
type BoundedCompletionFunc = func(ctx context.Context, cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective)

// SilentCompletion adapts fn into a CompletionFunc that can never make a
// shell's Tab key misbehave: fn runs under a context bounded by timeout
// (DefaultCompletionTimeout when timeout <= 0), and a panic in fn resolves to
// "no candidates, no file completion" rather than a stack trace on the
// user's terminal. fn itself is responsible for staying quiet — no prompt, no
// browser, no progress output — and for turning its own errors into an empty
// candidate list.
func SilentCompletion(timeout time.Duration, fn BoundedCompletionFunc) CompletionFunc {
	if timeout <= 0 {
		timeout = DefaultCompletionTimeout
	}
	return func(cmd *cobra.Command, args []string, toComplete string) (candidates []string, directive cobra.ShellCompDirective) {
		defer func() {
			if recover() != nil {
				candidates, directive = nil, cobra.ShellCompDirectiveNoFileComp
			}
		}()
		ctx, cancel := context.WithTimeout(commandContext(cmd), timeout)
		defer cancel()
		return fn(ctx, cmd, args, toComplete)
	}
}

// commandContext is cmd's context, or context.Background when cobra has not
// set one (a command invoked directly rather than through Execute).
func commandContext(cmd *cobra.Command) context.Context {
	if cmd != nil && cmd.Context() != nil {
		return cmd.Context()
	}
	return context.Background()
}

// StaticCompletion completes a flag or argument whose values are a fixed,
// known set, offering every value with the typed prefix.
func StaticCompletion(values ...string) CompletionFunc {
	return func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		matches := make([]string, 0, len(values))
		for _, v := range values {
			if strings.HasPrefix(v, toComplete) {
				matches = append(matches, v)
			}
		}
		return matches, cobra.ShellCompDirectiveNoFileComp
	}
}

// FlagCompletion binds one flag name to the function that completes it.
type FlagCompletion struct {
	Flag string
	Func CompletionFunc
}

// CompletionRegistration binds a command path, relative to the root (e.g.
// {"messages", "send"}), to the completions wired onto that command.
type CompletionRegistration struct {
	Path      []string
	Flags     []FlagCompletion
	ValidArgs CompletionFunc
}

// RegisterCompletions wires every registration onto root's assembled command
// tree. Call it from Options.Configure so the table can never drift from the
// tree it completes: a path or flag that no longer exists is skipped rather
// than panicking.
func RegisterCompletions(root *cobra.Command, registrations []CompletionRegistration) {
	for _, reg := range registrations {
		cmd, ok := FindCommand(root, reg.Path)
		if !ok {
			continue
		}
		for _, fc := range reg.Flags {
			_ = cmd.RegisterFlagCompletionFunc(fc.Flag, fc.Func)
		}
		if reg.ValidArgs != nil {
			cmd.ValidArgsFunction = reg.ValidArgs
		}
	}
}

// FindCommand walks path from root through the command tree, matching each
// step by command name. An empty path is root itself.
func FindCommand(root *cobra.Command, path []string) (*cobra.Command, bool) {
	cmd := root
	for _, name := range path {
		next := findSubcommand(cmd, name)
		if next == nil {
			return nil, false
		}
		cmd = next
	}
	return cmd, true
}

// findSubcommand returns cmd's direct child named name, or nil.
func findSubcommand(cmd *cobra.Command, name string) *cobra.Command {
	for _, sub := range cmd.Commands() {
		if sub.Name() == name {
			return sub
		}
	}
	return nil
}
