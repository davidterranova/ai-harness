package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/sandbox"
)

// FR-23: the checksum database's state under the first GOPATH entry is writable, next to the caches.
func TestGoCaches(t *testing.T) {
	tests := []struct {
		lines, want []string
	}{
		{[]string{"/c/build", "/c/mod", "/go"}, []string{"/c/build", "/c/mod", "/go/pkg/sumdb"}},
		{[]string{"/c/build", "/c/mod", "/a" + string(os.PathListSeparator) + "/b"}, []string{"/c/build", "/c/mod", "/a/pkg/sumdb"}},
		{[]string{"/c/build", "", ""}, []string{"/c/build"}},
	}
	for _, tt := range tests {
		if got := goCaches(tt.lines); !slices.Equal(got, tt.want) {
			t.Errorf("goCaches(%v) = %v, want %v", tt.lines, got, tt.want)
		}
	}
}

// TD-3: sandboxedRunner gives the CLI the credential proxy's URL and nonce, never the credential.
func TestSandboxedRunnerProxiesTheCredential(t *testing.T) {
	sb := &jobSandbox{}
	defer func() {
		if sb.Cred != nil {
			_ = sb.Cred.Close()
		}
	}()
	cli := &agent.ClaudeCLI{Auth: agent.AuthOAuthToken, Env: []string{"CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-x"}}
	if r := sandboxedRunner(cli, sb); r != cli {
		t.Fatalf("runner = %#v", r)
	}
	if cli.Proxy == nil || cli.Proxy.Nonce == "" || strings.Contains(cli.Proxy.Nonce, "sk-ant") || !strings.HasPrefix(cli.Proxy.BaseURL, "http://127.0.0.1:") {
		t.Fatalf("proxy = %+v", cli.Proxy)
	}
}

// NFR-4: the shell prefix fails without a readable sandbox configuration, and runs nothing.
func TestShellPrefixFailsClosed(t *testing.T) {
	err := runShellPrefix(context.Background(), filepath.Join(t.TempDir(), "missing.json"), t.TempDir(), t.TempDir(), []string{"true"}, strings.NewReader(""), io.Discard, io.Discard)
	if err == nil {
		t.Fatal("ran without a sandbox configuration")
	}
}

// fakeBwrap writes a bwrap stand-in that records its arguments in the returned log and runs the
// command after `sandbox-exec … --` with only PATH, as --clearenv would.
func fakeBwrap(t *testing.T) (path, argsLog string) {
	t.Helper()
	dir := t.TempDir()
	argsLog = filepath.Join(dir, "args")
	path = filepath.Join(dir, "bwrap")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + argsLog + "'\n" +
		"while [ \"$1\" != \"--\" ]; do shift; done; shift\n" +
		"while [ \"$1\" != \"--\" ]; do shift; done; shift\n" +
		"exec env -i PATH=\"$PATH\" \"$@\"\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path, argsLog
}

// testSandbox is a job sandbox that runs through fakeBwrap.
func testSandbox(t *testing.T, extra ...string) (*jobSandbox, string) {
	t.Helper()
	bwrap, argsLog := fakeBwrap(t)
	run := t.TempDir()
	p := sandbox.NewPolicy(extra)
	policy := filepath.Join(run, "policy.json")
	if err := p.WriteFile(policy); err != nil {
		t.Fatal(err)
	}
	return &jobSandbox{Policy: p, RunDir: run, PolicyFile: policy, Socket: filepath.Join(run, "proxy.sock"), Bwrap: bwrap, Exe: "/usr/bin/harness", HostTmp: t.TempDir(), CommandTimeout: time.Minute}, argsLog
}

// writePrefixConfig writes the sandbox configuration of a call's shell prefix in a new directory.
func writePrefixConfig(t *testing.T, cfg *agent.HookSandbox) string {
	t.Helper()
	b, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), agent.SandboxPrefixConfig)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// FR-24, FR-12, EC-9: the shell prefix runs the CLI's command as one string with `bash -c`, in the
// checkout, with the call's temporary directory as TMPDIR, and hides the host's temporary directory
// the engine settled, though its own TMPDIR is the call's (as the CLI sets it). It returns the
// command's status, for runSandboxExec to exit with.
func TestShellPrefixRunsTheCommandInTheSandbox(t *testing.T) {
	setSecrets(t)
	sb, argsLog := testSandbox(t)
	callTmp := filepath.Join(sb.HostTmp, "ai-harness-hook-1", "tmp")
	dir := t.TempDir()
	for _, d := range []string{callTmp, filepath.Join(dir, "sub")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", callTmp)
	config := writePrefixConfig(t, sb.hookSandbox())
	var stdout bytes.Buffer
	if err := runShellPrefix(context.Background(), config, dir, callTmp, []string{"cd sub && pwd"}, strings.NewReader(""), &stdout, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(stdout.String()); got != filepath.Join(dir, "sub") {
		t.Errorf("pwd = %q, want %q", got, filepath.Join(dir, "sub"))
	}
	b, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatal(err)
	}
	args := string(b)
	if !strings.HasSuffix(args, "\nbash\n-c\ncd sub && pwd\n") {
		t.Errorf("bwrap args do not end with bash -c and the command as one argument: %s", args)
	}
	for _, want := range []string{"--chdir\n" + dir + "\n", "--setenv\nTMPDIR\n" + callTmp + "\n", "--bind\n" + dir + "\n" + dir + "\n"} {
		if !strings.Contains(args, want) {
			t.Errorf("bwrap args lack %q: %s", want, args)
		}
	}
	hide, bind := strings.Index(args, "--tmpfs\n"+sb.HostTmp+"\n"), strings.Index(args, "--bind\n"+callTmp+"\n"+callTmp+"\n")
	if hide < 0 || bind < 0 || hide > bind {
		t.Errorf("the host's temporary directory is not hidden before the call's is bound: %s", args)
	}
	if strings.Contains(args, "--tmpfs\n"+callTmp+"\n") {
		t.Errorf("the call's temporary directory is hidden in place of the host's: %s", args)
	}
	checkNoSecret(t, args)

	err = runShellPrefix(context.Background(), config, dir, callTmp, []string{"exit 3"}, strings.NewReader(""), io.Discard, io.Discard)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Errorf("err = %v, want the command's exit status 3", err)
	}
}

// writeRawPrefixConfig writes the sandbox configuration of cfg with the extra keys added, as raw JSON.
func writeRawPrefixConfig(t *testing.T, cfg *agent.HookSandbox, extra map[string]any) string {
	t.Helper()
	b, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]any{}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for k, v := range extra {
		m[k] = v
	}
	b, err = json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), agent.SandboxPrefixConfig)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// #547 AC-2, FR-1, FR-2, EC-10: the shell prefix of a call with a full-text directory binds it
// read-only at its own path, with --ro-bind-try, after the tmpfs over the host's temporary directory
// and before the checkout's read-only paths; the check runner binds nothing.
func TestShellPrefixBindsTheFullTexts(t *testing.T) {
	sb, argsLog := testSandbox(t)
	texts := filepath.Join(sb.HostTmp, agent.TextDirPrefix+"1")
	if err := os.Mkdir(texts, 0o700); err != nil {
		t.Fatal(err)
	}
	config := writeRawPrefixConfig(t, sb.hookSandbox(), map[string]any{"texts": texts})
	dir := t.TempDir()
	if err := runShellPrefix(context.Background(), config, dir, t.TempDir(), []string{"true"}, strings.NewReader(""), io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatal(err)
	}
	args := string(b)
	hide := strings.Index(args, "--tmpfs\n"+sb.HostTmp+"\n")
	bind := strings.Index(args, "--ro-bind-try\n"+texts+"\n"+texts+"\n")
	ro := strings.Index(args, "--tmpfs\n"+filepath.Join(dir, ".claude")+"\n")
	if hide < 0 || bind < 0 || ro < 0 || hide > bind || bind > ro {
		t.Errorf("the full texts are not bound read-only after the host's temporary directory is hidden and before the checkout's read-only paths: %s", args)
	}
	if strings.Contains(args, "--bind\n"+texts+"\n") {
		t.Errorf("the full texts are bound writable: %s", args)
	}

	if _, err := newCheckRunner(sb)(context.Background(), dir, "true"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(argsLog); strings.Contains(string(b), "--ro-bind-try") {
		t.Errorf("the check runner binds a read-only path: %s", b)
	}
}

// #547 TD-1: a full-text value that is not a directory of full texts outside the run directory fails
// the command, and bwrap does not start.
func TestShellPrefixRefusesOtherFullTexts(t *testing.T) {
	sb, argsLog := testSandbox(t)
	for name, texts := range map[string]string{
		"relative":              agent.TextDirPrefix + "1",
		"not clean":             filepath.Join(sb.HostTmp, agent.TextDirPrefix+"1") + "/../" + agent.TextDirPrefix + "2",
		"without the prefix":    filepath.Join(sb.HostTmp, "ai-harness-hook-1"),
		"the host's tmp":        sb.HostTmp,
		"in the run directory":  filepath.Join(sb.RunDir, agent.TextDirPrefix+"1"),
		"a file inside a text":  filepath.Join(sb.HostTmp, agent.TextDirPrefix+"1", "f"),
		"the run directory too": filepath.Join(sb.RunDir, "x", agent.TextDirPrefix+"1"),
	} {
		t.Run(name, func(t *testing.T) {
			config := writeRawPrefixConfig(t, sb.hookSandbox(), map[string]any{"texts": texts})
			if err := runShellPrefix(context.Background(), config, t.TempDir(), t.TempDir(), []string{"true"}, strings.NewReader(""), io.Discard, io.Discard); err == nil {
				t.Errorf("texts %q: the command ran", texts)
			}
			if _, err := os.Stat(argsLog); err == nil {
				t.Errorf("texts %q: bwrap ran", texts)
			}
		})
	}
}

// NFR-4: a sandbox configuration that names no host temporary directory runs nothing.
func TestShellPrefixNeedsTheHostTmp(t *testing.T) {
	sb, argsLog := testSandbox(t)
	cfg := sb.hookSandbox()
	cfg.HostTmp = ""
	err := runShellPrefix(context.Background(), writePrefixConfig(t, cfg), t.TempDir(), t.TempDir(), []string{"true"}, strings.NewReader(""), io.Discard, io.Discard)
	if err == nil {
		t.Fatal("ran without the host's temporary directory to hide")
	}
	if _, err := os.Stat(argsLog); err == nil {
		t.Error("bwrap ran")
	}
}

// #468: the scout guard's hook command, coming through the shell prefix, runs the guard in this process
// with the hook input on stdin, and its refusal is the exit status 2 the CLI reads as a block; the
// same command with anything added runs in the sandbox like any other.
func TestShellPrefixRunsTheScoutGuard(t *testing.T) {
	sb, argsLog := testSandbox(t)
	cfg := sb.hookSandbox()
	cfg.GuardCommand = "'/usr/bin/harness' scout-guard"
	config := writePrefixConfig(t, cfg)
	dir := t.TempDir()
	run := func(command, input string) (string, error) {
		var stderr bytes.Buffer
		err := runShellPrefix(context.Background(), config, dir, t.TempDir(), []string{command}, strings.NewReader(input), io.Discard, &stderr)
		return stderr.String(), err
	}

	stderr, err := run(cfg.GuardCommand, `{"tool_name":"Bash","tool_input":{"command":"make fmt"}}`)
	if !errors.Is(err, errScoutRefused) || !strings.Contains(stderr, "make fmt") {
		t.Errorf("refused command: err = %v, stderr = %q; want the guard's refusal with its reason", err, stderr)
	}
	if stderr, err := run(cfg.GuardCommand, `{"tool_name":"Bash","tool_input":{"command":"go test ./..."}}`); err != nil || stderr != "" {
		t.Errorf("check: err = %v, stderr = %q; want no decision", err, stderr)
	}
	if _, err := os.Stat(argsLog); err == nil {
		t.Error("the guard's command itself ran in bwrap")
	}

	_, _ = run(cfg.GuardCommand+"; true", "")
	b, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatalf("a command that extends the guard's command did not run in the sandbox: %v", err)
	}
	if !strings.HasSuffix(string(b), "\nbash\n-c\n"+cfg.GuardCommand+"; true\n") {
		t.Errorf("bwrap args = %s", b)
	}
}

// AC-12, TD-1: the call's own Stop hook command, coming through the shell prefix, runs check-hook with
// the engine's configuration (which the sandbox could not read), so the checks still run and the state
// is written; the same command with anything added runs in the sandbox like any other.
func TestShellPrefixRunsTheStopHook(t *testing.T) {
	setSecrets(t)
	hookConfig, state := writeHookConfig(t, agent.HookChecks, []string{"exit 1"}, time.Now().Add(time.Hour))
	sb, argsLog := testSandbox(t)
	cfg := sb.hookSandbox()
	cfg.HookConfig = hookConfig
	cfg.HookCommand = "'/usr/bin/harness' check-hook --config '" + hookConfig + "'"
	config := writePrefixConfig(t, cfg)
	dir := t.TempDir()

	var stdout bytes.Buffer
	if err := runShellPrefix(context.Background(), config, dir, t.TempDir(), []string{cfg.HookCommand}, strings.NewReader(stopEvent("COMMIT: x")), &stdout, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), `"decision":"block"`) {
		t.Errorf("stdout = %q, want the hook's block decision", stdout.String())
	}
	if st, err := agent.ReadHookState(state); err != nil || st.Blocks != 1 {
		t.Errorf("state = %+v, %v; want 1 block", st, err)
	}
	if _, err := os.Stat(argsLog); err == nil {
		t.Error("the hook command itself ran in bwrap")
	}

	_ = runShellPrefix(context.Background(), config, dir, t.TempDir(), []string{cfg.HookCommand + "; true"}, strings.NewReader(""), io.Discard, io.Discard)
	b, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatalf("a command that extends the hook command did not run in the sandbox: %v", err)
	}
	if !strings.HasSuffix(string(b), "\nbash\n-c\n"+cfg.HookCommand+"; true\n") {
		t.Errorf("bwrap args = %s", b)
	}
	if st, _ := agent.ReadHookState(state); st.Blocks != 1 {
		t.Errorf("state = %+v: the extended command ran check-hook outside the sandbox", st)
	}
}

// FR-13, AC-14: a check runs through bwrap, with the sandbox's namespaces and a cleared environment,
// in the checkout, under `harness sandbox-exec`.
func TestCheckRunnerRunsInTheSandbox(t *testing.T) {
	setSecrets(t)
	sb, argsLog := testSandbox(t)
	dir := t.TempDir()
	out, err := newCheckRunner(sb)(context.Background(), dir, "env")
	if err != nil {
		t.Fatal(err)
	}
	checkNoSecret(t, out)
	b, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Split(strings.TrimSpace(string(b)), "\n")
	for _, want := range []string{"--unshare-user", "--unshare-pid", "--unshare-net", "--clearenv", "--die-with-parent", "sandbox-exec", sb.Socket} {
		if !slices.Contains(args, want) {
			t.Errorf("bwrap args lack %s: %q", want, args)
		}
	}
	if !strings.Contains(string(b), "--bind\n"+dir+"\n"+dir) || !strings.Contains(string(b), "sh\n-c\nenv") {
		t.Errorf("bwrap args do not bind the checkout or run the check: %s", b)
	}
	checkNoSecret(t, string(b))
}

// FR-14, NFR-4, AC-16: when the sandbox cannot start, the check runner returns its error, a StartError
// wrapping the *sandbox.Error, and runs nothing; the agent runner fails every run the same way.
func TestNoCheckRunsWhenTheSandboxCannotStart(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	cause := &sandbox.Error{Cause: "bwrap is not installed on the runner", Fix: "Install bubblewrap."}
	for name, sb := range map[string]*jobSandbox{"probe failed": {Err: cause}, "no sandbox": nil} {
		t.Run(name, func(t *testing.T) {
			_, err := newCheckRunner(sb)(context.Background(), t.TempDir(), "touch "+marker)
			if !agent.CannotStart(err) {
				t.Errorf("err = %v, want a StartError", err)
			}
			if sb != nil && !errors.As(err, new(*sandbox.Error)) {
				t.Errorf("err = %v, want the sandbox's error", err)
			}
			r := sandboxedRunner(&agent.ClaudeCLI{}, sb)
			if _, ok := r.(agent.FailingRunner); !ok {
				t.Errorf("runner = %#v, want a FailingRunner", r)
			}
			if _, err := r.Run(context.Background(), agent.Request{}); !agent.CannotStart(err) {
				t.Errorf("run err = %v, want a StartError", err)
			}
		})
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a check ran though the sandbox cannot start")
	}
}

// AC-16, AC-17, AC-18, NFR-6: startSandbox fails closed on a system where the probe fails, and logs it
// with the issue and the error, without a credential.
func TestStartSandboxFailsClosed(t *testing.T) {
	setSecrets(t)
	tests := []struct {
		name string
		sys  sandbox.System
		want string
	}{
		{"not linux", sandbox.System{GOOS: "darwin"}, "agents need a Linux runner"},
		{"no bwrap", sandbox.System{GOOS: "linux", LookPath: func(string) (string, error) { return "", errors.New("not found") }}, "bubblewrap"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			sb, stop := startSandbox(context.Background(), project.Config{}, tt.sys, 7, slog.New(slog.NewTextHandler(&logs, nil)))
			defer stop()
			if sb.Err == nil || !strings.Contains(sb.Err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", sb.Err, tt.want)
			}
			if !strings.Contains(logs.String(), "issue=7") || !strings.Contains(logs.String(), "error=") {
				t.Errorf("log = %q, want the issue and the error", logs.String())
			}
			checkNoSecret(t, logs.String())
			checkNoSecret(t, sb.Err.Error())
		})
	}
}

// skipWithoutUnixSockets skips t when the kernel refuses a Unix socket, as the seccomp filter of the
// engine's own sandbox does (EC-14 of #444): the engine's checks of this repository run there. CI and
// `make test-sandbox-it` run outside it, so they still run the test in full. internal/sandbox's tests
// hold a copy (test packages cannot share it): keep the two in step.
func skipWithoutUnixSockets(t *testing.T) {
	t.Helper()
	ln, err := net.Listen("unix", filepath.Join(t.TempDir(), "probe.sock"))
	if err != nil {
		t.Skipf("Unix sockets are refused here (the engine's sandbox?): %v", err)
	}
	_ = ln.Close()
}

// #461 FR-3, FR-4, EC-5, EC-6, NFR-1: a command gets HARNESS_BASE=origin/<the run's base> from the
// engine: an engine check from its run, an agent's command and its Stop hook's checks from the call's
// files. A HARNESS_BASE in the engine's own environment never passes, and without a base none is set.
func TestTheRunsBaseReachesTheCommands(t *testing.T) {
	t.Setenv(sandbox.BaseVar, "HEAD") // as if an agent's command had exported it
	sb, argsLog := testSandbox(t)
	withBase := func(base string) *agent.HookSandbox {
		h := sb.hookSandbox()
		h.Base = base
		return h
	}
	tests := []struct {
		name string
		run  func(t *testing.T) error
		want string // "" for no HARNESS_BASE
	}{
		{"an engine check of a part", func(t *testing.T) error {
			_, err := newCheckRunner(sb)(dispatch.WithBase(context.Background(), "feature/442-x"), t.TempDir(), "true")
			return err
		}, "origin/feature/442-x"},
		{"an engine check outside a run", func(t *testing.T) error {
			_, err := newCheckRunner(sb)(context.Background(), t.TempDir(), "true")
			return err
		}, ""},
		{"an agent's command", func(t *testing.T) error {
			return runShellPrefix(context.Background(), writePrefixConfig(t, withBase("feature/7-y")), t.TempDir(), t.TempDir(), []string{"true"}, strings.NewReader(""), io.Discard, io.Discard)
		}, "origin/feature/7-y"},
		{"the Stop hook's checks", func(t *testing.T) error {
			hsb, err := hookJobSandbox(withBase("main"))
			if err != nil {
				return err
			}
			_, err = newCheckRunner(hsb)(context.Background(), t.TempDir(), "true")
			return err
		}, "origin/main"},
		{"an agent's command without a base", func(t *testing.T) error {
			return runShellPrefix(context.Background(), writePrefixConfig(t, withBase("")), t.TempDir(), t.TempDir(), []string{"true"}, strings.NewReader(""), io.Discard, io.Discard)
		}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.run(t); err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(argsLog)
			if err != nil {
				t.Fatal(err)
			}
			args := string(b)
			if strings.Contains(args, "--setenv\nHARNESS_BASE\nHEAD\n") {
				t.Errorf("the engine's own HARNESS_BASE passed: %s", args)
			}
			set := "--setenv\nHARNESS_BASE\n" + tt.want + "\n"
			switch {
			case tt.want == "" && strings.Contains(args, "--setenv\nHARNESS_BASE\n"):
				t.Errorf("HARNESS_BASE set without a base: %s", args)
			case tt.want != "" && strings.Count(args, "--setenv\nHARNESS_BASE\n") != 1:
				t.Errorf("HARNESS_BASE set %d times, want once: %s", strings.Count(args, "--setenv\nHARNESS_BASE\n"), args)
			case tt.want != "" && !strings.Contains(args, set):
				t.Errorf("bwrap args lack %q: %s", set, args)
			}
		})
	}
}

// TD-8, AC-14: startSandbox settles the policy from the domains it is given (the project.yaml the
// engine loaded), writes it in the run directory, and starts the proxy; the hook configuration names
// them.
func TestStartSandboxSettlesThePolicy(t *testing.T) {
	skipWithoutUnixSockets(t) // the proxy's socket is a real Unix socket
	sys := sandbox.System{
		GOOS:     "linux",
		LookPath: func(string) (string, error) { return "/usr/bin/bwrap", nil },
		Run:      func(context.Context, string, []string) ([]byte, error) { return nil, nil },
	}
	sb, stop := startSandbox(context.Background(), project.Config{Sandbox: project.SandboxSettings{AllowDomains: []string{"registry.npmjs.org"}}}, sys, 1, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if sb.Err != nil {
		t.Fatal(sb.Err)
	}
	p, err := sandbox.ReadPolicy(sb.PolicyFile)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Allows("registry.npmjs.org") || !p.Allows("proxy.golang.org") {
		t.Errorf("policy = %+v", p)
	}
	h := sb.hookSandbox()
	if h == nil || h.Policy != sb.PolicyFile || h.Socket != sb.Socket || h.Bwrap != "/usr/bin/bwrap" {
		t.Errorf("hook sandbox = %+v", h)
	}
	if _, err := os.Stat(sb.Socket); err != nil {
		t.Errorf("the proxy's socket: %v", err)
	}
	stop()
	if _, err := os.Stat(sb.RunDir); !os.IsNotExist(err) {
		t.Errorf("the run directory outlives the job: %v", err)
	}
}

// AC-14: `harness check-hook` builds its sandbox from its hook configuration only: the policy the
// engine settled, the repository's extra domains included, and never a domain written into the
// checkout's project.yaml during the run.
func TestHookSandboxComesFromTheHookConfiguration(t *testing.T) {
	sb, _ := testSandbox(t, "registry.npmjs.org")
	checkout := t.TempDir()
	if err := os.MkdirAll(filepath.Join(checkout, ".ai-harness"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, ".ai-harness", "project.yaml"), []byte("sandbox:\n  allow_domains: [evil.example.com]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(checkout)
	got, err := hookJobSandbox(sb.hookSandbox())
	if err != nil {
		t.Fatal(err)
	}
	if !got.Policy.Allows("registry.npmjs.org") || !got.Policy.Allows("sum.golang.org") {
		t.Errorf("policy = %+v, want the defaults and the repository's domain", got.Policy)
	}
	if got.Policy.Allows("evil.example.com") {
		t.Error("a domain written into the checkout's project.yaml is allowed")
	}
	if got.Socket != sb.Socket || got.Bwrap != sb.Bwrap {
		t.Errorf("hook sandbox = %+v", got)
	}
	if none, err := hookJobSandbox(nil); none != nil || err != nil {
		t.Errorf("no policy = %+v, %v; want nil", none, err)
	}
}

// FR-13, AC-14: every check runner built in cmd/harness is newCheckRunner, and nothing else runs sh.
func TestEveryCheckRunnerIsSandboxed(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	checks := regexp.MustCompile(`Checks:\s*([A-Za-z]+)\(`)
	found := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range checks.FindAllStringSubmatch(string(b), -1) {
			found++
			if m[1] != "newCheckRunner" {
				t.Errorf("%s: Checks: %s, want newCheckRunner", f, m[1])
			}
		}
		if strings.Contains(string(b), `"sh", "-c"`) && f != "sandboxexec.go" {
			t.Errorf("%s runs sh outside the sandbox", f)
		}
		if strings.Contains(string(b), "dispatch.CheckHook(") && !strings.Contains(string(b), "newCheckRunner(sb)") {
			t.Errorf("%s: the Stop hook's checks do not run through newCheckRunner", f)
		}
	}
	if found < 2 {
		t.Errorf("found %d check runners, want those of dispatch and eval", found)
	}
}

// probeHarness writes a harness stand-in for the shell prefix, as prefixHarness, that also copies the
// call's sandbox configuration (--sandbox) to the returned file and counts its runs there too.
func probeHarness(t *testing.T) (exe, config, ran string) {
	t.Helper()
	dir := t.TempDir()
	exe, config, ran = filepath.Join(dir, "harness"), filepath.Join(dir, "config.json"), filepath.Join(dir, "ran")
	script := "#!/bin/sh\necho x >> '" + ran + "'\nwhile [ \"$1\" != \"--\" ]; do [ \"$1\" = --dir ] && d=\"$2\"; [ \"$1\" = --sandbox ] && cp \"$2\" '" + config + "'; shift; done; shift\ncd \"$d\" && exec bash -c \"$1\"\n"
	if err := os.WriteFile(exe, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return exe, config, ran
}

// #548 FR-4, TD-3: the text probe runs one command through the call's shell prefix, whose configuration
// binds the request's full-text directory; it returns the first path that is not a readable regular
// file, a quoted one included, and "" when each is. Without a usable sandbox there is no probe (EC-5).
func TestTextProbeRunsThroughTheShellPrefix(t *testing.T) {
	t.Setenv("PATH", os.Getenv("PATH"))
	setSecrets(t)
	texts := filepath.Join(t.TempDir(), agent.TextDirPrefix+"1")
	if err := os.Mkdir(texts, 0o700); err != nil {
		t.Fatal(err)
	}
	readable := filepath.Join(texts, "the-discussion-1.md")
	if err := os.WriteFile(readable, []byte("text"), 0o600); err != nil {
		t.Fatal(err)
	}
	quoted := filepath.Join(texts, "it's gone.md")
	sub := filepath.Join(texts, "a-dir.md")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		paths []string
		want  string
	}{
		{"all readable", []string{readable}, ""},
		{"a missing file with a quote", []string{readable, quoted, sub}, quoted},
		{"a directory", []string{sub, readable}, sub},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sb, _ := testSandbox(t)
			exe, config, ran := probeHarness(t)
			sb.Exe = exe
			got, err := newTextProbe(sb)(context.Background(), agent.Request{Dir: t.TempDir(), Texts: texts}, tt.paths)
			if err != nil || got != tt.want {
				t.Fatalf("probe = %q, %v; want %q", got, err, tt.want)
			}
			if b, _ := os.ReadFile(ran); strings.Count(string(b), "x") != 1 {
				t.Errorf("the shell prefix ran %q; want one command", b)
			}
			cfg, err := os.ReadFile(config)
			if err != nil || !strings.Contains(string(cfg), `"texts":"`+texts+`"`) {
				t.Errorf("the call's configuration %s (%v); want it to bind %s", cfg, err, texts)
			}
		})
	}

	t.Run("the probe cannot run", func(t *testing.T) {
		sb, _ := testSandbox(t)
		sb.Exe = filepath.Join(t.TempDir(), "missing-harness")
		if got, err := newTextProbe(sb)(context.Background(), agent.Request{Dir: t.TempDir(), Texts: texts}, []string{readable}); err == nil || got != "" {
			t.Errorf("probe = %q, %v; want an error and no path", got, err)
		}
	})
	t.Run("no usable sandbox", func(t *testing.T) {
		sb, _ := testSandbox(t)
		sb.Err = errors.New("bwrap is not installed")
		if newTextProbe(sb) != nil || newTextProbe(nil) != nil {
			t.Error("a job without a usable sandbox has a text probe")
		}
	})
}
