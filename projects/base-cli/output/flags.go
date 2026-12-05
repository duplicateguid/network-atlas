package output

import (
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/duplicateguid/network-atlas/projects/base-cli/flagval"
)

// The standard output flags. Register them once, on the root's persistent
// flag set, with RegisterFlags so every subcommand spells and documents them
// identically; read them back with NewRenderer.
const (
	// FlagJSON switches output to machine-readable JSON. Pass it to
	// basecli.WithPlainFlag too, so help and errors also go colourless.
	FlagJSON = "json"
	// FlagFields projects output to a comma-separated list of fields.
	FlagFields = "fields"
	// FlagWide shows full ids and timestamps and skips truncation.
	FlagWide = "wide"
)

// RegisterFlags declares --json, --fields and --wide on flags, with the
// standard help text.
func RegisterFlags(flags *pflag.FlagSet) {
	flags.Bool(FlagJSON, false, "emit machine-readable JSON instead of a table")
	flags.String(FlagFields, "", "comma-separated fields to show, in order; applies to both table and JSON output")
	flags.Bool(FlagWide, false, "show full ids and timestamps instead of abbreviating them")
}

// NewRenderer builds a Renderer writing to cmd's output stream, configured
// from the standard flags. A flag the CLI did not register reads as unset.
// Set Now on the result to pin the clock relative timestamps are measured
// against.
func NewRenderer(cmd *cobra.Command) *Renderer {
	return &Renderer{
		Out:    cmd.OutOrStdout(),
		JSON:   JSONRequested(cmd),
		Fields: ParseFields(flagval.String(cmd, FlagFields)),
		Wide:   flagval.Bool(cmd, FlagWide),
	}
}

// JSONRequested reports whether --json was set on cmd. Code that prints
// outside a Renderer uses it to pick ui.PaletteFor's machineOutput argument
// or to switch to a JSON form of its own.
func JSONRequested(cmd *cobra.Command) bool {
	return flagval.Bool(cmd, FlagJSON)
}

// ParseFields splits a --fields value, discarding empty entries so that a
// trailing comma is not an error.
func ParseFields(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	fields := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			fields = append(fields, trimmed)
		}
	}
	return fields
}
