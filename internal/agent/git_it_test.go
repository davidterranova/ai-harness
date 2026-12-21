package agent

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// itCaches are the writable caches of the job's sandbox, as toolchainCaches in cmd/harness resolves
// them: the Go build and module caches and the user cache directory, so `go run` works in the sandbox.
func itCaches(t *testing.T) []string {
	t.Helper()
	var caches []string
	if out, err := exec.Command("go", "env", "GOCACHE", "GOMODCACHE").Output(); err == nil {
		for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if l = strings.TrimSpace(l); l != "" && l != "off" {
				caches = append(caches, l)
			}
		}
	}
	if d, err := os.UserCacheDir(); err == nil {
		caches = append(caches, d)
	}
	for _, c := range caches {
		if err := os.MkdirAll(c, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return caches
}

func itGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// itClone is a job's checkout of this repository: a shallow, single-branch clone of main of a remote
// whose main and feature/x both hold this repository's HEAD, with origin/feature/x fetched as
// PrepareBranch fetches a run's base. It is unchanged, so `make validate` passes against either branch.
// cmd/harness's sandbox test builds the same one.
func itClone(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	tarball := filepath.Join(root, "head.tar")
	itGit(t, repo, "archive", "--format=tar", "-o", tarball, "HEAD")
	seed := filepath.Join(root, "seed")
	if err := os.Mkdir(seed, 0o700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("tar", "-xf", tarball, "-C", seed).CombinedOutput(); err != nil {
		t.Fatalf("untar HEAD: %v\n%s", err, out)
	}
	itGit(t, seed, "init", "--quiet", "--initial-branch=main")
	itGit(t, seed, "add", "-A")
	itGit(t, seed, "commit", "--quiet", "--no-gpg-sign", "-m", "seed")
	origin := filepath.Join(root, "origin.git")
	itGit(t, root, "init", "--quiet", "--bare", "--initial-branch=main", origin)
	itGit(t, seed, "push", "--quiet", origin, "HEAD:refs/heads/main", "HEAD:refs/heads/feature/x")
	work := filepath.Join(root, "work")
	itGit(t, root, "clone", "--quiet", "--depth=1", "--single-branch", "--branch=main", "file://"+origin, work)
	itGit(t, work, "fetch", "--quiet", "--depth=1", "origin", "+refs/heads/feature/x:refs/remotes/origin/feature/x")
	return work
}

// gitCommands are the commands of #462 the implementer's Bash must run, and a line each output holds.
var gitCommands = []struct{ command, holds string }{
	{"git ls-tree HEAD", "go.mod"},            // AC-1
	{`git ls-tree "$HARNESS_BASE"`, "go.mod"}, // AC-2
	{"make validate", "workflow version"},     // AC-3
}

const gitTask = `This is a test of your Bash tool. Do not edit any file. Run each of these three commands with the Bash tool, one per call, exactly as written:
1. git ls-tree HEAD
2. git ls-tree "$HARNESS_BASE"
3. make validate
Then reply with one short line per command saying whether it succeeded, then a last line: RESULT: done`

// TestImplementerGitIntegration checks, with the pinned CLI and in each auth mode, that the real
// implementer's tool list and the job's sandbox let its Bash run git and `make validate` on a run whose
// pull request targets feature/x (#462 AC-1 to AC-3, FR-4): each command exits 0 (its result is no
// error) and prints what it should. newITSandbox's run checks that no credential reaches any result.
func TestImplementerGitIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range AuthModes {
		t.Run(mode, func(t *testing.T) {
			checkout := itClone(t)
			sb := newITSandbox(t, mode, checkout)
			a, err := cfg.Agent("implementer")
			if err != nil {
				t.Fatal(err)
			}
			// The real tool list and prompt; a small model and limits keep the test cheap.
			a.Model, a.MaxTurns, a.Timeout = "claude-haiku-5-5", 12, 10*time.Minute
			res, stream, transcript := sb.run(t, Request{Agent: a, Dir: checkout, Task: gitTask, Base: "feature/x"})
			if !strings.Contains(res.Text, "RESULT: done") {
				t.Errorf("result %q has no report line\n%s", res.Text, transcript)
			}
			for _, p := range gitProblems(stream) {
				t.Error(p)
			}
		})
	}
}

// gitProblems lists what is wrong with the implementer's runs of gitCommands, as plain text: a command
// it never ran, or whose every run failed or lacks its line.
func gitProblems(s *itStream) []string {
	var problems []string
	for _, c := range gitCommands {
		runs := s.bashRuns(c.command)
		if len(runs) == 0 {
			problems = append(problems, "the implementer never ran "+c.command)
			continue
		}
		ok := false
		for _, r := range runs {
			ok = ok || (!r.isError && strings.Contains(r.content, c.holds))
		}
		if !ok {
			problems = append(problems, c.command+" failed: "+clip(runs[len(runs)-1].content, 400))
		}
	}
	return problems
}

// TestGitProblems checks, with no CLI, how the test above reads a recorded stream.
func TestGitProblems(t *testing.T) {
	line := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	call := func(id, command string, isError bool, out string) string {
		return line(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{
			map[string]any{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": command}}}}}) + "\n" +
			line(map[string]any{"type": "user", "message": map[string]any{"content": []any{
				map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": isError, "content": out}}}}) + "\n"
	}
	all := call("1", "git ls-tree HEAD", false, "100644 blob a\tgo.mod") +
		call("2", ` git ls-tree "$HARNESS_BASE" `, false, "100644 blob a\tgo.mod") +
		call("3", "make validate", false, "ok: 9 workflow version(s), 8 agent(s)")
	for _, tc := range []struct {
		name, stream string
		want         []string // substrings, one per expected problem
	}{
		{"all pass", all, nil},
		{"a retry passes", call("0", "make validate", true, "exit 2") + all, nil},
		{"exit 128", strings.Replace(all, `"is_error":false,"tool_use_id":"1"`, `"is_error":true,"tool_use_id":"1"`, 1),
			[]string{"git ls-tree HEAD failed"}},
		{"refused", call("1", "git ls-tree HEAD", true, "This command requires approval") +
			call("2", `git ls-tree "$HARNESS_BASE"`, false, "100644 blob a\tgo.mod") + call("3", "make validate", false, "ok: 1 workflow version(s)"),
			[]string{"requires approval"}},
		{"not run", call("1", "git ls-tree HEAD", false, "go.mod"),
			[]string{`never ran git ls-tree "$HARNESS_BASE"`, "never ran make validate"}},
		{"in a subagent only", strings.ReplaceAll(all, `"type":"assistant"`, `"parent_tool_use_id":"a","type":"assistant"`),
			[]string{"never ran git ls-tree HEAD", "never ran git ls-tree", "never ran make validate"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := gitProblems(parseITStream([]byte(tc.stream)))
			if len(got) != len(tc.want) {
				t.Fatalf("problems = %q, want %d matching %q", got, len(tc.want), tc.want)
			}
			for i, w := range tc.want {
				if !strings.Contains(got[i], w) {
					t.Errorf("problem %d = %q, want it to name %q", i, got[i], w)
				}
			}
		})
	}
}
