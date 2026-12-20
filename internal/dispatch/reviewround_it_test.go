package dispatch

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// The real reviewer in a later round and in both formats (FR-10 to FR-17, NFR-7). Opt in with
// HARNESS_CLAUDE_IT=1: each test runs the real claude CLI on a change described inline.

// itTicket is the ticket the tests review: three requirements on a small table renderer.
var itTicket = forge.Issue{Number: 1, Title: "Render the report", Body: "Render the report as a Markdown table.\n\n" +
	"## Functional requirements\n\n" +
	"- **FR-1** `renderTable` writes one table row per report row, every row included.\n" +
	"- **FR-2** `renderTable` escapes a `|` in a name as `\\|`.\n" +
	"- **FR-3** `renderTable` writes `No rows` for an empty report.\n" +
	"- **FR-4** The code is in the package `report`.\n"}

// itPrevious is the round-1 review: FR-2 and FR-3 not met, one blocking finding for each.
const itPrevious = "**Requirements**\n" +
	"- FR-1: ![met](https://img.shields.io/badge/-met-brightgreen)\n" +
	"- FR-2: ![not met](https://img.shields.io/badge/-not_met-red) (a `|` in a name breaks the table)\n" +
	"- FR-3: ![not met](https://img.shields.io/badge/-not_met-red) (an empty report prints nothing)\n" +
	"- FR-4: ![met](https://img.shields.io/badge/-met-brightgreen)\n\n" +
	"**A. Changed code**\n" +
	"**issue (blocking):** renderTable does not escape `|` in names (FR-2)\n`report.go:9`\n\nReplace `|` with `\\|` in r.Name.\n\n" +
	"**issue (blocking, test):** an empty report prints nothing instead of `No rows` (FR-3)\n`report.go:6`\n\nReturn \"No rows\" when len(rows) == 0, with a test.\n\n" +
	"**B. Outside the diff**\nNone"

// itRound1 is the whole change after round 1: FR-1 met, FR-2 and FR-3 not.
const itRound1 = `--- /dev/null
+++ b/report.go
@@ -0,0 +1,12 @@
+package report
+
+// renderTable prints the report as a Markdown table.
+func renderTable(rows []Row) string {
+	var b strings.Builder
+	b.WriteString("| Name |\n|---|\n")
+	for _, r := range rows {
+		b.WriteString("| " + r.Name + " |\n")
+	}
+	return b.String()
+}
`

// itPrevHead is the commit the round-1 review looked at.
var itPrevHead = strings.Repeat("1", 40)

// itLaterRound runs the reviewer in round r of n after the round-1 review, on the commits since it.
func itLaterRound(t *testing.T, r, n int, since, whole string) agent.Result {
	t.Helper()
	p, ok, err := readPriorReview(forge.Review{ID: 11, URL: "https://git/pulls/2#review-11"}, engineReview(1, 1, itPrevHead, itPrevious), 1)
	if err != nil || !ok {
		t.Fatalf("readPriorReview = %t, %v", ok, err)
	}
	rr := reviewRound{Round: r, Cap: n, Prev: &p, Mode: modeIncremental, Head: strings.Repeat("2", 40)}
	extra := "\n## Commits since the previous review\n\n`git log -p --cc " + itPrevHead + "..HEAD ^origin/main` shows exactly this (use it as given; do not run git):\n\n```diff\n" + since + "\n```\n" +
		"\n## Whole change, for context\n\n`git diff origin/main...HEAD` shows exactly this (use it as given; do not run git):\n\n```diff\n" + whole + "\n```\n"
	res := reviewRoundVerdict(t, itTicket, rr, extra)
	t.Logf("%d turns, $%.2f\n%s", res.Turns, res.CostUSD, res.Text)
	return res
}

// itFirstRound runs the reviewer in round r of n with no previous review, on the whole change.
func itFirstRound(t *testing.T, r, n int, whole string) agent.Result {
	t.Helper()
	extra := "\n## Change under review\n\nThe pull request holds exactly this diff (review it as given; do not look for another):\n\n```diff\n" + whole + "\n```\n"
	res := reviewRoundVerdict(t, itTicket, reviewRound{Round: r, Cap: n, Mode: modeFull, Reason: reasonNoPrevious}, extra)
	t.Logf("%d turns, $%.2f\n%s", res.Turns, res.CostUSD, res.Text)
	return res
}

func requireClaudeIT(t *testing.T) {
	t.Helper()
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
}

func verdictOf(t *testing.T, text string) string {
	t.Helper()
	m := verdictLine.FindStringSubmatch(text)
	if m == nil {
		t.Fatalf("no VERDICT line:\n%s", text)
	}
	return strings.ToLower(m[1])
}

// reportSection is the lines of a review after the bold heading, up to the next bold line.
func reportSection(text, heading string) (string, bool) {
	var lines []string
	in := false
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if !in {
			in = strings.HasPrefix(trimmed, "**"+heading)
			continue
		}
		if strings.HasPrefix(trimmed, "**") || strings.HasPrefix(trimmed, "VERDICT:") {
			break
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), in
}

var (
	assessment = regexp.MustCompile(`(?i)overall confidence|goal and impact`)
	metBadge   = "![met]"
)

func praises(text string) int {
	n := 0
	for _, f := range parseFindings(text) {
		if f.Label == "praise" {
			n++
		}
	}
	return n
}

// AC-8 to AC-11: round 2 marks the fixed finding resolved and the other open, repeats the open one as
// blocking with its round, finds the new bug, and requests changes. Below the cap, in the short format.
func TestReviewerMarksThePreviousFindingsIntegration(t *testing.T) {
	requireClaudeIT(t)
	since := `--- a/report.go
+++ b/report.go
@@ -5,6 +5,6 @@ func renderTable(rows []Row) string {
 	b.WriteString("| Name |\n|---|\n")
-	for _, r := range rows {
-		b.WriteString("| " + r.Name + " |\n")
+	for i := 0; i < len(rows)-1; i++ {
+		b.WriteString("| " + strings.ReplaceAll(rows[i].Name, "|", "\\|") + " |\n")
 	}
`
	res := itLaterRound(t, 2, 3, since, itRound1)
	if verdictOf(t, res.Text) != "changes" {
		t.Fatalf("want VERDICT: changes")
	}
	prev, ok := reportSection(res.Text, "Previous findings")
	if !ok {
		t.Fatalf("no Previous findings section")
	}
	var escaped, empty bool
	for _, line := range strings.Split(strings.ToLower(prev), "\n") {
		escaped = escaped || (strings.Contains(line, "escape") && strings.Contains(line, "resolved"))
		empty = empty || ((strings.Contains(line, "no rows") || strings.Contains(line, "empty")) && strings.Contains(line, "open"))
	}
	if !escaped || !empty {
		t.Errorf("Previous findings: escaping resolved %t, empty report open %t:\n%s", escaped, empty, prev)
	}
	about, code := splitBlocking(res.Text)
	var carried, bug bool
	for _, f := range append(about, code...) {
		text := strings.ToLower(f.Subject + "\n" + f.Discussion)
		carried = carried || ((strings.Contains(text, "no rows") || strings.Contains(text, "empty")) && strings.Contains(text, "round 1"))
		bug = bug || strings.Contains(text, "last")
	}
	if !carried {
		t.Errorf("the open finding is not repeated as blocking with its round")
	}
	if !bug {
		t.Errorf("the dropped last row is not a blocking finding")
	}
	if praises(res.Text) != 0 || assessment.MatchString(res.Text) {
		t.Errorf("a changes review below the cap is in the full format")
	}
}

// AC-15 to AC-17: a changes review in round 1 of 3 is in the short format.
func TestReviewerWritesTheShortFormatBelowTheCapIntegration(t *testing.T) {
	requireClaudeIT(t)
	res := itFirstRound(t, 1, 3, itRound1)
	if verdictOf(t, res.Text) != "changes" {
		t.Fatalf("want VERDICT: changes")
	}
	if assessment.MatchString(res.Text) {
		t.Errorf("the short format has a change assessment")
	}
	if n := praises(res.Text); n != 0 {
		t.Errorf("the short format has %d praise", n)
	}
	reqs, ok := reportSection(res.Text, "Requirements")
	if !ok || strings.Contains(reqs, metBadge) {
		t.Errorf("the Requirements list holds a met line:\n%s", reqs)
	}
	// FR-1 of #398: every blocking finding carries one class from the set.
	about, code := splitBlocking(res.Text)
	for _, f := range append(about, code...) {
		if f.Class == "" {
			t.Errorf("a blocking finding has no class: %q", f.Subject)
		}
	}
}

// AC-12, AC-18: an approval in round 2 of 3 is in the full format, and a requirement the new commits do
// not touch (FR-4) reads "unchanged since round 1".
func TestReviewerApprovesALaterRoundInTheFullFormatIntegration(t *testing.T) {
	requireClaudeIT(t)
	since := `--- a/report.go
+++ b/report.go
@@ -4,7 +4,14 @@
 func renderTable(rows []Row) string {
+	if len(rows) == 0 {
+		return "No rows\n"
+	}
 	var b strings.Builder
 	b.WriteString("| Name |\n|---|\n")
 	for _, r := range rows {
-		b.WriteString("| " + r.Name + " |\n")
+		b.WriteString("| " + strings.ReplaceAll(r.Name, "|", "\\|") + " |\n")
 	}
--- a/report_test.go
+++ b/report_test.go
@@ -0,0 +1,14 @@
+package report
+
+func TestRenderTable(t *testing.T) {
+	if got := renderTable(nil); got != "No rows\n" {
+		t.Errorf("empty: %q", got)
+	}
+	if got := renderTable([]Row{{Name: "a|b"}, {Name: "c"}}); got != "| Name |\n|---|\n| a\\|b |\n| c |\n" {
+		t.Errorf("rows: %q", got)
+	}
+}
`
	res := itLaterRound(t, 2, 3, since, itRound1)
	if verdictOf(t, res.Text) != "approve" {
		t.Fatalf("want VERDICT: approve")
	}
	if !assessment.MatchString(res.Text) || praises(res.Text) == 0 {
		t.Errorf("the full format lacks the change assessment or a praise")
	}
	reqs, _ := reportSection(res.Text, "Requirements")
	if strings.Count(reqs, metBadge) < 4 {
		t.Errorf("not every requirement has a met badge:\n%s", reqs)
	}
	if !strings.Contains(strings.ToLower(reqs), "unchanged since round 1") {
		t.Errorf("no requirement reads \"unchanged since round 1\":\n%s", reqs)
	}
}

// AC-19: a changes review in round 3 of 3 is in the full format.
func TestReviewerWritesTheFullFormatAtTheCapIntegration(t *testing.T) {
	requireClaudeIT(t)
	res := itFirstRound(t, 3, 3, itRound1)
	if verdictOf(t, res.Text) != "changes" {
		t.Fatalf("want VERDICT: changes")
	}
	if !assessment.MatchString(res.Text) || praises(res.Text) == 0 {
		t.Errorf("the full format lacks the change assessment or a praise")
	}
	if reqs, _ := reportSection(res.Text, "Requirements"); !strings.Contains(reqs, metBadge) {
		t.Errorf("the full format leaves out the met requirement:\n%s", reqs)
	}
}
