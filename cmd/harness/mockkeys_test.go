package main

import (
	"io"
	"log/slog"
	"slices"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/sandbox"
)

// The keys of the mock-up store stay with the engine: no agent process gets them, nor a command of
// the sandbox, a check or the render command among them.
func TestNoAgentOrCheckGetsTheMockStoreKeys(t *testing.T) {
	keys := []string{"HARNESS_MOCKS_ACCESS_KEY=k", "HARNESS_MOCKS_SECRET_KEY=s"}
	env := append([]string{"PATH=/bin"}, keys...)
	getenv := func(k string) string {
		return map[string]string{"CLAUDE_CODE_OAUTH_TOKEN": "sk-ant-oat01-a"}[k]
	}
	cli, ok := claudeRunner(agent.Claude{AuthMode: agent.AuthOAuthToken}, "", env, getenv, slog.New(slog.NewTextHandler(io.Discard, nil))).(*agent.ClaudeCLI)
	if !ok {
		t.Fatal("no Claude CLI runner")
	}
	for name, got := range map[string][]string{"the agent": cli.Env, "a sandboxed command": sandbox.FilterEnv(env, sandbox.NewPolicy(nil).Env)} {
		if !slices.Contains(got, "PATH=/bin") {
			t.Errorf("%s gets no PATH: %v", name, got)
		}
		for _, k := range keys {
			if slices.Contains(got, k) {
				t.Errorf("%s gets %s", name, k)
			}
		}
	}
}
