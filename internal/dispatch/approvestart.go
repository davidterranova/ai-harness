package dispatch

import (
	"context"
	"errors"
	"fmt"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// approveAndStart is `/ai approve --start` on a ticket with no split, when the state it is approved
// to (next) has the `/ai start` move m: it approves the ticket, then makes that move as `/ai start`
// would, its blocker check included, and answers once (FR-2, FR-4 of #428). The `--model` and
// `--effort` go to the agent of the state the ticket ends in (FR-5). When open issues block the
// ticket, their blockers cannot be read, or the start fails, the ticket stays approved in next and
// the reply says why (EC-2, EC-6).
func (s *Service) approveAndStart(ctx context.Context, cmd Command, is forge.Issue, w workflow.Workflow, next workflow.State, m workflow.Move, verdictNote string) error {
	number := is.Number
	parent, open, blockErr := nextactions.WaitsFor(ctx, s.T, is, w, next)
	switch {
	case errors.Is(blockErr, nextactions.ErrBlockersUnread): // A-4 of #490: the start is not held
		s.Log.Warn("start after approval not held: the blockers cannot be read", "issue", number, "author", cmd.Author, "error", blockErr)
		blockErr = nil
	case blockErr != nil:
		s.Log.Error("start after approval refused: the blockers cannot be read", "issue", parent, "part", number, "author", cmd.Author, "error", blockErr)
	case len(open) > 0 && parent == 0:
		s.Log.Info("start after approval refused: open issues block the ticket", "issue", number, "blockers", open, "author", cmd.Author)
	case len(open) > 0:
		s.Log.Info("start after approval refused: open issues block the part", "issue", parent, "part", number, "blockers", open, "author", cmd.Author)
	}
	starts := blockErr == nil && len(open) == 0
	end := next
	if starts {
		end = m.To
	}
	var announced int64
	if end.OnEnter != nil {
		var err error
		if announced, err = s.announceOverride(ctx, number, cmd, end.OnEnter.Agent); err != nil {
			return err
		}
	}
	if err := s.setStatus(ctx, number, next.Label); err != nil {
		s.withdrawOverride(ctx, announced)
		return err
	}
	s.setAgentLabel(ctx, number, "")
	approved := fmt.Sprintf("✅ Approved: the ticket moves to **%s**.", next.Column)
	flags := ""
	if end.OnEnter == nil {
		flags = ignoredOverride(cmd)
	}
	switch {
	case blockErr != nil:
		return s.replyNext(ctx, number, cmd, approved+fmt.Sprintf("\n\nNot started: the blockers of this ticket could not be read (%s), so it stays in **%s**. [Run log](%s). Comment `/ai start` to start it.",
			oneLine(blockErr.Error()), next.Column, s.RunURL)+flags+verdictNote, number, false)
	case len(open) > 0 && parent == 0:
		s.leftWaiting(number, open)
		if !open.Elsewhere() { // else it does not start on its own
			flags += waitingFlags(cmd)
		}
		return s.replyNext(ctx, number, cmd, approved+fmt.Sprintf("\n\n⏳ Not started: this ticket waits for %s, the open issues that block it, so it stays in **%s**. "+
			"%s To start it anyway, remove the dependency on the platform, then comment `/ai start`.",
			open, next.Column, startsLater(open))+flags+verdictNote+"\n\n"+waitingMarker(number), number, false)
	case len(open) > 0:
		return s.replyNext(ctx, number, cmd, approved+fmt.Sprintf("\n\n⏳ Not started: this part of #%d waits for %s, the open issues that block it, so it stays in **%s**. "+
			"It starts on `/ai start` once they are closed. To start it anyway, remove the dependency on the platform, then comment `/ai start`.",
			parent, open, next.Column)+flags+verdictNote, number, false)
	}
	// The start is logged as a move by `/ai start` is (NFR-3 of #428).
	fields := []any{"issue", number, "from", next.ID, "to", m.To.ID, "author", cmd.Author}
	if err := s.setStatus(ctx, number, m.To.Label); err != nil {
		s.withdrawOverride(ctx, announced)
		s.Log.Error("start after approval failed", append(fields, "error", err)...)
		return s.replyNext(ctx, number, cmd, approved+fmt.Sprintf("\n\nNot started: the move to **%s** failed: %s\n\n[Run log](%s). The ticket stays approved in **%s**: comment `/ai start` to start it.",
			m.To.Column, oneLine(err.Error()), s.RunURL, next.Column)+ignoredOverride(cmd)+verdictNote, number, false)
	}
	s.Log.Info("ticket moved by command", fields...)
	body := fmt.Sprintf("✅ Approved and started: the ticket moves to **%s**, then to **%s**.", next.Column, m.To.Column)
	switch {
	case is.HasLabel(labelPaused):
		body += "\n\nThe ticket is paused (`ai/paused`): no agent starts until `/ai resume`."
	case m.To.OnEnter != nil:
		body += fmt.Sprintf("\n\nThe `%s` agent works in this state; its report follows in a comment.", m.To.OnEnter.Agent)
	}
	return s.replyNext(ctx, number, cmd, body+flags+verdictNote, number, false)
}

// startApprovedParts is the start of `/ai approve --start` on a split: it starts each part as `/ai
// start` on the split ticket does (startEach), and leaves the others where they were created (FR-3 of
// #428). It returns the reply's section on the start, whether an agent starts, and the waiting records
// of the parts left to wait, for the end of the reply.
func (s *Service) startApprovedParts(ctx context.Context, parent int64, parts []forge.Issue, cmd Command, w workflow.Workflow, next workflow.State) (string, bool, string) {
	if _, ok := w.MoveFor(next, workflow.VerbStart); !ok {
		return nothingToStartLine(w, next) + "\n\n", false, ""
	}
	r := s.startEach(ctx, parent, parts, cmd)
	if r.started == "" {
		return "Not started (`--start`): no part could be started.\n\n" + r.skipped + "\n", false, r.waiting
	}
	section := "Started:\n\n" + r.started
	if r.skipped != "" {
		section += "\nNot started:\n\n" + r.skipped
	}
	if r.agents {
		section += "\nThe agent of each started part reports in a comment on the part.\n"
	}
	return section + "\n", r.agents, r.waiting
}

// nothingToStart is what the reply to `/ai approve --start` says when the approved state has no
// `/ai start` move (EC-5 of #428); empty without `--start`.
func nothingToStart(cmd Command, w workflow.Workflow, next workflow.State) string {
	if !cmd.Override.Start {
		return ""
	}
	return "\n\n" + nothingToStartLine(w, next)
}

func nothingToStartLine(w workflow.Workflow, next workflow.State) string {
	return fmt.Sprintf("Nothing to start (`--start`): workflow `%s` has no `/ai start` move out of **%s**.", w.Ref(), next.Column)
}
