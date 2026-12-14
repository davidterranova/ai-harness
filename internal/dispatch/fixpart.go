package dispatch

import (
	"regexp"
	"strings"
)

// pullRequestTag marks a finding about the parent pull request itself (its description) rather than
// the code. The reviewer of a parent pull request writes it in the anchor of a blocking finding, as
// `[pull-request] PR description` (wholeFeatureTask); the engine reads it from the report.
const pullRequestTag = "pull-request"

// finding is one Conventional Comment of a review report.
type finding struct {
	Label      string   // issue, suggestion, …
	Blocking   bool     // the decorations hold the exact token "blocking"
	Subject    string   // the one-sentence subject after the label
	Anchor     string   // path:line or "PR description", without its scope tag
	Tag        string   // the scope tag of the anchor: pull-request, affected, pre-existing, or ""
	Discussion string   // the text after the anchor
	IDs        []string // requirement and decision IDs cited (FR-1, TD-2, …)
}

// AboutPullRequest reports whether the finding concerns the parent pull request itself.
func (f finding) AboutPullRequest() bool { return f.Tag == pullRequestTag }

var (
	// findingHead is the first line of a comment: **issue (blocking, test):** subject.
	findingHead = regexp.MustCompile(`^\s*(?:[-*]\s+)?\*\*([A-Za-z]+)\s*\(([^)]*)\):?\*\*:?\s*(.*)$`)
	// anchorLine is the line after the label line: `[tag] anchor`.
	anchorLine = regexp.MustCompile("^\\s*`(?:\\[([A-Za-z-]+)\\]\\s*)?([^`]*)`\\s*$")
	citedID    = regexp.MustCompile(`\b(?:FR|NFR|EC|AC|TD)-\d+\b`)
)

// parseFindings reads the Conventional Comments of a review report. A finding that cannot be read is
// not returned as blocking about the pull request: callers treat any blocking finding without the
// tag as code, so an unreadable one is never lost. A `[pre-existing]` finding is never blocking.
func parseFindings(report string) []finding {
	var out []finding
	var cur *finding
	var discussion []string
	flush := func() {
		if cur == nil {
			return
		}
		cur.Discussion = strings.TrimSpace(strings.Join(discussion, "\n"))
		cur.IDs = citedIDs(cur.Subject + "\n" + cur.Anchor + "\n" + cur.Discussion)
		out = append(out, *cur)
		cur, discussion = nil, nil
	}
	lines := strings.Split(report, "\n")
	for i := 0; i < len(lines); i++ {
		if m := findingHead.FindStringSubmatch(lines[i]); m != nil {
			flush()
			cur = &finding{Label: strings.ToLower(m[1]), Subject: strings.TrimSpace(m[3]), Blocking: hasDecoration(m[2], "blocking")}
			if i+1 < len(lines) {
				if a := anchorLine.FindStringSubmatch(lines[i+1]); a != nil {
					cur.Tag, cur.Anchor = strings.ToLower(a[1]), strings.TrimSpace(a[2])
					i++
				}
			}
			if cur.Tag == "pre-existing" {
				cur.Blocking = false
			}
			continue
		}
		if cur != nil {
			discussion = append(discussion, lines[i])
		}
	}
	flush()
	return out
}

func hasDecoration(decorations, want string) bool {
	for _, d := range strings.Split(decorations, ",") {
		if strings.EqualFold(strings.TrimSpace(d), want) {
			return true
		}
	}
	return false
}

func citedIDs(text string) []string {
	var ids []string
	seen := map[string]bool{}
	for _, id := range citedID.FindAllString(text, -1) {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

// splitBlocking separates the blocking findings of a report into those about the parent pull request
// and the code ones. A finding that cannot be told apart counts as code.
func splitBlocking(report string) (pullRequest, code []finding) {
	for _, f := range parseFindings(report) {
		switch {
		case !f.Blocking:
		case f.AboutPullRequest():
			pullRequest = append(pullRequest, f)
		default:
			code = append(code, f)
		}
	}
	return pullRequest, code
}
