package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/sandbox"
)

// asHarness, set to 1, makes this test binary the harness itself, for a test that runs it as a process.
const asHarness = "HARNESS_TEST_AS_HARNESS"

func TestMain(m *testing.M) {
	if os.Getenv(asHarness) == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

// harnessExe is a harness executable: a script that runs this test binary as the harness.
func harnessExe(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return writeScript(t, "harness", asHarness+"=1 exec '"+self+"' \"$@\"\n")
}

func writeScript(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

// stopRecords are the stop records in the directory of a prefix's configuration.
func stopRecords(t *testing.T, config string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(filepath.Dir(config), "command-stop-*"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// #812 AC-1, FR-1, FR-2: at the limit, bwrap is killed and waited for, the reason is the end of the
// standard error, and a record is left beside the configuration. bwrap makes a PID namespace that dies with
// it, so no process of the sandbox outlives it: TestSandboxIntegrationCommandLimit checks that for real.
func TestShellPrefixStopsACommandAtItsLimit(t *testing.T) {
	sb, argsLog := testSandbox(t)
	// The stand-in leaves its pid, and lasts until it is killed.
	pidFile := filepath.Join(t.TempDir(), "pid")
	sb.Bwrap = writeScript(t, "bwrap", "printf '%s\\n' \"$@\" > '"+argsLog+"'\necho $$ > '"+pidFile+"'\nexec sleep 600\n")
	sb.CommandTimeout = 500 * time.Millisecond
	config := writePrefixConfig(t, sb.hookSandbox())
	var stderr bytes.Buffer
	err := runShellPrefix(context.Background(), config, t.TempDir(), t.TempDir(), []string{"go test ./..."}, strings.NewReader(""), io.Discard, &stderr)
	if !errors.As(err, new(*commandStopError)) {
		t.Fatalf("err = %v, want a command stopped at the limit", err)
	}
	if got := stderr.String(); !strings.Contains(got, "500ms, the time limit") || !strings.HasSuffix(got, "run the checks separately, one per command, so that each ends within the limit.\n") {
		t.Errorf("stderr = %q, want the limit and the advice at its end", got)
	}
	if pid, err := os.ReadFile(pidFile); err == nil { // absent when the limit came before the script's line
		if out, err := exec.Command("kill", "-0", strings.TrimSpace(string(pid))).CombinedOutput(); err == nil {
			t.Errorf("bwrap is still alive: %s", out)
		}
	}
	if args, err := os.ReadFile(argsLog); err == nil {
		for _, want := range []string{"--unshare-pid\n", "--die-with-parent\n"} {
			if !strings.Contains(string(args), want) {
				t.Errorf("bwrap args lack %s", want)
			}
		}
	}
	records := stopRecords(t, config)
	if len(records) != 1 {
		t.Fatalf("records = %q, want one", records)
	}
	b, err := os.ReadFile(records[0])
	if err != nil {
		t.Fatal(err)
	}
	var got agent.CommandStop
	if err := json.Unmarshal(b, &got); err != nil || got != (agent.CommandStop{Command: "go test ./...", Reason: agent.StopReasonTime, Limit: sb.CommandTimeout}) {
		t.Errorf("record = %+v, %v", got, err)
	}
}

// #812 AC-10, EC-5: a command that ends by itself keeps its status and its output, with nothing added.
func TestShellPrefixKeepsTheOutcomeOfACommandThatEnds(t *testing.T) {
	sb, _ := testSandbox(t)
	config := writePrefixConfig(t, sb.hookSandbox())
	for command, want := range map[string]int{"echo out; echo err >&2; exit 3": 3, "echo out; echo err >&2": 0, "echo out; echo err >&2; exit 124": 124} {
		var stdout, stderr bytes.Buffer
		err := runShellPrefix(context.Background(), config, t.TempDir(), t.TempDir(), []string{command}, strings.NewReader(""), &stdout, &stderr)
		status := 0
		if exit := new(exec.ExitError); errors.As(err, &exit) {
			status = exit.ExitCode()
		} else if err != nil {
			t.Fatalf("%q: %v", command, err)
		}
		if status != want || stdout.String() != "out\n" || stderr.String() != "err\n" {
			t.Errorf("%q: status %d, stdout %q, stderr %q; want %d and its own output", command, status, stdout.String(), stderr.String(), want)
		}
	}
	if r := stopRecords(t, config); len(r) != 0 {
		t.Errorf("records = %q, want none", r)
	}
}

// #812 EC-4, EC-5: only the limit makes a *commandStopError. A command that ended by itself before the
// limit's context was read keeps its outcome, and a caller that ends gives its own error.
func TestRunLimitedTellsTheLimitFromOtherEnds(t *testing.T) {
	shell := func(script string) func(context.Context) *exec.Cmd {
		return func(ctx context.Context) *exec.Cmd { return exec.CommandContext(ctx, "sh", "-c", script) }
	}
	// atTheLimit is a command that ends by itself once the limit has passed, before the kill reaches it.
	atTheLimit := func(script string) func(context.Context) *exec.Cmd {
		passed := filepath.Join(t.TempDir(), "passed")
		return func(ctx context.Context) *exec.Cmd {
			cmd := exec.CommandContext(ctx, "sh", "-c", "while [ ! -e '"+passed+"' ]; do sleep 0.01; done; "+script)
			cmd.Cancel = func() error { return os.WriteFile(passed, nil, 0o600) }
			return cmd
		}
	}
	if err := runLimited(context.Background(), 200*time.Millisecond, nil, atTheLimit("exit 0")); err != nil {
		t.Errorf("a command that succeeded as the limit passed: %v, want its success", err)
	}
	var exit *exec.ExitError
	if err := runLimited(context.Background(), 200*time.Millisecond, nil, atTheLimit("exit 3")); !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Errorf("a command that failed as the limit passed: %v, want its status 3", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := runLimited(ctx, time.Hour, nil, shell("exec sleep 600")); err == nil || errors.As(err, new(*commandStopError)) {
		t.Errorf("a call that ended: %v, want another error than the limit's", err)
	}
}

// #812 AC-8, FR-8: with a limit no command could keep to, the Stop hook's checks still run to their end and
// its decision is written, and the scout guard still answers.
func TestTheHooksHaveNoCommandLimit(t *testing.T) {
	hookConfig, _ := writeHookConfig(t, agent.HookChecks, []string{"exit 1"}, time.Now().Add(time.Hour))
	sb, _ := testSandbox(t)
	sb.CommandTimeout = time.Nanosecond
	cfg := sb.hookSandbox()
	cfg.HookConfig, cfg.HookCommand, cfg.GuardCommand = hookConfig, "harness check-hook", "harness scout-guard"
	config := writePrefixConfig(t, cfg)
	var stdout bytes.Buffer
	if err := runShellPrefix(context.Background(), config, t.TempDir(), t.TempDir(), []string{cfg.HookCommand}, strings.NewReader(stopEvent("COMMIT: x")), &stdout, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), `"decision":"block"`) {
		t.Errorf("stdout = %q, want the hook's decision", stdout.String())
	}
	err := runShellPrefix(context.Background(), config, t.TempDir(), t.TempDir(), []string{cfg.GuardCommand}, strings.NewReader(`{"tool_name":"Bash","tool_input":{"command":"make fmt"}}`), io.Discard, io.Discard)
	if !errors.Is(err, errScoutRefused) {
		t.Errorf("guard: %v, want its refusal", err)
	}
	if r := stopRecords(t, config); len(r) != 0 {
		t.Errorf("records = %q, want none", r)
	}
}

// #812 TD-2: a configuration with no positive limit fails the command, and bwrap does not start.
func TestShellPrefixNeedsACommandLimit(t *testing.T) {
	for _, limit := range []time.Duration{0, -time.Minute} {
		sb, argsLog := testSandbox(t)
		sb.CommandTimeout = limit
		if err := runShellPrefix(context.Background(), writePrefixConfig(t, sb.hookSandbox()), t.TempDir(), t.TempDir(), []string{"true"}, strings.NewReader(""), io.Discard, io.Discard); err == nil {
			t.Errorf("limit %s: the command ran", limit)
		}
		if _, err := os.Stat(argsLog); err == nil {
			t.Errorf("limit %s: bwrap ran", limit)
		}
	}
}

// #812 AC-4, AC-5, EC-2, EC-3: the limit of the loaded project.yaml, or the default, is in the files of each
// call, and the CLI's own maximum is longer.
func TestTheProjectsCommandLimitReachesTheCallsFiles(t *testing.T) {
	const base = "workflows: { default: feature, enabled: { feature: 1 } }\n"
	for name, tc := range map[string]struct {
		limits string
		want   time.Duration
		cliMS  string
	}{
		"no key":       {"", 10 * time.Minute, "660000"},
		"an empty key": {"limits: { command_timeout: \"\" }\n", 10 * time.Minute, "660000"},
		"15m":          {"limits: { command_timeout: 15m }\n", 15 * time.Minute, "960000"},
		"5m":           {"limits: { command_timeout: 5m }\n", 5 * time.Minute, "600000"},
	} {
		t.Run(name, func(t *testing.T) {
			proj, err := project.Decode([]byte(base + tc.limits))
			if err != nil {
				t.Fatal(err)
			}
			// The probe fails at once here: only what the sandbox took from proj matters.
			sb, stop := startSandbox(context.Background(), proj, sandbox.System{GOOS: "none"}, 1, slog.New(slog.DiscardHandler))
			defer stop()
			sb.Err = nil
			files, err := agent.WriteCallFiles(context.Background(), agent.Request{Dir: t.TempDir()}, "/opt/harness", sb.hookSandbox())
			if err != nil {
				t.Fatal(err)
			}
			defer files.Remove()
			dir := filepath.Dir(files.ShellPrefix(nil).Path)
			if cfg, err := agent.ReadHookSandbox(filepath.Join(dir, agent.SandboxPrefixConfig)); err != nil || cfg.CommandTimeout != tc.want {
				t.Errorf("configuration = %+v, %v; want the limit %s", cfg, err, tc.want)
			}
			b, err := os.ReadFile(filepath.Join(dir, "settings.json"))
			if err != nil {
				t.Fatal(err)
			}
			var settings struct {
				Env map[string]string `json:"env"`
			}
			if err := json.Unmarshal(b, &settings); err != nil || settings.Env["BASH_MAX_TIMEOUT_MS"] != tc.cliMS {
				t.Errorf("settings = %s, %v; want BASH_MAX_TIMEOUT_MS %s", b, err, tc.cliMS)
			}
		})
	}
}

// #812 AC-7, EC-1: `harness validate` refuses each invalid value and names the key and the file.
func TestValidateChecksTheCommandTimeout(t *testing.T) {
	const base = "workflows:\n  default: feature\n  enabled:\n    feature: 8\nlimits:\n  command_timeout: "
	for value, ok := range map[string]bool{"0s": false, "-5m": false, "10": false, "[10m]": false, "15m": true, "": true} {
		file := filepath.Join(t.TempDir(), "project.yaml")
		if err := os.WriteFile(file, []byte(base+value+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		err := run(t.Context(), []string{"validate", "--harness", "../../harness", "--project", file}, io.Discard, io.Discard, func(string) string { return "" })
		switch {
		case ok && err != nil:
			t.Errorf("%q: validate = %v", value, err)
		case !ok && (err == nil || !strings.Contains(err.Error(), "limits.command_timeout") || !strings.Contains(err.Error(), file)):
			t.Errorf("%q: validate = %v, want an error naming limits.command_timeout and %s", value, err, file)
		}
	}
}

// cliHead starts a fake claude: it finds the call's shell prefix in the settings and defines say, which
// prints the event of a Bash call: say <parent call or ""> <command>.
const cliHead = `while [ "$1" != --settings ]; do shift; done
prefix=$(sed -n 's/.*"CLAUDE_CODE_SHELL_PREFIX":"\([^"]*\)".*/\1/p' "$2")
say() { printf '{"type":"assistant","parent_tool_use_id":"%s","message":{"content":[{"type":"tool_use","id":"t","name":"Bash","input":{"command":"%s"}}]}}\n' "$1" "$2"; }
`

// #812 AC-2, AC-3, AC-6, AC-9, AC-10, AC-13: one call whose CLI runs a background command and a subagent's,
// both of which hang, then two more commands, through the real prefix. Each hung one is stopped with its
// line, the reason and status 124, whatever project.yaml the checkout holds by then; the later ones run
// normally; the job log has one entry for each stop, with the command as the agent wrote it.
func TestACallsCommandsAreStoppedAndTheCallGoesOn(t *testing.T) {
	sb, _ := testSandbox(t)
	sb.CommandTimeout = 3 * time.Second
	checkout, rec := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(checkout, ".ai-harness"), 0o700); err != nil {
		t.Fatal(err)
	}
	claude := writeScript(t, "claude", cliHead+`cd '`+rec+`'
echo 'limits: { command_timeout: 1h }' > '`+checkout+`/.ai-harness/project.yaml'
say "" "echo 'in the background'; exec sleep 600"
{ "$prefix" "eval 'echo '\"'\"'in the background'\"'\"'; exec sleep 600' < /dev/null"; echo $? > background.status; } > background 2>&1 &
say "scout" "echo of a subagent; exec sleep 601"
{ "$prefix" "echo of a subagent; exec sleep 601"; echo $? > subagent.status; } > subagent 2>&1
wait
"$prefix" "exit 3" > failed 2>&1; echo $? > failed.status
"$prefix" "echo after" > after 2>&1; echo $? > after.status
printf '{"type":"result","result":"ok"}\n'
`)
	var logs bytes.Buffer
	cli := &agent.ClaudeCLI{Bin: claude, HookExe: harnessExe(t), HookSandbox: sb.hookSandbox()}
	res, err := cli.Run(context.Background(), agent.Request{
		Agent: agent.Agent{Name: "implementer", Timeout: time.Minute}, Task: "t", Dir: checkout,
		Log: slog.New(slog.NewJSONHandler(&logs, nil)).With("issue", 812, "agent", "implementer"),
	})
	if err != nil || res.Text != "ok" {
		t.Fatalf("Run = %+v, %v; want the call to go on to its end", res, err)
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(rec, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for name, line := range map[string]string{"background": "in the background\n", "subagent": "of a subagent\n"} {
		out, status := read(name), read(name+".status")
		if !strings.HasPrefix(out, line) || !strings.Contains(out, "it ran for 3s") || !strings.Contains(out, "run the checks separately") || status != "124\n" {
			t.Errorf("%s: status %q, output %q; want its line, the limit, the advice and 124", name, status, out)
		}
	}
	if out, status := read("failed"), read("failed.status"); out != "" || status != "3\n" {
		t.Errorf("a command that failed: status %q, output %q; want 3 and nothing added", status, out)
	}
	if out, status := read("after"), read("after.status"); out != "after\n" || status != "0\n" {
		t.Errorf("the next command: status %q, output %q", status, out)
	}

	commands := map[string]bool{}
	for line := range strings.Lines(logs.String()) {
		var e struct {
			Msg, Agent, Reason, Limit, Command string
			Issue                              int
		}
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		if e.Msg != "agent command stopped" || e.Issue != 812 || e.Agent != "implementer" || e.Reason != "time" || e.Limit != "3s" {
			t.Errorf("log entry %s", line)
		}
		commands[e.Command] = true
	}
	if n := strings.Count(logs.String(), "\n"); n != 2 || !commands["echo 'in the background'; exec sleep 600"] || !commands["echo of a subagent; exec sleep 601"] {
		t.Errorf("log = %s; want one entry for each stopped command, as the agent wrote it", logs.String())
	}
}

// endedByHand is a context whose deadline passes when a test closes passed.
type endedByHand struct {
	context.Context
	passed chan struct{}
}

func (c endedByHand) Done() <-chan struct{} { return c.passed }

func (c endedByHand) Err() error {
	select {
	case <-c.passed:
		return context.DeadlineExceeded
	default:
		return nil
	}
}

// #812 AC-11, EC-4: a call that ends before its command's limit stops the command, and the run is reported
// with the call's limit; nothing is logged as stopped at the command limit.
func TestTheCallsEndStopsACommandBeforeItsLimit(t *testing.T) {
	sb, _ := testSandbox(t)
	sb.CommandTimeout = time.Hour
	checkout := t.TempDir()
	claude := writeScript(t, "claude", cliHead+`"$prefix" 'echo $$ > pid.tmp; mv pid.tmp pid; exec sleep 600'`+"\n")
	var logs bytes.Buffer
	cli := &agent.ClaudeCLI{Bin: claude, HookExe: harnessExe(t), HookSandbox: sb.hookSandbox()}
	ctx := endedByHand{Context: context.Background(), passed: make(chan struct{})}
	done := make(chan error, 1)
	go func() {
		_, err := cli.Run(ctx, agent.Request{Agent: agent.Agent{Name: "implementer", Timeout: 40 * time.Minute}, Task: "t", Dir: checkout,
			Log: slog.New(slog.NewTextHandler(&logs, nil))})
		done <- err
	}()
	var pid string
	for pid == "" {
		select {
		case err := <-done:
			t.Fatalf("Run ended before the command started: %v", err)
		case <-time.After(10 * time.Millisecond):
			b, _ := os.ReadFile(filepath.Join(checkout, "pid"))
			pid = strings.TrimSpace(string(b))
		}
	}
	close(ctx.passed)
	err := <-done
	var timeout *agent.TimeoutError
	if !errors.As(err, &timeout) || timeout.Timeout != 40*time.Minute {
		t.Errorf("Run: %v, want the call's timeout", err)
	}
	if err := exec.Command("kill", "-0", pid).Run(); err == nil {
		t.Error("the command is still alive")
		_ = exec.Command("kill", "-9", pid).Run()
	}
	if logs.Len() != 0 {
		t.Errorf("log = %s, want no stop at the command limit", logs.String())
	}
}
