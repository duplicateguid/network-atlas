package basecli

import "github.com/spf13/cobra"

// Names of the commands base-cli contributes to every root.
const (
	CommandVersion    = "version"
	CommandCompletion = "completion"
	CommandUpdate     = "update"
	CommandMan        = "man"
	CommandCommands   = "commands"
)

// DefaultUpdateExempt is the auto-update exemption applied when
// UpdateOptions.Exempt is left zero. It covers the three commands base-cli itself
// contributes; a CLI that additionally exempts "init", "auth" or "config" — and
// the six existing ones disagree about which — lists them explicitly.
var DefaultUpdateExempt = []string{CommandVersion, CommandCompletion, CommandUpdate}

// Exemption decides whether a command opts out of a root-level hook.
//
// The default match is by top-level command name: the tree is walked upward from
// the invoked command and only direct children of the root are considered, so a
// nested "case update" does not inherit the exemption of the top-level
// self-"update". Set AnyDepth to match a name at any depth, or supply Func to
// replace the matching entirely.
type Exemption struct {
	// Commands is the set of exempt command names.
	Commands []string
	// AnyDepth matches Commands at any depth rather than only at top level.
	AnyDepth bool
	// Func, when non-nil, replaces Commands and AnyDepth outright.
	Func func(*cobra.Command) bool
}

func (e Exemption) isZero() bool {
	return e.Func == nil && len(e.Commands) == 0
}

// Matches reports whether cmd is exempt.
func (e Exemption) Matches(cmd *cobra.Command) bool {
	if e.Func != nil {
		return e.Func(cmd)
	}
	if len(e.Commands) == 0 {
		return false
	}
	names := make(map[string]bool, len(e.Commands))
	for _, n := range e.Commands {
		names[n] = true
	}
	for c := cmd; c != nil; c = c.Parent() {
		if !e.AnyDepth && !IsRootChild(c) {
			continue
		}
		if names[c.Name()] {
			return true
		}
	}
	return false
}

// IsRootChild reports whether c is a direct child of the root command, i.e. a
// top-level command. It is determined structurally — c has a parent, and that
// parent has none — so it never has to reference the root variable, which would
// create a static initialisation cycle.
func IsRootChild(c *cobra.Command) bool {
	return c.Parent() != nil && c.Parent().Parent() == nil
}
