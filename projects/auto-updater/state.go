package autoupdater

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// stateFilePath resolves the full path to the update-state file.
func (u *Updater) stateFilePath() string {
	return filepath.Join(u.StateDirFn(), "update-state")
}

// readState reads the update-state file and returns its values.
// On any error (missing file, parse failure) it returns safe defaults:
// auto-update defaults to true, lastCheck defaults to zero time.
func (u *Updater) readState() (autoUpdate bool, lastCheck time.Time) {
	autoUpdate = true

	f, err := os.Open(u.stateFilePath())
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		k, v, ok := strings.Cut(scanner.Text(), "=")
		if !ok {
			continue
		}
		switch k {
		case "auto-update":
			autoUpdate = v != "false"
		case "last-update-check":
			if t, parseErr := time.Parse(time.RFC3339, v); parseErr == nil {
				lastCheck = t
			}
		}
	}
	return
}

// writeLastCheck reads the current state, updates last-update-check, and
// writes the file back. Creates the config directory if needed.
func (u *Updater) writeLastCheck(t time.Time) error {
	dir := u.StateDirFn()
	if err := u.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("creating config dir: %w", err)
	}

	autoUpdate, _ := u.readState()

	path := u.stateFilePath()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("opening state file: %w", err)
	}

	autoStr := "true"
	if !autoUpdate {
		autoStr = "false"
	}

	_, writeErr := fmt.Fprintf(f, "auto-update=%s\nlast-update-check=%s\n",
		autoStr, t.Format(time.RFC3339))
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

// AutoUpdateEnabled returns whether auto-update is enabled in the state file.
func (u *Updater) AutoUpdateEnabled() bool {
	enabled, _ := u.readState()
	return enabled
}

// LastUpdateCheck returns the last time an update check was performed.
func (u *Updater) LastUpdateCheck() time.Time {
	_, lastCheck := u.readState()
	return lastCheck
}

// SetLastUpdateCheck persists the given time as the last update check timestamp.
func (u *Updater) SetLastUpdateCheck(t time.Time) {
	_ = u.writeLastCheck(t)
}
