package dispatch

import (
	"context"
	"fmt"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// The engine's split under `auto` (#588): at the end of a clean architect round, a design whose split
// has at most maxAutoSplitParts parts, and that nothing else holds, is approved and split as `/ai
// approve` would split it (approveSplit), and its parts start as `/ai approve --start` starts them.

// maxAutoSplitParts is the most parts a split may have for the engine to approve it by itself (A-2):
// a larger one waits for a person's `/ai approve`.
const maxAutoSplitParts = 5

// designAdvance is the engine-made move at the end of a clean architect round: a design with a split in
// the description is split by the engine (autoSplit), one without moves on to Todo (advance). body is
// the description as the round wrote it; holdsOf names what holds the ticket (designHolds).
func (s *Service) designAdvance(ctx context.Context, number int64, w workflow.Workflow, from workflow.State, key moveKey, body string, holdsOf func() []string) string {
	if len(parseSplit(nextactions.Strip(body))) == 0 {
		to, _ := w.EventTarget(from, workflow.EventAutoApproved)
		return s.advance(ctx, number, w, from, to, key, holdsOf)
	}
	return s.autoSplit(ctx, number, w, from, key, holdsOf)
}

// autoSplit approves and splits a designed ticket under `auto` (FR-1, FR-2): on a version with an
// `event:auto_approved` move out of from and a split state reached by `split_approved`, unless holdsOf
// or the state of the ticket now (closed, moved, paused, split already by this round) holds it. It
// returns the note for the round's report (FR-5), empty below `auto` (NFR-3).
func (s *Service) autoSplit(ctx context.Context, number int64, w workflow.Workflow, from workflow.State, key moveKey, holdsOf func() []string) string {
	auto, err := s.isAuto(ctx, number)
	if err != nil {
		s.Log.Error("engine move not made: the involvement level cannot be read", "issue", number, "error", err)
		return ""
	}
	if !auto {
		return ""
	}
	if _, ok := w.EventTarget(from, workflow.EventAutoApproved); !ok {
		// EC-9: the version has no engine-made move; the ticket waits for a person, as below `auto`.
		s.heldMove(number, autoResult{from: from, event: workflow.EventAutoApproved,
			held: fmt.Sprintf("workflow `%s` has no `event:%s` move out of **%s**", w.Ref(), workflow.EventAutoApproved, from.Column)})
		return ""
	}
	var holds []string
	if holdsOf != nil {
		holds = holdsOf()
	}
	split, splits := splitTarget(w, from)
	if !splits {
		holds = append(holds, fmt.Sprintf("workflow `%s` has no `event:%s` move out of **%s**", w.Ref(), workflow.EventSplitApproved, from.Column))
	}
	next, nextOK := w.ApprovedState(from)
	if !nextOK {
		holds = append(holds, fmt.Sprintf("workflow `%s` has no single state to create the parts in from **%s**", w.Ref(), from.Column))
	}
	if len(holds) > 0 {
		s.Log.Info("engine move not made", "issue", number, "from", from.ID, "event", workflow.EventSplitApproved, "condition", strings.Join(holds, "; "))
		return heldNote(from, holds)
	}
	res := autoResult{from: from, to: split, event: workflow.EventSplitApproved}
	marker := fmt.Sprintf(autoMoveFormat, workflow.EventSplitApproved, from.ID, split.ID, key.entry, key.round)
	is, held, err := s.moveHold(ctx, number, from, marker)
	switch {
	case err != nil:
		res.err = err
		return s.autoNote(ctx, number, w, []autoResult{s.failedMove(number, res)})
	case held != "":
		res.held = held
		return s.autoNote(ctx, number, w, []autoResult{s.heldMove(number, res)})
	}
	// The split is read again as the description is now, as `/ai approve` reads it.
	parts := parseSplit(nextactions.Strip(is.Body))
	if n := len(parts); n > maxAutoSplitParts {
		hold := tooManyParts(n)
		s.Log.Info("engine move not made", "issue", number, "from", from.ID, "event", workflow.EventSplitApproved, "condition", hold)
		return heldNote(from, []string{hold})
	}
	planner, _ := s.planningAgent(from)
	r, err := s.approveSplit(ctx, splitApproval{is: is, w: w, state: from, next: next, parts: parts, design: planner.CanDesign, engine: true})
	switch {
	case err != nil: // FR-7, EC-5
		s.Log.Error("engine split failed", "issue", number, "from", from.ID, "event", workflow.EventSplitApproved, "error", err)
		return fmt.Sprintf("\n🤖 **The engine's split failed** (`autonomy: auto`): %s. The parts made so far stay, and the ticket stays in **%s**. [Run log](%s). Fix the cause, then comment `/ai approve`: it resumes the split where it stopped and creates only the missing parts.\n",
			oneLine(err.Error()), from.Column, s.RunURL)
	case r.stop != "": // FR-6, FR-7: nothing was created
		s.Log.Info("engine move not made", "issue", number, "from", from.ID, "event", workflow.EventSplitApproved, "condition", oneLine(r.stop))
		return fmt.Sprintf("\n🤖 **Not split by the engine** (`autonomy: auto`):\n\n%s\n", r.stop)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n🤖 **Approved and split by the engine** (`autonomy: auto`, `event:%s`): from **%s** to **%s**, as the round ended cleanly with nothing left open. It made %d parts, each in **%s**:\n\n%s\n",
		workflow.EventSplitApproved, from.Column, split.Column, len(r.created), next.Column, r.list)
	b.WriteString(r.notes)
	b.WriteString(r.tail + "\n")
	b.WriteString("\n" + steerLine + "\n")
	b.WriteString(strings.TrimPrefix(r.waiting, "\n"))
	if r.waiting != "" {
		b.WriteString("\n")
	}
	b.WriteString("\n" + marker + "\n")
	return b.String()
}

// tooManyParts is the hold of a split larger than the engine approves by itself (FR-3, EC-1).
func tooManyParts(n int) string {
	return fmt.Sprintf("the split has %d parts, more than the limit of %d that the engine approves by itself: `/ai approve` creates them", n, maxAutoSplitParts)
}

// partsShortOnTime is EC-11: when the job has less time left than the agent of the state the parts
// started in, the runs queued since index queued are dropped, and the line says that the agent did not
// start in this job; empty when they start.
func (s *Service) partsShortOnTime(number int64, w workflow.Workflow, next workflow.State, queued int) string {
	if len(s.opened) <= queued {
		return ""
	}
	m, ok := w.MoveFor(next, workflow.VerbStart)
	if !ok || m.To.OnEnter == nil {
		return ""
	}
	a, err := s.agentFor(m.To.OnEnter, s.repoPolicy())
	if err != nil {
		return "" // the start gate of each queued run reports it
	}
	left, ok := s.startsInJob(a)
	if ok {
		return ""
	}
	s.opened = s.opened[:queued]
	return s.notStartedLine(number, a, left) + "\n\n"
}
