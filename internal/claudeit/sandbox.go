// Package claudeit sets up what the opt-in real-CLI tests of internal/agent and internal/dispatch share
// (`make test-claude-it`, #612): the job's sandbox, and clean copies of this repository. It is for tests
// only: no non-test file imports it. It is a leaf that never imports internal/agent, whose in-package
// tests import it, so it returns plain values that each package maps onto its ClaudeCLI.
package claudeit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/credproxy"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/sandbox"
)

// requiredVar, set to 1, makes a sandbox that cannot start a failure instead of a skip: `make in-image`
// sets it, since it is the route the skip points to.
const requiredVar = "HARNESS_SANDBOX_REQUIRED"

// inImage is the route that runs every real-CLI test on a host without the sandbox.
const inImage = "make in-image RUN=test-claude-it"

// Sandbox is the job's sandbox of one test, as startSandbox and sandboxedRunner set it up in cmd/harness.
type Sandbox struct {
	// Exe is the harness executable, built from a clean copy of this repository.
	Exe string
	// Policy is the policy file, Socket the egress proxy's socket, RunDir the engine's run directory.
	Policy, Socket, RunDir string
	// Bwrap is the path of bwrap, HostTmp the host's temporary directory.
	Bwrap, HostTmp string
	// Caches are the writable toolchain caches.
	Caches []string
	// ProxyURL and Nonce are the credential proxy's; empty when there is no credential.
	ProxyURL, Nonce string
}

// Start sets up the job's sandbox for an agent that works in checkout. credential, when not empty, goes
// behind the credential proxy, as a subscription token or an API key; without one, no proxy starts and
// the CLI uses the local login. On a host that cannot start the sandbox, the test is skipped, or fails
// with HARNESS_SANDBOX_REQUIRED=1: it never goes on unsandboxed. Everything stops with the test.
func Start(t testing.TB, checkout, credential string, subscription bool) *Sandbox {
	t.Helper()
	runDir, err := os.MkdirTemp("", "ai-harness-run-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(runDir) })
	probeTmp, err := os.MkdirTemp(runDir, "probe-*")
	if err != nil {
		t.Fatal(err)
	}
	policy := sandbox.NewPolicy(nil)
	// The probe comes before the build, which a host without the sandbox does not need.
	p := probe(sandbox.HostSystem(), sandbox.Spec{Policy: policy, Env: os.Environ(), Dir: checkout, Tmp: probeTmp,
		Hidden: sandbox.HiddenPaths(os.TempDir(), runDir, os.Getenv("HOME"))}, os.Getenv(requiredVar) == "1")
	switch {
	case p.fail != "":
		t.Fatal(p.fail)
	case p.skip != "":
		t.Skip(p.skip)
	}
	sb := &Sandbox{
		Exe: buildHarness(t), Policy: filepath.Join(runDir, "policy.json"), Socket: filepath.Join(runDir, "proxy.sock"),
		RunDir: runDir, Bwrap: p.bwrap, HostTmp: os.TempDir(), Caches: caches(t),
	}
	if err := policy.WriteFile(sb.Policy); err != nil {
		t.Fatal(err)
	}
	egress := &sandbox.Proxy{Policy: policy, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if err := egress.Listen(sb.Socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = egress.Close() })
	if credential == "" {
		return sb
	}
	cp, err := credproxy.Start(credproxy.DefaultUpstream, credential, subscription)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cp.Close() })
	sb.ProxyURL, sb.Nonce = cp.URL, cp.Nonce
	return sb
}

// probed is the outcome of probe: the path of bwrap, or why the test is skipped or fails.
type probed struct{ bwrap, skip, fail string }

// probe checks that sys can start the sandbox of spec. When it cannot, the test is skipped, or fails when
// the sandbox is required.
func probe(sys sandbox.System, spec sandbox.Spec, required bool) probed {
	bwrap, err := sandbox.Probe(context.Background(), sys, spec)
	if err == nil {
		return probed{bwrap: bwrap}
	}
	if required {
		return probed{fail: fmt.Sprintf("%v (%s=1: `%s` runs every test, so none is skipped)", err, requiredVar, inImage)}
	}
	// The fix of the error is for a runner of an onboarded repository, not for the person at this host.
	cause := err.Error()
	var se *sandbox.Error
	if errors.As(err, &se) {
		cause = se.Cause
	}
	return probed{skip: fmt.Sprintf("this test needs the job's sandbox, which cannot start here: %s. Run it with `%s`", cause, inImage)}
}

// buildHarness builds the harness executable from a clean copy of this repository, so an untracked Go
// file of the checkout cannot break it. -trimpath lets the build cache serve every copy.
func buildHarness(t testing.TB) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "harness")
	build := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-o", exe, "./cmd/harness")
	build.Dir = extractRepo(t)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build harness: %v\n%s", err, out)
	}
	return exe
}

// caches are the writable caches of the job's sandbox, as toolchainCaches in cmd/harness resolves them:
// the Go build and module caches and the user cache directory, so `go run` works in the sandbox.
func caches(t testing.TB) []string {
	t.Helper()
	var dirs []string
	if out, err := exec.Command("go", "env", "GOCACHE", "GOMODCACHE").Output(); err == nil {
		for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if l = strings.TrimSpace(l); l != "" && l != "off" {
				dirs = append(dirs, l)
			}
		}
	}
	if d, err := os.UserCacheDir(); err == nil {
		dirs = append(dirs, d)
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dirs
}
