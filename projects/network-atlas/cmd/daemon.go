package cmd

import (
	"fmt"
	"io"
	"net"

	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/config"
	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/daemon"
	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/health"
	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/hostsetup"
	localtls "github.com/duplicateguid/network-atlas/projects/network-atlas/internal/tls"
	"github.com/spf13/cobra"
)

var (
	daemonInstall = daemon.Install
	daemonStart   = daemon.Start
	daemonStop    = daemon.Stop
	daemonRestart = daemon.Restart
	daemonStatus  = daemon.Status
	daemonRemove  = daemon.Remove
	daemonLogs    = daemon.Logs
	daemonLinger  = daemon.EnableLinger
	tlsBootstrap  = localtls.Bootstrap
	tlsRegenerate = localtls.Regenerate
	hostEnsure    = hostsetup.EnsureHostsEntry
	barePortFn    = randomBarePort
)

func newDaemonCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "daemon", Short: "Manage the Network Atlas background service"}
	cmd.AddCommand(newDaemonInstallCmd())
	for _, action := range []string{"start", "stop", "restart", "status"} {
		cmd.AddCommand(newDaemonActionCmd(action))
	}
	var follow bool
	var lines int
	logs := &cobra.Command{Use: "logs", Short: "View service logs", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		return daemonLogs(cmd.OutOrStdout(), lines, follow)
	}}
	logs.Flags().BoolVarP(&follow, "follow", "f", false, "Follow log output")
	logs.Flags().IntVarP(&lines, "lines", "n", 50, "Number of lines to show")
	cmd.AddCommand(logs)
	cmd.AddCommand(&cobra.Command{Use: "remove", Short: "Stop and remove the user service", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		if err := daemonRemove(); err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), "Network Atlas service removed.")
		return nil
	}})
	var port int
	foreground := &cobra.Command{Use: "foreground", Short: "Run the service in the foreground", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		return runDaemonForeground(cmd, port)
	}}
	foreground.Flags().IntVarP(&port, "port", "p", 0, "Override the configured port")
	cmd.AddCommand(foreground)
	return cmd
}

func newDaemonInstallCmd() *cobra.Command {
	var root string
	var port int
	cmd := &cobra.Command{Use: "install", Short: "Install, enable, and start the systemd user service", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		if port != 0 {
			cfg.ServerPort = port
		}
		if cfg.BarePort == 0 {
			cfg.BarePort, err = barePortFn(cfg.ServerPort)
			if err != nil {
				return fmt.Errorf("selecting hostname port: %w", err)
			}
		}
		if err := config.Save(cfg); err != nil {
			return err
		}
		if err := hostEnsure(); err != nil {
			return err
		}
		if cfg.TLS.ResolveEnabled(localtls.IsWSL()) {
			result, err := tlsBootstrap(config.TLSDir())
			if err != nil {
				fmt.Fprintf(cmd.ErrOrStderr(), "TLS setup warning: %v\n", err)
			} else {
				printTrustResult(cmd.ErrOrStderr(), result)
			}
		}
		if err := daemonInstall(root); err != nil {
			return err
		}
		cfg, err = config.Load()
		if err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Network Atlas is active at %s\n", health.DisplayURL(cfg))
		fmt.Fprintf(cmd.OutOrStdout(), "Logs: %s\n", daemon.LogPath())
		if daemonLinger() {
			fmt.Fprintln(cmd.OutOrStdout(), "Login lingering enabled.")
		} else {
			fmt.Fprintln(cmd.ErrOrStderr(), "Could not enable lingering; the service may stop at logout.")
		}
		return nil
	}}
	cmd.Flags().StringVar(&root, "root", ".", "Project root containing network-data")
	cmd.Flags().IntVarP(&port, "port", "p", 0, "Port to serve on (default 8000)")
	return cmd
}

func newDaemonActionCmd(action string) *cobra.Command {
	return &cobra.Command{Use: action, Short: action + " the Network Atlas service", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		switch action {
		case "start":
			if err := daemonStart(); err != nil {
				return err
			}
		case "stop":
			if err := daemonStop(); err != nil {
				return err
			}
		case "restart":
			if err := daemonRestart(); err != nil {
				return err
			}
		case "status":
			return daemonStatus(cmd.OutOrStdout())
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Network Atlas service %s complete.\n", action)
		return nil
	}}
}

func newLifecycleCmd(action string) *cobra.Command {
	cmd := newDaemonActionCmd(action)
	cmd.Short = "Compatibility alias for daemon " + action
	cmd.Flags().String("root", ".", "Ignored; daemon configuration supplies the data root")
	_ = cmd.Flags().MarkHidden("root")
	return cmd
}

func randomBarePort(serverPort int) (int, error) {
	for {
		listener, err := net.Listen("tcp", net.JoinHostPort(hostsetup.LoopbackAddress, "0"))
		if err != nil {
			return 0, err
		}
		port := listener.Addr().(*net.TCPAddr).Port
		if err := listener.Close(); err != nil {
			return 0, err
		}
		if port != serverPort {
			return port, nil
		}
	}
}

func printTrustResult(out io.Writer, result *localtls.BootstrapResult) {
	if result == nil || result.Trust == nil {
		return
	}
	if result.Trust.LinuxTrusted {
		fmt.Fprintln(out, "Local CA installed in the Linux trust store.")
	}
	if result.Trust.WindowsTrusted {
		fmt.Fprintln(out, "Local CA installed in the Windows trust store.")
	}
	for _, message := range result.Trust.Errors {
		fmt.Fprintf(out, "TLS trust warning: %s\n", message)
	}
}
