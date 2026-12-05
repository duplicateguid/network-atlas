//go:build windows

package tls

import "os/exec"

func installCATrustFallback(caCertPath string) *TrustResult {
	result := &TrustResult{}
	if err := exec.Command("certutil", "-addstore", "Root", caCertPath).Run(); err != nil {
		result.Errors = append(result.Errors, err.Error())
		return result
	}
	result.WindowsTrusted = true
	return result
}

func installWSLWindowsTrust(string, *TrustResult) bool { return false }
func isWSL() bool                                      { return false }
