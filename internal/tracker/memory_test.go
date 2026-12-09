package tracker

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestMemoryCreateIssue(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name       string
		setup      func(m *Memory) []int64 // returns the label ids to create the issue with
		wantNumber int64
		wantLabels []string
		wantErr    error
	}{
		{
			name:       "first issue of an empty tracker",
			setup:      func(*Memory) []int64 { return nil },
			wantNumber: 1,
		},
		{
			name: "numbered after issues and pull requests",
			setup: func(m *Memory) []int64 {
				m.AddIssue(4, true)
				m.Pulls = append(m.Pulls, PullRequest{Number: 7})
				return nil
			},
			wantNumber: 8,
		},
		{
			name: "with labels, one exclusive label per scope",
			setup: func(m *Memory) []int64 {
				todo, _ := m.CreateLabel(ctx, Label{Name: "status/todo", Exclusive: true})
				done, _ := m.CreateLabel(ctx, Label{Name: "status/done", Exclusive: true})
				wf, _ := m.CreateLabel(ctx, Label{Name: "workflow/feature@5", Exclusive: true})
				return []int64{todo.ID, wf.ID, done.ID}
			},
			wantNumber: 1,
			wantLabels: []string{"workflow/feature@5", "status/done"},
		},
		{
			name:    "an unknown label creates nothing",
			setup:   func(*Memory) []int64 { return []int64{999} },
			wantErr: ErrNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewMemory()
			ids := tt.setup(m)
			before, _ := m.ListIssues(ctx, ListFilter{Open: true})

			is, err := m.CreateIssue(ctx, "Split part", "the body", ids)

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
			m := NewMemory()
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

func TestMemoryMoveColumns(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		order   func(a, b, c Column) []int64
		want    []string
		wantErr bool
	}{
		{name: "reorder", order: func(a, b, c Column) []int64 { return []int64{c.ID, a.ID, b.ID} }, want: []string{"C", "A", "B"}},
		{name: "a column missing", order: func(a, b, _ Column) []int64 { return []int64{b.ID, a.ID} }, wantErr: true},
		{name: "an unknown column", order: func(a, b, _ Column) []int64 { return []int64{b.ID, a.ID, 999} }, wantErr: true},
		{name: "a column twice", order: func(a, b, _ Column) []int64 { return []int64{a.ID, b.ID, a.ID} }, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewMemory()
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
