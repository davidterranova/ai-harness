package forgetest

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// newBranch creates a branch from another with one commit, and deletes it at the end of the test on
// a fixture with administration, to tidy a live scratch repository.
func newBranch(t *testing.T, f Fixture, from, branch string, files map[string]string) {
	t.Helper()
	ctx := context.Background()
	must(t, f.Forge.CreateBranch(ctx, from, branch, "test: forge conformance branch "+branch, files), "create branch "+branch)
	if f.Admin != nil {
		t.Cleanup(func() { _ = f.Admin.DeleteBranch(ctx, branch) })
	}
}

func headOf(t *testing.T, f Fixture, branch string) string {
	t.Helper()
	sha, err := f.Forge.BranchHead(context.Background(), branch)
	must(t, err, "head of "+branch)
	return sha
}

// checkMerge covers merging a pull request at an expected head (#693): a missing pull request, an
// empty and a moved head merge nothing; the merge at the head is a merge commit on the base, and
// keeps the head branch; a second one says that the pull request is already merged. The base is a
// branch of its own, so the default branch of a live scratch repository is never written.
func checkMerge(t *testing.T, f Fixture) {
	ctx := context.Background()
	trunk, err := f.Forge.DefaultBranch(ctx)
	must(t, err, "default branch")
	base := unique("forgetest-merge")
	head := base + "-head"
	newBranch(t, f, trunk, base, map[string]string{BranchFile(base): BranchFileContent})
	newBranch(t, f, base, head, map[string]string{BranchFile(head): BranchFileContent})
	// The base moves on, so that a rebase could not keep the head's commits.
	_, err = f.Forge.CommitToBranch(ctx, base, "test: the base moves on", map[string]string{BranchFile(base + "-moved"): BranchFileContent}, nil)
	must(t, err, "commit to the base branch")
	baseTip, oldTip := headOf(t, f, base), headOf(t, f, head)

	if err := f.Forge.MergeWithCommit(ctx, 987654321, oldTip); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("merge an unknown pull request: got %v, want ErrNotFound", err)
	}
	pr, err := f.Forge.CreatePullRequest(ctx, forge.PullRequest{Head: head, Base: base, Title: unique("forgetest merge"), Body: "Opened by the forge conformance suite."})
	must(t, err, "create pull request")
	closeAtEnd(t, f, pr.Number)
	if err := f.Forge.MergeWithCommit(ctx, pr.Number, ""); err == nil {
		t.Fatal("a merge with no expected head succeeded")
	}

	_, err = f.Forge.CommitToBranch(ctx, head, "test: the head moves on", map[string]string{BranchFile(head + "-moved"): BranchFileContent}, nil)
	must(t, err, "commit to the head branch")
	tip := headOf(t, f, head)
	if err := f.Forge.MergeWithCommit(ctx, pr.Number, oldTip); !errors.Is(err, forge.ErrHeadMoved) {
		t.Errorf("merge at the head before the last commit: got %v, want ErrHeadMoved", err)
	}
	if got := headOf(t, f, base); got != baseTip {
		t.Fatalf("a merge at a moved head changed the base: %s, want %s", got, baseTip)
	}

	eventually(t, "the platform is ready to merge", func() bool {
		err = f.Forge.MergeWithCommit(ctx, pr.Number, tip)
		return !errors.Is(err, forge.ErrMergeNotReady)
	})
	must(t, err, "merge the pull request")
	// A squash or a rebase would leave the head's own commits out of the base, and a fast-forward,
	// which the base's commit rules out here, would leave the base at the head's commit.
	if ok, err := f.Forge.BranchContains(ctx, base, head); err != nil || !ok {
		t.Errorf("the base holds the head after the merge: got %t, %v; want a merge commit", ok, err)
	}
	merged := headOf(t, f, base)
	if merged == tip || merged == baseTip {
		t.Errorf("the base is at %s after the merge, want a commit of its own", merged)
	}
	if content, _, err := f.Forge.FileContent(ctx, base, BranchFile(head+"-moved")); err != nil || content != BranchFileContent {
		t.Errorf("the head's file on the base after the merge: got %q, %v", content, err)
	}
	if got := headOf(t, f, head); got != tip {
		t.Errorf("the head branch is at %s after the merge, want it kept at %s", got, tip)
	}
	checkMergeCommit(t, f, pr, base, merged)

	if err := f.Forge.MergeWithCommit(ctx, pr.Number, tip); !errors.Is(err, forge.ErrAlreadyMerged) {
		t.Errorf("merge a merged pull request: got %v, want ErrAlreadyMerged", err)
	}
	if got := headOf(t, f, base); got != merged {
		t.Errorf("the second merge changed the base: %s, want %s", got, merged)
	}
}

// checkMergeCommit covers the merge commit of a pull request just merged (#737): once listed as merged,
// it is the base's new tip, which the base holds.
func checkMergeCommit(t *testing.T, f Fixture, pr forge.PullRequest, base, tip string) {
	t.Helper()
	ctx := context.Background()
	var listed forge.PullRequest
	eventually(t, "the merged pull request is listed", func() bool {
		all, err := f.Forge.ListMergedPullRequests(ctx)
		must(t, err, "list merged pull requests")
		i := slices.IndexFunc(all, func(p forge.PullRequest) bool { return p.Number == pr.Number })
		if i >= 0 {
			listed = all[i]
		}
		return i >= 0
	})
	if listed.MergeCommit != tip {
		t.Fatalf("the merge commit of #%d is %q, want the base's new tip %s", pr.Number, listed.MergeCommit, tip)
	}
	if ok, err := f.Forge.BranchContains(ctx, base, listed.MergeCommit); err != nil || !ok {
		t.Errorf("the base holds the merge commit: got %t, %v", ok, err)
	}
}

// checkMergeConflict covers a pull request that conflicts with its base: the merge says that it is
// not ready, and merges nothing. Before the platform has computed the state the answer is the same.
func checkMergeConflict(t *testing.T, f Fixture) {
	ctx := context.Background()
	trunk, err := f.Forge.DefaultBranch(ctx)
	must(t, err, "default branch")
	base := unique("forgetest-merge-conflict")
	head, shared := base+"-head", BranchFile(base)
	newBranch(t, f, trunk, base, map[string]string{shared: "before\n"})
	newBranch(t, f, base, head, map[string]string{shared: "changed by the head\n"})
	_, err = f.Forge.CommitToBranch(ctx, base, "test: the base changes the file too", map[string]string{shared: "changed by the base\n"}, nil)
	must(t, err, "commit to the base branch")
	baseTip := headOf(t, f, base)
	pr, err := f.Forge.CreatePullRequest(ctx, forge.PullRequest{Head: head, Base: base, Title: unique("forgetest merge conflict"), Body: "Opened by the forge conformance suite."})
	must(t, err, "create pull request")
	closeAtEnd(t, f, pr.Number)

	if err := f.Forge.MergeWithCommit(ctx, pr.Number, headOf(t, f, head)); !errors.Is(err, forge.ErrMergeNotReady) {
		t.Errorf("merge a pull request with a conflict: got %v, want ErrMergeNotReady", err)
	}
	if got := headOf(t, f, base); got != baseTip {
		t.Errorf("the refused merge changed the base: %s, want %s", got, baseTip)
	}
}

// checkWorkflowFiles covers reading the workflow files of a branch (#693): a committed one is listed
// with its content and a file of another kind is not, a branch without any gives an empty list, and a
// missing branch is ErrNotFound. The workflow only starts by hand, so the check starts no run of it.
func checkWorkflowFiles(t *testing.T, f Fixture) {
	ctx := context.Background()
	if _, err := f.Forge.WorkflowFiles(ctx, unique("forgetest-no-such-branch")); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("workflow files of a missing branch: got %v, want ErrNotFound", err)
	}
	if ok, err := f.Forge.CanPushWorkflows(ctx); err == nil && !ok {
		t.Skip("the account may not write workflow files")
	}
	trunk, err := f.Forge.DefaultBranch(ctx)
	must(t, err, "default branch")
	branch := unique("forgetest-workflows")
	const content = "on: workflow_dispatch\njobs:\n  nothing:\n    runs-on: ubuntu-latest\n    steps:\n      - run: \"true\"\n"
	dir, name := f.Forge.CIDir()+"/workflows/", branch+".yaml"
	newBranch(t, f, trunk, branch, map[string]string{dir + name: content, dir + branch + ".txt": "not a workflow\n"})

	files, err := f.Forge.WorkflowFiles(ctx, branch)
	must(t, err, "read the workflow files")
	if !slices.Contains(files, forge.WorkflowFile{Name: name, Content: content}) {
		t.Errorf("workflow files of %s: got %+v, want %s with its content", branch, files, name)
	}
	if slices.ContainsFunc(files, func(w forge.WorkflowFile) bool { return !forge.IsWorkflowFile(w.Name) }) {
		t.Errorf("workflow files of %s hold another file: %+v", branch, files)
	}
	if !slices.IsSortedFunc(files, func(a, b forge.WorkflowFile) int { return strings.Compare(a.Name, b.Name) }) {
		t.Errorf("workflow files of %s are not sorted by name: %+v", branch, files)
	}

	// The scratch repository may have workflows of its own: they are removed from this branch too.
	remove := make([]string, 0, len(files))
	for _, w := range files {
		remove = append(remove, dir+w.Name)
	}
	_, err = f.Forge.CommitToBranch(ctx, branch, "test: remove the workflow files", nil, remove)
	must(t, err, "remove the workflow files")
	if files, err := f.Forge.WorkflowFiles(ctx, branch); err != nil || len(files) != 0 {
		t.Errorf("workflow files of a branch with none: got %+v, %v; want none and no error", files, err)
	}
}
