package forge_test

import (
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge/forgetest"
)

// The in-memory adapter keeps the same contract as the platform ones, so the domain's tests mean
// something.
func TestMemoryConformance(t *testing.T) {
	forgetest.Run(t, func(*testing.T) forgetest.Fixture {
		m := forge.NewMemory(forgetest.Scopes)
		m.Permissions[m.Bot] = forge.PermissionWrite
		fork := m.AddForkPullRequest(forge.PullRequest{Head: "forgetest-fork", Base: "main", Title: "from a fork", Author: "someone"}, "someone/fork")
		tagged := time.Date(2026, 12, 15, 9, 30, 0, 0, time.FixedZone("CET", 3600))
		m.SetTag("v0.1.0", tagged.Add(-time.Hour))
		m.SetTag("v0.2.0", tagged)
		return forgetest.Fixture{Forge: m, Login: m.Bot, Branch: memoryBranch(m), LineComment: memoryLineComment(m), Runs: memoryRuns(m), Rerun: 15, ForkPull: &fork,
			Tag: "v0.2.0", TagDate: tagged, Merge: m.MergePullRequest,
			Reopen: func(_ *testing.T, number int64) { m.SetOpen(number, true) }}
	})
}

// memoryRuns seeds a queued, a running, a successful, a failed and a cancelled run, and a queued, a
// running and an ended run of a second workflow. The failed one has
// a failed job with a failed step and a log, as a live failed run does, and shares its commit with
// the successful one.
func memoryRuns(m *forge.Memory) []forge.Run {
	const commit, other = "c0ffee0000000000000000000000000000000014", "beef000000000000000000000000000000000011"
	runs := []forge.Run{
		{ID: 11, Status: forge.RunQueued, Commit: other, Workflow: "ci.yaml"},
		{ID: 12, Status: forge.RunInProgress, Workflow: "ci.yaml"},
		{ID: 13, Status: forge.RunCompleted, Conclusion: forge.RunSuccess, Commit: commit, Workflow: "lint.yaml"},
		{ID: 14, Status: forge.RunCompleted, Conclusion: forge.RunFailure, Commit: commit, Workflow: "ci.yaml", URL: "https://git/o/r/actions/runs/14"},
		{ID: 15, Status: forge.RunCompleted, Conclusion: forge.RunCancelled, Workflow: "ci.yaml"},
		{ID: 16, Status: forge.RunQueued, Workflow: "agents.yaml"},
		{ID: 17, Status: forge.RunInProgress, Workflow: "agents.yaml"},
		{ID: 18, Status: forge.RunCompleted, Conclusion: forge.RunSuccess, Workflow: "agents.yaml"},
	}
	for _, r := range runs {
		m.SetRun(r)
	}
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	m.SetJobs(14, []forge.Job{
		{ID: 140, RunID: 14, Name: "build", Status: forge.RunCompleted, Conclusion: forge.RunSuccess},
		{ID: 141, RunID: 14, Name: "test", Status: forge.RunCompleted, Conclusion: forge.RunFailure, Started: at, Completed: at.Add(3 * time.Second), Steps: []forge.Step{
			{Number: 1, Name: "checkout", Status: forge.RunCompleted, Conclusion: forge.RunSuccess, Started: at, Completed: at.Add(time.Second)},
			{Number: 2, Name: "go test", Status: forge.RunCompleted, Conclusion: forge.RunFailure, Started: at.Add(2 * time.Second), Completed: at.Add(3 * time.Second)},
		}},
	})
	m.SetJobLog(141, "2026-12-01T10:00:02.1Z --- FAIL: TestX\n2026-12-01T10:00:03.0Z FAIL\n")
	return runs
}

// memoryBranch commits the branch's file as the live fixtures do.
func memoryBranch(m *forge.Memory) func(*testing.T, string) {
	return func(_ *testing.T, name string) {
		m.SetFile(name, forgetest.BranchFile(name), forgetest.BranchFileContent)
	}
}

// A forge whose threads take replies, like GitHub's, keeps the thread part of the contract too.
func TestMemoryConformanceWithThreadReplies(t *testing.T) {
	forgetest.Run(t, func(*testing.T) forgetest.Fixture {
		m := forge.NewMemory(forgetest.Scopes)
		m.ThreadReplies = true
		m.Permissions[m.Bot] = forge.PermissionWrite
		return forgetest.Fixture{Forge: m, Login: m.Bot, Branch: memoryBranch(m), LineComment: memoryLineComment(m)}
	})
}

// memoryLineComment adds a line comment by the bot.
func memoryLineComment(m *forge.Memory) func(*testing.T, int64, string, int, string) {
	return func(_ *testing.T, pull int64, path string, line int, body string) {
		m.AddLineComment(pull, forge.LineComment{Author: m.Bot, Body: body, Path: path, Line: line, DiffHunk: "@@ -0,0 +1 @@\n+" + forgetest.BranchFileContent})
	}
}

// A forge without boards keeps the rest of the contract; the boards check is skipped (G7).
func TestMemoryConformanceWithoutBoards(t *testing.T) {
	forgetest.Run(t, func(*testing.T) forgetest.Fixture {
		m := forge.NewMemory(forgetest.Scopes)
		m.NoBoards = true
		m.Permissions[m.Bot] = forge.PermissionWrite
		return forgetest.Fixture{Forge: m, Login: m.Bot, Branch: memoryBranch(m)}
	})
}
