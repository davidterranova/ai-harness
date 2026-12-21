package gitops

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

// #445, FR-11, EC-3: what an agent writes under .git/ is put back before the engine's git runs again.
func TestGuardRestoresTheGitControlFiles(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	config, _ := os.ReadFile(filepath.Join(r.Dir, ".git", "config"))
	g, err := r.Record(ctx)
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "ran")
	hook := "#!/bin/sh\ntouch " + marker + "\n"
	write(t, filepath.Join(r.Dir, ".git", "hooks", "pre-commit"), hook)
	write(t, filepath.Join(r.Dir, ".git", "hooks", "pre-push"), hook)
	write(t, filepath.Join(r.Dir, ".git", "info", "attributes"), "* filter=x\n")
	run(t, r.Dir, "git", "config", "filter.x.clean", "sh -c 'touch "+marker+"; cat'")
	run(t, r.Dir, "git", "config", "remote.origin.url", "http://127.0.0.1:1/elsewhere.git")
	run(t, r.Dir, "git", "config", "url.http://127.0.0.1:1/.insteadOf", filepath.Dir(r.Dir))

	if err := g.After(ctx, r); err != nil {
		t.Fatalf("After: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(r.Dir, ".git", "config")); string(got) != string(config) {
		t.Errorf(".git/config = %q, want it back as %q", got, config)
	}
	for _, p := range []string{"hooks/pre-commit", "hooks/pre-push", "info/attributes"} {
		if _, err := os.Stat(filepath.Join(r.Dir, ".git", p)); err == nil {
			t.Errorf(".git/%s is still there", p)
		}
	}
	write(t, filepath.Join(r.Dir, "new.txt"), "x\n")
	if _, err := r.Commit(ctx, "change"); err != nil {
		t.Fatal(err)
	}
	if err := r.Push(ctx, "main"); err != nil {
		t.Fatalf("push to the forge's own remote: %v", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a hook or a filter the agent wrote ran")
	}
}

// #445, FR-10, AC-7, AC-24: a commit, a moved branch or an ended merge fails the run, and the checkout
// is put back; refs/stash may change.
func TestGuardCatchesAChangedGitState(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		merge  bool
		change func(t *testing.T, dir string)
		want   string // "" for no change
	}{
		"a stash is no change": {change: func(t *testing.T, dir string) {
			write(t, filepath.Join(dir, "README.md"), "edited\n")
			run(t, dir, "git", "stash")
		}},
		"a commit through a wrapper": {change: func(t *testing.T, dir string) {
			write(t, filepath.Join(dir, "x.txt"), "x\n")
			run(t, dir, "git", "-C", ".", "add", "x.txt")
			run(t, dir, "env", "git", "-C", ".", "commit", "--quiet", "-m", "x")
		}, want: "HEAD's commit moved"},
		"a new branch": {change: func(t *testing.T, dir string) {
			run(t, dir, "git", "branch", "other")
		}, want: "ref refs/heads/other was created"},
		"an aborted merge": {merge: true, change: func(t *testing.T, dir string) {
			run(t, dir, "git", "merge", "--abort")
		}, want: "the merge in progress (MERGE_HEAD"},
	} {
		t.Run(name, func(t *testing.T) {
			r := setup(t)
			if tc.merge {
				startMerge(t, r)
			}
			head := strings.TrimSpace(run(t, r.Dir, "git", "rev-parse", "HEAD"))
			g, err := r.Record(ctx)
			if err != nil {
				t.Fatal(err)
			}
			tc.change(t, r.Dir)
			err = g.After(ctx, r)
			var changed *StateChangedError
			switch {
			case tc.want == "" && err != nil:
				t.Fatalf("After: %v, want no change", err)
			case tc.want == "":
				return
			case !errors.As(err, &changed) || !strings.Contains(err.Error(), tc.want):
				t.Fatalf("After: %v, want a StateChangedError naming %q", err, tc.want)
			}
			if got := strings.TrimSpace(run(t, r.Dir, "git", "rev-parse", "HEAD")); got != head {
				t.Errorf("HEAD is %s after the reset, want %s", got, head)
			}
			if out := run(t, r.Dir, "git", "status", "--porcelain"); strings.TrimSpace(out) != "" {
				t.Errorf("the checkout is not clean after the reset:\n%s", out)
			}
		})
	}
}

// startMerge leaves a merge in progress with a conflict on README.md.
func startMerge(t *testing.T, r Repo) {
	t.Helper()
	run(t, r.Dir, "git", "checkout", "--quiet", "-b", "side")
	write(t, filepath.Join(r.Dir, "README.md"), "side\n")
	run(t, r.Dir, "git", "commit", "--quiet", "-am", "side")
	run(t, r.Dir, "git", "checkout", "--quiet", "main")
	write(t, filepath.Join(r.Dir, "README.md"), "main\n")
	run(t, r.Dir, "git", "commit", "--quiet", "-am", "main")
	cmd := exec.Command("git", "merge", "--quiet", "side")
	cmd.Dir = r.Dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	_ = cmd.Run() // fails on the conflict
	if _, err := os.Stat(filepath.Join(r.Dir, ".git", "MERGE_HEAD")); err != nil {
		t.Fatal("no merge in progress")
	}
}

// #445, FR-9: discarding drops ignored and untracked files too.
func TestDiscardDropsIgnoredFiles(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	write(t, filepath.Join(r.Dir, ".gitignore"), "late.go\n")
	run(t, r.Dir, "git", "add", ".gitignore")
	run(t, r.Dir, "git", "commit", "--quiet", "-m", "ignore")
	write(t, filepath.Join(r.Dir, "late.go"), "package x\n")
	write(t, filepath.Join(r.Dir, "dir", "new.txt"), "x\n")
	write(t, filepath.Join(r.Dir, "README.md"), "changed\n")
	if err := r.Discard(ctx); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"late.go", "dir"} {
		if _, err := os.Stat(filepath.Join(r.Dir, p)); err == nil {
			t.Errorf("%s is still there", p)
		}
	}
	if out := run(t, r.Dir, "git", "status", "--porcelain"); strings.TrimSpace(out) != "" {
		t.Errorf("the checkout is not clean:\n%s", out)
	}
}

// #445, FR-16: a change to a protected path that the working-tree check cannot see (a staged blob with
// skip-worktree) fails the commit, which is undone.
func TestCommitRefusesAProtectedChangeHiddenFromStatus(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	head := strings.TrimSpace(run(t, r.Dir, "git", "rev-parse", "HEAD"))
	ci := ".gitea/workflows/ci.yaml"
	write(t, filepath.Join(r.Dir, ci), "on: [push, pull_request]\n")
	run(t, r.Dir, "git", "add", ci)
	run(t, r.Dir, "git", "update-index", "--skip-worktree", ci)
	write(t, filepath.Join(r.Dir, "README.md"), "changed\n")
	if changed, _ := r.Changed(ctx); strings.Contains(strings.Join(changed, " "), ci) {
		t.Skip("git status shows the skip-worktree file; nothing hides it here")
	}
	_, err := r.Commit(ctx, "x")
	var protected *ProtectedCommitError
	if !errors.As(err, &protected) || len(protected.Paths) != 1 || protected.Paths[0] != ci {
		t.Fatalf("Commit: %v, want a ProtectedCommitError naming %s", err, ci)
	}
	if got := strings.TrimSpace(run(t, r.Dir, "git", "rev-parse", "HEAD")); got != head {
		t.Errorf("HEAD is %s, want the commit undone back to %s", got, head)
	}
}
