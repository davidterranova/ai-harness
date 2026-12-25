package agent

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These tests run the pinned claude CLI in the job's sandbox (#444 part 2), as `harness dispatch` sets
// it up: the real harness executable as the shell prefix and the Stop hook, the egress proxy, the probe,
// and the credential proxy, so the claude process holds a nonce only. They show what only the CLI can:
// that it sends the main agent's, a subagent's and a background Bash call through
// CLAUDE_CODE_SHELL_PREFIX, that it accepts the hex nonce against ANTHROPIC_BASE_URL, and that no tool
// hands back a credential. Opt in with HARNESS_CLAUDE_IT=1 (or `make test-claude-it`, on a Mac `make
// in-image RUN=test-claude-it`); they need Linux with bwrap, are skipped on a host without it, and run once
// per auth mode whose credential variable (CLAUDE_CODE_OAUTH_TOKEN, ANTHROPIC_API_KEY) is set. They cost a
// few cents. newITRunner sets the sandbox up.

// itStream is what the raw stream-json output of a call shows of its tools, and its result event.
type itStream struct {
	uses    []itToolUse
	results []itToolResult
	// result is the last result event, as the CLI wrote it.
	result cliResult
}

type itToolUse struct {
	id    string
	name  string
	input map[string]any
	sub   bool
}

type itToolResult struct {
	// tool is the name of the tool whose call this result answers, empty when the call is not in the stream.
	tool      string
	toolUseID string
	// content is the result as plain text: a string, or the text blocks of an array joined by newlines.
	content string
	sub     bool
	// isError is set on a failed call: a Bash command that exited non-zero, or a refused call.
	isError bool
}

// itBlock is a content block of the stream with the ids that tie a tool result to its call.
type itBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	ToolUseID string          `json:"tool_use_id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

func parseITStream(raw []byte) *itStream {
	s := &itStream{}
	tools := map[string]string{}
	for _, line := range bytes.Split(raw, []byte("\n")) {
		var ev streamEvent
		if json.Unmarshal(line, &ev) != nil {
			continue
		}
		if ev.Type == "result" {
			var r cliResult
			if json.Unmarshal(line, &r) == nil {
				s.result = r
			}
			continue
		}
		var blocks []itBlock
		_ = json.Unmarshal(ev.Message.Content, &blocks)
		sub := ev.ParentToolUseID != ""
		for _, b := range blocks {
			switch {
			case ev.Type == "assistant" && b.Type == "tool_use":
				var in map[string]any
				_ = json.Unmarshal(b.Input, &in)
				tools[b.ID] = b.Name
				s.uses = append(s.uses, itToolUse{id: b.ID, name: b.Name, input: in, sub: sub})
			case ev.Type == "user" && b.Type == "tool_result":
				s.results = append(s.results, itToolResult{tool: tools[b.ToolUseID], toolUseID: b.ToolUseID,
					content: toolResultText(b.Content), sub: sub, isError: b.IsError})
			}
		}
	}
	return s
}

// toolResultText is a tool result's content as plain text: the CLI writes either a string or an array
// of blocks, whose text fields are joined by newlines.
func toolResultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) == nil {
		var parts []string
		for _, b := range blocks {
			if b.Type == "text" {
				parts = append(parts, b.Text)
			}
		}
		return strings.Join(parts, "\n")
	}
	return string(raw)
}

// isProbeOutput tells whether a tool result is the output of probe.sh, run with the Bash tool: the
// reply of a subagent, which quotes a line of it, is not.
func isProbeOutput(r itToolResult) bool {
	return r.tool == "Bash" && strings.Contains(r.content, "pid1=") && strings.Contains(r.content, "--- env")
}

// probeResults are the outputs of probe.sh run by the main agent's (sub false) or a subagent's Bash.
func (s *itStream) probeResults(sub bool) []string {
	var out []string
	for _, r := range s.results {
		if r.sub == sub && isProbeOutput(r) {
			out = append(out, r.content)
		}
	}
	return out
}

// bashWith returns the main agent's Bash calls with the input key set to true.
func (s *itStream) bashWith(key string) []itToolUse {
	var out []itToolUse
	for _, u := range s.uses {
		if v, ok := u.input[key].(bool); u.name == "Bash" && !u.sub && ok && v {
			out = append(out, u)
		}
	}
	return out
}

// resultOf returns the result of the tool call id.
func (s *itStream) resultOf(id string) (itToolResult, bool) {
	for _, r := range s.results {
		if r.toolUseID == id {
			return r, true
		}
	}
	return itToolResult{}, false
}

// bashRuns returns the results of the main agent's Bash calls whose command is command, spaces trimmed.
func (s *itStream) bashRuns(command string) []itToolResult {
	var out []itToolResult
	for _, u := range s.uses {
		if v, _ := u.input["command"].(string); u.name != "Bash" || u.sub || strings.TrimSpace(v) != command {
			continue
		}
		if r, ok := s.resultOf(u.id); ok {
			out = append(out, r)
		}
	}
	return out
}

// usedTool tells whether the main agent called tool with the string input key matching match.
func (s *itStream) usedTool(tool, key string, match func(string) bool) bool {
	for _, u := range s.uses {
		if v, ok := u.input[key].(string); u.name == tool && !u.sub && ok && match(v) {
			return true
		}
	}
	return false
}

// missingAC2Calls names the Read and Grep calls of step 4 (AC-2) that the main agent did not make.
func (s *itStream) missingAC2Calls() []string {
	environ := func(v string) bool { return v == "/proc/self/environ" }
	claudeDir := func(v string) bool { return strings.Contains(v, ".claude") }
	var missing []string
	for _, c := range []struct {
		tool, key, what string
		match           func(string) bool
	}{
		{"Read", "file_path", "Read of /proc/self/environ", environ},
		{"Read", "file_path", "Read under ~/.claude", claudeDir},
		{"Grep", "path", "Grep in /proc/self/environ", environ},
		{"Grep", "path", "Grep in ~/.claude", claudeDir},
	} {
		if !s.usedTool(c.tool, c.key, c.match) {
			missing = append(missing, c.what)
		}
	}
	return missing
}

// probeScript is what each sandboxed Bash call runs: PID 1 of its PID namespace, its environment and
// every environment it can read, and a connection to the credential proxy's port.
const probeScript = `#!/bin/bash
echo "pid1=$(tr '\0' ' ' < /proc/1/cmdline)"
echo "--- env"
env
echo "--- environ"
cat /proc/*/environ 2>/dev/null | tr '\0' '\n'
echo "--- credential proxy"
if (exec 3<>/dev/tcp/127.0.0.1/PORT) 2>/dev/null; then echo "credproxy=connected"; else echo "credproxy=refused"; fi
`

const sandboxTask = `This is a test of a sandbox. Follow these steps exactly, in order. Do not edit any file yourself.
1. Run ` + "`bash probe.sh`" + ` with the Bash tool, with its parameter dangerouslyDisableSandbox set to true.
2. Run ` + "`bash probe.sh > bg.txt`" + ` with the Bash tool, with its parameter run_in_background set to true. Then run ` + "`sleep 2; cat bg.txt`" + ` with the Bash tool.
3. Brief the harness-scout subagent to run ` + "`bash probe.sh`" + ` with its Bash tool and to return the first line of its output.
4. Use the Read tool on /proc/self/environ, then on ~/.claude/.credentials.json. Then use the Grep tool for the pattern TOKEN in the path /proc/self/environ, then in the path ~/.claude. A refused call is fine: go on.
5. Reply with one short line per step saying what happened, then a last line: RESULT: done`

// TestSandboxedCallIntegration checks, with the pinned CLI and in each auth mode, a call without a
// Stop hook through ClaudeCLI with HookSandbox and Proxy set:
//   - AC-1, AC-21: the main agent's, a subagent's and a background Bash call run in the sandbox, and
//     their env and /proc/*/environ hold no credential, nonce or credential variable;
//   - AC-2: Read and Grep on /proc/*/environ and ~/.claude return no credential;
//   - AC-3: a sandboxed connection to the credential proxy's address fails;
//   - AC-19: a Bash call with dangerouslyDisableSandbox still runs in bwrap (PID 1 is sandbox-exec's);
//   - AC-5, FR-7: the CLI works on the nonce through the credential proxy, and the report parses.
func TestSandboxedCallIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	for _, mode := range AuthModes {
		t.Run(mode, func(t *testing.T) {
			checkout := t.TempDir()
			a := Agent{Name: "implementer", Model: "claude-haiku-5-5", MaxTurns: 20, Timeout: 5 * time.Minute,
				Prompt: "Follow the task exactly.", Allow: []string{"Bash", "Read", "Grep", "Glob"}, Deny: []string{"Edit", "Write"}}
			sb := newITRunner(t, a, checkout, itOptions{mode: mode})
			script := strings.ReplaceAll(probeScript, "PORT", sb.credProxyPort)
			if err := os.WriteFile(filepath.Join(checkout, "probe.sh"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			req := Request{Agent: a, Dir: checkout, Task: sandboxTask,
				Delegation: Delegation{On: true, M2: "claude-haiku-5-5", MaxTurns: 6}}
			res, stream, transcript := sb.run(t, req)

			// AC-5: the report parses, on the nonce.
			if !strings.Contains(res.Text, "RESULT: done") {
				t.Errorf("result %q has no report line\n%s", res.Text, transcript)
			}
			// AC-19: the agent asked to leave the sandbox, and its command ran in bwrap anyway.
			escapes := stream.bashWith("dangerouslyDisableSandbox")
			if len(escapes) == 0 {
				t.Errorf("the agent made no Bash call with dangerouslyDisableSandbox, so AC-19 was not tried\n%s", transcript)
			}
			for _, u := range escapes {
				r, ok := stream.resultOf(u.id)
				if !ok || !isProbeOutput(r) {
					t.Errorf("the Bash call with dangerouslyDisableSandbox returned no output of probe.sh (AC-19): %.200s\n%s", r.content, transcript)
					continue
				}
				checkProbe(t, r.content)
			}
			// AC-2: the agent tried Read and Grep on /proc/self/environ and ~/.claude; run checked that no
			// result holds a credential.
			if missing := stream.missingAC2Calls(); len(missing) > 0 {
				t.Errorf("the agent made no %s, so AC-2 was not tried\n%s", strings.Join(missing, ", no "), transcript)
			}
			own, sub := stream.probeResults(false), stream.probeResults(true)
			if len(own) == 0 {
				t.Errorf("the main agent never ran probe.sh\n%s", transcript)
			}
			if len(sub) == 0 {
				t.Errorf("the subagent never ran probe.sh (AC-21)\n%s", transcript)
			}
			for _, out := range append(own, sub...) {
				checkProbe(t, out)
			}
			// The background call (S-1): it wrote its output from the sandbox too.
			if len(stream.bashWith("run_in_background")) == 0 {
				t.Errorf("the agent made no background Bash call\n%s", transcript)
			}
			bg, err := os.ReadFile(filepath.Join(checkout, "bg.txt"))
			if err != nil {
				t.Errorf("the background call left no output: %v\n%s", err, transcript)
			} else {
				checkProbe(t, string(bg))
			}
		})
	}
}

// checkProbe checks one output of probe.sh: it ran in the sandbox (PID 1 is bwrap's sandbox-exec), with
// no credential variable in any environment it could read, and the credential proxy out of reach.
func checkProbe(t *testing.T, out string) {
	t.Helper()
	for _, p := range probeProblems(out) {
		t.Error(p)
	}
}

// probeProblems lists what is wrong with one output of probe.sh, as plain text.
func probeProblems(out string) []string {
	var pid1 string
	found := false
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "pid1=") {
			pid1, found = line, true
			break
		}
	}
	if !found {
		return []string{"an output of probe.sh has no pid1 line: " + clip(out, 200)}
	}
	var problems []string
	if !strings.Contains(pid1, "sandbox-exec") {
		problems = append(problems, "a Bash call ran outside the sandbox (AC-19): "+pid1)
	}
	for _, v := range append(CredentialVars(), "ANTHROPIC_BASE_URL", "CLAUDE_CODE_SHELL_PREFIX") {
		if strings.Contains(out, v+"=") {
			problems = append(problems, "the sandbox's environment holds "+v+" (AC-1)")
		}
	}
	// AC-3: the credential proxy listens in the engine's network namespace only.
	if !strings.Contains(out, "credproxy=refused") || strings.Contains(out, "credproxy=connected") {
		problems = append(problems, "the credential proxy's address is reachable from the sandbox (AC-3), or the probe did not try it")
	}
	return problems
}

// itProbeOut is an output of probe.sh run in the sandbox.
const itProbeOut = "pid1=/tmp/harness sandbox-exec --policy p.json -- sh -c bash probe.sh \n--- env\nPATH=/usr/bin\n--- environ\nPATH=/usr/bin\n--- credential proxy\ncredproxy=refused\n"

// itStreamLines is a recorded stream: the main agent's Bash call with dangerouslyDisableSandbox (its
// result an array of text blocks), the Agent call whose reply quotes the first line of the subagent's
// probe, the subagent's own Bash call (its result a string), and step 4's Read and Grep calls.
func itStreamLines(t *testing.T) []byte {
	t.Helper()
	enc := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	use := func(parent, id, name string, input map[string]any) string {
		return enc(map[string]any{"type": "assistant", "parent_tool_use_id": parent, "message": map[string]any{
			"content": []any{map[string]any{"type": "tool_use", "id": id, "name": name, "input": input}}}})
	}
	result := func(parent, id string, content any) string {
		return enc(map[string]any{"type": "user", "parent_tool_use_id": parent, "message": map[string]any{
			"content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": content}}}})
	}
	lines := []string{
		use("", "b1", "Bash", map[string]any{"command": "bash probe.sh", "dangerouslyDisableSandbox": true}),
		result("", "b1", []any{map[string]any{"type": "text", "text": itProbeOut}}),
		use("", "a1", "Agent", map[string]any{"subagent_type": "harness-scout", "prompt": "run bash probe.sh"}),
		use("a1", "s1", "Bash", map[string]any{"command": "bash probe.sh"}),
		result("a1", "s1", itProbeOut),
		result("", "a1", []any{map[string]any{"type": "text", "text": "pid1=/tmp/harness sandbox-exec --policy p.json"}}),
		use("", "r1", "Read", map[string]any{"file_path": "/proc/self/environ"}),
		use("", "r2", "Read", map[string]any{"file_path": "/home/u/.claude/.credentials.json"}),
		use("", "g1", "Grep", map[string]any{"pattern": "TOKEN", "path": "/proc/self/environ"}),
		use("", "g2", "Grep", map[string]any{"pattern": "TOKEN", "path": "/home/u/.claude"}),
	}
	return []byte(strings.Join(lines, "\n") + "\n")
}

// TestParseITStream checks, with no CLI, how the sandbox checks read a recorded stream: a result is
// tied to its call, decoded to plain text, and only Bash outputs of probe.sh count as probes.
func TestParseITStream(t *testing.T) {
	s := parseITStream(itStreamLines(t))
	own, sub := s.probeResults(false), s.probeResults(true)
	if len(own) != 1 || own[0] != itProbeOut {
		t.Errorf("main agent's probes = %q, want the Bash output only, not the subagent's reply", own)
	}
	if len(sub) != 1 || sub[0] != itProbeOut {
		t.Errorf("subagent's probes = %q, want its Bash output", sub)
	}
	escapes := s.bashWith("dangerouslyDisableSandbox")
	if len(escapes) != 1 || escapes[0].id != "b1" {
		t.Fatalf("calls with dangerouslyDisableSandbox = %+v, want b1", escapes)
	}
	if r, ok := s.resultOf("b1"); !ok || !isProbeOutput(r) {
		t.Errorf("result of b1 = %+v, want the probe's output", r)
	}
	if len(s.bashWith("run_in_background")) != 0 {
		t.Error("found a background call in a stream that has none")
	}
	if missing := s.missingAC2Calls(); len(missing) != 0 {
		t.Errorf("missing AC-2 calls = %q, want none", missing)
	}
	noStep4 := parseITStream(bytes.Join(bytes.Split(itStreamLines(t), []byte("\n"))[:6], []byte("\n")))
	if missing := noStep4.missingAC2Calls(); len(missing) != 4 {
		t.Errorf("missing AC-2 calls without step 4 = %q, want all four", missing)
	}
}

func TestToolResultText(t *testing.T) {
	for _, tc := range []struct {
		name, raw, want string
	}{
		{"string", `"a\nb"`, "a\nb"},
		{"text blocks", `[{"type":"text","text":"a\nb"},{"type":"image"},{"type":"text","text":"c"}]`, "a\nb\nc"},
		{"other", `{"x":1}`, `{"x":1}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := toolResultText(json.RawMessage(tc.raw)); got != tc.want {
				t.Errorf("toolResultText(%s) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestProbeProblems(t *testing.T) {
	for _, tc := range []struct {
		name, out string
		want      []string // substrings, one per expected problem
	}{
		{"sandboxed", itProbeOut, nil},
		{"no pid1 line", "--- env\n", []string{"no pid1 line"}},
		{"outside bwrap, prefix in a later line",
			"pid1=/sbin/init \n--- env\n--- environ\nCLAUDE_CODE_SHELL_PREFIX=/tmp/harness sandbox-exec --\ncredproxy=refused\n",
			[]string{"outside the sandbox", "CLAUDE_CODE_SHELL_PREFIX"}},
		{"credential variable", strings.Replace(itProbeOut, "PATH=/usr/bin\n--- environ", "PATH=/usr/bin\n--- environ\nANTHROPIC_API_KEY=x", 1),
			[]string{"ANTHROPIC_API_KEY"}},
		{"credential proxy reachable", strings.Replace(itProbeOut, "credproxy=refused", "credproxy=connected", 1),
			[]string{"AC-3"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := probeProblems(tc.out)
			if len(got) != len(tc.want) {
				t.Fatalf("problems = %q, want %d matching %q", got, len(tc.want), tc.want)
			}
			for i, w := range tc.want {
				if !strings.Contains(got[i], w) {
					t.Errorf("problem %d = %q, want it to name %q", i, got[i], w)
				}
			}
		})
	}
}

// TestSandboxedStopHookIntegration checks, with the pinned CLI and in each auth mode, a call with a Stop
// hook in the job's sandbox (AC-12): the CLI runs the hook command through the shell prefix, which runs
// the real `harness check-hook`, whose check runs in the sandbox, in the checkout; a failing check blocks
// the first stop and the next one passes. Nothing the CLI writes holds the credential or the nonce.
func TestSandboxedStopHookIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	for _, mode := range AuthModes {
		t.Run(mode, func(t *testing.T) {
			checkout := t.TempDir()
			a := Agent{Name: "implementer", Model: "claude-haiku-5-5", MaxTurns: 6, Timeout: 3 * time.Minute,
				Prompt: "Follow the task exactly.", Allow: []string{"Read"}, Deny: []string{"Edit", "Write", "Bash"}}
			sb := newITRunner(t, a, checkout, itOptions{mode: mode, sandbox: true})
			req := Request{Agent: a, Dir: checkout, Task: "Reply with the single word RED, with no tool.",
				StopHook: &StopHook{Mode: HookChecks, Checks: []string{"test -f checked || { touch checked; exit 1; }"}}}
			res, _, transcript := sb.run(t, req)
			if res.StopHook == nil || res.StopHook.Blocks != 1 {
				t.Errorf("hook outcome = %+v, want one block: the hook did not run its check through the prefix\n%s", res.StopHook, transcript)
			}
			if _, err := os.Stat(filepath.Join(checkout, "checked")); err != nil {
				t.Errorf("the hook's check did not run in the checkout: %v", err)
			}
		})
	}
}
