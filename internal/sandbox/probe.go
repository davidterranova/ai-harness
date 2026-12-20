package sandbox

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
)

// Error is why the sandbox cannot start: its cause and the fix, both safe to post on a ticket (they
// hold no environment value, NFR-2).
type Error struct {
	Cause string
	Fix   string
}

func (e *Error) Error() string { return "the sandbox cannot start: " + e.Cause + ". " + e.Fix }

// System is what Probe needs of the machine, injectable for tests.
type System struct {
	GOOS     string
	LookPath func(string) (string, error)
	// Run runs path with args and returns its combined output.
	Run func(ctx context.Context, path string, args []string) ([]byte, error)
}

// HostSystem is the real machine.
func HostSystem() System {
	return System{
		GOOS:     runtime.GOOS,
		LookPath: exec.LookPath,
		Run: func(ctx context.Context, path string, args []string) ([]byte, error) {
			cmd := exec.CommandContext(ctx, path, args...)
			cmd.Env = FilterEnv(os.Environ(), []string{"PATH"})
			return cmd.CombinedOutput()
		},
	}
}

// Probe checks that the sandbox can start (TD-9): the OS, bwrap, and a bwrap run of `true` with the
// namespaces and mounts of spec (its Args and Exe are replaced). It makes no network call. It returns
// spec's Bwrap filled in, or a *Error.
func Probe(ctx context.Context, sys System, spec Spec) (string, error) {
	if sys.GOOS != "linux" {
		return "", &Error{
			Cause: "agents need a Linux runner, and this one runs " + sys.GOOS,
			Fix:   "Set runners.agent.runs_on in .ai-harness/project.yaml to a Linux runner.",
		}
	}
	path, err := sys.LookPath(Bwrap)
	if err != nil {
		return "", &Error{
			Cause: "bwrap is not installed on the runner",
			Fix:   "Install the bubblewrap package in the runner image, or add its install to runners.agent.setup in .ai-harness/project.yaml.",
		}
	}
	spec.Bwrap = path
	args := spec.BwrapArgs()
	// The real policy's namespaces and mounts, but `true` instead of sandbox-exec.
	if i := slicesIndex(args, "--"); i >= 0 {
		args = append(args[:i:i], "--", "true")
	}
	out, err := sys.Run(ctx, path, args)
	if err == nil {
		return path, nil
	}
	return "", classify(out, err)
}

// slicesIndex is the first index of v in s: the bwrap separator comes before the command's own.
func slicesIndex(s []string, v string) int { return slices.Index(s, v) }

// userNSMarks are bwrap's messages when user namespaces are denied.
var userNSMarks = []string{
	"No permission to create",
	"setting up uid map",
	"Creating new namespace failed",
	"user namespace",
	"Operation not permitted",
}

func classify(out []byte, err error) *Error {
	msg := strings.TrimSpace(string(bytes.TrimSpace(out)))
	if len(msg) > 300 {
		msg = msg[:300]
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return &Error{Cause: "bwrap did not run: " + err.Error(), Fix: "Check that bwrap can run on the runner."}
	}
	for _, m := range userNSMarks {
		if strings.Contains(msg, m) {
			return &Error{
				Cause: "the runner denies user namespaces (bwrap: " + msg + ")",
				Fix: "Allow unprivileged user namespaces on the runner: set kernel.apparmor_restrict_unprivileged_userns=0 (Ubuntu 24.04), " +
					"a user.max_user_namespaces above 0, or, in a job container, the seccomp or AppArmor option that allows them.",
			}
		}
	}
	return &Error{Cause: "bwrap failed: " + msg, Fix: "Check that bwrap can create its namespaces on the runner."}
}
