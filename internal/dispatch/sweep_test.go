package dispatch

import (
	"context"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version"
)

func TestFooterShowsTheEngineVersion(t *testing.T) {
	got := footer(agent.Agent{Name: "assistant", Model: "m"}, agent.Result{CostUSD: 0.12}, "https://git/run/1")
	if want := "~$0.12 · " + version.Version + " · [run](https://git/run/1)</sub>"; !strings.Contains(got, want) {
		t.Errorf("footer = %q, want it to contain %q", got, want)
	}
}

// #559 AC-1: a binary stamped with its commit names the build version in the footer, where the release
// was.
func TestFooterShowsTheBuildVersion(t *testing.T) {
	old := version.Commit
	version.Commit = "abc123def456"
	t.Cleanup(func() { version.Commit = old })
	got := footer(agent.Agent{Name: "assistant", Model: "m"}, agent.Result{CostUSD: 0.12}, "https://git/run/1")
	if want := "~$0.12 · " + version.Version + "-dev.abc123def456 · [run](https://git/run/1)</sub>"; !strings.Contains(got, want) {
		t.Errorf("footer = %q, want it to contain %q", got, want)
	}
}

func TestFooterShowsTheEffort(t *testing.T) {
	tests := map[string]struct {
		effort string
		want   string
	}{
		"no effort": {"", "<sub>architect · m · 3 turns"},
		"an effort": {"xhigh", "<sub>architect · m · effort xhigh · 3 turns"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got := footer(agent.Agent{Name: "architect", Model: "m", Effort: tc.effort}, agent.Result{Turns: 3, CostUSD: 0.5}, "https://git/run/1")
			if !strings.Contains(got, tc.want) {
				t.Errorf("footer = %q, want it to contain %q", got, tc.want)
			}
			if info, ok := ParseRun(got); !ok || info.Agent != "architect" || info.CostUSD != 0.5 {
				t.Errorf("ParseRun(%q) = %+v, %t", got, info, ok)
			}
			if spent := botService().spentOn(1, []forge.Comment{{Author: "ai-bot", Body: got}}); spent != 0.5 {
				t.Errorf("spentOn = %v, want 0.5", spent)
			}
		})
	}
}

func TestPlaceholderShowsModelAndEffort(t *testing.T) {
	tests := map[string]struct {
		effort string
		want   string
		not    string
	}{
		"effort":    {"high", "<sub>implementer · m · effort high · delegation off (catalog)</sub>", ""},
		"no effort": {"", "<sub>implementer · m · delegation off (catalog)</sub>", "effort"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc := setup(t, &fakeRunner{})
			mem.AddIssue(5, true)
			a := agent.Agent{Name: "implementer", Model: "m", Effort: tc.effort}
			if _, won, err := svc.claimRun(ctx, 5, a, 1, 1); err != nil || !won {
				t.Fatalf("claimRun = %t, %v", won, err)
			}
			c := lastComment(mem, 5)
			for _, want := range []string{tc.want, "⏳", "[Run log](", runTag("implementer", 1, 1)} {
				if !strings.Contains(c, want) {
					t.Errorf("placeholder misses %q:\n%s", want, c)
				}
			}
			if tc.not != "" && strings.Contains(c, tc.not) {
				t.Errorf("placeholder holds %q:\n%s", tc.not, c)
			}
			if _, ok := ParseRun(c); ok {
				t.Errorf("ParseRun reads the placeholder as a report:\n%s", c)
			}
			if spent := botService().spentOn(5, []forge.Comment{{Author: "ai-bot", Body: c}}); spent != 0 {
				t.Errorf("spentOn = %v, want 0", spent)
			}
			if !strings.Contains(footer(a, agent.Result{}, "u"), modelEffort(a)) {
				t.Error("footer and placeholder word the model differently")
			}
		})
	}
}

// sweepStale runs the sweep with no catalog and returns how many runs its age rule failed.
func sweepStale(ctx context.Context, mem *forge.Memory, bot string, now time.Time, maxAge time.Duration, next *NextActions) (int, error) {
	w := Sweep{T: mem, Bot: bot, Next: next}
	if next != nil {
		w.Catalog = next.Catalog
	}
	res, err := w.Run(ctx, now, maxAge)
	return res.Stale, err
}

func TestSweepFailsRunsThatNeverReported(t *testing.T) {
	ctx := context.Background()
	mem, _ := setup(t, &fakeRunner{})
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	mem.AddComment(7, "ai-bot", "✅ an earlier report\n\n"+runTag("implementer", 1, 1))
	mem.AddComment(7, "ai-bot", "⏳ The `implementer` agent is working on this ticket. [Run log](https://git/run/9)\n\n"+runTag("implementer", 1, 2))
	addLabel(t, mem, 7, "ai/working")

	if n, err := sweepStale(ctx, mem, "ai-bot", start.Add(30*time.Minute), time.Hour, nil); err != nil || n != 0 {
		t.Fatalf("a run within its time is left alone: %d, %v", n, err)
	}
	if n, err := sweepStale(ctx, mem, "ai-bot", start.Add(2*time.Hour), time.Hour, nil); err != nil || n != 1 {
		t.Fatalf("SweepStale = %d, %v", n, err)
	}
	is, _ := mem.GetIssue(ctx, 7)
	if !is.HasLabel("ai/failed") || is.HasLabel("ai/working") {
		t.Fatalf("labels %v", is.Labels)
	}
	c := lastComment(mem, 7)
	for _, want := range []string{"This run never reported", "[Run log](https://git/run/9)", "/ai retry", runTag("implementer", 1, 2)} {
		if !strings.Contains(c, want) {
			t.Errorf("comment misses %q:\n%s", want, c)
		}
	}
	if !strings.HasPrefix(mem.Comments[7][0], "✅") {
		t.Error("only the placeholder is rewritten")
	}
}

func TestSweepFailsRunsOnPullRequests(t *testing.T) {
	ctx := context.Background()
	mem, _ := setup(t, &fakeRunner{})
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "feat", Head: "ai/1-x", Base: "main"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	mem.AddComment(pr.Number, "ai-bot", "⏳ The `assistant` agent is working on this ticket. [Run log](https://git/run/9)\n\n"+runTag("assistant", 1, 1))
	addLabel(t, mem, pr.Number, "ai/working")

	if n, err := sweepStale(ctx, mem, "ai-bot", start.Add(2*time.Hour), time.Hour, nil); err != nil || n != 1 {
		t.Fatalf("SweepStale = %d, %v", n, err)
	}
	is, _ := mem.GetIssue(ctx, pr.Number)
	if !is.HasLabel("ai/failed") || is.HasLabel("ai/working") {
		t.Fatalf("labels %v", is.Labels)
	}
	if c := lastComment(mem, pr.Number); !strings.Contains(c, "This run never reported") || !strings.Contains(c, runTag("assistant", 1, 1)) {
		t.Errorf("placeholder not rewritten:\n%s", c)
	}
}

func TestParseRun(t *testing.T) {
	f := func(name string, cost float64) string {
		return footer(agent.Agent{Name: name, Model: "m"}, agent.Result{CostUSD: cost}, "https://git/run/1")
	}
	cases := map[string]struct {
		body string
		ok   bool
		want RunInfo
	}{
		"a report":             {"✅ done\n\n" + f("implementer", 0.12), true, RunInfo{Agent: "implementer", CostUSD: 0.12}},
		"an old footer":        {"✅ done\n\n<sub>implementer · m · 9 turns · 3s · 1 in / 2 out tokens · ~$0.12 · [run](https://git/run/1)</sub>", true, RunInfo{Agent: "implementer", CostUSD: 0.12}},
		"a failure":            {"**ai-harness**: the `reviewer` agent stopped: boom\n\n" + f("reviewer", 0.3), true, RunInfo{Agent: "reviewer", CostUSD: 0.3, Failed: true}},
		"a budget stop":        {"💸 **Ticket budget reached**: …\n\n" + runTag("implementer", 3, 1), true, RunInfo{Agent: "implementer", Refused: true}},
		"a placeholder":        {"⏳ The `implementer` agent is working\n\n" + runTag("implementer", 3, 1), false, RunInfo{}},
		"a board sync comment": {"**ai-harness**\n\n- moved back", false, RunInfo{}},
	}
	for name, tc := range cases {
		got, ok := ParseRun(tc.body)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("%s: ParseRun = %+v, %t", name, got, ok)
		}
	}
}
