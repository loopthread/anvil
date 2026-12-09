package update

import (
	"strconv"
	"strings"
)

// compareSemver compares two semver strings without leading "v" and returns
// -1, 0 or 1. Build metadata is ignored. Missing numeric parts count as 0
// and unparsable parts as 0, so dev versions like "0.1.0-dev" still order
// below their release. This intentionally covers only the version shapes
// release.sh can stamp: X.Y.Z with an optional -prerelease.
func compareSemver(a, b string) int {
	return compareParsed(parseSemver(a), parseSemver(b))
}

type semver struct {
	core []int64
	pre  []string // empty means a release (no prerelease)
}

func parseSemver(s string) semver {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "v"))
	if i := strings.Index(s, "+"); i >= 0 {
		s = s[:i]
	}
	var out semver
	core := s
	if i := strings.Index(s, "-"); i >= 0 {
		core = s[:i]
		if pre := s[i+1:]; pre != "" {
			out.pre = strings.Split(pre, ".")
		}
	}
	for _, part := range strings.Split(core, ".") {
		n, _ := strconv.ParseInt(part, 10, 64)
		out.core = append(out.core, n)
	}
	for len(out.core) < 3 {
		out.core = append(out.core, 0)
	}
	return out
}

func compareParsed(a, b semver) int {
	for i := 0; i < len(a.core) && i < len(b.core); i++ {
		if a.core[i] != b.core[i] {
			if a.core[i] < b.core[i] {
				return -1
			}
			return 1
		}
	}
	// A release outranks any of its prereleases.
	if len(a.pre) == 0 && len(b.pre) == 0 {
		return 0
	}
	if len(a.pre) == 0 {
		return 1
	}
	if len(b.pre) == 0 {
		return -1
	}
	for i := 0; i < len(a.pre) && i < len(b.pre); i++ {
		if c := comparePreID(a.pre[i], b.pre[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(a.pre) < len(b.pre):
		return -1
	case len(a.pre) > len(b.pre):
		return 1
	}
	return 0
}

func comparePreID(a, b string) int {
	an, aErr := strconv.ParseInt(a, 10, 64)
	bn, bErr := strconv.ParseInt(b, 10, 64)
	aNum, bNum := aErr == nil && isNumeric(a), bErr == nil && isNumeric(b)
	switch {
	case aNum && bNum:
		switch {
		case an < bn:
			return -1
		case an > bn:
			return 1
		}
		return 0
	case aNum: // numeric identifiers rank below alphanumeric ones
		return -1
	case bNum:
		return 1
	}
	return strings.Compare(a, b)
}

func isNumeric(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
