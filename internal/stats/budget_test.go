package stats

import (
	"context"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// TestRaisesAreMeasuredAgainstTheBudgetOfTheTime: each accepted raise adds what it gives beyond the
// budget in force just before it; today's base ($20) never counts (#512 FR-2 to FR-6).
func TestRaisesAreMeasuredAgainstTheBudgetOfTheTime(t *testing.T) {
	at := func(h int) time.Time { return from.Add(time.Duration(h) * time.Hour) }
	raise := func(h int, usd float64) Event {
		return Event{Kind: EventBudgetRaise, Agent: NoAgent, At: at(h), USD: usd}
	}
	tests := map[string]struct {
		runs              []Run
		events            []Event
		added             float64
		raises, noAmounts int
	}{
		"AC-5 a run record's budget, then a raise": {
			runs:   []Run{{Agent: "implementer", At: at(2), BudgetFrom: at(1), Budget: ptr(5)}},
			events: []Event{raise(3, 8)}, added: 3, raises: 1,
		},
		"AC-6 a refusal's budget, then a raise": {
			runs:   []Run{{Agent: "implementer", At: at(1), Refused: true, Budget: ptr(5)}},
			events: []Event{raise(2, 8)}, added: 3, raises: 1,
		},
		"AC-7 EC-4 a first raise with nothing known before it": {
			events: []Event{raise(2, 8)}, raises: 1, noAmounts: 1,
		},
		"AC-8 EC-5 a raise below the budget in force": {
			runs:   []Run{{Agent: "implementer", At: at(1), Budget: ptr(5)}},
			events: []Event{raise(2, 3)}, raises: 1,
		},
		"a raise from no limit": {
			runs:   []Run{{Agent: "implementer", At: at(1), Budget: ptr(0)}},
			events: []Event{raise(2, 8)}, raises: 1,
		},
		"AC-29 a segment that started before the first raise and ended after it": {
			runs:   []Run{{Agent: "implementer", At: at(3), BudgetFrom: at(1), Budget: ptr(5)}},
			events: []Event{raise(2, 8), raise(4, 12)}, added: 3 + 4, raises: 2,
		},
		"a run record known after the raise is not before it": {
			runs:   []Run{{Agent: "implementer", At: at(4), BudgetFrom: at(3), Budget: ptr(5)}},
			events: []Event{raise(2, 8)}, raises: 1, noAmounts: 1,
		},
		"two raises at the same time: the second measured against the first": {
			runs:   []Run{{Agent: "implementer", At: at(1), Budget: ptr(5)}},
			events: []Event{raise(2, 10), raise(2, 12.5)}, added: 5 + 2.5, raises: 2,
		},
		"a refusal at the raise's time counts before it": {
			runs:   []Run{{Agent: "implementer", At: at(2), Refused: true, Budget: ptr(6)}},
			events: []Event{raise(2, 8)}, added: 2, raises: 1,
		},
		"a run without a budget is not a budget": {
			runs:   []Run{{Agent: "implementer", At: at(1)}},
			events: []Event{raise(2, 8)}, raises: 1, noAmounts: 1,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			tickets := []Ticket{{Number: 4, Budget: 20, Runs: tc.runs, Events: tc.events}}
			o := Aggregate(tickets, from, to).Outcomes.Total
			if o.BudgetRaises != tc.raises || !near(o.BudgetAddedUSD, tc.added) || o.BudgetRaisesWithoutAmount != tc.noAmounts {
				t.Errorf("raises %d, added %v, without amount %d; want %d, %v, %d", o.BudgetRaises, o.BudgetAddedUSD, o.BudgetRaisesWithoutAmount, tc.raises, tc.added, tc.noAmounts)
			}
		})
	}
}

// TestRaisesWithoutAmountInEveryFormat: the Added cell names the raises without an amount, and JSON
// and CSV give their number, the CSV column after the last one of the outcome block (#512 AC-7, FR-6,
// NFR-2).
func TestRaisesWithoutAmountInEveryFormat(t *testing.T) {
	tickets := []Ticket{{Number: 4, Events: []Event{{Kind: EventBudgetRaise, Agent: NoAgent, At: from.Add(time.Hour), USD: 8}}}}
	r := Aggregate(tickets, from, to)
	if md := write(t, r, "outcome", "md"); !strings.Contains(md, "| **Total** | 0 | 0 | 0 | 1 | ~$0.00 (1 without amount) | 0 |") {
		t.Errorf("md:\n%s", md)
	}
	_, all := decodeJSON(t, write(t, r, "outcome", "json"))
	total := all["outcomes"].(map[string]any)["total"].(map[string]any)
	if total["budget_raises_without_amount"] != 1.0 || total["budget_added_usd"] != 0.0 {
		t.Errorf("json total %v", total)
	}
	cs := csvTables(t, write(t, r, "outcome", "csv"))
	if row := cs["outcome_total"][0]; row[len(row)-1] != "1" {
		t.Errorf("csv total %v, want 1 last", row)
	}
	if h := csvHeader(t, "outcome"); h[len(h)-1] != "budget_raises_without_amount" || h[len(h)-2] != "command_tickets" {
		t.Errorf("csv header %v", h)
	}
	// Without such a raise, the cell is as before.
	if cell := (Outcome{BudgetAddedUSD: 3}).addedCell(); cell != "~$3.00" {
		t.Errorf("cell %q", cell)
	}
}

// TestTheRowTakesTheBudgetOfItsLastRun: a ticket's row, in both tables, gives the budget in force at its
// last run, else today's marked (#512 FR-7, FR-8).
func TestTheRowTakesTheBudgetOfItsLastRun(t *testing.T) {
	at := func(h int) time.Time { return from.Add(time.Duration(h) * time.Hour) }
	cost := func(usd float64) usage.Usage { return usage.Usage{CostUSD: usd} }
	tests := map[string]struct {
		ticket Ticket
		budget float64
		today  bool
		over   bool
	}{
		"AC-12 the last run's record": {
			ticket: Ticket{Budget: 20, Runs: []Run{{Agent: "implementer", At: at(2), BudgetFrom: at(1), Budget: ptr(5), Usage: cost(1)}}},
			budget: 5,
		},
		"AC-13 a raise before a run without a budget": {
			ticket: Ticket{Budget: 20, Runs: []Run{{Agent: "implementer", At: at(2), Usage: cost(1)}},
				Events: []Event{{Kind: EventBudgetRaise, At: at(1), USD: 5}}},
			budget: 5,
		},
		"AC-14 EC-7-like: nothing known gives today's, marked": {
			ticket: Ticket{Budget: 20, Runs: []Run{{Agent: "implementer", At: at(2), Usage: cost(1)}}},
			budget: 20, today: true,
		},
		"EC-7 no known budget and no limit today": {
			ticket: Ticket{Budget: 0, Runs: []Run{{Agent: "implementer", At: at(2), Usage: cost(1)}}},
			budget: 0, today: true,
		},
		"AC-15 EC-6 only a refusal": {
			ticket: Ticket{Budget: 20, Runs: []Run{{Agent: "implementer", At: at(2), Refused: true, Budget: ptr(5)}}},
			budget: 5,
		},
		"AC-16 open, at its last run's budget": {
			ticket: Ticket{Open: true, Budget: 20, Runs: []Run{{Agent: "implementer", At: at(2), Budget: ptr(5), Usage: cost(6)}}},
			budget: 5, over: true,
		},
		"AC-27 a resumed segment's budget is the newest": {
			ticket: Ticket{Budget: 20, Runs: []Run{
				{Agent: "implementer", At: at(3), BudgetFrom: at(1), Budget: ptr(0), Usage: cost(1)},
				{Agent: "implementer", At: at(3), BudgetFrom: at(2), Budget: ptr(20), Continues: true, Usage: cost(1)},
			}},
			budget: 20,
		},
		"a raise after the last run does not count": {
			ticket: Ticket{Budget: 20, Runs: []Run{{Agent: "implementer", At: at(2), Budget: ptr(5), Usage: cost(1)}},
				Events: []Event{{Kind: EventBudgetRaise, At: at(4), USD: 9}}},
			budget: 5,
		},
		"a refusal after the last run does not count": {
			ticket: Ticket{Budget: 20, Runs: []Run{
				{Agent: "implementer", At: at(2), Budget: ptr(5), Usage: cost(1)},
				{Agent: "implementer", At: at(4), Refused: true, Budget: ptr(9)},
			}},
			budget: 5,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			tc.ticket.Number = 4
			r := Aggregate([]Ticket{tc.ticket}, from, to)
			if len(r.Tickets) != 1 {
				t.Fatalf("rows %+v", r.Tickets)
			}
			if row := r.Tickets[0]; row.BudgetUSD != tc.budget || row.BudgetToday != tc.today {
				t.Errorf("row %+v, want the budget %v, today's %t", row, tc.budget, tc.today)
			}
			if over := len(r.OverBudget) == 1; over != tc.over || (over && r.OverBudget[0].BudgetUSD != tc.budget) {
				t.Errorf("over budget %+v, want listed %t with %v", r.OverBudget, tc.over, tc.budget)
			}
		})
	}
}

// TestTodaysBudgetIsMarkedInEveryFormat: today's budget carries its mark in Markdown, JSON and CSV; a
// budget of the time, and a pull request's "none", carry none (#512 AC-14, AC-17, A-5).
func TestTodaysBudgetIsMarkedInEveryFormat(t *testing.T) {
	r := Report{From: from, To: to, Tickets: []TicketRow{
		{Number: 4, Title: "Lint", Open: true, SpendUSD: 1, BudgetUSD: 20, BudgetToday: true, Runs: 1},
		{Number: 5, Title: "Docs", Open: true, SpendUSD: 1, BudgetUSD: 5, Runs: 1},
		{Number: 9, Title: "Bump", Open: true, Pull: true, SpendUSD: 1, Runs: 1},
	}}
	md := write(t, r, "ticket", "md")
	for _, want := range []string{"| #4 | Lint | open | ~$1.00 | $20.00 (today's) | 5% |", "| #5 | Docs | open | ~$1.00 | $5.00 | 20% |", "| PR #9 | Bump | open | ~$1.00 | none | — |"} {
		if !strings.Contains(md, want) {
			t.Errorf("md misses %q:\n%s", want, md)
		}
	}
	js, _ := decodeJSON(t, write(t, r, "ticket", "json"))
	for i, want := range []bool{true, false, false} {
		if got := js["tickets"][i]["budget_today"]; got != want {
			t.Errorf("json ticket %d budget_today %v, want %t", i, got, want)
		}
	}
	if b := js["tickets"][0]["budget_usd"]; b != 20.0 {
		t.Errorf("json budget %v", b)
	}
	cs := csvTables(t, write(t, r, "ticket", "csv"))
	for i, want := range []string{"true", "false", "false"} {
		if row := cs["tickets"][i]; row[len(row)-1] != want || (i == 0 && row[6] != "20") {
			t.Errorf("csv ticket %v, want budget_today %s last", row, want)
		}
	}
	if (TicketRow{Pull: true, BudgetToday: true}).BudgetText() != "none" {
		t.Error("a pull request's budget is marked")
	}
}

// TestCollectReadsTheBudgetsOfTheTime: the collector reads each record's budget, chains the start of a
// resumed run's segments back from their shared end, and reads no refusal sentence from a comment with
// a record nor any budget a person wrote (#512 AC-9, AC-27, EC-2, NFR-4).
func TestCollectReadsTheBudgetsOfTheTime(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true)
	own, seg := rec("r1", 4, now, 1), rec("r1-r1", 4, now, 1)
	own.DurationS, seg.DurationS = 600, 300
	own.BudgetUSD, seg.BudgetUSD, seg.Resume = ptr(0), ptr(20), "turn_limit"
	mem.AddComment(4, "ai-bot", "done\n\n"+usage.Format(own)+"\n"+usage.Format(seg))
	quote := rec("r2", 4, now, 1)
	quote.BudgetUSD = ptr(7)
	mem.AddComment(4, "ai-bot", "the agent said: Ticket budget reached, its budget is $2.00\n\n"+usage.Format(quote))
	mem.AddComment(4, "dev", "💸 **Ticket budget reached**: its budget is $1.00")
	tickets, err := Collect(ctx, mem, "ai-bot", budgets{4: 50}, now.Add(-time.Hour), discard)
	if err != nil || len(tickets) != 1 {
		t.Fatalf("Collect = %+v, %v", tickets, err)
	}
	runs := tickets[0].Runs
	if len(runs) != 3 {
		t.Fatalf("runs %+v", runs)
	}
	wantFrom := []time.Time{now.Add(-15 * time.Minute), now.Add(-5 * time.Minute)}
	for i, w := range []float64{0, 20} {
		if runs[i].Budget == nil || *runs[i].Budget != w || !runs[i].BudgetFrom.Equal(wantFrom[i]) {
			t.Errorf("run %d: budget %v from %v, want %v from %v", i, runs[i].Budget, runs[i].BudgetFrom, w, wantFrom[i])
		}
	}
	if runs[2].Budget == nil || *runs[2].Budget != 7 || runs[2].Refused {
		t.Errorf("the report's run %+v, want its record's $7, not refused", runs[2])
	}
}
