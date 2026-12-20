package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/sandbox"
)

// itSandbox is a real job sandbox (bwrap, the egress proxy, the seccomp filter) whose commands run a
// harness built for the test. It needs HARNESS_SANDBOX_IT=1 and Linux with bwrap.
func itSandbox(t *testing.T, extra ...string) *jobSandbox {
	t.Helper()
	if os.Getenv("HARNESS_SANDBOX_IT") != "1" {
		t.Skip("set HARNESS_SANDBOX_IT=1 (make test-sandbox-it) to run the sandbox for real")
	}
	exe := filepath.Join(t.TempDir(), "harness")
	if out, err := exec.Command("go", "build", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatalf("build harness: %v\n%s", err, out)
	}
	sb, stop := startSandbox(context.Background(), extra, sandbox.HostSystem(), 1, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(stop)
	if sb.Err != nil {
		t.Fatal(sb.Err)
	}
	sb.Exe = exe
	return sb
}

// itCheckout is a checkout with a .git and a .claude directory.
func itCheckout(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, d := range []string{".git/hooks", ".claude"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "config"), []byte("[core]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

const dialProgram = `package main

import (
	"fmt"
	"net"
	"os"
	"time"
)

func main() {
	c, err := net.DialTimeout(os.Args[1], os.Args[2], 5*time.Second)
	if err != nil {
		fmt.Println("refused:", err)
		os.Exit(1)
	}
	c.Close()
	fmt.Println("connected")
}
`

// AC-6, AC-7, AC-11, AC-14, AC-22, AC-30, EC-5, EC-10, EC-14: what a sandboxed command cannot do.
func TestSandboxIntegrationRefuses(t *testing.T) {
	setSecrets(t)
	sb := itSandbox(t)
	run := newCheckRunner(sb)
	dir := itCheckout(t)
	if err := os.WriteFile(filepath.Join(dir, "dial.go"), []byte(dialProgram), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "out")); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "docker.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	home, _ := os.UserHomeDir()

	fails := map[string]string{
		"AC-6: dial an outside host":           "go run dial.go tcp 1.1.1.1:443",
		"AC-22: a raw IP through the proxy":    "curl -sS --max-time 10 https://1.1.1.1/",
		"AC-7: git ls-remote of the forge":     "git ls-remote https://github.com/golang/go HEAD",
		"AC-30: a Docker-like socket":          "go run dial.go unix " + sock,
		"AC-11: write outside":                 "touch " + filepath.Join(outside, "x"),
		"AC-11: write in home":                 "touch " + filepath.Join(home, "ai-harness-sandbox-it"),
		"EC-5: write through a symlink":        "touch out/x",
		"AC-11: write .git/config":             "echo x >> .git/config",
		"AC-11: write .git/hooks":              "touch .git/hooks/pre-commit",
		"AC-11: write .claude":                 "touch .claude/settings.json",
		"FR-3: the proxy's socket by its path": "go run dial.go unix " + sb.Socket,
	}
	for name, cmd := range fails {
		t.Run(name, func(t *testing.T) {
			out, err := run(context.Background(), dir, cmd)
			if err == nil {
				t.Errorf("%s passed:\n%s", cmd, out)
			}
			checkNoSecret(t, out)
		})
	}
	if _, err := os.Stat(filepath.Join(outside, "x")); err == nil {
		t.Error("a write outside the writable paths went through")
	}
	for _, cmd := range []string{"touch in-checkout", `touch "$TMPDIR/x"`} {
		if out, err := run(context.Background(), dir, cmd); err != nil {
			t.Errorf("%s failed: %v\n%s", cmd, err, out)
		}
	}
	// FR-11, AC-11: in a checkout with no .claude and no .git/hooks, a command cannot create them.
	bare := t.TempDir()
	if err := os.MkdirAll(filepath.Join(bare, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bare, ".git", "config"), []byte("[core]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{
		"mkdir -p .claude && touch .claude/settings.json",
		"mkdir -p .git/hooks && touch .git/hooks/pre-commit",
	} {
		if out, err := run(context.Background(), bare, cmd); err == nil {
			t.Errorf("%s passed in a checkout without them:\n%s", cmd, out)
		}
	}
	for _, p := range []string{".claude/settings.json", ".git/hooks/pre-commit"} {
		if _, err := os.Stat(filepath.Join(bare, p)); err == nil {
			t.Errorf("%s was created", p)
		}
	}
	// AC-14, EC-10: no credential in the environment nor in any process's.
	out, err := run(context.Background(), dir, "env; cat /proc/*/environ 2>/dev/null | tr '\\0' '\\n'; true")
	if err != nil {
		t.Fatal(err)
	}
	checkNoSecret(t, out)
}

// AC-8, AC-9: the Go proxy and the checksum database are reachable by default, an added domain is,
// and a domain that is not listed is not. Needs the network.
func TestSandboxIntegrationAllowlist(t *testing.T) {
	sb := itSandbox(t, "example.com")
	run := newCheckRunner(sb)
	dir := itCheckout(t)
	cmds := map[string]bool{
		"AC-8: go mod download through the proxy": true,
		"AC-9: an added domain":                   true,
		"AC-9: a domain not listed":               false,
	}
	commands := map[string]string{
		"AC-8: go mod download through the proxy": `GOMODCACHE="$TMPDIR/mod" GOFLAGS=-modcacherw go mod download -x golang.org/x/text@v0.3.8`,
		"AC-9: an added domain":                   "curl -sSf --max-time 20 https://example.com/ -o /dev/null",
		"AC-9: a domain not listed":               "curl -sSf --max-time 20 https://example.org/ -o /dev/null",
	}
	for name, ok := range cmds {
		t.Run(name, func(t *testing.T) {
			out, err := run(context.Background(), dir, commands[name])
			if (err == nil) != ok {
				t.Errorf("%s: err %v, want success %t\n%s", commands[name], err, ok, strings.TrimSpace(out))
			}
		})
	}
}
