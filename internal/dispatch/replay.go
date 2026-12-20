package dispatch

import (
	"context"
	"errors"
	"fmt"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// A replay rebuilds the request an agent run made, so that `harness eval` can run it again with a
// candidate configuration (#394, O-1). The Service it runs on reads the ticket's history as it was
// before the run (a read-only view the eval builds), and Dir and States.Work are a scratch checkout of
// the commit the run saw. The review path and the first refinement replay (#403).

// ReplaySpec names the run to rebuild: the ticket, the agent of the state that ran, and its round.
type ReplaySpec struct {
	Ticket int64
	Agent  string
	Round  int
}

// Replay is a rebuilt run: the request a real run of the state makes, and what the rebuild could not
// take as it was at the time.
type Replay struct {
	Request agent.Request
	// CurrentText is set when the rebuild used the description and the comments as they are now: the
	// forge keeps no history of their edits, so an edit after the run is in the task (EC-2).
	CurrentText bool
}

// ErrReplayUnsupported is a replay of an agent this version cannot rebuild.
var ErrReplayUnsupported = errors.New("only the reviewer's runs and the first refinement can be replayed")

// ReplayRequest rebuilds the request of the run spec names with the code a real run uses: the state
// of the ticket's pinned workflow version whose agent spec names, with its prompt override, and the
// task gathered as the real run gathers it (gatherReview, gatherRefine), ending with its limits section
// and fitted. A refiner replays its first refinement only (spec.Round 0 or 1).
// It writes nothing to the forge, runs no agent, and checks out nothing: the checkout is the
// caller's. It does run the repository's checks in Dir, as the real run does (FR-7), so the caller
// must keep tokens out of that environment.
func (s *Service) ReplayRequest(ctx context.Context, spec ReplaySpec) (Replay, error) {
	if s.States == nil {
		return Replay{}, errors.New("replay needs a workflow catalog")
	}
	is, err := s.T.GetIssue(ctx, spec.Ticket)
	if err != nil {
		return Replay{}, fmt.Errorf("get issue #%d: %w", spec.Ticket, err)
	}
	w, state, err := replayState(s.States.Catalog, is, spec.Agent)
	if err != nil {
		return Replay{}, err
	}
	a, err := s.agentFor(state.OnEnter)
	if err != nil {
		return Replay{}, err
	}
	if !a.CanReview && !a.CanRefine {
		return Replay{}, fmt.Errorf("replay #%d with %s: %w", spec.Ticket, a.Name, ErrReplayUnsupported)
	}
	if a.CanRefine && spec.Round > 1 {
		// The forge keeps no history of the description: only the first refinement, which started from
		// the author's request, can be rebuilt as it was.
		return Replay{}, fmt.Errorf("replay #%d: refinement %d: only the first refinement replays: %w", spec.Ticket, spec.Round, ErrReplayUnsupported)
	}
	comments, err := s.T.ListComments(ctx, is.Number)
	if err != nil {
		return Replay{}, fmt.Errorf("list comments of #%d: %w", is.Number, err)
	}
	r := &stateRun{s: s, is: is, w: w, state: state, agent: a, comments: comments}
	var t task
	if a.CanRefine {
		t, err = r.replayRefine(ctx)
	} else {
		t, err = r.replayReview(ctx, spec)
	}
	if err != nil {
		return Replay{}, err
	}
	text, _, _, err := s.fitTask(t, a)
	if err != nil {
		return Replay{}, err
	}
	req := agent.Request{Agent: a, Dir: s.Dir, Delegation: s.delegationFor(a), Task: text}
	return Replay{Request: req, CurrentText: true}, nil
}

// replayReview gathers a review round's task as the real review does, with the commit under review
// checked out in States.Work, and checks that the history before the run gives spec's round.
func (r *stateRun) replayReview(ctx context.Context, spec ReplaySpec) (task, error) {
	s := r.s
	pr, err := s.pullForIssue(ctx, r.is.Number)
	if err != nil {
		return nil, fmt.Errorf("nothing to review: %w", err)
	}
	reviewed, err := s.States.Work.HeadCommit(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the commit under review: %w", err)
	}
	in, err := r.gatherReview(ctx, pr, reviewed)
	if err != nil {
		return nil, err
	}
	if spec.Round > 0 && in.round != spec.Round {
		return nil, fmt.Errorf("replay #%d: the history before the run gives round %d, not %d", spec.Ticket, in.round, spec.Round)
	}
	return in.task, nil
}

// replayRefine gathers a first refinement's task as the real refine does. Before the first refinement
// the description was the author's request, which a refined description keeps collapsed (splitBody):
// the replay reads the ticket with that request as its description. The first round has no answer.
func (r *stateRun) replayRefine(ctx context.Context) (task, error) {
	base, err := r.s.T.DefaultBranch(ctx)
	if err != nil {
		return nil, fmt.Errorf("default branch: %w", err)
	}
	_, r.is.Body = splitBody(r.is.Body)
	return r.gatherRefine(base).task, nil
}

// replayState is the state of the ticket's pinned workflow version that the agent runs in: the first
// one whose on_enter names it. A closed ticket is in no such state any more, so its status is not used.
func replayState(cat workflow.Catalog, is forge.Issue, name string) (workflow.Workflow, workflow.State, error) {
	for _, l := range is.Labels {
		wname, version, ok := workflow.ParseLabel(l)
		if !ok || version == 0 {
			continue
		}
		w, ok := cat.Get(workflow.Ref{Name: wname, Version: version})
		if !ok {
			return workflow.Workflow{}, workflow.State{}, fmt.Errorf("#%d: workflow %s@%d is not in the catalog", is.Number, wname, version)
		}
		for _, st := range w.States {
			if st.OnEnter != nil && st.OnEnter.Agent == name {
				return w, st, nil
			}
		}
		return workflow.Workflow{}, workflow.State{}, fmt.Errorf("#%d: no state of %s starts the %s agent", is.Number, w.Ref(), name)
	}
	return workflow.Workflow{}, workflow.State{}, fmt.Errorf("#%d has no pinned workflow version", is.Number)
}
