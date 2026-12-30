package collector

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	captureExtension = ".txt"
	runNameLayout    = "20060102-150405"

	directoryMode = 0o755
	fileMode      = 0o644
)

// newRunDirectory makes a directory named after a time, with a suffix when
// another run took the name.
func newRunDirectory(root string, at time.Time) (string, error) {
	if err := os.MkdirAll(root, directoryMode); err != nil {
		return "", err
	}
	base := filepath.Join(root, at.Format(runNameLayout))
	directory := base
	for suffix := 1; ; suffix++ {
		err := os.Mkdir(directory, directoryMode)
		if err == nil {
			return directory, markRun(directory, at)
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
		directory = fmt.Sprintf("%s-%d", base, suffix)
	}
}

func writeCapture(directory, name, content string) error {
	return os.WriteFile(filepath.Join(directory, name+captureExtension), []byte(content), fileMode)
}

func unavailableText(tool string) string { return "Unavailable command: " + tool + "\n" }

func timedOutText(timeout time.Duration) string {
	return "Timed out after " + strconv.FormatFloat(timeout.Seconds(), 'f', -1, 64) + " seconds\n"
}

func writeMetadata(directory string, now time.Time) error {
	hostname, _ := os.Hostname()
	username := ""
	if current, err := user.Current(); err == nil {
		username = current.Username
	}
	workingDirectory, _ := os.Getwd()
	platform := strings.ToUpper(runtime.GOOS[:1]) + runtime.GOOS[1:]
	kernel := platform + " " + runtime.GOARCH
	if release, err := kernelRelease(); err == nil {
		kernel = platform + " " + release + " " + runtime.GOARCH
	}
	content := fmt.Sprintf("Collected: %s\nHostname: %s\nKernel: %s\nUser: %s\nWorking directory: %s\n",
		formatTime(now), hostname, kernel, username, workingDirectory)
	return writeCapture(directory, "metadata", content)
}

// writeMarker marks a run as complete. It is written last.
func writeMarker(directory string, now time.Time) error {
	files, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	files = slices.DeleteFunc(files, func(file os.DirEntry) bool { return file.Name() == runMarkerFile })
	return writeCapture(directory, "collection-complete",
		fmt.Sprintf("Collection finished: %s\nFiles: %d\n", formatTime(now), len(files)))
}

func shellJoin(command []string) string {
	quoted := make([]string, len(command))
	for i, argument := range command {
		if argument != "" && !strings.ContainsFunc(argument, func(r rune) bool {
			return unicode.IsSpace(r) || strings.ContainsRune("'\"\\$&;|<>*?()[]{}!#~`", r)
		}) {
			quoted[i] = argument
		} else {
			quoted[i] = "'" + strings.ReplaceAll(argument, "'", "'\\''") + "'"
		}
	}
	return strings.Join(quoted, " ")
}

func formatTime(value time.Time) string { return value.Format(time.RFC3339) }
