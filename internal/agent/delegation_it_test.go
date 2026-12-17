package agent

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// These tests run the real claude CLI (opt in with HARNESS_CLAUDE_IT=1, or `make test-claude-it`;
// they need a local Claude login and cost a few cents). They show what only the CLI can: a subagent
// is used, its turns are limited, subagents the harness did not define are refused, and the result's
// cost, tokens and models cover the whole run.

func delegatingRun(t *testing.T, dir, task string, turns int) (Result, string) {
	t.Helper()
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := cfg.Agent("reviewer")
	if err != nil {
		t.Fatal(err)
	}
	a.MaxTurns, a.Timeout, a.SubagentMaxTurns = 12, 5*time.Minute, turns
	var transcript bytes.Buffer
	req := Request{Agent: a, Dir: dir, Task: task, Delegation: cfg.Plan(a, false)}
	if !req.Delegation.On {
		t.Fatalf("delegation = %+v, want on", req.Delegation)
	}
	res, err := (&ClaudeCLI{Transcript: &transcript}).Run(context.Background(), req)
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, transcript.String())
	}
	return res, transcript.String()
}

func TestSubagentIntegration(t *testing.T) {
	res, transcript := delegatingRun(t, "../..",
		"Use the harness-scout subagent to find every file that mentions ParseResult, then list them in one line.", 20)
	// AC-34, AC-41, AC-42: the scout ran on a second model, and the result covers both.
	if !strings.Contains(transcript, "↳ subagent") {
		t.Errorf("no subagent step in the transcript:\n%s", transcript)
	}
	if len(res.Models) < 2 {
		t.Errorf("models = %v, want the main agent's and the scout's", res.Models)
	}
	if res.CostUSD <= 0 || res.InputTokens <= 0 {
		t.Errorf("result = %+v", res)
	}
}

func TestSubagentTurnLimitIntegration(t *testing.T) {
	// AC-37, EC-7, NFR-3: a subagent that needs more than one turn stops, and the run goes on.
	res, transcript := delegatingRun(t, "../..",
		"Ask the harness-scout subagent to read three different files in internal/agent and summarise each. Then reply with 'done'.", 1)
	if res.Text == "" {
		t.Errorf("the main agent did not finish:\n%s", transcript)
	}
}

func TestSubagentsOutsideTheHarnessAreRefusedIntegration(t *testing.T) {
	dir := t.TempDir()
	agents := filepath.Join(dir, ".claude", "agents")
	if err := os.MkdirAll(agents, 0o755); err != nil {
		t.Fatal(err)
	}
	def := "---\nname: repo-helper\ndescription: a subagent of the repository\n---\nSay hello.\n"
	if err := os.WriteFile(filepath.Join(agents, "repo-helper.md"), []byte(def), 0o644); err != nil {
		t.Fatal(err)
	}
	// AC-38, AC-39: the repository's subagent and a built-in one are refused.
	_, transcript := delegatingRun(t, dir,
		"Call the subagent repo-helper, then call the built-in general-purpose subagent, and report what happened to each call.", 20)
	if strings.Contains(transcript, "↳ subagent") {
		t.Errorf("a subagent other than the harness's ran:\n%s", transcript)
	}
	if !slices.ContainsFunc(strings.Split(transcript, "\n"), func(l string) bool { return strings.Contains(l, "tool error") }) {
		t.Errorf("no refused call in the transcript:\n%s", transcript)
	}
}
