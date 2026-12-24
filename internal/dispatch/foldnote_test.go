package dispatch

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// headVisible is the visible text of an unfolded report comment before its closing (the usage footer),
// which is what the threshold measures (NFR-1).
func headVisible(t *testing.T, comment string) int {
	t.Helper()
	c := nextactions.Strip(comment)
	at := strings.LastIndex(c, "\n<sub>")
	if at < 0 {
		t.Fatalf("the comment has no usage footer:\n%s", c)
	}
	return visibleLen(c[:at])
}

// checkNoteAfterFull checks a report the move note took over the threshold: it is folded, and the note
// sits after "Full report", with the tail.
func checkNoteAfterFull(t *testing.T, comment string) {
	t.Helper()
	c := nextactions.Strip(comment)
	end, note := strings.Index(c, fullEnd), strings.Index(c, "🤖 **Moved by the engine**")
	if !strings.Contains(c, fullReportOpen) || end < 0 {
		t.Fatalf("the report and its note are over the threshold, but the comment is not folded:\n%s", c)
	}
	if note < end {
		t.Errorf("the move note is not after Full report:\n%s", c)
	}
	detailsBalanced(t, c)
}

// NFR-1 (#602, review round 2): each builder that posts a move note passes it as reportView.Note, so the
// note counts toward the threshold. The report alone is calibrated just under the threshold on a run that
// makes no move; the same report with the engine's move note is folded.
func TestBuildersCountTheMoveNote(t *testing.T) {
	tests := map[string]struct {
		status string
		body   string
		report func(pad string) string
		lead   string
	}{
		"refiner, unchallenged": {status: "status/refinement", body: originalRequest, lead: "agent refined this ticket",
			report: func(pad string) string {
				return "SUMMARY: Settled the format " + pad + ".\nDESIGN: not needed — one package changes\nSIZE: small — one package\nTICKET:\n" + ticket("v1")
			}},
		"architect": {status: "status/architecture", body: verdictTicketBody(notNeededLine, "", false), lead: "agent designed this ticket",
			report: func(pad string) string {
				design := designOf("None: the change is local.", "- **FR-1** → TD-1", "- **O-1** One package.", "- **TD-1** Option **O-1**: one package.")
				return "SUMMARY: One package " + pad + ".\n\nDESIGN:\n" + design
			}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			run := func(level project.Autonomy, pad string) string {
				t.Helper()
				runner := &scriptRunner{replies: []agent.Result{{Text: tt.report(pad)}}}
				mem, svc := autoSetup(t, runner, "feature@10", tt.status, tt.body, level)
				if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
					t.Fatalf("run: %t %v", ran, err)
				}
				c := lastComment(mem, 5)
				if !strings.Contains(c, tt.lead) {
					t.Fatalf("the last comment is not the report:\n%s", c)
				}
				return c
			}
			// Calibrate: the same report without a move, padded to 20 characters under the threshold.
			pad := strings.Repeat("x", commentThreshold-20-headVisible(t, run(project.AutonomyStandard, "")))
			alone := run(project.AutonomyStandard, pad)
			if strings.Contains(alone, "🤖") || strings.Contains(alone, fullReportOpen) {
				t.Fatalf("without a move, the report must be unfolded and have no note:\n%s", alone)
			}
			if got := headVisible(t, alone); got > commentThreshold {
				t.Fatalf("the report alone has %d visible characters, over the threshold", got)
			}
			checkNoteAfterFull(t, run(project.AutonomyAuto, pad))
		})
	}
}

// NFR-1: fitChallengedReport counts the move note too: a challenged report under the threshold on its own
// is folded with a note that takes it over, the note after "Full report".
func TestChallengedReportCountsTheMoveNote(t *testing.T) {
	cr := &challengeRound{Outcome: ChallengeDone, Ran: true}
	marker := fmt.Sprintf(autoMoveFormat, workflow.EventAutoApproved, "refinement", "todo", 3, 1)
	note := "\n\n🤖 **Moved by the engine** " + strings.Repeat("n", 200) + "\n" + marker + "\n"
	mid, _ := cr.report(0, 0)
	report := "📝 **The `refiner` agent refined this ticket.**\n\n" + strings.Repeat("r", commentThreshold-150-visibleLen(mid))
	if visibleLen(report+mid) > commentThreshold {
		t.Fatalf("the report alone must be under the threshold: %d", visibleLen(report+mid))
	}
	if alone := fitChallengedReport(cr, report, "Did it.", "", "<sub>footer</sub>", "<!-- tag -->"); strings.Contains(alone, fullReportOpen) {
		t.Fatalf("without the note, the report must be unfolded:\n%s", alone)
	}
	out := fitChallengedReport(cr, report, "Did it.", note, "<sub>footer</sub>", "<!-- tag -->")
	checkNoteAfterFull(t, out)
	if !strings.HasSuffix(out, note+"\n<sub>footer</sub>\n\n<!-- tag -->") {
		t.Errorf("the note and the closing do not end the report:\n%s", out)
	}
}
