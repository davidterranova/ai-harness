package dispatch

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// A `Depends on #<n>` line of a ticket's text names an issue whose change the ticket needs (#490). On
// approval the engine records each one as a "blocked by" dependency of the ticket, or of the part
// whose text holds it, so the start waits for it (TD-6, TD-7, TD-8 of #490).

// dependsLine matches a `Depends on` line, bullets and bold ignored as for `After:` lines; its group
// is what follows, the refs first.
var dependsLine = regexp.MustCompile(`(?mi)^[ \t]*(?:[-*][ \t]+)?\**depends[ \t]+on\**[ \t]*:?\**[ \t]*(.*)$`)

// dependsList is the list of refs that starts the value of a line, separated by `,` or `and`. The
// text after it is the reason, and a ref in it names no dependency.
var dependsList = regexp.MustCompile(`(?i)^#\d+(?:[ \t]*(?:,[ \t]*(?:and[ \t]+)?|and[ \t]+)#\d+)*`)

var dependsRef = regexp.MustCompile(`#(\d+)`)

// dependency is a `Depends on` line: as written, and the issues its list names.
type dependency struct {
	line string
	refs []int64
}

// dependencies reads the `Depends on` lines of a text. A line whose value does not start with `#<n>`
// is prose and is ignored.
func dependencies(text string) []dependency {
	var out []dependency
	for _, m := range dependsLine.FindAllStringSubmatch(text, -1) {
		list := dependsList.FindString(strings.TrimSpace(m[1]))
		if list == "" {
			continue
		}
		d := dependency{line: strings.TrimSpace(m[0])}
		for _, r := range dependsRef.FindAllStringSubmatch(list, -1) {
			n, err := strconv.ParseInt(r[1], 10, 64)
			if err == nil && !slices.Contains(d.refs, n) {
				d.refs = append(d.refs, n)
			}
		}
		out = append(out, d)
	}
	return out
}

// dependsRefs returns the issues the lines name, each once, in number order.
func dependsRefs(deps []dependency) []int64 {
	var out []int64
	for _, d := range deps {
		for _, n := range d.refs {
			if !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	slices.Sort(out)
	return out
}

// ticketText is the text of a ticket the `Depends on` lines are read from: its description without
// the design verdict, the design, the proposed split, the original request and the engine's block
// (A-14). A body that was never refined is read whole, without the engine's block.
func ticketText(body string) string {
	if t := refinedTicket(body); t != "" {
		return t
	}
	return nextactions.Strip(body)
}

// dependsFaults checks the issues the lines name, for the approval of ticket (a ticket with no split,
// or the split ticket of the parts that hold the lines): each names the ticket itself, a pull request
// or no issue of the repository is a fault (FR-11). A read that fails otherwise is an error.
func (s *Service) dependsFaults(ctx context.Context, ticket int64, deps []dependency) ([]string, error) {
	var faults []string
	for _, d := range deps {
		for _, n := range d.refs {
			why := ""
			switch is, err := s.T.GetIssue(ctx, n); {
			case n == ticket:
				why = "this ticket itself"
			case errors.Is(err, forge.ErrNotFound):
				why = "no issue of this repository"
			case err != nil:
				return nil, fmt.Errorf("get issue #%d of the line %q: %w", n, d.line, err)
			case is.IsPull:
				why = "a pull request, not an issue"
			}
			if why != "" {
				faults = append(faults, fmt.Sprintf("`%s`: #%d is %s.", d.line, n, why))
			}
		}
	}
	return faults, nil
}

// splitDependsFaults checks the `Depends on` lines of a split: those of each part as dependsFaults
// does, and those of the ticket's text outside the parts (above). A line outside every part is a
// fault, unless the architect wrote the split and a line of a part names each issue it names: the
// architect carried it into the parts that need it, and cannot remove it from the refined ticket
// (TD-7 of #490).
func (s *Service) splitDependsFaults(ctx context.Context, ticket int64, above string, parts []subticket, architect bool) ([]string, error) {
	var inParts []dependency
	for _, p := range parts {
		inParts = append(inParts, dependencies(p.Body)...)
	}
	named := dependsRefs(inParts)
	var faults []string
	for _, d := range dependencies(above) {
		carried := architect && !slices.ContainsFunc(d.refs, func(n int64) bool { return !slices.Contains(named, n) })
		if !carried {
			faults = append(faults, fmt.Sprintf("`%s` stands outside every part: move it into the part that needs it.", d.line))
		}
	}
	more, err := s.dependsFaults(ctx, ticket, inParts)
	if err != nil {
		return nil, err
	}
	return append(faults, more...), nil
}

// dependsStop is the reply of an approval refused for its `Depends on` lines: nothing changed.
func dependsStop(faults []string, column string) string {
	var b strings.Builder
	b.WriteString("❌ Not approved: the `Depends on` lines are wrong.\n\n")
	for _, f := range faults {
		b.WriteString("- " + f + "\n")
	}
	fmt.Fprintf(&b, "\nA `Depends on` line names other issues of this repository, `#<n>` first, then the reason; with a split, it stands in the part that needs it. Nothing was created or recorded, and the ticket stays in **%s**. Edit the lines in the description, then comment `/ai approve` again.", column)
	return b.String()
}

// dependsHolds is what holds the engine's approval of a ticket with no split for its `Depends on`
// lines under `auto` (FR-11): each faulty line, or the failure to check them.
func (s *Service) dependsHolds(ctx context.Context, number int64, body string) []string {
	faults, err := s.dependsFaults(ctx, number, dependencies(ticketText(body)))
	if err != nil {
		s.Log.Error("dependencies not checked", "issue", number, "error", err)
		return []string{fmt.Sprintf("the `Depends on` lines could not be checked (%s)", oneLine(err.Error()))}
	}
	out := make([]string, len(faults))
	for i, f := range faults {
		out[i] = "a `Depends on` line is wrong: " + f
	}
	return out
}

// recordDepends records the issues as blocking the ticket (FR-9, FR-10). The platform adds a
// dependency once, so a second approval does no harm. A refusal does not stop the approval: it is
// logged, and the issues not recorded are returned (FR-12).
func (s *Service) recordDepends(ctx context.Context, ticket int64, refs []int64) []int64 {
	var refused []int64
	for _, n := range refs {
		if err := s.T.AddBlockedBy(ctx, ticket, n); err != nil {
			s.Log.Warn("dependency not recorded", "issue", ticket, "blockers", []int64{n}, "error", err)
			refused = append(refused, n)
			continue
		}
		s.Log.Info("dependency recorded", "issue", ticket, "blockers", []int64{n})
	}
	return refused
}

// notRecordedNote says which dependencies of the `Depends on` lines the platform refused, and that
// no start follows the approval (TD-9 of #490).
func notRecordedNote(refused []int64) string {
	return fmt.Sprintf("⚠️ Not started: the platform refused these dependencies of the `Depends on` lines, so they were not recorded (see the log): %s. Add them on the platform, then comment `/ai start`.",
		nextactions.Refs(refused))
}

// recordPartDepends records the `Depends on` lines of each part of a split on its ticket (FR-10).
// parts and tickets are in the order of the split; a part with no ticket (number 0) is left out. It
// returns the dependencies not recorded, as "#part on #blocker".
func (s *Service) recordPartDepends(ctx context.Context, parts []subticket, tickets []forge.Issue) []string {
	var refused []string
	for i, p := range parts {
		if i >= len(tickets) || tickets[i].Number == 0 {
			continue
		}
		for _, n := range s.recordDepends(ctx, tickets[i].Number, dependsRefs(dependencies(p.Body))) {
			refused = append(refused, fmt.Sprintf("#%d on #%d", tickets[i].Number, n))
		}
	}
	return refused
}
