package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// secretVars are the variables no check may see: the forge's tokens and the Claude credentials.
func secretVars() []string {
	return append(append([]string{}, forge.TokenVars...), agent.CredentialVars()...)
}

// setSecrets puts each secret variable in the environment, with a value the test can look for.
func setSecrets(t *testing.T) {
	for i, name := range secretVars() {
		t.Setenv(name, fmt.Sprintf("secret-%d", i))
	}
}

// checkNoSecret fails when out names or holds a secret variable.
func checkNoSecret(t *testing.T, out string) {
	t.Helper()
	for i, name := range secretVars() {
		if strings.Contains(out, name+"=") || strings.Contains(out, fmt.Sprintf("secret-%d", i)) {
			t.Errorf("the check's environment holds %s", name)
		}
	}
}

// #402 AC-4, NFR-1, #423 AC-10, FR-11: the checks, which the engine runs after an agent, on a
// reproducer's TEST: command and on an eval's replay through the same runCheck, see none of the
// forge's token variables and no Claude credential.
func TestRunCheckHasNoToken(t *testing.T) {
	setSecrets(t)
	for _, name := range []string{"CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY", "FORGE_TOKEN", "GITEA_TOKEN", "FORGE_APP_KEY"} {
		if !strings.Contains(strings.Join(secretVars(), " "), name) {
			t.Fatalf("%s is not among the variables a check must not see", name)
		}
	}
	sb, _ := testSandbox(t)
	out, err := newCheckRunner(sb)(context.Background(), t.TempDir(), "env")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "PATH=") {
		t.Fatalf("the check's environment lacks PATH: %q", out)
	}
	checkNoSecret(t, out)
}

// A check that exits 0 passes, even when it leaves a process holding its
// output open for longer than the wait delay.
func TestRunCheckPassesWhenItLeavesABackgroundProcess(t *testing.T) {
	if testing.Short() {
		t.Skip("waits out the 10 second wait delay")
	}
	sb, _ := testSandbox(t)
	out, err := newCheckRunner(sb)(context.Background(), t.TempDir(), "sleep 14 & echo passed; exit 0")
	if err != nil {
		t.Fatalf("err = %v, want nil for a command that exited 0 (out %q)", err, out)
	}
	if out != "passed\n" {
		t.Fatalf("out = %q, want %q", out, "passed\n")
	}
}

// #423 AC-16, FR-12: a check its context stops is killed with its whole process group, so a process it
// started in the background does not outlive it (nor hold its output open until the wait delay).
func TestRunCheckKillsItsProcessGroupWhenStopped(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	sb, _ := testSandbox(t)
	_, err := newCheckRunner(sb)(ctx, dir, "sleep 60 & echo $! > "+pidFile+"; wait")
	if err == nil {
		t.Fatal("a check its context stopped passed")
	}
	b, rerr := os.ReadFile(pidFile)
	if rerr != nil {
		t.Fatal(rerr)
	}
	pid, perr := strconv.Atoi(strings.TrimSpace(string(b)))
	if perr != nil {
		t.Fatal(perr)
	}
	// The output closed when the background process closed its files on its way out: it is gone, a
	// zombie no one reaped yet, or still exiting (the kernel closes a process's files before it marks
	// it a zombie, so a slow machine can show it running then, with the flag that it is exiting).
	stat, serr := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if serr == nil {
		if state, exiting, ok := procExiting(string(stat)); !ok {
			t.Errorf("cannot read /proc/%d/stat: %q", pid, stat)
		} else if !exiting {
			t.Errorf("the background process %d of the check is still running (state %s)", pid, state)
		}
	}
}

// pfExiting is the kernel's PF_EXITING flag of a process: set once it has started to exit.
const pfExiting = 0x4

// procExiting reads a /proc/<pid>/stat line: the process's state, and whether it is dead or exiting.
// The fields after the command name, which may hold spaces, start after its last ')'.
func procExiting(stat string) (state string, exiting, ok bool) {
	i := strings.LastIndexByte(stat, ')')
	if i < 0 {
		return "", false, false
	}
	// state ppid pgrp session tty_nr tpgid flags ...
	fields := strings.Fields(stat[i+1:])
	if len(fields) < 7 {
		return "", false, false
	}
	flags, err := strconv.ParseUint(fields[6], 10, 64)
	if err != nil {
		return "", false, false
	}
	state = fields[0]
	return state, state == "Z" || state == "X" || flags&pfExiting != 0, true
}

// procExiting tells a dead or exiting process from a running one, whatever its command name.
func TestProcExiting(t *testing.T) {
	tests := []struct {
		name          string
		stat          string
		state         string
		exiting, isOK bool
	}{
		{"running", "42 (sleep) R 1 42 42 0 -1 4194304 90 0", "R", false, true},
		{"sleeping", "42 (sleep) S 1 42 42 0 -1 4194560 90 0", "S", false, true},
		{"running but exiting", "42 (sleep) R 1 42 42 0 -1 4194308 90 0", "R", true, true},
		{"zombie", "42 (sleep) Z 1 42 42 0 -1 4227084 90 0", "Z", true, true},
		{"dead", "42 (sleep) X 1 42 42 0 -1 4194304 90 0", "X", true, true},
		{"a name with spaces and a parenthesis", "42 (a b) c) R 1 42 42 0 -1 4 90 0", "R", true, true},
		{"no name", "42 sleep R", "", false, false},
		{"too short", "42 (sleep) R 1", "", false, false},
		{"flags not a number", "42 (sleep) R 1 42 42 0 -1 x 90 0", "", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state, exiting, ok := procExiting(tt.stat)
			if state != tt.state || exiting != tt.exiting || ok != tt.isOK {
				t.Errorf("procExiting = %q, %v, %v; want %q, %v, %v", state, exiting, ok, tt.state, tt.exiting, tt.isOK)
			}
		})
	}
}

// writeHookConfig writes a hook configuration of mode with checks, and its new state, in a new
// directory; it returns the configuration's path and the state's.
func writeHookConfig(t *testing.T, mode string, checks []string, callEnd time.Time) (string, string) {
	t.Helper()
	sb, _ := testSandbox(t)
	return writeHookConfigWith(t, mode, checks, callEnd, sb.hookSandbox())
}

// writeHookConfigWith is writeHookConfig with the sandbox the configuration names, nil for none.
func writeHookConfigWith(t *testing.T, mode string, checks []string, callEnd time.Time, sb *agent.HookSandbox) (string, string) {
	t.Helper()
	dir := t.TempDir()
	state := filepath.Join(dir, "state.json")
	if err := agent.WriteHookState(state, agent.HookOutcome{}); err != nil {
		t.Fatal(err)
	}
	cfg := agent.HookConfig{V: agent.HookConfigVersion, Mode: mode, Checks: checks, Dir: t.TempDir(), CallEnd: callEnd, State: state, Sandbox: sb}
	b, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "hook.json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path, state
}

func stopEvent(last string) string {
	b, _ := json.Marshal(map[string]string{"hook_event_name": "Stop", "last_assistant_message": last})
	return string(b)
}

// #423 AC-9, FR-10, NFR-1: a check the hook runs sees no token and no Claude credential, though the
// hook's own environment, the CLI's, holds them; its failure blocks the stop with the CLI's decision.
func TestCheckHookRunsChecksWithoutSecrets(t *testing.T) {
	setSecrets(t)
	config, state := writeHookConfig(t, agent.HookChecks, []string{"true", "env; exit 1"}, time.Now().Add(time.Hour))
	var stdout, stderr bytes.Buffer
	if err := runCheckHook(context.Background(), []string{"--config", config}, strings.NewReader(stopEvent("COMMIT: x")), &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	var d struct{ Decision, Reason string }
	if err := json.Unmarshal(stdout.Bytes(), &d); err != nil || d.Decision != "block" {
		t.Fatalf("stdout = %q, %v; want a block decision", stdout.String(), err)
	}
	if !strings.Contains(d.Reason, "`env; exit 1` failed") || !strings.Contains(d.Reason, "PATH=") {
		t.Errorf("reason = %q, want the failing check and its output", d.Reason)
	}
	checkNoSecret(t, d.Reason)
	st, err := agent.ReadHookState(state)
	if err != nil || st.Blocks != 1 {
		t.Errorf("state = %+v, %v; want 1 block", st, err)
	}
}

// #847 AC-13, NFR-2: in a real repository, a check that fails once then passes allows the stop and is in the
// state. Both runs go through the sandbox, git gets no credentials, and its copy of the index never lies in
// the process's TMPDIR, where the agent can write.
func TestCheckHookRunsAFailedCheckAgain(t *testing.T) {
	setSecrets(t)
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	callTmp, calls := t.TempDir(), filepath.Join(t.TempDir(), "calls")
	checkout := gitCheckout(t)
	wrapper := writeScript(t, "git", `echo "index=$GIT_INDEX_FILE args=$*" >> '`+calls+"'\nexec '"+git+"' \"$@\"\n")
	sb, _ := testSandbox(t)
	flaky := "test -e .git/ran || { touch .git/ran; echo FAIL; exit 1; }"
	config, state := writeHookConfigWith(t, agent.HookChecks, []string{flaky}, time.Now().Add(time.Hour), sb.hookSandbox())
	cfg, err := agent.ReadHookConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Dir = checkout
	b, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, b, 0o600); err != nil {
		t.Fatal(err)
	}
	// git reads the index before the first run, so the repository needs one.
	gitIn(t, checkout, "read-tree", "HEAD")
	t.Setenv("PATH", filepath.Dir(wrapper)+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TMPDIR", callTmp)

	var stdout, stderr bytes.Buffer
	if err := runCheckHook(context.Background(), []string{"--config", config}, strings.NewReader(stopEvent("COMMIT: x")), &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want the stop allowed", stdout.String())
	}
	st, err := agent.ReadHookState(state)
	if want := []agent.UnstableCheck{{Check: flaky, Output: "FAIL\n\nexit status 1"}}; err != nil || st.Blocks != 0 || !slices.Equal(st.Unstable, want) {
		t.Errorf("state = %+v, %v; want no block and %+v", st, err, want)
	}
	log, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(log); !strings.Contains(s, "index="+sb.RunDir) || strings.Contains(s, callTmp) || strings.Contains(s, "extraHeader") || strings.Contains(s, "secret-") {
		t.Errorf("git ran as\n%s\nwant its index under %s and no credentials", s, sb.RunDir)
	}
	if got := os.Getenv("TMPDIR"); got != callTmp {
		t.Errorf("TMPDIR = %s after the hook, want it restored", got)
	}
}

// #423: a stop the hook allows prints nothing; FR-14, AC-13, AC-14, EC-11: when the hook cannot do its
// work, it runs nothing and returns the reason, which main prints to stderr with exit 1.
func TestCheckHookCommand(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	passing, _ := writeHookConfig(t, agent.HookChecks, []string{"true"}, time.Time{})
	failing, failingState := writeHookConfig(t, agent.HookChecks, []string{"touch " + marker + "; exit 1"}, time.Time{})
	if err := os.WriteFile(failingState, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	// #448 FR-13: a configuration that names no sandbox policy runs no check.
	noPolicy, _ := writeHookConfigWith(t, agent.HookChecks, []string{"touch " + marker + "; exit 1"}, time.Time{}, nil)
	tests := []struct {
		name  string
		args  []string
		input string
		want  string // "" for an allowed stop
	}{
		{"every check passes", []string{"--config", passing}, stopEvent("COMMIT: x"), ""},
		{"AC-14: no configuration", nil, stopEvent("COMMIT: x"), "no --config"},
		{"a configuration that is gone", []string{"--config", filepath.Join(t.TempDir(), "hook.json")}, stopEvent("x"), "read the hook configuration"},
		{"AC-13: an unreadable state", []string{"--config", failing}, stopEvent("COMMIT: x"), "parse the hook state"},
		{"an input that is not JSON", []string{"--config", passing}, "nope", "parse the stop hook's input"},
		{"#448: no sandbox policy", []string{"--config", noPolicy}, stopEvent("COMMIT: x"), "names no sandbox policy"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			err := runCheckHook(context.Background(), tt.args, strings.NewReader(tt.input), &stdout, &stderr)
			if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want nothing: the stop is allowed", stdout.String())
			}
		})
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a check ran though the hook could not read its state or had no sandbox policy")
	}
}

// #423 AC-14: `harness check-hook` is a command of its own, which fails without the engine's configuration.
func TestRunKnowsCheckHook(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := run(context.Background(), []string{"check-hook"}, &stdout, &stderr, func(string) string { return "" })
	if err == nil || !strings.Contains(err.Error(), "check-hook: no --config") {
		t.Errorf("err = %v, want the reason", err)
	}
}
