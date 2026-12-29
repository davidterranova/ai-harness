package agent

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// collectLimit is how long an adopted process may stay a zombie (#697, NFR-1).
const collectLimit = 5 * time.Second

const okResult = `echo '{"type":"result","result":"done","num_turns":1}'` + "\n"

func collectCLI(t *testing.T, body string) *ClaudeCLI {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ncat >/dev/null\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return &ClaudeCLI{Bin: bin, WaitDelay: time.Second}
}

func collectRequest(t *testing.T, timeout time.Duration) Request {
	t.Helper()
	return Request{Agent: Agent{Name: "implementer", Model: "m", MaxTurns: 1, Timeout: timeout}, Dir: t.TempDir(), Task: "t"}
}

// collectFaster makes collect look every d, for one test.
func collectFaster(t *testing.T, d time.Duration) {
	t.Helper()
	old := collectEvery
	collectEvery = d
	t.Cleanup(func() { collectEvery = old })
}

// eventually fails the test unless cond holds within collectLimit.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(collectLimit); !cond(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("after %s, still not true: %s", collectLimit, what)
		}
	}
}

// collected says that pid is gone from the process table: a zombie is still in it.
func collected(pid int) bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

func isZombie(pid int) bool { return processes()[pid].zombie() }

func readPids(t *testing.T, file string, want int) []int {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var pids []int
	for _, f := range strings.Fields(string(raw)) {
		pid, err := strconv.Atoi(f)
		if err != nil {
			t.Fatal(err)
		}
		pids = append(pids, pid)
	}
	if len(pids) != want {
		t.Fatalf("%s holds the pids %v, want %d", file, pids, want)
	}
	return pids
}

// liveCall runs a call whose fake CLI runs body and then waits. It returns once body is done, with the
// call still in progress; release lets the CLI print its result and returns the error of Run.
func liveCall(t *testing.T, body string) (release func() error) {
	t.Helper()
	tmp := t.TempDir()
	up, proceed := filepath.Join(tmp, "up"), filepath.Join(tmp, "proceed")
	cli := collectCLI(t, body+"touch "+up+"\nwhile [ ! -e "+proceed+" ]; do sleep 0.01; done\n"+okResult)
	req := collectRequest(t, time.Minute)
	done := make(chan struct{})
	var runErr error
	go func() {
		defer close(done)
		_, runErr = cli.Run(context.Background(), req)
	}()
	release = func() error {
		if err := os.WriteFile(proceed, nil, 0o600); err != nil {
			t.Error(err)
		}
		<-done
		return runErr
	}
	t.Cleanup(func() { _ = release() })
	eventually(t, "the fake CLI is up", func() bool {
		select {
		case <-done:
			t.Fatalf("Run ended early: %v", runErr)
		default:
		}
		_, err := os.Stat(up)
		return err == nil
	})
	return release
}

// adopt starts a process that the engine adopts at once, as an orphan in a group of its own, and that
// runs until exit is called.
func adopt(t *testing.T) (pid int, exit func()) {
	t.Helper()
	startOwnGroup(exec.Command("true")) // makes the test process a subreaper
	release := filepath.Join(t.TempDir(), "exit")
	out, err := exec.Command("sh", "-c",
		`setsid sh -c 'while [ ! -e "$0" ]; do sleep 0.01; done' "$0" </dev/null >/dev/null 2>&1 & echo $!`, release).Output()
	if err != nil {
		t.Fatal(err)
	}
	pid, err = strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatal(err)
	}
	exit = func() {
		if err := os.WriteFile(release, nil, 0o600); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(func() {
		exit()
		if processes()[pid].ppid == os.Getpid() {
			var ws syscall.WaitStatus
			_, _ = syscall.Wait4(pid, &ws, 0, nil)
		}
	})
	eventually(t, "the engine adopted the orphan, in a group of its own", func() bool {
		st := processes()[pid]
		return st.ppid == os.Getpid() && st.pgid != syscall.Getpgrp()
	})
	return pid, exit
}

// #697, AC-1, AC-7, AC-8, EC-4, EC-5: the orphans that exit are collected while the CLI runs; the one
// still running is left alone until the call ends.
func TestRunCollectsTheOrphansThatExitDuringTheCall(t *testing.T) {
	tmp := t.TempDir()
	short, long := filepath.Join(tmp, "short"), filepath.Join(tmp, "long")
	release := liveCall(t, "for i in 1 2 3; do\n"+
		"  sh -c 'sleep 0.1 >/dev/null 2>&1 & echo $!' >>"+short+"\n"+ // double fork
		"  sh -c 'setsid sleep 0.1 >/dev/null 2>&1 & echo $!' >>"+short+"\n"+
		"done\n"+
		"sh -c 'setsid sleep 60 >/dev/null 2>&1 & echo $!' >"+long+"\n")
	for _, pid := range readPids(t, short, 6) {
		eventually(t, "the orphan "+strconv.Itoa(pid)+" is collected", func() bool { return collected(pid) })
	}
	running := readPids(t, long, 1)[0]
	if st, ok := processes()[running]; !ok || st.zombie() {
		t.Errorf("the running orphan (pid %d) did not survive the collection", running)
	}
	if err := release(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !collected(running) {
		t.Errorf("the running orphan (pid %d) outlived Run", running)
	}
}

// #697, AC-2, FR-2: a process adopted and exited between two calls is collected by the next one.
func TestRunCollectsAZombieFromBeforeTheCall(t *testing.T) {
	pid, exit := adopt(t)
	exit()
	eventually(t, "the orphan is a zombie", func() bool { return isZombie(pid) })
	release := liveCall(t, "")
	eventually(t, "the zombie from before the call is collected", func() bool { return collected(pid) })
	if err := release(); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

// #697, AC-5, AC-6, FR-3, EC-2, EC-3: a process the engine started before the call in a group of its
// own, and a git command it starts during the call, keep their exit status for their own Wait.
func TestRunLeavesTheExitStatusOfTheEnginesOwnChildren(t *testing.T) {
	collectFaster(t, 10*time.Millisecond)
	proceed := filepath.Join(t.TempDir(), "exit")
	early := exec.Command("sh", "-c", `while [ ! -e "$0" ]; do sleep 0.01; done; exit 3`, proceed)
	early.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := early.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = early.Process.Kill() })

	release := liveCall(t, "")
	if err := os.WriteFile(proceed, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	git := exec.Command("git", "--git-dir=/nonexistent", "rev-parse", "HEAD")
	if err := git.Start(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "both have exited", func() bool { return isZombie(early.Process.Pid) && isZombie(git.Process.Pid) })
	// Two orphans collected one after the other: at least one whole pass ran since both exited.
	for range 2 {
		pid, exit := adopt(t)
		exit()
		eventually(t, "the orphan is collected", func() bool { return collected(pid) })
	}
	for _, c := range []struct {
		name string
		cmd  *exec.Cmd
		code int
	}{{"process started before the call", early, 3}, {"git command", git, 128}} {
		err := c.cmd.Wait()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != c.code {
			t.Errorf("Wait of the %s = %v, want exit status %d", c.name, err, c.code)
		}
	}
	if err := release(); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

// #697, AC-3, AC-4, FR-3, EC-1: the CLI's exit status and output reach the caller however fast it
// exits, with the collector looking as often as it can.
func TestRunKeepsTheOutcomeOfACLIThatExitsAtOnce(t *testing.T) {
	orphan := "sh -c 'setsid sleep 0.1 >/dev/null 2>&1 &'\n"
	tests := []struct {
		name string
		body string
		code int // the CLI's exit status; 0 for a result
	}{
		{"a result", okResult, 0},
		{"a failure with no result, an orphan left", orphan + "exit 7\n", 7},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			collectFaster(t, 100*time.Microsecond)
			cli, req := collectCLI(t, tc.body), collectRequest(t, time.Minute)
			for i := range 50 {
				res, err := cli.Run(context.Background(), req)
				if tc.code == 0 {
					if err != nil || res.Text != "done" {
						t.Fatalf("call %d: Run = %q, %v; want the result", i, res.Text, err)
					}
					continue
				}
				var exitErr *exec.ExitError
				if !errors.As(err, &exitErr) || exitErr.ExitCode() != tc.code {
					t.Fatalf("call %d: Run = %v, want exit status %d", i, err, tc.code)
				}
			}
		})
	}
}

// #697, AC-9, FR-5, FR-6, EC-6: a call that times out leaves nothing it started behind.
func TestRunThatTimesOutLeavesNoAdoptedChild(t *testing.T) {
	collectFaster(t, 10*time.Millisecond)
	pids := filepath.Join(t.TempDir(), "pids")
	cli := collectCLI(t, "sh -c 'sleep 0.1 >/dev/null 2>&1 & echo $!' >>"+pids+"\n"+
		"sh -c 'setsid sleep 60 >/dev/null 2>&1 & echo $!' >>"+pids+"\n"+
		"sleep 60\n")
	_, err := cli.Run(context.Background(), collectRequest(t, 2*time.Second))
	var timeout *TimeoutError
	if !errors.As(err, &timeout) {
		t.Fatalf("Run = %v, want a TimeoutError", err)
	}
	for _, pid := range readPids(t, pids, 2) {
		if !collected(pid) {
			t.Errorf("the process %d the call left is still there: %+v", pid, processes()[pid])
		}
	}
}

// #697, AC-10, FR-5, EC-7: a CLI that cannot start leaves no collector behind.
func TestRunThatCannotStartStopsCollecting(t *testing.T) {
	collectFaster(t, 10*time.Millisecond)
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := (&ClaudeCLI{Bin: bin}).Run(context.Background(), collectRequest(t, time.Minute))
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("Run = %v, want a permission error", err)
	}
	pid, exit := adopt(t)
	exit()
	eventually(t, "the orphan is a zombie", func() bool { return isZombie(pid) })
	time.Sleep(20 * collectEvery) // nothing to wait for: the assertion is that no pass runs
	if !isZombie(pid) {
		t.Errorf("the orphan %d was collected with no call running", pid)
	}
}

// #697, AC-11, EC-8: with no process listing, the call goes on.
func TestRunGoesOnWithoutAProcessListing(t *testing.T) {
	old := procDir
	procDir = t.TempDir()
	t.Cleanup(func() { procDir = old })
	res, err := collectCLI(t, okResult).Run(context.Background(), collectRequest(t, time.Minute))
	if err != nil || res.Text != "done" {
		t.Fatalf("Run = %q, %v; want the result", res.Text, err)
	}
}
