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

// ErrForbidden is returned when the harness account may not read or do something.
var ErrForbidden = errors.New("forbidden")

// ErrBlocked is returned when closing an issue that still has an open blocking issue.
var ErrBlocked = errors.New("blocked by an open issue")

// Issue is a ticket.
type Issue struct {
	// ID is the global id the board endpoints use; Number is the repository-local number.
	ID     int64
	Number int64
	Title  string
	Body   string
	Open   bool
	Labels []string
	// IsPull is set when the issue is a pull request (Gitea numbers both in one sequence).
	IsPull bool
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

// Comment is a comment on an issue.
type Comment struct {
	ID     int64
	Author string
	Body   string
}

// Permission levels a user can have on a repository, weakest first.
const (
	PermissionNone  = "none"
	PermissionRead  = "read"
	PermissionWrite = "write"
	PermissionAdmin = "admin"
	PermissionOwner = "owner"
)

// CanWrite reports whether a permission level allows pushing and triaging.
func CanWrite(permission string) bool {
	switch permission {
	case PermissionWrite, PermissionAdmin, PermissionOwner:
		return true
	}
	return false
}

// LabelEvent is a label added to or removed from an issue, from its timeline. IDs grow over time.
type LabelEvent struct {
	ID        int64
	Label     string
	Added     bool
	Actor     string
	CreatedAt time.Time
}

// Review states of a pull request review.
const (
	ReviewComment        = "COMMENT"
	ReviewRequestChanges = "REQUEST_CHANGES"
	ReviewApproved       = "APPROVED"
)

// Review is a submitted pull request review.
type Review struct {
	ID          int64
	Author      string
	State       string
	Body        string
	SubmittedAt time.Time
}

// PullRequest is a pull request between two branches of the repository.
type PullRequest struct {
	Number int64
	Head   string
	Base   string
	Title  string
	Body   string
	URL    string
	Open   bool
	Author string // login of whoever opened it
	// Merged is set on a pull request that was merged; such a pull request is not Open.
	Merged bool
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
	// CreateIssue opens an issue with the given labels and returns it.
	CreateIssue(ctx context.Context, title, body string, labelIDs []int64) (Issue, error)
	// EditIssueBody replaces the description of an issue.
	EditIssueBody(ctx context.Context, number int64, body string) error
	// CloseIssue closes an issue. Closing a closed issue is not an error. An issue with an open
	// blocking issue is not closed: the error is ErrBlocked.
	CloseIssue(ctx context.Context, number int64) error
	// AddBlockedBy marks an issue as blocked by another issue of the same repository. Marking it
	// blocked by an issue that already blocks it is not an error.
	AddBlockedBy(ctx context.Context, number, blocker int64) error
	// ListBlockedBy returns the numbers of the issues that block an issue, in the order they were added.
	ListBlockedBy(ctx context.Context, number int64) ([]int64, error)
	AddIssueLabels(ctx context.Context, number int64, labelIDs []int64) error
	RemoveIssueLabel(ctx context.Context, number int64, labelID int64) error
	Comment(ctx context.Context, number int64, body string) (Comment, error)
	EditComment(ctx context.Context, id int64, body string) error
	DeleteComment(ctx context.Context, id int64) error
	// ListComments returns the comments of an issue, oldest first.
	ListComments(ctx context.Context, number int64) ([]Comment, error)
	// Permission returns the permission level of a user on the repository (spike F3).
	Permission(ctx context.Context, user string) (string, error)
	// LabelEvents returns the label changes of an issue, oldest first.
	LabelEvents(ctx context.Context, number int64) ([]LabelEvent, error)

	DefaultBranch(ctx context.Context) (string, error)
	// FindPullRequest returns the open pull request whose head is the branch, or ErrNotFound.
	FindPullRequest(ctx context.Context, head string) (PullRequest, error)
	// ListPullRequests returns the open pull requests.
	ListPullRequests(ctx context.Context) ([]PullRequest, error)
	// ListMergedPullRequests returns the pull requests that were merged, never an open or a
	// closed-unmerged one.
	ListMergedPullRequests(ctx context.Context) ([]PullRequest, error)
	CreatePullRequest(ctx context.Context, pr PullRequest) (PullRequest, error)
	// ListReviews returns the submitted reviews of a pull request, oldest first.
	ListReviews(ctx context.Context, number int64) ([]Review, error)
	// CreateReview submits a review: ReviewComment or ReviewRequestChanges. Gitea refuses
	// ReviewRequestChanges (and an approval) from the pull request's own author.
	CreateReview(ctx context.Context, number int64, state, body string) error

	ListLabels(ctx context.Context) ([]Label, error)
	CreateLabel(ctx context.Context, l Label) (Label, error)
	SetLabelExclusive(ctx context.Context, id int64, exclusive bool) error
	SetLabelDescription(ctx context.Context, id int64, description string) error

	// ListBoards returns the open boards with their columns.
	ListBoards(ctx context.Context) ([]Board, error)
	CreateBoard(ctx context.Context, title string) (Board, error)
	CreateColumn(ctx context.Context, boardID int64, title string) (Column, error)
	// MoveColumns sets the order of a board's columns; columnIDs lists every column of the board.
	MoveColumns(ctx context.Context, boardID int64, columnIDs []int64) error
	// ColumnIssues returns the global ids of the issues in a column.
	ColumnIssues(ctx context.Context, boardID, columnID int64) ([]int64, error)
	AddToColumn(ctx context.Context, boardID, columnID, issueID int64) error
	MoveIssue(ctx context.Context, boardID, issueID, columnID int64) error
	RemoveFromColumn(ctx context.Context, boardID, columnID, issueID int64) error
}
