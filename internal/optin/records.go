package optin

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// A record is one line of the description of a pull request the harness opened: the marker, at the
// start of the line, then visible text on the same line, for example
//
//	<!-- ai-harness:tests-recorded suite=claude-it outcome=run by=alice cmd=42 --> ✅ `claude-it` (`make test-claude-it`) run, recorded by @alice.
//
// The callers read records only from the harness's own text, without the next-actions block and the
// cost section (nextactions.Strip); the engine breaks the marker in every agent's text (MarkerRe).

// MarkerRe finds the record marker anywhere in a text, so the engine can break it in text it did not
// write: "ai-harness:tests-recorded" becomes "ai-harness: tests-recorded".
var MarkerRe = regexp.MustCompile(`(?i)ai-harness:tests-recorded`)

// recordRe reads a record: its marker starts a line, and more ` key=value` fields before `-->` are
// accepted and ignored, so a later field is additive.
var recordRe = regexp.MustCompile(`(?m)^<!-- ai-harness:tests-recorded suite=([a-z0-9][a-z0-9-]{0,39}) outcome=(run|dismissed) by=([^\s=]+) cmd=(\d+)(?: [a-z][a-z0-9_-]*=\S*)* -->.*$`)

var (
	anyMarker  = regexp.MustCompile(`(?i)ai-harness:`)
	blankLines = regexp.MustCompile(`\n{3,}`)
)

// MaxReason is how many characters of a dismissal's reason a record shows.
const MaxReason = 200

// recordLine is one record and the whole line that holds it.
type recordLine struct {
	Record
	line string
}

// recordLines reads the records of a text, the first per suite, in the order of the text.
func recordLines(text string) []recordLine {
	var out []recordLine
	seen := map[string]bool{}
	for _, m := range recordRe.FindAllStringSubmatch(text, -1) {
		if seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		cmd, err := strconv.ParseInt(m[4], 10, 64)
		if err != nil {
			continue // a command id too large for an int64 is no record of the engine
		}
		out = append(out, recordLine{Record: Record{Suite: m[1], Outcome: m[2], By: m[3], Command: cmd}, line: m[0]})
	}
	return out
}

// Records reads the records of a text: each marker that starts a line, the first one per suite.
func Records(text string) []Record {
	var out []Record
	for _, r := range recordLines(text) {
		out = append(out, r.Record)
	}
	return out
}

// Find is the record of the suite among records; false when there is none.
func Find(records []Record, suite string) (Record, bool) {
	for _, r := range records {
		if r.Suite == suite {
			return r, true
		}
	}
	return Record{}, false
}

// RecordLine writes the line of a record. detail is what the visible text shows after the suite: for
// a run, the suite's command; for a dismissal, the person's reason, which may be empty. It is put on
// one line of at most MaxReason characters, and every marker in it is broken.
func RecordLine(r Record, detail string) string {
	marker := fmt.Sprintf("<!-- ai-harness:tests-recorded suite=%s outcome=%s by=%s cmd=%d -->", r.Suite, r.Outcome, r.By, r.Command)
	detail = OneLine(detail)
	if r.Outcome == OutcomeRun {
		if detail != "" {
			return fmt.Sprintf("%s ✅ `%s` (`%s`) run, recorded by @%s.", marker, r.Suite, detail, r.By)
		}
		return fmt.Sprintf("%s ✅ `%s` run, recorded by @%s.", marker, r.Suite, r.By)
	}
	if detail != "" {
		return fmt.Sprintf("%s ⏭️ `%s` dismissed by @%s: %s", marker, r.Suite, r.By, detail)
	}
	return fmt.Sprintf("%s ⏭️ `%s` dismissed by @%s.", marker, r.Suite, r.By)
}

// OneLine makes a person's text safe to show in a record or a reply: one line of at most MaxReason
// characters, with the engine's markers ("ai-harness:") and comment ends ("-->") broken.
func OneLine(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) > MaxReason {
		text = strings.TrimSpace(string([]rune(text)[:MaxReason-1])) + "…"
	}
	text = strings.ReplaceAll(text, "-->", "-- >")
	return anyMarker.ReplaceAllStringFunc(text, func(m string) string {
		return m[:len("ai-harness")] + " :"
	})
}

// StripRecords removes the lines that hold a record from a text, for what an agent reads.
func StripRecords(text string) string {
	out := recordRe.ReplaceAllString(text, "")
	if out == text {
		return text
	}
	return blankLines.ReplaceAllString(strings.Trim(out, "\n"), "\n\n")
}

// MissingRecords lists the lines of the records of from, in its order, whose suite has no record in
// to: what a rewrite of a description from from to to would drop.
func MissingRecords(from, to string) []string {
	have := map[string]bool{}
	for _, r := range Records(to) {
		have[r.Suite] = true
	}
	var out []string
	for _, r := range recordLines(from) {
		if !have[r.Suite] {
			out = append(out, r.line)
		}
	}
	return out
}
