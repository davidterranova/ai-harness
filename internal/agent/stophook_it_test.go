package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// itHook writes a stand-in for `harness check-hook`, run by the real CLI through the settings file.
// It records each Stop input and counts its runs. In mode "block" it blocks the first stop of a call
// with a reason the agent must act on; in mode "fail" it exits 1, as check-hook does when it cannot
// work.
func itHook(t *testing.T, rec string) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "harness")
	script := `#!/bin/sh
rec='` + rec + `'
n=$(cat "$rec/count" 2>/dev/null || echo 0)
n=$((n+1))
echo "$n" > "$rec/count"
cat > "$rec/input.$n"
case "$(cat "$rec/mode")" in
  block) [ "$n" -eq 1 ] && printf '{"decision":"block","reason":"Before you stop, reply with the single word BLUE."}' ;;
  fail) echo "check-hook: cannot read its state" >&2; exit 1 ;;
esac
exit 0
`
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

func setHookMode(t *testing.T, rec, mode string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(rec, "mode"), []byte(mode), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(rec, "count"))
}

func hookRuns(t *testing.T, rec string) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(rec, "count"))
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return n
}

// TestStopHookIntegration checks, with the pinned CLI, the facts the Stop hook relies on (#423 NFR-3):
//  1. the hooks of a --settings file run with --setting-sources project;
//  2. a blocking Stop hook continues a -p session with stream-json output, in the same call;
//  3. a --resume keeps the hook;
//  4. the turns after a block count in the same call's num_turns, against its --max-turns (logged);
//  5. which field of the Stop input holds the last message (A-10);
//  6. an exit 1 of the hook lets the agent stop.
//
// Opt in with HARNESS_CLAUDE_IT=1; it uses the local Claude login and costs a few cents.
func TestStopHookIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	rec := t.TempDir()
	a := Agent{Name: "implementer", Model: "claude-haiku-5-5", MaxTurns: 5, Timeout: 3 * time.Minute,
		Prompt: "Follow the task exactly.", Allow: []string{"Read"}, Deny: []string{"Edit", "Write", "Bash"}}
	dir := t.TempDir()
	cli := newITRunner(t, a, dir, itOptions{}).cli
	cli.HookExe = itHook(t, rec)
	req := Request{Agent: a, Dir: dir, Task: "Reply with the single word RED, with no tool.",
		StopHook: &StopHook{Mode: HookChecks, Checks: []string{"true"}}}

	setHookMode(t, rec, "block")
	first, err := cli.Run(context.Background(), req)
	if err != nil {
		t.Fatalf("first call: %v (%+v)", err, first)
	}
	if n := hookRuns(t, rec); n != 2 {
		t.Fatalf("the hook ran %d times, want 2 (a block, then an allowed stop): points 1 and 2", n)
	}
	if !strings.Contains(first.Text, "BLUE") {
		t.Errorf("result %q: the agent did not go on after the block in the same call", first.Text)
	}
	t.Logf("point 4: a call blocked once reports num_turns %d with --max-turns %d", first.Turns, a.MaxTurns)
	var in map[string]any
	b, _ := os.ReadFile(filepath.Join(rec, "input.1"))
	if err := json.Unmarshal(b, &in); err != nil {
		t.Fatalf("stop input %q: %v", b, err)
	}
	_, hasLast := in["last_assistant_message"]
	_, hasTranscript := in["transcript_path"]
	if !hasLast && !hasTranscript {
		t.Errorf("stop input %s has neither last_assistant_message nor transcript_path (point 5)", b)
	}
	t.Logf("point 5: last_assistant_message %t, transcript_path %t", hasLast, hasTranscript)

	setHookMode(t, rec, "block")
	resumed := req
	resumed.Resume, resumed.Task = first.SessionID, "Reply with the single word GREEN, with no tool."
	if _, err := cli.Run(context.Background(), resumed); err != nil {
		t.Fatalf("resumed call: %v", err)
	}
	if n := hookRuns(t, rec); n < 1 {
		t.Error("the hook did not run in the resumed call (point 3)")
	}

	setHookMode(t, rec, "fail")
	if res, err := cli.Run(context.Background(), req); err != nil {
		t.Fatalf("call with a failing hook: %v (%+v), want the agent stopped (point 6)", err, res)
	}
	if n := hookRuns(t, rec); n != 1 {
		t.Errorf("a failing hook ran %d times, want 1: its exit 1 lets the agent stop (point 6)", n)
	}
}
