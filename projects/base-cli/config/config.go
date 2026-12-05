// Package config is the optional configuration loader behind base-cli's Setup
// hook. A CLI with no configuration ignores it entirely; one that has a YAML
// config file gets env binding, defaults, and first-run file creation without
// re-deriving the viper wiring.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/viper"
	"gopkg.in/yaml.v3"
)

// FileMode and DirMode are the permissions written config artefacts get. The
// config directory may hold credentials, so neither is group- or world-readable.
const (
	FileMode os.FileMode = 0o600
	DirMode  os.FileMode = 0o700
)

// DefaultType is the config file format base-cli-based CLIs use.
const DefaultType = "yaml"

// Options describes where a CLI's configuration lives and how it binds to the
// environment.
type Options struct {
	// Name is the config file's base name, without extension. Defaults to "config".
	Name string
	// Type is the file format. Defaults to DefaultType.
	Type string
	// Dir is the directory holding the config file. Required.
	Dir string
	// EnvPrefix, when set, binds <PREFIX>_<KEY> environment variables.
	EnvPrefix string
	// Defaults are applied before the file is read.
	Defaults map[string]any
}

func (o Options) name() string {
	if o.Name == "" {
		return "config"
	}
	return o.Name
}

func (o Options) fileType() string {
	if o.Type == "" {
		return DefaultType
	}
	return o.Type
}

// Path is the full path of the config file described by o.
func (o Options) Path() string {
	return filepath.Join(o.Dir, o.name()+"."+o.fileType())
}

// Load reads the configuration described by o.
//
// A missing config file is not an error: the returned viper still carries the
// defaults and any environment bindings, so a CLI can decide for itself whether
// the absent file is fatal.
func Load(o Options) (*viper.Viper, error) {
	v := viper.New()
	v.SetConfigName(o.name())
	v.SetConfigType(o.fileType())
	v.AddConfigPath(o.Dir)
	for key, value := range o.Defaults {
		v.SetDefault(key, value)
	}
	bindEnv(v, o.EnvPrefix)

	if err := v.ReadInConfig(); err != nil && !isNotFound(err) {
		return nil, fmt.Errorf("read config: %w", err)
	}
	return v, nil
}

// Write serialises value as YAML to o.Path(), creating the directory when
// needed. It is the counterpart of Load for an "init" command.
func Write(o Options, value any) error {
	if err := os.MkdirAll(o.Dir, DirMode); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	// MkdirAll is a no-op on an existing directory and its mode is masked by
	// the umask on create, so chmod unconditionally to hold the documented
	// DirMode invariant for a pre-existing config dir too.
	if err := os.Chmod(o.Dir, DirMode); err != nil {
		return fmt.Errorf("set config dir permissions: %w", err)
	}
	data, err := yaml.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	path := o.Path()
	if err := os.WriteFile(path, data, FileMode); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	// WriteFile only applies the mode when it creates the file, and even then
	// the process umask can clear bits from it. Chmod unconditionally so the
	// documented FileMode invariant holds for an overwritten file too.
	if err := os.Chmod(path, FileMode); err != nil {
		return fmt.Errorf("set config permissions: %w", err)
	}
	return nil
}

func bindEnv(v *viper.Viper, prefix string) {
	if prefix == "" {
		return
	}
	v.SetEnvPrefix(prefix)
	v.SetEnvKeyReplacer(strings.NewReplacer("-", "_", ".", "_"))
	v.AutomaticEnv()
}

// isNotFound reports whether err is viper's "no config file" signal, in either
// of the two shapes viper uses for it: its own sentinel type, or a plain
// filesystem not-exist error when the path was set explicitly.
func isNotFound(err error) bool {
	var notFound viper.ConfigFileNotFoundError
	return errors.As(err, &notFound) || errors.Is(err, os.ErrNotExist)
}
