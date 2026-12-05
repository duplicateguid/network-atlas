package autoupdater

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testUpdater(t *testing.T) *Updater {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "testbin"), []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	return &Updater{
		Repo:           "owner/repo",
		BinaryName:     "testbin",
		StateDirFn:     func() string { return dir },
		CompletionDest: func() string { return filepath.Join(dir, "completion.bash") },
		RunCmd:         func(string, ...string) (string, error) { return "", nil },
		RunCmdPT:       func(string, ...string) error { return nil },
		LookPath:       func(string) (string, error) { return "/usr/bin/gh", nil },
		RemoveFile:     func(string) error { return nil },
		ChmodFile:      func(string, os.FileMode) error { return nil },
		MkdirTemp:      func(_, _ string) (string, error) { return t.TempDir(), nil },
		RemoveAll:      func(string) error { return nil },
		RenameFile:     func(string, string) error { return nil },
		CopyFile:       func(string, string) error { return nil },
		ResolveExec:    func() (string, error) { return filepath.Join(dir, "testbin"), nil },
		WriteFile:      os.WriteFile,
		MkdirAll:       os.MkdirAll,
	}
}

func TestStateReadWrite(t *testing.T) {
	u := testUpdater(t)
	now := time.Now().Truncate(time.Second)

	u.SetLastUpdateCheck(now)

	got := u.LastUpdateCheck()
	if !got.Equal(now) {
		t.Errorf("LastUpdateCheck() = %v, want %v", got, now)
	}
}

func TestAutoUpdateEnabled_DefaultTrue(t *testing.T) {
	u := testUpdater(t)
	if !u.AutoUpdateEnabled() {
		t.Error("AutoUpdateEnabled() = false with no state file, want true")
	}
}

func TestAutoUpdateEnabled_ExplicitFalse(t *testing.T) {
	u := testUpdater(t)
	stateFile := filepath.Join(u.StateDirFn(), "update-state")
	err := os.WriteFile(stateFile, []byte("auto-update=false\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	if u.AutoUpdateEnabled() {
		t.Error("AutoUpdateEnabled() = true with auto-update=false, want false")
	}
}

func TestSetLastUpdateCheck_PreservesAutoUpdate(t *testing.T) {
	u := testUpdater(t)
	stateFile := filepath.Join(u.StateDirFn(), "update-state")

	err := os.WriteFile(stateFile, []byte("auto-update=false\nlast-update-check=2020-01-01T00:00:00Z\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().Truncate(time.Second)
	u.SetLastUpdateCheck(now)

	if u.AutoUpdateEnabled() {
		t.Error("AutoUpdateEnabled() = true after SetLastUpdateCheck, want false (preserved)")
	}

	got := u.LastUpdateCheck()
	if !got.Equal(now) {
		t.Errorf("LastUpdateCheck() = %v, want %v", got, now)
	}
}

func TestReadState_MissingFile(t *testing.T) {
	u := testUpdater(t)
	auto, lastCheck := u.readState()
	if !auto {
		t.Error("readState() autoUpdate = false for missing file, want true")
	}
	if !lastCheck.IsZero() {
		t.Errorf("readState() lastCheck = %v for missing file, want zero", lastCheck)
	}
}

func TestReadState_MalformedFile(t *testing.T) {
	u := testUpdater(t)
	stateFile := filepath.Join(u.StateDirFn(), "update-state")

	err := os.WriteFile(stateFile, []byte("garbage\nno-equals-sign\n=\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	auto, lastCheck := u.readState()
	if !auto {
		t.Error("readState() autoUpdate = false for malformed file, want true")
	}
	if !lastCheck.IsZero() {
		t.Errorf("readState() lastCheck = %v for malformed file, want zero", lastCheck)
	}
}
