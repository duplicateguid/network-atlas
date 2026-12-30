package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"udit.ca/network-atlas/internal/app"
	"udit.ca/network-atlas/internal/config"
	"udit.ca/network-atlas/internal/export"
	"udit.ca/network-atlas/internal/schema"
	"udit.ca/network-atlas/internal/store"
)

const (
	outputRootFlag  = "output-root"
	outputRootUsage = "Data directory (default: data_root of the configuration)"
)

// dataDirectory is the directory that was named, else data_root of the
// configuration.
func dataDirectory(named string) (string, error) {
	if named != "" {
		return filepath.Abs(named)
	}
	cfg, err := config.Load()
	if err != nil {
		return "", err
	}
	return cfg.AbsoluteDataRoot()
}

// withApp opens a data directory, does work with it and closes it.
func withApp(cmd *cobra.Command, named string, work func(context.Context, *app.App) error) (err error) {
	root, err := dataDirectory(named)
	if err != nil {
		return err
	}
	opened, err := app.Open(cmd.Context(), app.Options{DataRoot: root, Log: cmd.OutOrStdout()})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, opened.Close()) }()
	return work(cmd.Context(), opened)
}

func newCollectCmd() *cobra.Command {
	var outputRoot string
	cmd := &cobra.Command{
		Use:   "collect",
		Short: "Run one sweep and inventory and publish a snapshot",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withApp(cmd, outputRoot, func(ctx context.Context, opened *app.App) error {
				if err := opened.Collect(ctx, cmd.OutOrStdout()); err != nil {
					return err
				}
				paths, err := opened.Export(ctx, app.LatestSnapshot)
				if errors.Is(err, export.ErrEmpty) {
					_, _ = fmt.Fprintln(cmd.OutOrStdout(), "No devices were found, so no snapshot was written")
					return nil
				}
				if err != nil {
					return err
				}
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Latest snapshot: %s\n", paths[0])
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&outputRoot, outputRootFlag, "", outputRootUsage)
	return cmd
}

func newGenerateCmd() *cobra.Command {
	var outputRoot string
	var publish bool
	cmd := &cobra.Command{
		Use:   "generate",
		Short: "Export a snapshot of what is stored",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := requireStore(outputRoot); err != nil {
				return err
			}
			names := []string{app.Snapshot}
			if publish {
				names = append(names, app.LatestSnapshot)
			}
			return withApp(cmd, outputRoot, func(ctx context.Context, opened *app.App) error {
				paths, err := opened.Export(ctx, names...)
				if err != nil {
					return err
				}
				_, _ = fmt.Fprintln(cmd.OutOrStdout(), paths[0])
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&outputRoot, outputRootFlag, "", outputRootUsage)
	cmd.Flags().BoolVar(&publish, "publish", false, "Also replace latest.json")
	return cmd
}

// requireStore fails for a data directory without a store, so that a command
// which only reads does not make one.
func requireStore(named string) error {
	root, err := dataDirectory(named)
	if err != nil {
		return err
	}
	_, err = os.Stat(filepath.Join(root, store.FileName))
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("nothing is stored in %s: run collect or import first", root)
	}
	return err
}

func newValidateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "validate SNAPSHOT",
		Short: "Validate a structured snapshot",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			snapshot, err := schema.ValidateFile(args[0])
			if err != nil {
				return err
			}
			nodes, _ := snapshot["nodes"].([]any)
			fmt.Fprintf(cmd.OutOrStdout(), "Valid %s snapshot: %s (%d nodes)\n", snapshot["schemaVersion"], args[0], len(nodes))
			return nil
		},
	}
}

func newSchemaCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "schema",
		Short: "Print the packaged JSON Schema",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			document, err := schema.Document()
			if err != nil {
				return err
			}
			encoder := json.NewEncoder(cmd.OutOrStdout())
			encoder.SetIndent("", "  ")
			return encoder.Encode(document)
		},
	}
}
