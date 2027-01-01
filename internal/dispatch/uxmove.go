package dispatch

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// The engine's approval of a UX round (feature@13, #664): under `auto`, a clean designer round that
// follows a person's answers to the designer's questions moves on by itself, where `/ai approve` would
// send the ticket. Any other round waits for a person, and its report says why.
//
// From feature@14 on (#838), `/ai ux` also sends a ticket from Architecture to UX. Such a ticket returns to
// Architecture once its interface is accepted, by a person or by the engine, whatever its design verdict.

// returnsToDesign answers whether `/ai ux` moved the ticket from its design state to its current stay in
// state, and names the design state it then returns to (TD-3 of #838). It reads the ticket's label events,
// and only on a workflow version that has that return. It fails when they cannot tell (TD-5 of #838).
func (s *Service) returnsToDesign(ctx context.Context, number int64, w workflow.Workflow, state workflow.State) (design workflow.State, returns bool, err error) {
	design, ok := w.ReturnsToDesign(state)
	if !ok {
		return workflow.State{}, false, nil
	}
	events, err := s.T.LabelEvents(ctx, number)
	if err != nil {
		return workflow.State{}, false, fmt.Errorf("label events of #%d: %w", number, err)
	}
	stays := staysOf(events, s.Bot)
	last := len(stays) - 1
	if last < 0 || stays[last].label != state.Label {
		return workflow.State{}, false, fmt.Errorf("the label events of #%d do not show its current stay in %s", number, state.Column)
	}
	return design, last > 0 && stays[last-1].label == design.Label, nil
}

// revisesForUX tells whether the ticket is back in its design state, state, from a stay in UX that `/ai ux`
// started there, and the agent has delivered no design since (TD-6 of #838).
func (s *Service) revisesForUX(w workflow.Workflow, state workflow.State, events []forge.LabelEvent, comments []forge.Comment, agentName string) bool {
	ux, ok := w.MoveFor(state, workflow.VerbUX)
	if !ok {
		return false
	}
	if design, ok := w.ReturnsToDesign(ux.To); !ok || design.ID != state.ID {
		return false
	}
	stays := staysOf(events, s.Bot)
	last := len(stays) - 1
	if last < 2 || stays[last].label != state.Label || stays[last-1].label != ux.To.Label || stays[last-2].label != state.Label {
		return false
	}
	return !slices.ContainsFunc(runRecords(comments, s.Bot, agentName, -1), func(r runRecord) bool {
		return r.entry >= stays[last].since && deliveredDesign(r.comment.Body, agentName)
	})
}

// uxAdvance makes the engine's move at the end of a designer round. design is the interface design as
// the designer reported it, without the mock-up links the engine adds; body is the description as the
// round wrote it. It returns the note for the report, and whether the ticket moved.
func (r *stateRun) uxAdvance(ctx context.Context, design, body string) (note string, moved bool) {
	var verdict *designVerdict
	if v, ok := currentVerdict(body); ok {
		verdict = &v
	}
	to, _ := approvalTarget(r.w, r.state, verdict)
	origin, returns, originErr := r.s.returnsToDesign(ctx, r.is.Number, r.w, r.state)
	why := "as the round ended cleanly and follows the person's answers to the designer's questions"
	switch {
	case toDesign(r.w, r.state, to):
		why += ", and the design verdict is `required`: the architect designs it first"
	case returns:
		to = origin
		why += fmt.Sprintf(", and `/ai ux` sent the ticket here from **%s**: it returns there whatever its design verdict", origin.Column)
	}
	return r.s.advanceWith(ctx, r.is.Number, r.w, r.state, to, moveKey{entry: r.entry, round: r.round},
		func() []string { return r.uxHolds(ctx, design, body, verdict, returns, originErr) }, moveExtras{why: why})
}

// uxHolds are the conditions that hold a designed ticket in UX under `auto`, empty when it may move on.
// They are read together, so that the report names each. returns and originErr are the answer of
// returnsToDesign: the verdict holds no ticket that returns to Architecture, and an unknown origin holds it.
func (r *stateRun) uxHolds(ctx context.Context, design, body string, verdict *designVerdict, returns bool, originErr error) []string {
	var out []string
	if originErr != nil {
		r.s.Log.Error("cannot tell whether the ticket came to UX from its design state", "issue", r.is.Number, "agent", r.agent.Name, "error", originErr)
		out = append(out, fmt.Sprintf("the engine could not tell where this stay in **%s** began (%s)", r.state.Column, oneLine(originErr.Error())))
	}
	byVerdict := originErr == nil && !returns // where the ticket goes depends on its design verdict
	if why := r.s.notAfterAnswers(ctx, r.comments, r.agent.Name, r.entry); why != "" {
		out = append(out, why)
	}
	if openUXQuestions(design) {
		out = append(out, "the interface design leaves an open question: its \"Open questions\" section is not `None`")
	}
	if byVerdict && verdict == nil {
		out = append(out, "the description holds no design verdict")
	}
	if byVerdict && len(currentSplit(body)) > 0 && (verdict == nil || !verdict.required()) {
		out = append(out, "the description holds a proposed split and the design verdict is not `required`: `/ai approve` creates its parts")
	}
	if why := r.commentDuringRound(ctx); why != "" {
		out = append(out, why)
	}
	return out
}

// notAfterAnswers says why a designer round does not follow a person's answers, "" when it does.
// comments are those the round was given, and entry is the ticket's stay in the state. The newest of
// three events of the stay decides: a question of the designer, an accepted `/ai fix`, a delivered
// design. A run that failed, was lost, deferred or stopped is none of them, so the round that runs
// again keeps the result of the one it replaces.
func (s *Service) notAfterAnswers(ctx context.Context, comments []forge.Comment, agentName string, entry int64) string {
	const (
		noEvent = iota
		asked
		fixed
		delivered
	)
	event, at := noEvent, int64(0)
	newer := func(kind int, id int64) {
		if id > at {
			event, at = kind, id
		}
	}
	runs := runRecords(comments, s.Bot, agentName, entry)
	for _, run := range runs {
		switch {
		case deliveredUX(run.comment.Body, agentName):
			newer(delivered, run.comment.ID)
		case run.question:
			newer(asked, run.comment.ID)
		}
	}
	if len(runs) > 0 {
		for _, c := range comments {
			if c.ID <= runs[0].comment.ID || c.Author != s.Bot || !strings.Contains(c.Body, retryMarker) {
				continue
			}
			if _, ok := ParseFixAck(c.Body); ok {
				newer(fixed, c.ID)
			}
		}
	}
	switch event {
	case asked:
		answer, err := s.answerAfter(ctx, comments, at)
		if err != nil {
			s.Log.Error("cannot tell whether the designer's question was answered", "agent", agentName, "error", err)
			return fmt.Sprintf("the engine could not tell whether the designer's question was answered (%s)", oneLine(err.Error()))
		}
		if answer == nil {
			return "the designer's last question has no answer"
		}
		return ""
	case fixed:
		return "the round follows `/ai fix`: check the change you asked for"
	case delivered:
		return "a design was already delivered since the last answer to the designer"
	}
	return "the round asked no question, so nobody has had a say in this interface yet"
}

// deliveredUX tells whether a run's comment is the report of a delivered interface design.
func deliveredUX(body, agentName string) bool {
	return strings.HasPrefix(body, fmt.Sprintf(designedUXLine, agentName))
}

// openUXQuestions tells whether the "Open questions" section of an interface design holds any text
// other than `None`. A deeper heading is part of the section's text.
func openUXQuestions(design string) bool {
	text := strings.TrimSpace(designSection(design, "### Open questions"))
	return text != "" && !strings.EqualFold(strings.TrimSuffix(text, "."), "none")
}

// commentDuringRound names a plain comment or an `/ai fix` that someone who may command agents wrote
// after the round read the comments, so that the designer did not read it; "" when there is none. It
// also holds the ticket when that cannot be told.
func (r *stateRun) commentDuringRound(ctx context.Context) string {
	s, number := r.s, r.is.Number
	unread := func(err error) string {
		s.Log.Error("cannot tell whether a comment came during the round", "issue", number, "agent", r.agent.Name, "error", err)
		return fmt.Sprintf("the engine could not tell whether a comment came during the round (%s)", oneLine(err.Error()))
	}
	now, err := s.T.ListComments(ctx, number)
	if err != nil {
		return unread(err)
	}
	for _, c := range now {
		if c.Author == s.Bot || slices.ContainsFunc(r.comments, func(o forge.Comment) bool { return o.ID == c.ID }) {
			continue
		}
		if verb, _, isCmd := ParseCommand(c.Body); isCmd && verb != "fix" {
			continue
		}
		ok, err := s.mayCommand(ctx, c.Author)
		if err != nil {
			return unread(err)
		}
		if ok {
			return fmt.Sprintf("a comment by @%s came during the round, and the designer did not read it: `/ai fix <what to change>` or `/ai approve` goes on", c.Author)
		}
	}
	return ""
}

// withoutApprove leaves out the lines of a TLDR or a summary that name `/ai approve`: the designer
// wrote them before the engine approved the round.
func withoutApprove(text string) string {
	lines := slices.DeleteFunc(strings.Split(text, "\n"), func(l string) bool { return strings.Contains(l, "/ai approve") })
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
