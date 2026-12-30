package cmd

import (
	"context"

	"github.com/spf13/cobra"
	"udit.ca/network-atlas/internal/app"
)

func newImportCmd() *cobra.Command {
	var outputRoot string
	cmd := &cobra.Command{
		Use:   "import [RUN]",
		Short: "Import earlier raw collections into the store",
		Long: "Import raw run directories into the store, the oldest first, so that devices keep " +
			"when they were first seen. Without RUN it takes every complete run in the data " +
			"directory that was not collected into the store. Nothing is sent to the network.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			run := ""
			if len(args) == 1 {
				run = args[0]
			}
			return withApp(cmd, outputRoot, func(ctx context.Context, opened *app.App) error {
				return opened.Import(ctx, run, cmd.OutOrStdout())
			})
		},
	}
	cmd.Flags().StringVar(&outputRoot, outputRootFlag, "", outputRootUsage)
	return cmd
}
