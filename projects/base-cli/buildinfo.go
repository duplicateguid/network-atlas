package basecli

// Build-time variables injected via ldflags, e.g.
//
//	-X github.com/duplicateguid/network-atlas/projects/basecli.Version=<semver>
//	-X github.com/duplicateguid/network-atlas/projects/basecli.GitCommit=<short-sha>
//	-X github.com/duplicateguid/network-atlas/projects/basecli.BuildDate=<YYYY-MM-DD>
//	-X github.com/duplicateguid/network-atlas/projects/basecli.ReleaseVersion=<hub-semver>
//
// A CLI that keeps its own build variables (the six pre-existing ones do) can
// pass them through Options.Build instead and leave these at their defaults.
var (
	Version = DefaultVersion
	// ReleaseVersion is deliberately zero-valued rather than DefaultVersion so
	// that BuildInfo.resolve can fall through to BuildInfo.Version as
	// documented. Initialising it to "dev" would make it permanently non-empty
	// and that fallback unreachable, silently handing the auto-update check a
	// "dev" version to compare against the latest release.
	ReleaseVersion = ""
	GitCommit      = UnknownValue
	BuildDate      = UnknownValue
)

const (
	// DefaultVersion is the version reported by an un-stamped build.
	DefaultVersion = "dev"
	// UnknownValue is reported for build metadata absent from an un-stamped build.
	UnknownValue = "unknown"
)

// BuildInfo carries the build-time identity of a CLI.
//
// ReleaseVersion is the version of the containing hub release, which may differ
// from the per-CLI Version. Only atlas stamps it today; it is optional. When
// neither this field nor the package-level ReleaseVersion ldflag var is set, it
// falls back to the resolved Version — which is itself the Version field, then
// the package-level Version ldflag var, then DefaultVersion.
type BuildInfo struct {
	Version        string
	ReleaseVersion string
	GitCommit      string
	BuildDate      string
}

// resolve fills empty fields from the package-level ldflag variables so that a
// consumer may stamp either location.
func (b BuildInfo) resolve() BuildInfo {
	// The ReleaseVersion fallback reuses the *resolved* version rather than the
	// raw b.Version field: a binary that stamps the package-level Version var
	// leaves b.Version empty, and falling through to DefaultVersion there would
	// hand Update.UseReleaseVersion a "dev" version to compare against the
	// latest release on every run.
	version := firstNonEmpty(b.Version, Version, DefaultVersion)
	return BuildInfo{
		Version:        version,
		ReleaseVersion: firstNonEmpty(b.ReleaseVersion, ReleaseVersion, version),
		GitCommit:      firstNonEmpty(b.GitCommit, GitCommit, UnknownValue),
		BuildDate:      firstNonEmpty(b.BuildDate, BuildDate, UnknownValue),
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
