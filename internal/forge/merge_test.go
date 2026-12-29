package forge

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// The results of a merge are told apart by the pull request as read again, then by the platform's
// words, in the order of TD-2 of #688 (AC-22).
func TestMergeAnswerErr(t *testing.T) {
	tests := []struct {
		name   string
		answer MergeAnswer
		want   error // nil means a refusal
	}{
		{"merged, whatever the head", MergeAnswer{Merged: true, Head: "other", State: MergeConflict}, ErrAlreadyMerged},
		{"head moved, before the merge state", MergeAnswer{Head: "other", State: MergeUnknown}, ErrHeadMoved},
		{"state not computed", MergeAnswer{Head: "c0", State: MergeUnknown}, ErrMergeNotReady},
		{"conflict", MergeAnswer{Head: "c0", State: MergeConflict}, ErrMergeNotReady},
		{"the words say that the head moved, the read trails", MergeAnswer{Head: "c0", State: MergeUnknown, Says: ErrHeadMoved}, ErrHeadMoved},
		{"only the words say not ready", MergeAnswer{Head: "c0", State: MergeClean, Says: ErrMergeNotReady}, ErrMergeNotReady},
		{"refused", MergeAnswer{Head: "c0", State: MergeClean, Reason: "protected branch"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.answer.Err(3, "c0")
			var refused *MergeRefusedError
			if tt.want == nil {
				if !errors.As(err, &refused) || refused.Reason != tt.answer.Reason {
					t.Fatalf("err = %v, want a refusal with the reason", err)
				}
				return
			}
			if !errors.Is(err, tt.want) || errors.As(err, &refused) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
		})
	}
}

// What the in-memory forge refuses, beyond the conformance suite: nothing is merged, and each cause
// gives the port's result (AC-22).
func TestMemoryMergeThatDoesNotMerge(t *testing.T) {
	ctx := context.Background()
	passing := errors.New("connection reset")
	refusal := &MergeRefusedError{Reason: "protected branch"}
	tests := []struct {
		name    string
		setup   func(m *Memory, pr PullRequest) error
		want    error
		refused string
	}{
		{name: "state not computed", want: ErrMergeNotReady, setup: func(m *Memory, pr PullRequest) error {
			m.SetMergeState(pr.Number, MergeUnknown)
			return nil
		}},
		{name: "closed", refused: "the pull request is closed", setup: func(m *Memory, pr PullRequest) error {
			return m.ClosePullRequest(ctx, pr.Number)
		}},
		{name: "draft", refused: "the pull request is a draft", setup: func(m *Memory, pr PullRequest) error {
			return m.MarkPullRequestDraft(ctx, pr.Number)
		}},
		{name: "refused by the platform", refused: refusal.Reason, setup: func(m *Memory, _ PullRequest) error {
			m.MergeErr = refusal
			return nil
		}},
		{name: "passing failure", want: passing, setup: func(m *Memory, _ PullRequest) error {
			m.MergeErr = passing
			return nil
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewMemory(testScopes)
			pr := branchPull(t, m, nil, nil)
			if err := tt.setup(m, pr); err != nil {
				t.Fatal(err)
			}
			head, _ := m.BranchHead(ctx, "head")
			before, _ := m.BranchHead(ctx, "base")

			err := m.MergePullRequest(ctx, pr.Number, head)

			var refused *MergeRefusedError
			if tt.refused != "" && (!errors.As(err, &refused) || refused.Reason != tt.refused) {
				t.Errorf("err = %v, want a refusal: %s", err, tt.refused)
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
			if after, _ := m.BranchHead(ctx, "base"); after != before || m.Pulls[0].Merged {
				t.Errorf("the pull request was merged: base %s then %s, %+v", before, after, m.Pulls[0])
			}
		})
	}
}

// A merge brings the head's changes, deletions included, and keeps what the base changed meanwhile.
func TestMemoryMergeBringsTheChanges(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(testScopes)
	pr := branchPull(t, m, map[string]string{"by-base": "b"}, map[string]string{"by-head": "h"})
	if _, err := m.CommitToBranch(ctx, "head", "delete", nil, []string{"shared"}); err != nil {
		t.Fatal(err)
	}
	head, _ := m.BranchHead(ctx, "head")
	if err := m.MergePullRequest(ctx, pr.Number, head); err != nil {
		t.Fatal(err)
	}
	got := m.Files["base"]
	if _, ok := got["shared"]; ok || got["by-base"] != "b" || got["by-head"] != "h" {
		t.Errorf("files of the base = %v, want both sides' files, without the deleted one", got)
	}
	if is, _ := m.GetIssue(ctx, pr.Number); is.Open {
		t.Error("the merged pull request's issue is still open")
	}
}

// A dismissed review leaves the list (AC-8).
func TestMemoryDismissReview(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(testScopes)
	m.AddReview(900, "ann", ReviewRequestChanges, "no")
	m.AddReview(900, "bob", ReviewApproved, "yes")
	all, _ := m.ListReviews(ctx, 900)
	m.DismissReview(900, all[0].ID)
	if got, _ := m.ListReviews(ctx, 900); len(got) != 1 || got[0].Author != "bob" {
		t.Errorf("reviews = %+v, want bob's only", got)
	}
}

// The in-memory forge reads its workflow files as Gitea does: the first directory the branch has.
func TestMemoryWorkflowFilesDirectory(t *testing.T) {
	tests := []struct {
		name  string
		files []string
		want  []string
	}{
		{"the first directory wins", []string{".gitea/workflows/b.yml", ".gitea/workflows/a.yaml", ".github/workflows/c.yaml"}, []string{"a.yaml", "b.yml"}},
		{"the first directory wins without a workflow", []string{".gitea/workflows/README.md", ".github/workflows/c.yaml"}, nil},
		{"the second directory", []string{".gitea/ISSUE_TEMPLATE/x.yaml", ".github/workflows/c.yaml"}, []string{"c.yaml"}},
		{"none", []string{"main.go"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewMemory(testScopes)
			for _, p := range tt.files {
				m.SetFile("b", p, "on: push")
			}
			files, err := m.WorkflowFiles(context.Background(), "b")
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range files {
				got = append(got, f.Name)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("workflow files = %v, want %v", got, tt.want)
			}
		})
	}
}
