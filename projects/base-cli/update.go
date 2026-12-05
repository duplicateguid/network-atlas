package basecli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
)

const updateLongTemplate = `Check GitHub for a newer %[1]s release and, if one is available, download
and install it. This runs regardless of the auto-update setting.

Requires the GitHub CLI (gh) to be installed and authenticated.`

func (a *app) newUpdateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   CommandUpdate,
		Short: "Check for and install CLI updates",
		Long:  fmt.Sprintf(updateLongTemplate, a.opts.Use),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.forceUpdate(cmd)
		},
	}
}

func (a *app) forceUpdate(cmd *cobra.Command) error {
	tag, err := a.updater.ForceUpdate(a.updateVersion())
	if errors.Is(err, ErrUpdateApplied) {
		a.printReleaseNotes(tag)
		return nil
	}
	if err != nil {
		return a.reportUpdateFailure(cmd, err)
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), "Already up to date.")
	return err
}

// reportUpdateFailure wraps an update failure as "update failed: <reason>".
// When UpdateOptions.NonFatalFailure is set, it prints that text to stderr
// and returns nil instead, preserving the exit-0 contract some CLIs shipped
// before adopting basecli.
func (a *app) reportUpdateFailure(cmd *cobra.Command, err error) error {
	wrapped := fmt.Errorf("update failed: %w", err)
	if !a.opts.Update.NonFatalFailure {
		return wrapped
	}
	_, _ = fmt.Fprintln(cmd.ErrOrStderr(), wrapped)
	return nil
}
