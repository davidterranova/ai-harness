package eval

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

var t0 = time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)

func git(t *testing.T, dir string, at time.Time, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	date := at.Format(time.RFC3339)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func commit(t *testing.T, dir, file, content string, at time.Time) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, at, "add", ".")
	git(t, dir, at, "commit", "--quiet", "-m", file)
	return git(t, dir, at, "rev-parse", "HEAD")
}

// squashMerged is an origin whose pull request #7 was squash-merged into main and whose branch was
// deleted: only refs/pull/7/head is left. The base was at m0 when the run started (t0+2h).
type squashMerged struct {
	origin         string
	m0, p1, p2, sq string
}

func newSquashMerged(t *testing.T) squashMerged {
	t.Helper()
	root := t.TempDir()
	o := squashMerged{origin: filepath.Join(root, "origin.git")}
	seed := filepath.Join(root, "seed")
	git(t, root, t0, "init", "--quiet", "--bare", "--initial-branch=main", o.origin)
	git(t, root, t0, "clone", "--quiet", o.origin, seed)
	o.m0 = commit(t, seed, "README.md", "hello\n", t0)
	git(t, seed, t0, "push", "--quiet", "origin", "HEAD:main")
	git(t, seed, t0, "checkout", "--quiet", "-b", "pr")
	o.p1 = commit(t, seed, "feature.txt", "first\n", t0.Add(time.Hour))
	o.p2 = commit(t, seed, "feature.txt", "second\n", t0.Add(3*time.Hour))
	git(t, seed, t0, "push", "--quiet", "origin", "HEAD:refs/pull/7/head")
	git(t, seed, t0, "checkout", "--quiet", "main")
	o.sq = commit(t, seed, "feature.txt", "second\n", t0.Add(4*time.Hour))
	git(t, seed, t0, "push", "--quiet", "origin", "HEAD:main")
	return o
}

func spec(o squashMerged, head string) CheckoutSpec {
	return CheckoutSpec{
		URL: o.origin, Pull: 7, Base: "main", Head: head,
		Submitted: t0.Add(2 * time.Hour), Started: t0.Add(2 * time.Hour),
		Creds: func(context.Context) (string, string, error) { return "u", "s3cret", nil },
	}
}

func TestPrepareChecksOutTheReviewedCommit(t *testing.T) {
	o := newSquashMerged(t)
	for _, tc := range []struct {
		name         string
		head         string
		want         string
		wantInferred bool
	}{
		{"recorded head= (AC-5)", o.p2, o.p2, false},
		{"inferred before the review, branch deleted (AC-5)", "", o.p1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tmp := t.TempDir()
			t.Setenv("TMPDIR", tmp)
			sc, cleanup, err := Prepare(t.Context(), spec(o, tc.head))
			if err != nil {
				t.Fatal(err)
			}
			if got := git(t, sc.Dir, t0, "rev-parse", "HEAD"); got != tc.want || sc.Commit != tc.want || sc.Inferred != tc.wantInferred {
				t.Errorf("HEAD %s, Commit %s, Inferred %v; want %s, %v", got, sc.Commit, sc.Inferred, tc.want, tc.wantInferred)
			}
			// origin/main is the base as at the run, not the squash commit (O-4), so the diff is the
			// original change, not empty (AC-7).
			if sc.BaseCommit != o.m0 {
				t.Errorf("origin/main at %s, want %s", sc.BaseCommit, o.m0)
			}
			if diff := git(t, sc.Dir, t0, "diff", "origin/main...HEAD"); !strings.Contains(diff, "+++ b/feature.txt") {
				t.Errorf("git diff origin/main...HEAD does not show the change:\n%s", diff)
			}
			// No token in the scratch clone's config (AC-21).
			config, err := os.ReadFile(filepath.Join(sc.Dir, ".git", "config"))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(config), "s3cret") || strings.Contains(string(config), "extraHeader") {
				t.Errorf(".git/config holds the credentials:\n%s", config)
			}
			if err := cleanup(); err != nil {
				t.Fatal(err)
			}
			assertEmpty(t, tmp)
		})
	}
}

func TestPrepareRemovesTheDirectoryOnError(t *testing.T) {
	o := newSquashMerged(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	_, cleanup, err := Prepare(t.Context(), spec(o, strings.Repeat("a", 40)))
	if !errors.Is(err, gitops.ErrNoCommit) {
		t.Fatalf("err %v, want ErrNoCommit", err)
	}
	if cleanup != nil {
		t.Error("a cleanup was returned with the error")
	}
	assertEmpty(t, tmp)
}

func assertEmpty(t *testing.T, dir string) {
	t.Helper()
	left, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Errorf("scratch directories left behind: %v", left)
	}
}
