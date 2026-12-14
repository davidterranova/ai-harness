package dispatch

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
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

func addLabel(t *testing.T, mem *forge.Memory, n int64, name string) {
	t.Helper()
	labels, _ := mem.ListLabels(context.Background())
	for _, l := range labels {
		if l.Name == name {
			if err := mem.AddIssueLabels(context.Background(), n, []string{l.Name}); err != nil {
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

func TestARunPausedByHandSaysToRetry(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{changed: [][]string{{"Makefile"}}}
	runner := &hookRunner{scriptRunner: scriptRunner{replies: []agent.Result{{Text: "COMMIT: x (#4)\n\nx"}}}}
	mem, svc := workSetup(t, runner, work, nil)
	runner.before = func() {
		mem.Actor = "dev" // a person adds the label; board sync reverts it
		addLabel(t, mem, 4, "ai/paused")
		mem.Actor = ""
	}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	report, _, _ := strings.Cut(lastComment(mem, 4), "<!-- ai-harness:next -->") // the block below it is generic
	if c := report; !strings.Contains(c, "was stopped") || !strings.Contains(c, "`/ai retry`") || strings.Contains(c, "`/ai resume`") {
		t.Fatalf("comment = %q", c)
	}
}

func TestRetryRunsTheAgentAgainAndClearsTheFailure(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{changed: [][]string{{}, {"Makefile"}}} // the first run changes nothing: a failure
	runner := &scriptRunner{replies: []agent.Result{{Text: "Done."}, {Text: "COMMIT: x (#4)\n\nx"}}}
	mem, svc := workSetup(t, runner, work, nil)
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("first run: %t %v", ran, err)
	}
	is, _ := mem.GetIssue(ctx, 4)
	if !is.HasLabel("ai/failed") || !strings.Contains(lastComment(mem, 4), "Comment `/ai retry`") {
		t.Fatalf("labels %v, comment %q", is.Labels, lastComment(mem, 4))
	}
	if ran, _ := svc.RunState(ctx, 4); ran {
		t.Fatal("a failed run must not repeat by itself")
	}

	mem.AddComment(4, "dev", "/ai retry")
	if _, err := svc.HandleIssue(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lastComment(mem, 4), "🔁 Running the `implementer` agent again in **In Progress**") {
		t.Fatalf("ack = %q", lastComment(mem, 4))
	}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("retry: %t %v", ran, err)
	}
	is, _ = mem.GetIssue(ctx, 4)
	if len(mem.Pulls) != 1 || is.HasLabel("ai/failed") || !is.HasLabel("status/in-review") {
		t.Fatalf("pulls %d, labels %v", len(mem.Pulls), is.Labels)
	}
	if ran, _ := svc.RunState(ctx, 4); ran {
		t.Fatal("one retry runs the agent once")
	}
}

func TestRetryNeedsAStateWithAnAgent(t *testing.T) {
	ctx := context.Background()
	mem, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
	mem.AddIssue(5, true, "workflow/feature@2", "status/todo")
	mem.AddComment(5, "dev", "/ai retry")
	if _, err := svc.HandleIssue(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if c := lastComment(mem, 5); !strings.Contains(c, "No agent runs in **Todo**") {
		t.Fatalf("reply = %q", c)
	}
}

func TestTheGlobalKillSwitchStartsNoAgent(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: x (#4)\n\nx"}}}
	mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"Makefile"}}}, nil)
	svc.Paused = true
	mem.AddComment(4, "dev", "/ai retry")
	mem.AddComment(4, "dev", "/ai stop")
	if _, err := svc.HandleIssue(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if ran, err := svc.RunState(ctx, 4); err != nil || ran || len(runner.tasks) != 0 {
		t.Fatalf("RunState = %t, %v; agent runs %d", ran, err, len(runner.tasks))
	}
	c := mem.Comments[4]
	if !strings.Contains(c[len(c)-2], "The harness is paused") || !strings.Contains(c[len(c)-1], "⏸️ Paused this ticket") {
		t.Fatalf("replies = %q", c[len(c)-2:])
	}
}

func TestTheTicketBudgetStopsTheAgent(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: x (#4)\n\nx"}}}
	mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"Makefile"}}}, nil)
	budget := 1.0
	svc.States.Project.TicketBudgetUSD = &budget
	// Earlier runs on the ticket, as their footers report them; others' comments do not count.
	mem.AddComment(4, "ai-bot", "answer\n\n<sub>assistant · m · 2 turns · 3s · 1 in / 2 out tokens · ~$0.70 · v0.7.0 · [run](https://git/run/1)</sub>")
	mem.AddComment(4, "ai-bot", "stopped\n\n<sub>implementer · m · 9 turns · 3s · 1 in / 2 out tokens · ~$0.40 · [run](https://git/run/2)</sub>")
	mem.AddComment(4, "dev", "<sub>x · ~$9.00 · [run](https://x)</sub>")
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran || len(runner.tasks) != 0 {
		t.Fatalf("RunState = %t, %v; agent runs %d", ran, err, len(runner.tasks))
	}
	is, _ := mem.GetIssue(ctx, 4)
	c := lastComment(mem, 4)
	if !is.HasLabel("ai/failed") || !strings.Contains(c, "Ticket budget reached") || !strings.Contains(c, "about $1.10") || !strings.Contains(c, "budget is $1.00") {
		t.Fatalf("labels %v, comment %q", is.Labels, c)
	}

	// The maintainer raises the budget and retries: the agent runs.
	budget = 5
	mem.AddComment(4, "dev", "/ai retry")
	if _, err := svc.HandleIssue(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran || len(runner.tasks) != 1 {
		t.Fatalf("after raising the budget: %t, %v; agent runs %d", ran, err, len(runner.tasks))
	}
}

// TestRetryWithABudgetRaisesTheTicketBudget: `--budget` gives the ticket a new cap that stays, and
// a budget record counts only when a person who may command agents asked for that amount.
func TestRetryWithABudgetRaisesTheTicketBudget(t *testing.T) {
	ctx := context.Background()
	spentFooter := "stopped\n\n<sub>implementer · m · 9 turns · 3s · 1 in / 2 out tokens · ~$1.10 · [run](https://git/run/2)</sub>"
	record := func(usd string, cmd, on int64) string {
		return fmt.Sprintf("report\n\n<!-- ai-harness:budget usd=%s cmd=%d on=%d -->", usd, cmd, on)
	}
	tests := []struct {
		name string
		// prepare adds comments to ticket #4, which has spent $1.10 of a $1.00 budget.
		prepare func(t *testing.T, mem *forge.Memory, svc *Service)
		wantRun bool
	}{
		{"no raise", func(*testing.T, *forge.Memory, *Service) {}, false},
		{"retry with a budget", func(t *testing.T, mem *forge.Memory, svc *Service) {
			postCommand(t, mem, svc, 4, "dev", "/ai retry --budget 3")
		}, true},
		{"a budget below what was spent", func(t *testing.T, mem *forge.Memory, svc *Service) {
			postCommand(t, mem, svc, 4, "dev", "/ai retry --budget 1.05")
		}, false},
		{"retry with a budget on the pull request", func(t *testing.T, mem *forge.Memory, svc *Service) {
			pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "x", Head: "ai/4-x", Base: "main", Body: "Closes #4"})
			if err != nil {
				t.Fatal(err)
			}
			postCommand(t, mem, svc, pr.Number, "dev", "/ai retry --budget 3")
		}, true},
		{"a record in an agent's report", func(t *testing.T, mem *forge.Memory, _ *Service) {
			mem.AddComment(4, "ai-bot", record("99.00", 4999, 4))
		}, false},
		{"a record of another amount than the command's", func(t *testing.T, mem *forge.Memory, _ *Service) {
			mem.AddComment(4, "dev", "/ai retry --budget 2") // the 3rd comment of #4: id 4003
			mem.AddComment(4, "ai-bot", record("99.00", 4003, 4))
		}, false},
		{"a record of a command by someone who may not command agents", func(t *testing.T, mem *forge.Memory, _ *Service) {
			mem.AddComment(4, "visitor", "/ai retry --budget 99")
			mem.AddComment(4, "ai-bot", record("99.00", 4003, 4))
		}, false},
		{"a record written by a person", func(t *testing.T, mem *forge.Memory, _ *Service) {
			mem.AddComment(4, "dev", "/ai retry --budget 99")
			mem.AddComment(4, "dev", record("99.00", 4003, 4))
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: x (#4)\n\nx"}}}
			mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"Makefile"}}}, nil)
			budget := 1.0
			svc.States.Project.TicketBudgetUSD = &budget
			mem.AddComment(4, "ai-bot", spentFooter)
			mem.AddComment(4, "ai-bot", "🔁 Running the `implementer` agent again.\n\n"+retryMarker) // the agent is due
			tt.prepare(t, mem, svc)

			ran, err := svc.RunState(ctx, 4)
			if err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if got := len(runner.tasks) == 1; got != tt.wantRun {
				c := lastComment(mem, 4)
				t.Fatalf("agent ran %t, want %t; last comment:\n%s", got, tt.wantRun, c)
			}
			if !tt.wantRun && !strings.Contains(lastComment(mem, 4), "/ai retry --budget") {
				t.Errorf("the budget-reached comment says how to raise it:\n%s", lastComment(mem, 4))
			}
		})
	}
}

func TestTheRaisedBudgetIsAnnouncedOnTheTicket(t *testing.T) {
	ctx := context.Background()
	mem, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
	mem.AddComment(4, "ai-bot", "failed\n\n<sub>implementer · m · 9 turns · 3s · 1 in / 2 out tokens · ~$1.10 · [run](https://git/run/2)</sub>")
	postCommand(t, mem, svc, 4, "dev", "/ai retry --budget $12")
	c := lastComment(mem, 4)
	for _, want := range []string{"The budget of this ticket is now $12.00, as @dev asked", "<!-- ai-harness:budget usd=12.00 cmd=4002 on=4 -->", retryMarker} {
		if !strings.Contains(c, want) {
			t.Errorf("reply misses %q:\n%s", want, c)
		}
	}
	if strings.Contains(c, "ai-harness:override") {
		t.Errorf("a budget alone changes neither the model nor the effort:\n%s", c)
	}
	if got, err := svc.ticketBudget(ctx, 4, mustComments(t, mem, 4)); err != nil || got != 12 {
		t.Errorf("ticketBudget = %v, %v; want 12", got, err)
	}
}

// postCommand posts a command on an issue or pull request and handles it.
func postCommand(t *testing.T, mem *forge.Memory, svc *Service, number int64, author, text string) {
	t.Helper()
	mem.AddComment(number, author, text)
	if _, err := svc.HandleIssue(context.Background(), number); err != nil {
		t.Fatal(err)
	}
}

func mustComments(t *testing.T, mem *forge.Memory, number int64) []forge.Comment {
	t.Helper()
	c, err := mem.ListComments(context.Background(), number)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestMigrateKeepsTheStatusOrRefuses(t *testing.T) {
	ctx := context.Background()
	mem, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
	cat, err := workflow.NewCatalog(append(featureV2(t).All(), bugV1(t).All()...)...)
	if err != nil {
		t.Fatal(err)
	}
	svc.States.Catalog = cat
	svc.States.Project.Enabled = map[string]int{"feature": 2, "bug": 1}
	for _, name := range []string{"workflow/bug@1", "status/triage"} {
		if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	// #4 is In Progress on feature@2: bug@1 has an in-progress state (Fix), so it moves.
	mem.AddComment(4, "dev", "/ai migrate bug@1")
	// #5 is in Todo: bug@1 has no status/todo, so it stays.
	mem.AddIssue(5, true, "workflow/feature@2", "status/todo")
	mem.AddComment(5, "dev", "/ai migrate bug@1")
	mem.AddComment(5, "dev", "/ai migrate research@1")
	for _, n := range []int64{4, 5} {
		if _, err := svc.HandleIssue(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	is, _ := mem.GetIssue(ctx, 4)
	if !is.HasLabel("workflow/bug@1") || is.HasLabel("workflow/feature@2") || !is.HasLabel("status/in-progress") {
		t.Fatalf("#4 labels %v", is.Labels)
	}
	if c := lastComment(mem, 4); !strings.Contains(c, "moved from `feature@2` to `bug@1`. It stays in **Fix**") {
		t.Fatalf("#4 reply %q", c)
	}
	is, _ = mem.GetIssue(ctx, 5)
	c := mem.Comments[5]
	if !is.HasLabel("workflow/feature@2") || !strings.Contains(c[len(c)-2], "its status `status/todo` (**Todo**) is not a state there") || !strings.Contains(c[len(c)-1], "`research@1` is not a workflow version") {
		t.Fatalf("#5 labels %v, replies %q", is.Labels, c[len(c)-2:])
	}
}
