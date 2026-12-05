package autoupdater

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func replacementFixture(t *testing.T) (*Updater, string, string, string) {
	t.Helper()
	root := t.TempDir()
	dst := filepath.Join(root, "tool.exe")
	src := filepath.Join(t.TempDir(), "download.exe")
	writeTestBinary(t, dst, "old runnable bytes")
	writeTestBinary(t, src, "new runnable bytes")
	u := New("owner/repo", "tool", func() string { return root }, func() string { return filepath.Join(root, "completion") })
	return u, src, dst, root
}

func writeTestBinary(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("%s = %q, %v; want %q", path, got, err, want)
	}
}

func assertOnlyBinary(t *testing.T, root string) {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 || entries[0].Name() != "tool.exe" {
		t.Fatalf("unexpected staging/backup/lock debris: %v, %v", entries, err)
	}
}

func TestStagedReplacement(t *testing.T) {
	for _, failure := range []string{"success", "mkdir", "copy", "chmod", "rename"} {
		t.Run(failure, func(t *testing.T) {
			u, src, dst, root := replacementFixture(t)
			injected := errors.New("injected " + failure)
			switch failure {
			case "mkdir":
				u.MkdirTemp = func(string, string) (string, error) { return "", injected }
			case "copy":
				u.CopyFile = func(_, staged string) error {
					writeTestBinary(t, staged, "partial")
					return injected
				}
			case "chmod":
				u.ChmodFile = func(string, os.FileMode) error { return injected }
			case "rename":
				u.RenameFile = func(string, string) error { return injected }
			case "success":
				u.RenameFile = func(from, to string) error {
					if from == src {
						t.Fatal("download must be copied before any rename across filesystems")
					}
					return os.Rename(from, to)
				}
			}
			err := u.replaceFile(src, dst)
			want := "old runnable bytes"
			if failure == "success" {
				want = "new runnable bytes"
				if err != nil {
					t.Fatal(err)
				}
			} else if !errors.Is(err, injected) {
				t.Fatalf("error = %v, want %v", err, injected)
			}
			assertFileContent(t, dst, want)
			assertFileContent(t, src, "new runnable bytes")
			assertOnlyBinary(t, root)
			if runtime.GOOS != "windows" {
				info, err := os.Stat(dst)
				if err != nil || info.Mode().Perm()&0o111 != 0o111 {
					t.Fatalf("binary not executable: %v, %v", info, err)
				}
			}
		})
	}
}

func TestBackupReplacementFailures(t *testing.T) {
	for _, failure := range []string{"move-old", "install", "rollback"} {
		t.Run(failure, func(t *testing.T) {
			u, src, dst, root := replacementFixture(t)
			injected := errors.New("injected " + failure)
			backup := dst + ".cli-update-old"
			u.RenameFile = func(from, to string) error {
				if (failure == "move-old" && from == dst) ||
					(failure != "move-old" && from == src) ||
					(failure == "rollback" && from == backup) {
					return injected
				}
				return os.Rename(from, to)
			}
			err := u.replaceWithBackup(src, dst)
			if !errors.Is(err, injected) {
				t.Fatalf("error = %v, want %v", err, injected)
			}
			if failure == "rollback" {
				assertFileContent(t, backup, "old runnable bytes")
				if !strings.Contains(err.Error(), backup) {
					t.Fatalf("missing recovery path: %v", err)
				}
				// A later attempt must not delete the sole remaining original.
				if err := u.replaceWithBackup(src, dst); err == nil {
					t.Fatal("expected missing destination error")
				}
				assertFileContent(t, backup, "old runnable bytes")
			} else {
				assertFileContent(t, dst, "old runnable bytes")
				assertOnlyBinary(t, root)
			}
			if _, err := os.Stat(dst + ".cli-update-lock"); !os.IsNotExist(err) {
				t.Fatalf("update lock not cleaned up: %v", err)
			}
		})
	}
}

func TestBackupCleanupIsBounded(t *testing.T) {
	u, src, dst, root := replacementFixture(t)
	backup := dst + ".cli-update-old"
	locked := errors.New("sharing violation")
	u.RemoveFile = func(path string) error {
		if path != backup {
			t.Fatalf("unexpected cleanup: %s", path)
		}
		return locked
	}
	if err := u.replaceWithBackup(src, dst); err != nil {
		t.Fatal(err)
	}
	assertFileContent(t, dst, "new runnable bytes")
	assertFileContent(t, backup, "old runnable bytes")
	writeTestBinary(t, src, "next version")
	if err := u.replaceWithBackup(src, dst); !errors.Is(err, locked) {
		t.Fatalf("locked backup must block next update: %v", err)
	}
	assertFileContent(t, dst, "new runnable bytes")
	assertFileContent(t, backup, "old runnable bytes")
	u.RemoveFile = os.Remove
	if err := u.replaceWithBackup(src, dst); err != nil {
		t.Fatal(err)
	}
	assertFileContent(t, dst, "next version")
	assertOnlyBinary(t, root)
}

func TestBackupCleanupRejectsUnrelatedPaths(t *testing.T) {
	for _, kind := range []string{"directory", "symlink", "lock"} {
		t.Run(kind, func(t *testing.T) {
			u, src, dst, _ := replacementFixture(t)
			backup := dst + ".cli-update-old"
			switch kind {
			case "directory":
				if err := os.Mkdir(backup, 0o755); err != nil {
					t.Fatal(err)
				}
				writeTestBinary(t, filepath.Join(backup, "unrelated"), "keep")
			case "symlink":
				if err := os.Symlink(src, backup); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			case "lock":
				writeTestBinary(t, dst+".cli-update-lock", "other updater")
			}
			if err := u.replaceWithBackup(src, dst); err == nil {
				t.Fatal("expected reserved path conflict")
			}
			assertFileContent(t, dst, "old runnable bytes")
			assertFileContent(t, src, "new runnable bytes")
			if kind == "directory" {
				assertFileContent(t, filepath.Join(backup, "unrelated"), "keep")
			}
			if kind == "lock" {
				assertFileContent(t, dst+".cli-update-lock", "other updater")
			}
		})
	}
}

func TestCopyFileFailures(t *testing.T) {
	for _, failure := range []string{"source", "existing destination", "read"} {
		t.Run(failure, func(t *testing.T) {
			_, src, dst, _ := replacementFixture(t)
			switch failure {
			case "source":
				src += ".missing"
			case "read":
				src = t.TempDir()
				dst += ".new"
			case "existing destination":
			}
			if err := copyFile(src, dst); err == nil {
				t.Fatal("expected copy error")
			}
			if failure != "read" {
				assertFileContent(t, dst, "old runnable bytes")
			}
		})
	}
}

func TestReplacementProcess(t *testing.T) {
	if os.Getenv("CLI_UPDATER_TEST_CHILD") != "1" {
		return
	}
	_, _ = fmt.Fprintln(os.Stdout, "ready")
	_, _ = io.Copy(io.Discard, os.Stdin)
	os.Exit(0)
}

func TestReplaceRunningExecutable(t *testing.T) {
	u, _, dst, root := replacementFixture(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dst); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(exe, dst); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, dst, "-test.run=^TestReplacementProcess$")
	cmd.Env = append(os.Environ(), "CLI_UPDATER_TEST_CHILD=1")
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = input.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("child process: %v", err)
		}
	})
	line, err := bufio.NewReader(output).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "ready" {
		t.Fatalf("child readiness = %q, %v", line, err)
	}
	if err := u.replaceFile(exe, dst); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if _, err := os.Stat(dst + ".cli-update-old"); err != nil {
			t.Fatalf("running Windows binary must be retained: %v", err)
		}
	} else {
		assertOnlyBinary(t, root)
	}
	// Run the replacement as well, not just inspect its bytes.
	check := exec.CommandContext(ctx, dst, "-test.run=^TestReplacementProcess$")
	check.Env = append(os.Environ(), "CLI_UPDATER_TEST_CHILD=1")
	if out, err := check.Output(); err != nil || strings.TrimSpace(string(out)) != "ready" {
		t.Fatalf("replacement not runnable: %q, %v", out, err)
	}
}

func TestInstallDirectCleanupAndErrorPolicy(t *testing.T) {
	for _, failure := range []string{"success", "download", "copy", "chmod", "rename"} {
		for _, force := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/force=%v", failure, force), func(t *testing.T) {
				u, _, dst, root := replacementFixture(t)
				downloadDir := t.TempDir()
				u.MkdirTemp = func(dir, pattern string) (string, error) {
					if dir == "" {
						return downloadDir, nil
					}
					return os.MkdirTemp(dir, pattern)
				}
				u.ResolveExec = func() (string, error) { return dst, nil }
				u.LookPath = func(string) (string, error) { return "fake-gh", nil }
				completions := 0
				u.RunCmd = func(name string, _ ...string) (string, error) {
					if name == "gh" {
						return "v2.0.0", nil
					}
					completions++
					return "completion", nil
				}
				injected := errors.New("injected " + failure)
				u.RunCmdPT = func(string, ...string) error {
					writeTestBinary(t, filepath.Join(downloadDir, u.binaryPattern()), "new runnable bytes")
					if failure == "download" {
						return injected
					}
					return nil
				}
				injectInstallFailure(u, failure, injected)
				tag, err := u.doUpdate("1.0.0", force)
				checkInstallResult(t, failure, force, tag, err, injected)
				wantBytes, wantCompletions := "old runnable bytes", 0
				if failure == "success" {
					wantBytes, wantCompletions = "new runnable bytes", 1
				}
				assertFileContent(t, dst, wantBytes)
				if completions != wantCompletions {
					t.Fatalf("completion calls = %d, want %d", completions, wantCompletions)
				}
				if _, err := os.Stat(downloadDir); !os.IsNotExist(err) {
					t.Fatalf("download directory not cleaned up: %v", err)
				}
				entries, err := os.ReadDir(root)
				if err != nil {
					t.Fatal(err)
				}
				for _, entry := range entries {
					if strings.Contains(entry.Name(), "-update-") || strings.Contains(entry.Name(), ".cli-update-") {
						t.Fatalf("update debris: %s", entry.Name())
					}
				}
			})
		}
	}
}

func injectInstallFailure(u *Updater, failure string, err error) {
	switch failure {
	case "copy":
		u.CopyFile = func(string, string) error { return err }
	case "chmod":
		u.ChmodFile = func(string, os.FileMode) error { return err }
	case "rename":
		u.RenameFile = func(string, string) error { return err }
	case "success", "download":
	}
}

func checkInstallResult(t *testing.T, failure string, force bool, tag string, err, injected error) {
	t.Helper()
	if failure == "success" {
		if tag != "v2.0.0" || !errors.Is(err, ErrUpdateApplied) {
			t.Fatalf("successful install = %q, %v", tag, err)
		}
		return
	}
	if tag != "" {
		t.Fatalf("failed installation returned tag %q", tag)
	}
	if force {
		if !errors.Is(err, injected) {
			t.Fatalf("explicit failure = %v, want %v", err, injected)
		}
	} else if err != nil {
		t.Fatalf("automatic failure must remain advisory: %v", err)
	}
}
