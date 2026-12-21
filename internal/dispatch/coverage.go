package dispatch

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// The Coverage check (#481): the implementer's report lists, in a `Coverage` section, one line per
// acceptance criterion the ticket defines. The engine checks only that each AC has a line, never what
// the line says, and asks once for the ones left out.

var (
	// coverageHeading opens the Coverage section of a report: `Coverage`, bold, as a heading or with a
	// colon. The marker is English whatever the ticket's language.
	coverageHeading = regexp.MustCompile(`^\s*(?:#{1,6}\s*)?\**Coverage\**\s*:?\s*\**\s*$`)
	// listLine is a list item of a report.
	listLine = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+`)
	// acMention is an AC ID anywhere on a line.
	acMention = regexp.MustCompile(`\bAC-\d+\b`)
)

// acceptanceIDs are the AC IDs that the description of the issue being worked on defines, by the rule
// of readIDs (a list item that opens with the ID in bold), in their numeric order. The original
// request, a proposed split and the technical design are left out (FR-3, EC-7); a part's description
// holds only its own IDs (EC-8).
func acceptanceIDs(body string) []string {
	text := nextactions.Strip(body)
	if strings.Contains(text, originalBegin) {
		text, _ = splitBody(text)
	}
	var out []string
	for id := range readIDs(withoutDesign(text)).ticket {
		if strings.HasPrefix(id, "AC-") {
			out = append(out, id)
		}
	}
	sortIDs(out)
	return out
}

// sortIDs orders IDs of one kind by their number.
func sortIDs(ids []string) {
	num := func(id string) int {
		n, _ := strconv.Atoi(id[strings.LastIndex(id, "-")+1:])
		return n
	}
	sort.Slice(ids, func(i, j int) bool { return num(ids[i]) < num(ids[j]) })
}

// coveredIDs are the AC IDs named on the list lines of the reports' Coverage sections (A-3): anywhere
// on a line, several per line, each once. Text between the heading and the list is skipped; once the
// list has begun, the section ends at the first line that is neither blank, a list item, nor the
// indented continuation of one.
func coveredIDs(reports ...string) map[string]bool {
	out := map[string]bool{}
	for _, report := range reports {
		in, listed := false, false
		for _, line := range strings.Split(report, "\n") {
			switch {
			case coverageHeading.MatchString(line):
				in, listed = true, false
			case !in, strings.TrimSpace(line) == "":
			case listLine.MatchString(line):
				listed = true
				for _, id := range acMention.FindAllString(line, -1) {
					out[id] = true
				}
			case !listed, line[0] == ' ' || line[0] == '\t':
			default:
				in = false
			}
		}
	}
	return out
}

// uncoveredACs are the IDs of acs that no Coverage line of the reports names (FR-4, EC-6, EC-9).
func uncoveredACs(acs []string, reports ...string) []string {
	if len(acs) == 0 {
		return nil
	}
	covered := coveredIDs(reports...)
	var out []string
	for _, id := range acs {
		if !covered[id] {
			out = append(out, id)
		}
	}
	return out
}

// coverageTask is the follow-up that asks for the missing Coverage lines (FR-5).
func coverageTask(missing []string) string {
	return fmt.Sprintf("Your report has no line in its `Coverage` section for %s. Check each of them against your change, and add the test that is missing if one can hold it. Then finish with the whole report again, in the format of the task, with a `Coverage` section that has a line for each acceptance criterion of the ticket: the test that holds it (package and test name), or why no test can.", strings.Join(missing, ", "))
}

// coverageGapLine is the line that follows a report that still leaves ACs uncovered (FR-8, A-4). It is
// English whatever the ticket's language (NFR-4).
func coverageGapLine(missing []string) string {
	return fmt.Sprintf("Coverage: the report gives no line for %s.", strings.Join(missing, ", "))
}
