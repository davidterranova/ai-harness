package agent

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// prSetChildSubreaper is PR_SET_CHILD_SUBREAPER of prctl(2).
const prSetChildSubreaper = 36

var subreaper sync.Once

// startOwnGroup makes the engine a child subreaper, once for the process, so that a process the CLI
// leaves behind is reparented to the engine and not to init, and starts cmd in a process group of its
// own (#445, FR-12).
func startOwnGroup(cmd *exec.Cmd) {
	subreaper.Do(func() {
		// Without it, an orphan goes to init and only the process group is killed: the engine still
		// kills what it can see, so the call goes on.
		_, _, _ = syscall.RawSyscall(syscall.SYS_PRCTL, prSetChildSubreaper, 1, 0)
	})
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

// running are the CLI processes of calls still in progress: reap and collectExited leave them, and
// what they started, alone.
var running sync.Map

// starting is held from the start of a CLI until it is in running, and during each pass of
// collectExited, so that no pass takes a CLI for an orphan, however fast it exits.
var starting sync.Mutex

// start starts the CLI of a call and records it in running.
func start(cmd *exec.Cmd) error {
	starting.Lock()
	defer starting.Unlock()
	if err := cmd.Start(); err != nil {
		return err
	}
	running.Store(cmd.Process.Pid, true)
	return nil
}

func untrack(pid int) { running.Delete(pid) }

// strays are the engine's live children outside its own process group: the CLI of a call, the sandbox
// of a check (which runs in a group of its own), and an orphan a call left, reparented to the engine as
// a subreaper. runAndReap takes them before it starts the CLI, so collect and reap leave alone every one
// that was there before the call. A zombie is no stray: nothing else waits for it (#697).
func strays() map[int]bool {
	self, group := os.Getpid(), syscall.Getpgrp()
	out := map[int]bool{}
	for p, st := range processes() {
		if st.ppid == self && st.pgid != group && !st.zombie() {
			out[p] = true
		}
	}
	return out
}

// collectEvery is how often collect looks for orphans that have exited.
var collectEvery = time.Second

// collect waits for the orphans the engine adopted that have exited, so that they do not stay zombies
// for as long as a call runs: once before it returns, then every collectEvery until stop is called.
// When stop returns, no pass runs any more (#697).
func collect(before map[int]bool) (stop func()) {
	collectExited(before)
	quit, done := make(chan struct{}), make(chan struct{})
	tick := time.NewTicker(collectEvery)
	go func() {
		defer close(done)
		defer tick.Stop()
		for {
			select {
			case <-quit:
				return
			case <-tick.C:
				collectExited(before)
			}
		}
	}()
	return func() {
		close(quit)
		<-done
	}
}

// collectExited waits, once, for each zombie child of the engine that reap would take after the call:
// outside the engine's group (git waits for its own), not a stray from before the call (before) and not
// the CLI of a call. It signals nothing. It names each pid, never any child, so that os/exec keeps the
// exit status of what the engine started.
func collectExited(before map[int]bool) {
	starting.Lock()
	defer starting.Unlock()
	self, group := os.Getpid(), syscall.Getpgrp()
	for p, st := range processes() {
		if _, live := running.Load(p); st.zombie() && st.ppid == self && st.pgid != group && !live && !before[p] {
			var ws syscall.WaitStatus
			// An error means the zombie is gone already: there is nothing left to collect.
			_, _ = syscall.Wait4(p, &ws, syscall.WNOHANG, nil)
		}
	}
}

// reap kills every process the call left alive once the CLI (pid) has exited, whatever the outcome:
// its process group, then each orphan the engine, as a subreaper, was given during the call (a child of
// the engine outside the engine's own process group that was not one before the call, which is how a
// process left by the CLI after setsid or a double fork arrives), and every descendant of one, until
// none is left. Never touched: the engine's own children in its group (git), the strays that were there
// before the call (before), and the CLI of another call in progress. The engine starts no other process
// outside its group while a call runs: its runs, checks and git commands are sequential, and its only
// goroutines are the egress and credential proxies, which start no process. When reap returns, nothing
// the call started is alive (FR-12, EC-7).
func reap(pid int, before map[int]bool) {
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
	self, group := os.Getpid(), syscall.Getpgrp()
	for range 100 { // a bound against a process that forks as fast as it is killed
		procs := processes()
		victims := map[int]bool{}
		for p, st := range procs {
			if _, live := running.Load(p); st.ppid == self && st.pgid != group && !live && !before[p] {
				victims[p] = true
			}
		}
		if len(victims) == 0 {
			return
		}
		for grew := true; grew; {
			grew = false
			for p, st := range procs {
				if victims[st.ppid] && !victims[p] {
					victims[p], grew = true, true
				}
			}
		}
		for p := range victims {
			_ = syscall.Kill(p, syscall.SIGKILL)
		}
		for p := range victims {
			if procs[p].ppid == self {
				var ws syscall.WaitStatus
				_, _ = syscall.Wait4(p, &ws, 0, nil) // reaps the zombie the kill left
			}
		}
	}
}

type procStat struct {
	state      byte
	ppid, pgid int
}

// zombie says that the process has exited and waits for its parent to collect it.
func (s procStat) zombie() bool { return s.state == 'Z' }

// procDir is where processes reads; a test points it elsewhere.
var procDir = "/proc"

// processes maps the pid of each process of /proc to its state, its parent's pid and its process group.
func processes() map[int]procStat {
	out := map[int]procStat{}
	entries, err := os.ReadDir(procDir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join(procDir, e.Name(), "stat"))
		if err != nil {
			continue // it has exited since
		}
		// pid (comm) state ppid pgrp …: comm may hold spaces and parentheses, so read after the last ')'.
		i := bytes.LastIndexByte(b, ')')
		if i < 0 {
			continue
		}
		f := bytes.Fields(b[i+1:])
		if len(f) < 3 {
			continue
		}
		ppid, err1 := strconv.Atoi(string(f[1]))
		pgid, err2 := strconv.Atoi(string(f[2]))
		if err1 == nil && err2 == nil {
			out[pid] = procStat{state: f[0][0], ppid: ppid, pgid: pgid}
		}
	}
	return out
}
