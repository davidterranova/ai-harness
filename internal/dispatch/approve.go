package dispatch

import (
	"context"
	"fmt"
	"html"
	"regexp"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/tracker"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// splitFromMarker is in the body of every sub-ticket `/ai approve` creates; it makes a second
// approval skip the parts that already exist.
const splitFromMarker = "<!-- ai-harness:split-from #%d -->"

// proposedPart reads one proposed sub-ticket of a refined body (see refinedBody).
var proposedPart = regexp.MustCompile(`(?s)` + regexp.QuoteMeta(subticketBegin) + `\s*<details><summary>(.*?)</summary>(.*?)</details>\s*` + regexp.QuoteMeta(subticketEnd))

// parseSplit returns the sub-tickets proposed in a refined body, as a human may have edited them.
// A part whose title or body was emptied is dropped.
func parseSplit(body string) []subticket {
	var out []subticket
	for _, m := range proposedPart.FindAllStringSubmatch(body, -1) {
		st := subticket{Title: strings.TrimSpace(html.UnescapeString(m[1])), Body: strings.TrimSpace(m[2])}
		if st.Title != "" && st.Body != "" {
			out = append(out, st)
		}
	}
	return out
}

// refinerState reports whether the agent a state starts refines tickets: the states where
// `/ai approve` and the refinement `/ai fix` work.
func (s *Service) refinerState(state workflow.State) bool {
	if state.OnEnter == nil {
		return false
	}
	a, err := s.Agents.Agent(state.OnEnter.Agent)
	return err == nil && a.CanRefine
}

// approvedState is where an approved ticket goes: the one state a human may move it to that comes
// after the current one in the workflow.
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
	if len(found) != 1 {
		return workflow.State{}, false
	}
	return found[0], true
}

// approve handles "/ai approve" on a ticket in refinement. With no proposed split it moves the
// ticket on (to Todo in feature@5). With a split it creates each part as a ticket of its own, in
// that state and pinned to the same workflow version, then closes the ticket as split. It can be
// run again after a failure: parts that exist are not created twice, and the ticket is closed
// only once every part exists.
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
	switch {
	case !is.Open:
		return s.reply(ctx, number, cmd, "This ticket is closed, so there is nothing to approve.")
	case !ok:
		return s.reply(ctx, number, cmd, "This ticket has no workflow status yet, so there is nothing to approve.")
	case !s.refinerState(state):
		return s.reply(ctx, number, cmd, fmt.Sprintf("This ticket is in **%s**. `/ai approve` approves a refined ticket, in a state where the refiner works.", state.Column))
	case is.HasLabel(labelWorking):
		return s.reply(ctx, number, cmd, "The refiner is still working on this ticket: approve it once its report is in.")
	}
	next, ok := approvedState(w, state)
	if !ok {
		return s.reply(ctx, number, cmd, fmt.Sprintf("Workflow `%s` has no single state to move an approved ticket to from **%s**.", w.Ref(), state.Column))
	}
	parts := parseSplit(is.Body)
	if len(parts) == 0 {
		if err := s.setStatus(ctx, number, next.Label); err != nil {
			return err
		}
		s.setAgentLabel(ctx, number, "")
		return s.reply(ctx, number, cmd, fmt.Sprintf("✅ Approved: the ticket moves to **%s**.", next.Column))
	}
	created, err := s.createParts(ctx, is, w, next, parts)
	if err != nil {
		return err
	}
	var list strings.Builder
	for _, c := range created {
		fmt.Fprintf(&list, "- #%d %s\n", c.Number, c.Title)
	}
	s.setAgentLabel(ctx, number, "")
	if err := s.reply(ctx, number, cmd, fmt.Sprintf("✅ Approved and split into %d tickets, each in **%s**:\n\n%s\nThis ticket is closed as split; follow the work on its parts.", len(created), next.Column, list.String())); err != nil {
		return err
	}
	if err := s.T.CloseIssue(ctx, number); err != nil {
		return fmt.Errorf("close #%d after its split: %w", number, err)
	}
	s.Log.Info("ticket split", "issue", number, "parts", len(created))
	return nil
}

// createParts creates the sub-tickets of a split that do not exist yet and returns every part, in
// the order of the split. A part exists when a ticket carrying this ticket's split-from marker has
// its title.
func (s *Service) createParts(ctx context.Context, parent tracker.Issue, w workflow.Workflow, next workflow.State, parts []subticket) ([]tracker.Issue, error) {
	marker := fmt.Sprintf(splitFromMarker, parent.Number)
	existing := map[string]tracker.Issue{}
	for _, open := range []bool{true, false} {
		issues, err := s.T.ListIssues(ctx, tracker.ListFilter{Open: open})
		if err != nil {
			return nil, fmt.Errorf("list issues: %w", err)
		}
		for _, is := range issues {
			if strings.Contains(is.Body, marker) {
				existing[is.Title] = is
			}
		}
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
		body := fmt.Sprintf("Split from #%d.\n\n%s\n\n%s\n", parent.Number, p.Body, marker)
		is, err := s.T.CreateIssue(ctx, p.Title, body, ids)
		if err != nil {
			return nil, fmt.Errorf("create the part %q of #%d: %w", p.Title, parent.Number, err)
		}
		s.Log.Info("ticket part created", "issue", parent.Number, "part", is.Number)
		out = append(out, is)
	}
	return out, nil
}
