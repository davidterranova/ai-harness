package dispatch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// The queue pass (#711) keeps ai/queued on the tickets whose agent run is due and waits for a runner.
// `sync-issue` and `reconcile` add it (QueueTicket, QueueTickets), the job that runs the agent replaces it
// by ai/working, and the end of that job settles what is left (SettleQueue). The reconcile also ends a
// wait that nothing will end: a ticket queued since before it, with no active run of agentsWorkflow,
// gets a comment and ai/failed (fail).

const (
	labelQueued = nextactions.LabelQueued
	// agentsWorkflow is the workflow file whose runs start the agents.
	agentsWorkflow = "agents.yaml"
	// unstartedMarker is on the comment that says a due run never started. The comment also carries the
	// claim markers of the run, so no later job starts it.
	unstartedMarker = "<!-- ai-harness:unstarted -->"
)

// unstarted tells whether a comment reports a run that never started: it is no run of its agent.
func unstarted(c forge.Comment) bool { return strings.Contains(c.Body, unstartedMarker) }

// queueMode is which job settles the queue.
type queueMode int

const (
	queueSync      queueMode = iota // the sync of one ticket
	queueReconcile                  // the reconcile
	queueJob                        // the end of an agents job, which never adds the label
)

// queuePass settles the tickets of one job.
type queuePass struct {
	s    *Service
	mode queueMode
	// read is set once the active runs were listed; active and err are then the answer, for every ticket.
	read, active bool
	err          error
	// failed counts the tickets the pass set to ai/failed.
	failed int
}

// anyActive tells whether an agents run is queued or in progress. It lists the runs once per pass, on
// its first call.
func (p *queuePass) anyActive(ctx context.Context) (bool, error) {
	if !p.read {
		p.read = true
		runs, err := p.s.T.ActiveRuns(ctx, agentsWorkflow)
		p.active, p.err = len(runs) > 0, err
		if err != nil {
			p.s.Log.Warn("cannot list the active agents runs: no waiting run is reported as never started", "error", err)
		}
	}
	return p.active, p.err
}

// ticketView is a ticket as one read of it: what the settle rules decide on.
type ticketView struct {
	is       forge.Issue
	events   []forge.LabelEvent
	comments []forge.Comment
	due      []dueRun // without the runs left for `/ai retry`
}

// markers are the claim markers of every due run.
func (v ticketView) markers() []string {
	var out []string
	for _, d := range v.due {
		out = append(out, d.markers...)
	}
	return out
}

// names lists the due runs, for the logs.
func (v ticketView) names() string {
	names := make([]string, len(v.due))
	for i, d := range v.due {
		names[i] = d.name()
	}
	return strings.Join(names, ", ")
}

func (s *Service) viewTicket(ctx context.Context, is forge.Issue) (ticketView, error) {
	v := ticketView{is: is}
	var err error
	if v.events, err = s.T.LabelEvents(ctx, is.Number); err != nil {
		return v, fmt.Errorf("label events of #%d: %w", is.Number, err)
	}
	if v.comments, err = s.T.ListComments(ctx, is.Number); err != nil {
		return v, fmt.Errorf("list comments of #%d: %w", is.Number, err)
	}
	v.due, err = s.dueRuns(ctx, is, v.events, v.comments)
	// A run left for `/ai retry` waits for a person, not for a runner (#789).
	v.due = slices.DeleteFunc(v.due, func(d dueRun) bool { return d.left })
	return v, err
}

// QueuedBefore returns the open tickets that have ai/queued now: the reconcile reads them before its
// board sync, and reports only those as never started. A failure is logged, and none is then reported.
func (s *Service) QueuedBefore(ctx context.Context) []int64 {
	issues, err := s.T.ListIssues(ctx, forge.ListFilter{Open: true, Label: labelQueued})
	if err != nil {
		s.Log.Warn("cannot list the queued tickets: no waiting run is reported as never started", "error", err)
		return nil
	}
	var out []int64
	for _, is := range issues {
		if is.HasLabel(labelQueued) { // a platform may ignore a filter on a label it does not have
			out = append(out, is.Number)
		}
	}
	return out
}

// QueueTicket settles the queue label of one ticket after its board sync. A failure is logged.
func (s *Service) QueueTicket(ctx context.Context, number int64) {
	(&queuePass{s: s, mode: queueSync}).settleNumber(ctx, number)
}

// SettleQueue settles the queue label of the ticket an agents job worked on, at the end of the job: the
// label goes when nothing is due any more, and the one it replaced comes back when no agent ran. number
// may be a pull request, for the ticket it implements. A failure is logged.
func (s *Service) SettleQueue(ctx context.Context, number int64) {
	if s.States == nil {
		return
	}
	ticket, err := s.Ticket(ctx, number)
	if err != nil {
		if !errors.Is(err, forge.ErrNotFound) {
			s.Log.Warn("cannot settle ai/queued: the ticket cannot be read", "issue", number, "error", err)
		}
		return
	}
	(&queuePass{s: s, mode: queueJob}).settleNumber(ctx, ticket)
}

// QueueTickets settles the queue label of every open ticket, then reports the runs that will not start:
// those of the tickets in before (QueuedBefore) that still wait while no agents run is active. It returns
// how many tickets it failed, those whose failure an earlier job left unfinished included. A ticket that cannot be read or written is logged and the others go on.
func (s *Service) QueueTickets(ctx context.Context, before []int64) int {
	p := &queuePass{s: s, mode: queueReconcile}
	issues, err := s.T.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		s.Log.Warn("cannot list the open tickets for ai/queued", "error", err)
		return 0
	}
	for _, is := range issues {
		if err := p.settle(ctx, is); err != nil {
			s.Log.Warn("cannot settle ai/queued", "issue", is.Number, "error", err)
		}
	}
	for _, n := range before {
		if err := p.fail(ctx, n); err != nil {
			s.Log.Warn("cannot report the run that never started", "issue", n, "error", err)
		}
	}
	return p.failed
}

func (p *queuePass) settleNumber(ctx context.Context, number int64) {
	is, err := p.s.T.GetIssue(ctx, number)
	if err == nil {
		err = p.settle(ctx, is)
	}
	if err != nil {
		p.s.Log.Warn("cannot settle ai/queued", "issue", number, "error", err)
	}
}

// settle applies the first of the settle rules that fits the ticket (TD-1 of #711).
func (p *queuePass) settle(ctx context.Context, is forge.Issue) error {
	s := p.s
	queued := is.HasLabel(labelQueued)
	if !is.Open || is.IsPull || is.HasLabel(labelWorking) || is.HasLabel(labelPaused) || is.HasLabel(labelDeferred) ||
		(p.mode == queueJob && !queued) {
		return nil
	}
	v, err := s.viewTicket(ctx, is)
	if err != nil {
		return err
	}
	if len(v.due) > 0 {
		if queued || p.mode == queueJob {
			return nil // it waits for its job
		}
		return p.add(ctx, v)
	}
	if !queued {
		return nil
	}
	if i := slices.IndexFunc(v.comments, func(c forge.Comment) bool { return runningClaim(c, s.Bot) }); i >= 0 {
		if p.mode == queueJob {
			return nil // another job runs the agent, and labels the ticket
		}
		if err := s.T.AddIssueLabels(ctx, is.Number, []string{labelWorking}); err != nil {
			return fmt.Errorf("label #%d %s: %w", is.Number, labelWorking, err)
		}
		s.Log.Info("ai/queued replaced: a job runs the agent", "issue", is.Number, "agent", claimedBy(v.comments[i], v.comments))
		s.syncNext(ctx, is.Number)
		return nil
	}
	if c, ok := unfinishedFailure(v, s.Bot); ok {
		return p.finishFailure(ctx, is.Number, c, hiddenMarker.FindAllString(c.Body, -1), claimedBy(c, v.comments))
	}
	return s.unqueue(ctx, is.Number)
}

// claimedBy names what the claim comment c claims, for the logs: the agent of its run marker, else the
// command it replies to, when that is still among comments.
func claimedBy(c forge.Comment, comments []forge.Comment) string {
	if m := runMarker.FindStringSubmatch(c.Body); m != nil {
		return m[1]
	}
	for _, cmd := range comments {
		if verb, _, ok := ParseCommand(cmd.Body); ok && strings.Contains(c.Body, Marker(cmd.ID)) {
			return "/ai " + verb
		}
	}
	return "command"
}

// add puts ai/queued on a ticket with a due run, in place of no label, or of ai/needs-input or ai/failed
// when a due run is more than an `/ai ask`.
func (p *queuePass) add(ctx context.Context, v ticketView) error {
	s, n := p.s, v.is.Number
	over := ""
	for _, l := range agentLabelsOf(v.is) {
		if l != labelNeedsInput && l != labelFailed {
			return nil
		}
		over = l
	}
	if over != "" && !slices.ContainsFunc(v.due, func(d dueRun) bool { return d.verb != "ask" }) {
		return nil
	}
	if p.mode == queueReconcile && !s.LabelJobs && !slices.ContainsFunc(v.due, func(d dueRun) bool { return d.person }) {
		// The platform starts no job for what the engine changed: the run waits for a runner only when
		// some agents run is there to take it (EC-16).
		if active, err := p.anyActive(ctx); err != nil || !active {
			return nil // anyActive logged the error
		}
	}
	if err := nextactions.RecordQueued(ctx, s.T, n, over, statusLabel(v.is)); err != nil {
		return fmt.Errorf("record the label ai/queued replaces: %w", err)
	}
	if s.EnsureAgentLabel != nil {
		if err := s.EnsureAgentLabel(ctx, labelQueued); err != nil {
			return fmt.Errorf("create %s: %w", labelQueued, err)
		}
	}
	s.atQueueStep(queueStepAdd)
	// The history is read before the labels: what it holds is settled in the labels checked next, so a label
	// another job set and took off since the decision is not one that ai/queued replaces.
	before, err := s.T.LabelEvents(ctx, n)
	if err != nil {
		return fmt.Errorf("label events of #%d: %w", n, err)
	}
	now, err := s.T.GetIssue(ctx, n)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", n, err)
	}
	if !now.Open || now.HasLabel(labelIgnore) || statusLabel(now) != statusLabel(v.is) || !slices.Equal(agentLabelsOf(now), agentLabelsOf(v.is)) {
		s.Log.Info("ai/queued not added: the ticket changed meanwhile", "issue", n)
		return nil
	}
	s.atQueueStep(queueStepLabel)
	if err := s.T.AddIssueLabels(ctx, n, []string{labelQueued}); err != nil {
		return fmt.Errorf("label #%d %s: %w", n, labelQueued, err)
	}
	s.Log.Info("ai/queued added: a run waits for a runner", "issue", n, "agent", v.names(), "over", over)
	if err := s.giveBack(ctx, n, before, v.names()); err != nil {
		return err
	}
	s.syncNext(ctx, n)
	return nil
}

// giveBack puts back the ai/* label that another job set between the last check of the labels, just after
// the label history before was read, and the add of ai/queued that replaced it: the job's claim wins
// (EC-1). names are the due runs, for the log.
func (s *Service) giveBack(ctx context.Context, n int64, before []forge.LabelEvent, names string) error {
	events, err := s.T.LabelEvents(ctx, n)
	if err != nil {
		return fmt.Errorf("label events of #%d: %w", n, err)
	}
	var known int64
	for _, e := range before {
		known = max(known, e.ID)
	}
	var mine, other forge.LabelEvent // the latest add of ai/queued, and of another ai/* label
	for _, e := range events {
		switch {
		case e.ID <= known || !e.Added || !strings.HasPrefix(e.Label, agentPrefix):
		case e.Label == labelQueued:
			if e.ID > mine.ID {
				mine = e
			}
		case e.ID > other.ID:
			other = e
		}
	}
	if other.ID == 0 || other.ID > mine.ID { // a label added later has replaced ai/queued already
		return nil
	}
	if err := s.T.AddIssueLabels(ctx, n, []string{other.Label}); err != nil {
		return fmt.Errorf("put %s back on #%d: %w", other.Label, n, err)
	}
	s.Log.Info("ai/queued removed: another job labelled the ticket first", "issue", n, "agent", names, "label", other.Label)
	return nil
}

// unqueue takes ai/queued off a ticket with no due run, and puts back the label it replaced, unless the
// ticket moved since.
func (s *Service) unqueue(ctx context.Context, n int64) error {
	is, err := s.T.GetIssue(ctx, n)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", n, err)
	}
	if !is.HasLabel(labelQueued) {
		return nil
	}
	over := nextactions.QueuedOver(is)
	if over != "" { // ai/* is exclusive: it replaces ai/queued
		err = s.T.AddIssueLabels(ctx, n, []string{over})
	} else if err = s.T.RemoveIssueLabel(ctx, n, labelQueued); errors.Is(err, forge.ErrNotFound) {
		err = nil
	}
	if err != nil {
		return fmt.Errorf("take %s off #%d: %w", labelQueued, n, err)
	}
	s.Log.Info("ai/queued removed: no run is due", "issue", n, "agent", s.stateAgentName(is), "back_to", over)
	s.syncNext(ctx, n)
	return nil
}

// stateAgentName is the agent of the ticket's state, "" for none.
func (s *Service) stateAgentName(is forge.Issue) string {
	if _, state, ok := s.currentState(is); ok && state.OnEnter != nil {
		return state.OnEnter.Agent
	}
	return ""
}

// fail reports the due runs of a ticket as never started, when it still waits and no agents run is
// active. The comment is their claim: a job that claimed one first wins, and the labels are then left to
// it.
func (p *queuePass) fail(ctx context.Context, n int64) error {
	s := p.s
	is, err := s.T.GetIssue(ctx, n)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", n, err)
	}
	if !is.Open || !is.HasLabel(labelQueued) {
		return nil
	}
	if active, err := p.anyActive(ctx); err != nil || active {
		return nil // anyActive logged the error
	}
	// Read after the runs: a job that ended in between has left its claim or its report.
	if is, err = s.T.GetIssue(ctx, n); err != nil {
		return fmt.Errorf("get issue #%d: %w", n, err)
	}
	if !is.HasLabel(labelQueued) {
		return nil
	}
	v, err := s.viewTicket(ctx, is)
	if err != nil {
		return err
	}
	v.due = slices.DeleteFunc(v.due, func(d dueRun) bool { return len(d.markers) == 0 }) // nothing could claim it
	if len(v.due) == 0 {
		return nil
	}
	s.atQueueStep(queueStepComment)
	c, err := s.T.Comment(ctx, n, s.unstartedBody(v))
	if err != nil {
		return fmt.Errorf("comment on #%d: %w", n, err)
	}
	return p.finishFailure(ctx, n, c, v.markers(), v.names())
}

// finishFailure ends the report of a run that never started, once its comment is posted: when an older
// comment of the bot holds one of the markers, a job claimed the run first, and the report is withdrawn.
// Otherwise the ticket gets ai/failed, and is counted.
func (p *queuePass) finishFailure(ctx context.Context, n int64, mine forge.Comment, markers []string, names string) error {
	s := p.s
	comments, err := s.T.ListComments(ctx, n)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", n, err)
	}
	for _, c := range comments {
		if c.Author != s.Bot || c.ID >= mine.ID {
			continue
		}
		if slices.ContainsFunc(markers, func(m string) bool { return m != unstartedMarker && strings.Contains(c.Body, m) }) {
			s.Log.Info("the waiting run was claimed first", "issue", n, "agent", names)
			return s.T.DeleteComment(ctx, mine.ID)
		}
	}
	s.atQueueStep(queueStepFailed)
	is, err := s.T.GetIssue(ctx, n)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", n, err)
	}
	if !is.HasLabel(labelQueued) {
		return nil // a person or a job changed the ticket since
	}
	if err := s.T.AddIssueLabels(ctx, n, []string{labelFailed}); err != nil { // ai/* is exclusive: replaces ai/queued
		return fmt.Errorf("label #%d %s: %w", n, labelFailed, err)
	}
	s.Log.Warn("a due run never started", "issue", n, "agent", names)
	s.syncNext(ctx, n)
	p.failed++
	return nil
}

// unfinishedFailure is the latest report of a run that never started when the job that posted it
// stopped before it set ai/failed: ai/queued was not added again since.
func unfinishedFailure(v ticketView, bot string) (forge.Comment, bool) {
	var queuedAt time.Time
	for _, e := range v.events {
		if e.Added && e.Label == labelQueued && e.CreatedAt.After(queuedAt) {
			queuedAt = e.CreatedAt
		}
	}
	for i := len(v.comments) - 1; i >= 0; i-- {
		if c := v.comments[i]; c.Author == bot && unstarted(c) {
			return c, !queuedAt.After(c.CreatedAt)
		}
	}
	return forge.Comment{}, false
}

// unstartedBody is the comment on a ticket whose due runs never started: why, and the next step for each.
// It ends with the claim markers of the runs, and has no footer: it reports no run.
func (s *Service) unstartedBody(v ticketView) string {
	why := "no job took it"
	if s.LabelJobs {
		why = "its job ended or was lost before it took the ticket"
	}
	if len(v.due) > 1 {
		why = strings.NewReplacer("took it", "took them", "its job", "their job").Replace(why)
	}
	var steps []string
	for _, d := range v.due {
		steps = append(steps, "- "+d.nextStep())
	}
	was := "An agent run was due on this ticket"
	if len(v.due) > 1 {
		was = "Agent runs were due on this ticket"
	}
	return fmt.Sprintf("🕐 **Never started.** %s, and %s. There is no run log to link: see the `agents` runs in the **Actions** tab.\n\n%s\n\n%s\n%s",
		was, why, strings.Join(steps, "\n"), strings.Join(v.markers(), "\n"), unstartedMarker)
}

// nextStep names the run and says how to start it again.
func (d dueRun) nextStep() string {
	switch {
	case d.kind == dueFixRound:
		return "The rest of the fix round: comment `/ai retry` to run it."
	case d.kind == dueState:
		return fmt.Sprintf("The `%s` agent: comment `/ai retry` to run it.", d.agent)
	case d.cmd.auto != nil:
		return fmt.Sprintf("The automatic `/ai %s`: post `/ai %s` to run it.", d.verb, d.verb)
	}
	return fmt.Sprintf("@%s's command, %s: post it again to run it.", d.cmd.Author, codeSpan(neutralise(firstLine("/ai "+d.verb+" "+d.cmd.Args))))
}

// codeSpan quotes one line as inline code.
func codeSpan(s string) string { return "`" + strings.TrimSpace(strings.ReplaceAll(s, "`", "'")) + "`" }

// agentLabelsOf are the ticket's ai/* labels, sorted.
func agentLabelsOf(is forge.Issue) []string {
	var out []string
	for _, l := range is.Labels {
		if strings.HasPrefix(l, agentPrefix) {
			out = append(out, l)
		}
	}
	slices.Sort(out)
	return out
}

// The steps of the queue pass a test can act before (Service.queueHook).
const (
	queueStepAdd     = "read again before the add" // the ticket is read once more after it
	queueStepLabel   = "add"
	queueStepComment = "comment"
	queueStepFailed  = "failed"
)

// atQueueStep calls the test's hook, if any.
func (s *Service) atQueueStep(step string) {
	if s.queueHook != nil {
		s.queueHook(step)
	}
}
