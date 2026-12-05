package basecli

import "testing"

func TestBuildInfo_resolve(t *testing.T) {
	// Save and restore the package-level ldflag vars so this test does not
	// leak state into others that rely on their defaults.
	origVersion, origRelease, origCommit, origDate := Version, ReleaseVersion, GitCommit, BuildDate
	t.Cleanup(func() {
		Version, ReleaseVersion, GitCommit, BuildDate = origVersion, origRelease, origCommit, origDate
	})

	tests := []struct {
		name    string
		ldflags BuildInfo
		in      BuildInfo
		want    BuildInfo
	}{
		{
			name:    "all empty falls back to ldflag defaults",
			ldflags: BuildInfo{Version: DefaultVersion, ReleaseVersion: DefaultVersion, GitCommit: UnknownValue, BuildDate: UnknownValue},
			in:      BuildInfo{},
			want:    BuildInfo{Version: DefaultVersion, ReleaseVersion: DefaultVersion, GitCommit: UnknownValue, BuildDate: UnknownValue},
		},
		{
			name:    "explicit fields override ldflag defaults; a stamped package ReleaseVersion still wins over explicit Version",
			ldflags: BuildInfo{Version: "ldflag-version", ReleaseVersion: "ldflag-release", GitCommit: "ldflag-sha", BuildDate: "ldflag-date"},
			in:      BuildInfo{Version: "1.2.3", GitCommit: "abc123", BuildDate: "2024-01-01"},
			// Precedence is b.ReleaseVersion, then the package-level
			// ReleaseVersion ldflag var, then b.Version, then DefaultVersion.
			// A deliberately stamped package var therefore beats an explicit
			// Version, which is what atlas relies on.
			want: BuildInfo{Version: "1.2.3", ReleaseVersion: "ldflag-release", GitCommit: "abc123", BuildDate: "2024-01-01"},
		},
		{
			// With the package-level ReleaseVersion var now zero-valued by
			// default, this documented fallback is reachable in a real build
			// rather than only under a test that blanks the var.
			name:    "ReleaseVersion falls back to explicit Version when the package ReleaseVersion var is empty",
			ldflags: BuildInfo{Version: DefaultVersion, ReleaseVersion: "", GitCommit: UnknownValue, BuildDate: UnknownValue},
			in:      BuildInfo{Version: "1.2.3"},
			want:    BuildInfo{Version: "1.2.3", ReleaseVersion: "1.2.3", GitCommit: UnknownValue, BuildDate: UnknownValue},
		},
		{
			name:    "ReleaseVersion falls back to ldflag ReleaseVersion when both Version fields are empty",
			ldflags: BuildInfo{Version: DefaultVersion, ReleaseVersion: "hub-release", GitCommit: UnknownValue, BuildDate: UnknownValue},
			in:      BuildInfo{},
			want:    BuildInfo{Version: DefaultVersion, ReleaseVersion: "hub-release", GitCommit: UnknownValue, BuildDate: UnknownValue},
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			Version, ReleaseVersion, GitCommit, BuildDate = tt.ldflags.Version, tt.ldflags.ReleaseVersion, tt.ldflags.GitCommit, tt.ldflags.BuildDate
			got := tt.in.resolve()
			if got != tt.want {
				t.Errorf("resolve() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestFirstNonEmpty(t *testing.T) {
	tests := []struct {
		name   string
		values []string
		want   string
	}{
		{"no values", nil, ""},
		{"first non-empty wins", []string{"", "b", "c"}, "b"},
		{"all empty yields empty", []string{"", ""}, ""},
		{"first value already non-empty", []string{"a", "b"}, "a"},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			if got := firstNonEmpty(tt.values...); got != tt.want {
				t.Errorf("firstNonEmpty(%v) = %q, want %q", tt.values, got, tt.want)
			}
		})
	}
}

// TestReleaseVersionPackageDefaultIsEmpty guards the invariant that makes the
// documented ReleaseVersion -> Version fallback reachable in a real build.
// Initialising the package-level var to DefaultVersion instead would make it
// permanently non-empty, so a CLI stamping only Build.Version and enabling
// Update.UseReleaseVersion would compare "dev" against the latest release on
// every auto-update check.
func TestReleaseVersionPackageDefaultIsEmpty(t *testing.T) {
	if ReleaseVersion != "" {
		t.Fatalf("package ReleaseVersion default = %q, want \"\"", ReleaseVersion)
	}

	got := BuildInfo{Version: "1.2.3"}.resolve()
	if got.ReleaseVersion != "1.2.3" {
		t.Errorf("resolve().ReleaseVersion = %q, want %q (fallback to Version)", got.ReleaseVersion, "1.2.3")
	}
}

// TestBuildInfo_resolveStampingPermutations covers every supported way a binary
// can stamp its version: the Options.Build struct field, the package-level
// ldflag var, both, or neither. The release-version fallback must reuse the
// resolved version in all of them, so a binary stamping only the package-level
// Version var never compares "dev" against the latest release.
func TestBuildInfo_resolveStampingPermutations(t *testing.T) {
	const (
		fieldVersion   = "1.2.3"
		packageVersion = "4.5.6"
		fieldRelease   = "7.8.9"
		packageRelease = "hub-release"
	)

	origVersion, origRelease := Version, ReleaseVersion
	t.Cleanup(func() { Version, ReleaseVersion = origVersion, origRelease })

	tests := []struct {
		name           string
		fieldVersion   string
		packageVersion string
		fieldRelease   string
		packageRelease string
		wantVersion    string
		wantRelease    string
	}{
		{
			name:        "nothing stamped",
			wantVersion: DefaultVersion,
			wantRelease: DefaultVersion,
		},
		{
			name:         "struct Version only",
			fieldVersion: fieldVersion,
			wantVersion:  fieldVersion,
			wantRelease:  fieldVersion,
		},
		{
			name:           "package Version only",
			packageVersion: packageVersion,
			wantVersion:    packageVersion,
			wantRelease:    packageVersion,
		},
		{
			name:           "both Versions stamped: struct field wins",
			fieldVersion:   fieldVersion,
			packageVersion: packageVersion,
			wantVersion:    fieldVersion,
			wantRelease:    fieldVersion,
		},
		{
			name:         "struct ReleaseVersion only",
			fieldRelease: fieldRelease,
			wantVersion:  DefaultVersion,
			wantRelease:  fieldRelease,
		},
		{
			name:           "package ReleaseVersion only",
			packageRelease: packageRelease,
			wantVersion:    DefaultVersion,
			wantRelease:    packageRelease,
		},
		{
			name:           "both ReleaseVersions stamped: struct field wins",
			fieldRelease:   fieldRelease,
			packageRelease: packageRelease,
			wantVersion:    DefaultVersion,
			wantRelease:    fieldRelease,
		},
		{
			name:           "package Version with package ReleaseVersion",
			packageVersion: packageVersion,
			packageRelease: packageRelease,
			wantVersion:    packageVersion,
			wantRelease:    packageRelease,
		},
		{
			name:           "package Version with struct ReleaseVersion",
			packageVersion: packageVersion,
			fieldRelease:   fieldRelease,
			wantVersion:    packageVersion,
			wantRelease:    fieldRelease,
		},
		{
			name:           "everything stamped: struct fields win",
			fieldVersion:   fieldVersion,
			packageVersion: packageVersion,
			fieldRelease:   fieldRelease,
			packageRelease: packageRelease,
			wantVersion:    fieldVersion,
			wantRelease:    fieldRelease,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			Version, ReleaseVersion = tt.packageVersion, tt.packageRelease
			got := BuildInfo{Version: tt.fieldVersion, ReleaseVersion: tt.fieldRelease}.resolve()
			if got.Version != tt.wantVersion {
				t.Errorf("resolve().Version = %q, want %q", got.Version, tt.wantVersion)
			}
			if got.ReleaseVersion != tt.wantRelease {
				t.Errorf("resolve().ReleaseVersion = %q, want %q", got.ReleaseVersion, tt.wantRelease)
			}
		})
	}
}
