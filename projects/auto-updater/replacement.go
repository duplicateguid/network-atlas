package autoupdater

import (
	"fmt"
	"os"
)

// replaceWithBackup handles Windows' prohibition on overwriting a running
// executable. The fixed backup slot bounds deferred cleanup to one old binary.
// Kept platform-neutral so failure/rollback paths can be tested on any host.
func (u *Updater) replaceWithBackup(staged, dst string) error {
	lockPath := dst + ".cli-update-lock"
	lock, err := os.OpenFile(lockPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("acquiring update lock %s (another update or interrupted update): %w", lockPath, err)
	}
	defer func() { _ = os.Remove(lockPath) }()
	if err := lock.Close(); err != nil {
		return fmt.Errorf("closing update lock: %w", err)
	}

	backup := dst + ".cli-update-old"
	// Never discard a recovery copy if a prior rollback left dst missing.
	if _, err := os.Stat(dst); err != nil {
		return fmt.Errorf("checking installed binary (preserving %s): %w", backup, err)
	}
	if err := u.removeUpdateBackup(backup); err != nil {
		return fmt.Errorf("clearing previous update backup %s; close older CLI processes and retry: %w", backup, err)
	}
	if err := u.RenameFile(dst, backup); err != nil {
		return fmt.Errorf("moving installed binary aside: %w", err)
	}
	if err := u.RenameFile(staged, dst); err != nil {
		if rollbackErr := u.RenameFile(backup, dst); rollbackErr != nil {
			return fmt.Errorf("installing staged binary: %w; rollback failed: %w; original binary preserved at %s", err, rollbackErr, backup)
		}
		return fmt.Errorf("installing staged binary (original restored): %w", err)
	}
	// Windows cannot delete the still-running old binary, so during a quiet
	// automatic update this expected, self-healing leftover is not reported.
	if err := u.removeUpdateBackup(backup); err != nil && !u.quiet {
		_, _ = fmt.Fprintf(os.Stderr, "%s: old binary retained at %s; cleanup will retry on the next update: %v\n", u.BinaryName, backup, err)
	}
	return nil
}

// removeUpdateBackup only removes the reserved regular file, never a directory
// tree or a link. A locked Windows binary is retried at the next installation.
func (u *Updater) removeUpdateBackup(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("not a regular update backup: %s", path)
	}
	return u.RemoveFile(path)
}
