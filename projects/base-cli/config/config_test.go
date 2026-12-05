package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOptions_name(t *testing.T) {
	tests := []struct {
		name string
		o    Options
		want string
	}{
		{"empty defaults to config", Options{}, "config"},
		{"explicit name is preserved", Options{Name: "settings"}, "settings"},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.o.name(); got != tt.want {
				t.Errorf("name() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestOptions_fileType(t *testing.T) {
	tests := []struct {
		name string
		o    Options
		want string
	}{
		{"empty defaults to yaml", Options{}, DefaultType},
		{"explicit type is preserved", Options{Type: "json"}, "json"},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.o.fileType(); got != tt.want {
				t.Errorf("fileType() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestOptions_Path(t *testing.T) {
	o := Options{Dir: "/tmp/foo", Name: "bar", Type: "json"}
	want := filepath.Join("/tmp/foo", "bar.json")
	if got := o.Path(); got != want {
		t.Errorf("Path() = %q, want %q", got, want)
	}
}

func TestLoad_MissingFileIsNotAnError(t *testing.T) {
	dir := t.TempDir()
	v, err := Load(Options{Dir: dir, Defaults: map[string]any{"greeting": "hi"}})
	if err != nil {
		t.Fatalf("Load() error = %v, want nil for a missing config file", err)
	}
	if got := v.GetString("greeting"); got != "hi" {
		t.Errorf("GetString(greeting) = %q, want %q", got, "hi")
	}
}

func TestLoad_ReadsExistingFile(t *testing.T) {
	dir := t.TempDir()
	content := []byte("key: value\n")
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), content, FileMode); err != nil {
		t.Fatalf("writing fixture config: %v", err)
	}
	v, err := Load(Options{Dir: dir})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got := v.GetString("key"); got != "value" {
		t.Errorf("GetString(key) = %q, want %q", got, "value")
	}
}

func TestLoad_EnvBinding(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MYCLI_TOKEN", "secret")
	v, err := Load(Options{Dir: dir, EnvPrefix: "MYCLI"})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got := v.GetString("token"); got != "secret" {
		t.Errorf("GetString(token) = %q, want %q", got, "secret")
	}
}

func TestLoad_MalformedFileIsAnError(t *testing.T) {
	dir := t.TempDir()
	// Invalid YAML: a tab character used for indentation.
	bad := []byte("key:\n\tvalue: 1\n")
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), bad, FileMode); err != nil {
		t.Fatalf("writing fixture config: %v", err)
	}
	if _, err := Load(Options{Dir: dir}); err == nil {
		t.Fatal("Load() error = nil, want a parse error for malformed YAML")
	}
}

func TestWrite_CreatesDirAndFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "config-dir")
	o := Options{Dir: dir, Name: "settings"}

	type payload struct {
		Key string `yaml:"key"`
	}
	if err := Write(o, payload{Key: "value"}); err != nil {
		t.Fatalf("Write() error = %v", err)
	}

	data, err := os.ReadFile(o.Path())
	if err != nil {
		t.Fatalf("reading written config: %v", err)
	}
	if got := string(data); got != "key: value\n" {
		t.Errorf("written config = %q, want %q", got, "key: value\n")
	}

	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat config dir: %v", err)
	}
	if info.Mode().Perm() != DirMode {
		t.Errorf("config dir mode = %v, want %v", info.Mode().Perm(), DirMode)
	}
}

func TestWrite_DirCreationFails(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("running as root: permission checks that this test relies on are bypassed")
	}
	// Use a file (not a directory) as the parent of Dir, so MkdirAll fails.
	parent := t.TempDir()
	blocker := filepath.Join(parent, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("writing blocker file: %v", err)
	}
	o := Options{Dir: filepath.Join(blocker, "config-dir")}
	if err := Write(o, map[string]string{"key": "value"}); err == nil {
		t.Fatal("Write() error = nil, want a directory-creation error")
	}
}

func TestWrite_EnforcesModes(t *testing.T) {
	const (
		worldReadableFile os.FileMode = 0o644
		worldReadableDir  os.FileMode = 0o755
	)

	tests := []struct {
		name string
		// A zero mode means "do not pre-create this artefact", so Write sees a
		// fresh path rather than an existing one.
		preDirMode  os.FileMode
		preFileMode os.FileMode
	}{
		{name: "created dir and file get the documented modes"},
		{name: "existing world-readable dir is tightened to DirMode", preDirMode: worldReadableDir},
		{name: "existing world-readable file is tightened to FileMode", preDirMode: worldReadableDir, preFileMode: worldReadableFile},
		{name: "existing artefacts already at the documented modes stay there", preDirMode: DirMode, preFileMode: FileMode},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			o := Options{Dir: filepath.Join(t.TempDir(), "config-dir")}
			prepareConfigArtefacts(t, o, tt.preDirMode, tt.preFileMode)

			if err := Write(o, map[string]string{"key": "value"}); err != nil {
				t.Fatalf("Write() error = %v", err)
			}

			assertMode(t, o.Dir, DirMode)
			assertMode(t, o.Path(), FileMode)
		})
	}
}

// prepareConfigArtefacts pre-creates the config dir and/or file at the given
// modes, skipping either when its mode is zero.
func prepareConfigArtefacts(t *testing.T, o Options, dirMode, fileMode os.FileMode) {
	t.Helper()
	if dirMode == 0 {
		return
	}
	if err := os.MkdirAll(o.Dir, dirMode); err != nil {
		t.Fatalf("pre-creating config dir: %v", err)
	}
	if err := os.Chmod(o.Dir, dirMode); err != nil {
		t.Fatalf("pre-setting config dir mode: %v", err)
	}
	if fileMode == 0 {
		return
	}
	if err := os.WriteFile(o.Path(), []byte("key: stale\n"), fileMode); err != nil {
		t.Fatalf("pre-creating config file: %v", err)
	}
	if err := os.Chmod(o.Path(), fileMode); err != nil {
		t.Fatalf("pre-setting config file mode: %v", err)
	}
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Errorf("%s mode = %v, want %v", path, got, want)
	}
}
