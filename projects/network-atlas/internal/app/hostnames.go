package app

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"strings"

	"udit.ca/network-atlas/internal/server"
	localtls "udit.ca/network-atlas/internal/tls"
)

const (
	localSuffix     = ".local"
	certificateType = "CERTIFICATE"
)

// hostnames are further names that a request may be made to: the mDNS name of
// this machine, and the names that the certificate is for.
func hostnames(options server.Options) []string {
	var result []string
	if name, err := os.Hostname(); err == nil {
		short, _, _ := strings.Cut(name, ".")
		result = append(result, short, short+localSuffix)
	}
	if !options.TLSEnabled {
		return result
	}
	certificate := options.CertFile
	if certificate == "" {
		certificate = localtls.Paths(options.TLSDir).ServerCert
	}
	return append(result, certificateNames(certificate)...)
}

// certificateNames are the names and addresses of the first certificate in a
// file, and none when it cannot be read.
func certificateNames(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	for {
		block, rest := pem.Decode(data)
		if block == nil {
			return nil
		}
		if block.Type != certificateType {
			data = rest
			continue
		}
		certificate, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil
		}
		names := certificate.DNSNames
		for _, address := range certificate.IPAddresses {
			names = append(names, address.String())
		}
		return names
	}
}
