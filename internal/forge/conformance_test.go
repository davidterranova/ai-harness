package forge_test

import (
	"testing"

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
		return forgetest.Fixture{Forge: m, Login: m.Bot, Branch: memoryBranch(m), LineComment: memoryLineComment(m), Runs: memoryRuns(m), ForkPull: &fork}
	})
}

// memoryRuns seeds a queued, a running, a successful, a failed and a cancelled run.
func memoryRuns(m *forge.Memory) []forge.Run {
	runs := []forge.Run{
		{ID: 11, Status: forge.RunQueued},
		{ID: 12, Status: forge.RunInProgress},
		{ID: 13, Status: forge.RunCompleted, Conclusion: forge.RunSuccess},
		{ID: 14, Status: forge.RunCompleted, Conclusion: forge.RunFailure},
		{ID: 15, Status: forge.RunCompleted, Conclusion: forge.RunCancelled},
	}
	for _, r := range runs {
		m.SetRun(r)
	}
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
