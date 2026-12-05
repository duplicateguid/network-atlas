// Package preflight checks that the external tools a command shells out to are
// installed and within a supported version range, before the command runs.
//
// A CLI declares a table of Tools (probe argv, version regexp, semver range,
// per-OS fix hints) and tags each command with the tools it needs through
// Require. From base-cli's Setup hook it calls Check, which warns locally and
// fails when CI is set. Passes are cached for 24 hours, keyed by tool, path and
// binary mtime, so the version probes cost nothing on the hot path.
//
// The package has no dependency on any CLI built on it.
package preflight

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// Status is the outcome of checking one tool.
type Status int

// The statuses a checked tool can be in.
const (
	// InRange: installed and within the supported range.
	InRange Status = iota
	// OutOfRange: installed, but the version is outside the supported range.
	OutOfRange
	// Missing: not found on PATH.
	Missing
	// Unrecognized: ran, but the output did not yield a parsable version.
	Unrecognized
	// Unverifiable: found, but the version probe could not be run.
	Unverifiable
)

// String returns the lower-case status name.
func (s Status) String() string {
	switch s {
	case InRange:
		return "in-range"
	case OutOfRange:
		return "out-of-range"
	case Missing:
		return "missing"
	case Unrecognized:
		return "unrecognized"
	case Unverifiable:
		return "unverifiable"
	default:
		return "unknown"
	}
}

// Hints are install or upgrade instructions per operating system.
type Hints struct {
	Windows string
	Darwin  string
	Linux   string
}

// For returns the hint for a GOOS value, falling back to the Linux hint.
func (h Hints) For(goos string) string {
	switch goos {
	case "windows":
		return h.Windows
	case "darwin":
		return h.Darwin
	default:
		return h.Linux
	}
}

// Tool describes one external dependency.
type Tool struct {
	// Name identifies the tool in Require calls and output.
	Name string
	// Binaries are the executables tried in order; empty means Name.
	Binaries []string
	// Version is the argv (after the binary) that prints the version. Empty
	// means presence is all that is checked.
	Version []string
	// Pattern is a regexp whose first capture group is the version. Empty
	// means the first "N.N" or "N.N.N" in the output.
	Pattern string
	// Range is a semver constraint such as ">=2.40.0 <3". Empty accepts any.
	Range string
	// Optional tools never block a command and stay silent when missing.
	Optional bool
	// Health is an optional argv (after the binary) run once the version is in
	// range; a failure is reported as a warning, e.g. {"auth", "status"}.
	Health []string
	// HealthHint is shown when Health fails.
	HealthHint string
	// Hints are the per-OS install instructions.
	Hints Hints
}

func (t Tool) binaries() []string {
	if len(t.Binaries) > 0 {
		return t.Binaries
	}
	return []string{t.Name}
}

// Result is the outcome of checking one tool.
type Result struct {
	Name     string `json:"name"`
	Optional bool   `json:"optional,omitempty"`
	Status   Status `json:"-"`
	// StatusName is Status as text, for JSON consumers.
	StatusName string `json:"status"`
	Binary     string `json:"binary,omitempty"`
	Path       string `json:"path,omitempty"`
	Version    string `json:"version,omitempty"`
	Range      string `json:"range,omitempty"`
	Detail     string `json:"detail,omitempty"`
	// Warning is a failed Health probe on an otherwise in-range tool.
	Warning string `json:"warning,omitempty"`
	Hint    string `json:"hint,omitempty"`
	Cached  bool   `json:"cached,omitempty"`
}

// Blocking reports whether the result must stop a command in CI.
func (r Result) Blocking() bool {
	return !r.Optional && (r.Status == Missing || r.Status == OutOfRange)
}

// Clean reports an in-range tool with no warning.
func (r Result) Clean() bool { return r.Status == InRange && r.Warning == "" }

// Message is the one-line human description, without the hint.
func (r Result) Message() string {
	if r.Warning != "" {
		return r.Name + ": " + r.Warning
	}
	return r.Name + " " + r.Detail
}

// Runner runs a probe and returns its combined stdout and stderr. A non-nil
// error means the process could not start or exited non-zero; the output is
// still returned.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

// ExecRunner is the os/exec-backed Runner.
type ExecRunner struct{}

// Run implements Runner.
func (ExecRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput() //nolint:gosec // probe argv comes from the CLI's own table
}

// DefaultCacheTTL is how long a pass is trusted.
const DefaultCacheTTL = 24 * time.Hour

const (
	defaultProbeTimeout = 10 * time.Second
	cacheFile           = "preflight-pass.json"
	defaultPattern      = `(\d+\.\d+(?:\.\d+)?)`
)

// Checker evaluates tools. The zero value of every seam selects the real one.
type Checker struct {
	Tools    []Tool
	LookPath func(string) (string, error)
	Runner   Runner
	// GOOS selects the fix hint; default runtime.GOOS.
	GOOS string
	Now  func() time.Time
	// Mtime reads a file's modification time for the cache key.
	Mtime func(path string) (time.Time, error)
	// CacheDir holds the pass cache; empty disables caching.
	CacheDir     string
	CacheTTL     time.Duration
	ProbeTimeout time.Duration
}

func (c *Checker) lookPath(name string) (string, error) {
	if c.LookPath != nil {
		return c.LookPath(name)
	}
	return exec.LookPath(name)
}

func (c *Checker) runner() Runner {
	if c.Runner != nil {
		return c.Runner
	}
	return ExecRunner{}
}

func (c *Checker) goos() string {
	if c.GOOS != "" {
		return c.GOOS
	}
	return runtime.GOOS
}

func (c *Checker) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Checker) mtime(path string) (time.Time, error) {
	if c.Mtime != nil {
		return c.Mtime(path)
	}
	fi, err := os.Stat(path)
	if err != nil {
		return time.Time{}, err
	}
	return fi.ModTime(), nil
}

func (c *Checker) ttl() time.Duration {
	if c.CacheTTL > 0 {
		return c.CacheTTL
	}
	return DefaultCacheTTL
}

func (c *Checker) timeout() time.Duration {
	if c.ProbeTimeout > 0 {
		return c.ProbeTimeout
	}
	return defaultProbeTimeout
}

func (c *Checker) tool(name string) (Tool, bool) {
	for _, t := range c.Tools {
		if t.Name == name {
			return t, true
		}
	}
	return Tool{}, false
}

// CheckAll checks the named tools, or every tool in the table when names is
// empty, returning one Result per tool in order.
func (c *Checker) CheckAll(ctx context.Context, names ...string) []Result {
	if len(names) == 0 {
		for _, t := range c.Tools {
			names = append(names, t.Name)
		}
	}
	cache := c.loadCache()
	results := make([]Result, 0, len(names))
	dirty := false
	for _, name := range names {
		r, stored := c.check(ctx, name, cache)
		dirty = dirty || stored
		r.StatusName = r.Status.String()
		results = append(results, r)
	}
	if dirty {
		c.saveCache(cache)
	}
	return results
}

// Check checks a single tool.
func (c *Checker) Check(ctx context.Context, name string) Result {
	return c.CheckAll(ctx, name)[0]
}

func (c *Checker) check(ctx context.Context, name string, cache cacheData) (Result, bool) {
	t, ok := c.tool(name)
	if !ok {
		return Result{Name: name, Status: Unverifiable, Detail: "has no preflight entry"}, false
	}
	r := Result{Name: t.Name, Optional: t.Optional, Range: t.Range}
	path, bin := c.locate(t)
	if path == "" {
		r.Status = Missing
		r.Detail = "not found"
		if len(t.Binaries) > 0 && t.Binaries[0] != t.Name {
			r.Detail = fmt.Sprintf("(%s) not found", t.Binaries[0])
		}
		r.Hint = t.Hints.For(c.goos())
		return r, false
	}
	r.Path, r.Binary = path, bin

	key := c.cacheKey(t, path)
	if hit, ok := cache.fresh(key, c.now(), c.ttl()); ok {
		r.Status, r.Version, r.Cached = InRange, hit.Version, true
		r.Detail = describe(hit.Version, t.Range)
		return r, false
	}
	c.probe(ctx, t, &r)
	if r.Status == InRange && r.Warning == "" && key != "" {
		cache.Passes[key] = cacheEntry{At: c.now(), Version: r.Version}
		return r, true
	}
	return r, false
}

func (c *Checker) locate(t Tool) (path, binary string) {
	for _, b := range t.binaries() {
		if p, err := c.lookPath(b); err == nil {
			return p, b
		}
	}
	return "", ""
}

func (c *Checker) probe(ctx context.Context, t Tool, r *Result) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	if len(t.Version) == 0 {
		r.Status, r.Detail = InRange, "found"
	} else {
		c.probeVersion(ctx, t, r)
	}
	if r.Status == InRange && len(t.Health) > 0 {
		if _, err := c.runner().Run(ctx, r.Path, t.Health...); err != nil {
			r.Warning = fmt.Sprintf("`%s %s` failed", t.Name, strings.Join(t.Health, " "))
			r.Hint = t.HealthHint
		}
	}
}

func (c *Checker) probeVersion(ctx context.Context, t Tool, r *Result) {
	out, runErr := c.runner().Run(ctx, r.Path, t.Version...)
	pat := t.Pattern
	if pat == "" {
		pat = defaultPattern
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		r.Status, r.Detail = Unverifiable, fmt.Sprintf("has an invalid version pattern: %v", err)
		return
	}
	m := re.FindSubmatch(out)
	if len(m) < 2 {
		c.noVersion(t, r, out, runErr)
		return
	}
	v, perr := ParseVersion(string(m[1]))
	if perr != nil {
		if t.Range == "" && runErr == nil {
			r.Status, r.Detail = InRange, "found"
			return
		}
		r.Status, r.Detail = Unrecognized, fmt.Sprintf("reported an unparsable version %q", m[1])
		return
	}
	r.Version = v.String()
	cons, cerr := ParseConstraint(t.Range)
	switch {
	case cerr != nil:
		r.Status, r.Detail = Unverifiable, fmt.Sprintf("has an invalid range: %v", cerr)
	case cons.Satisfied(v):
		r.Status, r.Detail = InRange, describe(r.Version, t.Range)
	default:
		r.Status = OutOfRange
		r.Detail = fmt.Sprintf("%s is outside the supported range %s", r.Version, t.Range)
		r.Hint = t.Hints.For(c.goos())
	}
}

func (c *Checker) noVersion(t Tool, r *Result, out []byte, runErr error) {
	if runErr != nil {
		r.Status = Unverifiable
		r.Detail = fmt.Sprintf("could not run `%s %s`: %v", t.binaries()[0], strings.Join(t.Version, " "), runErr)
		return
	}
	if t.Range == "" {
		// nothing to compare against: a build without a release version is fine
		r.Status, r.Detail = InRange, "found"
		return
	}
	r.Status = Unrecognized
	r.Detail = fmt.Sprintf("version output not recognised (%s)", firstLine(out))
}

func describe(version, rng string) string {
	if rng == "" {
		return version
	}
	return fmt.Sprintf("%s (%s)", version, rng)
}

func firstLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 60 {
		s = s[:60] + "…"
	}
	return s
}

type cacheEntry struct {
	At      time.Time `json:"at"`
	Version string    `json:"version"`
}

type cacheData struct {
	Passes map[string]cacheEntry `json:"passes"`
}

func (d cacheData) fresh(key string, now time.Time, ttl time.Duration) (cacheEntry, bool) {
	e, ok := d.Passes[key]
	if !ok || key == "" || now.Sub(e.At) >= ttl || e.At.After(now) {
		return cacheEntry{}, false
	}
	return e, true
}

func (c *Checker) cacheKey(t Tool, path string) string {
	if c.CacheDir == "" {
		return ""
	}
	mt, err := c.mtime(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s|%s|%d|%s|%s", t.Name, path, mt.UnixNano(), t.Range, strings.Join(t.Health, " "))
}

func (c *Checker) loadCache() cacheData {
	d := cacheData{Passes: map[string]cacheEntry{}}
	if c.CacheDir == "" {
		return d
	}
	raw, err := os.ReadFile(filepath.Join(c.CacheDir, cacheFile))
	if err != nil {
		return d
	}
	var loaded cacheData
	if json.Unmarshal(raw, &loaded) != nil || loaded.Passes == nil {
		return d
	}
	return loaded
}

// saveCache is best-effort: a read-only or missing cache directory only costs
// the next run its probes.
func (c *Checker) saveCache(d cacheData) {
	if c.CacheDir == "" {
		return
	}
	for k, e := range d.Passes {
		if c.now().Sub(e.At) >= c.ttl() {
			delete(d.Passes, k)
		}
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return
	}
	if os.MkdirAll(c.CacheDir, 0o755) != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(c.CacheDir, cacheFile), raw, 0o600)
}
