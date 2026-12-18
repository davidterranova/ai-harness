package digest

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// failingIssues is a repository whose issues cannot be listed.
type failingIssues struct{ *forge.Memory }

func (failingIssues) ListIssues(context.Context, forge.ListFilter) ([]forge.Issue, error) {
	return nil, errors.New("404 not found")
}

// budgets gives each ticket its budget, $5 when not set.
type budgets map[int64]float64

func (b budgets) TicketBudget(_ context.Context, ticket int64, _ []forge.Comment) (float64, error) {
	if usd, ok := b[ticket]; ok {
		return usd, nil
	}
	return 5, nil
}

func foot(agent, cost string) string {
	return "<sub>" + agent + " · claude-sonnet-5-5 · 9 turns · 2m · 1 in / 2 out tokens · ~$" + cost + " · v0.7.0 · [run](https://git/run/1)</sub>"
}

// period is a period around now: the in-memory forge stamps comments with the real clock.
func period() (time.Time, time.Time) { return time.Now().Add(-time.Hour), time.Now().Add(time.Hour) }

func TestCollectAndRender(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(2, true, "status/in-review", "workflow/feature@3")
	mem.AddIssue(6, true, "status/in-progress", "ai/failed")
	mem.AddIssue(7, true, "status/in-progress")
	mem.SetTitle(2, "Lint")
	mem.SetTitle(6, "Backup")
	mem.AddComment(2, "ai-bot", "✅ opened #8\n\n"+foot("implementer", "0.12"))
	mem.AddComment(6, "ai-bot", "**ai-harness**: the `reviewer` agent stopped: 422\n\n"+foot("reviewer", "0.10"))
	mem.AddComment(7, "ai-bot", "⏳ The `implementer` agent is working")
	mem.AddComment(7, "dev", foot("implementer", "9.00"))
	from, to := period()
	cqrs := Collect(ctx, "homelab/cqrs", mem, "ai-bot", budgets{6: 0}, from, to, discard)
	broken := Collect(ctx, "homelab/gone", failingIssues{mem}, "ai-bot", budgets{}, from, to, discard)
	if cqrs.Err != nil || cqrs.Runs["implementer"].Runs != 1 || cqrs.Runs["reviewer"].Failed != 1 || cqrs.ByStatus["in-progress"] != 2 {
		t.Fatalf("collected %+v", cqrs)
	}
	out := Render([]Repo{cqrs, broken}, from, to, "https://git/")
	for _, want := range []string{
		"| homelab/cqrs | 2 in-progress · 1 in-review | 2 | 1 | ~$0.22 |",
		"| homelab/gone | could not be read: 404 not found |",
		"| **All** | | **2** | **1** | **~$0.22** |",
		"- [homelab/cqrs#6](https://git/homelab/cqrs/issues/6) Backup: `ai/failed`",
		"| implementer | 1 | 0 | ~$0.12 |",
		"| reviewer | 1 | 1 | ~$0.10 |",
		// Spend against budget, for each ticket with a run (AC-9).
		"## Spend against budget",
		"| [homelab/cqrs #2](https://git/homelab/cqrs/issues/2) Lint | open | ~$0.12 | $5.00 | 2% |",
		"| [homelab/cqrs #6](https://git/homelab/cqrs/issues/6) Backup | open | ~$0.10 | no limit | no limit |",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("digest misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "homelab/cqrs #7") {
		t.Errorf("a ticket without a run has no spend row:\n%s", out)
	}
	if end := time.Date(2026, 12, 9, 7, 0, 0, 0, time.UTC); Title(end) != "Harness digest: week of 2026-12-02" {
		t.Errorf("Title = %q", Title(end))
	}
}

func TestRenderWithoutRuns(t *testing.T) {
	from, to := period()
	out := Render([]Repo{{Name: "homelab/cqrs", ByStatus: map[string]int{}, Runs: map[string]AgentRuns{}}}, from, to, "https://git")
	for _, want := range []string{"## Waiting for a human", "## Runs by agent\n\nNo agent ran.", "## Spend against budget\n\nNo ticket had a run."} {
		if !strings.Contains(out, want) {
			t.Errorf("digest misses %q:\n%s", want, out)
		}
	}
}

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestCollectCountsEachRunOnce(t *testing.T) {
	rec := func(id string, cost float64) string {
		return usage.Format(usage.Record{Version: usage.Version, RunID: id, Agent: "implementer", Model: "m", Outcome: usage.OK,
			Usage: usage.Usage{CostUSD: cost}, Models: []usage.Model{{Model: "m", Usage: usage.Usage{CostUSD: cost}}}})
	}
	tests := map[string]struct {
		// prepare adds comments to ticket #4 and, as the handoff comment, to its pull request.
		prepare func(mem *forge.Memory, pull int64)
		runs    int
		cost    float64
	}{
		"a run reported on the ticket and in its CI handoff comment (AC-8)": {func(mem *forge.Memory, pull int64) {
			mem.AddComment(4, "ai-bot", "✅ opened #8\n\n"+foot("implementer", "0.12")+"\n"+rec("9-c1", 0.123))
			mem.AddComment(pull, "ai-bot", "CI changes\n"+foot("implementer", "0.12")+"\n"+rec("9-c1", 0.123))
		}, 1, 0.123},
		"two runs": {func(mem *forge.Memory, _ int64) {
			mem.AddComment(4, "ai-bot", "✅ opened #8\n\n"+foot("implementer", "0.12")+"\n"+rec("9-c1", 0.123))
			mem.AddComment(4, "ai-bot", "✅ updated #8\n\n"+foot("implementer", "0.12")+"\n"+rec("10-c3", 0.123))
		}, 2, 0.246},
		"older comments that repeat a footer": {func(mem *forge.Memory, pull int64) {
			mem.AddComment(4, "ai-bot", "✅ opened #8\n\n"+foot("implementer", "0.12"))
			mem.AddComment(pull, "ai-bot", "CI changes\n"+foot("implementer", "0.12"))
		}, 1, 0.12},
		"a person's comment with a record": {func(mem *forge.Memory, _ int64) {
			mem.AddComment(4, "dev", foot("implementer", "9.00")+"\n"+rec("9-c1", 9))
		}, 0, 0},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			mem.AddIssue(4, true)
			pr, err := mem.CreatePullRequest(context.Background(), forge.PullRequest{Title: "x", Head: "ai/4-x", Base: "main"})
			if err != nil {
				t.Fatal(err)
			}
			tc.prepare(mem, pr.Number)
			from, to := period()
			got := Collect(context.Background(), "homelab/cqrs", mem, "ai-bot", budgets{}, from, to, discard)
			a := got.Runs["implementer"]
			if got.Err != nil || a.Runs != tc.runs || math.Abs(a.CostUSD-tc.cost) > 1e-9 {
				t.Errorf("runs = %+v (%v), want %d runs costing %v", a, got.Err, tc.runs, tc.cost)
			}
		})
	}
}

func TestCollectWarnsOfAMalformedRecordWithItsIssueAndComment(t *testing.T) {
	var logs strings.Builder
	log := slog.New(slog.NewTextHandler(&logs, nil))
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(7, true)
	mem.AddComment(7, "ai-bot", "✅ opened #8\n\n"+foot("implementer", "0.12")+"\n<!-- ai-harness:usage {not json} -->")
	from, to := period()
	got := Collect(context.Background(), "homelab/cqrs", mem, "ai-bot", budgets{}, from, to, log)
	if a := got.Runs["implementer"]; a.Runs != 1 || math.Abs(a.CostUSD-0.12) > 1e-9 {
		t.Errorf("runs = %+v, want the footer's run costing 0.12", a)
	}
	out := logs.String()
	for _, want := range []string{"level=WARN", "issue=7", "comment=7001"} {
		if !strings.Contains(out, want) {
			t.Errorf("log misses %q:\n%s", want, out)
		}
	}
}

// failingComments is a repository whose comments cannot be read.
type failingComments struct{ *forge.Memory }

func (failingComments) CommentsSince(context.Context, time.Time) ([]forge.Comment, error) {
	return nil, errors.New("HTTP 500")
}

func TestARunsReadFailureRendersCouldNotBeRead(t *testing.T) {
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	from, to := period()
	got := Collect(context.Background(), "homelab/cqrs", failingComments{mem}, "ai-bot", budgets{}, from, to, discard)
	if out := Render([]Repo{got}, from, to, "https://git"); !strings.Contains(out, "| homelab/cqrs | could not be read: list comments since") {
		t.Errorf("digest:\n%s", out)
	}
}

type fakeSink struct {
	*forge.Memory
	created []string
	closed  []int64
}

func (f *fakeSink) CreateIssue(_ context.Context, title, _ string, labels []string) (forge.Issue, error) {
	f.created = append(f.created, title)
	return forge.Issue{Number: 99, Title: title}, nil
}
func (f *fakeSink) CloseIssue(_ context.Context, n int64) error {
	f.closed = append(f.closed, n)
	return nil
}

func TestPublishClosesTheEarlierDigest(t *testing.T) {
	ctx := context.Background()
	sink := &fakeSink{Memory: forge.NewMemory(workflow.ExclusiveScopes)}
	if _, err := sink.EnsureLabel(ctx, forge.LabelSpec{Name: "harness/ignore"}); err != nil {
		t.Fatal(err)
	}
	sink.AddIssue(5, true, "harness/ignore") // last week's digest
	sink.AddIssue(6, true)                   // a ticket
	sink.AddIssue(7, true, "harness/ignore") // ignored, but not a digest
	sink.SetTitle(5, "Harness digest: week of 2026-11-25")
	sink.SetTitle(7, "Notes")
	if _, err := Publish(ctx, sink, "Harness digest: week of 2026-12-02", "body"); err != nil {
		t.Fatal(err)
	}
	if len(sink.created) != 1 || len(sink.closed) != 1 || sink.closed[0] != 5 {
		t.Fatalf("created %v, closed %v", sink.created, sink.closed)
	}
}
