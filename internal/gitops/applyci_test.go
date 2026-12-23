package gitops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var indexBlobs = regexp.MustCompile(`(?m)^index ([0-9a-f]{40})\.\.([0-9a-f]{40})`)

// handedOver makes an agent's change to two CI files on a branch, keeps it as a patch the way the
// engine does and reverts it; it returns the patch and the blobs it leaves.
func handedOver(t *testing.T, r Repo) (patch string, want []PathBlob) {
	t.Helper()
	ctx := context.Background()
	if _, err := r.PrepareBranch(ctx, "ai/1-x", "main"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, ".gitea", "workflows", "ci.yaml"), []byte("on: pull_request\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, ".gitea", "workflows", "new.yaml"), []byte("on: push\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	paths := []string{".gitea/workflows/ci.yaml", ".gitea/workflows/new.yaml"}
	patch, err := r.Patch(ctx, paths)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Restore(ctx, paths); err != nil {
		t.Fatal(err)
	}
	for i, m := range indexBlobs.FindAllStringSubmatch(patch, -1) {
		want = append(want, PathBlob{Path: paths[i], Blob: m[2]})
	}
	if len(want) != 2 {
		t.Fatalf("the patch has %d index lines:\n%s", len(want), patch)
	}
	return patch, want
}

func TestApplyCICommitsOnlyThePatch(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	patch, want := handedOver(t, r)
	if err := r.Discard(ctx); err != nil {
		t.Fatal(err)
	}
	// A fresh branch of the base: the apply starts from a clean tree, as the command does.
	if err := r.ResetBranch(ctx, "ai-ci/1-abc", "main"); err != nil {
		t.Fatal(err)
	}
	sha, err := r.ApplyCI(ctx, patch, "ci: apply the CI changes handed over in #5\n\nRequested by @dev", want, nil)
	if err != nil || len(sha) != 12 {
		t.Fatalf("ApplyCI = %q, %v", sha, err)
	}
	if got := run(t, r.Dir, "git", "show", "--format=%an|%s", "--name-only", "HEAD"); !strings.HasPrefix(got, "ai-bot|ci: apply the CI changes handed over in #5") ||
		!strings.Contains(got, ".gitea/workflows/ci.yaml") || !strings.Contains(got, ".gitea/workflows/new.yaml") {
		t.Fatalf("the commit = %q", got)
	}
	if err := r.Push(ctx, "ai-ci/1-abc"); err != nil {
		t.Fatal(err)
	}
	if got := run(t, r.Dir, "git", "show", "origin/ai-ci/1-abc:.gitea/workflows/new.yaml"); got != "on: push\n" {
		t.Fatalf("the pushed file = %q", got)
	}
}

func TestApplyCIRefusesAPathOutsideTheProtectedPrefixes(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	if err := os.WriteFile(filepath.Join(r.Dir, "README.md"), []byte("hello\nmore\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	patch := run(t, r.Dir, "git", "diff", "--full-index")
	run(t, r.Dir, "git", "checkout", "--quiet", "--", "README.md")
	head := run(t, r.Dir, "git", "rev-parse", "HEAD")
	m := indexBlobs.FindStringSubmatch(patch)
	_, err := r.ApplyCI(ctx, patch, "ci: apply", []PathBlob{{Path: "README.md", Blob: m[2]}}, nil)
	if !errors.Is(err, ErrPatch) {
		t.Fatalf("ApplyCI = %v, want ErrPatch", err)
	}
	if run(t, r.Dir, "git", "rev-parse", "HEAD") != head {
		t.Error("a commit was made")
	}
	if changed, _ := r.Changed(ctx); len(changed) != 0 {
		t.Errorf("the tree is not clean: %v", changed)
	}
}

func TestApplyCIRefusesAndLeavesTheTreeClean(t *testing.T) {
	tests := []struct {
		name   string
		setup  func(t *testing.T, r Repo, patch string, want []PathBlob) (string, []PathBlob)
		wantIs bool
	}{
		{
			name: "a blob other than the one the patch makes",
			setup: func(t *testing.T, r Repo, patch string, want []PathBlob) (string, []PathBlob) {
				want[0].Blob = strings.Repeat("1", 40)
				return patch, want
			},
			wantIs: true,
		},
		{
			name: "a file that should be gone",
			setup: func(t *testing.T, r Repo, patch string, want []PathBlob) (string, []PathBlob) {
				want[1].Blob = ZeroBlob
				return patch, want
			},
			wantIs: true,
		},
		{
			name: "a patch that does not apply",
			setup: func(t *testing.T, r Repo, patch string, want []PathBlob) (string, []PathBlob) {
				if err := os.WriteFile(filepath.Join(r.Dir, ".gitea", "workflows", "ci.yaml"), []byte("changed\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				run(t, r.Dir, "git", "commit", "--quiet", "-am", "someone else changed it")
				return patch, want
			},
			wantIs: true,
		},
		{
			name: "a dirty tree",
			setup: func(t *testing.T, r Repo, patch string, want []PathBlob) (string, []PathBlob) {
				if err := os.WriteFile(filepath.Join(r.Dir, "README.md"), []byte("dirty\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				return patch, want
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			r := setup(t)
			patch, want := handedOver(t, r)
			if err := r.ResetBranch(ctx, "ai-ci/1-abc", "main"); err != nil {
				t.Fatal(err)
			}
			patch, want = tt.setup(t, r, patch, want)
			head := run(t, r.Dir, "git", "rev-parse", "HEAD")
			_, err := r.ApplyCI(ctx, patch, "ci: apply", want, nil)
			if err == nil {
				t.Fatal("ApplyCI succeeded")
			}
			if errors.Is(err, ErrPatch) != tt.wantIs {
				t.Fatalf("error = %v, ErrPatch is %t", err, tt.wantIs)
			}
			if run(t, r.Dir, "git", "rev-parse", "HEAD") != head {
				t.Error("a commit was made")
			}
			if tt.name != "a dirty tree" {
				if changed, _ := r.Changed(ctx); len(changed) != 0 {
					t.Errorf("the tree is not clean: %v", changed)
				}
			}
		})
	}
}

func TestApplyCIWithIncludeAppliesOnlyThoseFiles(t *testing.T) {
	tests := []struct {
		name    string
		include []string
		want    func(all []PathBlob) []PathBlob
		files   string // the files of the commit, when it succeeds
		errPat  bool
	}{
		{
			name:    "one file of two",
			include: []string{".gitea/workflows/new.yaml"},
			want:    func(all []PathBlob) []PathBlob { return all[1:] },
			files:   ".gitea/workflows/new.yaml",
		},
		{
			name:    "a glob that would widen the apply",
			include: []string{".gitea/workflows/*.yaml"},
			want:    func([]PathBlob) []PathBlob { return nil },
			errPat:  true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			r := setup(t)
			patch, all := handedOver(t, r)
			if err := r.ResetBranch(ctx, "ai-ci/1-abc", "main"); err != nil {
				t.Fatal(err)
			}
			head := run(t, r.Dir, "git", "rev-parse", "HEAD")
			_, err := r.ApplyCI(ctx, patch, "ci: apply", tt.want(all), tt.include)
			if tt.errPat {
				if !errors.Is(err, ErrPatch) {
					t.Fatalf("ApplyCI = %v, want ErrPatch", err)
				}
				if run(t, r.Dir, "git", "rev-parse", "HEAD") != head {
					t.Error("a commit was made")
				}
				if changed, _ := r.Changed(ctx); len(changed) != 0 {
					t.Errorf("the tree is not clean: %v", changed)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimSpace(run(t, r.Dir, "git", "show", "--format=", "--name-only", "HEAD")); got != tt.files {
				t.Errorf("the commit changes %q, want %q", got, tt.files)
			}
		})
	}
}
