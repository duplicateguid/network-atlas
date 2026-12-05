package autoupdater

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNoUpdateCheckEnv(t *testing.T) {
	cases := map[string]string{
		"azdoctl":      "AZDOCTL_NO_UPDATE_CHECK",
		"foursightctl": "FOURSIGHTCTL_NO_UPDATE_CHECK",
		"my-tool":      "MY_TOOL_NO_UPDATE_CHECK",
	}
	for bin, want := range cases {
		u := &Updater{BinaryName: bin}
		if got := u.NoUpdateCheckEnv(); got != want {
			t.Errorf("NoUpdateCheckEnv(%q) = %q, want %q", bin, got, want)
		}
	}
}

func TestCheckAndUpdate_OptOutEnv(t *testing.T) {
	cases := []struct {
		value     string
		wantCheck bool
	}{
		{"", true},
		{"0", true},
		{"false", true},
		{"FALSE", true},
		{"1", false},
		{"true", false},
		{"yes", false},
	}
	for _, tc := range cases {
		t.Run("value="+tc.value, func(t *testing.T) {
			u := testUpdater(t)
			u.Getenv = func(k string) string {
				if k == "TESTBIN_NO_UPDATE_CHECK" {
					return tc.value
				}
				return ""
			}
			checked := false
			u.LookPath = func(string) (string, error) { checked = true; return "", errors.New("no gh") }
			_, _ = u.CheckAndUpdate("1.0.0")
			if checked != tc.wantCheck {
				t.Errorf("checked = %v, want %v", checked, tc.wantCheck)
			}
		})
	}
}

func TestForceUpdate_IgnoresOptOutEnv(t *testing.T) {
	u := testUpdater(t)
	u.Getenv = func(string) string { return "1" }
	checked := false
	u.LookPath = func(string) (string, error) { checked = true; return "", errors.New("no gh") }
	if _, err := u.ForceUpdate("1.0.0"); err == nil || !checked {
		t.Fatalf("ForceUpdate must still run with the opt-out set (err=%v, checked=%v)", err, checked)
	}
}

func TestOptOut_NilGetenvUsesProcessEnv(t *testing.T) {
	u := testUpdater(t)
	u.Getenv = nil
	t.Setenv("TESTBIN_NO_UPDATE_CHECK", "1")
	if !u.updateCheckOptedOut() {
		t.Fatal("nil Getenv should fall back to os.Getenv")
	}
}

// newerReleaseUpdater returns an updater whose release check reports v2.0.0
// and whose download step fails with downloadErr (nil for success).
func newerReleaseUpdater(t *testing.T, downloadErr error) *Updater {
	t.Helper()
	u := testUpdater(t)
	u.RunCmd = func(_ string, args ...string) (string, error) {
		switch {
		case len(args) > 0 && args[0] == "api":
			return "v2.0.0", nil
		case len(args) > 0 && args[0] == "release":
			return "", downloadErr
		}
		return "", nil
	}
	u.RunCmdPT = func(string, ...string) error { return downloadErr }
	return u
}

func TestRunGh(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	cases := []struct {
		name       string
		quiet      bool
		wantPT     bool
		wantDetail string
	}{
		{"passthrough when not deferring", false, true, ""},
		{"captured with stderr folded in when deferring", true, false, "gh-detail"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := testUpdater(t)
			u.quiet = tc.quiet
			usedPT := false
			u.RunCmdPT = func(string, ...string) error { usedPT = true; return errors.New("pt") }
			u.RunCmd = func(string, ...string) (string, error) {
				return defaultRunCommand("sh", "-c", "echo gh-detail >&2; exit 3")
			}
			err := u.runGh("release", "download")
			if err == nil || usedPT != tc.wantPT || !strings.Contains(err.Error(), tc.wantDetail) {
				t.Fatalf("err=%v usedPT=%v", err, usedPT)
			}
		})
	}
}

func TestDeferredUpdateRestoresPassthrough(t *testing.T) {
	u := newerReleaseUpdater(t, errors.New("x"))
	u.DeferNotices = true
	_, _ = u.CheckAndUpdate("v1.0.0")
	if u.quiet {
		t.Fatal("quiet must be reset after the automatic update so 'update' passes gh output through")
	}
}

func TestDeferNotices(t *testing.T) {
	cases := []struct {
		name         string
		deferNotices bool
		force        bool
		downloadErr  error
		apiErr       bool
		wantNotice   []string
	}{
		{"deferred install failure", true, false, errors.New("being used by another process"), false,
			[]string{"update v2.0.0 is available but could not be installed automatically", "being used by another process", "run 'testbin update'", "TESTBIN_NO_UPDATE_CHECK=1"}},
		{"deferred check failure", true, false, nil, true, []string{"update check failed"}},
		{"not deferring prints immediately", false, false, errors.New("boom"), false, nil},
		{"force always prints immediately", true, true, errors.New("boom"), false, nil},
		{"success leaves nothing deferred", true, false, nil, false, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := newerReleaseUpdater(t, tc.downloadErr)
			u.DeferNotices = tc.deferNotices
			if tc.apiErr {
				u.RunCmd = func(string, ...string) (string, error) { return "", errors.New("api down") }
			}
			if tc.force {
				_, _ = u.ForceUpdate("v1.0.0")
			} else {
				_, _ = u.CheckAndUpdate("v1.0.0")
			}
			got := u.TakeNotice()
			if len(tc.wantNotice) == 0 && got != "" {
				t.Fatalf("unexpected deferred notice %q", got)
			}
			for _, s := range tc.wantNotice {
				if !strings.Contains(got, s) {
					t.Errorf("notice %q missing %q", got, s)
				}
			}
			if again := u.TakeNotice(); again != "" {
				t.Errorf("TakeNotice must clear; second call = %q", again)
			}
		})
	}
}

func TestDownloadRelease_UnwritableDirSkipsDownload(t *testing.T) {
	u := testUpdater(t)
	dir := t.TempDir()
	u.ResolveExec = func() (string, error) { return filepath.Join(dir, "testbin"), nil }
	u.MkdirTemp = func(d, _ string) (string, error) {
		if d == dir {
			return "", os.ErrPermission
		}
		return t.TempDir(), nil
	}
	downloaded := false
	u.RunCmdPT = func(string, ...string) error { downloaded = true; return nil }

	err := u.downloadRelease("v2.0.0")
	if err == nil || !strings.Contains(err.Error(), "is not writable") {
		t.Fatalf("err = %v, want not-writable error", err)
	}
	if downloaded {
		t.Error("must not download a release that cannot be installed")
	}
}

func TestProbeWritable_RemovesProbe(t *testing.T) {
	u := testUpdater(t)
	u.MkdirTemp = os.MkdirTemp
	u.RemoveAll = os.RemoveAll
	dir := t.TempDir()
	if err := u.probeWritable(dir); err != nil {
		t.Fatalf("probeWritable: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Errorf("probe left %d entries behind", len(entries))
	}
}

// captureStderr returns what fn writes to os.Stderr.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	fn()
	os.Stderr = old
	_ = w.Close()
	out, _ := io.ReadAll(r)
	return string(out)
}

func TestRetainedBackupMessage(t *testing.T) {
	for _, quiet := range []bool{false, true} {
		t.Run(fmt.Sprintf("quiet=%v", quiet), func(t *testing.T) {
			u, src, dst, _ := replacementFixture(t)
			u.quiet = quiet
			u.RemoveFile = func(string) error { return errors.New("access is denied") }
			var err error
			got := captureStderr(t, func() { err = u.replaceWithBackup(src, dst) })
			if err != nil {
				t.Fatal(err)
			}
			if printed := strings.Contains(got, "old binary retained"); printed == quiet {
				t.Errorf("quiet=%v printed=%v: %q", quiet, printed, got)
			}
		})
	}
}
