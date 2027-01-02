package dispatch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/memwatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// runUsage is what a run's usage record says beyond the agent's figures: which run it is, the
// ticket it was for, and, for a failed run, why it failed (resumeGate.causeOf).
type runUsage struct {
	id       string
	ticket   int64
	workflow workflow.Ref
	cause    usage.Cause
	// sizing is the ticket's size of a state run (stateRun.sizing); zero for any other run.
	sizing sizing
	// budget is the ticket's budget the budget check settled at the run's start (0: no limit), nil
	// for a run whose start no budget check settles; segBudgets holds, per resumed segment in run
	// order, the budget found again at its turn-limit resume, nil (or missing) for the start's budget.
	budget     *float64
	segBudgets []*float64
	// memory are the memory figures of the whole run, for its own record; zero when it was not measured.
	memory memwatch.Figures
	// unstable are the commands of the run's unstable checks, for its own record.
	unstable []string
}

// segmentBudget is the budget of the record of resumed segment i (from 0).
func (u runUsage) segmentBudget(i int) *float64 {
	if i < len(u.segBudgets) && u.segBudgets[i] != nil {
		return u.segBudgets[i]
	}
	return u.budget
}

// measuredBy returns u with the memory figures and the unstable checks of the run of gate g.
func (u runUsage) measuredBy(g *resumeGate) runUsage {
	u.memory = g.figures()
	u.unstable = g.checkNotes().unstableCommands()
	return u
}

// failedWith returns u with the cause and what measuredBy reads of the run of gate g, which failed with err.
func (u runUsage) failedWith(g *resumeGate, err error) runUsage {
	u = u.measuredBy(g)
	u.cause = g.causeOf(err)
	return u
}

// runID names a run: the CI run that did it and the "⏳" comment it claimed, which only one job
// holds. Every comment of the run carries it; another run has another claim. A claim in a line thread
// is in a sequence of its own, so its id is marked.
func (s *Service) runID(claim int64, line bool) string {
	ci := s.RunID
	if ci == "" {
		ci = "local"
	}
	kind := "c"
	if line {
		kind = "l"
	}
	return ci + "-" + kind + strconv.FormatInt(claim, 10)
}

// closing ends a run's comment, review or reply: the human footer, then the usage record.
func (s *Service) closing(u runUsage, a agent.Agent, r agent.Result, o usage.Outcome) string {
	return s.closingUntil(u, a, r, o, time.Time{})
}

// closingUntil is closing for a run that resumes once the usage limit resets at until; the zero time
// for any other run. Only a run that resumes records it (TD-3). Every record of the run carries the
// outcome and the reset time; a deferred run has no cause. A run with the cause memory says so in a
// paragraph before the footer, here only, so that every report does (#816).
func (s *Service) closingUntil(u runUsage, a agent.Agent, r agent.Result, o usage.Outcome, until time.Time) string {
	recs := s.records(u, a, r, o)
	lines := make([]string, 0, len(recs))
	for _, rec := range recs {
		rec.DeferredUntil = until
		if !until.IsZero() {
			rec.Cause = ""
		}
		lines = append(lines, usage.Format(rec))
	}
	short := ""
	if until.IsZero() && recs[0].Cause == usage.CauseMemory {
		short = memorySentence(a.Name, u.memory) + "\n\n"
	}
	return short + footerNoted(a, r, s.RunURL, u.sizing.note()) + "\n" + strings.Join(lines, "\n")
}

// records are the usage records of a run of agent a that used r, in run order: the run's own, under
// its id, with what r's totals have beyond its resumed segments, then one per segment, under
// "<id>-r<n>", with that segment's figures and its resume kind (TD-4).
func (s *Service) records(u runUsage, a agent.Agent, r agent.Result, o usage.Outcome) []usage.Record {
	base := r
	for _, seg := range r.Segments {
		base = without(base, seg)
	}
	out := []usage.Record{s.record(u, a, base, o)}
	out[0].Problems = r.Problems // the run's own record only, on any outcome (FR-5)
	out[0].UnstableChecks = u.unstable
	recordMemory(&out[0], u.memory)
	for i, seg := range r.Segments {
		su := u
		su.id = u.id + "-r" + strconv.Itoa(i+1)
		su.budget = u.segmentBudget(i)
		rec := s.record(su, a, seg, o)
		rec.Resume = string(seg.Resume)
		out = append(out, rec)
	}
	return out
}

// without returns r's figures beyond seg's: turns, duration, tokens, cost and the usage of each model,
// each clamped at 0.
func without(r, seg agent.Result) agent.Result {
	rest := totalsOf(r).Over(totalsOf(seg))
	out := agent.Result{
		Turns: max(r.Turns-seg.Turns, 0), Duration: max(r.Duration-seg.Duration, 0),
		InputTokens: rest.InputTokens, OutputTokens: rest.OutputTokens,
		CacheReadTokens: rest.CacheReadTokens, CacheWriteTokens: rest.CacheWriteTokens, CostUSD: rest.CostUSD,
	}
	for m, u := range r.ByModel {
		if out.ByModel == nil {
			out.ByModel = map[string]usage.Usage{}
		}
		out.ByModel[m] = u.Over(seg.ByModel[m])
	}
	return out
}

// totalsOf is a result's tokens and cost.
func totalsOf(r agent.Result) usage.Usage {
	return usage.Usage{InputTokens: r.InputTokens, OutputTokens: r.OutputTokens,
		CacheReadTokens: r.CacheReadTokens, CacheWriteTokens: r.CacheWriteTokens, CostUSD: r.CostUSD}
}

// record is the usage record of a run of agent a that used r. Only a failed run carries u's cause,
// and a failed run without one carries usage.CauseOther.
func (s *Service) record(u runUsage, a agent.Agent, r agent.Result, o usage.Outcome) usage.Record {
	total := totalsOf(r)
	var cause usage.Cause
	if o == usage.Failed {
		cause = u.cause
		if cause == "" {
			cause = usage.CauseOther
		}
	}
	rec := usage.Record{
		Cause:   cause,
		Version: usage.Version, RunID: u.id,
		Agent: a.Name, Model: a.Model, Effort: a.Effort,
		Turns: r.Turns, DurationS: r.Duration.Seconds(),
		Usage:   total,
		Outcome: o, End: s.now(),
		Ticket: u.ticket, Workflow: u.workflow.Name, WorkflowVersion: u.workflow.Version,
		Models: usage.Split(a.Model, total, r.ByModel),
	}
	if z := u.sizing; z.Size != "" {
		designed, chose := z.Designed, z.Chose
		rec.Size, rec.Designed, rec.SizeCell = z.Size, &designed, &chose
	}
	if u.budget != nil {
		b := *u.budget
		rec.BudgetUSD = &b
	}
	return rec
}

// usageContext is the record context of a state run: with the budgets its checks settled when its
// start had one (budgetSettled).
func (r *stateRun) usageContext() runUsage {
	u := runUsage{id: r.s.runID(r.claim.ID, false), ticket: r.is.Number, workflow: r.w.Ref(), sizing: r.sizing}.measuredBy(r.gate)
	if r.budgetSettled {
		b := r.budget
		u.budget = &b
		if r.gate != nil {
			u.segBudgets = r.gate.segBudgets
		}
	}
	return u
}

// lastBudget is the newest budget the run's checks settled: that of its last segment resumed at a
// new check, else the start's; nil when no check settled the run's start.
func (u runUsage) lastBudget() *float64 {
	for i := len(u.segBudgets) - 1; i >= 0; i-- {
		if u.segBudgets[i] != nil {
			return u.segBudgets[i]
		}
	}
	return u.budget
}

// closing ends a comment of the state run with what it spent so far.
func (r *stateRun) closing(o usage.Outcome) string {
	return r.s.closing(r.usageContext(), r.agent, r.spent, o)
}

// failedClosing ends the comment of a state run that failed with err: its records carry the cause.
func (r *stateRun) failedClosing(err error) string {
	u := r.usageContext()
	u.cause = r.causeOf(err)
	return r.s.closing(u, r.agent, r.spent, usage.Failed)
}

// deferredClosing ends the comment of a state run the usage limit stopped, which resumes after until:
// what every attempt spent, as a failed run with its reset time (EC-16).
func (r *stateRun) deferredClosing(until time.Time) string {
	return r.s.closingUntil(r.usageContext(), r.agent, r.spent, usage.Failed, until)
}

// reportClosing ends the report of a state run that did its job.
func (r *stateRun) reportClosing() string { return r.closing(usage.OK) }

// askUsage is the record context of an `/ai ask` answer on issue is: the ticket is the issue, or the
// ticket the pull request implements. pr is that pull request when the caller has it already, the zero
// value otherwise. A pull request linked to no ticket has none in the record; a ticket that cannot be
// read leaves its workflow out.
func (s *Service) askUsage(ctx context.Context, is forge.Issue, pr forge.PullRequest, claim int64, line bool) runUsage {
	u := runUsage{id: s.runID(claim, line), ticket: is.Number}
	if is.IsPull {
		ticket, ok := LinkedIssue(pr)
		if pr.Number != is.Number {
			t, err := s.Ticket(ctx, is.Number)
			if err != nil && !errors.Is(err, forge.ErrNotFound) {
				s.Log.Warn("usage record without a ticket", "issue", is.Number, "error", err)
			}
			ticket, ok = t, err == nil
		}
		if !ok {
			return runUsage{id: u.id}
		}
		var err error
		if is, err = s.T.GetIssue(ctx, ticket); err != nil {
			s.Log.Warn("usage record without the ticket's workflow", "issue", ticket, "error", err)
			return runUsage{id: u.id, ticket: ticket}
		}
		u.ticket = ticket
	}
	u.workflow = workflowOf(is)
	return u
}

// workflowOf is the workflow a ticket's label pins, the zero Ref when none.
func workflowOf(is forge.Issue) workflow.Ref {
	for _, l := range is.Labels {
		if name, version, ok := workflow.ParseLabel(l); ok {
			return workflow.Ref{Name: name, Version: version}
		}
	}
	return workflow.Ref{}
}

// spend adds up the unrounded costs of runs, failed runs included, each run once (usage.Counter), in
// total and by agent.
type spend struct {
	runs    usage.Counter
	total   float64
	byAgent map[string]agentSpend
	// count is the number of counted runs, failed the number of those that failed. A resumed run
	// counts once, however many records its segments have.
	count, failed int
	// costed holds the groups (usage.Run.Group) already counted as runs that carry a cost.
	costed map[string]bool
}

// agentSpend is what the counted runs of one agent cost.
type agentSpend struct {
	cost float64
	// runs counts the agent's runs; costed, those that carry a cost.
	runs, costed int
}

func (s *Service) newSpend() *spend { return &spend{runs: usage.Counter{Bot: s.Bot, Log: s.Log}} }

// add counts the run a comment, review or line comment on issue reports, if any: the cost of each of
// its records, and the run itself once (usage.Run.Continues). A run refused at the budget is no run
// (no agent ran, and it costs nothing): it counts neither as a run, nor as a failed one, nor among
// its agent's runs.
func (sp *spend) add(issue, id int64, author, body string) {
	for _, run := range sp.runs.Add(issue, id, author, body) {
		if run.Refused {
			continue
		}
		sp.total += run.CostUSD
		if sp.byAgent == nil {
			sp.byAgent, sp.costed = map[string]agentSpend{}, map[string]bool{}
		}
		a := sp.byAgent[run.Agent]
		a.cost += run.CostUSD
		if !run.Continues {
			sp.count++
			if run.Failed {
				sp.failed++
			}
			a.runs++
		}
		if run.CostUSD > 0 && !sp.costed[run.Group] {
			sp.costed[run.Group] = true
			a.costed++
		}
		sp.byAgent[run.Agent] = a
	}
}

// addComments counts the runs reported in the comments of issue.
func (sp *spend) addComments(issue int64, comments []forge.Comment) {
	for _, c := range comments {
		sp.add(issue, c.ID, c.Author, c.Body)
	}
}

// spentOn adds up the costs of the runs reported in a ticket's own comments, each run once.
//
// Only tests still use it: the budget check reads a ticket's pull requests too (ticketSpend).
func (s *Service) spentOn(ticket int64, comments []forge.Comment) float64 {
	sp := s.newSpend()
	sp.addComments(ticket, comments)
	return sp.total
}

// ticketSpend adds up the costs of every run done for a ticket, each once: the runs reported in its
// comments, and in the conversation, the reviews and the line threads of each open or merged pull
// request linked to it. A closed, unmerged pull request is not read: the port cannot list it.
func (s *Service) ticketSpend(ctx context.Context, ticket int64, comments []forge.Comment) (float64, error) {
	sp, err := s.spendOf(ctx, ticket, comments)
	if err != nil {
		return 0, err
	}
	return sp.total, nil
}

// pullSpend adds up the costs of every run reported on a pull request linked to no ticket, each once:
// in its conversation, its reviews and its line threads. Such a pull request is a ticket of its own,
// as `harness stats` reads it.
func (s *Service) pullSpend(ctx context.Context, pull int64) (float64, error) {
	items, err := s.newRunSource().pullItems(ctx, pull)
	if err != nil {
		return 0, err
	}
	sp := s.newSpend()
	for _, it := range items {
		sp.add(pull, it.id, it.author, it.body)
	}
	return sp.total, nil
}

// spendOf counts the runs ticketSpend adds up, with what each agent's runs cost.
func (s *Service) spendOf(ctx context.Context, ticket int64, comments []forge.Comment) (*spend, error) {
	sp := s.newSpend()
	if err := s.newRunSource().addTicket(ctx, sp, ticket, comments); err != nil {
		return nil, err
	}
	return sp, nil
}

// roundCost estimates what one review round costs a ticket: what its reviewer and implementer runs
// cost, divided by its reviewer runs. ok is false when no counted reviewer run carries a cost. The
// kind of an agent comes from its definition; an agent no longer defined counts as neither.
func (s *Service) roundCost(sp *spend) (usd float64, ok bool) {
	var cost float64
	var reviews, costed int
	for name, a := range sp.byAgent {
		def, err := s.Agents.Agent(name)
		switch {
		case err != nil:
		case def.CanReview:
			cost += a.cost
			reviews += a.runs
			costed += a.costed
		case def.CanOpenPR:
			cost += a.cost
		}
	}
	if costed == 0 {
		return 0, false
	}
	return cost / float64(reviews), true
}

// runSource reads what the runs done for tickets are reported in, each thing once however many
// tickets it counts for: the open and merged pull requests, the comments of each issue, the
// conversation, reviews and line threads of each pull request, and the parts of each split ticket.
type runSource struct {
	s *Service
	// listed is set once the pull requests are listed: linked holds the open and merged pull
	// requests of each ticket, in that order, and ticketOf the ticket of each of them.
	listed   bool
	linked   map[int64][]int64
	ticketOf map[int64]int64
	comments map[int64][]forge.Comment
	pulls    map[int64][]reportedItem
	parts    map[int64][]forge.Issue
}

// reportedItem is a comment, review or line comment of a pull request.
type reportedItem struct {
	id           int64
	author, body string
}

func (s *Service) newRunSource() *runSource {
	return &runSource{s: s, comments: map[int64][]forge.Comment{}, pulls: map[int64][]reportedItem{}, parts: map[int64][]forge.Issue{}}
}

// list lists the open and merged pull requests, once.
func (src *runSource) list(ctx context.Context) error {
	if src.listed {
		return nil
	}
	open, err := src.s.T.ListPullRequests(ctx)
	if err != nil {
		return fmt.Errorf("list open pull requests: %w", err)
	}
	merged, err := src.s.T.ListMergedPullRequests(ctx)
	if err != nil {
		return fmt.Errorf("list merged pull requests: %w", err)
	}
	src.linked, src.ticketOf = map[int64][]int64{}, map[int64]int64{}
	for _, pr := range append(open, merged...) {
		n, ok := LinkedIssue(pr)
		if !ok || slices.Contains(src.linked[n], pr.Number) {
			continue
		}
		src.linked[n] = append(src.linked[n], pr.Number)
		src.ticketOf[pr.Number] = n
	}
	src.listed = true
	return nil
}

// linkedPulls returns the numbers of the open and merged pull requests linked to a ticket.
func (src *runSource) linkedPulls(ctx context.Context, ticket int64) ([]int64, error) {
	if err := src.list(ctx); err != nil {
		return nil, err
	}
	return src.linked[ticket], nil
}

// issueComments returns the comments of an issue, read once.
func (src *runSource) issueComments(ctx context.Context, issue int64) ([]forge.Comment, error) {
	if c, ok := src.comments[issue]; ok {
		return c, nil
	}
	c, err := src.s.T.ListComments(ctx, issue)
	if err != nil {
		return nil, fmt.Errorf("list comments of #%d: %w", issue, err)
	}
	src.comments[issue] = c
	return c, nil
}

// pullItems returns a pull request's conversation, reviews and line comments, read once. Its
// conversation is read through issueComments, so a budget record that names the pull request does not
// read it again.
func (src *runSource) pullItems(ctx context.Context, pull int64) ([]reportedItem, error) {
	if items, ok := src.pulls[pull]; ok {
		return items, nil
	}
	comments, err := src.issueComments(ctx, pull)
	if err != nil {
		return nil, err
	}
	items := make([]reportedItem, 0, len(comments))
	for _, c := range comments {
		items = append(items, reportedItem{c.ID, c.Author, c.Body})
	}
	reviews, err := src.s.T.ListReviews(ctx, pull)
	if err != nil {
		return nil, fmt.Errorf("list reviews of pull request #%d: %w", pull, err)
	}
	for _, r := range reviews {
		items = append(items, reportedItem{r.ID, r.Author, r.Body})
	}
	lines, err := src.s.T.ListLineComments(ctx, pull)
	if err != nil {
		return nil, fmt.Errorf("list line comments of pull request #%d: %w", pull, err)
	}
	for _, l := range lines {
		items = append(items, reportedItem{l.ID, l.Author, l.Body})
	}
	src.pulls[pull] = items
	return items, nil
}

// addTicket counts the runs done for a ticket whose comments are given: those reported in its
// comments, and in the conversation, the reviews and the line threads of each open or merged pull
// request linked to it. A closed, unmerged pull request is not read: the port cannot list it.
func (src *runSource) addTicket(ctx context.Context, sp *spend, ticket int64, comments []forge.Comment) error {
	sp.addComments(ticket, comments)
	pulls, err := src.linkedPulls(ctx, ticket)
	if err != nil {
		return err
	}
	for _, n := range pulls {
		items, err := src.pullItems(ctx, n)
		if err != nil {
			return err
		}
		for _, it := range items {
			sp.add(n, it.id, it.author, it.body)
		}
	}
	return nil
}
