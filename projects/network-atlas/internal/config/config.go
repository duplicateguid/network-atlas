package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

type Config struct {
	DataRoot      string     `yaml:"data_root"`
	ListenAddress string     `yaml:"listen_address"`
	ServerPort    int        `yaml:"server_port"`
	BarePort      int        `yaml:"bare_port,omitempty"`
	TLS           TLSConfig  `yaml:"tls"`
	AutoUpdate    *bool      `yaml:"auto_update,omitempty"`
	Scan          ScanConfig `yaml:"scan"`
	AI            AIConfig   `yaml:"ai"`
}

type TLSConfig struct {
	Enabled  *bool  `yaml:"enabled,omitempty"`
	CertFile string `yaml:"cert_file,omitempty"`
	KeyFile  string `yaml:"key_file,omitempty"`
}

func Default() *Config {
	return &Config{DataRoot: "network-data", ListenAddress: "127.0.0.1", ServerPort: 8000, Scan: defaultScan(), AI: defaultAI()}
}

func (c *Config) Validate() error {
	if c.ListenAddress == "" {
		return fmt.Errorf("listen_address cannot be empty")
	}
	if c.ServerPort < 1 || c.ServerPort > 65535 {
		return fmt.Errorf("server_port must be between 1 and 65535")
	}
	if c.BarePort < 0 || c.BarePort > 65535 {
		return fmt.Errorf("bare_port must be between 1 and 65535 when set")
	}
	if c.BarePort != 0 && c.BarePort == c.ServerPort {
		return fmt.Errorf("bare_port must differ from server_port")
	}
	if c.DataRoot == "" {
		return fmt.Errorf("data_root cannot be empty")
	}
	if (c.TLS.CertFile == "") != (c.TLS.KeyFile == "") {
		return fmt.Errorf("tls cert_file and key_file must be set together")
	}
	if err := c.Scan.Validate(); err != nil {
		return err
	}
	return c.AI.Validate()
}

func (t TLSConfig) ResolveEnabled(isWSL bool) bool {
	if t.Enabled != nil {
		return *t.Enabled
	}
	return !isWSL
}

func (c *Config) IsAutoUpdateEnabled() bool {
	return c.AutoUpdate == nil || *c.AutoUpdate
}

func ConfigDir() string {
	return filepath.Join(xdgDir("XDG_CONFIG_HOME", ".config"), "network-atlas")
}

func StateDir() string {
	return filepath.Join(xdgDir("XDG_STATE_HOME", filepath.Join(".local", "state")), "network-atlas")
}

func TLSDir() string { return filepath.Join(ConfigDir(), "tls") }

func Path() string { return filepath.Join(ConfigDir(), "config.yaml") }

func xdgDir(name, fallback string) string {
	if value := os.Getenv(name); filepath.IsAbs(value) {
		return value
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	return filepath.Join(home, fallback)
}

func Load() (*Config, error) { return LoadFrom(Path()) }

func LoadFrom(path string) (*Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return nil, fmt.Errorf("loading config: %w", err)
	}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("loading config: %w", err)
	}
	if cfg.ListenAddress == "" {
		cfg.ListenAddress = "127.0.0.1"
	}
	if cfg.ServerPort == 0 {
		cfg.ServerPort = 8000
	}
	if cfg.DataRoot == "" {
		cfg.DataRoot = "network-data"
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("loading config: %w", err)
	}
	return cfg, nil
}

func Save(cfg *Config) error { return SaveTo(cfg, Path()) }

func SaveTo(cfg *Config, path string) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return replaceFile(path, data)
}

// replaceFile writes a file in one step, so that another reader sees the old
// content or the new and never a part. It keeps the mode of an existing file,
// and writes through a symlink to it.
func replaceFile(path string, data []byte) error {
	mode := os.FileMode(0o644)
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	file, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	// After a rename there is nothing left to remove.
	defer func() { _ = os.Remove(file.Name()) }()
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Chmod(mode), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func (c *Config) AbsoluteDataRoot() (string, error) {
	return filepath.Abs(c.DataRoot)
}
