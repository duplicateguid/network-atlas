package tls

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type TrustResult struct {
	LinuxTrusted   bool
	WindowsTrusted bool
	Errors         []string
}

var (
	lookPathFn  = exec.LookPath
	runAptFn    = runAptImpl
	runTrustCmd = func(env []string, name string, args ...string) error {
		cmd := exec.Command(name, args...)
		cmd.Env = env
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}
)

type BootstrapResult struct {
	Paths           *CertPaths
	Trust           *TrustResult
	MkcertInstalled bool
	UsedMkcert      bool
}

func Bootstrap(certDir string) (*BootstrapResult, error) {
	result := &BootstrapResult{}
	_, installed, err := EnsureMkcert()
	if err == nil {
		result.UsedMkcert = true
		result.MkcertInstalled = installed
	}
	var paths *CertPaths
	if result.UsedMkcert {
		if _, statErr := os.Stat(filepath.Join(certDir, "rootCA.pem")); os.IsNotExist(statErr) {
			if _, serverErr := os.Stat(filepath.Join(certDir, "server.pem")); serverErr == nil {
				paths, err = Regenerate(certDir)
			}
		}
	}
	if paths == nil {
		paths, err = EnsureCerts(certDir)
	}
	if err != nil {
		return result, fmt.Errorf("generating certificates: %w", err)
	}
	result.Paths = paths
	result.Trust = InstallCATrust(certDir)
	return result, nil
}

func EnsureMkcert() (string, bool, error) {
	if path, err := lookPathFn(mkcertBinary); err == nil {
		if _, err := lookPathFn("certutil"); err != nil {
			_ = runAptFn("libnss3-tools")
		}
		return path, false, nil
	}
	if err := runAptFn("mkcert", "libnss3-tools"); err != nil {
		return "", false, err
	}
	path, err := lookPathFn(mkcertBinary)
	if err != nil {
		return "", true, err
	}
	return path, true, nil
}

func runAptImpl(packages ...string) error {
	if _, err := exec.LookPath("apt-get"); err != nil {
		return fmt.Errorf("no supported package manager found; install %s manually", strings.Join(packages, " "))
	}
	args := append([]string{"apt-get", "install", "-y"}, packages...)
	cmd := exec.Command("sudo", args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func InstallCATrust(certDir string) *TrustResult {
	if path, err := lookMkcertFn(mkcertBinary); err == nil {
		result := &TrustResult{}
		if err := runTrustCmd(append(os.Environ(), "CAROOT="+certDir), path, "-install"); err != nil {
			result.Errors = append(result.Errors, "mkcert -install: "+err.Error())
			return result
		}
		result.LinuxTrusted = true
		if IsWSL() {
			result.WindowsTrusted = installWSLWindowsTrust(filepath.Join(certDir, "rootCA.pem"), result)
		}
		return result
	}
	return installCATrustFallback(filepath.Join(certDir, "ca.pem"))
}

func IsWSL() bool { return isWSL() }
