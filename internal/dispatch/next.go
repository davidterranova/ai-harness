package dispatch

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/optin"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// NextActions builds the "Next possible actions" block of the tickets of one repository, and writes
// it into their descriptions. The dispatcher and the stale-run sweep both use it.
type NextActions struct {
	Catalog workflow.Catalog
	// Enabled are the workflows of project.yaml (project.Config.Enabled): the `/ai migrate` line names
	// the newest version of a ticket's workflow only when it is one of them. Without them it names none.
	Enabled map[string]int
	// Plans tells whether an agent refines or designs tickets (agent.Config.Plans); nil means none.
	Plans func(agent string) bool
	// Bot is the harness account: the block is written into the descriptions of its pull requests
	// only. Empty means none is.
	Bot string
	// Log may be nil.
	Log *slog.Logger
	// Autonomy reads a ticket's involvement level for the block (Service.TicketAutonomy); nil leaves
	// it out.
	Autonomy func(ctx context.Context, ticket int64) (nextactions.Autonomy, error)
	// OptIn are the opt-in test suites of the default branch's project.yaml (opt_in_tests), which the
	// block of an open pull request lists when they apply; none leaves them out.
	OptIn []optin.Suite
	// Approval routes `/ai approve` for the block (Service.ApprovalRoute); it is called only when the
	// block lists `/ai approve` (Ticket.ListsApprove). Nil, or a failure (logged), leaves the route
	// unknown.
	Approval func(ctx context.Context, is forge.Issue) (nextactions.Approval, error)
	// Facts answers what the rule of the label needs/you asks for (Service.TurnFacts). Nil, without the
	// agents' config, leaves the label of a ticket whose answer needs a fact as it is.
	Facts nextactions.Facts
	// Synced, when set, is told each ticket Sync works on.
	Synced func(ticket int64)
	// Answers, when set, gets the answer of each Sync, which the block of a comment is then built from.
	Answers map[int64]nextactions.Answer
	// Now is the clock that dates what holds a ticket, time.Now when nil.
	Now func() time.Time
}

func (n NextActions) now() time.Time {
	if n.Now == nil {
		return time.Now()
	}
	return n.Now()
}

func (n NextActions) log() *slog.Logger {
	if n.Log == nil {
		return slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return n.Log
}

// stateOf is the workflow and the state a ticket is in, from its labels: the first pinned workflow
// label that is in the catalog, and a status label of that workflow.
func stateOf(cat workflow.Catalog, is forge.Issue) (workflow.Workflow, workflow.State, bool) {
	for _, l := range is.Labels {
		name, version, ok := workflow.ParseLabel(l)
		if !ok || version == 0 {
			continue
		}
		w, ok := cat.Get(workflow.Ref{Name: name, Version: version})
		if !ok {
			return workflow.Workflow{}, workflow.State{}, false
		}
		for _, l2 := range is.Labels {
			if st, ok := w.StateByLabel(l2); ok {
				return w, st, true
			}
		}
	}
	return workflow.Workflow{}, workflow.State{}, false
}

// ticket is what the block of a ticket is built from, as the issue is. name is the ticket's number
// when a reply on a pull request has to name it, else 0. closed says the ticket is about to be
// closed. It returns false when the issue is not a ticket of a workflow in the catalog. The open
// blockers of a ticket before the work starts, and the stop at the review round cap that the
// ticket's comments record, are read from t; a failure to read them is logged and leaves them out.
// A closed ticket lists the CI handoffs its merged pull requests left waiting, read through p; when
// they cannot be read, it is logged and ticket returns false, so the block is left as it is.
func (n NextActions) ticket(ctx context.Context, t Forge, p *nextactions.Pulls, is forge.Issue, name int64, closed bool) (nextactions.Ticket, bool) {
	if is.IsPull {
		return nextactions.Ticket{}, false
	}
	w, state, ok := stateOf(n.Catalog, is)
	if !ok {
		return nextactions.Ticket{}, false
	}
	tk := nextactions.Ticket{
		Number: name, Workflow: w, State: state, Newest: nextactions.Newest(n.Catalog, n.Enabled, w), Open: is.Open && !closed, Labels: is.Labels, Plans: n.Plans,
	}
	if tk.Open {
		nextactions.FillBlocked(ctx, t, &tk, is.Number, n.log())
		if err := nextactions.FillReviewStop(ctx, t, &tk, is.Number, n.Bot); err != nil {
			n.log().Warn("cannot read the review stop for the next-actions block", "issue", is.Number, "error", err)
		}
		tk.Autonomy = readAutonomy(ctx, n.Autonomy, is.Number, n.log())
		tk.Approval = readApproval(ctx, n.Approval, tk, is, n.log())
	} else {
		ws, err := p.Waiting(ctx, is.Number)
		if err != nil {
			n.log().Error("cannot read the CI handoffs for the next-actions block", "issue", is.Number, "error", err)
			return nextactions.Ticket{}, false
		}
		tk.Waiting = ws
	}
	return tk, true
}

// pulls is the writer of the block of a ticket's pull requests, and the reader of their handoffs.
func (n NextActions) pulls(t Forge) *nextactions.Pulls {
	return &nextactions.Pulls{T: t, Bot: n.Bot, Log: n.Log, Rules: n.OptIn}
}

// readAutonomy is a ticket's involvement level for its block, nil when read is nil or fails (which is
// logged: the block is then written without it).
func readAutonomy(ctx context.Context, read func(context.Context, int64) (nextactions.Autonomy, error), ticket int64, log *slog.Logger) *nextactions.Autonomy {
	if read == nil {
		return nil
	}
	a, err := read(ctx, ticket)
	if err != nil {
		log.Warn("cannot read the involvement level for the next-actions block", "issue", ticket, "error", err)
		return nil
	}
	return &a
}

// readApproval is the route of `/ai approve` for the block of tk, read only when the block lists
// `/ai approve` (NFR-3 of #603); nil when read is nil or fails, which is logged (EC-4).
func readApproval(ctx context.Context, read func(context.Context, forge.Issue) (nextactions.Approval, error), tk nextactions.Ticket, is forge.Issue, log *slog.Logger) *nextactions.Approval {
	if read == nil || !tk.ListsApprove() {
		return nil
	}
	a, err := read(ctx, is)
	if err != nil {
		log.Warn("cannot route the approval for the next-actions block", "issue", is.Number, "error", err)
		return nil
	}
	return &a
}

// Block is the block for a ticket as it is in the issue (see ticket). It is the block of a comment: it names
// the state it was built for (FR-13 of #603), and takes the answer of the sync before it (Answers).
func (n NextActions) Block(ctx context.Context, t Forge, is forge.Issue, name int64, closed bool) (string, bool) {
	tk, ok := n.ticket(ctx, t, n.pulls(t), is, name, closed)
	if !ok {
		return "", false
	}
	tk.InComment = true
	if a, ok := n.Answers[is.Number]; ok {
		tk.Answer = &a
	}
	return nextactions.Build(tk), true
}

// Sync brings the label needs/you of a ticket, then the block of its description and of the descriptions
// of its pull requests, up to date, both from one answer of the rule (TD-1 of #810). A problem is logged and never fails the caller: a later sync or the
// reconcile tries again.
func (n NextActions) Sync(ctx context.Context, t Forge, number int64) {
	if n.Synced != nil {
		n.Synced(number)
	}
	answer := n.SettleNeedsYou(ctx, t, number)
	now := n.now()
	var state string
	var read *nextactions.Ticket
	pulls := n.pulls(t)
	wrote, err := nextactions.Update(ctx, t, number, func(is forge.Issue) (string, bool) {
		if _, st, ok := stateOf(n.Catalog, is); ok {
			state = st.ID
		}
		tk, ok := n.ticket(ctx, t, pulls, is, 0, false)
		if !ok {
			return "", false
		}
		if answer != nil {
			dated := answer.Dated(is.Body, now)
			tk.Answer = &dated
			if n.Answers != nil {
				n.Answers[number] = dated
			}
		}
		if !is.HasLabel(labelIgnore) {
			read = &tk
		}
		return nextactions.BuildDescription(tk, is.Body), true
	})
	switch {
	case errors.Is(err, nextactions.ErrMarkers):
		n.log().Warn("the description has unbalanced or repeated next-actions markers; fix them by hand", "issue", number)
	case err != nil:
		n.log().Error("cannot update the next-actions block", "issue", number, "error", err)
	case wrote:
		n.log().Info("next actions updated", "issue", number, "state", state)
	}
	if read != nil {
		pulls.Sync(ctx, number, *read)
	}
}

// next is the block builder of this service; it needs the workflow catalog, so it exists only in
// repositories that have a project config.
func (s *Service) next() (NextActions, bool) {
	if s.States == nil {
		return NextActions{}, false
	}
	if s.answers == nil {
		s.answers = map[int64]nextactions.Answer{}
	}
	return NextActions{Answers: s.answers, Now: s.now, Catalog: s.States.Catalog, Enabled: s.States.Project.Enabled, Plans: s.Agents.Plans, Bot: s.Bot, Log: s.Log, Autonomy: s.TicketAutonomy, Approval: s.ApprovalRoute, OptIn: s.States.Project.OptInTests,
		Facts: s.TurnFacts(s.LabelJobs || !s.NoAgentsJob), Synced: s.changed}, true
}

// withNext ends the description of a pull request the engine writes with the block of the ticket it
// implements, for its state now and the patches the description shows. The comments' patches join the
// block at the sync that follows. A problem is logged and leaves the description as it is.
func (s *Service) withNext(ctx context.Context, ticket int64, body string) string {
	n, ok := s.next()
	if !ok {
		return body
	}
	is, err := s.T.GetIssue(ctx, ticket)
	if err != nil {
		s.Log.Error("cannot read the ticket for the next-actions block", "issue", ticket, "error", err)
		return body
	}
	t, ok := n.ticket(ctx, s.T, n.pulls(s.T), is, 0, false)
	if !ok || is.HasLabel(labelIgnore) {
		return body
	}
	t.Number = ticket
	t.Patches = nextactions.CurrentPatches([]cihandoff.Text{{Body: nextactions.Strip(body), Where: "the description"}})
	out, err := nextactions.Apply(body, nextactions.Build(t))
	if err != nil {
		s.Log.Warn("the description has unbalanced or repeated next-actions markers; it is written as it is", "issue", ticket)
		return body
	}
	return out
}

// syncNext brings the description block of a ticket up to date after the engine changed it.
func (s *Service) syncNext(ctx context.Context, ticket int64) {
	if n, ok := s.next(); ok {
		n.Sync(ctx, s.T, ticket)
	}
}

// nextBlock is the block for a ticket's state now, to append to a comment; empty when there is none.
// number is where the comment goes: when it differs from the ticket (a pull request), the block
// names the ticket. A problem is logged and never fails the comment.
func (s *Service) nextBlock(ctx context.Context, ticket, number int64, closed bool) string {
	n, ok := s.next()
	if !ok {
		return ""
	}
	is, err := s.T.GetIssue(ctx, ticket)
	if err != nil {
		s.Log.Error("cannot read the ticket for the next-actions block", "issue", ticket, "error", err)
		return ""
	}
	var name int64
	if ticket != number {
		name = ticket
	}
	block, _ := n.Block(ctx, s.T, is, name, closed)
	return block
}

// replyNext answers a command that changed ticket, with the block for the state it left the ticket
// in. The description block is brought up to date too.
func (s *Service) replyNext(ctx context.Context, number int64, cmd Command, body string, ticket int64, closed bool) error {
	s.syncNext(ctx, ticket)
	// The block is the last thing in the reply, after the hidden marker that ties it to the command.
	_, err := s.T.Comment(ctx, number, nextactions.AppendTo(replyBody(cmd, body), s.nextBlock(ctx, ticket, number, closed)))
	return err
}

// finishRun replaces the claim comment of a run on a ticket with its final text and the block for
// the state the run left the ticket in. The description block is brought up to date too, and, once
// the text that reports the run's cost is posted, the cost section.
func (s *Service) finishRun(ctx context.Context, ticket, commentID int64, body string) error {
	return s.finishFitted(ctx, ticket, commentID, func(int) string { return body })
}

// finishFitted is finishRun with a text that fits what the block leaves of a comment: fit gets that room, in
// bytes.
func (s *Service) finishFitted(ctx context.Context, ticket, commentID int64, fit func(room int) string) error {
	// A claim the sweep rewrote is another run's now: a job whose runner came back too late leaves it
	// as the sweep wrote it (FR-16). A failed read does not hold the report back.
	if lost, err := s.claimSwept(ctx, ticket, commentID); err != nil {
		s.Log.Warn("cannot tell whether the run was marked lost", "issue", ticket, "error", err)
	} else if lost {
		s.Log.Warn("run marked lost: its report is not posted", "issue", ticket, "run", s.RunID)
		return nil
	}
	s.syncNext(ctx, ticket)
	block := s.nextBlock(ctx, ticket, ticket, false)
	body := fit(maxCommentBody - len(nextactions.AppendTo("", block)))
	if err := s.T.EditComment(ctx, commentID, nextactions.AppendTo(body, block)); err != nil {
		return err
	}
	s.afterReport(ctx, ticket, body)
	return nil
}

// afterReport refreshes the cost section of the ticket of issue or pull request number once a text
// was posted there, when that text reports a run's cost (a usage record). A refusal that started no
// agent reports none, and changes nothing.
func (s *Service) afterReport(ctx context.Context, number int64, posted string) {
	if usage.HasRecord(posted) {
		s.RefreshCost(ctx, number)
	}
}
