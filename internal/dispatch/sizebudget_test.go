package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// getIssueFails fails the read of one issue, as a platform error that is not "not found".
type getIssueFails struct {
	*forge.Memory
	number int64
}

var errGetIssue = errors.New("platform down")

func (f *getIssueFails) GetIssue(ctx context.Context, number int64) (forge.Issue, error) {
	if number == f.number {
		return forge.Issue{}, errGetIssue
	}
	return f.Memory.GetIssue(ctx, number)
}

// footerOf is a bot comment whose footer reports a run of usd.
func footerOf(usd float64) string {
	return fmt.Sprintf("stopped\n\n<sub>implementer · m · 9 turns · 3s · 1 in / 2 out tokens · ~$%.2f · [run](https://git/run/2)</sub>", usd)
}

// sizeBudgetSetup is workSetup with the harness's $5 budget and $50 ceiling, the repository's $20 budget
// and the map small 10, medium 20, large 40; logs, when given, receives the log.
func sizeBudgetSetup(t *testing.T, runner agent.Runner, logs *bytes.Buffer) (*forge.Memory, *Service) {
	t.Helper()
	mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"Makefile"}}}, nil)
	svc.Agents.Claude.TicketBudgetUSD, svc.Agents.Claude.MaxTicketBudgetUSD = 5, 50
	repo := 20.0
	svc.States.Project.TicketBudgetUSD = &repo
	svc.States.Project.TicketBudgetBySize = map[string]float64{"small": 10, "medium": 20, "large": 40}
	if logs != nil {
		svc.Log = slog.New(slog.NewTextHandler(logs, nil))
	}
	return mem, svc
}

func setBody(t *testing.T, mem *forge.Memory, n int64, body string) {
	t.Helper()
	if err := mem.EditIssueBody(context.Background(), n, body); err != nil {
		t.Fatal(err)
	}
}

// TestTheBudgetOfATicketBySize: the resolver gives the amount, the size, the source and the capping
// (#484 FR-2, FR-3, FR-4, FR-9, NFR-4, NFR-5; AC-1, AC-3, AC-4, AC-6, AC-7, AC-10, AC-16, AC-17).
func TestTheBudgetOfATicketBySize(t *testing.T) {
	ctx := context.Background()
	f := func(v float64) *float64 { return &v }
	tests := []struct {
		name    string
		body    string
		prepare func(t *testing.T, mem *forge.Memory, svc *Service)
		want    resolvedBudget
		warn    []string // what the warning names, nil for no warning
		wantErr error
	}{
		{name: "AC-1: large", body: sizedBody("**Size:** large. x", false),
			want: resolvedBudget{USD: 40, Size: "large", Source: budgetFromSize}},
		{name: "small", body: sizedBody("**Size:** small. x", true),
			want: resolvedBudget{USD: 10, Size: "small", Source: budgetFromSize}},
		{name: "AC-3, EC-1: no verdict block", body: "## Summary\nx\n",
			want: resolvedBudget{USD: 20, Source: budgetFromRepo}},
		{name: "EC-1: a value that is not a size", body: sizedBody("**Size:** huge. x", false),
			want: resolvedBudget{USD: 20, Source: budgetFromRepo}},
		{name: "AC-3, EC-2: the map lacks the size", body: sizedBody("**Size:** medium. x", false),
			prepare: func(_ *testing.T, _ *forge.Memory, svc *Service) {
				delete(svc.States.Project.TicketBudgetBySize, "medium")
			},
			want: resolvedBudget{USD: 20, Size: "medium", Source: budgetFromRepo}},
		{name: "the harness default", body: sizedBody("**Size:** medium. x", false),
			prepare: func(_ *testing.T, _ *forge.Memory, svc *Service) {
				svc.States.Project.TicketBudgetUSD, svc.States.Project.TicketBudgetBySize = nil, nil
			},
			want: resolvedBudget{USD: 5, Size: "medium", Source: budgetFromHarness}},
		{name: "AC-4: a --budget replaces the size's", body: sizedBody("**Size:** small. x", false),
			prepare: func(t *testing.T, mem *forge.Memory, svc *Service) {
				postCommand(t, mem, svc, 4, "dev", "/ai retry --budget 30")
			},
			want: resolvedBudget{USD: 30, Size: "small", Source: budgetFromCommand}},
		{name: "a lower --budget replaces it too", body: sizedBody("**Size:** large. x", false),
			prepare: func(t *testing.T, mem *forge.Memory, svc *Service) {
				postCommand(t, mem, svc, 4, "dev", "/ai retry --budget 15")
			},
			want: resolvedBudget{USD: 15, Size: "large", Source: budgetFromCommand}},
		{name: "AC-10, EC-5: a value above the ceiling counts as the ceiling", body: sizedBody("**Size:** large. x", false),
			prepare: func(_ *testing.T, _ *forge.Memory, svc *Service) {
				svc.States.Project.TicketBudgetBySize["large"] = 60
			},
			want: resolvedBudget{USD: 50, Size: "large", Source: budgetFromSize, Capped: true},
			warn: []string{"level=WARN", "issue=4", "size=large", "value=60", "ceiling=50"}},
		{name: "AC-16, EC-10: no limit, a sized ticket", body: sizedBody("**Size:** small. x", false),
			prepare: func(_ *testing.T, _ *forge.Memory, svc *Service) {
				svc.States.Project.TicketBudgetUSD = f(0)
				svc.States.Project.TicketBudgetBySize = map[string]float64{"small": 10, "large": 600}
			},
			want: resolvedBudget{USD: 10, Size: "small", Source: budgetFromSize}},
		{name: "AC-16, EC-10: no limit, no ceiling", body: sizedBody("**Size:** large. x", false),
			prepare: func(_ *testing.T, _ *forge.Memory, svc *Service) {
				svc.States.Project.TicketBudgetUSD = f(0)
				svc.States.Project.TicketBudgetBySize = map[string]float64{"small": 10, "large": 600}
			},
			want: resolvedBudget{USD: 600, Size: "large", Source: budgetFromSize}},
		{name: "AC-16, EC-10: no limit, a ticket without a size", body: "## Summary\nx\n",
			prepare: func(_ *testing.T, _ *forge.Memory, svc *Service) {
				svc.States.Project.TicketBudgetUSD = f(0)
			},
			want: resolvedBudget{USD: 0, Source: budgetFromRepo}},
		{name: "AC-17, NFR-4: a size in a comment or a report sets nothing", body: "## Summary\nx\n",
			prepare: func(_ *testing.T, mem *forge.Memory, _ *Service) {
				mem.AddComment(4, "dev", verdictBegin+"\n**Size:** large. x\n"+verdictEnd)
				mem.AddComment(4, "ai-bot", "COMMIT: x\n\n"+verdictBegin+"\n**Size:** large. x\n"+verdictEnd)
			},
			want: resolvedBudget{USD: 20, Source: budgetFromRepo}},
		{name: "AC-7, EC-3: a split part without a verdict block", body: "Split from #3.\n\n## Summary\nx\n",
			want: resolvedBudget{USD: 20, Source: budgetFromRepo}},
		{name: "AC-6, FR-3: a fix part takes its parent's size", body: "<!-- ai-harness:fix-part #20 entry=3 -->\nFix it.",
			prepare: func(t *testing.T, mem *forge.Memory, _ *Service) {
				mem.AddIssue(20, true)
				setBody(t, mem, 20, sizedBody("**Size:** large. x", false))
			},
			want: resolvedBudget{USD: 40, Size: "large", Source: budgetFromSize}},
		{name: "AC-6, EC-4: a fix part whose parent is gone", body: "<!-- ai-harness:fix-part #404 entry=3 -->\nFix it.",
			want: resolvedBudget{USD: 20, Source: budgetFromRepo},
			warn: []string{"level=WARN", "issue=4", "error="}},
		{name: "AC-6, EC-4: a fix part whose parent cannot be read", body: "<!-- ai-harness:fix-part #20 entry=3 -->\nFix it.",
			prepare: func(_ *testing.T, mem *forge.Memory, svc *Service) {
				mem.AddIssue(20, true)
				svc.T = &getIssueFails{Memory: mem, number: 20}
			},
			wantErr: errGetIssue},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			mem, svc := sizeBudgetSetup(t, &scriptRunner{}, &logs)
			setBody(t, mem, 4, tt.body)
			if tt.prepare != nil {
				tt.prepare(t, mem, svc)
			}
			is, err := mem.GetIssue(ctx, 4)
			if err != nil {
				t.Fatal(err)
			}
			logs.Reset()
			got, err := svc.ticketBudget(ctx, is, mustComments(t, mem, 4))
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("ticketBudget = %+v, %v; want %+v", got, err, tt.want)
			}
			out := logs.String()
			for _, w := range tt.warn {
				if !strings.Contains(out, w) {
					t.Errorf("log misses %q:\n%s", w, out)
				}
			}
			if tt.warn == nil && strings.Contains(out, "level=WARN") {
				t.Errorf("unexpected warning:\n%s", out)
			}
			if usd, err := svc.TicketBudget(ctx, is, mustComments(t, mem, 4)); err != nil || usd != tt.want.USD {
				t.Errorf("TicketBudget = %v, %v; want %v", usd, err, tt.want.USD)
			}
		})
	}
}

// TestAStateRunAgainstTheBudgetBySize: an agent starts or is refused at the budget of the ticket's size,
// and the refusal names the size, the budget, its source and the command (#484 AC-1, AC-2, AC-3, AC-7,
// AC-10).
func TestAStateRunAgainstTheBudgetBySize(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		body    string
		spent   float64
		prepare func(svc *Service)
		runs    bool
		want    []string
	}{
		{name: "AC-1: large, $30 spent", body: sizedBody("**Size:** large. x", false), spent: 30, runs: true},
		{name: "AC-2: small, $10.50 spent", body: sizedBody("**Size:** small. x", false), spent: 10.5,
			want: []string{"💸 **Ticket budget reached**: agents have spent about $10.50 on this ticket and its pull requests, and its budget is $10.00, so the `implementer` agent did not start.",
				"The ticket's size is `small`, and its budget comes from `limits.ticket_budget_usd_by_size.small` in `.ai-harness/project.yaml`.",
				"`/ai retry --budget <usd>`", "for example `/ai retry --budget 20`", "for every ticket of this size, set `limits.ticket_budget_usd_by_size.small`"}},
		{name: "AC-3: no verdict block, $20 spent", body: "## Summary\nx\n", spent: 20,
			want: []string{"its budget is $20.00", "The ticket has no size in its description, and its budget comes from `limits.ticket_budget_usd` in `.ai-harness/project.yaml`.", "set `limits.ticket_budget_usd` in"}},
		{name: "AC-7: a split part without a verdict block, $20 spent", body: "Split from #3.\n", spent: 20,
			want: []string{"its budget is $20.00", "`limits.ticket_budget_usd`"}},
		{name: "the harness default", body: "## Summary\nx\n", spent: 6,
			prepare: func(svc *Service) { svc.States.Project.TicketBudgetUSD = nil },
			want:    []string{"its budget is $5.00", "comes from the harness default (`defaults.ticket_budget_usd` in `harness/claude.yaml`)"}},
		{name: "AC-10: large 60 under a $50 ceiling, $55 spent", body: sizedBody("**Size:** large. x", false), spent: 55,
			prepare: func(svc *Service) { svc.States.Project.TicketBudgetBySize["large"] = 60 },
			want:    []string{"its budget is $50.00", "`limits.ticket_budget_usd_by_size.large` in `.ai-harness/project.yaml`, held at the ceiling of $50.00.", "raise `limits.max_ticket_budget_usd`"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: x (#4)\n\nx"}}}
			mem, svc := sizeBudgetSetup(t, runner, nil)
			if tt.prepare != nil {
				tt.prepare(svc)
			}
			setBody(t, mem, 4, tt.body)
			mem.AddComment(4, "ai-bot", footerOf(tt.spent))
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if got := len(runner.tasks) == 1; got != tt.runs {
				t.Fatalf("agent ran %t, want %t:\n%s", got, tt.runs, lastComment(mem, 4))
			}
			c := lastComment(mem, 4)
			for _, w := range tt.want {
				if !strings.Contains(c, w) {
					t.Errorf("reply misses %q:\n%s", w, c)
				}
			}
		})
	}
}

// TestAnEditedSizeCountsFromTheNextCheck: after a refusal at the small budget, a person's edit of the
// size to large lets `/ai retry` start the agent (#484 AC-5, FR-5).
func TestAnEditedSizeCountsFromTheNextCheck(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: x (#4)\n\nx"}}}
	mem, svc := sizeBudgetSetup(t, runner, nil)
	setBody(t, mem, 4, sizedBody("**Size:** small. x", false))
	mem.AddComment(4, "ai-bot", footerOf(12))
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran || len(runner.tasks) != 0 {
		t.Fatalf("RunState = %t, %v; agent runs %d", ran, err, len(runner.tasks))
	}
	if c := lastComment(mem, 4); !strings.Contains(c, "Ticket budget reached") {
		t.Fatalf("no refusal:\n%s", c)
	}
	setBody(t, mem, 4, sizedBody("**Size:** large. x", false))
	mem.AddComment(4, "dev", "/ai retry")
	if _, err := svc.HandleIssue(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran || len(runner.tasks) != 1 {
		t.Fatalf("after the edit: %t, %v; agent runs %d:\n%s", ran, err, len(runner.tasks), lastComment(mem, 4))
	}
}

// TestAnUnreadableSizeStartsNothing: a size that cannot be read at the budget check (the parent of a fix
// part) starts no agent, leaves no claim, and returns the error for the job log (#484 AC-6, AC-13, EC-7).
func TestAnUnreadableSizeStartsNothing(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: x (#4)\n\nx"}}}
	mem, svc := sizeBudgetSetup(t, runner, nil)
	mem.AddIssue(20, true)
	setBody(t, mem, 4, "<!-- ai-harness:fix-part #20 entry=3 -->\nFix it.")
	mem.AddComment(4, "ai-bot", footerOf(1))
	before := len(mem.Comments[4])
	svc.T = &getIssueFails{Memory: mem, number: 20}
	ran, err := svc.RunState(ctx, 4)
	if ran || !errors.Is(err, errGetIssue) || len(runner.tasks) != 0 {
		t.Fatalf("RunState = %t, %v; agent runs %d", ran, err, len(runner.tasks))
	}
	if got := len(mem.Comments[4]); got != before {
		t.Errorf("%d comments, want %d: a claim was left:\n%s", got, before, lastComment(mem, 4))
	}
	if is, _ := mem.GetIssue(ctx, 4); is.HasLabel(labelWorking) || is.HasLabel(labelFailed) {
		t.Errorf("labels %v", is.Labels)
	}
}

// TestTheTurnLimitResumeReadsTheSizeAgain: a run started under small is resumed after a person edits
// the size to large while it works, and refused without the edit (#484 AC-15, EC-9).
func TestTheTurnLimitResumeReadsTheSizeAgain(t *testing.T) {
	for _, edit := range []bool{true, false} {
		t.Run(fmt.Sprintf("edited %t", edit), func(t *testing.T) {
			ctx := context.Background()
			runner := &stepRunner{}
			mem, svc := sizeBudgetSetup(t, runner, nil)
			setBody(t, mem, 4, sizedBody("**Size:** small. x", false))
			stop := atTurnLimit("implementer", sess1, 5, 15)
			if edit {
				stop.do = func() { setBody(t, mem, 4, sizedBody("**Size:** large. x", false)) }
			}
			runner.steps = []runStep{stop, finished(implementerReport, sess1, 3, 0.5)}
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if resumed := len(runner.reqs) == 2; resumed != edit {
				t.Fatalf("resumed %t, want %t:\n%s", resumed, edit, lastComment(mem, 4))
			}
			if !edit {
				want := "(not resumed: the agents have spent about $15.00 on this ticket, and its budget is $10.00)"
				if c := lastComment(mem, 4); !strings.Contains(c, want) {
					t.Errorf("report misses %q:\n%s", want, c)
				}
			}
		})
	}
}

// TestASizeAddedToAnUnlimitedRunCountsTheEarlierSpend: a run that started with no limit (no
// `limits.ticket_budget_usd` and no size) on a ticket that had spent $30 is refused at its turn-limit
// resume when a person adds `Size: small` ($10) during the run, and resumed without the edit (#484
// FR-5, EC-9, EC-10).
func TestASizeAddedToAnUnlimitedRunCountsTheEarlierSpend(t *testing.T) {
	for _, edit := range []bool{true, false} {
		t.Run(fmt.Sprintf("edited %t", edit), func(t *testing.T) {
			ctx := context.Background()
			runner := &stepRunner{}
			mem, svc := sizeBudgetSetup(t, runner, nil)
			none := 0.0
			svc.States.Project.TicketBudgetUSD = &none
			svc.States.Project.TicketBudgetBySize = map[string]float64{"small": 10}
			setBody(t, mem, 4, "## Summary\nx\n")
			mem.AddComment(4, "ai-bot", footerOf(30))
			stop := atTurnLimit("implementer", sess1, 5, 1)
			if edit {
				stop.do = func() { setBody(t, mem, 4, sizedBody("**Size:** small. x", false)) }
			}
			runner.steps = []runStep{stop, finished(implementerReport, sess1, 3, 0.5)}
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if resumed := len(runner.reqs) == 2; resumed == edit {
				t.Fatalf("resumed %t, want %t:\n%s", resumed, !edit, lastComment(mem, 4))
			}
			if edit {
				want := "(not resumed: the agents have spent about $31.00 on this ticket, and its budget is $10.00)"
				if c := lastComment(mem, 4); !strings.Contains(c, want) {
					t.Errorf("report misses %q:\n%s", want, c)
				}
			}
		})
	}
}

// TestBudgetRaisesGiveTheAcceptedBudget: a `--budget 50` on a large ticket gives the accepted $50;
// what it adds is measured by stats, against the budget in force before it (#512 TD-3).
func TestBudgetRaisesGiveTheAcceptedBudget(t *testing.T) {
	ctx := context.Background()
	mem, svc := sizeBudgetSetup(t, &scriptRunner{}, nil)
	setBody(t, mem, 4, sizedBody("**Size:** large. x", false))
	postCommand(t, mem, svc, 4, "dev", "/ai retry --budget 50")
	is, _ := mem.GetIssue(ctx, 4)
	got, err := svc.BudgetRaises(ctx, is, mustComments(t, mem, 4))
	if err != nil || len(got) != 1 || got[0].USD != 50 {
		t.Fatalf("BudgetRaises = %+v, %v; want one raise to $50", got, err)
	}
}

// TestTheCostSectionShowsTheSizesBudget: a large ticket that spent $30 shows its $40 budget, 75% used
// (#484 AC-11, FR-7).
func TestTheCostSectionShowsTheSizesBudget(t *testing.T) {
	ctx := context.Background()
	mem, svc, _, _ := costSetup(t)
	repo := 20.0
	svc.States.Project.TicketBudgetUSD = &repo
	svc.States.Project.TicketBudgetBySize = map[string]float64{"large": 40}
	setBody(t, mem, 4, sizedBody("**Size:** large. x", false))
	mem.AddComment(4, "ai-bot", agentRun("r1", "implementer", 30, false))
	svc.RefreshCost(ctx, 4)
	if sec := sectionOf(t, mem, 4); !strings.Contains(sec, "**Budget:** $40.00, 75% used.") {
		t.Errorf("the section misses the size's budget:\n%s", sec)
	}
}

// TestResolveConflictsReadsTheTicketsSize: `/ai resolve-conflicts` on a ticket's pull request reads
// the ticket's size at its budget check: a large ticket starts the agent between the repository's
// budget and its own, and is refused at its own with the size's key (#484 FR-5, FR-6, TD-4).
func TestResolveConflictsReadsTheTicketsSize(t *testing.T) {
	tests := []struct {
		name    string
		spent   float64
		agents  int
		want    []string
		notWant []string
	}{
		{name: "under the size's budget", spent: 30, agents: 1, want: []string{"✅ **Merged"}},
		{name: "at the size's budget", spent: 40,
			want: []string{"💸 **Ticket budget reached**: agents have spent about $40.00", "its budget is $40.00",
				"The ticket's size is `large`, and its budget comes from `limits.ticket_budget_usd_by_size.large` in `.ai-harness/project.yaml`.",
				"/ai resolve-conflicts --budget"},
			notWant: []string{"✅ **Merged"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newResolveEnv(t, "status/in-review", &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}}, agent.Result{Text: resolution, Turns: 3, CostUSD: 0.4})
			e.svc.Agents.Claude.TicketBudgetUSD, e.svc.Agents.Claude.MaxTicketBudgetUSD = 5, 50
			repo := 20.0
			e.svc.States.Project.TicketBudgetUSD = &repo
			e.svc.States.Project.TicketBudgetBySize = map[string]float64{"small": 10, "large": 40}
			setBody(t, e.mem, 5, sizedBody("**Size:** large. x", false))
			e.mem.AddComment(5, "ai-bot", "an earlier run\n"+usage.Format(usage.Record{Version: usage.Version, RunID: "1-c1", Agent: "implementer", Model: "m", Usage: usage.Usage{CostUSD: tt.spent}, Outcome: usage.OK, Ticket: 5}))
			report := e.report(t, e.command(t, 5, ""))
			if len(e.runner.tasks) != tt.agents {
				t.Errorf("%d agent runs, want %d:\n%s", len(e.runner.tasks), tt.agents, report)
			}
			for _, w := range tt.want {
				if !strings.Contains(report, w) {
					t.Errorf("report misses %q:\n%s", w, report)
				}
			}
			for _, w := range tt.notWant {
				if strings.Contains(report, w) {
					t.Errorf("report holds %q:\n%s", w, report)
				}
			}
		})
	}
}

// TestResolveConflictsReadsASizeAddedDuringAnUnlimitedRun: `/ai resolve-conflicts` that started with no
// limit on a ticket that had spent $30 reads the size again at its turn-limit resume: a `Size: small`
// ($10) added during the run refuses the resume, and without the edit the run is resumed (#484 FR-5,
// EC-9, EC-10).
func TestResolveConflictsReadsASizeAddedDuringAnUnlimitedRun(t *testing.T) {
	for _, edit := range []bool{true, false} {
		t.Run(fmt.Sprintf("edited %t", edit), func(t *testing.T) {
			e := newResolveEnv(t, "status/in-review", &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}})
			runner := &stepRunner{}
			e.svc.Runner = runner
			e.svc.Agents.Claude.TicketBudgetUSD, e.svc.Agents.Claude.MaxTicketBudgetUSD = 5, 50
			none := 0.0
			e.svc.States.Project.TicketBudgetUSD = &none
			e.svc.States.Project.TicketBudgetBySize = map[string]float64{"small": 10}
			setBody(t, e.mem, 5, "## Summary\nx\n")
			e.mem.AddComment(5, "ai-bot", "an earlier run\n"+usage.Format(usage.Record{Version: usage.Version, RunID: "1-c1", Agent: "implementer", Model: "m", Usage: usage.Usage{CostUSD: 30}, Outcome: usage.OK, Ticket: 5}))
			stop := atTurnLimit("implementer", sess1, 5, 1)
			if edit {
				stop.do = func() { setBody(t, e.mem, 5, sizedBody("**Size:** small. x", false)) }
			}
			runner.steps = []runStep{stop, finished(resolution, sess1, 3, 0.4)}
			report := e.report(t, e.command(t, 5, ""))
			if resumed := len(runner.reqs) == 2; resumed == edit {
				t.Fatalf("resumed %t, want %t:\n%s", resumed, !edit, report)
			}
			if edit {
				want := "the agents have spent about $31.00 on this ticket, and its budget is $10.00"
				if !strings.Contains(report, want) {
					t.Errorf("report misses %q:\n%s", want, report)
				}
			}
		})
	}
}

// TestACommandsTurnLimitResumeReadsTheSizeAgain: an `/ai ask` on a small ticket that stops at its turn
// limit over $10 is resumed when a person edited the size to large during the run, and not resumed
// without the edit (#484 FR-5, EC-9, TD-2).
func TestACommandsTurnLimitResumeReadsTheSizeAgain(t *testing.T) {
	for _, edit := range []bool{true, false} {
		t.Run(fmt.Sprintf("edited %t", edit), func(t *testing.T) {
			ctx := context.Background()
			runner := &stepRunner{}
			mem, svc := setup(t, runner)
			svc.Work = &fakeWork{resumed: true}
			svc.Agents.Claude.TicketBudgetUSD, svc.Agents.Claude.MaxTicketBudgetUSD = 5, 50
			repo := 20.0
			svc.States = &StateRunner{Project: project.Config{TicketBudgetUSD: &repo, TicketBudgetBySize: map[string]float64{"small": 10, "large": 40}}}
			setBody(t, mem, 7, sizedBody("**Size:** small. x", false))
			stop := atTurnLimit("assistant", sess1, 5, 15)
			if edit {
				stop.do = func() { setBody(t, mem, 7, sizedBody("**Size:** large. x", false)) }
			}
			runner.steps = []runStep{stop, finished("Because.", sess1, 2, 0.5)}
			mem.AddComment(7, "dev", "/ai ask why?")
			if _, err := svc.HandleIssue(ctx, 7); err != nil {
				t.Fatal(err)
			}
			if resumed := len(runner.reqs) == 2; resumed != edit {
				t.Fatalf("resumed %t, want %t:\n%s", resumed, edit, lastComment(mem, 7))
			}
			want := "Because."
			if !edit {
				want = "(not resumed: the agents have spent about $15.00 on this ticket, and its budget is $10.00)"
			}
			if c := lastComment(mem, 7); !strings.Contains(c, want) {
				t.Errorf("answer misses %q:\n%s", want, c)
			}
		})
	}
}
