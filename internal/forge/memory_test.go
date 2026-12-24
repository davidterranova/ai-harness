package forge

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

// testScopes are the harness's exclusive scopes (workflow.ExclusiveScopes, which forge cannot import).
var testScopes = []string{"status", "workflow", "ai"}

// A forge without drafts refuses a draft create, opening nothing, and the conversion, with
// ErrUnsupported (EC-1); a pull request opened ready still opens.
func TestMemoryWithoutDraftsRefusesThem(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(testScopes)
	m.NoDrafts = true

	if _, err := m.CreatePullRequest(ctx, PullRequest{Head: "ai/1-x", Base: "main", Draft: true}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("draft create: %v, want ErrUnsupported", err)
	}
	if len(m.Pulls) != 0 {
		t.Fatalf("pulls = %+v, want none opened", m.Pulls)
	}
	pr, err := m.CreatePullRequest(ctx, PullRequest{Head: "ai/1-x", Base: "main"})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.MarkPullRequestDraft(ctx, pr.Number); !errors.Is(err, ErrUnsupported) {
		t.Errorf("conversion: %v, want ErrUnsupported", err)
	}
	if got, _ := m.FindPullRequest(ctx, "ai/1-x"); got.Draft {
		t.Errorf("pull request turned into a draft on a forge without drafts")
	}
}

func TestMemoryCreateIssue(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name       string
		setup      func(m *Memory) []string // returns the labels to create the issue with
		wantNumber int64
		wantLabels []string
		wantErr    error
	}{
		{
			name:       "first issue of an empty tracker",
			setup:      func(*Memory) []string { return nil },
			wantNumber: 1,
		},
		{
			name: "numbered after issues and pull requests",
			setup: func(m *Memory) []string {
				m.AddIssue(4, true)
				m.Pulls = append(m.Pulls, PullRequest{Number: 7})
				return nil
			},
			wantNumber: 8,
		},
		{
			name: "with labels, one exclusive label per scope",
			setup: func(m *Memory) []string {
				for _, name := range []string{"status/todo", "status/done", "workflow/feature@5"} {
					if _, err := m.EnsureLabel(ctx, LabelSpec{Name: name}); err != nil {
						t.Fatal(err)
					}
				}
				return []string{"status/todo", "workflow/feature@5", "status/done"}
			},
			wantNumber: 1,
			wantLabels: []string{"workflow/feature@5", "status/done"},
		},
		{
			name:    "an unknown label creates nothing",
			setup:   func(*Memory) []string { return []string{"status/unknown"} },
			wantErr: ErrNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewMemory(testScopes)
			labels := tt.setup(m)
			before, _ := m.ListIssues(ctx, ListFilter{Open: true})

			is, err := m.CreateIssue(ctx, "Split part", "the body", labels)

			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				after, _ := m.ListIssues(ctx, ListFilter{Open: true})
				if len(after) != len(before) {
					t.Fatalf("a failed create left an issue: %d before, %d after", len(before), len(after))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := m.GetIssue(ctx, is.Number)
			if err != nil {
				t.Fatal(err)
			}
			if got.Number != tt.wantNumber || got.Title != "Split part" || got.Body != "the body" || !got.Open {
				t.Fatalf("issue = %+v, want number %d, open, with the title and body", got, tt.wantNumber)
			}
			if !slices.Equal(got.Labels, tt.wantLabels) || !slices.Equal(is.Labels, tt.wantLabels) {
				t.Fatalf("labels = %v (returned %v), want %v", got.Labels, is.Labels, tt.wantLabels)
			}
		})
	}
}

func TestMemoryEditIssueBodyAndClose(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name     string
		number   int64
		do       func(m *Memory, number int64) error
		wantBody string
		wantOpen bool
		wantErr  error
	}{
		{
			name:     "edit the body",
			number:   3,
			do:       func(m *Memory, n int64) error { return m.EditIssueBody(ctx, n, "refined") },
			wantBody: "refined",
			wantOpen: true,
		},
		{
			name:   "close",
			number: 3,
			do:     func(m *Memory, n int64) error { return m.CloseIssue(ctx, n) },
		},
		{
			name:   "close twice",
			number: 3,
			do: func(m *Memory, n int64) error {
				if err := m.CloseIssue(ctx, n); err != nil {
					return err
				}
				return m.CloseIssue(ctx, n)
			},
		},
		{
			name:    "edit a missing issue",
			number:  9,
			do:      func(m *Memory, n int64) error { return m.EditIssueBody(ctx, n, "x") },
			wantErr: ErrNotFound,
		},
		{
			name:    "close a missing issue",
			number:  9,
			do:      func(m *Memory, n int64) error { return m.CloseIssue(ctx, n) },
			wantErr: ErrNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewMemory(testScopes)
			m.AddIssue(3, true)

			err := tt.do(m, tt.number)

			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, _ := m.GetIssue(ctx, tt.number)
			if got.Body != tt.wantBody || got.Open != tt.wantOpen {
				t.Fatalf("issue = %+v, want body %q, open %v", got, tt.wantBody, tt.wantOpen)
			}
		})
	}
}

func TestMemoryCommentsAppendedDirectlyHaveNoTime(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(testScopes)
	m.AddIssue(12, true)
	since := time.Now()
	m.Comments[12] = append(m.Comments[12], "appended")
	m.Authors[12] = append(m.Authors[12], "dev")
	m.AddComment(12, "dev", "added")

	recent, err := m.CommentsSince(ctx, since)
	if err != nil {
		t.Fatal(err)
	}
	list, err := m.ListComments(ctx, 12)
	if err != nil {
		t.Fatal(err)
	}

	if len(recent) != 1 || recent[0].Body != "added" || recent[0].Number != 12 || recent[0].CreatedAt.IsZero() {
		t.Errorf("comments since: got %+v, want only the added one, on #12 with a time", recent)
	}
	if len(list) != 2 || !list[0].CreatedAt.IsZero() || list[0].Number != 12 || list[1].CreatedAt.IsZero() {
		t.Errorf("comments: got %+v, want the appended one without a time and the added one with one", list)
	}
}

func TestMemoryMoveColumns(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		order   func(a, b, c Column) []string
		want    []string
		wantErr bool
	}{
		{name: "reorder", order: func(a, b, c Column) []string { return []string{c.ID, a.ID, b.ID} }, want: []string{"C", "A", "B"}},
		{name: "a column missing", order: func(a, b, _ Column) []string { return []string{b.ID, a.ID} }, wantErr: true},
		{name: "an unknown column", order: func(a, b, _ Column) []string { return []string{b.ID, a.ID, "column-999"} }, wantErr: true},
		{name: "a column twice", order: func(a, b, _ Column) []string { return []string{a.ID, b.ID, a.ID} }, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewMemory(testScopes)
			b, _ := m.CreateBoard(ctx, "Feature")
			a, _ := m.CreateColumn(ctx, b.ID, "A")
			bc, _ := m.CreateColumn(ctx, b.ID, "B")
			c, _ := m.CreateColumn(ctx, b.ID, "C")

			err := m.MoveColumns(ctx, b.ID, tt.order(a, bc, c))

			boards, _ := m.ListBoards(ctx)
			var got []string
			for _, col := range boards[0].Columns {
				got = append(got, col.Title)
			}
			if tt.wantErr {
				if err == nil || !slices.Equal(got, []string{"A", "B", "C"}) {
					t.Fatalf("err = %v, columns %v: a refused move changes nothing", err, got)
				}
				return
			}
			if err != nil || !slices.Equal(got, tt.want) {
				t.Fatalf("err = %v, columns = %v, want %v", err, got, tt.want)
			}
		})
	}
}

func TestChangedFilesPaths(t *testing.T) {
	tests := []struct {
		name  string
		files []ChangedFile
		want  []string
	}{
		{name: "none"},
		{name: "sorted", files: []ChangedFile{{Path: "b"}, {Path: "a"}}, want: []string{"a", "b"}},
		{name: "a rename gives both paths", files: []ChangedFile{{Path: "new", PreviousPath: "old"}}, want: []string{"new", "old"}},
		{name: "a rename as a deletion plus an addition", files: []ChangedFile{{Path: "old"}, {Path: "new"}}, want: []string{"new", "old"}},
		{name: "deduplicated", files: []ChangedFile{{Path: "a", PreviousPath: "b"}, {Path: "b"}, {Path: "a"}}, want: []string{"a", "b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := (ChangedFiles{Files: tt.files}).Paths(); !slices.Equal(got, tt.want) {
				t.Errorf("Paths() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMemoryListPullRequestFiles(t *testing.T) {
	ctx := context.Background()
	failed := errors.New("boom")
	set := ChangedFiles{Files: []ChangedFile{{Path: "x"}}, Complete: false}
	tests := []struct {
		name    string
		setup   func(m *Memory, pull int64)
		pull    int64 // 0: the pull request the test opens
		want    ChangedFiles
		wantErr error
	}{
		{
			name: "derived from the branches",
			want: ChangedFiles{Complete: true, Files: []ChangedFile{
				{Path: "added"}, {Path: "deleted"}, {Path: "modified"}, {Path: "renamed-to", PreviousPath: "renamed-from"},
			}},
		},
		{name: "set by the test", setup: func(m *Memory, pull int64) { m.PullFiles = map[int64]ChangedFiles{pull: set} }, want: set},
		{name: "a failed read", setup: func(m *Memory, _ int64) { m.PullFilesErr = failed }, wantErr: failed},
		{name: "an unknown pull request", pull: 4242, wantErr: ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewMemory(testScopes)
			m.SetFile("base", "modified", "1")
			m.SetFile("base", "deleted", "gone")
			m.SetFile("base", "renamed-from", "same")
			m.SetFile("base", "kept", "kept")
			if err := m.CreateBranch(ctx, "base", "head", "test", map[string]string{"added": "new", "modified": "2"}); err != nil {
				t.Fatal(err)
			}
			if _, err := m.CommitToBranch(ctx, "head", "test", map[string]string{"renamed-to": "same"}, []string{"deleted", "renamed-from"}); err != nil {
				t.Fatal(err)
			}
			pr, _ := m.CreatePullRequest(ctx, PullRequest{Head: "head", Base: "base", Title: "files"})
			pull := pr.Number
			if tt.pull != 0 {
				pull = tt.pull
			}
			if tt.setup != nil {
				tt.setup(m, pr.Number)
			}

			got, err := m.ListPullRequestFiles(ctx, pull)

			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
			} else if err != nil || got.Complete != tt.want.Complete || !slices.Equal(got.Files, tt.want.Files) {
				t.Fatalf("got %+v, %v; want %+v", got, err, tt.want)
			}
			if m.PullFilesReads[pull] != 1 {
				t.Errorf("reads of #%d = %d, want 1", pull, m.PullFilesReads[pull])
			}
		})
	}
}

// The merge state is derived from the branches unless a test sets it (#570, TD-9).
func TestMemoryPullRequestMergeState(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		setup   func(t *testing.T, m *Memory) PullRequest
		want    MergeState
		wantErr error
	}{
		{name: "the head holds the base", want: MergeClean, setup: func(t *testing.T, m *Memory) PullRequest {
			return branchPull(t, m, nil, nil)
		}},
		{name: "behind the base, no file changed on both sides", want: MergeClean, setup: func(t *testing.T, m *Memory) PullRequest {
			return branchPull(t, m, map[string]string{"base-only": "x"}, map[string]string{"head-only": "y"})
		}},
		{name: "the same change on both sides", want: MergeClean, setup: func(t *testing.T, m *Memory) PullRequest {
			return branchPull(t, m, map[string]string{"shared": "same"}, map[string]string{"shared": "same"})
		}},
		{name: "a file changed on both sides", want: MergeConflict, setup: func(t *testing.T, m *Memory) PullRequest {
			return branchPull(t, m, map[string]string{"shared": "base"}, map[string]string{"shared": "head"})
		}},
		{name: "merged since", want: MergeClean, setup: func(t *testing.T, m *Memory) PullRequest {
			pr := branchPull(t, m, map[string]string{"shared": "base"}, map[string]string{"shared": "head"})
			m.MergeBranch("head", "base")
			return pr
		}},
		{name: "set by the test", want: MergeUnknown, setup: func(t *testing.T, m *Memory) PullRequest {
			pr := branchPull(t, m, nil, nil)
			m.SetMergeState(pr.Number, MergeUnknown)
			return pr
		}},
		{name: "a head that never took the base in", want: MergeUnknown, setup: func(_ *testing.T, m *Memory) PullRequest {
			m.SetFile("base", "shared", "before")
			m.MergeBranch("base", "main")
			m.SetFile("head", "shared", "before")
			pr, _ := m.CreatePullRequest(ctx, PullRequest{Head: "head", Base: "base"})
			return pr
		}},
		{name: "a fork", want: MergeUnknown, setup: func(_ *testing.T, m *Memory) PullRequest {
			return m.AddForkPullRequest(PullRequest{Head: "elsewhere", Base: "main"}, "someone/fork")
		}},
		{name: "an unknown pull request", wantErr: ErrNotFound, setup: func(*testing.T, *Memory) PullRequest {
			return PullRequest{Number: 4242}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewMemory(testScopes)
			pr := tt.setup(t, m)

			got, err := m.PullRequestMergeState(ctx, pr.Number)

			if !errors.Is(err, tt.wantErr) || got != tt.want {
				t.Fatalf("got %s, %v; want %s, %v", got, err, tt.want, tt.wantErr)
			}
			if m.MergeStateReads[pr.Number] != 1 {
				t.Errorf("reads of #%d = %d, want 1", pr.Number, m.MergeStateReads[pr.Number])
			}
		})
	}
}

// branchPull opens a pull request from head into base, a head branch made from base, after base and
// head each commit their files.
func branchPull(t *testing.T, m *Memory, base, head map[string]string) PullRequest {
	t.Helper()
	ctx := context.Background()
	if err := m.CreateBranch(ctx, "main", "base", "test", map[string]string{"shared": "before"}); err != nil {
		t.Fatal(err)
	}
	if err := m.CreateBranch(ctx, "base", "head", "test", map[string]string{"start": "x"}); err != nil {
		t.Fatal(err)
	}
	for branch, files := range map[string]map[string]string{"base": base, "head": head} {
		if len(files) > 0 {
			if _, err := m.CommitToBranch(ctx, branch, "test", files, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	pr, err := m.CreatePullRequest(ctx, PullRequest{Head: "head", Base: "base"})
	if err != nil {
		t.Fatal(err)
	}
	return pr
}
