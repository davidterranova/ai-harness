package onboard

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

// TestFirstReleases: the release that reads a key is the one cut right after the last without it.
func TestFirstReleases(t *testing.T) {
	raw, err := os.ReadFile("../../docs/releases.md")
	if err != nil {
		t.Fatal(err)
	}
	var releases []string // newest first
	for _, m := range regexp.MustCompile(`(?m)^## (v\S+)$`).FindAllStringSubmatch(string(raw), -1) {
		releases = append(releases, m[1])
	}
	for _, tt := range []struct{ last, first string }{
		{LastWithoutTimeout, FirstWithTimeout},
		{LastWithoutCIWorkflows, FirstWithCIWorkflows},
	} {
		if i := slices.Index(releases, tt.last); i < 1 || releases[i-1] != tt.first {
			t.Errorf("the release after %s is not %s", tt.last, tt.first)
		}
	}
}
