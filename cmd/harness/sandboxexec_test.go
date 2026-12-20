package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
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
	err := runShellPrefix(context.Background(), filepath.Join(t.TempDir(), "missing.json"), t.TempDir(), t.TempDir(), []string{"true"})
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
	return &jobSandbox{Policy: p, RunDir: run, PolicyFile: policy, Socket: filepath.Join(run, "proxy.sock"), Bwrap: bwrap, Exe: "/usr/bin/harness"}, argsLog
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
			sb, stop := startSandbox(context.Background(), nil, tt.sys, 7, slog.New(slog.NewTextHandler(&logs, nil)))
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

// TD-8, AC-14: startSandbox settles the policy from the domains it is given (the project.yaml the
// engine loaded), writes it in the run directory, and starts the proxy; the hook configuration names
// them.
func TestStartSandboxSettlesThePolicy(t *testing.T) {
	sys := sandbox.System{
		GOOS:     "linux",
		LookPath: func(string) (string, error) { return "/usr/bin/bwrap", nil },
		Run:      func(context.Context, string, []string) ([]byte, error) { return nil, nil },
	}
	sb, stop := startSandbox(context.Background(), []string{"registry.npmjs.org"}, sys, 1, slog.New(slog.NewTextHandler(io.Discard, nil)))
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
