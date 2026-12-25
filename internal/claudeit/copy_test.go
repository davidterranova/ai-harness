package claudeit

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// git runs git in dir, without the user's configuration, and returns its output.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// dirtyCheckout is a scratch checkout, or a linked worktree of one, with a changed file, a deleted one, a
// new one added with git add, a tracked one that .gitignore names, and untracked files.
func dirtyCheckout(t *testing.T, worktree bool) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	for name, content := range map[string]string{
		"changed.txt": "old\n", "deleted.txt": "gone\n", "sub/kept.txt": "kept\n", ".gitignore": "ignored.txt\n", "ignored.txt": "tracked\n",
	} {
		write(t, dir, name, content)
	}
	git(t, dir, "add", "-A", "-f")
	git(t, dir, "commit", "-q", "-m", "initial")
	if worktree {
		linked := filepath.Join(t.TempDir(), "linked")
		git(t, dir, "worktree", "add", "-q", "-b", "other", linked)
		dir = linked
	}
	write(t, dir, "changed.txt", "new\n")
	if err := os.Remove(filepath.Join(dir, "deleted.txt")); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "added.txt", "added\n")
	git(t, dir, "add", "added.txt")
	write(t, dir, ".claude/settings.json", `{"hooks":{}}`)
	write(t, dir, "broken.go", "not go")
	return dir
}

func newCopy(t *testing.T, tar []byte) string {
	t.Helper()
	dir := t.TempDir()
	if err := extract(tar, dir); err != nil {
		t.Fatal(err)
	}
	if err := commit(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

// AC-4, AC-5, AC-7, AC-14, EC-1 to EC-4, EC-8: a clean copy holds the tracked files with their
// working-tree content, is a git repository of its own, and leaves the checkout as it was.
func TestCleanCopy(t *testing.T) {
	for name, worktree := range map[string]bool{"checkout": false, "linked worktree": true} {
		t.Run(name, func(t *testing.T) {
			src := dirtyCheckout(t, worktree)
			state := func() string {
				return git(t, src, "status", "--porcelain") + git(t, src, "count-objects", "-v")
			}
			before := state()
			// A git hook's variables must not redirect the script.
			t.Setenv("GIT_INDEX_FILE", filepath.Join(t.TempDir(), "elsewhere"))
			tar, err := archive(filepath.Join(src, "sub")) // any directory of the checkout stands for it
			if err != nil {
				t.Fatal(err)
			}
			one, two := newCopy(t, tar), newCopy(t, tar)
			if err := os.Unsetenv("GIT_INDEX_FILE"); err != nil {
				t.Fatal(err)
			}

			want := map[string]string{"changed.txt": "new\n", "added.txt": "added\n", "sub/kept.txt": "kept\n", "ignored.txt": "tracked\n", ".gitignore": "ignored.txt\n"}
			files := strings.Fields(git(t, one, "ls-tree", "-r", "--name-only", "HEAD"))
			if len(files) != len(want) {
				t.Errorf("the copy's commit holds %q, want %d files", files, len(want))
			}
			for name, content := range want {
				if got, err := os.ReadFile(filepath.Join(one, name)); err != nil || string(got) != content {
					t.Errorf("%s = %q, %v; want %q", name, got, err, content)
				}
			}
			for _, name := range []string{"deleted.txt", ".claude", "broken.go"} {
				if _, err := os.Lstat(filepath.Join(one, name)); !os.IsNotExist(err) {
					t.Errorf("the copy holds %s (%v)", name, err)
				}
			}
			if st := git(t, one, "status", "--porcelain"); st != "" {
				t.Errorf("git status of a new copy = %q, want it clean", st)
			}
			if a, b := git(t, one, "log", "--format=%s"), git(t, two, "log", "--format=%s"); a == b || strings.Count(a, "\n") != 1 {
				t.Errorf("commit subjects %q and %q, want one commit each, whose subject cannot be guessed", a, b)
			}

			write(t, one, "written.txt", "by a test\n")
			if _, err := os.Lstat(filepath.Join(two, "written.txt")); !os.IsNotExist(err) {
				t.Errorf("a file written in one copy is in the other (%v)", err)
			}
			if after := state(); after != before {
				t.Errorf("the checkout changed:\n%s\nwas:\n%s", after, before)
			}
		})
	}
}

// The user's git configuration (signing, hooks, a global ignore file) has no effect on a copy.
func TestCleanCopyIgnoresTheUsersGitConfig(t *testing.T) {
	src := dirtyCheckout(t, false)
	home := t.TempDir()
	write(t, home, "ignore", "*.txt\n")
	write(t, home, "hooks/pre-commit", "#!/bin/sh\nexit 1\n")
	if err := os.Chmod(filepath.Join(home, "hooks", "pre-commit"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, home, "config", "[commit]\n\tgpgsign = true\n[gpg]\n\tprogram = false\n[core]\n\thooksPath = "+home+"/hooks\n\texcludesFile = "+home+"/ignore\n")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "config"))
	tar, err := archive(src)
	if err != nil {
		t.Fatal(err)
	}
	if files := git(t, newCopy(t, tar), "ls-tree", "-r", "--name-only", "HEAD"); !strings.Contains(files, "changed.txt") {
		t.Errorf("the copy's commit holds %q, want changed.txt too", files)
	}
}

func TestCleanCopyFailsWithTheCause(t *testing.T) {
	if _, err := archive(t.TempDir()); err == nil || !strings.Contains(err.Error(), "not a git repository") {
		t.Errorf("archive outside a repository: %v, want git's cause", err)
	}
	// commit never adds a commit to a repository that exists, the developer's for one.
	src := dirtyCheckout(t, false)
	if err := commit(src); err == nil || !strings.Contains(err.Error(), "already") {
		t.Errorf("commit in a repository: %v, want a refusal", err)
	}
	if err := extract([]byte("not a tar"), t.TempDir()); err == nil {
		t.Error("extract accepted a broken tar")
	}
}

// RepoCopy is a copy of this repository, whose git gives the commit of go.mod (AC-6, FR-5).
func TestRepoCopy(t *testing.T) {
	dir := RepoCopy(t)
	if _, err := os.Stat(filepath.Join(dir, "harness", "claude.yaml")); err != nil {
		t.Errorf("the copy has no harness definitions: %v", err)
	}
	if s := git(t, dir, "log", "-1", "--format=%s", "go.mod"); !strings.HasPrefix(s, "clean copy ") {
		t.Errorf("commit subject of go.mod = %q", s)
	}
}
