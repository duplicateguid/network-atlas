package cmd

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"

	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/config"
	localtls "github.com/duplicateguid/network-atlas/projects/network-atlas/internal/tls"
	"github.com/spf13/cobra"
)

func newTLSCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "tls", Short: "Manage local HTTPS certificates"}
	cmd.AddCommand(&cobra.Command{Use: "status", Short: "Show TLS configuration and certificate status", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		enabled := cfg.TLS.ResolveEnabled(localtls.IsWSL())
		fmt.Fprintf(cmd.OutOrStdout(), "TLS enabled: %t\nCertificate directory: %s\n", enabled, config.TLSDir())
		data, err := os.ReadFile(config.TLSDir() + "/server.pem")
		if os.IsNotExist(err) {
			fmt.Fprintln(cmd.OutOrStdout(), "Certificate: not generated")
			return nil
		}
		if err != nil {
			return err
		}
		block, _ := pem.Decode(data)
		if block == nil {
			return fmt.Errorf("invalid server certificate")
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Certificate expires: %s\nDNS names: %v\nIP addresses: %v\n", cert.NotAfter.Format("2006-01-02 15:04:05 MST"), cert.DNSNames, cert.IPAddresses)
		return nil
	}})
	for _, action := range []string{"trust", "regenerate"} {
		cmd.AddCommand(&cobra.Command{Use: action, Short: action + " local certificates", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
			if action == "regenerate" {
				paths, err := tlsRegenerate(config.TLSDir())
				if err == nil {
					fmt.Fprintf(cmd.OutOrStdout(), "Certificates regenerated in %s\nRun 'network-atlas tls trust' to update browser trust.\n", paths.ServerCert)
				}
				return err
			}
			result, err := tlsBootstrap(config.TLSDir())
			printTrustResult(cmd.OutOrStdout(), result)
			return err
		}})
	}
	cmd.AddCommand(&cobra.Command{Use: "export-ca [PATH]", Short: "Export the local CA certificate", Args: cobra.MaximumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			data, err := os.ReadFile(config.TLSDir() + "/ca.pem")
			if err != nil {
				return err
			}
			_, err = cmd.OutOrStdout().Write(data)
			return err
		}
		if err := localtls.ExportCA(config.TLSDir(), args[0]); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Exported CA to %s\n", args[0])
		return nil
	}})
	return cmd
}
