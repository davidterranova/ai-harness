package optin

import (
	"path"
	"strings"
)

// Match reports whether the repository path p matches pattern. The pattern is anchored at the
// repository root. A segment that is exactly `**` matches zero or more segments; any other segment
// matches one segment with path.Match. So `harness/claude.yaml` matches that one file, and
// `internal/sandbox/**` everything below internal/sandbox/. An invalid pattern (CheckPattern) matches
// nothing.
func Match(pattern, p string) bool {
	if CheckPattern(pattern) != nil {
		return false
	}
	return matchSegments(strings.Split(pattern, "/"), strings.Split(p, "/"))
}

// matchSegments matches the segments of a pattern against those of a path.
func matchSegments(pat, segs []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			// Consecutive ** are one **.
			for len(pat) > 0 && pat[0] == "**" {
				pat = pat[1:]
			}
			if len(pat) == 0 {
				return true
			}
			for i := range segs {
				if matchSegments(pat, segs[i:]) {
					return true
				}
			}
			return false
		}
		if len(segs) == 0 {
			return false
		}
		if ok, _ := path.Match(pat[0], segs[0]); !ok {
			return false
		}
		pat, segs = pat[1:], segs[1:]
	}
	return len(segs) == 0
}
