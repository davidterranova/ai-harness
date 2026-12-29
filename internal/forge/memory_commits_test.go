package forge

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestMemoryMergePullRequest(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(testScopes)
	pr := branchPull(t, m, map[string]string{"base-only": "x"}, map[string]string{"head-only": "y", "shared": "head"})
	if _, err := m.CommitToBranch(ctx, "head", "test", nil, []string{"start"}); err != nil {
		t.Fatal(err)
	}
	head, _ := m.BranchHead(ctx, "head")
	before, _ := m.BranchHead(ctx, "base")

	m.MergeRefused = "2 approvals are missing"
	if err := m.MergePullRequest(ctx, pr.Number, head); !errors.Is(err, ErrMergeRefused) || !strings.Contains(err.Error(), "2 approvals are missing") {
		t.Errorf("refused merge: got %v, want ErrMergeRefused with the message", err)
	}
	m.MergeRefused = ""
	m.SetMergeState(pr.Number, MergeUnknown)
	if err := m.MergePullRequest(ctx, pr.Number, head); !errors.Is(err, ErrMergePending) {
		t.Errorf("merge before the conflict check: got %v, want ErrMergePending", err)
	}
	if got, _ := m.BranchHead(ctx, "base"); got != before {
		t.Fatal("a refused merge moved the base")
	}
	m.SetMergeState(pr.Number, MergeClean)
	if err := m.MergePullRequest(ctx, pr.Number, head); err != nil {
		t.Fatal(err)
	}

	want := map[string]string{"shared": "head", "base-only": "x", "head-only": "y"}
	if got := m.Files["base"]; len(got) != len(want) || got["shared"] != "head" || got["base-only"] != "x" || got["head-only"] != "y" {
		t.Errorf("base after the merge = %v, want %v", got, want)
	}
	tip, _ := m.BranchHead(ctx, "base")
	c, err := m.Commit(ctx, tip)
	if err != nil || !slices.Equal(c.Parents, []string{before, head}) || !slices.Equal(c.Changed.Paths(), []string{"head-only", "shared"}) {
		t.Errorf("merge commit = %+v, %v; want the parents %s and %s", c, err, before, head)
	}
	if in, err := m.BranchContains(ctx, "base", head); err != nil || !in {
		t.Errorf("the base contains the merged head: %t, %v", in, err)
	}
	if is, _ := m.GetIssue(ctx, pr.Number); is.Open {
		t.Error("the merged pull request's issue is open")
	}
}

// A commit stays readable by its hash after its branch moves on or goes away.
func TestMemoryCommitOutlivesItsBranch(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(testScopes)
	m.SetFile("main", "a", "seeded")
	seeded, _ := m.BranchHead(ctx, "main")
	if err := m.CreateBranch(ctx, "main", "b", "test", map[string]string{"a": "changed"}); err != nil {
		t.Fatal(err)
	}
	first, _ := m.BranchHead(ctx, "b")
	if _, err := m.CommitToBranch(ctx, "main", "test", map[string]string{"a": "later"}, nil); err != nil {
		t.Fatal(err)
	}
	m.RemoveBranch("b")

	for sha, want := range map[string]string{seeded: "seeded", first: "changed"} {
		if got, _, err := m.FileContent(ctx, sha, "a"); err != nil || got != want {
			t.Errorf("a at %s = %q, %v; want %q", sha, got, err, want)
		}
	}
	if in, err := m.BranchContains(ctx, "main", first); err != nil || in {
		t.Errorf("main contains the removed branch's commit: %t, %v; want false", in, err)
	}
	if in, err := m.BranchContains(ctx, "main", seeded); err != nil || !in {
		t.Errorf("main contains its older commit: %t, %v; want true", in, err)
	}
}
