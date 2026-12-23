package sandbox

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ReadOnlyPath is a path of the checkout a command cannot write, whether or not it exists.
type ReadOnlyPath struct {
	// Name is the path relative to the checkout.
	Name string
	// Dir tells whether it is a directory; it sets what covers it when it is missing.
	Dir bool
}

// ReadOnlyInCheckout are the paths of the checkout a command cannot write (FR-11): the Claude
// settings, and the git configuration and hooks the engine's own git would run.
var ReadOnlyInCheckout = []ReadOnlyPath{{".claude", true}, {".git/config", false}, {".git/hooks", true}}

// Bwrap is the name of the bubblewrap executable, looked up on PATH.
const Bwrap = "bwrap"

// Spec is one sandboxed command.
type Spec struct {
	// Bwrap is the path of bwrap.
	Bwrap string
	// Exe is the harness executable, run inside as `sandbox-exec`; it is bound read-only.
	Exe string
	// Policy gives the environment allowlist.
	Policy Policy
	// Env is the engine's environment, filtered through Policy.Env.
	Env []string
	// Set are variables the engine sets itself (KEY=VALUE), such as the run's HARNESS_BASE. They are not
	// filtered through Policy.Env and come after Env, so they override an inherited value of the same name.
	Set []string
	// Dir is the checkout: writable, the command's working directory.
	Dir string
	// Tmp is the call's own temporary directory: writable, TMPDIR.
	Tmp string
	// Caches are the toolchain caches the engine resolved outside the sandbox: writable.
	Caches []string
	// Hidden are covered by an empty tmpfs: the engine's run directory, the Claude configuration and
	// the host's temporary directory (HiddenPaths).
	Hidden []string
	// ReadOnly are paths outside the checkout bound read-only at their own path over the hidden ones,
	// with --ro-bind-try: one missing when the command starts is skipped, and the command still runs.
	ReadOnly []string
	// Socket is the egress proxy's Unix socket, the one socket bound in.
	Socket string
	// Args is the command and its arguments.
	Args []string
}

// HiddenPaths are the paths covered by an empty tmpfs for a job: the host's temporary directory hostTmp
// (over which the call's own temporary directory is bound), the engine's run directory, and the Claude
// configuration of home. hostTmp is the engine's os.TempDir() at the job's start, passed in: a process
// the CLI starts has TMPDIR set to the call's own directory, so its os.TempDir() is not the host's. A
// path missing when the command starts is left out (FR-22): bwrap cannot make a mount point on the
// read-only root, and the sandbox cannot create the path either. It is decided per command, so a
// ~/.claude the CLI creates later in the job is covered.
func HiddenPaths(hostTmp, runDir, home string) []string {
	h := []string{hostTmp, runDir}
	if home != "" {
		h = append(h, filepath.Join(home, ".claude"), filepath.Join(home, ".config", "claude"))
	}
	var out []string
	for _, p := range h {
		if p == "" {
			continue
		}
		if _, err := os.Lstat(p); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// BwrapArgs is the bwrap argument list of spec, without bwrap itself. The order matters: the root is bound
// read-only, the hidden paths get a tmpfs, then the writable paths, then the read-only paths outside
// the checkout (ReadOnly), then those of the checkout, then the socket and the harness executable are
// bound over them.
func (s Spec) BwrapArgs() []string {
	a := []string{
		"--unshare-user", "--unshare-pid", "--unshare-ipc", "--unshare-net", "--unshare-uts", "--unshare-cgroup-try",
		"--die-with-parent", "--new-session",
		"--ro-bind", "/", "/",
		"--proc", "/proc", "--dev", "/dev",
	}
	for _, h := range s.Hidden {
		a = append(a, "--tmpfs", h)
	}
	for _, w := range append([]string{s.Dir, s.Tmp}, s.Caches...) {
		if w != "" {
			a = append(a, "--bind", w, w)
		}
	}
	for _, r := range s.ReadOnly {
		if r != "" {
			a = append(a, "--ro-bind-try", r, r)
		}
	}
	a = append(a, readOnlyArgs(s.Dir)...)
	if s.Socket != "" {
		a = append(a, "--bind", s.Socket, s.Socket)
	}
	if s.Exe != "" {
		a = append(a, "--ro-bind", s.Exe, s.Exe)
	}
	a = append(a, "--clearenv")
	for _, kv := range FilterEnv(s.Env, s.Policy.Env) {
		k, v, _ := strings.Cut(kv, "=")
		a = append(a, "--setenv", k, v)
	}
	for _, kv := range s.Set {
		if k, v, ok := strings.Cut(kv, "="); ok {
			a = append(a, "--setenv", k, v)
		}
	}
	proxy := "http://" + ProxyAddr
	a = append(a,
		"--setenv", "HTTPS_PROXY", proxy, "--setenv", "HTTP_PROXY", proxy,
		"--setenv", "https_proxy", proxy, "--setenv", "http_proxy", proxy,
		"--setenv", "NO_PROXY", "", "--setenv", "no_proxy", "",
		"--setenv", "TMPDIR", s.Tmp,
		"--chdir", s.Dir,
		"--", s.Exe, "sandbox-exec", "--socket", s.Socket, "--",
	)
	return append(a, s.Args...)
}

// readOnlyArgs makes each path of ReadOnlyInCheckout read-only, existing or not (FR-11): an existing one
// is bound read-only over itself, so bwrap fails, and the command with it, when it cannot be; a missing
// directory gets an empty read-only tmpfs, and a missing file /dev/null, so a command cannot create it
// in the writable checkout. A path under a missing parent is skipped when the parent is not a
// directory: nothing can be created under it, and a checkout with no .git directory gets none.
func readOnlyArgs(dir string) []string {
	var a []string
	for _, r := range ReadOnlyInCheckout {
		p := filepath.Join(dir, r.Name)
		if parent := filepath.Dir(p); parent != filepath.Clean(dir) {
			if st, err := os.Stat(parent); err != nil || !st.IsDir() {
				continue
			}
		}
		_, err := os.Lstat(p)
		switch {
		case err == nil || !errors.Is(err, fs.ErrNotExist):
			a = append(a, "--ro-bind", p, p)
		case r.Dir:
			a = append(a, "--tmpfs", p, "--remount-ro", p)
		default:
			a = append(a, "--ro-bind", os.DevNull, p)
		}
	}
	return a
}

// Command is the exec.Cmd of spec: bwrap, which runs `harness sandbox-exec` inside.
func Command(ctx context.Context, spec Spec) *exec.Cmd {
	cmd := exec.CommandContext(ctx, spec.Bwrap, spec.BwrapArgs()...)
	cmd.Dir = spec.Dir
	// bwrap itself gets no credential either: --clearenv covers the command, this covers bwrap.
	cmd.Env = FilterEnv(spec.Env, []string{"PATH"})
	return cmd
}

// BaseVar is the variable that names the run's base to a command: origin/<the branch the run's pull
// request targets> (#461). The engine sets it (Spec.Set); it is not in EnvAllowed, so an inherited value
// never passes (NFR-1).
const BaseVar = "HARNESS_BASE"

// BaseEnv is the engine-set variable of the run's base branch: HARNESS_BASE=origin/<base>; none when base
// is empty (EC-5).
func BaseEnv(base string) []string {
	if base == "" {
		return nil
	}
	return []string{BaseVar + "=origin/" + base}
}

// FilterEnv keeps the variables of env named in allowed.
func FilterEnv(env, allowed []string) []string {
	var out []string
	for _, kv := range env {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		for _, n := range allowed {
			if k == n {
				out = append(out, kv)
				break
			}
		}
	}
	return out
}
