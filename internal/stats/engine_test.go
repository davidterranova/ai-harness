package stats

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// TestRecordsOutcomes: only a build version later than v0.14.1 records classes and causes: a later
// release, or a build stamped with its commit from v0.14.1 on (TD-9, EC-9; #559 AC-11, FR-7, FR-8,
// EC-3 to EC-5).
func TestRecordsOutcomes(t *testing.T) {
	tests := map[string]bool{
		// AC-11 of #559, in its order: only the first two and the fifth hold.
		"v0.14.2": true, "v0.15.0": true, "v0.14.1": false, "v0.13.9": false,
		"v0.14.1-dev.abc123def456": true, "v0.14.0-dev.abc123def456": false, "v0.14.1-dev.": false,
		"v0.14.1-dev.ABC123DEF456": false, "v0.14.1-rc.1": false, "v0.14.1+abc123def456": false, "": false,
		// Before #559.
		"v1.0.0": true, "v0.100.0": true, "v0.14.0": false, "v0.9.9": false,
		"vnext": false, "v0.15.0-rc1": false, "0.15.0": false, "v0.15": false,
		"v99999999999999999999.0.0": false, "v0.14.1-dev.abc": false,
	}
	for version, want := range tests {
		if got := RecordsOutcomes(version); got != want {
			t.Errorf("RecordsOutcomes(%q) = %t, want %t", version, got, want)
		}
	}
}

// footer is a run footer of agent naming version ("" for a footer written before 0.14).
func footer(agent, version string) string {
	if version != "" {
		version += " · "
	}
	return "<sub>" + agent + " · m · 1 turns · 1s · 1 in / 1 out tokens · ~$0.50 · " + version + "[run](https://git/run/1)</sub>"
}

// TestMissingClassesAndCausesCountByEngine: a blocking finding without a class and a failed run
// without a known cause count under "(not recorded)" when their comment's footer names an engine later
// than v0.14.1, under "(older engine)" otherwise, and a run the sweep reported as never reported under
// "(never reported)" (FR-11, FR-12, FR-14, EC-9, EC-10, EC-15, EC-16).
func TestMissingClassesAndCausesCountByEngine(t *testing.T) {
	failed := func(id string, cause usage.Cause) usage.Record {
		r := rec(id, 4, time.Now().UTC(), 1)
		r.Outcome, r.Cause = usage.Failed, cause
		return r
	}
	tests := map[string]struct {
		review  string // the body of a review of the bot with one finding without a class
		comment string // the body of a comment of the bot on the ticket
		class   string // the key of the finding, "" for none
		cause   string // the key of the failed run, "" for none
	}{
		"AC-20: a finding of v0.15.0 (EC-16)":  {review: "changes\n\n" + footer("reviewer", "v0.15.0"), class: NotRecorded},
		"AC-21: a finding of v0.14.1":          {review: "changes\n\n" + footer("reviewer", "v0.14.1"), class: OlderEngine},
		"AC-21: a finding of no version":       {review: "changes\n\n" + footer("reviewer", ""), class: OlderEngine},
		"EC-9: a malformed version":            {review: "changes\n\n" + footer("reviewer", "vnext"), class: OlderEngine},
		"a finding of a review with no footer": {review: "changes", class: OlderEngine},
		"AC-22: a failure of v0.15.0 without a cause": {
			comment: "agent stopped: boom\n\n" + footer("implementer", "v0.15.0") + "\n" + usage.Format(failed("r1", "")), cause: NotRecorded,
		},
		"a failure of v0.14.1 without a cause (#559 AC-10)": {
			comment: "agent stopped: boom\n\n" + footer("implementer", "v0.14.1") + "\n" + usage.Format(failed("r1", "")), cause: OlderEngine,
		},
		"#559 AC-9: a failure of a stamped v0.14.1 build without a cause": {
			comment: "agent stopped: boom\n\n" + footer("implementer", "v0.14.1-dev.abc123def456") + "\n" + usage.Format(failed("r1", "")), cause: NotRecorded,
		},
		"#559 EC-4: a failure of a stamped v0.14.0 build without a cause": {
			comment: "agent stopped: boom\n\n" + footer("implementer", "v0.14.0-dev.abc123def456") + "\n" + usage.Format(failed("r1", "")), cause: OlderEngine,
		},
		"#559 EC-3: a failure of a malformed stamp without a cause": {
			comment: "agent stopped: boom\n\n" + footer("implementer", "v0.14.1-dev.ABC") + "\n" + usage.Format(failed("r1", "")), cause: OlderEngine,
		},
		"#559: a finding of a stamped v0.14.1 build": {review: "changes\n\n" + footer("reviewer", "v0.14.1-dev.abc123def456"), class: NotRecorded},
		"AC-34: the unknown cause foo of v0.14.1 (EC-15)": {
			comment: "agent stopped: boom\n\n" + footer("implementer", "v0.14.1") + "\n" + usage.Format(failed("r1", "foo")), cause: OlderEngine,
		},
		"EC-15: the unknown cause foo of v0.15.0": {
			comment: "agent stopped: boom\n\n" + footer("implementer", "v0.15.0") + "\n" + usage.Format(failed("r1", "foo")), cause: NotRecorded,
		},
		"a known cause of v0.14.1 keeps it": {
			comment: "agent stopped: boom\n\n" + footer("implementer", "v0.14.1") + "\n" + usage.Format(failed("r1", usage.CauseChecks)), cause: "checks",
		},
		"a failure with a footer and no record": {
			comment: "the `implementer` agent stopped: boom\n\n" + footer("implementer", "v0.15.0"), cause: NotRecorded,
		},
		"AC-23: the sweep's never-reported notice": {
			comment: "⚠️ **This run never reported.** Its job ended without a report: its runner was most likely lost. Comment `/ai retry` to run it again.\n\n<!-- ai-harness:run agent=implementer entry=1 round=1 -->",
			cause:   NeverReported,
		},
		"AC-23: the sweep's stale notice": {
			comment: "⚠️ **This run never reported.** It has been working since 2026-12-20 10:00 UTC: its job most likely hit the runner's time limit or lost its runner. Comment `/ai retry` to run it again.\n\n<!-- ai-harness:run agent=implementer entry=1 round=1 -->",
			cause:   NeverReported,
		},
		"AC-28: another failure without record or footer": {
			comment: "❌ **The `implementer` agent stopped:** boom\n\n<!-- ai-harness:run agent=implementer entry=1 round=1 -->", cause: OlderEngine,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			now := time.Now().UTC()
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			mem.AddIssue(4, true)
			mem.AddComment(4, "ai-bot", "✅ done\n\n"+usage.Format(rec("r0", 4, now, 1)))
			if tc.comment != "" {
				mem.AddComment(4, "ai-bot", tc.comment)
			}
			if tc.review != "" {
				pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "x", Head: "ai/4-x", Base: "main"})
				if err != nil {
					t.Fatal(err)
				}
				mem.AddReview(pr.Number, "ai-bot", forge.ReviewRequestChanges, tc.review)
			}
			tickets, err := CollectWith(ctx, mem, "ai-bot", budgets{}, &fakeSignals{}, now.Add(-time.Hour), discard)
			if err != nil {
				t.Fatal(err)
			}
			o := Aggregate(tickets, time.Time{}, now.Add(time.Hour)).Outcomes.Total
			var wantClass, wantCause map[string]int
			if tc.class != "" {
				wantClass = map[string]int{tc.class: 1}
			}
			if tc.cause != "" {
				wantCause = map[string]int{tc.cause: 1}
			}
			if !reflect.DeepEqual(o.ByClass, wantClass) || !reflect.DeepEqual(o.FailedByCause, wantCause) {
				t.Errorf("by class %v, by cause %v; want %v, %v", o.ByClass, o.FailedByCause, wantClass, wantCause)
			}
		})
	}
}

// TestTheFormatsCarryOlderEngineAndNeverReported: failed runs under "(older engine)" and "(never
// reported)" and findings by engine show in Markdown, JSON and CSV, and the CSV columns that existed
// before keep their positions, the two new ones last (FR-15, NFR-2, AC-24, AC-35).
func TestTheFormatsCarryOlderEngineAndNeverReported(t *testing.T) {
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	tickets := []Ticket{{Number: 4, Events: []Event{
		{Kind: EventFinding, Agent: "reviewer", At: at, Engine: "v0.15.0"},
		{Kind: EventFinding, Agent: "reviewer", At: at, Engine: "v0.14.1"},
		{Kind: EventFinding, Agent: "reviewer", At: at},
	}, Runs: []Run{
		{Agent: "implementer", At: at, Failed: true},
		{Agent: "implementer", At: at, Failed: true, Engine: "v0.14.1"},
		{Agent: "implementer", At: at, Failed: true, NeverReported: true},
		{Agent: "implementer", At: at, Failed: true, Engine: "v0.15.0"},
		{Agent: "implementer", At: at, Failed: true, Engine: "v0.15.0", Cause: usage.CauseChecks},
	}}}
	r := Aggregate(tickets, from, to)

	md := write(t, r, "outcome", "md")
	for _, want := range []string{
		"| 3 | 1 (not recorded) · 2 (older engine) | 5 | 1 checks · 1 (not recorded) · 2 (older engine) · 1 (never reported) |",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("md misses %q:\n%s", want, md)
		}
	}

	var doc struct {
		Outcomes struct {
			Total outcomeJSON `json:"total"`
		} `json:"outcomes"`
	}
	if err := json.Unmarshal([]byte(write(t, r, "outcome", "json")), &doc); err != nil {
		t.Fatal(err)
	}
	j := doc.Outcomes.Total
	if want := map[string]int{NotRecorded: 1, OlderEngine: 2}; !reflect.DeepEqual(j.FindingsByClass, want) {
		t.Errorf("json findings_by_class %v, want %v", j.FindingsByClass, want)
	}
	if j.FailedByCause[OlderEngine] != 2 || j.FailedByCause[NeverReported] != 1 || j.FailedByCause[NotRecorded] != 1 || j.FailedByCause["checks"] != 1 || len(j.FailedByCause) != 12 {
		t.Errorf("json failed_by_cause %v", j.FailedByCause)
	}

	out := write(t, r, "outcome", "csv")
	cs, header := csvTables(t, out), outcomeHeader(t, out)
	// The columns before this change, in their order (AC-24), then the two new ones, then
	// budget_raises_without_amount (#512), failed_memory (#816) and failed_stalled (#813).
	want := []string{"table", "key", "question_rounds", "questions", "ok_rounds", "budget_raises", "budget_added_usd", "budget_refused",
		"review_rounds", "approvals", "review_stops", "grants", "granted_rounds", "fix_rounds", "reviewed_tickets", "blocking_findings", "findings_by_class",
		"failed_runs", "failed_turn_limit", "failed_timeout", "failed_job_deadline", "failed_checks", "failed_report", "failed_cannot_start", "failed_other",
		"failed_not_recorded", "commands", "commands_by_verb", "refused_commands", "refused_by_verb", "command_tickets",
		"failed_older_engine", "failed_never_reported", "budget_raises_without_amount", "failed_memory", "failed_stalled"}
	if !reflect.DeepEqual(header, want) {
		t.Errorf("csv header\n%v\nwant\n%v", header, want)
	}
	row := cs["outcome_total"][0]
	at2 := func(col string) string { return row[slices.Index(want, col)] }
	if at2("findings_by_class") != "(not recorded)=1;(older engine)=2" || at2("failed_runs") != "5" || at2("failed_checks") != "1" ||
		at2("failed_not_recorded") != "1" || at2("failed_older_engine") != "2" || at2("failed_never_reported") != "1" {
		t.Errorf("csv total %v", row)
	}
}

// outcomeHeader is the header line of the outcome CSV.
func outcomeHeader(t *testing.T, out string) []string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "table,key,question_rounds") {
			return strings.Split(line, ",")
		}
	}
	t.Fatalf("no outcome header in:\n%s", out)
	return nil
}

// countingSource is the in-memory forge, recording each listing Collect makes.
type countingSource struct {
	*forge.Memory
	calls []string
}

func (s *countingSource) note(call string) { s.calls = append(s.calls, call) }

func (s *countingSource) GetIssue(ctx context.Context, n int64) (forge.Issue, error) {
	s.note("issue")
	return s.Memory.GetIssue(ctx, n)
}

func (s *countingSource) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	s.note("comments")
	return s.Memory.ListComments(ctx, n)
}

func (s *countingSource) CommentsSince(ctx context.Context, since time.Time) ([]forge.Comment, error) {
	s.note("since")
	return s.Memory.CommentsSince(ctx, since)
}

func (s *countingSource) ListPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	s.note("pulls")
	return s.Memory.ListPullRequests(ctx)
}

func (s *countingSource) ListMergedPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	s.note("merged")
	return s.Memory.ListMergedPullRequests(ctx)
}

func (s *countingSource) ListReviews(ctx context.Context, n int64) ([]forge.Review, error) {
	s.note("reviews")
	return s.Memory.ListReviews(ctx, n)
}

func (s *countingSource) ListLineComments(ctx context.Context, n int64) ([]forge.LineComment, error) {
	s.note("lines")
	return s.Memory.ListLineComments(ctx, n)
}

// TestReadingEnginesListsNothingMore: a ticket with a review naming its engine and a never-reported
// run is read with one listing of each kind, as before the change: the engine comes from the bodies
// Collect reads anyway (NFR-3, AC-26).
func TestReadingEnginesListsNothingMore(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true)
	mem.AddComment(4, "ai-bot", "✅ done\n\n"+usage.Format(rec("r0", 4, now, 1)))
	mem.AddComment(4, "ai-bot", "⚠️ **This run never reported.**\n\n<!-- ai-harness:run agent=implementer entry=1 round=1 -->")
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "x", Head: "ai/4-x", Base: "main"})
	if err != nil {
		t.Fatal(err)
	}
	mem.AddReview(pr.Number, "ai-bot", forge.ReviewRequestChanges, "changes\n\n"+footer("reviewer", "v0.15.0"))
	src := &countingSource{Memory: mem}
	if _, err := CollectWith(ctx, src, "ai-bot", budgets{}, &fakeSignals{}, now.Add(-time.Hour), discard); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, c := range src.calls {
		counts[c]++
	}
	// The listings of before the change: the pull requests and the recent comments once, the line
	// comments of the open pull request for the period, then the ticket, its comments, and the pull
	// request's conversation, reviews and line comments. Reading an engine adds none.
	want := map[string]int{"pulls": 1, "merged": 1, "since": 1, "issue": 1, "comments": 2, "reviews": 1, "lines": 2}
	if !reflect.DeepEqual(counts, want) {
		t.Errorf("listings %v, want %v (calls %v)", counts, want, src.calls)
	}
}
