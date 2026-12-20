package main

import (
	"io"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/sandbox"
)

// AC-10, EC-6: an unsupported agent, an invalid effort and an unknown model are refused before the
// forge is opened or any run starts (no FORGE_* variable is set, so reaching the forge would fail
// with another error).
func TestEvalRefusesBadFlags(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"--agent", "architect"}, `--agent "architect" is not supported`},
		{[]string{}, "--agent is required"},
		{[]string{"--agent", "reviewer", "--effort", "huge"}, `effort "huge"`},
		// #403, FR-1: the refiner is supported, so the next flag is the one refused.
		{[]string{"--agent", "refiner", "--effort", "huge"}, `effort "huge"`},
		{[]string{"--agent", "reviewer", "--model", "nosuch", "--harness", "../../harness"}, "--model"},
		{[]string{"--agent", "reviewer", "--format", "xml"}, "--format"},
		{[]string{"--agent", "reviewer", "--tickets", "a,2"}, "--tickets"},
		{[]string{"--agent", "reviewer", "--max-usd", "-1"}, "--max-usd"},
	}
	for _, c := range cases {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			var out, errOut strings.Builder
			err := run(t.Context(), append([]string{"eval"}, c.args...), &out, &errOut, func(string) string { return "" })
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want %q", err, c.want)
			}
			if out.Len() != 0 {
				t.Errorf("printed a report: %s", out.String())
			}
		})
	}
}

// AC-22, NFR-1: runEval builds its runner with claudeRunner, whose environment holds no forge token.
// (That no token reaches the scratch directory is held by TestNoTokenReachesTheScratchDirectory in
// internal/eval, with the real Prepare.)
func TestEvalRunnerHasNoForgeToken(t *testing.T) {
	env := []string{"FORGE_TOKEN=secret-a", "GITEA_TOKEN=secret-b", "FORGE_APP_KEY=secret-c", "PATH=/bin"}
	vars := map[string]string{"CLAUDE_CODE_OAUTH_TOKEN": "sk-ant-oat01-a"}
	r, err := evalRunner(agent.Claude{AuthMode: agent.AuthOAuthToken}, "", env, func(k string) string { return vars[k] }, slog.New(slog.NewTextHandler(io.Discard, nil)), false, func() *jobSandbox { sb, _ := testSandbox(t); return sb }())
	if err != nil {
		t.Fatal(err)
	}
	cli, ok := r.(*agent.ClaudeCLI)
	if !ok {
		t.Fatalf("runner = %#v", r)
	}
	for _, kv := range cli.Env {
		if strings.Contains(kv, "secret-") {
			t.Errorf("the runner's environment holds %s", kv)
		}
	}
}

// A rejected Claude credential refuses the eval before any run, since every run would fail and count
// its estimate; a dry run, which runs no agent, goes on.
func TestEvalRunnerRefusesARejectedCredential(t *testing.T) {
	none := func(string) string { return "" }
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	claude := agent.Claude{AuthMode: agent.AuthOAuthToken}
	sb, _ := testSandbox(t)
	if _, err := evalRunner(claude, "", nil, none, log, false, sb); err == nil || !strings.Contains(err.Error(), "no run can start") {
		t.Errorf("err = %v, want a refusal", err)
	}
	if r, err := evalRunner(claude, "", nil, none, log, true, sb); err != nil || r == nil {
		t.Errorf("dry run: runner %v, err %v", r, err)
	}
}

// #448 TD-9, AC-16: a sandbox that cannot start refuses the eval before any run.
func TestEvalRunnerRefusesWithoutASandbox(t *testing.T) {
	vars := map[string]string{"CLAUDE_CODE_OAUTH_TOKEN": "sk-ant-oat01-a"}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sb := &jobSandbox{Err: &sandbox.Error{Cause: "agents need a Linux runner", Fix: "x"}}
	_, err := evalRunner(agent.Claude{AuthMode: agent.AuthOAuthToken}, "", nil, func(k string) string { return vars[k] }, log, false, sb)
	if err == nil || !strings.Contains(err.Error(), "agents need a Linux runner") {
		t.Errorf("err = %v, want the sandbox's cause", err)
	}
}
