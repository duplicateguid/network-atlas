//go:build !windows

package autoupdater

import (
	"os"
	"syscall"
)

// Reexec replaces the current process with a new instance of the given
// executable, preserving the original command-line arguments and environment.
func Reexec(executable string) error {
	return syscall.Exec(executable, os.Args, os.Environ())
}
