package server

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

// runDirectory matches the names the collector gives its run directories.
var runDirectory = regexp.MustCompile(`^\d{8}-\d{6}(-\d+)?$`)

// rawCaptureBytes is the size of the raw captures kept in the run directories
// of the data root. What cannot be read, such as a run being pruned, counts as
// nothing.
func rawCaptureBytes(dataRoot string) int64 {
	entries, err := os.ReadDir(dataRoot)
	if err != nil {
		return 0
	}
	var total int64
	for _, entry := range entries {
		if entry.IsDir() && runDirectory.MatchString(entry.Name()) {
			total += directoryBytes(filepath.Join(dataRoot, entry.Name()))
		}
	}
	return total
}

func directoryBytes(path string) int64 {
	var total int64
	_ = filepath.WalkDir(path, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return nil
		}
		if info, infoErr := entry.Info(); infoErr == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}
