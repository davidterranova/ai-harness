package cihandoff

import (
	"strings"
	"testing"
)

// shown is a handoff section as the engine writes it, for a patch of path.
func shown(path, patch string) string {
	return SectionTitle + "\n\nThe agent changed CI files: `" + path + "`.\n\n" +
		`<!-- ai-harness:ci-handoff [{"path":"` + path + `","from":"a","to":"b"}] -->` + "\n\n" +
		ApplyLead + ".\n\n" + DetailsOpen + "````diff\n" + patch + "````\n\n</details>"
}

// #725 EC-15: a handoff copied to another text is found there with the same marker, patch and digest.
func TestSectionIsTheWholeHandoff(t *testing.T) {
	a := shown(".gitea/a.yaml", "diff --git a/.gitea/a.yaml b/.gitea/a.yaml\n+run: echo '</details>'  \n+```\n")
	b := shown(".gitea/b.yaml", "diff --git a/.gitea/b.yaml b/.gitea/b.yaml\n+b\n")
	big := SectionTitle + "\n\nThe agent changed CI files.\n\n" + `<!-- ai-harness:ci-handoff [{"path":".gitea/big.yaml","from":"a","to":"b"}] -->` +
		"\n\nThe patch is 60 KB, " + TooLarge + ". Make these changes yourself."
	untitled := strings.TrimPrefix(b, b[:strings.Index(b, markerLead)])
	for name, tt := range map[string]struct {
		body string
		want []string
	}{
		"shown, between other text":        {"Closes #4\n\nThe heading \"" + SectionTitle + "\" is quoted.\n\n" + a + "\n---\nOpened by an agent.", []string{a}},
		"too large to show, between":       {"Closes #4\n\n" + big + "\n\nMore text.", []string{big}},
		"too large to show, at the end":    {big, []string{big}},
		"several":                          {a + "\n\n" + big + "\n\n" + b + "\n", []string{a, big, b}},
		"no heading of its own":            {a + "\n\n" + untitled + "\n\nMore.", []string{a, untitled}},
		"a marker with nothing to show it": {"x\n\n" + untitled[:strings.Index(untitled, "\n")] + "\n\nrest", []string{untitled[:strings.Index(untitled, "\n")] + "\n\nrest"}},
	} {
		t.Run(name, func(t *testing.T) {
			hs := Read([]Text{{Body: tt.body}})
			if len(hs) != len(tt.want) {
				t.Fatalf("%d handoffs, want %d", len(hs), len(tt.want))
			}
			for i, h := range hs {
				got := Section(h)
				if got != tt.want[i] {
					t.Errorf("section %d = %q\nwant %q", i, got, tt.want[i])
				}
				copied := Read([]Text{{Body: "New.\n\n" + got + "\n\nEnd."}})
				if len(copied) != 1 || copied[0].Digest != h.Digest || copied[0].Patch != h.Patch || copied[0].Entries[0] != h.Entries[0] {
					t.Errorf("the copy reads as %+v, want %+v", copied, h)
				}
			}
		})
	}
}

// #749 FR-3, EC-1: a text with broken markers holds no handoff, and hides none that follows it, wherever
// a copy of a handoff in it is cut.
func TestBreakMarkers(t *testing.T) {
	a := shown(".gitea/a.yaml", "diff --git a/.gitea/a.yaml b/.gitea/a.yaml\n+a\n")
	for cut := range len(a) + 1 {
		text := BreakMarkers(a[:cut])
		if hs := Read([]Text{{Body: text}}); len(hs) != 0 {
			t.Fatalf("cut at %d, the text holds %d handoffs:\n%s", cut, len(hs), text)
		}
		hs := Read([]Text{{Body: text + "\n\n" + a}})
		if len(hs) != 1 || hs[0].Digest == "" || Section(hs[0]) != a {
			t.Fatalf("cut at %d, the handoff after the text reads as %+v", cut, hs)
		}
	}
}
