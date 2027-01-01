package stats

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// Signals reads the outcomes the engine recorded on a ticket, with the engine's own parsers and trust
// checks: `cmd/harness` fills it from the readers of the dispatch package, so that stats never
// imports it. A nil Signals reads no events.
type Signals interface {
	// HasEvent tells whether a comment of the bot holds an outcome record, on a ticket that may have
	// had no run: Collect then reads that ticket too.
	HasEvent(body string) bool
	// Events reads the outcome events of ticket is (as Collect listed it: its description gives its
	// size, for the budget raises) from what Collect read of its whole life.
	Events(ctx context.Context, is forge.Issue, items Items) ([]Event, error)
	// Findings reads the blocking findings of a review on one of the ticket's pull requests, one
	// EventFinding each, in the review's order; one without a class and a detail (Event.Finding) for a
	// review that requested changes with no finding that can be read; none for a review the reviewer did
	// not write or that approved.
	Findings(ticket int64, review forge.Review) ([]Event, error)
	// Reviewer names the agent whose runs the reviewer breakdown counts (Outcomes.Reviewer).
	Reviewer() string
}

// Items is what Collect read of a ticket over its whole life: its own comments, where the engine
// records most outcomes, and the conversations and line comments of its pull requests, where it
// replies to the commands written there. For a pull request linked to no ticket, Comments is empty and
// PullComments and Lines are its own.
type Items struct {
	Comments     []forge.Comment
	PullComments []forge.Comment
	Lines        []forge.LineComment
}

// EventKind is the kind of an outcome event.
type EventKind string

const (
	// EventQuestion is a question round: Count is its questions, and OK whether a plain `ok` answered it.
	EventQuestion EventKind = "question"
	// EventBudgetRaise is a `--budget` the budget check accepts: USD is the ticket's new budget.
	// Aggregate measures what it added against the budget in force before it.
	EventBudgetRaise EventKind = "budget_raise"
	// EventReviewChanges, EventReviewApprove and EventReviewStop are the reviewer's review rounds,
	// approvals and stops at the review round cap.
	EventReviewChanges EventKind = "review_changes"
	EventReviewApprove EventKind = "review_approve"
	EventReviewStop    EventKind = "review_stop"
	// EventReviewGrant is a `--rounds` grant that counts: Count is the rounds it added.
	EventReviewGrant EventKind = "review_grant"
	// EventReviewRestart is a fix round a person opened.
	EventReviewRestart EventKind = "review_restart"
	// EventFinding is a blocking finding of a review the reviewer posted: Class is its class, "" when
	// it has none that can be read.
	EventFinding EventKind = "finding"
	// EventCommand is a person's command the engine answered: Verb is its verb, and Refused whether the
	// engine refused it.
	EventCommand EventKind = "command"
)

// NoAgent is the agent row of the events that belong to the ticket, not to an agent: budget raises
// and commands.
const NoAgent = "(no agent)"

// Event is one outcome the engine recorded on a ticket.
type Event struct {
	Kind    EventKind
	Agent   string
	At      time.Time
	Count   int
	OK      bool
	USD     float64
	Class   string
	Verb    string
	Refused bool
	// Engine is the engine version the footer of a finding's review names, "" without one: a finding
	// without a class counts under NotRecorded or OlderEngine by it.
	Engine string
	// Finding is what a finding says; nil when no finding could be read in a review that requested
	// changes. Place is the finding's review: its pull request, and its link when the platform gives one.
	Finding *FindingDetail
	Place   Place
	// added is what a budget raise added to the budget in force before it, and noAmount is set when
	// that budget is unknown; outcomes sets both (measureRaise).
	added    float64
	noAmount bool
}

// Outcome adds up the outcome events, and the runs refused at the budget, of an agent, a week or the
// whole period.
type Outcome struct {
	Key string
	// QuestionRounds are the question rounds, Questions the questions in them, and OKRounds the rounds a
	// plain `ok` answered.
	QuestionRounds, Questions, OKRounds int
	// BudgetRaises are the accepted `--budget` raises, and BudgetAddedUSD the dollars they added to the
	// budget in force before each; BudgetRaisesWithoutAmount counts the raises among them whose earlier
	// budget is unknown, which add nothing to BudgetAddedUSD.
	BudgetRaises              int
	BudgetAddedUSD            float64
	BudgetRaisesWithoutAmount int
	// BudgetRefused are the runs refused at the ticket's budget.
	BudgetRefused int
	// The reviewer's review rounds, approvals and stops at the cap, the `--rounds` grants and the rounds
	// they added, and the fix rounds a person opened.
	ReviewRounds, Approvals, ReviewStops, Grants, GrantedRounds, Restarts int
	// ReviewedTickets are the tickets with at least one review round.
	ReviewedTickets int
	// Findings are the blocking findings of the reviewer's reviews, and ByClass the same by class: a
	// finding without a readable class counts under NotRecorded when its review's engine records
	// classes (RecordsOutcomes), else under OlderEngine.
	Findings int
	ByClass  map[string]int
	// FailedRuns are the failed runs, each counted once, and FailedByCause the same runs by cause
	// (usage.Causes); they add up to FailedRuns. A run whose cause cannot be read counts under
	// NeverReported when the sweep reported it, else under NotRecorded when its engine records causes,
	// else under OlderEngine.
	FailedRuns    int
	FailedByCause map[string]int
	// CommandsByVerb are the commands the engine answered, by verb, and RefusedByVerb the ones it
	// refused among them; CommandTickets are the tickets with at least one command.
	CommandsByVerb, RefusedByVerb map[string]int
	CommandTickets                int
}

// Commands are the commands the engine answered, of every verb.
func (o Outcome) Commands() int { return total(o.CommandsByVerb) }

// RefusedCommands are the commands the engine refused, of every verb.
func (o Outcome) RefusedCommands() int { return total(o.RefusedByVerb) }

func total(by map[string]int) int {
	n := 0
	for _, v := range by {
		n += v
	}
	return n
}

// causeKeys are the keys of FailedByCause, here and on TicketRow, in the order they are shown: the
// causes, NotRecorded, the keys of a cause no record tells (missingCauseKeys), then the causes added since
// (lateCauseKeys).
func causeKeys() []string { return slices.Concat(firstCauseKeys(), missingCauseKeys, lateCauseKeys) }

// firstCauseKeys are the keys of FailedByCause before missingCauseKeys: the causes but
// lateCauseKeys, then NotRecorded.
func firstCauseKeys() []string {
	out := make([]string, 0, len(usage.Causes)+1)
	for _, c := range usage.Causes {
		if !slices.Contains(lateCauseKeys, string(c)) {
			out = append(out, string(c))
		}
	}
	return append(out, NotRecorded)
}

// missingCauseKeys are the keys of FailedByCause added after the CSV's command columns, in their
// order, so that the columns before them keep their positions.
var missingCauseKeys = []string{OlderEngine, NeverReported}

// lateCauseKeys are the causes added after the CSV had its other columns, which they follow in the order
// they were added (#816, #813), so that no earlier column moves.
var lateCauseKeys = []string{string(usage.CauseMemory), string(usage.CauseStalled)}

// causeKey is the key a failed run counts under in FailedByCause.
func causeKey(run Run) string {
	switch {
	case usage.KnownCause(run.Cause):
		return string(run.Cause)
	case run.NeverReported:
		return NeverReported
	}
	return missingKey(run.Engine)
}

// causesJSON is the failed runs by cause with every key of causeKeys, 0 included.
func causesJSON(by map[string]int) map[string]int {
	out := make(map[string]int, len(usage.Causes)+3)
	for _, k := range causeKeys() {
		out[k] = by[k]
	}
	return out
}

// causeColumns are the CSV columns of the given cause keys: failed_turn_limit, or failed_not_recorded
// for "(not recorded)".
func causeColumns(keys []string) []string {
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, "failed_"+strings.ReplaceAll(strings.Trim(k, "()"), " ", "_"))
	}
	return out
}

// causeCounts are the CSV cells of the given cause keys, in the order of causeColumns.
func causeCounts(by map[string]int, keys []string) []string {
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, strconv.Itoa(by[k]))
	}
	return out
}

// causeCell is FailedByCause as a compact cell, "3 turn_limit · 1 checks", or "–" when no run failed.
func (o Outcome) causeCell() string {
	var parts []string
	for _, k := range causeKeys() {
		if n := o.FailedByCause[k]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, k))
		}
	}
	if len(parts) == 0 {
		return "–"
	}
	return strings.Join(parts, " · ")
}

// Outcomes is the outcome table: a row per agent and per week with an event, and the total; and the
// breakdown of the reviewer's runs.
type Outcomes struct {
	ByAgent, ByWeek []Outcome
	Total           Outcome
	// Reviewer is the breakdown of the reviewer's runs of the period; its Agent is empty when the
	// tickets were read without signals: there is no breakdown then.
	Reviewer ReviewerRuns
}

// maxReviewerTickets is the most tickets the reviewer breakdown lists.
const maxReviewerTickets = 10

// ReviewerRuns sets the reviewer's runs of the period against the reviews recorded in it: a run that
// did its job and recorded no review shows as a ticket with more runs than reviews.
type ReviewerRuns struct {
	// Agent is the reviewer's name (Signals.Reviewer); empty means no breakdown.
	Agent string
	// OK, Failed and Deferred are the reviewer's runs of the period that did their job, failed and
	// were deferred, each run once (a resumed segment is not another run) and refusals left out.
	OK, Failed, Deferred int
	// Reviews are the reviews recorded in the period: review rounds plus approvals.
	Reviews int
	// Tickets are the tickets where the runs that did their job outnumber the reviews, at most
	// maxReviewerTickets, largest difference first, then by number; More counts the others.
	Tickets []ReviewerGap
	More    int
}

// ReviewerGap is a ticket where the reviewer's runs that did their job outnumber the reviews.
type ReviewerGap struct {
	Number int64
	// Pull is set for a pull request linked to no ticket.
	Pull bool
	// Extra is the runs that did their job minus the reviews, in the period.
	Extra int
}

// Ref names the ticket, or the pull request: #12, or PR #14.
func (g ReviewerGap) Ref() string {
	return TicketRow{Number: g.Number, Pull: g.Pull}.Ref()
}

// Text is the breakdown as one Markdown sentence, each listed ticket written by link; "" without a
// breakdown.
func (r ReviewerRuns) Text(link func(ReviewerGap) string) string {
	if r.Agent == "" {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "**Reviewer runs** (`%s`): ", r.Agent)
	reviews := fmt.Sprintf("%d reviews recorded (review rounds plus approvals).", r.Reviews)
	if r.Reviews == 1 {
		reviews = "1 review recorded (review rounds plus approvals)."
	}
	if r.OK+r.Failed+r.Deferred == 0 {
		b.WriteString("none in this period; " + reviews)
		return b.String()
	}
	fmt.Fprintf(&b, "%d did their job, %d failed, %d deferred; %s", r.OK, r.Failed, r.Deferred, reviews)
	if len(r.Tickets) == 0 {
		b.WriteString(" No ticket has more runs that did their job than reviews.")
		return b.String()
	}
	parts := make([]string, 0, len(r.Tickets)+1)
	for _, g := range r.Tickets {
		parts = append(parts, fmt.Sprintf("%s (+%d)", link(g), g.Extra))
	}
	if r.More > 0 {
		parts = append(parts, fmt.Sprintf("and %d more", r.More))
	}
	fmt.Fprintf(&b, " More runs that did their job than reviews on: %s.", strings.Join(parts, ", "))
	return b.String()
}

// NameReviewer names the reviewer of the breakdown from signals, so a period in which no ticket was
// read still gets one ("none in this period"). Nil signals leave it unnamed: there is no breakdown
// then. Call it on the Report of tickets read with the same signals (CollectWith).
func (o *Outcomes) NameReviewer(signals Signals) {
	if signals == nil || o.Reviewer.Agent != "" {
		return
	}
	o.Reviewer.Agent = signals.Reviewer()
}

// reviewerRuns is the breakdown of the reviewer's runs of the period, matched with the reviews per
// ticket by count; empty without a reviewer's name.
func reviewerRuns(tickets []Ticket, from, to time.Time) ReviewerRuns {
	var out ReviewerRuns
	in := func(at time.Time) bool { return !at.Before(from) && !at.After(to) }
	var gaps []ReviewerGap
	for _, t := range tickets {
		if t.Reviewer == "" {
			continue
		}
		out.Agent = t.Reviewer
		ok, reviews := 0, 0
		for _, run := range t.Runs {
			if run.Agent != t.Reviewer || run.Continues || run.Refused || !in(run.At) {
				continue
			}
			switch {
			case run.Deferred:
				out.Deferred++
			case run.Failed:
				out.Failed++
			default:
				ok++
			}
		}
		for _, e := range t.Events {
			if (e.Kind == EventReviewChanges || e.Kind == EventReviewApprove) && in(e.At) {
				reviews++
			}
		}
		out.OK += ok
		out.Reviews += reviews
		if ok > reviews {
			gaps = append(gaps, ReviewerGap{Number: t.Number, Pull: t.Pull, Extra: ok - reviews})
		}
	}
	sort.Slice(gaps, func(i, j int) bool {
		if gaps[i].Extra != gaps[j].Extra {
			return gaps[i].Extra > gaps[j].Extra
		}
		return gaps[i].Number < gaps[j].Number
	})
	if len(gaps) > maxReviewerTickets {
		out.More = len(gaps) - maxReviewerTickets
		gaps = gaps[:maxReviewerTickets]
	}
	out.Tickets = gaps
	return out
}

// reviewerRunsJSON is the reviewer breakdown in JSON.
type reviewerRunsJSON struct {
	Agent    string            `json:"agent"`
	OK       int               `json:"ok"`
	Failed   int               `json:"failed"`
	Deferred int               `json:"deferred"`
	Reviews  int               `json:"reviews"`
	Tickets  []reviewerGapJSON `json:"tickets"`
	More     int               `json:"more_tickets"`
}

type reviewerGapJSON struct {
	Number int64  `json:"number"`
	Kind   string `json:"kind"`
	Extra  int    `json:"extra_runs"`
}

func (r ReviewerRuns) json() *reviewerRunsJSON {
	if r.Agent == "" {
		return nil
	}
	out := &reviewerRunsJSON{Agent: r.Agent, OK: r.OK, Failed: r.Failed, Deferred: r.Deferred, Reviews: r.Reviews, Tickets: []reviewerGapJSON{}, More: r.More}
	for _, g := range r.Tickets {
		kind := "ticket"
		if g.Pull {
			kind = "pull"
		}
		out.Tickets = append(out.Tickets, reviewerGapJSON{Number: g.Number, Kind: kind, Extra: g.Extra})
	}
	return out
}

// Empty tells whether no event happened in the period.
func (o Outcomes) Empty() bool { return len(o.ByAgent) == 0 }

// outcomes adds up the events and the refused runs of the tickets in the period.
func outcomes(tickets []Ticket, from, to time.Time) Outcomes {
	agents, weeks := outcomeRows{}, outcomeRows{}
	total := outcomeRows{}
	for _, t := range tickets {
		var known []knownBudget
		for i, e := range t.Events {
			if e.At.Before(from) || e.At.After(to) {
				continue
			}
			if e.Kind == EventBudgetRaise {
				if known == nil {
					known = knownBudgets(t)
				}
				e = measureRaise(known, e, i)
			}
			agent := e.Agent
			if agent == "" {
				agent = NotRecorded
			}
			agents.add(agent, t.Number, e)
			weeks.add(Week(e.At), t.Number, e)
			total.add("", t.Number, e)
		}
		for _, run := range t.Runs {
			if run.Continues || (!run.Failed && !run.Refused) || run.At.Before(from) || run.At.After(to) {
				continue
			}
			for key, rows := range map[string]outcomeRows{run.Agent: agents, Week(run.At): weeks, "": total} {
				if run.Refused { // a refusal is not a failed run: it has a count of its own
					rows.add(key, t.Number, Event{Kind: eventRefused, Agent: run.Agent})
				} else {
					rows.failed(key, causeKey(run))
				}
			}
		}
	}
	out := Outcomes{ByAgent: agents.sorted(), ByWeek: weeks.sorted()}
	if rows := total.sorted(); len(rows) > 0 {
		out.Total = rows[0]
	}
	out.Total.Key = "Total"
	out.Reviewer = reviewerRuns(tickets, from, to)
	return out
}

// eventRefused counts a run refused at the budget; it is never an event a Signals returns.
const eventRefused EventKind = "budget_refused"

type outcomeRow struct {
	Outcome
	reviewed, commanded map[int64]bool
}

type outcomeRows map[string]*outcomeRow

func (rs outcomeRows) row(key string) *outcomeRow {
	r := rs[key]
	if r == nil {
		r = &outcomeRow{Outcome: Outcome{Key: key}, reviewed: map[int64]bool{}, commanded: map[int64]bool{}}
		rs[key] = r
	}
	return r
}

// failed counts a failed run under the key of its cause (causeKey).
func (rs outcomeRows) failed(key, cause string) {
	o := &rs.row(key).Outcome
	o.FailedRuns++
	if o.FailedByCause == nil {
		o.FailedByCause = map[string]int{}
	}
	o.FailedByCause[cause]++
}

func (rs outcomeRows) add(key string, ticket int64, e Event) {
	r := rs.row(key)
	o := &r.Outcome
	switch e.Kind {
	case EventQuestion:
		o.QuestionRounds++
		o.Questions += e.Count
		if e.OK {
			o.OKRounds++
		}
	case EventBudgetRaise:
		o.BudgetRaises++
		if e.noAmount {
			o.BudgetRaisesWithoutAmount++
		} else {
			o.BudgetAddedUSD += e.added
		}
	case eventRefused:
		o.BudgetRefused++
	case EventReviewChanges:
		o.ReviewRounds++
		if !r.reviewed[ticket] {
			r.reviewed[ticket] = true
			o.ReviewedTickets++
		}
	case EventReviewApprove:
		o.Approvals++
	case EventReviewStop:
		o.ReviewStops++
	case EventReviewGrant:
		o.Grants++
		o.GrantedRounds += e.Count
	case EventReviewRestart:
		o.Restarts++
	case EventFinding:
		o.Findings++
		o.ByClass = addClass(o.ByClass, classKey(e), 1)
	case EventCommand:
		o.CommandsByVerb = addClass(o.CommandsByVerb, e.Verb, 1)
		if e.Refused {
			o.RefusedByVerb = addClass(o.RefusedByVerb, e.Verb, 1)
		}
		if !r.commanded[ticket] {
			r.commanded[ticket] = true
			o.CommandTickets++
		}
	}
}

// sumCounts is the sum of two counts by key, nil when both are empty.
func sumCounts(a, b map[string]int) map[string]int {
	if len(a)+len(b) == 0 {
		return nil
	}
	out := make(map[string]int, len(a)+len(b))
	for k, n := range a {
		out[k] += n
	}
	for k, n := range b {
		out[k] += n
	}
	return out
}

// countsCell is counts by key as one compact cell, `2 retry · 1 approve` sorted by key, or "–".
func countsCell(by map[string]int) string {
	var parts []string
	for _, k := range classes(by) {
		parts = append(parts, fmt.Sprintf("%d %s", by[k], k))
	}
	if len(parts) == 0 {
		return "–"
	}
	return strings.Join(parts, " · ")
}

// countPairs is counts by key as one CSV cell, `approve=1;retry=2`, sorted by key.
func countPairs(by map[string]int) string {
	var parts []string
	for _, k := range classes(by) {
		parts = append(parts, k+"="+strconv.Itoa(by[k]))
	}
	return strings.Join(parts, ";")
}

// countsJSON is counts by key as a JSON object, empty without any.
func countsJSON(by map[string]int) map[string]int {
	out := make(map[string]int, len(by))
	for k, n := range by {
		out[k] = n
	}
	return out
}

// addClass adds n findings of class to by, which it makes when nil.
func addClass(by map[string]int, class string, n int) map[string]int {
	if by == nil {
		by = map[string]int{}
	}
	by[class] += n
	return by
}

// classes are the classes of by, sorted.
func classes(by map[string]int) []string {
	out := make([]string, 0, len(by))
	for c := range by {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// ClassCell is the findings by class as one compact cell, `2 bug · 1 test`, or "" without any.
func (o Outcome) ClassCell() string {
	var parts []string
	for _, c := range classes(o.ByClass) {
		parts = append(parts, fmt.Sprintf("%d %s", o.ByClass[c], c))
	}
	return strings.Join(parts, " · ")
}

func (rs outcomeRows) sorted() []Outcome {
	out := make([]Outcome, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.Outcome)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// Add returns the sum of o and p, keyed as o; the reviewed tickets of different repositories add up.
func (o Outcome) Add(p Outcome) Outcome {
	o.QuestionRounds += p.QuestionRounds
	o.Questions += p.Questions
	o.OKRounds += p.OKRounds
	o.BudgetRaises += p.BudgetRaises
	o.BudgetAddedUSD += p.BudgetAddedUSD
	o.BudgetRaisesWithoutAmount += p.BudgetRaisesWithoutAmount
	o.BudgetRefused += p.BudgetRefused
	o.ReviewRounds += p.ReviewRounds
	o.Approvals += p.Approvals
	o.ReviewStops += p.ReviewStops
	o.Grants += p.Grants
	o.GrantedRounds += p.GrantedRounds
	o.Restarts += p.Restarts
	o.ReviewedTickets += p.ReviewedTickets
	o.FailedRuns += p.FailedRuns
	if len(p.FailedByCause) > 0 {
		sum := make(map[string]int, len(o.FailedByCause)+len(p.FailedByCause))
		for k, n := range o.FailedByCause {
			sum[k] += n
		}
		for k, n := range p.FailedByCause {
			sum[k] += n
		}
		o.FailedByCause = sum
	}
	o.Findings += p.Findings
	by := map[string]int{}
	for c, n := range o.ByClass {
		by[c] += n
	}
	for c, n := range p.ByClass {
		by[c] += n
	}
	o.ByClass = nil
	if len(by) > 0 {
		o.ByClass = by
	}
	o.CommandsByVerb = sumCounts(o.CommandsByVerb, p.CommandsByVerb)
	o.RefusedByVerb = sumCounts(o.RefusedByVerb, p.RefusedByVerb)
	o.CommandTickets += p.CommandTickets
	return o
}

// Measure is one outcome count: its name and its value, as Markdown.
type Measure struct{ Name, Value string }

// Measures are the outcome counts, in the order every table shows them: a column each in `harness
// stats` (OutcomeColumns, Cells), a row each in the digest.
func (o Outcome) Measures() []Measure {
	n := strconv.Itoa
	return []Measure{
		{"Question rounds", n(o.QuestionRounds)},
		{"Questions", n(o.Questions)},
		{"`ok` rounds", n(o.OKRounds)},
		{"Budget raises", n(o.BudgetRaises)},
		{"Added", o.addedCell()},
		{"Refused at budget", n(o.BudgetRefused)},
		{"Review rounds", n(o.ReviewRounds)},
		{"Approvals", n(o.Approvals)},
		{"Stops at cap", n(o.ReviewStops)},
		{"Grants", n(o.Grants)},
		{"Granted rounds", n(o.GrantedRounds)},
		{"Fix rounds", n(o.Restarts)},
		{"Reviewed tickets", n(o.ReviewedTickets)},
		{"Blocking findings", n(o.Findings)},
		{"By class", o.ClassCell()},
		{"Failed runs", n(o.FailedRuns)},
		{"Failed by cause", o.causeCell()},
		{"Commands", n(o.Commands())},
		{"Commands by verb", countsCell(o.CommandsByVerb)},
		{"Refused commands", n(o.RefusedCommands())},
		{"Refused by verb", countsCell(o.RefusedByVerb)},
		{"Tickets with a command", n(o.CommandTickets)},
	}
}

// OutcomeColumns are the headers of the outcome counts, in the order of Cells.
var OutcomeColumns = joinMeasures(Outcome{}, func(m Measure) string { return m.Name })

// Cells are the outcome counts as Markdown cells, in the order of OutcomeColumns.
func (o Outcome) Cells() string {
	return joinMeasures(o, func(m Measure) string { return m.Value })
}

// joinMeasures is one part of each measure of o, as the cells of a Markdown row.
func joinMeasures(o Outcome, part func(Measure) string) string {
	var cells []string
	for _, m := range o.Measures() {
		cells = append(cells, part(m))
	}
	return strings.Join(cells, " | ")
}

// addedCell is the "Added" cell: "~$12.00", with "(2 without amount)" when raises have no amount.
func (o Outcome) addedCell() string {
	cell := fmt.Sprintf("~$%.2f", o.BudgetAddedUSD)
	if o.BudgetRaisesWithoutAmount > 0 {
		cell += fmt.Sprintf(" (%d without amount)", o.BudgetRaisesWithoutAmount)
	}
	return cell
}

// outcomeJSON is an outcome row in JSON; the CSV columns follow its fields.
type outcomeJSON struct {
	Key             string  `json:"key"`
	QuestionRounds  int     `json:"question_rounds"`
	Questions       int     `json:"questions"`
	OKRounds        int     `json:"ok_rounds"`
	BudgetRaises    int     `json:"budget_raises"`
	BudgetAddedUSD  float64 `json:"budget_added_usd"`
	BudgetRefused   int     `json:"budget_refused"`
	ReviewRounds    int     `json:"review_rounds"`
	Approvals       int     `json:"approvals"`
	ReviewStops     int     `json:"review_stops"`
	Grants          int     `json:"grants"`
	GrantedRounds   int     `json:"granted_rounds"`
	Restarts        int     `json:"fix_rounds"`
	ReviewedTickets int     `json:"reviewed_tickets"`
	// Findings and FindingsByClass are the reviewer's blocking findings, and by class (an object, empty
	// without any finding).
	Findings        int            `json:"blocking_findings"`
	FindingsByClass map[string]int `json:"findings_by_class"`
	FailedRuns      int            `json:"failed_runs"`
	// FailedByCause holds every cause, with 0 for a cause no run failed with.
	FailedByCause map[string]int `json:"failed_by_cause"`
	// Commands are the commands the engine answered, by verb, and refused by verb (objects, empty without
	// any); CommandTickets are the tickets with a command.
	Commands       int            `json:"commands"`
	CommandsByVerb map[string]int `json:"commands_by_verb"`
	Refused        int            `json:"refused_commands"`
	RefusedByVerb  map[string]int `json:"refused_by_verb"`
	CommandTickets int            `json:"command_tickets"`
	// BudgetRaisesWithoutAmount counts the raises whose earlier budget is unknown.
	BudgetRaisesWithoutAmount int `json:"budget_raises_without_amount"`
}

func (o Outcome) json() outcomeJSON {
	by := map[string]int{}
	for c, n := range o.ByClass {
		by[c] = n
	}
	return outcomeJSON{Key: o.Key, QuestionRounds: o.QuestionRounds, Questions: o.Questions, OKRounds: o.OKRounds,
		BudgetRaises: o.BudgetRaises, BudgetAddedUSD: o.BudgetAddedUSD, BudgetRefused: o.BudgetRefused,
		ReviewRounds: o.ReviewRounds, Approvals: o.Approvals, ReviewStops: o.ReviewStops, Grants: o.Grants,
		GrantedRounds: o.GrantedRounds, Restarts: o.Restarts, ReviewedTickets: o.ReviewedTickets,
		Findings: o.Findings, FindingsByClass: by, FailedRuns: o.FailedRuns, FailedByCause: causesJSON(o.FailedByCause),
		Commands: o.Commands(), CommandsByVerb: countsJSON(o.CommandsByVerb), Refused: o.RefusedCommands(), RefusedByVerb: countsJSON(o.RefusedByVerb),
		CommandTickets: o.CommandTickets, BudgetRaisesWithoutAmount: o.BudgetRaisesWithoutAmount}
}

// classPairs is the findings by class as one CSV cell, `bug=2;test=1`, sorted by class.
func (o Outcome) classPairs() string {
	var parts []string
	for _, c := range classes(o.ByClass) {
		parts = append(parts, c+"="+strconv.Itoa(o.ByClass[c]))
	}
	return strings.Join(parts, ";")
}

// outcomesJSON is the outcome table in JSON.
type outcomesJSON struct {
	ByAgent []outcomeJSON `json:"by_agent"`
	ByWeek  []outcomeJSON `json:"by_week"`
	Total   outcomeJSON   `json:"total"`
	// ReviewerRuns is the reviewer breakdown, absent without one.
	ReviewerRuns *reviewerRunsJSON `json:"reviewer_runs,omitempty"`
}

func (o Outcomes) json() *outcomesJSON {
	out := &outcomesJSON{ByAgent: []outcomeJSON{}, ByWeek: []outcomeJSON{}, Total: o.Total.json(), ReviewerRuns: o.Reviewer.json()}
	for _, r := range o.ByAgent {
		out.ByAgent = append(out.ByAgent, r.json())
	}
	for _, r := range o.ByWeek {
		out.ByWeek = append(out.ByWeek, r.json())
	}
	return out
}

// csv is the outcome table as CSV rows: outcome_by_agent, outcome_by_week, then outcome_total.
func (o Outcomes) csv() [][]string {
	header := []string{"table", "key", "question_rounds", "questions", "ok_rounds", "budget_raises", "budget_added_usd", "budget_refused",
		"review_rounds", "approvals", "review_stops", "grants", "granted_rounds", "fix_rounds", "reviewed_tickets", "blocking_findings", "findings_by_class",
		"failed_runs"}
	header = append(header, causeColumns(firstCauseKeys())...)
	header = append(header, "commands", "commands_by_verb", "refused_commands", "refused_by_verb", "command_tickets")
	// Appended after the last column, so that the columns before keep their positions.
	header = append(header, causeColumns(missingCauseKeys)...)
	header = append(header, "budget_raises_without_amount")
	header = append(header, causeColumns(lateCauseKeys)...)
	out := [][]string{header}
	row := func(table string, r Outcome) []string {
		n := strconv.Itoa
		cells := []string{table, r.Key, n(r.QuestionRounds), n(r.Questions), n(r.OKRounds), n(r.BudgetRaises), number(r.BudgetAddedUSD), n(r.BudgetRefused),
			n(r.ReviewRounds), n(r.Approvals), n(r.ReviewStops), n(r.Grants), n(r.GrantedRounds), n(r.Restarts), n(r.ReviewedTickets),
			n(r.Findings), r.classPairs(), n(r.FailedRuns)}
		cells = append(cells, causeCounts(r.FailedByCause, firstCauseKeys())...)
		cells = append(cells, n(r.Commands()), countPairs(r.CommandsByVerb), n(r.RefusedCommands()), countPairs(r.RefusedByVerb), n(r.CommandTickets))
		cells = append(cells, causeCounts(r.FailedByCause, missingCauseKeys)...)
		cells = append(cells, n(r.BudgetRaisesWithoutAmount))
		return append(cells, causeCounts(r.FailedByCause, lateCauseKeys)...)
	}
	for _, r := range o.ByAgent {
		out = append(out, row("outcome_by_agent", r))
	}
	for _, r := range o.ByWeek {
		out = append(out, row("outcome_by_week", r))
	}
	return append(out, row("outcome_total", o.Total))
}

// markdown writes the outcome table: the agent rows, the week rows, then the total.
func (o Outcomes) markdown(b *strings.Builder) {
	b.WriteString("\n## Outcomes\n\nWhat the engine recorded on the tickets in the period: question rounds and the ones a plain `ok` answered, budget raises and runs refused at the budget, the review count, the blocking findings of the reviewer's reviews by class, the failed runs by cause, and the commands the engine answered and refused, by verb. A ticket counts as reviewed when it had a review round. See `docs/usage.md` for each source.\n\n")
	if o.Empty() {
		b.WriteString("No outcome in this period.\n")
	} else {
		fmt.Fprintf(b, "| Row | %s |\n|---|%s\n", OutcomeColumns, strings.Repeat("---|", strings.Count(OutcomeColumns, "|")+1))
		for _, r := range o.ByAgent {
			fmt.Fprintf(b, "| agent %s | %s |\n", cell(r.Key), r.Cells())
		}
		for _, r := range o.ByWeek {
			fmt.Fprintf(b, "| week %s | %s |\n", r.Key, r.Cells())
		}
		fmt.Fprintf(b, "| **Total** | %s |\n", o.Total.Cells())
	}
	if line := o.Reviewer.Text(ReviewerGap.Ref); line != "" {
		b.WriteString("\n" + line + "\n")
	}
}
