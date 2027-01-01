package eval

import (
	"context"
	"errors"
	"fmt"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// ErrReadOnly is the error of every write through a View: a replay never writes to the forge (FR-4).
var ErrReadOnly = errors.New("the eval's view of the forge is read-only")

// View is a read-only view of a repository as it was before a run started. Every write method returns
// ErrReadOnly without calling the forge. The reads of the ticket's history (comments, reviews, label
// events, line comments) keep what was created before Cutoff; issues and pull requests are read as they
// are now, since the forge keeps no history of their text (EC-2). ListPullRequests also lists the
// merged pull requests, which were open at the run.
type View struct {
	f      dispatch.Forge
	Cutoff time.Time
}

var _ dispatch.Forge = View{}

// NewView is a read-only view of f as it was before cutoff.
func NewView(f dispatch.Forge, cutoff time.Time) View { return View{f: f, Cutoff: cutoff} }

func (v View) before(t time.Time) bool { return t.Before(v.Cutoff) }

func readOnly(what string) error { return fmt.Errorf("%s: %w", what, ErrReadOnly) }

// Reads.

func (v View) GetIssue(ctx context.Context, number int64) (forge.Issue, error) {
	return v.f.GetIssue(ctx, number)
}

func (v View) ListIssues(ctx context.Context, f forge.ListFilter) ([]forge.Issue, error) {
	return v.f.ListIssues(ctx, f)
}

func (v View) ListBlockedBy(ctx context.Context, number int64) (forge.Blockers, error) {
	return v.f.ListBlockedBy(ctx, number)
}

func (v View) ListComments(ctx context.Context, number int64) ([]forge.Comment, error) {
	cs, err := v.f.ListComments(ctx, number)
	return keep(cs, func(c forge.Comment) bool { return v.before(c.CreatedAt) }), err
}

func (v View) CommentsSince(ctx context.Context, since time.Time) ([]forge.Comment, error) {
	cs, err := v.f.CommentsSince(ctx, since)
	return keep(cs, func(c forge.Comment) bool { return v.before(c.CreatedAt) }), err
}

func (v View) ListLabels(ctx context.Context) ([]forge.Label, error) { return v.f.ListLabels(ctx) }

func (v View) LabelEvents(ctx context.Context, number int64) ([]forge.LabelEvent, error) {
	es, err := v.f.LabelEvents(ctx, number)
	return keep(es, func(e forge.LabelEvent) bool { return v.before(e.CreatedAt) }), err
}

func (v View) DefaultBranch(ctx context.Context) (string, error) { return v.f.DefaultBranch(ctx) }

func (v View) FindPullRequest(ctx context.Context, head string) (forge.PullRequest, error) {
	return v.f.FindPullRequest(ctx, head)
}

func (v View) FindClosedPullRequest(ctx context.Context, head string) (forge.PullRequest, error) {
	return v.f.FindClosedPullRequest(ctx, head)
}

func (v View) ListPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	open, err := v.f.ListPullRequests(ctx)
	if err != nil {
		return nil, err
	}
	merged, err := v.f.ListMergedPullRequests(ctx)
	if err != nil {
		return nil, fmt.Errorf("list merged pull requests: %w", err)
	}
	return append(open, merged...), nil
}

func (v View) ListMergedPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	return v.f.ListMergedPullRequests(ctx)
}

// ListPullRequestFiles reads the listing as it is now, like the pull request's text.
func (v View) ListPullRequestFiles(ctx context.Context, number int64) (forge.ChangedFiles, error) {
	return v.f.ListPullRequestFiles(ctx, number)
}

// PullRequestMergeState reads the state as it is now, like the pull request's text.
func (v View) PullRequestMergeState(ctx context.Context, number int64) (forge.MergeState, error) {
	return v.f.PullRequestMergeState(ctx, number)
}

func (v View) ListReviews(ctx context.Context, number int64) ([]forge.Review, error) {
	rs, err := v.f.ListReviews(ctx, number)
	return keep(rs, func(r forge.Review) bool { return v.before(r.SubmittedAt) }), err
}

func (v View) ListLineComments(ctx context.Context, number int64) ([]forge.LineComment, error) {
	cs, err := v.f.ListLineComments(ctx, number)
	return keep(cs, func(c forge.LineComment) bool { return v.before(c.CreatedAt) }), err
}

func (v View) CanReplyInThread() bool { return v.f.CanReplyInThread() }

func (v View) Login(ctx context.Context) (string, error) { return v.f.Login(ctx) }

func (v View) Permission(ctx context.Context, user string) (string, error) {
	return v.f.Permission(ctx, user)
}

func (v View) ListParts(ctx context.Context, parent int64) ([]forge.Issue, error) {
	return v.f.ListParts(ctx, parent)
}

func (v View) PartOf(ctx context.Context, child int64) (int64, error) { return v.f.PartOf(ctx, child) }

func (v View) FileContent(ctx context.Context, branch, path string) (string, string, error) {
	return v.f.FileContent(ctx, branch, path)
}

// WorkflowFiles reads the branch's workflow files as they are now.
func (v View) WorkflowFiles(ctx context.Context, branch string) ([]forge.WorkflowFile, error) {
	return v.f.WorkflowFiles(ctx, branch)
}

// Tags reads the tags as they are now.
func (v View) Tags(ctx context.Context) ([]string, error) { return v.f.Tags(ctx) }

func (v View) TagCommitDate(ctx context.Context, name string) (time.Time, error) {
	return v.f.TagCommitDate(ctx, name)
}

func (v View) FindAttachments(text string) []forge.Attachment { return v.f.FindAttachments(text) }

func (v View) ReadAttachment(ctx context.Context, url string, limit int64) ([]byte, error) {
	return v.f.ReadAttachment(ctx, url, limit)
}

func (v View) BranchHead(ctx context.Context, branch string) (string, error) {
	return v.f.BranchHead(ctx, branch)
}

func (v View) BranchContains(ctx context.Context, branch, other string) (bool, error) {
	return v.f.BranchContains(ctx, branch, other)
}

func (v View) Commit(ctx context.Context, sha string) (forge.Commit, error) {
	return v.f.Commit(ctx, sha)
}

// Run reads an Actions run as it is now.
func (v View) Run(ctx context.Context, id int64) (forge.Run, error) { return v.f.Run(ctx, id) }

// ActiveRuns lists the active runs of a workflow file as they are now.
func (v View) ActiveRuns(ctx context.Context, workflow string) ([]forge.Run, error) {
	return v.f.ActiveRuns(ctx, workflow)
}

// CommitRuns, RunJobs and JobLog read a commit's runs, their jobs and a job's log as they are now.
func (v View) CommitRuns(ctx context.Context, sha string) ([]forge.Run, error) {
	return v.f.CommitRuns(ctx, sha)
}

func (v View) RunJobs(ctx context.Context, runID int64) ([]forge.Job, error) {
	return v.f.RunJobs(ctx, runID)
}

func (v View) JobLog(ctx context.Context, jobID int64) (string, error) {
	return v.f.JobLog(ctx, jobID)
}

// Writes, and what would hand out a write credential: refused, without calling the forge.

// GitCredentials is refused: no forge token reaches a replay's checkout or agent (NFR-1).
func (v View) GitCredentials(context.Context) (string, string, error) {
	return "", "", readOnly("git credentials")
}

func (v View) CanPushWorkflows(context.Context) (bool, error) {
	return false, readOnly("can push workflows")
}

func (v View) CreateIssue(context.Context, string, string, []string) (forge.Issue, error) {
	return forge.Issue{}, readOnly("create issue")
}

func (v View) EditIssueBody(context.Context, int64, string) error { return readOnly("edit issue body") }

func (v View) CloseIssue(context.Context, int64) error { return readOnly("close issue") }

func (v View) AddBlockedBy(context.Context, int64, int64) error { return readOnly("add blocked by") }

func (v View) Comment(context.Context, int64, string) (forge.Comment, error) {
	return forge.Comment{}, readOnly("comment")
}

func (v View) EditComment(context.Context, int64, string) error { return readOnly("edit comment") }

func (v View) DeleteComment(context.Context, int64) error { return readOnly("delete comment") }

func (v View) EnsureLabel(context.Context, forge.LabelSpec) (forge.Label, error) {
	return forge.Label{}, readOnly("ensure label")
}

func (v View) AddIssueLabels(context.Context, int64, []string) error {
	return readOnly("add issue labels")
}

func (v View) RemoveIssueLabel(context.Context, int64, string) error {
	return readOnly("remove issue label")
}

func (v View) CreatePullRequest(context.Context, forge.PullRequest) (forge.PullRequest, error) {
	return forge.PullRequest{}, readOnly("create pull request")
}

func (v View) MarkPullRequestReady(context.Context, int64) error {
	return readOnly("mark pull request ready")
}

func (v View) MarkPullRequestDraft(context.Context, int64) error {
	return readOnly("mark pull request draft")
}

func (v View) EditPullRequestBody(context.Context, int64, string) error {
	return readOnly("edit pull request body")
}

func (v View) ClosePullRequest(context.Context, int64) error { return readOnly("close pull request") }

func (v View) CreateReview(context.Context, int64, string, string) error {
	return readOnly("create review")
}

func (v View) ReplyInThread(context.Context, int64, int64, string) (forge.LineComment, error) {
	return forge.LineComment{}, readOnly("reply in thread")
}

func (v View) EditLineComment(context.Context, int64, string) error {
	return readOnly("edit line comment")
}

func (v View) DeleteLineComment(context.Context, int64) error {
	return readOnly("delete line comment")
}

func (v View) CreatePart(context.Context, int64, string, string, []string) (forge.Issue, error) {
	return forge.Issue{}, readOnly("create part")
}

func (v View) CreateBranch(context.Context, string, string, string, map[string]string) error {
	return readOnly("create branch")
}

func (v View) CommitToBranch(context.Context, string, string, map[string]string, []string) (bool, error) {
	return false, readOnly("commit to branch")
}

// keep is the items of xs that ok keeps, in their order.
func keep[T any](xs []T, ok func(T) bool) []T {
	var out []T
	for _, x := range xs {
		if ok(x) {
			out = append(out, x)
		}
	}
	return out
}
