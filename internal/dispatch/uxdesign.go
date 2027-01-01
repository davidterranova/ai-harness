package dispatch

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// The UX state (feature@12 and later, docs/plans/ux-designer.md): the designer works on the interface of
// a refined ticket with a person, and the engine keeps what they agree in the description, where it
// binds the agents that build and review. A person approves the design, or, under `auto` from feature@13 on,
// the engine after a clean round that follows the person's answers (uxmove.go).

// Markers around the interface design in the issue body. The engine writes the block after the
// refined ticket and before the architect's design and the proposed split.
const (
	uxBegin = "<!-- ai-harness:ux -->"
	uxEnd   = "<!-- /ai-harness:ux -->"
)

// uxSections are the headings every interface design has, in this order.
var uxSections = []string{
	"## Interface design",
	"### Screens",
	"### States",
	"### Phone width and accessibility",
	"### Decisions",
	"### Open questions",
}

var interfaceLine = regexp.MustCompile(`^INTERFACE:\s*(.*)$`)

// uxReportText is a designer's report.
type uxReportText struct {
	TLDR, Summary, Design string
	Mockups               []mockup
}

// parseUXReport reads a designer's report: a SUMMARY line, then an INTERFACE: section to the end.
func parseUXReport(text string) (uxReportText, bool) {
	var out uxReportText
	var design strings.Builder
	found := false
	tldr, text := parseTLDR(unwrapFence(text))
	text, out.Mockups = splitMockups(text)
	out.TLDR = tldr
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimRight(line, " \t\r")
		switch {
		case found:
			design.WriteString(line + "\n")
		case summaryLine.MatchString(trimmed):
			out.Summary = strings.TrimSpace(summaryLine.FindStringSubmatch(trimmed)[1])
		case interfaceLine.MatchString(trimmed):
			found = true
			if rest := interfaceLine.FindStringSubmatch(trimmed)[1]; rest != "" {
				design.WriteString(rest + "\n")
			}
		}
	}
	out.Design = withoutMockups(design.String())
	return out, found && out.Design != ""
}

func (d uxReportText) problems() []string {
	out := append(tldrProblems(d.TLDR), mockupProblems(d.Mockups)...)
	var miss []string
	for _, h := range uxSections {
		if !regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(h) + `\s*$`).MatchString(d.Design) {
			miss = append(miss, "`"+h+"`")
		}
	}
	if len(miss) > 0 {
		out = append(out, fmt.Sprintf("The interface design lacks the sections %s.", strings.Join(miss, ", ")))
	}
	for _, m := range engineMarkers {
		if strings.Contains(d.Design, m) {
			out = append(out, fmt.Sprintf("The interface design must not contain the engine marker `%s`.", m))
		}
	}
	return out
}

// findUX locates the interface design block of a body, markers included, before the original request.
func findUX(body string) (start, end int, ok bool) {
	lo, limit := refinedBounds(body)
	start = strings.Index(body[lo:limit], uxBegin)
	if start < 0 {
		return 0, 0, false
	}
	start += lo
	rel := strings.Index(body[start:limit], uxEnd)
	if rel < 0 {
		return 0, 0, false
	}
	return start, start + rel + len(uxEnd), true
}

// currentUX is the interface design of a body, without the markers; false when there is none.
func currentUX(body string) (string, bool) {
	start, end, ok := findUX(body)
	if !ok {
		return "", false
	}
	text := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(body[start:end], uxBegin), uxEnd))
	return text, text != ""
}

// insertUX puts an interface design block in a body: in place of the one it has, or else before the
// architect's design, the proposed split and the original request.
func insertUX(body, block string) string {
	if start, end, ok := findUX(body); ok {
		return body[:start] + block + body[end:]
	}
	at := len(body)
	if i := strings.Index(body, originalBegin); i >= 0 {
		at = i
	}
	if start, _, ok := findSplit(body); ok {
		at = min(at, start)
	}
	if start, _, ok := findDesign(body); ok {
		at = min(at, start)
	}
	return strings.TrimRight(body[:at], "\n") + "\n\n" + block + "\n\n" + body[at:]
}

// uxNeeded reports whether the UX verdict in the description, as a person may have edited it, is
// "required" and no interface design has been written yet: an approval then sends the ticket to the
// designer.
func uxNeeded(body string) bool {
	if _, designed := currentUX(body); designed {
		return false
	}
	text, ok := verdictText(body)
	if !ok {
		return false
	}
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if loc := uxBlockLine.FindStringIndex(l); loc != nil {
			value, _ := splitBlockValue(strings.TrimSpace(strings.TrimLeft(l[loc[1]:], "* ")))
			return strings.EqualFold(value, uxRequired)
		}
	}
	return false
}

// uxSection is the agreed interface design in the architect's task; nothing when there is none.
func uxSection(body string) task {
	text, ok := currentUX(body)
	if !ok {
		return nil
	}
	return task{clipped(designPart, rankDesign, "\n### Interface design\n\nA person agreed this interface. Design the feature so that it holds: each UX-n binds.\n\n", text, noLimit, "\n")}
}

// uxTask is the task of a designer's run.
func (r *stateRun) uxTask(base string) task {
	_, original := splitBody(r.is.Body)
	ticket := clipped(refinedPart, rankRefined, fmt.Sprintf("## Issue #%d: %s\n\n### Refined ticket\n\n", r.is.Number, r.is.Title), refinedTicket(r.is.Body), noLimit, "\n").rewritten()
	ticket.wrap = orNone
	t := task{
		fixed(instructionsPart, "", fmt.Sprintf("Design the interface of issue #%d of the repository %s with the person on the ticket. The repository is checked out in the current directory, on the branch `%s`, for reading only.\n\n", r.is.Number, r.s.Repo, base)),
		ticket,
	}
	if current, ok := currentUX(r.is.Body); ok {
		t = append(t, clipped(designPart, rankDesign, "\n### Current interface design\n\nStart from it, as a person may have edited it, and change what the discussion asks for.\n\n", current, noLimit, "\n").rewritten())
	}
	if rules := r.mockupTask(); rules != "" {
		t = append(t, fixed(instructionsPart, "", rules))
	}
	t = append(t, originalSection("\n### Original request\n\n", original), discussionSection(r.comments))
	return t.and(answerSection(r.answer)...)
}

// designUX runs the agent that designs the interface. The ticket then waits for a person, who sends
// feedback (`/ai fix`) or approves (`/ai approve`), unless the engine approves the round (uxAdvance).
func (r *stateRun) designUX(ctx context.Context) error {
	ctx, base, done, err := r.readOnlyCheckout(ctx)
	if err != nil {
		return err
	}
	defer done()
	defer r.s.removePictures(r.is.Number, r.agent) // runs before done, whose Discard restores a tracked path of that name
	return r.runReport(ctx, r.uxTask(base), "interface design",
		"Finish with the full report in the format of the task: a `SUMMARY:` line, then `INTERFACE:` with every section of the template.",
		func(text string) ([]string, func() error, error) {
			rep, ok := parseUXReport(text)
			if !ok {
				return []string{"Your last message has no `INTERFACE:` section, so it is not a report."}, nil, nil
			}
			return rep.problems(), func() error { return r.deliverUX(ctx, rep) }, nil
		})
}

// designedUXLine opens every report of a designer round that delivered a design, with the agent's name;
// deliveredUX recognises the report by it.
const designedUXLine = "🎨 **The `%s` agent designed the interface.**"

// deliverUX writes the interface design into the body, makes the engine's move when the round allows it,
// and replaces the run's comment with a report.
func (r *stateRun) deliverUX(ctx context.Context, rep uxReportText) error {
	s, number := r.s, r.is.Number
	// The description is read right before it is written, so a write made during the run is kept.
	current, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return fmt.Errorf("read the description of #%d before writing the interface design: %w", number, err)
	}
	_, flat := unfoldDescription(current.Body)
	design := rep.Design
	// What the designer changed in the checkout is dropped before the repository's command renders.
	if err := s.States.Work.Discard(ctx); err != nil {
		return err
	}
	published, unpublished := r.publishMockups(ctx, rep.Mockups)
	if links := descriptionMockups(published); links != "" {
		design += "\n\n" + links
	}
	body := insertUX(flat, uxBegin+"\n"+design+"\n"+uxEnd)
	tldr := rep.TLDR
	if tldr == "" {
		tldr = rep.Summary
	}
	body = foldDescription(tldr, body)
	if got, _ := currentUX(body); got != design {
		return fmt.Errorf("the interface design was not written in the description of #%d, which is unchanged: `/ai retry` writes it again", number)
	}
	if err := s.T.EditIssueBody(ctx, number, body); err != nil {
		return fmt.Errorf("write the interface design in the description of #%d: %w", number, err)
	}
	s.syncNext(ctx, number)
	note, moved := r.uxAdvance(ctx, rep.Design, body)
	summary := rep.Summary
	if moved {
		summary = withoutApprove(summary)
		if tldr = withoutApprove(tldr); tldr == "" {
			tldr = summary
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, designedUXLine, r.agent.Name)
	if summary != "" {
		b.WriteString(" " + summary)
	}
	if moved {
		b.WriteString("\n\nThe description now holds the interface design: its UX-n decisions bind the agents that build and review.\n")
	} else {
		b.WriteString("\n\nThe description now holds the interface design. Comment `/ai fix <what to change>` for another round, or `/ai approve` to accept it: its UX-n decisions then bind the agents that build and review.\n")
	}
	if warnings := warningLines(tldr); warnings != "" && s.checksPictures(r.agent) {
		b.WriteString("\n" + warnings + "\n")
	}
	if section := commentMockups(published); section != "" {
		b.WriteString("\n" + section + "\n")
	}
	if unpublished != "" {
		b.WriteString("\n" + unpublished + "\n")
	}
	view := newReportView(b.String())
	view.TLDR, view.Note, view.Tail = tldr, note, fmt.Sprintf("\n%s\n\n%s", r.reportClosing(), r.tag)
	if !moved { // the move cleared the label, and the next state's agent may have set it since
		s.setAgentLabel(ctx, number, "")
	}
	return s.finishRun(ctx, number, r.claim.ID, foldReport(view, reportLimit))
}
