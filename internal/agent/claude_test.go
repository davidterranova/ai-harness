package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// fakeClaude writes a claude script that runs body after it has recorded, in rec, its arguments one
// per line (argv), its working directory (cwd), and the path, the `ls -l` line and a copy of the files
// of --append-system-prompt-file (prompt.*) and --agents (agents.*).
func fakeClaude(t *testing.T, rec, body string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "claude")
	script := fmt.Sprintf(`#!/bin/sh
rec='%s'
printf '%%s\n' "$@" > "$rec/argv"
pwd > "$rec/cwd"
while [ $# -gt 0 ]; do
  case "$1" in
    --append-system-prompt-file) n=prompt ;;
    --agents) n=agents ;;
    *) shift; continue ;;
  esac
  printf '%%s' "$2" > "$rec/$n.path"
  ls -l "$2" > "$rec/$n.ls"
  cp "$2" "$rec/$n"
  shift 2
done
%s
`, rec, body)
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

const printResult = `printf '{"type":"result","result":"ok"}\n'`

func readRec(t *testing.T, rec, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(rec, name))
	if err != nil {
		t.Fatalf("the fake claude did not record %s: %v", name, err)
	}
	return string(b)
}

func TestClaudeCLISendsTheTaskOnStdin(t *testing.T) {
	tests := map[string]string{
		"a short task": "why?\n",
		// Over MaxArgLen, which no argument could hold (AC-3, EC-1).
		"a task of 200 000 bytes": strings.Repeat("é task line\n", 200000/len("é task line\n")),
	}
	for name, task := range tests {
		t.Run(name, func(t *testing.T) {
			rec := t.TempDir()
			bin := fakeClaude(t, rec, `cat > "$rec/stdin"`+"\n"+printResult)
			res, err := (&ClaudeCLI{Bin: bin}).Run(context.Background(), Request{Agent: Agent{Name: "x", Timeout: time.Minute}, Task: task, Dir: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			if res.Text != "ok" {
				t.Errorf("result = %q, want ok", res.Text)
			}
			if got := readRec(t, rec, "stdin"); got != task {
				t.Errorf("stdin holds %d bytes, want the task's %d byte for byte", len(got), len(task))
			}
		})
	}
}

// A CLI that exits without reading its input still gives its result, and the broken pipe is no error
// (EC-8, AC-20).
func TestClaudeCLIIgnoresAnUnreadTask(t *testing.T) {
	bin := fakeClaude(t, t.TempDir(), printResult)
	res, err := (&ClaudeCLI{Bin: bin}).Run(context.Background(), Request{Agent: Agent{Name: "x", Timeout: time.Minute}, Task: strings.Repeat("x", 1<<20), Dir: t.TempDir()})
	if err != nil {
		t.Fatalf("Run: %v, want the result and no error", err)
	}
	if res.Text != "ok" {
		t.Errorf("result = %q, want ok", res.Text)
	}
}

// The prompt and the subagent definitions reach the CLI in files that only their owner can read, that
// lie outside the checkout and that are gone once the run ends, whatever its outcome (AC-15, AC-16).
func TestClaudeCLIPassesThePromptAndSubagentsInTemporaryFiles(t *testing.T) {
	tests := map[string]struct {
		body string
		// tmpInDir sets TMPDIR inside the checkout, so that the files go to /tmp (TD-3).
		tmpInDir bool
		fails    bool
	}{
		"a run that succeeds":    {body: printResult},
		"a run that fails":       {body: "exit 1", fails: true},
		"TMPDIR in the checkout": {body: printResult, tmpInDir: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			dir, rec := t.TempDir(), t.TempDir()
			bin := fakeClaude(t, rec, tc.body)
			if tc.tmpInDir {
				t.Setenv("TMPDIR", filepath.Join(dir, "tmp"))
			}
			req := delegatingRequest(20)
			req.Agent.Prompt, req.Agent.Timeout, req.Dir = "Be brief.", time.Minute, dir
			_, err := (&ClaudeCLI{Bin: bin}).Run(context.Background(), req)
			if (err != nil) != tc.fails {
				t.Fatalf("Run: %v, want failure %t", err, tc.fails)
			}
			if got := readRec(t, rec, "prompt"); got != req.Agent.Prompt {
				t.Errorf("prompt file = %q, want %q", got, req.Agent.Prompt)
			}
			var defs map[string]subagentDef
			if err := json.Unmarshal([]byte(readRec(t, rec, "agents")), &defs); err != nil || defs[SubagentScout].Prompt == "" {
				t.Errorf("agents file = %v, %v; want the subagent definitions", defs, err)
			}
			for _, n := range []string{"prompt", "agents"} {
				path := readRec(t, rec, n+".path")
				if ls := readRec(t, rec, n+".ls"); !strings.HasPrefix(ls, "-rw-------") {
					t.Errorf("%s file: %q, want mode 0600", n, ls)
				}
				if !filepath.IsAbs(path) || strings.HasPrefix(path, dir+string(filepath.Separator)) {
					t.Errorf("%s file %s lies in the checkout %s", n, path, dir)
				}
				if tc.tmpInDir && filepath.Dir(path) != "/tmp" {
					t.Errorf("%s file %s, want it in /tmp", n, path)
				}
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("%s file %s after the run: %v, want it removed", n, path, err)
				}
			}
		})
	}
}

func TestInputDir(t *testing.T) {
	tests := map[string]struct{ tmp, dir, want string }{
		"elsewhere":               {"/var/tmp", "/work/repo", "/var/tmp"},
		"the checkout itself":     {"/work/repo", "/work/repo", "/tmp"},
		"inside the checkout":     {"/work/repo/.tmp", "/work/repo", "/tmp"},
		"a sibling with a prefix": {"/work/repo-tmp", "/work/repo", "/work/repo-tmp"},
		"above the checkout":      {"/work", "/work/repo", "/work"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := InputDir(tc.tmp, tc.dir)
			if err != nil || got != tc.want {
				t.Errorf("InputDir(%q, %q) = %q, %v; want %q", tc.tmp, tc.dir, got, err, tc.want)
			}
		})
	}
}

// An argument over MaxArgLen stops the run before the process starts (FR-8, AC-17).
func TestClaudeCLIRefusesAnArgumentOverTheLimit(t *testing.T) {
	rec := t.TempDir()
	bin := fakeClaude(t, rec, `touch "$rec/started"`+"\n"+printResult)
	long := "Bash(" + strings.Repeat("x", MaxArgLen) + ")"
	_, err := (&ClaudeCLI{Bin: bin}).Run(context.Background(), Request{Agent: Agent{Name: "x", Timeout: time.Minute, Allow: []string{long}}, Task: "t", Dir: t.TempDir()})
	if !errors.Is(err, ErrCannotStart) || !CannotStart(err) {
		t.Fatalf("Run: %v, want ErrCannotStart", err)
	}
	if strings.Contains(err.Error(), long) {
		t.Errorf("the error holds the argument")
	}
	if _, err := os.Stat(filepath.Join(rec, "started")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the process started: %v", err)
	}
}

// An exec that fails with E2BIG, though no argument is over the limit, is a StartError (EC-5).
func TestClaudeCLIReportsE2BIGAsAStartError(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("MAX_ARG_STRLEN is Linux's")
	}
	bin := fakeClaude(t, t.TempDir(), printResult)
	// MAX_ARG_STRLEN is 32 pages, so it is over MaxArgLen on kernels with pages over 4 KiB (16 KiB
	// on the Pi 5): size the variable from the kernel's own limit, not from MaxArgLen.
	env := []string{"PATH=/usr/bin:/bin", "BIG=" + strings.Repeat("x", 32*os.Getpagesize()+1)}
	_, err := (&ClaudeCLI{Bin: bin, Env: env}).Run(context.Background(), Request{Agent: Agent{Name: "x", Timeout: time.Minute}, Task: "t", Dir: t.TempDir()})
	var se *StartError
	if !errors.As(err, &se) || !errors.Is(err, syscall.E2BIG) || !CannotStart(err) {
		t.Fatalf("Run: %v, want a StartError wrapping E2BIG", err)
	}
}

func TestCannotStart(t *testing.T) {
	tests := map[string]struct {
		err  error
		want bool
	}{
		"nil":                     {nil, false},
		"another error":           {errors.New("boom"), false},
		"ErrCannotStart":          {ErrCannotStart, true},
		"a wrapped StartError":    {fmt.Errorf("run implementer: %w", &StartError{Reason: "too long"}), true},
		"a wrapped E2BIG":         {fmt.Errorf("fake runner: %w", syscall.E2BIG), true},
		"a StartError over E2BIG": {&StartError{Reason: "exec", Err: syscall.E2BIG}, true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := CannotStart(tc.err); got != tc.want {
				t.Errorf("CannotStart(%v) = %t, want %t", tc.err, got, tc.want)
			}
		})
	}
}

// A job deadline that stops the CLI must hand control back even when a child process of the CLI
// keeps its output open.
func TestClaudeCLIReturnsAtTheDeadlineDespiteAChildHoldingTheOutput(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\nsleep 5 &\nexec sleep 5\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cli := &ClaudeCLI{Bin: bin, WaitDelay: 100 * time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := cli.Run(ctx, Request{Agent: Agent{Name: "x", Timeout: time.Hour}, Task: "t", Dir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v, want a timeout", err)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("Run returned after %s, want it to stop at the deadline", took)
	}
}

// The CLI the engine starts holds the credential of the repository's mode and not the other one,
// which it would prefer (ANTHROPIC_API_KEY wins over a subscription token).
func TestClaudeCLIChildGetsOnlyTheChosenCredential(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\nprintf '{\"type\":\"result\",\"result\":\"oauth=%s key=%s\"}\\n' \"${CLAUDE_CODE_OAUTH_TOKEN-unset}\" \"${ANTHROPIC_API_KEY-unset}\"\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=/usr/bin:/bin", "CLAUDE_CODE_OAUTH_TOKEN=tok", "ANTHROPIC_API_KEY=key"}
	tests := map[string]struct{ auth, want string }{
		AuthOAuthToken: {AuthOAuthToken, "oauth=tok key=unset"},
		AuthAPIKey:     {AuthAPIKey, "oauth=unset key=key"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			res, err := (&ClaudeCLI{Bin: bin, Env: env, Auth: tc.auth}).Run(context.Background(), Request{Agent: Agent{Name: "x", Timeout: time.Minute}, Task: "t", Dir: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			if res.Text != tc.want {
				t.Errorf("child saw %q, want %q", res.Text, tc.want)
			}
		})
	}
}

// liveLog is a transcript a test reads while the call still writes it.
type liveLog struct {
	mu    sync.Mutex
	text  strings.Builder
	wrote chan struct{}
}

func (l *liveLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	l.text.Write(p)
	l.mu.Unlock()
	select {
	case l.wrote <- struct{}{}:
	default:
	}
	return len(p), nil
}

func (l *liveLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

// deadlineByHand is a context whose deadline passes when the test closes passed, so that no test waits
// for a clock.
type deadlineByHand struct {
	context.Context
	passed chan struct{}
}

func (c deadlineByHand) Done() <-chan struct{} { return c.passed }

func (c deadlineByHand) Err() error {
	select {
	case <-c.passed:
		return context.DeadlineExceeded
	default:
		return nil
	}
}

// A step is in the log as soon as the CLI emits it, while the call still runs, and stays there when the
// call then times out (#660, AC-7).
func TestClaudeCLILogsAStepWhileTheCallRuns(t *testing.T) {
	bin := fakeClaude(t, t.TempDir(), `printf '{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"weighing it"}]}}\n'`+"\nexec sleep 600")
	log := &liveLog{wrote: make(chan struct{}, 1)}
	ctx := deadlineByHand{Context: context.Background(), passed: make(chan struct{})}
	done := make(chan error, 1)
	go func() {
		_, err := (&ClaudeCLI{Bin: bin, Transcript: log}).Run(ctx, Request{Agent: Agent{Name: "x", Timeout: time.Hour}, Task: "t", Dir: t.TempDir()})
		done <- err
	}()
	const line = "[x] thinking: weighing it\n"
	select {
	case <-log.wrote:
	case err := <-done:
		t.Fatalf("Run ended before the step was logged: %v; log %q", err, log)
	}
	if got := log.String(); got != line {
		t.Errorf("log while the call runs = %q, want %q", got, line)
	}
	close(ctx.passed)
	err := <-done
	var timeout *TimeoutError
	if !errors.As(err, &timeout) {
		t.Fatalf("Run: %v, want a TimeoutError", err)
	}
	if got := log.String(); got != line {
		t.Errorf("log after the timeout = %q, want %q", got, line)
	}
}

// A CLI that does not know an option fails the call, and the error quotes its message (#660, AC-8).
func TestClaudeCLIQuotesAnUnknownOption(t *testing.T) {
	const message = "error: unknown option '--thinking-display'"
	bin := fakeClaude(t, t.TempDir(), `echo "`+message+`" >&2`+"\nexit 1")
	for name, resume := range map[string]string{"a first call": "", "a resumed call": session} {
		t.Run(name, func(t *testing.T) {
			_, err := (&ClaudeCLI{Bin: bin}).Run(context.Background(), Request{Agent: Agent{Name: "x", Timeout: time.Minute}, Task: "t", Dir: t.TempDir(), Resume: resume})
			if err == nil || !strings.Contains(err.Error(), message) {
				t.Fatalf("Run: %v, want the CLI's message %q", err, message)
			}
		})
	}
}
