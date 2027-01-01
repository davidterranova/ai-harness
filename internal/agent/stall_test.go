package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// handClock is a clock a test moves.
type handClock struct {
	mu sync.Mutex
	t  time.Time
}

func newHandClock() *handClock {
	return &handClock{t: time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)}
}

func (c *handClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *handClock) pass(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// onLine is a transcript that calls do once, after the line that holds text: the watch has noted the
// event of a line by the time it is written.
type onLine struct {
	text string
	do   func()
	once sync.Once
}

func (l *onLine) Write(p []byte) (int, error) {
	if strings.Contains(string(p), l.text) {
		l.once.Do(l.do)
	}
	return len(p), nil
}

// startedWatch is a call's watch whose silence counts from now on.
func startedWatch(h *hookFiles, clock *handClock) *callWatch {
	w := newCallWatch(h, nil, nil, minSilenceLimit, clock.now)
	w.start(nil)()
	return w
}

// stalls tells whether the watch stops the call now.
func stalls(w *callWatch) bool { return w.checkSilence(func(time.Duration) {}) }

// #813 AC-2, FR-2: 12 minutes, or the command limit plus 2 minutes when that is longer; a call without the
// job's sandbox has no command limit.
func TestSilenceLimit(t *testing.T) {
	for command, want := range map[time.Duration]time.Duration{
		5 * time.Minute: 12 * time.Minute, 10 * time.Minute: 12 * time.Minute, 20 * time.Minute: 22 * time.Minute,
	} {
		if got := (&ClaudeCLI{HookSandbox: &HookSandbox{CommandTimeout: command}}).silenceLimit(); got != want {
			t.Errorf("command limit %s: silence limit %s, want %s", command, got, want)
		}
	}
	if got := (&ClaudeCLI{}).silenceLimit(); got != 12*time.Minute {
		t.Errorf("without a sandbox: %s, want 12m", got)
	}
}

// #813 AC-3, FR-3: each complete event starts the count again, a subagent's included; a part of one, and a
// line that is no event, do not.
func TestEachEventEndsTheSilence(t *testing.T) {
	clock := newHandClock()
	w := startedWatch(nil, clock)
	tw := &transcriptWriter{out: io.Discard, agent: "x", watch: w}
	send := func(s string) {
		t.Helper()
		if _, err := tw.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	const subagent = `{"type":"assistant","parent_tool_use_id":"scout","message":{"content":[{"type":"text","text":"x"}]}}`
	for _, event := range []string{
		subagent, subagent, subagent,
		`{"type":"rate_limit_event","rate_limit_info":{}}`,
		// Fields of a form the transcript does not know, before and after the type.
		`{"type":"system","subtype":"permission_denied","message":"no"}`,
		`{"message":["no"],"num_turns":"two","type":"system"}`,
	} {
		clock.pass(minSilenceLimit - time.Second)
		if stalls(w) {
			t.Fatalf("stopped before the event %s, sooner than the limit", event)
		}
		send(event + "\n")
	}
	clock.pass(minSilenceLimit - time.Second)
	if stalls(w) {
		t.Fatal("the last event did not start the count again")
	}
	send("a debug line\n42\n" + subagent[:20])
	clock.pass(time.Second)
	if !stalls(w) {
		t.Error("a line that is no event, or a part of an event, started the count again")
	}
}

// #813 AC-4, AC-5, FR-4, EC-4, TD-4: no time counts while the Stop hook holds its lock, and the count
// starts at the end of the hook.
func TestTheStopHooksTimeIsNoSilence(t *testing.T) {
	dir, clock := t.TempDir(), newHandClock()
	w := startedWatch(&hookFiles{dir: dir, hook: true}, clock)
	clock.pass(minSilenceLimit - time.Second)
	if stalls(w) {
		t.Fatal("stopped before the limit, with no lock file yet")
	}
	release, err := HoldHookLock(filepath.Join(dir, "hook.json"))
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		clock.pass(minSilenceLimit)
		if stalls(w) {
			t.Fatal("stopped while the hook ran")
		}
	}
	release()
	clock.pass(minSilenceLimit)
	if stalls(w) {
		t.Fatal("the hook's time counts once it has ended")
	}
	clock.pass(minSilenceLimit - time.Second)
	if stalls(w) {
		t.Fatal("stopped sooner than the limit after the hook's end")
	}
	clock.pass(time.Second)
	if !stalls(w) {
		t.Error("not stopped at the limit after the hook's end")
	}
}

// #813: a lock that cannot be read never switches the limit off, and the log says so once, not at every look.
func TestALockThatCannotBeReadLeavesTheLimit(t *testing.T) {
	clock := newHandClock()
	var logs bytes.Buffer
	w := newCallWatch(nil, nil, slog.New(slog.NewTextHandler(&logs, nil)), minSilenceLimit, clock.now)
	w.silence.lock = strings.Repeat("x", 5000) // a name too long to open
	w.start(nil)()
	if stalls(w) {
		t.Error("stopped before the limit")
	}
	clock.pass(minSilenceLimit)
	if !stalls(w) || strings.Count(logs.String(), "lock cannot be read") != 1 {
		t.Errorf("log %q; want the call stopped and one warning", logs.String())
	}
	if _, err := HoldHookLock(filepath.Join(t.TempDir(), "gone", "hook.json")); err == nil {
		t.Error("took a lock in a directory that does not exist")
	}
}

// #813 AC-8, EC-5: a later call of the same runner has the whole limit, however long the earlier one was
// silent.
func TestEachCallHasItsOwnSilence(t *testing.T) {
	clock := newHandClock()
	first := startedWatch(nil, clock)
	clock.pass(minSilenceLimit)
	if !stalls(first) {
		t.Fatal("the first call is not stopped")
	}
	resumed := startedWatch(nil, clock)
	clock.pass(minSilenceLimit - time.Second)
	if stalls(resumed) {
		t.Error("the resumed call does not have the whole limit")
	}
	clock.pass(time.Second)
	if !stalls(resumed) {
		t.Error("the resumed call is not stopped at its own limit")
	}
}

const (
	bashEvent   = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"go test ./..."}}]}}`
	bashResult  = `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}}`
	otherResult = `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t0","content":"ok"}]}}`
	saysEvent   = `{"type":"assistant","message":{"content":[{"type":"text","text":"hello"}]}}`
)

// stall runs a call whose CLI sends events and then nothing, and whose silence limit passes after the
// transcript's line that holds last.
func stall(t *testing.T, resume, last string, events ...string) (res Result, log string, err error) {
	t.Helper()
	clock := newHandClock()
	var logs bytes.Buffer
	bin := fakeClaude(t, t.TempDir(), "cat <<'EOF'\n"+strings.Join(events, "\n")+"\nEOF\nexec sleep 600")
	cli := &ClaudeCLI{Bin: bin, Now: clock.now, Transcript: &onLine{text: last, do: func() { clock.pass(minSilenceLimit) }}}
	res, err = cli.Run(context.Background(), Request{Agent: Agent{Name: "implementer", Timeout: time.Minute}, Task: "t", Dir: t.TempDir(), Resume: resume,
		Log: slog.New(slog.NewJSONHandler(&logs, nil)).With("issue", 813, "agent", "implementer")})
	return res, logs.String(), err
}

// #813 AC-6, AC-12, FR-5, NFR-2, EC-1, EC-2: the error, the result and the one log entry give the agent,
// the length of the silence and the last tool call started. A resumed call that stalls is no failed resume.
func TestAStalledCallNamesItsLastToolCall(t *testing.T) {
	for name, tc := range map[string]struct {
		resume, last string
		events       []string
		want         *ToolCall
		text         string
	}{
		"no tool call":                {"", "hello", []string{saysEvent}, nil, "no tool call was started"},
		"a running one":               {"", "→ Bash", []string{bashEvent}, &ToolCall{Summary: "Bash go test ./..."}, "the last tool call, `Bash go test ./...`, had not ended"},
		"one that had ended":          {"", "← done", []string{bashEvent, bashResult}, &ToolCall{Summary: "Bash go test ./...", Ended: true}, "the last tool call, `Bash go test ./...`, had ended"},
		"the end of another one":      {"", "← done", []string{bashEvent, otherResult}, &ToolCall{Summary: "Bash go test ./..."}, "had not ended"},
		"one in a resumed call":       {session, "→ Bash", []string{bashEvent}, &ToolCall{Summary: "Bash go test ./..."}, "had not ended"},
		"silence after the CLI's end": {"", "result:", []string{`{"type":"result","result":"ok"}`}, nil, "no tool call was started"},
	} {
		t.Run(name, func(t *testing.T) {
			res, logs, err := stall(t, tc.resume, tc.last, tc.events...)
			var stalled *StalledError
			if !errors.As(err, &stalled) {
				t.Fatalf("Run: %v, want a StalledError", err)
			}
			if stalled.Agent != "implementer" || stalled.Silence != minSilenceLimit {
				t.Errorf("error = %+v", stalled)
			}
			if got := err.Error(); !strings.HasPrefix(got, "agent implementer stalled: its CLI sent no event for 12m0s, and ") || !strings.HasSuffix(got, tc.text) {
				t.Errorf("error = %q, want %q", got, tc.text)
			}
			for what, got := range map[string]*ToolCall{"error": stalled.Last, "result": res.LastTool} {
				if (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
					t.Errorf("last tool call of the %s = %+v, want %+v", what, got, tc.want)
				}
			}
			var e struct {
				Msg, Agent, Silence, Limit string
				Issue                      int
				LastTool                   string `json:"last_tool"`
				Ended                      bool   `json:"last_tool_ended"`
			}
			if err := json.Unmarshal([]byte(logs), &e); err != nil {
				t.Fatalf("log %q: %v, want one entry", logs, err)
			}
			call := ToolCall{Summary: "none"}
			if tc.want != nil {
				call = *tc.want
			}
			if e.Msg != "agent call stalled" || e.Issue != 813 || e.Agent != "implementer" || e.Silence != "12m0s" || e.Limit != "12m0s" || e.LastTool != call.Summary || e.Ended != call.Ended {
				t.Errorf("log entry %s", logs)
			}
		})
	}
}

// #813 AC-7, EC-3: the limit that comes first gives the error, and the last tool call is known then too.
func TestATimeoutBeforeTheSilenceLimitIsNoStall(t *testing.T) {
	clock := newHandClock()
	ctx := deadlineByHand{Context: context.Background(), passed: make(chan struct{})}
	cli := &ClaudeCLI{Bin: fakeClaude(t, t.TempDir(), "echo '"+bashEvent+"'\nexec sleep 600"), Now: clock.now,
		Transcript: &onLine{text: "→ Bash", do: func() {
			clock.pass(minSilenceLimit - time.Second)
			close(ctx.passed)
		}}}
	res, err := cli.Run(ctx, Request{Agent: Agent{Name: "x", Timeout: time.Hour}, Task: "t", Dir: t.TempDir()})
	var timeout *TimeoutError
	if !errors.As(err, &timeout) {
		t.Fatalf("Run: %v, want a TimeoutError", err)
	}
	if res.LastTool == nil || res.LastTool.Summary != "Bash go test ./..." || res.LastTool.Ended {
		t.Errorf("last tool call = %+v", res.LastTool)
	}
}

// #813 NFR-1: the summary is cut at 200 bytes, never inside a character, and no backtick of it ends the
// inline code of the error.
func TestTheLastToolCallIsQuotedShort(t *testing.T) {
	input, err := json.Marshal(map[string]string{"command": "echo `x` " + strings.Repeat("é", 300)})
	if err != nil {
		t.Fatal(err)
	}
	summary := toolSummary(GeneralBash, input)
	if want := "echo `x` " + strings.Repeat("é", 95) + "…"; summary != want {
		t.Errorf("summary = %q, want %q", summary, want)
	}
	text := (&StalledError{Agent: "x", Last: &ToolCall{Summary: summary}}).Error()
	if strings.Count(text, "`") != 2 || !strings.Contains(text, "`echo 'x' é") {
		t.Errorf("error = %q, want the call as one piece of inline code", text)
	}
}
