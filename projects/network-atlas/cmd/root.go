package cmd

import (
	"context"
	"os/signal"
	"syscall"

	basecli "github.com/duplicateguid/base-cli/projects/base-cli"
	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/config"
	"github.com/spf13/cobra"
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
			Exempt: basecli.Exemption{Commands: []string{
				basecli.CommandVersion,
				basecli.CommandCompletion,
				basecli.CommandUpdate,
				basecli.CommandCommands,
				basecli.CommandMan,
				"daemon",
				"serve",
			}},
		},
		Commands: []*cobra.Command{
			newCollectCmd(),
			newGenerateCmd(),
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
