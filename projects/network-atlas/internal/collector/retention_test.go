package collector

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

const prunedCapture = "metadata.txt"

// runFolder makes a run directory, marked as made at a time unless it is zero.
func runFolder(t *testing.T, root, name string, made time.Time) string {
	t.Helper()
	directory := filepath.Join(root, name)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, prunedCapture), []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !made.IsZero() {
		if err := markRun(directory, made); err != nil {
			t.Fatal(err)
		}
	}
	return directory
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func TestPruneDeletesOnlyOldMarkedRuns(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	old, recent := now.Add(-RawRetention-time.Hour), now.Add(-time.Hour)
	root := t.TempDir()
	outside := t.TempDir()
	runFolder(t, outside, "20261201-000000", old)

	tests := []struct {
		name string
		make func(t *testing.T) string
		gone bool
	}{
		{"old unmarked run", func(t *testing.T) string { return runFolder(t, root, "20261202-204353", time.Time{}) }, false},
		{"old marked run", func(t *testing.T) string { return runFolder(t, root, "20261210-120000", old) }, true},
		{"old marked run with a suffix", func(t *testing.T) string { return runFolder(t, root, "20261210-120000-1", old) }, true},
		{"recent marked run", func(t *testing.T) string { return runFolder(t, root, "20261230-110000", recent) }, false},
		{"marked directory of another name", func(t *testing.T) string { return runFolder(t, root, "keep", old) }, false},
		{"unreadable marker", func(t *testing.T) string {
			directory := runFolder(t, root, "20261211-000000", time.Time{})
			if err := os.WriteFile(filepath.Join(directory, runMarkerFile), []byte("whenever"), 0o600); err != nil {
				t.Fatal(err)
			}
			return directory
		}, false},
		{"symlink to a marked run elsewhere", func(t *testing.T) string {
			link := filepath.Join(root, "20261212-000000")
			if err := os.Symlink(filepath.Join(outside, "20261201-000000"), link); err != nil {
				t.Fatal(err)
			}
			return link
		}, false},
		{"symlinked marker", func(t *testing.T) string {
			directory := runFolder(t, root, "20261213-000000", time.Time{})
			source := filepath.Join(outside, "20261201-000000", runMarkerFile)
			if err := os.Symlink(source, filepath.Join(directory, runMarkerFile)); err != nil {
				t.Fatal(err)
			}
			return directory
		}, false},
	}
	paths := make([]string, len(tests))
	for index, test := range tests {
		paths[index] = test.make(t)
	}
	// A link inside a run that goes is removed, and what it names stays.
	kept := filepath.Join(outside, "kept")
	if err := os.WriteFile(kept, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(kept, filepath.Join(paths[1], "link")); err != nil {
		t.Fatal(err)
	}

	removed, err := Prune(root, now.Add(-RawRetention))
	if err != nil {
		t.Fatal(err)
	}
	equalLists(t, "removed", removed, []string{"20261210-120000", "20261210-120000-1"})
	for index, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			equal(t, "gone", !exists(paths[index]), test.gone)
		})
	}
	equal(t, "target of the link inside", exists(kept), true)
	equal(t, "run outside", exists(filepath.Join(outside, "20261201-000000", prunedCapture)), true)
}

func TestPruneWithoutADataRoot(t *testing.T) {
	if removed, err := Prune(filepath.Join(t.TempDir(), "none"), time.Now()); err != nil || removed != nil {
		t.Errorf("Prune() = %v, %v", removed, err)
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Prune(file, time.Now()); err == nil {
		t.Error("a file was taken for a data root")
	}
}

func TestNewRunDirectoriesAreMarked(t *testing.T) {
	result := mustRun(t, newTestRunner(t, &fakeTools{}), request(sweep, home))
	equal(t, "marked", Marked(result.Directory), true)
	equal(t, "unmarked", Marked(t.TempDir()), false)
}
