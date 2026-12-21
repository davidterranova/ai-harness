package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"time"
)

// CallFiles are the per-call files of a call in the job's sandbox, written by the same writer as a real
// call's (ClaudeCLI.Run): the preflight runs its commands through their shell prefix (#474, FR-3).
type CallFiles struct {
	h   *hookFiles
	dir string
}

// WriteCallFiles writes the files a call of req in the job's sandbox sb gets, exactly as ClaudeCLI.Run
// writes them: the settings, the sandbox configuration and the shell prefix script. exe is the harness
// executable the prefix runs. Remove deletes them.
func WriteCallFiles(ctx context.Context, req Request, exe string, sb *HookSandbox) (*CallFiles, error) {
	if sb == nil {
		return nil, errors.New("write a call's files: the call has no sandbox, so no shell prefix")
	}
	h, err := writeHookFiles(ctx, req, exe, sb)
	if err != nil {
		return nil, err
	}
	return &CallFiles{h: h, dir: req.Dir}, nil
}

// Remove deletes the call's files.
func (f *CallFiles) Remove() {
	if f != nil {
		f.h.remove()
	}
}

// ShellPrefix is the call's shell prefix, run as the CLI runs it, with env as the environment of the
// prefix (TMPDIR and CLAUDE_CODE_TMPDIR are set to the call's own directory, as for the CLI).
func (f *CallFiles) ShellPrefix(env []string) ShellPrefix {
	return ShellPrefix{Path: f.h.prefix, Dir: f.dir, Tmp: f.h.tmp, Env: env}
}

// ShellPrefix is how the Claude CLI runs a Bash command of a call in the job's sandbox: the program
// CLAUDE_CODE_SHELL_PREFIX names, as one program, with the command as its only argument.
type ShellPrefix struct {
	// Path is the program, as CLAUDE_CODE_SHELL_PREFIX holds it: one path, never split into arguments.
	Path string
	// Dir is the checkout, the working directory.
	Dir string
	// Tmp is the call's temporary directory.
	Tmp string
	// Env is the prefix's environment; the engine's when nil.
	Env []string
}

// prefixWaitDelay is how long Run waits, once its context ends, for the output of a process the
// killed prefix left behind.
const prefixWaitDelay = 2 * time.Second

// Run runs command through the prefix and returns its combined output. The prefix runs in a process
// group of its own, killed whole when ctx ends. An error carries the exit status.
func (p ShellPrefix) Run(ctx context.Context, command string) (string, error) {
	cmd := exec.CommandContext(ctx, p.Path, command)
	cmd.Dir = p.Dir
	env := p.Env
	if env == nil {
		env = os.Environ()
	}
	if p.Tmp != "" {
		env = append(slices.Clone(env), "TMPDIR="+p.Tmp, "CLAUDE_CODE_TMPDIR="+p.Tmp)
	}
	cmd.Env = env
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = prefixWaitDelay
	err := cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) && ctx.Err() == nil {
		err = nil // the command passed; a leftover process only kept the output open
	}
	if err != nil {
		return out.String(), fmt.Errorf("run %q through the shell prefix: %w", command, err)
	}
	return out.String(), nil
}
