//go:build !linux

package agent

import (
	"os/exec"
	"syscall"
)

// startOwnGroup starts cmd in a process group of its own. Outside Linux the engine cannot be a child
// subreaper, so only that group is killed after a call (#445, FR-12); agent jobs run on Linux.
func startOwnGroup(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

func track(int)   {}
func untrack(int) {}

// strays is nil: outside Linux, reap kills the CLI's process group only.
func strays() map[int]bool { return nil }

// reap kills the CLI's process group.
func reap(pid int, _ map[int]bool) {
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
}
