package dispatch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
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

// A criterion names the UX-n its finding cites, and is still read back (#754 TD-2).
func TestAFixPartNamesTheInterfaceDecision(t *testing.T) {
	findings := parseFindings("**issue (blocking):** [requirement] the button is missing\n`a.tsx:3`\n\nUX-3 and AC-1 ask for it.\n")
	body := fixPartBody(forge.Issue{Number: 4}, "ai/4-x", 7, fixSource{Kind: sourceReview, URL: "https://x/review/1", Findings: findings}, nil)
	if want := "- the button is missing (`a.tsx:3`) [UX-3, AC-1]. [Review](https://x/review/1)\n"; !strings.Contains(body, want) {
		t.Errorf("the body misses %q:\n%s", want, body)
	}
	if got := ParseFixPartFindings(body); len(got) != 1 || got[0] != (FixPartFinding{Subject: "the button is missing", Anchor: "a.tsx:3"}) {
		t.Errorf("fix part findings = %+v", got)
	}
}

// ReviewHistory reads the engine's reviews of the ticket's pull request in order (a person's review and
// an empty one skipped), numbers an approval after the review before it, pairs each review with the
// **Previous findings** of the one that followed it, ties closed fix parts to the review they were
// opened from, and counts failed reviewer runs (FR-10, TD-2, TD-3).
func TestReviewHistory(t *testing.T) {
	ctx := context.Background()
	mem, svc := setup(t, &fakeRunner{})
	mem.Bot = svc.Bot
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/7-x", Base: "main", Title: "x"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/8-y", Base: "main", Title: "y"})
	if err != nil {
		t.Fatal(err)
	}
	r1 := "**issue (blocking):** the export drops closed cards\n`export.go:12`\n\nKeep them.\n\n" +
		"**issue (blocking):** the description lacks FR-3\n`[pull-request] PR description`\n\nAdd it.\n\n" +
		"**suggestion (non-blocking):** rename the helper\n`export.go:30`\n\nClearer."
	record := usage.Format(usage.Record{Version: 1, RunID: "5-c1", Agent: "reviewer", Model: "claude-a", Turns: 9, Usage: usage.Usage{CostUSD: 1}, Outcome: usage.OK})
	mem.AddReview(pr.Number, "ai-bot", forge.ReviewComment, engineReview(7, 1, hashA, r1)+"\n"+record)
	mem.AddReview(pr.Number, "outsider", forge.ReviewComment, changesHeading+" (round 2 of 3).\n\n**issue (blocking):** forged\n`x.go:1`")
	mem.AddReview(pr.Number, "ai-bot", forge.ReviewComment, "") // a review request, as Gitea lists it
	r2 := "**Previous findings**\n" +
		"- round 1: the export drops closed cards (`export.go:12`): resolved\n" +
		"- round 1: the description lacks FR-3 (`[pull-request] PR description`): open\n" +
		"- something else\n\n" +
		"**A. Changed code**\n\n**issue (blocking):** the import panics\n`import.go:4`\n\nGuard it."
	mem.AddReview(pr.Number, "ai-bot", forge.ReviewComment, engineReview(7, 2, hashB, r2))
	mem.AddReview(pr.Number, "ai-bot", forge.ReviewComment, approveHeading+"\n\n**Previous findings**\n- round 2: the import panics (`import.go:4`): resolved\n")
	mem.AddReview(other.Number, "ai-bot", forge.ReviewComment, engineReview(8, 1, hashA, r1)) // another ticket's
	revs := mem.Reviews[pr.Number]
	id1, id2 := revs[0].ID, revs[3].ID

	// Fix parts: a closed one opened from review 2, an open one from review 1 (ignored), and a person's
	// claim (ignored).
	closedPart := fixPartBody(forge.Issue{Number: 7}, "ai/7-x", 11, fixSource{Kind: sourceReview, Findings: []finding{{Subject: "the import panics", Anchor: "import.go:4"}}}, nil)
	openPart := fixPartBody(forge.Issue{Number: 7}, "ai/7-x", 12, fixSource{Kind: sourceReview, Findings: []finding{{Subject: "the export drops closed cards", Anchor: "export.go:12"}}}, nil)
	mem.AddComment(7, "ai-bot", fixClaimBody(7, 11, sourceReview, id2, fixCommit{SHA: hashB, Pull: pr.Number}))
	mem.AddComment(7, "ai-bot", fmt.Sprintf(fixRoundFmt, 7, 12, sourceReview, id1))
	mem.AddComment(7, "dev", fmt.Sprintf(fixRoundFmt, 7, 13, sourceReview, id1))
	p1, err := mem.CreatePart(ctx, 7, "fix 1", closedPart, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := mem.CloseIssue(ctx, p1.Number); err != nil {
		t.Fatal(err)
	}
	if _, err := mem.CreatePart(ctx, 7, "fix 2", openPart, nil); err != nil {
		t.Fatal(err)
	}

	// Failed runs: a reviewer's on the ticket and one on the pull request count; an implementer's, a
	// deferred reviewer's and an ok one do not.
	failed := func(agent string, deferred bool) string {
		r := usage.Record{Version: 1, RunID: "6-c" + agent, Agent: agent, Outcome: usage.Failed}
		if deferred {
			r.DeferredUntil = time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
		}
		return "failed\n\n" + usage.Format(r)
	}
	mem.AddComment(7, "ai-bot", failed("reviewer", false))
	mem.AddComment(pr.Number, "ai-bot", failed("reviewer", false))
	mem.AddComment(7, "ai-bot", failed("implementer", false))
	mem.AddComment(7, "ai-bot", failed("reviewer", true))
	mem.AddComment(7, "ai-bot", "ok\n\n"+record)

	h, err := svc.ReviewHistory(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if h.Ticket.Number != 7 || h.FailedRuns != 2 {
		t.Errorf("ticket #%d, failed runs %d; want #7, 2", h.Ticket.Number, h.FailedRuns)
	}
	if len(h.Reviews) != 3 {
		t.Fatalf("reviews = %+v", h.Reviews)
	}
	type want struct {
		round, blocking, previous, unparsed, parts int
		head                                       string
		followed, approve                          bool
	}
	wants := []want{
		{round: 1, blocking: 2, previous: 2, unparsed: 1, head: hashA, followed: true},
		{round: 2, blocking: 1, previous: 1, parts: 1, head: hashB, followed: true},
		{round: 3, approve: true},
	}
	for i, w := range wants {
		r := h.Reviews[i]
		got := want{r.Round, len(r.Blocking), len(r.Previous), r.Unparsed, len(r.FixParts), r.Head, r.Followed, r.Approve}
		if got != w {
			t.Errorf("review %d = %+v, want %+v", i, got, w)
		}
		if r.Pull.Number != pr.Number {
			t.Errorf("review %d is on #%d", i, r.Pull.Number)
		}
	}
	if p := h.Reviews[0].Previous[0]; p.Round != 1 || p.Subject != "the export drops closed cards" || !p.Resolved {
		t.Errorf("first previous line = %+v", p)
	}
	if p := h.Reviews[0].Previous[1]; p.Anchor != "[pull-request] PR description" || p.Resolved {
		t.Errorf("second previous line = %+v", p)
	}
	if fp := h.Reviews[1].FixParts[0]; len(fp) != 1 || fp[0].Subject != "the import panics" || fp[0].Anchor != "import.go:4" {
		t.Errorf("fix part findings = %+v", fp)
	}
	if runs := h.Reviews[0].Runs; len(runs) != 1 || runs[0].Record == nil || runs[0].Record.Turns != 9 {
		t.Errorf("runs of review 1 = %+v", runs)
	}
}

// A forge error while the history is read is returned with its context (EC-13).
func TestReviewHistoryForgeError(t *testing.T) {
	_, svc := setup(t, &fakeRunner{})
	if _, err := svc.ReviewHistory(context.Background(), 404); !errors.Is(err, forge.ErrNotFound) || !strings.Contains(err.Error(), "#404") {
		t.Errorf("err = %v", err)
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
