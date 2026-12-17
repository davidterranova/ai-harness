package dispatch

import (
	"context"
	"errors"
	"strconv"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// runUsage is what a run's usage record says beyond the agent's figures: which run it is, and the
// ticket it was for.
type runUsage struct {
	id       string
	ticket   int64
	workflow workflow.Ref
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
	return footer(a, r, s.RunURL) + "\n" + usage.Format(s.record(u, a, r, o))
}

// record is the usage record of a run of agent a that used r.
func (s *Service) record(u runUsage, a agent.Agent, r agent.Result, o usage.Outcome) usage.Record {
	total := usage.Usage{InputTokens: r.InputTokens, OutputTokens: r.OutputTokens,
		CacheReadTokens: r.CacheReadTokens, CacheWriteTokens: r.CacheWriteTokens, CostUSD: r.CostUSD}
	return usage.Record{
		Version: usage.Version, RunID: u.id,
		Agent: a.Name, Model: a.Model, Effort: a.Effort,
		Turns: r.Turns, DurationS: r.Duration.Seconds(),
		Usage:   total,
		Outcome: o, End: s.now(),
		Ticket: u.ticket, Workflow: u.workflow.Name, WorkflowVersion: u.workflow.Version,
		Models: usage.Split(a.Model, total, r.ByModel),
	}
}

// usageContext is the record context of a state run.
func (r *stateRun) usageContext() runUsage {
	return runUsage{id: r.s.runID(r.claim.ID, false), ticket: r.is.Number, workflow: r.w.Ref()}
}

// closing ends a comment of the state run with what it spent so far.
func (r *stateRun) closing(o usage.Outcome) string {
	return r.s.closing(r.usageContext(), r.agent, r.spent, o)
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

// spentOn adds up the costs of the runs reported on a ticket, failed runs included, each run once.
func (s *Service) spentOn(ticket int64, comments []forge.Comment) float64 {
	c := usage.Counter{Bot: s.Bot, Log: s.Log}
	var total float64
	for _, cm := range comments {
		if run, ok := c.Add(ticket, cm.ID, cm.Author, cm.Body); ok {
			total += run.CostUSD
		}
	}
	return total
}
