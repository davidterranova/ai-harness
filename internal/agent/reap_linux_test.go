package agent

import (
	"context"
	"errors"
	"os"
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

// #445, NFR-1, EC-11: general Bash never runs without the job's sandbox.
func TestRunRefusesGeneralBashWithoutTheSandbox(t *testing.T) {
	cli := &ClaudeCLI{Bin: "/nonexistent/claude"}
	req := Request{Agent: Agent{Name: "reviewer", Allow: []string{"Read", GeneralBash}, Timeout: time.Minute}, Dir: t.TempDir()}
	_, err := cli.Run(context.Background(), req)
	if !CannotStart(err) || !strings.Contains(err.Error(), "general Bash") {
		t.Fatalf("Run = %v, want a StartError about general Bash", err)
	}
}
