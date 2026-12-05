package basecli

import (
	"fmt"

	mango "github.com/muesli/mango-cobra"
	"github.com/muesli/roff"
	"github.com/spf13/cobra"
)

// manSection is the man(1) section a CLI's page belongs to: user commands.
const manSection = 1

// newManCmd returns the hidden man command, which renders a roff man page for
// the whole command tree. base-cli supplies it in place of fang's own so that it
// writes to the command's output stream and stays clear of the root's hooks.
func newManCmd() *cobra.Command {
	return &cobra.Command{
		Use:                   CommandMan,
		Short:                 "Generate a man page",
		Hidden:                true,
		DisableFlagsInUseLine: true,
		Args:                  cobra.NoArgs,
		// Rendering a man page needs neither the CLI's config nor a release
		// check, so this overrides the root's PersistentPreRunE (Setup hook and
		// auto-update) rather than asking every CLI to exempt it.
		PersistentPreRunE: func(*cobra.Command, []string) error { return nil },
		RunE: func(cmd *cobra.Command, _ []string) error {
			page, err := mango.NewManPage(manSection, cmd.Root())
			if err != nil {
				return fmt.Errorf("building man page: %w", err)
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), page.Build(roff.NewDocument()))
			return err
		},
	}
}
