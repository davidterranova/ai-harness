package dispatch

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// The comment that ends a run names the checks that were unstable in it and the failures that were not
// confirmed (#845), in a section of its own before the footer. The section is never in the commit message,
// the agent's report or a posted review.

// checkOutputLimit is how much of the output of a failed check a comment shows, in characters.
const checkOutputLimit = 3000

// unstableCheck is a check that passed at its second run, with the end of its failure's output; more is set
// when that output began earlier.
type unstableCheck struct {
	command, output string
	more            bool
}

// unconfirmedCheck is a check whose failure was not confirmed, with the code of the reason.
type unconfirmedCheck struct{ command, reason string }

// checkNotes are what a run says of its checks in the comment that ends it: each check once, with its latest
// failure.
type checkNotes struct {
	unstable    []unstableCheck
	unconfirmed []unconfirmedCheck
}

func (n checkNotes) empty() bool { return len(n.unstable) == 0 && len(n.unconfirmed) == 0 }

// forPull are the notes a pull request shows: the unstable checks only, as a failure that was not confirmed
// is about an attempt the delivered change came after.
func (n checkNotes) forPull() checkNotes { return checkNotes{unstable: n.unstable} }

// unstableCommands are the commands of the unstable checks; nil without any.
func (n checkNotes) unstableCommands() []string {
	var out []string
	for _, u := range n.unstable {
		out = append(out, u.command)
	}
	return out
}

// noteChecks adds the outcomes of a pass to the notes of the gate's run.
func (g *resumeGate) noteChecks(outcomes []checkOutcome) {
	if g == nil {
		return
	}
	for _, o := range outcomes {
		if o.Unstable {
			g.noteUnstable(o.Command, o.failure())
		}
		if o.Unconfirmed != "" {
			c := unconfirmedCheck{o.Command, o.Unconfirmed}
			if i := slices.IndexFunc(g.notes.unconfirmed, func(u unconfirmedCheck) bool { return u.command == c.command }); i >= 0 {
				g.notes.unconfirmed[i] = c
			} else {
				g.notes.unconfirmed = append(g.notes.unconfirmed, c)
			}
		}
	}
}

// noteUnstable adds the unstable check command, with the output of its failure, to the notes of the gate's run.
func (g *resumeGate) noteUnstable(command, failure string) {
	output, more := lastRunes(strings.TrimSpace(failure), checkOutputLimit)
	c := unstableCheck{command, output, more}
	if i := slices.IndexFunc(g.notes.unstable, func(u unstableCheck) bool { return u.command == c.command }); i >= 0 {
		g.notes.unstable[i] = c
	} else {
		g.notes.unstable = append(g.notes.unstable, c)
	}
}

// checkNotes are the notes of the gate's run so far; none for no run.
func (g *resumeGate) checkNotes() checkNotes {
	if g == nil {
		return checkNotes{}
	}
	return g.notes
}

// section is the section of a comment, with at most limit characters of each output; "" without notes.
func (n checkNotes) section(limit int) string {
	var b strings.Builder
	if len(n.unstable) > 0 {
		b.WriteString("⚠️ **Unstable checks.** Each one failed, then passed when the engine ran it again on the same files, so it counts as passed. The end of its failure's output:\n")
		cut := false
		for _, u := range n.unstable {
			output, shorter := lastRunes(u.output, limit)
			cut = cut || shorter
			fmt.Fprintf(&b, "\n- %s\n", checkName(u.command))
			if output == "" {
				continue
			}
			if u.more || shorter {
				output = "…" + output
			}
			b.WriteString("\n" + quoteOutput(output) + "\n")
		}
		if cut {
			b.WriteString("\n_The outputs are shortened to fit the size limit of this text._\n")
		}
	}
	if len(n.unconfirmed) > 0 {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("⚠️ **Failures that were not confirmed.** Each of these checks failed, and no second run settled whether it fails again:\n\n")
		for _, u := range n.unconfirmed {
			fmt.Fprintf(&b, "- %s: %s\n", checkName(u.command), nextactions.UnconfirmedReason(u.reason))
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

var (
	// closingRef finds what a platform reads as "this closes that issue": a closing keyword of Gitea or
	// GitHub and the reference after it, up to its number.
	closingRef = regexp.MustCompile(`(?i)\b((?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)(?:\s*:\s*|\s+)(?:[\w./-]*[#!]|GH-|https?://\S*/(?:issues|pulls?)/))(\d)`)
	// footerStart is the tag that a run's footer starts with, which the readers of a comment without a usage
	// record look for (usage.Read).
	footerStart = regexp.MustCompile(`(?i)<sub>`)
)

// inert is s with what acts in a comment or a description broken, and still readable: every marker of the
// engine, the reference after a closing keyword, and the start of a run's footer.
func inert(s string) string {
	s = anyMarker.ReplaceAllString(s, "$0 ")
	s = closingRef.ReplaceAllString(s, "$1 $2")
	return footerStart.ReplaceAllString(s, "<sub >")
}

// quoteOutput is the output of a project check as the engine posts it: inert, in a fence it cannot close.
func quoteOutput(output string) string {
	output = inert(strings.TrimSpace(output))
	fence := codeFence(output)
	return fence + "\n" + output + "\n" + fence
}

// checkName is the command of a project check as the engine posts it: on one line, inert.
func checkName(command string) string { return codeSpan(inert(oneLine(command))) }

// lastRunes is the last n characters of s, and whether some were left out.
func lastRunes(s string, n int) (last string, cut bool) {
	r := []rune(s)
	if len(r) <= n {
		return s, false
	}
	return string(r[len(r)-n:]), true
}

// runEnding is the comment that ends a run, in the parts of a report comment: Tail starts at the run's
// footer, and the section on the checks goes before it. fold folds a long report (foldReport); else the
// comment is as written, and CI holds whatever follows the text and is never cut.
type runEnding struct {
	reportView
	fold bool
}

// ending is the comment of a state run that ends with text, then kept, which is never cut ("" for none),
// then closing ("" for a run that reports no spend) and the run tag.
func (r *stateRun) ending(text, kept, closing string) runEnding {
	e := runEnding{reportView: reportView{Full: text, Tail: "\n\n" + r.tag}}
	if kept != "" {
		e.CI = "\n\n" + kept
	}
	if closing != "" {
		e.Tail = "\n\n" + closing + e.Tail
	}
	return e
}

// written is the comment without a section on the checks.
func (e runEnding) written() string {
	if e.fold {
		return foldReport(e.reportView, reportLimit)
	}
	return e.Lead + e.Full + e.CI + e.Note + e.Tail
}

// with is the comment with the section of the notes n before its tail, at most room bytes long: the outputs
// are shortened first, in equal shares and down to nothing, then the text of the report (#845, EC-12). The
// names of the checks and the CI patch are never cut. Without notes it is the comment as written.
func (e runEnding) with(n checkNotes, room int) string { return e.within(n, room, room) }

// within is with for a text whose outputs get only the room under target, at most room: the report is cut
// only when the text without outputs is longer than room, and then down to target too.
func (e runEnding) within(n checkNotes, target, room int) string {
	if n.empty() {
		return e.written()
	}
	// What the report leaves of the target is for the section, so that the outputs yield before the report does.
	section := n.fitted(target - len(e.written()) - len("\n\n\n\n"))
	tail := "\n\n" + section + "\n\n" + strings.TrimLeft(e.Tail, "\n")
	grown := len(tail) - len(e.Tail)
	e.Tail = tail
	if e.fold { // the section is on top of what the report may take by itself
		if out := foldReport(e.reportView, min(reportLimit+grown, room)); len(out) <= room {
			return out
		}
		e.fold = false
	}
	if size := len(e.written()); size > room {
		e.Full = truncate(e.Full, max(len(e.Full)-(size-target)-len(cutNote)-4, 0)) + cutNote
	}
	return e.written()
}

// fitted is the section with the longest outputs that keep it within free bytes, else with none.
func (n checkNotes) fitted(free int) string {
	if whole := n.section(checkOutputLimit); len(whole) <= free {
		return whole
	}
	best := n.section(0)
	for lo, hi := 1, checkOutputLimit-1; lo <= hi; {
		mid := (lo + hi) / 2
		if shorter := n.section(mid); len(shorter) <= free {
			best, lo = shorter, mid+1
		} else {
			hi = mid - 1
		}
	}
	return best
}

// finish ends the state run with the comment e, which names the run's unstable checks and unconfirmed
// failures.
func (r *stateRun) finish(ctx context.Context, e runEnding) error {
	return r.s.finishFitted(ctx, r.is.Number, r.claim.ID, func(room int) string { return e.with(r.gate.checkNotes(), room) })
}
