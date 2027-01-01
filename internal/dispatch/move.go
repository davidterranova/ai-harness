package dispatch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// move handles the commands that move a ticket (`/ai start`, `design`, `refine`, `reproduce`, `back`,
// and `approve` on a bug in Confirm, which approve routes here). It moves the ticket only when its pinned workflow version lets a
// human make the move from the state it is in, and answers once, whatever the outcome (replyOnce).
// The agent the new state starts runs after the dispatch, like for a move by label. `/ai start` on a
// split ticket starts its parts instead (startParts).
func (s *Service) move(ctx context.Context, number int64, cmd Command) error {
	name := "`/ai " + cmd.Verb + "`"
	if s.States == nil {
		return s.declineOnce(ctx, number, cmd, name+" needs a repository with a workflow (`.ai-harness/project.yaml`).")
	}
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", number, err)
	}
	if is.IsPull {
		return s.declineOnce(ctx, number, cmd, s.pullMoveText(ctx, number, name))
	}
	switch {
	case !is.Open:
		return s.declineOnce(ctx, number, cmd, "This ticket is closed, so it does not move.")
	case is.HasLabel(labelIgnore):
		return s.declineOnce(ctx, number, cmd, "This issue is marked `harness/ignore`: no workflow applies to it, so it does not move.")
	}
	w, state, ok := s.currentState(is)
	switch {
	case !ok:
		return s.declineOnce(ctx, number, cmd, "This ticket has no workflow status yet, so there is nothing to move.")
	case is.HasLabel(labelWorking):
		return s.declineOnce(ctx, number, cmd, "An agent is working on this ticket. Wait for its report, or `/ai stop` it first, then post the command again.")
	case cmd.Verb == workflow.VerbStart && inSplit(w, state):
		return s.startParts(ctx, number, cmd) // the ticket stays in Split; its parts move
	}
	m, ok := w.MoveFor(state, cmd.Verb)
	if !ok {
		return s.noMove(ctx, number, cmd, w, state)
	}
	if cmd.Verb == workflow.VerbDesign {
		if refine, ok := designFirst(w, state, m, is.Body); ok {
			return s.requestDesign(ctx, cmd, is, state, refine, m.To)
		}
	}
	if cmd.Verb == workflow.VerbStart {
		if waits, err := s.startWaits(ctx, is, w, state, cmd); waits || err != nil {
			return err
		}
	}
	return s.moveTicket(ctx, cmd, is, stateMove{From: state, To: m.To,
		Lead: fmt.Sprintf("✅ Moved from **%s** to **%s**.", state.Column, m.To.Column)})
}

// stateMove is a move of a ticket by command: from and to which state, by which event (empty for a
// person's move), and the reply, whose lead comes before the note on the agent and tail after it.
type stateMove struct {
	From, To   workflow.State
	Event      string
	Lead, Tail string
	// Record, when set, is a record the reply holds for the ticket's new stay, given its entry
	// (entryID) once the ticket has moved, or 0 when the stay cannot be read.
	Record func(entry int64) string
}

// moveTicket moves a ticket by command and answers once (replyNextOnce). It announces a run
// override for the agent the new state starts, sets the status, clears the agent label of the old
// state and logs the move. The reply says whether an agent starts, or that the ticket is paused.
// The agent runs after the dispatch, like for a move by label.
func (s *Service) moveTicket(ctx context.Context, cmd Command, is forge.Issue, m stateMove) error {
	number := is.Number
	var announced int64
	if m.To.OnEnter != nil {
		var err error
		if announced, err = s.announceOverride(ctx, number, cmd, m.To.OnEnter.Agent); err != nil {
			return err
		}
	}
	fields := []any{"issue", number, "from", m.From.ID, "to", m.To.ID, "author", cmd.Author}
	if m.Event != "" {
		fields = append(fields, "event", m.Event)
	}
	if err := s.setStatus(ctx, number, m.To.Label); err != nil {
		s.withdrawOverride(ctx, announced)
		s.Log.Error("move by command failed", append(fields, "error", err)...)
		return s.declineOnce(ctx, number, cmd, fmt.Sprintf("The move to **%s** failed: %s\n\n[Run log](%s). Post the command again to retry.", m.To.Column, oneLine(err.Error()), s.RunURL))
	}
	s.setAgentLabel(ctx, number, "") // a failure or question of the old state is not the new state's
	s.Log.Info("ticket moved by command", fields...)
	body := m.Lead
	switch {
	case is.HasLabel(labelPaused):
		body += "\n\nThe ticket is paused (`ai/paused`): no agent starts until `/ai resume`."
	case m.To.OnEnter != nil:
		body += fmt.Sprintf("\n\nThe `%s` agent works in this state; its report follows in a comment.", m.To.OnEnter.Agent)
	}
	if m.To.OnEnter == nil {
		body += ignoredOverride(cmd)
	}
	body += m.Tail
	if m.Record != nil {
		body += s.stayRecord(ctx, number, m)
	}
	return s.replyNextOnce(ctx, number, cmd, body, number, false)
}

// stayRecord is the record of m for the stay the ticket has just started (stateMove.Record). When the
// stay cannot be read, the failure is logged and Record gets entry 0.
func (s *Service) stayRecord(ctx context.Context, number int64, m stateMove) string {
	events, err := s.T.LabelEvents(ctx, number)
	entry := int64(0)
	if err == nil {
		entry = entryID(events, m.To.Label)
	}
	if entry == 0 {
		s.Log.Error("move by command not recorded: the new stay cannot be read", "issue", number, "to", m.To.ID, "error", err)
	}
	return m.Record(entry)
}

// startWaits refuses `/ai start` on a ticket that an open issue blocks, or on a part whose blockers
// cannot be read: the ticket stays where it is. A ticket that is not a part is recorded as waiting,
// and starts on its own once its blockers close with a merge (#490); one whose blockers cannot be read
// moves. It returns true when it answered the command. Only the command is guarded: a card moved by
// hand moves as before.
func (s *Service) startWaits(ctx context.Context, is forge.Issue, w workflow.Workflow, state workflow.State, cmd Command) (bool, error) {
	parent, open, err := nextactions.WaitsFor(ctx, s.T, is, w, state)
	if errors.Is(err, nextactions.ErrBlockersUnread) {
		s.Log.Warn("start not held: the blockers cannot be read", "issue", is.Number, "author", cmd.Author, "error", err)
		return false, nil
	}
	if err == nil && parent == 0 && len(open) > 0 {
		s.Log.Info("start refused: open issues block the ticket", "issue", is.Number, "blockers", open, "author", cmd.Author)
		s.leftWaiting(is.Number, open)
		flags := waitingFlags(cmd)
		if open.Elsewhere() {
			flags = ignoredOverride(cmd)
		}
		return true, s.declineOnce(ctx, is.Number, cmd, fmt.Sprintf(
			"⏳ This ticket waits for %s, the open issues that block it, so it stays in **%s**. %s "+
				"To start it anyway, remove the dependency on the platform, then comment `/ai start` again.%s\n\n%s",
			open, state.Column, startsLater(open), flags, waitingMarker(is.Number)))
	}
	if err != nil {
		s.Log.Error("start refused: the blockers cannot be read", "issue", parent, "part", is.Number, "author", cmd.Author, "error", err)
		return true, s.declineOnce(ctx, is.Number, cmd, fmt.Sprintf("Nothing moved: the blockers of this ticket could not be read (%s).\n\n[Run log](%s). Post the command again to retry.", oneLine(err.Error()), s.RunURL))
	}
	if len(open) == 0 {
		return false, nil
	}
	s.Log.Info("start refused: open issues block the part", "issue", parent, "part", is.Number, "blockers", open, "author", cmd.Author)
	return true, s.declineOnce(ctx, is.Number, cmd, fmt.Sprintf(
		"⏳ This part of #%d waits for %s, the open issues that block it, so it stays in **%s**.\n\n"+
			"It starts on `/ai start` once they are closed. To start it anyway, remove the dependency on the platform, then comment `/ai start` again.%s",
		parent, open, state.Column, ignoredOverride(cmd)))
}

// pullMoveText points a command written on a pull request to the ticket it implements.
func (s *Service) pullMoveText(ctx context.Context, number int64, name string) string {
	if ticket, err := s.Ticket(ctx, number); err == nil && ticket != number {
		return fmt.Sprintf("%s moves a ticket, not a pull request. Comment it on ticket #%d, which this pull request implements.", name, ticket)
	}
	return name + " moves a ticket, not a pull request, and this pull request is not linked to a ticket."
}

// noMove answers a move command that the ticket's workflow version has no move for from the state:
// the ticket may be there already (EC-2), or the reply lists the commands that work.
func (s *Service) noMove(ctx context.Context, number int64, cmd Command, w workflow.Workflow, state workflow.State) error {
	if cmd.Verb != workflow.VerbBack && w.MovesInto(cmd.Verb, state) {
		return s.replyNextOnce(ctx, number, cmd, refusal(fmt.Sprintf("This ticket is already in **%s**: nothing to move.", state.Column)), number, false)
	}
	if len(w.MoveCommands(state)) == 0 {
		return s.declineOnce(ctx, number, cmd, fmt.Sprintf("Workflow `%s` has no `/ai` command that moves a ticket out of **%s**.", w.Ref(), state.Column))
	}
	return s.declineOnce(ctx, number, cmd, fmt.Sprintf("`/ai %s` does not move a ticket out of **%s** in workflow `%s`.", cmd.Verb, state.Column, w.Ref())+moveList(w, state, " These do:"))
}

// moveList lists, after lead, the commands that move a ticket out of a state, for a refusal: empty
// when there are none.
func moveList(w workflow.Workflow, state workflow.State, lead string) string {
	moves := w.MoveCommands(state)
	if len(moves) == 0 {
		return ""
	}
	var list strings.Builder
	list.WriteString(lead + "\n\n")
	for _, m := range moves {
		fmt.Fprintf(&list, "- `/ai %s`: move it to **%s**\n", m.Verb, m.To.Column)
	}
	return list.String()
}

// resume handles "/ai resume": it removes ai/paused from the ticket (or the ticket a pull request
// implements); the agent due in its state starts when the dispatch goes on to run the state. A ticket
// whose deferred run still waits for the usage limit to reset gets ai/deferred back instead (EC-7).
func (s *Service) resume(ctx context.Context, number int64, cmd Command) error {
	if s.States == nil {
		return s.declineOnce(ctx, number, cmd, "`/ai resume` needs a repository with a workflow (`.ai-harness/project.yaml`).")
	}
	ticket, err := s.Ticket(ctx, number)
	if err != nil {
		return s.declineOnce(ctx, number, cmd, "This pull request is not linked to a ticket, so there is nothing to resume.")
	}
	is, err := s.T.GetIssue(ctx, ticket)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", ticket, err)
	}
	if !is.HasLabel(labelPaused) {
		return s.declineOnce(ctx, number, cmd, fmt.Sprintf("Ticket #%d is not paused, so there is nothing to resume.", ticket))
	}
	if err := s.removeLabelByName(ctx, ticket, labelPaused); err != nil {
		return err
	}
	s.Log.Info("ticket resumed", "issue", ticket, "author", cmd.Author)
	body := fmt.Sprintf("▶️ Resumed ticket #%d: `ai/paused` is removed.", ticket)
	comments, err := s.T.ListComments(ctx, ticket)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", ticket, err)
	}
	entry, err := s.stateEntry(ctx, is)
	if err != nil {
		return err
	}
	if d, ok := pendingDeferral(comments, s.Bot, ticket, entry); ok && d.until.After(s.now()) && is.Open {
		// The deferred run still waits for the reset (EC-7): the reconcile wakes it then.
		s.setAgentLabel(ctx, ticket, labelDeferred)
		s.Log.Info("resumed ticket waits for the usage limit to reset", "issue", ticket, "agent", d.agent, "until", d.until.UTC().Format(time.RFC3339))
		body += fmt.Sprintf("\n\nIts deferred `%s` run waits for the usage limit to reset at %s: the ticket has `ai/deferred` again, and the run starts by itself after that time. Comment `/ai retry` to run it now.", d.agent, agent.FormatReset(d.until))
	} else if _, state, ok := s.currentState(is); ok && state.OnEnter != nil && is.Open {
		body += fmt.Sprintf("\n\nThe `%s` agent starts now if it is due in **%s**.", state.OnEnter.Agent, state.Column)
	}
	return s.replyNextOnce(ctx, number, cmd, body, ticket, false)
}

// removeLabelByName takes an existing label off an issue.
func (s *Service) removeLabelByName(ctx context.Context, number int64, name string) error {
	s.changed(number)
	err := s.T.RemoveIssueLabel(ctx, number, name)
	switch {
	case errors.Is(err, forge.ErrNotFound):
		return fmt.Errorf("label %q does not exist; run harness sync-labels: %w", name, err)
	case err != nil:
		return fmt.Errorf("remove %s from #%d: %w", name, number, err)
	}
	return nil
}

// declineOnce answers a command that changed nothing, with no next-actions block and with the
// refusal marker.
func (s *Service) declineOnce(ctx context.Context, number int64, cmd Command, body string) error {
	return s.postOnce(ctx, number, cmd, replyBody(cmd, refusal(body)))
}

// replyNextOnce is replyNext with the reply kept to one: see postOnce.
func (s *Service) replyNextOnce(ctx context.Context, number int64, cmd Command, body string, ticket int64, closed bool) error {
	s.syncNext(ctx, ticket)
	return s.postOnce(ctx, number, cmd, nextactions.AppendTo(replyBody(cmd, body), s.nextBlock(ctx, ticket, number, closed)))
}

// postOnce posts the reply to a command. Two runs may answer the same command at once; after
// posting, a run re-reads the thread and deletes its reply when another one for the command is older.
func (s *Service) postOnce(ctx context.Context, number int64, cmd Command, text string) error {
	mine, err := s.T.Comment(ctx, number, text)
	if err != nil {
		return fmt.Errorf("reply to command %d: %w", cmd.CommentID, err)
	}
	older, err := s.olderReply(ctx, number, cmd, mine.ID)
	if err != nil {
		return err
	}
	if older {
		s.Log.Info("another run answered the command first", "issue", number, "command", cmd.CommentID)
		return s.T.DeleteComment(ctx, mine.ID)
	}
	return nil
}
