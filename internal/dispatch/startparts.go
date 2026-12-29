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
	r := s.startEach(ctx, number, parts, cmd)
	if r.started == "" {
		return s.declineOnce(ctx, number, cmd, "No part was started: `/ai start` moves a part only from where the command on the part would move it, and only once no open issue blocks it.\n\n"+r.skipped+ignoredOverride(cmd)+r.waiting)
	}
	body := "✅ Started the parts of this ticket:\n\n" + r.started
	if r.skipped != "" {
		body += "\nNot started:\n\n" + r.skipped
	}
	if r.agents {
		body += "\nThe agent of each started part reports in a comment on the part."
	} else {
		body += ignoredOverride(cmd)
	}
	return s.replyNextOnce(ctx, number, cmd, body+r.waiting, number, false)
}

// partStarts is what startEach did: a list line for each part it started and each it did not, the
// waiting records of the parts left to wait for their blockers (waitingMarker), and whether the agent
// of a started part is due to run in this job.
type partStarts struct {
	started, skipped, waiting string
	agents                    bool
}

// startEach starts each part of a split ticket as `/ai start` on the part would (startPart). A part
// is tried even when an earlier one failed to move.
func (s *Service) startEach(ctx context.Context, parent int64, parts []forge.Issue, cmd Command) partStarts {
	var started, skipped, waiting strings.Builder
	agents := false
	for _, p := range parts {
		line, ran, moved, waits := s.startPart(ctx, parent, p, cmd)
		if waits {
			waiting.WriteString("\n" + waitingMarker(p.Number))
		}
		if !moved {
			fmt.Fprintf(&skipped, "- #%d %s: %s\n", p.Number, p.Title, line)
			continue
		}
		fmt.Fprintf(&started, "- #%d %s: %s\n", p.Number, p.Title, line)
		agents = agents || ran
	}
	return partStarts{started: started.String(), skipped: skipped.String(), waiting: waiting.String(), agents: agents}
}

// startPart moves one part of a split ticket as `/ai start` on the part would. It returns the line
// that says what happened, whether the part's agent is due to start in this job, whether the part
// moved, and whether it waits for open blockers (then the reply records it, waitingMarker). A failed
// move is logged and reported in the line: it does not stop the other parts.
func (s *Service) startPart(ctx context.Context, parent int64, p forge.Issue, cmd Command) (line string, ran, moved, waits bool) {
	m, state, why := s.startMove(p)
	if why != "" {
		return why, false, false, false
	}
	open, err := nextactions.OpenBlockers(ctx, s.T, p.Number)
	if err != nil {
		s.Log.Error("part not started: its blockers cannot be read", "issue", parent, "part", p.Number, "error", err)
		return fmt.Sprintf("not moved: its blockers could not be read (%s).", oneLine(err.Error())), false, false, false
	}
	if len(open) > 0 {
		s.Log.Info("part waits for its blockers", "issue", parent, "part", p.Number, "blockers", open)
		return fmt.Sprintf("waits for %s.", nextactions.Refs(open)), false, false, true
	}
	var announced int64
	if m.To.OnEnter != nil {
		var err error
		if announced, err = s.announceOverride(ctx, p.Number, cmd, m.To.OnEnter.Agent); err != nil {
			s.Log.Error("part not started", "issue", parent, "part", p.Number, "error", err)
			return fmt.Sprintf("not moved: %s.", oneLine(err.Error())), false, false, false
		}
	}
	line, ran, err = s.movePart(ctx, parent, p, state, m)
	if err != nil {
		s.withdrawOverride(ctx, announced)
		s.Log.Error("part not started", "issue", parent, "part", p.Number, "from", state.ID, "to", m.To.ID, "error", err)
		return fmt.Sprintf("the move to **%s** failed: %s.", m.To.Column, oneLine(err.Error())), false, false, false
	}
	if cmd.Author == "" { // the engine's split under `auto` (#588), with no person's command
		s.Log.Info("part started by the engine", "issue", parent, "part", p.Number, "from", state.ID, "to", m.To.ID)
	} else {
		s.Log.Info("part started by command", "issue", parent, "part", p.Number, "from", state.ID, "to", m.To.ID, "author", cmd.Author)
	}
	return line, ran, true, false
}

// startMove returns the move `/ai start` on a part would make from where the part is. When there is
// none, or the part is closed, ignored or has an agent working, why says so.
func (s *Service) startMove(p forge.Issue) (m workflow.Move, state workflow.State, why string) {
	switch {
	case !p.Open:
		return m, state, "closed."
	case p.HasLabel(labelIgnore):
		return m, state, "marked `harness/ignore`."
	case p.HasLabel(labelWorking):
		return m, state, "an agent is working on it."
	}
	w, state, ok := s.currentState(p)
	if !ok {
		return m, state, "it has no workflow status."
	}
	m, ok = w.MoveFor(state, workflow.VerbStart)
	switch {
	case !ok && w.MovesInto(workflow.VerbStart, state):
		return m, state, fmt.Sprintf("already in **%s**.", state.Column)
	case !ok:
		return m, state, fmt.Sprintf("in **%s**, which `/ai start` does not move a ticket out of.", state.Column)
	}
	return m, state, ""
}

// movePart makes the move m of a part of a split ticket and queues the agent of the new state to run
// in this job (RunOpened), unless the part is paused or the job runs no agent (noAgents). It returns the
// line that says what happened and whether the agent is queued.
func (s *Service) movePart(ctx context.Context, parent int64, p forge.Issue, from workflow.State, m workflow.Move) (string, bool, error) {
	if err := s.setStatus(ctx, p.Number, m.To.Label); err != nil {
		return "", false, err
	}
	s.setAgentLabel(ctx, p.Number, "") // a failure or question of the old state is not the new state's
	s.syncNext(ctx, p.Number)
	line := fmt.Sprintf("moved from **%s** to **%s**", from.Column, m.To.Column)
	switch {
	case m.To.OnEnter == nil:
		return line + ".", false, nil
	case p.HasLabel(labelPaused):
		return line + "; it is paused (`ai/paused`), so no agent starts until `/ai resume` on it.", false, nil
	case s.noAgents && !s.LabelJobs:
		return line + fmt.Sprintf(", but this platform starts no job on the engine's label change: comment `/ai retry` on #%d to start the `%s` agent.", p.Number, m.To.OnEnter.Agent), false, nil
	case s.noAgents: // the job of the label change runs it
		return line + fmt.Sprintf("; the `%s` agent starts.", m.To.OnEnter.Agent), false, nil
	}
	// A ticket that starts on its own account (parent is the ticket) runs as the engine's: nobody asked
	// for it in this job, so it starts only while the job has its time (TD-4 of #490).
	if o := (openedPart{ticket: parent, part: p.Number, engine: parent == p.Number}); !slices.Contains(s.opened, o) {
		s.opened = append(s.opened, o)
	}
	return line + fmt.Sprintf("; the `%s` agent starts.", m.To.OnEnter.Agent), true, nil
}
