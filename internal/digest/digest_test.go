package digest

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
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
	cqrs := Collect(ctx, "homelab/cqrs", src, "ai-bot", time.Time{})
	broken := Collect(ctx, "homelab/gone", fakeSource{err: errors.New("404 not found")}, "ai-bot", time.Time{})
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

// question is a question round as the engine posts it (dispatch.ask).
func question(agent, text, found string) string {
	if found != "" {
		text += "\n\n**What the agent found:**\n\n" + found
	}
	return "❓ **The `" + agent + "` agent needs an answer before it can continue.**\n\n" + text +
		"\n\nReply in a comment; the agent resumes with your answer.\n\n" + foot(agent, "0.05") +
		"\n\n<!-- ai-harness:run agent=" + agent + " entry=1 round=1 -->\n<!-- ai-harness:question -->"
}

// refineAgain is the engine's answer to `/ai fix` in Refinement (dispatch.planAgain).
func refineAgain(agent, what string) string {
	return "> @dev: /ai fix closed cards too\n\n🔁 The " + agent + " " + what + " this ticket again with your instructions.\n\n<!-- ai-harness:retry -->"
}

const (
	fourQuestions  = "1. **Export closed cards?**\n\n   - (a) Yes\n   - (b) No\n\n   Suggestion: (b).\n\n2. **Size?**\n\n   Suggestion: 10.\n\n3. **Format?**\n\n4. **Where?**"
	threeQuestions = "1. **A?**\n\n2. **B?**\n\n3. **C?**\n\n```\n4. not a question\n```"
)

func TestCountRefinement(t *testing.T) {
	bot := func(body string) forge.Comment { return forge.Comment{Author: "ai-bot", Body: body} }
	tests := []struct {
		name     string
		comments []forge.Comment
		want     Refinement
	}{
		{"no activity", nil, Refinement{}},
		{"three runs", []forge.Comment{
			bot("✅ refined\n\n" + foot("refiner", "0.10")),
			bot("**ai-harness**: the `refiner` agent stopped: 422\n\n" + foot("refiner", "0.10")),
			bot("✅ refined again\n\n" + foot("refiner", "0.10")),
			bot("✅ opened #8\n\n" + foot("implementer", "0.12")),
		}, Refinement{Runs: 3}},
		{"two rounds of 4 and 3 questions", []forge.Comment{
			bot(question("refiner", fourQuestions, "")),
			bot(question("refiner", threeQuestions, "1. the code\n2. the docs")),
		}, Refinement{Runs: 2, Rounds: 2, Questions: 7}},
		{"a question without a numbered item counts one", []forge.Comment{
			bot(question("refiner", "**Should closed cards be exported?**", "")),
		}, Refinement{Runs: 1, Rounds: 1, Questions: 1}},
		{"other agents' questions are left out", []forge.Comment{
			bot(question("implementer", fourQuestions, "")),
		}, Refinement{}},
		{"two refinement fixes", []forge.Comment{
			bot(refineAgain("refiner", "refines")),
			bot(refineAgain("refiner", "refines")),
			bot(refineAgain("architect", "designs")),
			bot("> @dev: /ai retry\n\n🔁 Running the `refiner` agent again in **Refinement**.\n\n<!-- ai-harness:retry -->"),
		}, Refinement{Fixes: 2}},
		{"other authors are left out", []forge.Comment{
			{Author: "dev", Body: question("refiner", fourQuestions, "")},
			{Author: "dev", Body: refineAgain("refiner", "refines")},
		}, Refinement{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CountRefinement(tt.comments, "ai-bot"); got != tt.want {
				t.Errorf("CountRefinement = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// countingSource counts the requests Collect makes.
type countingSource struct {
	fakeSource
	calls int
}

func (c *countingSource) ListIssues(ctx context.Context, f forge.ListFilter) ([]forge.Issue, error) {
	c.calls++
	return c.fakeSource.ListIssues(ctx, f)
}
func (c *countingSource) CommentsSince(ctx context.Context, since time.Time) ([]forge.Comment, error) {
	c.calls++
	return c.fakeSource.CommentsSince(ctx, since)
}

func TestRenderRefinement(t *testing.T) {
	ctx := context.Background()
	bot := func(body string) forge.Comment { return forge.Comment{Author: "ai-bot", Body: body} }
	cqrs := &countingSource{fakeSource: fakeSource{comments: []forge.Comment{
		bot("✅ refined\n\n" + foot("refiner", "0.10")),
		bot(question("refiner", fourQuestions, "")),
		bot(question("refiner", threeQuestions, "")),
		bot(refineAgain("refiner", "refines")),
		bot(refineAgain("refiner", "refines")),
	}}}
	board := fakeSource{comments: []forge.Comment{bot(question("refiner", "**Why?**", ""))}}
	from, to := time.Date(2026, 12, 2, 7, 0, 0, 0, time.UTC), time.Date(2026, 12, 9, 7, 0, 0, 0, time.UTC)

	repos := []Repo{
		Collect(ctx, "homelab/cqrs", cqrs, "ai-bot", time.Time{}),
		Collect(ctx, "homelab/board", board, "ai-bot", time.Time{}),
		Collect(ctx, "homelab/quiet", fakeSource{}, "ai-bot", time.Time{}),
		Collect(ctx, "homelab/gone", fakeSource{err: errors.New("404 not found")}, "ai-bot", time.Time{}),
	}
	if cqrs.calls != 2 {
		t.Errorf("Collect made %d requests, want 2: the counts read the comments already read", cqrs.calls)
	}
	out := Render(repos, from, to, "https://git/")
	for _, want := range []string{
		"## Refinement\n\n| Repository | Refiner runs | Question rounds | Questions | Refinement fixes |",
		"| homelab/cqrs | 3 | 2 | 7 | 2 |",
		"| homelab/board | 1 | 1 | 1 | 0 |",
		"| homelab/quiet | 0 | 0 | 0 | 0 |",
		"| **All** | **4** | **3** | **8** | **2** |",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("digest misses %q:\n%s", want, out)
		}
	}
	if got := strings.Count(out, "| homelab/gone | could not be read: 404 not found |"); got != 2 {
		t.Errorf("the unreadable repository shows its error in %d tables, want 2:\n%s", got, out)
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
