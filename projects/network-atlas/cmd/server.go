package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/spf13/cobra"
	"udit.ca/network-atlas/internal/app"
	"udit.ca/network-atlas/internal/config"
	"udit.ca/network-atlas/internal/daemon"
	"udit.ca/network-atlas/internal/hostsetup"
	"udit.ca/network-atlas/internal/server"
	localtls "udit.ca/network-atlas/internal/tls"
)

func newServeCmd() *cobra.Command {
	var root, bind string
	var port int
	cmd := &cobra.Command{Use: "serve", Short: "Serve the network map in the foreground", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		dataRoot := filepath.Join(root, "network-data")
		if cmd.Flags().Changed("port") {
			cfg.ServerPort = port
		}
		if cmd.Flags().Changed("bind") {
			cfg.ListenAddress = bind
		}
		return runServer(cmd, cfg, dataRoot, cmd.OutOrStdout())
	}}
	cmd.Flags().StringVar(&root, "root", ".", "Project root containing network-data")
	cmd.Flags().StringVar(&bind, "bind", "127.0.0.1", "Address to bind")
	cmd.Flags().IntVar(&port, "port", 8000, "Port to bind")
	return cmd
}

// addUserBin adds ~/.local/bin to PATH. The unit of the daemon sets no PATH
// with it, and the agent CLIs are usually installed there.
func addUserBin() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	bin := filepath.Join(home, ".local", "bin")
	path := os.Getenv("PATH")
	if slices.Contains(filepath.SplitList(path), bin) {
		return nil
	}
	if path != "" {
		path += string(os.PathListSeparator)
	}
	return os.Setenv("PATH", path+bin)
}

func runDaemonForeground(cmd *cobra.Command, port int) error {
	if err := addUserBin(); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "Could not add ~/.local/bin to PATH: %v\n", err)
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if port != 0 {
		cfg.ServerPort = port
	}
	dataRoot, err := cfg.AbsoluteDataRoot()
	if err != nil {
		return err
	}
	writer, err := daemon.NewRotatingWriter(daemon.LogPath())
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "Could not open log file: %v\n", err)
		return runServer(cmd, cfg, dataRoot, cmd.OutOrStdout(), true)
	}
	defer writer.Close()
	return runServer(cmd, cfg, dataRoot, io.MultiWriter(cmd.OutOrStdout(), writer), true)
}

// runServer runs everything over a data root until the context of cmd ends.
func runServer(
	cmd *cobra.Command, cfg *config.Config, dataRoot string, log io.Writer, daemonMode ...bool,
) (err error) {
	bareHostname := ""
	if len(daemonMode) > 0 && daemonMode[0] {
		bareHostname = hostsetup.Hostname
	}
	root, err := filepath.Abs(dataRoot)
	if err != nil {
		return err
	}
	// A context that has ended stops Serve, not the opening of the store.
	opened, err := app.Open(context.WithoutCancel(cmd.Context()), app.Options{DataRoot: root, Log: log})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, opened.Close()) }()
	return opened.Serve(cmd.Context(), server.Options{
		DataRoot: root, ListenAddress: cfg.ListenAddress, Port: cfg.ServerPort, Version: Version,
		TLSEnabled: cfg.TLS.ResolveEnabled(localtls.IsWSL()), TLSDir: config.TLSDir(),
		CertFile: cfg.TLS.CertFile, KeyFile: cfg.TLS.KeyFile, BareHostname: bareHostname, BarePort: cfg.BarePort, Log: log,
	})
}
