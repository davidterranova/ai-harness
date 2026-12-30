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
	// HasOpenPull tells whether an open pull request implements the ticket.
	HasOpenPull(ctx context.Context, ticket int64) (bool, error)
}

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

// whoseTurn is the rule: whose turn it is on ticket is, in state st of w, and why. It asks facts only for
// what the line it reaches needs (NFR-1 of #715); without facts, or with an error, the answer is unknown.
func whoseTurn(ctx context.Context, is forge.Issue, w workflow.Workflow, st workflow.State, facts Facts) (turn Turn, reason string, err error) {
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
	pull, err := facts.HasOpenPull(ctx, is.Number)
	if err != nil {
		return TurnUnknown, "", fmt.Errorf("whether the ticket has an open pull request: %w", err)
	}
	if !pull {
		return TurnPerson, fmt.Sprintf("no pull request to review in %s", st.Column), nil
	}
	return TurnUnknown, "the ticket rests in review with an open pull request", nil
}
