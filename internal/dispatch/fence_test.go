package dispatch

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

func TestUnwrapFence(t *testing.T) {
	for name, c := range map[string]struct{ in, want string }{
		"plain":         {"just text", "just text"},
		"wrapped":       {"```\nCOMMIT: x\n\nbody\n```", "COMMIT: x\n\nbody"},
		"with language": {"```markdown\nbody\n```\n", "body"},
		"inner fences":  {"```\na\n```\nb\n```\nc\n```", "```\na\n```\nb\n```\nc\n```"},
		"code at start": {"```go\nx\n```\nthen text", "```go\nx\n```\nthen text"},
	} {
		if got := unwrapFence(c.in); got != c.want {
			t.Errorf("%s: unwrapFence(%q) = %q, want %q", name, c.in, got, c.want)
		}
	}
}

func TestReportPartsStripsFences(t *testing.T) {
	for name, report := range map[string]string{
		"whole report":   "```\nCOMMIT: feat: x (#4)\n\nDid it.\n```",
		"summary only":   "COMMIT: feat: x (#4)\n\n```\nDid it.\n```",
		"no fence":       "COMMIT: feat: x (#4)\n\nDid it.",
		"whole, trailer": "```\nCOMMIT: feat: x (#4)\n\nDid it.\n```\n",
	} {
		subject, summary, ok := reportParts(report)
		if !ok || subject != "feat: x (#4)" || summary != "Did it." {
			t.Errorf("%s: got %q, %q, %t", name, subject, summary, ok)
		}
	}
}

func TestFencedReportReachesCommitWithoutFence(t *testing.T) {
	ctx := context.Background()
	checks := func(context.Context, string, string) (string, error) { return "ok", nil }
	runner := &scriptRunner{replies: []agent.Result{{Text: "```\nCOMMIT: feat: add the hint (#4)\n\nAdds the hint.\n```"}}}
	work := &fakeWork{changed: [][]string{{"x.go"}}}
	mem, svc := workSetup(t, runner, work, checks)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if len(work.commits) != 1 || strings.Contains(work.commits[0], "```") || !strings.HasPrefix(work.commits[0], "feat: add the hint (#4)\n\nAdds the hint.") {
		t.Fatalf("commit = %q", work.commits)
	}
	if len(mem.Pulls) != 1 || strings.Contains(mem.Pulls[0].Body, "```") {
		t.Fatalf("pull request = %+v", mem.Pulls)
	}
}

func TestFailedCheckKeepsFirstReportAndAddsWhatTheCheckRequired(t *testing.T) {
	ctx := context.Background()
	calls := 0
	checks := func(context.Context, string, string) (string, error) {
		calls++
		if calls == 1 {
			return "QF1001", errors.New("exit status 1")
		}
		return "ok", nil
	}
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "COMMIT: feat: add the hint (#4)\n\nAdds the hint to the error."},
		{Text: "COMMIT: fix: satisfy the linter (#4)\n\nApplies De Morgan's law."},
	}}
	work := &fakeWork{changed: [][]string{{"x.go"}}}
	mem, svc := workSetup(t, runner, work, checks)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	c := work.commits[0]
	if !strings.HasPrefix(c, "feat: add the hint (#4)\n\nAdds the hint to the error.") || !strings.Contains(c, "The check `go test ./...` failed") || !strings.Contains(c, "Applies De Morgan's law.") {
		t.Fatalf("commit = %q", c)
	}
	if mem.Pulls[0].Title != "feat: add the hint (#4)" {
		t.Fatalf("title = %q", mem.Pulls[0].Title)
	}
}

const mermaidBlock = "```mermaid\nflowchart LR\n  A --> B\n```"

func TestReportsKeepMermaidBlocks(t *testing.T) {
	t.Run("refiner", func(t *testing.T) {
		ticketText := strings.Replace(ticket("m"), "Boards are read in internal/boardsync.", "Flow:\n\n"+mermaidBlock, 1)
		got, ok := parseRefinement("SUMMARY: s\n\nTICKET:\n" + ticketText)
		if !ok || got.Ticket != ticketText || !strings.Contains(got.Ticket, mermaidBlock) {
			t.Fatalf("ticket = %q, %t", got.Ticket, ok)
		}
	})
	t.Run("architect", func(t *testing.T) {
		design := "## Technical design\n\n### Architecture\n\n" + mermaidBlock + "\n\n### Risks and open questions\n- none"
		got, ok := parseDesign("SUMMARY: s\n\nDESIGN:\n" + design)
		if !ok || got.Design != design {
			t.Fatalf("design = %q, %t", got.Design, ok)
		}
	})
	t.Run("implementer, fenced report", func(t *testing.T) {
		report := "COMMIT: docs: x (#4)\n\nFlow:\n\n" + mermaidBlock + "\n\nTested."
		for _, in := range []string{report, "```\n" + report + "\n```"} {
			subject, summary, ok := reportParts(in)
			if !ok || subject != "docs: x (#4)" || !strings.Contains(summary, mermaidBlock) {
				t.Errorf("reportParts(%q) = %q, %q, %t", in, subject, summary, ok)
			}
		}
	})
}

func TestPromptsStateTheDiagramRules(t *testing.T) {
	common := []string{
		"```` ```mermaid ````",
		"architecture, components and their interactions, a flow or state machine, or a complex function",
		"only where it eases understanding beyond the text",
		"5,000 characters",
		"prefer several small diagrams to one large one",
		"says what you left out",
	}
	tests := map[string][]string{
		"refiner":   {"in the Context section"},
		"architect": {"in the Architecture section", "in an option (O-n)"},
		"implementer": {
			"to the repository docs your change touches", "that your change makes wrong",
			"do not convert it to Mermaid", "in your report", "do not create a docs file",
		},
		"reviewer": {
			"makes wrong is an `issue (blocking)`", "Mermaid syntax error", "tagged `[affected]`",
			"missing diagram", "`suggestion (non-blocking)`", "over 5,000 characters", "cut the pull request description",
		},
	}
	for name, extra := range tests {
		b, err := os.ReadFile("../../harness/prompts/" + name + ".md")
		if err != nil {
			t.Fatal(err)
		}
		want := extra
		if name != "reviewer" {
			want = append(append([]string{}, common...), extra...)
		}
		for _, w := range want {
			if !strings.Contains(string(b), w) {
				t.Errorf("%s.md lacks %q", name, w)
			}
		}
	}
}

func TestPromptsTellNotToFenceTheReport(t *testing.T) {
	for _, f := range []string{"implementer", "reproducer"} {
		b, err := os.ReadFile("../../harness/prompts/" + f + ".md")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "do not wrap your report in a code block") {
			t.Errorf("%s.md does not tell the agent not to wrap the report in a code block", f)
		}
	}
}
