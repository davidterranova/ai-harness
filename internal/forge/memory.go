package forge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

var _ Forge = (*Memory)(nil)

// Memory is an in-memory Forge for tests. Like Gitea, each label carries its own exclusive flag,
// which EnsureLabel sets from the exclusive scopes; an issue keeps at most one exclusive label per
// scope, and sits in at most one column of a board.
type Memory struct {
	mu        sync.Mutex
	nextID    int64
	exclusive []string            // the exclusive scopes
	issues    map[int64]*memIssue // by number
	labels    map[string]Label    // by name
	boards    []*memBoard
	Comments  map[int64][]string // by issue number
	// Authors maps a comment index to its author, per issue; comments added through Comment are
	// written by Bot.
	Authors     map[int64][]string
	Bot         string
	Permissions map[string]string
	// PermissionErr, when set, is returned by every Permission call (a bot without admin rights).
	PermissionErr error
	// NoWorkflowPush makes CanPushWorkflows report false, and WorkflowPushErr makes it fail, as a
	// GitHub installation without the Workflows permission, or one that cannot be read, would.
	NoWorkflowPush  bool
	WorkflowPushErr error
	Events          map[int64][]LabelEvent // by issue number
	// Actor is who the label changes made through the Forge methods are attributed to; empty means
	// Bot. A test sets it to a person to simulate a change made by hand.
	Actor   string
	Pulls   []PullRequest
	Reviews map[int64][]Review // by pull request number
	// Lines holds the line comments of each pull request, oldest first. Their ids come from a
	// sequence of their own, like GitHub's.
	Lines map[int64][]LineComment
	// ThreadReplies makes the forge one whose threads take replies, as GitHub's do; Gitea's, and so
	// by default this one's, do not (CanReplyInThread).
	ThreadReplies bool
	// ReplyErr, when set, is returned by ReplyInThread (a refused write).
	ReplyErr error
	// NoDrafts makes the forge one whose plan has no drafts, as a private GitHub repository on the
	// Free plan: CreatePullRequest with Draft and MarkPullRequestDraft fail with ErrUnsupported.
	NoDrafts bool
	lineID   int64
	clock    time.Time
	blockers map[int64][]int64 // issue number -> numbers of the issues that block it
	parents  map[int64]int64   // part number -> the ticket it was split from
	// elsewhere holds, by issue number, the blockers that are not issues of this repository.
	elsewhere map[int64]Blockers
	// NoBoards makes the forge one without boards, as GitHub is to the harness for now (G7).
	NoBoards bool
	// Files holds the repository's files, by branch then path. A branch exists when it has an entry
	// here, and the default branch always does.
	Files map[string]map[string]string
	// Attached holds the content of the attachments, by URL under MemoryAttachments.
	Attached map[string][]byte
	// Commits holds the message of each commit that CreateBranch and CommitToBranch made, by branch.
	Commits map[string][]string
	// commits holds commits by hash: those made through the port or MergeBranch, and the tips they
	// were made on.
	commits map[string]memCommit
	// MergeRefused, when set, is the message every MergePullRequest is refused with, as a branch
	// protection would.
	MergeRefused string
	// holds records, for each branch, how many commits of other branches its history holds: a branch
	// holds its base when it is created, and what MergeBranch merges into it. A branch made with
	// SetFile holds nothing.
	holds map[string]map[string]int
	// synced holds, for each branch, the files of each branch it took in last (when it was created
	// from it, or when MergeBranch merged it): the merge base PullRequestMergeState compares with.
	synced map[string]map[string]map[string]string
	// mergeStates holds what SetMergeState set, by pull request number.
	mergeStates map[int64]MergeState
	// MergeErr, when set, is returned by MergeWithCommit for a pull request it would merge: a
	// *MergeRefusedError for a refusal, any other error for a passing failure.
	MergeErr error
	// BranchErr, when set, is returned by CreateBranch and CommitToBranch (a refused push).
	BranchErr error
	// commented holds when each comment was last written, by issue number and comment index. A
	// comment a test appended to Comments directly has no time, and CommentsSince never returns it.
	commented map[int64][]time.Time
	// created holds when each comment was created, in UTC, the same way; a comment a test appended
	// directly has a zero creation time.
	created map[int64][]time.Time
	// runs holds the Actions runs SetRun seeded, by id.
	runs map[int64]Run
	// tags holds the committer date of each tag's commit that SetTag seeded, by tag name. TagsErr,
	// when set, is returned by every Tags and TagCommitDate call.
	tags    map[string]time.Time
	TagsErr error
	// PullFiles, when it has an entry for a pull request, is what ListPullRequestFiles returns for it
	// (a test sets Complete false to mark it incomplete); without one, the listing is derived from the
	// branches. PullFilesErr, when set, is returned by every ListPullRequestFiles call.
	PullFiles    map[int64]ChangedFiles
	PullFilesErr error
	// PullFilesReads counts the ListPullRequestFiles calls, by pull request number.
	PullFilesReads map[int64]int
	// MergeStateReads counts the PullRequestMergeState calls, by pull request number.
	MergeStateReads map[int64]int
	// jobs and jobLogs hold what SetJobs and SetJobLog seeded, by run and by job id.
	jobs    map[int64][]Job
	jobLogs map[int64]string
	// RerunAsked lists the runs of the RerunRun calls, in order, whatever their result. RerunErrs, when it
	// has an entry for a run, is what RerunRun returns for it.
	RerunAsked []int64
	RerunErrs  map[int64]error
}

// SetRun seeds an Actions run; a run that was not seeded is ErrNotFound.
func (m *Memory) SetRun(r Run) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.runs == nil {
		m.runs = map[int64]Run{}
	}
	m.runs[r.ID] = r
}

// Run returns a seeded Actions run, or ErrNotFound.
func (m *Memory) Run(_ context.Context, id int64) (Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[id]
	if !ok {
		return Run{}, ErrNotFound
	}
	return r, nil
}

// ActiveRuns returns the seeded runs of a workflow file that are queued or in progress.
func (m *Memory) ActiveRuns(_ context.Context, workflow string) ([]Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return ListActiveRuns(workflow, []string{RunQueued}, func(string, int) ([]Run, bool, error) {
		return slices.Collect(maps.Values(m.runs)), true, nil
	})
}

// SetJobs seeds the jobs of a run, which RunJobs returns in this order.
func (m *Memory) SetJobs(runID int64, jobs []Job) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.jobs == nil {
		m.jobs = map[int64][]Job{}
	}
	m.jobs[runID] = slices.Clone(jobs)
}

// SetJobLog seeds the log of a job; a job whose log was not seeded is ErrNotFound.
func (m *Memory) SetJobLog(jobID int64, log string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.jobLogs == nil {
		m.jobLogs = map[int64]string{}
	}
	m.jobLogs[jobID] = log
}

// CommitRuns returns the seeded runs whose Commit is sha, newest (highest id) first.
func (m *Memory) CommitRuns(_ context.Context, sha string) ([]Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var runs []Run
	for _, r := range m.runs {
		if sha != "" && r.Commit == sha {
			runs = append(runs, r)
		}
	}
	SortRunsNewestFirst(runs)
	return runs, nil
}

// RunJobs returns the jobs SetJobs seeded for a run: none for a run SetRun seeded without jobs, and
// ErrNotFound for a run neither seeded.
func (m *Memory) RunJobs(_ context.Context, runID int64) ([]Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	jobs, ok := m.jobs[runID]
	if _, run := m.runs[runID]; !ok && !run {
		return nil, ErrNotFound
	}
	return slices.Clone(jobs), nil
}

// RerunRun queues a completed run again, with its jobs, under the same id. A run that has not ended is refused.
func (m *Memory) RerunRun(_ context.Context, runID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.RerunAsked = append(m.RerunAsked, runID)
	if err := m.RerunErrs[runID]; err != nil {
		return err
	}
	r, ok := m.runs[runID]
	switch {
	case !ok:
		return fmt.Errorf("rerun run %d: %w", runID, ErrNotFound)
	case !r.Ended():
		return fmt.Errorf("rerun run %d: %w", runID, &RerunRefusedError{Reason: "the run has not ended"})
	}
	r.Status, r.Conclusion = RunQueued, ""
	m.runs[runID] = r
	jobs := make([]Job, 0, len(m.jobs[runID]))
	for _, j := range m.jobs[runID] {
		jobs = append(jobs, Job{ID: j.ID, RunID: j.RunID, Name: j.Name, Status: RunQueued, URL: j.URL})
	}
	if len(jobs) > 0 {
		m.jobs[runID] = jobs
	}
	return nil
}

// JobLog returns the log SetJobLog seeded, cut to its last JobLogLimit bytes, or ErrNotFound.
func (m *Memory) JobLog(_ context.Context, jobID int64) (string, error) {
	m.mu.Lock()
	log, ok := m.jobLogs[jobID]
	m.mu.Unlock()
	if !ok {
		return "", ErrNotFound
	}
	return ReadTail(strings.NewReader(log), JobLogLimit)
}

// now is a strictly increasing clock, so events made one after the other in a test are ordered.
func (m *Memory) now() time.Time {
	if m.clock.IsZero() {
		m.clock = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	}
	m.clock = m.clock.Add(time.Second)
	return m.clock
}

type memIssue struct {
	Issue
	updated time.Time
}

// newMemIssue is the issue, opened now by the real clock, as setOpen closes it.
func newMemIssue(is Issue) *memIssue {
	now := time.Now()
	is.Open, is.OpenedAt = true, now.UTC()
	return &memIssue{Issue: is, updated: now}
}

// setOpen opens or closes the issue now. Closing a closed issue keeps its closing date, and opening
// one clears it. The caller holds the forge's lock.
func (is *memIssue) setOpen(open bool) {
	now := time.Now()
	switch {
	case open:
		is.ClosedAt = time.Time{}
	case is.Open:
		is.ClosedAt = now.UTC()
	}
	is.Open, is.updated = open, now
}

type memBoard struct {
	Board
	cards map[int64]string // issue number -> column id
}

// NewMemory returns an empty forge whose labels in the given scopes are exclusive once ensured.
func NewMemory(exclusive []string) *Memory {
	return &Memory{
		nextID: 100, exclusive: exclusive, issues: map[int64]*memIssue{}, labels: map[string]Label{},
		Comments: map[int64][]string{}, Authors: map[int64][]string{}, Bot: "ai-bot", Permissions: map[string]string{},
		Events: map[int64][]LabelEvent{}, Reviews: map[int64][]Review{}, Files: map[string]map[string]string{},
		Lines:   map[int64][]LineComment{},
		Commits: map[string][]string{}, commits: map[string]memCommit{}, holds: map[string]map[string]int{}, synced: map[string]map[string]map[string]string{},
		blockers: map[int64][]int64{}, elsewhere: map[int64]Blockers{}, parents: map[int64]int64{}, commented: map[int64][]time.Time{},
		created: map[int64][]time.Time{},
	}
}

func (m *Memory) id() int64 { m.nextID++; return m.nextID }

// actor is who a label change is attributed to. The caller holds m.mu.
func (m *Memory) actor() string {
	if m.Actor != "" {
		return m.Actor
	}
	return m.Bot
}

// AddIssue creates an issue with the given labels (created on the fly, not exclusive unless they
// already exist as such) and returns it.
func (m *Memory) AddIssue(number int64, open bool, labels ...string) Issue {
	m.mu.Lock()
	defer m.mu.Unlock()
	is := newMemIssue(Issue{Number: number, Title: fmt.Sprintf("issue %d", number)})
	is.setOpen(open)
	for _, name := range labels {
		if _, ok := m.labels[name]; !ok {
			m.labels[name] = Label{Name: name}
		}
		is.Labels = append(is.Labels, name)
		m.Events[number] = append(m.Events[number], LabelEvent{ID: m.id(), Label: name, Added: true, CreatedAt: m.now()})
	}
	m.issues[number] = is
	return is.Issue
}

// SetOpen opens or closes an issue.
func (m *Memory) SetOpen(number int64, open bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.issues[number].setOpen(open)
}

// SetOpened sets when an issue was created, as for an issue made before the test started; the zero time
// is a platform that gives no date.
func (m *Memory) SetOpened(number int64, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.issues[number].OpenedAt = at.UTC()
}

// SetClosed closes an issue as of the given time, which its last update may follow.
func (m *Memory) SetClosed(number int64, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	is := m.issues[number]
	is.setOpen(false)
	is.ClosedAt = at.UTC()
}

// Card returns the board title and column title holding an issue, or empty strings.
func (m *Memory) Card(number int64) (board, column string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, b := range m.boards {
		if col, ok := b.cards[number]; ok {
			for _, c := range b.Columns {
				if c.ID == col {
					return b.Title, c.Title
				}
			}
		}
	}
	return "", ""
}

func (m *Memory) GetIssue(_ context.Context, number int64) (Issue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	is, ok := m.issues[number]
	if !ok {
		return Issue{}, fmt.Errorf("issue %d: %w", number, ErrNotFound)
	}
	out := is.Issue
	out.Labels = append([]string(nil), is.Labels...)
	return out, nil
}

// ListIssues, like Gitea's, never returns pull requests.
func (m *Memory) ListIssues(_ context.Context, f ListFilter) ([]Issue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Issue
	for _, is := range m.issues {
		if is.IsPull || is.Open != f.Open || (!f.Since.IsZero() && is.updated.Before(f.Since)) ||
			(f.Label != "" && !is.HasLabel(f.Label)) {
			continue
		}
		c := is.Issue
		c.Labels = append([]string(nil), is.Labels...)
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out, nil
}

// SetTitle renames an issue.
func (m *Memory) SetTitle(number int64, title string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if is, ok := m.issues[number]; ok {
		is.Title = title
	}
}

// CreateIssue numbers the issue after the highest issue or pull request, as Gitea numbers both in
// one sequence. An unknown label fails the call before anything is created.
func (m *Memory) CreateIssue(_ context.Context, title, body string, labels []string) (Issue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, name := range labels {
		if _, ok := m.labels[name]; !ok {
			return Issue{}, fmt.Errorf("label %q: %w", name, ErrNotFound)
		}
	}
	var number int64
	for n := range m.issues {
		number = max(number, n)
	}
	for _, pr := range m.Pulls {
		number = max(number, pr.Number)
	}
	number++
	is := newMemIssue(Issue{Number: number, Title: title, Body: body})
	m.issues[number] = is
	if err := m.addLabels(is, labels); err != nil {
		return Issue{}, err
	}
	out := is.Issue
	out.Labels = append([]string(nil), is.Labels...)
	return out, nil
}

func (m *Memory) EditIssueBody(_ context.Context, number int64, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	is, ok := m.issues[number]
	if !ok {
		return fmt.Errorf("issue %d: %w", number, ErrNotFound)
	}
	is.Body = body
	is.updated = time.Now()
	return nil
}

func (m *Memory) CloseIssue(_ context.Context, number int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	is, ok := m.issues[number]
	if !ok {
		return fmt.Errorf("issue %d: %w", number, ErrNotFound)
	}
	for _, b := range m.blockers[number] {
		if m.issues[b].Open {
			return fmt.Errorf("close issue %d: blocked by #%d: %w", number, b, ErrBlocked)
		}
	}
	for _, b := range m.elsewhere[number] {
		if b.Open {
			return fmt.Errorf("close issue %d: blocked by %s: %w", number, b, ErrBlocked)
		}
	}
	is.setOpen(false)
	// Closing the issue of a pull request closes the pull request, as on Gitea and GitHub.
	for i := range m.Pulls {
		if m.Pulls[i].Number == number && !m.Pulls[i].Merged {
			m.Pulls[i].Open = false
		}
	}
	return nil
}

// AddBlockedBy records that blocker blocks the issue; a second call for the same pair changes nothing.
func (m *Memory) AddBlockedBy(_ context.Context, number, blocker int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, n := range []int64{number, blocker} {
		if _, ok := m.issues[n]; !ok {
			return fmt.Errorf("issue %d: %w", n, ErrNotFound)
		}
	}
	if number == blocker {
		return fmt.Errorf("issue %d cannot block itself", number)
	}
	for _, b := range m.blockers[number] {
		if b == blocker {
			return nil
		}
	}
	m.blockers[number] = append(m.blockers[number], blocker)
	return nil
}

// RemoveBlockedBy removes a dependency, as a person does on the platform.
func (m *Memory) RemoveBlockedBy(number, blocker int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.blockers[number] = slices.DeleteFunc(m.blockers[number], func(b int64) bool { return b == blocker })
}

// SetBlockedElsewhere seeds the blockers of an issue that are not issues of this repository, in place of
// those seeded before: people add and close them outside it.
func (m *Memory) SetBlockedElsewhere(number int64, blockers ...Blocker) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.elsewhere[number] = slices.Clone(blockers)
}

// DeleteIssue removes an issue, and keeps the dependencies that name it: a blocker can disappear
// between the listing of the dependencies and its read.
func (m *Memory) DeleteIssue(number int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.issues, number)
}

func (m *Memory) ListBlockedBy(_ context.Context, number int64) (Blockers, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.issues[number]; !ok {
		return nil, fmt.Errorf("issue %d: %w", number, ErrNotFound)
	}
	out := slices.Clone(m.elsewhere[number])
	for _, b := range m.blockers[number] {
		is, ok := m.issues[b]
		out = append(out, Blocker{Number: b, Open: ok && is.Open})
	}
	out.Sort()
	return out, nil
}

func (m *Memory) AddIssueLabels(_ context.Context, number int64, labels []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	is, ok := m.issues[number]
	if !ok {
		return fmt.Errorf("issue %d: %w", number, ErrNotFound)
	}
	return m.addLabels(is, labels)
}

// addLabels adds labels to an issue, dropping the other exclusive labels of their scope. The
// caller holds m.mu.
func (m *Memory) addLabels(is *memIssue, labels []string) error {
	number := is.Number
	for _, name := range labels {
		if _, ok := m.labels[name]; !ok {
			return fmt.Errorf("label %q: %w", name, ErrNotFound)
		}
	}
	for _, name := range labels {
		l := m.labels[name]
		if is.HasLabel(l.Name) {
			continue
		}
		if l.Exclusive {
			kept := is.Labels[:0]
			for _, name := range is.Labels {
				if !m.labels[name].Exclusive || Scope(name) != Scope(l.Name) {
					kept = append(kept, name)
				} else {
					m.Events[number] = append(m.Events[number], LabelEvent{ID: m.id(), Label: name, Actor: m.actor(), CreatedAt: m.now()})
				}
			}
			is.Labels = kept
		}
		is.Labels = append(is.Labels, l.Name)
		m.Events[number] = append(m.Events[number], LabelEvent{ID: m.id(), Label: l.Name, Added: true, Actor: m.actor(), CreatedAt: m.now()})
	}
	is.updated = time.Now()
	return nil
}

func (m *Memory) RemoveIssueLabel(_ context.Context, number int64, label string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	is, ok := m.issues[number]
	if !ok {
		return fmt.Errorf("issue %d: %w", number, ErrNotFound)
	}
	l, ok := m.labels[label]
	if !ok {
		return fmt.Errorf("label %q: %w", label, ErrNotFound)
	}
	kept := is.Labels[:0]
	for _, name := range is.Labels {
		if name != l.Name {
			kept = append(kept, name)
		}
	}
	if len(kept) != len(is.Labels) {
		m.Events[number] = append(m.Events[number], LabelEvent{ID: m.id(), Label: l.Name, Actor: m.actor(), CreatedAt: m.now()})
	}
	is.Labels = kept
	return nil
}

func (m *Memory) LabelEvents(_ context.Context, number int64) ([]LabelEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]LabelEvent(nil), m.Events[number]...), nil
}

func (m *Memory) DefaultBranch(context.Context) (string, error) { return "main", nil }

// SetFile writes a file on a branch.
func (m *Memory) SetFile(branch, path, content string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Files[branch] == nil {
		m.Files[branch] = map[string]string{}
	}
	m.Files[branch][path] = content
}

// MemoryAttachments is where the in-memory forge's attachments live.
const MemoryAttachments = "https://forge.test/attachments/"

var memoryAttachment = regexp.MustCompile(`(` + regexp.QuoteMeta(MemoryAttachments) + `[\w.-]+)`)

func (m *Memory) FindAttachments(text string) []Attachment {
	return FindLinked(text, memoryAttachment, func(link string) string { return link })
}

func (m *Memory) ReadAttachment(_ context.Context, url string, limit int64) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if memoryAttachment.FindString(url) != url {
		return nil, fmt.Errorf("%q is not an attachment", url)
	}
	data, ok := m.Attached[url]
	switch {
	case !ok:
		return nil, fmt.Errorf("attachment %s: %w", url, ErrNotFound)
	case int64(len(data)) > limit:
		return nil, fmt.Errorf("attachment %s: %w", url, ErrTooLarge)
	}
	return data, nil
}

func (m *Memory) FileContent(_ context.Context, ref, path string) (string, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	files := m.Files[ref]
	if !m.hasBranch(ref) {
		c, _ := m.commitAt(ref)
		files = c.files
	}
	content, ok := files[path]
	if !ok {
		return "", "", fmt.Errorf("%s on %s: %w", path, ref, ErrNotFound)
	}
	return content, BlobSHA(content), nil
}

func (m *Memory) WorkflowFiles(_ context.Context, branch string) ([]WorkflowFile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasBranch(branch) {
		return nil, fmt.Errorf("workflow files of %s: %w", branch, ErrNotFound)
	}
	paths := slices.Sorted(maps.Keys(m.Files[branch]))
	rule := WorkflowDirsOf(m.Kind())
	for _, dir := range rule.Paths {
		dir += "/"
		if !slices.ContainsFunc(paths, func(p string) bool { return strings.HasPrefix(p, dir) }) {
			continue
		}
		var out []WorkflowFile
		for _, p := range paths {
			if name, ok := strings.CutPrefix(p, dir); ok && IsWorkflowFile(name) && (rule.Subdirs || !strings.Contains(name, "/")) {
				out = append(out, WorkflowFile{Name: name, Content: m.Files[branch][p]})
			}
		}
		return out, nil
	}
	return nil, nil
}

// SetTag creates a tag, or moves it, on a commit made at the given time.
func (m *Memory) SetTag(name string, committed time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tags == nil {
		m.tags = map[string]time.Time{}
	}
	m.tags[name] = committed
}

func (m *Memory) Tags(context.Context) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.TagsErr != nil {
		return nil, m.TagsErr
	}
	names := make([]string, 0, len(m.tags))
	for name := range m.tags {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

func (m *Memory) TagCommitDate(_ context.Context, name string) (time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.TagsErr != nil {
		return time.Time{}, m.TagsErr
	}
	at, ok := m.tags[name]
	if !ok {
		return time.Time{}, fmt.Errorf("tag %s: %w", name, ErrNotFound)
	}
	return at.UTC(), nil
}

// memoryTrunk is the default branch of the in-memory forge.
const memoryTrunk = "main"

// hasBranch reports whether a branch exists. The caller holds m.mu.
func (m *Memory) hasBranch(branch string) bool {
	return branch == memoryTrunk || m.Files[branch] != nil
}

// RemoveBranch deletes a branch, as a person would on the platform.
func (m *Memory) RemoveBranch(branch string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.Files, branch)
	delete(m.Commits, branch)
	delete(m.holds, branch)
}

func (m *Memory) BranchHead(_ context.Context, branch string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasBranch(branch) {
		return "", fmt.Errorf("branch %s: %w", branch, ErrNotFound)
	}
	return m.head(branch), nil
}

// head is the commit a branch points at: a full 40-digit hash, as a platform gives it, that changes
// with each commit on the branch. The caller holds m.mu.
func (m *Memory) head(branch string) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s@%d", branch, len(m.Commits[branch])))
	return hex.EncodeToString(sum[:20])
}

func (m *Memory) BranchContains(_ context.Context, branch, other string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasBranch(branch) {
		return false, fmt.Errorf("branch %s: %w", branch, ErrNotFound)
	}
	index := len(m.Commits[other])
	if !m.hasBranch(other) {
		c, ok := m.commitAt(other)
		if !ok {
			return false, fmt.Errorf("branch or commit %s: %w", other, ErrNotFound)
		}
		other, index = c.branch, c.index
	}
	if branch == other {
		return index <= len(m.Commits[branch]), nil
	}
	n, ok := m.holds[branch][other]
	return ok && n >= index, nil
}

// MergeBranch merges other into branch, as a push of a merge would: branch gets a merge commit and
// holds the tip of other, and what other holds.
func (m *Memory) MergeBranch(branch, other string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hold(branch, other)
	files := maps.Clone(m.Files[branch])
	if files == nil {
		files = map[string]string{}
	}
	m.addCommit(branch, "Merge "+other, files, m.keepTip(branch), m.keepTip(other))
}

// hold records that branch holds the tip of other, and what other holds. The caller holds m.mu.
func (m *Memory) hold(branch, other string) {
	if m.holds[branch] == nil {
		m.holds[branch] = map[string]int{}
	}
	for b, n := range m.holds[other] {
		m.holds[branch][b] = max(m.holds[branch][b], n)
	}
	m.holds[branch][other] = len(m.Commits[other])
	if m.synced[branch] == nil {
		m.synced[branch] = map[string]map[string]string{}
	}
	m.synced[branch][other] = maps.Clone(m.Files[other])
}

func (m *Memory) CreateBranch(_ context.Context, base, branch, message string, files map[string]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case m.BranchErr != nil:
		return m.BranchErr
	case len(files) == 0:
		return fmt.Errorf("create branch %s: no file to commit", branch)
	case !m.hasBranch(base):
		return fmt.Errorf("branch %s: %w", base, ErrNotFound)
	case m.hasBranch(branch):
		return fmt.Errorf("branch %s: %w", branch, ErrExists)
	}
	tree := maps.Clone(m.Files[base])
	if tree == nil {
		tree = map[string]string{}
	}
	maps.Copy(tree, files)
	m.hold(branch, base)
	m.addCommit(branch, message, tree, m.keepTip(base))
	return nil
}

func (m *Memory) CommitToBranch(_ context.Context, branch, message string, write map[string]string, remove []string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.BranchErr != nil {
		return false, m.BranchErr
	}
	if !m.hasBranch(branch) {
		return false, fmt.Errorf("branch %s: %w", branch, ErrNotFound)
	}
	files := maps.Clone(m.Files[branch])
	if files == nil {
		files = map[string]string{}
	}
	changed := false
	for path, content := range write {
		if have, ok := files[path]; !ok || have != content {
			files[path] = content
			changed = true
		}
	}
	for _, path := range remove {
		if _, ok := files[path]; ok {
			delete(files, path)
			changed = true
		}
	}
	if changed {
		m.addCommit(branch, message, files, m.keepTip(branch))
	}
	return changed, nil
}

func (m *Memory) ClosePullRequest(_ context.Context, number int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.Pulls {
		if m.Pulls[i].Number != number {
			continue
		}
		m.Pulls[i].Open = false
		if is, ok := m.issues[number]; ok {
			is.setOpen(false)
		}
		return nil
	}
	return fmt.Errorf("pull request #%d: %w", number, ErrNotFound)
}

func (m *Memory) FindPullRequest(_ context.Context, head string) (PullRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, pr := range m.Pulls {
		if pr.Head == head && pr.Open && !pr.Fork {
			return pr, nil
		}
	}
	return PullRequest{}, fmt.Errorf("pull request from %s: %w", head, ErrNotFound)
}

func (m *Memory) FindClosedPullRequest(_ context.Context, head string) (PullRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.Pulls) - 1; i >= 0; i-- { // numbers grow along the slice
		if pr := m.Pulls[i]; pr.Head == head && !pr.Open && !pr.Merged && !pr.Fork {
			return pr, nil
		}
	}
	return PullRequest{}, fmt.Errorf("closed pull request from %s: %w", head, ErrNotFound)
}

func (m *Memory) CreatePullRequest(_ context.Context, pr PullRequest) (PullRequest, error) {
	m.mu.Lock()
	noDrafts := m.NoDrafts
	m.mu.Unlock()
	if pr.Draft && noDrafts {
		return PullRequest{}, fmt.Errorf("open a draft pull request from %s: %w", pr.Head, ErrUnsupported)
	}
	pr.Fork, pr.HeadRepo = false, "" // a pull request created through the port is from the repository
	return m.addPull(pr), nil
}

// AddForkPullRequest adds an open pull request, and its issue, whose head branch is in the repository
// headRepo, "" for a fork the platform no longer returns.
func (m *Memory) AddForkPullRequest(pr PullRequest, headRepo string) PullRequest {
	pr.Fork, pr.HeadRepo = true, headRepo
	return m.addPull(pr)
}

func (m *Memory) addPull(pr PullRequest) PullRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	pr.Number = int64(900 + len(m.Pulls))
	pr.Open = true
	if pr.Author == "" {
		pr.Author = m.Bot
	}
	pr.URL = fmt.Sprintf("https://git/pulls/%d", pr.Number)
	m.Pulls = append(m.Pulls, pr)
	// A pull request is also an issue with the same number, as in Gitea.
	m.issues[pr.Number] = newMemIssue(Issue{Number: pr.Number, Title: pr.Title, Body: pr.Body, IsPull: true})
	return pr
}

func (m *Memory) MarkPullRequestReady(_ context.Context, number int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.Pulls {
		if m.Pulls[i].Number != number {
			continue
		}
		if !m.Pulls[i].Open {
			return fmt.Errorf("pull request #%d is not open", number)
		}
		m.Pulls[i].Draft = false
		return nil
	}
	return fmt.Errorf("pull request #%d: %w", number, ErrNotFound)
}

func (m *Memory) MarkPullRequestDraft(_ context.Context, number int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.Pulls {
		if m.Pulls[i].Number != number {
			continue
		}
		if !m.Pulls[i].Open {
			return fmt.Errorf("pull request #%d is not open", number)
		}
		if m.Pulls[i].Draft {
			return nil
		}
		if m.NoDrafts {
			return fmt.Errorf("make pull request #%d a draft: %w", number, ErrUnsupported)
		}
		m.Pulls[i].Draft = true
		return nil
	}
	return fmt.Errorf("pull request #%d: %w", number, ErrNotFound)
}

func (m *Memory) EditPullRequestBody(_ context.Context, number int64, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.Pulls {
		if m.Pulls[i].Number != number {
			continue
		}
		m.Pulls[i].Body = body
		if is, ok := m.issues[number]; ok { // the pull request's issue, as in Gitea
			is.Body = body
			is.updated = time.Now()
		}
		return nil
	}
	return fmt.Errorf("pull request #%d: %w", number, ErrNotFound)
}

// ListPullRequestFiles returns PullFiles' entry for the pull request when there is one. Otherwise it
// compares the head's files with the base's: a file removed from the base whose content an added file
// has is a rename. The listing is complete, sorted by path.
func (m *Memory) ListPullRequestFiles(_ context.Context, number int64) (ChangedFiles, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.PullFilesReads == nil {
		m.PullFilesReads = map[int64]int{}
	}
	m.PullFilesReads[number]++
	if m.PullFilesErr != nil {
		return ChangedFiles{}, m.PullFilesErr
	}
	i := slices.IndexFunc(m.Pulls, func(p PullRequest) bool { return p.Number == number })
	if i < 0 {
		return ChangedFiles{}, fmt.Errorf("files of pull request #%d: %w", number, ErrNotFound)
	}
	if c, ok := m.PullFiles[number]; ok {
		c.Files = slices.Clone(c.Files)
		return c, nil
	}
	return diffFiles(m.Files[m.Pulls[i].Base], m.Files[m.Pulls[i].Head]), nil
}

// SetMergeState sets what PullRequestMergeState returns for a pull request, in place of the state
// derived from its branches.
func (m *Memory) SetMergeState(number int64, s MergeState) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.mergeStates == nil {
		m.mergeStates = map[int64]MergeState{}
	}
	m.mergeStates[number] = s
}

// PullRequestMergeState returns what SetMergeState set for the pull request. Otherwise it derives the
// state from the branches: unknown when either branch is missing here; clean when the head holds the
// base's tip; unknown when the head never took the base in; else a conflict when a file changed both
// in the base and in the head since the head last took the base in, and differently, and clean when
// none did.
func (m *Memory) PullRequestMergeState(_ context.Context, number int64) (MergeState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.MergeStateReads == nil {
		m.MergeStateReads = map[int64]int{}
	}
	m.MergeStateReads[number]++
	i := slices.IndexFunc(m.Pulls, func(p PullRequest) bool { return p.Number == number })
	if i < 0 {
		return MergeUnknown, fmt.Errorf("merge state of pull request #%d: %w", number, ErrNotFound)
	}
	return m.mergeState(m.Pulls[i]), nil
}

// mergeState is what PullRequestMergeState returns for a pull request. The caller holds m.mu.
func (m *Memory) mergeState(pr PullRequest) MergeState {
	if s, ok := m.mergeStates[pr.Number]; ok {
		return s
	}
	head, base := pr.Head, pr.Base
	mergeBase, ok := m.synced[head][base]
	switch {
	case pr.Fork || !m.hasBranch(head) || !m.hasBranch(base):
		return MergeUnknown
	case m.holds[head][base] >= len(m.Commits[base]):
		return MergeClean
	case !ok:
		return MergeUnknown
	}
	if conflicts(mergeBase, m.Files[base], m.Files[head]) {
		return MergeConflict
	}
	return MergeClean
}

// MergeWithCommit merges what the head changed since it last took the base in, as a merge commit on
// the base. It refuses a closed pull request and a draft, and returns MergeErr when it is set.
func (m *Memory) MergeWithCommit(_ context.Context, number int64, head string) error {
	if err := CheckMergeHead(number, head); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.Pulls, func(p PullRequest) bool { return p.Number == number })
	if i < 0 {
		return fmt.Errorf("merge pull request #%d: %w", number, ErrNotFound)
	}
	pr := &m.Pulls[i]
	answer := MergeAnswer{Merged: pr.Merged, Head: m.head(pr.Head), State: m.mergeState(*pr)}
	switch {
	case answer.Merged || answer.Head != head || answer.State != MergeClean:
		return answer.Err(number, head)
	case !pr.Open:
		answer.Reason = "the pull request is closed"
		return answer.Err(number, head)
	case pr.Draft:
		answer.Reason = "the pull request is a draft"
		return answer.Err(number, head)
	case m.MergeErr != nil:
		return fmt.Errorf("merge pull request #%d: %w", number, m.MergeErr)
	}
	m.mergePull(pr)
	return nil
}

// conflicts tells whether a file changed from the merge base both in base and in head, and differently.
func conflicts(mergeBase, base, head map[string]string) bool {
	paths := map[string]bool{}
	for _, files := range []map[string]string{mergeBase, base, head} {
		for p := range files {
			paths[p] = true
		}
	}
	for p := range paths {
		was, wasOK := mergeBase[p]
		b, bOK := base[p]
		h, hOK := head[p]
		baseChanged := bOK != wasOK || b != was
		headChanged := hOK != wasOK || h != was
		if baseChanged && headChanged && (bOK != hOK || b != h) {
			return true
		}
	}
	return false
}

// diffFiles lists what changes from base to head, pairing each removed file with an added one of the
// same content, if any, as a rename.
func diffFiles(base, head map[string]string) ChangedFiles {
	var added, removed []string
	var out []ChangedFile
	for _, p := range slices.Sorted(maps.Keys(head)) {
		old, ok := base[p]
		switch {
		case !ok:
			added = append(added, p)
		case old != head[p]:
			out = append(out, ChangedFile{Path: p})
		}
	}
	for _, p := range slices.Sorted(maps.Keys(base)) {
		if _, ok := head[p]; !ok {
			removed = append(removed, p)
		}
	}
	for _, p := range removed {
		if j := slices.IndexFunc(added, func(a string) bool { return head[a] == base[p] }); j >= 0 {
			out = append(out, ChangedFile{Path: added[j], PreviousPath: p})
			added = slices.Delete(added, j, j+1)
			continue
		}
		out = append(out, ChangedFile{Path: p})
	}
	for _, p := range added {
		out = append(out, ChangedFile{Path: p})
	}
	slices.SortFunc(out, func(a, b ChangedFile) int { return strings.Compare(a.Path, b.Path) })
	return ChangedFiles{Files: out, Complete: true}
}

func (m *Memory) ListPullRequests(context.Context) ([]PullRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []PullRequest
	for _, pr := range m.Pulls {
		if pr.Open {
			out = append(out, pr)
		}
	}
	return out, nil
}

// ListMergedPullRequests returns the pull requests marked Merged, in the order they were added.
func (m *Memory) ListMergedPullRequests(context.Context) ([]PullRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []PullRequest
	for _, pr := range m.Pulls {
		if pr.Merged && !pr.Open {
			out = append(out, pr)
		}
	}
	return out, nil
}

func (m *Memory) ListReviews(_ context.Context, number int64) ([]Review, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Review(nil), m.Reviews[number]...), nil
}

// CreateReview refuses, as Gitea does, a review other than a comment on the bot's own pull request.
func (m *Memory) CreateReview(_ context.Context, number int64, state, body string) error {
	m.mu.Lock()
	for _, pr := range m.Pulls {
		if pr.Number == number && pr.Author == m.Bot && state != ReviewComment {
			m.mu.Unlock()
			return fmt.Errorf("review #%d: HTTP 422: reject your own pull is not allowed", number)
		}
	}
	m.mu.Unlock()
	m.AddReview(number, m.Bot, state, body)
	return nil
}

// AddReview submits a review as the given author, on the head of the pull request's branch; a pull
// request or a branch the forge does not hold gives the review no commit.
func (m *Memory) AddReview(number int64, author, state, body string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	commit := ""
	for _, pr := range m.Pulls {
		if pr.Number == number && m.hasBranch(pr.Head) {
			commit = m.head(pr.Head)
		}
	}
	id := m.id()
	m.Reviews[number] = append(m.Reviews[number], Review{ID: id, Author: author, State: state, Body: body, SubmittedAt: m.now(),
		URL: fmt.Sprintf("https://git/pulls/%d#pullrequestreview-%d", number, id), Commit: commit})
}

// DismissReview dismisses a review, as a person does on the platform: ListReviews leaves it out from
// then on.
func (m *Memory) DismissReview(number, id int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Reviews[number] = slices.DeleteFunc(m.Reviews[number], func(r Review) bool { return r.ID == id })
}

// AddLineComment adds a line comment to a pull request. A zero ID takes the next one of the line
// comments' sequence, and a zero ThreadID makes it start its own thread.
func (m *Memory) AddLineComment(number int64, c LineComment) LineComment {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.addLine(number, c)
}

// addLine is AddLineComment for a caller that holds m.mu.
func (m *Memory) addLine(number int64, c LineComment) LineComment {
	if c.ID == 0 {
		m.lineID++
		c.ID = m.lineID
	}
	if c.ThreadID == 0 {
		c.ThreadID = c.ID
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = m.now()
	}
	m.Lines[number] = append(m.Lines[number], c)
	return c
}

func (m *Memory) ListLineComments(_ context.Context, number int64) ([]LineComment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]LineComment(nil), m.Lines[number]...), nil
}

func (m *Memory) CanReplyInThread() bool { return m.ThreadReplies }

// ReplyInThread adds a reply by the bot, on the file and line of the thread's first comment.
func (m *Memory) ReplyInThread(_ context.Context, number, threadID int64, body string) (LineComment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.ThreadReplies {
		return LineComment{}, fmt.Errorf("reply in a thread: %w", ErrUnsupported)
	}
	if m.ReplyErr != nil {
		return LineComment{}, m.ReplyErr
	}
	for _, c := range m.Lines[number] {
		if c.ID == threadID {
			return m.addLine(number, LineComment{Author: m.Bot, Body: body, Path: c.Path, Line: c.Line, StartLine: c.StartLine, DiffHunk: c.DiffHunk, ThreadID: threadID}), nil
		}
	}
	return LineComment{}, fmt.Errorf("thread %d of #%d: %w", threadID, number, ErrNotFound)
}

// lineRef finds a line comment by id. The caller holds m.mu.
func (m *Memory) lineRef(id int64) (number int64, index int, err error) {
	for number, cs := range m.Lines {
		for i, c := range cs {
			if c.ID == id {
				return number, i, nil
			}
		}
	}
	return 0, 0, fmt.Errorf("line comment %d: %w", id, ErrNotFound)
}

func (m *Memory) EditLineComment(_ context.Context, id int64, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	number, i, err := m.lineRef(id)
	if err != nil {
		return err
	}
	m.Lines[number][i].Body = body
	return nil
}

func (m *Memory) DeleteLineComment(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	number, i, err := m.lineRef(id)
	if err != nil {
		return err
	}
	m.Lines[number] = slices.Delete(m.Lines[number], i, i+1)
	return nil
}

func (m *Memory) Comment(_ context.Context, number int64, body string) (Comment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.addComment(number, m.Bot, body), nil
}

// addComment appends a comment and records that it was created and written now. The caller holds
// m.mu.
func (m *Memory) addComment(number int64, author, body string) Comment {
	m.Comments[number] = append(m.Comments[number], body)
	m.Authors[number] = append(m.Authors[number], author)
	i := len(m.Comments[number]) - 1
	m.touchComment(number, i)
	stamp(m.created, number, i, m.commented[number][i].UTC())
	return m.comment(number, i)
}

// comment returns the comment at an index of an issue's comments. The caller holds m.mu.
func (m *Memory) comment(number int64, index int) Comment {
	c := Comment{ID: number*1000 + int64(index) + 1, Author: m.Authors[number][index], Body: m.Comments[number][index], Number: number}
	if index < len(m.created[number]) {
		c.CreatedAt = m.created[number][index]
	}
	return c
}

// commentRef finds a comment by the id ListComments gives it.
func (m *Memory) commentRef(id int64) (number int64, index int, err error) {
	number, index = id/1000, int(id%1000)-1
	if index < 0 || index >= len(m.Comments[number]) {
		return 0, 0, fmt.Errorf("comment %d: %w", id, ErrNotFound)
	}
	return number, index, nil
}

func (m *Memory) EditComment(_ context.Context, id int64, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	number, i, err := m.commentRef(id)
	if err != nil {
		return err
	}
	m.Comments[number][i] = body
	m.touchComment(number, i)
	return nil
}

// DeleteComment blanks the comment and its author, keeping the other comments' ids stable.
func (m *Memory) DeleteComment(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	number, i, err := m.commentRef(id)
	if err != nil {
		return err
	}
	m.Comments[number][i], m.Authors[number][i] = "", ""
	return nil
}

// AddComment adds a comment written by a given author.
func (m *Memory) AddComment(number int64, author, body string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.addComment(number, author, body)
}

// SetCreated sets when the comment at an index of an issue's comments was created, as for a comment
// made before the test started; when it was last written stays as it was.
func (m *Memory) SetCreated(number int64, index int, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	stamp(m.created, number, index, at.UTC())
}

// touchComment records that a comment was written now. Comment times use the real clock, like a
// platform's, so CommentsSince answers for times a caller takes from time.Now. The caller holds m.mu.
func (m *Memory) touchComment(number int64, index int) {
	stamp(m.commented, number, index, time.Now())
}

// stamp sets the time of the comment at an index of an issue's comments, filling the times of
// earlier comments without one with zeros.
func stamp(times map[int64][]time.Time, number int64, index int, at time.Time) {
	ts := times[number]
	for len(ts) <= index {
		ts = append(ts, time.Time{})
	}
	ts[index] = at
	times[number] = ts
}

// CommentsSince returns the comments of every issue written or edited at or after since, by issue
// number and then oldest first.
func (m *Memory) CommentsSince(_ context.Context, since time.Time) ([]Comment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	numbers := make([]int64, 0, len(m.Comments))
	for n := range m.Comments {
		numbers = append(numbers, n)
	}
	sort.Slice(numbers, func(i, j int) bool { return numbers[i] < numbers[j] })
	var out []Comment
	for _, n := range numbers {
		for i := range m.Comments[n] {
			if i >= len(m.commented[n]) || m.commented[n][i].IsZero() || m.commented[n][i].Before(since) || m.Authors[n][i] == "" {
				continue
			}
			out = append(out, m.comment(n, i))
		}
	}
	return out, nil
}

func (m *Memory) ListComments(_ context.Context, number int64) ([]Comment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.issues[number]; !ok {
		return nil, fmt.Errorf("issue %d: %w", number, ErrNotFound)
	}
	out := make([]Comment, 0, len(m.Comments[number]))
	for i := range m.Comments[number] {
		if m.Authors[number][i] == "" { // deleted
			continue
		}
		out = append(out, m.comment(number, i))
	}
	return out, nil
}

func (m *Memory) Permission(_ context.Context, user string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.PermissionErr != nil {
		return "", m.PermissionErr
	}
	if p, ok := m.Permissions[user]; ok {
		return p, nil
	}
	return PermissionNone, nil
}

func (m *Memory) CanPushWorkflows(context.Context) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.WorkflowPushErr != nil {
		return false, m.WorkflowPushErr
	}
	return !m.NoWorkflowPush, nil
}

func (m *Memory) ListLabels(context.Context) ([]Label, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Label, 0, len(m.labels))
	for _, l := range m.labels {
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// EnsureLabel creates the label or updates its description, and makes it exclusive when its scope
// is. The colour is set at creation only. Like Gitea, it never makes a label non-exclusive.
func (m *Memory) EnsureLabel(_ context.Context, spec LabelSpec) (Label, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if spec.Name == "" {
		return Label{}, fmt.Errorf("ensure label: no name")
	}
	l, ok := m.labels[spec.Name]
	if !ok {
		l = Label{Name: spec.Name, Color: spec.Color}
	}
	if spec.Description != "" {
		l.Description = spec.Description
	}
	if InScopes(m.exclusive, spec.Name) {
		l.Exclusive = true
	}
	m.labels[spec.Name] = l
	return l, nil
}

func (m *Memory) ListBoards(context.Context) ([]Board, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Board, 0, len(m.boards))
	for _, b := range m.boards {
		c := b.Board
		c.Columns = append([]Column(nil), b.Columns...)
		out = append(out, c)
	}
	return out, nil
}

func (m *Memory) CreateBoard(_ context.Context, title string) (Board, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := &memBoard{Board: Board{ID: fmt.Sprintf("board-%d", m.id()), Title: title}, cards: map[int64]string{}}
	m.boards = append(m.boards, b)
	return b.Board, nil
}

func (m *Memory) board(id string) (*memBoard, error) {
	for _, b := range m.boards {
		if b.ID == id {
			return b, nil
		}
	}
	return nil, fmt.Errorf("board %s: %w", id, ErrNotFound)
}

func (m *Memory) CreateColumn(_ context.Context, boardID, title string) (Column, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := m.board(boardID)
	if err != nil {
		return Column{}, err
	}
	c := Column{ID: fmt.Sprintf("column-%d", m.id()), Title: title}
	b.Columns = append(b.Columns, c)
	return c, nil
}

// MoveColumns, like Gitea, wants every column of the board, each once.
func (m *Memory) MoveColumns(_ context.Context, boardID string, columnIDs []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := m.board(boardID)
	if err != nil {
		return err
	}
	byID := map[string]Column{}
	for _, c := range b.Columns {
		byID[c.ID] = c
	}
	if len(columnIDs) != len(b.Columns) {
		return fmt.Errorf("move columns of board %s: %d ids for %d columns", boardID, len(columnIDs), len(b.Columns))
	}
	ordered := make([]Column, 0, len(columnIDs))
	for _, id := range columnIDs {
		c, ok := byID[id]
		if !ok {
			return fmt.Errorf("column %s of board %s: %w", id, boardID, ErrNotFound)
		}
		delete(byID, id)
		ordered = append(ordered, c)
	}
	b.Columns = ordered
	return nil
}

func (m *Memory) ColumnIssues(_ context.Context, boardID, columnID string) ([]int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := m.board(boardID)
	if err != nil {
		return nil, err
	}
	var out []int64
	for number, col := range b.cards {
		if col == columnID {
			out = append(out, number)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out, nil
}

func (m *Memory) AddToColumn(_ context.Context, boardID, columnID string, number int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := m.board(boardID)
	if err != nil {
		return err
	}
	if _, ok := m.issues[number]; !ok {
		return fmt.Errorf("issue %d: %w", number, ErrNotFound)
	}
	b.cards[number] = columnID
	return nil
}

func (m *Memory) MoveIssue(_ context.Context, boardID string, number int64, columnID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := m.board(boardID)
	if err != nil {
		return err
	}
	if _, ok := b.cards[number]; !ok {
		return fmt.Errorf("issue %d on board %s: %w", number, boardID, ErrNotFound)
	}
	b.cards[number] = columnID
	return nil
}

func (m *Memory) RemoveFromColumn(_ context.Context, boardID, _ string, number int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := m.board(boardID)
	if err != nil {
		return err
	}
	delete(b.cards, number)
	return nil
}

// The memory forge stands in for the Gitea repository o/r at https://git, as the tests assume.

func (m *Memory) Kind() string                    { return KindGitea }
func (m *Memory) Repo() string                    { return "o/r" }
func (m *Memory) RunURL(runID string) string      { return "https://git/o/r/actions/runs/" + runID }
func (m *Memory) CommitEmail(login string) string { return login + "@noreply.git" }
func (m *Memory) CIDir() string                   { return ".gitea" }

// Login is Bot, the account the memory forge acts as.
func (m *Memory) Login(context.Context) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.Bot, nil
}

// Boards is the memory forge itself, unless NoBoards is set.
func (m *Memory) Boards() (Boards, bool) {
	if m.NoBoards {
		return nil, false
	}
	return m, true
}

// AddLabelsByHand adds labels to an issue as who, the way a person does in a platform UI that does
// not keep scopes exclusive (GitHub's): no other label is dropped. The labels must exist.
func (m *Memory) AddLabelsByHand(number int64, who string, labels ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	is, ok := m.issues[number]
	if !ok {
		return fmt.Errorf("issue %d: %w", number, ErrNotFound)
	}
	for _, name := range labels {
		if _, ok := m.labels[name]; !ok {
			return fmt.Errorf("label %q: %w", name, ErrNotFound)
		}
		if is.HasLabel(name) {
			continue
		}
		is.Labels = append(is.Labels, name)
		m.Events[number] = append(m.Events[number], LabelEvent{ID: m.id(), Label: name, Added: true, Actor: who, CreatedAt: m.now()})
	}
	is.updated = time.Now()
	return nil
}

// CreatePart creates the issue and records it as a part of parent; the link is kept natively, the way
// GitHub's sub-issues are, not in the body.
func (m *Memory) CreatePart(ctx context.Context, parent int64, title, body string, labels []string) (Issue, error) {
	m.mu.Lock()
	_, ok := m.issues[parent]
	m.mu.Unlock()
	if !ok {
		return Issue{}, fmt.Errorf("parent #%d: %w", parent, ErrNotFound)
	}
	is, err := m.CreateIssue(ctx, title, body, labels)
	if err != nil {
		return Issue{}, err
	}
	m.LinkPart(is.Number, parent)
	return is, nil
}

// LinkPart records an existing issue as a part of parent, or as no part with a parent of 0, as a test's
// setup.
func (m *Memory) LinkPart(child, parent int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if parent == 0 {
		delete(m.parents, child)
		return
	}
	m.parents[child] = parent
}

// ListParts returns the parts of a ticket by number, which is the order they were created in.
func (m *Memory) ListParts(_ context.Context, parent int64) ([]Issue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Issue
	for child, p := range m.parents {
		if is, ok := m.issues[child]; ok && p == parent {
			c := is.Issue
			c.Labels = append([]string(nil), is.Labels...)
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out, nil
}

func (m *Memory) PartOf(_ context.Context, child int64) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.parents[child]
	if _, exists := m.issues[child]; !ok || !exists {
		return 0, fmt.Errorf("issue #%d is no part: %w", child, ErrNotFound)
	}
	return p, nil
}

// GitCredentials are Bot and a fixed token: the memory forge has no git remote.
func (m *Memory) GitCredentials(context.Context) (string, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.Bot, "memory-token", nil
}
