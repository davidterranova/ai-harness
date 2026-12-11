package dispatch

import (
	"context"
	"fmt"
	"html"
	"regexp"
	"sort"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/tracker"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// splitFromMarker is in the body of every sub-ticket `/ai approve` creates; it makes a second
// approval skip the parts that already exist.
const splitFromMarker = "<!-- ai-harness:split-from #%d -->"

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
	return a, err == nil && (a.CanRefine || a.CanDesign)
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

// approvedState is where an approved ticket goes: the state a human may move it to that comes after
// the current one in the workflow. Where there are several (Refinement may go to the optional
// Architecture, or on to Todo), the furthest one: approving skips the optional steps.
func approvedState(w workflow.Workflow, from workflow.State) (workflow.State, bool) {
	var found []workflow.State
	after := false
	for _, st := range w.States {
		if st.ID == from.ID {
			after = true
			continue
		}
		if after && st.ID != w.ClosedState && w.Allows(from.ID, st.ID, workflow.ActorHuman) {
			found = append(found, st)
		}
	}
	if len(found) == 0 {
		return workflow.State{}, false
	}
	return found[len(found)-1], true
}

// approve handles "/ai approve" on a ticket in refinement or architecture. With no proposed split it
// moves the ticket on (to Todo). With a split it creates each part as a ticket of its own, in that
// state and pinned to the same workflow version, then moves the ticket to the workflow's split
// state, where it stays open until its parts are done; a workflow without one closes the ticket. In
// Architecture each part links to the design of the ticket. It can be run again after a failure:
// parts that exist are not created twice, and the ticket moves on only once every part exists.
func (s *Service) approve(ctx context.Context, number int64, cmd Command) error {
	if s.States == nil {
		return s.reply(ctx, number, cmd, "`/ai approve` needs a repository with a workflow (`.ai-harness/project.yaml`).")
	}
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", number, err)
	}
	if is.IsPull {
		return s.reply(ctx, number, cmd, "`/ai approve` works on a ticket in refinement, not on a pull request: a human approves pull requests in a review.")
	}
	w, state, ok := s.currentState(is)
	planner, planning := agent.Agent{}, false
	if ok {
		planner, planning = s.planningAgent(state)
	}
	switch {
	case !is.Open:
		return s.reply(ctx, number, cmd, "This ticket is closed, so there is nothing to approve.")
	case !ok:
		return s.reply(ctx, number, cmd, "This ticket has no workflow status yet, so there is nothing to approve.")
	case inSplit(w, state):
		return s.splitReply(ctx, number, cmd, number)
	case !planning:
		if _, moves := w.MoveFor(state, workflow.VerbApprove); moves {
			return s.move(ctx, number, cmd) // a bug in Confirm: approving moves it to Fix
		}
		return s.reply(ctx, number, cmd, fmt.Sprintf("This ticket is in **%s**. `/ai approve` approves a refined or designed ticket, in a state where the refiner or the architect works.", state.Column))
	case is.HasLabel(labelWorking):
		return s.reply(ctx, number, cmd, fmt.Sprintf("The %s is still working on this ticket: approve it once its report is in.", planner.Name))
	}
	if _, designed := currentDesign(is.Body); planner.CanDesign && !designed {
		return s.reply(ctx, number, cmd, "This ticket has no design yet, so there is nothing to approve: wait for the architect's report, or `/ai retry` if it failed.")
	}
	parts := parseSplit(nextactions.Strip(is.Body)) // never copy the engine's block into a part
	if _, architects := architectSplitSection(is.Body); !planner.CanDesign && architects {
		return s.reply(ctx, number, cmd, "The split of this ticket was written by the architect, from a design that this refinement may have made stale, so `/ai approve` creates nothing here. Move the ticket to **Architecture** and approve it there once the design and the split are right.")
	}
	next, ok := approvedState(w, state)
	if !ok {
		return s.reply(ctx, number, cmd, fmt.Sprintf("Workflow `%s` has no single state to move an approved ticket to from **%s**.", w.Ref(), state.Column))
	}
	if len(parts) == 0 {
		if err := s.setStatus(ctx, number, next.Label); err != nil {
			return err
		}
		s.setAgentLabel(ctx, number, "")
		return s.replyNext(ctx, number, cmd, fmt.Sprintf("✅ Approved: the ticket moves to **%s**.", next.Column), number, false)
	}
	designLink := ""
	if planner.CanDesign {
		designLink = fmt.Sprintf(designLinkFormat, number)
	}
	created, err := s.createParts(ctx, is, w, next, parts, designLink)
	if err != nil {
		return err
	}
	var list strings.Builder
	for _, c := range created {
		fmt.Fprintf(&list, "- #%d %s\n", c.Number, c.Title)
	}
	head := fmt.Sprintf("✅ Approved and split into %d tickets, each in **%s**:\n\n%s\n", len(created), next.Column, list.String())
	if split, ok := splitTarget(w, state); ok {
		if err := s.setStatus(ctx, number, split.Label); err != nil {
			return fmt.Errorf("move #%d to %s after its split: %w", number, split.Column, err)
		}
		s.setAgentLabel(ctx, number, "")
		s.Log.Info("ticket split", "issue", number, "parts", len(created), "state", split.ID)
		tail := fmt.Sprintf("This ticket stays open in **%s** until its parts are done; follow the work on its parts.", split.Column)
		if !s.blockedByParts(ctx, number, created) {
			tail += "\n\nThe parts are not linked to this ticket as dependencies (see the log); it can be closed before they are done."
		}
		return s.replyNext(ctx, number, cmd, head+tail, number, false)
	}
	s.setAgentLabel(ctx, number, "")
	// The reply comes before the close, so its block is built for the closed ticket.
	if err := s.replyNext(ctx, number, cmd, head+"This ticket is closed as split; follow the work on its parts.", number, true); err != nil {
		return err
	}
	if err := s.T.CloseIssue(ctx, number); err != nil {
		return fmt.Errorf("close #%d after its split: %w", number, err)
	}
	s.syncNext(ctx, number)
	s.Log.Info("ticket split", "issue", number, "parts", len(created))
	return nil
}

// blockedByParts marks the parent as blocked by each part, so the tracker lists the parts and
// refuses to close the parent early. It reports whether every part is linked: a refusal does not
// fail the split, it is logged as a warning and each part is still tried.
func (s *Service) blockedByParts(ctx context.Context, parent int64, parts []tracker.Issue) bool {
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

// splitReply answers a command that needs a ticket to work on, when the ticket is split: no agent
// runs on it, and its parts carry the work. The reply goes to number, on ticket.
func (s *Service) splitReply(ctx context.Context, number int64, cmd Command, ticket int64) error {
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
	return s.reply(ctx, number, cmd, body+"\nComment `/ai fix` or `/ai approve` on a part instead.")
}

// partsOf returns the tickets split from a ticket, oldest first: the ones that carry its split-from
// marker.
func (s *Service) partsOf(ctx context.Context, parent int64) ([]tracker.Issue, error) {
	return splitParts(ctx, s.T, parent)
}

// splitParts is partsOf for any tracker.
func splitParts(ctx context.Context, t tracker.Tracker, parent int64) ([]tracker.Issue, error) {
	marker := fmt.Sprintf(splitFromMarker, parent)
	var out []tracker.Issue
	for _, open := range []bool{true, false} {
		issues, err := t.ListIssues(ctx, tracker.ListFilter{Open: open})
		if err != nil {
			return nil, fmt.Errorf("list issues: %w", err)
		}
		for _, is := range issues {
			if strings.Contains(is.Body, marker) {
				out = append(out, is)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out, nil
}

// createParts creates the sub-tickets of a split that do not exist yet and returns every part, in
// the order of the split. A part exists when a ticket carrying this ticket's split-from marker has
// its title. A non-empty designLink is added after the text of each part it creates.
func (s *Service) createParts(ctx context.Context, parent tracker.Issue, w workflow.Workflow, next workflow.State, parts []subticket, designLink string) ([]tracker.Issue, error) {
	marker := fmt.Sprintf(splitFromMarker, parent.Number)
	found, err := s.partsOf(ctx, parent.Number)
	if err != nil {
		return nil, err
	}
	existing := map[string]tracker.Issue{}
	for _, is := range found {
		existing[is.Title] = is
	}
	var ids []int64
	for _, want := range []string{w.Ref().Label(), next.Label} {
		id, err := labelID(ctx, s.T, want)
		if err != nil {
			return nil, fmt.Errorf("label for the parts of #%d: %w", parent.Number, err)
		}
		ids = append(ids, id)
	}
	out := make([]tracker.Issue, 0, len(parts))
	for _, p := range parts {
		if is, ok := existing[p.Title]; ok {
			out = append(out, is)
			continue
		}
		text := p.Body
		if designLink != "" {
			text += "\n\n" + designLink
		}
		body := fmt.Sprintf("Split from #%d.\n\n%s\n\n%s\n", parent.Number, text, marker)
		is, err := s.T.CreateIssue(ctx, p.Title, body, ids)
		if err != nil {
			return nil, fmt.Errorf("create the part %q of #%d: %w", p.Title, parent.Number, err)
		}
		s.Log.Info("ticket part created", "issue", parent.Number, "part", is.Number)
		out = append(out, is)
	}
	return out, nil
}
