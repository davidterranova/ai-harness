package dispatch

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// runComment is a bot comment that reports the run id at the given unrounded cost, with its footer.
func runComment(id string, cost float64) string {
	return "answer\n\n<sub>assistant · m · 1 turns · 1s · 1 in / 1 out tokens · ~$0.00 · [run](https://git/run/1)</sub>\n" +
		usage.Format(usage.Record{Version: usage.Version, RunID: id, Agent: "assistant", Outcome: usage.OK, Usage: usage.Usage{CostUSD: cost}})
}

// openPull opens a pull request from head with the given description.
func openPull(t *testing.T, mem *forge.Memory, head, body string) int64 {
	t.Helper()
	pr, err := mem.CreatePullRequest(context.Background(), forge.PullRequest{Title: "x", Head: head, Base: "main", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	return pr.Number
}

// closePull closes a pull request, merged or not.
func closePull(mem *forge.Memory, number int64, merged bool) {
	for i := range mem.Pulls {
		if mem.Pulls[i].Number == number {
			mem.Pulls[i].Open, mem.Pulls[i].Merged = false, merged
		}
	}
}

func TestTicketSpendCountsTheRunsOnItsPullRequests(t *testing.T) {
	tests := []struct {
		name string
		// prepare adds runs to ticket #4 and its pull requests.
		prepare func(t *testing.T, mem *forge.Memory)
		want    float64
	}{
		{"no linked pull request: the ticket's own runs (AC-6)", func(t *testing.T, mem *forge.Memory) {
			mem.AddComment(4, "ai-bot", runComment("r1", 3))
			other := openPull(t, mem, "ai/5-other", "Closes #5") // another ticket's
			mem.AddComment(other, "ai-bot", runComment("r9", 9))
		}, 3},
		{"an answer in the pull request's conversation (AC-1)", func(t *testing.T, mem *forge.Memory) {
			mem.AddComment(4, "ai-bot", runComment("r1", 3))
			pr := openPull(t, mem, "ai/4-x", "")
			mem.AddComment(pr, "ai-bot", runComment("r2", 3))
		}, 6},
		{"a pull request linked by its description", func(t *testing.T, mem *forge.Memory) {
			pr := openPull(t, mem, "feature/x", "Closes #4")
			mem.AddComment(pr, "ai-bot", runComment("r2", 2))
		}, 2},
		{"an answer in a line thread (AC-2)", func(t *testing.T, mem *forge.Memory) {
			pr := openPull(t, mem, "ai/4-x", "")
			first := mem.AddLineComment(pr, forge.LineComment{Author: "dev", Body: "/ai ask why?", Path: "a.go", Line: 3})
			mem.AddLineComment(pr, forge.LineComment{Author: "ai-bot", Body: runComment("r2", 3), Path: "a.go", Line: 3, ThreadID: first.ID})
		}, 3},
		{"a review (AC-3)", func(t *testing.T, mem *forge.Memory) {
			pr := openPull(t, mem, "ai/4-x", "")
			mem.AddReview(pr, "ai-bot", forge.ReviewComment, runComment("r2", 3))
		}, 3},
		{"a run reported on the ticket and in a review counts once (AC-3, EC-3)", func(t *testing.T, mem *forge.Memory) {
			mem.AddComment(4, "ai-bot", runComment("r1", 3))
			pr := openPull(t, mem, "ai/4-x", "")
			mem.AddReview(pr, "ai-bot", forge.ReviewComment, runComment("r1", 3))
			mem.AddComment(pr, "ai-bot", runComment("r1", 3)) // its CI handoff comment
		}, 3},
		{"a merged pull request (AC-4)", func(t *testing.T, mem *forge.Memory) {
			pr := openPull(t, mem, "ai/4-x", "")
			mem.AddComment(pr, "ai-bot", runComment("r2", 3))
			closePull(mem, pr, true)
		}, 3},
		{"a pull request closed without merging (AC-7)", func(t *testing.T, mem *forge.Memory) {
			mem.AddComment(4, "ai-bot", runComment("r1", 1))
			pr := openPull(t, mem, "ai/4-x", "")
			mem.AddComment(pr, "ai-bot", runComment("r2", 3))
			closePull(mem, pr, false)
		}, 1},
		{"unrounded costs (AC-5)", func(t *testing.T, mem *forge.Memory) {
			mem.AddComment(4, "ai-bot", runComment("r1", 0.004))
			pr := openPull(t, mem, "ai/4-x", "")
			mem.AddComment(pr, "ai-bot", runComment("r2", 0.004))
			mem.AddReview(pr, "ai-bot", forge.ReviewComment, runComment("r3", 0.004))
		}, 0.012},
		{"an answer to a line command in the conversation, without thread replies (AC-8)", func(t *testing.T, mem *forge.Memory) {
			mem.ThreadReplies = false
			pr := openPull(t, mem, "ai/4-x", "")
			mem.AddLineComment(pr, forge.LineComment{Author: "dev", Body: "/ai ask why?", Path: "a.go", Line: 3})
			mem.AddComment(pr, "ai-bot", runComment("r2", 3))
		}, 3},
		{"only the bot's comments count", func(t *testing.T, mem *forge.Memory) {
			pr := openPull(t, mem, "ai/4-x", "")
			mem.AddComment(pr, "dev", runComment("r2", 3))
			mem.AddReview(pr, "dev", forge.ReviewComment, runComment("r3", 3))
			mem.AddLineComment(pr, forge.LineComment{Author: "dev", Body: runComment("r4", 3), Path: "a.go", Line: 3})
		}, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
			tc.prepare(t, mem)
			comments, err := mem.ListComments(ctx, 4)
			if err != nil {
				t.Fatal(err)
			}
			got, err := svc.ticketSpend(ctx, 4, comments)
			if err != nil || math.Abs(got-tc.want) > 1e-9 {
				t.Errorf("ticketSpend = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

func TestRunsOnThePullRequestStopTheAgentAtTheBudget(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: x (#4)\n\nx"}}}
	mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"Makefile"}}}, nil)
	budget := 5.0
	svc.States.Project.TicketBudgetUSD = &budget
	mem.AddComment(4, "ai-bot", runComment("r1", 3))
	pr := openPull(t, mem, "ai/4-x", "")
	mem.AddComment(pr, "ai-bot", runComment("r2", 3))

	if ran, err := svc.RunState(ctx, 4); err != nil || !ran || len(runner.tasks) != 0 {
		t.Fatalf("RunState = %t, %v; agent runs %d", ran, err, len(runner.tasks))
	}
	is, _ := mem.GetIssue(ctx, 4)
	if c := lastComment(mem, 4); !is.HasLabel("ai/failed") || !strings.Contains(c, "Ticket budget reached") || !strings.Contains(c, "about $6.00") {
		t.Fatalf("labels %v, comment %q", is.Labels, c)
	}
}

// pullReadFails fails one read of pull request #pull, or one listing of pull requests.
type pullReadFails struct {
	*forge.Memory
	pull int64
	fail string
}

var errRead = errors.New("HTTP 500")

func (p *pullReadFails) ListComments(ctx context.Context, number int64) ([]forge.Comment, error) {
	if p.fail == "comments" && number == p.pull {
		return nil, errRead
	}
	return p.Memory.ListComments(ctx, number)
}

func (p *pullReadFails) ListReviews(ctx context.Context, number int64) ([]forge.Review, error) {
	if p.fail == "reviews" && number == p.pull {
		return nil, errRead
	}
	return p.Memory.ListReviews(ctx, number)
}

func (p *pullReadFails) ListLineComments(ctx context.Context, number int64) ([]forge.LineComment, error) {
	if p.fail == "lines" && number == p.pull {
		return nil, errRead
	}
	return p.Memory.ListLineComments(ctx, number)
}

func (p *pullReadFails) ListPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	if p.fail == "open" {
		return nil, errRead
	}
	return p.Memory.ListPullRequests(ctx)
}

func (p *pullReadFails) ListMergedPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	if p.fail == "merged" {
		return nil, errRead
	}
	return p.Memory.ListMergedPullRequests(ctx)
}

// TestAFailedReadOfThePullRequestFailsBeforeTheClaim: the run fails and leaves no "⏳" claim (AC-9).
func TestAFailedReadOfThePullRequestFailsBeforeTheClaim(t *testing.T) {
	for _, fail := range []string{"comments", "reviews", "lines", "open", "merged"} {
		t.Run(fail, func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: x (#4)\n\nx"}}}
			mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"Makefile"}}}, nil)
			budget := 5.0
			svc.States.Project.TicketBudgetUSD = &budget
			pr := openPull(t, mem, "ai/4-x", "")
			svc.T = &pullReadFails{Memory: mem, pull: pr, fail: fail}

			ran, err := svc.RunState(ctx, 4)
			if !errors.Is(err, errRead) || ran || len(runner.tasks) != 0 {
				t.Fatalf("RunState = %t, %v; agent runs %d", ran, err, len(runner.tasks))
			}
			for _, c := range mem.Comments[4] {
				if strings.Contains(c, "⏳") {
					t.Fatalf("a claim was left behind: %q", c)
				}
			}
		})
	}
}
