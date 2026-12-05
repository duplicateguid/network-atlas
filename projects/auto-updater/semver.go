package autoupdater

import (
	"cmp"
	"strconv"
	"strings"
)

// semver holds a parsed semantic version.
type semver struct {
	major, minor, patch int
	pre                 string // empty for release versions
}

// parseSemver parses "v1.2.3", "1.2.3", or "1.2.3-beta.1" into components.
func parseSemver(v string) semver {
	v = strings.TrimPrefix(v, "v")

	var s semver
	if idx := strings.IndexByte(v, '-'); idx >= 0 {
		s.pre = v[idx+1:]
		v = v[:idx]
	}

	parts := strings.Split(v, ".")
	if len(parts) >= 1 {
		s.major, _ = strconv.Atoi(parts[0])
	}
	if len(parts) >= 2 {
		s.minor, _ = strconv.Atoi(parts[1])
	}
	if len(parts) >= 3 {
		s.patch, _ = strconv.Atoi(parts[2])
	}
	return s
}

// isNewer returns true if latest is a newer version than current.
func isNewer(current, latest string) bool {
	return compareSemver(latest, current) > 0
}

// compareSemver compares two semver strings following semver 2.0.0 precedence.
// Returns -1 if a < b, 0 if a == b, 1 if a > b.
func compareSemver(a, b string) int {
	sa := parseSemver(a)
	sb := parseSemver(b)

	if d := cmp.Compare(sa.major, sb.major); d != 0 {
		return d
	}
	if d := cmp.Compare(sa.minor, sb.minor); d != 0 {
		return d
	}
	if d := cmp.Compare(sa.patch, sb.patch); d != 0 {
		return d
	}

	return comparePrerelease(sa.pre, sb.pre)
}

// comparePrerelease compares two pre-release strings per semver 2.0.0 §11:
//   - A release (empty pre) has higher precedence than any pre-release.
//   - Dot-separated identifiers are compared left-to-right.
func comparePrerelease(a, b string) int {
	if a == b {
		return 0
	}
	if a == "" {
		return 1 // release > pre-release
	}
	if b == "" {
		return -1
	}
	return comparePreIDs(strings.Split(a, "."), strings.Split(b, "."))
}

// comparePreIDs compares two slices of dot-separated pre-release identifiers.
func comparePreIDs(aa, bb []string) int {
	n := len(aa)
	if len(bb) < n {
		n = len(bb)
	}
	for i := 0; i < n; i++ {
		if d := compareOneID(aa[i], bb[i]); d != 0 {
			return d
		}
	}
	return cmp.Compare(len(aa), len(bb))
}

// compareOneID compares a single pre-release identifier pair.
func compareOneID(a, b string) int {
	ai, aIsNum := numericID(a)
	bi, bIsNum := numericID(b)

	switch {
	case aIsNum && bIsNum:
		return cmp.Compare(ai, bi)
	case aIsNum:
		return -1 // numeric < alphanumeric
	case bIsNum:
		return 1
	default:
		return cmp.Compare(a, b)
	}
}

// numericID returns (value, true) when id consists only of digits.
func numericID(id string) (int, bool) {
	n, err := strconv.Atoi(id)
	return n, err == nil
}
