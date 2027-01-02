package dispatch

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// The layout of #602: a description, and a long report comment, open on a TLDR, with the full text in a
// collapsed section. Two pairs of markers delimit it (TD-1): the TLDR block, and the collapsed text,
// whose markers sit inside their <details> so the text between them is byte for byte the old layout's.
const (
	tldrBegin = "<!-- ai-harness:tldr -->"
	tldrEnd   = "<!-- /ai-harness:tldr -->"
	fullBegin = "<!-- ai-harness:full -->"
	fullEnd   = "<!-- /ai-harness:full -->"
	// fullTicketOpen and fullReportOpen open the collapsed section of a description and of a comment.
	fullTicketOpen = "<details><summary>Full ticket</summary>"
	fullReportOpen = "<details><summary>Full report</summary>"
	detailsClose   = "</details>"
	// tldrHeading is the first line of a description's TLDR block (TD-6).
	tldrHeading = "**TLDR**, as of the last refinement or design round:"
	// commentThreshold is the visible text, in characters, over which a report comment is folded (NFR-1).
	commentThreshold = 1500
	// The limits of a planning agent's TLDR (FR-1); the other agents are asked for 5 lines (FR-9).
	maxTLDRLines = 10
	maxTLDRChars = 1000
	// reportLimit bounds a folded report, below maxCommentBody: finishRun appends the next-actions
	// block after it (NFR-3).
	reportLimit = challengeReportLimit
)

// tldrBlock is the TLDR block of a description: the markers, the fixed heading and the TLDR.
func tldrBlock(tldr string) string {
	return tldrBegin + "\n" + tldrHeading + "\n\n" + tldr + "\n" + tldrEnd
}

// foldDescription builds the new layout from a body in the old layout (TD-2): the TLDR block, then
// everything before the original request in "Full ticket", then the rest unchanged. A body with no
// original request, or nothing before it, is returned as it is. An empty TLDR leaves out its block.
func foldDescription(tldr, flat string) string {
	at := strings.Index(flat, originalBegin)
	if at < 0 {
		return flat
	}
	head := strings.TrimRight(flat[:at], "\n")
	if strings.TrimSpace(head) == "" {
		return flat
	}
	var b strings.Builder
	if tldr = strings.TrimSpace(tldr); tldr != "" {
		b.WriteString(tldrBlock(tldr) + "\n\n")
	}
	b.WriteString(fullTicketOpen + "\n\n" + fullBegin + "\n" + head + "\n" + fullEnd + "\n\n" + detailsClose + "\n")
	b.WriteString(flat[len(head):])
	return b.String()
}

// unfoldDescription returns the TLDR of a description and the description in the old layout. A body
// in the old layout is returned unchanged; a body whose markup a person removed in part loses the
// markup that remains and keeps all its text (EC-5).
func unfoldDescription(body string) (tldr, flat string) {
	return unfold(body, fullTicketOpen)
}

// unfoldReport is unfoldDescription for a comment or a review (TD-5): its TLDR, and its text with the
// TLDR block and the "Full report" markup removed.
func unfoldReport(text string) (tldr, flat string) {
	return unfold(text, fullReportOpen)
}

func unfold(body, open string) (tldr, flat string) {
	if i := strings.Index(body, tldrBegin); i >= 0 {
		if j := strings.Index(body[i:], tldrEnd); j >= 0 {
			j += i
			tldr = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(body[i+len(tldrBegin):j]), tldrHeading))
			body = body[:i] + strings.TrimLeft(body[j+len(tldrEnd):], "\n")
		} else {
			body = body[:i] + strings.TrimLeft(body[i+len(tldrBegin):], "\n")
		}
	} else if j := strings.Index(body, tldrEnd); j >= 0 {
		body = body[:j] + strings.TrimLeft(body[j+len(tldrEnd):], "\n")
	}
	if i := strings.Index(body, fullBegin); i >= 0 {
		pre := body[:i]
		if t := strings.TrimRight(pre, "\n"); strings.HasSuffix(t, open) {
			pre = t[:len(t)-len(open)]
		}
		body = pre + strings.TrimPrefix(body[i+len(fullBegin):], "\n")
	}
	if j := strings.Index(body, fullEnd); j >= 0 {
		pre, post := strings.TrimSuffix(body[:j], "\n"), body[j+len(fullEnd):]
		if t := strings.TrimLeft(post, "\n"); strings.HasPrefix(t, detailsClose) {
			post = strings.TrimPrefix(t[len(detailsClose):], "\n")
		}
		body = pre + post
	}
	return tldr, body
}

// refinedBounds is where the readers of a description look for its blocks (TD-2): after the TLDR
// block, and before the first of the end of "Full ticket" and the original request.
func refinedBounds(body string) (lo, hi int) {
	hi = len(body)
	if i := strings.Index(body, originalBegin); i >= 0 {
		hi = i
	}
	if i := strings.Index(body[:hi], fullEnd); i >= 0 {
		hi = i
	}
	if i := strings.Index(body[:hi], tldrEnd); i >= 0 {
		lo = i + len(tldrEnd)
	}
	return lo, hi
}

var (
	tldrLine = regexp.MustCompile(`^\s*\**TLDR\**\s*:\s*(.*)$`)
	// reportKeyword is a line that starts a part of a report, and so ends its TLDR (TD-3).
	reportKeyword = regexp.MustCompile(`^(SUMMARY|DESIGN|SIZE|TICKET|SPLIT|SUBTICKET|COMMIT|VERDICT|PR_DESCRIPTION|NEEDS_INPUT):`)
	anyEngineMark = regexp.MustCompile(`<!--\s*/?ai-harness:`)
	detailsTag    = regexp.MustCompile(`(?i)</?details`)
)

// parseTLDR reads the TLDR of a report (TD-3): a line `TLDR:` and the lines after it, up to the first
// blank line or keyword line, before any keyword line. It returns the TLDR and the report without it;
// a report with none is returned as it is.
func parseTLDR(text string) (tldr, rest string) {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		trimmed := strings.TrimRight(line, " \t\r")
		if reportKeyword.MatchString(trimmed) {
			return "", text
		}
		m := tldrLine.FindStringSubmatch(trimmed)
		if m == nil {
			continue
		}
		var got []string
		if first := strings.TrimSpace(m[1]); first != "" {
			got = append(got, first)
		}
		end := i + 1
		for ; end < len(lines); end++ {
			l := strings.TrimRight(lines[end], " \t\r")
			if reportKeyword.MatchString(l) || (strings.TrimSpace(l) == "" && len(got) > 0) {
				break
			}
			if strings.TrimSpace(l) != "" {
				got = append(got, l)
			}
		}
		rest = strings.Join(append(append([]string{}, lines[:i]...), lines[end:]...), "\n")
		return strings.TrimSpace(strings.Join(got, "\n")), rest
	}
	return "", text
}

// tldrProblems lists what is wrong with a TLDR, as the agent should read it (FR-5).
func tldrProblems(tldr string) []string {
	if tldr == "" {
		return nil
	}
	var out []string
	if n := len(strings.Split(tldr, "\n")); n > maxTLDRLines {
		out = append(out, fmt.Sprintf("The `TLDR:` block has %d lines: keep it to at most %d.", n, maxTLDRLines))
	}
	if n := utf8.RuneCountInString(tldr); n > maxTLDRChars {
		out = append(out, fmt.Sprintf("The `TLDR:` block has %d characters: keep it to at most %d.", n, maxTLDRChars))
	}
	if anyEngineMark.MatchString(tldr) {
		out = append(out, "The `TLDR:` block must not contain an engine marker (`<!-- ai-harness:… -->`).")
	}
	if detailsTag.MatchString(tldr) {
		out = append(out, "The `TLDR:` block must not contain a `<details>` or `</details>` tag.")
	}
	return out
}

// commentTLDR is the TLDR of an implementer, reviewer, reproducer or resolver report (TD-3), and the
// report without it. A TLDR that breaks the limits is not used: it stays in the report, and warn says why.
func commentTLDR(report string, warn func(problems []string)) (tldr, rest string) {
	tldr, rest = parseTLDR(report)
	if p := tldrProblems(tldr); len(p) > 0 {
		warn(p)
		return "", report
	}
	return tldr, rest
}

// reportTLDR is the TLDR of an implementer, reproducer or resolver report for its comment (TD-3). A
// TLDR that breaks the limits is not used, and is logged; bad is then its text, which the comment keeps
// in "Full report".
func (r *stateRun) reportTLDR(report string) (tldr, bad string) {
	tldr, _ = parseTLDR(unwrapFence(report))
	if p := tldrProblems(tldr); len(p) > 0 {
		r.s.Log.Warn("the report's TLDR is not used", "issue", r.is.Number, "agent", r.agent.Name, "problems", strings.Join(p, " "))
		return "", tldr
	}
	return tldr, ""
}

// foldRun folds the comment of a run's report (TD-4): text is the lead line and the report, tail the
// closing, the markers and the run tag, and ci the CI handoff section between them, "" when none.
func (r *stateRun) foldRun(report, text, ci, tail string) runEnding {
	tldr, bad := r.reportTLDR(report)
	v := newReportView(text)
	if bad != "" {
		v.Full += "\n" + bad + "\n"
	}
	v.TLDR, v.CI, v.Tail = tldr, ci, tail
	return runEnding{reportView: v, fold: true}
}

// reportView is a report comment in named parts (TD-4): Lead+Full+CI+Note+Tail is the comment as
// written at or under the threshold. Keep are the engine-written blocks that ask a person to act, which
// stay visible when it is folded; CI is the whole CI handoff section; Note is the engine's move note,
// visible text that counts toward the threshold (NFR-1) but sits with the tail and is never cut, as its
// markers must survive (NFR-3); Tail is the footer, the markers and the run tag.
type reportView struct {
	Lead, TLDR string
	Keep       []string
	Full, CI   string
	Note       string
	Tail       string
}

// newReportView splits a report text at its first line, the lead (FR-13).
func newReportView(text string) reportView {
	lead, rest, _ := strings.Cut(text, "\n")
	if rest != "" || strings.HasSuffix(text, "\n") {
		rest = "\n" + rest
	}
	return reportView{Lead: lead, Full: rest}
}

var htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)

// visibleLen is the visible text of a comment in characters: without its HTML comments (NFR-1).
func visibleLen(s string) int { return utf8.RuneCountInString(htmlComment.ReplaceAllString(s, "")) }

// cutNote ends the text of "Full report" when it was cut to fit a comment (NFR-3), and the summary of a
// description cut to fit one (#846).
const cutNote = "\n\n_The full report is cut here to fit the size limit of this text._"

// foldReport is the comment of a report (TD-4): as written when its visible text, without the tail, is
// at most the threshold; else the lead, the TLDR, the kept blocks, the collapsed "Full report", the CI
// section, the note and the tail. Over limit, only the text in "Full report" is cut.
func foldReport(v reportView, limit int) string {
	if visibleLen(v.Lead+v.Full+v.CI+v.Note) <= commentThreshold {
		return v.Lead + v.Full + v.CI + v.Note + v.Tail
	}
	var head strings.Builder
	head.WriteString(v.Lead + "\n\n")
	if t := strings.TrimSpace(v.TLDR); t != "" {
		head.WriteString(tldrBegin + "\n" + t + "\n" + tldrEnd + "\n\n")
	}
	for _, k := range v.Keep {
		if k = strings.TrimSpace(k); k != "" {
			head.WriteString(k + "\n\n")
		}
	}
	head.WriteString(fullReportOpen + "\n\n" + fullBegin + "\n")
	full := strings.TrimSpace(v.Full)
	tail := "\n" + fullEnd + "\n\n" + detailsClose + "\n"
	if v.CI != "" {
		tail += "\n" + strings.TrimLeft(v.CI, "\n")
	}
	tail += v.Note + v.Tail
	if over := len(head.String()) + len(full) + len(tail) - limit; over > 0 {
		full = truncate(full, max(len(full)-over-len(cutNote)-4, 0)) + cutNote
	}
	return head.String() + full + tail
}

// taskDescription is a ticket's description as an agent's task holds it: without the engine's next-actions
// block, the TLDR and the "Full ticket" markup (#602 FR-7).
func taskDescription(body string) string {
	_, flat := unfoldDescription(nextactions.Strip(body))
	return flat
}
