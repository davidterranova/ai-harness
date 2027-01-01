package stats

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// reviewerTicket is ticket n read with signals, with ok reviewer runs that did their job, failed and
// deferred ones, and reviews review rounds and approvals, all in the period.
func reviewerTicket(n int64, ok, failed, deferred, changes, approvals int) Ticket {
	at := from.Add(time.Hour)
	t := Ticket{Number: n, Open: true, Reviewer: "reviewer"}
	for range ok {
		t.Runs = append(t.Runs, Run{Agent: "reviewer", At: at})
	}
	for range failed {
		t.Runs = append(t.Runs, Run{Agent: "reviewer", At: at, Failed: true})
	}
	for range deferred {
		t.Runs = append(t.Runs, Run{Agent: "reviewer", At: at, Deferred: true})
	}
	for range changes {
		t.Events = append(t.Events, Event{Kind: EventReviewChanges, Agent: "reviewer", At: at})
	}
	for range approvals {
		t.Events = append(t.Events, Event{Kind: EventReviewApprove, Agent: "reviewer", At: at})
	}
	return t
}

// TestReviewerRunsBreakdown: the reviewer's runs of the period by outcome, next to the reviews
// recorded, and the tickets where the runs that did their job outnumber the reviews (FR-9, FR-10,
// AC-18, AC-30, AC-31, AC-32, EC-12, EC-13, EC-14).
func TestReviewerRunsBreakdown(t *testing.T) {
	at := from.Add(time.Hour)
	twelve := func() []Ticket {
		var out []Ticket
		for i := range 12 { // #1 has a difference of 1, …, #12 of 12
			out = append(out, reviewerTicket(int64(i+1), i+1, 0, 0, 0, 0))
		}
		return out
	}
	tests := []struct {
		name    string
		tickets []Ticket
		want    ReviewerRuns
		md      string
	}{
		{
			name:    "AC-18: 4 did their job, 1 failed, 1 deferred, 3 reviews on one ticket",
			tickets: []Ticket{reviewerTicket(4, 4, 1, 1, 2, 1)},
			want:    ReviewerRuns{Agent: "reviewer", OK: 4, Failed: 1, Deferred: 1, Reviews: 3, Tickets: []ReviewerGap{{Number: 4, Extra: 1}}},
			md:      "**Reviewer runs** (`reviewer`): 4 did their job, 1 failed, 1 deferred; 3 reviews recorded (review rounds plus approvals). More runs that did their job than reviews on: #4 (+1).",
		},
		{
			name:    "AC-30: fewer runs than reviews lists no ticket",
			tickets: []Ticket{reviewerTicket(4, 2, 0, 0, 3, 0)},
			want:    ReviewerRuns{Agent: "reviewer", OK: 2, Reviews: 3},
			md:      "**Reviewer runs** (`reviewer`): 2 did their job, 0 failed, 0 deferred; 3 reviews recorded (review rounds plus approvals). No ticket has more runs that did their job than reviews.",
		},
		{
			name:    "AC-31: 12 tickets list the 10 largest, then the rest",
			tickets: twelve(),
			want: ReviewerRuns{Agent: "reviewer", OK: 78, Tickets: []ReviewerGap{
				{Number: 12, Extra: 12}, {Number: 11, Extra: 11}, {Number: 10, Extra: 10}, {Number: 9, Extra: 9}, {Number: 8, Extra: 8},
				{Number: 7, Extra: 7}, {Number: 6, Extra: 6}, {Number: 5, Extra: 5}, {Number: 4, Extra: 4}, {Number: 3, Extra: 3},
			}, More: 2},
			md: "#12 (+12), #11 (+11), #10 (+10), #9 (+9), #8 (+8), #7 (+7), #6 (+6), #5 (+5), #4 (+4), #3 (+3), and 2 more.",
		},
		{
			name:    "AC-32: no reviewer run says so",
			tickets: []Ticket{reviewerTicket(4, 0, 0, 0, 1, 0)},
			want:    ReviewerRuns{Agent: "reviewer", Reviews: 1},
			md:      "**Reviewer runs** (`reviewer`): none in this period; 1 review recorded (review rounds plus approvals).",
		},
		{
			name: "equal differences by number; a pull request of its own",
			tickets: []Ticket{
				reviewerTicket(9, 2, 0, 0, 1, 0),
				func() Ticket { t := reviewerTicket(5, 1, 0, 0, 0, 0); t.Pull = true; return t }(),
			},
			want: ReviewerRuns{Agent: "reviewer", OK: 3, Reviews: 1, Tickets: []ReviewerGap{{Number: 5, Pull: true, Extra: 1}, {Number: 9, Extra: 1}}},
			md:   "on: PR #5 (+1), #9 (+1).",
		},
		{
			name: "out of the period, segments, refusals, other agents and other events do not count",
			tickets: []Ticket{{Number: 4, Reviewer: "reviewer", Runs: []Run{
				{Agent: "reviewer", At: at},
				{Agent: "reviewer", At: at, Continues: true},
				{Agent: "reviewer", At: at, Refused: true},
				{Agent: "reviewer", At: from.Add(-time.Hour)},
				{Agent: "implementer", At: at},
			}, Events: []Event{
				{Kind: EventReviewChanges, Agent: "reviewer", At: from.Add(-time.Hour)},
				{Kind: EventReviewStop, Agent: "reviewer", At: at},
				{Kind: EventReviewRestart, Agent: "reviewer", At: at},
			}}},
			want: ReviewerRuns{Agent: "reviewer", OK: 1, Tickets: []ReviewerGap{{Number: 4, Extra: 1}}},
			md:   "1 did their job, 0 failed, 0 deferred; 0 reviews recorded",
		},
		{
			name:    "without signals, no breakdown",
			tickets: []Ticket{{Number: 4, Runs: []Run{{Agent: "reviewer", At: at}}}},
			want:    ReviewerRuns{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := Aggregate(tt.tickets, from, to)
			if !reflect.DeepEqual(r.Outcomes.Reviewer, tt.want) {
				t.Errorf("breakdown %+v, want %+v", r.Outcomes.Reviewer, tt.want)
			}
			md := write(t, r, "outcome", "md")
			if tt.md == "" {
				if strings.Contains(md, "Reviewer runs") {
					t.Errorf("md has a breakdown:\n%s", md)
				}
				return
			}
			if !strings.Contains(md, tt.md) {
				t.Errorf("md misses %q:\n%s", tt.md, md)
			}
		})
	}
}

// outcomeCSVHeader and outcomeJSONKeys are the columns of the outcome rows before the reviewer
// breakdown, which adds none (NFR-2), then failed_memory (#816) and failed_stalled (#813).
const outcomeCSVHeader = "table,key,question_rounds,questions,ok_rounds,budget_raises,budget_added_usd,budget_refused,review_rounds,approvals,review_stops,grants,granted_rounds,fix_rounds,reviewed_tickets,blocking_findings,findings_by_class,failed_runs,failed_turn_limit,failed_timeout,failed_job_deadline,failed_checks,failed_report,failed_cannot_start,failed_other,failed_not_recorded,commands,commands_by_verb,refused_commands,refused_by_verb,command_tickets,failed_older_engine,failed_never_reported,budget_raises_without_amount,failed_memory,failed_stalled"

var outcomeJSONKeys = []string{"approvals", "blocking_findings", "budget_added_usd", "budget_raises", "budget_raises_without_amount", "budget_refused", "command_tickets", "commands",
	"commands_by_verb", "failed_by_cause", "failed_runs", "findings_by_class", "fix_rounds", "granted_rounds", "grants", "key", "ok_rounds",
	"question_rounds", "questions", "refused_by_verb", "refused_commands", "review_rounds", "review_stops", "reviewed_tickets"}

// TestReviewerRunsInEveryFormat: JSON holds the breakdown in `reviewer_runs`, and the outcome rows keep
// their columns in md, JSON and CSV (AC-33, NFR-2, A-8).
func TestReviewerRunsInEveryFormat(t *testing.T) {
	r := Aggregate([]Ticket{reviewerTicket(4, 4, 1, 1, 2, 1)}, from, to)

	var doc struct {
		Outcomes struct {
			Total        map[string]any   `json:"total"`
			ByAgent      []map[string]any `json:"by_agent"`
			ReviewerRuns *json.RawMessage `json:"reviewer_runs"`
		} `json:"outcomes"`
	}
	out := write(t, r, "outcome", "json")
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Outcomes.ReviewerRuns == nil {
		t.Fatalf("json has no reviewer_runs:\n%s", out)
	}
	var got reviewerRunsJSON
	if err := json.Unmarshal(*doc.Outcomes.ReviewerRuns, &got); err != nil {
		t.Fatal(err)
	}
	want := reviewerRunsJSON{Agent: "reviewer", OK: 4, Failed: 1, Deferred: 1, Reviews: 3, Tickets: []reviewerGapJSON{{Number: 4, Kind: "ticket", Extra: 1}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("reviewer_runs %+v, want %+v", got, want)
	}
	for _, row := range append(doc.Outcomes.ByAgent, doc.Outcomes.Total) {
		keys := make([]string, 0, len(row))
		for k := range row {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if !reflect.DeepEqual(keys, outcomeJSONKeys) {
			t.Errorf("json row keys %v, want %v", keys, outcomeJSONKeys)
		}
	}

	csvOut := write(t, r, "outcome", "csv")
	if header, _, _ := strings.Cut(csvOut, "\n"); header != outcomeCSVHeader {
		t.Errorf("csv header\n%s\nwant\n%s", header, outcomeCSVHeader)
	}
	if strings.Contains(csvOut, "reviewer_runs") || strings.Contains(csvOut, "did their job") {
		t.Errorf("csv holds the breakdown:\n%s", csvOut)
	}

	md := write(t, r, "outcome", "md")
	if !strings.Contains(md, "| Row | "+OutcomeColumns+" |") || !strings.Contains(md, "| **Total** | "+r.Outcomes.Total.Cells()+" |") {
		t.Errorf("md table changed:\n%s", md)
	}
	if strings.Index(md, "**Reviewer runs**") < strings.Index(md, "| **Total** |") {
		t.Errorf("the breakdown is not under the table:\n%s", md)
	}

	if out := write(t, Aggregate([]Ticket{{Number: 4}}, from, to), "outcome", "json"); strings.Contains(out, "reviewer_runs") {
		t.Errorf("json without signals has reviewer_runs:\n%s", out)
	}
}

// readCountingSource counts the reads Collect makes of the forge.
type readCountingSource struct {
	*forge.Memory
	calls map[string]int
}

func (c *readCountingSource) count(name string, n int64) { c.calls[fmt.Sprintf("%s %d", name, n)]++ }

func (c *readCountingSource) GetIssue(ctx context.Context, n int64) (forge.Issue, error) {
	c.count("GetIssue", n)
	return c.Memory.GetIssue(ctx, n)
}

func (c *readCountingSource) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	c.count("ListComments", n)
	return c.Memory.ListComments(ctx, n)
}

func (c *readCountingSource) CommentsSince(ctx context.Context, since time.Time) ([]forge.Comment, error) {
	c.count("CommentsSince", 0)
	return c.Memory.CommentsSince(ctx, since)
}

func (c *readCountingSource) ListPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	c.count("ListPullRequests", 0)
	return c.Memory.ListPullRequests(ctx)
}

func (c *readCountingSource) ListMergedPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	c.count("ListMergedPullRequests", 0)
	return c.Memory.ListMergedPullRequests(ctx)
}

func (c *readCountingSource) ListReviews(ctx context.Context, n int64) ([]forge.Review, error) {
	c.count("ListReviews", n)
	return c.Memory.ListReviews(ctx, n)
}

func (c *readCountingSource) ListLineComments(ctx context.Context, n int64) ([]forge.LineComment, error) {
	c.count("ListLineComments", n)
	return c.Memory.ListLineComments(ctx, n)
}

// unnamedSignals is fakeSignals that names no reviewer, as before the breakdown existed.
type unnamedSignals struct{ fakeSignals }

func (unnamedSignals) Reviewer() string { return "" }

// TestReviewerRunsReadNothingMore: the breakdown comes from what Collect already reads, so a collection
// with the reviewer's name makes the same reads as one without (AC-26, NFR-3).
func TestReviewerRunsReadNothingMore(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	read := func(signals Signals) (map[string]int, []Ticket) {
		mem := forge.NewMemory(workflow.ExclusiveScopes)
		mem.AddIssue(4, true)
		mem.AddComment(4, "ai-bot", report(rec("r1", 4, now, 1)))
		pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "x", Head: "ai/4-x", Base: "main"})
		if err != nil {
			t.Fatal(err)
		}
		review := rec("r2", 4, now, 1)
		review.Agent = "reviewer"
		mem.AddReview(pr.Number, "ai-bot", forge.ReviewComment, "review\n\n"+usage.Format(review))
		src := &readCountingSource{Memory: mem, calls: map[string]int{}}
		tickets, err := CollectWith(ctx, src, "ai-bot", budgets{}, signals, now.Add(-time.Hour), discard)
		if err != nil {
			t.Fatal(err)
		}
		return src.calls, tickets
	}
	before, _ := read(&unnamedSignals{})
	after, tickets := read(&fakeSignals{})
	if !reflect.DeepEqual(before, after) {
		t.Errorf("reads with the breakdown %v, without %v", after, before)
	}
	if got := Aggregate(tickets, time.Time{}, now.Add(time.Hour)).Outcomes.Reviewer; got.OK != 1 {
		t.Errorf("breakdown %+v, want the reviewer's run in a review counted", got)
	}
}

// TestAQuietPeriodSaysThereWasNoReviewerRun: a period in which no ticket is read still gets the
// breakdown when the tickets are read with signals, saying there was no reviewer run; without
// signals there is none (AC-32, EC-12, TD-8).
func TestAQuietPeriodSaysThereWasNoReviewerRun(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	tests := []struct {
		name    string
		signals Signals
		md      string // "" means no line
		json    bool
	}{
		{name: "with signals", signals: &fakeSignals{}, md: "**Reviewer runs** (`reviewer`): none in this period; 0 reviews recorded (review rounds plus approvals).", json: true},
		{name: "without signals", signals: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			mem.AddIssue(4, true) // no comment: nothing of the period
			tickets, err := CollectWith(ctx, mem, "ai-bot", budgets{}, tt.signals, now.Add(-time.Hour), discard)
			if err != nil {
				t.Fatal(err)
			}
			if len(tickets) != 0 {
				t.Fatalf("read %d tickets, want none in a quiet period", len(tickets))
			}
			r := Aggregate(tickets, now.Add(-time.Hour), now.Add(time.Hour))
			r.Outcomes.NameReviewer(tt.signals)

			md := write(t, r, "outcome", "md")
			if tt.md == "" && strings.Contains(md, "**Reviewer runs**") {
				t.Errorf("md has a breakdown without signals:\n%s", md)
			}
			if tt.md != "" && !strings.Contains(md, tt.md) {
				t.Errorf("md misses %q:\n%s", tt.md, md)
			}

			var doc struct {
				Outcomes struct {
					ReviewerRuns *reviewerRunsJSON `json:"reviewer_runs"`
				} `json:"outcomes"`
			}
			out := write(t, r, "outcome", "json")
			if err := json.Unmarshal([]byte(out), &doc); err != nil {
				t.Fatal(err)
			}
			if !tt.json {
				if doc.Outcomes.ReviewerRuns != nil {
					t.Errorf("json has reviewer_runs without signals:\n%s", out)
				}
				return
			}
			want := reviewerRunsJSON{Agent: "reviewer", Tickets: []reviewerGapJSON{}}
			if doc.Outcomes.ReviewerRuns == nil || !reflect.DeepEqual(*doc.Outcomes.ReviewerRuns, want) {
				t.Errorf("reviewer_runs %+v, want %+v:\n%s", doc.Outcomes.ReviewerRuns, want, out)
			}
		})
	}
}
