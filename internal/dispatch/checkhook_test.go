package dispatch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// exitCode is a command's exit, as os/exec reports it.
type exitCode int

func (e exitCode) Error() string { return fmt.Sprintf("exit status %d", int(e)) }
func (e exitCode) ExitCode() int { return int(e) }

// hookRunner is a fake check runner: each command gets its outcome; one named stopAt ends the hook's
// context (cancel) while it runs, as the call's end or the job deadline would.
type stopCheckRunner struct {
	outcomes map[string]error
	stopAt   string
	cancel   context.CancelFunc
	ran      []string
}

func (r *stopCheckRunner) run(ctx context.Context, dir, command string) (string, error) {
	r.ran = append(r.ran, command)
	if command == r.stopAt {
		r.cancel()
		<-ctx.Done()
		return "killed", errors.New("signal: killed")
	}
	if err := r.outcomes[command]; err != nil {
		return "output of " + command, err
	}
	return "output of " + command, nil
}

// sameFiles is the tree hash of a checkout that nothing changes.
func sameFiles(context.Context) (string, error) { return "tree", nil }

func lastMsg(s string) []byte {
	b, _ := json.Marshal(map[string]any{"hook_event_name": "Stop", "last_assistant_message": s})
	return b
}

// #423 FR-5 to FR-9, FR-12, AC-1, AC-3, AC-5 to AC-8: what the hook decides at a stop.
func TestCheckHook(t *testing.T) {
	now := time.Now() // the hook's context ends at the call's end, on the real clock
	report := "COMMIT: fix: x\n\nTEST: `go test ./x -run TestX`"
	tests := []struct {
		name     string
		mode     string
		checks   []string
		input    []byte
		blocks   int
		callEnd  time.Time
		outcomes map[string]error
		stopAt   string
		block    bool
		reason   []string
		ran      []string
		label    string
	}{
		{name: "AC-1: a failing check blocks with its name and output", mode: agent.HookChecks,
			checks: []string{"go build ./...", "go vet ./...", "go test ./..."}, input: lastMsg("COMMIT: x"),
			outcomes: map[string]error{"go vet ./...": exitCode(1)}, block: true,
			reason: []string{"The project check `go vet ./...` failed", "output of go vet ./...", "exit status 1"},
			ran:    []string{"go build ./...", "go vet ./...", "go vet ./..."}, label: "check `go vet ./...` failed"},
		{name: "every check passes", mode: agent.HookChecks, checks: []string{"a", "b"}, input: lastMsg("COMMIT: x"),
			ran: []string{"a", "b"}},
		{name: "AC-3: two blocks already, nothing runs", mode: agent.HookChecks, checks: []string{"a"}, input: lastMsg("COMMIT: x"),
			blocks: 2, outcomes: map[string]error{"a": exitCode(1)}},
		{name: "AC-8: a question runs nothing", mode: agent.HookChecks, checks: []string{"a"},
			input: lastMsg("I found two ways.\n\nNEEDS_INPUT: which one?"), outcomes: map[string]error{"a": exitCode(1)}},
		{name: "FR-12: past the call's end less a minute, nothing runs", mode: agent.HookChecks, checks: []string{"a"},
			input: lastMsg("COMMIT: x"), callEnd: now.Add(59 * time.Second), outcomes: map[string]error{"a": exitCode(1)}},
		{name: "FR-12, EC-5, EC-6: a check stopped by the call's end or the deadline is allowed", mode: agent.HookChecks,
			checks: []string{"a", "b"}, input: lastMsg("COMMIT: x"), stopAt: "a", ran: []string{"a"}},
		{name: "AC-7: the test ran and fails", mode: agent.HookTest, input: lastMsg(report),
			outcomes: map[string]error{"go test ./x -run TestX": exitCode(1)}, ran: []string{"go test ./x -run TestX"}},
		{name: "AC-5: the test passes", mode: agent.HookTest, input: lastMsg(report), block: true,
			reason: []string{"The test command `go test ./x -run TestX` passes", "output of go test"},
			ran:    []string{"go test ./x -run TestX"}, label: "test `go test ./x -run TestX` passes"},
		{name: "AC-6: no TEST: line", mode: agent.HookTest, input: lastMsg("COMMIT: fix: x"), block: true,
			reason: []string{"Your report has no `TEST:` line"}, label: "no `TEST:` line"},
		{name: "AC-6: the test command is not found", mode: agent.HookTest, input: lastMsg(report),
			outcomes: map[string]error{"go test ./x -run TestX": exitCode(127)}, block: true,
			reason: []string{"did not run (exit status 127)", "output of go test"},
			ran:    []string{"go test ./x -run TestX"}, label: "test `go test ./x -run TestX` did not run"},
		{name: "a test stopped by the deadline is allowed", mode: agent.HookTest, input: lastMsg(report),
			stopAt: "go test ./x -run TestX", ran: []string{"go test ./x -run TestX"}},
		{name: "a question in test mode runs nothing", mode: agent.HookTest, input: lastMsg("NEEDS_INPUT: which bug?")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			state := filepath.Join(dir, "state.json")
			if err := agent.WriteHookState(state, agent.HookOutcome{Blocks: tt.blocks}); err != nil {
				t.Fatal(err)
			}
			callEnd := tt.callEnd
			if callEnd.IsZero() {
				callEnd = now.Add(30 * time.Minute)
			}
			cfg := agent.HookConfig{V: 1, Mode: tt.mode, Checks: tt.checks, Dir: dir, CallEnd: callEnd, State: state}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r := &stopCheckRunner{outcomes: tt.outcomes, stopAt: tt.stopAt, cancel: cancel}
			d, err := CheckHook(ctx, cfg, tt.input, r.run, sameFiles, func() time.Time { return now })
			if err != nil {
				t.Fatal(err)
			}
			if d.Block != tt.block {
				t.Fatalf("block = %t, want %t (reason %q)", d.Block, tt.block, d.Reason)
			}
			for _, want := range tt.reason {
				if !strings.Contains(d.Reason, want) {
					t.Errorf("reason misses %q:\n%s", want, d.Reason)
				}
			}
			if !slices.Equal(r.ran, tt.ran) {
				t.Errorf("ran %q, want %q", r.ran, tt.ran)
			}
			st, err := agent.ReadHookState(state)
			if err != nil {
				t.Fatal(err)
			}
			wantBlocks, wantReasons := tt.blocks, []string{}
			if tt.block {
				wantBlocks, wantReasons = tt.blocks+1, []string{tt.label}
			}
			if st.Blocks != wantBlocks || !slices.Equal(st.Reasons, wantReasons) {
				t.Errorf("state = %+v, want %d blocks, reasons %q", st, wantBlocks, wantReasons)
			}
		})
	}
}

// #423 FR-6, A-14: the block reason keeps the last 4,000 characters of the check's output.
func TestCheckHookKeepsTheEndOfTheOutput(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state.json")
	if err := agent.WriteHookState(state, agent.HookOutcome{}); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("a", 5000) + "THE END"
	run := func(context.Context, string, string) (string, error) { return long, exitCode(1) }
	cfg := agent.HookConfig{V: 1, Mode: agent.HookChecks, Checks: []string{"make lint"}, Dir: dir, State: state}
	d, err := CheckHook(context.Background(), cfg, lastMsg("COMMIT: x"), run, sameFiles, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Block || d.Reason != FixTask("make lint", long+"\n"+exitCode(1).Error()) || strings.Contains(d.Reason, strings.Repeat("a", 4001)) {
		t.Errorf("reason = %q", d.Reason)
	}
}

// #423 A-10: without a last-message field, the hook reads the last assistant text of the transcript.
func TestCheckHookReadsTheTranscript(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state.json")
	if err := agent.WriteHookState(state, agent.HookOutcome{}); err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(dir, "session.jsonl")
	lines := strings.Join([]string{
		`{"type":"user","message":{"content":"NEEDS_INPUT: not the agent's"}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Working on it."}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash"}]}}`,
		`not json`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"I found two ways."},{"type":"text","text":"NEEDS_INPUT: which one?"}]}}`,
	}, "\n")
	if err := os.WriteFile(transcript, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	input, _ := json.Marshal(map[string]string{"transcript_path": transcript})
	var ran int
	run := func(context.Context, string, string) (string, error) { ran++; return "", exitCode(1) }
	cfg := agent.HookConfig{V: 1, Mode: agent.HookChecks, Checks: []string{"a"}, Dir: dir, State: state}
	d, err := CheckHook(context.Background(), cfg, input, run, sameFiles, time.Now)
	if err != nil || d.Block || ran != 0 {
		t.Errorf("decision %+v, err %v, %d runs; want an allowed question that runs nothing", d, err, ran)
	}
}

// #423 FR-14, AC-13: when the hook cannot do its work, it says why and runs nothing; the caller allows.
func TestCheckHookErrors(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "state.json")
	if err := agent.WriteHookState(good, agent.HookOutcome{}); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		state string
		input []byte
		want  string
	}{
		{"an unreadable state", filepath.Join(dir, "missing.json"), lastMsg("x"), "read the hook state"},
		{"a state that is not JSON", bad, lastMsg("x"), "parse the hook state"},
		{"an input that is not JSON", good, []byte("nope"), "parse the stop hook's input"},
		{"an input with no message and no transcript", good, []byte(`{"hook_event_name":"Stop"}`), "neither the last message nor a transcript"},
		{"a transcript that is gone", good, []byte(`{"transcript_path":"/nonexistent/t.jsonl"}`), "read the transcript"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var ran int
			run := func(context.Context, string, string) (string, error) { ran++; return "", exitCode(1) }
			cfg := agent.HookConfig{V: 1, Mode: agent.HookChecks, Checks: []string{"a"}, Dir: dir, State: tt.state}
			_, err := CheckHook(context.Background(), cfg, tt.input, run, sameFiles, time.Now)
			if err == nil || !strings.Contains(err.Error(), tt.want) || ran != 0 {
				t.Errorf("err = %v, %d runs; want %q and no run", err, ran, tt.want)
			}
		})
	}
}

// #423 NFR-5, AC-19, AC-2: a call with a hook logs its blocks once; the engine still runs its checks
// after it (NFR-2), and a passing backstop starts no resume.
func TestAStopHookOutcomeIsLogged(t *testing.T) {
	ctx := context.Background()
	res := agent.Result{Text: implementerReport, SessionID: sess1, Turns: 5,
		StopHook: &agent.HookOutcome{Blocks: 2, Reasons: []string{"check `go test ./...` failed", "check `go test ./...` failed"}}}
	runner := &stepRunner{steps: []runStep{{res: res}}}
	var checked int
	checks := func(context.Context, string, string) (string, error) { checked++; return "ok", nil }
	_, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"x.go"}}}, checks)
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if len(runner.reqs) != 1 || checked != 1 {
		t.Errorf("%d calls, %d check runs; want one call and one backstop run", len(runner.reqs), checked)
	}
	var entries []string
	for _, l := range strings.Split(logs.String(), "\n") {
		if strings.Contains(l, `msg="stop hook"`) {
			entries = append(entries, l)
		}
	}
	if len(entries) != 1 {
		t.Fatalf("%d stop hook entries, want 1:\n%s", len(entries), logs.String())
	}
	for _, want := range []string{"issue=4", "agent=implementer", "blocks=2", "go test ./..."} {
		if !strings.Contains(entries[0], want) {
			t.Errorf("entry misses %q: %s", want, entries[0])
		}
	}
}

// #423 FR-1, FR-2, EC-1, AC-11, AC-17: which calls get a hook, and the line of their limits section.
func TestStopHookFor(t *testing.T) {
	implementer := agent.Agent{Name: "implementer", CanOpenPR: true, MaxTurns: 80, Timeout: 40 * time.Minute}
	reproducer := agent.Agent{Name: "reproducer", CanReproduce: true, MaxTurns: 60, Timeout: 30 * time.Minute}
	reviewer := agent.Agent{Name: "reviewer", CanReview: true, MaxTurns: 40, Timeout: 20 * time.Minute}
	checks := &StateRunner{Project: project.Config{Checks: []string{"go vet ./...", "go test ./..."}}}
	none := &StateRunner{Project: project.Config{}}
	tests := []struct {
		name   string
		states *StateRunner
		a      agent.Agent
		want   *agent.StopHook
		line   string
	}{
		{"the implementer, with checks", checks, implementer, &agent.StopHook{Mode: agent.HookChecks, Checks: []string{"go vet ./...", "go test ./..."}}, "the project's checks run each time you try to stop"},
		{"EC-1: the implementer, without checks", none, implementer, nil, ""},
		{"the implementer, without a project", nil, implementer, nil, ""},
		{"the reproducer, with checks", checks, reproducer, &agent.StopHook{Mode: agent.HookTest}, "your `TEST:` command runs each time you try to stop"},
		{"EC-1: the reproducer, without checks", none, reproducer, &agent.StopHook{Mode: agent.HookTest}, "your `TEST:` command runs"},
		{"AC-17: a reviewer", checks, reviewer, nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &Service{States: tt.states}
			got := svc.stopHookFor(tt.a)
			if (got == nil) != (tt.want == nil) || got != nil && (got.Mode != tt.want.Mode || !slices.Equal(got.Checks, tt.want.Checks)) {
				t.Fatalf("stopHookFor = %+v, want %+v", got, tt.want)
			}
			section := svc.limitsSection(tt.a, nil)
			if tt.line == "" && strings.Contains(section, "At stop") || tt.line != "" && !strings.Contains(section, "- At stop: ") {
				t.Errorf("section = %q, want the stop line %t", section, tt.line != "")
			}
			if tt.line != "" && (!strings.Contains(section, tt.line) || !strings.Contains(section, "at most 2 times") || !strings.Contains(section, "counts against the time above")) {
				t.Errorf("section = %q, want %q", section, tt.line)
			}
		})
	}
}
