package cmd

import (
	"context"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
	basecli "udit.ca/base-cli"
	"udit.ca/network-atlas/internal/config"
)

var (
	Version   = basecli.DefaultVersion
	GitCommit = basecli.UnknownValue
	BuildDate = basecli.UnknownValue
)

func Execute() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return basecli.Execute(ctx, newRootCmd())
}

// updateExempt lists the commands that run without the release check, which
// uses the network and can replace the binary and start it again. import and
// generate only work on local data, and import migrates it.
func updateExempt() basecli.Exemption {
	return basecli.Exemption{Commands: []string{
		basecli.CommandVersion,
		basecli.CommandCompletion,
		basecli.CommandUpdate,
		basecli.CommandCommands,
		basecli.CommandMan,
		"daemon",
		"serve",
		"import",
		"generate",
	}}
}

func newRootCmd() *cobra.Command {
	cfg, configErr := config.Load()
	updatesDisabled := configErr == nil && !cfg.IsAutoUpdateEnabled()
	return basecli.New(basecli.Options{
		Use:               "network-atlas",
		Short:             "Collect and visualize local network snapshots",
		EnableVersionFlag: true,
		Build: basecli.BuildInfo{
			Version:   Version,
			GitCommit: GitCommit,
			BuildDate: BuildDate,
		},
		Update: basecli.UpdateOptions{
			Disabled:   updatesDisabled,
			Repo:       "duplicateguid/network-atlas",
			BinaryName: "network-atlas",
			Exempt:     updateExempt(),
		},
		Commands: []*cobra.Command{
			newCollectCmd(),
			newGenerateCmd(), newImportCmd(),
			newValidateCmd(),
			newSchemaCmd(),
			newDaemonCmd(),
			newTLSCmd(),
			newServeCmd(),
			newLifecycleCmd("restart"),
			newLifecycleCmd("stop"),
			newLifecycleCmd("status"),
		},
		Configure: func(root *cobra.Command) {
			root.SetVersionTemplate("{{.Name}} {{.Version}}\n")
		},
	})
}
