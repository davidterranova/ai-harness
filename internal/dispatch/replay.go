package dispatch

import (
	"context"
	"errors"
	"fmt"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// A replay rebuilds the request an agent run made, so that `harness eval` can run it again with a
// candidate configuration (#394, O-1). The Service it runs on reads the ticket's history as it was
// before the run (a read-only view the eval builds), and Dir and States.Work are a scratch checkout of
// the commit the run saw. The review path, the first refinement (#403) and the implementer's first run
// (#402) replay.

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
var ErrReplayUnsupported = errors.New("only the reviewer's runs, the first refinement and the implementer's first run can be replayed")

// ReplayRequest rebuilds the request of the run spec names with the code a real run uses: the state
// of the ticket's pinned workflow version whose agent spec names, with its prompt override, and the
// task gathered as the real run gathers it (gatherReview, gatherRefine, gatherWork), ending with its limits section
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
	comments, err := s.T.ListComments(ctx, is.Number)
	if err != nil {
		return Replay{}, fmt.Errorf("list comments of #%d: %w", is.Number, err)
	}
	policy, err := s.ticketPolicy(ctx, is.Number, comments)
	if err != nil {
		return Replay{}, err
	}
	a, err := s.agentFor(state.OnEnter, policy)
	if err != nil {
		return Replay{}, err
	}
	if a.CanRefine && spec.Round > 1 {
		// The forge keeps no history of the description: only the first refinement, which started from
		// the author's request, can be rebuilt as it was.
		return Replay{}, fmt.Errorf("replay #%d: refinement %d: only the first refinement replays: %w", spec.Ticket, spec.Round, ErrReplayUnsupported)
	}
	r := &stateRun{s: s, is: is, w: w, state: state, agent: a, comments: comments, policy: policy}
	switch {
	case a.CanReview:
		return r.replayReview(ctx, spec)
	case a.CanRefine:
		return r.replayRefine(ctx)
	case a.CanOpenPR && !a.CanReproduce && !a.CanRefine && !a.CanDesign:
		return r.replayWork(ctx, spec)
	}
	return Replay{}, fmt.Errorf("replay #%d with %s: %w", spec.Ticket, a.Name, ErrReplayUnsupported)
}

// replayReview rebuilds a review's request: the checkout is the reviewed commit.
func (r *stateRun) replayReview(ctx context.Context, spec ReplaySpec) (Replay, error) {
	s, is := r.s, r.is
	pr, err := s.pullForIssue(ctx, is.Number)
	if err != nil {
		return Replay{}, fmt.Errorf("nothing to review: %w", err)
	}
	reviewed, err := s.States.Work.HeadCommit(ctx)
	if err != nil {
		return Replay{}, fmt.Errorf("read the commit under review: %w", err)
	}
	in, err := r.gatherReview(ctx, pr, reviewed)
	if err != nil {
		return Replay{}, err
	}
	if spec.Round > 0 && in.round != spec.Round {
		return Replay{}, fmt.Errorf("replay #%d: the history before the run gives round %d, not %d", spec.Ticket, in.round, spec.Round)
	}
	return r.replayOf(ctx, in.task)
}

// replayWork rebuilds the request of an implementer's first run (#402, A-2): the checkout is the commit
// its branch started from, the branch is new (not resumed) and nothing is merged into it, and the
// ticket has no pull request yet. The round and the answer come from the history before the run, as
// the real run's due reads them.
func (r *stateRun) replayWork(ctx context.Context, spec ReplaySpec) (Replay, error) {
	s, is := r.s, r.is
	if spec.Round != 1 {
		return Replay{}, fmt.Errorf("replay #%d: only the first %s run replays, not round %d", spec.Ticket, r.agent.Name, spec.Round)
	}
	events, err := s.T.LabelEvents(ctx, is.Number)
	if err != nil {
		return Replay{}, fmt.Errorf("label events of #%d: %w", is.Number, err)
	}
	round, answer, err := s.due(ctx, r.comments, r.agent.Name, entryID(events, r.state.Label))
	if err != nil {
		return Replay{}, err
	}
	if round != spec.Round {
		return Replay{}, fmt.Errorf("replay #%d: the history before the run gives round %d, not %d", spec.Ticket, round, spec.Round)
	}
	r.answer = answer
	branch, err := s.workBranch(ctx, is, r.w)
	if err != nil {
		return Replay{}, err
	}
	// Nothing was merged into a new branch, so the merge part is empty whatever the base.
	in, err := r.gatherWork(ctx, branch, false, false, "", gitops.MergeResult{})
	if err != nil {
		return Replay{}, err
	}
	return r.replayOf(ctx, r.withCIKept(in.task))
}

// replayOf is the request a real run sends with the task t: fitted, with its limits section.
// The full texts of its cut parts go to ctx's run scope, which the caller opens (OpenTexts) and
// removes once it has run the request; without one, the notes name no file.
func (r *stateRun) replayOf(ctx context.Context, t task) (Replay, error) {
	s, a := r.s, r.agent
	f, _, err := s.fitTask(ctx, t, a, nil)
	if err != nil {
		return Replay{}, err
	}
	text := f.text
	var texts string
	if rt := textsOf(ctx); rt != nil {
		texts = rt.path()
	}
	req := agent.Request{Agent: a, Dir: s.Dir, Delegation: s.delegationFor(a), Task: text, StopHook: s.stopHookFor(a), Texts: texts,
		Log: s.Log.With("issue", r.is.Number, "agent", a.Name)}
	return Replay{Request: req, CurrentText: true}, nil
}

// replayRefine rebuilds a first refinement's request as the real refine does. Before the first
// refinement the description was the author's request, which a refined description keeps collapsed
// (splitBody): the replay reads the ticket with that request as its description. The first round has
// no answer.
func (r *stateRun) replayRefine(ctx context.Context) (Replay, error) {
	base, err := r.s.T.DefaultBranch(ctx)
	if err != nil {
		return Replay{}, fmt.Errorf("default branch: %w", err)
	}
	_, r.is.Body = splitBody(r.is.Body)
	return r.replayOf(ctx, r.gatherRefine(base).task)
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
