package basecli

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
)

var (
	stdout io.Writer = os.Stdout
	stderr io.Writer = os.Stderr
)

// app holds the resolved configuration behind a constructed root command.
type app struct {
	opts    Options
	updater Updater
}

// New builds a fully wired root command: silenced usage/errors, the
// auto-update PersistentPreRunE hook, the built-in version, completion,
// update and commands commands, and the caller's own commands and global flags.
//
// The returned command is ready to run, preferably with Execute, which adds
// fang's styled help and errors and a hidden man command.
func New(opts Options) *cobra.Command {
	a := &app{opts: opts.normalize()}
	if !a.opts.Update.Disabled {
		a.updater = NewUpdater(a.opts.Update)
	}

	root := a.newRoot()
	if a.opts.PersistentFlags != nil {
		a.opts.PersistentFlags(root.PersistentFlags())
	}
	a.addBuiltins(root)
	root.AddCommand(a.opts.Commands...)
	if a.opts.Configure != nil {
		a.opts.Configure(root)
	}
	return root
}

func (a *app) newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:               a.opts.Use,
		Short:             a.opts.Short,
		Long:              a.opts.Long,
		SilenceUsage:      true,
		SilenceErrors:     true,
		PersistentPreRunE: a.persistentPreRunE,
	}
	if a.opts.EnableVersionFlag {
		root.Version = a.opts.Build.Version
	}
	return root
}

func (a *app) addBuiltins(root *cobra.Command) {
	if !a.opts.OmitVersionCommand {
		root.AddCommand(a.newVersionCmd())
	}
	if !a.opts.OmitCompletionCommand {
		root.AddCommand(newCompletionCmd(root))
	}
	if !a.opts.OmitUpdateCommand && !a.opts.Update.Disabled {
		root.AddCommand(a.newUpdateCmd())
	}
	if !a.opts.OmitCommandsCommand {
		root.AddCommand(newCommandsCmd())
	}
}

// persistentPreRunE orders the auto-update check and the setup hook. Auto-update
// runs first by default, because it needs nothing but the release tooling and so
// still works when the CLI's own config is missing or invalid.
func (a *app) persistentPreRunE(cmd *cobra.Command, args []string) error {
	if a.opts.Setup.BeforeUpdate {
		if err := a.runSetup(cmd, args); err != nil {
			return err
		}
		a.runAutoUpdate(cmd)
		return nil
	}
	a.runAutoUpdate(cmd)
	return a.runSetup(cmd, args)
}

func (a *app) runSetup(cmd *cobra.Command, args []string) error {
	if a.opts.Setup.Run == nil || a.opts.Setup.Exempt.Matches(cmd) {
		return nil
	}
	return a.opts.Setup.Run(cmd, args)
}

// runAutoUpdate checks for a newer release and, once one has been installed,
// re-execs the current process with the updated binary.
func (a *app) runAutoUpdate(cmd *cobra.Command) {
	if a.updater == nil || a.opts.Update.Exempt.Matches(cmd) {
		return
	}
	tag, err := a.updater.CheckAndUpdate(a.updateVersion())
	if !errors.Is(err, ErrUpdateApplied) {
		return
	}
	a.printReleaseNotes(tag)
	a.reexec()
}

func (a *app) reexec() {
	exe, err := a.executable()
	if err != nil {
		a.warnf("could not determine executable path for re-exec: %v", err)
		return
	}
	if err := a.reexecFn(exe); err != nil {
		a.warnf("could not re-exec after update: %v", err)
	}
}

func (a *app) executable() (string, error) {
	if a.opts.Update.Executable != nil {
		return a.opts.Update.Executable()
	}
	return os.Executable()
}

func (a *app) reexecFn(path string) error {
	if a.opts.Update.Reexec != nil {
		return a.opts.Update.Reexec(path)
	}
	return autoUpdaterReexec(path)
}

// updateVersion is the version the update check compares against. atlas stamps a
// hub-wide ReleaseVersion distinct from its own Version and compares that one.
func (a *app) updateVersion() string {
	if a.opts.Update.UseReleaseVersion {
		return a.opts.Build.ReleaseVersion
	}
	return a.opts.Build.Version
}

func (a *app) printReleaseNotes(tag string) {
	body, err := a.updater.FetchReleaseBody(tag)
	if err != nil {
		a.warnf("could not fetch release notes: %v", err)
		return
	}
	if body == "" {
		return
	}
	styles := a.styles()
	_, _ = fmt.Fprintf(a.opts.Err, "\n%s\n%s\n", styles.Title.Render("Release notes for "+tag), body)
}

func (a *app) warnf(format string, args ...any) {
	_, _ = fmt.Fprintln(a.opts.Err, a.styles().Error.Render(fmt.Sprintf(format, args...)))
}
