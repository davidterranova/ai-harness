package agent

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// #445, FR-12, EC-7: a process the CLI leaves running, even after setsid, is gone when Run returns.
func TestRunKillsWhatTheCallLeftRunning(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "pid")
	bin := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\ncat >/dev/null\n" +
		"setsid sh -c 'echo $$ > " + pidFile + ".tmp; mv " + pidFile + ".tmp " + pidFile + "; while :; do touch late; sleep 0.05; done' </dev/null >/dev/null 2>&1 &\n" +
		"while [ ! -s " + pidFile + " ]; do sleep 0.01; done\n" +
		`echo '{"type":"result","result":"done","num_turns":1}'` + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cli := &ClaudeCLI{Bin: bin, WaitDelay: time.Second}
	req := Request{Agent: Agent{Name: "implementer", Model: "m", MaxTurns: 1, Timeout: time.Minute}, Dir: dir, Task: "t"}
	if _, err := cli.Run(context.Background(), req); err != nil {
		t.Fatalf("Run: %v", err)
	}
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("the process the call left (pid %d) is still alive: kill 0 = %v", pid, err)
	}
	_ = os.Remove(filepath.Join(dir, "late"))
	if _, err := os.Stat(filepath.Join(dir, "late")); err == nil {
		t.Error("something still writes to the checkout after Run returned")
	}
}

// #445, FR-12: the reap after a call kills only what the call left. A git child the engine starts
// during the call (in the engine's process group) and a process the engine started in a group of its
// own before the call (a check's sandbox) are both alive after Run returns.
func TestRunSparesTheEnginesOwnChildren(t *testing.T) {
	tmp := t.TempDir()
	started, proceed := filepath.Join(tmp, "started"), filepath.Join(tmp, "proceed")
	for _, f := range []string{started, proceed} {
		if err := syscall.Mkfifo(f, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Before the call: a process in a group of its own, as the check runner starts its sandbox.
	early := exec.Command("sleep", "60")
	early.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := early.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = early.Process.Kill(); _ = early.Wait() })

	bin := filepath.Join(tmp, "claude")
	script := "#!/bin/sh\ncat >/dev/null\n" +
		"echo up > " + started + "\n" +
		"read x < " + proceed + "\n" +
		`echo '{"type":"result","result":"done","num_turns":1}'` + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cli := &ClaudeCLI{Bin: bin, WaitDelay: time.Second}
	req := Request{Agent: Agent{Name: "implementer", Model: "m", MaxTurns: 1, Timeout: time.Minute}, Dir: t.TempDir(), Task: "t"}
	done := make(chan error, 1)
	go func() { _, err := cli.Run(context.Background(), req); done <- err }()

	if _, err := os.ReadFile(started); err != nil { // blocks until the fake CLI runs
		t.Fatal(err)
	}
	// During the call: a long-running git child of the engine, as gitops starts them.
	git := exec.Command("git", "cat-file", "--batch")
	stdin, err := git.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := git.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stdin.Close(); _ = git.Process.Kill(); _ = git.Wait() })
	if err := os.WriteFile(proceed, []byte("go\n"), 0o600); err != nil { // lets the fake CLI end
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Run: %v", err)
	}
	for name, p := range map[string]*os.Process{"git started during the call": git.Process, "process started before the call": early.Process} {
		if err := p.Signal(syscall.Signal(0)); err != nil {
			t.Errorf("the %s (pid %d) was killed: %v", name, p.Pid, err)
		}
	}
}

// #445, NFR-1, EC-11: general Bash never runs without the job's sandbox.
func TestRunRefusesGeneralBashWithoutTheSandbox(t *testing.T) {
	cli := &ClaudeCLI{Bin: "/nonexistent/claude"}
	req := Request{Agent: Agent{Name: "reviewer", Allow: []string{"Read", GeneralBash}, Timeout: time.Minute}, Dir: t.TempDir()}
	_, err := cli.Run(context.Background(), req)
	if !CannotStart(err) || !strings.Contains(err.Error(), "general Bash") {
		t.Fatalf("Run = %v, want a StartError about general Bash", err)
	}
}
