package dispatch

import (
	"context"
	"fmt"
	"regexp"
	"strconv"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// designRequestMarker is on the bot's reply to `/ai design` on a ticket that was never refined, in the
// state new tickets wait in (Backlog of feature@10): the command, the ticket it is on, and the stay in
// Refinement it started. `/ai approve` in that stay sends the ticket to Architecture (designRequested).
var designRequestMarker = regexp.MustCompile(`<!-- ai-harness:design-request cmd=(\d+) on=(\d+) entry=(\d+) -->`)

// designFirst is the move `/ai design` makes instead of m (to the architect's state) when the ticket
// was never refined: to the state `/ai refine` reaches from where the ticket is, where the refiner
// starts. It applies only in the workflow's first state, where new tickets wait unrefined, and only
// when the design_required event leads from there to m's state, so the approval can follow it.
func designFirst(w workflow.Workflow, from workflow.State, m workflow.Move, body string) (workflow.Move, bool) {
	if from.ID != w.FirstState().ID || refinedTicket(body) != "" {
		return workflow.Move{}, false
	}
	refine, ok := w.MoveFor(from, workflow.VerbRefine)
	if !ok {
		return workflow.Move{}, false
	}
	if to, ok := w.DesignRequiredTarget(refine.To); !ok || to.ID != m.To.ID {
		return workflow.Move{}, false
	}
	return refine, true
}

// requestDesign answers `/ai design` on a ticket never refined (designFirst): it moves the ticket to
// Refinement, where the refiner starts, and records in the reply that the approval in this stay sends
// the ticket to design (to).
func (s *Service) requestDesign(ctx context.Context, cmd Command, is forge.Issue, from workflow.State, refine workflow.Move, to workflow.State) error {
	lead := fmt.Sprintf("✅ Moved from **%s** to **%s**: this ticket was never refined, so the refiner refines it first. It goes to **%s** once approved: `/ai approve` sends it there, whatever the refiner's design verdict.",
		from.Column, refine.To.Column, to.Column)
	return s.moveTicket(ctx, cmd, is, stateMove{From: from, To: refine.To, Lead: lead,
		Record: func(entry int64) string {
			if entry == 0 {
				return fmt.Sprintf("\n\n⚠️ The engine could not record this request (see the [run log](%s)): `/ai approve` in **%s** follows the refiner's design verdict. Comment `/ai design` there instead to send the ticket to **%s**.", s.RunURL, refine.To.Column, to.Column)
			}
			return fmt.Sprintf("\n\n<!-- ai-harness:design-request cmd=%d on=%d entry=%d -->", cmd.CommentID, is.Number, entry)
		}})
}

// designRequested reports whether `/ai design` asked for a design of the ticket when it sent it to its
// current stay in the state it is in (requestDesign). The bot also posts agents' reports, which could
// carry a forged record, so a record counts only when it is the bot's, names this ticket and this
// stay, and its command is a person's `/ai design` on the ticket, by someone who may command agents.
func (s *Service) designRequested(ctx context.Context, is forge.Issue) (bool, error) {
	comments, err := s.T.ListComments(ctx, is.Number)
	if err != nil {
		return false, fmt.Errorf("list comments of #%d: %w", is.Number, err)
	}
	entry, err := s.stateEntry(ctx, is)
	if err != nil || entry == 0 {
		return false, err
	}
	isDesign := func(verb string, _ Override) bool { return verb == workflow.VerbDesign }
	for i := len(comments) - 1; i >= 0; i-- {
		c := comments[i]
		if c.Author != s.Bot {
			continue
		}
		for _, m := range designRequestMarker.FindAllStringSubmatch(c.Body, -1) {
			cmd, _ := strconv.ParseInt(m[1], 10, 64)
			on, _ := strconv.ParseInt(m[2], 10, 64)
			e, _ := strconv.ParseInt(m[3], 10, 64)
			if e != entry {
				continue // an earlier stay's request
			}
			ok := false
			if on == is.Number {
				if ok, err = s.askedFor(ctx, is.Number, comments, on, cmd, isDesign); err != nil {
					return false, err
				}
			}
			if ok {
				return true, nil
			}
			s.Log.Warn("ignoring a design request no person asked for", "issue", is.Number, "command", cmd, "on", on)
		}
	}
	return false, nil
}

// approveRequestedDesign approves a ticket that `/ai design` sent to Refinement before it was refined
// (requestDesign): it moves the ticket to the architect's state (to) with the design_required event,
// whatever the design verdict, and creates no part of a proposed split.
func (s *Service) approveRequestedDesign(ctx context.Context, cmd Command, is forge.Issue, w workflow.Workflow, from, to workflow.State) error {
	lead := fmt.Sprintf("✅ Approved, and sent to **%s**, as `/ai design` asked before the ticket was refined.", to.Column)
	tail := ""
	if back, ok := w.MoveFor(to, workflow.VerbRefine); ok && back.To.ID == from.ID {
		tail += fmt.Sprintf("\n\nTo skip the design now: `/ai stop`, then `/ai %s` to bring the ticket back to **%s** (no agent starts while it is paused), `/ai approve`, and `/ai resume` once it has moved on. The request of `/ai design` holds only for the stay in **%s** it started.", back.Verb, from.Column, from.Column)
	}
	tail += splitStaysNote(is.Body, to)
	return s.moveTicket(ctx, cmd, is, stateMove{From: from, To: to, Event: workflow.EventDesignRequired, Lead: lead, Tail: tail})
}

// splitStaysNote is what an approval to the architect's state (to) says of a proposed split, which
// stays in the description: empty when the description proposes none.
func splitStaysNote(body string, to workflow.State) string {
	if len(currentSplit(body)) == 0 {
		return ""
	}
	return fmt.Sprintf("\n\nThe proposed split stays in the description for the architect; its parts are created on `/ai approve` in **%s**.", to.Column)
}
