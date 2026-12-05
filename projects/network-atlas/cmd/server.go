package cmd

import (
	"fmt"
	"io"
	"path/filepath"

	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/config"
	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/daemon"
	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/hostsetup"
	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/server"
	localtls "github.com/duplicateguid/network-atlas/projects/network-atlas/internal/tls"
	"github.com/spf13/cobra"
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

func runDaemonForeground(cmd *cobra.Command, port int) error {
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

func runServer(cmd *cobra.Command, cfg *config.Config, dataRoot string, log io.Writer, daemonMode ...bool) error {
	bareHostname := ""
	if len(daemonMode) > 0 && daemonMode[0] {
		bareHostname = hostsetup.Hostname
	}
	return server.Serve(cmd.Context(), server.Options{
		DataRoot: dataRoot, ListenAddress: cfg.ListenAddress, Port: cfg.ServerPort, Version: Version,
		TLSEnabled: cfg.TLS.ResolveEnabled(localtls.IsWSL()), TLSDir: config.TLSDir(),
		CertFile: cfg.TLS.CertFile, KeyFile: cfg.TLS.KeyFile, BareHostname: bareHostname, BarePort: cfg.BarePort, Log: log,
	})
}
