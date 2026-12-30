package gitops

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return string(out)
}

// setup creates a bare "origin" with a main branch and a clone of it.
func setup(t *testing.T) Repo {
	t.Helper()
	root := t.TempDir()
	origin := filepath.Join(root, "origin.git")
	seed := filepath.Join(root, "seed")
	run(t, root, "git", "init", "--quiet", "--bare", "--initial-branch=main", origin)
	run(t, root, "git", "clone", "--quiet", origin, seed)
	if err := os.WriteFile(filepath.Join(seed, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(seed, ".gitea", "workflows"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(seed, ".gitea", "workflows", "ci.yaml"), []byte("on: push\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, seed, "git", "add", ".")
	run(t, seed, "git", "commit", "--quiet", "-m", "seed")
	run(t, seed, "git", "push", "--quiet", "origin", "HEAD:main")
	work := filepath.Join(root, "work")
	run(t, root, "git", "clone", "--quiet", origin, work)
	return Repo{Dir: work, AuthorName: "ai-bot", AuthorEmail: "ai-bot@example.com"}
}

func TestBranchCommitPushAndResume(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	existed, err := r.PrepareBranch(ctx, "ai/4-makefile", "main")
	if err != nil || existed {
		t.Fatalf("PrepareBranch = %t, %v", existed, err)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, "Makefile"), []byte("test:\n\tgo test ./...\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, "README.md"), []byte("hello\nmake test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := r.Changed(ctx)
	if err != nil || !slices.Equal(changed, []string{"Makefile", "README.md"}) {
		t.Fatalf("Changed = %v, %v", changed, err)
	}
	sha, err := r.Commit(ctx, "feat: add a Makefile (#4)")
	if err != nil || len(sha) != 12 {
		t.Fatalf("Commit = %q, %v", sha, err)
	}
	if err := r.Push(ctx, "ai/4-makefile"); err != nil {
		t.Fatal(err)
	}
	if stat, _ := r.Diffstat(ctx); !strings.Contains(stat, "Makefile") {
		t.Fatalf("Diffstat = %q", stat)
	}

	// A later run on a fresh clone continues from the pushed branch.
	other := Repo{Dir: filepath.Join(filepath.Dir(r.Dir), "work2"), AuthorName: "ai-bot", AuthorEmail: "ai-bot@example.com"}
	run(t, filepath.Dir(r.Dir), "git", "clone", "--quiet", filepath.Join(filepath.Dir(r.Dir), "origin.git"), other.Dir)
	existed, err = other.PrepareBranch(ctx, "ai/4-makefile", "main")
	if err != nil || !existed {
		t.Fatalf("PrepareBranch on resume = %t, %v", existed, err)
	}
	if _, err := os.Stat(filepath.Join(other.Dir, "Makefile")); err != nil {
		t.Fatal("the resumed branch must contain the earlier commit")
	}
}

// A rebuilt branch starts from the base again, whatever the remote branch held, and replaces it.
func TestResetBranchAndForcePushReplaceTheRemoteBranch(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	for i, content := range []string{"first\n", "second\n"} {
		if err := r.ResetBranch(ctx, "onboard/x", "main"); err != nil {
			t.Fatalf("ResetBranch #%d: %v", i, err)
		}
		if err := os.WriteFile(filepath.Join(r.Dir, "x.yaml"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Commit(ctx, "add x"); err != nil {
			t.Fatal(err)
		}
		if err := r.ForcePush(ctx, "onboard/x"); err != nil {
			t.Fatalf("ForcePush #%d: %v", i, err)
		}
	}
	got := run(t, r.Dir, "git", "show", "origin/onboard/x:x.yaml")
	if got != "second\n" {
		t.Fatalf("remote branch holds %q", got)
	}
	if n := strings.TrimSpace(run(t, r.Dir, "git", "rev-list", "--count", "origin/main..origin/onboard/x")); n != "1" {
		t.Fatalf("the rebuilt branch is %s commits ahead of main, want 1", n)
	}
}

func TestProtectedPathsAreRestored(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	if _, err := r.PrepareBranch(ctx, "ai/1-x", "main"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, ".gitea", "workflows", "ci.yaml"), []byte("on: push\njobs: {leak: {}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, ".gitea", "workflows", "new.yaml"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, _ := r.Changed(ctx)
	prot := Protected(changed)
	if !slices.Equal(prot, []string{".gitea/workflows/ci.yaml", ".gitea/workflows/new.yaml"}) {
		t.Fatalf("Protected = %v", prot)
	}
	if err := r.Restore(ctx, prot); err != nil {
		t.Fatal(err)
	}
	changed, _ = r.Changed(ctx)
	if !slices.Equal(changed, []string{"main.go"}) {
		t.Fatalf("after Restore, Changed = %v", changed)
	}
	if err := r.Discard(ctx); err != nil {
		t.Fatal(err)
	}
	if changed, _ = r.Changed(ctx); len(changed) != 0 {
		t.Fatalf("after Discard, Changed = %v", changed)
	}
}

var fullIndex = regexp.MustCompile(`(?m)^index [0-9a-f]{40}\.\.[0-9a-f]{40}`)

// The patch of the protected paths, applied after Restore, gives back the agent's version of them:
// the engine hands it to a human, who applies it.
func TestPatchGivesBackTheRevertedChanges(t *testing.T) {
	tests := []struct {
		name   string
		change func(t *testing.T, dir string)
		want   map[string]string // path: content after git apply; "" means deleted
	}{
		{
			name: "changed, new and moved-in files",
			change: func(t *testing.T, dir string) {
				if err := os.WriteFile(filepath.Join(dir, ".gitea", "workflows", "ci.yaml"), []byte("on: pull_request\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, ".gitea", "workflows", "release.yaml"), []byte("on: push\njobs: {}\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				run(t, dir, "git", "mv", "README.md", ".gitea/workflows/moved.yaml")
			},
			want: map[string]string{
				".gitea/workflows/ci.yaml":      "on: pull_request\n",
				".gitea/workflows/release.yaml": "on: push\njobs: {}\n",
			},
		},
		{
			name:   "deleted file",
			change: func(t *testing.T, dir string) { run(t, dir, "git", "rm", "--quiet", ".gitea/workflows/ci.yaml") },
			want:   map[string]string{".gitea/workflows/ci.yaml": ""},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			r := setup(t)
			if _, err := r.PrepareBranch(ctx, "ai/1-x", "main"); err != nil {
				t.Fatal(err)
			}
			tt.change(t, r.Dir)
			changed, _ := r.Changed(ctx)
			prot := Protected(changed)
			patch, err := r.Patch(ctx, prot)
			if err != nil {
				t.Fatal(err)
			}
			if !fullIndex.MatchString(patch) {
				t.Errorf("the patch names no full blobs (the engine compares them):\n%s", patch)
			}
			if err := r.Restore(ctx, prot); err != nil {
				t.Fatal(err)
			}
			if after, _ := r.Changed(ctx); len(Protected(after)) != 0 {
				t.Fatalf("after Restore, Changed = %v", after)
			}
			file := filepath.Join(t.TempDir(), "ci.patch")
			if err := os.WriteFile(file, []byte(patch), 0o644); err != nil {
				t.Fatal(err)
			}
			run(t, r.Dir, "git", "apply", file)
			for path, want := range tt.want {
				data, err := os.ReadFile(filepath.Join(r.Dir, path))
				if want == "" {
					if !os.IsNotExist(err) {
						t.Errorf("%s still exists after git apply", path)
					}
					continue
				}
				if string(data) != want {
					t.Errorf("%s = %q, want %q\npatch:\n%s", path, data, want, patch)
				}
			}
		})
	}
}

func TestPatchOfNoPathIsEmpty(t *testing.T) {
	r := setup(t)
	if patch, err := r.Patch(context.Background(), nil); err != nil || patch != "" {
		t.Fatalf("Patch(nil) = %q, %v", patch, err)
	}
}

// The implementer may run git rm and git mv, which change the index as well as the files: a
// protected path deleted or moved in through the index must come back too.
func TestProtectedPathsChangedThroughTheIndexAreRestored(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	if _, err := r.PrepareBranch(ctx, "ai/1-x", "main"); err != nil {
		t.Fatal(err)
	}
	run(t, r.Dir, "git", "mv", "README.md", ".gitea/workflows/moved.yaml")
	run(t, r.Dir, "git", "rm", "--quiet", ".gitea/workflows/ci.yaml")
	changed, _ := r.Changed(ctx)
	prot := Protected(changed)
	if !slices.Equal(prot, []string{".gitea/workflows/ci.yaml", ".gitea/workflows/moved.yaml"}) {
		t.Fatalf("Changed = %v, Protected = %v", changed, prot)
	}
	if err := r.Restore(ctx, prot); err != nil {
		t.Fatal(err)
	}
	if changed, _ = r.Changed(ctx); !slices.Equal(changed, []string{"README.md"}) {
		t.Fatalf("after Restore, Changed = %v (only the README deletion may remain)", changed)
	}
	if _, err := r.Commit(ctx, "x"); err != nil {
		t.Fatal(err)
	}
	if files := run(t, r.Dir, "git", "ls-files"); files != ".gitea/workflows/ci.yaml\n" {
		t.Fatalf("committed tree = %q", files)
	}
}

// The jobs check out with a shallow clone, which is single-branch: a plain "git fetch origin
// <branch>" then only fills FETCH_HEAD, and origin/<branch> does not exist (found on #13).
func TestResumeFromAShallowSingleBranchClone(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	if _, err := r.PrepareBranch(ctx, "ai/13-make", "main"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, "Makefile"), []byte("all:\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "build: add make (#13)"); err != nil {
		t.Fatal(err)
	}
	if err := r.Push(ctx, "ai/13-make"); err != nil {
		t.Fatal(err)
	}

	root := filepath.Dir(r.Dir)
	shallow := Repo{Dir: filepath.Join(root, "shallow"), AuthorName: "ai-bot", AuthorEmail: "ai-bot@example.com"}
	run(t, root, "git", "clone", "--quiet", "--depth", "100", "file://"+filepath.Join(root, "origin.git"), shallow.Dir)
	existed, err := shallow.PrepareBranch(ctx, "ai/13-make", "main")
	if err != nil || !existed {
		t.Fatalf("PrepareBranch on a shallow clone = %t, %v", existed, err)
	}
	if _, err := os.Stat(filepath.Join(shallow.Dir, "Makefile")); err != nil {
		t.Fatal("the resumed branch must contain the earlier commit")
	}
	// A new branch from a base that is not the cloned branch works too.
	other := Repo{Dir: filepath.Join(root, "shallow2"), AuthorName: "ai-bot", AuthorEmail: "ai-bot@example.com"}
	run(t, root, "git", "clone", "--quiet", "--depth", "1", "--branch", "ai/13-make", "file://"+filepath.Join(root, "origin.git"), other.Dir)
	if existed, err := other.PrepareBranch(ctx, "ai/14-new", "main"); err != nil || existed {
		t.Fatalf("new branch from main on a clone of another branch = %t, %v", existed, err)
	}
}

// #461 FR-2, EC-1, EC-4, NFR-3: in the job's shallow, single-branch clone of main, a part's branch
// prepared from its parent branch has origin/<parent> to compare with, on a first round (no remote
// branch) and on a resumed one, so a change to a file published on the parent branch only shows against
// it. A base the remote lacks fails, and the error names it.
func TestPrepareBranchFetchesAPartsParentBranch(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	const parent, part, file = "feature/9-x", "ai/10-part", "v9.yaml"
	pushBranch(t, r, parent, file, "published\n")
	root := filepath.Dir(r.Dir)
	clone := func(name string) Repo {
		c := Repo{Dir: filepath.Join(root, name), AuthorName: "ai-bot", AuthorEmail: "ai-bot@example.com"}
		run(t, root, "git", "clone", "--quiet", "--depth", "1", "--single-branch", "--branch", "main", "file://"+filepath.Join(root, "origin.git"), c.Dir)
		return c
	}
	changed := func(c Repo) string {
		return strings.TrimSpace(run(t, c.Dir, "git", "diff", "--name-only", "origin/"+parent, "--", file))
	}

	first := clone("first")
	if existed, err := first.PrepareBranch(ctx, part, parent); err != nil || existed {
		t.Fatalf("first round = %t, %v", existed, err)
	}
	if got := changed(first); got != "" {
		t.Errorf("unchanged branch differs from origin/%s: %q", parent, got)
	}
	if err := os.WriteFile(filepath.Join(first.Dir, file), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := changed(first); got != file {
		t.Errorf("first round: diff against origin/%s = %q, want %s", parent, got, file)
	}
	if _, err := first.Commit(ctx, "edit a published version"); err != nil {
		t.Fatal(err)
	}
	if err := first.Push(ctx, part); err != nil {
		t.Fatal(err)
	}

	later := clone("later")
	if existed, err := later.PrepareBranch(ctx, part, parent); err != nil || !existed {
		t.Fatalf("later round = %t, %v", existed, err)
	}
	if got := changed(later); got != file {
		t.Errorf("later round: diff against origin/%s = %q, want %s", parent, got, file)
	}

	_, err := clone("missing").PrepareBranch(ctx, part, "feature/gone")
	if err == nil || !strings.Contains(err.Error(), "fetch the base feature/gone") {
		t.Errorf("PrepareBranch from a missing base: %v, want it named", err)
	}
	if err := clone("reset").ResetBranch(ctx, part, "feature/gone"); err == nil || !strings.Contains(err.Error(), "feature/gone") {
		t.Errorf("ResetBranch from a missing base: %v, want it named", err)
	}
}

// pushMain commits a file change to main on origin, as a merged pull request would.
func pushMain(t *testing.T, r Repo, file, content, msg string) {
	t.Helper()
	seed := filepath.Join(filepath.Dir(r.Dir), "seed")
	run(t, seed, "git", "pull", "--quiet", "origin", "main")
	if err := os.WriteFile(filepath.Join(seed, file), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, seed, "git", "add", ".")
	run(t, seed, "git", "commit", "--quiet", "-m", msg)
	run(t, seed, "git", "push", "--quiet", "origin", "HEAD:main")
}

// pushBranch creates the branch on origin with one commit that writes the file.
func pushBranch(t *testing.T, r Repo, branch, file, content string) {
	t.Helper()
	ctx := context.Background()
	if _, err := r.PrepareBranch(ctx, branch, "main"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, file), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "work"); err != nil {
		t.Fatal(err)
	}
	if err := r.Push(ctx, branch); err != nil {
		t.Fatal(err)
	}
}

func TestMergeBaseCleanMerge(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	pushBranch(t, r, "ai/5-x", "branch.txt", "b\n")
	pushMain(t, r, "main.txt", "m\n", "main moves on")

	existed, err := r.PrepareBranch(ctx, "ai/5-x", "main")
	if err != nil || !existed {
		t.Fatalf("PrepareBranch = %t, %v", existed, err)
	}
	res, err := r.MergeBase(ctx, "ai/5-x", "main")
	if err != nil || !res.Merged || len(res.Conflicts) != 0 {
		t.Fatalf("MergeBase = %+v, %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(r.Dir, "main.txt")); err != nil {
		t.Fatal("the merge must bring main's file in")
	}
	if changed, _ := r.Changed(ctx); len(changed) != 0 {
		t.Fatalf("a clean merge is committed, got changes %v", changed)
	}
	// Nothing left to commit: Commit returns HEAD, and the push carries the merge.
	if _, err := r.Commit(ctx, "unused"); err != nil {
		t.Fatal(err)
	}
	if err := r.Push(ctx, "ai/5-x"); err != nil {
		t.Fatal(err)
	}
	// A second merge is a no-op.
	if res, err := r.MergeBase(ctx, "ai/5-x", "main"); err != nil || res.Merged || len(res.Conflicts) != 0 {
		t.Fatalf("second MergeBase = %+v, %v", res, err)
	}
}

// A fix part's first round merges the trunk into a branch that exists only locally. In a shallow
// clone MergeBase must not ask the remote for that branch (found on #222).
func TestMergeBaseOfALocalOnlyBranchInAShallowClone(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	pushMain(t, r, "a.txt", "a\n", "a")
	pushMain(t, r, "b.txt", "b\n", "b")
	pushMain(t, r, "c.txt", "c\n", "c")
	pushBranch(t, r, "feature/1-parent", "parent.txt", "parent\n")
	pushMain(t, r, "d.txt", "d\n", "d")

	root := filepath.Dir(r.Dir)
	shallow := Repo{Dir: filepath.Join(root, "shallow"), AuthorName: "ai-bot", AuthorEmail: "ai-bot@example.com"}
	run(t, root, "git", "clone", "--quiet", "--depth", "2", "file://"+filepath.Join(root, "origin.git"), shallow.Dir)
	if _, err := shallow.PrepareBranch(ctx, "ai/9-fix-part", "feature/1-parent"); err != nil {
		t.Fatal(err)
	}
	res, err := shallow.MergeBase(ctx, "ai/9-fix-part", "main")
	if err != nil {
		t.Fatalf("MergeBase of a branch that is not on the remote = %v", err)
	}
	if !res.Merged {
		t.Fatalf("MergeBase = %+v, want a clean merge", res)
	}
}

func TestMergeBaseConflictIsLeftForTheAgent(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	pushBranch(t, r, "ai/6-x", "README.md", "hello\nfrom the branch\n")
	pushMain(t, r, "README.md", "hello\nfrom main\n", "main edits the readme")

	if _, err := r.PrepareBranch(ctx, "ai/6-x", "main"); err != nil {
		t.Fatal(err)
	}
	res, err := r.MergeBase(ctx, "ai/6-x", "main")
	if err != nil || res.Merged || !slices.Equal(res.Conflicts, []string{"README.md"}) {
		t.Fatalf("MergeBase = %+v, %v", res, err)
	}
	if left := r.WithMarkers(res.Conflicts); !slices.Equal(left, []string{"README.md"}) {
		t.Fatalf("WithMarkers = %v", left)
	}

	// The agent resolves the file; Commit completes the merge.
	if err := os.WriteFile(filepath.Join(r.Dir, "README.md"), []byte("hello\nfrom both\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if left := r.WithMarkers(res.Conflicts); len(left) != 0 {
		t.Fatalf("WithMarkers after resolving = %v", left)
	}
	if _, err := r.Commit(ctx, "fix: resolve (#6)"); err != nil {
		t.Fatal(err)
	}
	if parents := strings.Fields(run(t, r.Dir, "git", "rev-list", "--parents", "-n1", "HEAD")); len(parents) != 3 {
		t.Fatalf("HEAD must be a merge commit, got %v", parents)
	}
	if err := r.Push(ctx, "ai/6-x"); err != nil {
		t.Fatal(err)
	}
}

func TestMergeBaseAsWritesTheMessageOfACleanMerge(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	pushBranch(t, r, "ai/5-x", "branch.txt", "b\n")
	pushMain(t, r, "main.txt", "m\n", "main moves on")
	if _, err := r.PrepareBranch(ctx, "ai/5-x", "main"); err != nil {
		t.Fatal(err)
	}
	res, err := r.MergeBaseAs(ctx, "ai/5-x", "main", "Merge main into ai/5-x\n\nRefs #5")
	if err != nil || !res.Merged {
		t.Fatalf("MergeBaseAs = %+v, %v", res, err)
	}
	if msg := run(t, r.Dir, "git", "log", "-1", "--format=%B"); !strings.HasPrefix(msg, "Merge main into ai/5-x\n\nRefs #5") {
		t.Fatalf("message = %q", msg)
	}
}

// Edited lists what changed after the merge, not what the merge brought in.
func TestEditedDuringAMergeListsOnlyTheEditsAfterIt(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	pushBranch(t, r, "ai/6-x", "README.md", "hello\nfrom the branch\n")
	pushMain(t, r, "README.md", "hello\nfrom main\n", "main edits the readme")
	pushMain(t, r, "brought.txt", "from main\n", "main adds a file")
	if _, err := r.PrepareBranch(ctx, "ai/6-x", "main"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.MergeBase(ctx, "ai/6-x", "main"); err != nil {
		t.Fatal(err)
	}
	for file, content := range map[string]string{"README.md": "hello\nfrom both\n", "new.txt": "new\n", "brought.txt": "edited\n"} {
		if err := os.WriteFile(filepath.Join(r.Dir, file), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := r.Edited(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"README.md", "brought.txt", "new.txt"}; !slices.Equal(got, want) {
		t.Fatalf("Edited = %v, want %v", got, want)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, "brought.txt"), []byte("from main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.Edited(ctx); slices.Contains(got, "brought.txt") {
		t.Fatalf("a file the merge brought in and nobody edited is listed: %v", got)
	}
}

// A branch that moved during a run rejects its push; MergeRemote brings the remote commits in, and
// the next push, never forced, holds both (#255).
func TestARejectedPushGoesThroughAfterMergeRemote(t *testing.T) {
	tests := []struct {
		name      string
		other     string // what the concurrent push writes to README.md
		conflicts []string
	}{
		{"clean", "", nil},
		{"conflicting", "hello\nfrom elsewhere\n", []string{"README.md"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			r := setup(t)
			pushBranch(t, r, "ai/8-x", "branch.txt", "b\n")
			// The run commits its work on the branch as it was fetched.
			if err := os.WriteFile(filepath.Join(r.Dir, "README.md"), []byte("hello\nfrom the run\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			sha, err := r.Commit(ctx, "feat: run (#8)")
			if err != nil {
				t.Fatal(err)
			}
			// Meanwhile someone else pushes to the branch.
			root := filepath.Dir(r.Dir)
			other := Repo{Dir: filepath.Join(root, "other"), AuthorName: "t", AuthorEmail: "t@t"}
			run(t, root, "git", "clone", "--quiet", filepath.Join(root, "origin.git"), other.Dir)
			file, content := "other.txt", "o\n"
			if tt.other != "" {
				file, content = "README.md", tt.other
			}
			pushBranch(t, other, "ai/8-x", file, content)

			err = r.Push(ctx, "ai/8-x")
			if err == nil || !Rejected(err) {
				t.Fatalf("Push = %v, want a rejection", err)
			}
			res, err := r.MergeRemote(ctx, "ai/8-x")
			if err != nil || !slices.Equal(res.Conflicts, tt.conflicts) || res.Merged != (tt.conflicts == nil) {
				t.Fatalf("MergeRemote = %+v, %v", res, err)
			}
			if tt.conflicts != nil {
				if err := os.WriteFile(filepath.Join(r.Dir, "README.md"), []byte("hello\nfrom both\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				if _, err := r.Commit(ctx, "merge"); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.Push(ctx, "ai/8-x"); err != nil {
				t.Fatalf("second Push = %v", err)
			}
			run(t, r.Dir, "git", "fetch", "--quiet", "origin")
			run(t, r.Dir, "git", "merge-base", "--is-ancestor", sha, "origin/ai/8-x")
			run(t, other.Dir, "git", "fetch", "--quiet", "origin")
			run(t, other.Dir, "git", "merge-base", "--is-ancestor", "HEAD", "origin/ai/8-x")
		})
	}
}

// A branch deleted during the run is created again by the push (#255, EC-3).
func TestPushRecreatesADeletedBranch(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	pushBranch(t, r, "ai/9-x", "branch.txt", "b\n")
	if err := os.WriteFile(filepath.Join(r.Dir, "run.txt"), []byte("r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sha, err := r.Commit(ctx, "feat: run (#9)")
	if err != nil {
		t.Fatal(err)
	}
	run(t, filepath.Join(filepath.Dir(r.Dir), "seed"), "git", "push", "--quiet", "origin", "--delete", "ai/9-x")
	if err := r.Push(ctx, "ai/9-x"); err != nil {
		t.Fatalf("Push = %v", err)
	}
	full := strings.TrimSpace(run(t, r.Dir, "git", "rev-parse", sha))
	if got := run(t, r.Dir, "git", "ls-remote", "origin", "refs/heads/ai/9-x"); !strings.HasPrefix(got, full) {
		t.Fatalf("remote branch = %q, want %s", got, full)
	}
}

// A push the remote refuses (a hook, a protection, a permission) is not a moved branch.
func TestARefusedPushIsNotRejected(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	hook := filepath.Join(filepath.Dir(r.Dir), "origin.git", "hooks", "pre-receive")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho protected >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := r.PrepareBranch(ctx, "ai/10-x", "main"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, "run.txt"), []byte("r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "feat: run (#10)"); err != nil {
		t.Fatal(err)
	}
	err := r.Push(ctx, "ai/10-x")
	if err == nil || Rejected(err) {
		t.Fatalf("Push = %v, want a refusal that is not a rejection", err)
	}
}

// A protected path that main changed is part of the merge: Restore must not undo it.
func TestRestoreDuringAMergeKeepsTheBasesChange(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	pushBranch(t, r, "ai/7-x", "README.md", "hello\nfrom the branch\n")
	pushMain(t, r, "README.md", "hello\nfrom main\n", "main edits the readme")
	seed := filepath.Join(filepath.Dir(r.Dir), "seed")
	if err := os.WriteFile(filepath.Join(seed, ".gitea", "workflows", "ci.yaml"), []byte("on: pull_request\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, seed, "git", "commit", "--quiet", "-am", "main changes ci")
	run(t, seed, "git", "push", "--quiet", "origin", "HEAD:main")

	if _, err := r.PrepareBranch(ctx, "ai/7-x", "main"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.MergeBase(ctx, "ai/7-x", "main"); err != nil {
		t.Fatal(err)
	}
	changed, _ := r.Changed(ctx)
	if err := r.Restore(ctx, Protected(changed)); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(r.Dir, ".gitea", "workflows", "ci.yaml"))
	if string(data) != "on: pull_request\n" {
		t.Fatalf("ci.yaml = %q, want main's version", data)
	}
}

func TestCredentialsAreAskedForEachCommand(t *testing.T) {
	tokens := []string{"first", "renewed"}
	calls := 0
	r := Repo{ForgeURL: "https://git.example.com/org/repo.git", User: "ignored", Token: "ignored", Credentials: func(context.Context) (string, string, error) {
		tok := tokens[min(calls, len(tokens)-1)]
		calls++
		return "x-access-token", tok, nil
	}}
	ctx := context.Background()
	first, err := r.authHeader(ctx)
	if err != nil {
		t.Fatal(err)
	}
	second, _ := r.authHeader(ctx)
	if first == second || calls != 2 {
		t.Fatalf("headers %q then %q after %d calls: a renewed token must be used", first, second, calls)
	}
	if want := "http.https://git.example.com/.extraHeader=Authorization: Basic eC1hY2Nlc3MtdG9rZW46Zmlyc3Q="; first != want { // x-access-token:first
		t.Errorf("header = %q, want %q", first, want)
	}

	none, err := Repo{}.authHeader(ctx)
	if err != nil || none != "" {
		t.Errorf("without credentials: %q, %v", none, err)
	}
	failing := Repo{Credentials: func(context.Context) (string, string, error) { return "", "", os.ErrPermission }}
	if _, err := failing.git(ctx, "status"); err == nil || !strings.Contains(err.Error(), "git credentials") {
		t.Errorf("a failing credentials source: %v", err)
	}
}

// TD-7, AC-4: the auth header is scoped to the forge's base URL only, from ForgeURL or else the origin
// remote, and a remote that is not HTTP(S) gets none.
func TestAuthHeaderIsScopedToTheForge(t *testing.T) {
	ctx := context.Background()
	const basic = ".extraHeader=Authorization: Basic dTp0" // u:t
	tests := []struct {
		name, forge, origin, want string
	}{
		{"forge URL", "https://git.example.com/org/repo.git", "", "http.https://git.example.com/" + basic},
		{"forge URL with a port and a user", "http://bot@git.example.com:3000/x", "", "http.http://git.example.com:3000/" + basic},
		{"origin remote", "", "https://x-access-token@forge.example.org/a/b.git", "http.https://forge.example.org/" + basic},
		{"ForgeURL wins over origin", "https://git.example.com/", "https://evil.example.net/a.git", "http.https://git.example.com/" + basic},
		{"ssh origin", "", "git@forge.example.org:a/b.git", ""},
		{"no origin", "", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			run(t, dir, "git", "init", "--quiet")
			if tt.origin != "" {
				run(t, dir, "git", "remote", "add", "origin", tt.origin)
			}
			r := Repo{Dir: dir, ForgeURL: tt.forge, User: "u", Token: "t"}
			got, err := r.authHeader(ctx)
			if err != nil || got != tt.want {
				t.Errorf("authHeader = %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

// TD-7, FR-6, AC-4: the engine's git never runs the checkout's hooks, a core.hooksPath its
// .git/config sets, or a core.fsmonitor command.
func TestEngineGitIgnoresTheCheckoutsHooksAndFsmonitor(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name  string
		plant func(t *testing.T, r Repo, marker string)
	}{
		{"hook in .git/hooks", func(t *testing.T, r Repo, marker string) {
			writeScript(t, filepath.Join(r.Dir, ".git", "hooks", "pre-commit"), marker)
		}},
		{"core.hooksPath in .git/config", func(t *testing.T, r Repo, marker string) {
			hooks := filepath.Join(t.TempDir(), "hooks")
			writeScript(t, filepath.Join(hooks, "pre-commit"), marker)
			writeScript(t, filepath.Join(hooks, "post-checkout"), marker)
			run(t, r.Dir, "git", "config", "core.hooksPath", hooks)
		}},
		{"core.fsmonitor in .git/config", func(t *testing.T, r Repo, marker string) {
			script := filepath.Join(t.TempDir(), "fsmonitor")
			writeScript(t, script, marker)
			run(t, r.Dir, "git", "config", "core.fsmonitor", script)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := setup(t)
			marker := filepath.Join(t.TempDir(), "ran")
			tt.plant(t, r, marker)
			if _, err := r.PrepareBranch(ctx, "ai/1-x", "main"); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(r.Dir, "a.txt"), []byte("a\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := r.Changed(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := r.Commit(ctx, "feat: a (#1)"); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(marker); err == nil {
				t.Error("a script of the checkout ran during the engine's git")
			}
		})
	}
}

// writeScript writes an executable shell script that creates marker.
func writeScript(t *testing.T, path, marker string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestPushTellsAMovedBranchFromARefusal(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	pushBranch(t, r, "ai/7-x", "branch.txt", "b\n")
	root := filepath.Dir(r.Dir)
	other := Repo{Dir: filepath.Join(root, "other"), AuthorName: "ai-bot", AuthorEmail: "ai-bot@example.com"}
	run(t, root, "git", "clone", "--quiet", filepath.Join(root, "origin.git"), other.Dir)
	if _, err := other.PrepareBranch(ctx, "ai/7-x", "main"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other.Dir, "other.txt"), []byte("o\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Commit(ctx, "other"); err != nil {
		t.Fatal(err)
	}
	if err := other.Push(ctx, "ai/7-x"); err != nil {
		t.Fatal(err)
	}

	// r's copy of the branch lacks other's commit: git rejects the push, it is never forced.
	if err := os.WriteFile(filepath.Join(r.Dir, "mine.txt"), []byte("m\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "mine"); err != nil {
		t.Fatal(err)
	}
	err := r.Push(ctx, "ai/7-x")
	if !errors.Is(err, ErrBranchMoved) || errors.Is(err, ErrPushRefused) {
		t.Fatalf("push of a moved branch = %v, want ErrBranchMoved", err)
	}

	// The remote's own hook refuses any push.
	hook := filepath.Join(root, "origin.git", "hooks", "pre-receive")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho protected branch >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other.Dir, "more.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Commit(ctx, "more"); err != nil {
		t.Fatal(err)
	}
	err = other.Push(ctx, "ai/7-x")
	if !errors.Is(err, ErrPushRefused) || errors.Is(err, ErrBranchMoved) {
		t.Fatalf("push refused by the remote = %v, want ErrPushRefused", err)
	}
	if !strings.Contains(err.Error(), "protected branch") {
		t.Errorf("the refusal must keep the remote's reason: %v", err)
	}
}

// Another push moves the branch while the remote handles this one (#737, EC-8): git checked this push
// against the tip it had read, so the remote rejects it, and it is still a branch that moved.
func TestAPushThatLosesARaceOnTheRemoteIsAMovedBranch(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	pushBranch(t, r, "ai/7-x", "branch.txt", "b\n")
	origin := filepath.Join(filepath.Dir(r.Dir), "origin.git")
	// The hook moves the branch to the trunk's tip, as another push done meanwhile would.
	hook := "#!/bin/sh\nunset GIT_QUARANTINE_PATH\ngit update-ref refs/heads/ai/7-x refs/heads/main\n"
	if err := os.WriteFile(filepath.Join(origin, "hooks", "pre-receive"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, "mine.txt"), []byte("m\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "mine"); err != nil {
		t.Fatal(err)
	}

	err := r.Push(ctx, "ai/7-x")

	if !errors.Is(err, ErrBranchMoved) || errors.Is(err, ErrPushRefused) || !Rejected(err) {
		t.Errorf("push that lost a race = %v, want ErrBranchMoved", err)
	}
}

// The board-sync job merges a parent branch into the parts' branches in a depth-1 clone that holds
// neither (#256), the inner parent branch first, then a part of it.
func TestMergeParentBranchesInADepthOneClone(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	pushBranch(t, r, "feature/1-outer", "plan.txt", "outer\n")
	if _, err := r.PrepareBranch(ctx, "feature/2-inner", "feature/1-outer"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, "inner.txt"), []byte("inner\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "inner"); err != nil {
		t.Fatal(err)
	}
	if err := r.Push(ctx, "feature/2-inner"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.PrepareBranch(ctx, "ai/3-part", "feature/2-inner"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, "part.txt"), []byte("part\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "part"); err != nil {
		t.Fatal(err)
	}
	if err := r.Push(ctx, "ai/3-part"); err != nil {
		t.Fatal(err)
	}
	// Another part merges into the outer branch.
	if _, err := r.PrepareBranch(ctx, "feature/1-outer", "main"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, "merged.txt"), []byte("merged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "a part merged"); err != nil {
		t.Fatal(err)
	}
	if err := r.Push(ctx, "feature/1-outer"); err != nil {
		t.Fatal(err)
	}

	root := filepath.Dir(r.Dir)
	copyDir := filepath.Join(root, "copy")
	if err := Clone(ctx, "file://"+filepath.Join(root, "origin.git"), copyDir, 1, nil); err != nil {
		t.Fatal(err)
	}
	c := Repo{Dir: copyDir, AuthorName: "ai-bot", AuthorEmail: "ai-bot@example.com"}
	for _, step := range []struct{ branch, parent string }{{"feature/2-inner", "feature/1-outer"}, {"ai/3-part", "feature/2-inner"}} {
		existed, err := c.PrepareBranch(ctx, step.branch, step.parent)
		if err != nil || !existed {
			t.Fatalf("PrepareBranch(%s) = %t, %v", step.branch, existed, err)
		}
		res, err := c.MergeBase(ctx, step.branch, step.parent)
		if err != nil || !res.Merged {
			t.Fatalf("MergeBase(%s, %s) = %+v, %v", step.branch, step.parent, res, err)
		}
		if err := c.Push(ctx, step.branch); err != nil {
			t.Fatal(err)
		}
	}
	run(t, r.Dir, "git", "fetch", "--quiet", "origin")
	for _, file := range []string{"merged.txt", "inner.txt", "part.txt"} {
		run(t, r.Dir, "git", "cat-file", "-e", "origin/ai/3-part:"+file)
	}
}

func TestCloneKeepsTheTokenOutOfTheCheckout(t *testing.T) {
	work := setup(t)
	run(t, work.Dir, "git", "commit", "--quiet", "--allow-empty", "-m", "second")
	run(t, work.Dir, "git", "push", "--quiet", "origin", "main")
	origin := strings.TrimSpace(run(t, work.Dir, "git", "remote", "get-url", "origin"))
	dir := filepath.Join(t.TempDir(), "clone")
	creds := func(context.Context) (string, string, error) { return "bot", "s3cret-token", nil }

	if err := Clone(context.Background(), "file://"+origin, dir, 1, creds); err != nil {
		t.Fatal(err)
	}
	if n := strings.TrimSpace(run(t, dir, "git", "rev-list", "--count", "HEAD")); n != "1" {
		t.Errorf("a depth-1 clone has %s commits", n)
	}
	config, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(config), "s3cret") || strings.Contains(string(config), "extraHeader") {
		t.Errorf(".git/config holds the credentials:\n%s", config)
	}
}

// A private repository: the server answers 401 to a clone that does not send the credentials.
func TestCloneSendsTheCredentials(t *testing.T) {
	work := setup(t)
	origin := strings.TrimSpace(run(t, work.Dir, "git", "remote", "get-url", "origin"))
	run(t, origin, "git", "update-server-info") // lets a plain file server serve the clone
	files := http.FileServer(http.Dir(origin))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, token, _ := r.BasicAuth(); user != "bot" || token != "s3cret-token" {
			w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		files.ServeHTTP(w, r)
	}))
	defer srv.Close()
	// The server is this test's own, on loopback: git must not ask a proxy of the environment for it, such
	// as the check runner's egress proxy, which refuses IP addresses.
	t.Setenv("NO_PROXY", "127.0.0.1")
	t.Setenv("no_proxy", "127.0.0.1")
	dir := filepath.Join(t.TempDir(), "clone")
	creds := func(context.Context) (string, string, error) { return "bot", "s3cret-token", nil }

	if err := Clone(context.Background(), srv.URL, dir, 0, creds); err != nil {
		t.Fatalf("clone of a private repository: %v", err)
	}
	run(t, dir, "git", "rev-parse", "HEAD")
}

func TestHeadCommitIsTheFullHash(t *testing.T) {
	r := setup(t)
	got, err := r.HeadCommit(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := strings.TrimSpace(run(t, r.Dir, "git", "rev-parse", "HEAD"))
	if got != want || !IsCommitHash(got) {
		t.Fatalf("HeadCommit = %q, want %q", got, want)
	}
}

// Ancestry tells a commit HEAD contains from one a rebase dropped and from one the checkout lacks, and
// fetches the history a shallow clone lacks first (EC-2, EC-3).
func TestAncestry(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		prepare func(t *testing.T, r Repo) (Repo, string) // the checkout to ask, and the commit
		want    Ancestry
	}{
		{"a parent commit", func(t *testing.T, r Repo) (Repo, string) {
			pushBranch(t, r, "ai/7-x", "a.txt", "a\n")
			parent := strings.TrimSpace(run(t, r.Dir, "git", "rev-parse", "HEAD"))
			if err := os.WriteFile(filepath.Join(r.Dir, "b.txt"), []byte("b\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := r.Commit(ctx, "more"); err != nil {
				t.Fatal(err)
			}
			return r, parent
		}, Ancestor},
		{"HEAD itself", func(t *testing.T, r Repo) (Repo, string) {
			pushBranch(t, r, "ai/7-x", "a.txt", "a\n")
			return r, strings.TrimSpace(run(t, r.Dir, "git", "rev-parse", "HEAD"))
		}, Ancestor},
		{"a commit a force-push dropped", func(t *testing.T, r Repo) (Repo, string) {
			pushBranch(t, r, "ai/7-x", "a.txt", "a\n")
			dropped := strings.TrimSpace(run(t, r.Dir, "git", "rev-parse", "HEAD"))
			if err := r.ResetBranch(ctx, "ai/7-x", "main"); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(r.Dir, "c.txt"), []byte("c\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := r.Commit(ctx, "rebuilt"); err != nil {
				t.Fatal(err)
			}
			if err := r.ForcePush(ctx, "ai/7-x"); err != nil {
				t.Fatal(err)
			}
			return r, dropped
		}, NotAncestor},
		{"an unknown commit", func(t *testing.T, r Repo) (Repo, string) {
			pushBranch(t, r, "ai/7-x", "a.txt", "a\n")
			return r, strings.Repeat("ab", 20)
		}, Missing},
		{"a commit beyond the depth of a shallow clone", func(t *testing.T, r Repo) (Repo, string) {
			pushBranch(t, r, "ai/7-x", "a.txt", "a\n")
			old := strings.TrimSpace(run(t, r.Dir, "git", "rev-parse", "HEAD"))
			for _, f := range []string{"b.txt", "c.txt"} {
				if err := os.WriteFile(filepath.Join(r.Dir, f), []byte(f+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				if _, err := r.Commit(ctx, f); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.Push(ctx, "ai/7-x"); err != nil {
				t.Fatal(err)
			}
			root := filepath.Dir(r.Dir)
			shallow := Repo{Dir: filepath.Join(root, "shallow"), AuthorName: "ai-bot", AuthorEmail: "ai-bot@example.com"}
			run(t, root, "git", "clone", "--quiet", "--depth", "1", "--branch", "ai/7-x", "file://"+filepath.Join(root, "origin.git"), shallow.Dir)
			if _, err := shallow.PrepareBranch(ctx, "ai/7-x", "main"); err != nil {
				t.Fatal(err)
			}
			if _, err := shallow.git(ctx, "cat-file", "-e", old+"^{commit}"); err == nil {
				t.Fatal("the shallow clone already holds the commit")
			}
			return shallow, old
		}, Ancestor},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, commit := tt.prepare(t, setup(t))
			got, err := r.Ancestry(ctx, "ai/7-x", "main", commit)
			if err != nil || got != tt.want {
				t.Fatalf("Ancestry = %v, %v; want %v", got, err, tt.want)
			}
		})
	}
}

// A value that is not a full hash never reaches git: it could be read as an option (NFR-3).
func TestAncestryRefusesAValueThatIsNotAHash(t *testing.T) {
	for _, commit := range []string{"xyz", "--all", "", strings.Repeat("a", 39), strings.Repeat("g", 40), "HEAD~1"} {
		t.Run(commit, func(t *testing.T) {
			calls := 0
			r := Repo{Dir: t.TempDir(), Credentials: func(context.Context) (string, string, error) {
				calls++
				return "", "", nil
			}}
			if _, err := r.Ancestry(context.Background(), "ai/7-x", "main", commit); err == nil {
				t.Fatal("no error")
			}
			if calls != 0 {
				t.Errorf("%d git calls, want none", calls)
			}
		})
	}
}

// commitAt commits a file in dir with fixed author and committer dates, and returns the commit.
func commitAt(t *testing.T, dir, file, content string, at time.Time) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "git", "add", ".")
	date := at.Format(time.RFC3339)
	cmd := exec.Command("git", "commit", "--quiet", "-m", file)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("commit: %v\n%s", err, out)
	}
	return strings.TrimSpace(run(t, dir, "git", "rev-parse", "HEAD"))
}

func TestRefExists(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	for ref, want := range map[string]bool{"refs/remotes/origin/main": true, "refs/remotes/origin/gone": false, "refs/remotes/origin/mai": false} {
		if got, err := r.RefExists(ctx, ref); err != nil || got != want {
			t.Errorf("RefExists(%s) = %v, %v; want %v", ref, got, err, want)
		}
	}
	if got, err := (Repo{Dir: t.TempDir()}).RefExists(ctx, "refs/heads/main"); err == nil || got {
		t.Errorf("outside a repository: %v, %v; want an error", got, err)
	}
}

// A pull request's head ref is fetched, its last commit before a time found, checked out detached, and
// a ref set to it.
func TestFetchRefLastCommitBeforeCheckoutAndSetRef(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	seed := filepath.Join(filepath.Dir(r.Dir), "seed")
	t0 := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	run(t, seed, "git", "checkout", "--quiet", "-b", "pr")
	c1 := commitAt(t, seed, "a.txt", "1\n", t0.Add(time.Hour))
	c2 := commitAt(t, seed, "a.txt", "2\n", t0.Add(3*time.Hour))
	run(t, seed, "git", "push", "--quiet", "origin", "HEAD:refs/pull/7/head")

	if err := r.FetchRef(ctx, "refs/pull/7/head", "refs/pull/7/head"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		before  time.Time
		want    string
		wantErr error
	}{
		{"between the two commits", t0.Add(2 * time.Hour), c1, nil},
		{"after both", t0.Add(4 * time.Hour), c2, nil},
		{"before the seed", time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), "", ErrNoCommit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := r.LastCommitBefore(ctx, "refs/pull/7/head", tc.before, false)
			if !errors.Is(err, tc.wantErr) || got != tc.want {
				t.Errorf("got %q, %v; want %q, %v", got, err, tc.want, tc.wantErr)
			}
		})
	}

	if err := r.CheckoutDetached(ctx, c1); err != nil {
		t.Fatal(err)
	}
	if head, _ := r.HeadCommit(ctx); head != c1 {
		t.Errorf("HEAD %s, want %s", head, c1)
	}
	for _, commit := range []string{strings.Repeat("a", 40), "--all", "HEAD~1", c1[:12], ""} {
		if err := r.CheckoutDetached(ctx, commit); !errors.Is(err, ErrNoCommit) {
			t.Errorf("checkout of %q: %v, want ErrNoCommit", commit, err)
		}
		if head, _ := r.HeadCommit(ctx); head != c1 {
			t.Errorf("after checkout of %q, HEAD %s, want %s", commit, head, c1)
		}
	}
	if err := r.SetRef(ctx, "refs/remotes/origin/main", c2); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(run(t, r.Dir, "git", "rev-parse", "origin/main")); got != c2 {
		t.Errorf("origin/main %s, want %s", got, c2)
	}
}

func TestFileAtHeadReadsTheCheckedOutCommit(t *testing.T) {
	ctx := context.Background()
	r := setup(t)
	// A change in the working tree is not HEAD's.
	if err := os.WriteFile(filepath.Join(r.Dir, ".gitea", "workflows", "ci.yaml"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	blob := strings.TrimSpace(run(t, r.Dir, "git", "rev-parse", "HEAD:.gitea/workflows/ci.yaml"))
	tests := []struct {
		path string
		want HeadFile
	}{
		{".gitea/workflows/ci.yaml", HeadFile{Content: "on: push\n", SHA: blob, Found: true}},
		{".gitea/workflows/missing.yaml", HeadFile{}},
		{".gitea", HeadFile{}}, // a directory is no file
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			got, err := r.FileAtHead(ctx, tt.path)
			if err != nil || got != tt.want {
				t.Errorf("FileAtHead(%s) = %+v, %v; want %+v", tt.path, got, err, tt.want)
			}
		})
	}
}
