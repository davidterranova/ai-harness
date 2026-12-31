package nextactions

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// The one rule on who has to act on a ticket (TD-1 of #715). The label needs/you (needsyou.go) and the
// "Expected next step" of the block (Ticket.expected) both read it. It names no state, so it holds for
// every published workflow version.

// Turn says who has to act on a ticket.
type Turn int

const (
	// TurnUnknown is the answer when a fact is missing: the label stays as it is.
	TurnUnknown Turn = iota
	// TurnPerson is a ticket that waits for a person.
	TurnPerson
	// TurnOther is a ticket that waits for no person: an agent works or is due, or the ticket is in a
	// queue, split or closed.
	TurnOther
)

// Facts answers what the ticket itself does not say. It never writes. The dispatch package implements it
// (Service.TurnFacts), with the checks the engine acts on.
type Facts interface {
	// AgentDue tells whether the agent of the ticket's state st is due and, when it is, whether a job
	// will start it.
	AgentDue(ctx context.Context, is forge.Issue, w workflow.Workflow, st workflow.State) (due, starts bool, err error)
	// OpenPull is the open pull request that implements the ticket; ok is false when there is none.
	OpenPull(ctx context.Context, ticket int64) (pr forge.PullRequest, ok bool, err error)
	// EngineStep names the engine's own next step on a ticket in review, "" when none is due: a CI fix
	// round, the resolution of a conflict, a catch-up with the parent branch or the merge of a part.
	EngineStep(ctx context.Context, is forge.Issue, pr forge.PullRequest) (string, error)
	// PullWaits names what on the pull request of the ticket waits for a person: a CI patch neither
	// applied nor dismissed, an opt-in suite neither run nor dismissed, or the permission to read Actions
	// runs, once the ticket was told that it is missing. "" when nothing does.
	PullWaits(ctx context.Context, ticket int64, pr forge.PullRequest) (string, error)
	// PullCI is where the CI of the pull request's head stands.
	PullCI(ctx context.Context, pr forge.PullRequest) (CI, error)
	// PullConflicts tells whether the pull request has a confirmed conflict with its base.
	PullConflicts(ctx context.Context, ticket int64, pr forge.PullRequest) (bool, error)
	// OpenBlockers are the open issues that block the ticket, in number order. A platform with no
	// dependency list for the ticket gives none.
	OpenBlockers(ctx context.Context, ticket int64) ([]int64, error)
}

// CI is where the CI of a commit stands.
type CI int

const (
	// CINotStarted is a head with no run yet, where a workflow file would start one.
	CINotStarted CI = iota
	// CIRunning is a head where the latest run of a workflow has not ended.
	CIRunning
	// CIOver is a head where the latest run of every workflow has ended, whatever its result, or where no
	// CI applies.
	CIOver
)

// standing is what the labels and the state of a ticket say of whose turn it is, with no other fact.
type standing int

const (
	standClosed   standing = iota // the ticket is closed
	standAsked                    // an ai/* label waits for a person
	standRunning                  // an ai/* label says that an agent works or will by itself
	standFinished                 // an open ticket in the closed state
	standSplit                    // it waits for its parts
	standGate                     // no agent runs, and an agent brought the ticket there: a person decides
	standQueue                    // no agent runs, and people pick the tickets from there
	standAgent                    // the state has an agent, whose work is not reviewed in it
	standReview                   // the state's agent reviews the work
)

// The ai/* labels that settle whose turn it is by themselves.
var (
	personLabels  = []string{LabelNeedsInput, LabelFailed, LabelPaused}
	runningLabels = []string{LabelWorking, LabelQueued, LabelDeferred}
)

// labelTurn is whose turn it is when an ai/* label settles it, with that label.
func labelTurn(labels []string) (Turn, string) {
	for _, l := range personLabels {
		if slices.Contains(labels, l) {
			return TurnPerson, l
		}
	}
	for _, l := range runningLabels {
		if slices.Contains(labels, l) {
			return TurnOther, l
		}
	}
	return TurnUnknown, ""
}

// standingOf takes the first line of the rule that applies (TD-2 of #715).
func standingOf(open bool, labels []string, w workflow.Workflow, st workflow.State) standing {
	turn, _ := labelTurn(labels)
	switch {
	case !open:
		return standClosed
	case turn == TurnPerson:
		return standAsked
	case turn == TurnOther:
		return standRunning
	case w.SplitState != "" && st.ID == w.SplitState:
		return standSplit
	case st.ID == w.ClosedState:
		return standFinished
	case st.OnEnter == nil && agentMovesInto(w, st):
		return standGate
	case st.OnEnter == nil:
		return standQueue
	case ReviewsWork(w, st):
		return standReview
	}
	return standAgent
}

// agentMovesInto tells whether the workflow lets an agent move a ticket into the state.
func agentMovesInto(w workflow.Workflow, st workflow.State) bool {
	return slices.ContainsFunc(w.Transitions, func(t workflow.Transition) bool {
		return t.To == st.ID && slices.ContainsFunc(t.By, func(by string) bool { return strings.HasPrefix(by, workflow.AgentActor("")) })
	})
}

// beforeWork tells whether a state comes before the work on a ticket starts: before the implementer's first
// state, in the workflow's order, and neither the split state nor the closed one (TD-2 of #744).
func beforeWork(w workflow.Workflow, st workflow.State) bool {
	if st.ID == w.SplitState || st.ID == w.ClosedState {
		return false
	}
	first := slices.IndexFunc(w.States, func(s workflow.State) bool { return s.OnEnter != nil && s.OnEnter.Agent == Implementer })
	return first >= 0 && slices.ContainsFunc(w.States[:first], func(s workflow.State) bool { return s.ID == st.ID })
}

// blockersSettle tells whether an open blocker settles that a ticket waits for no person: before the work
// starts, unless an ai/* label settles whose turn it is (FR-1, FR-3 of #744). The label needs/you and the
// expected step of the block both ask it.
func blockersSettle(open bool, labels []string, w workflow.Workflow, st workflow.State) bool {
	turn, _ := labelTurn(labels)
	return open && turn == TurnUnknown && beforeWork(w, st)
}

// BlockersShow tells whether open blockers change the label needs/you or the block of a ticket in state st:
// before the work starts, except in a queue with no `/ai start` move (Backlog, Triage), whose commands a
// blocker does not hold (TD-2 of #744).
func BlockersShow(w workflow.Workflow, st workflow.State) bool {
	if !beforeWork(w, st) {
		return false
	}
	_, starts := w.MoveFor(st, workflow.VerbStart)
	return starts || standingOf(true, nil, w, st) != standQueue
}

// whoseTurn is the rule: whose turn it is on ticket is, in state st of w, and why. It asks facts only for
// what the line it reaches needs (NFR-1 of #715); without facts, or with an error, the answer is unknown.
// The blockers come last: they are read only where they can turn "a person" into "no person" (TD-1 of #744).
func whoseTurn(ctx context.Context, is forge.Issue, w workflow.Workflow, st workflow.State, facts Facts) (turn Turn, reason string, err error) {
	turn, reason, err = unblockedTurn(ctx, is, w, st, facts)
	if err != nil || turn != TurnPerson || !blockersSettle(is.Open, is.Labels, w, st) {
		return turn, reason, err
	}
	if facts == nil {
		return TurnUnknown, "the agents are not loaded", nil
	}
	open, err := facts.OpenBlockers(ctx, is.Number)
	switch {
	case err != nil:
		return TurnUnknown, "", fmt.Errorf("whether an open issue blocks the ticket: %w", err)
	case len(open) > 0:
		return TurnOther, "open issues block it: " + Refs(open), nil
	}
	return turn, reason, nil
}

// unblockedTurn is whoseTurn without regard to the ticket's blockers.
func unblockedTurn(ctx context.Context, is forge.Issue, w workflow.Workflow, st workflow.State, facts Facts) (turn Turn, reason string, err error) {
	switch standingOf(is.Open, is.Labels, w, st) {
	case standClosed:
		return TurnOther, "the ticket is closed", nil
	case standAsked, standRunning:
		turn, label := labelTurn(is.Labels)
		return turn, "the ticket has " + label, nil
	case standFinished:
		return TurnOther, fmt.Sprintf("the ticket is in %s", st.Column), nil
	case standSplit:
		return TurnOther, "the ticket waits for its parts", nil
	case standGate:
		return TurnPerson, fmt.Sprintf("a person decides in %s", st.Column), nil
	case standQueue:
		return TurnOther, fmt.Sprintf("%s is a queue", st.Column), nil
	case standAgent, standReview:
	}
	if facts == nil {
		return TurnUnknown, "the agents are not loaded", nil
	}
	due, starts, err := facts.AgentDue(ctx, is, w, st)
	switch {
	case err != nil:
		return TurnUnknown, "", fmt.Errorf("whether the %s agent is due: %w", st.OnEnter.Agent, err)
	case due && starts:
		return TurnOther, fmt.Sprintf("the %s agent is due", st.OnEnter.Agent), nil
	case due: // whether or not a pull request is open (EC-15 of #715)
		return TurnPerson, fmt.Sprintf("the %s agent is due, but no job will start it", st.OnEnter.Agent), nil
	case !ReviewsWork(w, st):
		return TurnPerson, fmt.Sprintf("no %s run is due in %s", st.OnEnter.Agent, st.Column), nil
	}
	pr, ok, err := facts.OpenPull(ctx, is.Number)
	if err != nil {
		return TurnUnknown, "", fmt.Errorf("whether the ticket has an open pull request: %w", err)
	}
	if !ok {
		return TurnPerson, fmt.Sprintf("no pull request to review in %s", st.Column), nil
	}
	return reviewTurn(ctx, is, pr, facts)
}

// reviewTurn is the last line of the rule: whose turn it is on a ticket that rests in review with the open
// pull request pr (TD-7 of #715).
func reviewTurn(ctx context.Context, is forge.Issue, pr forge.PullRequest, facts Facts) (turn Turn, reason string, err error) {
	step, err := facts.EngineStep(ctx, is, pr)
	switch {
	case err != nil:
		return TurnUnknown, "", fmt.Errorf("whether a step of the engine is due: %w", err)
	case step != "":
		return TurnOther, step + " is due", nil
	}
	waits, err := facts.PullWaits(ctx, is.Number, pr)
	switch {
	case err != nil:
		return TurnUnknown, "", fmt.Errorf("what waits on pull request #%d: %w", pr.Number, err)
	case waits != "":
		return TurnPerson, waits + " waits for a person", nil
	}
	ci, err := facts.PullCI(ctx, pr)
	switch {
	case err != nil:
		return TurnUnknown, "", fmt.Errorf("CI of pull request #%d: %w", pr.Number, err)
	case ci == CIOver:
		return TurnPerson, "no CI runs on the pull request any more", nil
	case ci == CIRunning:
		return TurnOther, "CI runs on the pull request", nil
	}
	conflict, err := facts.PullConflicts(ctx, is.Number, pr)
	switch {
	case err != nil:
		return TurnUnknown, "", fmt.Errorf("whether pull request #%d conflicts: %w", pr.Number, err)
	case conflict:
		return TurnPerson, "the pull request conflicts with its base, and no CI run started", nil
	}
	return TurnOther, "CI has not started on the pull request yet", nil
}
