package cihandoff

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// engineHandoff is a handoff as the engine writes it, for the paths; big leaves the patch out.
func engineHandoff(big bool, paths ...string) string {
	var b strings.Builder
	var entries []string
	for _, p := range paths {
		entries = append(entries, fmt.Sprintf(`{"path":%q,"from":"1","to":"2"}`, p))
	}
	b.WriteString("### CI changes for you to apply\n\n<!-- ai-harness:ci-handoff [" + strings.Join(entries, ",") + "] -->\n\n")
	if big {
		b.WriteString("The patch is 60 KB, " + TooLarge + ". Make these changes yourself.\n")
		return b.String()
	}
	var patch strings.Builder
	for _, p := range paths {
		fmt.Fprintf(&patch, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1 +1 @@\n-old\n+new %s\n", p, p, p, p, strings.Join(paths, "+"))
	}
	fmt.Fprintf(&b, "%s on the branch: save it. To apply it as is, comment `/ai apply-ci %s`.\n\n%s```diff\n%s```\n\n</details>\n", ApplyLead, Digest(patch.String()), DetailsOpen, patch.String())
	return b.String()
}

func texts(bodies ...string) []Text {
	out := []Text{{Body: bodies[0], Where: "the description"}}
	for i, b := range bodies[1:] {
		out = append(out, Text{Body: b, CommentID: int64(i + 1), Where: fmt.Sprintf("[a comment](u#%d)", i+1)})
	}
	return out
}

func TestReadRecordsWhatReplacedEachFile(t *testing.T) {
	tests := []struct {
		name     string
		bodies   []string
		replaced [][]Replacement
		current  []int // indexes of Current, newest first
	}{
		{"whole", []string{engineHandoff(false, "F"), engineHandoff(false, "F")}, [][]Replacement{{{"F", 1}}, nil}, []int{1}},
		{"partly", []string{engineHandoff(false, "F", "G"), engineHandoff(false, "F")}, [][]Replacement{{{"F", 1}}, nil}, []int{1, 0}},
		{"replaced twice, by the last", []string{engineHandoff(false, "F", "G"), engineHandoff(false, "F"), engineHandoff(false, "F")}, [][]Replacement{{{"F", 2}}, {{"F", 2}}, nil}, []int{2, 0}},
		{"too large on both sides", []string{engineHandoff(true, "F", "G"), engineHandoff(true, "G")}, [][]Replacement{{{"G", 1}}, nil}, []int{1, 0}},
		{"same patch twice", []string{engineHandoff(false, "F"), engineHandoff(false, "F")}, [][]Replacement{{{"F", 1}}, nil}, []int{1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hs := Read(texts(tt.bodies...))
			for i, h := range hs {
				if !reflect.DeepEqual(h.Replaced, tt.replaced[i]) {
					t.Errorf("handoff %d: Replaced = %+v, want %+v", i, h.Replaced, tt.replaced[i])
				}
			}
			var got []int
			for _, c := range Current(hs) {
				for i, h := range hs {
					if h.Text.CommentID == c.Text.CommentID && h.MarkEnd == c.MarkEnd {
						got = append(got, i)
					}
				}
			}
			if !reflect.DeepEqual(got, tt.current) {
				t.Errorf("Current = %v, want %v", got, tt.current)
			}
		})
	}
}

func TestCurrentLeavesOutSettledHandoffs(t *testing.T) {
	hs := Read(texts(engineHandoff(false, "F")))
	hs[0].AppliedIn = "abc"
	if got := Current(hs); len(got) != 0 {
		t.Errorf("Current of an applied handoff = %+v", got)
	}
}

func TestReplacedTextPlacesTheLine(t *testing.T) {
	tests := []struct {
		name      string
		earlier   string
		later     []string
		want      []string // in the edited text
		wantNot   []string
		applyKept bool
	}{
		{name: "wholly replaced: the apply paragraph goes (AC-5)", earlier: engineHandoff(false, "F"), later: []string{engineHandoff(false, "F")},
			want: []string{ReplacedLead + " `F`'s change is in `", "([a comment](u#1)); nothing is left to apply"}, wantNot: []string{ApplyLead}},
		{name: "partly replaced: the apply paragraph stays (AC-7)", earlier: engineHandoff(false, "F", "G"), later: []string{engineHandoff(false, "F")},
			want: []string{"applies its change to `G` only; `F`'s change is in `", "leave out the section of `F`"}, applyKept: true},
		{name: "too large earlier (AC-13)", earlier: engineHandoff(true, "F"), later: []string{engineHandoff(false, "F")},
			want: []string{"ci-handoff [{\"path\":\"F\",\"from\":\"1\",\"to\":\"2\"}] -->\n\n" + ReplacedLead}},
		{name: "too large replacer", earlier: engineHandoff(false, "F"), later: []string{engineHandoff(true, "F")},
			want: []string{"in a handoff too large to show ([a comment](u#1))"}},
		{name: "replaced again: one line names both (AC-20)", earlier: engineHandoff(false, "F", "G"), later: []string{engineHandoff(false, "F"), engineHandoff(false, "G")},
			want: []string{"`F`'s change is in `", "([a comment](u#1)); `G`'s change is in `", "([a comment](u#2)); nothing is left"}, wantNot: []string{ApplyLead}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := tt.earlier
			// The first later handoff edits the text, then each next one edits it again (EC-8).
			for n := 1; n <= len(tt.later); n++ {
				hs := Read(texts(append([]string{body}, tt.later[:n]...)...))
				body = ReplacedText(body, hs[0], ReplacedLine(hs[0], hs))
			}
			for _, w := range tt.want {
				if !strings.Contains(body, w) {
					t.Errorf("the text lacks %q:\n%s", w, body)
				}
			}
			for _, w := range tt.wantNot {
				if strings.Contains(body, w) {
					t.Errorf("the text holds %q:\n%s", w, body)
				}
			}
			if strings.Count(body, ReplacedLead) != 1 {
				t.Errorf("the text holds %d lines:\n%s", strings.Count(body, ReplacedLead), body)
			}
			// The marker and the patch stay byte-exact (AC-6).
			before := Read(texts(tt.earlier))[0]
			after := Read(texts(body))[0]
			if after.Digest != before.Digest || !reflect.DeepEqual(after.Entries, before.Entries) || !reflect.DeepEqual(after.Files, before.Files) || after.Patch != before.Patch {
				t.Errorf("the handoff changed: %+v, want %+v", after, before)
			}
			if tt.applyKept && !strings.Contains(body, "`/ai apply-ci "+before.Digest+"`") {
				t.Errorf("the apply instructions are gone:\n%s", body)
			}
			// Once in place, the line is not written again (AC-19).
			all := Read(texts(append([]string{body}, tt.later...)...))
			if again := ReplacedText(body, all[0], ReplacedLine(all[0], all)); again != body {
				t.Errorf("a second edit changed the text:\n%s", again)
			}
		})
	}
}

func TestReplacedLineOfAnUnreplacedHandoffIsEmpty(t *testing.T) {
	hs := Read(texts(engineHandoff(false, "F")))
	if got := ReplacedLine(hs[0], hs); got != "" {
		t.Errorf("ReplacedLine = %q", got)
	}
	if got := ReplacedText("x", hs[0], ""); got != "x" {
		t.Errorf("ReplacedText = %q", got)
	}
}
