package dispatch

import (
	"context"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// proposedPart reads one proposed sub-ticket of a refined body (see refinedBody).
// Its first group is the author of the part; a marker without `by=` leaves it empty (NFR-4).
var proposedPart = regexp.MustCompile(`(?s)` + regexp.QuoteMeta(subticketBegin) + `(?: by=(\w+))? -->\s*<details><summary>(.*?)</summary>(.*?)</details>\s*` + regexp.QuoteMeta(subticketEnd))

// parseSplit returns the sub-tickets proposed in a refined body, as a human may have edited them.
// A part whose title or body was emptied is dropped. A part is the refiner's unless it says it is
// the architect's.
func parseSplit(body string) []subticket {
	var out []subticket
	for _, m := range proposedPart.FindAllStringSubmatch(body, -1) {
		st := subticket{Title: strings.TrimSpace(html.UnescapeString(m[2])), Body: strings.TrimSpace(m[3])}
		st.By = subticket{By: m[1]}.author()
		if st.Title != "" && st.Body != "" {
			out = append(out, st)
		}
	}
	return out
}

// planningAgent returns the agent a state starts when it refines or designs tickets: the states
// where `/ai approve` and the feedback `/ai fix` work.
func (s *Service) planningAgent(state workflow.State) (agent.Agent, bool) {
	if state.OnEnter == nil {
		return agent.Agent{}, false
	}
	a, err := s.Agents.Agent(state.OnEnter.Agent)
	return a, err == nil && (a.CanRefine || a.CanDesign || a.CanUX)
}

// inSplit reports whether the state is the one the workflow keeps split tickets in.
func inSplit(w workflow.Workflow, state workflow.State) bool {
	return w.SplitState != "" && state.ID == w.SplitState
}

// splitTarget is the state `/ai approve` moves a split ticket to, when the workflow keeps split
// tickets open: its split state, if the workflow lets the split_approved event move the ticket there.
func splitTarget(w workflow.Workflow, from workflow.State) (workflow.State, bool) {
	to, ok := w.StateByID(w.SplitState)
	if !ok || !w.Allows(from.ID, to.ID, workflow.EventActor(workflow.EventSplitApproved)) {
		return workflow.State{}, false
	}
	return to, true
}

// approve handles "/ai approve" on a ticket in refinement or architecture. With no proposed split it
// moves the ticket on (to Todo). With a split it creates each part as a ticket of its own, in that
// state and pinned to the same workflow version, then moves the ticket to the workflow's split
// state, where it stays open until its parts are done; a workflow without one closes the ticket. In
// Architecture each part links to the design of the ticket. Each part is blocked by the parts its
// `After:` line names; wrong lines refuse the approval before anything is made. It can be run again
// after a failure: parts that exist are not created twice, and the ticket moves on only once every
// part exists.
func (s *Service) approve(ctx context.Context, number int64, cmd Command) error {
	if s.States == nil {
		return s.refuse(ctx, number, cmd, "`/ai approve` needs a repository with a workflow (`.ai-harness/project.yaml`).")
	}
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", number, err)
	}
	if is.IsPull {
		return s.refuse(ctx, number, cmd, "`/ai approve` works on a ticket in refinement, not on a pull request: a human approves pull requests in a review.")
	}
	w, state, ok := s.currentState(is)
	planner, planning := agent.Agent{}, false
	if ok {
		planner, planning = s.planningAgent(state)
	}
	switch {
	case !is.Open:
		return s.refuse(ctx, number, cmd, "This ticket is closed, so there is nothing to approve.")
	case !ok:
		return s.refuse(ctx, number, cmd, "This ticket has no workflow status yet, so there is nothing to approve.")
	case inSplit(w, state):
		return s.approveInSplit(ctx, cmd, is, state)
	case !planning:
		if _, moves := w.MoveFor(state, workflow.VerbApprove); moves {
			return s.move(ctx, number, cmd) // a bug in Confirm: approving moves it to Fix
		}
		return s.refuse(ctx, number, cmd, fmt.Sprintf("This ticket is in **%s**. `/ai approve` approves a refined or designed ticket, in a state where the refiner or the architect works.", state.Column)+moveList(w, state, " These commands move it on:"))
	case is.HasLabel(labelWorking):
		return s.refuse(ctx, number, cmd, fmt.Sprintf("The %s is still working on this ticket: approve it once its report is in.", planner.Name))
	}
	route, err := s.routeApproval(ctx, is, w, state)
	var origin *originError
	switch {
	case errors.As(err, &origin):
		s.Log.Error("approval refused: cannot tell whether the ticket came to UX from its design state", "issue", number, "author", cmd.Author, "error", origin.err)
		return s.refuse(ctx, number, cmd, fmt.Sprintf("❌ Not approved: the engine could not tell where this stay in **%s** began (%s), so it does not know where the ticket goes next. Nothing changed: comment `/ai approve` again to retry.\n\n[Run log](%s).", state.Column, oneLine(origin.Error()), s.RunURL))
	case err != nil:
		return err
	case route.undesigned:
		return s.refuseUndesigned(ctx, cmd, number)
	case route.requested:
		return s.approveRequestedDesign(ctx, cmd, is, w, state, route.to)
	case route.ux:
		return s.approveToUX(ctx, cmd, is, state, route.to)
	case route.design && route.returns:
		return s.approveReturn(ctx, cmd, is, state, route.to, route.verdict)
	case route.design:
		return s.approveToDesign(ctx, cmd, is, w, state, route.to, route.verdict)
	case route.refusal != "":
		return s.refuse(ctx, number, cmd, route.refusal)
	}
	verdict, hasVerdict, next, parts := route.verdict, route.hasVerdict, route.next, route.parts
	if len(parts) == 0 {
		// The `Depends on` lines are read as the description is now, checked, then recorded before any
		// status change, so every start check that follows sees them (FR-9, FR-11, TD-8 of #490).
		deps := dependencies(ticketText(is.Body))
		faults, err := s.dependsFaults(ctx, number, deps)
		if err != nil {
			return s.refuse(ctx, number, cmd, fmt.Sprintf("❌ Not approved: the `Depends on` lines could not be checked (%s). Nothing changed: comment `/ai approve` again to retry.", oneLine(err.Error())))
		}
		if len(faults) > 0 {
			return s.refuse(ctx, number, cmd, dependsStop(faults, state.Column))
		}
		refused := s.recordDepends(ctx, number, dependsRefs(deps))
		if m, starts := w.MoveFor(next, workflow.VerbStart); starts && cmd.Override.Start && len(refused) == 0 {
			return s.approveAndStart(ctx, cmd, is, w, next, m, approvalVerdictNote(verdict, hasVerdict, false))
		}
		ignored := ignoredOverride(cmd)
		var announced int64
		if next.OnEnter != nil {
			if announced, err = s.announceOverride(ctx, number, cmd, next.OnEnter.Agent); err != nil {
				return err
			}
			ignored = ""
		}
		if err := s.setStatus(ctx, number, next.Label); err != nil {
			s.withdrawOverride(ctx, announced)
			return err
		}
		s.setAgentLabel(ctx, number, "")
		nothing, started := nothingToStart(cmd, w, next), ""
		if len(refused) > 0 { // FR-12: the approval stands, and no start follows it
			nothing, started = "", "\n\n"+notRecordedNote(refused)
		} else {
			started = s.approvalStart(ctx, number, w, next, cmd)
		}
		return s.replyNext(ctx, number, cmd, fmt.Sprintf("✅ Approved: the ticket moves to **%s**.%s%s%s%s", next.Column, nothing, ignored, approvalVerdictNote(verdict, hasVerdict, false), started), number, false)
	}
	res, err := s.approveSplit(ctx, splitApproval{is: is, w: w, state: state, next: next, parts: parts, design: planner.CanDesign, cmd: cmd})
	if err != nil {
		return err
	}
	if res.stop != "" {
		return s.refuse(ctx, number, cmd, res.stop)
	}
	head := fmt.Sprintf("✅ Approved and split into %d tickets, each in **%s**:\n\n%s\n", len(res.created), next.Column, res.list) + res.notes
	if ignored := ignoredOverride(cmd); ignored != "" && !res.agents {
		head += strings.TrimSpace(ignored) + "\n\n"
	}
	if note := approvalVerdictNote(verdict, hasVerdict, true); note != "" {
		head += strings.TrimSpace(note) + "\n\n"
	}
	if res.moved {
		return s.replyNext(ctx, number, cmd, head+res.tail+res.waiting, number, false)
	}
	s.setAgentLabel(ctx, number, "")
	// The reply comes before the close, so its block is built for the closed ticket.
	if err := s.replyNext(ctx, number, cmd, head+"This ticket is closed as split; follow the work on its parts."+res.waiting, number, true); err != nil {
		return err
	}
	if err := s.T.CloseIssue(ctx, number); err != nil {
		return fmt.Errorf("close #%d after its split: %w", number, err)
	}
	s.syncNext(ctx, number)
	s.Log.Info("ticket split", "issue", number, "parts", len(res.created))
	return nil
}

// splitApproval is a split to approve: the ticket in state, its parts, the state they are created in
// (next), whether each part links to the design, and who approves it: a person's command, or the
// engine at the end of a clean architect round under `auto` (#588), with a zero cmd.
type splitApproval struct {
	is          forge.Issue
	w           workflow.Workflow
	state, next workflow.State
	parts       []subticket
	design      bool
	cmd         Command
	engine      bool
}

// splitResult is what approveSplit did. A non-empty stop says why it created nothing and how to go on;
// otherwise list names each part with its badge, notes say what was not recorded, where the parent
// branch is and which parts started, tail says where the ticket stays when it moved to its split state,
// and waiting holds the waiting records of the parts left to wait.
type splitResult struct {
	stop                       string
	created                    []forge.Issue
	list, notes, tail, waiting string
	moved                      bool // the ticket moved to its split state
	agents                     bool // the agent of a started part runs in this job
}

// approveSplit is the split approval that `/ai approve` and the engine share (NFR-4 of #588), from the
// checks of the lines to the move to the split state. The `After:` and `Depends on` lines are read as
// the description is now, a person's edits included (FR-5), and checked before anything is created
// (FR-6); then come the parent branch and its draft pull request, the missing parts, their
// dependencies, their start (with `--start`, or under `auto`), and the move. It can be run again after
// a failure: parts that exist are not created twice, and the parent branch goes on where it stopped.
// A workflow with no split state reached by `split_approved` leaves the ticket where it is (moved is
// false), for the caller to close.
func (s *Service) approveSplit(ctx context.Context, a splitApproval) (splitResult, error) {
	number, w, next := a.is.Number, a.w, a.next
	after, faults := splitOrder(a.parts, false)
	if len(faults) > 0 {
		return splitResult{stop: orderStop(faults, a.state.Column)}, nil
	}
	if stop := s.splitDependsStop(ctx, a.is, a.parts, a.state); stop != "" {
		return splitResult{stop: stop}, nil
	}
	designLink := ""
	if a.design {
		designLink = fmt.Sprintf(designLinkFormat, number)
	}
	if _, agreed := currentUX(a.is.Body); agreed { // each part is built to the parent's interface
		designLink = strings.TrimSpace(designLink + "\n" + fmt.Sprintf(uxLinkFormat, number))
	}
	var parent parentBranch
	keeps := w.KeepsParentBranch()
	if keeps {
		var stop string
		var err error
		if parent, stop, err = s.approveParentBranch(ctx, a.is, w, a.state, a.parts); err != nil {
			return splitResult{}, err
		} else if stop != "" {
			return splitResult{stop: stop}, nil
		}
	}
	created, err := s.createParts(ctx, a.is, w, next, a.parts, designLink)
	if err != nil {
		return splitResult{}, err
	}
	res := splitResult{created: created}
	var list strings.Builder
	for i, c := range created {
		if len(c.Labels) == 0 { // a platform may not echo the labels of a new issue
			created[i].Labels = []string{w.Ref().Label(), next.Label}
		}
		fmt.Fprintf(&list, "- #%d %s %s\n", c.Number, c.Title, partBadge(s.States.Catalog, created[i], nil))
	}
	res.list = list.String()
	if refused := s.blockPartsByOrder(ctx, number, created, after); len(refused) > 0 {
		res.notes += fmt.Sprintf("These part dependencies of the `After:` lines were not recorded (see the log): %s. Add them on the platform by hand, or comment `/ai approve` again.\n\n", strings.Join(refused, ", "))
	}
	dependsRefused := s.recordPartDepends(ctx, a.parts, created)
	if len(dependsRefused) > 0 {
		res.notes += fmt.Sprintf("These dependencies of the `Depends on` lines were not recorded (see the log): %s. No part is started: add them on the platform by hand, or comment `/ai approve` again, then `/ai start`.\n\n", strings.Join(dependsRefused, ", "))
	}
	if keeps {
		res.notes += fmt.Sprintf("Parent branch: `%s`, with the draft pull request %s. The parts merge into it.\n\n", parent.Name, parent.PR.URL)
	}
	auto := a.engine
	if !a.engine && !a.cmd.Override.Start && len(dependsRefused) == 0 {
		// FR-12 of #438: under `auto`, a person's approval of a split starts its parts as `--start` does.
		if auto, err = s.isAuto(ctx, number); err != nil {
			s.Log.Error("parts not started by the engine: the involvement level cannot be read", "issue", number, "error", err)
		}
	}
	if (a.cmd.Override.Start || auto) && len(dependsRefused) == 0 { // TD-9 of #490
		// After the part dependencies, so a part that comes after another one waits for it (FR-3 of #428).
		var started string
		queued := len(s.opened)
		started, res.agents, res.waiting = s.startApprovedParts(ctx, number, created, a.cmd, w, next)
		switch {
		case a.engine:
			s.engineQueued(queued)
			started += s.partsShortOnTime(w, next, queued)
		case auto:
			s.engineQueued(queued)
			started = "🤖 **Parts started by the engine** (`autonomy: auto`), as `/ai approve --start` starts them. " + steerLine + "\n\n" + started
		}
		res.notes += started
	}
	split, ok := splitTarget(w, a.state)
	if !ok {
		return res, nil
	}
	if err := s.setStatus(ctx, number, split.Label); err != nil {
		return res, fmt.Errorf("move #%d to %s after its split: %w", number, split.Column, err)
	}
	s.setAgentLabel(ctx, number, "")
	if a.engine {
		s.Log.Info("ticket split by the engine", "issue", number, "parts", len(created), "state", split.ID, "event", workflow.EventSplitApproved)
	} else {
		s.Log.Info("ticket split", "issue", number, "parts", len(created), "state", split.ID)
	}
	res.moved = true
	res.tail = fmt.Sprintf("This ticket stays open in **%s** until its parts are done; follow the work on its parts.", split.Column)
	if _, ok := w.MoveFor(next, workflow.VerbStart); ok {
		res.tail += fmt.Sprintf(" Comment `/ai start` on a part to start it, or here to start at once every part still in **%s** that no open issue blocks.", next.Column)
	}
	if !s.blockedByParts(ctx, number, created) {
		res.tail += "\n\nThe parts are not linked to this ticket as dependencies (see the log); it can be closed before they are done."
	}
	return res, nil
}

// approveToDesign approves a refined ticket whose design verdict is "required": it moves the ticket
// from Refinement to the state where the architect works (to), with the design_required event, and
// creates no part of a proposed split, which stays in the description for the architect. The reply
// gives the refiner's reason, and how to skip the design now or on a later approval.
func (s *Service) approveToDesign(ctx context.Context, cmd Command, is forge.Issue, w workflow.Workflow, from, to workflow.State, v designVerdict) error {
	lead := fmt.Sprintf("✅ Approved, and sent to **%s**: the refiner judged that this ticket needs a technical design.", to.Column)
	if v.Reason != "" {
		lead += " Reason: " + v.Reason
	}
	edit := "set the design verdict in the description to `not needed`, or delete its block"
	tail := ""
	// A person's move by label is reverted, so the way back is the move command, while paused.
	if back, ok := w.MoveFor(to, workflow.VerbRefine); ok && back.To.ID == from.ID {
		tail += fmt.Sprintf("\n\nTo skip the design now: `/ai stop`, then `/ai %s` to bring the ticket back to **%s** (no agent starts while it is paused), %s, `/ai approve`, and `/ai resume` once it has moved on.", back.Verb, from.Column, edit)
	}
	tail += fmt.Sprintf("\n\nTo skip it on a later approval in **%s**: %s before `/ai approve`.", from.Column, edit)
	tail += splitStaysNote(is.Body, to) + designNotStarted(cmd, to)
	return s.moveTicket(ctx, cmd, is, stateMove{From: from, To: to, Event: workflow.EventDesignRequired, Lead: lead, Tail: tail})
}

// approveReturn approves the interface of a ticket that `/ai ux` sent to UX (from) from the architect's
// state (to): it goes back there by the design_required event, whatever its design verdict, and no part of
// a proposed split is created (FR-4 of #838). The reply offers no way to skip the design: editing the
// verdict would change nothing.
func (s *Service) approveReturn(ctx context.Context, cmd Command, is forge.Issue, from, to workflow.State, v designVerdict) error {
	lead := fmt.Sprintf("✅ Approved, and sent back to **%s**: `/ai ux` sent this ticket to **%s** from there, so it returns there whatever its design verdict.", to.Column, from.Column)
	if v.required() {
		lead = fmt.Sprintf("✅ Approved, and sent back to **%s**: the design verdict is `required`.", to.Column)
	}
	return s.moveTicket(ctx, cmd, is, stateMove{From: from, To: to, Event: workflow.EventDesignRequired, Lead: lead,
		Tail: splitStaysNote(is.Body, to) + designNotStarted(cmd, to)})
}

// designNotStarted is what an approval to the architect's state (to) says of `--start`: the approval
// stands, and nothing can start from there (A-1 of #428). Empty without the flag.
func designNotStarted(cmd Command, to workflow.State) string {
	if !cmd.Override.Start {
		return ""
	}
	return fmt.Sprintf("\n\nNot started (`--start`): the ticket goes to **%s** first. Once the architect's design is in, `/ai approve --start` there approves and starts it.", to.Column)
}

// approveToUX approves a refined ticket whose UX verdict is "required": it moves the ticket to the
// state where the designer works, and creates no part of a proposed split, which stays in the
// description for the approval there.
func (s *Service) approveToUX(ctx context.Context, cmd Command, is forge.Issue, from, to workflow.State) error {
	lead := fmt.Sprintf("✅ Approved, and sent to **%s**: the refiner judged that the interface needs designing.", to.Column)
	tail := fmt.Sprintf("\n\nTo skip it on a later approval in **%s**: set the `UX:` line in the description to `light` or `none` before `/ai approve`.", from.Column)
	tail += splitStaysNote(is.Body, to)
	if cmd.Override.Start {
		tail += fmt.Sprintf("\n\nNot started (`--start`): the ticket goes to **%s** first, where a person approves the interface.", to.Column)
	}
	return s.moveTicket(ctx, cmd, is, stateMove{From: from, To: to, Event: workflow.EventUXRequired, Lead: lead, Tail: tail})
}

// approveParentBranch makes the parent branch and the draft pull request of a split, before any part
// exists. A failure that a person can fix (a refused push, a branch that is not ours) is not an
// error: stop is the reply that says what failed, and nothing else is created.
func (s *Service) approveParentBranch(ctx context.Context, is forge.Issue, w workflow.Workflow, state workflow.State, parts []subticket) (parent parentBranch, stop string, err error) {
	base, err := s.workBase(ctx, is, w)
	if err != nil {
		return parentBranch{}, s.parentStop(is.Number, state, err), nil
	}
	parent, err = s.prepareParentBranch(ctx, is, base, parts)
	if err != nil {
		return parentBranch{}, s.parentStop(is.Number, state, err), nil
	}
	return parent, "", nil
}

// parentStop is the reply of an approval that stopped before it created any part.
func (s *Service) parentStop(number int64, state workflow.State, cause error) string {
	s.Log.Error("parent branch not made", "issue", number, "error", cause)
	return fmt.Sprintf("❌ Not approved: %s.\n\nNothing was created for the parts, and the ticket stays in **%s**. Fix the cause, then comment `/ai approve` again: it goes on where it stopped.", oneLine(cause.Error()), state.Column)
}

// blockedByParts marks the parent as blocked by each part, so the tracker lists the parts and
// refuses to close the parent early. It reports whether every part is linked: a refusal does not
// fail the split, it is logged as a warning and each part is still tried.
func (s *Service) blockedByParts(ctx context.Context, parent int64, parts []forge.Issue) bool {
	linked := true
	for _, p := range parts {
		if err := s.T.AddBlockedBy(ctx, parent, p.Number); err != nil {
			s.Log.Warn("part not linked as a dependency", "issue", parent, "part", p.Number, "error", err)
			linked = false
			continue
		}
		s.Log.Info("part linked as a dependency", "issue", parent, "part", p.Number)
	}
	return linked
}

// designLinkFormat is what each part of a designed ticket says after its text: where the design is.
// The parent stays open in Split, so the design can still be read there (A-13).
const designLinkFormat = "Technical design: #%d"

// uxLinkFormat is the line of each part of a ticket with an agreed interface: where it is.
const uxLinkFormat = "Interface design: #%d"

// approveInSplit handles "/ai approve" on a ticket already in Split: it creates nothing, but adds the
// part dependencies that the `After:` lines of the description name and the platform does not have
// yet (FR-8, EC-6), so a person who extended a line after the split need not move the ticket back.
// Wrong lines are refused as on a first approval. A part of the description that has no ticket is
// left out of the dependencies.
func (s *Service) approveInSplit(ctx context.Context, cmd Command, is forge.Issue, state workflow.State) error {
	parts := parseSplit(nextactions.Strip(is.Body))
	after, faults := splitOrder(parts, false)
	if len(faults) > 0 {
		return s.refuse(ctx, is.Number, cmd, orderStop(faults, state.Column))
	}
	if stop := s.splitDependsStop(ctx, is, parts, state); stop != "" {
		return s.refuse(ctx, is.Number, cmd, stop)
	}
	existing, err := s.partsOf(ctx, is.Number)
	if err != nil {
		return err
	}
	tickets, after := partTickets(parts, existing, after)
	note := ""
	if refused := s.blockPartsByOrder(ctx, is.Number, tickets, after); len(refused) > 0 {
		note = fmt.Sprintf("These part dependencies of the `After:` lines were not recorded (see the log): %s. Add them on the platform by hand, or comment `/ai approve` again.\n", strings.Join(refused, ", "))
	}
	if refused := s.recordPartDepends(ctx, parts, tickets); len(refused) > 0 {
		note += fmt.Sprintf("These dependencies of the `Depends on` lines were not recorded (see the log): %s. Add them on the platform by hand, or comment `/ai approve` again.\n", strings.Join(refused, ", "))
	}
	return s.splitReply(ctx, is.Number, cmd, is.Number, note)
}

// splitDependsStop checks the `Depends on` lines of a split before anything is created or recorded
// (FR-11): stop is the reply that refuses the approval, empty when the lines are right.
func (s *Service) splitDependsStop(ctx context.Context, is forge.Issue, parts []subticket, state workflow.State) string {
	_, architect := architectSplitSection(is.Body)
	faults, err := s.splitDependsFaults(ctx, is.Number, ticketText(is.Body), parts, architect)
	if err != nil {
		return fmt.Sprintf("❌ Not approved: the `Depends on` lines could not be checked (%s). Nothing was created, and the ticket stays in **%s**: comment `/ai approve` again to retry.", oneLine(err.Error()), state.Column)
	}
	if len(faults) > 0 {
		return dependsStop(faults, state.Column)
	}
	return ""
}

// partTickets maps the parts of a split to their tickets by title, in the order of the split, and
// keeps the edges of after (see splitOrder) whose two parts both have a ticket. A part with no
// ticket stays in the slice with number 0, and no edge reaches it.
func partTickets(parts []subticket, existing []forge.Issue, after [][]int) ([]forge.Issue, [][]int) {
	byTitle := map[string]forge.Issue{}
	for _, is := range existing {
		byTitle[is.Title] = is
	}
	tickets := make([]forge.Issue, len(parts))
	for i, p := range parts {
		tickets[i] = byTitle[p.Title]
	}
	kept := make([][]int, len(after))
	for i, deps := range after {
		if tickets[i].Number == 0 {
			continue
		}
		for _, j := range deps {
			if tickets[j].Number != 0 {
				kept[i] = append(kept[i], j)
			}
		}
	}
	return tickets, kept
}

// splitReply answers a command that needs a ticket to work on, when the ticket is split: no agent
// runs on it, and its parts carry the work. The reply goes to number, on ticket. A non-empty note
// comes after the list of parts.
func (s *Service) splitReply(ctx context.Context, number int64, cmd Command, ticket int64, note string) error {
	parts, err := s.partsOf(ctx, ticket)
	if err != nil {
		return err
	}
	var list strings.Builder
	for _, p := range parts {
		fmt.Fprintf(&list, "- #%d %s\n", p.Number, p.Title)
	}
	body := fmt.Sprintf("Ticket #%d is split: it stays open in **Split** until its parts are done, and no agent runs on it.", ticket)
	if list.Len() > 0 {
		body += "\n\nIts parts:\n\n" + list.String()
	}
	if note != "" {
		body += "\n" + note
	}
	return s.refuse(ctx, number, cmd, body+fmt.Sprintf("\nComment `/ai fix` or `/ai approve` on a part instead. `/ai start` on #%d starts every part that waits to be started.", ticket))
}

// partsOf returns the tickets split from a ticket, oldest first (forge.Parts).
func (s *Service) partsOf(ctx context.Context, parent int64) ([]forge.Issue, error) {
	parts, err := s.T.ListParts(ctx, parent)
	if err != nil {
		return nil, fmt.Errorf("list the parts of #%d: %w", parent, err)
	}
	return parts, nil
}

// createParts creates the sub-tickets of a split that do not exist yet and returns every part, in
// the order of the split. A part exists when a part of this ticket has its title, so a second
// approval creates only what is missing. A non-empty designLink is added after the text of each part
// it creates.
func (s *Service) createParts(ctx context.Context, parent forge.Issue, w workflow.Workflow, next workflow.State, parts []subticket, designLink string) ([]forge.Issue, error) {
	found, err := s.partsOf(ctx, parent.Number)
	if err != nil {
		return nil, err
	}
	existing := map[string]forge.Issue{}
	for _, is := range found {
		existing[is.Title] = is
	}
	labels := []string{w.Ref().Label(), next.Label}
	out := make([]forge.Issue, 0, len(parts))
	var level *nextactions.Autonomy // the parent's, read once a part is created
	for _, p := range parts {
		if is, ok := existing[p.Title]; ok {
			out = append(out, is)
			continue
		}
		if level == nil {
			l, err := s.ticketAutonomy(ctx, parent.Number, nil)
			if err != nil {
				return nil, err
			}
			level = &l
		}
		text := p.Body
		if designLink != "" {
			text += "\n\n" + designLink
		}
		body := fmt.Sprintf("Split from #%d.\n\n%s", parent.Number, text)
		is, err := s.T.CreatePart(ctx, parent.Number, p.Title, body, labels)
		if err != nil {
			// An unknown label fails before the issue exists, so a rerun starts clean.
			return nil, fmt.Errorf("create the part %q of #%d: %w", p.Title, parent.Number, err)
		}
		s.Log.Info("ticket part created", "issue", parent.Number, "part", is.Number)
		s.inheritAutonomy(ctx, is.Number, *level)
		out = append(out, is)
	}
	return out, nil
}

// approvalRoute is where `/ai approve` takes a ticket in a state where an agent refines or designs it
// (routeApproval). refusal, when set, is the reply that refuses the approval; undesigned says the
// design is missing, which refuseUndesigned words.
type approvalRoute struct {
	refusal    string
	undesigned bool
	// design is set when a `/ai design` request (requested) or a `required` verdict sends the ticket
	// to its design state, to.
	design, requested bool
	// returns is set when `/ai ux` sent the ticket to UX from its design state (returnsToDesign): an
	// accepted interface sends it back there (design). With refusal, no interface is there to accept yet.
	returns bool
	// ux is set when a `required` UX verdict sends the ticket to its UX state, to.
	ux         bool
	to         workflow.State
	verdict    designVerdict
	hasVerdict bool
	// next is the approved state; parts, when any, are the proposed split, created in next.
	next  workflow.State
	parts []subticket
}

// originError says why the engine cannot tell where the ticket's stay in UX began: an approval then
// moves nothing, and says so on the ticket (TD-5 of #838).
type originError struct{ err error }

func (e *originError) Error() string { return e.err.Error() }
func (e *originError) Unwrap() error { return e.err }

// routeApproval is the one rule of where `/ai approve` takes a ticket (TD-1 of #603): `approve` acts
// on it, and the "Next possible actions" block words it (ApprovalRoute), so the two cannot drift.
// It covers what comes after the checks for a closed, not-planning or working ticket.
func (s *Service) routeApproval(ctx context.Context, is forge.Issue, w workflow.Workflow, state workflow.State) (approvalRoute, error) {
	planner, _ := s.planningAgent(state)
	if _, designed := currentDesign(is.Body); planner.CanDesign && !designed {
		return approvalRoute{undesigned: true}, nil
	}
	var r approvalRoute
	if planner.CanUX {
		origin, returns, err := s.returnsToDesign(ctx, is.Number, w, state)
		r.returns = returns
		if _, ok := currentUX(is.Body); !ok {
			if err != nil { // the refusal stands without it: only the block loses the destination
				s.Log.Warn("cannot tell whether the ticket came to UX from its design state", "issue", is.Number, "error", err)
			}
			r.refusal = "The description holds no interface design yet, so there is nothing to approve. `/ai retry` runs the designer."
			return r, nil
		}
		if err != nil {
			return approvalRoute{}, &originError{err}
		}
		if returns {
			r.verdict, r.hasVerdict = currentVerdict(is.Body)
			r.design, r.to = true, origin
			return r, nil
		}
	}
	// On a workflow version with the design_required move, the refiner's verdict routes the approval:
	// "required" sends the ticket to the architect, before any part of a split is created.
	if to, gated := w.DesignRequiredTarget(state); gated {
		// `/ai design` on a ticket never refined sent it here: it goes to design, whatever the verdict.
		requested, err := s.designRequested(ctx, is)
		if err != nil {
			return approvalRoute{}, err
		}
		if requested {
			return approvalRoute{design: true, requested: true, to: to}, nil
		}
		r.verdict, r.hasVerdict = currentVerdict(is.Body)
		if to, ok := w.UXRequiredTarget(state); ok && uxNeeded(is.Body) {
			r.ux, r.to = true, to
			return r, nil
		}
		if r.hasVerdict && r.verdict.required() {
			r.design, r.to = true, to
			return r, nil
		}
	}
	r.parts = parseSplit(nextactions.Strip(is.Body)) // never copy the engine's block into a part
	if _, architects := architectSplitSection(is.Body); !planner.CanDesign && architects {
		r.refusal = "The split of this ticket was written by the architect, from a design that this refinement may have made stale, so `/ai approve` creates nothing here. Move the ticket to **Architecture** and approve it there once the design and the split are right."
		return r, nil
	}
	next, ok := w.ApprovedState(state)
	if !ok {
		r.refusal = fmt.Sprintf("Workflow `%s` has no single state to move an approved ticket to from **%s**.", w.Ref(), state.Column)
		return r, nil
	}
	r.next = next
	return r, nil
}

// ApprovalRoute is where `/ai approve` would take the ticket as it is now, for the "Next possible
// actions" block (TD-1, TD-2 of #603). It reads what `/ai approve` reads to route, and nothing else
// of the issue, which the caller holds. It fails on a ticket `/ai approve` does not route: one with
// no workflow state, or whose state's agent neither refines nor designs.
func (s *Service) ApprovalRoute(ctx context.Context, is forge.Issue) (nextactions.Approval, error) {
	if s.States == nil {
		return nextactions.Approval{}, fmt.Errorf("route the approval of #%d: no workflow", is.Number)
	}
	w, state, ok := s.currentState(is)
	if !ok {
		return nextactions.Approval{}, fmt.Errorf("route the approval of #%d: no workflow state", is.Number)
	}
	if _, planning := s.planningAgent(state); !planning {
		return nextactions.Approval{}, fmt.Errorf("route the approval of #%d: no agent refines or designs it in %s", is.Number, state.Column)
	}
	r, err := s.routeApproval(ctx, is, w, state)
	if err != nil {
		return nextactions.Approval{}, fmt.Errorf("route the approval of #%d: %w", is.Number, err)
	}
	a := nextactions.Approval{Requested: r.requested, Returns: r.returns}
	if r.hasVerdict {
		a.Verdict = r.verdict.normalised()
	}
	switch {
	case r.undesigned:
		a.Route, a.Refusal = nextactions.ApproveRefused, "the description holds no design"
	case r.refusal != "":
		a.Route, a.Refusal = nextactions.ApproveRefused, r.refusal
	case r.ux:
		a.Route, a.To, a.UX = nextactions.ApproveDesign, r.to, true
	case r.design:
		a.Route, a.To = nextactions.ApproveDesign, r.to
	case len(r.parts) > 0:
		a.Route, a.PartsIn, a.Parts = nextactions.ApproveSplit, r.next, len(r.parts)
		if split, ok := splitTarget(w, state); ok {
			a.To = split
		}
	default:
		a.Route, a.To = nextactions.ApproveTo, r.next
	}
	return a, nil
}
