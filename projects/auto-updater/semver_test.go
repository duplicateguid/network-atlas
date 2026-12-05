package autoupdater

import "testing"

func TestParseSemver(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name                        string
		input                       string
		wantMajor, wantMinor, patch int
		wantPre                     string
	}{
		{"bare", "1.0.0", 1, 0, 0, ""},
		{"v-prefix", "v1.0.0", 1, 0, 0, ""},
		{"with-pre", "1.2.3-beta.1", 1, 2, 3, "beta.1"},
		{"v-prefix-small", "v0.3.1", 0, 3, 1, ""},
		{"empty", "", 0, 0, 0, ""},
		{"invalid", "invalid", 0, 0, 0, ""},
		{"two-parts", "1.2", 1, 2, 0, ""},
		{"one-part", "3", 3, 0, 0, ""},
		{"v-with-pre", "v2.0.0-rc.1", 2, 0, 0, "rc.1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := parseSemver(tc.input)
			if got.major != tc.wantMajor || got.minor != tc.wantMinor || got.patch != tc.patch || got.pre != tc.wantPre {
				t.Errorf("parseSemver(%q) = {%d,%d,%d,%q}, want {%d,%d,%d,%q}",
					tc.input, got.major, got.minor, got.patch, got.pre,
					tc.wantMajor, tc.wantMinor, tc.patch, tc.wantPre)
			}
		})
	}
}

func TestCompareSemver(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		a, b string
		want int
	}{
		{"equal", "1.0.0", "1.0.0", 0},
		{"a-less-major", "1.0.0", "2.0.0", -1},
		{"a-greater-major", "2.0.0", "1.0.0", 1},
		{"a-less-minor", "1.0.0", "1.1.0", -1},
		{"a-greater-minor", "1.1.0", "1.0.0", 1},
		{"a-less-patch", "1.0.0", "1.0.1", -1},
		{"a-greater-patch", "1.0.1", "1.0.0", 1},
		{"pre-vs-release", "1.0.0-beta.1", "1.0.0", -1},
		{"release-vs-pre", "1.0.0", "1.0.0-beta.1", 1},
		{"mixed-v-prefix", "v1.0.0", "1.0.0", 0},
		{"both-v-prefix", "v1.2.0", "v1.1.0", 1},
		{"pre-numeric-order", "1.0.0-alpha.1", "1.0.0-alpha.2", -1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := compareSemver(tc.a, tc.b)
			if got != tc.want {
				t.Errorf("compareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestIsNewer(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name            string
		current, latest string
		want            bool
	}{
		{"same", "1.0.0", "1.0.0", false},
		{"newer", "1.0.0", "1.1.0", true},
		{"older", "1.1.0", "1.0.0", false},
		{"pre-release-same-ver", "1.0.0", "1.0.0-beta.1", false},
		{"current-pre-latest-release", "1.0.0-beta.1", "1.0.0", true},
		{"empty-current", "", "1.0.0", true},
		{"empty-latest", "1.0.0", "", false},
		{"mixed-v-prefix", "v1.0.0", "1.1.0", true},
		{"both-v-prefix", "v1.0.0", "v1.0.0", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := isNewer(tc.current, tc.latest)
			if got != tc.want {
				t.Errorf("isNewer(%q, %q) = %v, want %v", tc.current, tc.latest, got, tc.want)
			}
		})
	}
}

func TestComparePrerelease(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		a, b string
		want int
	}{
		{"both-empty", "", "", 0},
		{"a-empty-release", "", "beta", 1},
		{"b-empty-release", "beta", "", -1},
		{"numeric", "1", "2", -1},
		{"alpha-equal", "alpha", "alpha", 0},
		{"alpha-less", "alpha", "beta", -1},
		{"alpha-greater", "beta", "alpha", 1},
		{"mixed-numeric-alpha", "1", "alpha", -1},
		{"longer-wins", "alpha.1", "alpha.1.2", -1},
		{"shorter-has-fewer", "alpha.1.2", "alpha.1", 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := comparePrerelease(tc.a, tc.b)
			if got != tc.want {
				t.Errorf("comparePrerelease(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestCompareOneID(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		a, b string
		want int
	}{
		{"both-numeric-equal", "1", "1", 0},
		{"both-numeric-less", "1", "2", -1},
		{"both-numeric-greater", "3", "2", 1},
		{"both-alpha-equal", "abc", "abc", 0},
		{"both-alpha-less", "abc", "def", -1},
		{"both-alpha-greater", "def", "abc", 1},
		{"numeric-vs-alpha", "1", "abc", -1},
		{"alpha-vs-numeric", "abc", "1", 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := compareOneID(tc.a, tc.b)
			if got != tc.want {
				t.Errorf("compareOneID(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestNumericID(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		input  string
		wantN  int
		wantOK bool
	}{
		{"valid-zero", "0", 0, true},
		{"valid-pos", "42", 42, true},
		{"invalid-alpha", "abc", 0, false},
		{"invalid-mixed", "12a", 0, false},
		{"empty", "", 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			n, ok := numericID(tc.input)
			if n != tc.wantN || ok != tc.wantOK {
				t.Errorf("numericID(%q) = (%d, %v), want (%d, %v)", tc.input, n, ok, tc.wantN, tc.wantOK)
			}
		})
	}
}
