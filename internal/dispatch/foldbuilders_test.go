package dispatch

import (
	"context"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// longText is report prose that takes a report over the comment threshold on its own.
var longText = strings.Repeat("A sentence of the agent's summary of its work. ", 45)

const builderTLDR = "Did the work.\nCheck the result."

// checkFoldedComment checks a folded report as each builder posts it (#602 AC-13, AC-14): its lead line
// as written, then the TLDR block, then "Full report", then the tail with the usage record and the
// markers. lead is the start of the lead line; first says whether it is the comment's first line; inFull
// is a text the collapsed section holds.
func checkFoldedComment(t *testing.T, comment, lead, inFull string, first bool, markers ...string) {
	t.Helper()
	c := nextactions.Strip(comment)
	at := strings.Index(c, lead)
	if at < 0 || (first && at != 0) {
		t.Fatalf("the comment does not lead with %q:\n%s", lead, c)
	}
	if !strings.HasPrefix(c[at:], strings.SplitN(c[at:], "\n", 2)[0]+"\n\n"+tldrBegin+"\n"+builderTLDR+"\n"+tldrEnd+"\n\n") {
		t.Errorf("the TLDR block does not follow the lead line:\n%s", c)
	}
	open, end := strings.Index(c, fullReportOpen), strings.Index(c, fullEnd)
	if open < 0 || end < 0 || strings.Index(c, tldrEnd) > open {
		t.Fatalf("the TLDR block does not come before Full report:\n%s", c)
	}
	if !strings.Contains(c[open:end], inFull) {
		t.Errorf("the report's text is not inside Full report:\n%s", c)
	}
	for _, m := range append([]string{"ai-harness:usage"}, markers...) {
		if i := strings.Index(c, m); i < end {
			t.Errorf("%q is not after Full report:\n%s", m, c)
		}
	}
	if _, err := usage.ReadAll(c); err != nil {
		t.Errorf("the usage record does not read back: %v", err)
	}
	detailsBalanced(t, c)
}

// AC-13 AC-14: each report builder that goes through foldReport posts the folded layout when its report
// is over the threshold.
func TestEachBuilderFoldsALongReport(t *testing.T) {
	ctx := context.Background()
	tldr := "TLDR:\n" + builderTLDR + "\n\n"
	tests := []struct {
		name string
		// run runs the builder and returns the comment (or review) it posted.
		run     func(t *testing.T) string
		lead    string
		inFull  string // a text inside "Full report"; the long report text when empty
		first   bool
		markers []string
	}{
		// The refiner's summary is part of its lead line, which stays whole (FR-13).
		{name: "refiner", lead: "📝 **The `refiner` agent refined this ticket.**", inFull: "The description now holds the refined ticket", first: true, markers: []string{"ai-harness:run "},
			run: func(t *testing.T) string {
				runner := &scriptRunner{replies: []agent.Result{{Text: tldr + "SUMMARY: " + longText + "\n\nTICKET:\n" + ticket("v1")}}}
				mem, svc := refineSetup(t, runner, &fakeWork{})
				if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
					t.Fatalf("refiner: %t %v", ran, err)
				}
				return lastComment(mem, 5)
			}},
		{name: "implementer opens a pull request", lead: "✅ **The `implementer` agent opened", first: true, markers: []string{"ai-harness:run "},
			run: func(t *testing.T) string {
				runner := &scriptRunner{replies: []agent.Result{{Text: tldr + "COMMIT: build: add a Makefile (#4)\n\n" + longText}}}
				work := &fakeWork{changed: [][]string{{"Makefile"}}}
				mem, svc := workSetup(t, runner, work, nil)
				runState(t, svc)
				// TD-3: the TLDR is neither in the commit message nor in the pull request description.
				if len(work.commits) != 1 || strings.Contains(work.commits[0], "Check the result") || strings.Contains(mem.Pulls[0].Body, "Check the result") {
					t.Errorf("the TLDR reached the commit or the pull request: %q\n%s", work.commits, mem.Pulls[0].Body)
				}
				return lastComment(mem, 4)
			}},
		{name: "implementer rewrites the description", lead: "✏️ **The `implementer` agent rewrote the description of", first: true, markers: []string{"ai-harness:run "},
			run: func(t *testing.T) string {
				mem, _, _, svc := reworkSetup(t, tldr+"COMMIT: docs: x (#4)\n\n"+longText+"\n\nPR_DESCRIPTION:\n## Summary\n\nNew.", nil)
				runState(t, svc)
				return lastComment(mem, 4)
			}},
		{name: "implementer hands CI changes over", lead: "📤 **The `implementer` agent handed CI changes over on", first: true, markers: []string{"ai-harness:run "},
			run: func(t *testing.T) string {
				mem, _, svc, _ := ciRoundSetup(t, tldr+"COMMIT: ci: pin the action (#4)\n\n"+longText)
				runState(t, svc)
				return lastComment(mem, 4)
			}},
		{name: "implementer waits for a person", lead: "⏸️ **Waiting for a person**: ", first: true, markers: []string{"ai-harness:run "},
			run: func(t *testing.T) string {
				mem, _ := waitingRun(t, tldr+"COMMIT: ci: release (#4)\n\n"+longText)
				return lastComment(mem, 4)
			}},
		{name: "reproducer", lead: "🐞 **The `reproducer` agent reproduced the bug**", first: true, markers: []string{"ai-harness:run "},
			run: func(t *testing.T) string {
				runner := &scriptRunner{replies: []agent.Result{{Text: tldr + "COMMIT: test: reproduce the double count (#9)\n\n" + longText + "\nTEST: fails go test ./counter -run TestBug"}}}
				work := &fakeWork{changed: [][]string{{"counter/counter_test.go"}}}
				mem, svc, _ := bugSetup(t, runner, work)
				if ran, err := svc.RunState(ctx, 9); err != nil || !ran {
					t.Fatalf("reproducer: %t %v", ran, err)
				}
				if strings.Contains(work.commits[0], "Check the result") {
					t.Errorf("the TLDR reached the commit: %q", work.commits[0])
				}
				return lastComment(mem, 9)
			}},
		{name: "resolver", lead: "✅ **Merged `main` into `ai/5-x`**", first: false,
			run: func(t *testing.T) string {
				work := &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}}
				e := newResolveEnv(t, "status/in-review", work, agent.Result{Text: tldr + "a.go: kept both\n\n" + longText})
				id := e.command(t, 5, "")
				return e.report(t, id)
			}},
		{name: "reviewer's review", lead: aiReviewHeading, first: true, markers: []string{"ai-harness:review "},
			run: func(t *testing.T) string {
				runner := &scriptRunner{replies: []agent.Result{
					{Text: "COMMIT: build: add a Makefile (#4)\n\nAdds the targets."},
					{Text: tldr + "**issue (blocking):** the `lint` target ignores BASE.\n`Makefile:3`\n\n" + longText + "\n\nVERDICT: changes"},
				}}
				mem, svc, _ := reviewSetup(t, runner)
				for range 2 {
					if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
						t.Fatalf("run: %t %v", ran, err)
					}
				}
				reviews, _ := mem.ListReviews(ctx, mem.Pulls[0].Number)
				if len(reviews) != 1 {
					t.Fatalf("%d reviews", len(reviews))
				}
				return reviews[0].Body
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inFull := "A sentence of the agent's summary"
			if tt.inFull != "" {
				inFull = tt.inFull
			}
			checkFoldedComment(t, tt.run(t), tt.lead, inFull, tt.first, tt.markers...)
		})
	}
}

// waitingRun is an implementer run on ticket #4 whose only change is to ciFile, on a branch with no
// pull request: it ends in waitForPerson. main holds the file before the change.
func waitingRun(t *testing.T, reply string) (*forge.Memory, *Service) {
	t.Helper()
	runner := &scriptRunner{replies: []agent.Result{{Text: reply}}}
	work := &fakeWork{changed: [][]string{{ciFile}, {}}, patches: map[string]string{ciFile: patchFor(ciFile, ciBefore, ciAfter)}}
	mem, svc := workSetup(t, runner, work, nil)
	mem.SetFile("main", ciFile, ciBefore)
	runState(t, svc)
	return mem, svc
}

// AC-16 AC-27 AC-28: the folded report of waitForPerson keeps the step and the CI section outside
// "Full report", and `/ai apply-ci` applies its patch, or `/ai dismiss-ci` dismisses it.
func TestWaitingReportOverTheThresholdIsAppliedOrDismissed(t *testing.T) {
	ci := ciChanges{ciFile: patchFor(ciFile, ciBefore, ciAfter)}
	digest := patchDigest(ci.patch())
	for _, verb := range []string{"apply-ci", "dismiss-ci"} {
		t.Run(verb, func(t *testing.T) {
			mem, svc := waitingRun(t, "TLDR:\n"+builderTLDR+"\n\nCOMMIT: ci: release (#4)\n\n"+longText)
			report := lastComment(mem, 4)
			end := strings.Index(report, fullEnd)
			if end < 0 {
				t.Fatalf("the report is not folded:\n%s", report)
			}
			if first, _, _ := strings.Cut(report, "\n"); !strings.Contains(first, "/ai apply-ci "+digest) {
				t.Errorf("the step with `/ai apply-ci %s` is not the first line: %q", digest, first)
			}
			if i := strings.Index(report, "### CI changes for you to apply"); i < end || strings.Index(report, cihandoff.ApplyLead) < end {
				t.Errorf("the CI section is not whole after Full report:\n%s", report)
			}
			blocks := cihandoff.Blocks(report)
			if len(blocks) != 1 || cihandoff.Digest(blocks[0].Patch) != digest {
				t.Fatalf("handoff blocks %+v", blocks)
			}
			work := svc.States.Work.(*fakeWork)
			mem.AddComment(4, "dev", "/ai "+verb+" "+digest)
			if _, err := svc.HandleIssue(context.Background(), 4); err != nil {
				t.Fatalf("HandleIssue: %v", err)
			}
			var edited string // the report, as the command rewrote it
			if verb == "apply-ci" {
				if len(work.applies) != 1 || work.applies[0].patch != ci.patch() ||
					work.applies[0].want[0] != (gitops.PathBlob{Path: ciFile, Blob: forge.BlobSHA(ciAfter)}) {
					t.Fatalf("applies = %+v", work.applies)
				}
				edited = findComment(t, mem, 4, "Applied in `"+commitSHA+"`")
			} else {
				if len(work.applies) != 0 {
					t.Fatalf("a dismissed patch was applied: %+v", work.applies)
				}
				edited = findComment(t, mem, 4, "ai-harness:ci-handoff")
			}
			if verb == "apply-ci" && strings.Contains(edited, cihandoff.ApplyLead) {
				t.Errorf("the apply paragraph stays after the apply:\n%s", edited)
			}
			detailsBalanced(t, nextactions.Strip(edited))
		})
	}
}

// findComment is the first comment of n that holds want.
func findComment(t *testing.T, mem *forge.Memory, n int64, want string) string {
	t.Helper()
	for _, c := range mem.Comments[n] {
		if strings.Contains(c, want) && strings.Contains(c, fullEnd) {
			return c
		}
	}
	t.Fatalf("no folded comment of #%d holds %q: %q", n, want, mem.Comments[n])
	return ""
}

// NFR-1: the engine's move note is visible text: a report under the threshold on its own, with a note
// that takes it over, is folded, and the note is never cut.
func TestTheMoveNoteCountsTowardTheThreshold(t *testing.T) {
	lead := "📝 **The `refiner` agent refined this ticket.**"
	full := "\n\n" + strings.Repeat("x", 1400)
	note := "\n\n🤖 **Moved by the engine** " + strings.Repeat("n", 200) + "\n<!-- ai-harness:auto-move event=x -->\n"
	tail := "\n<sub>footer</sub>\n\n<!-- ai-harness:run x -->"
	t.Run("under the threshold without the note", func(t *testing.T) {
		v := reportView{Lead: lead, TLDR: "t", Full: full, Tail: tail}
		if got := foldReport(v, reportLimit); got != lead+full+tail {
			t.Errorf("changed:\n%s", got)
		}
	})
	t.Run("over it with the note", func(t *testing.T) {
		v := reportView{Lead: lead, TLDR: "t", Full: full, Note: note, Tail: tail}
		got := foldReport(v, reportLimit)
		if !strings.Contains(got, fullReportOpen) || !strings.HasSuffix(got, fullEnd+"\n\n</details>\n"+note+tail) {
			t.Errorf("the report is folded, the note after Full report with the tail:\n%s", got)
		}
	})
	t.Run("a long note is not cut", func(t *testing.T) {
		v := reportView{Lead: lead, Full: "\n\n" + strings.Repeat("y", 70000), Note: note, Tail: tail}
		got := foldReport(v, reportLimit)
		if len(got) > reportLimit || !strings.HasSuffix(got, note+tail) {
			t.Errorf("len %d, the note and tail are kept whole", len(got))
		}
	})
}

// AC-8 (#609): the engine does not check the marks. A report over the threshold whose TLDR has a line
// with two marks and a line with none opens on that TLDR as written.
func TestAReportTLDRIsUsedWhateverItsMarks(t *testing.T) {
	marked := "✅ ⚠️ Did the work, with a risk.\nCheck the result."
	mem, _ := waitingRun(t, "TLDR:\n"+marked+"\n\nCOMMIT: ci: release (#4)\n\n"+longText)
	report := lastComment(mem, 4)
	if want := tldrBegin + "\n" + marked + "\n" + tldrEnd; !strings.Contains(report, want) {
		t.Errorf("the comment does not open on the TLDR as written:\n%s", report)
	}
}
