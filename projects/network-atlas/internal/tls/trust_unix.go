//go:build !windows

package tls

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var sudoWriteFile = func(path string, data []byte) error {
	cmd := exec.Command("sudo", "tee", path)
	cmd.Stdin = strings.NewReader(string(data))
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func installCATrustFallback(caCertPath string) *TrustResult {
	result := &TrustResult{}
	data, err := os.ReadFile(caCertPath)
	if err != nil {
		result.Errors = append(result.Errors, "read CA cert: "+err.Error())
		return result
	}
	result.LinuxTrusted = installLinuxTrust(data, result)
	if isWSL() {
		result.WindowsTrusted = installWSLWindowsTrust(caCertPath, result)
	}
	return result
}

func installLinuxTrust(data []byte, result *TrustResult) bool {
	stores := []struct{ directory, name, command string }{
		{"/usr/local/share/ca-certificates", "network-atlas-dev-ca.crt", "update-ca-certificates"},
		{"/etc/pki/ca-trust/source/anchors", "network-atlas-dev-ca.pem", "update-ca-trust"},
	}
	for _, store := range stores {
		if _, err := os.Stat(store.directory); err != nil {
			continue
		}
		if err := sudoWriteFile(filepath.Join(store.directory, store.name), data); err != nil {
			result.Errors = append(result.Errors, err.Error())
			return false
		}
		if err := runTrustCmd(os.Environ(), "sudo", store.command); err != nil {
			result.Errors = append(result.Errors, err.Error())
			return false
		}
		return true
	}
	result.Errors = append(result.Errors, "no supported trust store directory found")
	return false
}

func installWSLWindowsTrust(caCertPath string, result *TrustResult) bool {
	certutil := "/mnt/c/Windows/System32/certutil.exe"
	if _, err := os.Stat(certutil); err != nil {
		result.Errors = append(result.Errors, "certutil.exe not found in WSL")
		return false
	}
	if err := exec.Command(certutil, "-addstore", "Root", caCertPath).Run(); err != nil {
		result.Errors = append(result.Errors, "Windows certutil: "+err.Error())
		return false
	}
	return true
}

func isWSL() bool {
	data, err := os.ReadFile("/proc/version")
	if err != nil {
		return false
	}
	value := strings.ToLower(string(data))
	return strings.Contains(value, "microsoft") || strings.Contains(value, "wsl")
}
