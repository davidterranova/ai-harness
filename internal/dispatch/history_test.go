package dispatch

import (
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestParsePreviousFindings(t *testing.T) {
	text := "**Previous findings**\n" +
		"- round 1: the export drops closed cards (`export.go:12`): resolved\n" +
		"- round 1: the description lacks FR-3 (`[pull-request] PR description`): open\n" +
		"- round 2: no anchor here: resolved\n" +
		"- round 1: a subject (with parentheses) (`a.go:3`): Resolved.\n" +
		"- something the reviewer wrote another way\n" +
		"\n**A. Changed code**\n- round 1: after the section (`x.go:1`): resolved\n"
	got, unparsed := ParsePreviousFindings(text)
	want := []PreviousFinding{
		{Round: 1, Subject: "the export drops closed cards", Anchor: "export.go:12", Resolved: true},
		{Round: 1, Subject: "the description lacks FR-3", Anchor: "[pull-request] PR description"},
		{Round: 2, Subject: "no anchor here", Resolved: true},
		{Round: 1, Subject: "a subject (with parentheses)", Anchor: "a.go:3", Resolved: true},
	}
	if unparsed != 1 {
		t.Errorf("unparsed = %d, want 1", unparsed)
	}
	if len(got) != len(want) {
		t.Fatalf("lines = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if got, n := ParsePreviousFindings("no section\n- round 1: x (`a`): resolved"); len(got) != 0 || n != 0 {
		t.Errorf("outside the section: %+v %d", got, n)
	}
}

// What previousReviewSection lists, written back by the reviewer, ties to the same subject and anchor.
func TestPreviousFindingsRoundTrip(t *testing.T) {
	fs := parseFindings("**issue (blocking):** the import panics\n`[pull-request] PR description`\nIt cites FR-2.\n")
	if len(fs) != 1 || fs[0].TaggedAnchor() != "[pull-request] PR description" {
		t.Fatalf("findings = %+v", fs)
	}
	line := "**Previous findings**\n- round 1: " + fs[0].Subject + " (`" + fs[0].TaggedAnchor() + "`): resolved\n"
	got, _ := ParsePreviousFindings(line)
	if len(got) != 1 || got[0].Subject != fs[0].Subject || got[0].Anchor != fs[0].TaggedAnchor() {
		t.Errorf("round trip = %+v", got)
	}
}

// ParseFixPartFindings reads back what fixPartBody writes, and leaves out other criteria.
func TestParseFixPartFindingsRoundTrip(t *testing.T) {
	src := fixSource{Kind: sourceReview, URL: "https://x/review/1", Findings: []finding{
		{Subject: "the lint target ignores BASE", Anchor: "Makefile:12", IDs: []string{"FR-1"}, Discussion: "Use it."},
		{Subject: "no anchor"},
	}, Criteria: []string{criterion("A person's request.", "asked by @a", "https://x")}}
	body := fixPartBody(forge.Issue{Number: 4}, "ai/4-x", 7, src, nil)
	got := ParseFixPartFindings(body)
	want := []FixPartFinding{{Subject: "the lint target ignores BASE", Anchor: "Makefile:12"}, {Subject: "no anchor"}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("fix part findings = %+v, want %+v\n%s", got, want, body)
	}
}

func TestHasDesign(t *testing.T) {
	if HasDesign("plain") {
		t.Error("a plain body has no design")
	}
	if !HasDesign("text\n" + designBegin + "\n## Technical design\n\nx\n" + designEnd + "\n") {
		t.Error("a design block was not seen")
	}
}
