package dispatch

import (
	"slices"
	"strings"
)

const (
	// problemPrefix starts a problem line: an agent's report of a harness problem (FR-1).
	problemPrefix = "PROBLEM:"
	// maxProblems is how many distinct problems a run keeps, the first ones (FR-3).
	maxProblems = 5
	// maxProblemRunes is how many code points of a problem are kept (FR-4).
	maxProblemRunes = 300
)

// ExtractProblems takes the problem lines out of an agent's reply: the lines that start with
// `PROBLEM:` at column 0, outside fenced code blocks. It returns the text without them, every other
// line kept byte for byte, and their problems: the text after the colon, trimmed and cut to 300 code
// points, distinct, in reply order, at most five. A problem line with no text is removed and records
// nothing. The engine runs it on every agent call's text, and `harness eval` on a candidate's reply.
func ExtractProblems(text string) (rest string, problems []string) {
	if !strings.Contains(text, problemPrefix) {
		return text, nil
	}
	lines := strings.SplitAfter(text, "\n")
	kept := make([]string, 0, len(lines))
	var fence string // the opening fence's run of backticks or tildes; "" outside a fence
	for _, line := range lines {
		if fence != "" {
			if closesFence(line, fence) {
				fence = ""
			}
			kept = append(kept, line)
			continue
		}
		if f := openingFence(line); f != "" {
			fence = f
			kept = append(kept, line)
			continue
		}
		after, ok := strings.CutPrefix(line, problemPrefix)
		if !ok {
			kept = append(kept, line)
			continue
		}
		if p := cutProblem(strings.TrimSpace(after)); p != "" {
			problems = mergeProblems(problems, []string{p})
		}
	}
	return strings.Join(kept, ""), problems
}

// mergeProblems adds src's problems to dst's: each distinct text once, in order, at most five in all
// (FR-3).
func mergeProblems(dst, src []string) []string {
	for _, p := range src {
		if len(dst) >= maxProblems {
			break
		}
		if !slices.Contains(dst, p) {
			dst = append(dst, p)
		}
	}
	return dst
}

// cutProblem keeps a problem's first 300 code points, never splitting a character (FR-4).
func cutProblem(p string) string {
	n := 0
	for i := range p {
		if n == maxProblemRunes {
			return p[:i]
		}
		n++
	}
	return p
}

// openingFence returns the fence a line opens: up to 3 spaces, then 3 or more backticks or tildes;
// "" when the line opens none.
func openingFence(line string) string {
	s := strings.TrimLeft(line, " ")
	if len(line)-len(s) > 3 || s == "" || (s[0] != '`' && s[0] != '~') {
		return ""
	}
	n := len(s) - len(strings.TrimLeft(s, s[:1]))
	if n < 3 {
		return ""
	}
	if s[0] == '`' && strings.Contains(s[n:], "`") { // an info string holds no backtick
		return ""
	}
	return s[:n]
}

// closesFence tells whether a line closes fence: up to 3 spaces, then a run of the fence's character
// at least as long, then only whitespace.
func closesFence(line, fence string) bool {
	s := strings.TrimLeft(line, " ")
	if len(line)-len(s) > 3 {
		return false
	}
	t := strings.TrimLeft(s, fence[:1])
	return len(s)-len(t) >= len(fence) && strings.TrimSpace(t) == ""
}
