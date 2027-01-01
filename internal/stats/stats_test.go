package stats

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

// budgets gives each ticket its budget, $5 when not set.
type budgets map[int64]float64

func (b budgets) TicketBudget(_ context.Context, is forge.Issue, _ []forge.Comment) (float64, error) {
	if usd, ok := b[is.Number]; ok {
		return usd, nil
	}
	return 5, nil
}

// rec is the record of run id by the implementer for ticket, ended at end, costing cost on model opus.
func rec(id string, ticket int64, end time.Time, cost float64) usage.Record {
	return usage.Record{Version: usage.Version, RunID: id, Agent: "implementer", Model: "opus", Outcome: usage.OK, End: end, Ticket: ticket,
		Usage: usage.Usage{CostUSD: cost}}
}

// report is a run comment that carries r.
func report(r usage.Record) string { return "✅ done\n\n" + usage.Format(r) }

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// spendRow is the row without its durations, dates and causes, which duration_test.go checks.
func spendRow(r TicketRow) TicketRow {
	r.DurationS, r.RunsWithoutDuration, r.OpenedAt, r.ClosedAt, r.FailedByCause = 0, 0, time.Time{}, time.Time{}, nil
	return r
}

// The run of `/ai resolve-conflicts` on a pull request linked to no ticket records the pull request as
// its ticket and no workflow: it counts for the pull request, as a ticket of its own (#420, AC-4).
func TestCollectCountsAResolveRunOnAPullRequestOfItsOwn(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "Docs", Head: "docs/x", Base: "main", Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	mem.AddComment(pr.Number, "ai-bot", report(rec("r1", pr.Number, now, 0.48)))
	tickets, err := Collect(ctx, mem, "ai-bot", budgets{}, now.Add(-time.Hour), discard)
	if err != nil {
		t.Fatal(err)
	}
	rows := Aggregate(tickets, now.Add(-time.Hour), now.Add(time.Hour)).Tickets
	if len(rows) != 1 || rows[0].Number != pr.Number || !rows[0].Pull || !near(rows[0].SpendUSD, 0.48) || rows[0].Runs != 1 {
		t.Errorf("rows %+v, want pull request #%d with $0.48 in one run", rows, pr.Number)
	}
}

// TestCollectAndAggregate reads a repository with runs in and before the period.
func TestCollectAndAggregate(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	since, to := now.Add(-24*time.Hour), now.Add(time.Hour)
	before := since.Add(-48 * time.Hour)
	mem := forge.NewMemory(workflow.ExclusiveScopes)

	// #4: a run before the period, one in it on two models, and a failed review on its pull request,
	// whose handoff comment repeats the run of the period.
	mem.AddIssue(4, true, "workflow/feature@6")
	mem.SetTitle(4, "Lint | format")
	mem.AddComment(4, "ai-bot", report(rec("r1", 4, before, 2)))
	r2 := rec("r2", 4, now, 1)
	r2.Workflow, r2.WorkflowVersion = "feature", 6
	r2.Usage = usage.Usage{InputTokens: 11, OutputTokens: 20, CacheReadTokens: 5, CacheWriteTokens: 2, CostUSD: 1}
	r2.Models = []usage.Model{
		{Model: "haiku", Usage: usage.Usage{InputTokens: 1, CostUSD: 0.4}},
		{Model: "opus", Usage: usage.Usage{InputTokens: 10, OutputTokens: 20, CacheReadTokens: 5, CacheWriteTokens: 2, CostUSD: 0.6}},
	}
	mem.AddComment(4, "ai-bot", report(r2))
	pr4, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "x", Head: "ai/4-lint", Base: "main"})
	if err != nil {
		t.Fatal(err)
	}
	mem.AddComment(pr4.Number, "ai-bot", "CI changes\n"+usage.Format(r2))
	r3 := rec("r3", 4, now, 0.5)
	r3.Agent, r3.Outcome = "reviewer", usage.Failed
	mem.AddReview(pr4.Number, "ai-bot", forge.ReviewComment, "agent stopped: x\n\n"+usage.Format(r3))

	// #5 is open and at its budget, #6 closed and over it, #7 has no limit (AC-5, AC-12).
	mem.AddIssue(5, true)
	mem.AddComment(5, "ai-bot", report(rec("r5", 5, now, 1)))
	mem.AddIssue(6, false)
	mem.AddComment(6, "ai-bot", report(rec("r6", 6, now, 2)))
	mem.AddIssue(7, true)
	mem.AddComment(7, "ai-bot", report(rec("r7", 7, now, 3)))
	// #8 has a run before the period only.
	mem.AddIssue(8, true)
	mem.AddComment(8, "ai-bot", report(rec("r8", 8, before, 9)))
	// A pull request linked to no ticket (AC-11).
	pr9, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "Bump", Head: "deps/bump", Base: "main"})
	if err != nil {
		t.Fatal(err)
	}
	r9 := rec("r9", 0, now, 0.25)
	r9.Agent = "assistant"
	mem.AddComment(pr9.Number, "ai-bot", report(r9))
	// #10: a comment written before the usage record, read from its footer, in the ticket's workflow.
	mem.AddIssue(10, true, "workflow/bug@1")
	mem.AddComment(10, "ai-bot", "✅ done\n\n<sub>implementer · m · 9 turns · 2m · 1 in / 2 out tokens · ~$0.12 · [run](https://git/run/1)</sub>")
	// #11: a run that ended in the period on a comment created before it (AC-17).
	mem.AddIssue(11, true)
	mem.AddComment(11, "ai-bot", report(rec("r11", 11, now, 0.5)))
	mem.SetCreated(11, 0, before)
	// A person's comment never counts.
	mem.AddIssue(12, true)
	mem.AddComment(12, "dev", report(rec("r12", 12, now, 7)))
	// #13's only run of the period is an /ai ask answered in a line thread of its pull request, on a
	// platform whose threads take replies: the listing of recent comments has no line comments. So is
	// the only run of a pull request linked to no ticket.
	mem.ThreadReplies = true
	mem.AddIssue(13, true)
	lineRun := func(head string, r usage.Record) int64 {
		pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "Docs", Head: head, Base: "main"})
		if err != nil {
			t.Fatal(err)
		}
		thread := mem.AddLineComment(pr.Number, forge.LineComment{Author: "dev", Body: "/ai ask why?", Path: "a.go", Line: 3})
		if _, err := mem.ReplyInThread(ctx, pr.Number, thread.ID, report(r)); err != nil {
			t.Fatal(err)
		}
		return pr.Number
	}
	r13 := rec("r13", 13, now, 0.75)
	r13.Agent = "assistant"
	lineRun("ai/13-docs", r13)
	r14 := rec("r14", 0, now, 0.5)
	r14.Agent = "assistant"
	pr14 := lineRun("docs/typo", r14)

	tickets, err := Collect(ctx, mem, "ai-bot", budgets{5: 1, 6: 1, 7: 0}, since, discard)
	if err != nil {
		t.Fatal(err)
	}
	r := Aggregate(tickets, since, to)

	wantRows := []TicketRow{
		{Number: 4, Title: "Lint | format", Open: true, SpendUSD: 3.5, BudgetUSD: 5, BudgetToday: true, Runs: 3, Failed: 1}, // AC-3
		{Number: 5, Title: "issue 5", Open: true, SpendUSD: 1, BudgetUSD: 1, BudgetToday: true, Runs: 1},
		{Number: 6, Title: "issue 6", SpendUSD: 2, BudgetUSD: 1, BudgetToday: true, Runs: 1},
		{Number: 7, Title: "issue 7", Open: true, SpendUSD: 3, BudgetToday: true, Runs: 1},
		{Number: 10, Title: "issue 10", Open: true, SpendUSD: 0.12, BudgetUSD: 5, BudgetToday: true, Runs: 1},
		{Number: 11, Title: "issue 11", Open: true, SpendUSD: 0.5, BudgetUSD: 5, BudgetToday: true, Runs: 1},
		{Number: 13, Title: "issue 13", Open: true, SpendUSD: 0.75, BudgetUSD: 5, BudgetToday: true, Runs: 1},
		{Number: pr9.Number, Title: "Bump", Open: true, Pull: true, SpendUSD: 0.25, Runs: 1},
		{Number: pr14, Title: "Docs", Open: true, Pull: true, SpendUSD: 0.5, Runs: 1},
	}
	if len(r.Tickets) != len(wantRows) {
		t.Fatalf("rows %+v", r.Tickets)
	}
	for i, want := range wantRows {
		got := r.Tickets[i]
		if !near(got.SpendUSD, want.SpendUSD) {
			t.Errorf("row %d spend %v, want %v", i, got.SpendUSD, want.SpendUSD)
		}
		got.SpendUSD = want.SpendUSD
		if got = spendRow(got); !reflect.DeepEqual(got, want) {
			t.Errorf("row %d = %+v, want %+v", i, got, want)
		}
	}
	if len(r.OverBudget) != 1 || r.OverBudget[0].Number != 5 {
		t.Errorf("over budget %+v, want #5 only (AC-5)", r.OverBudget)
	}
	if got := r.Tickets[3].ShareText(); got != "no limit" {
		t.Errorf("share of #7 = %q (AC-12)", got)
	}
	if got := r.Tickets[7]; got.BudgetText() != "none" || got.Ref() != "PR #"+strconv.FormatInt(pr9.Number, 10) {
		t.Errorf("pull request row %+v: budget %q", got, got.BudgetText())
	}

	// The totals count the runs of the period only (AC-4), each once.
	totals := map[string][]Total{"agent": r.ByAgent, "model": r.ByModel, "workflow": r.ByWorkflow, "week": r.ByWeek}
	for _, want := range []struct {
		table, key   string
		runs, failed int
		cost         float64
		usage        usage.Usage
	}{
		{"agent", "implementer", 6, 0, 1 + 1 + 2 + 3 + 0.12 + 0.5, usage.Usage{InputTokens: 11, OutputTokens: 20, CacheReadTokens: 5, CacheWriteTokens: 2}},
		{"agent", "reviewer", 1, 1, 0.5, usage.Usage{}},
		{"agent", "assistant", 3, 0, 0.25 + 0.75 + 0.5, usage.Usage{}},
		{"model", "haiku", 1, 0, 0.4, usage.Usage{InputTokens: 1}},
		{"model", "opus", 9, 1, 0.6 + 0.5 + 1 + 2 + 3 + 0.25 + 0.5 + 0.75 + 0.5, usage.Usage{InputTokens: 10, OutputTokens: 20, CacheReadTokens: 5, CacheWriteTokens: 2}},
		{"model", NotRecorded, 1, 0, 0.12, usage.Usage{}},
		// The review's record names no workflow: it takes the ticket's label.
		{"workflow", "feature@6", 2, 1, 1.5, usage.Usage{InputTokens: 11, OutputTokens: 20, CacheReadTokens: 5, CacheWriteTokens: 2}},
		{"workflow", "bug@1", 1, 0, 0.12, usage.Usage{}},
		{"workflow", NotRecorded, 7, 0, 1 + 2 + 3 + 0.25 + 0.5 + 0.75 + 0.5, usage.Usage{}},
		{"week", Week(now), 10, 1, 8.37 + 0.75 + 0.5, usage.Usage{InputTokens: 11, OutputTokens: 20, CacheReadTokens: 5, CacheWriteTokens: 2}},
	} {
		var got *Total
		for i := range totals[want.table] {
			if totals[want.table][i].Key == want.key {
				got = &totals[want.table][i]
			}
		}
		if got == nil {
			t.Errorf("by %s: no %s in %+v", want.table, want.key, totals[want.table])
			continue
		}
		u := got.Usage
		u.CostUSD = 0
		if got.Runs != want.runs || got.Failed != want.failed || !near(got.CostUSD, want.cost) || u != want.usage {
			t.Errorf("by %s, %s = %+v; want %d runs, %d failed, $%v, %+v", want.table, want.key, *got, want.runs, want.failed, want.cost, want.usage)
		}
	}
	if len(r.ByWeek) != 1 {
		t.Errorf("weeks %+v", r.ByWeek)
	}
}

// TestAggregatePlacesRunsInThePeriod: a run counts in the period by its time, both ends included,
// and in the ISO week of that time.
func TestAggregatePlacesRunsInThePeriod(t *testing.T) {
	from := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC) // a Monday, week 51
	to := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)   // the next Monday, week 52
	tests := []struct {
		name  string
		at    time.Time
		count bool
		week  string
	}{
		{"before the period", from.Add(-time.Second), false, ""},
		{"at its start", from, true, "2026-W51"},
		{"on the Sunday", time.Date(2026, 12, 20, 23, 59, 0, 0, time.UTC), true, "2026-W51"},
		{"at its end", to, true, "2026-W52"},
		{"after it", to.Add(time.Second), false, ""},
		{"in another zone", time.Date(2026, 12, 21, 0, 30, 0, 0, time.FixedZone("CET", 3600)), true, "2026-W51"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run := Run{Agent: "implementer", Workflow: NotRecorded, At: tt.at, Usage: usage.Usage{CostUSD: 1},
				Models: []usage.Model{{Model: "opus", Usage: usage.Usage{CostUSD: 1}}}}
			r := Aggregate([]Ticket{{Number: 4, Open: true, Budget: 5, Runs: []Run{run}}}, from, to)
			if got := len(r.Tickets) == 1 && len(r.ByAgent) == 1; got != tt.count {
				t.Fatalf("counted %t, want %t: %+v", got, tt.count, r)
			}
			if tt.count && r.ByWeek[0].Key != tt.week {
				t.Errorf("week %q, want %q", r.ByWeek[0].Key, tt.week)
			}
			if !tt.count && r.Ran() {
				t.Errorf("Ran with no run in the period")
			}
		})
	}
}

func TestTicketRowText(t *testing.T) {
	tests := []struct {
		row                TicketRow
		budget, share, ref string
		over               bool
	}{
		{TicketRow{Number: 4, SpendUSD: 1.25, BudgetUSD: 5}, "$5.00", "25%", "#4", false},
		{TicketRow{Number: 4, SpendUSD: 5, BudgetUSD: 5}, "$5.00", "100%", "#4", true},
		{TicketRow{Number: 4, SpendUSD: 9, BudgetUSD: 0}, "no limit", "no limit", "#4", false},
		{TicketRow{Number: 9, SpendUSD: 9, Pull: true}, "none", "—", "PR #9", false},
	}
	for _, tt := range tests {
		if b, s, ref, over := tt.row.BudgetText(), tt.row.ShareText(), tt.row.Ref(), tt.row.OverBudget(); b != tt.budget || s != tt.share || ref != tt.ref || over != tt.over {
			t.Errorf("%+v: %q %q %q %t; want %q %q %q %t", tt.row, b, s, ref, over, tt.budget, tt.share, tt.ref, tt.over)
		}
	}
}

// failing is a repository with one read that fails.
type failing struct {
	*forge.Memory
	fail string
}

var errRead = errors.New("HTTP 403 forbidden")

func (f failing) ListPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	if f.fail == "pulls" {
		return nil, errRead
	}
	return f.Memory.ListPullRequests(ctx)
}

func (f failing) CommentsSince(ctx context.Context, since time.Time) ([]forge.Comment, error) {
	if f.fail == "since" {
		return nil, errRead
	}
	return f.Memory.CommentsSince(ctx, since)
}

func (f failing) ListReviews(ctx context.Context, n int64) ([]forge.Review, error) {
	if f.fail == "reviews" {
		return nil, errRead
	}
	return f.Memory.ListReviews(ctx, n)
}

func (f failing) ListLineComments(ctx context.Context, n int64) ([]forge.LineComment, error) {
	if f.fail == "lines" {
		return nil, errRead
	}
	return f.Memory.ListLineComments(ctx, n)
}

// budgetFails cannot resolve a budget.
type budgetFails struct{}

func (budgetFails) TicketBudget(context.Context, forge.Issue, []forge.Comment) (float64, error) {
	return 0, errRead
}

// TestCollectReturnsReadFailures: a read that fails fails the command (AC-16).
func TestCollectReturnsReadFailures(t *testing.T) {
	tests := []struct {
		fail    string
		budgets Budgets
	}{{"pulls", budgets{}}, {"since", budgets{}}, {"reviews", budgets{}}, {"lines", budgets{}}, {"", budgetFails{}}}
	for _, tt := range tests {
		t.Run(tt.fail, func(t *testing.T) {
			ctx := context.Background()
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			mem.AddIssue(4, true)
			mem.AddComment(4, "ai-bot", report(rec("r1", 4, time.Now(), 1)))
			if _, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "x", Head: "ai/4-x", Base: "main"}); err != nil {
				t.Fatal(err)
			}
			_, err := Collect(ctx, failing{mem, tt.fail}, "ai-bot", tt.budgets, time.Now().Add(-time.Hour), discard)
			if !errors.Is(err, errRead) {
				t.Errorf("Collect = %v, want the read failure", err)
			}
		})
	}
}

// lineReads records the pull requests whose line comments are listed.
type lineReads struct {
	*forge.Memory
	read []int64
}

func (l *lineReads) ListLineComments(ctx context.Context, n int64) ([]forge.LineComment, error) {
	l.read = append(l.read, n)
	return l.Memory.ListLineComments(ctx, n)
}

// TestCollectListsTheLineCommentsOfOpenPullRequestsOnly: the search for the runs of the period lists
// the line comments of the open pull requests, never those of a merged one (NFR-1); a run in a merged
// pull request's line thread still counts through its ticket's whole-life read, when the ticket had
// another run in the period.
func TestCollectListsTheLineCommentsOfOpenPullRequestsOnly(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	since := now.Add(-time.Hour)
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.ThreadReplies = true
	lineRun := func(ticket int64, head, id string, merged bool) int64 {
		pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "x", Head: head, Base: "main"})
		if err != nil {
			t.Fatal(err)
		}
		thread := mem.AddLineComment(pr.Number, forge.LineComment{Author: "dev", Body: "/ai ask why?", Path: "a.go", Line: 3})
		r := rec(id, ticket, now, 1)
		r.Agent = "assistant"
		if _, err := mem.ReplyInThread(ctx, pr.Number, thread.ID, report(r)); err != nil {
			t.Fatal(err)
		}
		if merged {
			for i := range mem.Pulls {
				if mem.Pulls[i].Number == pr.Number {
					mem.Pulls[i].Open, mem.Pulls[i].Merged = false, true
				}
			}
		}
		return pr.Number
	}
	// #4 has a run in its comments and one in a line thread of its merged pull request.
	mem.AddIssue(4, true)
	mem.AddComment(4, "ai-bot", report(rec("r4", 4, now, 1)))
	merged4 := lineRun(4, "ai/4-x", "r4-line", true)
	// #5's only run is in a line thread of its merged pull request: it is not found.
	mem.AddIssue(5, true)
	merged5 := lineRun(5, "ai/5-x", "r5-line", true)
	// #6's only run is in a line thread of its open pull request.
	mem.AddIssue(6, true)
	open6 := lineRun(6, "ai/6-x", "r6-line", false)

	src := &lineReads{Memory: mem}
	l, err := readLinks(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := recentItems(ctx, src, since, l); err != nil {
		t.Fatal(err)
	}
	if len(src.read) != 1 || src.read[0] != open6 {
		t.Errorf("recentItems listed the line comments of %v, want #%d only (not merged #%d, #%d)", src.read, open6, merged4, merged5)
	}

	tickets, err := Collect(ctx, &lineReads{Memory: mem}, "ai-bot", budgets{}, since, discard)
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]int{}
	for _, tk := range tickets {
		got[tk.Number] = len(tk.Runs)
	}
	if want := map[int64]int{4: 2, 6: 1}; len(got) != len(want) || got[4] != want[4] || got[6] != want[6] {
		t.Errorf("runs by ticket %v, want %v", got, want)
	}
}

// TestCollectKeepsTheRunsOfADeletedTicket: a ticket that is gone keeps the runs of the period reported
// on its pull requests.
func TestCollectKeepsTheRunsOfADeletedTicket(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "x", Head: "ai/40-x", Base: "main"}) // #40 is gone
	if err != nil {
		t.Fatal(err)
	}
	mem.AddComment(pr.Number, "ai-bot", report(rec("r1", 40, time.Now(), 1)))
	tickets, err := Collect(ctx, mem, "ai-bot", budgets{}, time.Now().Add(-time.Hour), discard)
	if err != nil {
		t.Fatal(err)
	}
	if len(tickets) != 1 || tickets[0].Number != 40 || len(tickets[0].Runs) != 1 || tickets[0].Open {
		t.Errorf("tickets %+v", tickets)
	}
}

// TestCollectSkipsTheRunsOfAPullRequestClosedWithoutMerging: a run reported on a pull request closed
// without merging does not count for the ticket its record names, as in the budget check (EC-12, A-5).
func TestCollectSkipsTheRunsOfAPullRequestClosedWithoutMerging(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	closedRun := func(ticket int64, head, id string) {
		pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "x", Head: head, Base: "main"})
		if err != nil {
			t.Fatal(err)
		}
		mem.AddComment(pr.Number, "ai-bot", report(rec(id, ticket, now, 1)))
		for i := range mem.Pulls {
			if mem.Pulls[i].Number == pr.Number {
				mem.Pulls[i].Open, mem.Pulls[i].Merged = false, false
			}
		}
	}
	// #4 has a run in its comments, and one on its pull request closed without merging.
	mem.AddIssue(4, true)
	mem.AddComment(4, "ai-bot", report(rec("r4", 4, now, 1)))
	closedRun(4, "ai/4-x", "r4-closed")
	// #5's only run is on its pull request closed without merging.
	mem.AddIssue(5, true)
	closedRun(5, "ai/5-x", "r5-closed")

	tickets, err := Collect(ctx, mem, "ai-bot", budgets{}, now.Add(-time.Hour), discard)
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]int{}
	for _, tk := range tickets {
		got[tk.Number] = len(tk.Runs)
	}
	if got[4] != 1 || got[5] != 0 {
		t.Errorf("runs by ticket %v, want #4's own run only and none for #5", got)
	}
}

// bodyBudgets resolves a budget from the ticket's description, as dispatch's resolver reads its size.
type bodyBudgets struct{}

func (bodyBudgets) TicketBudget(_ context.Context, is forge.Issue, _ []forge.Comment) (float64, error) {
	if strings.Contains(is.Body, "Size: large") {
		return 40, nil
	}
	return 20, nil
}

// TestCollectPassesTheTicketToItsBudget: Collect resolves a ticket's budget from the ticket as it
// listed it, description included, so that its size counts (#484 AC-11, TD-2).
func TestCollectPassesTheTicketToItsBudget(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true)
	if err := mem.EditIssueBody(ctx, 4, "Size: large"); err != nil {
		t.Fatal(err)
	}
	mem.AddComment(4, "ai-bot", report(rec("r1", 4, time.Now(), 30)))
	tickets, err := Collect(ctx, mem, "ai-bot", bodyBudgets{}, time.Now().Add(-time.Hour), discard)
	if err != nil {
		t.Fatal(err)
	}
	if len(tickets) != 1 || tickets[0].Budget != 40 {
		t.Fatalf("tickets %+v, want #4 with a $40 budget", tickets)
	}
}
