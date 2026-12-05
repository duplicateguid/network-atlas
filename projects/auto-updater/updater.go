// Package autoupdater implements CLI self-update via GitHub Releases.
//
// It is designed to be shared by multiple CLI tools in the shared CLI tooling
// monorepo. Each CLI creates an [Updater] instance configured with its
// own binary name, state directory, and completion file path.
//
// All GitHub interaction is delegated to the gh CLI so that private-repo
// authentication is handled transparently.
package autoupdater

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// checkInterval is the minimum time between auto-update checks.
const checkInterval = 24 * time.Hour

// ErrUpdateApplied is returned after a successful update to signal
// callers that the binary was replaced and the process should be re-executed.
var ErrUpdateApplied = errors.New("update applied")

// Updater holds the configuration and injectable dependencies for the
// self-update mechanism. Create one with [New].
type Updater struct {
	// Repo is the GitHub owner/repo for release queries.
	Repo string
	// BinaryName is the CLI executable name (e.g. "mycli", "examplectl").
	BinaryName string
	// StateDirFn returns the directory containing the update-state file.
	StateDirFn func() string
	// CompletionDest returns the full path where bash completion should be written.
	CompletionDest func() string

	// Dependencies — defaults set by New; override for testing.
	RunCmd      func(name string, args ...string) (string, error)
	RunCmdPT    func(name string, args ...string) error
	LookPath    func(file string) (string, error)
	RemoveFile  func(name string) error
	ChmodFile   func(name string, mode os.FileMode) error
	MkdirTemp   func(dir, pattern string) (string, error)
	RemoveAll   func(path string) error
	RenameFile  func(oldpath, newpath string) error
	CopyFile    func(src, dst string) error
	ResolveExec func() (string, error)
	WriteFile   func(name string, data []byte, perm os.FileMode) error
	MkdirAll    func(path string, perm os.FileMode) error
	// Getenv reads the opt-out variable; nil means os.Getenv.
	Getenv func(key string) string

	// DeferNotices makes the automatic check (CheckAndUpdate) hold its
	// diagnostics — a failed check or an update that could not be installed —
	// instead of writing them to stderr ahead of the command's own output. The
	// caller prints them after the command via TakeNotice. ForceUpdate always
	// reports immediately.
	DeferNotices bool
	notices      []string
	// quiet is set while a deferred automatic update runs, so gh's own
	// output is captured into the error instead of reaching the terminal.
	quiet bool
}

// New creates an Updater with production defaults for all dependencies.
func New(repo, binaryName string, stateDirFn, completionDest func() string) *Updater {
	return &Updater{
		Repo:           repo,
		BinaryName:     binaryName,
		StateDirFn:     stateDirFn,
		CompletionDest: completionDest,
		RunCmd:         defaultRunCommand,
		RunCmdPT:       defaultRunCommandPassthrough,
		LookPath:       exec.LookPath,
		RemoveFile:     os.Remove,
		ChmodFile:      os.Chmod,
		MkdirTemp:      os.MkdirTemp,
		RemoveAll:      os.RemoveAll,
		RenameFile:     os.Rename,
		CopyFile:       copyFile,
		ResolveExec:    defaultResolveExecutable,
		WriteFile:      os.WriteFile,
		MkdirAll:       os.MkdirAll,
		Getenv:         os.Getenv,
	}
}

func defaultRunCommand(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).Output()
	return strings.TrimSpace(string(out)), err
}

func defaultRunCommandPassthrough(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin = os.Stdin
	// gh/sudo progress goes to stderr so it can never corrupt a command's
	// machine-readable stdout (e.g. --json) during an automatic update.
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func defaultResolveExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// CheckAndUpdate performs an auto-update if all guards pass:
// dev build, auto-update disabled, <BINARY>_NO_UPDATE_CHECK set, throttle
// interval, gh availability.
func (u *Updater) CheckAndUpdate(currentVersion string) (string, error) {
	return u.doUpdate(currentVersion, false)
}

// ForceUpdate bypasses config/throttle guards (still requires gh).
func (u *Updater) ForceUpdate(currentVersion string) (string, error) {
	return u.doUpdate(currentVersion, true)
}

// NoUpdateCheckEnv is the environment variable that disables the automatic
// check for this binary, e.g. EXAMPLECTL_NO_UPDATE_CHECK for "examplectl".
func (u *Updater) NoUpdateCheckEnv() string {
	return strings.ToUpper(strings.ReplaceAll(u.BinaryName, "-", "_")) + "_NO_UPDATE_CHECK"
}

// updateCheckOptedOut reports whether NoUpdateCheckEnv is set to anything
// other than empty, "0" or "false".
func (u *Updater) updateCheckOptedOut() bool {
	getenv := u.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	v := strings.TrimSpace(getenv(u.NoUpdateCheckEnv()))
	return v != "" && v != "0" && !strings.EqualFold(v, "false")
}

// autoCheckDue reports whether the automatic check should run now.
func (u *Updater) autoCheckDue() bool {
	return !u.updateCheckOptedOut() && u.AutoUpdateEnabled() &&
		time.Since(u.LastUpdateCheck()) >= checkInterval
}

// TakeNotice returns the diagnostics deferred by DeferNotices, one per line,
// and clears them. It returns "" when there is nothing to report.
func (u *Updater) TakeNotice() string {
	n := strings.Join(u.notices, "\n")
	u.notices = nil
	return n
}

// deferring reports whether a diagnostic for this run should be held.
func (u *Updater) deferring(force bool) bool {
	return u.DeferNotices && !force
}

// report writes msg to stderr now, or holds it when deferring.
func (u *Updater) report(force bool, msg string) {
	if u.deferring(force) {
		u.notices = append(u.notices, msg)
		return
	}
	_, _ = fmt.Fprintln(os.Stderr, msg)
}

func (u *Updater) doUpdate(currentVersion string, force bool) (string, error) {
	if currentVersion == "" || currentVersion == "dev" {
		return "", nil
	}

	if !force && !u.autoCheckDue() {
		return "", nil
	}

	if _, err := u.LookPath("gh"); err != nil {
		return updateError(force, fmt.Errorf("locating gh: %w", err))
	}

	// Record the check attempt time even on failure — prevents
	// retrying every command invocation when gh is unreachable.
	u.SetLastUpdateCheck(time.Now())

	latest, err := u.latestReleaseTag()
	if err != nil {
		u.report(force, fmt.Sprintf("%s: update check failed: %v", u.BinaryName, err))
		return updateError(force, err)
	}

	if !isNewer(currentVersion, latest) {
		return "", nil
	}

	if !u.deferring(force) {
		_, _ = fmt.Fprintf(os.Stderr, "%s: updating from %s to %s...\n",
			u.BinaryName, currentVersion, latest)
	}

	u.quiet = u.deferring(force)
	err = u.downloadRelease(latest)
	u.quiet = false
	if err != nil {
		u.report(force, u.installFailureNotice(force, latest, err))
		return updateError(force, err)
	}

	_, _ = fmt.Fprintf(os.Stderr, "%s: updated from %s to %s\n", u.BinaryName, currentVersion, latest)
	return latest, ErrUpdateApplied
}

// installFailureNotice describes a failed install. The deferred form tells the
// user how to finish the update themselves and how to silence the check.
func (u *Updater) installFailureNotice(force bool, latest string, err error) string {
	if !u.deferring(force) {
		return fmt.Sprintf("%s: update download failed: %v", u.BinaryName, err)
	}
	return fmt.Sprintf("%s: update %s is available but could not be installed automatically: %v\n"+
		"%s: run '%s update' to install it, or set %s=1 to skip this check",
		u.BinaryName, latest, err, u.BinaryName, u.BinaryName, u.NoUpdateCheckEnv())
}

func updateError(force bool, err error) (string, error) {
	if force {
		return "", err
	}
	return "", nil
}

// latestReleaseTag queries GitHub for the latest release tag.
func (u *Updater) latestReleaseTag() (string, error) {
	tag, err := u.RunCmd("gh", "api",
		fmt.Sprintf("repos/%s/releases/latest", u.Repo),
		"--jq", ".tag_name")
	if err != nil {
		return "", fmt.Errorf("querying latest release: %w", err)
	}
	if tag == "" {
		return "", errors.New("empty tag from GitHub API")
	}
	return tag, nil
}

// FetchReleaseBody retrieves the body/notes for a given release tag.
func (u *Updater) FetchReleaseBody(tag string) (string, error) {
	body, err := u.RunCmd("gh", "api",
		fmt.Sprintf("repos/%s/releases/tags/%s", u.Repo, tag),
		"--jq", ".body")
	if err != nil {
		return "", fmt.Errorf("fetching release body: %w", err)
	}
	return body, nil
}

// downloadRelease downloads the platform-appropriate binary for the given tag.
func (u *Updater) downloadRelease(tag string) error {
	execPath, err := u.ResolveExec()
	if err != nil {
		return fmt.Errorf("resolving executable path: %w", err)
	}

	targetDir := filepath.Dir(execPath)
	pattern := u.binaryPattern()

	if needsSudo(targetDir) {
		return u.installWithSudo(tag, targetDir, pattern)
	}

	// Fail before downloading when the binary could not be replaced anyway.
	if err := u.probeWritable(targetDir); err != nil {
		return err
	}

	return u.installDirect(tag, execPath, pattern)
}

// probeWritable checks that dir accepts the staging directory replaceFile
// needs, by creating and removing an empty one.
func (u *Updater) probeWritable(dir string) error {
	probe, err := u.MkdirTemp(dir, "."+u.BinaryName+"-update-probe-*")
	if err != nil {
		return fmt.Errorf("install directory %s is not writable: %w", dir, err)
	}
	_ = u.RemoveAll(probe)
	return nil
}

// downloadAsset downloads the release asset matching pattern into a temporary
// directory and returns the path to that directory plus a cleanup function.
func (u *Updater) downloadAsset(tag, pattern string) (tmpDir string, cleanup func(), err error) {
	tmpDir, err = u.MkdirTemp("", u.BinaryName+"-update-*")
	if err != nil {
		return "", nil, fmt.Errorf("creating temp dir: %w", err)
	}
	cleanup = func() { _ = u.RemoveAll(tmpDir) }

	args := []string{"release", "download", tag, "--repo", u.Repo, "-p", pattern, "-D", tmpDir, "--clobber"}
	if dlErr := u.runGh(args...); dlErr != nil {
		cleanup()
		return "", nil, fmt.Errorf("downloading release: %w", dlErr)
	}
	return tmpDir, cleanup, nil
}

// runGh runs gh with its output passed through, or — during a deferred
// automatic update — captured, with gh's stderr folded into the error.
func (u *Updater) runGh(args ...string) error {
	if !u.quiet {
		return u.RunCmdPT("gh", args...)
	}
	_, err := u.RunCmd("gh", args...)
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if detail := strings.TrimSpace(string(exitErr.Stderr)); detail != "" {
			return fmt.Errorf("%w: %s", err, detail)
		}
	}
	return err
}

// installDirect replaces the binary in-place (no elevated privileges).
func (u *Updater) installDirect(tag, execPath, pattern string) error {
	tmpDir, cleanup, err := u.downloadAsset(tag, pattern)
	if err != nil {
		return err
	}
	defer cleanup()

	if err := u.replaceFile(filepath.Join(tmpDir, pattern), execPath); err != nil {
		return fmt.Errorf("replacing binary: %w", err)
	}

	u.regenerateCompletion()
	return nil
}

// installWithSudo downloads as the current user (preserving gh auth),
// then uses sudo install to place the binary under a privileged directory.
func (u *Updater) installWithSudo(tag, targetDir, pattern string) error {
	tmpDir, cleanup, err := u.downloadAsset(tag, pattern)
	if err != nil {
		return err
	}
	defer cleanup()

	_, _ = fmt.Fprintf(os.Stderr, "%s: installing to %s (requires sudo)\n",
		u.BinaryName, targetDir)

	owner, group := sudoInstallOwner(os.Getenv("USER"), runtime.GOOS, os.Getgid())

	src := filepath.Join(tmpDir, pattern)
	// The asset name carries a platform suffix on macOS; the command does not.
	dst := filepath.Join(targetDir, u.BinaryName)

	if err := u.RunCmdPT("sudo", "install", "-m", "755",
		"-o", owner, "-g", group, src, dst); err != nil {
		return fmt.Errorf("sudo install to %s: %w", dst, err)
	}

	u.regenerateCompletion()
	return nil
}

// sudoInstallOwner returns the owner and group `sudo install` gives the
// binary: the invoking user, or root when USER is unset, and on Linux the
// same-named group. macOS users have no group of their own (they share
// staff), so there the group is the numeric gid of the process.
func sudoInstallOwner(user, goos string, gid int) (owner, group string) {
	owner = user
	if owner == "" {
		owner = "root"
	}
	if goos == "darwin" {
		return owner, strconv.Itoa(gid)
	}
	return owner, owner
}

// replaceFile stages a complete, executable copy on the destination filesystem.
// Never copy over or unlink the live executable: failed staging or rename must
// leave the installed binary intact.
func (u *Updater) replaceFile(src, dst string) error {
	dir, err := u.MkdirTemp(filepath.Dir(dst), "."+filepath.Base(dst)+"-update-*")
	if err != nil {
		return fmt.Errorf("creating staging directory: %w", err)
	}
	defer func() { _ = u.RemoveAll(dir) }()

	staged := filepath.Join(dir, filepath.Base(dst))
	if err := u.CopyFile(src, staged); err != nil {
		return fmt.Errorf("staging binary: %w", err)
	}
	if err := u.ChmodFile(staged, 0o755); err != nil {
		return fmt.Errorf("chmod staged binary: %w", err)
	}
	if runtime.GOOS == "windows" {
		return u.replaceWithBackup(staged, dst)
	}
	return u.RenameFile(staged, dst)
}

// copyFile creates a new file using streaming I/O and flushes it before use.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("opening source: %w", err)
	}
	defer func() { _ = in.Close() }()

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		return fmt.Errorf("creating destination: %w", err)
	}

	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return fmt.Errorf("copying data: %w", err)
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return fmt.Errorf("syncing data: %w", err)
	}
	return out.Close()
}

// needsSudo returns true if dir is under /usr/ (requires elevated privileges).
func needsSudo(dir string) bool {
	return strings.HasPrefix(dir, "/usr/")
}

// binaryPattern returns the release asset name for the current platform.
func (u *Updater) binaryPattern() string {
	return releaseAssetName(u.BinaryName, runtime.GOOS, runtime.GOARCH)
}

// releaseAssetName returns the name a shared CLI tooling release gives the binary
// built for goos/goarch: <name>.exe on Windows, <name>-darwin-<arch> on macOS,
// which is published for both amd64 and arm64, and <name> on Linux.
func releaseAssetName(name, goos, goarch string) string {
	switch goos {
	case "windows":
		return name + ".exe"
	case "darwin":
		return name + "-darwin-" + goarch
	default:
		return name
	}
}

// regenerateCompletion writes bash completion to the configured path.
// Failures are logged but never fatal.
func (u *Updater) regenerateCompletion() {
	execPath, err := u.ResolveExec()
	if err != nil {
		return
	}

	out, err := u.RunCmd(execPath, "completion", "bash")
	if err != nil {
		return
	}

	dest := u.CompletionDest()
	_ = u.MkdirAll(filepath.Dir(dest), 0o755)
	_ = u.WriteFile(dest, []byte(out), 0o644)
}
