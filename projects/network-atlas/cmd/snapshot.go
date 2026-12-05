package cmd

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/collector"
	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/generator"
	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/schema"
	"github.com/spf13/cobra"
)

func newCollectCmd() *cobra.Command {
	var outputRoot string
	cmd := &cobra.Command{
		Use:   "collect",
		Short: "Collect raw evidence and publish a snapshot",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			root, err := filepath.Abs(outputRoot)
			if err != nil {
				return err
			}
			run, err := collector.Collect(cmd.Context(), root, cmd.OutOrStdout())
			if err != nil {
				return err
			}
			snapshot, err := generator.Generate(run, true)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Structured snapshot: %s\n", snapshot)
			fmt.Fprintf(cmd.OutOrStdout(), "Latest snapshot: %s\n", filepath.Join(filepath.Dir(run), "latest.json"))
			return nil
		},
	}
	cmd.Flags().StringVar(&outputRoot, "output-root", "network-data", "Directory containing raw collections")
	return cmd
}

func newGenerateCmd() *cobra.Command {
	var outputRoot string
	var publish bool
	cmd := &cobra.Command{
		Use:   "generate [RUN]",
		Short: "Generate JSON from an existing raw collection",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := filepath.Abs(outputRoot)
			if err != nil {
				return err
			}
			var run string
			if len(args) == 1 {
				run, err = filepath.Abs(args[0])
			} else {
				run, err = generator.LatestRun(root)
			}
			if err != nil {
				return err
			}
			snapshot, err := generator.Generate(run, publish)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), snapshot)
			return nil
		},
	}
	cmd.Flags().StringVar(&outputRoot, "output-root", "network-data", "Directory containing raw collections")
	cmd.Flags().BoolVar(&publish, "publish", false, "Also replace latest.json")
	return cmd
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
