// Package forge is the port to a repository on a git platform: issues, comments, labels, pull
// requests, boards and repository administration, as small role interfaces. The harness logic
// depends on these interfaces only; internal/forge/gitea implements them for Gitea, and Memory
// for tests.
package forge

import (
	"cmp"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ErrNotFound is returned when an issue, label, board or column does not exist.
var ErrNotFound = errors.New("not found")

// ErrForbidden is returned when the harness account may not read or do something.
var ErrForbidden = errors.New("forbidden")

// ErrUnsupported is returned when the platform, or the repository's plan, cannot do what was asked;
// the error's message says what to do instead (onboarding reports it to the operator).
var ErrUnsupported = errors.New("not supported here")

// ErrBlocked is returned when closing an issue that still has an open blocking issue.
var ErrBlocked = errors.New("blocked by an open issue")

// ErrExists is returned when creating a branch whose name is taken.
var ErrExists = errors.New("already exists")

// ErrHeadMoved is returned when a pull request's head is not the commit the merge was asked for.
var ErrHeadMoved = errors.New("the head moved")

// ErrMergePending is returned when a pull request cannot be merged for now: the platform has not
// finished its conflict check, or reports a conflict.
var ErrMergePending = errors.New("the merge is pending: the conflict check has not finished, or reports a conflict")

// ErrMergeRefused is returned when a setting of the repository or a missing right refuses a merge;
// the error's message holds the platform's.
var ErrMergeRefused = errors.New("the merge was refused")

// Issue is a ticket, known by its repository-local number.
type Issue struct {
	Number int64
	Title  string
	Body   string
	Open   bool
	Labels []string
	// IsPull is set when the issue is a pull request (Gitea numbers both in one sequence).
	IsPull bool
	// OpenedAt is when the issue was created, in UTC, whether it is open, closed or reopened: nothing
	// changes it. It is the zero time only when the platform gives no date.
	OpenedAt time.Time
	// ClosedAt is when the issue was last closed, in UTC; the zero time while it is open, reopened
	// included. Closing a closed issue does not change it.
	ClosedAt time.Time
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

// Comment is a comment on an issue or a pull request.
type Comment struct {
	ID     int64
	Author string
	Body   string
	// Number is the number of the issue or pull request the comment is on.
	Number int64
	// CreatedAt is when the comment was made, in UTC; editing the comment does not change it.
	CreatedAt time.Time
}

// LineComment is a comment on a pull request's diff: on a line, a range of lines or a whole file.
// Its id is in the line comments' own sequence: on GitHub it can equal the id of a conversation
// comment.
type LineComment struct {
	ID     int64
	Author string
	Body   string
	// Path is the file the comment is on.
	Path string
	// Line is the last line of the commented range, or the line itself; 0 for a comment on the whole
	// file. StartLine is the first line of a range, and 0 for a single line or a whole file.
	Line, StartLine int
	// DiffHunk is the part of the diff the comment was made on, as recorded when it was made.
	DiffHunk string
	// ThreadID is the id of the comment that starts the thread this one belongs to; a comment that
	// starts a thread has its own id there.
	ThreadID int64
	// Outdated is set when the diff has changed since, so the line may not be what it was.
	Outdated bool
	// URL links the comment on the platform; it may be empty.
	URL string
	// CreatedAt is when the comment was made.
	CreatedAt time.Time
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
	// URL is the link to the review on the platform.
	URL string
	// Commit is the commit the review was submitted on, as the platform gives it; "" when it gives none.
	Commit string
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
	// MergeCommit is the full hash of the commit the merge put on the base: the merge commit, the squash
	// commit, or the last commit of a rebase. Every read of a merged pull request sets it, lists
	// included; it is "" on one that is not merged, and on one whose platform gives none.
	MergeCommit string
	// Draft is set on a pull request that is not ready for review. Set on the one passed to
	// CreatePullRequest, it opens the pull request as a draft; MarkPullRequestReady clears it.
	Draft bool
	// Fork is set when the head branch is in another repository than the base, or in a repository the
	// platform no longer returns (a deleted fork). The engine never pushes to such a head.
	Fork bool
	// HeadRepo is the owner/name of the head's repository when Fork is set and the platform returns
	// it, "" otherwise.
	HeadRepo string
}

// MergeState is whether a pull request merges cleanly into its base, as the platform computed it
// (PullRequests.PullRequestMergeState).
type MergeState int

const (
	// MergeUnknown: the platform has not computed the state yet, or cannot tell.
	MergeUnknown MergeState = iota
	// MergeClean: the pull request merges into its base without a conflict.
	MergeClean
	// MergeConflict: the platform reports a conflict with the base. On Gitea it also covers a
	// conflict check that is running or that failed.
	MergeConflict
	// MergeDraft: the pull request is a draft, and the platform gives no state for one (Gitea). It
	// stays so until the pull request is marked ready, unlike MergeUnknown, which may settle by itself.
	MergeDraft
)

func (s MergeState) String() string {
	switch s {
	case MergeDraft:
		return "draft"
	case MergeClean:
		return "clean"
	case MergeConflict:
		return "conflict"
	}
	return "unknown"
}

// ChangedFile is a file a pull request changes against its base. Path is its path in the head; for a
// deleted file, the deleted path. PreviousPath is set only on a rename, to the path in the base. A
// platform may report a rename as a deletion plus an addition instead.
type ChangedFile struct {
	Path, PreviousPath string
}

// ChangedFiles is the listing of the files a pull request changes. Complete is false when the
// platform says the pull request changes more files than it returned.
type ChangedFiles struct {
	Files    []ChangedFile
	Complete bool
}

// Paths returns every Path and every PreviousPath of the listing, deduplicated and sorted: both the
// old and the new path of a rename, however the platform reports it.
func (c ChangedFiles) Paths() []string {
	var out []string
	for _, f := range c.Files {
		for _, p := range []string{f.Path, f.PreviousPath} {
			if p != "" {
				out = append(out, p)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Commit is a commit of the repository. Parents are the hashes of its parents, none for a root commit.
// Changed is what it changes against its first parent.
type Commit struct {
	SHA     string
	Parents []string
	Changed ChangedFiles
}

// Label is a repository label, known by its name. Exclusive tells whether the adapter keeps it the
// only label of its scope on an issue (see Scope).
type Label struct {
	Name        string
	Color       string
	Description string
	Exclusive   bool
}

// LabelSpec is what a label should look like. Whether it is exclusive is not part of it: the
// adapter knows the exclusive scopes from the domain.
type LabelSpec struct {
	Name        string
	Color       string
	Description string
}

// Scope is the scope of a label: its name up to the last "/", or "" when it has none.
func Scope(label string) string {
	i := strings.LastIndex(label, "/")
	if i < 0 {
		return ""
	}
	return label[:i]
}

// InScopes reports whether a label belongs to one of the scopes.
func InScopes(scopes []string, label string) bool {
	s := Scope(label)
	return s != "" && slices.Contains(scopes, s)
}

// Board is a repository project board. Board and column ids are opaque: each platform has its own.
type Board struct {
	ID      string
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
	ID    string
	Title string
}

// ListFilter selects issues to list.
type ListFilter struct {
	// Open lists open issues; otherwise closed ones.
	Open bool
	// Since keeps only issues updated at or after this time, when not zero.
	Since time.Time
	// Label keeps only issues that carry this one label, when not empty. A label that does not
	// exist lists nothing.
	Label string
}

// Issues is the issue side of a repository.
type Issues interface {
	GetIssue(ctx context.Context, number int64) (Issue, error)
	// ListIssues lists issues only, never pull requests. A list may trail the latest writes by a few
	// seconds (GitHub serves lists from replicas). The domain lists for two uses only: to reconcile,
	// and for the usage-limit gate, which lists the open tickets that carry ai/deferred and may miss
	// a label set a few seconds earlier. It reads one issue with GetIssue when it needs it as it is
	// now.
	ListIssues(ctx context.Context, f ListFilter) ([]Issue, error)
	// CreateIssue opens an issue with the given labels and returns it. An unknown label fails the
	// call with ErrNotFound before anything is created.
	CreateIssue(ctx context.Context, title, body string, labels []string) (Issue, error)
	// EditIssueBody replaces the description of an issue.
	EditIssueBody(ctx context.Context, number int64, body string) error
	// CloseIssue closes an issue. Closing a closed issue is not an error. An issue with an open
	// blocking issue is not closed: the error is ErrBlocked.
	CloseIssue(ctx context.Context, number int64) error
	// AddBlockedBy marks an issue as blocked by another issue of the same repository. Marking it
	// blocked by an issue that already blocks it is not an error.
	AddBlockedBy(ctx context.Context, number, blocker int64) error
	// ListBlockedBy returns the issues that block an issue, those of other repositories included, in the
	// order of Blockers.Sort. (Not in the order they were added: Gitea does not keep it for dependencies
	// added in the same second.) A blocker that the platform lists but hides from the harness account is
	// Unread.
	ListBlockedBy(ctx context.Context, number int64) (Blockers, error)
}

// Comments are the comments on issues and pull requests. Every comment these calls return carries
// the number of the issue or pull request it is on and its creation time, which an edit leaves as it
// was.
type Comments interface {
	Comment(ctx context.Context, number int64, body string) (Comment, error)
	EditComment(ctx context.Context, id int64, body string) error
	DeleteComment(ctx context.Context, id int64) error
	// ListComments returns the comments of an issue, oldest first.
	ListComments(ctx context.Context, number int64) ([]Comment, error)
	// CommentsSince returns the comments of every issue and pull request of the repository that
	// were created or edited since the given time.
	CommentsSince(ctx context.Context, since time.Time) ([]Comment, error)
}

// Labels are the repository's labels and their changes on issues, all by name. The adapter keeps
// at most one label of an exclusive scope on an issue: adding one drops the others of its scope.
// The domain names the exclusive scopes when it builds the adapter.
type Labels interface {
	ListLabels(ctx context.Context) ([]Label, error)
	// EnsureLabel creates the label, or brings the description of an existing one in line with
	// the spec, and makes it exclusive when its scope is. The colour is set at creation only, so a
	// colour changed by hand stays; a spec without a description leaves the existing one alone.
	EnsureLabel(ctx context.Context, spec LabelSpec) (Label, error)
	// AddIssueLabels adds labels to an issue. An unknown label fails with ErrNotFound; adding a
	// label the issue has changes nothing.
	AddIssueLabels(ctx context.Context, number int64, labels []string) error
	// RemoveIssueLabel removes a label from an issue: ErrNotFound when the label does not exist.
	RemoveIssueLabel(ctx context.Context, number int64, label string) error
	// LabelEvents returns the label changes of an issue, oldest first.
	LabelEvents(ctx context.Context, number int64) ([]LabelEvent, error)
}

// PullRequests are the repository's branches as seen through pull requests and their reviews.
type PullRequests interface {
	DefaultBranch(ctx context.Context) (string, error)
	// FindPullRequest returns the open pull request whose head is the branch, or ErrNotFound.
	FindPullRequest(ctx context.Context, head string) (PullRequest, error)
	// FindClosedPullRequest returns the latest pull request that was closed without being merged and
	// whose head is the branch, deleted since or not, or ErrNotFound.
	FindClosedPullRequest(ctx context.Context, head string) (PullRequest, error)
	// ListPullRequests returns the open pull requests.
	ListPullRequests(ctx context.Context) ([]PullRequest, error)
	// ListMergedPullRequests returns the pull requests that were merged, never an open or a
	// closed-unmerged one.
	ListMergedPullRequests(ctx context.Context) ([]PullRequest, error)
	// CreatePullRequest opens a pull request, as a draft when pr.Draft is set. When the platform or the
	// repository's plan has no drafts, a create with Draft fails with an error wrapping
	// ErrUnsupported, and opens nothing.
	CreatePullRequest(ctx context.Context, pr PullRequest) (PullRequest, error)
	// MarkPullRequestReady turns a draft pull request into one ready for review. A pull request that
	// is already ready is left as it is; one that is not open is an error, and one that does not
	// exist is ErrNotFound.
	MarkPullRequestReady(ctx context.Context, number int64) error
	// MarkPullRequestDraft turns an open pull request that is ready for review into a draft. A draft
	// is left as it is; one that is not open is an error, and one that does not exist is
	// ErrNotFound. A platform or plan that has no drafts gives an error wrapping ErrUnsupported.
	MarkPullRequestDraft(ctx context.Context, number int64) error
	// EditPullRequestBody replaces the description of a pull request, open or not. One that does
	// not exist is ErrNotFound.
	EditPullRequestBody(ctx context.Context, number int64, body string) error
	// ListPullRequestFiles lists the files a pull request, open or not, changes against its base,
	// reading every page in this one call. The listing is not Complete when the platform says there
	// are more files than it returned. One that does not exist is ErrNotFound.
	ListPullRequestFiles(ctx context.Context, number int64) (ChangedFiles, error)
	// PullRequestMergeState reads whether a pull request merges cleanly into its base, as the platform
	// computed it, in one request. MergeUnknown when the platform has not computed it yet (GitHub's
	// null). MergeDraft when it gives none because the pull request is a draft (Gitea's work in
	// progress); GitHub computes the state of a draft like any other. On Gitea, MergeConflict also
	// covers a conflict check that is running or that failed, so a caller acts on MergeConflict only
	// after a trial merge of its own also conflicts. One that does not exist is ErrNotFound.
	PullRequestMergeState(ctx context.Context, number int64) (MergeState, error)
	// ClosePullRequest closes an open pull request without merging it. A pull request that is
	// already closed is left as it is; one that does not exist is ErrNotFound.
	ClosePullRequest(ctx context.Context, number int64) error
	// ListReviews returns the submitted reviews of a pull request, oldest first. A dismissed review
	// is left out, on every platform.
	ListReviews(ctx context.Context, number int64) ([]Review, error)
	// CreateReview submits a review: ReviewComment or ReviewRequestChanges. Gitea refuses
	// ReviewRequestChanges (and an approval) from the pull request's own author.
	CreateReview(ctx context.Context, number int64, state, body string) error
}

// Merges merges pull requests. It is a role of its own, so that holding PullRequests gives no right
// to merge: dispatch.Forge does not include it.
type Merges interface {
	// MergeWithCommit merges a pull request into its base with a merge commit, only if its head is
	// the commit head (a full hash), and does not delete the head branch. It never squashes or rebases,
	// unlike Admin.MergePullRequest. It returns nil when this call merged. Otherwise the error is one of these, and the call merged nothing:
	//   - ErrNotFound: there is no such pull request;
	//   - ErrAlreadyMerged: it was merged before, whatever its head;
	//   - ErrHeadMoved: its head is another commit;
	//   - ErrMergeNotReady: the platform does not report a clean merge now;
	//   - a *MergeRefusedError: the platform refuses, with its reason.
	// Any other error is a passing cause (network, rate limit, platform error), after which the merge
	// may have happened: a later call then gives ErrAlreadyMerged. An empty head is an error, and
	// merges nothing.
	MergeWithCommit(ctx context.Context, number int64, head string) error
}

// LineComments are the comments on the lines of a pull request's diff, and the replies in their
// threads. A comment of a review that is still pending is not visible to the harness account.
type LineComments interface {
	// ListLineComments returns the line comments of a pull request, oldest first.
	ListLineComments(ctx context.Context, number int64) ([]LineComment, error)
	// CanReplyInThread tells whether the platform's threads take a reply of the harness that can be
	// edited and deleted afterwards. When it is false, the harness answers in the pull request's
	// conversation, and ReplyInThread is not used (the live conformance suite still tries it, to
	// tell whether the answer has changed).
	CanReplyInThread() bool
	// ReplyInThread posts a reply in the thread that threadID starts, on a pull request. A platform
	// without thread replies returns ErrUnsupported.
	ReplyInThread(ctx context.Context, number, threadID int64, body string) (LineComment, error)
	// EditLineComment replaces the body of a line comment, a reply included.
	EditLineComment(ctx context.Context, id int64, body string) error
	// DeleteLineComment deletes a line comment, a reply included.
	DeleteLineComment(ctx context.Context, id int64) error
}

// Access tells who acts and who may do what on the repository.
type Access interface {
	// Login returns the login of the account the token belongs to.
	Login(ctx context.Context) (string, error)
	// Permission returns the permission level of a user on the repository (spike F3).
	Permission(ctx context.Context, user string) (string, error)
	// GitCredentials returns the user and token git authenticates with over HTTPS, as the account the
	// forge acts as. Ask again before each use: the token may be short-lived (G14).
	GitCredentials(ctx context.Context) (user, token string, err error)
	// CanPushWorkflows reports whether the account the forge acts as may push changes under CIDir():
	// always on Gitea; on GitHub, whether the App's installation grants Workflows write. It returns
	// ErrUnsupported when the forge cannot tell with what it has (GitHub without the App's key), and
	// ErrNotFound when the App is not installed on the repository.
	CanPushWorkflows(ctx context.Context) (bool, error)
}

// Parts links a split ticket to the tickets it was split into (G8). How the link is kept is the
// platform's: GitHub has sub-issues, Gitea a marker in the part's body. The close guard is not part of
// it: the domain marks the parent blocked by each part with Issues.AddBlockedBy.
type Parts interface {
	// CreatePart opens an issue linked as a part of parent, with the given labels. An unknown label
	// fails with ErrNotFound before anything is created, and no part is left unlinked.
	CreatePart(ctx context.Context, parent int64, title, body string, labels []string) (Issue, error)
	// ListParts returns the parts of a ticket, open and closed, in the order they were created.
	ListParts(ctx context.Context, parent int64) ([]Issue, error)
	// PartOf returns the ticket an issue is a part of: ErrNotFound when it is no part, or does not
	// exist.
	PartOf(ctx context.Context, child int64) (int64, error)
}

// Platform is what the harness needs to know about the platform beyond its API.
type Platform interface {
	// Kind is the platform: KindGitea or KindGitHub.
	Kind() string
	// Repo is the repository, owner/name.
	Repo() string
	// RunURL links the log of an Actions run of the repository.
	RunURL(runID string) string
	// CommitEmail is the e-mail address the engine commits under as the given account.
	CommitEmail(login string) string
	// CIDir is the directory of the repository's CI configuration: workflows and issue templates.
	CIDir() string
}

// Boards are the repository's project boards. An issue sits in at most one column of a board. The
// role is optional (G7): a platform without boards loses the board view, not the workflow, since
// the labels and their history carry the state.
type Boards interface {
	// ListBoards returns the open boards with their columns.
	ListBoards(ctx context.Context) ([]Board, error)
	CreateBoard(ctx context.Context, title string) (Board, error)
	CreateColumn(ctx context.Context, boardID, title string) (Column, error)
	// MoveColumns sets the order of a board's columns; columnIDs lists every column of the board.
	MoveColumns(ctx context.Context, boardID string, columnIDs []string) error
	// ColumnIssues returns the numbers of the issues in a column.
	ColumnIssues(ctx context.Context, boardID, columnID string) ([]int64, error)
	AddToColumn(ctx context.Context, boardID, columnID string, number int64) error
	MoveIssue(ctx context.Context, boardID string, number int64, columnID string) error
	RemoveFromColumn(ctx context.Context, boardID, columnID string, number int64) error
}

// Files reads the repository's files and tags through the platform, without a checkout.
type Files interface {
	// FileContent returns a file's content and its git blob sha (BlobSHA of the content) at ref, a
	// branch or the full hash of a commit. It is ErrNotFound when there is no file at that path, or no
	// such ref.
	FileContent(ctx context.Context, ref, path string) (content, sha string, err error)
	// Tags returns the name of every tag of the repository, across all pages, in no set order.
	Tags(ctx context.Context) ([]string, error)
	// TagCommitDate returns the committer date, in UTC, of the commit a tag points to, an annotated
	// tag peeled to its commit; ErrNotFound when there is no such tag.
	TagCommitDate(ctx context.Context, name string) (time.Time, error)
}

// Branches writes to the repository's branches through the platform, without a checkout. Only the
// engine uses it: agents get no write access (NFR-2).
type Branches interface {
	// BranchHead returns the commit a branch points at, or ErrNotFound when there is no such branch.
	BranchHead(ctx context.Context, branch string) (sha string, err error)
	// BranchContains reports whether branch holds the tip of other: every commit of other is in
	// branch's history, as after other was merged into it. A branch holds itself. other may also be
	// the full hash of a commit. A missing branch, either one, or an unknown commit is ErrNotFound.
	BranchContains(ctx context.Context, branch, other string) (bool, error)
	// Commit returns the commit with this full hash, or ErrNotFound: a branch name is not one. Its
	// listing of files is not Complete when the platform may have left some out.
	Commit(ctx context.Context, sha string) (Commit, error)
	// CreateBranch makes a branch from the tip of base, holding one commit that writes the files
	// (path to content; at least one). All or nothing: no branch is left without the commit. A
	// branch that exists is ErrExists, and a missing base is ErrNotFound.
	CreateBranch(ctx context.Context, base, branch, message string, files map[string]string) error
	// CommitToBranch commits to an existing branch: it writes the files and deletes the paths that
	// exist. It reports false, and commits nothing, when that changes no file. A missing branch is
	// ErrNotFound.
	CommitToBranch(ctx context.Context, branch, message string, write map[string]string, remove []string) (bool, error)
}

// Statuses of an Actions run, normalised across platforms.
const (
	RunQueued     = "queued"
	RunInProgress = "in_progress"
	RunCompleted  = "completed"
)

// Common conclusions of a completed Actions run. A platform may give others; they are kept lowercased.
const (
	RunSuccess   = "success"
	RunFailure   = "failure"
	RunCancelled = "cancelled"
	RunTimedOut  = "timed_out"
	RunSkipped   = "skipped"
	RunNeutral   = "neutral"
)

// Run is the status of an Actions run of the repository.
type Run struct {
	ID int64
	// Status is RunQueued, RunInProgress or RunCompleted.
	Status string
	// Conclusion is the platform's word for how a completed run ended, lowercased; empty until then.
	Conclusion string
	// Commit is the run's head commit (sha); empty when the platform does not give it.
	Commit string
	// Workflow is the base name of the run's workflow file, with no directory and no @ref:
	// "agents.yaml". Empty when the platform does not give it.
	Workflow string
	// URL links the run on the platform; it may be empty.
	URL string
}

// Ended reports whether the run has completed, whatever its conclusion.
func (r Run) Ended() bool { return r.Status == RunCompleted }

// Runs reads the repository's Actions runs.
type Runs interface {
	// Run returns the status of the run with this id (GITHUB_RUN_ID): ErrNotFound for an unknown
	// run, ErrForbidden when the account may not read runs.
	Run(ctx context.Context, id int64) (Run, error)
	// ActiveRuns returns the queued and in-progress runs of one workflow file, given by its base name
	// ("agents.yaml"), each once, newest first; none, and no error, when none is active. It fails rather
	// than leave a run out: when an active run has no workflow name, or when the list is too long to read
	// whole. ErrForbidden when the account may not read runs.
	ActiveRuns(ctx context.Context, workflow string) ([]Run, error)
}

// maxActivePages is the most pages of one status ListActiveRuns reads: a platform that ignores the
// status filter would list its whole history.
const maxActivePages = 10

// ListActiveRuns is Runs.ActiveRuns over a platform's lists of the runs with one status: page returns
// page n (from 1) of such a list, and whether it is the last one. The statuses are read in the order
// given, the queued ones first, so a run that starts between two reads is not missed. The runs are
// filtered again here, since a platform may ignore the filter.
func ListActiveRuns(workflow string, statuses []string, page func(status string, n int) (runs []Run, last bool, err error)) ([]Run, error) {
	found := map[int64]Run{}
	for _, status := range statuses {
		for n, last := 1, false; !last; n++ {
			if n > maxActivePages {
				return nil, fmt.Errorf("list the active runs of %s: over %d pages of %s runs", workflow, maxActivePages, status)
			}
			var runs []Run
			var err error
			if runs, last, err = page(status, n); err != nil {
				return nil, fmt.Errorf("list the active runs of %s: %w", workflow, err)
			}
			for _, r := range runs {
				switch {
				case r.Ended():
				case r.Workflow == "":
					return nil, fmt.Errorf("list the active runs of %s: run %d has no workflow name", workflow, r.ID)
				case r.Workflow == workflow:
					found[r.ID] = r
				}
			}
		}
	}
	out := make([]Run, 0, len(found))
	for _, r := range found {
		out = append(out, r)
	}
	SortRunsNewestFirst(out)
	return out, nil
}

// JobLogLimit is the most of a job's log CI.JobLog returns: a longer log is cut to its last
// JobLogLimit bytes, where a failure is.
const JobLogLimit = 8 << 20

// Job is a job of an Actions run.
type Job struct {
	ID, RunID int64
	Name      string
	// Status is RunQueued, RunInProgress or RunCompleted; Conclusion is lowercased, empty until the
	// job has completed.
	Status, Conclusion string
	// URL links the job on the platform; empty when the platform gives no job link.
	URL string
	// Started is zero for a job that ended before a runner took it.
	Started, Completed time.Time
	Steps              []Step
}

// Step is a step of a job. Its times are as the platform gives them, in seconds; zero when unknown.
type Step struct {
	Number             int
	Name               string
	Status, Conclusion string
	Started, Completed time.Time
}

// WorkflowFile is a workflow file of a branch.
type WorkflowFile struct {
	// Name is the file's path under the workflow directory: "ci.yaml", as Run.Workflow gives it.
	Name    string
	Content string
}

// IsWorkflowFile reports whether a platform reads a file of its workflow directory as a workflow, by
// its name.
func IsWorkflowFile(name string) bool {
	return strings.HasSuffix(name, ".yml") || strings.HasSuffix(name, ".yaml")
}

// WorkflowDirs is where a platform reads workflow files from.
type WorkflowDirs struct {
	// Paths are the directories it looks for, in order. It uses the first one that exists, even when that
	// one holds no workflow.
	Paths []string
	// Subdirs tells whether it also reads the files of their subdirectories.
	Subdirs bool
}

// WorkflowDirsOf is the rule of the platform of kind (Kinds), for the adapters and for who reads a
// repository's files on the local disk; the zero value for another kind. Gitea's is the default of its
// WORKFLOW_DIRS setting.
func WorkflowDirsOf(kind string) WorkflowDirs {
	switch kind {
	case KindGitea:
		return WorkflowDirs{Paths: []string{".gitea/workflows", ".github/workflows"}, Subdirs: true}
	case KindGitHub:
		return WorkflowDirs{Paths: []string{".github/workflows"}}
	}
	return WorkflowDirs{}
}

// CI reads the workflow files of a branch, and what an Actions run did: the runs of a commit, their
// jobs and a job's log. Each read of a run is ErrNotFound for an unknown run or job, or on a platform
// that lacks the API, and ErrForbidden when the account may not read Actions.
type CI interface {
	// WorkflowFiles returns the workflow files the platform uses on a branch, sorted by name: which
	// directory it reads is the platform's rule. A branch with none gives an empty list and no error;
	// a missing branch is ErrNotFound. A file that cannot be read fails the call.
	WorkflowFiles(ctx context.Context, branch string) ([]WorkflowFile, error)
	// CommitRuns returns every Actions run whose head commit is sha, newest first. A commit with no
	// run gives none, and no error.
	CommitRuns(ctx context.Context, sha string) ([]Run, error)
	// RunJobs returns the jobs of the run's latest attempt, in the platform's order.
	RunJobs(ctx context.Context, runID int64) ([]Job, error)
	// JobLog returns the job's log as the platform gives it, with its per-line timestamps and its
	// secret masking, cut to its last JobLogLimit bytes.
	JobLog(ctx context.Context, jobID int64) (string, error)
}

// Reruns starts Actions runs again. It is a role of its own, so that holding CI or Runs gives no right to
// start one: dispatch.Forge does not include it.
type Reruns interface {
	// RerunRun starts every job of a completed run again. It returns nil when the platform accepted; the run
	// may read as it did before for a moment. Otherwise nothing was started, and the error is one of these:
	//   - ErrNotFound: there is no such run, or the platform has no such operation;
	//   - ErrForbidden: the account lacks the right to rerun;
	//   - a *RerunRefusedError: the platform refuses for another cause, such as a run that has not ended.
	// Any other error is a passing cause (network, rate limit, platform error), after which the run may have
	// started.
	RerunRun(ctx context.Context, runID int64) error
}

// ReadTail reads r to its end and returns its last limit bytes at most, never holding much more
// than that in memory. A cut moves forward past a partial UTF-8 character.
func ReadTail(r io.Reader, limit int) (string, error) {
	buf := make([]byte, 0, min(limit, 64<<10))
	chunk := make([]byte, 32<<10)
	cut := false
	for {
		n, err := r.Read(chunk)
		buf = append(buf, chunk[:n]...)
		if len(buf) > 2*limit {
			buf = append(buf[:0], buf[len(buf)-limit:]...)
			cut = true
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
	}
	if len(buf) > limit {
		buf, cut = buf[len(buf)-limit:], true
	}
	if cut {
		for i := 0; i < utf8.UTFMax-1 && len(buf) > 0 && !utf8.RuneStart(buf[0]); i++ {
			buf = buf[1:]
		}
	}
	return string(buf), nil
}

// SortRunsNewestFirst orders runs by id, highest first: a platform's run ids grow over time.
func SortRunsNewestFirst(runs []Run) {
	slices.SortStableFunc(runs, func(a, b Run) int { return cmp.Compare(b.ID, a.ID) })
}

// WorkflowName is the base name of a workflow file as a platform reports it: no directory and no
// @ref, so ".github/workflows/ci.yaml" and "ci.yaml@refs/heads/main" are both "ci.yaml".
func WorkflowName(path string) string {
	path, _, _ = strings.Cut(path, "@")
	if i := strings.LastIndex(path, "/"); i >= 0 {
		path = path[i+1:]
	}
	return path
}

// RunStatus normalises a platform's run status: GitHub's requested, waiting and pending, and Gitea's
// waiting and blocked, are queued; running is in progress; any other unknown word stays queued, so it
// is never taken for an ended run.
func RunStatus(status string) string {
	switch strings.ToLower(status) {
	case "completed", "success", "failure", "cancelled", "skipped":
		return RunCompleted
	case "in_progress", "running":
		return RunInProgress
	}
	return RunQueued
}

// BlobSHA is the git object name of a file with this content, as `git hash-object` gives it.
func BlobSHA(content string) string {
	sum := sha1.Sum([]byte("blob " + strconv.Itoa(len(content)) + "\x00" + content))
	return hex.EncodeToString(sum[:])
}

// Forge is one repository on a git platform, seen with the harness account's token. Consumers
// depend on the roles they use rather than on the whole of it.
type Forge interface {
	Issues
	Comments
	Labels
	PullRequests
	Merges
	LineComments
	Access
	Parts
	Platform
	Files
	Attachments
	Branches
	Runs
	CI
	Reruns
	// Boards returns the repository's boards, and false when the platform has none the harness
	// can use.
	Boards() (Boards, bool)
}

// RepoInfo describes a repository.
type RepoInfo struct {
	FullName      string
	Owner         string
	OwnerIsOrg    bool
	DefaultBranch string
	Private       bool
}

// Admin is a repository seen with an operator's token: the Forge plus the administration that
// onboarding needs.
type Admin interface {
	Forge
	RepoInfo(ctx context.Context) (RepoInfo, error)
	CollaboratorPermission(ctx context.Context, user string) (string, error)
	AddCollaborator(ctx context.Context, user, permission string) error
	// SecretNames lists the repository's secrets, or its organisation's when org is set.
	SecretNames(ctx context.Context, org bool) ([]string, error)
	Variables(ctx context.Context, org bool) (map[string]string, error)
	SetVariable(ctx context.Context, name, value string, exists bool) error
	BranchProtected(ctx context.Context, branch string) (bool, error)
	ProtectBranch(ctx context.Context, branch string, users []string) error
	// CommitFiles commits the files on a new branch from base; false when nothing differs.
	CommitFiles(ctx context.Context, base, branch, message string, files map[string]string) (bool, error)
	// DeleteBranch deletes a branch by name, or returns ErrNotFound when it does not exist.
	DeleteBranch(ctx context.Context, branch string) error
	// MergePullRequest merges an open pull request, with the client's own credentials, only while its
	// head is the commit head (a full hash). It tries a merge commit, then a squash, then a rebase, and
	// never forces. One that is already merged is left as it is, with no error; one that is not open is
	// an error, and one that does not exist is ErrNotFound. Otherwise nothing is merged and the error
	// is ErrHeadMoved, ErrMergePending or ErrMergeRefused. It is here and not on Forge so that no
	// ticket or agent run can reach it: only internal/upgrade may call it, which a test checks.
	MergePullRequest(ctx context.Context, number int64, head string) error
}
