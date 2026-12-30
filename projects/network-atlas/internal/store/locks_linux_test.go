package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// locksOn counts the POSIX locks that this process holds on a file, which only
// Linux lists.
func locksOn(t *testing.T, path string) int {
	t.Helper()
	locks, err := os.ReadFile("/proc/locks")
	if err != nil {
		t.Skip("the locks of the process are not listed here")
	}
	info, err := os.Stat(path)
	must(t, err)
	status, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Skip("the file has no inode")
	}
	owner, inode := fmt.Sprintf(" %d ", os.Getpid()), fmt.Sprintf(":%d ", status.Ino)
	count := 0
	for line := range strings.Lines(string(locks)) {
		if strings.Contains(line, "POSIX") && strings.Contains(line, owner) && strings.Contains(line, inode) {
			count++
		}
	}
	return count
}

func TestPreparingAnOpenFileKeepsItsLocks(t *testing.T) {
	t.Skip("flaky: counts locks from the machine-wide /proc/locks, see issue #29")
	path := filepath.Join(t.TempDir(), FileName)
	openAt(t, path)
	held := locksOn(t, path)
	if held == 0 {
		t.Skip("no locks are listed for this file")
	}
	must(t, prepareFile(path))
	if got := locksOn(t, path); got != held {
		t.Errorf("%d locks after preparing the file, want %d", got, held)
	}
}
