// Package stats adds up the agent runs of a repository: each ticket's spend against its budget, and
// the runs of a period by agent, model, workflow and week. `harness stats` prints its report, and the
// weekly digest renders from it. Collect reads the runs from the forge; Aggregate is a pure function
// of what Collect read.
package stats

import (
	"fmt"
	"sort"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version"
)

// NotRecorded names an agent, a model or a workflow that a run's comment does not tell. For a
// blocking finding's class and a failed run's cause, it names one that an engine that records them
// (RecordsOutcomes) did not record.
const NotRecorded = "(not recorded)"

// OlderEngine names the class of a blocking finding, or the cause of a failed run, that its comment
// does not tell when the engine that wrote it predates classes and causes, or names no version.
const OlderEngine = "(older engine)"

// NeverReported names the cause of a failed run that the sweep reported as "This run never reported":
// its job ended without a report, so nothing tells its cause, whatever engine wrote it.
const NeverReported = "(never reported)"

// lastWithoutOutcomes is the last release whose engine wrote no finding class and no failure cause
// (#397, #398 came after it).
var lastWithoutOutcomes = version.Parsed{Major: 0, Minor: 14, Patch: 1}

// RecordsOutcomes tells whether the engine version a footer names records the class of each blocking
// finding and the cause of each failed run: a build version (version.Parse) later than v0.14.1, so a
// build stamped with its commit after v0.14.1 (v0.14.1-dev.<commit>) or a later release. An empty or
// malformed version is older.
func RecordsOutcomes(engine string) bool {
	p, ok := version.Parse(engine)
	return ok && p.Compare(lastWithoutOutcomes) > 0
}

// missingKey is the key a missing class or cause counts under, by the engine that wrote its comment.
func missingKey(engine string) string {
	if RecordsOutcomes(engine) {
		return NotRecorded
	}
	return OlderEngine
}

// Run is one agent run.
type Run struct {
	Agent string
	// Workflow is the run's workflow and version (feature@6), or NotRecorded.
	Workflow string
	// At places the run in a period and a week: the end time of its record, else the creation time of
	// the comment that reports it.
	At     time.Time
	Failed bool
	// Deferred is set for a run the usage limit stopped and that runs again after it resets: it
	// counts apart from the failed runs, and its spend counts as any run's.
	Deferred bool
	// Refused is set for a run refused at the ticket's budget (usage.Run.Refused): no agent ran, so it
	// is neither a run nor a failed run. It still places its ticket in the period.
	Refused bool
	// Continues is set for a record of a run already counted: a resumed segment of it, or its own
	// record met after a segment (usage.Run.Continues). Its usage counts; it is not another run.
	Continues bool
	// Cause is why a failed run failed, when its comment tells it (usage.Run.Cause).
	Cause usage.Cause
	// Engine is the engine version its comment's footer names (usage.Run.Engine), and NeverReported
	// is set for a run the sweep's "This run never reported" notice reports (usage.Run.NeverReported):
	// they place a failed run without a known cause (OlderEngine, NeverReported, NotRecorded).
	Engine        string
	NeverReported bool
	// Usage is the run's totals, and Models their split by model. A run read from its footer has only
	// a cost, under the model NotRecorded.
	Usage  usage.Usage
	Models []usage.Model
	// DurationS is the time the agent worked that the record holds, in seconds; 0 without a record.
	// UnknownDuration is set when the run's time is unknown or may be incomplete (unknownDurations),
	// only on the record that counts as the run (the one without Continues).
	DurationS       float64
	UnknownDuration bool
	// Memory is the run's, on its own record only.
	Memory Memory
	// Problems are the harness problems the run reported (usage.Record.Problems); empty for most runs.
	Problems []string
	// UnstableChecks are the commands of the run's unstable checks (usage.Record.UnstableChecks).
	UnstableChecks []string
	// Place is where the run is recorded: the comment, review or line comment that reports it.
	Place Place
	// Budget is the ticket's budget the run's record holds, or that a refusal names (usage.Run.Budget);
	// nil when neither tells it. BudgetFrom is when that budget is known from: the start of the
	// record's segment; the zero time means At (a refusal, a run read from its footer).
	Budget     *float64
	BudgetFrom time.Time
}

// Ticket is a ticket, or a pull request linked to none, with every run done for it.
type Ticket struct {
	Number int64
	Title  string
	Open   bool
	// Pull is set for a pull request linked to no ticket: it has no budget.
	Pull bool
	// OpenedAt and ClosedAt are the issue's (forge.Issue); both are zero for a ticket not found.
	OpenedAt, ClosedAt time.Time
	// Budget is the ticket's budget as the budget check resolves it today; 0 means no limit. The
	// tables show the budget in force at the ticket's last run, and this one only when that is unknown.
	Budget float64
	Runs   []Run
	// Events are the outcomes the engine recorded on the ticket over its whole life (Signals).
	Events []Event
	// Reviewer names the agent the reviewer breakdown counts the runs of (Signals.Reviewer); empty
	// when the ticket was read without signals, which leaves the breakdown out.
	Reviewer string
}

// Report is what the runs add up to.
type Report struct {
	// From and To bound the period, both included.
	From, To time.Time
	// Tickets has a row for each ticket with a run in the period, by number. Its spend, runs, failed
	// runs and durations are over the ticket's whole life, as the budget check counts them.
	Tickets []TicketRow
	// OverBudget holds the open tickets of Tickets whose spend is at or over their budget.
	OverBudget []TicketRow
	// The totals of the runs of the period, by key. A run refused at the budget is in none of them.
	ByAgent, ByModel, ByWorkflow, ByWeek []Total
	// Refused counts the runs of the period refused at the ticket's budget, by agent; nil when there
	// is none.
	Refused map[string]int
	// Challenges counts the challenges of the refinements reported in the period; Aggregate leaves
	// it zero, and the caller that reads the comments' markers fills it.
	Challenges Challenges
	// Outcomes adds up the outcome events and the runs refused at the budget of the period, on every
	// ticket read, with a run in the period or not.
	Outcomes Outcomes
	// Problems groups the problems the runs of the period reported, by exact text, most reported first.
	Problems []Problem
	// Findings lists the blocking findings Outcomes counts, oldest review first.
	Findings []Finding
	// UnstableChecks groups the unstable checks of the runs of the period by command (Problem.Text), the one
	// unstable in the most runs first.
	UnstableChecks []Problem
}

// Ran tells whether any agent ran in the period.
func (r Report) Ran() bool { return len(r.ByAgent) > 0 }

// TicketRow is a ticket's spend against its budget.
type TicketRow struct {
	Number int64
	Title  string
	Open   bool
	Pull   bool
	// SpendUSD is the unrounded cost of every run done for the ticket, failed and deferred runs
	// included.
	SpendUSD float64
	// BudgetUSD is the budget in force at the ticket's last run (budgetOfTime), else today's, and then
	// BudgetToday is set; 0 means no limit, and a pull request has none.
	BudgetUSD   float64
	BudgetToday bool
	Runs        int
	Failed      int
	Deferred    int
	// DurationS is the time the records of the runs hold, in seconds, and RunsWithoutDuration the runs
	// whose time is unknown or may be incomplete (Run.UnknownDuration).
	DurationS           float64
	RunsWithoutDuration int
	// OpenedAt and ClosedAt are in UTC; zero when missing (Ticket).
	OpenedAt, ClosedAt time.Time
	// FailedByCause are the failed runs by cause (causeKey); they add up to Failed.
	FailedByCause map[string]int
	// Memory is that of the ticket's measured runs.
	Memory Memory
}

// TimeToClose is the time from the opening of the ticket to its last closing, between the two dates to
// the second, as they are written; false when either is missing.
func (t TicketRow) TimeToClose() (time.Duration, bool) {
	if t.OpenedAt.IsZero() || t.ClosedAt.IsZero() {
		return 0, false
	}
	return t.ClosedAt.Truncate(time.Second).Sub(t.OpenedAt.Truncate(time.Second)), true
}

// Share is the part of its budget the ticket has spent, and false when it has no limit (a budget of
// 0) or is a pull request.
func (t TicketRow) Share() (float64, bool) {
	if t.Pull || t.BudgetUSD <= 0 {
		return 0, false
	}
	return t.SpendUSD / t.BudgetUSD, true
}

// OverBudget tells whether the ticket has a limit and has spent at least its budget.
func (t TicketRow) OverBudget() bool {
	share, ok := t.Share()
	return ok && share >= 1
}

// State is "open" or "closed".
func (t TicketRow) State() string {
	if t.Open {
		return "open"
	}
	return "closed"
}

// Ref names the ticket, or the pull request: #12, or PR #14.
func (t TicketRow) Ref() string {
	if t.Pull {
		return fmt.Sprintf("PR #%d", t.Number)
	}
	return fmt.Sprintf("#%d", t.Number)
}

// BudgetText is the budget in Markdown: "$5.00", "no limit", or "none" for a pull request; today's
// budget, shown when the one of the time is unknown, is marked "$20.00 (today's)".
func (t TicketRow) BudgetText() string {
	text := fmt.Sprintf("$%.2f", t.BudgetUSD)
	switch {
	case t.Pull:
		return "none"
	case t.BudgetUSD <= 0:
		text = "no limit"
	}
	if t.BudgetToday {
		text += " (today's)"
	}
	return text
}

// ShareText is the share used in Markdown: "25%", "no limit", or "—" for a pull request.
func (t TicketRow) ShareText() string {
	if t.Pull {
		return "—"
	}
	share, ok := t.Share()
	if !ok {
		return "no limit"
	}
	return fmt.Sprintf("%.0f%%", 100*share)
}

// Total adds up runs.
type Total struct {
	Key                    string
	Runs, Failed, Deferred int
	usage.Usage
	// DurationS and RunsWithoutDuration are as on TicketRow, for the runs of the period; zero in the
	// totals by model, as a record has one duration for all its models.
	DurationS           float64
	RunsWithoutDuration int
	// Memory is that of the measured runs; zero in the totals by model too.
	Memory Memory
}

// Week is the ISO 8601 week of a time, in UTC: 2026-W51.
func Week(t time.Time) string {
	year, week := t.UTC().ISOWeek()
	return fmt.Sprintf("%04d-W%02d", year, week)
}

// Aggregate adds up the runs of the tickets: a row for each ticket with a run from from to to, and
// the totals of the runs in that period. A run with several models counts once under each of them. A
// record that continues a run (Run.Continues) adds its usage and its duration but is not another run. A
// run refused at the budget (Run.Refused) is no run: it counts only in Report.Refused, and places its
// ticket in the period, so that the ticket keeps its row (with 0 runs when it had no other).
func Aggregate(tickets []Ticket, from, to time.Time) Report {
	r := Report{From: from, To: to}
	agents, models, workflows, weeks := totals{}, totals{}, totals{}, totals{}
	for _, t := range tickets {
		row := TicketRow{Number: t.Number, Title: t.Title, Open: t.Open, Pull: t.Pull, OpenedAt: t.OpenedAt, ClosedAt: t.ClosedAt}
		row.BudgetUSD, row.BudgetToday = rowBudget(t)
		inPeriod := false
		for _, run := range t.Runs {
			if run.Refused {
				if !run.At.Before(from) && !run.At.After(to) {
					inPeriod = true
					if r.Refused == nil {
						r.Refused = map[string]int{}
					}
					r.Refused[rowKey(run.Agent)]++
				}
				continue
			}
			row.SpendUSD += run.Usage.CostUSD
			row.DurationS += run.DurationS
			row.Memory = row.Memory.with(run.Memory)
			if run.UnknownDuration {
				row.RunsWithoutDuration++
			}
			if !run.Continues {
				row.Runs++
				if run.Failed {
					row.Failed++
					row.FailedByCause = addClass(row.FailedByCause, causeKey(run), 1)
				}
				if run.Deferred {
					row.Deferred++
				}
			}
			if run.At.Before(from) || run.At.After(to) {
				continue
			}
			inPeriod = true
			agents.addWhole(run.Agent, run)
			workflows.addWhole(run.Workflow, run)
			weeks.addWhole(Week(run.At), run)
			for _, m := range run.Models {
				models.add(m.Model, run, m.Usage)
			}
		}
		if !inPeriod {
			continue
		}
		r.Tickets = append(r.Tickets, row)
		if row.Open && row.OverBudget() {
			r.OverBudget = append(r.OverBudget, row)
		}
	}
	sort.Slice(r.Tickets, func(i, j int) bool { return r.Tickets[i].Number < r.Tickets[j].Number })
	sort.Slice(r.OverBudget, func(i, j int) bool { return r.OverBudget[i].Number < r.OverBudget[j].Number })
	r.ByAgent, r.ByModel, r.ByWorkflow, r.ByWeek = agents.sorted(), models.sorted(), workflows.sorted(), weeks.sorted()
	r.Outcomes = outcomes(tickets, from, to)
	r.Problems = byText(tickets, from, to, func(run Run) []string { return run.Problems })
	r.UnstableChecks = byText(tickets, from, to, func(run Run) []string { return run.UnstableChecks })
	r.Findings = findings(tickets, from, to)
	return r
}

type totals map[string]Total

// rowKey is the key a row is counted under: key, or NotRecorded when it is empty.
func rowKey(key string) string {
	if key == "" {
		return NotRecorded
	}
	return key
}

// add counts run under key, with u, the run's usage or its share of one model.
func (ts totals) add(key string, run Run, u usage.Usage) {
	key = rowKey(key)
	t := ts[key]
	t.Key = key
	if !run.Continues {
		t.Runs++
		if run.Failed {
			t.Failed++
		}
		if run.Deferred {
			t.Deferred++
		}
	}
	t.Usage = t.Add(u)
	ts[key] = t
}

// addWhole counts run under key with its whole usage, its duration and its memory, which have no split by model.
func (ts totals) addWhole(key string, run Run) {
	ts.add(key, run, run.Usage)
	key = rowKey(key)
	t := ts[key]
	t.DurationS += run.DurationS
	t.Memory = t.Memory.with(run.Memory)
	if run.UnknownDuration {
		t.RunsWithoutDuration++
	}
	ts[key] = t
}

func (ts totals) sorted() []Total {
	out := make([]Total, 0, len(ts))
	for _, t := range ts {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}
