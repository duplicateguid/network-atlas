package preflight

import (
	"fmt"
	"strconv"
	"strings"
)

// Version is a dotted numeric version. Pre-release and build suffixes
// ("-rc1", "+gabc") are ignored: preflight compares release numbers only.
type Version [3]int

// ParseVersion parses "v1.2.3", "1.2" or "1" (missing parts are zero).
func ParseVersion(s string) (Version, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	if i := strings.IndexAny(s, "-+ "); i >= 0 {
		s = s[:i]
	}
	if s == "" {
		return Version{}, fmt.Errorf("empty version")
	}
	parts := strings.Split(s, ".")
	if len(parts) > 3 {
		parts = parts[:3]
	}
	var v Version
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return Version{}, fmt.Errorf("invalid version %q", s)
		}
		v[i] = n
	}
	return v, nil
}

// String renders the version as major.minor.patch.
func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

// Compare returns -1, 0 or 1.
func (v Version) Compare(o Version) int {
	for i := range v {
		switch {
		case v[i] < o[i]:
			return -1
		case v[i] > o[i]:
			return 1
		}
	}
	return 0
}

type clause struct {
	op string
	v  Version
}

// Constraint is a conjunction of comparison clauses such as ">=2.40.0 <3".
// Clauses are separated by spaces or commas.
type Constraint []clause

// operators lists two-character operators first so ">=" is not read as ">".
var operators = []string{">=", "<=", "==", "!=", ">", "<", "="}

// ParseConstraint parses a constraint. The empty string yields a constraint
// that every version satisfies.
func ParseConstraint(s string) (Constraint, error) {
	var c Constraint
	for _, field := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		cl, err := parseClause(field)
		if err != nil {
			return nil, err
		}
		c = append(c, cl)
	}
	return c, nil
}

func parseClause(field string) (clause, error) {
	op := "="
	rest := field
	for _, o := range operators {
		if strings.HasPrefix(field, o) {
			op, rest = o, strings.TrimPrefix(field, o)
			break
		}
	}
	v, err := ParseVersion(rest)
	if err != nil {
		return clause{}, fmt.Errorf("constraint %q: %w", field, err)
	}
	return clause{op: op, v: v}, nil
}

// Satisfied reports whether v meets every clause.
func (c Constraint) Satisfied(v Version) bool {
	for _, cl := range c {
		if !cl.holds(v) {
			return false
		}
	}
	return true
}

func (cl clause) holds(v Version) bool {
	cmp := v.Compare(cl.v)
	switch cl.op {
	case ">=":
		return cmp >= 0
	case "<=":
		return cmp <= 0
	case ">":
		return cmp > 0
	case "<":
		return cmp < 0
	case "!=":
		return cmp != 0
	default: // "=" and "=="
		return cmp == 0
	}
}
