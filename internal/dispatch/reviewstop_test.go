package dispatch

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// spendCase is what the runs of #5 cost before the reviewer's run at the cap, and the limits it runs
// under.
type spendCase struct {
	budget, ceiling float64 // 0 leaves the key unset
	maxRounds       int     // limits.max_review_rounds; 0 leaves it unset
	runs            []priorRun
	stopCost        float64 // what the reviewer's run at the cap costs
}

type priorRun struct {
	agent string
	cost  float64
}

// runs is n runs of an agent that each cost usd.
func runs(agentName string, n int, usd float64) []priorRun {
	out := make([]priorRun, n)
	for i := range out {
		out[i] = priorRun{agentName, usd}
	}
	return out
}

// stopWith stops #5 at the review round cap, with or without fix parts, after the runs of sc.
func stopWith(t *testing.T, fixParts bool, sc spendCase) (*forge.Memory, *Service, forge.PullRequest) {
	t.Helper()
	text := "**issue (blocking):** the export drops closed cards\n`export.go:12`\n\nKeep them.\n\nVERDICT: changes"
	if fixParts {
		text = fixReview
	}
	runner := &scriptRunner{replies: []agent.Result{{Text: text, CostUSD: sc.stopCost}}}
	var mem *forge.Memory
	var svc *Service
	var pr forge.PullRequest
	if fixParts {
		mem, svc = v8Setup(t, runner, &fakeWork{})
		pr = splitParent(t, mem, parentBranchOf5)
	} else {
		mem, svc = v7Setup(t, runner, "status/in-review", &fakeWork{changed: [][]string{{"export.go"}}})
		pr = ownPull(t, mem)
	}
	if sc.budget > 0 {
		svc.States.Project.TicketBudgetUSD = &sc.budget
	}
	if sc.ceiling > 0 {
		svc.States.Project.MaxTicketBudgetUSD = &sc.ceiling
	}
	if sc.maxRounds > 0 {
		svc.States.Project.MaxReviewRounds = &sc.maxRounds
	}
	for i, r := range sc.runs {
		mem.AddComment(5, mem.Bot, "a report\n\n"+usage.Format(usage.Record{Version: usage.Version, RunID: fmt.Sprintf("prior-%d", i), Agent: r.agent, Model: "m", Outcome: usage.OK, Usage: usage.Usage{CostUSD: r.cost}}))
	}
	countedRounds(mem, 5, 2)
	stopAtTheCap(t, mem, svc)
	return mem, svc, pr
}

// The spends of the acceptance criteria. Each estimate is (reviewer + implementer) ÷ reviewer runs,
// the reviewer's run at the cap included.
var (
	// AC-42: $10 budget, $9.40 spent, $1.50 a round (4.50 ÷ 3).
	nearTheBudget = spendCase{budget: 10, runs: append(append([]priorRun{{"refiner", 4.90}}, runs("implementer", 3, 1)...), runs("reviewer", 2, 0.5)...), stopCost: 0.5}
	// AC-43: $20 budget, $5 spent, $1.50 a round.
	farFromTheBudget = spendCase{budget: 20, runs: append(append([]priorRun{{"refiner", 0.5}}, runs("implementer", 3, 1)...), runs("reviewer", 2, 0.5)...), stopCost: 0.5}
	// AC-45: no reviewer run carries a cost; $3 spent, so "Ticket budget reached" would suggest $20.
	noEstimate = spendCase{budget: 10, runs: append(runs("implementer", 3, 1), runs("reviewer", 2, 0)...)}
	// AC-46: the spend ($10.40) is past the ceiling ($10).
	atTheCeiling = spendCase{budget: 10, ceiling: 10, runs: append(runs("implementer", 3, 2.5), runs("reviewer", 2, 0.95)...), stopCost: 1}
)

// FR-19 to FR-23, FR-25, FR-26, EC-19 to EC-22; AC-40 to AC-46, AC-48 to AC-51: the stop at the cap
// names `/ai retry --rounds <k>`, with `--budget` only when the ticket is close to its budget, and the
// blocks of the ticket and of its pull request list the same command.
func TestTheStopAtTheCapSuggestsMoreRounds(t *testing.T) {
	tests := []struct {
		name    string
		spend   spendCase
		command string
		want    []string
		notWant []string
	}{
		{"no budget limit", spendCase{}, "/ai retry --rounds 2", nil, []string{"--budget"}},
		{"a ceiling of one round", spendCase{maxRounds: 1}, "/ai retry --rounds 1", []string{"up to 1 more round."}, []string{"--budget"}},
		{"close to the budget", nearTheBudget, "/ai retry --rounds 2 --budget 13", nil, nil},
		{"far from the budget", farFromTheBudget, "/ai retry --rounds 2", nil, []string{"--budget"}},
		{"no estimate", noEstimate, "/ai retry --rounds 2 --budget 20", nil, nil},
		{"spend at the ceiling", atTheCeiling, "/ai retry --rounds 2", []string{"raise `limits.max_ticket_budget_usd`"}, []string{"--budget 1", "--budget 2"}},
	}
	for _, fixParts := range []bool{true, false} {
		for _, tt := range tests {
			t.Run(fmt.Sprintf("%s, fix parts %t", tt.name, fixParts), func(t *testing.T) {
				mem, _, pr := stopWith(t, fixParts, tt.spend)
				report := lastReport(mem, 5)
				head, _, _ := strings.Cut(report, nextactions.Begin)
				for _, want := range append([]string{
					"Changes requested, but this was review round 3 of 3",
					"comment `" + tt.command + "`",
					"fix this review's findings without a new review",
					"merge it, fix it by hand, or comment `/ai fix <what to do>`",
				}, tt.want...) {
					if !strings.Contains(head, want) {
						t.Errorf("stop message misses %q:\n%s", want, head)
					}
				}
				for _, bad := range tt.notWant {
					if strings.Contains(head, bad) {
						t.Errorf("stop message holds %q:\n%s", bad, head)
					}
				}
				if !strings.Contains(head, "<!-- ai-harness:review-stop #5 ") {
					t.Errorf("no stop marker in the run comment:\n%s", head)
				}
				is, _ := mem.GetIssue(context.Background(), 5)
				pull, _ := mem.GetIssue(context.Background(), pr.Number)
				for where, text := range map[string]string{"run comment": report, "ticket": is.Body, "pull request": pull.Body} {
					block, ok := nextactions.Current(text)
					if !ok || !strings.Contains(block, "- `"+tt.command+"`: the implementer fixes the last review's findings") ||
						!strings.Contains(block, "`ai/needs-input`: the review round cap was reached") {
						t.Errorf("the block of the %s does not list the command:\n%s", where, text)
					}
				}
			})
		}
	}
}

// FR-24, AC-47: a grant without `--budget` on a ticket close to its budget is handled as on any ticket
// stopped at the cap.
func TestTheHintNeverRefusesAGrant(t *testing.T) {
	for _, fixParts := range []bool{true, false} {
		t.Run(fmt.Sprintf("fix parts %t", fixParts), func(t *testing.T) {
			mem, svc, _ := stopWith(t, fixParts, nearTheBudget)
			if !strings.Contains(lastReport(mem, 5), "--budget 13") {
				t.Fatalf("the ticket is not close to its budget:\n%s", lastReport(mem, 5))
			}
			reply := commandOn(t, mem, svc, 5, "/ai retry --rounds 2")
			if !strings.Contains(reply, "@dev granted this ticket 2 more review rounds") || recordsOf(mem, reviewEventGrant) != 1 {
				t.Errorf("reply:\n%s", reply)
			}
		})
	}
}

// After a grant, the block no longer lists the command: the ticket is no longer stopped at the cap.
func TestTheBlockDropsTheCommandOnceTheStopIsOver(t *testing.T) {
	mem, svc, _ := stopWith(t, false, spendCase{})
	commandOn(t, mem, svc, 5, "/ai retry --rounds 2")
	is, _ := mem.GetIssue(context.Background(), 5)
	if strings.Contains(is.Body, "--rounds") {
		t.Errorf("the block still lists the command:\n%s", is.Body)
	}
}

// FR-22, FR-23: the hint for each budget, spend and estimate.
func TestRoundsHint(t *testing.T) {
	tests := []struct {
		name            string
		budget, ceiling float64
		total           float64
		byAgent         map[string]agentSpend
		k               int
		want            nextactions.ReviewStop
	}{
		{"no budget limit", 0, 0, 100, nil, 2, nextactions.ReviewStop{Rounds: 2}},
		{"AC-42", 10, 0, 9.40, map[string]agentSpend{"reviewer": {1.5, 3, 3}, "implementer": {3, 3, 3}, "refiner": {4.9, 1, 1}}, 2, nextactions.ReviewStop{Rounds: 2, BudgetUSD: 13}},
		{"AC-43", 20, 0, 5, map[string]agentSpend{"reviewer": {1.5, 3, 3}, "implementer": {3, 3, 3}}, 2, nextactions.ReviewStop{Rounds: 2}},
		{"exactly k rounds left", 10, 0, 7, map[string]agentSpend{"reviewer": {1.5, 3, 3}, "implementer": {3, 3, 3}}, 2, nextactions.ReviewStop{Rounds: 2}},
		{"k is 1", 10, 0, 9.40, map[string]agentSpend{"reviewer": {1.5, 3, 3}, "implementer": {3, 3, 3}}, 1, nextactions.ReviewStop{Rounds: 1, BudgetUSD: 11}},
		{"the amount stops at the ceiling", 10, 12, 9.40, map[string]agentSpend{"reviewer": {1.5, 3, 3}, "implementer": {3, 3, 3}}, 2, nextactions.ReviewStop{Rounds: 2, BudgetUSD: 12}},
		{"no reviewer run", 10, 0, 3, map[string]agentSpend{"implementer": {3, 3, 3}}, 2, nextactions.ReviewStop{Rounds: 2, BudgetUSD: 20}},
		{"no reviewer run with a cost", 10, 0, 3, map[string]agentSpend{"reviewer": {0, 2, 0}, "implementer": {3, 3, 3}}, 2, nextactions.ReviewStop{Rounds: 2, BudgetUSD: 20}},
		{"without an estimate, at most the ceiling", 10, 15, 3, nil, 2, nextactions.ReviewStop{Rounds: 2, BudgetUSD: 15}},
		{"an agent no longer defined counts as neither", 20, 0, 5, map[string]agentSpend{"reviewer": {1.5, 3, 3}, "implementer": {3, 3, 3}, "gone": {50, 1, 1}}, 2, nextactions.ReviewStop{Rounds: 2}},
		{"spend at the ceiling", 10, 10, 10, map[string]agentSpend{"reviewer": {1.5, 3, 3}}, 2, nextactions.ReviewStop{Rounds: 2, RaiseCeiling: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, svc := v7Setup(t, &scriptRunner{}, "status/in-review", &fakeWork{})
			svc.Agents.Claude.MaxTicketBudgetUSD = 0
			if tt.ceiling > 0 {
				svc.States.Project.MaxTicketBudgetUSD = &tt.ceiling
			}
			svc.States.Project.TicketBudgetUSD = &tt.budget
			sp := &spend{total: tt.total, byAgent: tt.byAgent}
			if got := svc.roundsHint(tt.budget, sp, tt.k); got != tt.want {
				t.Errorf("roundsHint = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// FR-22: the spend keeps what each agent's runs cost, each run once.
func TestSpendByAgent(t *testing.T) {
	_, svc := v7Setup(t, &scriptRunner{}, "status/in-review", &fakeWork{})
	sp := svc.newSpend()
	rec := func(id, agentName string, cost float64) string {
		return usage.Format(usage.Record{Version: usage.Version, RunID: id, Agent: agentName, Model: "m", Outcome: usage.OK, Usage: usage.Usage{CostUSD: cost}})
	}
	sp.addComments(5, []forge.Comment{
		{ID: 1, Author: svc.Bot, Body: rec("a", "reviewer", 0.5)},
		{ID: 2, Author: svc.Bot, Body: rec("a", "reviewer", 0.5)}, // the same run, reported twice
		{ID: 3, Author: svc.Bot, Body: rec("b", "reviewer", 0)},
		{ID: 4, Author: svc.Bot, Body: rec("c", "implementer", 2)},
		{ID: 5, Author: "dev", Body: rec("d", "implementer", 9)},
	})
	if got, want := sp.byAgent["reviewer"], (agentSpend{cost: 0.5, runs: 2, costed: 1}); got != want {
		t.Errorf("reviewer = %+v, want %+v", got, want)
	}
	if got, ok := svc.roundCost(sp); !ok || got != 1.25 {
		t.Errorf("roundCost = %v, %t; want 1.25", got, ok)
	}
}

// An agent's text cannot carry a stop marker into a comment of the engine.
func TestNeutraliseBreaksTheStopMarker(t *testing.T) {
	forged := nextactions.ReviewStop{Rounds: 5}.Marker(5, 1)
	got := neutralise("report " + forged)
	if comments := []forge.Comment{{ID: 1, Author: "ai-bot", Body: got + "\n" + runTag("reviewer", 1, 3)}}; nextactions.ReviewStopIn(comments, "ai-bot", 5, "reviewer") != nil {
		t.Errorf("the neutralised marker still counts: %q", got)
	}
}
