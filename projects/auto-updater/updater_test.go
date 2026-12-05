package autoupdater

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// ── CheckAndUpdate guards ──────────────────────────────────────────

func TestCheckAndUpdate_SkipsDevBuild(t *testing.T) {
	tests := []struct {
		name    string
		version string
	}{
		{"empty", ""},
		{"dev", "dev"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			u := testUpdater(t)
			tag, err := u.CheckAndUpdate(tc.version)
			if tag != "" || err != nil {
				t.Errorf("CheckAndUpdate(%q) = (%q, %v), want (\"\", nil)", tc.version, tag, err)
			}
		})
	}
}

func TestCheckAndUpdate_SkipsWhenDisabled(t *testing.T) {
	u := testUpdater(t)
	stateFile := filepath.Join(u.StateDirFn(), "update-state")
	if err := os.WriteFile(stateFile, []byte("auto-update=false\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	tag, err := u.CheckAndUpdate("1.0.0")
	if tag != "" || err != nil {
		t.Errorf("CheckAndUpdate() = (%q, %v), want (\"\", nil)", tag, err)
	}
}

func TestCheckAndUpdate_SkipsWhenNoGh(t *testing.T) {
	u := testUpdater(t)
	u.LookPath = func(string) (string, error) { return "", errors.New("not found") }

	tag, err := u.CheckAndUpdate("1.0.0")
	if tag != "" || err != nil {
		t.Errorf("CheckAndUpdate() = (%q, %v), want (\"\", nil)", tag, err)
	}
}

func TestCheckAndUpdate_SkipsWhenCheckedRecently(t *testing.T) {
	u := testUpdater(t)
	u.SetLastUpdateCheck(time.Now())

	tag, err := u.CheckAndUpdate("1.0.0")
	if tag != "" || err != nil {
		t.Errorf("CheckAndUpdate() = (%q, %v), want (\"\", nil)", tag, err)
	}
}

func TestCheckAndUpdate_AlreadyUpToDate(t *testing.T) {
	u := testUpdater(t)
	u.RunCmd = func(name string, args ...string) (string, error) {
		return "v1.0.0", nil
	}

	tag, err := u.CheckAndUpdate("v1.0.0")
	if tag != "" || err != nil {
		t.Errorf("CheckAndUpdate() = (%q, %v), want (\"\", nil)", tag, err)
	}
}

func TestCheckAndUpdate_NewerAvailable(t *testing.T) {
	u := testUpdater(t)

	callCount := 0
	u.RunCmd = func(name string, args ...string) (string, error) {
		callCount++
		if callCount == 1 {
			// latestReleaseTag call
			return "v2.0.0", nil
		}
		// regenerateCompletion call
		return "completion-output", nil
	}
	u.RunCmdPT = func(string, ...string) error { return nil }
	u.ChmodFile = func(string, os.FileMode) error { return nil }
	u.RemoveFile = func(string) error { return nil }
	u.RenameFile = func(string, string) error { return nil }

	tag, err := u.CheckAndUpdate("v1.0.0")
	if tag != "v2.0.0" {
		t.Errorf("tag = %q, want %q", tag, "v2.0.0")
	}
	if !errors.Is(err, ErrUpdateApplied) {
		t.Errorf("err = %v, want ErrUpdateApplied", err)
	}
}

func TestCheckAndUpdate_ApiError(t *testing.T) {
	u := testUpdater(t)
	u.RunCmd = func(string, ...string) (string, error) {
		return "", errors.New("api down")
	}

	tag, err := u.CheckAndUpdate("1.0.0")
	if tag != "" || err != nil {
		t.Errorf("CheckAndUpdate() = (%q, %v), want (\"\", nil)", tag, err)
	}

	// Verify lastCheck was still recorded
	if u.LastUpdateCheck().IsZero() {
		t.Error("LastUpdateCheck() is zero after API error, want non-zero")
	}
}

func TestCheckAndUpdate_DownloadError(t *testing.T) {
	u := testUpdater(t)
	callCount := 0
	u.RunCmd = func(string, ...string) (string, error) {
		callCount++
		if callCount == 1 {
			return "v2.0.0", nil
		}
		return "", nil
	}
	u.RunCmdPT = func(string, ...string) error {
		return errors.New("download failed")
	}

	tag, err := u.CheckAndUpdate("v1.0.0")
	if tag != "" || err != nil {
		t.Errorf("CheckAndUpdate() = (%q, %v), want (\"\", nil)", tag, err)
	}
}

// ── ForceUpdate ────────────────────────────────────────────────────

func TestForceUpdate_BypassesGuards(t *testing.T) {
	u := testUpdater(t)

	// Disable auto-update and set recent check
	stateFile := filepath.Join(u.StateDirFn(), "update-state")
	if err := os.WriteFile(stateFile, []byte("auto-update=false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	u.SetLastUpdateCheck(time.Now())

	callCount := 0
	u.RunCmd = func(string, ...string) (string, error) {
		callCount++
		if callCount == 1 {
			return "v2.0.0", nil
		}
		return "completion-output", nil
	}
	u.RunCmdPT = func(string, ...string) error { return nil }
	u.ChmodFile = func(string, os.FileMode) error { return nil }
	u.RemoveFile = func(string) error { return nil }
	u.RenameFile = func(string, string) error { return nil }

	tag, err := u.ForceUpdate("v1.0.0")
	if tag != "v2.0.0" {
		t.Errorf("tag = %q, want %q", tag, "v2.0.0")
	}
	if !errors.Is(err, ErrUpdateApplied) {
		t.Errorf("err = %v, want ErrUpdateApplied", err)
	}
}

func TestForceUpdate_ReturnsFailures(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*Updater)
		want  string
	}{
		{
			name: "gh unavailable",
			setup: func(u *Updater) {
				u.LookPath = func(string) (string, error) { return "", errors.New("not found") }
			},
			want: "locating gh",
		},
		{
			name: "release lookup",
			setup: func(u *Updater) {
				u.RunCmd = func(string, ...string) (string, error) { return "", errors.New("network unavailable") }
			},
			want: "querying latest release",
		},
		{
			name: "asset download",
			setup: func(u *Updater) {
				u.RunCmd = func(string, ...string) (string, error) { return "v2.0.0", nil }
				u.RunCmdPT = func(string, ...string) error { return errors.New("download unavailable") }
			},
			want: "downloading release",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			u := testUpdater(t)
			test.setup(u)

			_, err := u.ForceUpdate("v1.0.0")
			if err == nil {
				t.Fatal("ForceUpdate() error = nil")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Errorf("ForceUpdate() error = %q, want containing %q", err, test.want)
			}
		})
	}
}

// ── latestReleaseTag ───────────────────────────────────────────────

func TestLatestReleaseTag_Success(t *testing.T) {
	u := testUpdater(t)
	u.RunCmd = func(string, ...string) (string, error) { return "v1.5.0", nil }

	tag, err := u.latestReleaseTag()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tag != "v1.5.0" {
		t.Errorf("tag = %q, want %q", tag, "v1.5.0")
	}
}

func TestLatestReleaseTag_EmptyTag(t *testing.T) {
	u := testUpdater(t)
	u.RunCmd = func(string, ...string) (string, error) { return "", nil }

	_, err := u.latestReleaseTag()
	if err == nil {
		t.Fatal("expected error for empty tag, got nil")
	}
}

func TestLatestReleaseTag_Error(t *testing.T) {
	u := testUpdater(t)
	u.RunCmd = func(string, ...string) (string, error) { return "", errors.New("network") }

	_, err := u.latestReleaseTag()
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

// ── FetchReleaseBody ───────────────────────────────────────────────

func TestFetchReleaseBody_Success(t *testing.T) {
	u := testUpdater(t)
	u.RunCmd = func(string, ...string) (string, error) { return "## Changes\n- fix", nil }

	body, err := u.FetchReleaseBody("v1.0.0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if body != "## Changes\n- fix" {
		t.Errorf("body = %q, want %q", body, "## Changes\n- fix")
	}
}

func TestFetchReleaseBody_Error(t *testing.T) {
	u := testUpdater(t)
	u.RunCmd = func(string, ...string) (string, error) { return "", errors.New("not found") }

	_, err := u.FetchReleaseBody("v1.0.0")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

// ── downloadRelease ────────────────────────────────────────────────

func TestDownloadRelease_NonSudo(t *testing.T) {
	u := testUpdater(t)
	dir := t.TempDir()
	execPath := filepath.Join(dir, "testbin")
	writeTestBinary(t, execPath, "old")

	u.ResolveExec = func() (string, error) { return execPath, nil }

	var chmodCalled, renameCalled bool
	u.RunCmdPT = func(string, ...string) error { return nil }
	u.ChmodFile = func(_ string, _ os.FileMode) error { chmodCalled = true; return nil }
	u.RemoveFile = func(path string) error {
		if path == execPath {
			t.Fatal("must never remove the live executable")
		}
		return nil
	}
	u.RenameFile = func(_, _ string) error { renameCalled = true; return nil }
	u.RunCmd = func(string, ...string) (string, error) { return "completion", nil }

	err := u.downloadRelease("v1.0.0")
	if err != nil {
		t.Fatalf("downloadRelease() error = %v", err)
	}
	if !chmodCalled {
		t.Error("ChmodFile was not called")
	}
	if !renameCalled {
		t.Error("RenameFile was not called")
	}
}

func TestDownloadRelease_Sudo(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix /usr installation path")
	}
	u := testUpdater(t)
	u.ResolveExec = func() (string, error) { return "/usr/local/bin/testbin", nil }

	var sudoCalled bool
	u.RunCmdPT = func(name string, args ...string) error {
		if name == "sudo" {
			sudoCalled = true
		}
		return nil
	}
	u.RunCmd = func(string, ...string) (string, error) { return "completion", nil }

	err := u.downloadRelease("v1.0.0")
	if err != nil {
		t.Fatalf("downloadRelease() error = %v", err)
	}
	if !sudoCalled {
		t.Error("sudo was not invoked for /usr/local/bin path")
	}
}

func TestDownloadRelease_ResolveExecError(t *testing.T) {
	u := testUpdater(t)
	u.ResolveExec = func() (string, error) { return "", errors.New("no exec") }

	err := u.downloadRelease("v1.0.0")
	if err == nil {
		t.Fatal("expected error when ResolveExec fails, got nil")
	}
}

func TestDownloadRelease_ChmodError(t *testing.T) {
	u := testUpdater(t)
	dir := t.TempDir()
	u.ResolveExec = func() (string, error) { return filepath.Join(dir, "testbin"), nil }
	u.RunCmdPT = func(string, ...string) error { return nil }
	u.ChmodFile = func(string, os.FileMode) error { return errors.New("chmod failed") }

	err := u.downloadRelease("v1.0.0")
	if err == nil {
		t.Fatal("expected error when ChmodFile fails, got nil")
	}
}

func TestDownloadRelease_ReplaceError(t *testing.T) {
	u := testUpdater(t)
	dir := t.TempDir()
	u.ResolveExec = func() (string, error) { return filepath.Join(dir, "testbin"), nil }
	u.RunCmdPT = func(string, ...string) error { return nil }
	u.ChmodFile = func(string, os.FileMode) error { return nil }
	u.RemoveFile = func(string) error { return nil }
	u.RenameFile = func(string, string) error { return errors.New("rename failed") }

	err := u.downloadRelease("v1.0.0")
	if err == nil {
		t.Fatal("expected error when replaceFile fails, got nil")
	}
}

// ── downloadAsset ──────────────────────────────────────────────────

func TestDownloadAsset_Success(t *testing.T) {
	u := testUpdater(t)
	u.RunCmdPT = func(string, ...string) error { return nil }

	tmpDir, cleanup, err := u.downloadAsset("v1.0.0", "testbin")
	if err != nil {
		t.Fatalf("downloadAsset() error = %v", err)
	}
	defer cleanup()
	if tmpDir == "" {
		t.Error("tmpDir is empty")
	}
}

func TestDownloadAsset_MkdirTempError(t *testing.T) {
	u := testUpdater(t)
	u.MkdirTemp = func(string, string) (string, error) { return "", errors.New("no space") }

	_, _, err := u.downloadAsset("v1.0.0", "testbin")
	if err == nil {
		t.Fatal("expected error when MkdirTemp fails, got nil")
	}
}

func TestDownloadAsset_DownloadError(t *testing.T) {
	u := testUpdater(t)
	u.RunCmdPT = func(string, ...string) error { return errors.New("download failed") }

	_, _, err := u.downloadAsset("v1.0.0", "testbin")
	if err == nil {
		t.Fatal("expected error when download fails, got nil")
	}
}

// ── installWithSudo ────────────────────────────────────────────────

func TestInstallWithSudo_SudoError(t *testing.T) {
	u := testUpdater(t)
	callCount := 0
	u.RunCmdPT = func(name string, _ ...string) error {
		callCount++
		if name == "sudo" {
			return errors.New("sudo denied")
		}
		return nil
	}

	err := u.installWithSudo("v1.0.0", "/usr/local/bin", "testbin")
	if err == nil {
		t.Fatal("expected error when sudo fails, got nil")
	}
}

func TestInstallWithSudo_EmptyUser(t *testing.T) {
	u := testUpdater(t)
	t.Setenv("USER", "")

	var sudoArgs []string
	u.RunCmdPT = func(name string, args ...string) error {
		if name == "sudo" {
			sudoArgs = args
		}
		return nil
	}
	u.RunCmd = func(string, ...string) (string, error) { return "completion", nil }

	err := u.installWithSudo("v1.0.0", "/usr/local/bin", "testbin")
	if err != nil {
		t.Fatalf("installWithSudo() error = %v", err)
	}
	// When USER is empty, it should fall back to "root".
	for i, arg := range sudoArgs {
		if arg == "-o" && i+1 < len(sudoArgs) && sudoArgs[i+1] != "root" {
			t.Errorf("expected owner=root when USER empty, got %q", sudoArgs[i+1])
		}
	}
}

func TestInstallWithSudo_InstallsMacAssetAsCommandName(t *testing.T) {
	u := testUpdater(t)

	var sudoArgs []string
	u.RunCmdPT = func(name string, args ...string) error {
		if name == "sudo" {
			sudoArgs = args
		}
		return nil
	}
	u.RunCmd = func(string, ...string) (string, error) { return "completion", nil }

	if err := u.installWithSudo("v1.0.0", "/usr/local/bin", "testbin-darwin-arm64"); err != nil {
		t.Fatalf("installWithSudo() error = %v", err)
	}
	if len(sudoArgs) < 2 {
		t.Fatalf("sudo args = %q, want install arguments ending in src and dst", sudoArgs)
	}
	src, dst := sudoArgs[len(sudoArgs)-2], sudoArgs[len(sudoArgs)-1]
	if filepath.Base(src) != "testbin-darwin-arm64" {
		t.Errorf("src = %q, want the downloaded testbin-darwin-arm64 asset", src)
	}
	if want := filepath.Join("/usr/local/bin", "testbin"); dst != want {
		t.Errorf("dst = %q, want %q", dst, want)
	}
}

func TestSudoInstallOwner(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		user      string
		goos      string
		gid       int
		wantOwner string
		wantGroup string
	}{
		{"linux user", "alice", "linux", 1000, "alice", "alice"},
		{"linux no user", "", "linux", 0, "root", "root"},
		{"macOS user", "alice", "darwin", 20, "alice", "20"},
		{"macOS no user", "", "darwin", 0, "root", "0"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			owner, group := sudoInstallOwner(tc.user, tc.goos, tc.gid)
			if owner != tc.wantOwner || group != tc.wantGroup {
				t.Errorf("sudoInstallOwner(%q, %q, %d) = (%q, %q), want (%q, %q)",
					tc.user, tc.goos, tc.gid, owner, group, tc.wantOwner, tc.wantGroup)
			}
		})
	}
}

// ── installDirect – staging error ──────────────────────────────────

func TestInstallDirect_StagingError(t *testing.T) {
	u := testUpdater(t)
	dir := t.TempDir()
	u.ResolveExec = func() (string, error) { return filepath.Join(dir, "testbin"), nil }
	u.RunCmdPT = func(string, ...string) error { return nil }
	u.ChmodFile = func(string, os.FileMode) error { return nil }
	u.CopyFile = func(string, string) error { return errors.New("permission denied") }

	err := u.installDirect("v1.0.0", filepath.Join(dir, "testbin"), "testbin")
	if err == nil {
		t.Fatal("expected error when staging fails, got nil")
	}
	if got := err.Error(); !strings.Contains(got, "staging binary") {
		t.Errorf("error = %q, want it to mention 'staging binary'", got)
	}
}

// ── installWithSudo – downloadAsset error ──────────────────────────

func TestInstallWithSudo_DownloadAssetError(t *testing.T) {
	u := testUpdater(t)
	u.MkdirTemp = func(string, string) (string, error) { return "", errors.New("no space") }

	err := u.installWithSudo("v1.0.0", "/usr/local/bin", "testbin")
	if err == nil {
		t.Fatal("expected error when downloadAsset fails, got nil")
	}
}

// ── replaceFile ────────────────────────────────────────────────────

func TestReplaceFile_RenameSucceeds(t *testing.T) {
	u := testUpdater(t)
	u.RenameFile = func(_, _ string) error { return nil }

	dst, err := u.ResolveExec()
	if err != nil {
		t.Fatal(err)
	}
	if err := u.replaceFile("src", dst); err != nil {
		t.Errorf("replaceFile() error = %v", err)
	}
}

func TestReplaceFile_RenameFails_PreservesDestination(t *testing.T) {
	u := testUpdater(t)
	u.RenameFile = func(_, _ string) error { return errors.New("EXDEV") }

	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")

	if err := os.WriteFile(src, []byte("binary-content"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("old-content"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := u.replaceFile(src, dst); err == nil {
		t.Fatal("expected rename failure, not a copy over the live binary")
	}

	data, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("reading dst: %v", err)
	}
	if string(data) != "old-content" {
		t.Errorf("dst content = %q, want %q", string(data), "old-content")
	}
}

// ── needsSudo ──────────────────────────────────────────────────────

func TestNeedsSudo(t *testing.T) {
	t.Parallel()
	tests := []struct {
		dir  string
		want bool
	}{
		{"/usr/bin", true},
		{"/usr/local/bin", true},
		{"/usr/sbin", true},
		{"/home/user/bin", false},
		{"/opt/bin", false},
		{"/var/lib", false},
	}
	for _, tc := range tests {
		t.Run(tc.dir, func(t *testing.T) {
			t.Parallel()
			got := needsSudo(tc.dir)
			if got != tc.want {
				t.Errorf("needsSudo(%q) = %v, want %v", tc.dir, got, tc.want)
			}
		})
	}
}

// ── binaryPattern ──────────────────────────────────────────────────

func TestReleaseAssetName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		goos, goarch string
		want         string
	}{
		{"linux", "amd64", "mytool"},
		{"windows", "amd64", "mytool.exe"},
		{"darwin", "amd64", "mytool-darwin-amd64"},
		{"darwin", "arm64", "mytool-darwin-arm64"},
	}
	for _, tc := range tests {
		t.Run(tc.goos+"/"+tc.goarch, func(t *testing.T) {
			t.Parallel()
			if got := releaseAssetName("mytool", tc.goos, tc.goarch); got != tc.want {
				t.Errorf("releaseAssetName(%q, %q) = %q, want %q", tc.goos, tc.goarch, got, tc.want)
			}
		})
	}
}

// ── regenerateCompletion ───────────────────────────────────────────

func TestRegenerateCompletion(t *testing.T) {
	u := testUpdater(t)
	dir := t.TempDir()
	completionPath := filepath.Join(dir, "completions", "testbin.bash")
	u.CompletionDest = func() string { return completionPath }

	var writtenPath string
	var writtenData []byte
	u.WriteFile = func(name string, data []byte, perm os.FileMode) error {
		writtenPath = name
		writtenData = data
		return nil
	}
	u.RunCmd = func(name string, args ...string) (string, error) {
		return "# bash completion\ncomplete -F _test testbin", nil
	}

	u.regenerateCompletion()

	if writtenPath != completionPath {
		t.Errorf("WriteFile path = %q, want %q", writtenPath, completionPath)
	}
	if string(writtenData) != "# bash completion\ncomplete -F _test testbin" {
		t.Errorf("WriteFile data = %q", string(writtenData))
	}
}

func TestRegenerateCompletion_ResolveError(t *testing.T) {
	u := testUpdater(t)
	u.ResolveExec = func() (string, error) { return "", errors.New("no exec") }

	var writeCalled bool
	u.WriteFile = func(string, []byte, os.FileMode) error {
		writeCalled = true
		return nil
	}

	u.regenerateCompletion()

	if writeCalled {
		t.Error("WriteFile was called despite ResolveExec error")
	}
}

func TestRegenerateCompletion_RunCmdError(t *testing.T) {
	u := testUpdater(t)
	u.RunCmd = func(string, ...string) (string, error) { return "", errors.New("completion failed") }

	var writeCalled bool
	u.WriteFile = func(string, []byte, os.FileMode) error {
		writeCalled = true
		return nil
	}

	u.regenerateCompletion()

	if writeCalled {
		t.Error("WriteFile was called despite RunCmd error")
	}
}

// ── default function implementations ───────────────────────────────

func TestDefaultRunCommand(t *testing.T) {
	name, args := "echo", []string{"hello"}
	if runtime.GOOS == "windows" {
		name, args = "cmd", []string{"/c", "echo", "hello"}
	}
	out, err := defaultRunCommand(name, args...)
	if err != nil {
		t.Fatalf("defaultRunCommand() error = %v", err)
	}
	if out != "hello" {
		t.Errorf("defaultRunCommand() = %q, want %q", out, "hello")
	}
}

func TestDefaultRunCommandPassthrough(t *testing.T) {
	name, args := "true", []string{}
	if runtime.GOOS == "windows" {
		name, args = "cmd", []string{"/c", "exit", "0"}
	}
	err := defaultRunCommandPassthrough(name, args...)
	if err != nil {
		t.Fatalf("defaultRunCommandPassthrough() error = %v", err)
	}
}

func TestDefaultResolveExecutable(t *testing.T) {
	path, err := defaultResolveExecutable()
	if err != nil {
		t.Fatalf("defaultResolveExecutable() error = %v", err)
	}
	if path == "" {
		t.Error("defaultResolveExecutable() returned empty path")
	}
}

// ── writeLastCheck error paths ─────────────────────────────────────

func TestWriteLastCheck_OpenFileError(t *testing.T) {
	u := testUpdater(t)
	dir := t.TempDir()
	u.StateDirFn = func() string { return dir }

	// Make the state file path a directory so OpenFile fails.
	statePath := filepath.Join(dir, "update-state")
	if err := os.Mkdir(statePath, 0o755); err != nil {
		t.Fatal(err)
	}

	err := u.writeLastCheck(time.Now())
	if err == nil {
		t.Fatal("expected error when OpenFile fails, got nil")
	}
}

// ── New ────────────────────────────────────────────────────────────

func TestNew_SetsDefaults(t *testing.T) {
	u := New("owner/repo", "mybin",
		func() string { return "dir" },
		func() string { return "comp" },
	)

	if u.Repo != "owner/repo" {
		t.Errorf("Repo = %q", u.Repo)
	}
	if u.BinaryName != "mybin" {
		t.Errorf("BinaryName = %q", u.BinaryName)
	}
	checks := []struct {
		name string
		fn   any
	}{
		{"RunCmd", u.RunCmd},
		{"RunCmdPT", u.RunCmdPT},
		{"LookPath", u.LookPath},
		{"RemoveFile", u.RemoveFile},
		{"ChmodFile", u.ChmodFile},
		{"MkdirTemp", u.MkdirTemp},
		{"RemoveAll", u.RemoveAll},
		{"RenameFile", u.RenameFile},
		{"CopyFile", u.CopyFile},
		{"ResolveExec", u.ResolveExec},
		{"WriteFile", u.WriteFile},
		{"MkdirAll", u.MkdirAll},
		{"StateDirFn", u.StateDirFn},
		{"CompletionDest", u.CompletionDest},
	}
	for _, c := range checks {
		if c.fn == nil {
			t.Errorf("%s is nil", c.name)
		}
	}
}

// ── SetLastUpdateCheck recorded before API call ────────────────────

func TestSetLastUpdateCheck_RecordedBeforeApiCall(t *testing.T) {
	u := testUpdater(t)

	var apiCallTime time.Time
	u.RunCmd = func(string, ...string) (string, error) {
		apiCallTime = u.LastUpdateCheck()
		return "", fmt.Errorf("api error")
	}

	_, _ = u.CheckAndUpdate("1.0.0")

	if apiCallTime.IsZero() {
		t.Error("LastUpdateCheck was zero at the time of API call; expected it to be set before the call")
	}

	if u.LastUpdateCheck().IsZero() {
		t.Error("LastUpdateCheck is zero after CheckAndUpdate, want non-zero")
	}
}

// ── copyFile ───────────────────────────────────────────────────────

func TestCopyFile_DstCreateError(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := os.WriteFile(src, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}

	// dst path is a directory, so OpenFile will fail
	dst := filepath.Join(dir, "subdir")
	if err := os.Mkdir(dst, 0o755); err != nil {
		t.Fatal(err)
	}

	err := copyFile(src, dst)
	if err == nil {
		t.Fatal("expected error when destination is a directory, got nil")
	}
}

func TestCopyFile_Success(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	content := "binary-content-test"

	if err := os.WriteFile(src, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := copyFile(src, dst); err != nil {
		t.Fatalf("copyFile() error = %v", err)
	}

	data, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("reading dst: %v", err)
	}
	if string(data) != content {
		t.Errorf("dst content = %q, want %q", string(data), content)
	}
}

// ── writeLastCheck errors ──────────────────────────────────────────

func TestWriteLastCheck_MkdirError(t *testing.T) {
	u := testUpdater(t)
	u.MkdirAll = func(string, os.FileMode) error { return errors.New("mkdir failed") }

	err := u.writeLastCheck(time.Now())
	if err == nil {
		t.Fatal("expected error when MkdirAll fails, got nil")
	}
}

// ── helpers ────────────────────────────────────────────────────────

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(substr) == 0 ||
		(len(s) > 0 && strings.Contains(s, substr)))
}
