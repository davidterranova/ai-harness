package dispatch

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

const foldTLDR = "Adds a CSV export of a board.\nCheck A-1, the separator."

// flatFixture is a description in the old layout with a verdict, a size, a design, an architect split
// and a decided point, the original request, a cost section and a next-actions block.
func flatFixture(t *testing.T) string {
	t.Helper()
	tk := strings.Replace(ticket("v1"), "- **A-1** Columns", "- **A-1** (decided) Columns", 1)
	v := designVerdict{Value: "required", Reason: "it adds a format."}
	size := sizeVerdict{Value: "large", Reason: "many readers."}
	body := refinedBody(refinement{Ticket: tk, Verdict: &v, Size: &size, Subtickets: archParts()}, originalRequest)
	body = insertDesign(body, renderDesign(designDoc("v1", noOptions, oneDecision, allCovered)))
	body, err := nextactions.ApplyCost(body, "<!-- ai-harness:cost -->\n<details><summary>Cost so far</summary>\n\n$1\n\n</details>\n<!-- /ai-harness:cost -->")
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// detailsBalanced reports whether every <details> is closed once, with a blank line after its
// summary and before its close when the engine wrote it in the new layout (FR-15).
func detailsBalanced(t *testing.T, text string) {
	t.Helper()
	if o, c := strings.Count(text, "<details>"), strings.Count(text, "</details>"); o != c {
		t.Errorf("%d <details> and %d </details>:\n%s", o, c, text)
	}
	for _, open := range []string{fullTicketOpen, fullReportOpen} {
		if strings.Contains(text, open) && !strings.Contains(text, open+"\n\n") {
			t.Errorf("%q is not followed by a blank line:\n%s", open, text)
		}
	}
	if strings.Contains(text, fullEnd) && !strings.Contains(text, fullEnd+"\n\n</details>") {
		t.Errorf("the collapsed text does not end with a blank line before </details>:\n%s", text)
	}
}

func TestFoldDescriptionRoundTrip(t *testing.T) {
	flat := flatFixture(t)
	folded := foldDescription(foldTLDR, flat)
	if !strings.HasPrefix(folded, tldrBegin+"\n"+tldrHeading+"\n\n"+foldTLDR+"\n"+tldrEnd+"\n\n"+fullTicketOpen+"\n\n"+fullBegin+"\n## Summary") {
		t.Fatalf("the description opens on the TLDR, then Full ticket (AC-1):\n%s", folded)
	}
	order := []string{tldrBegin, fullTicketOpen, verdictBegin, designBegin, splitHeading, fullEnd, originalBegin, "ai-harness:cost"}
	for i := 1; i < len(order); i++ {
		if strings.Index(folded, order[i-1]) >= strings.Index(folded, order[i]) {
			t.Errorf("%q must come before %q (AC-1):\n%s", order[i-1], order[i], folded)
		}
	}
	detailsBalanced(t, folded)
	tldr, back := unfoldDescription(folded)
	if tldr != foldTLDR || back != flat {
		t.Errorf("round trip: tldr %q, body equal %t:\n%s", tldr, back == flat, back)
	}
	if tldr, same := unfoldDescription(flat); tldr != "" || same != flat {
		t.Error("an old-layout body is returned unchanged")
	}
	if got := foldDescription("", flat); strings.Contains(got, tldrBegin) || !strings.Contains(got, fullBegin) {
		t.Errorf("no TLDR: no TLDR block, still Full ticket:\n%s", got)
	}
	if got := foldDescription(foldTLDR, originalRequest); got != originalRequest {
		t.Error("an unrefined body is not folded")
	}
}

// layouts are the same content in the old layout, the new one, and the new one with its markup removed
// by a person (EC-5).
func layouts(t *testing.T, flat string) map[string]string {
	folded := foldDescription(foldTLDR, flat)
	stripped := folded
	for _, m := range []string{tldrBegin, tldrEnd, fullBegin, fullEnd} {
		stripped = strings.Replace(stripped, m, "", 1)
	}
	stripped = strings.Replace(stripped, foldTLDR, "", 1)
	stripped = strings.Replace(stripped, tldrHeading, "", 1)
	stripped = strings.Replace(stripped, fullTicketOpen, "", 1)
	at := strings.Index(stripped, originalBegin)
	if close := strings.LastIndex(stripped[:at], "</details>"); close >= 0 {
		stripped = stripped[:close] + stripped[close+len("</details>"):]
	}
	return map[string]string{"new": folded, "markup removed": stripped}
}

func TestReadersInBothLayouts(t *testing.T) {
	flat := flatFixture(t)
	readers := map[string]func(string) string{
		"splitBody":      func(b string) string { r, o := splitBody(b); return r + "|" + o },
		"refinedTicket":  refinedTicket,
		"currentSplit":   func(b string) string { return fmt.Sprint(currentSplit(b)) },
		"currentDesign":  func(b string) string { d, ok := currentDesign(b); return fmt.Sprint(d, ok) },
		"currentVerdict": func(b string) string { v, ok := currentVerdict(b); return fmt.Sprint(v, ok) },
		"currentSize":    func(b string) string { v, ok := currentSize(b); return fmt.Sprint(v, ok) },
		"architectSplit": func(b string) string { s, ok := architectSplitSection(b); return fmt.Sprint(strings.TrimSpace(s), ok) },
		"parseSplit":     func(b string) string { return fmt.Sprint(parseSplit(b)) },
		"decidedPoints":  func(b string) string { return assumptionsReport(refinedTicket(b), true) },
		"strip":          func(b string) string { _, f := unfoldDescription(nextactions.Strip(b)); return f },
	}
	for name, body := range layouts(t, flat) {
		for rn, read := range readers {
			want, got := read(flat), read(body)
			if name == "markup removed" {
				// a person's edit may leave blank lines where the markup was; only whitespace may differ
				want, got = strings.Join(strings.Fields(want), " "), strings.Join(strings.Fields(got), " ")
			}
			if got != want {
				t.Errorf("%s on the %s layout:\ngot  %q\nwant %q", rn, name, got, want)
			}
		}
	}
}

// AC-6: edits inside "Full ticket" are honoured.
func TestEditsInsideFullTicket(t *testing.T) {
	folded := foldDescription(foldTLDR, flatFixture(t))
	edited := strings.Replace(folded, "**Design:** required.", "**Design:** not needed.", 1)
	start := strings.Index(edited, subticketBegin)
	end := strings.Index(edited, subticketEnd) + len(subticketEnd)
	edited = edited[:start] + edited[end:]
	if v, ok := currentVerdict(edited); !ok || v.Value != "not needed" {
		t.Errorf("verdict: %v %t", v, ok)
	}
	if parts := currentSplit(edited); len(parts) != 1 || parts[0].Title != "Handle empty boards" {
		t.Errorf("only the remaining part is read: %v", parts)
	}
}

// AC-3: no task holds the TLDR nor the "Full ticket" markup.
func TestTasksHoldNoTLDR(t *testing.T) {
	folded := foldDescription(foldTLDR, flatFixture(t))
	refined, original := splitBody(folded)
	is := forge.Issue{Number: 5, Title: "Export", Body: folded}
	design, _ := currentDesign(folded)
	tasks := map[string]string{
		"refine":      RefineTask("o/r", is, nil, "main", withoutVerdict(withoutDesign(refined)), original, nil, verdictTask{}).String(),
		"design":      DesignTask("o/r", is, nil, "main", refinedTicket(folded), design, original, currentSplit(folded), nil).String(),
		"split":       refined,
		"implementer": ticketTask("Implement", "o/r", is, nil, "ai/5", false, nil).String(),
		"reviewer":    ReviewTask("o/r", is, forge.PullRequest{Number: 9}, "", reviewRound{}).String(),
		"challenger":  ChallengeTask("o/r", is, nil, "main", refined, original, false).String(),
		"ask":         AskTask("o/r", is, nil, Command{Verb: "ask"}).String(),
	}
	for name, task := range tasks {
		for _, no := range []string{tldrBegin, fullBegin, fullEnd, "Full ticket", "Check A-1, the separator"} {
			if strings.Contains(task, no) {
				t.Errorf("the %s task holds %q", name, no)
			}
		}
		if !strings.Contains(task, "Maintainers need the board") {
			t.Errorf("the %s task lacks the refined ticket", name)
		}
	}
}

func TestParseTLDR(t *testing.T) {
	tests := []struct {
		name, text, tldr, rest string
	}{
		{"none", "SUMMARY: s\nTICKET:\nx", "", "SUMMARY: s\nTICKET:\nx"},
		{"block", "TLDR:\nline 1\nline 2\n\nSUMMARY: s", "line 1\nline 2", "\nSUMMARY: s"},
		{"same line", "TLDR: one\nSUMMARY: s", "one", "SUMMARY: s"},
		{"after a keyword is text", "COMMIT: x\nTLDR: no", "", "COMMIT: x\nTLDR: no"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tldr, rest := parseTLDR(tt.text)
			if tldr != tt.tldr || rest != tt.rest {
				t.Errorf("got %q, %q", tldr, rest)
			}
		})
	}
}

func TestTLDRProblems(t *testing.T) {
	tests := map[string]bool{
		"fine":                                       false,
		strings.Repeat("l\n", 10) + "l":              true,
		strings.Repeat("x", 1001):                    true,
		"a " + tldrBegin:                             true,
		"a <!-- ai-harness:design -->":               true,
		"a <details><summary>x</summary>":            true,
		"a </details>":                               true,
		strings.TrimSpace(strings.Repeat("l\n", 10)): false,
	}
	for tldr, bad := range tests {
		if got := len(tldrProblems(tldr)) > 0; got != bad {
			t.Errorf("%q: problem %t, want %t", tldr, got, bad)
		}
	}
	for _, m := range []string{tldrBegin, tldrEnd, fullBegin, fullEnd} {
		found := false
		for _, e := range engineMarkers {
			found = found || e == m
		}
		if !found {
			t.Errorf("%s is not an engine marker", m)
		}
	}
}

func TestFoldReport(t *testing.T) {
	lead := "📐 **The `architect` agent designed this ticket.** Summary."
	tail := "\n<sub>footer</sub>\n<!-- ai-harness:usage {} -->\n\n<!-- ai-harness:run x -->"
	keep := archDecidedHead + "."
	at := func(n int) string { // visible text of exactly n characters with the lead
		return "\n\n" + strings.Repeat("x", n-len([]rune(lead))-2)
	}
	t.Run("AC-19 at the threshold the comment is as today", func(t *testing.T) {
		v := reportView{Lead: lead, TLDR: "t", Keep: []string{keep}, Full: at(commentThreshold), Tail: tail}
		if got := foldReport(v, reportLimit); got != lead+v.Full+tail {
			t.Errorf("changed:\n%s", got)
		}
	})
	t.Run("AC-13 AC-14 AC-15 over the threshold it folds", func(t *testing.T) {
		v := reportView{Lead: lead, TLDR: "t", Keep: []string{keep}, Full: at(commentThreshold+1) + "\n\n" + keep + "\n- **TD-1** (decided) x", Tail: tail}
		got := foldReport(v, reportLimit)
		if !strings.HasPrefix(got, lead+"\n\n"+tldrBegin+"\nt\n"+tldrEnd+"\n\n"+keep+"\n\n"+fullReportOpen+"\n\n"+fullBegin) {
			t.Errorf("lead, TLDR, kept line, then Full report:\n%s", got)
		}
		if !strings.HasSuffix(got, fullEnd+"\n\n</details>\n"+tail) {
			t.Errorf("the tail follows the collapsed section:\n%s", got)
		}
		if strings.Index(got, "/ai fix TD-n: O-m") > strings.Index(got, "<details>") {
			t.Error("the /ai fix TD-n line is outside <details>")
		}
		detailsBalanced(t, got)
		if _, flat := unfoldReport(got); !strings.Contains(flat, strings.TrimSpace(v.Full)) {
			t.Error("unfold gives the report back")
		}
	})
	t.Run("AC-18 no TLDR", func(t *testing.T) {
		v := reportView{Lead: lead, Keep: []string{keep}, Full: at(commentThreshold + 1), Tail: tail}
		if got := foldReport(v, reportLimit); !strings.HasPrefix(got, lead+"\n\n"+keep+"\n\n"+fullReportOpen) {
			t.Errorf("the kept lines follow the lead:\n%s", got)
		}
	})
	t.Run("AC-21 over the limit only Full report is cut", func(t *testing.T) {
		v := reportView{Lead: lead, TLDR: "t", Keep: []string{keep}, Full: "\n\n" + strings.Repeat("y", 70000), Tail: tail}
		got := foldReport(v, reportLimit)
		if len(got) > reportLimit || !strings.Contains(got, strings.TrimSpace(cutNote)) || !strings.HasSuffix(got, tail) || !strings.HasPrefix(got, lead) || !strings.Contains(got, keep) {
			t.Errorf("len %d, cut inside Full report only", len(got))
		}
	})
}

// AC-16 AC-27 AC-28: a waiting CI handoff over the threshold keeps the patch section whole after
// "Full report", and `/ai apply-ci` reads and rewrites it as before.
func TestFoldedReportKeepsTheCIHandoff(t *testing.T) {
	c := ciChanges{".gitea/workflows/ci.yaml": "diff --git a/.gitea/workflows/ci.yaml b/.gitea/workflows/ci.yaml\n--- a/.gitea/workflows/ci.yaml\n+++ b/.gitea/workflows/ci.yaml\n@@ -1 +1 @@\n-a\n+b\n"}
	ci := "\n" + ciSection(c, ciNotInBranch, "in a pull request of your own")
	v := newReportView(waitingStep(c) + "\n\nThe agent changed only CI files.\n\n" + strings.Repeat("summary ", 300) + "\n")
	v.TLDR, v.CI, v.Tail = "Changed the CI.", ci, "\n<sub>footer</sub>\n\n<!-- ai-harness:run x -->"
	got := foldReport(v, reportLimit)
	if !strings.HasPrefix(got, waitingStep(c)+"\n") {
		t.Errorf("the lead with `/ai apply-ci` comes first:\n%s", got)
	}
	if strings.Index(got, "### CI changes for you to apply") < strings.Index(got, fullEnd) || !strings.Contains(got, strings.TrimLeft(ci, "\n")) {
		t.Errorf("the CI section is whole, after Full report:\n%s", got)
	}
	blocks := cihandoff.Blocks(got)
	if len(blocks) != 1 {
		t.Fatalf("%d handoff blocks", len(blocks))
	}
	detailsBalanced(t, got)
	at, digest := blocks[0].Start, cihandoff.Digest(blocks[0].Patch)
	if digest != patchDigest(c.patch()) {
		t.Error("the patch read back is the one handed over")
	}
	for _, edited := range []string{
		cihandoff.AppliedText(got, at, digest, "abc123", "dev"),
		cihandoff.DismissedText(got, at, digest, "dev"),
	} {
		detailsBalanced(t, edited)
	}
}

// AC-25: a review posted in the new layout reads as the same review in the old layout.
func TestPriorReviewInBothLayouts(t *testing.T) {
	head := fmt.Sprintf("%s (round 1 of 3).", changesHeading)
	// The last finding blocks, so the closing of "Full report" would follow its discussion if a reader
	// did not unfold the review.
	findings := "**Requirements**\n- FR-1 met\n\n**issue (blocking):** the export drops a column.\n\n" + strings.Repeat("**nitpick:** a detail.\n\n", 80) +
		"**B. Outside the diff**\n\n**issue (blocking):** the import drops a row.\n`b.go:2`\n\nFix it."
	marker := fmt.Sprintf(reviewMarkerFmt, 5, 7, 1, "abc1234")
	tail := "\n\n" + marker + "\n\n<sub>footer</sub>"
	old := head + "\n\n" + strings.TrimSpace(findings) + tail
	folded := foldReport(reportView{Lead: head, TLDR: "One blocking finding.", Full: "\n\n" + strings.TrimSpace(findings), Tail: tail}, reportLimit)
	if !strings.Contains(folded, fullBegin) || !strings.HasPrefix(folded, aiReviewHeading) {
		t.Fatalf("the review is folded and starts with the heading:\n%s", folded)
	}
	a, okA, errA := readPriorReview(forge.Review{ID: 1}, old, 5)
	b, okB, errB := readPriorReview(forge.Review{ID: 1}, folded, 5)
	if errA != nil || errB != nil || !okA || !okB {
		t.Fatal(errA, errB, okA, okB)
	}
	if a.Text != b.Text || a.Round != b.Round || a.Head != b.Head || a.Requirements != b.Requirements || fmt.Sprint(a.Blocking) != fmt.Sprint(b.Blocking) || len(b.Blocking) != 2 {
		t.Errorf("old %+v\nnew %+v", a, b)
	}
	if ca, cb := fmt.Sprint(splitBlocking(a.Text)), fmt.Sprint(splitBlocking(b.Text)); ca != cb {
		t.Errorf("splitBlocking differs: %s / %s", ca, cb)
	}
	// The fix part reads the review as posted (fixSourceOf), and a grant decides on it (grant.go).
	pr := forge.PullRequest{Number: 9, URL: "https://git/pulls/9"}
	fa, fb := fixSourceOf(forge.Review{ID: 1, Body: old}, pr), fixSourceOf(forge.Review{ID: 1, Body: folded}, pr)
	if fa.Round != fb.Round || fmt.Sprint(fa.Findings) != fmt.Sprint(fb.Findings) || len(fb.Findings) != 2 {
		t.Errorf("fix part findings differ:\nold %+v\nnew %+v", fa, fb)
	}
	for _, f := range fb.Findings {
		if strings.Contains(fmt.Sprint(f), "ai-harness") || strings.Contains(fmt.Sprint(f), "details>") {
			t.Errorf("a finding holds the fold's markup: %+v", f)
		}
	}
}

// AC-1 AC-4 AC-7 AC-11: refinement rounds write the new layout with the report's TLDR, or its summary.
func TestRefinementWritesTheTLDR(t *testing.T) {
	tests := []struct {
		name, report, want string
		before             func(t *testing.T, mem *forge.Memory)
	}{
		{"AC-1 a TLDR", "TLDR:\nAdds the export.\nCheck A-1.\n\nSUMMARY: Settled.\n\nTICKET:\n" + ticket("v1"), "Adds the export.\nCheck A-1.", nil},
		{"AC-4 no TLDR: the summary", "SUMMARY: Settled the format.\n\nTICKET:\n" + ticket("v1"), "Settled the format.", nil},
		{"AC-7 AC-11 an edited TLDR is replaced, an old layout rewritten", "TLDR: New one.\n\nSUMMARY: s\n\nTICKET:\n" + ticket("v2"), "New one.", func(t *testing.T, mem *forge.Memory) {
			body := foldDescription("A person's TLDR.", refinedBody(refinement{Ticket: ticket("v1")}, originalRequest))
			if err := mem.EditIssueBody(context.Background(), 5, body); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &scriptRunner{replies: []agent.Result{{Text: tt.report}}}
			mem, svc := refineSetup(t, runner, &fakeWork{})
			if tt.before != nil {
				tt.before(t, mem)
			}
			if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
				t.Fatalf("refiner: %t %v", ran, err)
			}
			got := body(t, mem, 5)
			tldr, flat := unfoldDescription(got)
			if tldr != tt.want || !strings.HasPrefix(got, tldrBegin) || !strings.Contains(got, fullTicketOpen) {
				t.Errorf("TLDR %q, want %q:\n%s", tldr, tt.want, got)
			}
			if strings.Contains(flat, "TLDR") || !strings.Contains(flat, originalRequest) {
				t.Errorf("the flat body holds no TLDR, and the original request:\n%s", flat)
			}
			if len(runner.tasks) != 1 {
				t.Errorf("%d runs, want 1", len(runner.tasks))
			}
		})
	}
}

// AC-5: a bad TLDR gets one more attempt, then the run fails as an unusable report.
func TestRefinementBadTLDR(t *testing.T) {
	bad := "TLDR:\n" + strings.Repeat("line\n", 11) + "\nSUMMARY: s\n\nTICKET:\n" + ticket("v1")
	t.Run("retried", func(t *testing.T) {
		runner := &scriptRunner{replies: []agent.Result{{Text: bad}, {Text: "TLDR: Fixed.\n\nSUMMARY: s\n\nTICKET:\n" + ticket("v1")}}}
		mem, svc := refineSetup(t, runner, &fakeWork{})
		if _, err := svc.RunState(context.Background(), 5); err != nil {
			t.Fatal(err)
		}
		if len(runner.tasks) != 2 || !strings.Contains(strings.Join(runner.tasks, "\n"), "at most 10") {
			t.Errorf("one more attempt that names the problem: %d runs", len(runner.tasks))
		}
		if tldr, _ := unfoldDescription(body(t, mem, 5)); tldr != "Fixed." {
			t.Errorf("TLDR %q", tldr)
		}
	})
	t.Run("fails twice", func(t *testing.T) {
		runner := &scriptRunner{replies: []agent.Result{{Text: bad}, {Text: bad}}}
		mem, svc := refineSetup(t, runner, &fakeWork{})
		_, _ = svc.RunState(context.Background(), 5)
		if c := lastComment(mem, 5); !strings.Contains(c, "no usable refinement") {
			t.Errorf("the run fails as an unusable report:\n%s", c)
		}
	})
}

// AC-1 AC-9 AC-12 AC-17: a design round on a new-layout body writes the architect's TLDR, keeps the
// split inside Full ticket, and its folded report still leads with the 📐 line.
func TestDesignRoundOnTheNewLayout(t *testing.T) {
	var decided strings.Builder
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&decided, "- **TD-%d** (decided) A choice the architect made on its own, with enough words to be long (serves FR-1).\n", i)
	}
	doc := designDoc("v2", noOptions, strings.TrimSpace(decided.String()), allCovered)
	runner := &scriptRunner{replies: []agent.Result{{Text: "TLDR: Designed the export.\n\nSUMMARY: Designed.\n\nDESIGN:\n" + doc}}}
	mem, svc := designSetup(t, runner, "status/architecture")
	flat := insertDesign(refinedBody(refinement{Ticket: ticket("v1"), Subtickets: archParts()}, originalRequest), renderDesign(designDoc("v1", noOptions, oneDecision, allCovered)))
	if err := mem.EditIssueBody(context.Background(), 5, foldDescription("Old TLDR.", flat)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunState(context.Background(), 5); err != nil {
		t.Fatal(err)
	}
	got := body(t, mem, 5)
	tldr, back := unfoldDescription(got)
	if tldr != "Designed the export." {
		t.Errorf("TLDR %q", tldr)
	}
	if want := insertDesign(flat, renderDesign(doc)); strings.TrimSpace(back) != strings.TrimSpace(want) {
		t.Errorf("only the design changed, the split is kept:\n%s", back)
	}
	c := lastComment(mem, 5)
	if !strings.HasPrefix(c, "📐 **The `architect`"+designedReport) || !strings.Contains(c, fullReportOpen) {
		t.Errorf("the folded report leads with the 📐 line:\n%s", c)
	}
	if strings.Index(c, "/ai fix TD-n: O-m") > strings.Index(c, fullReportOpen) {
		t.Errorf("the /ai fix TD-n line is outside the collapsed section (AC-15):\n%s", c)
	}
	if !strings.Contains(c, "ai-harness:usage") || strings.Index(c, "<sub>") < strings.Index(c, fullEnd) {
		t.Errorf("the footer and usage record follow the collapsed section (AC-14):\n%s", c)
	}
}

// TD-3: the implementer's TLDR is neither in the commit message nor in the summary of the comment.
func TestReportPartsDropTheTLDR(t *testing.T) {
	subject, summary, ok := reportParts("TLDR: Added the export.\nReview the CSV header.\n\nCOMMIT: feat: export (#5)\n\nWhat changed.")
	if !ok || subject != "feat: export (#5)" || strings.Contains(summary, "TLDR") || strings.Contains(summary, "Review the CSV header") {
		t.Errorf("%q %q %t", subject, summary, ok)
	}
}

// AC-7 AC-9 (#609): a mark changes no parsing. A TLDR within the limits is used as written whatever its
// marks, with no further attempt, and one the marks push over the character limit is retried as before.
func TestRefinementTLDRMarks(t *testing.T) {
	t.Run("AC-7 a line with no mark and a line with an unknown one", func(t *testing.T) {
		marked := "Adds the export.\n🚀 Check A-1.\n⚠ Watch the separator.\n✅ ❓ Two marks."
		runner := &scriptRunner{replies: []agent.Result{{Text: "TLDR:\n" + marked + "\n\nSUMMARY: s\n\nTICKET:\n" + ticket("v1")}}}
		mem, svc := refineSetup(t, runner, &fakeWork{})
		if _, err := svc.RunState(context.Background(), 5); err != nil {
			t.Fatal(err)
		}
		if tldr, _ := unfoldDescription(body(t, mem, 5)); tldr != marked {
			t.Errorf("TLDR %q, want %q", tldr, marked)
		}
		if len(runner.tasks) != 1 {
			t.Errorf("%d runs, want 1", len(runner.tasks))
		}
	})
	t.Run("AC-9 the marks count toward the character limit", func(t *testing.T) {
		// Nine lines of 99 runes, one of 101 (its ⚠️ is two runes) and 9 newlines make 1,001.
		lines := make([]string, 10)
		for i := range lines {
			lines[i] = "✅ " + strings.Repeat("x", 97)
		}
		lines[0] = "⚠️ " + strings.Repeat("x", 98)
		over := strings.Join(lines, "\n")
		if n := len([]rune(over)); n != 1001 {
			t.Fatalf("the fixture is %d runes", n)
		}
		runner := &scriptRunner{replies: []agent.Result{
			{Text: "TLDR:\n" + over + "\n\nSUMMARY: s\n\nTICKET:\n" + ticket("v1")},
			{Text: "TLDR: ✅ Fixed.\n\nSUMMARY: s\n\nTICKET:\n" + ticket("v1")},
		}}
		mem, svc := refineSetup(t, runner, &fakeWork{})
		if _, err := svc.RunState(context.Background(), 5); err != nil {
			t.Fatal(err)
		}
		if len(runner.tasks) != 2 || !strings.Contains(runner.tasks[1], "has 1001 characters") {
			t.Errorf("one more attempt that names the character limit: %d runs", len(runner.tasks))
		}
		if tldr, _ := unfoldDescription(body(t, mem, 5)); tldr != "✅ Fixed." {
			t.Errorf("TLDR %q", tldr)
		}
	})
}
