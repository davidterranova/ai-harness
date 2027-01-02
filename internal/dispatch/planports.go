package dispatch

import (
	"context"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

// The guard of a Plan names each method of the ports it stands for, with no embedded interface: a method
// added to a port fails the build here until someone says whether it reads (planRead) or writes (refuse).

// planForge passes the reads on to the platform and refuses the writes.
type planForge struct {
	p *Plan
	f Forge
}

var _ Forge = planForge{}

// The reads.

func (g planForge) GetIssue(ctx context.Context, number int64) (forge.Issue, error) {
	return planRead(g.p, func() (forge.Issue, error) { return g.f.GetIssue(ctx, number) })
}

func (g planForge) ListIssues(ctx context.Context, f forge.ListFilter) ([]forge.Issue, error) {
	return planRead(g.p, func() ([]forge.Issue, error) { return g.f.ListIssues(ctx, f) })
}

func (g planForge) ListBlockedBy(ctx context.Context, number int64) (forge.Blockers, error) {
	return planRead(g.p, func() (forge.Blockers, error) { return g.f.ListBlockedBy(ctx, number) })
}

func (g planForge) ListComments(ctx context.Context, number int64) ([]forge.Comment, error) {
	return planRead(g.p, func() ([]forge.Comment, error) { return g.f.ListComments(ctx, number) })
}

func (g planForge) CommentsSince(ctx context.Context, since time.Time) ([]forge.Comment, error) {
	return planRead(g.p, func() ([]forge.Comment, error) { return g.f.CommentsSince(ctx, since) })
}

func (g planForge) ListLabels(ctx context.Context) ([]forge.Label, error) {
	return planRead(g.p, func() ([]forge.Label, error) { return g.f.ListLabels(ctx) })
}

func (g planForge) LabelEvents(ctx context.Context, number int64) ([]forge.LabelEvent, error) {
	return planRead(g.p, func() ([]forge.LabelEvent, error) { return g.f.LabelEvents(ctx, number) })
}

func (g planForge) DefaultBranch(ctx context.Context) (string, error) {
	return planRead(g.p, func() (string, error) { return g.f.DefaultBranch(ctx) })
}

func (g planForge) FindPullRequest(ctx context.Context, head string) (forge.PullRequest, error) {
	return planRead(g.p, func() (forge.PullRequest, error) { return g.f.FindPullRequest(ctx, head) })
}

func (g planForge) FindClosedPullRequest(ctx context.Context, head string) (forge.PullRequest, error) {
	return planRead(g.p, func() (forge.PullRequest, error) { return g.f.FindClosedPullRequest(ctx, head) })
}

func (g planForge) ListPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	return planRead(g.p, func() ([]forge.PullRequest, error) { return g.f.ListPullRequests(ctx) })
}

func (g planForge) ListMergedPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	return planRead(g.p, func() ([]forge.PullRequest, error) { return g.f.ListMergedPullRequests(ctx) })
}

func (g planForge) ListPullRequestFiles(ctx context.Context, number int64) (forge.ChangedFiles, error) {
	return planRead(g.p, func() (forge.ChangedFiles, error) { return g.f.ListPullRequestFiles(ctx, number) })
}

func (g planForge) PullRequestMergeState(ctx context.Context, number int64) (forge.MergeState, error) {
	return planRead(g.p, func() (forge.MergeState, error) { return g.f.PullRequestMergeState(ctx, number) })
}

func (g planForge) ListReviews(ctx context.Context, number int64) ([]forge.Review, error) {
	return planRead(g.p, func() ([]forge.Review, error) { return g.f.ListReviews(ctx, number) })
}

func (g planForge) ListLineComments(ctx context.Context, number int64) ([]forge.LineComment, error) {
	return planRead(g.p, func() ([]forge.LineComment, error) { return g.f.ListLineComments(ctx, number) })
}

// CanReplyInThread asks the platform nothing.
func (g planForge) CanReplyInThread() bool { return g.f.CanReplyInThread() }

func (g planForge) Login(ctx context.Context) (string, error) {
	return planRead(g.p, func() (string, error) { return g.f.Login(ctx) })
}

func (g planForge) Permission(ctx context.Context, user string) (string, error) {
	return planRead(g.p, func() (string, error) { return g.f.Permission(ctx, user) })
}

func (g planForge) CanPushWorkflows(ctx context.Context) (bool, error) {
	return planRead(g.p, func() (bool, error) { return g.f.CanPushWorkflows(ctx) })
}

func (g planForge) ListParts(ctx context.Context, parent int64) ([]forge.Issue, error) {
	return planRead(g.p, func() ([]forge.Issue, error) { return g.f.ListParts(ctx, parent) })
}

func (g planForge) PartOf(ctx context.Context, child int64) (int64, error) {
	return planRead(g.p, func() (int64, error) { return g.f.PartOf(ctx, child) })
}

func (g planForge) FileContent(ctx context.Context, ref, path string) (content, sha string, err error) {
	content, err = planRead(g.p, func() (c string, err error) {
		c, sha, err = g.f.FileContent(ctx, ref, path)
		return c, err
	})
	return content, sha, err
}

func (g planForge) Tags(ctx context.Context) ([]string, error) {
	return planRead(g.p, func() ([]string, error) { return g.f.Tags(ctx) })
}

func (g planForge) TagCommitDate(ctx context.Context, name string) (time.Time, error) {
	return planRead(g.p, func() (time.Time, error) { return g.f.TagCommitDate(ctx, name) })
}

// FindAttachments asks the platform nothing.
func (g planForge) FindAttachments(text string) []forge.Attachment { return g.f.FindAttachments(text) }

func (g planForge) ReadAttachment(ctx context.Context, url string, limit int64) ([]byte, error) {
	return planRead(g.p, func() ([]byte, error) { return g.f.ReadAttachment(ctx, url, limit) })
}

func (g planForge) BranchHead(ctx context.Context, branch string) (string, error) {
	return planRead(g.p, func() (string, error) { return g.f.BranchHead(ctx, branch) })
}

func (g planForge) BranchContains(ctx context.Context, branch, other string) (bool, error) {
	return planRead(g.p, func() (bool, error) { return g.f.BranchContains(ctx, branch, other) })
}

func (g planForge) Commit(ctx context.Context, sha string) (forge.Commit, error) {
	return planRead(g.p, func() (forge.Commit, error) { return g.f.Commit(ctx, sha) })
}

func (g planForge) Run(ctx context.Context, id int64) (forge.Run, error) {
	return planRead(g.p, func() (forge.Run, error) { return g.f.Run(ctx, id) })
}

func (g planForge) ActiveRuns(ctx context.Context, workflow string) ([]forge.Run, error) {
	return planRead(g.p, func() ([]forge.Run, error) { return g.f.ActiveRuns(ctx, workflow) })
}

func (g planForge) WorkflowFiles(ctx context.Context, branch string) ([]forge.WorkflowFile, error) {
	return planRead(g.p, func() ([]forge.WorkflowFile, error) { return g.f.WorkflowFiles(ctx, branch) })
}

func (g planForge) CommitRuns(ctx context.Context, sha string) ([]forge.Run, error) {
	return planRead(g.p, func() ([]forge.Run, error) { return g.f.CommitRuns(ctx, sha) })
}

func (g planForge) RunJobs(ctx context.Context, runID int64) ([]forge.Job, error) {
	return planRead(g.p, func() ([]forge.Job, error) { return g.f.RunJobs(ctx, runID) })
}

func (g planForge) JobLog(ctx context.Context, jobID int64) (string, error) {
	return planRead(g.p, func() (string, error) { return g.f.JobLog(ctx, jobID) })
}

// The writes.

func (g planForge) CreateIssue(context.Context, string, string, []string) (forge.Issue, error) {
	return planRefuse[forge.Issue](g.p, "CreateIssue")
}

func (g planForge) EditIssueBody(context.Context, int64, string) error {
	return g.p.refuse("EditIssueBody")
}

func (g planForge) CloseIssue(context.Context, int64) error { return g.p.refuse("CloseIssue") }

func (g planForge) AddBlockedBy(context.Context, int64, int64) error {
	return g.p.refuse("AddBlockedBy")
}

func (g planForge) CreatePart(context.Context, int64, string, string, []string) (forge.Issue, error) {
	return planRefuse[forge.Issue](g.p, "CreatePart")
}

func (g planForge) Comment(context.Context, int64, string) (forge.Comment, error) {
	return planRefuse[forge.Comment](g.p, "Comment")
}

func (g planForge) EditComment(context.Context, int64, string) error {
	return g.p.refuse("EditComment")
}

func (g planForge) DeleteComment(context.Context, int64) error { return g.p.refuse("DeleteComment") }

func (g planForge) ReplyInThread(context.Context, int64, int64, string) (forge.LineComment, error) {
	return planRefuse[forge.LineComment](g.p, "ReplyInThread")
}

func (g planForge) EditLineComment(context.Context, int64, string) error {
	return g.p.refuse("EditLineComment")
}

func (g planForge) DeleteLineComment(context.Context, int64) error {
	return g.p.refuse("DeleteLineComment")
}

func (g planForge) EnsureLabel(context.Context, forge.LabelSpec) (forge.Label, error) {
	return planRefuse[forge.Label](g.p, "EnsureLabel")
}

func (g planForge) AddIssueLabels(context.Context, int64, []string) error {
	return g.p.refuse("AddIssueLabels")
}

func (g planForge) RemoveIssueLabel(context.Context, int64, string) error {
	return g.p.refuse("RemoveIssueLabel")
}

func (g planForge) CreatePullRequest(context.Context, forge.PullRequest) (forge.PullRequest, error) {
	return planRefuse[forge.PullRequest](g.p, "CreatePullRequest")
}

func (g planForge) MarkPullRequestReady(context.Context, int64) error {
	return g.p.refuse("MarkPullRequestReady")
}

func (g planForge) MarkPullRequestDraft(context.Context, int64) error {
	return g.p.refuse("MarkPullRequestDraft")
}

func (g planForge) EditPullRequestBody(context.Context, int64, string) error {
	return g.p.refuse("EditPullRequestBody")
}

func (g planForge) ClosePullRequest(context.Context, int64) error {
	return g.p.refuse("ClosePullRequest")
}

func (g planForge) CreateReview(context.Context, int64, string, string) error {
	return g.p.refuse("CreateReview")
}

func (g planForge) CreateBranch(context.Context, string, string, string, map[string]string) error {
	return g.p.refuse("CreateBranch")
}

func (g planForge) CommitToBranch(context.Context, string, string, map[string]string, []string) (bool, error) {
	return planRefuse[bool](g.p, "CommitToBranch")
}

// GitCredentials are for a working copy, so asking for them is refused like its use.
func (g planForge) GitCredentials(context.Context) (user, token string, err error) {
	return "", "", g.p.refuse("GitCredentials")
}

// planWork refuses every use of a working copy: only a real one could tell what a trial merge gives or
// what an approval covers, so a step that needs it counts as due.
type planWork struct{ p *Plan }

var _ Workspace = planWork{}

func (w planWork) PrepareBranch(context.Context, string, string) (bool, error) {
	return planRefuse[bool](w.p, "working copy: PrepareBranch")
}

func (w planWork) MergeBase(context.Context, string, string) (gitops.MergeResult, error) {
	return planRefuse[gitops.MergeResult](w.p, "working copy: MergeBase")
}

func (w planWork) MergeBaseAs(context.Context, string, string, string) (gitops.MergeResult, error) {
	return planRefuse[gitops.MergeResult](w.p, "working copy: MergeBaseAs")
}

func (w planWork) MergeRemote(context.Context, string) (gitops.MergeResult, error) {
	return planRefuse[gitops.MergeResult](w.p, "working copy: MergeRemote")
}

func (w planWork) ContinueMerge(context.Context, string, gitops.KeptMerge, gitops.MergeResult) (gitops.MergeResult, string, error) {
	m, err := planRefuse[gitops.MergeResult](w.p, "working copy: ContinueMerge")
	return m, "", err
}

func (w planWork) WorkTree(context.Context) (string, error) {
	return planRefuse[string](w.p, "working copy: WorkTree")
}

// WithMarkers has no error to return: the use is only recorded.
func (w planWork) WithMarkers([]string) []string {
	_ = w.p.refuse("working copy: WithMarkers")
	return nil
}

func (w planWork) Changed(context.Context) ([]string, error) {
	return planRefuse[[]string](w.p, "working copy: Changed")
}

func (w planWork) Edited(context.Context) ([]string, error) {
	return planRefuse[[]string](w.p, "working copy: Edited")
}

func (w planWork) Restore(context.Context, []string) error {
	return w.p.refuse("working copy: Restore")
}

func (w planWork) Patch(context.Context, []string) (string, error) {
	return planRefuse[string](w.p, "working copy: Patch")
}

func (w planWork) Discard(context.Context) error { return w.p.refuse("working copy: Discard") }

func (w planWork) Commit(context.Context, string) (string, error) {
	return planRefuse[string](w.p, "working copy: Commit")
}

func (w planWork) Push(context.Context, string) error { return w.p.refuse("working copy: Push") }

func (w planWork) ApplyCI(context.Context, string, string, []gitops.PathBlob, []string) (string, error) {
	return planRefuse[string](w.p, "working copy: ApplyCI")
}

func (w planWork) Diffstat(context.Context) (string, error) {
	return planRefuse[string](w.p, "working copy: Diffstat")
}

func (w planWork) HeadCommit(context.Context) (string, error) {
	return planRefuse[string](w.p, "working copy: HeadCommit")
}

func (w planWork) Ancestry(context.Context, string, string, string) (gitops.Ancestry, error) {
	return planRefuse[gitops.Ancestry](w.p, "working copy: Ancestry")
}

func (w planWork) EarlierCommits(context.Context, string, string, string) ([]string, error) {
	return planRefuse[[]string](w.p, "working copy: EarlierCommits")
}

func (w planWork) FileAtHead(context.Context, string) (gitops.HeadFile, error) {
	return planRefuse[gitops.HeadFile](w.p, "working copy: FileAtHead")
}

func (w planWork) FetchBase(context.Context, string, string) (string, bool, error) {
	tip, err := planRefuse[string](w.p, "working copy: FetchBase")
	return tip, false, err
}

func (w planWork) Point(context.Context, string) (gitops.Point, error) {
	return planRefuse[gitops.Point](w.p, "working copy: Point")
}

func (w planWork) ReturnTo(context.Context, gitops.Point) error {
	return w.p.refuse("working copy: ReturnTo")
}

func (w planWork) BringBase(context.Context, gitops.Point, string) (gitops.MergeResult, error) {
	return planRefuse[gitops.MergeResult](w.p, "working copy: BringBase")
}

func (w planWork) SettleMerge(context.Context, string, string) error {
	return w.p.refuse("working copy: SettleMerge")
}

func (w planWork) WithoutMerges(context.Context, []gitops.BaseMerge, string) ([]string, error) {
	return planRefuse[[]string](w.p, "working copy: WithoutMerges")
}

func (w planWork) ChangedBetween(context.Context, string, string) ([]string, error) {
	return planRefuse[[]string](w.p, "working copy: ChangedBetween")
}

func (w planWork) CommitAlways(context.Context, string) (string, error) {
	return planRefuse[string](w.p, "working copy: CommitAlways")
}
