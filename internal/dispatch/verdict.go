package dispatch

import (
	"fmt"
	"regexp"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// Markers around the refiner's design verdict in the issue body. The engine writes the block after
// the refined ticket and before the design and the proposed split; a person may edit or delete it.
const (
	verdictBegin = "<!-- ai-harness:design-verdict -->"
	verdictEnd   = "<!-- /ai-harness:design-verdict -->"
)

// The two values of a verdict the refiner may give.
const (
	verdictRequired  = "required"
	verdictNotNeeded = "not needed"
)

// designVerdict is the refiner's judgement of whether a ticket needs a technical design, with its
// reason. Value is as written: a person may have typed another one.
type designVerdict struct {
	Value  string
	Reason string
}

// required reports whether the verdict sends the ticket to Architecture on approval: only the value
// "required", whatever its case and surrounding spaces.
func (v designVerdict) required() bool {
	return strings.EqualFold(strings.TrimSpace(v.Value), verdictRequired)
}

// notNeeded reports whether the verdict is "not needed".
func (v designVerdict) notNeeded() bool {
	return strings.EqualFold(strings.TrimSpace(v.Value), verdictNotNeeded)
}

// normalised is the value to compare and show: one of the two values in lower case, or the value as
// written.
func (v designVerdict) normalised() string {
	switch {
	case v.required():
		return verdictRequired
	case v.notNeeded():
		return verdictNotNeeded
	}
	return strings.TrimSpace(v.Value)
}

// verdictReport reads what follows `DESIGN:` on the refiner's verdict line: the value, an optional
// separator, then the reason. Bold or code marks around the value are ignored.
var verdictReport = regexp.MustCompile(`(?i)^[\s*_` + "`" + `]*(required|not needed)\b[*_` + "`" + `]*\s*(?:[—–:\-.,;]+\s*)?(.*)$`)

// verdictLineHelp is how the agent is told the form of the line.
const verdictLineHelp = "`DESIGN: required — <reason>` or `DESIGN: not needed — <reason>`"

// parseVerdictLine reads the text after `DESIGN:` in a refiner's report. problem says what is wrong
// with it, as the agent should read it; it is empty when the verdict is usable.
func parseVerdictLine(rest string) (v designVerdict, problem string) {
	m := verdictReport.FindStringSubmatch(strings.TrimSpace(rest))
	if m == nil {
		return designVerdict{}, fmt.Sprintf("The `DESIGN:` line must give the verdict `required` or `not needed`, then a one-line reason: %s.", verdictLineHelp)
	}
	v = designVerdict{Value: strings.ToLower(m[1]), Reason: strings.TrimSpace(m[2])}
	if v.Reason == "" {
		return v, fmt.Sprintf("The `DESIGN:` line has no reason: %s.", verdictLineHelp)
	}
	return v, ""
}

// sizeVerdict is the refiner's judgement of a ticket's size (agent.Sizes), with its reason.
type sizeVerdict struct {
	Value  string
	Reason string
}

// sizeReport reads what follows `SIZE:` on the refiner's size line: the value, an optional separator,
// then the reason. Bold or code marks around the value are ignored.
var sizeReport = regexp.MustCompile(`(?i)^[\s*_` + "`" + `]*(small|medium|large)\b[*_` + "`" + `]*\s*(?:[—–:\-.,;]+\s*)?(.*)$`)

// sizeLineHelp is how the agent is told the form of the size line.
const sizeLineHelp = "`SIZE: small — <reason>`, `SIZE: medium — <reason>` or `SIZE: large — <reason>`"

// parseSizeLine reads the text after `SIZE:` in a refiner's report. problem says what is wrong with it,
// as the agent should read it; it is empty when the size is usable.
func parseSizeLine(rest string) (v sizeVerdict, problem string) {
	m := sizeReport.FindStringSubmatch(strings.TrimSpace(rest))
	if m == nil {
		return sizeVerdict{}, fmt.Sprintf("The `SIZE:` line must give the size `small`, `medium` or `large`, then a one-line reason: %s.", sizeLineHelp)
	}
	v = sizeVerdict{Value: strings.ToLower(m[1]), Reason: strings.TrimSpace(m[2])}
	if v.Reason == "" {
		return v, fmt.Sprintf("The `SIZE:` line has no reason: %s.", sizeLineHelp)
	}
	return v, ""
}

// renderVerdict is the verdict block the engine writes in a body: the design verdict, then the size
// on its own line when the report gave one.
func renderVerdict(v designVerdict, size *sizeVerdict, ux *uxVerdict) string {
	text := fmt.Sprintf("%s\n**Design:** %s. %s\n", verdictBegin, v.normalised(), v.Reason)
	if size != nil {
		text += fmt.Sprintf("**Size:** %s. %s\n", size.Value, size.Reason)
	}
	if ux != nil {
		text += fmt.Sprintf("**UX:** %s. %s\n", ux.Value, ux.Reason)
	}
	return text + verdictEnd
}

// findVerdict locates the verdict block of a body, markers included, before the original request.
func findVerdict(body string) (start, end int, ok bool) {
	lo, limit := refinedBounds(body) // #602: after the TLDR, inside "Full ticket"
	start = strings.Index(body[lo:limit], verdictBegin)
	if start < 0 {
		return 0, 0, false
	}
	start += lo
	rel := strings.Index(body[start:limit], verdictEnd)
	if rel < 0 {
		return 0, 0, false
	}
	return start, start + rel + len(verdictEnd), true
}

// verdictText is the text of the verdict block of a body, as written, without the markers; false
// when there is none or it is empty.
func verdictText(body string) (string, bool) {
	start, end, ok := findVerdict(body)
	if !ok {
		return "", false
	}
	text := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(body[start:end], verdictBegin), verdictEnd))
	return text, text != ""
}

var (
	// verdictBlockLine reads the line of a verdict block that names it, as a person may have edited
	// it: `**Design:** required. <reason>`, bold and a list mark optional.
	verdictBlockLine = regexp.MustCompile(`(?i)^(?:[-*]\s+)?\**\s*design\s*\**\s*:\s*\**\s*(.*)$`)
	// sizeBlockLine reads the size line of a verdict block, as a person may have edited it:
	// `**Size:** small. <reason>`, bold and a list mark optional.
	sizeBlockLine = regexp.MustCompile(`(?i)^(?:[-*]\s+)?\**\s*size\s*\**\s*:\s*\**\s*(.*)$`)
	// verdictValueEnd ends the value of a verdict in a block; the reason follows.
	verdictValueEnd = regexp.MustCompile(`[.,;:—–]|\s-\s`)
)

// currentVerdict is the verdict of a body, read leniently, as a person may have edited it: the first
// line of the block that says `Design:`, or else its first line that is not the size line. The value
// runs to the first `.`, `,`, `;`, `:` or dash, and the reason is the rest. False when there is no
// block, or it is empty.
func currentVerdict(body string) (designVerdict, bool) {
	text, ok := verdictText(body)
	if !ok {
		return designVerdict{}, false
	}
	var line string
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if m := verdictBlockLine.FindStringSubmatch(l); m != nil {
			line = m[1]
			break
		}
		if line == "" && !sizeBlockLine.MatchString(l) && !uxBlockLine.MatchString(l) {
			line = l
		}
	}
	value, reason := splitBlockValue(line)
	if value == "" {
		return designVerdict{}, false
	}
	return designVerdict{Value: value, Reason: reason}, true
}

// splitBlockValue splits the text of a block line into its value, up to the first `.`, `,`, `;`, `:`
// or dash, marks trimmed, and its reason, the rest.
func splitBlockValue(line string) (value, reason string) {
	value = line
	if loc := verdictValueEnd.FindStringIndex(line); loc != nil {
		value, reason = line[:loc[0]], line[loc[1]:]
	}
	value = strings.Trim(strings.TrimSpace(value), "*_`\"")
	return value, strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(reason), "—–-:.,; "))
}

// currentSize is the size of a body, read leniently from its verdict block, as a person may have
// edited it: the first line that says `Size:`, its value compared without case. False when there is
// no block, no such line, or its value is not one of agent.Sizes.
func currentSize(body string) (string, bool) {
	text, ok := verdictText(body)
	if !ok {
		return "", false
	}
	for _, l := range strings.Split(text, "\n") {
		m := sizeBlockLine.FindStringSubmatch(strings.TrimSpace(l))
		if m == nil {
			continue
		}
		value, _ := splitBlockValue(m[1])
		if value = strings.ToLower(value); agent.IsSize(value) {
			return value, true
		}
		return "", false
	}
	return "", false
}

// withoutVerdict removes the verdict block from a text.
func withoutVerdict(text string) string {
	start, end, ok := findVerdict(text)
	if !ok {
		return text
	}
	return strings.TrimSpace(strings.TrimSpace(text[:start]) + "\n\n" + strings.TrimSpace(text[end:]))
}

// verdictTask is what the refiner's task says about the design verdict: whether to give one (on a
// workflow version that has the design_required move), and the block now in the description.
type verdictTask struct {
	Ask bool
	// UX asks for the UX verdict too (refinement.ux). It is set only with Ask: the block holds both.
	UX      bool
	Current string
}

// verdictSection is the design verdict section of a refiner's task, when it asks for one: a fixed
// section, since it holds what to do with the verdict; nothing when it does not ask.
func verdictSection(v verdictTask) task {
	if !v.Ask {
		return nil
	}
	text := "\n### Design verdict\n\nJudge whether this ticket needs a technical design by the architect before it is built, by the design criteria of your instructions. Give the verdict on a `DESIGN:` line between `SUMMARY:` and `TICKET:`: " + verdictLineHelp + ", with a one-line reason. On `/ai approve`, a ticket judged `required` goes to Architecture, where the architect designs it; any other goes on as it does today.\n\n" +
		"Judge the ticket's size too, by the size criteria of your instructions, and give it on a `SIZE:` line between `SUMMARY:` and `TICKET:`: " + sizeLineHelp + ", with a one-line reason.\n\n"
	if v.UX {
		text += "Judge how much the ticket changes what a person sees or does on a screen, on a `UX:` line between `SUMMARY:` and `TICKET:`: " + uxLineHelp + ", with a one-line reason. `none`: no user interface changes. `light`: a label, a field or a column on a screen that exists. `required`: a new screen, a new flow or a changed navigation.\n\n"
	}
	if v.Current == "" {
		text += "The description holds no verdict and no size yet.\n"
	} else {
		text += fmt.Sprintf("The verdict and the size in the description now, as a person may have edited them:\n\n%s\n\nJudge again: your verdict and your size replace them. If you change one, say why in its reason.\n", v.Current)
	}
	return task{fixed(verdictPart, verdictShorten, text)}
}

// writeVerdictReport adds the verdict to the refiner's report comment: the verdict and its reason,
// how it changed from the one the description had (previous, nil when none), and for "required",
// the edit that skips the design on approval.
func writeVerdictReport(b *strings.Builder, v designVerdict, size *sizeVerdict, previous *designVerdict) {
	fmt.Fprintf(b, "\n**Design verdict:** %s. %s\n", v.normalised(), v.Reason)
	if size != nil {
		fmt.Fprintf(b, "\n**Size:** %s. %s\n", size.Value, size.Reason)
	}
	if previous != nil && !strings.EqualFold(previous.normalised(), v.normalised()) {
		fmt.Fprintf(b, "\nThe verdict changed from %q to %q: %s\n", previous.normalised(), v.normalised(), v.Reason)
	}
	if v.required() {
		b.WriteString("\n`/ai approve` sends this ticket to **Architecture**, where the architect designs it. To skip the design on approval, set the verdict in the description to `not needed`, or delete its block, before `/ai approve`.\n")
	}
}

// approvalVerdictNote is what an approval that did not go to Architecture says about the verdict
// (v, has): nothing when there is none. split tells whether the ticket was split into parts.
func approvalVerdictNote(v designVerdict, has, split bool) string {
	if !has {
		return ""
	}
	design := "`/ai design` sends the ticket to **Architecture**"
	if split {
		design = "`/ai design` on a part sends that part to **Architecture**"
	}
	if v.notNeeded() {
		reason := ""
		if v.Reason != "" {
			reason = " (" + strings.TrimRight(v.Reason, ".") + ")"
		}
		return fmt.Sprintf("\n\nThe refiner judged that no design is needed%s. %s anyway.", reason, design)
	}
	return fmt.Sprintf("\n\nThe design verdict reads %q, which is not `required`, so the ticket did not go to **Architecture**. %s.", strings.TrimSpace(v.Value), design)
}
