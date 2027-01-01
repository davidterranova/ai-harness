package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/jobmem"
)

// memoryRoot is a root with the memory files of a job whose memory.max holds limit.
func memoryRoot(t *testing.T, limit string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range map[string]string{
		"proc/self/cgroup": "0::/\n", "proc/self/mountinfo": "30 20 0:26 / /sys/fs/cgroup ro - cgroup2 cgroup rw\n",
		"sys/fs/cgroup/memory.max": limit + "\n", "sys/fs/cgroup/memory.current": "0\n", "sys/fs/cgroup/memory.stat": "anon 0\n",
	} {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// incidentMemory is the memory of a simulated job limited to 1,850 MiB that shows the incident's figures
// until the file over exists, then a memory that has recovered.
func incidentMemory(t *testing.T, over string) *jobmem.Memory {
	t.Helper()
	root := memoryRoot(t, strconv.Itoa(1850<<20))
	mem, limit := jobMemory(root, slog.New(slog.DiscardHandler))
	if limit != 1850<<20 {
		t.Fatalf("limit = %d", limit)
	}
	dir := filepath.Join(root, "sys/fs/cgroup")
	put := func(name, content string) { // whole, as the kernel gives it
		tmp := filepath.Join(dir, "tmp")
		if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
			t.Error(err)
		}
		if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
			t.Error(err)
		}
	}
	quit, done := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(quit); <-done })
	go func() {
		defer close(done)
		tick := time.NewTicker(time.Millisecond)
		defer tick.Stop()
		put("memory.current", strconv.Itoa(1845<<20))
		for pages := 0; ; pages += 1 << 20 {
			if _, err := os.Stat(over); err == nil {
				put("memory.stat", "anon 0\n")
				return
			}
			put("memory.stat", fmt.Sprintf("anon %d\nworkingset_refault_file %d\n", 1750<<20, pages))
			select {
			case <-quit:
				return
			case <-tick.C:
			}
		}
	}()
	return mem
}

// memoryStopCall runs a call in sb whose CLI runs hog, which never returns, while the job's memory is
// exhausted, then the shell line then, outside the sandbox, and another command. It checks what the agent
// reads and what the job log holds.
func memoryStopCall(t *testing.T, sb *jobSandbox, exe, hog, then string) {
	t.Helper()
	checkout, rec := itCheckout(t), t.TempDir()
	sb.Memory = incidentMemory(t, filepath.Join(rec, "hog.status"))
	claude := writeScript(t, "claude", cliHead+`say "" "`+hog+`"
"$prefix" "`+hog+`" > '`+rec+`/hog' 2>&1; echo $? > '`+rec+`/hog.status'
`+then+`
"$prefix" "echo after" > '`+rec+`/after' 2>&1; echo $? > '`+rec+`/after.status'
printf '{"type":"result","result":"ok"}\n'
`)
	var logs bytes.Buffer
	cli := &agent.ClaudeCLI{Bin: claude, HookExe: exe}
	if r := sandboxedRunner(cli, sb); r != cli || cli.Memory == nil || cli.Memory.Every != 0 || cli.Memory.After != 0 {
		t.Fatalf("runner = %#v, memory %+v; want the job's memory watched with the default times", r, cli.Memory)
	}
	cli.Memory.Every, cli.Memory.After = 20*time.Millisecond, 200*time.Millisecond
	res, err := cli.Run(context.Background(), agent.Request{
		Agent: agent.Agent{Name: "implementer", Timeout: time.Minute}, Task: "t", Dir: checkout,
		Log: slog.New(slog.NewJSONHandler(&logs, nil)).With("issue", 815, "agent", "implementer"),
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
	out, status := read("hog"), read("hog.status")
	for _, want := range []string{"the job's memory was exhausted", "The whole job has 1850 MiB", "run fewer parallel processes"} {
		if !strings.Contains(out, want) {
			t.Errorf("output = %q, want %q in it", out, want)
		}
	}
	if status != "124\n" || !strings.HasPrefix(out, "started\n") || strings.Contains(out, "time limit") {
		t.Errorf("status %q, output %q; want 124, its own line first and no time limit", status, out)
	}
	if out, status := read("after"), read("after.status"); out != "after\n" || status != "0\n" {
		t.Errorf("the next command: status %q, output %q", status, out)
	}
	var e struct {
		Msg, Agent, Reason, Limit, Used, Command string
		Issue                                    int
	}
	if err := json.Unmarshal(logs.Bytes(), &e); err != nil {
		t.Fatalf("log = %s: %v, want one entry", logs.String(), err)
	}
	if e.Msg != "agent command stopped" || e.Issue != 815 || e.Agent != "implementer" || e.Reason != "memory" || e.Limit != "1850 MiB" || e.Used != "1845 MiB" || e.Command != hog {
		t.Errorf("log entry %s", logs.String())
	}
}

// #815 AC-1, AC-2, AC-10, FR-2 to FR-4: one call, through the real prefix, whose command exhausts the
// memory. bwrap takes the command's child processes with it: TestSandboxIntegrationMemoryStop checks that
// for real.
func TestACallStopsTheCommandThatExhaustsTheMemory(t *testing.T) {
	sb, _ := testSandbox(t)
	memoryStopCall(t, sb, harnessExe(t), "echo started; exec sleep 600", ":")
}

// askFor asks for the stop of the one command registered beside config, once it is, as the runner does.
// It gives up once ended is closed.
func askFor(t *testing.T, config string, ended <-chan struct{}) {
	t.Helper()
	for {
		files, err := filepath.Glob(filepath.Join(filepath.Dir(config), "command-run-*.json"))
		if err != nil {
			t.Error(err)
			return
		}
		if len(files) == 1 {
			request := strings.TrimSuffix(files[0], ".json") + ".stop"
			if err := os.WriteFile(request+".tmp", []byte(`{"limit":1939865600,"used":1}`), 0o600); err != nil {
				t.Error(err)
			}
			if err := os.Rename(request+".tmp", request); err != nil {
				t.Error(err)
			}
			return
		}
		select {
		case <-ended:
			return
		case <-time.After(time.Millisecond):
		}
	}
}

// #815 AC-9, EC-5, EC-6: a command the kernel kills, and one that reaches its time limit, give their own
// outcome with the memory watched, also when a request comes after the time limit; the registration is gone.
func TestOtherEndsDoNotNameTheMemoryStop(t *testing.T) {
	for name, tc := range map[string]struct {
		command string
		limit   time.Duration
		ask     bool
		status  int // 0: stopped by the prefix
		reason  string
	}{
		"killed by the kernel": {command: "sh -c 'kill -9 $$'; exit $?", limit: time.Minute, status: 137},
		"itself killed":        {command: "kill -9 $$", limit: time.Minute, status: -1},
		"its time limit":       {command: "exec sleep 600", limit: 300 * time.Millisecond, ask: true, reason: agent.StopReasonTime},
		"the memory first":     {command: "exec sleep 600", limit: time.Minute, ask: true, reason: agent.StopReasonMemory},
	} {
		t.Run(name, func(t *testing.T) {
			sb, _ := testSandbox(t)
			sb.Memory, sb.CommandTimeout = &jobmem.Memory{Limit: 1850 << 20}, tc.limit
			config := writePrefixConfig(t, sb.hookSandbox())
			asked, ended := make(chan struct{}), make(chan struct{})
			go func() {
				defer close(asked)
				if tc.ask {
					askFor(t, config, ended)
				}
			}()
			var stderr bytes.Buffer
			err := runShellPrefix(context.Background(), config, t.TempDir(), t.TempDir(), []string{tc.command}, strings.NewReader(""), io.Discard, &stderr)
			close(ended)
			<-asked
			var stop *commandStopError
			if tc.reason != "" {
				if !errors.As(err, &stop) || stop.Reason != tc.reason || strings.Contains(stderr.String(), "memory") != (tc.reason == agent.StopReasonMemory) {
					t.Errorf("err = %v, stderr = %q; want the reason %s", err, stderr.String(), tc.reason)
				}
			} else {
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() != tc.status || strings.Contains(stderr.String(), "harness:") || len(stopRecords(t, config)) != 0 {
					t.Errorf("err = %v, stderr = %q; want its own status %d", err, stderr.String(), tc.status)
				}
			}
			if left, _ := filepath.Glob(filepath.Join(filepath.Dir(config), "command-run-*.json")); len(left) != 0 {
				t.Errorf("registrations left: %q", left)
			}
		})
	}
}

// #815 AC-6, AC-8, TD-11: a command registers only when the memory is watched, and a hook never does.
func TestWhatRegistersForTheMemoryStop(t *testing.T) {
	for name, tc := range map[string]struct {
		memory *jobmem.Memory
		want   string
	}{
		"watched":  {&jobmem.Memory{Limit: 1850 << 20}, "1\n"},
		"no limit": {nil, "0\n"},
	} {
		t.Run(name, func(t *testing.T) {
			sb, _ := testSandbox(t)
			sb.Memory = tc.memory
			cfg := sb.hookSandbox()
			config := writePrefixConfig(t, cfg)
			var stdout bytes.Buffer
			list := "ls '" + filepath.Dir(config) + "' | grep -c command-run- || true"
			if err := runShellPrefix(context.Background(), config, t.TempDir(), t.TempDir(), []string{list}, strings.NewReader(""), &stdout, io.Discard); err != nil || stdout.String() != tc.want {
				t.Errorf("registered while it runs: %q, %v; want %q", stdout.String(), err, tc.want)
			}
		})
	}

	// The Stop hook's check lists the directory of the prefix's configuration.
	sb, _ := testSandbox(t)
	sb.Memory = &jobmem.Memory{Limit: 1850 << 20}
	seen, dir := filepath.Join(t.TempDir(), "seen"), t.TempDir()
	hookConfig, _ := writeHookConfig(t, agent.HookChecks, []string{"ls '" + dir + "' > '" + seen + "'"}, time.Now().Add(time.Hour))
	cfg := sb.hookSandbox()
	cfg.HookConfig, cfg.HookCommand = hookConfig, "harness check-hook"
	b, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, agent.SandboxPrefixConfig)
	if err := os.WriteFile(config, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runShellPrefix(context.Background(), config, t.TempDir(), t.TempDir(), []string{cfg.HookCommand}, strings.NewReader(stopEvent("COMMIT: x")), io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(seen); err != nil || string(got) != agent.SandboxPrefixConfig+"\n" {
		t.Errorf("files during the hook's check = %q, %v; want no registration", got, err)
	}
}

// #815 AC-8, EC-1, NFR-3: a job with no limit, and one whose limit cannot be read, have no memory to watch,
// and the job log says why.
func TestJobMemory(t *testing.T) {
	for name, tc := range map[string]struct {
		root string
		want int64
		log  string
	}{
		"a limit":         {memoryRoot(t, "1939865600"), 1850 << 20, "1850 MiB"},
		"no limit":        {memoryRoot(t, "max"), 0, "no memory limit"},
		"cannot be read":  {memoryRoot(t, "?"), 0, "not known"},
		"no cgroup files": {t.TempDir(), 0, "not known"},
	} {
		var logs bytes.Buffer
		mem, limit := jobMemory(tc.root, slog.New(slog.NewTextHandler(&logs, nil)))
		if limit != tc.want || (mem != nil) != (tc.want > 0) || !strings.Contains(logs.String(), tc.log) {
			t.Errorf("%s: %+v, %d, log %s; want %d", name, mem, limit, logs.String(), tc.want)
		}
		sb, _ := testSandbox(t)
		sb.Memory = mem
		cli := &agent.ClaudeCLI{Env: []string{}}
		if sandboxedRunner(cli, sb); (cli.Memory != nil) != (tc.want > 0) || cli.HookSandbox.WatchMemory != (tc.want > 0) {
			t.Errorf("%s: the runner watches %+v, the prefix %t", name, cli.Memory, cli.HookSandbox.WatchMemory)
		}
	}
}
