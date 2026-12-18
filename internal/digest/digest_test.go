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

type fakeSource struct {
	issues   []forge.Issue
	comments []forge.Comment
	err      error
}

func (f fakeSource) ListIssues(context.Context, forge.ListFilter) ([]forge.Issue, error) {
	return f.issues, f.err
}
func (f fakeSource) CommentsSince(context.Context, time.Time) ([]forge.Comment, error) {
	return f.comments, nil
}

func foot(agent, cost string) string {
	return "<sub>" + agent + " · claude-sonnet-5-5 · 9 turns · 2m · 1 in / 2 out tokens · ~$" + cost + " · v0.7.0 · [run](https://git/run/1)</sub>"
}

func TestCollectAndRender(t *testing.T) {
	ctx := context.Background()
	src := fakeSource{
		issues: []forge.Issue{
			{Number: 2, Title: "Lint", Open: true, Labels: []string{"status/in-review", "workflow/feature@3"}},
			{Number: 6, Title: "Backup", Open: true, Labels: []string{"status/in-progress", "ai/failed"}},
			{Number: 7, Title: "Docs", Open: true, Labels: []string{"status/in-progress"}},
		},
		comments: []forge.Comment{
			{Author: "ai-bot", Body: "✅ opened #8\n\n" + foot("implementer", "0.12")},
			{Author: "ai-bot", Body: "**ai-harness**: the `reviewer` agent stopped: 422\n\n" + foot("reviewer", "0.10")},
			{Author: "ai-bot", Body: "⏳ The `implementer` agent is working"},
			{Author: "dev", Body: foot("implementer", "9.00")},
		},
	}
	cqrs := Collect(ctx, "homelab/cqrs", src, "ai-bot", time.Time{}, discard)
	broken := Collect(ctx, "homelab/gone", fakeSource{err: errors.New("404 not found")}, "ai-bot", time.Time{}, discard)
	if cqrs.Runs["implementer"].Runs != 1 || cqrs.Runs["reviewer"].Failed != 1 || cqrs.ByStatus["in-progress"] != 2 {
		t.Fatalf("collected %+v", cqrs)
	}
	from, to := time.Date(2026, 12, 2, 7, 0, 0, 0, time.UTC), time.Date(2026, 12, 9, 7, 0, 0, 0, time.UTC)
	out := Render([]Repo{cqrs, broken}, from, to, "https://git/")
	for _, want := range []string{
		"| homelab/cqrs | 2 in-progress · 1 in-review | 2 | 1 | ~$0.22 |",
		"| homelab/gone | could not be read: 404 not found |",
		"| **All** | | **2** | **1** | **~$0.22** |",
		"- [homelab/cqrs#6](https://git/homelab/cqrs/issues/6) Backup: `ai/failed`",
		"| implementer | 1 | 0 | ~$0.12 |",
		"| reviewer | 1 | 1 | ~$0.10 |",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("digest misses %q:\n%s", want, out)
		}
	}
	if Title(to) != "Harness digest: week of 2026-12-02" {
		t.Errorf("Title = %q", Title(to))
	}
}

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestCollectCountsEachRunOnce(t *testing.T) {
	rec := func(id string, cost float64) string {
		return usage.Format(usage.Record{Version: usage.Version, RunID: id, Agent: "implementer", Model: "m", Outcome: usage.OK,
			Usage: usage.Usage{CostUSD: cost}, Models: []usage.Model{{Model: "m", Usage: usage.Usage{CostUSD: cost}}}})
	}
	tests := map[string]struct {
		comments []forge.Comment
		runs     int
		cost     float64
	}{
		"a run reported on the ticket and in its CI handoff comment": {
			[]forge.Comment{
				{ID: 1, Author: "ai-bot", Body: "✅ opened #8\n\n" + foot("implementer", "0.12") + "\n" + rec("9-c1", 0.123)},
				{ID: 2, Author: "ai-bot", Body: "CI changes\n" + foot("implementer", "0.12") + "\n" + rec("9-c1", 0.123)},
			}, 1, 0.123,
		},
		"two runs": {
			[]forge.Comment{
				{ID: 1, Author: "ai-bot", Body: "✅ opened #8\n\n" + foot("implementer", "0.12") + "\n" + rec("9-c1", 0.123)},
				{ID: 3, Author: "ai-bot", Body: "✅ updated #8\n\n" + foot("implementer", "0.12") + "\n" + rec("10-c3", 0.123)},
			}, 2, 0.246,
		},
		"older comments that repeat a footer": {
			[]forge.Comment{
				{ID: 1, Author: "ai-bot", Body: "✅ opened #8\n\n" + foot("implementer", "0.12")},
				{ID: 2, Author: "ai-bot", Body: "CI changes\n" + foot("implementer", "0.12")},
			}, 1, 0.12,
		},
		"a person's comment with a record": {
			[]forge.Comment{{ID: 1, Author: "dev", Body: foot("implementer", "9.00") + "\n" + rec("9-c1", 9)}}, 0, 0,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got := Collect(context.Background(), "homelab/cqrs", fakeSource{comments: tc.comments}, "ai-bot", time.Time{}, discard)
			a := got.Runs["implementer"]
			if a.Runs != tc.runs || math.Abs(a.CostUSD-tc.cost) > 1e-9 {
				t.Errorf("runs = %+v, want %d runs costing %v", a, tc.runs, tc.cost)
			}
		})
	}
}

func TestCollectWarnsOfAMalformedRecordWithItsIssueAndComment(t *testing.T) {
	var logs strings.Builder
	log := slog.New(slog.NewTextHandler(&logs, nil))
	comments := []forge.Comment{
		{ID: 31, Number: 7, Author: "ai-bot", Body: "✅ opened #8\n\n" + foot("implementer", "0.12") + "\n<!-- ai-harness:usage {not json} -->"},
	}
	got := Collect(context.Background(), "homelab/cqrs", fakeSource{comments: comments}, "ai-bot", time.Time{}, log)
	if a := got.Runs["implementer"]; a.Runs != 1 || math.Abs(a.CostUSD-0.12) > 1e-9 {
		t.Errorf("runs = %+v, want the footer's run costing 0.12", a)
	}
	out := logs.String()
	for _, want := range []string{"level=WARN", "issue=7", "comment=31"} {
		if !strings.Contains(out, want) {
			t.Errorf("log misses %q:\n%s", want, out)
		}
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
