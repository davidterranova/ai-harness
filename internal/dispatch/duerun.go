package dispatch

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// dueKind is what starts a due run.
type dueKind int

const (
	dueState    dueKind = iota // the agent of the ticket's state
	dueFixRound                // a fix round that stopped midway
	dueCommand                 // a command nobody answered yet
	dueDeferred                // a deferred command whose usage limit has reset
	duePlace                   // a new issue the engine places in a state that starts an agent
)

// dueRun is a run an agents job would start on a ticket now (TD-2 of #711).
type dueRun struct {
	kind dueKind
	// agent is the agent of a state run, a fix round or a placement; verb the command's of the others.
	agent, verb string
	// markers are the hidden markers the job's claim of the run carries: a comment that holds one of them
	// claims the run. Empty for a placement, which posts no claim.
	markers []string
	// person tells that a person's act made the run due: a command, or the answer to a question.
	person bool
	// left tells that no job will start the run by itself: the ticket was told to comment `/ai retry`.
	left bool
	// cmd is the command of a command run; its auto field is set for a deferred automatic one.
	cmd Command
}

// name is the agent or the command of the run, for the logs.
func (d dueRun) name() string {
	if d.verb != "" {
		return "/ai " + d.verb
	}
	return d.agent
}

// notQueued are the commands that start no agent and change nothing an agent waits for: they are
// answered by the next job and never wait as a run (FR-2 of #711).
var notQueued = []string{"stop", "migrate", "apply-ci", "dismiss-ci", verbTestsRun, verbDismissTests}

// queues tells whether an unanswered command of this verb is a due run.
func queues(verb string) bool {
	return slices.Contains(commandVerbs, verb) && !slices.Contains(notQueued, verb)
}

// dueRuns returns the runs a job would start on ticket is now, whose comments are given. It only reads:
// the job and the queue pass decide with the same code. Nothing is due while the harness is paused, nor
// on a closed, paused or ignored ticket.
func (s *Service) dueRuns(ctx context.Context, is forge.Issue, events []forge.LabelEvent, comments []forge.Comment) ([]dueRun, error) {
	if s.States == nil || s.Paused || !is.Open || is.IsPull || is.HasLabel(labelPaused) || is.HasLabel(labelIgnore) {
		return nil, nil
	}
	var out []dueRun
	perms := map[string]bool{}
	for _, cmd := range Pending(comments, s.Bot) {
		if !queues(cmd.Verb) {
			continue
		}
		may, ok := perms[cmd.Author]
		if !ok {
			var err error
			if may, err = s.mayCommand(ctx, cmd.Author); err != nil {
				return nil, err
			}
			perms[cmd.Author] = may
		}
		if may {
			cmd.Number = is.Number
			out = append(out, dueRun{kind: dueCommand, verb: cmd.Verb, markers: []string{Marker(cmd.CommentID)}, person: true, cmd: cmd})
		}
	}
	if d, ok := s.dueCommand(is.Number, comments); ok {
		cmd, why, err := s.commandOf(ctx, is, d, comments)
		if err != nil {
			return nil, err
		}
		if why == "" {
			// Only the resume's tag: the deferral comment already holds the command's own marker.
			out = append(out, dueRun{kind: dueDeferred, verb: cmd.Verb, markers: []string{cmd.resume}, cmd: cmd})
		}
	}
	if p, ok := s.placement(is); ok {
		if hook := p.entry.OnEnter; hook != nil {
			out = append(out, dueRun{kind: duePlace, agent: hook.Agent})
		}
		return out, nil
	}
	w, state, ok := s.currentState(is)
	if !ok || state.OnEnter == nil {
		return out, nil
	}
	d, err := s.stateDue(ctx, is, w, state, events, comments)
	switch {
	case err != nil:
		return nil, err
	case d.fix.due():
		out = append(out, dueRun{kind: dueFixRound, agent: state.OnEnter.Agent, markers: strings.Split(d.fix.tags, "\n")})
	case d.round > 0:
		name := state.OnEnter.Agent
		out = append(out, dueRun{kind: dueState, agent: name, markers: []string{runTag(name, d.entry, d.round)}, person: d.answer != nil,
			left: d.answer == nil && leftForRetry(comments, s.Bot, notStartedTag(name, d.entry, d.round))})
	}
	return out, nil
}

// heldByOther tells whether the run of another job holds ai/working on ticket is: what is due on it then
// waits (#743). The queue pass and the label needs/you leave every ticket with ai/working alone, so only a job
// asks who holds it.
func (s *Service) heldByOther(is forge.Issue) bool {
	return is.HasLabel(labelWorking) && s.holds[is.Number] == nil
}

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
	// moved is set when the round is a review that starts only if a trial merge, which the job makes, does
	// not conflict (conflictStays).
	moved *askedConflict
}

// any tells whether the job has something to do for the state.
func (d stateDecision) any() bool { return d.fix.due() || d.notice != "" || d.round > 0 }

// stateDue decides, only by reading, whether the agent of the ticket's state, or the rest of a fix
// round, is due: the one decision of the job (RunState), of the queue pass (dueRuns) and of the label
// needs/you (turnFacts). The state must start an agent.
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
		if wait, d.notice, err = s.nothingToReview(ctx, is.Number, d.entry, comments); err == nil && !wait {
			wait, d.moved, err = s.conflictAsked(ctx, is.Number, comments)
		}
	case a.CanDesign || a.CanUX:
		wait, d.notice = s.needsRefinement(is, d.entry, comments)
	}
	if err != nil || wait {
		return d, err
	}
	d.round, d.answer = round, answer
	return d, nil
}

// placement is where the engine places a new issue under `auto`.
type placement struct {
	choice project.WorkflowChoice
	w      workflow.Workflow
	entry  workflow.State
}

// placement decides, only by reading, whether the engine places is by itself, and where (placeNew).
func (s *Service) placement(is forge.Issue) (placement, bool) {
	proj := s.States.Project
	if !is.Open || is.IsPull || is.HasLabel(labelIgnore) || proj.Autonomy != project.AutonomyAuto {
		return placement{}, false
	}
	if statusLabel(is) != "" {
		return placement{}, false
	}
	ch := proj.WorkflowFor(is.Labels, s.States.Catalog)
	if ch.Problem != "" {
		return placement{}, false // the board sync tells the ticket why
	}
	w, _ := s.States.Catalog.Get(ch.Ref)
	entry := proj.EntryState(w)
	return placement{choice: ch, w: w, entry: entry}, entry.ID != w.FirstState().ID
}

// statusLabel is the ticket's status label, "" for none.
func statusLabel(is forge.Issue) string {
	for _, l := range is.Labels {
		if strings.HasPrefix(l, workflow.StatusPrefix) {
			return l
		}
	}
	return ""
}

// commandOf reads the command of a deferral again and checks that it may still run; why says why
// not.
func (s *Service) commandOf(ctx context.Context, is forge.Issue, d deferral, comments []forge.Comment) (cmd Command, why string, err error) {
	if d.auto != nil {
		return s.deferredAuto(ctx, is, d)
	}
	return s.deferredCommand(ctx, is, d, comments)
}

// answeredSince reports whether the thread, read again just before command cmd acts, holds a reply to
// it: the queue pass may have reported it as never started since the job listed the commands (TD-5 of
// #711). A command that posts a claim first finds out by its claim.
func (s *Service) answeredSince(ctx context.Context, number int64, cmd Command) (bool, error) {
	if !queues(cmd.Verb) || cmd.Verb == "ask" || cmd.Verb == resolveVerb {
		return false, nil
	}
	comments, err := s.T.ListComments(ctx, number)
	if err != nil {
		return false, fmt.Errorf("list comments of #%d: %w", number, err)
	}
	return repliedTo(comments, s.Bot)[cmd.CommentID], nil
}
