package dispatch

import (
	"context"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/tracker"
)

// hookRunner runs a function before each scripted reply, to change the world while an agent works.
type hookRunner struct {
	scriptRunner
	before func()
}

func (h *hookRunner) Run(ctx context.Context, req agent.Request) (agent.Result, error) {
	if h.before != nil {
		h.before()
	}
	return h.scriptRunner.Run(ctx, req)
}

func addLabel(t *testing.T, mem *tracker.Memory, n int64, name string) {
	t.Helper()
	labels, _ := mem.ListLabels(context.Background())
	for _, l := range labels {
		if l.Name == name {
			if err := mem.AddIssueLabels(context.Background(), n, []int64{l.ID}); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("no label %s", name)
}

func TestStopPausesAndAnAskKeepsItPaused(t *testing.T) {
	ctx := context.Background()
	mem, svc := setup(t, &fakeRunner{res: agent.Result{Text: "Here."}})
	mem.AddComment(7, "dev", "/ai stop")
	if _, err := svc.HandleIssue(ctx, 7); err != nil {
		t.Fatal(err)
	}
	is, _ := mem.GetIssue(ctx, 7)
	if !is.HasLabel("ai/paused") || !strings.Contains(lastComment(mem, 7), "⏸️ Paused this ticket") {
		t.Fatalf("labels %v, reply %q", is.Labels, lastComment(mem, 7))
	}
	// ai/* is one exclusive scope: the assistant's ai/working must not replace ai/paused.
	mem.AddComment(7, "dev", "/ai ask what is left?")
	if _, err := svc.HandleIssue(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if is, _ = mem.GetIssue(ctx, 7); !is.HasLabel("ai/paused") || !strings.Contains(lastComment(mem, 7), "Here.") {
		t.Fatalf("labels %v, reply %q", is.Labels, lastComment(mem, 7))
	}
}

func TestARunPausedWhileWorkingPushesNothing(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{changed: [][]string{{"Makefile"}}}
	runner := &hookRunner{scriptRunner: scriptRunner{replies: []agent.Result{{Text: "COMMIT: x (#4)\n\nx", CostUSD: 0.5}}}}
	mem, svc := workSetup(t, runner, work, nil)
	runner.before = func() { addLabel(t, mem, 4, "ai/paused") }
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	is, _ := mem.GetIssue(ctx, 4)
	if len(work.pushed) != 0 || len(mem.Pulls) != 0 || !is.HasLabel("ai/paused") || is.HasLabel("ai/failed") {
		t.Fatalf("pushed %v, pulls %d, labels %v", work.pushed, len(mem.Pulls), is.Labels)
	}
	if c := lastComment(mem, 4); !strings.Contains(c, "⏹️ The `implementer` agent was stopped") || !strings.Contains(c, "~$0.50") {
		t.Fatalf("comment = %q", c)
	}
}
