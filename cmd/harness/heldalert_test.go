package main

import (
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// AC-10, EC-5, EC-6, NFR-1 of #824: `harness reconcile` alerts once on a ticket held for long, only with a
// HARNESS_PAUSED that does not pause.
func TestReconcileAlertsOnAHeldTicket(t *testing.T) {
	for paused, want := range map[string]int{"false": 1, "true": 0, "": 0} {
		t.Run("HARNESS_PAUSED="+paused, func(t *testing.T) {
			ctx := t.Context()
			e := newBlockedEnv(t)
			e.eng.getenv = func(name string) string {
				if name == "HARNESS_PAUSED" {
					return paused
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
			at := time.Now().Add(-3 * time.Hour)
			e.mem.SetRun(forge.Run{ID: 900, Status: forge.RunCompleted, Conclusion: "startup_failure", Commit: head, Workflow: "ci.yaml", URL: "https://git/runs/900"})
			e.mem.SetJobs(900, []forge.Job{{ID: 1, Name: "e2e", Status: forge.RunCompleted, Conclusion: "startup_failure", Started: at, Completed: at}})

			e.reconcile()
			e.reconcile()

			told := strings.Join(e.mem.Comments[4], "\n")
			if got := strings.Count(told, "ai-harness:held #4"); got != want {
				t.Errorf("%d alerts, want %d:\n%s\n%s", got, want, told, e.logs)
			}
		})
	}
}
