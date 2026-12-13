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
		return forgetest.Fixture{Forge: m, Login: m.Bot, Branch: memoryBranch(m)}
	})
}

// memoryBranch commits the branch's file as the live fixtures do.
func memoryBranch(m *forge.Memory) func(*testing.T, string) {
	return func(_ *testing.T, name string) {
		m.SetFile(name, forgetest.BranchFile(name), forgetest.BranchFileContent)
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
