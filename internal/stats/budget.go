package stats

import (
	"sort"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// The budget of the time: a ticket's budget in force at a given time, read from what the engine
// recorded then, not from today's configuration. It measures the budget raises (Outcome.BudgetAddedUSD)
// and gives each ticket's row the budget in force at its last run.

// The sources of a known budget, by precedence when two have the same time: a `--budget` record wins
// over a refusal, which wins over a run record.
const (
	fromRun = iota
	fromRefusal
	fromRaise
)

// knownBudget is a budget of a ticket known from a time on.
type knownBudget struct {
	at     time.Time
	source int
	usd    float64
	// event is the index of the raise in Ticket.Events, -1 for any other source.
	event int
}

// knownBudgets are the budgets known on a ticket, oldest first: each run record's from the start of
// its segment, each refusal's and each accepted `--budget` record's from its comment's time.
func knownBudgets(t Ticket) []knownBudget {
	var out []knownBudget
	for _, r := range t.Runs {
		if r.Budget == nil {
			continue
		}
		k := knownBudget{at: r.At, source: fromRun, usd: *r.Budget, event: -1}
		if r.Refused {
			k.source = fromRefusal
		} else if !r.BudgetFrom.IsZero() {
			k.at = r.BudgetFrom
		}
		out = append(out, k)
	}
	for i, e := range t.Events {
		if e.Kind == EventBudgetRaise {
			out = append(out, knownBudget{at: e.At, source: fromRaise, usd: e.USD, event: i})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].at.Equal(out[j].at) {
			return out[i].at.Before(out[j].at)
		}
		return out[i].source < out[j].source
	})
	return out
}

// budgetAt is the budget in force at a time: the newest known budget at or before it. With skip, the
// event index of a raise (-1 for none), it is the budget in force just before that raise: the known
// budgets ordered before it, the raise itself and any later one left out.
func budgetAt(known []knownBudget, at time.Time, skip int) (usd float64, ok bool) {
	for _, k := range known {
		if k.at.After(at) || (skip >= 0 && k.event == skip) {
			break
		}
		usd, ok = k.usd, true
	}
	return usd, ok
}

// measureRaise sets on the raise e, of event index i, what it added to the budget in force just before
// it: nothing when it does not exceed that budget or that budget is no limit, and no amount at all
// when that budget is unknown.
func measureRaise(known []knownBudget, e Event, i int) Event {
	before, ok := budgetAt(known, e.At, i)
	switch {
	case !ok:
		e.noAmount = true
	case before > 0 && e.USD > before:
		e.added = e.USD - before
	}
	return e
}

// rowBudget is the budget of a ticket's row: the budget in force at its last run, else today's, marked
// (today). A pull request linked to no ticket has none.
func rowBudget(t Ticket) (usd float64, today bool) {
	if t.Pull {
		return 0, false
	}
	last, ok := lastRun(t.Runs)
	if !ok {
		return t.Budget, true
	}
	if usd, ok := budgetAt(knownBudgets(t), last, -1); ok {
		return usd, false
	}
	return t.Budget, true
}

// lastRun is the time of a ticket's last run: its newest run that was not refused, else its newest
// refusal; ok is false without either.
func lastRun(runs []Run) (at time.Time, ok bool) {
	var refused time.Time
	var anyRefused bool
	for _, r := range runs {
		switch {
		case r.Refused:
			if !anyRefused || r.At.After(refused) {
				refused, anyRefused = r.At, true
			}
		case !ok || r.At.After(at):
			at, ok = r.At, true
		}
	}
	if ok {
		return at, true
	}
	return refused, anyRefused
}

// segmentStarts sets the time each run record's budget is known from (Run.BudgetFrom): the start of its
// segment. The records of one run (usage.Run.Group) are chained back from their end: the last starts
// at its end minus its duration, and each earlier one at the next one's start (or its own end, when
// earlier) minus its own duration. runs and read are parallel: the runs of a ticket, and what usage
// read them from.
func segmentStarts(runs []Run, read []usage.Run) {
	groups := map[string][]int{}
	var order []string
	for i, u := range read {
		if u.Record == nil || u.Record.End.IsZero() {
			continue
		}
		if _, seen := groups[u.Group]; !seen {
			order = append(order, u.Group)
		}
		groups[u.Group] = append(groups[u.Group], i)
	}
	for _, g := range order {
		idx := groups[g]
		var next time.Time
		for j := len(idx) - 1; j >= 0; j-- {
			rec := read[idx[j]].Record
			end := rec.End
			if !next.IsZero() && next.Before(end) {
				end = next
			}
			start := end.Add(-time.Duration(rec.DurationS * float64(time.Second)))
			runs[idx[j]].BudgetFrom = start
			next = start
		}
	}
}
