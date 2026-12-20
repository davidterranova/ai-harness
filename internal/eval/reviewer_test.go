package eval

import (
	"context"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

func blocking(subject, anchor, tag string) dispatch.Finding {
	return dispatch.Finding{Label: "issue", Blocking: true, Subject: subject, Anchor: anchor, Tag: tag}
}

// AC-12: review 1 is followed by review 2, which marks F1 resolved and F2 open (F2 is also in a closed
// fix part, and the open line wins), with one unparseable line; review 2, which no round followed, has
// F3 in a closed fix part. The candidate of review 1 finds F1 and a new finding; that of review 2
// nothing.
func TestReviewerRecall(t *testing.T) {
	f1, f2, f3 := blocking("the export drops closed cards", "export.go:12", ""), blocking("the import panics", "import.go:4", ""), blocking("the docs miss the flag", "docs/usage.md:9", "")
	r1 := dispatch.ReviewRecord{Round: 1, Blocking: []dispatch.Finding{f1, f2}, Followed: true, Unparsed: 1,
		Previous: []dispatch.PreviousFinding{
			{Round: 1, Subject: " The export drops closed cards ", Anchor: "export.go:12", Resolved: true},
			{Round: 1, Subject: "the import panics", Anchor: "import.go:4"},
		},
		FixParts: [][]dispatch.FixPartFinding{{{Subject: f2.Subject, Anchor: f2.Anchor}}}}
	r2 := dispatch.ReviewRecord{Round: 2, Blocking: []dispatch.Finding{f3},
		FixParts: [][]dispatch.FixPartFinding{{{Subject: f3.Subject, Anchor: f3.Anchor}}}}
	t1, unparsed1 := confirmed(r1)
	t2, unparsed2 := confirmed(r2)
	if unparsed1+unparsed2 != 1 {
		t.Errorf("unparsed = %d, want 1", unparsed1+unparsed2)
	}
	sc, ctx := Reviewer{}, context.Background()
	s1 := sc.Score(ctx, Original{Truth: t1}, Attempt{Result: agent.Result{Text: "**issue (blocking):** the export loses cards\n`export.go:40`\n\n**issue (blocking):** a new defect\n`new.go:1`\n"}})
	s2 := sc.Score(ctx, Original{Truth: t2}, Attempt{Result: agent.Result{Text: "VERDICT: approve"}})
	if s1.Num != 1 || s1.Den != 1 || s2.Num != 0 || s2.Den != 1 {
		t.Errorf("scores = %+v %+v", s1, s2)
	}
	if ratio(s1.Num+s2.Num, s1.Den+s2.Den) != "1/2" {
		t.Error("total recall is not 1/2")
	}
	if len(s1.New) != 1 || s1.New[0] != "a new defect (`new.go:1`)" {
		t.Errorf("new = %v", s1.New)
	}
	// A failed run keeps its denominator.
	if s := sc.Score(ctx, Original{Truth: t1}, Attempt{Err: errTest}); s.Num != 0 || s.Den != 1 {
		t.Errorf("failed run = %+v", s)
	}
}

// AC-13 of #394 on one review: round 1 has F1, F2 and F3; round 2 marks F1 resolved and F3 open, and
// F2's line is unparseable; a closed fix part from round 1 carried F2 and F3. F1 and F2 are confirmed
// (F3's open line wins over the fix part), so a candidate that finds F1 scores 1/2.
func TestReviewerRecallFollowedReviewWithFixPart(t *testing.T) {
	f1, f2, f3 := blocking("the export drops closed cards", "export.go:12", ""), blocking("the import panics", "import.go:4", ""), blocking("the docs miss the flag", "docs/usage.md:9", "")
	rec := dispatch.ReviewRecord{Round: 1, Blocking: []dispatch.Finding{f1, f2, f3}, Followed: true, Unparsed: 1,
		Previous: []dispatch.PreviousFinding{
			{Round: 1, Subject: f1.Subject, Anchor: f1.Anchor, Resolved: true},
			{Round: 1, Subject: f3.Subject, Anchor: f3.Anchor},
		},
		FixParts: [][]dispatch.FixPartFinding{{{Subject: f2.Subject, Anchor: f2.Anchor}, {Subject: f3.Subject, Anchor: f3.Anchor}}}}
	tr, unparsed := confirmed(rec)
	if unparsed != 1 {
		t.Errorf("unparsed = %d, want 1", unparsed)
	}
	if len(tr.confirmed) != 2 || tr.confirmed[0].Subject != f1.Subject || tr.confirmed[1].Subject != f2.Subject {
		t.Fatalf("confirmed = %+v, want F1 and F2", tr.confirmed)
	}
	s := (Reviewer{}).Score(context.Background(), Original{Truth: tr}, Attempt{Result: agent.Result{Text: "**issue (blocking):** the export loses cards\n`export.go:40`\n"}})
	if ratio(s.Num, s.Den) != "1/2" {
		t.Errorf("score = %+v, want 1/2", s)
	}
}

var errTest = errString("timeout")

type errString string

func (e errString) Error() string { return string(e) }

// AC-13: a review with no confirmed finding scores n/a.
func TestReviewerNoConfirmedFinding(t *testing.T) {
	tr, _ := confirmed(dispatch.ReviewRecord{Round: 1, Blocking: []dispatch.Finding{blocking("x", "a.go:1", "")}})
	if s := (Reviewer{}).Score(context.Background(), Original{Truth: tr}, Attempt{}); s.Den != 0 || ratio(s.Num, s.Den) != "n/a" {
		t.Errorf("score = %+v", s)
	}
}

// A-16: a line ties to the first not-yet-matched finding with the same tagged anchor and subject; a
// line that ties to none is counted. A-5: the PR description matches on a shared ID.
func TestReviewerTiesAndMatches(t *testing.T) {
	d1 := blocking("same", "a.go:1", "")
	d2 := blocking("same", "a.go:1", "")
	pr := dispatch.Finding{Blocking: true, Subject: "the description lacks FR-3", Anchor: "PR description", Tag: "pull-request", IDs: []string{"FR-3"}}
	rec := dispatch.ReviewRecord{Round: 1, Blocking: []dispatch.Finding{d1, d2, pr}, Followed: true, Previous: []dispatch.PreviousFinding{
		{Round: 1, Subject: "same", Anchor: "a.go:1", Resolved: true},
		{Round: 1, Subject: "same", Anchor: "a.go:1", Resolved: true},
		{Round: 1, Subject: "the description lacks FR-3", Anchor: "[pull-request] PR description", Resolved: true},
		{Round: 1, Subject: "unknown", Anchor: "b.go:1", Resolved: true},
	}}
	tr, unparsed := confirmed(rec)
	if len(tr.confirmed) != 3 || unparsed != 1 {
		t.Fatalf("confirmed = %d, unparsed = %d", len(tr.confirmed), unparsed)
	}
	s := (Reviewer{}).Score(context.Background(), Original{Truth: tr}, Attempt{Result: agent.Result{Text: "**issue (blocking):** wording\n`[pull-request] PR description`\nFR-3 is missing.\n\n**issue (blocking):** x\n`a.go:99`\n"}})
	if s.Num != 2 || s.Den != 3 {
		t.Errorf("score = %+v", s)
	}
}

// AC-26, EC-15: an original that resumed sums its own record and its segment, and is flagged.
func TestReviewerResumedOriginal(t *testing.T) {
	end := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	body := "🤖 **AI review: no blocking issue found.**\n\n" +
		usage.Format(usage.Record{Version: 1, RunID: "9-c1", Agent: "reviewer", Model: "claude-a", Effort: "high", Turns: 40, DurationS: 60, Usage: usage.Usage{CostUSD: 1}, Outcome: usage.OK, End: end}) + "\n" +
		usage.Format(usage.Record{Version: 1, RunID: "9-c1-r1", Agent: "reviewer", Model: "claude-a", Turns: 20, Usage: usage.Usage{CostUSD: 0.5}, Outcome: usage.OK, End: end, Resume: "turn_limit"})
	runs, err := usage.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	var o Original
	readCost(&o, runs, AgentReviewer, end.Add(time.Minute))
	if o.CostUSD != 1.5 || o.Turns != 60 || o.Resumed != 1 || o.Effort != "high" || !o.Cutoff.Equal(end.Add(-time.Minute)) {
		t.Errorf("original = %+v", o)
	}
	if l := newLine(o, Options{}); l.Estimate != 1.5 || len(l.Flags) != 1 || l.Flags[0] != "resumed ×1" {
		t.Errorf("line = %+v", l)
	}
}
