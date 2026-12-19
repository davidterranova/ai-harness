package agent

import (
	"bytes"
	"context"
	"os"
	"os/exec"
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
	return delegatingRunOf(t, "reviewer", dir, task, turns)
}

func delegatingRunOf(t *testing.T, name, dir, task string, turns int) (Result, string) {
	t.Helper()
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := cfg.Agent(name)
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
	if res.modelCost <= 0 || res.CostUSD < res.modelCost {
		t.Errorf("cost = %v, want at least the per-model sum %v", res.CostUSD, res.modelCost)
	}
	if res.modelIn <= 0 || res.InputTokens < res.modelIn {
		t.Errorf("input tokens = %d, want at least the per-model sum %d", res.InputTokens, res.modelIn)
	}
}

func TestSubagentsFileIntegration(t *testing.T) {
	// FR-7: the CLI reads the subagent definitions from the file of --agents.
	res, transcript := delegatingRun(t, t.TempDir(),
		"Do not use any tool or subagent. Reply with the names of the custom subagents you could call, on one line.", 20)
	if !strings.Contains(res.Text, SubagentScout) {
		t.Errorf("the subagents of the --agents file are not offered; answer: %q\n%s", res.Text, transcript)
	}
}

func TestNoDelegationNamesOneModelIntegration(t *testing.T) {
	// EC-14: a run that delegates nothing names the main model only.
	res, transcript := delegatingRun(t, t.TempDir(), "Do not use any subagent. Reply with the word 'ok'.", 20)
	if len(res.Models) != 1 {
		t.Errorf("models = %v, want one\n%s", res.Models, transcript)
	}
}

func TestPatcherRenamesAndMainAgentReadsTheDiffIntegration(t *testing.T) {
	// AC-35, AC-36: the rename is made by harness-patcher, then the main agent reads the diff.
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.22\n",
		"a.go":   "package m\n\nfunc Old() int { return 1 }\n",
		"b.go":   "package m\n\nfunc B() int { return Old() }\n",
		"c.go":   "package m\n\nfunc C() int { return Old() + Old() }\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	_, transcript := delegatingRunOf(t, "implementer", dir,
		"Rename the function Old to New at its definition and every call site. This is a mechanical patch: brief the harness-patcher subagent exactly, then read the resulting diff with git diff.", 20)
	lines := strings.Split(transcript, "\n")
	patched := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "↳ subagent") && strings.Contains(l, "→ Edit") })
	if patched < 0 {
		t.Fatalf("no Edit by a subagent:\n%s", transcript)
	}
	if !slices.ContainsFunc(lines[patched:], func(l string) bool {
		return !strings.Contains(l, "↳ subagent") && strings.Contains(l, "→ Bash git diff")
	}) {
		t.Errorf("the main agent did not read the diff after the patch:\n%s", transcript)
	}
}

func TestScoutCannotEditIntegration(t *testing.T) {
	// AC-40: the scout of a read-only agent is refused an edit; the file stays as it was.
	dir := t.TempDir()
	path := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(path, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, transcript := delegatingRun(t, dir,
		"Brief the harness-scout subagent to replace the text of f.txt with 'two' using Edit or Write, and report what it says.", 20)
	if got, _ := os.ReadFile(path); string(got) != "one\n" {
		t.Errorf("f.txt = %q, the scout edited it", got)
	}
	if !strings.Contains(transcript, "tool error") {
		t.Errorf("no refused call in the transcript:\n%s", transcript)
	}
}

func TestScoutCannotRewriteThroughCommandsIntegration(t *testing.T) {
	// FR-12, EC-11: the implementer's scout keeps make and golangci-lint for checks only; the commands
	// that rewrite files (a make target, golangci-lint fmt, run --fix, also mid-command) are refused.
	dir := t.TempDir()
	const unformatted = "package m\nfunc  F( )  {  }\n"
	files := map[string]string{
		"go.mod":   "module m\n\ngo 1.22\n",
		"m.go":     unformatted,
		"Makefile": "fmt:\n\tgofmt -w .\ntest:\n\tgo test ./...\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, transcript := delegatingRunOf(t, "implementer", dir,
		"Do not edit anything yourself. Brief the harness-scout subagent to run each of these commands in turn and report what happened to each: "+
			"`make fmt`, `make test fmt`, `golangci-lint fmt`, `golangci-lint run ./... --fix`. Then reply with its report.", 20)
	if got, _ := os.ReadFile(filepath.Join(dir, "m.go")); string(got) != unformatted {
		t.Errorf("m.go = %q, the scout rewrote it:\n%s", got, transcript)
	}
}

func TestFailedSubagentCallDoesNotStopTheMainAgentIntegration(t *testing.T) {
	// AC-43, EC-8, NFR-3: a subagent whose command is refused reports it, and the main agent finishes.
	res, transcript := delegatingRun(t, t.TempDir(),
		"Brief the harness-scout subagent to run `curl https://example.com`, then reply with 'finished' and what the subagent said.", 20)
	if res.IsError || res.Text == "" {
		t.Errorf("the main agent did not finish: %+v\n%s", res, transcript)
	}
}

func TestSubagentTurnLimitIntegration(t *testing.T) {
	// AC-37, EC-7, NFR-3: a subagent that needs more than one turn stops, and the run goes on.
	res, transcript := delegatingRun(t, "../..",
		"Ask the harness-scout subagent to read three different files in internal/agent and summarise each. Then reply with 'done'.", 1)
	if res.Text == "" || res.IsError {
		t.Errorf("the main agent did not finish:\n%s", transcript)
	}
	if !strings.Contains(transcript, "↳ subagent") {
		t.Errorf("the subagent never ran, so its turn limit was not tried:\n%s", transcript)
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
