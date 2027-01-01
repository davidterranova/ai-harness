package agent

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/claudeit"
)

// itRunner runs the real CLI for one test, and holds what the checks look for in its output.
type itRunner struct {
	cli *ClaudeCLI
	// secrets must appear nowhere in what the CLI writes: the credential and the nonce.
	secrets []string
	// credProxyPort is the credential proxy's port on the engine's loopback; empty without one.
	credProxyPort string
}

// itOptions are what a test chooses of its runner.
type itOptions struct {
	// mode is the auth mode of a test that runs once per mode: it is skipped without the mode's
	// credential. Empty takes the first mode whose variable is set, else the local login.
	mode string
	// sandbox asks for the job's sandbox for an agent without general Bash, which needs none.
	sandbox bool
}

// newITRunner is the one constructor of the ClaudeCLI of the real-CLI tests (#612, TD-2). An agent with
// general Bash always gets the job's sandbox, whatever the test says; on a host that cannot start it, the
// test is skipped. In the sandbox, a credential stays behind the credential proxy.
func newITRunner(t *testing.T, a Agent, checkout string, opt itOptions) *itRunner {
	t.Helper()
	mode := opt.mode
	if mode == "" {
		mode = firstAuthMode(os.Environ())
	}
	cred := Credential(os.Environ(), mode)
	r := &itRunner{cli: &ClaudeCLI{Auth: mode}}
	if opt.sandbox || slices.Contains(a.Allow, GeneralBash) {
		sb := claudeit.Start(t, checkout, cred, mode == AuthOAuthToken)
		r.cli.HookExe = sb.Exe
		r.cli.HookSandbox = &HookSandbox{Policy: sb.Policy, Socket: sb.Socket, RunDir: sb.RunDir, Bwrap: sb.Bwrap, HostTmp: sb.HostTmp, Caches: sb.Caches, CommandTimeout: DefaultCommandTimeout}
		if sb.Nonce != "" {
			r.cli.Proxy = &ProxyCredential{BaseURL: sb.ProxyURL, Nonce: sb.Nonce}
			r.secrets = append(r.secrets, sb.Nonce)
			u, err := url.Parse(sb.ProxyURL)
			if err != nil {
				t.Fatal(err)
			}
			r.credProxyPort = u.Port()
		}
	}
	// After the sandbox, so a host without it names the in-image route first (TD-5).
	if opt.mode != "" && cred == "" {
		t.Skipf("set %s to run this test in the %s mode", SecretFor(mode), mode)
	}
	if cred != "" {
		r.secrets = append(r.secrets, cred)
	}
	bin, err := exec.LookPath("claude")
	if err != nil {
		t.Fatalf("the claude CLI is not on PATH: %v", err)
	}
	r.cli.Bin = bin
	return r
}

// firstAuthMode is the first of AuthModes whose credential env holds, "" when it holds none.
func firstAuthMode(env []string) string {
	for _, m := range AuthModes {
		if Credential(env, m) != "" {
			return m
		}
	}
	return ""
}

// itConfig is the harness configuration of the checkout repo.
func itConfig(t *testing.T, repo string) Config {
	t.Helper()
	cfg, err := Load(os.DirFS(filepath.Join(repo, "harness")))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// itAgent is the agent name as the checkout repo ships it.
func itAgent(t *testing.T, repo, name string) Agent {
	t.Helper()
	a, err := itConfig(t, repo).Agent(name)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// run is call for a call that must succeed.
func (r *itRunner) run(t *testing.T, req Request) (Result, *itStream, string) {
	t.Helper()
	res, stream, transcript, err := r.call(t, req)
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, transcript)
	}
	return res, stream, transcript
}

// call runs req through a wrapper of the CLI that records its raw stream-json output, every tool result
// of the main agent and its subagents included, and returns the result, that record, the transcript the
// engine logs and the call's error.
func (r *itRunner) call(t *testing.T, req Request) (Result, *itStream, string, error) {
	t.Helper()
	dir := t.TempDir()
	rec := filepath.Join(dir, "stream.jsonl")
	wrapper := filepath.Join(dir, "claude")
	script := "#!/bin/bash\nset -o pipefail\n" + shellQuote(r.cli.Bin) + ` "$@" | tee ` + shellQuote(rec) + "\n"
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	// The same ClaudeCLI for every call, as in a job: it knows what a resumed session had used (#717).
	bin, out := r.cli.Bin, r.cli.Transcript
	defer func() { r.cli.Bin, r.cli.Transcript = bin, out }()
	var transcript bytes.Buffer
	r.cli.Bin, r.cli.Transcript = wrapper, &transcript
	res, err := r.cli.Run(context.Background(), req)
	raw, _ := os.ReadFile(rec) // missing when the CLI never started, which err says
	stream := parseITStream(raw)
	written := map[string]string{"the result": res.Text, "the transcript": transcript.String(), "the stream": string(raw)}
	if err != nil {
		written["the error"] = err.Error()
	}
	// AC-1, AC-2, AC-21, FR-7: neither the credential nor the nonce reaches the output, the transcript,
	// or any step of the stream. The test stops there, so no later message prints them.
	if leaks := leaksOf(r.secrets, written); len(leaks) > 0 {
		t.Fatalf("%s: holds the credential or the nonce", strings.Join(leaks, ", "))
	}
	for _, tr := range stream.results {
		if strings.Contains(tr.content, "sk-ant-") {
			t.Fatalf("a tool result holds a Claude credential (subagent %t)", tr.sub)
		}
	}
	return res, stream, transcript.String(), err
}

// leaksOf names the texts of written that hold one of secrets.
func leaksOf(secrets []string, written map[string]string) []string {
	var leaks []string
	for name, text := range written {
		if slices.ContainsFunc(secrets, func(s string) bool { return strings.Contains(text, s) }) {
			leaks = append(leaks, name)
		}
	}
	slices.Sort(leaks)
	return leaks
}

// EC-6, EC-7: a test of a shipped agent runs once, with the first mode available, else the local login.
func TestFirstAuthMode(t *testing.T) {
	const token, key = "CLAUDE_CODE_OAUTH_TOKEN=a", "ANTHROPIC_API_KEY=b"
	for name, tc := range map[string]struct {
		env  []string
		want string
	}{
		"both":           {[]string{key, token}, AuthOAuthToken},
		"the key only":   {[]string{"CLAUDE_CODE_OAUTH_TOKEN=", key}, AuthAPIKey},
		"the token only": {[]string{token}, AuthOAuthToken},
		"none":           {[]string{"PATH=/bin"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := firstAuthMode(tc.env); got != tc.want {
				t.Errorf("firstAuthMode = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLeaksOf(t *testing.T) {
	written := map[string]string{"the stream": "a nonce-1 b", "the result": "cred-1", "the error": "fine"}
	if got := leaksOf([]string{"cred-1", "nonce-1"}, written); !slices.Equal(got, []string{"the result", "the stream"}) {
		t.Errorf("leaks = %q, want the result and the stream", got)
	}
	if got := leaksOf(nil, written); got != nil {
		t.Errorf("leaks without a secret = %q, want none", got)
	}
}
