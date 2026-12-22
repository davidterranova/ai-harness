package cihandoff

import (
	"fmt"
	"strings"
	"testing"
)

func TestDigestIsTwelveHexCharacters(t *testing.T) {
	d := Digest("diff --git a/x b/x\n")
	if len(d) != DigestLen || strings.Trim(d, "0123456789abcdef") != "" {
		t.Errorf("Digest = %q", d)
	}
	if d == Digest("another patch") {
		t.Error("two patches share a digest")
	}
}

func TestBlocksReadAShownPatch(t *testing.T) {
	tests := []struct {
		name, patch string
		blocks      int
	}{
		{"a plain patch", "diff --git a/.gitea/x.yaml b/.gitea/x.yaml\n+a\n", 1},
		{"a patch with backticks needs a longer fence", "diff --git a/.gitea/x.yaml b/.gitea/x.yaml\n+```\n", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fence := "```"
			if strings.Contains(tt.patch, "```") {
				fence = "````"
			}
			text := "intro\n\n" + DetailsOpen + fence + "diff\n" + tt.patch + fence + "\n\n</details>\n"
			got := Blocks(text)
			if len(got) != tt.blocks || got[0].Patch != tt.patch {
				t.Errorf("Blocks = %+v", got)
			}
		})
	}
	if got := Blocks("no patch here"); len(got) != 0 {
		t.Errorf("Blocks = %+v", got)
	}
}

func TestPathsAndMarkers(t *testing.T) {
	patch := "diff --git a/.gitea/a.yaml b/.gitea/a.yaml\n+x\ndiff --git a/.github/b.yaml b/.github/b.yaml\n+y\ndiff --git a/.gitea/a.yaml b/.gitea/a.yaml\n"
	if got := fmt.Sprint(Paths(patch)); got != "[.gitea/a.yaml .github/b.yaml]" {
		t.Errorf("Paths = %s", got)
	}
	text := `<!-- ai-harness:ci-handoff [{"path":".gitea/a.yaml","from":"1","to":"2"},{"path":".github/b.yaml"}] -->`
	if got := fmt.Sprint(MarkedPaths(text)); got != "[.gitea/a.yaml .github/b.yaml]" {
		t.Errorf("MarkedPaths = %s", got)
	}
	if got := MarkedPaths("<!-- ai-harness:ci-handoff not json -->"); len(got) != 0 {
		t.Errorf("MarkedPaths of a broken marker = %v", got)
	}
}

func TestApplied(t *testing.T) {
	tests := []struct {
		name, text string
		want       bool
	}{
		{"at the start of a line", "x\n" + fmt.Sprintf(AppliedMarker, "0123456789ab", "c0ffee") + "\ny", true},
		{"at the start of the text", fmt.Sprintf(AppliedMarker, "0123456789ab", "c0ffee"), true},
		{"mid-line", "x " + fmt.Sprintf(AppliedMarker, "0123456789ab", "c0ffee") + " y", false},
		{"in a patch line", "+" + fmt.Sprintf(AppliedMarker, "0123456789ab", "c0ffee"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Applied(tt.text); got["0123456789ab"] != tt.want || len(got) > 1 {
				t.Errorf("Applied = %v, want %t", got, tt.want)
			}
		})
	}
}

func TestHoldsTooLarge(t *testing.T) {
	tests := []struct {
		text string
		want bool
	}{
		{"<!-- ai-harness:ci-handoff [] -->\nThe patch is too large to show here.", true},
		{"The patch is too large to show here.", false},
		{"<!-- ai-harness:ci-handoff [] -->\nshown", false},
	}
	for _, tt := range tests {
		if got := HoldsTooLarge(tt.text); got != tt.want {
			t.Errorf("HoldsTooLarge(%q) = %t", tt.text, got)
		}
	}
}
