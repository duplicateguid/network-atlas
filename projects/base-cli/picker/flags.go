package picker

import (
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/duplicateguid/network-atlas/projects/base-cli/flagval"
)

// FlagNoInput is the standard flag that forbids every interactive prompt and
// picker, even on a terminal — what a script or an agent passes to be sure a
// run can never block on input.
const FlagNoInput = "no-input"

// RegisterNoInputFlag declares --no-input on flags, with the standard help
// text. Register it on the root's persistent flag set.
func RegisterNoInputFlag(flags *pflag.FlagSet) {
	flags.Bool(FlagNoInput, false,
		"never prompt interactively, even from a terminal (also skips the interactive pickers)")
}

// NoInput reports whether --no-input was set on cmd. An unregistered flag
// reads as unset.
func NoInput(cmd *cobra.Command) bool {
	return flagval.Bool(cmd, FlagNoInput)
}

// AvailableFor is Available with noInput read from cmd's --no-input flag.
func AvailableFor(cmd *cobra.Command, stdinIsTerminal func() bool) bool {
	return Available(NoInput(cmd), stdinIsTerminal)
}
