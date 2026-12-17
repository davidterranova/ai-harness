package dispatch

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// startParts handles `/ai start` on a ticket in its workflow's split state: it moves each part that
// `/ai start` moves from where it is (a part waiting in Todo) as the command on the part would, and
// leaves the other parts as they are, among them the parts an open issue blocks. The reply lists what
// moved and why the rest did not. A part is tried even when an earlier one failed to move.
//
// The agents of the moved parts start in this job after the dispatch (RunOpened), one after another:
// on GitHub a part's label event starts no workflow. On Gitea each label event may start a job of its
// own sooner, and claimRun lets only one run of a part win.
func (s *Service) startParts(ctx context.Context, number int64, cmd Command) error {
	parts, err := s.partsOf(ctx, number)
	if err != nil {
		return err
	}
	if len(parts) == 0 {
		return s.declineOnce(ctx, number, cmd, "This ticket is split, but it has no parts to start.")
	}
	var started, skipped strings.Builder
	agents := false
	for _, p := range parts {
		line, ran, moved := s.startPart(ctx, number, p, cmd)
		if !moved {
			fmt.Fprintf(&skipped, "- #%d %s: %s\n", p.Number, p.Title, line)
			continue
		}
		fmt.Fprintf(&started, "- #%d %s: %s\n", p.Number, p.Title, line)
		agents = agents || ran
	}
	if started.Len() == 0 {
		return s.declineOnce(ctx, number, cmd, "No part was started: `/ai start` moves a part only from where the command on the part would move it, and only once no open issue blocks it.\n\n"+skipped.String()+ignoredOverride(cmd))
	}
	body := "✅ Started the parts of this ticket:\n\n" + started.String()
	if skipped.Len() > 0 {
		body += "\nNot started:\n\n" + skipped.String()
	}
	if agents {
		body += "\nThe agent of each started part reports in a comment on the part."
	} else {
		body += ignoredOverride(cmd)
	}
	return s.replyNextOnce(ctx, number, cmd, body, number, false)
}

// startPart moves one part of a split ticket as `/ai start` on the part would. It returns the line
// that says what happened, whether the part's agent is due to start in this job, and whether the
// part moved. A failed move is logged and reported in the line: it does not stop the other parts.
func (s *Service) startPart(ctx context.Context, parent int64, p forge.Issue, cmd Command) (line string, ran, moved bool) {
	switch {
	case !p.Open:
		return "closed.", false, false
	case p.HasLabel(labelIgnore):
		return "marked `harness/ignore`.", false, false
	case p.HasLabel(labelWorking):
		return "an agent is working on it.", false, false
	}
	w, state, ok := s.currentState(p)
	if !ok {
		return "it has no workflow status.", false, false
	}
	m, ok := w.MoveFor(state, workflow.VerbStart)
	switch {
	case !ok && w.MovesInto(workflow.VerbStart, state):
		return fmt.Sprintf("already in **%s**.", state.Column), false, false
	case !ok:
		return fmt.Sprintf("in **%s**, which `/ai start` does not move a ticket out of.", state.Column), false, false
	}
	open, err := nextactions.OpenBlockers(ctx, s.T, p.Number)
	if err != nil {
		s.Log.Error("part not started: its blockers cannot be read", "issue", parent, "part", p.Number, "error", err)
		return fmt.Sprintf("not moved: its blockers could not be read (%s).", oneLine(err.Error())), false, false
	}
	if len(open) > 0 {
		s.Log.Info("part waits for its blockers", "issue", parent, "part", p.Number, "blockers", open)
		return fmt.Sprintf("waits for %s.", nextactions.Refs(open)), false, false
	}
	var announced int64
	if m.To.OnEnter != nil {
		var err error
		if announced, err = s.announceOverride(ctx, p.Number, cmd, m.To.OnEnter.Agent); err != nil {
			s.Log.Error("part not started", "issue", parent, "part", p.Number, "error", err)
			return fmt.Sprintf("not moved: %s.", oneLine(err.Error())), false, false
		}
	}
	if err := s.setStatus(ctx, p.Number, m.To.Label); err != nil {
		s.withdrawOverride(ctx, announced)
		s.Log.Error("part not started", "issue", parent, "part", p.Number, "from", state.ID, "to", m.To.ID, "error", err)
		return fmt.Sprintf("the move to **%s** failed: %s.", m.To.Column, oneLine(err.Error())), false, false
	}
	s.setAgentLabel(ctx, p.Number, "") // a failure or question of the old state is not the new state's
	s.syncNext(ctx, p.Number)
	s.Log.Info("part started by command", "issue", parent, "part", p.Number, "from", state.ID, "to", m.To.ID, "author", cmd.Author)
	line = fmt.Sprintf("moved from **%s** to **%s**", state.Column, m.To.Column)
	switch {
	case m.To.OnEnter == nil:
		return line + ".", false, true
	case p.HasLabel(labelPaused):
		return line + "; it is paused (`ai/paused`), so no agent starts until `/ai resume` on it.", false, true
	}
	if o := (openedPart{ticket: parent, part: p.Number}); !slices.Contains(s.opened, o) {
		s.opened = append(s.opened, o)
	}
	return line + fmt.Sprintf("; the `%s` agent starts.", m.To.OnEnter.Agent), true, true
}
