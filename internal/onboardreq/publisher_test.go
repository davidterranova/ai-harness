package onboardreq

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// Publishing twice leaves one commit on the branch, made from main with the latest content: the
// branch of an open pull request is replaced, not appended to.
func TestGitPublisherRebuildsTheBranchFromBase(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	origin := filepath.Join(root, "origin.git")
	seed := filepath.Join(root, "seed")
	git(t, root, "init", "--quiet", "--bare", "--initial-branch=main", origin)
	git(t, root, "clone", "--quiet", origin, seed)
	if err := os.WriteFile(filepath.Join(seed, "README.md"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, seed, "add", ".")
	git(t, seed, "commit", "--quiet", "-m", "seed")
	git(t, seed, "push", "--quiet", "origin", "HEAD:main")

	p := GitPublisher{URL: origin, AuthorName: "ai-bot", AuthorEmail: "ai-bot@example.com"}
	for _, content := range []string{"first\n", "second\n"} {
		if err := p.Publish(ctx, "main", "onboard/homelab__x", "chore: onboard", "projects/homelab__x.yaml", content); err != nil {
			t.Fatal(err)
		}
	}
	if got := git(t, origin, "show", "onboard/homelab__x:projects/homelab__x.yaml"); got != "second\n" {
		t.Fatalf("branch file = %q", got)
	}
	if n := strings.TrimSpace(git(t, origin, "rev-list", "--count", "main..onboard/homelab__x")); n != "1" {
		t.Fatalf("branch is %s commits ahead of main, want 1", n)
	}
	if got := git(t, origin, "log", "-1", "--format=%an", "onboard/homelab__x"); strings.TrimSpace(got) != "ai-bot" {
		t.Fatalf("author = %q", got)
	}
}

func TestGitPublisherReportsAnUnreachableRemote(t *testing.T) {
	p := GitPublisher{URL: filepath.Join(t.TempDir(), "missing.git")}
	err := p.Publish(context.Background(), "main", "b", "m", "p.yaml", "x")
	if err == nil || !strings.Contains(err.Error(), "clone ai-harness") {
		t.Fatalf("Publish = %v", err)
	}
}
