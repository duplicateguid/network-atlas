package tls

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	cryptotls "crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const (
	mkcertBinary = "mkcert"
	localhostDNS = "localhost"
)

var (
	lookMkcertFn = exec.LookPath
	runMkcertFn  = func(env []string, name string, args ...string) error {
		cmd := exec.Command(name, args...)
		cmd.Env = env
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}
	clockNow = time.Now
)

type CertPaths struct {
	CACert     string
	CAKey      string
	ServerCert string
	ServerKey  string
}

func Paths(certDir string) *CertPaths {
	return &CertPaths{
		CACert: filepath.Join(certDir, "ca.pem"), CAKey: filepath.Join(certDir, "ca-key.pem"),
		ServerCert: filepath.Join(certDir, "server.pem"), ServerKey: filepath.Join(certDir, "server-key.pem"),
	}
}

func EnsureCerts(certDir string) (*CertPaths, error) {
	if err := os.MkdirAll(certDir, 0o755); err != nil {
		return nil, err
	}
	paths := Paths(certDir)
	if certsExist(paths) && !needsRenewal(paths.ServerCert) {
		return paths, nil
	}
	if mkcertPath, err := lookMkcertFn(mkcertBinary); err == nil {
		return paths, generateWithMkcert(mkcertPath, paths, certDir)
	}
	return paths, generateWithGoCrypto(paths)
}

func Regenerate(certDir string) (*CertPaths, error) {
	paths := Paths(certDir)
	for _, path := range []string{paths.CACert, paths.CAKey, paths.ServerCert, paths.ServerKey} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}
	return EnsureCerts(certDir)
}

func ExportCA(certDir, destination string) error {
	data, err := os.ReadFile(filepath.Join(certDir, "ca.pem"))
	if err != nil {
		return err
	}
	return os.WriteFile(destination, data, 0o644)
}

func HTTPClient(certDir string) (*http.Client, error) {
	data, err := os.ReadFile(filepath.Join(certDir, "ca.pem"))
	if err != nil {
		return nil, fmt.Errorf("reading local CA: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(data) {
		return nil, fmt.Errorf("local CA contains no certificates")
	}
	return &http.Client{Transport: &http.Transport{TLSClientConfig: &cryptotls.Config{
		RootCAs: roots, MinVersion: cryptotls.VersionTLS12,
	}}, Timeout: 2 * time.Second}, nil
}

func certsExist(paths *CertPaths) bool {
	for _, path := range []string{paths.CACert, paths.CAKey, paths.ServerCert, paths.ServerKey} {
		if _, err := os.Stat(path); err != nil {
			return false
		}
	}
	return true
}

func needsRenewal(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return true
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return true
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	return err != nil || clockNow().Add(30*24*time.Hour).After(cert.NotAfter)
}

func generateWithMkcert(mkcertPath string, paths *CertPaths, certDir string) error {
	hostname, _ := os.Hostname()
	args := []string{"-cert-file", paths.ServerCert, "-key-file", paths.ServerKey, localhostDNS, "network-atlas", "127.0.0.1", "::1"}
	if hostname != "" {
		args = append(args, hostname)
	}
	if err := runMkcertFn(append(os.Environ(), "CAROOT="+certDir), mkcertPath, args...); err != nil {
		return err
	}
	if err := os.Chmod(paths.ServerKey, 0o600); err != nil {
		return err
	}
	return copyCAFiles(filepath.Join(certDir, "rootCA.pem"), filepath.Join(certDir, "rootCA-key.pem"), paths)
}

func copyCAFiles(sourceCert, sourceKey string, paths *CertPaths) error {
	for _, item := range []struct {
		source, destination string
		mode                os.FileMode
	}{
		{sourceCert, paths.CACert, 0o644}, {sourceKey, paths.CAKey, 0o600},
	} {
		if item.source == item.destination {
			continue
		}
		data, err := os.ReadFile(item.source)
		if err != nil {
			return err
		}
		if err := os.WriteFile(item.destination, data, item.mode); err != nil {
			return err
		}
	}
	return nil
}

func generateWithGoCrypto(paths *CertPaths) error {
	caKey, caCert, err := generateCA(paths)
	if err != nil {
		return err
	}
	serverKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	hostname, _ := os.Hostname()
	sans := []string{localhostDNS, "network-atlas"}
	if hostname != "" {
		sans = append(sans, hostname)
	}
	template := &x509.Certificate{
		SerialNumber: newSerial(), Subject: pkix.Name{Organization: []string{"Network Atlas"}, CommonName: localhostDNS},
		DNSNames: sans, IPAddresses: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		NotBefore: clockNow().Add(-time.Minute), NotAfter: clockNow().Add(365 * 24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, caCert, &serverKey.PublicKey, caKey)
	if err != nil {
		return err
	}
	if err := writePEM(paths.ServerCert, "CERTIFICATE", der, 0o644); err != nil {
		return err
	}
	keyDER, err := x509.MarshalECPrivateKey(serverKey)
	if err != nil {
		return err
	}
	return writePEM(paths.ServerKey, "EC PRIVATE KEY", keyDER, 0o600)
}

func generateCA(paths *CertPaths) (*ecdsa.PrivateKey, *x509.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	template := &x509.Certificate{
		SerialNumber: newSerial(), Subject: pkix.Name{Organization: []string{"Network Atlas Dev CA"}, CommonName: "Network Atlas Development CA"},
		NotBefore: clockNow().Add(-time.Minute), NotAfter: clockNow().Add(10 * 365 * 24 * time.Hour),
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign, BasicConstraintsValid: true, IsCA: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	if err := writePEM(paths.CACert, "CERTIFICATE", der, 0o644); err != nil {
		return nil, nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	if err := writePEM(paths.CAKey, "EC PRIVATE KEY", keyDER, 0o600); err != nil {
		return nil, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	return key, cert, err
}

func writePEM(path, blockType string, data []byte, mode os.FileMode) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if err := pem.Encode(file, &pem.Block{Type: blockType, Bytes: data}); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func newSerial() *big.Int {
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	return serial
}
