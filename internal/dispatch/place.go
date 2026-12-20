package dispatch

import (
	"context"
	"fmt"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// placeNew places a new issue, one with no status label yet, under the repository's `autonomy: auto`
// in the state the board sync places it in (FR-9 of #438, A-13): Refinement, on a version whose first
// state starts no agent and lets a person move it there. The refiner then starts in this job (FR-18),
// with no wait for the label event, which GitHub does not raise for the bot. Below `auto`, or when the
// entry state is the first state (a bug in Triage, EC-18), the board sync places it as before. It
// returns the issue as it is now, and whether it placed it.
func (s *Service) placeNew(ctx context.Context, is forge.Issue) (forge.Issue, bool, error) {
	proj := s.States.Project
	if !is.Open || is.IsPull || is.HasLabel(labelIgnore) || proj.Autonomy != project.AutonomyAuto {
		return is, false, nil
	}
	for _, l := range is.Labels {
		if strings.HasPrefix(l, workflow.StatusPrefix) {
			return is, false, nil
		}
	}
	ch := proj.WorkflowFor(is.Labels, s.States.Catalog)
	if ch.Problem != "" {
		return is, false, nil // the board sync tells the ticket why
	}
	w, _ := s.States.Catalog.Get(ch.Ref)
	entry := proj.EntryState(w)
	if entry.ID == w.FirstState().ID {
		return is, false, nil
	}
	if !is.HasLabel(ch.Ref.Label()) {
		if err := s.addLabelByName(ctx, is.Number, ch.Ref.Label()); err != nil {
			return is, false, fmt.Errorf("pin #%d to %s: %w", is.Number, ch.Ref, err)
		}
	}
	if err := s.setStatus(ctx, is.Number, entry.Label); err != nil {
		return is, false, fmt.Errorf("place #%d in %s: %w", is.Number, entry.Column, err)
	}
	s.Log.Info("ticket moved by the engine", "issue", is.Number, "from", w.FirstState().ID, "to", entry.ID, "event", eventPlaced, "workflow", ch.Ref.String())
	placed, err := s.T.GetIssue(ctx, is.Number)
	if err != nil {
		return is, false, fmt.Errorf("get issue #%d: %w", is.Number, err)
	}
	return placed, true, nil
}

// eventPlaced names the placement of FR-9 in the log and in its marker, as `auto_approved` and
// `auto_started` name the other engine-made moves (NFR-4).
const eventPlaced = "placed"

// notePlacement comments on a placement this job made (FR-17): where the issue went and why, how to
// steer, and, when agent a does not start in this job, that it did not (FR-19). The note is the board
// sync's (project.PlacementNote), so a placement both made is noted once: when a bot comment holds its
// marker already, only the not-started line is posted, and nothing when a starts (NFR-3).
func (s *Service) notePlacement(ctx context.Context, number int64, w workflow.Workflow, state workflow.State, a agent.Agent, left time.Duration, starts bool) error {
	noted, err := s.autoMoveMade(ctx, number, project.PlacementMarker(w, state))
	if err != nil {
		return err
	}
	var parts []string
	if !noted {
		parts = append(parts, project.PlacementNote(w, state))
	}
	if !starts {
		parts = append(parts, s.notStartedLine(number, a, left))
	}
	if len(parts) == 0 {
		return nil
	}
	if _, err := s.T.Comment(ctx, number, strings.Join(parts, "\n\n")); err != nil {
		return fmt.Errorf("comment on the placement of #%d: %w", number, err)
	}
	return nil
}
