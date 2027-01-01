package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// AC-9, AC-10, AC-22, FR-9, NFR-1 of #822: `harness reconcile` reruns a cancelled CI only with a HARNESS_PAUSED
// that does not pause, and a refusal of the platform fails nothing.
func TestReconcileRerunsACancelledCI(t *testing.T) {
	tests := map[string]struct {
		paused  string
		refusal error
		asked   int
		label   bool
		waits   bool
		tells   string // what a comment holds, "" for no comment
	}{
		"false":                {paused: "false", asked: 1, waits: true, tells: "CI rerun by the engine"},
		"true":                 {paused: "true"},
		"absent":               {paused: "", label: true},
		"AC-10: no permission": {paused: "false", refusal: fmt.Errorf("HTTP 403: %w", forge.ErrForbidden), asked: 1, label: true, tells: "**Actions** permission"},
		"AC-10: no such API":   {paused: "false", refusal: fmt.Errorf("HTTP 404: %w", forge.ErrNotFound), asked: 1, label: true, tells: "the engine cannot rerun it"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			e := newBlockedEnv(t)
			e.eng.getenv = func(name string) string {
				if name == "HARNESS_PAUSED" {
					return tt.paused
				}
				return ""
			}
			e.ticket(4, "in-review", "reviewer")
			const branch = "ai/4-x"
			e.mem.SetFile("main", "README.md", "x")
			e.must(e.mem.CreateBranch(ctx, "main", branch, "feat: x", map[string]string{"x.go": "package x"}))
			_, err := e.mem.CreatePullRequest(ctx, forge.PullRequest{Head: branch, Base: "main", Body: "Closes #4"})
			e.must(err)
			head, err := e.mem.BranchHead(ctx, branch)
			e.must(err)
			at := time.Date(2026, 12, 20, 10, 42, 0, 0, time.UTC)
			e.mem.SetRun(forge.Run{ID: 900, Status: forge.RunCompleted, Conclusion: forge.RunCancelled, Commit: head, Workflow: "ci.yaml", URL: "https://git/runs/900"})
			e.mem.SetJobs(900, []forge.Job{{ID: 1, Name: "e2e", Status: forge.RunCompleted, Conclusion: forge.RunCancelled, Started: at, Completed: at}})
			e.mem.RerunErrs = map[int64]error{900: tt.refusal}

			e.reconcile() // fails the test on an error

			if len(e.mem.RerunAsked) != tt.asked {
				t.Errorf("asked %v, want %d\n%s", e.mem.RerunAsked, tt.asked, e.logs)
			}
			is, err := e.mem.GetIssue(ctx, 4)
			e.must(err)
			if is.HasLabel(nextactions.LabelNeedsYou) != tt.label {
				t.Errorf("labels = %v, want needs/you %t\n%s", is.Labels, tt.label, e.logs)
			}
			if _, step, _ := strings.Cut(is.Body, "**Expected next step:**\n\n"); strings.HasPrefix(step, "- Wait") != tt.waits {
				t.Errorf("starts with Wait: want %t:\n%s", tt.waits, step)
			}
			told := strings.Join(e.mem.Comments[4], "\n")
			if strings.Contains(told, "ai-harness:ci-rerun") != (tt.tells != "") || !strings.Contains(told, tt.tells) {
				t.Errorf("comments, want %q:\n%s", tt.tells, told)
			}
		})
	}
}
