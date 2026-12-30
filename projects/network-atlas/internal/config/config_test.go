package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDefaultsAndOverrides(t *testing.T) {
	cfg, err := LoadFrom(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DataRoot != "network-data" || cfg.ListenAddress != "127.0.0.1" || cfg.ServerPort != 8000 || !cfg.TLS.ResolveEnabled(false) || cfg.TLS.ResolveEnabled(true) {
		t.Fatalf("unexpected defaults: %#v", cfg)
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("data_root: /tmp/atlas\nlisten_address: 0.0.0.0\nserver_port: 9443\nbare_port: 18443\ntls:\n  enabled: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DataRoot != "/tmp/atlas" || cfg.ServerPort != 9443 || cfg.BarePort != 18443 || !cfg.TLS.ResolveEnabled(true) {
		t.Fatalf("unexpected config: %#v", cfg)
	}
}

func TestSaveAndXDGPaths(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	if ConfigDir() != filepath.Join(root, "config", "network-atlas") || StateDir() != filepath.Join(root, "state", "network-atlas") {
		t.Fatalf("unexpected XDG paths: %s %s", ConfigDir(), StateDir())
	}
	cfg := Default()
	if err := Save(cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load()
	if err != nil || loaded.ServerPort != 8000 {
		t.Fatalf("loaded=%#v err=%v", loaded, err)
	}
}

func TestHelpersAndLoadErrors(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	if TLSDir() != filepath.Join(ConfigDir(), "tls") {
		t.Fatal("unexpected TLS directory")
	}
	cfg := Default()
	if !cfg.IsAutoUpdateEnabled() {
		t.Fatal("updates should default on")
	}
	disabled := false
	cfg.AutoUpdate = &disabled
	if cfg.IsAutoUpdateEnabled() {
		t.Fatal("updates should be disabled")
	}
	absolute, err := cfg.AbsoluteDataRoot()
	if err != nil || !filepath.IsAbs(absolute) {
		t.Fatalf("root=%q err=%v", absolute, err)
	}
	bad := filepath.Join(t.TempDir(), "bad.yaml")
	if err := os.WriteFile(bad, []byte("tls: ["), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFrom(bad); err == nil {
		t.Fatal("expected YAML error")
	}
	if err := os.WriteFile(bad, []byte("server_port: 70000"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFrom(bad); err == nil {
		t.Fatal("expected port error")
	}
	if err := os.WriteFile(bad, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadFrom(bad)
	if err != nil || loaded.ServerPort != 8000 || loaded.ListenAddress != "127.0.0.1" || loaded.DataRoot != "network-data" {
		t.Fatalf("defaults not restored: %#v %v", loaded, err)
	}
	t.Setenv("XDG_CONFIG_HOME", "relative")
	if filepath.IsAbs(xdgDir("XDG_CONFIG_HOME", ".config")) == false {
		t.Fatal("relative XDG path was not replaced")
	}
}

func TestValidate(t *testing.T) {
	for _, mutate := range []func(*Config){
		func(c *Config) { c.ServerPort = -1 },
		func(c *Config) { c.BarePort = -1 },
		func(c *Config) { c.BarePort = 70000 },
		func(c *Config) { c.BarePort = c.ServerPort },
		func(c *Config) { c.DataRoot = "" },
		func(c *Config) { c.TLS.CertFile = "cert.pem" },
	} {
		cfg := Default()
		mutate(cfg)
		if err := cfg.Validate(); err == nil {
			t.Fatalf("expected invalid config: %#v", cfg)
		}
	}
}

func TestSaveReplacesTheFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	link := filepath.Join(dir, "linked.yaml")
	if err := os.WriteFile(path, []byte("server_port: 9000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	cfg := Default()
	cfg.ServerPort = 9001
	if err := SaveTo(cfg, link); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link was replaced: %v, %v", info, err)
	}
	info, err = os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, %v", info, err)
	}
	loaded, err := LoadFrom(path)
	if err != nil || loaded.ServerPort != 9001 {
		t.Fatalf("loaded = %d, %v", loaded.ServerPort, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 2 {
		t.Fatalf("left behind: %v, %v", entries, err)
	}
	if err := SaveTo(cfg, dir); err == nil {
		t.Fatal("a directory was replaced")
	}
}
