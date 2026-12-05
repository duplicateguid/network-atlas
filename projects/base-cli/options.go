package basecli

import (
	"io"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Options configures New. Only Use and Short are required; every other field
// has a working default.
type Options struct {
	// Use is the binary name, as cobra's Use field.
	Use string
	// Short and Long are the root command's help text.
	Short string
	Long  string

	// Build identifies the binary. Empty fields fall back to the package-level
	// ldflag variables.
	Build BuildInfo

	// Setup is the extension point for per-CLI startup work — config loading,
	// credential resolution, environment merging. It is optional: CLIs with no
	// config step (etch, foursightctl) leave it nil rather than being forced to
	// supply a no-op.
	Setup Hook

	// Update configures the self-update behaviour and the auto-updater adapter.
	Update UpdateOptions

	// Commands are added to the root alongside the built-in commands.
	Commands []*cobra.Command

	// PersistentFlags registers the CLI's global flags. It receives the root's
	// persistent flag set.
	PersistentFlags func(*pflag.FlagSet)

	// Out and Err default to os.Stdout and os.Stderr.
	Out io.Writer
	Err io.Writer

	// VersionLine renders the output of the version command. The default prints
	// "<use> <version> (commit: <sha>, built: <date>)".
	VersionLine func(name string, b BuildInfo) string

	// Omit suppresses individual built-in commands, for a CLI that supplies its
	// own.
	OmitVersionCommand    bool
	OmitCompletionCommand bool
	OmitUpdateCommand     bool
	OmitCommandsCommand   bool

	// EnableVersionFlag sets the root's cobra Version, which adds a --version
	// flag alongside the version command. etch does this today; the other five
	// do not, so it is opt-in.
	EnableVersionFlag bool

	// Configure is a final escape hatch invoked with the fully assembled root,
	// for anything the options surface does not express.
	Configure func(root *cobra.Command)
}

// Hook is a startup extension point guarded by an exemption set.
type Hook struct {
	// Run is invoked from the root's PersistentPreRunE. A nil Run is a no-op.
	Run func(cmd *cobra.Command, args []string) error

	// Exempt lists the commands that must work without the hook — "init",
	// "config" and friends. A zero Exemption runs the hook for every command.
	Exempt Exemption

	// BeforeUpdate runs the hook ahead of the auto-update check. The default is
	// after, so that a CLI whose config may be missing still self-updates;
	// atlas resolves its runtime first and sets this.
	BeforeUpdate bool
}

// UpdateOptions configures self-update and the auto-updater adapter.
type UpdateOptions struct {
	// Disabled turns off auto-update and omits the update command entirely.
	Disabled bool

	// Repo is the GitHub repository releases are drawn from.
	// Defaults to DefaultRepo.
	Repo string
	// BinaryName defaults to Options.Use.
	BinaryName string

	// StateDirEnv names an environment variable consulted before XDG_CONFIG_HOME
	// when deriving the update-state directory — e.g. azdoctl's AZDO_CONFIG.
	StateDirEnv string
	// StateDirEnvIsFilePath treats StateDirEnv's value as a file path and uses
	// its parent directory, which is how azdoctl's AZDO_CONFIG behaves.
	StateDirEnvIsFilePath bool
	// StateDir replaces the derivation entirely.
	StateDir func() string
	// CompletionDest replaces the default completion path,
	// ~/.config/<binary>.completion.
	CompletionDest func() string

	// Exempt lists the commands that must not trigger an auto-update check.
	// A zero Exemption applies DefaultUpdateExempt.
	Exempt Exemption

	// UseReleaseVersion compares against BuildInfo.ReleaseVersion rather than
	// BuildInfo.Version. Only atlas, which stamps both, needs this.
	UseReleaseVersion bool

	// Updater replaces the auto-updater-backed implementation, chiefly for tests.
	Updater Updater

	// NonFatalFailure preserves the historical contract several CLIs
	// (trctl, etch, fsoc) shipped before base-cli: a failed on-demand `update`
	// is reported on stderr as "update failed: <reason>" and the command
	// still exits 0, rather than base-cli's default of returning the failure
	// as an error (which maps to a non-zero exit code).
	NonFatalFailure bool

	// Executable and Reexec are the process-replacement seams; they default to
	// os.Executable and autoupdater.Reexec.
	Executable func() (string, error)
	Reexec     func(path string) error
}

// normalize returns a copy of opts with every default applied.
func (o Options) normalize() Options {
	out := o
	out.Build = o.Build.resolve()
	out.Out = defaultWriter(o.Out, stdout)
	out.Err = defaultWriter(o.Err, stderr)
	if out.VersionLine == nil {
		out.VersionLine = defaultVersionLine
	}
	out.Update = o.Update.normalize(o.Use)
	return out
}

func (u UpdateOptions) normalize(use string) UpdateOptions {
	out := u
	if out.Repo == "" {
		out.Repo = DefaultRepo
	}
	if out.BinaryName == "" {
		out.BinaryName = use
	}
	if out.Exempt.isZero() {
		out.Exempt = Exemption{Commands: DefaultUpdateExempt}
	}
	if out.StateDir == nil {
		out.StateDir = StateDirFunc(out.BinaryName, out.StateDirEnv, out.StateDirEnvIsFilePath)
	}
	if out.CompletionDest == nil {
		out.CompletionDest = CompletionDestFunc(out.BinaryName)
	}
	return out
}

func defaultWriter(w, fallback io.Writer) io.Writer {
	if w == nil {
		return fallback
	}
	return w
}
