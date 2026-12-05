package basecli

import (
	"path/filepath"
	"testing"
)

func TestStateDirFunc(t *testing.T) {
	home := t.TempDir()

	tests := []struct {
		name          string
		binary        string
		envVar        string
		envIsFilePath bool
		setEnv        map[string]string
		want          func(home string) string
	}{
		{
			name:   "falls back to home config dir when nothing else is set",
			binary: "mycli",
			setEnv: map[string]string{"XDG_CONFIG_HOME": ""},
			want: func(home string) string {
				return filepath.Join(home, ".config", "mycli")
			},
		},
		{
			name:   "XDG_CONFIG_HOME takes precedence over the home fallback",
			binary: "mycli",
			setEnv: map[string]string{"XDG_CONFIG_HOME": "/xdg/base"},
			want: func(home string) string {
				return filepath.Join("/xdg/base", "mycli")
			},
		},
		{
			name:   "named env var takes precedence over XDG_CONFIG_HOME",
			binary: "mycli",
			envVar: "MYCLI_CONFIG",
			setEnv: map[string]string{"XDG_CONFIG_HOME": "/xdg/base", "MYCLI_CONFIG": "/custom/dir"},
			want: func(home string) string {
				return "/custom/dir"
			},
		},
		{
			name:          "envIsFilePath uses the parent directory of the named env var",
			binary:        "mycli",
			envVar:        "MYCLI_CONFIG",
			envIsFilePath: true,
			setEnv:        map[string]string{"MYCLI_CONFIG": "/custom/dir/file.yaml"},
			want: func(home string) string {
				return "/custom/dir"
			},
		},
		{
			name:   "empty named env var falls through to XDG_CONFIG_HOME",
			binary: "mycli",
			envVar: "MYCLI_CONFIG",
			setEnv: map[string]string{"XDG_CONFIG_HOME": "/xdg/base", "MYCLI_CONFIG": ""},
			want: func(home string) string {
				return filepath.Join("/xdg/base", "mycli")
			},
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HOME", home)
			t.Setenv("XDG_CONFIG_HOME", "")
			for k, v := range tt.setEnv {
				t.Setenv(k, v)
			}
			got := StateDirFunc(tt.binary, tt.envVar, tt.envIsFilePath)()
			want := tt.want(home)
			if got != want {
				t.Errorf("StateDirFunc() = %q, want %q", got, want)
			}
		})
	}
}

func TestCompletionDestFunc(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	got := CompletionDestFunc("mycli")()
	want := filepath.Join(home, ".config", "mycli.completion")
	if got != want {
		t.Errorf("CompletionDestFunc() = %q, want %q", got, want)
	}
}

// fakeUpdater is a test double for Updater; every method records its
// invocation and returns canned values so tests never touch the network or
// perform a real re-exec.
type fakeUpdater struct {
	checkTag, checkErr string
	checkErrVal        error
	forceTag           string
	forceErrVal        error
	bodyByTag          map[string]string
	bodyErr            error
	checkCalledWith    string
	forceCalledWith    string
}

func (f *fakeUpdater) CheckAndUpdate(currentVersion string) (string, error) {
	f.checkCalledWith = currentVersion
	return f.checkTag, f.checkErrVal
}

func (f *fakeUpdater) ForceUpdate(currentVersion string) (string, error) {
	f.forceCalledWith = currentVersion
	return f.forceTag, f.forceErrVal
}

func (f *fakeUpdater) FetchReleaseBody(tag string) (string, error) {
	if f.bodyErr != nil {
		return "", f.bodyErr
	}
	return f.bodyByTag[tag], nil
}

func TestNewUpdater_UsesSuppliedUpdater(t *testing.T) {
	fake := &fakeUpdater{}
	got := NewUpdater(UpdateOptions{Updater: fake})
	if got != Updater(fake) {
		t.Errorf("NewUpdater() did not return the supplied Updater")
	}
}

func TestNewUpdater_BuildsAutoUpdaterBackedWhenNoneSupplied(t *testing.T) {
	got := NewUpdater(UpdateOptions{
		Repo:           "owner/repo",
		BinaryName:     "mycli",
		StateDir:       func() string { return "/tmp" },
		CompletionDest: func() string { return "/tmp/x" },
	})
	if got == nil {
		t.Fatal("NewUpdater() returned nil")
	}
}
