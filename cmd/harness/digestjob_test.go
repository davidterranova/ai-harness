package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/digest"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// watched is an in-memory forge that counts the reads a digest must make once, and fails some of them.
type watched struct {
	*forge.Memory
	comments     map[int64]int
	merged       int
	failComments int64 // the issue whose comments cannot be listed
	failClosed   bool  // the closed issues, listed without a label, cannot be
}

func (w *watched) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	w.comments[n]++
	if n == w.failComments {
		return nil, errors.New("HTTP 502")
	}
	return w.Memory.ListComments(ctx, n)
}

func (w *watched) ListMergedPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	w.merged++
	return w.Memory.ListMergedPullRequests(ctx)
}

func (w *watched) ListIssues(ctx context.Context, f forge.ListFilter) ([]forge.Issue, error) {
	if w.failClosed && !f.Open && f.Label == "" {
		return nil, errors.New("HTTP 503")
	}
	return w.Memory.ListIssues(ctx, f)
}

// The tickets of twoWeeks: one with a run in the period and a --budget on its pull request, one with a
// run in the period before only, and one closed in the period whose only run is older than both.
const (
	recentTicket = 1
	olderTicket  = 2
	closedTicket = 3
)

// twoWeeks is a repository with activity in both periods of a weekly digest that ends now, and the
// digest that was posted when the period started.
func twoWeeks(t *testing.T) *watched {
	t.Helper()
	ctx, now := context.Background(), time.Now()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	run := func(ticket int64, id string, daysAgo int, cost float64) {
		end := now.AddDate(0, 0, -daysAgo)
		mem.AddComment(ticket, "ai-bot", "✅ done\n\n"+usage.Format(usage.Record{Version: usage.Version, RunID: id, Agent: "implementer", Model: "m",
			Outcome: usage.OK, End: end, Ticket: ticket, Usage: usage.Usage{CostUSD: cost}}))
		mem.SetCreated(ticket, len(mem.Comments[ticket])-1, end)
	}
	mem.AddIssue(recentTicket, true, "status/in-review", "ai/failed")
	mem.AddIssue(olderTicket, true, "status/in-review")
	mem.AddIssue(closedTicket, true)
	run(recentTicket, "1", 2, 1.5)
	run(recentTicket, "2", 9, 1)
	run(olderTicket, "3", 9, 2)
	run(closedTicket, "4", 40, 6)
	mem.SetClosed(closedTicket, now.AddDate(0, 0, -1))
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "One", Head: "ai/1-one", Base: "main"})
	if err != nil {
		t.Fatal(err)
	}
	mem.Pulls[0].Open, mem.Pulls[0].Merged = false, true
	mem.AddComment(pr.Number, "o", "/ai retry --budget 20") // by the owner of o/r
	cmds, err := mem.ListComments(ctx, pr.Number)
	if err != nil {
		t.Fatal(err)
	}
	mem.AddComment(recentTicket, "ai-bot", fmt.Sprintf("ok\n\n<!-- ai-harness:budget usd=20.00 cmd=%d on=%d -->", cmds[0].ID, pr.Number))

	mem.AddIssue(10, false, "harness/ignore")
	mem.SetTitle(10, digest.Title(now.AddDate(0, 0, -7)))
	if err := mem.EditIssueBody(ctx, 10, "## Waiting for a human\n\n- a\n- b\n- c\n\n## Runs by agent\n"); err != nil {
		t.Fatal(err)
	}
	return &watched{Memory: mem, comments: map[int64]int{}}
}

// runDigestJob runs a digest of f without the retro, and returns what it printed and logged.
func runDigestJob(t *testing.T, f forge.Forge, dryRun bool) (stdout, logs string) {
	t.Helper()
	var out, log strings.Builder
	err := digestJob{
		start: time.Now(), client: f, bot: "ai-bot", repo: "o/r", serverURL: "https://git", harnessDir: "../../harness", days: 7,
		dryRun: dryRun, noRetro: true, stdout: &out, getenv: func(string) string { return "" }, log: slog.New(slog.NewTextHandler(&log, nil)),
	}.run(context.Background())
	if err != nil {
		t.Fatalf("digest = %v\n%s", err, log.String())
	}
	return out.String(), log.String()
}

const (
	waitingLine = "- **Waiting for a person:** 1 now, 3 in the previous digest (−2)\n"
	runsLine    = "- **Runs:** 1, 2 in the period before (−1)\n"
	costLine    = "- **Cost:** ~$1.50, ~$3.00 in the period before (−$1.50)\n"
	closedLine  = "- **Cost per closed ticket, over its whole life:** ~$6.00 over 1 closed ticket; no ticket with a run was closed in the period before\n"
	spendRow    = "| [o/r #1](https://git/o/r/issues/1) issue 1 | open | ~$2.50 | $20.00 (today's) | 12% |\n"
)

// TestADryRunPrintsTheDigestAndPostsNothing holds AC-22 of #756, and AC-19: with a --budget written on a
// pull request, the comments of each issue and pull request are still listed once, as are the merged
// pull requests.
func TestADryRunPrintsTheDigestAndPostsNothing(t *testing.T) {
	ctx := context.Background()
	w := twoWeeks(t)
	open, err := w.Memory.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		t.Fatal(err)
	}
	stdout, _ := runDigestJob(t, w, true)
	for _, want := range []string{"# Harness digest: week of ", waitingLine, runsLine, costLine, closedLine, spendRow, "## Spend against budget\n\n<details><summary>1 row</summary>\n"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout misses %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "# Retro") {
		t.Errorf("--no-retro printed a retro:\n%s", stdout)
	}
	after, err := w.Memory.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil || len(after) != len(open) {
		t.Errorf("%d open issues after the dry run, %d before (%v)", len(after), len(open), err)
	}
	if w.merged != 1 {
		t.Errorf("the merged pull requests were listed %d times, want 1", w.merged)
	}
	for _, n := range []int64{recentTicket, olderTicket, closedTicket, w.Pulls[0].Number} {
		if w.comments[n] != 1 {
			t.Errorf("the comments of #%d were listed %d times, want 1", n, w.comments[n])
		}
	}
	for n, reads := range w.comments {
		if reads > 1 {
			t.Errorf("the comments of #%d were listed %d times", n, reads)
		}
	}
}

// TestADigestIsPostedWhenAComparisonCannotBeRead holds AC-13 and AC-24 of #756: only the lines that
// depend on the failed read say so, the failure is logged, and the repository is not unreadable.
func TestADigestIsPostedWhenAComparisonCannotBeRead(t *testing.T) {
	const unread = "; the period before could not be read\n"
	tests := []struct {
		name string
		fail func(*watched)
		want []string
		logs string
	}{
		{"a ticket of the period before", func(w *watched) { w.failComments = olderTicket },
			[]string{waitingLine, "- **Runs:** 1" + unread, "- **Failed runs:** 0" + unread, "- **Cost:** ~$1.50" + unread, closedLine,
				"- **Blocking findings:** none in the period" + unread, spendRow}, "HTTP 502"},
		{"the closed issues", func(w *watched) { w.failClosed = true },
			[]string{waitingLine, runsLine, costLine, "whole life:** the period could not be read" + unread, spendRow}, "HTTP 503"},
		{"a closed ticket with no run in either period", func(w *watched) { w.failComments = closedTicket },
			[]string{waitingLine, runsLine, costLine, "whole life:** the period could not be read; no ticket with a run was closed in the period before\n", spendRow}, "HTTP 502"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := twoWeeks(t)
			tt.fail(w)
			stdout, logs := runDigestJob(t, w, false)
			var number int64
			if _, err := fmt.Sscanf(stdout, "posted #%d", &number); err != nil {
				t.Fatalf("stdout = %q, want the posted digest", stdout)
			}
			is, err := w.GetIssue(context.Background(), number)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tt.want {
				if !strings.Contains(is.Body, want) {
					t.Errorf("digest misses %q:\n%s", want, is.Body)
				}
			}
			if strings.Contains(is.Body, "| o/r | could not be read") {
				t.Errorf("the repository is reported as unreadable:\n%s", is.Body)
			}
			if !strings.Contains(logs, "level=WARN") || !strings.Contains(logs, tt.logs) {
				t.Errorf("no warning with %q:\n%s", tt.logs, logs)
			}
		})
	}
}
