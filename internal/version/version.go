// Package version holds the engine version: the release of the source (Version), the commit a build
// was stamped with (Commit), and the build version they make (Build), shown by `harness version` and in
// every run footer. It also reads and orders a build version (Parse, Compare): the grammar lives here
// only.
package version

import (
	"fmt"
	"regexp"
	"strconv"
)

// Version is the harness release. Onboarded repositories pin the runner image of this version
// (git.cbx95.kitesize.fr/ai-bot/harness-runner:<Version>); the Release workflow changes it in a
// commit on main, which is tagged, and the tag publishes the release (.gitea/workflows/release.yaml, tag.yaml, image.yaml,
// docs/releases.md).
const Version = "v0.27.0"

// RepoURL is the address of the repository of the harness, whose tags are the releases.
const RepoURL = "https://git.cbx95.kitesize.fr/homelab/ai-harness"

// Commit is the commit the build was made from, set only by the linker
// (-X git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version.Commit=<commit>): `make build`, `make image`
// and the image workflow set it, except for a v* tag; release archives and a plain `go build` leave it empty.
var Commit = ""

// commitLen is the length of the commit a build version names, that of the :sha-<commit> image tags.
const commitLen = 12

// devSuffix separates the release from the commit in a build version.
const devSuffix = "-dev."

// Build is the build version: Version + "-dev." + the first 12 characters of Commit when Commit is at
// least 12 lowercase hex characters, else Version. A malformed stamp falls back to the release, so the
// binary never names a version that Parse rejects.
func Build() string {
	if len(Commit) < commitLen || !isLowerHex(Commit) {
		return Version
	}
	return Version + devSuffix + Commit[:commitLen]
}

// isLowerHex tells whether s holds only the characters 0-9 and a-f.
func isLowerHex(s string) bool {
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// Parsed is a build version read by Parse: a release and, for a stamped build, its commit.
type Parsed struct {
	Major, Minor, Patch int
	// Commit is the 12 lowercase hex characters of a stamped build, empty for a release.
	Commit string
}

// buildVersion is the grammar of a build version: vX.Y.Z, or vX.Y.Z-dev.<12 lowercase hex>.
var buildVersion = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)(?:-dev\.([0-9a-f]{12}))?$`)

// Parse reads a build version. It reports false for anything else, a number too large for an int
// included.
func Parse(s string) (Parsed, bool) {
	m := buildVersion.FindStringSubmatch(s)
	if m == nil {
		return Parsed{}, false
	}
	var n [3]int
	for i := range n {
		v, err := strconv.Atoi(m[i+1])
		if err != nil {
			return Parsed{}, false
		}
		n[i] = v
	}
	return Parsed{Major: n[0], Minor: n[1], Patch: n[2], Commit: m[4]}, true
}

// String is the build version as Parse reads it.
func (p Parsed) String() string {
	s := fmt.Sprintf("v%d.%d.%d", p.Major, p.Minor, p.Patch)
	if p.Commit != "" {
		s += devSuffix + p.Commit
	}
	return s
}

// Compare orders p and q: -1, 0 or +1. The release numbers come first; for the same release, a stamped
// build is later than the release itself, and two stamped builds are equal (a commit carries no order).
func (p Parsed) Compare(q Parsed) int {
	for _, d := range [][2]int{{p.Major, q.Major}, {p.Minor, q.Minor}, {p.Patch, q.Patch}} {
		if d[0] != d[1] {
			if d[0] < d[1] {
				return -1
			}
			return 1
		}
	}
	switch ps, qs := p.Commit != "", q.Commit != ""; {
	case ps == qs:
		return 0
	case ps:
		return 1
	default:
		return -1
	}
}
