package basecli

import (
	"os"
	"path/filepath"

	"github.com/duplicateguid/network-atlas/projects/auto-updater"
)

// DefaultRepo is the GitHub repository used when a CLI does not override it.
const DefaultRepo = "duplicateguid/network-atlas"

// configDirName is the conventional per-user configuration directory.
const configDirName = ".config"

// completionSuffix is appended to the binary name for the generated bash
// completion file.
const completionSuffix = ".completion"

// ErrUpdateApplied is the sentinel returned once a newer binary is in place and
// the process should re-exec.
var ErrUpdateApplied = autoupdater.ErrUpdateApplied

// Reexec re-exports auto-updater's platform-specific process replacement so that
// consumers do not need to import auto-updater directly.
var Reexec = autoupdater.Reexec

// autoUpdaterReexec is the default process-replacement seam used by app.
var autoUpdaterReexec = autoupdater.Reexec

// Updater is the slice of auto-updater that base-cli depends on. It is an interface
// so a consumer — or a test — can substitute its own implementation.
type Updater interface {
	CheckAndUpdate(currentVersion string) (string, error)
	ForceUpdate(currentVersion string) (string, error)
	FetchReleaseBody(tag string) (string, error)
}

// NewUpdater builds an auto-updater-backed Updater from normalized options.
func NewUpdater(u UpdateOptions) Updater {
	if u.Updater != nil {
		return u.Updater
	}
	return autoupdater.New(u.Repo, u.BinaryName, u.StateDir, u.CompletionDest)
}

// StateDirFunc derives the directory holding update state for binary.
//
// Resolution order: envVar (its parent directory when envIsFilePath),
// then $XDG_CONFIG_HOME/<binary>, then ~/.config/<binary>. When the home
// directory cannot be determined it falls back to ./.config/<binary> rather
// than to the filesystem root.
func StateDirFunc(binary, envVar string, envIsFilePath bool) func() string {
	return func() string {
		if v := envValue(envVar); v != "" {
			if envIsFilePath {
				return filepath.Dir(v)
			}
			return v
		}
		if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
			return filepath.Join(xdg, binary)
		}
		return filepath.Join(configHome(), binary)
	}
}

// CompletionDestFunc returns the path the generated bash completion is written
// to: ~/.config/<binary>.completion.
func CompletionDestFunc(binary string) func() string {
	return func() string {
		return filepath.Join(configHome(), binary+completionSuffix)
	}
}

func envValue(name string) string {
	if name == "" {
		return ""
	}
	return os.Getenv(name)
}

func configHome() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".", configDirName)
	}
	return filepath.Join(home, configDirName)
}
