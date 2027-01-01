package dispatch

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// The engine-made moves under the `auto` involvement level (#438): once a round ends cleanly, the
// delivery of the round (refinement, design, reproduction) or the handling of an approval moves the
// ticket on by itself, by an `event:auto_*` transition of its workflow version, and starts the agent of
// the state it enters in this job when the job has the time for it (TD-1). Merging and the move to
// Done stay a person's act (FR-16): no engine-made move leads there.

// autoMoveFormat is the marker of an engine-made move, in the report of the round that made it or in
// the reply to the approval (A-1): a second run of the same round or command finds it and moves nothing
// (NFR-3). Only the bot's comments count.
const autoMoveFormat = "<!-- ai-harness:auto-move event=%s from=%s to=%s entry=%d round=%d -->"

// moveKey names the round or the command an engine-made move belongs to: the state's entry and the
// round for a delivery, the command comment (and round 0) for an approval.
type moveKey struct {
	entry int64
	round int
}

// autoResult is what an engine-made move did.
type autoResult struct {
	from, to workflow.State
	event    string
	moved    bool
	held     string         // the condition that held the ticket, when it did not move
	err      error          // the move failed
	marker   string         // the move's marker, when it moved
	waiting  forge.Blockers // the open blockers a ticket that is not a part waits for, when they held it (#490)
	noted    []string       // the design's noted risks the move went past, when it moved (#587)
	handed   []string       // the challenger's findings handed to the architect, when it moved (#593)
	why      string         // the round's own reason for the move, "" for the one of eventWhy
}

// moveExtras is what a round adds to its `auto_approved` move: the noted risks the note lists (#587),
// and hand, run once nothing holds the round, right before the move (#593 TD-3): it returns the note's
// lines of the handed findings, or the holds that keep the ticket when they cannot be handed. why is
// the reason the note gives for the move, "" for the usual one (eventWhy).
type moveExtras struct {
	why   string
	noted []string
	hand  func() (lines, holds []string)
}

// isAuto tells whether the ticket's level, read now, is `auto` (A-7, A-8): a person's latest
// `--autonomy guided` steers the move.
func (s *Service) isAuto(ctx context.Context, number int64) (bool, error) {
	if s.States == nil {
		return false, nil
	}
	level, err := s.ticketAutonomy(ctx, number, nil)
	if err != nil {
		return false, err
	}
	return project.Autonomy(level.Level) == project.AutonomyAuto, nil
}

// autoMove makes the engine-made move of the ticket from `from` to `to` by the event, when the workflow
// version has that move (#552: the caller picks the target), the ticket is open, still in `from`
// (EC-16) and not paused (EC-5), and no run made this move for the same round already (NFR-3). The
// caller has checked the level. It sets the status and clears the agent label, as a move by command
// does, and logs the move (NFR-4). It writes no comment: the caller puts the result in its report (A-9).
func (s *Service) autoMove(ctx context.Context, number int64, w workflow.Workflow, from, to workflow.State, event string, key moveKey) autoResult {
	res := autoResult{from: from, event: event}
	if to.ID == "" || to.ID == from.ID || !w.Allows(from.ID, to.ID, workflow.EventActor(event)) {
		res.held = fmt.Sprintf("workflow `%s` has no `event:%s` move out of **%s**", w.Ref(), event, from.Column)
		return s.heldMove(number, res)
	}
	res.to = to
	marker := fmt.Sprintf(autoMoveFormat, event, from.ID, to.ID, key.entry, key.round)
	if _, res.held, res.err = s.moveHold(ctx, number, from, marker); res.err != nil {
		return s.failedMove(number, res)
	} else if res.held != "" {
		return s.heldMove(number, res)
	}
	if err := s.setStatus(ctx, number, to.Label); err != nil {
		res.err = err
		return s.failedMove(number, res)
	}
	s.setAgentLabel(ctx, number, "")
	s.Log.Info("ticket moved by the engine", "issue", number, "from", from.ID, "to", to.ID, "event", event)
	res.moved, res.marker = true, marker
	return res
}

// moveHold reads the ticket and names what holds an engine-made move out of `from` now: a closed
// ticket, one no longer in `from` (EC-16), a paused one (EC-5), or a move another run of the same round
// made already (its marker, NFR-3). held is empty when nothing does.
func (s *Service) moveHold(ctx context.Context, number int64, from workflow.State, marker string) (is forge.Issue, held string, err error) {
	is, err = s.T.GetIssue(ctx, number)
	if err != nil {
		return is, "", fmt.Errorf("get issue #%d: %w", number, err)
	}
	_, now, known := s.currentState(is)
	switch {
	case !is.Open:
		return is, "the ticket is closed", nil
	case !known || now.ID != from.ID:
		return is, fmt.Sprintf("the ticket is no longer in **%s**", from.Column), nil
	case is.HasLabel(labelPaused):
		return is, "the ticket is paused (`ai/paused`): a person moves it on after `/ai resume`", nil
	}
	if done, err := s.autoMoveMade(ctx, number, marker); err != nil {
		return is, "", err
	} else if done {
		return is, "another run made this move already", nil
	}
	return is, "", nil
}

// autoMoveMade tells whether a bot comment of the ticket holds the marker of this move already.
func (s *Service) autoMoveMade(ctx context.Context, number int64, marker string) (bool, error) {
	comments, err := s.T.ListComments(ctx, number)
	if err != nil {
		return false, fmt.Errorf("list comments of #%d: %w", number, err)
	}
	for _, c := range comments {
		if c.Author == s.Bot && strings.Contains(c.Body, marker) {
			return true, nil
		}
	}
	return false, nil
}

func (s *Service) heldMove(number int64, res autoResult) autoResult {
	s.Log.Info("engine move not made", "issue", number, "from", res.from.ID, "event", res.event, "condition", res.held)
	return res
}

func (s *Service) failedMove(number int64, res autoResult) autoResult {
	s.Log.Error("engine move failed", "issue", number, "from", res.from.ID, "to", res.to.ID, "event", res.event, "error", res.err)
	return res
}

// advance is the engine-made move at the end of a clean round (FR-10, FR-11, FR-14): under `auto`, it
// moves the ticket from `from` to `to` by `auto_approved` unless holdsOf names a condition that holds
// it, then starts it when it enters Todo (FR-12), and queues the agent of the state it ends in (FR-18,
// TD-1). The caller picks `to`, where `/ai approve` would send the ticket (TD-1 of #552). It returns
// the note for the round's report (FR-17), empty below `auto` (FR-15). holdsOf is only read under
// `auto`.
func (s *Service) advance(ctx context.Context, number int64, w workflow.Workflow, from, to workflow.State, key moveKey, holdsOf func() []string) string {
	return s.advancePast(ctx, number, w, from, to, key, holdsOf, nil)
}

// advancePast is advance with the risks the round recorded as noted (#587, FR-6): the note lists them
// under the `auto_approved` move, only when that move was made (EC-7).
func (s *Service) advancePast(ctx context.Context, number int64, w workflow.Workflow, from, to workflow.State, key moveKey, holdsOf func() []string, noted []string) string {
	note, _ := s.advanceWith(ctx, number, w, from, to, key, holdsOf, moveExtras{noted: noted})
	return note
}

// advanceWith is advance with what the round adds to its move (moveExtras). moved tells whether the
// `auto_approved` move was made.
func (s *Service) advanceWith(ctx context.Context, number int64, w workflow.Workflow, from, to workflow.State, key moveKey, holdsOf func() []string, extras moveExtras) (note string, moved bool) {
	auto, err := s.isAuto(ctx, number)
	if err != nil {
		s.Log.Error("engine move not made: the involvement level cannot be read", "issue", number, "error", err)
		return "", false
	}
	if !auto {
		return "", false
	}
	if _, ok := w.EventTarget(from, workflow.EventAutoApproved); !ok {
		// EC-4: the version has no engine-made move; the ticket waits for a person, as below `auto`.
		s.heldMove(number, autoResult{from: from, event: workflow.EventAutoApproved,
			held: fmt.Sprintf("workflow `%s` has no `event:%s` move out of **%s**", w.Ref(), workflow.EventAutoApproved, from.Column)})
		return "", false
	}
	var holds []string
	if holdsOf != nil {
		holds = holdsOf()
	}
	// The `Depends on` lines of a ticket with no split, as the description is now (FR-9, FR-11 of
	// #490): checked with the other conditions, then recorded before the move, so the start sees them.
	// A move to the design target checks none, as `/ai approve` to the architect (TD-4 of #552): the
	// architect may rewrite them, and the move out of its state checks them.
	var deps []int64
	if len(holds) == 0 && !toDesign(w, from, to) {
		is, err := s.T.GetIssue(ctx, number)
		if err != nil {
			holds = append(holds, fmt.Sprintf("the description could not be read to check its `Depends on` lines (%s)", oneLine(err.Error())))
		} else if len(currentSplit(is.Body)) == 0 {
			holds = append(holds, s.dependsHolds(ctx, number, is.Body)...)
			deps = dependsRefs(dependencies(ticketText(is.Body)))
		}
	}
	var handed []string
	if len(holds) == 0 && extras.hand != nil {
		handed, holds = extras.hand()
	}
	if len(holds) > 0 {
		s.Log.Info("engine move not made", "issue", number, "from", from.ID, "event", workflow.EventAutoApproved, "condition", strings.Join(holds, "; "))
		return heldNote(from, holds), false
	}
	refused := s.recordDepends(ctx, number, deps)
	res := s.autoMove(ctx, number, w, from, to, workflow.EventAutoApproved, key)
	if res.moved {
		res.noted, res.handed, res.why = extras.noted, handed, extras.why
		if len(handed) > 0 {
			s.Log.Info("challenger findings handed to the architect", "issue", number, "findings", handedNumbers(handed))
		}
	}
	results := []autoResult{res}
	if res.moved && len(refused) > 0 { // FR-12 of #490: the approval stands, and no start follows it
		if _, starts := w.EventTarget(res.to, workflow.EventAutoStarted); starts {
			results = append(results, s.heldMove(number, autoResult{from: res.to, event: workflow.EventAutoStarted,
				held: fmt.Sprintf("the platform refused these dependencies of the `Depends on` lines, so they were not recorded (see the log): %s; add them on the platform before you start it", nextactions.Refs(refused))}))
		}
	} else if res.moved {
		if _, starts := w.EventTarget(res.to, workflow.EventAutoStarted); starts {
			if r, ok := s.autoStart(ctx, number, w, res.to, key); ok {
				results = append(results, r)
			}
		}
	}
	return s.autoNote(ctx, number, w, results), res.moved
}

// autoStart moves a ticket that an approval just brought to Todo on to In Progress by `auto_started`
// (FR-12), after the blocker check of `/ai start` (EC-12). Only the handling of an approval calls it,
// so a ticket a person sends back to Todo is never started again (EC-7, A-12). It returns false when
// the version has no such move.
func (s *Service) autoStart(ctx context.Context, number int64, w workflow.Workflow, todo workflow.State, key moveKey) (autoResult, bool) {
	next, ok := w.EventTarget(todo, workflow.EventAutoStarted)
	if !ok {
		return autoResult{}, false
	}
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		res := autoResult{from: todo, event: workflow.EventAutoStarted, err: fmt.Errorf("get issue #%d: %w", number, err)}
		return s.failedMove(number, res), true
	}
	parent, open, err := nextactions.WaitsFor(ctx, s.T, is, w, todo)
	switch {
	case errors.Is(err, nextactions.ErrBlockersUnread): // A-4 of #490: the start is not held
		s.Log.Warn("engine start not held: the blockers cannot be read", "issue", number, "error", err)
	case err != nil:
		res := autoResult{from: todo, event: workflow.EventAutoStarted, err: fmt.Errorf("read the blockers: %w", err)}
		return s.failedMove(number, res), true
	case len(open) > 0 && parent == 0: // FR-3, FR-5 of #490: the note records the ticket as waiting
		then := "it starts on its own once they are closed with a merge"
		if open.Elsewhere() {
			then = "a comment says when they are all closed"
		}
		if slices.ContainsFunc(open, forge.Blocker.Unread) {
			then += ", which needs the bot to have read access to the repository of the blocker it cannot read, or that dependency removed"
		}
		res := autoResult{from: todo, event: workflow.EventAutoStarted, waiting: open,
			held: fmt.Sprintf("it waits for %s, the open issues that block it; %s", open, then)}
		s.leftWaiting(number, open)
		return s.heldMove(number, res), true
	case len(open) > 0:
		res := autoResult{from: todo, event: workflow.EventAutoStarted,
			held: fmt.Sprintf("this part of #%d waits for %s, the open issues that block it", parent, open)}
		return s.heldMove(number, res), true
	}
	return s.autoMove(ctx, number, w, todo, next, workflow.EventAutoStarted, key), true
}

// approvalStart is FR-12 after a person's approval with no split: under `auto`, the ticket the approval
// brought to Todo (next) starts by `auto_started`. It returns the note for the reply (A-9), empty below
// `auto` or when the version has no such move (EC-4). The command keys the move (NFR-3).
func (s *Service) approvalStart(ctx context.Context, number int64, w workflow.Workflow, next workflow.State, cmd Command) string {
	if _, todo := w.MoveFor(next, workflow.VerbStart); !todo {
		return "" // an approval to Architecture or another state nothing starts from: no start is due
	}
	auto, err := s.isAuto(ctx, number)
	if err != nil {
		s.Log.Error("engine move not made: the involvement level cannot be read", "issue", number, "error", err)
		return ""
	}
	if !auto {
		return ""
	}
	r, ok := s.autoStart(ctx, number, w, next, moveKey{entry: cmd.CommentID})
	if !ok {
		s.heldMove(number, autoResult{from: next, event: workflow.EventAutoStarted,
			held: fmt.Sprintf("workflow `%s` has no `event:%s` move out of **%s**", w.Ref(), workflow.EventAutoStarted, next.Column)})
		return ""
	}
	return "\n" + s.autoNote(ctx, number, w, []autoResult{r})
}

// engineQueued marks the runs queued since index from as the engine's, so each starts only while the
// job has its agent's time (TD-1).
func (s *Service) engineQueued(from int) {
	for i := from; i < len(s.opened); i++ {
		s.opened[i].engine = true
	}
}

// eventCommand is the command that makes by hand what an engine-made move of the event makes.
func eventCommand(event string) string {
	if event == workflow.EventAutoStarted {
		return "/ai start"
	}
	return "/ai approve"
}

// steerLine says how a person steers the engine-made moves (FR-17); the board sync's placement note
// uses the same line.
const steerLine = project.SteerLine

// heldNote is the note of a round whose conditions held the ticket (EC-8, EC-9, EC-17, EC-19).
func heldNote(from workflow.State, holds []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n🤖 **Not moved on by the engine** (`autonomy: auto`): the ticket stays in **%s**, because:\n\n", from.Column)
	for _, h := range holds {
		fmt.Fprintf(&b, "- %s\n", h)
	}
	fmt.Fprintf(&b, "\nComment `%s` to move it on.\n", eventCommand(workflow.EventAutoApproved))
	return b.String()
}

// autoNote is the note of the engine-made moves of a round (FR-17): what moved and why, how to steer,
// what held or failed (EC-6, EC-12), and whether the agent of the state the ticket ends in starts in
// this job (FR-19). The markers of the moves end it (NFR-3).
func (s *Service) autoNote(ctx context.Context, number int64, w workflow.Workflow, results []autoResult) string {
	var b strings.Builder
	var markers []string
	var last *autoResult
	for i := range results {
		r := &results[i]
		switch {
		case r.moved:
			fmt.Fprintf(&b, "\n🤖 **Moved by the engine** (`autonomy: auto`, `event:%s`): from **%s** to **%s**, %s.\n", r.event, r.from.Column, r.to.Column, eventWhy(w, *r))
			if len(r.noted) > 0 {
				b.WriteString("\nThe design records these risks as `(noted)`, accepted without a person's decision; read them before you merge:\n\n")
				for _, n := range r.noted {
					fmt.Fprintf(&b, "- %s\n", n)
				}
			}
			if len(r.handed) > 0 { // #593 FR-4
				b.WriteString("\nThe challenger's findings below are handed to the architect, which settles each one by a decision TD-n or a `(decide)` risk that cites it, or by a question; under `autonomy: auto`, one it leaves unsettled holds the ticket in Architecture:\n\n")
				for _, h := range r.handed {
					fmt.Fprintf(&b, "- %s\n", h)
				}
			}
			markers = append(markers, r.marker)
			last = r
		case r.err != nil:
			fmt.Fprintf(&b, "\n🤖 **The engine's move out of %s failed**: %s. The ticket stays in **%s**. [Run log](%s). Comment `%s` to make the move.\n",
				r.from.Column, oneLine(r.err.Error()), r.from.Column, s.RunURL, eventCommand(r.event))
		case r.held != "":
			fmt.Fprintf(&b, "\n🤖 **Not moved on by the engine**: %s, so the ticket stays in **%s**. Comment `%s` to move it on.\n", r.held, r.from.Column, eventCommand(r.event))
		}
	}
	if b.Len() == 0 {
		return ""
	}
	if last != nil {
		b.WriteString(s.queueAfterMove(ctx, number, w, last.to))
		b.WriteString("\n" + steerLine + "\n")
	}
	for i := range results {
		if len(results[i].waiting) > 0 { // the waiting record of the ticket (TD-2 of #490)
			markers = append(markers, waitingMarker(number))
			break
		}
	}
	for _, m := range markers {
		b.WriteString("\n" + m)
	}
	if len(markers) > 0 {
		b.WriteString("\n")
	}
	return b.String()
}

// eventWhy is the reason the note gives for a move: a move to the design target names the refiner's
// verdict, so the reader sees why the ticket went to the architect and not to Todo (TD-5 of #552).
// A reason the round gave itself wins.
func eventWhy(w workflow.Workflow, r autoResult) string {
	switch {
	case r.why != "":
		return r.why
	case r.event == workflow.EventAutoStarted:
		return "as it entered Todo by an approval and nothing blocks it"
	case r.event == workflow.EventAutoApproved && toUXState(w, r.from, r.to):
		return "as the round ended cleanly and the refiner's UX verdict is `required`: the designer works on the interface first"
	case r.event == workflow.EventAutoApproved && toDesign(w, r.from, r.to):
		return "as the round ended cleanly and the refiner's design verdict is `required`: the architect designs it first"
	}
	return "as the round ended cleanly"
}

// toDesign tells whether to is the state `event:design_required` reaches from `from`: where `/ai
// approve` sends a ticket with a `required` design verdict.
func toDesign(w workflow.Workflow, from, to workflow.State) bool {
	design, ok := w.DesignRequiredTarget(from)
	return ok && to.ID != "" && design.ID == to.ID
}

// toUXState tells whether to is the state `event:ux_required` reaches from `from`.
func toUXState(w workflow.Workflow, from, to workflow.State) bool {
	ux, ok := w.UXRequiredTarget(from)
	return ok && to.ID != "" && ux.ID == to.ID
}

// approvalTarget is where the engine's approval out of a refined state goes, as `/ai approve` would send
// the ticket (TD-1 of #552): the design target on a `required` verdict, else the approved state. ok is
// false when the version has no such target.
func approvalTarget(w workflow.Workflow, from workflow.State, v *designVerdict) (workflow.State, bool) {
	if v != nil && v.required() {
		if design, ok := w.DesignRequiredTarget(from); ok {
			return design, true
		}
	}
	return w.ApprovedState(from)
}

// designAuto tells whether the version lets the engine send a ticket out of `from` to its design target
// by `auto_approved` (feature@11): when it does not, a `required` verdict holds the ticket (FR-6).
func designAuto(w workflow.Workflow, from workflow.State) bool {
	design, ok := w.DesignRequiredTarget(from)
	return ok && w.Allows(from.ID, design.ID, workflow.EventActor(workflow.EventAutoApproved))
}

// queueAfterMove queues the agent of the state an engine-made move ended in, to run in this job after
// the dispatch (RunOpened), when the job has its time (TD-1). It returns the line of the note on it.
func (s *Service) queueAfterMove(ctx context.Context, number int64, w workflow.Workflow, to workflow.State) string {
	if to.OnEnter == nil {
		return ""
	}
	a, err := s.agentFor(to.OnEnter, s.repoPolicy())
	if err != nil {
		s.Log.Error("agent of an engine-made move not resolved", "issue", number, "agent", to.OnEnter.Agent, "error", err)
		return fmt.Sprintf("\nThe `%s` agent cannot be loaded: %s.\n", to.OnEnter.Agent, oneLine(err.Error()))
	}
	if left, ok := s.startsInJob(a); !ok {
		return "\n" + s.notStartedLine(number, a, left) + "\n"
	}
	s.queue(openedPart{ticket: number, part: number, engine: true})
	return fmt.Sprintf("\nThe `%s` agent works in this state; it starts in this job, and its report follows in a comment.\n", a.Name)
}

// startsInJob is TD-1: whether agent a may start in this job, with the time left before the job
// deadline. It starts when the job has at least its own timeout left after JobReserve, which the
// deadline already keeps free; always without a deadline; never with a deadline and no timeout.
func (s *Service) startsInJob(a agent.Agent) (time.Duration, bool) {
	if s.Deadline.IsZero() {
		return 0, true
	}
	left := s.Deadline.Sub(s.now())
	return left, a.Timeout > 0 && left >= a.Timeout
}

// notStartedLine says that agent a did not start in this job (FR-19, EC-15), and logs it (NFR-4).
func (s *Service) notStartedLine(number int64, a agent.Agent, left time.Duration) string {
	s.Log.Info("agent not started in this job", "issue", number, "agent", a.Name, "left", left.Round(time.Second).String(), "timeout", a.Timeout.String())
	line := fmt.Sprintf("⏱️ The `%s` agent did not start in this job: the job has %s left, less than the agent's timeout (%s), so it would be cut off partway.", a.Name, approxMinutes(max(left, 0)), minutes(a.Timeout))
	if s.LabelJobs {
		return line + " The job that this label change starts runs it."
	}
	return line + " Comment `/ai retry` to start it."
}

// queue adds a run to the job's queue, once.
func (s *Service) queue(o openedPart) {
	if !slices.ContainsFunc(s.opened, func(p openedPart) bool { return p.ticket == o.ticket && p.part == o.part }) {
		s.opened = append(s.opened, o)
	}
}

// startGate checks TD-1 again before a queued engine-made run: the runs of a job go one after another,
// so a later one may no longer have its time. A run that may not start gets the note on its ticket.
func (s *Service) startGate(ctx context.Context, number int64) bool {
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return true // RunState reads it again and reports the failure
	}
	_, state, ok := s.currentState(is)
	if !ok || state.OnEnter == nil {
		return true
	}
	a, err := s.agentFor(state.OnEnter, s.repoPolicy())
	if err != nil {
		return true
	}
	left, ok := s.startsInJob(a)
	if ok {
		return true
	}
	if err := s.sayNotStarted(ctx, number, a, left, ""); err != nil {
		s.Log.Error("comment on an agent not started in this job", "issue", number, "error", err)
	}
	return false
}

// sayNotStarted tells the ticket that agent a did not start in this job (notStartedLine). tag is the run's
// notStartedTag, "" for none: it is written only where a person must start the run, and keeps the queue
// pass off it.
func (s *Service) sayNotStarted(ctx context.Context, number int64, a agent.Agent, left time.Duration, tag string) error {
	body := "🤖 " + s.notStartedLine(number, a, left)
	if tag != "" && !s.LabelJobs {
		body += "\n\n" + tag
	}
	if _, err := s.T.Comment(ctx, number, body); err != nil {
		return fmt.Errorf("comment on #%d: %w", number, err)
	}
	return nil
}

// refineHolds are the conditions of FR-10 that hold a refined ticket in Refinement under `auto`, empty
// when it may move on (EC-8, EC-9, EC-19). w is the refinement as written; cr is the round's challenge,
// nil when the round was not challenged; due tells whether the challenge was due (on, or risky and the
// round is risky, and not a round of `/ai fix`); designAuto tells whether the version has the engine's
// move to the design target (feature@11), without which a `required` verdict holds the ticket.
func refineHolds(w writtenRefinement, cr *challengeRound, due, designAuto bool) []string {
	var out []string
	rf := w.Refinement
	switch {
	case rf.Verdict == nil:
		out = append(out, "the refiner gave no design verdict")
	case rf.Verdict.required() && !designAuto:
		out = append(out, "the design verdict is `required`: `/ai approve` sends the ticket to the architect")
	}
	// FR-8, FR-9 of #588: a split goes to the architect with the ticket, as `/ai approve` sends it; one
	// whose approval would go to Todo waits for a person.
	toDesign := rf.Verdict != nil && rf.Verdict.required() && designAuto
	if (w.KeepSplit || len(rf.Subtickets) > 0) && !toDesign {
		out = append(out, "a split proposed at refinement waits for `/ai approve`")
	}
	if !due {
		return out
	}
	if cr == nil || cr.Outcome != ChallengeDone {
		why := "it did not run"
		if cr != nil && cr.Reason != "" {
			why = cr.Reason
		}
		return append(out, fmt.Sprintf("the challenge was due but did not run to its end (%s)", why))
	}
	for _, f := range cr.Findings {
		switch {
		case f.Kind == kindCut || f.Kind == kindEscalate:
			out = append(out, openFindingLine(f))
		case f.Status != findingApplied:
			out = append(out, fmt.Sprintf("the challenger's finding F-%d (`%s`) was not applied", f.N, f.Kind))
		}
	}
	if cr.Question != "" {
		out = append(out, "the refiner asked a question instead of applying the findings")
	}
	return out
}

// riskItem is a top-level list item of the "Risks and open questions" section (FR-11), its first line.
var riskItem = regexp.MustCompile(`(?m)^- .*$`)

// notedRisk is a risk item the architect marked `(noted)`: a risk the design records and accepts, which
// holds no move (#587, FR-4). Only the exact lower-case mark right after `- ` counts (A-1, NFR-3); any
// other item, `(decide)` or unmarked, is open.
var notedRisk = regexp.MustCompile(`^- \(noted\)(\s|$)`)

// designRisks splits the top-level items of the design's "Risks and open questions" section into the
// open ones, which hold the ticket under `auto`, and the noted ones, which the move note lists (#587).
// Each is the item's first line without its `- ` (and, for a noted one, without its mark).
func designRisks(design string) (open, noted []string) {
	for _, item := range riskItem.FindAllString(designSection(design, "### Risks and open questions"), -1) {
		if notedRisk.MatchString(item) {
			noted = append(noted, strings.TrimSpace(strings.TrimPrefix(item, "- (noted)")))
			continue
		}
		open = append(open, strings.TrimSpace(strings.TrimPrefix(item, "- ")))
	}
	return open, noted
}

// designHolds are the conditions of FR-11 that hold a designed ticket in Architecture under `auto`,
// empty when it may move on (EC-17): an open risk (an item not marked `(noted)`, #587), a requirement
// not covered yet, an option left open (A-3), or a split of more than maxAutoSplitParts parts, the
// architect's or one the description holds (FR-3 of #588): a smaller split is the engine's to approve
// (autoSplit). body is the description as the round wrote it. handed are the challenger's findings
// handed to the architect, nil when none: one the design leaves unsettled holds it too (#593 TD-4).
func designHolds(rep designReport, body string, handed *handedRecord) []string {
	out := handedHolds(rep.Design, handed)
	if open, _ := designRisks(rep.Design); len(open) > 0 {
		out = append(out, "the design lists an open risk or question: "+open[0])
	}
	if missing := uncoveredRequirements(rep.Design); len(missing) > 0 {
		out = append(out, "a requirement is not covered yet: "+strings.TrimPrefix(missing[0], "- "))
	}
	if open := openOptions(rep.Design); len(open) > 0 {
		out = append(out, "an option is left open: "+strings.TrimPrefix(open[0], "- "))
	}
	if n := max(len(rep.Subtickets), len(parseSplit(nextactions.Strip(body)))); n > maxAutoSplitParts {
		out = append(out, tooManyParts(n))
	}
	return out
}
