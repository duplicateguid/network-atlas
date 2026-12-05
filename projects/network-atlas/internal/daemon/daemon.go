package daemon

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"text/template"

	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/config"
	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/health"
)

const ServiceName = "network-atlas"

var (
	userHomeDir  = os.UserHomeDir
	osExecutable = os.Executable
	evalSymlinks = filepath.EvalSymlinks
	systemctlFn  = systemctlImpl
	lingerFn     = func() error { return exec.Command("loginctl", "enable-linger").Run() }
	healthyFn    = health.Probe
	isActiveFn   = func() bool {
		return exec.Command("systemctl", "--user", "is-active", "--quiet", ServiceName+".service").Run() == nil
	}
)

const serviceTemplate = `[Unit]
Description=Network Atlas local network dashboard
After=network.target

[Service]
Type=simple
ExecStart={{.Binary}} daemon foreground
Restart=on-failure
RestartSec=5
Environment=HOME={{.Home}}

[Install]
WantedBy=default.target
`

func Install(dataRoot string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	root, err := filepath.Abs(dataRoot)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	cfg.DataRoot = filepath.Join(root, "network-data")
	if err := config.Save(cfg); err != nil {
		return err
	}
	home, err := userHomeDir()
	if err != nil {
		return err
	}
	binary, err := osExecutable()
	if err != nil {
		return err
	}
	binary, err = evalSymlinks(binary)
	if err != nil {
		return err
	}
	unit, err := renderUnit(binary, home)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(UnitPath()), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(LogPath()), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(UnitPath(), unit, 0o644); err != nil {
		return err
	}
	if err := systemctlFn("daemon-reload"); err != nil {
		return err
	}
	if err := systemctlFn("enable", ServiceName); err != nil {
		return err
	}
	return Start()
}

func renderUnit(binary, home string) ([]byte, error) {
	tmpl, err := template.New("service").Parse(serviceTemplate)
	if err != nil {
		return nil, err
	}
	var output bytes.Buffer
	err = tmpl.Execute(&output, struct{ Binary, Home string }{systemdQuote(binary), systemdQuote(home)})
	return output.Bytes(), err
}

func systemdQuote(value string) string {
	return strconv.Quote(strings.ReplaceAll(value, "%", "%%"))
}

func Start() error {
	if err := systemctlFn("start", ServiceName); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if !healthyFn(cfg) {
		return fmt.Errorf("%s started but did not answer %s", ServiceName, health.Path)
	}
	return nil
}

func Stop() error { return systemctlFn("stop", ServiceName) }

func Restart() error {
	if err := systemctlFn("restart", ServiceName); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if !healthyFn(cfg) {
		return fmt.Errorf("%s restarted but did not answer %s", ServiceName, health.Path)
	}
	return nil
}

func Status(out io.Writer) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if isActiveFn() {
		fmt.Fprintf(out, "Network Atlas is active at %s\n", health.DisplayURL(cfg))
		return nil
	}
	fmt.Fprintln(out, "Network Atlas service is not running.")
	return nil
}

func Remove() error {
	_ = systemctlFn("stop", ServiceName)
	_ = systemctlFn("disable", ServiceName)
	if err := os.Remove(UnitPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return systemctlFn("daemon-reload")
}

func IsActive() bool     { return isActiveFn() }
func EnableLinger() bool { return lingerFn() == nil }

func UnitPath() string {
	return filepath.Join(filepath.Dir(config.ConfigDir()), "systemd", "user", ServiceName+".service")
}

func LogPath() string { return filepath.Join(config.StateDir(), "logs", "network-atlas.log") }

func Logs(w io.Writer, lines int, follow bool) error {
	args := []string{"-n", strconv.Itoa(lines)}
	if follow {
		args = append(args, "-f")
	}
	args = append(args, LogPath())
	cmd := exec.Command("tail", args...)
	cmd.Stdout = w
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

func systemctlImpl(args ...string) error {
	cmd := exec.Command("systemctl", append([]string{"--user"}, args...)...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
