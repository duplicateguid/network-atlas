package collector

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// RawRetention is how long the raw captures of a run are kept.
const RawRetention = 7 * 24 * time.Hour

// runMarkerFile marks a run directory as one that this collector made. Only a
// marked directory is ever deleted, so that runs that were made otherwise, such
// as by an earlier release, stay until the user removes them.
const runMarkerFile = ".network-atlas-run"

var runDirectoryName = regexp.MustCompile(`^\d{8}-\d{6}(-\d+)?$`)

// markRun records that the collector made a run directory, and when.
func markRun(directory string, at time.Time) error {
	return os.WriteFile(filepath.Join(directory, runMarkerFile), []byte(formatTime(at)+"\n"), fileMode)
}

// Marked reports whether a directory is a run that the collector made.
func Marked(directory string) bool {
	info, err := os.Lstat(filepath.Join(directory, runMarkerFile))
	return err == nil && info.Mode().IsRegular()
}

// Prune deletes the run directories below root that this collector made before
// cutoff, and returns their names. It deletes nothing else: not a directory
// without the marker of a run, not a symlink, and nothing outside root. A root
// that does not exist holds no runs.
func Prune(root string, cutoff time.Time) ([]string, error) {
	directory, err := os.OpenRoot(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open the data root: %w", err)
	}
	defer func() { _ = directory.Close() }()
	entries, err := fs.ReadDir(directory.FS(), ".")
	if err != nil {
		return nil, fmt.Errorf("list the data root: %w", err)
	}
	var removed []string
	var failures []error
	for _, entry := range entries {
		// A symlink is not a directory here, whatever it points to.
		if !entry.IsDir() || !runDirectoryName.MatchString(entry.Name()) {
			continue
		}
		made, marked := madeAt(directory, entry.Name())
		if !marked || !made.Before(cutoff) {
			continue
		}
		if err := directory.RemoveAll(entry.Name()); err != nil {
			failures = append(failures, fmt.Errorf("delete the run %s: %w", entry.Name(), err))
			continue
		}
		removed = append(removed, entry.Name())
	}
	return removed, errors.Join(failures...)
}

// madeAt reads when a run was made from its marker. It reports false for a run
// without a marker that can be read.
func madeAt(directory *os.Root, run string) (time.Time, bool) {
	marker := path.Join(run, runMarkerFile)
	info, err := directory.Lstat(marker)
	if err != nil || !info.Mode().IsRegular() {
		return time.Time{}, false
	}
	data, err := directory.ReadFile(marker)
	if err != nil {
		return time.Time{}, false
	}
	made, err := time.Parse(time.RFC3339, strings.TrimSpace(string(data)))
	return made, err == nil
}
