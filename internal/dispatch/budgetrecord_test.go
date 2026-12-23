package dispatch

import (
	"context"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// budgetsOf are the budgets of the usage records of a comment, in their order; -1 for a record
// without the field.
func budgetsOf(t *testing.T, body string) []float64 {
	t.Helper()
	runs, err := usage.ReadAll(body)
	if err != nil {
		t.Fatalf("read the records: %v", err)
	}
	var out []float64
	for _, r := range runs {
		if r.Record == nil {
			t.Fatalf("a run without a record in:\n%s", body)
		}
		b := -1.0
		if r.Record.BudgetUSD != nil {
			b = *r.Record.BudgetUSD
		}
		out = append(out, b)
	}
	return out
}

// TestAStateRunRecordsItsBudget: every record of a state run holds the budget the check settled for its
// segment (#512 FR-1, AC-1, AC-2, AC-3, AC-27).
func TestAStateRunRecordsItsBudget(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	tests := map[string]struct {
		repo   *float64
		sizes  map[string]float64
		body   string
		resume bool
		// edit, when set, is the description a person writes while the run works.
		edit string
		want []float64
	}{
		"AC-1 a budget of $8":                      {repo: f(8), body: "## Summary\nx\n", want: []float64{8}},
		"AC-2 a resumed run under an unchanged $8": {repo: f(8), body: "## Summary\nx\n", resume: true, want: []float64{8, 8}},
		"AC-3 a size with no budget, and no limit": {repo: f(0), sizes: map[string]float64{"small": 10},
			body: sizedBody("**Size:** medium. x", false), want: []float64{0}},
		"AC-27 no limit, then a size with $20 before the resume": {repo: f(0), sizes: map[string]float64{"small": 20},
			body: "## Summary\nx\n", resume: true, edit: sizedBody("**Size:** small. x", false), want: []float64{0, 20}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			runner := &stepRunner{}
			mem, svc := sizeBudgetSetup(t, runner, nil)
			svc.States.Project.TicketBudgetUSD = tc.repo
			if tc.sizes != nil {
				svc.States.Project.TicketBudgetBySize = tc.sizes
			}
			setBody(t, mem, 4, tc.body)
			runner.steps = []runStep{finished(implementerReport, sess1, 3, 0.5)}
			if tc.resume {
				stop := atTurnLimit("implementer", sess1, 5, 1)
				if tc.edit != "" {
					stop.do = func() { setBody(t, mem, 4, tc.edit) }
				}
				runner.steps = append([]runStep{stop}, runner.steps...)
			}
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			got := budgetsOf(t, lastComment(mem, 4))
			if len(got) != len(tc.want) {
				t.Fatalf("budgets %v, want %v:\n%s", got, tc.want, lastComment(mem, 4))
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("budgets %v, want %v", got, tc.want)
				}
			}
		})
	}
}

// TestTheRecordsOfARunCarryTheirSegmentsBudget: the run's own record and a check-retry segment hold the
// start's budget, a turn-limit segment the budget found at its resume; a deferred run's records keep
// them; a run whose start no check settled has none; the challenger takes the last one found (#512
// FR-1, TD-2, AC-4, EC-1).
func TestTheRecordsOfARunCarryTheirSegmentsBudget(t *testing.T) {
	_, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
	f := func(v float64) *float64 { return &v }
	res := agent.Result{CostUSD: 3, Segments: []agent.Result{{CostUSD: 1, Resume: agent.ResumeCheckRetry}, {CostUSD: 1, Resume: agent.ResumeTurnLimit}}}
	a := agent.Agent{Name: "implementer", Model: "opus"}
	u := runUsage{id: "1-c1", ticket: 4, budget: f(8), segBudgets: []*float64{nil, f(20)}}
	tests := map[string]struct {
		body string
		want []float64
	}{
		"a resumed run":    {svc.closing(u, a, res, usage.OK), []float64{8, 8, 20}},
		"a deferred run":   {svc.closingUntil(u, a, res, usage.Failed, time.Now().Add(time.Hour)), []float64{8, 8, 20}},
		"no budget check":  {svc.closing(runUsage{id: "1-c1"}, a, res, usage.OK), []float64{-1, -1, -1}},
		"fewer budgets":    {svc.closing(runUsage{id: "1-c1", budget: f(0)}, a, res, usage.OK), []float64{0, 0, 0}},
		"the challenger's": {svc.closing(runUsage{id: "1-c1-challenger", budget: u.lastBudget()}, a, agent.Result{CostUSD: 1}, usage.OK), []float64{20}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got := budgetsOf(t, tc.body)
			if len(got) != len(tc.want) {
				t.Fatalf("budgets %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("budgets %v, want %v", got, tc.want)
				}
			}
		})
	}
	// An `/ai ask` answer's record holds no budget (AC-4).
	if ask := svc.askUsage(context.Background(), forge.Issue{Number: 4}, forge.PullRequest{}, 1, false); ask.budget != nil {
		t.Errorf("an ask's record context has the budget %v", *ask.budget)
	}
}
