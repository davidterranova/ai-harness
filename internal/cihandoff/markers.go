package cihandoff

import (
	"fmt"
	"regexp"
	"strings"
)

// The markers the engine writes into a handoff's text once a person acted on it. A marker counts
// only where it starts a line: no line of a patch starts with "<!--", and the engine breaks the
// markers in an agent's text before it posts it, so neither can silence a handoff.

const (
	// ApplyLead starts the paragraph that says how to apply a handoff; AppliedText replaces it.
	ApplyLead = "Read it, then apply it yourself"
	// AppliedMarker is hidden in a handoff once it is applied, so a rerun finds the commit.
	AppliedMarker = "<!-- ai-harness:ci-applied digest=%s commit=%s -->"
	// DismissedMarker is hidden in a handoff once a person dismissed it: the digest and their login.
	DismissedMarker = "<!-- ai-harness:ci-dismissed digest=%s by=%s -->"
)

var (
	// AppliedRe finds the applied markers that start a line of a text: the digest and the commit.
	AppliedRe = regexp.MustCompile(`(?m)^<!-- ai-harness:ci-applied digest=([0-9a-f]{12}) commit=([0-9a-f]+) -->`)
	// DismissedRe finds the dismissed markers that start a line of a text: the digest and the login.
	DismissedRe = regexp.MustCompile(`(?m)^<!-- ai-harness:ci-dismissed digest=([0-9a-f]{12}) by=([A-Za-z0-9][A-Za-z0-9._-]*) -->`)
)

// Applied lists the digests a text marks as applied.
func Applied(text string) map[string]bool {
	out := map[string]bool{}
	for _, m := range AppliedRe.FindAllStringSubmatch(text, -1) {
		out[m[1]] = true
	}
	return out
}

// AppliedIn is the commit a text's applied marker for the digest names, "" when there is none.
func AppliedIn(text, digest string) string {
	return markerValue(AppliedRe, text, digest)
}

// DismissedBy is the login a text's dismissed marker for the digest names, "" when there is none.
func DismissedBy(text, digest string) string {
	return markerValue(DismissedRe, text, digest)
}

func markerValue(re *regexp.Regexp, text, digest string) string {
	if digest == "" {
		return ""
	}
	for _, m := range re.FindAllStringSubmatch(text, -1) {
		if m[1] == digest {
			return m[2]
		}
	}
	return ""
}

// AppliedText replaces the paragraph that says how to apply the patch whose block starts at start with
// the line that says it was applied, and the hidden marker that holds the digest and the commit, on a
// line of its own.
func AppliedText(text string, start int, digest, commit, user string) string {
	return replaceApply(text, start, fmt.Sprintf("Applied in `%s` at @%s's request.\n%s\n\n", commit, user, fmt.Sprintf(AppliedMarker, digest, commit)))
}

// DismissedText replaces the paragraph that says how to apply the patch whose block starts at start
// with the line that names who dismissed it, and the hidden marker that holds the digest and that
// person's login, on a line of its own. The patch and the handoff marker stay.
func DismissedText(text string, start int, digest, user string) string {
	return replaceApply(text, start, fmt.Sprintf("Dismissed at @%s's request: this change is not to be applied.\n%s\n\n", user, fmt.Sprintf(DismissedMarker, digest, user)))
}

// replaceApply puts line in place of the apply paragraph before the block at start (from ApplyLead
// up to the block), or right before the block when there is none.
func replaceApply(text string, start int, line string) string {
	from := start
	if lead := strings.LastIndex(text[:start], ApplyLead); lead >= 0 && !strings.Contains(text[lead:start], "</details>") {
		from = lead
	}
	return text[:from] + line + text[start:]
}
