package agent

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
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

// running are the CLI processes of calls still in progress: reap leaves them, and what they started,
// alone.
var running sync.Map

func track(pid int)   { running.Store(pid, true) }
func untrack(pid int) { running.Delete(pid) }

// strays are the engine's children outside its own process group: the CLI of a call, the sandbox of
// a check (which runs in a group of its own), and an orphan a call left, reparented to the engine as a
// subreaper. runAndReap takes them before it starts the CLI, so reap leaves alone every one that was
// there before the call.
func strays() map[int]bool {
	self, group := os.Getpid(), syscall.Getpgrp()
	out := map[int]bool{}
	for p, st := range processes() {
		if st.ppid == self && st.pgid != group {
			out[p] = true
		}
	}
	return out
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

type procStat struct{ ppid, pgid int }

// processes maps the pid of each process of /proc to its parent's pid and its process group.
func processes() map[int]procStat {
	out := map[int]procStat{}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return out
	}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "stat"))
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
			out[pid] = procStat{ppid: ppid, pgid: pgid}
		}
	}
	return out
}
