package basecli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/duplicateguid/network-atlas/projects/base-cli/ui"
)

func (a *app) styles() ui.Styles {
	return ui.StylesFor(a.opts.Err)
}

// defaultVersionLine renders "<name> <version> (commit: <sha>, built: <date>)",
// the format the existing CLIs print.
func defaultVersionLine(name string, b BuildInfo) string {
	return fmt.Sprintf("%s %s (commit: %s, built: %s)", name, b.Version, b.GitCommit, b.BuildDate)
}

func (a *app) newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   CommandVersion,
		Short: "Print the version information",
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), a.opts.VersionLine(a.opts.Use, a.opts.Build))
			return err
		},
	}
}
