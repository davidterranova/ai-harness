package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// The working copy of the merge pass is a clone in a temporary directory, removed afterwards, and
// nothing is left behind when the clone fails (#256).
func TestMergeCopyLeavesNoWorkingCopyBehind(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	root := t.TempDir()
	origin := filepath.Join(root, "origin.git")
	gitIn(t, root, "init", "--quiet", "--bare", "--initial-branch=main", origin)
	gitIn(t, root, "clone", "--quiet", origin, "seed")
	gitIn(t, filepath.Join(root, "seed"), "commit", "--quiet", "--allow-empty", "-m", "seed")
	gitIn(t, filepath.Join(root, "seed"), "push", "--quiet", "origin", "HEAD:main")
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.Background()

	c, done, err := mergeCopy("file://"+origin, mem, log)(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if existed, err := c.PrepareBranch(ctx, "main", "main"); err != nil || !existed {
		t.Fatalf("PrepareBranch in the copy = %t, %v", existed, err)
	}
	if entries, _ := os.ReadDir(tmp); len(entries) != 1 {
		t.Fatalf("%d entries in the temporary directory, want the copy", len(entries))
	}
	done()
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Fatalf("the copy is left behind: %v", entries)
	}

	if _, _, err := mergeCopy("file://"+filepath.Join(root, "missing.git"), mem, log)(ctx); err == nil {
		t.Fatal("a clone of a missing repository must fail")
	}
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Fatalf("a failed clone left %v behind", entries)
	}
}
