// Package tracker is the port to the issue tracker: issues, labels, comments and project boards.
// The harness logic depends on the Tracker interface only; internal/tracker/gitea implements it.
package tracker

import (
	"context"
	"errors"
	"time"
)

// ErrNotFound is returned when an issue, label, board or column does not exist.
var ErrNotFound = errors.New("not found")

// Issue is a ticket.
type Issue struct {
	// ID is the global id the board endpoints use; Number is the repository-local number.
	ID     int64
	Number int64
	Title  string
	Open   bool
	Labels []string
}

// HasLabel reports whether the issue carries a label.
func (i Issue) HasLabel(name string) bool {
	for _, l := range i.Labels {
		if l == name {
			return true
		}
	}
	return false
}

// Label is a repository label. Exclusive labels share a scope (the part before the last "/") and
// the tracker keeps at most one of them on an issue.
type Label struct {
	ID          int64
	Name        string
	Color       string
	Description string
	Exclusive   bool
}

// Board is a repository project board.
type Board struct {
	ID      int64
	Title   string
	Columns []Column
}

// Column returns the column with the given title, or nil.
func (b *Board) Column(title string) *Column {
	for i := range b.Columns {
		if b.Columns[i].Title == title {
			return &b.Columns[i]
		}
	}
	return nil
}

// Column is one column of a board.
type Column struct {
	ID    int64
	Title string
}

// ListFilter selects issues to list.
type ListFilter struct {
	// Open lists open issues; otherwise closed ones.
	Open bool
	// Since keeps only issues updated at or after this time, when not zero.
	Since time.Time
}

// Tracker is the issue tracker of one repository.
type Tracker interface {
	GetIssue(ctx context.Context, number int64) (Issue, error)
	// ListIssues lists issues only, never pull requests.
	ListIssues(ctx context.Context, f ListFilter) ([]Issue, error)
	AddIssueLabels(ctx context.Context, number int64, labelIDs []int64) error
	RemoveIssueLabel(ctx context.Context, number int64, labelID int64) error
	Comment(ctx context.Context, number int64, body string) error

	ListLabels(ctx context.Context) ([]Label, error)
	CreateLabel(ctx context.Context, l Label) (Label, error)
	SetLabelExclusive(ctx context.Context, id int64, exclusive bool) error

	// ListBoards returns the open boards with their columns.
	ListBoards(ctx context.Context) ([]Board, error)
	CreateBoard(ctx context.Context, title string) (Board, error)
	CreateColumn(ctx context.Context, boardID int64, title string) (Column, error)
	// ColumnIssues returns the global ids of the issues in a column.
	ColumnIssues(ctx context.Context, boardID, columnID int64) ([]int64, error)
	AddToColumn(ctx context.Context, boardID, columnID, issueID int64) error
	MoveIssue(ctx context.Context, boardID, issueID, columnID int64) error
	RemoveFromColumn(ctx context.Context, boardID, columnID, issueID int64) error
}
