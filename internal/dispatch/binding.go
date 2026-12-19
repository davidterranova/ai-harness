package dispatch

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

var (
	// designLinkLine is the line a part of a split designed ticket holds (designLinkFormat).
	designLinkLine = regexp.MustCompile(`(?m)^Technical design: #(\d+)\s*$`)
	// bindingLine is the line of a part's design slice that names the decisions that bind it.
	bindingLine = regexp.MustCompile(`(?m)^\s*Binding decisions:(.*)$`)
	decisionID  = regexp.MustCompile(`TD-\d+`)
	// decisionRow matches single-line items only: a decision edited onto several lines is cut to its first line.
	decisionRow = regexp.MustCompile(`(?m)^\s*[-*]\s+\*\*(TD-\d+)\*\*.*$`)
)

// technicalDesign is the "Technical design" section of the implementer's and the reviewer's tasks
// (A-18, A-19, A-20). It is empty for a ticket with no design block and no design link, so that
// ticket's task does not change. A design link is read through the tracker; a link that cannot be
// read does not fail the run: the section says so. The binding decisions are never cut; the design
// text is cut at its rank (A-1).
func (s *Service) technicalDesign(ctx context.Context, body string) task {
	body = nextactions.Strip(body)
	if design, ok := currentDesign(body); ok {
		return designTask("", agreedDecisions(design), design, true)
	}
	m := designLinkLine.FindStringSubmatch(body)
	if m == nil {
		return nil
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		s.Log.Warn("technical design not read: bad issue number", "link", m[1], "error", err)
		return unreadDesign(m[1])
	}
	parent, err := s.T.GetIssue(ctx, n)
	if err != nil {
		s.Log.Warn("technical design not read", "issue", n, "error", err)
		return unreadDesign(n)
	}
	design, ok := currentDesign(nextactions.Strip(parent.Body))
	if !ok {
		s.Log.Warn("technical design not read: the issue has no design block", "issue", n)
		return unreadDesign(n)
	}
	decisions := agreedDecisions(design)
	if line := bindingLine.FindStringSubmatch(body); line != nil {
		decisions = sliceDecisions(decisions, decisionID.FindAllString(line[1], -1))
	}
	return designTask(fmt.Sprintf(" (the design of #%d, for context)", n), decisions, design, false)
}

// agreedDecisions lists the TD-n items of a design's agreed decisions.
func agreedDecisions(design string) []string {
	return trimmed(decisionRow.FindAllString(designSection(design, "### Agreed decisions"), -1))
}

// sliceDecisions keeps the decisions a part's slice names, in the slice's order. A name the design
// does not list stays, bare: the slice still binds the part.
func sliceDecisions(all, names []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		line := "**" + name + "**"
		for _, d := range all {
			if decisionRow.FindStringSubmatch(d)[1] == name {
				line = d
				break
			}
		}
		out = append(out, "- "+strings.TrimPrefix(strings.TrimPrefix(line, "- "), "* "))
	}
	return out
}

func unreadDesign(n any) task {
	return fixedTask(designPart, fmt.Sprintf("\n## Technical design\n\nThis ticket links to the technical design in #%v, but the engine could not read a design from it (the issue is missing, or has no design block). Work from the ticket alone.\n", n))
}

// designTask is the binding decisions, a fixed section, and the design, cut at rankDesign.
func designTask(note string, decisions []string, design string, own bool) task {
	var b strings.Builder
	b.WriteString("\n## Technical design\n\n")
	if len(decisions) == 0 {
		b.WriteString("No agreed decision binds this ticket. The options under discussion (O-n) were never agreed: they bind no one.\n")
	} else {
		b.WriteString("Binding decisions (agreed, so binding; a departure from one needs a question first):\n\n")
		b.WriteString(strings.Join(decisions, "\n") + "\n\n")
		b.WriteString("Options under discussion (O-n) are not binding.\n")
	}
	heading := "Design"
	if !own {
		heading = "Design context"
	}
	return task{
		fixed(decisionsPart, "", b.String()),
		clipped(designPart, rankDesign, fmt.Sprintf("\n### %s%s\n\n", heading, note), design, designLimit, "\n"),
	}
}
