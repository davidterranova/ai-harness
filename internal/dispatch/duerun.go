package dispatch

import (
	"context"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// stateDecision is what is due of the state a ticket is in.
type stateDecision struct {
	// entry is the ticket's stay in the state (entryID).
	entry int64
	// round is the round of the state's agent that is due, 0 for none, and answer the answer it reads.
	round  int
	answer *forge.Comment
	// fix is the fix round of this stay; the state's agent is not due while there is one.
	fix fixResume
	// notice says why the agent that would be due does not start; the job posts it once.
	notice string
}

// stateDue decides, only by reading, whether the agent of the ticket's state, or the rest of a fix
// round, is due: the one decision of the job (RunState) and of the label needs/you (turnFacts). The state
// must start an agent.
func (s *Service) stateDue(ctx context.Context, is forge.Issue, w workflow.Workflow, state workflow.State, events []forge.LabelEvent, comments []forge.Comment) (stateDecision, error) {
	if s.setByPerson(state.Label, events) {
		return stateDecision{}, nil // board sync reverts the move
	}
	d := stateDecision{entry: entryID(events, state.Label)}
	if d.fix = s.fixRoundDue(is.Number, w, state, d.entry, comments); d.fix.claimed {
		return d, nil
	}
	round, answer, err := s.due(ctx, comments, state.OnEnter.Agent, d.entry)
	if err != nil || round == 0 {
		return d, err
	}
	// Only the agent's role is read, which no question policy changes.
	a, err := s.agentFor(state.OnEnter, s.repoPolicy())
	if err != nil {
		return d, err
	}
	wait := false
	switch {
	case a.CanReview:
		wait, d.notice, err = s.nothingToReview(ctx, is.Number, d.entry, comments)
	case a.CanDesign || a.CanUX:
		wait, d.notice = s.needsRefinement(is, d.entry, comments)
	}
	if err != nil || wait {
		return d, err
	}
	d.round, d.answer = round, answer
	return d, nil
}
