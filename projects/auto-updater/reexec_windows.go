//go:build windows

package autoupdater

import (
	"os"
	"os/exec"
)

// Reexec spawns a new instance of the given executable with the original
// command-line arguments and waits for it to finish, then exits with its
// exit code. On Windows syscall.Exec is not available.
func Reexec(executable string) error {
	cmd := exec.Command(executable, os.Args[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			os.Exit(exitErr.ExitCode())
		}
		return err
	}
	os.Exit(0)
	return nil // unreachable
}
