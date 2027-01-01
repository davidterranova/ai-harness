package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// lookedAt is a clock a test moves, which counts how often it is read.
type lookedAt struct {
	mu    sync.Mutex
	t     time.Time
	reads int
}

func (c *lookedAt) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reads++
	return c.t
}

func (c *lookedAt) pass(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t, c.reads = c.t.Add(d), 0
}

// looked tells whether the clock was read n times since pass.
func (c *lookedAt) looked(n int) func() bool {
	return func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.reads >= n
	}
}

func fileExists(path string) func() bool {
	return func() bool { _, err := os.Stat(path); return err == nil }
}

// until fails the test unless cond holds within a minute.
func until(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(time.Minute); !cond(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("still not true: %s", what)
		}
	}
}

// waitingCheck is a project check that says it has started, then waits for the file go in the checkout.
const waitingCheck = "touch started; while [ ! -e go ]; do sleep 0.05; done"

// #813 AC-4, AC-5, FR-4, EC-4: a call whose real Stop hook, run through the shell prefix, lasts longer than
// the silence limit completes when the CLI goes on, and stalls when the CLI then stays silent.
func TestALongStopHookIsNoStall(t *testing.T) {
	for name, tc := range map[string]struct {
		after  string
		silent bool
	}{
		"the CLI goes on":      {`printf '{"type":"result","result":"ok"}\n'`, false},
		"the CLI stays silent": {"exec sleep 600", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel() // each waits for a few looks of its call's watch, one a second
			sb, _ := testSandbox(t)
			checkout, clock := t.TempDir(), &lookedAt{t: time.Now()}
			claude := writeScript(t, "claude", cliHead+`hook=$(sed -n 's/.*"command":"\([^"]*\)".*/\1/p' "$2")
say "" "make"
echo '`+stopEvent("COMMIT: x")+`' | "$prefix" "$hook" > hook.out 2>&1
echo $? > hooked.tmp; mv hooked.tmp hooked
`+tc.after+"\n")
			cli := &agent.ClaudeCLI{Bin: claude, HookExe: harnessExe(t), HookSandbox: sb.hookSandbox(), Now: clock.now}
			done := make(chan error, 1)
			go func() {
				_, err := cli.Run(context.Background(), agent.Request{Agent: agent.Agent{Name: "implementer", Timeout: 30 * time.Minute}, Task: "t", Dir: checkout,
					StopHook: &agent.StopHook{Mode: agent.HookChecks, Checks: []string{waitingCheck}}})
				done <- err
			}()
			until(t, "the check has started", fileExists(filepath.Join(checkout, "started")))
			clock.pass(time.Hour)
			until(t, "the watch has looked twice while the hook ran", clock.looked(4)) // at most two reads a look
			if err := os.WriteFile(filepath.Join(checkout, "go"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if tc.silent {
				until(t, "the hook has ended", fileExists(filepath.Join(checkout, "hooked")))
				if out, err := os.ReadFile(filepath.Join(checkout, "hook.out")); err != nil || len(out) != 0 {
					t.Errorf("the hook printed %q (%v), want the stop allowed", out, err)
				}
				clock.pass(0)
				until(t, "the watch has seen that the hook has ended", clock.looked(4))
				clock.pass(12 * time.Minute)
			}
			err := <-done
			if stalled := errors.As(err, new(*agent.StalledError)); stalled != tc.silent || !tc.silent && err != nil {
				t.Errorf("Run: %v, want a stall: %t", err, tc.silent)
			}
		})
	}
}

// #813 TD-4: a Stop hook that is killed does not keep its lock, though a check it started lives on.
func TestAKilledStopHookFreesItsLock(t *testing.T) {
	config, _ := writeHookConfig(t, agent.HookChecks, []string{waitingCheck}, time.Now().Add(time.Hour))
	cfg, err := agent.ReadHookConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.WriteFile(filepath.Join(cfg.Dir, "go"), nil, 0o600) }) // ends the check
	hook := exec.Command(harnessExe(t), "check-hook", "--config", config)
	hook.Stdin = strings.NewReader(stopEvent("COMMIT: x"))
	if err := hook.Start(); err != nil {
		t.Fatal(err)
	}
	until(t, "the check has started", fileExists(filepath.Join(cfg.Dir, "started")))
	taken := make(chan error, 1)
	go func() {
		release, err := agent.HoldHookLock(config)
		if err == nil {
			release()
		}
		taken <- err
	}()
	select {
	case err := <-taken:
		t.Fatalf("the lock was free while the hook ran (%v)", err)
	case <-time.After(100 * time.Millisecond):
	}
	if err := hook.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = hook.Wait() // killed
	select {
	case err := <-taken:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Minute):
		t.Fatal("the lock of a killed hook is still held")
	}
}
