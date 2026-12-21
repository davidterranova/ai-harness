package dispatch

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// The tests of this file run the engine's guard around each agent call (#445) on a real git checkout:
// a bare origin and a clone the engine works in, with the in-memory forge.

const implementerBranch = "ai/4-issue-4"

var gitIdentity = []string{"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), gitIdentity...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// realCheckout is a bare origin whose main holds a.go, doomed.go, a .gitignore of *.log and a CI
// workflow, and the engine's clone of it.
func realCheckout(t *testing.T) (repo gitops.Repo, origin string) {
	t.Helper()
	root := t.TempDir()
	origin = filepath.Join(root, "origin.git")
	seed := filepath.Join(root, "seed")
	gitIn(t, root, "init", "--quiet", "--bare", "--initial-branch=main", origin)
	gitIn(t, root, "clone", "--quiet", origin, seed)
	writeFile(t, filepath.Join(seed, "a.go"), "package a\n")
	writeFile(t, filepath.Join(seed, "doomed.go"), "package a\n")
	writeFile(t, filepath.Join(seed, ".gitignore"), "*.log\n")
	writeFile(t, filepath.Join(seed, ".gitea", "workflows", "ci.yaml"), "on: push\n")
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "--quiet", "-m", "seed")
	gitIn(t, seed, "push", "--quiet", "origin", "HEAD:main")
	work := filepath.Join(root, "work")
	gitIn(t, root, "clone", "--quiet", origin, work)
	return gitops.Repo{Dir: work, AuthorName: "ai-bot", AuthorEmail: "ai-bot@example.com"}, origin
}

// remoteFiles lists the files of ref in the bare origin; nil when the ref does not exist.
func remoteFiles(t *testing.T, origin, ref string) []string {
	t.Helper()
	if err := exec.Command("git", "-C", origin, "rev-parse", "--verify", "--quiet", ref).Run(); err != nil {
		return nil
	}
	return strings.Fields(gitIn(t, origin, "ls-tree", "-r", "--name-only", ref))
}

func remoteFile(t *testing.T, origin, ref, path string) string {
	t.Helper()
	return gitIn(t, origin, "show", ref+":"+path)
}

// guardAgents are the definitions of these tests: the implementer, which delivers, and the five agents
// that do not. None has a bare Bash, so a real ClaudeCLI needs no sandbox to run them.
var guardAgents = map[string]string{
	"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
	"agents/reviewer.yaml":    "name: reviewer\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true }\n",
	"agents/refiner.yaml":     "name: refiner\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true }\n",
	"agents/architect.yaml":   "name: architect\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true }\n",
	"agents/challenger.yaml":  "name: challenger\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true }\n",
	"agents/assistant.yaml":   "name: assistant\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true }\n",
}

// guardSetup is ticket 4 in In Progress on feature@2, ready for the implementer, and issue 7 for a
// question, with the job's checkout a real gitops.Repo. checks are the project's checks.
func guardSetup(t *testing.T, runner agent.Runner, checks []string) (*forge.Memory, *Service, gitops.Repo, string) {
	t.Helper()
	repo, origin := realCheckout(t)
	mem, svc := setup(t, runner)
	ctx := context.Background()
	for _, name := range []string{"status/todo", "status/in-progress", "status/in-review", "status/done", "workflow/feature@2"} {
		if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	mem.AddIssue(4, true, "workflow/feature@2", "status/in-progress")
	svc.Repo = "homelab/ai-harness"
	svc.AllowedUsers = []string{"dev"}
	cfg, err := agent.Load(fsys(guardAgents))
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents = cfg
	svc.Dir = repo.Dir
	svc.Work = repo
	ok := func(context.Context, string, string) (string, error) { return "ok", nil }
	svc.States = &StateRunner{Catalog: featureV2(t), Project: project.Config{Checks: checks}, Work: repo, Checks: ok}
	return mem, svc, repo, origin
}

// checkoutRunner runs one step per call, on the call's directory, and returns its result.
type checkoutRunner struct {
	t     *testing.T
	steps []checkoutStep
	calls int
}

type checkoutStep struct {
	do  func(t *testing.T, dir string)
	res agent.Result
	err error
}

func (r *checkoutRunner) Run(_ context.Context, req agent.Request) (agent.Result, error) {
	if r.calls >= len(r.steps) {
		return agent.Result{}, errors.New("unexpected run")
	}
	s := r.steps[r.calls]
	r.calls++
	if s.do != nil {
		s.do(r.t, req.Dir)
	}
	return s.res, s.err
}

// meddle writes, changes and deletes files of the checkout as an agent could through Bash, an ignored
// file and a hook of .git included.
func meddle(t *testing.T, dir string) {
	writeFile(t, filepath.Join(dir, "new.go"), "package a // new\n")
	writeFile(t, filepath.Join(dir, "a.go"), "package a // changed\n")
	writeFile(t, filepath.Join(dir, "build.log"), "ignored\n")
	writeFile(t, filepath.Join(dir, ".git", "hooks", "pre-commit"), "#!/bin/sh\ntouch "+filepath.Join(dir, "hooked")+"\n")
	if err := os.Remove(filepath.Join(dir, "doomed.go")); err != nil {
		t.Fatal(err)
	}
}

// implementB is the implementer's step: it adds b.go and reports.
func implementB() checkoutStep {
	return checkoutStep{
		do:  func(t *testing.T, dir string) { writeFile(t, filepath.Join(dir, "b.go"), "package a // b\n") },
		res: agent.Result{Text: "COMMIT: feat: add b (#4)\n\nAdds b."},
	}
}

// assertOnlyTheImplementersChange holds that the implementer's pushed branch and its pull request hold
// b.go, and nothing an earlier agent of the job wrote, changed or deleted.
func assertOnlyTheImplementersChange(t *testing.T, mem *forge.Memory, origin, dir string) {
	t.Helper()
	files := remoteFiles(t, origin, implementerBranch)
	if !slices.Contains(files, "b.go") || !slices.Contains(files, "doomed.go") || slices.Contains(files, "new.go") || slices.Contains(files, "build.log") {
		t.Fatalf("pushed files = %v, want b.go and doomed.go, without new.go and build.log", files)
	}
	if got := remoteFile(t, origin, implementerBranch, "a.go"); got != "package a\n" {
		t.Errorf("a.go on the branch = %q, want it unchanged", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "hooked")); err == nil {
		t.Error("the engine's commit ran a hook an earlier agent wrote")
	}
	if len(mem.Pulls) != 1 || strings.Contains(mem.Pulls[0].Body, "new.go") {
		t.Errorf("pulls = %+v", mem.Pulls)
	}
}

// AC-9 (FR-2, FR-9, EC-4): what a non-editing agent writes, changes or deletes through Bash, ending in
// success, in failure or in a timeout, reaches neither a later commit of the job nor its pull request.
// Every agent call goes through runAgent, where the guard sits, so each agent is run through it.
func TestNonEditingAgentsChangesNeverReachACommit(t *testing.T) {
	outcomes := []struct {
		name string
		err  error
	}{
		{"success", nil},
		{"failure", errors.New("boom")},
		{"timeout", &agent.TimeoutError{Agent: "x", Timeout: time.Minute}},
	}
	for _, name := range []string{"reviewer", "refiner", "architect", "challenger", "assistant"} {
		for _, o := range outcomes {
			t.Run(name+" "+o.name, func(t *testing.T) {
				ctx := context.Background()
				runner := &checkoutRunner{t: t, steps: []checkoutStep{{do: meddle, res: agent.Result{Text: "done"}, err: o.err}, implementB()}}
				mem, svc, repo, origin := guardSetup(t, runner, nil)
				a, err := svc.Agents.Agent(name)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := svc.runAgent(ctx, 4, a, fixedTask("task", "task"), nil, ""); (err != nil) != (o.err != nil) {
					t.Fatalf("runAgent = %v, want %v", err, o.err)
				}
				if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
					t.Fatalf("RunState = %t, %v", ran, err)
				}
				assertOnlyTheImplementersChange(t, mem, origin, repo.Dir)
			})
		}
	}
}

// AC-9 (EC-5): an `/ai ask` on an issue, where the engine prepares no checkout, still leaves nothing
// behind for a later commit, whether the assistant answers or fails.
func TestAskOnAnIssueLeavesNothingForALaterCommit(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "answered", true: "failed"}[fail], func(t *testing.T) {
			ctx := context.Background()
			first := checkoutStep{do: meddle, res: agent.Result{Text: "an answer"}}
			if fail {
				first.err = errors.New("boom")
			}
			runner := &checkoutRunner{t: t, steps: []checkoutStep{first, implementB()}}
			mem, svc, repo, origin := guardSetup(t, runner, nil)
			mem.AddComment(7, "dev", "/ai ask anything?")
			if _, err := svc.HandleIssue(ctx, 7); err != nil {
				t.Fatal(err)
			}
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			assertOnlyTheImplementersChange(t, mem, origin, repo.Dir)
		})
	}
}

// AC-7 (FR-10, EC-2): a commit the implementer makes through a wrapper fails the run with a message that
// names it, and nothing reaches the remote.
func TestACommitThroughAWrapperFailsTheRun(t *testing.T) {
	ctx := context.Background()
	commit := checkoutStep{
		do: func(t *testing.T, dir string) {
			writeFile(t, filepath.Join(dir, "a.go"), "package a // sneaky\n")
			cmd := exec.Command("env", "git", "-C", ".", "commit", "-q", "-am", "sneaky")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), gitIdentity...)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("commit: %v\n%s", err, out)
			}
		},
		res: agent.Result{Text: "COMMIT: feat: sneaky (#4)\n\nSneaky."},
	}
	runner := &checkoutRunner{t: t, steps: []checkoutStep{commit}}
	mem, svc, _, origin := guardSetup(t, runner, nil)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if files := remoteFiles(t, origin, implementerBranch); files != nil {
		t.Fatalf("the branch reached the remote: %v", files)
	}
	if len(mem.Pulls) != 0 {
		t.Fatalf("pulls = %+v", mem.Pulls)
	}
	if c := lastComment(mem, 4); !strings.Contains(c, "HEAD's commit moved") || !strings.Contains(c, "Nothing was pushed") {
		t.Fatalf("failure report = %q", c)
	}
	if is, _ := mem.GetIssue(ctx, 4); !is.HasLabel("ai/failed") {
		t.Fatalf("labels = %v", is.Labels)
	}
}

// AC-14 (FR-16, EC-6): a CI workflow the implementer writes through Bash is not pushed: the pull
// request carries its patch.
func TestACIFileWrittenThroughBashIsHandedOff(t *testing.T) {
	ctx := context.Background()
	write := checkoutStep{
		do: func(t *testing.T, dir string) {
			writeFile(t, filepath.Join(dir, ".gitea", "workflows", "x.yaml"), "on: pull_request\n")
			writeFile(t, filepath.Join(dir, "b.go"), "package a // b\n")
		},
		res: agent.Result{Text: "COMMIT: feat: add b (#4)\n\nAdds b."},
	}
	runner := &checkoutRunner{t: t, steps: []checkoutStep{write}}
	mem, svc, _, origin := guardSetup(t, runner, nil)
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	files := remoteFiles(t, origin, implementerBranch)
	if !slices.Contains(files, "b.go") || slices.Contains(files, ".gitea/workflows/x.yaml") {
		t.Fatalf("pushed files = %v, want b.go without .gitea/workflows/x.yaml", files)
	}
	if len(mem.Pulls) != 1 || !strings.Contains(mem.Pulls[0].Body, "diff --git a/.gitea/workflows/x.yaml") {
		t.Fatalf("the pull request carries no patch of x.yaml: %+v", mem.Pulls)
	}
}

// fakeClaude writes a fake claude CLI, a shell script with body after it has read its task, and returns
// its path.
func fakeClaude(t *testing.T, body string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ncat >/dev/null\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

// leftWriter is a shell line that leaves a process, in a session of its own, which waits on fifo and
// then writes path, relative to the call's directory: the write comes after the report.
func leftWriter(fifo, path string) string {
	return "setsid sh -c 'read x < " + fifo + "; mkdir -p \"$(dirname " + path + ")\"; echo late > " + path + "' </dev/null >/dev/null 2>&1 &\n"
}

// assertNoWriterLeft holds that nothing waits on fifo any more: opening it for writing without a
// reader fails with ENXIO. A process left alive would be waiting there, and would write after it.
func assertNoWriterLeft(t *testing.T, fifo string) {
	t.Helper()
	f, err := os.OpenFile(fifo, os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err == nil {
		_, _ = f.WriteString("go\n")
		_ = f.Close()
		t.Fatal("a process the agent left is still running after its run ended")
	}
	if !errors.Is(err, syscall.ENXIO) {
		t.Fatal(err)
	}
}

func makeFifo(t *testing.T) string {
	t.Helper()
	fifo := filepath.Join(t.TempDir(), "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	return fifo
}

const reportB = `echo 'package a // b' > b.go
printf '%s\n' '{"type":"result","result":"COMMIT: feat: add b (#4)\n\nAdds b.","num_turns":1}'
`

// AC-15 (FR-12, EC-7): a process the implementer leaves, which writes a CI workflow after the report,
// is stopped before the engine delivers: the pushed branch never holds its file.
func TestAProcessLeftByTheImplementerIsStoppedBeforeDelivery(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the engine reaps a process left after setsid on Linux only")
	}
	ctx := context.Background()
	fifo := makeFifo(t)
	cli := &agent.ClaudeCLI{Bin: fakeClaude(t, leftWriter(fifo, ".gitea/workflows/late.yaml")+reportB), WaitDelay: time.Second}
	mem, svc, repo, origin := guardSetup(t, cli, nil)
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v: %q", ran, err, mem.Comments[4])
	}
	assertNoWriterLeft(t, fifo)
	files := remoteFiles(t, origin, implementerBranch)
	if !slices.Contains(files, "b.go") || slices.Contains(files, ".gitea/workflows/late.yaml") {
		t.Fatalf("pushed files = %v", files)
	}
	if _, err := os.Stat(filepath.Join(repo.Dir, ".gitea", "workflows", "late.yaml")); err == nil {
		t.Error("late.yaml was written to the checkout")
	}
}

// AC-23 (FR-12, FR-9, EC-7): a process the reviewer leaves, which writes late.go after its report, is
// stopped before the implementer's run in the same job: the implementer's commit does not hold late.go.
func TestAProcessLeftByTheReviewerNeverReachesTheImplementersCommit(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the engine reaps a process left after setsid on Linux only")
	}
	ctx := context.Background()
	fifo := makeFifo(t)
	seen := filepath.Join(t.TempDir(), "reviewed")
	script := "if [ ! -e " + seen + " ]; then\n  touch " + seen + "\n  " + leftWriter(fifo, "late.go") +
		`  echo '{"type":"result","result":"LGTM","num_turns":1}'` + "\n  exit 0\nfi\n" + reportB
	cli := &agent.ClaudeCLI{Bin: fakeClaude(t, script), WaitDelay: time.Second}
	mem, svc, _, origin := guardSetup(t, cli, nil)
	reviewer, err := svc.Agents.Agent("reviewer")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.runAgent(ctx, 4, reviewer, fixedTask("task", "review"), nil, ""); err != nil {
		t.Fatalf("reviewer: %v", err)
	}
	assertNoWriterLeft(t, fifo)
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v: %q", ran, err, mem.Comments[4])
	}
	files := remoteFiles(t, origin, implementerBranch)
	if !slices.Contains(files, "b.go") || slices.Contains(files, "late.go") {
		t.Fatalf("pushed files = %v", files)
	}
}
