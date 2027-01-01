package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/preflight"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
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
	sb, stop := startSandbox(context.Background(), project.Config{Sandbox: project.SandboxSettings{AllowDomains: extra}}, sandbox.HostSystem(), 1, slog.New(slog.NewTextHandler(io.Discard, nil)))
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

// itClone is a job's checkout of this repository: a shallow, single-branch clone of main of a remote
// whose main and feature/x both hold this repository's HEAD, with origin/feature/x fetched as
// PrepareBranch fetches a run's base. It is unchanged, so `make validate` passes against either branch.
func itClone(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	tarball := filepath.Join(root, "head.tar")
	gitIn(t, repo, "archive", "--format=tar", "-o", tarball, "HEAD")
	seed := filepath.Join(root, "seed")
	if err := os.Mkdir(seed, 0o700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("tar", "-xf", tarball, "-C", seed).CombinedOutput(); err != nil {
		t.Fatalf("untar HEAD: %v\n%s", err, out)
	}
	gitIn(t, seed, "init", "--quiet", "--initial-branch=main")
	gitIn(t, seed, "add", "-A")
	gitIn(t, seed, "commit", "--quiet", "--no-gpg-sign", "-m", "seed")
	origin := filepath.Join(root, "origin.git")
	gitIn(t, root, "init", "--quiet", "--bare", "--initial-branch=main", origin)
	gitIn(t, seed, "push", "--quiet", origin, "HEAD:refs/heads/main", "HEAD:refs/heads/feature/x")
	work := filepath.Join(root, "work")
	gitIn(t, root, "clone", "--quiet", "--depth=1", "--single-branch", "--branch=main", "file://"+origin, work)
	gitIn(t, work, "fetch", "--quiet", "--depth=1", "origin", "+refs/heads/feature/x:refs/remotes/origin/feature/x")
	return work
}

// #462 FR-1 to FR-3, AC-4, AC-5, EC-1, EC-2: in a job's real checkout (a shallow clone), the real check
// runner of a run on feature/x runs git and `make validate` against HARNESS_BASE, while .git/config stays
// read-only and no credential reaches the environment.
func TestSandboxIntegrationGit(t *testing.T) {
	setSecrets(t)
	sb := itSandbox(t)
	run := newCheckRunner(sb)
	dir := itClone(t)
	ctx := dispatch.WithBase(context.Background(), "feature/x")
	before, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
	if err != nil {
		t.Fatal(err)
	}

	for _, cmd := range []string{
		`test "$HARNESS_BASE" = origin/feature/x`,
		"git ls-tree HEAD",                   // FR-1
		`git ls-tree "$HARNESS_BASE"`,        // FR-2
		"git rev-parse HEAD origin/main",     // the clone's own branch
		"make validate",                      // FR-3, against HARNESS_BASE
		"git config --get remote.origin.url", // git reads .git/config
	} {
		t.Run(cmd, func(t *testing.T) {
			if out, err := run(ctx, dir, cmd); err != nil {
				t.Errorf("%s failed: %v\n%s", cmd, err, out)
			}
		})
	}
	// AC-4, EC-1: neither a write nor git can change .git/config.
	for _, cmd := range []string{"echo x >> .git/config", "git config safe.directory '*'"} {
		if out, err := run(ctx, dir, cmd); err == nil {
			t.Errorf("%s passed:\n%s", cmd, out)
		}
	}
	if after, err := os.ReadFile(filepath.Join(dir, ".git", "config")); err != nil || string(after) != string(before) {
		t.Errorf(".git/config changed (err %v):\n%s", err, after)
	}
	// AC-5: no credential nor forge token in the environment.
	out, err := run(ctx, dir, "env")
	if err != nil {
		t.Fatal(err)
	}
	checkNoSecret(t, out)
}

// #474 AC-7, AC-3, AC-14, NFR-1: in the real sandbox, the preflight of a run on feature/x, with this
// repository's checks, passes in less than 10 s; a base that does not resolve fails the base check.
func TestSandboxIntegrationPreflight(t *testing.T) {
	setSecrets(t)
	sb := itSandbox(t)
	dir := itClone(t)
	_, proj, err := loadConfig(options{harnessDir: "../../harness", projectFile: "../../.ai-harness/project.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	checks := append(proj.Checks, "GOFLAGS=-mod=mod go version", "cd . && make --version", "test -d .git")
	rep := runPreflight(context.Background(), sb, agent.Request{Dir: dir, Base: "feature/x"}, checks, nil)
	if err := rep.Err(); err != nil {
		t.Fatalf("preflight: %v\n%+v", err, rep.Results)
	}
	if rep.Duration >= preflight.Limit {
		t.Errorf("the preflight took %s, want less than %s", rep.Duration, preflight.Limit)
	}
	t.Logf("preflight: %s", rep.Duration)
	rep = runPreflight(context.Background(), sb, agent.Request{Dir: dir, Base: "gone"}, nil, nil)
	var pe *preflight.Error
	if !errors.As(rep.Err(), &pe) || pe.Check != preflight.CheckBase {
		t.Errorf("Err = %v, want the base check's failure", rep.Err())
	}
}

// itTextDir is a new run's directory of full texts, as a run makes it, with one file holding text.
func itTextDir(t *testing.T, checkout, text string) (agent.TextDir, string) {
	t.Helper()
	d, err := agent.NewTextDir(os.TempDir(), checkout)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Remove() })
	path, err := d.Write("review-feedback.md", text)
	if err != nil {
		t.Fatal(err)
	}
	return d, path
}

// itCall runs commands through the shell prefix of a call of req in the real sandbox, as the CLI runs
// the agent's Bash; the call's files are removed at the end of the test.
func itCall(t *testing.T, sb *jobSandbox, req agent.Request) (run func(command string) (string, error), callDir string) {
	t.Helper()
	files, err := agent.WriteCallFiles(context.Background(), req, sb.Exe, sb.hookSandbox())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(files.Remove)
	prefix := files.ShellPrefix(nil)
	return func(command string) (string, error) { return prefix.Run(context.Background(), command) }, filepath.Dir(prefix.Path)
}

// #547 AC-1, AC-3, AC-4, EC-6, EC-7, EC-8, EC-10: the agent's Bash reads the whole text of its run's
// full-text directory, cannot change it, and sees neither another run's directory nor the engine's
// files in the host's temporary directory; once the directory is removed, its commands still run.
func TestSandboxIntegrationFullTexts(t *testing.T) {
	sb := itSandbox(t)
	dir := itCheckout(t)
	text := strings.Repeat("the whole review feedback, line by line\n", 2000) + "the end\n"
	texts, path := itTextDir(t, dir, text)
	other, _ := itTextDir(t, dir, "another run's text\n")
	engine, err := os.CreateTemp("", "ai-harness-in-*")
	if err != nil {
		t.Fatal(err)
	}
	_ = engine.Close()
	t.Cleanup(func() { _ = os.Remove(engine.Name()) })
	run, callDir := itCall(t, sb, agent.Request{Agent: agent.Agent{Name: "implementer"}, Dir: dir, Texts: texts.Path()})

	// AC-1: cat prints the whole text.
	if out, err := run("cat " + path); err != nil || out != text {
		t.Errorf("cat %s: err %v, %d bytes of %d", path, err, len(out), len(text))
	}
	// #658 AC-3: a search finds a line of the file, as in a saved CI log.
	if out, err := run("grep -n 'the end' " + path); err != nil || out != "2001:the end\n" {
		t.Errorf("grep in %s = %q, %v", path, out, err)
	}
	// AC-3, EC-7, #658 AC-4: a write, a new file or a removal fails, and the file is unchanged.
	for _, cmd := range []string{
		"sed -i s/whole/changed/ " + path,
		"echo x > " + path,
		"echo x >> " + path,
		"touch " + filepath.Join(texts.Path(), "new"),
		"rm -f " + path,
		"mv " + path + " " + path + ".old",
	} {
		if out, err := run(cmd); err == nil {
			t.Errorf("%s passed:\n%s", cmd, out)
		}
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != text {
		t.Errorf("the full text changed: err %v, %d bytes", err, len(b))
	}
	if _, err := os.Stat(filepath.Join(texts.Path(), "new")); err == nil {
		t.Error("a file was created in the full-text directory")
	}
	// AC-4, EC-6, NFR-1: neither the other run's directory nor the engine's files are seen.
	out, err := run("ls -a " + sb.HostTmp + "; ls -a " + callDir)
	if err != nil {
		t.Fatalf("ls: %v\n%s", err, out)
	}
	for _, hidden := range []string{filepath.Base(other.Path()), filepath.Base(engine.Name()), agent.SandboxPrefixConfig, "settings.json", agent.ShellPrefixScript} {
		if strings.Contains(out, hidden) {
			t.Errorf("ls shows %s:\n%s", hidden, out)
		}
	}
	if !strings.Contains(out, filepath.Base(texts.Path())) {
		t.Errorf("ls does not show the run's own full texts %s:\n%s", texts.Path(), out)
	}
	// EC-10: with the directory removed, a command still runs; only the read fails.
	if err := texts.Remove(); err != nil {
		t.Fatal(err)
	}
	if out, err := run("true"); err != nil {
		t.Errorf("a command after the full texts were removed failed: %v\n%s", err, out)
	}
	if out, err := run("cat " + path); err == nil {
		t.Errorf("cat of a removed full text passed:\n%s", out)
	}

	// EC-8: with TMPDIR in the checkout, the directory lies in /tmp, and is read like any other.
	t.Run("TMPDIR in the checkout", func(t *testing.T) {
		t.Setenv("TMPDIR", filepath.Join(dir, "tmp"))
		texts, path := itTextDir(t, dir, text)
		if filepath.Dir(texts.Path()) != "/tmp" {
			t.Fatalf("full texts in %s, want /tmp", texts.Path())
		}
		run, _ := itCall(t, sb, agent.Request{Agent: agent.Agent{Name: "implementer"}, Dir: dir, Texts: texts.Path()})
		if out, err := run("cat " + path); err != nil || out != text {
			t.Errorf("cat %s: err %v, %d bytes of %d", path, err, len(out), len(text))
		}
		if out, err := run("echo x > " + path); err == nil {
			t.Errorf("a write passed:\n%s", out)
		}
	})
}

// #548 FR-4, AC-8: in the real sandbox, the text probe passes the run's own full text, and returns a
// file the sandbox hides (another run's directory, not bound) and one that was removed.
func TestSandboxIntegrationTextProbe(t *testing.T) {
	sb := itSandbox(t)
	dir := itCheckout(t)
	texts, path := itTextDir(t, dir, "the whole text\n")
	_, hidden := itTextDir(t, dir, "another run's text\n")
	probe := newTextProbe(sb)
	req := agent.Request{Agent: agent.Agent{Name: "implementer"}, Dir: dir, Texts: texts.Path()}
	if got, err := probe(context.Background(), req, []string{path}); err != nil || got != "" {
		t.Errorf("probe of the run's own text = %q, %v; want it readable", got, err)
	}
	if got, err := probe(context.Background(), req, []string{path, hidden}); err != nil || got != hidden {
		t.Errorf("probe of a hidden text = %q, %v; want %s", got, err, hidden)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got, err := probe(context.Background(), req, []string{path}); err != nil || got != path {
		t.Errorf("probe of a removed text = %q, %v; want %s", got, err, path)
	}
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

// #812 AC-1, AC-2, AC-3, FR-1, EC-6: in the real sandbox, a command that starts a detached child and never
// returns is stopped at the limit with its output and the reason, no process of its sandbox is left, and
// the next command runs.
func TestSandboxIntegrationCommandLimit(t *testing.T) {
	sb := itSandbox(t)
	sb.CommandTimeout = 5 * time.Second
	dir := itCheckout(t)
	run, _ := itCall(t, sb, agent.Request{Agent: agent.Agent{Name: "implementer"}, Dir: dir})
	// The odd durations name the two processes in /proc.
	const child, parent = "98761", "98762"
	out, err := run("setsid sh -c 'touch child-up; exec sleep " + child + "' > /dev/null 2>&1 & " +
		"while [ ! -e child-up ]; do sleep 0.1; done; echo the child is up; sleep " + parent)
	if err == nil || !strings.Contains(err.Error(), "exit status 124") {
		t.Errorf("err = %v, want the status 124", err)
	}
	if !strings.HasPrefix(out, "the child is up\n") || !strings.Contains(out, "it ran for 5s") {
		t.Errorf("output = %q, want the command's line, then the reason", out)
	}
	// The kernel ends the namespace right after bwrap: give it a moment.
	var left []string
	for range 50 {
		if left = sleepers(t, child, parent); len(left) == 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(left) != 0 {
		t.Errorf("processes of the sandbox are left: %q", left)
	}
	if out, err := run("echo next"); err != nil || out != "next\n" {
		t.Errorf("the next command = %q, %v", out, err)
	}
}

// #815 AC-1, AC-2, FR-2: in the real sandbox, with simulated memory figures, the command that exhausts the
// memory is stopped with its detached child, and the next one runs.
func TestSandboxIntegrationMemoryStop(t *testing.T) {
	sb := itSandbox(t)
	const child, parent = "98763", "98764"
	// Looked at within the call, whose end would reap them anyway. The kernel ends the namespace right after
	// bwrap: give it a moment.
	gone := filepath.Join(t.TempDir(), "gone")
	memoryStopCall(t, sb, sb.Exe, "setsid sleep "+child+" > /dev/null 2>&1 & echo started; exec sleep "+parent,
		"i=0; while [ $i -lt 50 ]; do i=$((i+1)); cat /proc/[0-9]*/cmdline 2>/dev/null | tr '\\0' ' ' | grep -q 'sleep 9876[34]' || { : > '"+gone+"'; break; }; sleep 0.1; done")
	if _, err := os.Stat(gone); err != nil {
		t.Error("processes of the sandbox were left after the stop")
	}
}

// sleepers are the command lines of the live `sleep <duration>` processes of the host.
func sleepers(t *testing.T, durations ...string) []string {
	t.Helper()
	files, err := filepath.Glob("/proc/[0-9]*/cmdline")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range files {
		b, _ := os.ReadFile(f) // it may have exited since
		for _, d := range durations {
			if string(b) == "sleep\x00"+d+"\x00" {
				out = append(out, f+": sleep "+d)
			}
		}
	}
	return out
}
