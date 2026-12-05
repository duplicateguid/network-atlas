package preflight

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeRunner struct {
	out   map[string]string // keyed by "name arg arg"
	err   map[string]error
	calls []string
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	key := strings.TrimSpace(name + " " + strings.Join(args, " "))
	f.calls = append(f.calls, key)
	return []byte(f.out[key]), f.err[key]
}

func lookIn(paths map[string]string) func(string) (string, error) {
	return func(n string) (string, error) {
		if p, ok := paths[n]; ok {
			return p, nil
		}
		return "", errors.New("not found")
	}
}

var ghTool = Tool{
	Name: "gh", Version: []string{"--version"}, Pattern: `gh version (\d+\.\d+\.\d+)`, Range: ">=2.40.0 <3",
	Health: []string{"auth", "status"}, HealthHint: "run: gh auth login",
	Hints: Hints{Windows: "winget install GitHub.cli", Darwin: "brew install gh", Linux: "apt install gh"},
}

func TestParseVersion(t *testing.T) {
	tests := []struct {
		in      string
		want    Version
		wantErr bool
	}{
		{"1.2.3", Version{1, 2, 3}, false},
		{"v2.40", Version{2, 40, 0}, false},
		{"3", Version{3, 0, 0}, false},
		{"1.2.3-rc1", Version{1, 2, 3}, false},
		{"3.16.3+gabc", Version{3, 16, 3}, false},
		{"1.2.3.4", Version{1, 2, 3}, false},
		{"", Version{}, true},
		{"a.b", Version{}, true},
		{"1.-2", Version{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseVersion(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && got != tt.want {
				t.Errorf("got %v want %v", got, tt.want)
			}
		})
	}
}

func TestConstraint(t *testing.T) {
	tests := []struct {
		rng     string
		v       string
		want    bool
		wantErr bool
	}{
		{"", "0.0.1", true, false},
		{">=2.40.0", "2.40.0", true, false},
		{">=2.40.0", "2.39.9", false, false},
		{">=2.40.0 <3", "2.99.0", true, false},
		{">=2.40.0, <3", "3.0.0", false, false},
		{">1.0.0", "1.0.0", false, false},
		{"<=1.0.0", "1.0.0", true, false},
		{"=1.2.3", "1.2.3", true, false},
		{"==1.2.3", "1.2.4", false, false},
		{"!=1.2.3", "1.2.4", true, false},
		{"1.2.3", "1.2.3", true, false},
		{">=x", "1.0.0", false, true},
	}
	for _, tt := range tests {
		t.Run(tt.rng+"@"+tt.v, func(t *testing.T) {
			c, err := ParseConstraint(tt.rng)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			v, _ := ParseVersion(tt.v)
			if got := c.Satisfied(v); got != tt.want {
				t.Errorf("Satisfied = %v want %v", got, tt.want)
			}
		})
	}
}

func TestVersionString(t *testing.T) {
	if got := (Version{1, 2, 3}).String(); got != "1.2.3" {
		t.Errorf("got %q", got)
	}
}

func TestStatusString(t *testing.T) {
	for s, want := range map[Status]string{
		InRange: "in-range", OutOfRange: "out-of-range", Missing: "missing",
		Unrecognized: "unrecognized", Unverifiable: "unverifiable", Status(99): "unknown",
	} {
		if s.String() != want {
			t.Errorf("%d: got %q want %q", s, s.String(), want)
		}
	}
}

func TestHintsFor(t *testing.T) {
	h := Hints{Windows: "w", Darwin: "d", Linux: "l"}
	for goos, want := range map[string]string{"windows": "w", "darwin": "d", "linux": "l", "freebsd": "l"} {
		if got := h.For(goos); got != want {
			t.Errorf("%s: got %q", goos, got)
		}
	}
}

func TestCheckStatuses(t *testing.T) {
	probe := "/bin/gh --version"
	tests := []struct {
		name       string
		tool       Tool
		paths      map[string]string
		out        map[string]string
		errs       map[string]error
		goos       string
		wantStatus Status
		wantVer    string
		wantWarn   bool
		wantHint   string
	}{
		{name: "in range", tool: ghTool, paths: map[string]string{"gh": "/bin/gh"},
			out: map[string]string{probe: "gh version 2.45.0 (2024)", "/bin/gh auth status": "ok"}, wantStatus: InRange, wantVer: "2.45.0"},
		{name: "out of range low", tool: ghTool, paths: map[string]string{"gh": "/bin/gh"}, goos: "darwin",
			out: map[string]string{probe: "gh version 2.30.0"}, wantStatus: OutOfRange, wantVer: "2.30.0", wantHint: "brew install gh"},
		{name: "out of range high", tool: ghTool, paths: map[string]string{"gh": "/bin/gh"},
			out: map[string]string{probe: "gh version 3.0.0"}, wantStatus: OutOfRange, wantVer: "3.0.0", wantHint: "apt install gh"},
		{name: "missing windows", tool: ghTool, goos: "windows", wantStatus: Missing, wantHint: "winget install GitHub.cli"},
		{name: "unrecognized", tool: ghTool, paths: map[string]string{"gh": "/bin/gh"},
			out: map[string]string{probe: "weird output\nsecond"}, wantStatus: Unrecognized},
		{name: "unverifiable", tool: ghTool, paths: map[string]string{"gh": "/bin/gh"},
			errs: map[string]error{probe: errors.New("boom")}, wantStatus: Unverifiable},
		{name: "nonzero exit but parsable", tool: ghTool, paths: map[string]string{"gh": "/bin/gh"},
			out: map[string]string{probe: "gh version 2.45.0", "/bin/gh auth status": ""}, errs: map[string]error{"/bin/gh auth status": errors.New("x")},
			wantStatus: InRange, wantVer: "2.45.0", wantWarn: true, wantHint: "run: gh auth login"},
		{name: "presence only", tool: Tool{Name: "x"}, paths: map[string]string{"x": "/bin/x"}, wantStatus: InRange},
		{name: "bad pattern", tool: Tool{Name: "x", Version: []string{"-v"}, Pattern: "("}, paths: map[string]string{"x": "/bin/x"},
			wantStatus: Unverifiable},
		{name: "bad range", tool: Tool{Name: "x", Version: []string{"-v"}, Range: ">=q"}, paths: map[string]string{"x": "/bin/x"},
			out: map[string]string{"/bin/x -v": "1.2.3"}, wantStatus: Unverifiable, wantVer: "1.2.3"},
		{name: "unparsable captured", tool: Tool{Name: "x", Version: []string{"-v"}, Pattern: `v(\S+)`, Range: ">=1"}, paths: map[string]string{"x": "/bin/x"},
			out: map[string]string{"/bin/x -v": "vabc"}, wantStatus: Unrecognized},
		{name: "unparsable captured without range is fine", tool: Tool{Name: "x", Version: []string{"-v"}, Pattern: `v(\S+)`}, paths: map[string]string{"x": "/bin/x"},
			out: map[string]string{"/bin/x -v": "vabc"}, wantStatus: InRange},
		{name: "no match without range is fine", tool: Tool{Name: "x", Version: []string{"-v"}}, paths: map[string]string{"x": "/bin/x"},
			out: map[string]string{"/bin/x -v": "dev build"}, wantStatus: InRange},
		{name: "default pattern no range", tool: Tool{Name: "x", Version: []string{"-v"}}, paths: map[string]string{"x": "/bin/x"},
			out: map[string]string{"/bin/x -v": "tool 4.5 build"}, wantStatus: InRange, wantVer: "4.5.0"},
		{name: "alias binary", tool: Tool{Name: "kubelogin", Binaries: []string{"kubectl-oidc_login", "kubelogin"}},
			paths: map[string]string{"kubelogin": "/bin/kubelogin"}, wantStatus: InRange},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Checker{Tools: []Tool{tt.tool}, LookPath: lookIn(tt.paths), GOOS: tt.goos,
				Runner: &fakeRunner{out: tt.out, err: tt.errs}}
			r := c.Check(context.Background(), tt.tool.Name)
			if r.Status != tt.wantStatus {
				t.Fatalf("status = %v (%s), want %v", r.Status, r.Detail, tt.wantStatus)
			}
			if r.StatusName != tt.wantStatus.String() {
				t.Errorf("StatusName = %q", r.StatusName)
			}
			if r.Version != tt.wantVer {
				t.Errorf("version = %q want %q", r.Version, tt.wantVer)
			}
			if (r.Warning != "") != tt.wantWarn {
				t.Errorf("warning = %q", r.Warning)
			}
			if tt.wantHint != "" && r.Hint != tt.wantHint {
				t.Errorf("hint = %q want %q", r.Hint, tt.wantHint)
			}
		})
	}
}

func TestMissingAliasDetailAndUnknownTool(t *testing.T) {
	c := &Checker{Tools: []Tool{{Name: "kubelogin", Binaries: []string{"kubectl-oidc_login", "kubelogin"}}}, LookPath: lookIn(nil)}
	r := c.Check(context.Background(), "kubelogin")
	if r.Message() != "kubelogin (kubectl-oidc_login) not found" {
		t.Errorf("message = %q", r.Message())
	}
	u := c.Check(context.Background(), "nope")
	if u.Status != Unverifiable || !strings.Contains(u.Message(), "no preflight entry") {
		t.Errorf("unknown tool: %+v", u)
	}
}

func TestResultFlags(t *testing.T) {
	tests := []struct {
		r        Result
		blocking bool
		clean    bool
	}{
		{Result{Status: Missing}, true, false},
		{Result{Status: OutOfRange}, true, false},
		{Result{Status: Missing, Optional: true}, false, false},
		{Result{Status: Unrecognized}, false, false},
		{Result{Status: Unverifiable}, false, false},
		{Result{Status: InRange}, false, true},
		{Result{Status: InRange, Warning: "w"}, false, false},
	}
	for i, tt := range tests {
		if tt.r.Blocking() != tt.blocking || tt.r.Clean() != tt.clean {
			t.Errorf("%d: blocking=%v clean=%v", i, tt.r.Blocking(), tt.r.Clean())
		}
	}
}

func TestCacheHitExpiryAndKey(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	mtime := now.Add(-time.Hour)
	fr := &fakeRunner{out: map[string]string{"/bin/gh --version": "gh version 2.45.0", "/bin/gh auth status": "ok"}}
	c := &Checker{Tools: []Tool{ghTool}, LookPath: lookIn(map[string]string{"gh": "/bin/gh"}), Runner: fr,
		CacheDir: dir, Now: func() time.Time { return now }, Mtime: func(string) (time.Time, error) { return mtime, nil }}

	if r := c.Check(context.Background(), "gh"); r.Cached || r.Status != InRange {
		t.Fatalf("first: %+v", r)
	}
	if len(fr.calls) != 2 {
		t.Fatalf("calls = %v", fr.calls)
	}
	if _, err := os.Stat(filepath.Join(dir, cacheFile)); err != nil {
		t.Fatalf("cache not written: %v", err)
	}
	r := c.Check(context.Background(), "gh")
	if !r.Cached || r.Version != "2.45.0" || len(fr.calls) != 2 {
		t.Fatalf("second should hit cache: %+v calls=%v", r, fr.calls)
	}

	tests := []struct {
		name   string
		mutate func()
	}{
		{"expired", func() { c.Now = func() time.Time { return now.Add(25 * time.Hour) } }},
		{"mtime changed", func() { c.Mtime = func(string) (time.Time, error) { return mtime.Add(time.Second), nil } }},
		{"path changed", func() { c.LookPath = lookIn(map[string]string{"gh": "/usr/bin/gh"}) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := len(fr.calls)
			fr.out["/usr/bin/gh --version"] = "gh version 2.45.0"
			tt.mutate()
			if r := c.Check(context.Background(), "gh"); r.Cached {
				t.Errorf("must not be cached: %+v", r)
			}
			if len(fr.calls) == before {
				t.Error("expected a fresh probe")
			}
		})
	}
}

func TestCacheNotWrittenForFailuresAndTolerant(t *testing.T) {
	dir := t.TempDir()
	c := &Checker{Tools: []Tool{ghTool}, LookPath: lookIn(map[string]string{"gh": "/bin/gh"}),
		Runner:   &fakeRunner{out: map[string]string{"/bin/gh --version": "gh version 1.0.0"}},
		CacheDir: dir, Mtime: func(string) (time.Time, error) { return time.Time{}, nil }}
	if r := c.Check(context.Background(), "gh"); r.Status != OutOfRange {
		t.Fatalf("status %v", r.Status)
	}
	if _, err := os.Stat(filepath.Join(dir, cacheFile)); err == nil {
		t.Error("failure must not be cached")
	}

	// corrupt cache file and unwritable dir are tolerated
	if err := os.WriteFile(filepath.Join(dir, cacheFile), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.Runner = &fakeRunner{out: map[string]string{"/bin/gh --version": "gh version 2.45.0"}, err: map[string]error{}}
	if r := c.Check(context.Background(), "gh"); r.Status != InRange {
		t.Fatalf("status %v", r.Status)
	}
	blocker := filepath.Join(dir, "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	c.CacheDir = filepath.Join(blocker, "sub") // MkdirAll fails: parent is a file
	if r := c.Check(context.Background(), "gh"); r.Status != InRange {
		t.Fatalf("status %v", r.Status)
	}

	c.CacheDir = dir
	c.Mtime = func(string) (time.Time, error) { return time.Time{}, errors.New("stat") }
	if r := c.Check(context.Background(), "gh"); r.Cached {
		t.Error("no key, no cache")
	}
}

func TestCheckAllDefaultsToTable(t *testing.T) {
	c := &Checker{Tools: []Tool{{Name: "a"}, {Name: "b"}}, LookPath: lookIn(map[string]string{"a": "/a"})}
	rs := c.CheckAll(context.Background())
	if len(rs) != 2 || rs[0].Status != InRange || rs[1].Status != Missing {
		t.Fatalf("%+v", rs)
	}
}

func TestRealSeamsSmoke(t *testing.T) {
	c := &Checker{Tools: []Tool{{Name: "definitely-not-installed-xyz"}}}
	if r := c.Check(context.Background(), "definitely-not-installed-xyz"); r.Status != Missing {
		t.Errorf("status %v", r.Status)
	}
	if c.goos() == "" || c.now().IsZero() || c.timeout() <= 0 || c.ttl() <= 0 {
		t.Error("defaults not applied")
	}
	if _, err := c.mtime(filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Error("expected stat error")
	}
	f := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if mt, err := c.mtime(f); err != nil || mt.IsZero() {
		t.Errorf("mtime: %v %v", mt, err)
	}
	if _, err := (ExecRunner{}).Run(context.Background(), "definitely-not-installed-xyz"); err == nil {
		t.Error("expected start error")
	}
	if _, err := exeLookPath(c); err == nil {
		t.Error("expected lookpath error")
	}
}

func exeLookPath(c *Checker) (string, error) { return c.lookPath("definitely-not-installed-xyz") }
