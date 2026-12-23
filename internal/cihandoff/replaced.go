package cihandoff

import (
	"fmt"
	"strings"
)

// A handoff a later one replaced, in whole or in part (Handoff.Replaced), gets a visible line that
// names the handoffs holding the current change of its files. The line starts with ReplacedLead, so the
// engine finds its own line again and updates it instead of adding a second one. No decision of the
// engine reads it: what is replaced comes from the handoffs alone (Read).

// ReplacedLead starts the line that says which later handoffs replaced a handoff.
const ReplacedLead = "**Replaced by a later handoff:**"

// ReplacedLine is the line for h, one of hs (as Read returns them), "" when nothing replaced it. A
// wholly replaced handoff has nothing left to apply; a partly replaced one applies its change to its
// Latest files only.
func ReplacedLine(h Handoff, hs []Handoff) string {
	if len(h.Replaced) == 0 {
		return ""
	}
	var where []string
	for _, g := range groupReplaced(h.Replaced) {
		r := hs[g.by]
		name := "a handoff too large to show"
		if r.Digest != "" {
			name = "`" + r.Digest + "`"
		}
		subject := quoteList(g.files) + "'s change is"
		if len(g.files) > 1 {
			subject = "the changes of " + quoteList(g.files) + " are"
		}
		where = append(where, fmt.Sprintf("%s in %s (%s)", subject, name, r.Text.Where))
	}
	if len(h.Latest) == 0 {
		return fmt.Sprintf("%s %s; nothing is left to apply from this patch.", ReplacedLead, strings.Join(where, "; "))
	}
	var replaced []string
	for _, r := range h.Replaced {
		replaced = append(replaced, r.File)
	}
	own := "its change to " + quoteList(h.Latest) + " is still current"
	if h.Digest != "" {
		own = fmt.Sprintf("applying `%s` applies its change to %s only", h.Digest, quoteList(h.Latest))
	}
	return fmt.Sprintf("%s %s; %s. When you apply it by hand, leave out the section of %s.", ReplacedLead, own, strings.Join(where, "; "), quoteList(replaced))
}

type replacedGroup struct {
	by    int
	files []string
}

// groupReplaced groups the replaced files by the handoff that holds their change, in order.
func groupReplaced(rs []Replacement) []replacedGroup {
	var out []replacedGroup
	at := map[int]int{}
	for _, r := range rs {
		i, ok := at[r.By]
		if !ok {
			i = len(out)
			at[r.By] = i
			out = append(out, replacedGroup{by: r.By})
		}
		out[i].files = append(out[i].files, r.File)
	}
	return out
}

// ReplacedText puts line into text for h, a handoff Read found in text, and returns the text, unchanged
// when the line is already there. An earlier line of the engine for h goes first, so a text never
// holds two. A wholly replaced handoff (no Latest) gets the line in place of its apply paragraph; a
// partly replaced one gets it before that paragraph, which stays; a handoff too large to show gets it
// right after its marker. The marker and the patch block are never changed.
func ReplacedText(text string, h Handoff, line string) string {
	if line == "" || h.MarkEnd <= 0 || h.MarkEnd > len(text) {
		return text
	}
	start := h.Start
	if start >= 0 {
		if start < h.MarkEnd || start > len(text) {
			return text
		}
	} else {
		start = regionEnd(text, h.MarkEnd)
	}
	text, start = dropReplacedLine(text, h.MarkEnd, start)
	insert := line + "\n\n"
	switch {
	case h.Start < 0:
		at := h.MarkEnd
		if strings.HasPrefix(text[at:], "\n\n") {
			at += 2
		} else if strings.HasPrefix(text[at:], "\n") {
			at++
		}
		return text[:at] + insert + text[at:]
	case len(h.Latest) == 0:
		return replaceApply(text, start, insert)
	}
	at := start
	if lead := strings.LastIndex(text[h.MarkEnd:start], ApplyLead); lead >= 0 {
		at = h.MarkEnd + lead
	}
	return text[:at] + insert + text[at:]
}

// regionEnd is where the handoff whose marker ends at from stops: the next marker, or the text's end.
func regionEnd(text string, from int) int {
	if m := MarkerRe.FindStringIndex(text[from:]); m != nil {
		return from + m[0]
	}
	return len(text)
}

// dropReplacedLine removes the first line that starts with ReplacedLead between from and to, with the
// blank line after it, and gives the text and where to now is.
func dropReplacedLine(text string, from, to int) (string, int) {
	for at := from; at < to; {
		i := strings.Index(text[at:to], ReplacedLead)
		if i < 0 {
			return text, to
		}
		i += at
		if i > 0 && text[i-1] != '\n' {
			at = i + len(ReplacedLead)
			continue
		}
		end := strings.IndexByte(text[i:], '\n')
		if end < 0 {
			end = len(text)
		} else {
			end += i + 1
			if end < len(text) && text[end] == '\n' {
				end++
			}
		}
		if end > to {
			return text, to
		}
		return text[:i] + text[end:], to - (end - i)
	}
	return text, to
}

// quoteList is paths in backticks: "`a`", "`a` and `b`", "`a`, `b` and `c`".
func quoteList(paths []string) string {
	q := make([]string, len(paths))
	for i, p := range paths {
		q[i] = "`" + p + "`"
	}
	if len(q) <= 1 {
		return strings.Join(q, "")
	}
	return strings.Join(q[:len(q)-1], ", ") + " and " + q[len(q)-1]
}
