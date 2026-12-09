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

func TestPromptsTellNotToFenceTheReport(t *testing.T) {
	for _, f := range []string{"implementer", "implementer-ask-first", "fix", "reproducer"} {
		b, err := os.ReadFile("../../harness/prompts/" + f + ".md")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "do not wrap your report in a code block") {
			t.Errorf("%s.md does not tell the agent not to wrap the report in a code block", f)
		}
	}
}
