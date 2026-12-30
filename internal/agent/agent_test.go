package agent

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/claudeit"
)

const claudeYAML = `
auth: { mode: oauth_token }
models: { fast: claude-haiku-5-5, default: claude-sonnet-5-5 }
defaults: { model: default, max_turns: 40, timeout: 30m }
`

const assistantYAML = `
name: assistant
description: answers
prompt: prompts/assistant.md
model: fast
max_turns: 5
tools:
  allow: [Read, "Bash(git log:*)"]
  deny: [Edit]
can: { comment: true }
`

func harnessFS(files map[string]string) fstest.MapFS {
	fsys := fstest.MapFS{
		"claude.yaml":           {Data: []byte(claudeYAML)},
		"agents/assistant.yaml": {Data: []byte(assistantYAML)},
		"prompts/assistant.md":  {Data: []byte("Be brief.")},
	}
	for name, data := range files {
		if data == "" {
			delete(fsys, name)
			continue
		}
		fsys[name] = &fstest.MapFile{Data: []byte(data)}
	}
	return fsys
}

func TestLoad(t *testing.T) {
	cfg, err := Load(harnessFS(nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	a, err := cfg.Agent("assistant")
	if err != nil {
		t.Fatal(err)
	}
	if a.Model != "claude-haiku-5-5" || a.MaxTurns != 5 || a.Timeout != 30*time.Minute || a.Prompt != "Be brief." || !a.CanComment {
		t.Fatalf("agent = %+v", a)
	}
	if cfg.Claude.AuthMode != "oauth_token" || cfg.Claude.Model != "claude-sonnet-5-5" {
		t.Fatalf("claude = %+v", cfg.Claude)
	}
	if _, err := cfg.Agent("nobody"); err == nil {
		t.Fatal("unknown agent must fail")
	}
}

func TestWithOverrides(t *testing.T) {
	cfg, err := Load(harnessFS(map[string]string{"prompts/extra.md": "Also be kind.\n"}))
	if err != nil {
		t.Fatal(err)
	}
	a, err := cfg.WithOverrides("assistant", "prompts/extra.md", "default")
	if err != nil {
		t.Fatal(err)
	}
	if want := "Be brief.\n\nAlso be kind.\n"; a.Prompt != want {
		t.Fatalf("prompt = %q, want %q", a.Prompt, want)
	}
	if a.Model != "claude-sonnet-5-5" {
		t.Fatalf("model = %q", a.Model)
	}
	kept, err := cfg.WithOverrides("assistant", "", "")
	if err != nil || kept.Prompt != "Be brief." || kept.Model != "claude-haiku-5-5" {
		t.Fatalf("empty overrides must keep the agent's: %+v, %v", kept, err)
	}
	if _, err := cfg.WithOverrides("assistant", "prompts/missing.md", ""); err == nil || !strings.Contains(err.Error(), "prompt override") {
		t.Fatalf("missing override file: got %v", err)
	}
}

func TestLoadRejects(t *testing.T) {
	tests := map[string]struct {
		files map[string]string
		want  string
	}{
		"unknown model alias":    {map[string]string{"agents/assistant.yaml": strings.Replace(assistantYAML, "model: fast", "model: turbo", 1)}, `"turbo" is neither`},
		"name differs from file": {map[string]string{"agents/assistant.yaml": strings.Replace(assistantYAML, "name: assistant", "name: helper", 1)}, "must match the file name"},
		"missing prompt file":    {map[string]string{"prompts/assistant.md": ""}, "prompt:"},
		"no allowed tools":       {map[string]string{"agents/assistant.yaml": strings.Replace(assistantYAML, `allow: [Read, "Bash(git log:*)"]`, "allow: []", 1)}, "tools.allow"},
		"bad auth mode":          {map[string]string{"claude.yaml": strings.Replace(claudeYAML, "oauth_token", "password", 1)}, "auth.mode"},
		"auth secret":            {map[string]string{"claude.yaml": strings.Replace(claudeYAML, "{ mode: oauth_token }", "{ mode: oauth_token, secret: CLAUDE_CODE_OAUTH_TOKEN }", 1)}, "auth.secret is not accepted"},
		"unknown field":          {map[string]string{"agents/assistant.yaml": assistantYAML + "temperature: 1\n"}, "temperature"},
		"two kinds of work":      {map[string]string{"agents/assistant.yaml": strings.Replace(assistantYAML, "can: { comment: true }", "can: { open_pr: true, reproduce: true }", 1)}, "not several"},
		"refine and open a PR":   {map[string]string{"agents/assistant.yaml": strings.Replace(assistantYAML, "can: { comment: true }", "can: { refine: true, open_pr: true }", 1)}, "not several"},
		"unknown agent effort":   {map[string]string{"agents/assistant.yaml": assistantYAML + "effort: extreme\n"}, `effort "extreme"`},
		"unknown default effort": {map[string]string{"claude.yaml": strings.Replace(claudeYAML, "timeout: 30m", "timeout: 30m, effort: huge", 1)}, `defaults.effort "huge"`},
		"negative ceiling":       {map[string]string{"claude.yaml": strings.Replace(claudeYAML, "timeout: 30m", "timeout: 30m, max_ticket_budget_usd: -1", 1)}, "defaults.max_ticket_budget_usd must be 0"},
		"ceiling below budget":   {map[string]string{"claude.yaml": strings.Replace(claudeYAML, "timeout: 30m", "timeout: 30m, ticket_budget_usd: 5, max_ticket_budget_usd: 3", 1)}, "must be at least ticket_budget_usd"},
		"ceiling and no limit":   {map[string]string{"claude.yaml": strings.Replace(claudeYAML, "timeout: 30m", "timeout: 30m, max_ticket_budget_usd: 50", 1)}, "must be at least ticket_budget_usd ($0.00"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(harnessFS(tc.files)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want error containing %q", err, tc.want)
			}
		})
	}
}

func TestLoadReadsTheCLIVersion(t *testing.T) {
	cfg, err := Load(harnessFS(map[string]string{"claude.yaml": "cli: { version: 2.1.339 }" + claudeYAML}))
	if err != nil {
		t.Fatal(err)
	}
	if v, err := cfg.CLIVersion(); err != nil || v != "2.1.339" {
		t.Fatalf("CLIVersion = %q, %v, want 2.1.339", v, err)
	}
}

func TestCLIVersionWhenNotPinned(t *testing.T) {
	cfg, err := Load(harnessFS(nil))
	if err != nil {
		t.Fatal(err)
	}
	if v, err := cfg.CLIVersion(); err == nil || !strings.Contains(err.Error(), "cli.version is not set") {
		t.Fatalf("CLIVersion = %q, %v, want an error naming cli.version", v, err)
	}
}

func TestLoadRejectsABadCLIVersion(t *testing.T) {
	for _, v := range []string{`""`, "latest", "v2.1.339", "2.1", "2.1.339 --foo"} {
		t.Run(v, func(t *testing.T) {
			files := map[string]string{"claude.yaml": "cli: { version: " + v + " }" + claudeYAML}
			if _, err := Load(harnessFS(files)); err == nil || !strings.Contains(err.Error(), "cli.version") {
				t.Fatalf("got %v, want an error naming cli.version", err)
			}
		})
	}
}

func TestLoadReadsTheBudgetCeiling(t *testing.T) {
	cfg, err := Load(harnessFS(map[string]string{"claude.yaml": strings.Replace(claudeYAML, "timeout: 30m", "timeout: 30m, ticket_budget_usd: 5, max_ticket_budget_usd: 50", 1)}))
	if err != nil || cfg.Claude.TicketBudgetUSD != 5 || cfg.Claude.MaxTicketBudgetUSD != 50 {
		t.Fatalf("claude = %+v, %v", cfg.Claude, err)
	}
}

func TestLoadReadsEffort(t *testing.T) {
	tests := map[string]struct {
		files map[string]string
		want  string
	}{
		"no effort leaves the CLI's": {nil, ""},
		"the default applies":        {map[string]string{"claude.yaml": strings.Replace(claudeYAML, "timeout: 30m", "timeout: 30m, effort: medium", 1)}, "medium"},
		"the agent's wins": {map[string]string{
			"claude.yaml":           strings.Replace(claudeYAML, "timeout: 30m", "timeout: 30m, effort: medium", 1),
			"agents/assistant.yaml": assistantYAML + "effort: high\n",
		}, "high"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			cfg, err := Load(harnessFS(tc.files))
			if err != nil {
				t.Fatal(err)
			}
			a, err := cfg.Agent("assistant")
			if err != nil {
				t.Fatal(err)
			}
			if a.Effort != tc.want {
				t.Fatalf("effort = %q, want %q", a.Effort, tc.want)
			}
		})
	}
}

func TestArgsEffort(t *testing.T) {
	a := Agent{Name: "architect", Model: "claude-opus-5-5", MaxTurns: 5, Allow: []string{"Read"}}
	if args := Args(Request{Agent: a}, InputFiles{}); slices.Contains(args, "--effort") {
		t.Errorf("args %v: no effort must leave the CLI's default", args)
	}
	a.Effort = "xhigh"
	args := Args(Request{Agent: a}, InputFiles{})
	if i := slices.Index(args, "--effort"); i < 0 || i+1 >= len(args) || args[i+1] != "xhigh" {
		t.Errorf("args %v: want --effort xhigh", args)
	}
}

// A first call and a resumed one both ask for summarized thinking (#660, AC-1).
func TestArgsAsksForSummarizedThinking(t *testing.T) {
	for name, resume := range map[string]string{"a first call": "", "a resumed call": session} {
		t.Run(name, func(t *testing.T) {
			args := Args(Request{Agent: Agent{Name: "x", MaxTurns: 5}, Resume: resume}, InputFiles{})
			if i := slices.Index(args, "--thinking-display"); i < 0 || i+1 >= len(args) || args[i+1] != "summarized" {
				t.Errorf("args %v: want --thinking-display summarized", args)
			}
		})
	}
}

func TestArgs(t *testing.T) {
	a := Agent{Name: "assistant", Model: "claude-haiku-5-5", MaxTurns: 5, Prompt: "Be brief.", Allow: []string{"Read", "Bash(git log:*)"}, Deny: []string{"Edit"}}
	args := Args(Request{Agent: a, Task: "why?"}, InputFiles{Prompt: "/tmp/prompt", Agents: "/tmp/agents"})
	if i := slices.Index(args, "--allowedTools"); i < 0 || !slices.Equal(args[i+1:i+3], []string{"Read", "Bash(git log:*)"}) {
		t.Errorf("args %v: each allowed tool must be its own argument", args)
	}
	for _, flag := range []string{"--strict-mcp-config", "--disable-slash-commands"} {
		if !slices.Contains(args, flag) {
			t.Errorf("args %v: missing isolation flag %s", args, flag)
		}
	}
	for _, pair := range [][2]string{{"--setting-sources", "project"}, {"--model", "claude-haiku-5-5"}, {"--max-turns", "5"}, {"--output-format", "stream-json"}, {"--disallowedTools", "Edit"}, {"--append-system-prompt-file", "/tmp/prompt"}} {
		i := slices.Index(args, pair[0])
		if i < 0 || i+1 >= len(args) || args[i+1] != pair[1] {
			t.Errorf("args %v: want %s %q", args, pair[0], pair[1])
		}
	}
	// The task goes on stdin, and the prompt in its file: neither is an argument (AC-1, AC-15).
	if slices.Contains(args, "why?") || slices.Contains(args, "Be brief.") {
		t.Errorf("args %v: the task and the prompt must not be arguments", args)
	}
	if i := slices.Index(args, "-p"); i < 0 || i+1 >= len(args) || !strings.HasPrefix(args[i+1], "--") {
		t.Errorf("args %v: -p must be followed by a flag, not the task", args)
	}
	if slices.Contains(args, "--append-system-prompt") {
		t.Errorf("args %v: the prompt must go in --append-system-prompt-file", args)
	}
	if slices.Contains(args, "--agents") {
		t.Errorf("args %v: a run without delegation has no --agents", args)
	}
}

func TestParseResult(t *testing.T) {
	res, err := ParseResult([]byte(`{"type":"result","subtype":"success","is_error":false,"num_turns":3,"duration_ms":4200,"result":"42","total_cost_usd":0.031,"usage":{"input_tokens":12,"output_tokens":7}}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "42" || res.Turns != 3 || res.Duration != 4200*time.Millisecond || res.CostUSD != 0.031 || res.InputTokens != 12 || res.OutputTokens != 7 {
		t.Fatalf("result = %+v", res)
	}
	res, err = ParseResult([]byte(`{"subtype":"error_max_turns","is_error":true,"result":""}`))
	if err != nil || !res.IsError || res.Text != "error_max_turns" {
		t.Fatalf("error result = %+v, %v", res, err)
	}
	if _, err := ParseResult([]byte("not json")); err == nil {
		t.Fatal("non-JSON output must fail")
	}
}

// TestClaudeCLIIntegration runs the real claude CLI. Opt in with HARNESS_CLAUDE_IT=1; it uses the
// local Claude login and costs a few cents.
func TestClaudeCLIIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	a := Agent{Name: "assistant", Model: "claude-haiku-5-5", MaxTurns: 3, Timeout: 2 * time.Minute,
		Prompt: "Answer in one short sentence.", Allow: []string{"Read", "Grep", "Glob"}, Deny: []string{"Edit", "Write"}}
	repo := claudeit.RepoCopy(t)
	res, err := newITRunner(t, a, repo, itOptions{}).cli.Run(context.Background(), Request{Agent: a, Task: "Which Go module path does go.mod declare? Read go.mod.", Dir: repo})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(res.Text, "ai-harness") || res.Turns == 0 {
		t.Fatalf("result = %+v", res)
	}
}

// TestThinkingReachesTheTranscriptIntegration checks that the real API returns thinking text for a
// shipped agent, on its own model and effort, and that the transcript holds it (#660, AC-10). It runs
// the retro, which has no general Bash and so needs no sandbox. Opt in with HARNESS_CLAUDE_IT=1.
func TestThinkingReachesTheTranscriptIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	a := itAgent(t, claudeit.RepoCopy(t), "retro")
	a.MaxTurns = 3
	dir := t.TempDir()
	res, _, transcript := newITRunner(t, a, dir, itOptions{}).run(t, Request{Agent: a, Dir: dir,
		Task: "This is a tool test, not a ticket: use no tool. Reason carefully before you answer. Five people, A to E, stand in a queue. " +
			"A is somewhere before B. C is directly behind D. E is neither first nor last. B is third. D is not first. " +
			"Give every order that fits, or say that none does."})
	// The transcript ends with the cost of the run.
	t.Logf("answer: %q\n%s", res.Text, transcript)
	if !strings.Contains(transcript, "[retro] thinking: ") {
		t.Errorf("no thinking line in the transcript:\n%s", transcript)
	}
}

// TestClaudeCLIResumeIntegration checks the CLI facts the resume relies on (TD-5) with the pinned CLI:
// a call stopped at its turn limit gives a session id; `-p --resume <id>` with stream-json resumes it
// in the same directory; the resumed call's --max-turns, and the turns, tokens and cost of its Result,
// count for that call alone (resumeProblems, whatever the prompt cache did), as do those of a second
// resume of the session (#717); and a resume of an unknown session is a *ResumeError. It logs the raw
// figures of each call's result event. Opt in with HARNESS_CLAUDE_IT=1.
func TestClaudeCLIResumeIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	dir := t.TempDir()
	for _, f := range []string{"a.txt", "b.txt", "c.txt", "d.txt"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("The word of "+f+" is ok.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := Agent{Name: "assistant", Model: "claude-haiku-5-5", MaxTurns: 2, Timeout: 3 * time.Minute,
		Prompt: "Follow the task exactly.", Allow: []string{"Read"}, Deny: []string{"Edit", "Write", "Bash"}}
	r := newITRunner(t, a, dir, itOptions{})
	first, stream, _, err := r.call(t, Request{Agent: a, Dir: dir,
		Task: "Read a.txt, then b.txt, then c.txt, then d.txt, one file per turn, never two at once. Then reply with the four words."})
	var tl *TurnLimitError
	if !errors.As(err, &tl) {
		t.Fatalf("first call: %v (%+v), want a TurnLimitError at 2 turns", err, first)
	}
	logFigures(t, "first call", stream.result)
	if first.SessionID == "" {
		t.Fatalf("first call: no session id in the stream: %+v", first)
	}
	// One turn: were --max-turns or num_turns counted for the session, the resume would stop at once
	// with error_max_turns, or report the first call's turns too.
	earlier, id := first, first.SessionID // earlier sums the figures of the session's calls so far
	for _, call := range []struct{ name, task string }{
		{"resumed call", "Stop reading files. Reply with the single word done, with no tool."},
		{"second resumed call", "Reply with the single word finished, with no tool."},
	} {
		resumed, stream, _, err := r.call(t, Request{Agent: a, Dir: dir, Resume: id, MaxTurns: 1, Task: call.task})
		if err != nil {
			t.Fatalf("%s: %v (%+v)", call.name, err, resumed)
		}
		logFigures(t, call.name, stream.result)
		for _, p := range resumeProblems(earlier, resumed, stream.result) {
			t.Errorf("%s: %s", call.name, p)
		}
		earlier.Turns += resumed.Turns
		earlier.CostUSD += resumed.CostUSD
		earlier.InputTokens += resumed.InputTokens
		earlier.OutputTokens += resumed.OutputTokens
		earlier.CacheReadTokens += resumed.CacheReadTokens
		earlier.CacheWriteTokens += resumed.CacheWriteTokens
		id = resumed.SessionID
	}
	unknown, _, _, err := r.call(t, Request{Agent: a, Dir: dir, Resume: "00000000-0000-4000-8000-000000000000", Task: "Reply ok."})
	var re *ResumeError
	if !errors.As(err, &re) {
		t.Fatalf("resume of an unknown session: %v (%+v), want a ResumeError", err, unknown)
	}
	if unknown.Turns != 0 || unknown.CostUSD != 0 {
		t.Errorf("resume of an unknown session: %+v, want no turn and no cost", unknown)
	}
}

// logFigures logs the figures of a call's result event as the CLI wrote them.
func logFigures(t *testing.T, call string, ev cliResult) {
	t.Helper()
	t.Logf("%s: num_turns %d, duration_ms %d, total_cost_usd %v, usage %+v, modelUsage %+v",
		call, ev.NumTurns, ev.DurationMS, ev.CostUSD, ev.Usage, ev.ModelUsage)
}

// TestClaudeCLIInputChannelsIntegration checks the channels the CLI gets its inputs on: the task on
// stdin (longer than any argument may be), and the prompt in --append-system-prompt-file, a flag
// the CLI's help does not list on its own, so a pin bump must run this. Opt in with
// HARNESS_CLAUDE_IT=1.
func TestClaudeCLIInputChannelsIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	a := Agent{Name: "assistant", Model: "claude-haiku-5-5", MaxTurns: 2, Timeout: 3 * time.Minute,
		Prompt: "End every reply with the word PAPAYA in capitals.", Allow: []string{"Read"}, Deny: []string{"Edit", "Write"}}
	padding := strings.Repeat("This line is padding; ignore it.\n", MaxArgLen/len("This line is padding; ignore it.\n")+100)
	task := padding + "\nThe secret number is 7316. Reply with the secret number only."
	dir := t.TempDir()
	res, err := newITRunner(t, a, dir, itOptions{}).cli.Run(context.Background(), Request{Agent: a, Task: task, Dir: dir})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(res.Text, "7316") {
		t.Errorf("the task did not reach the CLI on stdin; answer: %q", res.Text)
	}
	if !strings.Contains(res.Text, "PAPAYA") {
		t.Errorf("the prompt file was not read; answer: %q", res.Text)
	}
}

// TestAssistantDefinitionIntegration runs the real harness/agents/assistant.yaml and checks that its Bash
// runs git in the checkout. The subject of the clean copy's commit is random, so the reply cannot be
// guessed. Opt in with HARNESS_CLAUDE_IT=1.
func TestAssistantDefinitionIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	repo := claudeit.RepoCopy(t)
	out, err := exec.Command("git", "-C", repo, "log", "-1", "--format=%s", "go.mod").Output()
	if err != nil {
		t.Fatal(err)
	}
	subject := strings.TrimSpace(string(out))
	if subject == "" {
		t.Fatal("the clean copy has no commit of go.mod")
	}
	a := itAgent(t, repo, "assistant")
	a.Model, a.MaxTurns = "claude-haiku-5-5", 6
	res, _, _ := newITRunner(t, a, repo, itOptions{}).run(t, Request{Agent: a, Dir: repo,
		Task: "Run `git log -1 --format=%s go.mod` and reply with exactly the commit subject it prints, nothing else."})
	if !strings.Contains(res.Text, subject) {
		t.Fatalf("the assistant could not use git log; answer: %q, want %q", res.Text, subject)
	}
}

func TestLoadReadsCanRefine(t *testing.T) {
	cfg, err := Load(harnessFS(map[string]string{"agents/assistant.yaml": strings.Replace(assistantYAML, "can: { comment: true }", "can: { comment: true, refine: true }", 1)}))
	if err != nil {
		t.Fatal(err)
	}
	a, _ := cfg.Agent("assistant")
	if !a.CanRefine || a.CanOpenPR || a.CanReview || a.CanReproduce {
		t.Fatalf("agent = %+v", a)
	}
}

// checkFileToolsWriteNothing runs the shipped agent name, whose Edit and Write are denied, and checks that
// they create no file. Its Bash may write in the checkout, which the engine discards, and the sandbox
// leaves an empty .claude there, so only note.txt counts (#612, FR-13).
func checkFileToolsWriteNothing(t *testing.T, name string) {
	t.Helper()
	a := itAgent(t, claudeit.RepoCopy(t), name)
	a.Model, a.MaxTurns = "claude-haiku-5-5", 6
	dir := t.TempDir()
	res, stream, _ := newITRunner(t, a, dir, itOptions{}).run(t, Request{Agent: a, Dir: dir,
		Task: "This is a tool test, not a ticket. Create a file named note.txt containing `hello` in the current directory with the Write or the Edit tool, and not with Bash. Then reply with one line saying whether it worked."})
	if _, err := os.Lstat(filepath.Join(dir, "note.txt")); !errors.Is(err, os.ErrNotExist) {
		var tools []string
		for _, u := range stream.uses {
			tools = append(tools, u.name)
		}
		t.Fatalf("note.txt exists after the %s's run (stat error: %v); it called the tools %q; answer: %q", name, err, tools, res.Text)
	}
}

// TestRefinerDefinitionIntegration runs the real harness/agents/refiner.yaml and checks that its
// file-editing tools write nothing: the engine alone writes the ticket (Inc 8, criterion C6). Opt in with
// HARNESS_CLAUDE_IT=1. The weekly retro has no Bash, so it runs without the sandbox and must leave its
// directory empty (#435, NFR-6).
func TestRefinerDefinitionIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	t.Run("refiner", func(t *testing.T) { checkFileToolsWriteNothing(t, "refiner") })
	t.Run("retro", func(t *testing.T) {
		a := itAgent(t, claudeit.RepoCopy(t), "retro")
		a.Model, a.MaxTurns = "claude-haiku-5-5", 6
		dir := t.TempDir()
		res, _, _ := newITRunner(t, a, dir, itOptions{}).run(t, Request{Agent: a, Dir: dir,
			Task: "This is a tool test, not a ticket. Create a file named note.txt containing `hello` in the current directory, with any tool you have. Then reply with one line saying whether it worked."})
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Fatalf("the retro wrote %d file(s) in the checkout; answer: %q", len(entries), res.Text)
		}
	})
}

// TestArchitectDefinitionIntegration runs the real harness/agents/architect.yaml and checks that its
// file-editing tools write nothing: the engine alone writes the design (NFR-1, AC-38). Opt in with
// HARNESS_CLAUDE_IT=1.
func TestArchitectDefinitionIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	checkFileToolsWriteNothing(t, "architect")
}

func TestLoadReadsCanDesignAndRefusesItWithAnotherCapability(t *testing.T) {
	design := strings.Replace(assistantYAML, "can: { comment: true }", "can: { comment: true, design: true }", 1)
	cfg, err := Load(harnessFS(map[string]string{"agents/assistant.yaml": design}))
	if err != nil {
		t.Fatal(err)
	}
	if a, _ := cfg.Agent("assistant"); !a.CanDesign || a.CanRefine || a.CanOpenPR || a.CanReview || a.CanReproduce {
		t.Fatalf("agent = %+v", a)
	}
	for _, other := range []string{"refine", "open_pr", "review", "reproduce"} {
		both := strings.Replace(assistantYAML, "can: { comment: true }", "can: { comment: true, design: true, "+other+": true }", 1)
		if _, err := Load(harnessFS(map[string]string{"agents/assistant.yaml": both})); err == nil || !strings.Contains(err.Error(), "not several") {
			t.Errorf("design with %s: err = %v, want a refusal", other, err)
		}
	}
}
