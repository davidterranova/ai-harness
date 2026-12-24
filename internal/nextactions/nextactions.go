// Package nextactions builds the "Next possible actions" block: a collapsed section that tells a
// user what they can do with a ticket in its current state. The engine keeps it at the end of the
// ticket's description and of the pull requests it opened for the ticket (pulls.go), and appends it to
// the comments it posts when a run ends or a command changes the ticket. It is built only from the ticket's workflow version, its state and its labels, so it
// stays right for every workflow version.
//
// The package also places, carries and strips the cost section the engine keeps directly above the
// block in a ticket's description (cost.go); the dispatch package computes its content.
package nextactions

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/optin"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// The markers around the block. The engine overwrites what is between them.
const (
	Begin = "<!-- ai-harness:next -->"
	End   = "<!-- /ai-harness:next -->"
)

// The ai/* labels that say what an agent is doing on a ticket.
const (
	LabelWorking    = "ai/working"
	LabelNeedsInput = "ai/needs-input"
	LabelFailed     = "ai/failed"
	LabelPaused     = "ai/paused"
	LabelDeferred   = "ai/deferred"
)

// Implementer is the agent that works on a ticket's branch.
const Implementer = "implementer"

// ReviewsWork reports whether the state's agent reviews the work and rework goes back to the
// implementer: where `/ai resolve-conflicts` works, and `/ai fix` sends the ticket back.
func ReviewsWork(w workflow.Workflow, st workflow.State) bool {
	back, ok := w.ReworkTarget(st)
	return st.OnEnter != nil && ok && back.OnEnter != nil && back.OnEnter.Agent == Implementer
}

// resolveLine offers `/ai resolve-conflicts`; it is listed where ReviewsWork holds.
const resolveLine = "- `/ai resolve-conflicts [guidance]`: when the pull request conflicts with its base, merge the base into its branch and have the implementer resolve the conflicts. The ticket stays here, and no review round is counted.\n"

// autoResolveLine is what a ticket in review under `auto` gets about conflicts (FR-14 of #569): the
// engine merges the base by itself, once for each tip of the base.
const autoResolveLine = "🤖 Under `auto`, when the pull request conflicts with its base, the engine merges the base into its branch by itself, once for each tip of the base, and the implementer resolves the conflicts. `/ai resolve-conflicts <guidance>` steers it.\n"

// ErrMarkers is returned when a text holds a start marker without its end marker, or more than one
// block: the engine cannot tell which part of the text is its own.
var ErrMarkers = errors.New("the next-actions markers are unbalanced or repeated")

// Ticket is what the block is built from.
type Ticket struct {
	// Number is named in the block when it is not zero: a reply on a pull request describes the ticket
	// the pull request implements.
	Number   int64
	Workflow workflow.Workflow
	State    workflow.State
	// Open is false for a closed ticket, which is done whatever its status label says.
	Open bool
	// Labels are the ticket's labels; only the ai/* ones are read.
	Labels []string
	// Plans tells whether an agent refines or designs tickets, which is what `/ai approve` and the
	// feedback `/ai fix` work on. Nil means no agent does.
	Plans func(agent string) bool
	// Patches are the CI patches the pull request the block is on hands over and nobody applied; only
	// the block of a pull request has any.
	Patches []Patch
	// Suites are the opt-in test suites due on the pull request the block is on (optin.Due); only the
	// block of an open pull request of an open ticket has any.
	Suites []optin.Pending
	// Waiting are the CI handoffs of the merged pull requests of a closed ticket that wait for a human
	// (Pulls.Waiting); on a pull request's block, only that pull request's.
	Waiting []Waiting
	// WaitsFor are the open issues that keep `/ai start` from moving the ticket, a part of a split
	// ticket (see WaitsFor). Empty when none does.
	WaitsFor []int64
	// ReviewStop is set while the ticket is stopped at the review round cap: the block then lists the
	// command that grants more rounds (FillReviewStop). Nil otherwise.
	ReviewStop *ReviewStop
	// Autonomy is the ticket's involvement level and where it comes from; nil leaves it out.
	Autonomy *Autonomy
}

// Autonomy is a ticket's involvement level (guided, standard or auto) and where it comes from.
type Autonomy struct {
	Level string
	// Command is the comment of the command that set the level, on issue On with verb Verb; 0 means
	// the level is the repository's (`autonomy` in .ai-harness/project.yaml).
	Command, On int64
	Verb        string
}

// describe words the level and its source, for the block (FR-18 of #430).
func (a Autonomy) describe() string {
	if a.Command == 0 {
		return fmt.Sprintf("**Involvement level:** `%s`, the repository's (`autonomy`).\n", a.Level)
	}
	return fmt.Sprintf("**Involvement level:** `%s`, set by `/ai %s --autonomy %s` (comment %d on #%d).\n", a.Level, a.Verb, a.Level, a.Command, a.On)
}

func (t Ticket) has(label string) bool {
	for _, l := range t.Labels {
		if l == label {
			return true
		}
	}
	return false
}

func (t Ticket) plans() bool {
	return t.State.OnEnter != nil && t.Plans != nil && t.Plans(t.State.OnEnter.Agent)
}

// Build returns the block, markers included. It starts with a horizontal rule, then a collapsed
// <details> element.
func Build(t Ticket) string {
	var b strings.Builder
	b.WriteString(Begin + "\n---\n<details><summary>Next possible actions</summary>\n\n")
	if t.Open {
		writeOpen(&b, t)
	} else {
		writeDone(&b, t)
	}
	b.WriteString("\n</details>\n" + End)
	return b.String()
}

func subject(t Ticket) string {
	if t.Number > 0 {
		return fmt.Sprintf("Ticket #%d", t.Number)
	}
	return "This ticket"
}

const askLine = "- `/ai ask <question>`: ask the assistant about this ticket. It answers in a comment and changes nothing.\n"

func writeDone(b *strings.Builder, t Ticket) {
	fmt.Fprintf(b, "%s is done: nothing is left to move or run.\n\n", subject(t))
	b.WriteString("**Commands** (comment on the ticket):\n\n" + askLine)
	writeWaiting(b, t.Waiting)
}

func (t Ticket) split() bool {
	return t.Workflow.SplitState != "" && t.State.ID == t.Workflow.SplitState
}

// startMove is the move `/ai start` makes in the workflow: from the first state it moves a ticket out
// of, which is where the parts of a split wait.
func startMove(w workflow.Workflow) (workflow.State, workflow.Move, bool) {
	for _, st := range w.States {
		if m, ok := w.MoveFor(st, workflow.VerbStart); ok {
			return st, m, true
		}
	}
	return workflow.State{}, workflow.Move{}, false
}

func writeOpen(b *strings.Builder, t Ticket) {
	fmt.Fprintf(b, "%s is in **%s** (`%s`), workflow `%s`.\n", subject(t), t.State.Column, t.State.Label, t.Workflow.Ref())
	if t.Autonomy != nil {
		b.WriteString("\n" + t.Autonomy.describe())
		if t.Autonomy.Level == "auto" && ReviewsWork(t.Workflow, t.State) {
			b.WriteString("\n" + autoResolveLine)
		}
	}
	if t.split() {
		b.WriteString("\nIt is split: it waits for its parts, and closes on its own once they are done.\n")
	}
	if len(t.WaitsFor) > 0 {
		fmt.Fprintf(b, "\n⏳ It waits for %s, the open issues that block it: `/ai start` moves it only once they are closed or the dependency is removed.\n", Refs(t.WaitsFor))
	}
	writeLabels(b, t)
	writeMoves(b, t)
	if h := t.State.OnEnter; h != nil {
		fmt.Fprintf(b, "\n**Agent:** the `%s` agent works in this state. Its report follows in a comment.\n", h.Agent)
	}
	b.WriteString("\n**Commands** (comment on the ticket):\n\n")
	for _, c := range commands(t) {
		b.WriteString(c)
	}
	writePatches(b, t.Patches)
	writeSuites(b, t.Suites)
}

// labelAdvice is what each ai/* label asks of the user, in the order the labels are shown.
var labelAdvice = []struct{ label, text string }{
	{LabelWorking, "an agent is working. Wait for its report in a comment, or `/ai stop` it."},
	{LabelNeedsInput, "the agent asked a question. Answer in a plain comment (no `/ai`), or `/ai fix <instructions>`."},
	{LabelFailed, "the last run failed. Read the failure comment, then `/ai retry`."},
	{LabelDeferred, "the agent waits for the usage limit to reset, and runs again by itself after it. `/ai retry` runs it now, `/ai stop` cancels it."},
	{LabelPaused, "agents are paused on this ticket. Comment `/ai resume` to resume."},
}

// reviewStopAdvice is what ai/needs-input asks of the user on a ticket stopped at the review round
// cap, in place of an answer to a question.
const reviewStopAdvice = "the review round cap was reached. Use `/ai retry --rounds` below, merge the pull request, fix it by hand, or `/ai fix <what to do>`."

func writeLabels(b *strings.Builder, t Ticket) {
	var lines []string
	for _, a := range labelAdvice {
		if !t.has(a.label) {
			continue
		}
		text := a.text
		if a.label == LabelNeedsInput && t.ReviewStop != nil {
			text = reviewStopAdvice
		}
		lines = append(lines, fmt.Sprintf("- `%s`: %s\n", a.label, text))
	}
	if len(lines) > 0 {
		b.WriteString("\n**What the labels ask of you:**\n\n" + strings.Join(lines, ""))
	}
}

// writeMoves lists the moves a command makes. The engine declines them while an agent works.
func writeMoves(b *strings.Builder, t Ticket) {
	moves := t.Workflow.MoveCommands(t.State)
	switch {
	case len(moves) == 0 && t.split():
		b.WriteString("\n**Move the ticket:** no command moves it; the engine does once its parts are done.\n")
		return
	case len(moves) == 0:
		b.WriteString("\n**Move the ticket:** no move command (`/ai start`, `design`, `refine`, `reproduce`, `back`) applies from here.\n")
		return
	case t.has(LabelWorking):
		b.WriteString("\n**Move the ticket:** wait for the agent's report, or `/ai stop` it, then comment a command.\n")
		return
	}
	b.WriteString("\n**Move the ticket** (comment the command):\n\n")
	for _, m := range moves {
		fmt.Fprintf(b, "- `/ai %s`: move it to **%s**.\n", m.Verb, m.To.Column)
	}
}

// commands lists the `/ai` commands the engine accepts for the ticket in its state and with its
// labels (see the dispatch package for the rules); the ones it would decline are left out.
func commands(t Ticket) []string {
	working, paused := t.has(LabelWorking), t.has(LabelPaused)
	hook := t.State.OnEnter
	out := []string{askLine}
	if t.plans() && !working {
		out = append(out, "- `/ai approve`: approve the refined or designed ticket and move it on.\n")
		if line, ok := approveStartLine(t.Workflow, t.State); ok {
			out = append(out, line)
		}
	}
	if from, m, ok := startMove(t.Workflow); ok && t.split() {
		out = append(out, fmt.Sprintf("- `/ai start`: start every part still in **%s** that no open issue blocks: each moves to **%s**, as `/ai start` on the part would. A blocked part waits until its blockers are closed or the dependency is removed.\n", from.Column, m.To.Column))
	}
	back, canBack := t.Workflow.ReworkTarget(t.State)
	switch {
	case t.plans() && !working && !paused: // planAgain refuses a paused or working ticket

		out = append(out, fmt.Sprintf("- `/ai fix <what to change>`: the `%s` agent runs again with your feedback.\n", hook.Agent))
	case !t.plans() && hook != nil && canBack: // a state with no agent has no work to send back
		out = append(out, fmt.Sprintf("- `/ai fix <what to change>`: send the ticket back to **%s** with your instructions.\n", back.Column))
	}
	if ReviewsWork(t.Workflow, t.State) && !working && !paused {
		out = append(out, resolveLine)
	}
	if hook != nil && !paused && !working {
		out = append(out, fmt.Sprintf("- `/ai retry`: run the `%s` agent again.\n", hook.Agent))
		if stop := t.ReviewStop; stop != nil {
			out = append(out, reviewStopLine(*stop))
		}
	}
	if working || (hook != nil && !paused) {
		out = append(out, "- `/ai stop`: pause the agents on this ticket (adds `ai/paused`).\n")
	}
	if paused {
		out = append(out, "- `/ai resume`: remove `ai/paused` and start the agent due in this state.\n")
	}
	if !working {
		out = append(out, "- `/ai migrate <workflow>@<version>`: follow another version of a workflow from now on.\n")
	}
	return out
}

// approveStartLine offers `/ai approve --start` where the state an approval leads to has a `/ai
// start` move.
func approveStartLine(w workflow.Workflow, st workflow.State) (string, bool) {
	next, ok := w.ApprovedState(st)
	if !ok {
		return "", false
	}
	m, ok := w.MoveFor(next, workflow.VerbStart)
	if !ok {
		return "", false
	}
	line := fmt.Sprintf("- `/ai approve --start`: approve the ticket and start it at once: it moves to **%s**, then to **%s**, as `/ai start` would. A split starts every part that no open issue blocks.", next.Column, m.To.Column)
	if design, gated := w.DesignRequiredTarget(st); gated {
		line += fmt.Sprintf(" A `required` design verdict sends the ticket to **%s** instead, unstarted.", design.Column)
	}
	return line + "\n", true
}

// locate finds the one block of a text: where it starts and where it ends, end marker included.
// found is false when there is none; ErrMarkers when the markers do not form exactly one block.
func locate(text string) (start, end int, found bool, err error) {
	begins, ends := strings.Count(text, Begin), strings.Count(text, End)
	if begins == 0 && ends == 0 {
		return 0, 0, false, nil
	}
	start, stop := strings.Index(text, Begin), strings.Index(text, End)
	if begins != 1 || ends != 1 || stop < start {
		return 0, 0, false, ErrMarkers
	}
	return start, stop + len(End), true, nil
}

// Apply puts the block at the end of a description: it replaces the block the description has, or
// appends one. Every byte outside the block stays as it is. A block that is not last (a human wrote
// after it) is moved to the end. It returns ErrMarkers, and no text, when the markers are unbalanced
// or repeated.
func Apply(body, block string) (string, error) {
	start, end, found, err := locate(body)
	if err != nil {
		return "", err
	}
	switch {
	case !found:
		return appendBlock(body, block), nil
	case strings.TrimSpace(body[end:]) == "":
		return body[:start] + block + body[end:], nil
	}
	return appendBlock(body[:start]+body[end:], block), nil
}

func appendBlock(text, block string) string {
	switch {
	case text == "" || strings.HasSuffix(text, "\n\n"):
	case strings.HasSuffix(text, "\n"):
		text += "\n"
	default:
		text += "\n\n"
	}
	return text + block + "\n"
}

// Current returns the block a text holds, markers included; false when it holds none or its markers
// are unbalanced.
func Current(text string) (string, bool) {
	start, end, found, err := locate(text)
	if err != nil || !found {
		return "", false
	}
	return text[start:end], true
}

// Carry puts the block that from holds at the end of to, and the cost section that from holds
// directly above it, and the "Before merging" block first (CarryGate), for a body the engine rewrites
// from scratch. What from does not hold, or to
// cannot take, is left out, and to is otherwise returned as it is.
func Carry(from, to string) string {
	if block, ok := Current(from); ok {
		if out, err := Apply(to, block); err == nil {
			to = out
		}
	}
	if section, ok := CurrentCost(from); ok {
		if out, err := ApplyCost(to, section); err == nil {
			to = out
		}
	}
	return CarryGate(from, to)
}

// Strip removes the block, the cost section and the "Before merging" block (gate.go) from a text,
// for what an agent reads and what the engine reads as ticket text. A text whose markers of one kind
// are not balanced keeps that part as it is.
func Strip(text string) string {
	text = stripGate(stripCost(text))
	start, end, found, err := locate(text)
	if err != nil || !found {
		return text
	}
	return join(text[:start], text[end:])
}

// InsertAbove puts a line into a description just above its cost section and its block, whichever
// comes first, or at the end when it has neither, as a line of its own. A text whose markers are
// unbalanced gets the line at the end.
func InsertAbove(body, line string) string {
	at := len(body)
	if start, _, found, err := locate(body); err == nil && found {
		at = start
	}
	if start, _, found, err := locateCost(body); err == nil && found && start < at {
		at = start
	}
	before, after := strings.TrimRight(body[:at], " \t\r\n"), body[at:]
	if before != "" {
		before += "\n\n"
	}
	if after == "" {
		return before + line + "\n"
	}
	return before + line + "\n\n" + after
}

// Update brings the block of an issue's description up to date. It reads the issue right before it
// writes, so an edit saved before that read is kept, builds the block from the issue as read, and
// writes only when the description changes. A pull request is left alone here: it has no workflow
// state of its own, and Pulls writes its block.
// build returns false when the issue has no block to show. It returns whether it wrote.
func Update(ctx context.Context, t forge.Issues, number int64, build func(forge.Issue) (string, bool)) (bool, error) {
	is, err := t.GetIssue(ctx, number)
	if err != nil {
		return false, fmt.Errorf("read the description of #%d: %w", number, err)
	}
	if is.IsPull {
		return false, nil
	}
	block, ok := build(is)
	if !ok {
		return false, nil
	}
	body, err := Apply(is.Body, block)
	if err != nil {
		return false, fmt.Errorf("description of #%d: %w", number, err)
	}
	if body == is.Body {
		return false, nil
	}
	if err := t.EditIssueBody(ctx, number, body); err != nil {
		return false, fmt.Errorf("write the description of #%d: %w", number, err)
	}
	return true, nil
}

// AppendTo adds the block to the end of a comment, after its text and before any hidden marker the
// caller adds. An empty block leaves the comment as it is.
func AppendTo(comment, block string) string {
	if block == "" {
		return comment
	}
	return strings.TrimRight(comment, "\n") + "\n\n" + block
}
