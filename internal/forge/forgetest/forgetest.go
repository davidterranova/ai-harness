// Package forgetest is the conformance suite of the forge port: the contract the harness relies on,
// checked against an adapter. Every adapter runs it: the in-memory one in CI, the platform ones
// against a scratch repository when asked (Inc 9, G6).
//
// The suite only adds to the repository it is given, and names everything it creates uniquely, so
// a live scratch repository can be reused between runs.
package forgetest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// The suite's labels live in these scopes. A fixture builds its adapter with them among the
// exclusive scopes, next to the harness's own if it likes.
const (
	ScopeA = "forgetest"
	ScopeB = "forgetest-other"
)

// BranchFileContent is the content of the file Fixture.Branch commits.
const BranchFileContent = "Written by the forge conformance suite.\n"

// BranchFile is the path of the file Fixture.Branch commits on the branch name.
func BranchFile(name string) string { return "forgetest/" + name + ".txt" }

// Scopes are the exclusive scopes the suite needs.
var Scopes = []string{ScopeA, ScopeB}

// Fixture is the repository a check runs against.
type Fixture struct {
	// Forge must keep Scopes exclusive.
	Forge forge.Forge
	// Login is the account the Forge acts as: its comments and label changes are attributed to it,
	// and it may write to the repository.
	Login string
	// Branch creates a branch with a commit that the default branch lacks, so that a pull request
	// can be opened from it: the commit adds BranchFile(name) with BranchFileContent. Nil skips the
	// checks that open a pull request or read a file.
	Branch func(t *testing.T, name string)
	// LineComment adds a line comment, as the harness account, on a line of the file a Branch commit
	// added to a pull request: how a platform creates one is its own (a review on Gitea, a pull
	// request comment on GitHub), and the port has no call for it. Nil skips the line comments check.
	LineComment func(t *testing.T, pull int64, path string, line int, body string)
	// Reopen opens a closed issue again, as a person does on the platform: the port has no call for
	// it. Nil skips the opening and closing dates of a reopened issue.
	Reopen func(t *testing.T, number int64)
	// Admin is the same repository with the operator's administration. Nil skips the checks of
	// Admin's operations.
	Admin forge.Admin
	// Merge is Admin's MergePullRequest: apart from Admin, since the in-memory forge merges and has no
	// other administration. Nil skips the merge check.
	Merge func(ctx context.Context, number int64, head string) error
	// Writer is a user with write access to the repository, for the permission check; empty means
	// Login. A GitHub App's bot is no collaborator: it writes through its installation.
	Writer string
	// Runs lists the Actions runs of the repository to read, with what each must read as. Nil skips
	// the reads of known runs (the live suite without FORGE_IT_RUN_SUCCESS and FORGE_IT_RUN_FAILURE);
	// an unknown run is read in any case.
	Runs []forge.Run
	// Rerun is the id of a cancelled run of the repository, which the suite reruns. 0 skips the accepted
	// rerun and the refusal (the live suite without FORGE_IT_RUN_CANCELLED).
	Rerun int64
	// ForkPull is an open pull request of the repository whose head is in a fork, with the fork's
	// owner/name as HeadRepo. Nil skips the fork check (the live suite without FORGE_IT_FORK_PULL).
	ForkPull *forge.PullRequest
	// Tag is an existing tag of the repository to read, and TagDate the committer date of its commit;
	// a zero TagDate accepts any date. An empty Tag skips the read of a known tag (the live suite
	// without FORGE_IT_TAG); a missing tag is read in any case.
	Tag     string
	TagDate time.Time
}

// Run checks the adapter that setup returns against the contract. setup is called once per check.
func Run(t *testing.T, setup func(t *testing.T) Fixture) {
	checks := []struct {
		name string
		run  func(t *testing.T, f Fixture)
	}{
		{"issues", checkIssues},
		{"opening date", checkOpeningDate},
		{"closing date", checkClosingDate},
		{"label filter", checkLabelFilter},
		{"missing issue", checkMissingIssue},
		{"exclusive labels", checkExclusiveLabels},
		{"label settings", checkLabelSettings},
		{"unknown labels", checkUnknownLabels},
		{"label events", checkLabelEvents},
		{"comments", checkComments},
		{"pull request comments", checkPullRequestComments},
		{"blocked issues", checkBlocked},
		{"parts", checkParts},
		{"boards", checkBoards},
		{"pull requests", checkPullRequests},
		{"fork pull request", checkForkPullRequest},
		{"line comments", checkLineComments},
		{"draft pull requests", checkDraftPullRequests},
		{"close pull request", checkClosePullRequest},
		{"edit pull request body", checkEditPullRequestBody},
		{"pull request files", checkPullRequestFiles},
		{"pull request merge state", checkPullRequestMergeState},
		{"merge", checkMerge},
		{"merge conflict", checkMergeConflict},
		{"merge pull request", checkMergePullRequest},
		{"workflow files", checkWorkflowFiles},
		{"commits", checkCommits},
		{"branches", checkBranches},
		{"branch contains", checkBranchContains},
		{"delete branch", checkDeleteBranch},
		{"files", checkFiles},
		{"attachments", checkAttachments},
		{"tags", checkTags},
		{"access", checkAccess},
		{"platform", checkPlatform},
		{"workflow push", checkWorkflowPush},
		{"runs", checkRuns},
		{"active runs", checkActiveRuns},
		{"ci", checkCI},
		{"rerun", checkRerun},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) { c.run(t, setup(t)) })
	}
}

// LiveRuns is Fixture.Runs for a live suite: the completed runs of the scratch repository that
// FORGE_IT_RUN_SUCCESS and FORGE_IT_RUN_FAILURE name, one that succeeded and one that failed. Without
// both, it logs why and returns nil, and the suite reads only an unknown run.
func LiveRuns(t *testing.T) []forge.Run {
	t.Helper()
	var runs []forge.Run
	for _, v := range []struct{ env, conclusion string }{
		{"FORGE_IT_RUN_SUCCESS", forge.RunSuccess},
		{"FORGE_IT_RUN_FAILURE", forge.RunFailure},
	} {
		id, err := strconv.ParseInt(os.Getenv(v.env), 10, 64)
		if err != nil || id <= 0 {
			t.Logf("set FORGE_IT_RUN_SUCCESS and FORGE_IT_RUN_FAILURE to the ids of a successful and a failed completed run of the scratch repository to read them; %s is not a run id", v.env)
			return nil
		}
		runs = append(runs, forge.Run{ID: id, Status: forge.RunCompleted, Conclusion: v.conclusion})
	}
	return runs
}

// LiveRerun is Fixture.Rerun for a live suite: the cancelled run FORGE_IT_RUN_CANCELLED names. Without it, it
// logs why and returns 0, and the suite asks for the rerun of an unknown run only.
func LiveRerun(t *testing.T) int64 {
	t.Helper()
	id, err := strconv.ParseInt(os.Getenv("FORGE_IT_RUN_CANCELLED"), 10, 64)
	if err != nil || id <= 0 {
		t.Log("set FORGE_IT_RUN_CANCELLED to the id of a cancelled run of the scratch repository to rerun it")
		return 0
	}
	return id
}

// LiveForkPull is Fixture.ForkPull for a live suite: the open pull request FORGE_IT_FORK_PULL names,
// whose head is in a fork. Without it, it logs why and returns nil, and the fork check is skipped.
func LiveForkPull(t *testing.T) *forge.PullRequest {
	t.Helper()
	n, err := strconv.ParseInt(os.Getenv("FORGE_IT_FORK_PULL"), 10, 64)
	if err != nil || n <= 0 {
		t.Log("set FORGE_IT_FORK_PULL to the number of an open pull request of the scratch repository from a fork to check that it reads as one")
		return nil
	}
	return &forge.PullRequest{Number: n}
}

// LiveTag is Fixture.Tag for a live suite: the existing tag FORGE_IT_TAG names. Without it, it logs
// why and returns "", and the read of a known tag is skipped.
func LiveTag(t *testing.T) string {
	t.Helper()
	tag := os.Getenv("FORGE_IT_TAG")
	if tag == "" {
		t.Log("set FORGE_IT_TAG to the name of a tag of the scratch repository to read it and its commit's date")
	}
	return tag
}

// checkTags lists the tags and reads the date of the fixture's tag: it is listed, and its date is
// the one its commit has, in UTC. A missing tag is ErrNotFound.
func checkTags(t *testing.T, f Fixture) {
	ctx := context.Background()
	if _, err := f.Forge.TagCommitDate(ctx, "forgetest-no-such-tag-"+strconv.FormatInt(time.Now().UnixNano(), 36)); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("date of a missing tag: %v, want ErrNotFound", err)
	}
	if f.Tag == "" {
		t.Skip("no tag to read (FORGE_IT_TAG)")
	}
	tags, err := f.Forge.Tags(ctx)
	must(t, err, "list tags")
	if !slices.Contains(tags, f.Tag) {
		t.Errorf("tags %v miss %s", tags, f.Tag)
	}
	at, err := f.Forge.TagCommitDate(ctx, f.Tag)
	must(t, err, "date of tag "+f.Tag)
	switch {
	case at.IsZero():
		t.Errorf("tag %s: zero date", f.Tag)
	case at.Location() != time.UTC:
		t.Errorf("tag %s: date %s is not in UTC", f.Tag, at)
	case !f.TagDate.IsZero() && !at.Equal(f.TagDate):
		t.Errorf("tag %s: date %s, want %s", f.Tag, at, f.TagDate)
	}
}

// checkForkPullRequest reads the fixture's fork pull request in the open list: it reads as from a fork,
// and FindPullRequest never returns it for its branch name.
func checkForkPullRequest(t *testing.T, f Fixture) {
	if f.ForkPull == nil {
		t.Skip("no pull request from a fork to read (FORGE_IT_FORK_PULL)")
	}
	ctx := context.Background()
	open, err := f.Forge.ListPullRequests(ctx)
	must(t, err, "list pull requests")
	i := slices.IndexFunc(open, func(p forge.PullRequest) bool { return p.Number == f.ForkPull.Number })
	if i < 0 {
		t.Fatalf("open pull requests miss the fork's #%d", f.ForkPull.Number)
	}
	got := open[i]
	if !got.Fork {
		t.Errorf("pull request #%d from a fork does not read as one: %+v", got.Number, got)
	}
	if f.ForkPull.HeadRepo != "" && got.HeadRepo != f.ForkPull.HeadRepo {
		t.Errorf("pull request #%d: head repository %q, want %q", got.Number, got.HeadRepo, f.ForkPull.HeadRepo)
	}
	if found, err := f.Forge.FindPullRequest(ctx, got.Head); err == nil && found.Number == got.Number {
		t.Errorf("FindPullRequest(%q) returned the fork's pull request #%d", got.Head, got.Number)
	}
}

// checkRuns reads each run of the fixture, then an id no run has, which is ErrNotFound.
func checkRuns(t *testing.T, f Fixture) {
	ctx := context.Background()
	if f.Runs == nil {
		t.Log("no runs to read: only the unknown run is checked")
	}
	for _, want := range f.Runs {
		got, err := f.Forge.Run(ctx, want.ID)
		must(t, err, fmt.Sprintf("read run %d", want.ID))
		if got.ID != want.ID || got.Status != want.Status || got.Conclusion != want.Conclusion {
			t.Errorf("run %d: got %+v, want %+v", want.ID, got, want)
		}
		if got.Ended() != (want.Status == forge.RunCompleted) {
			t.Errorf("run %d: Ended() = %v with status %q", want.ID, got.Ended(), got.Status)
		}
	}
	if _, err := f.Forge.Run(ctx, 1<<52); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("read an unknown run: got %v, want ErrNotFound", err)
	}
}

// checkActiveRuns lists the active runs of the workflow of each run of the fixture: each is a queued or
// in-progress run of that workflow, listed once, and the fixture's active runs are among them. A workflow
// file that does not exist has none.
func checkActiveRuns(t *testing.T, f Fixture) {
	ctx := context.Background()
	const missing = "forgetest-missing.yaml"
	want := map[string][]int64{missing: nil} // the active runs of the fixture, by workflow
	for _, r := range f.Runs {
		run, err := f.Forge.Run(ctx, r.ID)
		must(t, err, fmt.Sprintf("read run %d", r.ID))
		ids := want[run.Workflow]
		if !run.Ended() {
			ids = append(ids, run.ID)
		}
		want[run.Workflow] = ids
	}
	for workflow, ids := range want {
		runs, err := f.Forge.ActiveRuns(ctx, workflow)
		must(t, err, "list the active runs of "+workflow)
		seen := map[int64]bool{}
		for _, r := range runs {
			if r.Workflow != workflow || r.Ended() || seen[r.ID] {
				t.Errorf("the active runs of %s hold %+v (listed before: %t)", workflow, r, seen[r.ID])
			}
			seen[r.ID] = true
		}
		for _, id := range ids {
			if !seen[id] {
				t.Errorf("the active runs of %s miss run %d: %+v", workflow, id, runs)
			}
		}
		if workflow == missing && len(runs) > 0 {
			t.Errorf("a workflow that does not exist has active runs: %+v", runs)
		}
	}
}

// checkRerun covers the rerun of a run (#822): an unknown run is ErrNotFound; a cancelled one is accepted, and
// then reads as not ended; asked again while it goes on, the platform refuses, which is no missing right.
func checkRerun(t *testing.T, f Fixture) {
	ctx := context.Background()
	if err := f.Forge.RerunRun(ctx, 1<<52); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("rerun an unknown run: got %v, want ErrNotFound", err)
	}
	if f.Rerun == 0 {
		t.Skip("no cancelled run to rerun (FORGE_IT_RUN_CANCELLED)")
	}
	must(t, f.Forge.RerunRun(ctx, f.Rerun), fmt.Sprintf("rerun run %d", f.Rerun))
	eventually(t, "the run goes on", func() bool {
		run, err := f.Forge.Run(ctx, f.Rerun)
		must(t, err, fmt.Sprintf("read run %d", f.Rerun))
		return !run.Ended()
	})
	err := f.Forge.RerunRun(ctx, f.Rerun)
	var refused *forge.RerunRefusedError
	if !errors.As(err, &refused) || errors.Is(err, forge.ErrForbidden) || errors.Is(err, forge.ErrNotFound) {
		t.Errorf("rerun a run that goes on: got %v, want a RerunRefusedError", err)
	}
}

// checkCI reads what each failed run of the fixture did (FR-11): its head commit's runs include it,
// its jobs include a failed one, that job has a failed step, and that job's log is not empty. An
// unknown run's jobs and an unknown job's log are ErrNotFound.
func checkCI(t *testing.T, f Fixture) {
	ctx := context.Background()
	failed := 0
	for _, want := range f.Runs {
		if want.Conclusion != forge.RunFailure {
			continue
		}
		failed++
		checkFailedRun(t, f.Forge, want.ID)
	}
	if failed == 0 {
		t.Log("no failed run to read (FORGE_IT_RUN_FAILURE): only the unknown run and job are checked")
	}
	if _, err := f.Forge.RunJobs(ctx, 1<<52); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("list the jobs of an unknown run: got %v, want ErrNotFound", err)
	}
	if _, err := f.Forge.JobLog(ctx, 1<<52); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("read the log of an unknown job: got %v, want ErrNotFound", err)
	}
}

// checkFailedRun does the four reads of FR-11 on one failed run.
func checkFailedRun(t *testing.T, fg forge.Forge, id int64) {
	ctx := context.Background()
	run, err := fg.Run(ctx, id)
	must(t, err, fmt.Sprintf("read run %d", id))
	if run.Commit == "" {
		t.Fatalf("run %d has no head commit: %+v", id, run)
	}
	if run.Workflow == "" || strings.ContainsAny(run.Workflow, "/@") {
		t.Errorf("run %d: workflow %q is not the base name of a workflow file", id, run.Workflow)
	}
	runs, err := fg.CommitRuns(ctx, run.Commit)
	must(t, err, fmt.Sprintf("list the runs of %s", run.Commit))
	if !slices.ContainsFunc(runs, func(r forge.Run) bool { return r.ID == id }) {
		t.Errorf("the runs of %s miss run %d: %+v", run.Commit, id, runs)
	}
	for i, r := range runs {
		if r.Commit != run.Commit {
			t.Errorf("the runs of %s hold run %d of %s", run.Commit, r.ID, r.Commit)
		}
		if i > 0 && r.ID > runs[i-1].ID {
			t.Errorf("the runs of %s are not newest first: %d after %d", run.Commit, r.ID, runs[i-1].ID)
		}
	}
	if _, err := fg.CommitRuns(ctx, strings.Repeat("0", len(run.Commit))); err != nil {
		t.Errorf("list the runs of a commit with none: %v", err)
	}

	jobs, err := fg.RunJobs(ctx, id)
	must(t, err, fmt.Sprintf("list the jobs of run %d", id))
	i := slices.IndexFunc(jobs, func(j forge.Job) bool { return j.Conclusion == forge.RunFailure })
	if i < 0 {
		t.Fatalf("run %d has no failed job: %+v", id, jobs)
	}
	job := jobs[i]
	if job.Status != forge.RunCompleted {
		t.Errorf("failed job %d: status %q, want %q", job.ID, job.Status, forge.RunCompleted)
	}
	if !slices.ContainsFunc(job.Steps, func(s forge.Step) bool { return s.Conclusion == forge.RunFailure }) {
		t.Errorf("failed job %d has no failed step: %+v", job.ID, job.Steps)
	}
	log, err := fg.JobLog(ctx, job.ID)
	must(t, err, fmt.Sprintf("read the log of job %d", job.ID))
	if strings.TrimSpace(log) == "" {
		t.Errorf("the log of failed job %d is empty", job.ID)
	}
	if len(log) > forge.JobLogLimit {
		t.Errorf("the log of job %d holds %d bytes, over forge.JobLogLimit", job.ID, len(log))
	}
}

// unique returns a name no earlier run used.
func unique(prefix string) string {
	return fmt.Sprintf("%s-%x", prefix, time.Now().UnixNano())
}

func must(t *testing.T, err error, what string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

func newIssue(t *testing.T, f Fixture, labels ...string) forge.Issue {
	t.Helper()
	is, err := f.Forge.CreateIssue(context.Background(), unique("forgetest issue"), "Created by the forge conformance suite.", labels)
	must(t, err, "create issue")
	closeAtEnd(t, f, is.Number)
	return is
}

// closeAtEnd closes an issue the suite created once the test ends, whatever its outcome: the
// scratch repository may be onboarded, and the harness adopts every open issue as a ticket.
// Errors are ignored: an issue the test closed, or one still blocked, stays as it is.
func closeAtEnd(t *testing.T, f Fixture, number int64) {
	t.Cleanup(func() { _ = f.Forge.CloseIssue(context.Background(), number) })
}

// newLabel ensures a label and returns its name. exclusive says whether its scope is one of Scopes,
// which the adapter must then report.
func newLabel(t *testing.T, f Fixture, name string, exclusive bool) string {
	t.Helper()
	l, err := f.Forge.EnsureLabel(context.Background(), forge.LabelSpec{Name: name, Color: "#888888"})
	must(t, err, "ensure label "+name)
	if l.Name != name || l.Exclusive != exclusive {
		t.Fatalf("ensure label %s: got %+v, want exclusive %v", name, l, exclusive)
	}
	return name
}

func labelsOf(t *testing.T, f Fixture, number int64) []string {
	t.Helper()
	is, err := f.Forge.GetIssue(context.Background(), number)
	must(t, err, "get issue")
	got := slices.Clone(is.Labels)
	slices.Sort(got)
	return got
}

func checkIssues(t *testing.T, f Fixture) {
	ctx := context.Background()
	created := newIssue(t, f)
	if created.Number == 0 || !created.Open || created.IsPull {
		t.Fatalf("created issue: got %+v, want a number, open, not a pull request", created)
	}
	got, err := f.Forge.GetIssue(ctx, created.Number)
	must(t, err, "get issue")
	if got.Title != created.Title || got.Body != created.Body || !got.Open {
		t.Errorf("get issue: got %+v, want %+v", got, created)
	}

	must(t, f.Forge.EditIssueBody(ctx, created.Number, "Edited body."), "edit body")
	if got, _ := f.Forge.GetIssue(ctx, created.Number); got.Body != "Edited body." {
		t.Errorf("body after edit: got %q", got.Body)
	}

	eventually(t, "an open issue is listed among the open issues only", func() bool {
		return listed(t, f, created.Number, true) && !listed(t, f, created.Number, false)
	})
	must(t, f.Forge.CloseIssue(ctx, created.Number), "close issue")
	must(t, f.Forge.CloseIssue(ctx, created.Number), "close a closed issue")
	if got, _ := f.Forge.GetIssue(ctx, created.Number); got.Open {
		t.Errorf("closed issue is still open")
	}
	eventually(t, "a closed issue is listed among the closed issues only", func() bool {
		return !listed(t, f, created.Number, true) && listed(t, f, created.Number, false)
	})
}

// checkClosingDate reads the closing date of an issue: none while it is open, a recent one in UTC once
// it is closed, in the list as in the issue, which closing it again keeps, and none once it is
// reopened.
func checkClosingDate(t *testing.T, f Fixture) {
	ctx := context.Background()
	number := newIssue(t, f).Number
	closedAt := func() time.Time {
		t.Helper()
		is, err := f.Forge.GetIssue(ctx, number)
		must(t, err, "get issue")
		return is.ClosedAt
	}
	if at := closedAt(); !at.IsZero() {
		t.Errorf("an open issue has the closing date %s", at)
	}

	must(t, f.Forge.CloseIssue(ctx, number), "close issue")
	first := closedAt()
	// An hour covers the difference between a live platform's clock and this one.
	if first.Location() != time.UTC || time.Since(first).Abs() > time.Hour {
		t.Errorf("closing date %s of an issue closed now, want a recent one in UTC", first)
	}
	must(t, f.Forge.CloseIssue(ctx, number), "close a closed issue")
	if at := closedAt(); !at.Equal(first) {
		t.Errorf("closing a closed issue moved its closing date from %s to %s", first, at)
	}
	eventually(t, "the list of closed issues gives the closing date", func() bool {
		all, err := f.Forge.ListIssues(ctx, forge.ListFilter{})
		must(t, err, "list issues")
		return slices.ContainsFunc(all, func(is forge.Issue) bool { return is.Number == number && is.ClosedAt.Equal(first) })
	})

	if f.Reopen == nil {
		t.Log("no way to reopen an issue: the closing date of a reopened one is not checked")
		return
	}
	f.Reopen(t, number)
	if at := closedAt(); !at.IsZero() {
		t.Errorf("a reopened issue has the closing date %s", at)
	}
	must(t, f.Forge.CloseIssue(ctx, number), "close a reopened issue")
	if at := closedAt(); at.Before(first) {
		t.Errorf("an issue closed again has the closing date %s, before its first one %s", at, first)
	}
}

// checkOpeningDate reads the opening date of an issue: a recent one in UTC, in the list as in the issue,
// which closing and reopening it keep.
func checkOpeningDate(t *testing.T, f Fixture) {
	ctx := context.Background()
	created := newIssue(t, f)
	openedAt := func() time.Time {
		t.Helper()
		is, err := f.Forge.GetIssue(ctx, created.Number)
		must(t, err, "get issue")
		return is.OpenedAt
	}
	first := openedAt()
	// An hour covers the difference between a live platform's clock and this one.
	if first.Location() != time.UTC || time.Since(first).Abs() > time.Hour {
		t.Errorf("opening date %s of an issue created now, want a recent one in UTC", first)
	}
	if !created.OpenedAt.Equal(first) {
		t.Errorf("the created issue has the opening date %s, want %s", created.OpenedAt, first)
	}
	inList := func(open bool) func() bool {
		return func() bool {
			all, err := f.Forge.ListIssues(ctx, forge.ListFilter{Open: open})
			must(t, err, "list issues")
			return slices.ContainsFunc(all, func(is forge.Issue) bool { return is.Number == created.Number && is.OpenedAt.Equal(first) })
		}
	}
	eventually(t, "the list of open issues gives the opening date", inList(true))

	must(t, f.Forge.CloseIssue(ctx, created.Number), "close issue")
	if at := openedAt(); !at.Equal(first) {
		t.Errorf("closing an issue moved its opening date from %s to %s", first, at)
	}
	eventually(t, "the list of closed issues gives the opening date", inList(false))

	if f.Reopen == nil {
		t.Log("no way to reopen an issue: the opening date of a reopened one is not checked")
		return
	}
	f.Reopen(t, created.Number)
	if at := openedAt(); !at.Equal(first) {
		t.Errorf("reopening an issue moved its opening date from %s to %s", first, at)
	}
}

// listLag is how long a list may trail a write (forge.Issues.ListIssues).
const listLag = 30 * time.Second

// eventually fails the check unless cond holds within listLag. It asks again every second; on a
// platform whose lists are current at once, it returns on the first try.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(listLag)
	for !cond() {
		if time.Now().After(deadline) {
			t.Errorf("not after %s: %s", listLag, what)
			return
		}
		time.Sleep(time.Second)
	}
}

func listed(t *testing.T, f Fixture, number int64, open bool) bool {
	t.Helper()
	all, err := f.Forge.ListIssues(context.Background(), forge.ListFilter{Open: open})
	must(t, err, "list issues")
	return slices.ContainsFunc(all, func(is forge.Issue) bool { return is.Number == number })
}

// checkLabelFilter pins what the usage-limit gate relies on: a list filtered by one label, whose
// name holds a "/" as ai/deferred does, returns exactly the issues of the asked state that carry it,
// and a label that does not exist lists nothing.
func checkLabelFilter(t *testing.T, f Fixture) {
	ctx := context.Background()
	run := unique("filter")
	label := newLabel(t, f, "forgetest-plain/"+run, false)
	other := newLabel(t, f, "forgetest-plain/"+run+"-other", false)
	first, second := newIssue(t, f, label), newIssue(t, f, other, label)
	newIssue(t, f, other)
	closed := newIssue(t, f, label)
	must(t, f.Forge.CloseIssue(ctx, closed.Number), "close issue")

	numbers := func(filter forge.ListFilter) []int64 {
		t.Helper()
		all, err := f.Forge.ListIssues(ctx, filter)
		must(t, err, "list issues by label")
		var out []int64
		for _, is := range all {
			if !is.HasLabel(filter.Label) {
				t.Errorf("list by %s: #%d has labels %v", filter.Label, is.Number, is.Labels)
			}
			out = append(out, is.Number)
		}
		slices.Sort(out)
		return out
	}
	want := []int64{first.Number, second.Number}
	eventually(t, "the open issues listed by label are those that carry it", func() bool {
		return slices.Equal(numbers(forge.ListFilter{Open: true, Label: label}), want)
	})
	eventually(t, "the closed issues listed by label are those that carry it", func() bool {
		return slices.Equal(numbers(forge.ListFilter{Label: label}), []int64{closed.Number})
	})
	if got := numbers(forge.ListFilter{Open: true, Label: "forgetest-plain/" + unique("missing")}); len(got) != 0 {
		t.Errorf("list by a label that does not exist: got %v, want none", got)
	}
}

func checkMissingIssue(t *testing.T, f Fixture) {
	ctx := context.Background()
	const missing = 999_999_999
	if _, err := f.Forge.GetIssue(ctx, missing); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("get a missing issue: got %v, want ErrNotFound", err)
	}
	if _, err := f.Forge.ListComments(ctx, missing); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("list comments of a missing issue: got %v, want ErrNotFound", err)
	}
}

// checkExclusiveLabels pins what the engine relies on when it sets a status or an ai/* label: adding
// a label of an exclusive scope drops the other labels of that scope, and only those.
func checkExclusiveLabels(t *testing.T, f Fixture) {
	ctx := context.Background()
	run := unique("x")
	a := newLabel(t, f, ScopeA+"/"+run+"-a", true)
	b := newLabel(t, f, ScopeA+"/"+run+"-b", true)
	other := newLabel(t, f, ScopeB+"/"+run+"-c", true)
	plain := newLabel(t, f, "forgetest-plain/"+run, false)

	is := newIssue(t, f, a, other, plain)
	want := []string{a, other, plain}
	slices.Sort(want)
	if got := labelsOf(t, f, is.Number); !slices.Equal(got, want) {
		t.Fatalf("labels at creation: got %v, want %v", got, want)
	}

	must(t, f.Forge.AddIssueLabels(ctx, is.Number, []string{b}), "add an exclusive label")
	want = []string{b, other, plain}
	slices.Sort(want)
	if got := labelsOf(t, f, is.Number); !slices.Equal(got, want) {
		t.Errorf("after adding %s: got %v, want %v (only %s dropped)", b, got, want, a)
	}

	must(t, f.Forge.AddIssueLabels(ctx, is.Number, []string{b}), "add a label the issue has")
	if got := labelsOf(t, f, is.Number); !slices.Equal(got, want) {
		t.Errorf("after adding %s again: got %v, want %v", b, got, want)
	}

	must(t, f.Forge.RemoveIssueLabel(ctx, is.Number, b), "remove a label")
	want = []string{other, plain}
	slices.Sort(want)
	if got := labelsOf(t, f, is.Number); !slices.Equal(got, want) {
		t.Errorf("after removing %s: got %v, want %v", b, got, want)
	}
}

// checkLabelSettings pins EnsureLabel: it creates, then updates the description, never the colour,
// and reports exclusivity from the scopes.
func checkLabelSettings(t *testing.T, f Fixture) {
	ctx := context.Background()
	scoped := ScopeA + "/" + unique("settings")
	created, err := f.Forge.EnsureLabel(ctx, forge.LabelSpec{Name: scoped, Color: "#112233", Description: "first"})
	must(t, err, "ensure a new label")
	if !created.Exclusive || created.Description != "first" || !sameColor(created.Color, "#112233") {
		t.Errorf("created label: got %+v, want exclusive, described, coloured #112233", created)
	}

	updated, err := f.Forge.EnsureLabel(ctx, forge.LabelSpec{Name: scoped, Color: "#445566", Description: "second"})
	must(t, err, "ensure an existing label")
	if !updated.Exclusive || updated.Description != "second" || !sameColor(updated.Color, "#112233") {
		t.Errorf("updated label: got %+v, want the new description and the first colour", updated)
	}
	kept, err := f.Forge.EnsureLabel(ctx, forge.LabelSpec{Name: scoped})
	must(t, err, "ensure with an empty spec")
	if kept.Description != "second" {
		t.Errorf("an empty description changed the label's: got %q", kept.Description)
	}

	plain := "forgetest-plain/" + unique("settings")
	if l, err := f.Forge.EnsureLabel(ctx, forge.LabelSpec{Name: plain, Color: "#778899"}); err != nil || l.Exclusive {
		t.Errorf("label outside the exclusive scopes: got %+v, %v, want not exclusive", l, err)
	}

	all, err := f.Forge.ListLabels(ctx)
	must(t, err, "list labels")
	i := slices.IndexFunc(all, func(x forge.Label) bool { return x.Name == scoped })
	if i < 0 {
		t.Fatalf("label %s is not listed", scoped)
	}
	if got := all[i]; !got.Exclusive || got.Description != "second" {
		t.Errorf("listed label: got %+v, want it exclusive with the second description", got)
	}
}

// sameColor compares colours as platforms return them: any case, with or without "#".
func sameColor(a, b string) bool {
	return strings.EqualFold(strings.TrimPrefix(a, "#"), strings.TrimPrefix(b, "#"))
}

// checkUnknownLabels pins that a label is never created as a side effect: GitHub, for one, creates
// a label it is asked to add.
func checkUnknownLabels(t *testing.T, f Fixture) {
	ctx := context.Background()
	missing := ScopeA + "/" + unique("missing")
	if _, err := f.Forge.CreateIssue(ctx, unique("forgetest issue"), "", []string{missing}); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("create an issue with an unknown label: got %v, want ErrNotFound", err)
	}
	is := newIssue(t, f)
	if err := f.Forge.AddIssueLabels(ctx, is.Number, []string{missing}); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("add an unknown label: got %v, want ErrNotFound", err)
	}
	if err := f.Forge.RemoveIssueLabel(ctx, is.Number, missing); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("remove an unknown label: got %v, want ErrNotFound", err)
	}
	all, err := f.Forge.ListLabels(ctx)
	must(t, err, "list labels")
	if slices.ContainsFunc(all, func(l forge.Label) bool { return l.Name == missing }) {
		t.Errorf("label %s was created as a side effect", missing)
	}
}

// checkLabelEvents pins what boardsync's revert reads: label changes oldest first, with growing ids,
// attributed to whoever made them.
func checkLabelEvents(t *testing.T, f Fixture) {
	ctx := context.Background()
	run := unique("events")
	a := newLabel(t, f, ScopeA+"/"+run+"-a", true)
	b := newLabel(t, f, ScopeA+"/"+run+"-b", true)
	is := newIssue(t, f)
	must(t, f.Forge.AddIssueLabels(ctx, is.Number, []string{a}), "add a")
	must(t, f.Forge.AddIssueLabels(ctx, is.Number, []string{b}), "add b")
	must(t, f.Forge.RemoveIssueLabel(ctx, is.Number, b), "remove b")

	events, err := f.Forge.LabelEvents(ctx, is.Number)
	must(t, err, "label events")
	var seq []string
	for i, e := range events {
		if i > 0 && e.ID <= events[i-1].ID {
			t.Errorf("events are not oldest first: id %d after %d", e.ID, events[i-1].ID)
		}
		if e.Label != a && e.Label != b {
			continue
		}
		if !strings.EqualFold(e.Actor, f.Login) {
			t.Errorf("event %+v: actor %q, want %q", e, e.Actor, f.Login)
		}
		sign := "-"
		if e.Added {
			sign = "+"
		}
		// The drop of a by the exclusive scope may or may not be an event, depending on the platform.
		if e.Label == a && !e.Added {
			continue
		}
		seq = append(seq, sign+e.Label)
	}
	want := []string{"+" + a, "+" + b, "-" + b}
	if !slices.Equal(seq, want) {
		t.Errorf("label events: got %v, want %v", seq, want)
	}
}

func checkComments(t *testing.T, f Fixture) {
	ctx := context.Background()
	since := time.Now().Add(-time.Minute) // allows for a platform clock a little behind ours
	is := newIssue(t, f)
	first, err := f.Forge.Comment(ctx, is.Number, "first")
	must(t, err, "comment")
	second, err := f.Forge.Comment(ctx, is.Number, "second")
	must(t, err, "comment")
	if first.ID == 0 || first.ID == second.ID || first.Body != "first" || !strings.EqualFold(first.Author, f.Login) {
		t.Fatalf("comments: got %+v and %+v", first, second)
	}
	if first.Number != is.Number || first.CreatedAt.IsZero() {
		t.Errorf("comment on #%d: got number %d and created at %v, want #%d and a time", is.Number, first.Number, first.CreatedAt, is.Number)
	}

	untouched, err := f.Forge.Comment(ctx, is.Number, "untouched")
	must(t, err, "comment")

	// Platforms keep comment times to the second: leave a second on each side of editedSince, so a
	// platform clock up to a second off ours still puts the edit after it and untouched before.
	time.Sleep(time.Second)
	editedSince := time.Now()
	time.Sleep(time.Second)
	must(t, f.Forge.EditComment(ctx, first.ID, "first, edited"), "edit comment")
	edited, err := f.Forge.CommentsSince(ctx, editedSince)
	must(t, err, "comments since the edit")
	if !slices.ContainsFunc(edited, func(c forge.Comment) bool { return c.ID == first.ID && c.Body == "first, edited" }) {
		t.Errorf("comments since %s: the comment edited after it is missing", editedSince.Format(time.RFC3339))
	}
	if slices.ContainsFunc(edited, func(c forge.Comment) bool { return c.ID == untouched.ID }) {
		t.Errorf("comments since %s: a comment untouched since is listed", editedSince.Format(time.RFC3339))
	}
	// The edit leaves the creation time as it was.
	checkCommentListed(t, "comments since the edit", edited, first)
	must(t, f.Forge.DeleteComment(ctx, untouched.ID), "delete comment")

	must(t, f.Forge.DeleteComment(ctx, second.ID), "delete comment")
	list, err := f.Forge.ListComments(ctx, is.Number)
	must(t, err, "list comments")
	if len(list) != 1 || list[0].ID != first.ID || list[0].Body != "first, edited" {
		t.Errorf("comments after edit and delete: got %+v", list)
	}
	checkCommentListed(t, "comments after edit and delete", list, first)

	third, err := f.Forge.Comment(ctx, is.Number, "third")
	must(t, err, "comment")
	list, _ = f.Forge.ListComments(ctx, is.Number)
	if len(list) != 2 || list[0].ID != first.ID || list[1].ID != third.ID {
		t.Errorf("comments are not oldest first: got %+v", list)
	}

	recent, err := f.Forge.CommentsSince(ctx, since)
	must(t, err, "comments since")
	for _, want := range []forge.Comment{{ID: first.ID, Body: "first, edited"}, third} {
		if !slices.ContainsFunc(recent, func(c forge.Comment) bool { return c.ID == want.ID && c.Body == want.Body }) {
			t.Errorf("comments since %s: %d (%q) is missing", since.Format(time.RFC3339), want.ID, want.Body)
		}
	}
	if slices.ContainsFunc(recent, func(c forge.Comment) bool { return c.ID == second.ID }) {
		t.Errorf("comments since: a deleted comment is listed")
	}
	checkCommentListed(t, "comments since", recent, first)
	checkCommentListed(t, "comments since", recent, third)
	later, err := f.Forge.CommentsSince(ctx, time.Now().Add(time.Hour))
	must(t, err, "comments since a future time")
	if slices.ContainsFunc(later, func(c forge.Comment) bool { return c.ID == first.ID || c.ID == third.ID }) {
		t.Errorf("comments since a future time: got %+v", later)
	}
}

// checkCommentListed checks that a list holds a comment with the number and creation time that
// Comment returned for it.
func checkCommentListed(t *testing.T, what string, list []forge.Comment, want forge.Comment) {
	t.Helper()
	i := slices.IndexFunc(list, func(c forge.Comment) bool { return c.ID == want.ID })
	if i < 0 {
		t.Errorf("%s: comment %d is missing", what, want.ID)
		return
	}
	if got := list[i]; got.Number != want.Number || !got.CreatedAt.Equal(want.CreatedAt) {
		t.Errorf("%s: comment %d has number %d and created at %v, want #%d and %v", what, want.ID, got.Number, got.CreatedAt, want.Number, want.CreatedAt)
	}
}

// checkPullRequestComments covers the comments of a pull request's conversation: they carry the pull
// request's number, wherever they are listed.
func checkPullRequestComments(t *testing.T, f Fixture) {
	if f.Branch == nil {
		t.Skip("the fixture cannot create branches")
	}
	ctx := context.Background()
	since := time.Now().Add(-time.Minute) // allows for a platform clock a little behind ours
	base, err := f.Forge.DefaultBranch(ctx)
	must(t, err, "default branch")
	head := unique("forgetest-comment")
	f.Branch(t, head)
	pr, err := f.Forge.CreatePullRequest(ctx, forge.PullRequest{Head: head, Base: base, Title: unique("forgetest comment"), Body: "Opened by the forge conformance suite."})
	must(t, err, "create pull request")
	closeAtEnd(t, f, pr.Number)

	made, err := f.Forge.Comment(ctx, pr.Number, "A comment of the forge conformance suite.")
	must(t, err, "comment on the pull request")
	if made.Number != pr.Number || made.CreatedAt.IsZero() {
		t.Errorf("comment on pull request #%d: got number %d and created at %v, want #%d and a time", pr.Number, made.Number, made.CreatedAt, pr.Number)
	}
	list, err := f.Forge.ListComments(ctx, pr.Number)
	must(t, err, "list the comments of the pull request")
	checkCommentListed(t, "comments of the pull request", list, made)
	recent, err := f.Forge.CommentsSince(ctx, since)
	must(t, err, "comments since")
	checkCommentListed(t, "comments since", recent, made)
}

func checkBlocked(t *testing.T, f Fixture) {
	ctx := context.Background()
	blocked, second, blocker := newIssue(t, f), newIssue(t, f), newIssue(t, f)
	// Added in the opposite order of their numbers: the list comes back by number all the same.
	must(t, f.Forge.AddBlockedBy(ctx, blocked.Number, blocker.Number), "add blocked by")
	must(t, f.Forge.AddBlockedBy(ctx, blocked.Number, second.Number), "add a second blocker")
	must(t, f.Forge.AddBlockedBy(ctx, blocked.Number, blocker.Number), "add the same blocker again")
	got, err := f.Forge.ListBlockedBy(ctx, blocked.Number)
	must(t, err, "list blocked by")
	// No Repo: blockers of the issue's own repository. Those of others need a second repository, and are
	// tested in each adapter.
	if want := (forge.Blockers{{Number: second.Number, Open: true}, {Number: blocker.Number, Open: true}}); !slices.Equal(got, want) {
		t.Errorf("blocked by: got %+v, want %+v, by number", got, want)
	}

	if err := f.Forge.CloseIssue(ctx, blocked.Number); !errors.Is(err, forge.ErrBlocked) {
		t.Errorf("close a blocked issue: got %v, want ErrBlocked", err)
	}
	must(t, f.Forge.CloseIssue(ctx, blocker.Number), "close the first blocker")
	if err := f.Forge.CloseIssue(ctx, blocked.Number); !errors.Is(err, forge.ErrBlocked) {
		t.Errorf("close an issue with one open blocker left: got %v, want ErrBlocked", err)
	}
	must(t, f.Forge.CloseIssue(ctx, second.Number), "close the second blocker")
	must(t, f.Forge.CloseIssue(ctx, blocked.Number), "close an issue whose blockers are closed")
}

func checkBoards(t *testing.T, f Fixture) {
	ctx := context.Background()
	boards, ok := f.Forge.Boards()
	if !ok {
		t.Skip("the platform has no boards (G7)")
	}
	board, err := boards.CreateBoard(ctx, unique("forgetest board"))
	must(t, err, "create board")
	todo, err := boards.CreateColumn(ctx, board.ID, "Todo")
	must(t, err, "create column")
	done, err := boards.CreateColumn(ctx, board.ID, "Done")
	must(t, err, "create column")

	listedBoard := func() forge.Board {
		t.Helper()
		all, err := boards.ListBoards(ctx)
		must(t, err, "list boards")
		i := slices.IndexFunc(all, func(b forge.Board) bool { return b.ID == board.ID })
		if i < 0 {
			t.Fatalf("board %q is not listed", board.Title)
		}
		return all[i]
	}
	if got := listedBoard(); got.Title != board.Title || got.Column("Todo") == nil || got.Column("Done") == nil {
		t.Fatalf("listed board: got %+v", got)
	}

	// A platform may add default columns to a new board; MoveColumns wants every one of them.
	cols := listedBoard().Columns
	order := []string{done.ID, todo.ID}
	for _, c := range cols {
		if c.ID != todo.ID && c.ID != done.ID {
			order = append(order, c.ID)
		}
	}
	must(t, boards.MoveColumns(ctx, board.ID, order), "move columns")
	var titles []string
	for _, c := range listedBoard().Columns {
		if c.ID == todo.ID || c.ID == done.ID {
			titles = append(titles, c.Title)
		}
	}
	if want := []string{"Done", "Todo"}; !slices.Equal(titles, want) {
		t.Errorf("columns after the move: got %v, want %v", titles, want)
	}

	is := newIssue(t, f)
	in := func(col forge.Column) bool {
		t.Helper()
		ids, err := boards.ColumnIssues(ctx, board.ID, col.ID)
		must(t, err, "column issues")
		return slices.Contains(ids, is.Number)
	}
	must(t, boards.AddToColumn(ctx, board.ID, todo.ID, is.Number), "add to column")
	if !in(todo) || in(done) {
		t.Errorf("after adding to Todo: in Todo %v, in Done %v", in(todo), in(done))
	}
	must(t, boards.MoveIssue(ctx, board.ID, is.Number, done.ID), "move issue")
	if in(todo) || !in(done) {
		t.Errorf("after moving to Done: in Todo %v, in Done %v", in(todo), in(done))
	}
	must(t, boards.RemoveFromColumn(ctx, board.ID, done.ID, is.Number), "remove from column")
	if in(todo) || in(done) {
		t.Errorf("after removing: in Todo %v, in Done %v", in(todo), in(done))
	}
}

// fullHash is a full commit hash, SHA-1 or SHA-256.
var fullHash = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

func checkPullRequests(t *testing.T, f Fixture) {
	ctx := context.Background()
	base, err := f.Forge.DefaultBranch(ctx)
	must(t, err, "default branch")
	if base == "" {
		t.Fatal("default branch is empty")
	}
	if _, err := f.Forge.FindPullRequest(ctx, unique("forgetest-no-such-branch")); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("find a pull request from a branch without one: got %v, want ErrNotFound", err)
	}
	if f.Branch == nil {
		t.Skip("the fixture cannot create branches")
	}

	head := unique("forgetest")
	f.Branch(t, head)
	pr, err := f.Forge.CreatePullRequest(ctx, forge.PullRequest{Head: head, Base: base, Title: unique("forgetest pull"), Body: "Opened by the forge conformance suite."})
	must(t, err, "create pull request")
	if pr.Number == 0 || !pr.Open || pr.Head != head || pr.Base != base || !strings.EqualFold(pr.Author, f.Login) {
		t.Fatalf("created pull request: got %+v", pr)
	}
	found, err := f.Forge.FindPullRequest(ctx, head)
	must(t, err, "find pull request")
	if found.Number != pr.Number {
		t.Errorf("found pull request #%d, want #%d", found.Number, pr.Number)
	}
	if pr.Fork || found.Fork || pr.HeadRepo != "" || found.HeadRepo != "" {
		t.Errorf("a pull request from a branch of the repository reads as from a fork: created %+v, found %+v", pr, found)
	}

	open, err := f.Forge.ListPullRequests(ctx)
	must(t, err, "list pull requests")
	if i := slices.IndexFunc(open, func(p forge.PullRequest) bool { return p.Number == pr.Number }); i < 0 {
		t.Errorf("open pull requests miss #%d", pr.Number)
	} else if open[i].Fork {
		t.Errorf("listed pull request #%d reads as from a fork", pr.Number)
	}
	merged, err := f.Forge.ListMergedPullRequests(ctx)
	must(t, err, "list merged pull requests")
	if slices.ContainsFunc(merged, func(p forge.PullRequest) bool { return p.Number == pr.Number }) {
		t.Errorf("merged pull requests list the open #%d", pr.Number)
	}
	// An issue opened after the pull request: once the list shows it, the list has caught up with the
	// pull request too, and its absence means it was left out, not that the list lags.
	after := newIssue(t, f)
	eventually(t, "the open issues list catches up", func() bool { return listed(t, f, after.Number, true) })
	if listed(t, f, pr.Number, true) {
		t.Errorf("the open issues list pull request #%d", pr.Number)
	}

	must(t, f.Forge.CreateReview(ctx, pr.Number, forge.ReviewComment, "Reviewed by the forge conformance suite."), "comment review")
	reviews, err := f.Forge.ListReviews(ctx, pr.Number)
	must(t, err, "list reviews")
	if i := slices.IndexFunc(reviews, func(r forge.Review) bool {
		return r.State == forge.ReviewComment && strings.EqualFold(r.Author, f.Login)
	}); i < 0 {
		t.Errorf("reviews of #%d: got %+v, want the comment review", pr.Number, reviews)
	} else {
		tip, err := f.Forge.BranchHead(ctx, head)
		must(t, err, "head of the pull request's branch")
		if got := reviews[i].Commit; got != tip || !fullHash.MatchString(got) {
			t.Errorf("the review just submitted is on commit %q, want the full hash of the branch's head %q", got, tip)
		}
	}
	for _, r := range reviews {
		if r.URL == "" {
			t.Errorf("review %d of #%d has no URL", r.ID, pr.Number)
		}
	}
}

// checkLineComments covers listing the line comments of a pull request, and replying in a thread,
// editing and deleting the reply. Whether the platform takes a reply in a thread is a spike (FR-9):
// when CanReplyInThread is false the check still tries one, and reports whether it worked, so the
// flag can be flipped. When the flag is true, the reply must work.
func checkLineComments(t *testing.T, f Fixture) {
	if f.Branch == nil || f.LineComment == nil {
		t.Skip("the fixture cannot create branches or line comments")
	}
	ctx := context.Background()
	base, err := f.Forge.DefaultBranch(ctx)
	must(t, err, "default branch")
	head := unique("forgetest-line")
	f.Branch(t, head)
	pr, err := f.Forge.CreatePullRequest(ctx, forge.PullRequest{Head: head, Base: base, Title: unique("forgetest line"), Body: "Opened by the forge conformance suite."})
	must(t, err, "create pull request")
	closeAtEnd(t, f, pr.Number)

	none, err := f.Forge.ListLineComments(ctx, pr.Number)
	must(t, err, "list the line comments of a pull request without any")
	if len(none) != 0 {
		t.Fatalf("line comments of a new pull request: got %+v, want none", none)
	}

	path := BranchFile(head)
	first, second := unique("first line comment"), unique("second line comment")
	f.LineComment(t, pr.Number, path, 1, first)
	f.LineComment(t, pr.Number, path, 1, second)
	listed, err := f.Forge.ListLineComments(ctx, pr.Number)
	must(t, err, "list line comments")
	if len(listed) != 2 || listed[0].Body != first || listed[1].Body != second || listed[0].ID >= listed[1].ID {
		t.Fatalf("line comments: got %+v, want %q then %q, oldest first", listed, first, second)
	}
	root := listed[0]
	if root.ID == 0 || !strings.EqualFold(root.Author, f.Login) || root.Path != path || root.Line != 1 || root.StartLine != 0 || root.DiffHunk == "" || root.ThreadID == 0 {
		t.Errorf("line comment: got %+v, want an id, author %s, path %s, line 1, a diff hunk and a thread", root, f.Login, path)
	}

	if root.CreatedAt.IsZero() || listed[1].CreatedAt.IsZero() {
		t.Errorf("line comments: got created at %v and %v, want both set", root.CreatedAt, listed[1].CreatedAt)
	}

	reply, err := f.Forge.ReplyInThread(ctx, pr.Number, root.ThreadID, "A reply of the forge conformance suite.")
	if err != nil {
		if f.Forge.CanReplyInThread() {
			t.Fatalf("reply in a thread, which the platform is said to take: %v", err)
		}
		t.Logf("SPIKE (FR-9): no reply in a thread (%v): the harness answers in the conversation", err)
		return
	}
	if !f.Forge.CanReplyInThread() {
		t.Logf("SPIKE (FR-9): a reply in a thread works here, though CanReplyInThread is false: if its edit and deletion pass too, make it true")
	}
	if reply.ID == 0 || reply.ThreadID != root.ThreadID || reply.Path != path {
		t.Errorf("reply in a thread: got %+v, want a new comment in thread %d on %s", reply, root.ThreadID, path)
	}
	find := func(id int64) (forge.LineComment, bool) {
		t.Helper()
		all, err := f.Forge.ListLineComments(ctx, pr.Number)
		must(t, err, "list line comments")
		i := slices.IndexFunc(all, func(c forge.LineComment) bool { return c.ID == id })
		if i < 0 {
			return forge.LineComment{}, false
		}
		return all[i], true
	}
	if got, ok := find(reply.ID); !ok || got.ThreadID != root.ThreadID {
		t.Errorf("the reply is listed as %+v (found %t), want it in thread %d", got, ok, root.ThreadID)
	}
	edited := unique("edited reply")
	must(t, f.Forge.EditLineComment(ctx, reply.ID, edited), "edit the reply")
	if got, ok := find(reply.ID); !ok || got.Body != edited {
		t.Errorf("the edited reply: got %+v (found %t), want body %q", got, ok, edited)
	}
	must(t, f.Forge.DeleteLineComment(ctx, reply.ID), "delete the reply")
	if _, ok := find(reply.ID); ok {
		t.Errorf("the deleted reply %d is still listed", reply.ID)
	}
	if _, ok := find(root.ID); !ok {
		t.Errorf("deleting the reply deleted the comment it answered")
	}
}

// checkDraftPullRequests covers opening a pull request as a draft, reading its draft state, marking
// it ready, and turning a ready one back into a draft: a draft, a closed one and an unknown one
// included (AC-29).
func checkDraftPullRequests(t *testing.T, f Fixture) {
	if f.Branch == nil {
		t.Skip("the fixture cannot create branches")
	}
	ctx := context.Background()
	base, err := f.Forge.DefaultBranch(ctx)
	must(t, err, "default branch")
	open := func(draft bool) forge.PullRequest {
		t.Helper()
		head := unique("forgetest-draft")
		f.Branch(t, head)
		title := unique("forgetest draft")
		pr, err := f.Forge.CreatePullRequest(ctx, forge.PullRequest{Head: head, Base: base, Title: title, Body: "Opened by the forge conformance suite.", Draft: draft})
		must(t, err, "create pull request")
		closeAtEnd(t, f, pr.Number)
		if pr.Draft != draft || pr.Title != title {
			t.Fatalf("created pull request (draft %v): got draft %v, title %q, want title %q", draft, pr.Draft, pr.Title, title)
		}
		found, err := f.Forge.FindPullRequest(ctx, head)
		must(t, err, "find pull request")
		if found.Draft != draft || found.Title != title {
			t.Fatalf("read pull request (draft %v): got draft %v, title %q, want title %q", draft, found.Draft, found.Title, title)
		}
		return pr
	}

	draft := open(true)
	must(t, f.Forge.MarkPullRequestReady(ctx, draft.Number), "mark a draft ready")
	got, err := f.Forge.FindPullRequest(ctx, draft.Head)
	must(t, err, "find the pull request marked ready")
	if got.Draft || got.Title != draft.Title {
		t.Errorf("pull request marked ready: got draft %v, title %q, want a ready one titled %q", got.Draft, got.Title, draft.Title)
	}
	must(t, f.Forge.MarkPullRequestReady(ctx, draft.Number), "mark a ready pull request ready")

	plain := open(false)
	must(t, f.Forge.MarkPullRequestReady(ctx, plain.Number), "mark a pull request opened as today ready")

	// A ready pull request turned into a draft reads back as one, and marking it ready clears it.
	must(t, f.Forge.MarkPullRequestDraft(ctx, plain.Number), "turn a ready pull request into a draft")
	got, err = f.Forge.FindPullRequest(ctx, plain.Head)
	must(t, err, "find the pull request turned into a draft")
	if !got.Draft || got.Title != plain.Title {
		t.Errorf("pull request turned into a draft: got draft %v, title %q, want a draft titled %q", got.Draft, got.Title, plain.Title)
	}
	must(t, f.Forge.MarkPullRequestDraft(ctx, plain.Number), "turn a draft into a draft")
	got, err = f.Forge.FindPullRequest(ctx, plain.Head)
	must(t, err, "find the draft left as it is")
	if !got.Draft || got.Title != plain.Title {
		t.Errorf("draft turned into a draft: got draft %v, title %q, want a draft titled %q", got.Draft, got.Title, plain.Title)
	}
	must(t, f.Forge.MarkPullRequestReady(ctx, plain.Number), "mark the pull request turned into a draft ready")
	got, err = f.Forge.FindPullRequest(ctx, plain.Head)
	must(t, err, "find the pull request marked ready again")
	if got.Draft || got.Title != plain.Title {
		t.Errorf("pull request marked ready again: got draft %v, title %q, want a ready one titled %q", got.Draft, got.Title, plain.Title)
	}

	closed := open(true)
	must(t, f.Forge.CloseIssue(ctx, closed.Number), "close the pull request")
	if err := f.Forge.MarkPullRequestReady(ctx, closed.Number); err == nil {
		t.Errorf("mark a closed pull request ready: got no error")
	}
	closedReady := open(false)
	must(t, f.Forge.CloseIssue(ctx, closedReady.Number), "close the ready pull request")
	if err := f.Forge.MarkPullRequestDraft(ctx, closedReady.Number); err == nil {
		t.Errorf("turn a closed pull request into a draft: got no error")
	}

	// Unknown number: well above any the repository has.
	if err := f.Forge.MarkPullRequestReady(ctx, 987654321); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("mark an unknown pull request ready: got %v, want ErrNotFound", err)
	}
	if err := f.Forge.MarkPullRequestDraft(ctx, 987654321); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("turn an unknown pull request into a draft: got %v, want ErrNotFound", err)
	}
}

// checkClosePullRequest closes a pull request without merging it: it is no longer open, closing it
// again is no error, and an unknown one is ErrNotFound.
func checkClosePullRequest(t *testing.T, f Fixture) {
	if f.Branch == nil {
		t.Skip("the fixture cannot create branches")
	}
	ctx := context.Background()
	base, err := f.Forge.DefaultBranch(ctx)
	must(t, err, "default branch")
	head := unique("forgetest-close")
	f.Branch(t, head)
	pr, err := f.Forge.CreatePullRequest(ctx, forge.PullRequest{Head: head, Base: base, Title: unique("forgetest close"), Body: "Opened by the forge conformance suite."})
	must(t, err, "create pull request")
	closeAtEnd(t, f, pr.Number)

	if _, err := f.Forge.FindClosedPullRequest(ctx, head); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("find an open pull request among the closed ones: got %v, want ErrNotFound", err)
	}
	must(t, f.Forge.ClosePullRequest(ctx, pr.Number), "close the pull request")
	eventually(t, "the closed pull request is found by its branch", func() bool {
		closed, err := f.Forge.FindClosedPullRequest(ctx, head)
		return err == nil && closed.Number == pr.Number && !closed.Open && !closed.Merged
	})
	if _, err := f.Forge.FindPullRequest(ctx, head); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("find a closed pull request: got %v, want ErrNotFound", err)
	}
	must(t, f.Forge.ClosePullRequest(ctx, pr.Number), "close a closed pull request")
	merged, err := f.Forge.ListMergedPullRequests(ctx)
	must(t, err, "list merged pull requests")
	if slices.ContainsFunc(merged, func(m forge.PullRequest) bool { return m.Number == pr.Number }) {
		t.Errorf("pull request #%d closed unmerged is listed as merged", pr.Number)
	}
	if err := f.Forge.ClosePullRequest(ctx, 987654321); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("close an unknown pull request: got %v, want ErrNotFound", err)
	}
}

// checkEditPullRequestBody replaces the description of a pull request: the new one is read back,
// a closed pull request can still be edited, and an unknown one is ErrNotFound.
func checkEditPullRequestBody(t *testing.T, f Fixture) {
	if f.Branch == nil {
		t.Skip("the fixture cannot create branches")
	}
	ctx := context.Background()
	base, err := f.Forge.DefaultBranch(ctx)
	must(t, err, "default branch")
	head := unique("forgetest-body")
	f.Branch(t, head)
	title := unique("forgetest body")
	pr, err := f.Forge.CreatePullRequest(ctx, forge.PullRequest{Head: head, Base: base, Title: title, Body: "Opened by the forge conformance suite."})
	must(t, err, "create pull request")
	closeAtEnd(t, f, pr.Number)

	body := unique("Edited by the forge conformance suite.") + "\n\n## Breaking changes\n\n- one"
	must(t, f.Forge.EditPullRequestBody(ctx, pr.Number, body), "edit the description")
	got, err := f.Forge.FindPullRequest(ctx, head)
	must(t, err, "find the edited pull request")
	if got.Body != body || got.Title != title || !got.Open {
		t.Errorf("edited pull request: got body %q, title %q, open %v; want body %q, title %q, open", got.Body, got.Title, got.Open, body, title)
	}

	must(t, f.Forge.ClosePullRequest(ctx, pr.Number), "close the pull request")
	must(t, f.Forge.EditPullRequestBody(ctx, pr.Number, body+" (closed)"), "edit the description of a closed pull request")

	if err := f.Forge.EditPullRequestBody(ctx, 987654321, "x"); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("edit the description of an unknown pull request: got %v, want ErrNotFound", err)
	}
}

// checkPullRequestFiles covers listing the files a pull request changes against its base: an added, a
// modified, a deleted and a renamed file are all listed, the rename by its old and its new path,
// whether the platform reports it as a rename or as a deletion plus an addition (AC-26). The base is
// a branch of its own, so the default branch of a live scratch repository is never written.
func checkPullRequestFiles(t *testing.T, f Fixture) {
	ctx := context.Background()
	if _, err := f.Forge.ListPullRequestFiles(ctx, 987654321); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("files of an unknown pull request: got %v, want ErrNotFound", err)
	}
	trunk, err := f.Forge.DefaultBranch(ctx)
	must(t, err, "default branch")
	base, head := unique("forgetest-files-base"), unique("forgetest-files-head")
	dir := "forgetest/" + base + "/"
	added, modified, deleted := dir+"added.txt", dir+"modified.txt", dir+"deleted.txt"
	renamedFrom, renamedTo := dir+"renamed-from.txt", dir+"renamed-to.txt"
	const renamedContent = "A file the forge conformance suite renames.\nIts content stays the same,\nso that the platform can tell the rename.\n"

	must(t, f.Forge.CreateBranch(ctx, trunk, base, "test: forge conformance base "+base,
		map[string]string{modified: "before\n", deleted: "deleted\n", renamedFrom: renamedContent}), "create the base branch")
	if f.Admin != nil {
		t.Cleanup(func() { _ = f.Admin.DeleteBranch(ctx, base) }) // tidy a live scratch repository
	}
	must(t, f.Forge.CreateBranch(ctx, base, head, "test: forge conformance head "+head, map[string]string{added: "added\n"}), "create the head branch")
	if f.Admin != nil {
		t.Cleanup(func() { _ = f.Admin.DeleteBranch(ctx, head) })
	}
	_, err = f.Forge.CommitToBranch(ctx, head, "test: modify, delete and rename",
		map[string]string{modified: "after\n", renamedTo: renamedContent}, []string{deleted, renamedFrom})
	must(t, err, "commit to the head branch")

	pr, err := f.Forge.CreatePullRequest(ctx, forge.PullRequest{Head: head, Base: base, Title: unique("forgetest files"), Body: "Opened by the forge conformance suite."})
	must(t, err, "create pull request")
	closeAtEnd(t, f, pr.Number)

	want := []string{added, deleted, modified, renamedFrom, renamedTo}
	slices.Sort(want)
	var got forge.ChangedFiles
	eventually(t, "the listing shows the pull request's changes", func() bool {
		got, err = f.Forge.ListPullRequestFiles(ctx, pr.Number)
		must(t, err, "list the files of the pull request")
		return slices.Equal(got.Paths(), want)
	})
	if !slices.Equal(got.Paths(), want) {
		t.Errorf("paths of #%d: got %q, want %q", pr.Number, got.Paths(), want)
	}
	if !got.Complete {
		t.Errorf("the listing of #%d is not complete: %+v", pr.Number, got)
	}
	for _, c := range got.Files {
		if c.PreviousPath != "" && (c.PreviousPath != renamedFrom || c.Path != renamedTo) {
			t.Errorf("file of #%d: got %+v, want a previous path only on the rename of %s to %s", pr.Number, c, renamedFrom, renamedTo)
		}
	}
}

// checkPullRequestMergeState covers reading whether a pull request merges into its base (#570): one
// that is only behind its base, with no file changed on both sides, reads clean; one whose file the
// base changed otherwise reads a conflict; an unknown one is ErrNotFound. The first one turned into a
// draft reads clean, or MergeDraft where the platform gives no state for a draft (Gitea). A platform
// computes the state in the background (GitHub's null, Gitea's running check), so each read is asked
// again until it settles. The base is a branch of its own, so the default branch of a live scratch repository
// is never written.
func checkPullRequestMergeState(t *testing.T, f Fixture) {
	ctx := context.Background()
	if _, err := f.Forge.PullRequestMergeState(ctx, 987654321); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("merge state of an unknown pull request: got %v, want ErrNotFound", err)
	}
	trunk, err := f.Forge.DefaultBranch(ctx)
	must(t, err, "default branch")
	base := unique("forgetest-merge-base")
	clean, conflict := base+"-clean", base+"-conflict"
	shared := "forgetest/" + base + "/shared.txt"

	must(t, f.Forge.CreateBranch(ctx, trunk, base, "test: forge conformance base "+base, map[string]string{shared: "before\n"}), "create the base branch")
	if f.Admin != nil {
		t.Cleanup(func() { _ = f.Admin.DeleteBranch(ctx, base) }) // tidy a live scratch repository
	}
	heads := map[string]map[string]string{clean: {BranchFile(clean): BranchFileContent}, conflict: {shared: "changed by the head\n"}}
	for _, head := range []string{clean, conflict} {
		must(t, f.Forge.CreateBranch(ctx, base, head, "test: forge conformance head "+head, heads[head]), "create the head branch "+head)
		if f.Admin != nil {
			branch := head
			t.Cleanup(func() { _ = f.Admin.DeleteBranch(ctx, branch) })
		}
	}
	_, err = f.Forge.CommitToBranch(ctx, base, "test: the base moves on",
		map[string]string{shared: "changed by the base\n", BranchFile(base): BranchFileContent}, nil)
	must(t, err, "commit to the base branch")

	for _, c := range []struct {
		head string
		want forge.MergeState
	}{{clean, forge.MergeClean}, {conflict, forge.MergeConflict}} {
		pr, err := f.Forge.CreatePullRequest(ctx, forge.PullRequest{Head: c.head, Base: base, Title: unique("forgetest merge state"), Body: "Opened by the forge conformance suite."})
		must(t, err, "create pull request from "+c.head)
		closeAtEnd(t, f, pr.Number)
		var got forge.MergeState
		eventually(t, fmt.Sprintf("#%d reads %s", pr.Number, c.want), func() bool {
			got, err = f.Forge.PullRequestMergeState(ctx, pr.Number)
			must(t, err, "read the merge state")
			return got == c.want
		})
		if got != c.want {
			t.Errorf("merge state of #%d from %s: got %s, want %s", pr.Number, c.head, got, c.want)
		}
		if c.head != clean {
			continue
		}
		// Its trial merge is computed by now, which GitHub gives as the merge commit of an open one (#737).
		open, err := f.Forge.FindPullRequest(ctx, c.head)
		must(t, err, "find the open pull request from "+c.head)
		if open.MergeCommit != "" {
			t.Errorf("the open pull request #%d has the merge commit %s, want none", pr.Number, open.MergeCommit)
		}
		if err := f.Forge.MarkPullRequestDraft(ctx, pr.Number); errors.Is(err, forge.ErrUnsupported) {
			t.Logf("no drafts here: the merge state of one is not checked (%v)", err)
			continue
		} else {
			must(t, err, "turn the pull request into a draft")
		}
		eventually(t, fmt.Sprintf("the draft #%d reads clean or draft", pr.Number), func() bool {
			got, err := f.Forge.PullRequestMergeState(ctx, pr.Number)
			must(t, err, "read the merge state of a draft")
			return got == forge.MergeClean || got == forge.MergeDraft
		})
	}
}

// checkMergePullRequest covers merging one precise commit: a head that moved since it was checked is
// not merged (AC-22), the head it has now is, and merging again does nothing. A conflict is pending, a
// draft is refused, and a closed or an unknown pull request is an error. The base is a branch of its
// own, so the default branch of a live scratch repository is never written.
func checkMergePullRequest(t *testing.T, f Fixture) {
	if f.Merge == nil {
		t.Skip("the fixture has no merge")
	}
	ctx := context.Background()
	trunk, err := f.Forge.DefaultBranch(ctx)
	must(t, err, "default branch")
	base := unique("forgetest-merge-into")
	shared := "forgetest/" + base + "/shared.txt"
	branch := func(from, name string, files map[string]string) string {
		t.Helper()
		must(t, f.Forge.CreateBranch(ctx, from, name, "test: forge conformance branch "+name, files), "create the branch "+name)
		if f.Admin != nil {
			t.Cleanup(func() { _ = f.Admin.DeleteBranch(ctx, name) }) // tidy a live scratch repository
		}
		return name
	}
	headOf := func(name string) string {
		t.Helper()
		sha, err := f.Forge.BranchHead(ctx, name)
		must(t, err, "head of "+name)
		return sha
	}
	open := func(head string, draft bool) (forge.PullRequest, error) {
		pr, err := f.Forge.CreatePullRequest(ctx, forge.PullRequest{Head: head, Base: base, Draft: draft, Title: unique("forgetest merge"), Body: "Opened by the forge conformance suite."})
		if err == nil {
			closeAtEnd(t, f, pr.Number)
		}
		return pr, err
	}
	settled := func(number int64, want forge.MergeState) {
		t.Helper()
		eventually(t, fmt.Sprintf("#%d reads %s", number, want), func() bool {
			got, err := f.Forge.PullRequestMergeState(ctx, number)
			must(t, err, "read the merge state")
			return got == want
		})
	}

	branch(trunk, base, map[string]string{shared: "before\n"})
	good := branch(base, base+"-good", map[string]string{BranchFile(base): BranchFileContent})
	conflict := branch(base, base+"-conflict", map[string]string{shared: "changed by the head\n"})
	draft := branch(base, base+"-draft", map[string]string{BranchFile(base + "-draft"): BranchFileContent})
	start := headOf(base)

	if err := f.Merge(ctx, 987654321, start); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("merge an unknown pull request: got %v, want ErrNotFound", err)
	}

	pr, err := open(good, false)
	must(t, err, "create pull request")
	settled(pr.Number, forge.MergeClean)
	checked := headOf(good)
	_, err = f.Forge.CommitToBranch(ctx, good, "test: pushed after the check", map[string]string{BranchFile(good): BranchFileContent}, nil)
	must(t, err, "push after the check")
	if err := f.Merge(ctx, pr.Number, checked); !errors.Is(err, forge.ErrHeadMoved) {
		t.Errorf("merge a head that moved: got %v, want ErrHeadMoved", err)
	}
	if err := f.Merge(ctx, pr.Number, ""); err == nil {
		t.Error("merge without a head: got no error")
	}
	if got := headOf(base); got != start {
		t.Fatalf("a refused merge moved the base from %s to %s", start, got)
	}
	if got, err := f.Forge.FindPullRequest(ctx, good); err != nil || got.Number != pr.Number {
		t.Errorf("the pull request after a refused merge: got %+v, %v, want it open", got, err)
	}

	if d, err := open(draft, true); errors.Is(err, forge.ErrUnsupported) {
		t.Logf("no drafts here: the refusal of one is not checked (%v)", err)
	} else {
		must(t, err, "create a draft pull request")
		if err := f.Merge(ctx, d.Number, headOf(draft)); !errors.Is(err, forge.ErrMergeRefused) {
			t.Errorf("merge a draft: got %v, want ErrMergeRefused", err)
		}
		must(t, f.Forge.ClosePullRequest(ctx, d.Number), "close the draft")
		if err := f.Merge(ctx, d.Number, headOf(draft)); err == nil {
			t.Error("merge a closed pull request: got no error")
		}
	}
	if got := headOf(base); got != start {
		t.Fatalf("a refused merge moved the base from %s to %s", start, got)
	}

	current := headOf(good)
	eventually(t, "the pull request is merged", func() bool {
		err := f.Merge(ctx, pr.Number, current)
		if !errors.Is(err, forge.ErrMergePending) { // the check of the pushed head runs in the background
			must(t, err, "merge the pull request")
		}
		return err == nil
	})
	for _, path := range []string{BranchFile(base), BranchFile(good)} {
		if content, _, err := f.Forge.FileContent(ctx, base, path); err != nil || content != BranchFileContent {
			t.Errorf("%s on the base after the merge: got %q, %v", path, content, err)
		}
	}
	after := headOf(base)
	checkMergeCommit(t, f, pr, base, after)
	for _, head := range []string{current, checked} {
		if err := f.Merge(ctx, pr.Number, head); err != nil {
			t.Errorf("merge a merged pull request at %s: got %v, want no error", head, err)
		}
	}
	if got := headOf(base); got != after {
		t.Errorf("merging again moved the base from %s to %s", after, got)
	}

	_, err = f.Forge.CommitToBranch(ctx, base, "test: the base moves on", map[string]string{shared: "changed by the base\n"}, nil)
	must(t, err, "commit to the base branch")
	c, err := open(conflict, false)
	must(t, err, "create a conflicting pull request")
	settled(c.Number, forge.MergeConflict)
	if err := f.Merge(ctx, c.Number, headOf(conflict)); !errors.Is(err, forge.ErrMergePending) {
		t.Errorf("merge a conflicting pull request: got %v, want ErrMergePending", err)
	}
}

// checkCommits covers reading a commit by its hash: its parent, the files it changes, a file as it was
// at that commit, and whether a branch holds it. An unknown hash is ErrNotFound, and so is a branch
// name where only a hash is taken.
func checkCommits(t *testing.T, f Fixture) {
	ctx := context.Background()
	base, err := f.Forge.DefaultBranch(ctx)
	must(t, err, "default branch")
	branch := unique("forgetest-commits")
	kept, gone := BranchFile(branch), BranchFile(branch+"-gone")
	must(t, f.Forge.CreateBranch(ctx, base, branch, "test: forge conformance branch "+branch, map[string]string{kept: "one\n", gone: "gone\n"}), "create branch")
	if f.Admin != nil {
		t.Cleanup(func() { _ = f.Admin.DeleteBranch(ctx, branch) }) // tidy a live scratch repository
	}
	trunk, err := f.Forge.BranchHead(ctx, base)
	must(t, err, "head of the default branch")
	first, err := f.Forge.BranchHead(ctx, branch)
	must(t, err, "head of the new branch")
	_, err = f.Forge.CommitToBranch(ctx, branch, "test: modify and delete", map[string]string{kept: "two\n"}, []string{gone})
	must(t, err, "commit to the branch")
	second, err := f.Forge.BranchHead(ctx, branch)
	must(t, err, "head after the commit")

	for _, want := range []struct{ sha, parent string }{{first, trunk}, {second, first}} {
		c, err := f.Forge.Commit(ctx, want.sha)
		must(t, err, "read commit "+want.sha)
		if c.SHA != want.sha || !slices.Equal(c.Parents, []string{want.parent}) {
			t.Errorf("commit %s: got %+v, want the one parent %s", want.sha, c, want.parent)
		}
		paths := []string{kept, gone}
		slices.Sort(paths)
		if !slices.Equal(c.Changed.Paths(), paths) || !c.Changed.Complete {
			t.Errorf("files of commit %s: got %+v, want %q, complete", want.sha, c.Changed, paths)
		}
	}
	for sha, want := range map[string]string{first: "one\n", second: "two\n"} {
		if content, _, err := f.Forge.FileContent(ctx, sha, kept); err != nil || content != want {
			t.Errorf("file at %s: got %q, %v, want %q", sha, content, err, want)
		}
		if in, err := f.Forge.BranchContains(ctx, branch, sha); err != nil || !in {
			t.Errorf("the branch contains its commit %s: got %t, %v", sha, in, err)
		}
		if in, err := f.Forge.BranchContains(ctx, base, sha); err != nil || in {
			t.Errorf("the default branch contains %s: got %t, %v, want false", sha, in, err)
		}
	}
	if in, err := f.Forge.BranchContains(ctx, base, trunk); err != nil || !in {
		t.Errorf("the default branch contains its tip %s: got %t, %v", trunk, in, err)
	}
	if _, _, err := f.Forge.FileContent(ctx, second, gone); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("a file at the commit that deletes it: got %v, want ErrNotFound", err)
	}

	unknown := strings.Repeat("0123456789", 4)
	for _, ref := range []string{unknown, branch} {
		if _, err := f.Forge.Commit(ctx, ref); !errors.Is(err, forge.ErrNotFound) {
			t.Errorf("read the commit %s: got %v, want ErrNotFound", ref, err)
		}
	}
	if _, _, err := f.Forge.FileContent(ctx, unknown, kept); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("a file at an unknown commit: got %v, want ErrNotFound", err)
	}
	if _, err := f.Forge.BranchContains(ctx, branch, unknown); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("the branch contains an unknown commit: got %v, want ErrNotFound", err)
	}
}

// checkBranches covers writing to branches through the port: reading a head, creating a branch with
// one commit, committing to it (a write and a delete in one commit, none when nothing differs), and
// what a missing or an existing branch answers.
func checkBranches(t *testing.T, f Fixture) {
	ctx := context.Background()
	base, err := f.Forge.DefaultBranch(ctx)
	must(t, err, "default branch")
	branch := unique("forgetest-branches")
	first, second := BranchFile(branch), BranchFile(branch+"-second")

	if _, err := f.Forge.BranchHead(ctx, branch); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("head of a missing branch: got %v, want ErrNotFound", err)
	}
	if _, err := f.Forge.CommitToBranch(ctx, branch, "test: nothing", map[string]string{first: "x"}, nil); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("commit to a missing branch: got %v, want ErrNotFound", err)
	}
	if err := f.Forge.CreateBranch(ctx, unique("forgetest-no-such-base"), branch, "test: nothing", map[string]string{first: "x"}); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("create a branch from a missing base: got %v, want ErrNotFound", err)
	}
	if _, err := f.Forge.BranchHead(ctx, branch); !errors.Is(err, forge.ErrNotFound) {
		t.Fatalf("the failed creation left a branch: got %v", err)
	}

	must(t, f.Forge.CreateBranch(ctx, base, branch, "test: forge conformance branch "+branch, map[string]string{first: BranchFileContent}), "create branch")
	if f.Admin != nil {
		t.Cleanup(func() { _ = f.Admin.DeleteBranch(ctx, branch) }) // tidy a live scratch repository
	}
	head1, err := f.Forge.BranchHead(ctx, branch)
	must(t, err, "head of the new branch")
	if head1 == "" {
		t.Error("the new branch has an empty head")
	}
	if content, _, err := f.Forge.FileContent(ctx, branch, first); err != nil || content != BranchFileContent {
		t.Errorf("file of the new branch: got %q, %v", content, err)
	}
	if _, _, err := f.Forge.FileContent(ctx, base, first); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("the default branch got the file: %v", err)
	}
	if err := f.Forge.CreateBranch(ctx, base, branch, "test: again", map[string]string{second: "y"}); !errors.Is(err, forge.ErrExists) {
		t.Errorf("create a branch that exists: got %v, want ErrExists", err)
	}

	changed, err := f.Forge.CommitToBranch(ctx, branch, "test: write one file, delete the other", map[string]string{second: "second\n"}, []string{first})
	must(t, err, "commit to the branch")
	if !changed {
		t.Error("commit to the branch: got no change, want one")
	}
	if _, _, err := f.Forge.FileContent(ctx, branch, first); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("the deleted file: got %v, want ErrNotFound", err)
	}
	if content, _, err := f.Forge.FileContent(ctx, branch, second); err != nil || content != "second\n" {
		t.Errorf("the written file: got %q, %v", content, err)
	}
	head2, err := f.Forge.BranchHead(ctx, branch)
	must(t, err, "head after the commit")
	if head2 == head1 {
		t.Error("the head did not move")
	}

	changed, err = f.Forge.CommitToBranch(ctx, branch, "test: nothing to do", map[string]string{second: "second\n"}, []string{first})
	must(t, err, "commit with nothing to change")
	if head3, _ := f.Forge.BranchHead(ctx, branch); changed || head3 != head2 {
		t.Errorf("commit with nothing to change: changed %v, head %q, want no change at %q", changed, head3, head2)
	}
}

// checkBranchContains covers telling whether a branch holds another's tip: a branch made from another
// holds it until the other moves on, never the reverse, and a missing branch is ErrNotFound.
func checkBranchContains(t *testing.T, f Fixture) {
	ctx := context.Background()
	base, err := f.Forge.DefaultBranch(ctx)
	must(t, err, "default branch")
	parent, child := unique("forgetest-contains-parent"), unique("forgetest-contains-child")
	for _, b := range []struct{ from, branch string }{{base, parent}, {parent, child}} {
		must(t, f.Forge.CreateBranch(ctx, b.from, b.branch, "test: forge conformance branch "+b.branch, map[string]string{BranchFile(b.branch): BranchFileContent}), "create branch "+b.branch)
		if f.Admin != nil {
			branch := b.branch
			t.Cleanup(func() { _ = f.Admin.DeleteBranch(ctx, branch) }) // tidy a live scratch repository
		}
	}
	contains := func(branch, other string, want bool) {
		t.Helper()
		got, err := f.Forge.BranchContains(ctx, branch, other)
		if err != nil || got != want {
			t.Errorf("%s contains %s: got %t, %v; want %t", branch, other, got, err, want)
		}
	}
	contains(child, parent, true)
	contains(child, base, true)
	contains(parent, parent, true)
	contains(parent, child, false)
	contains(base, parent, false)

	_, err = f.Forge.CommitToBranch(ctx, parent, "test: the parent moves on", map[string]string{BranchFile(parent + "-moved"): BranchFileContent}, nil)
	must(t, err, "commit to the parent branch")
	contains(child, parent, false)
	contains(parent, base, true)

	missing := unique("forgetest-no-such-branch")
	if _, err := f.Forge.BranchContains(ctx, missing, parent); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("a missing branch contains another: got %v, want ErrNotFound", err)
	}
	if _, err := f.Forge.BranchContains(ctx, parent, missing); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("a branch contains a missing one: got %v, want ErrNotFound", err)
	}
}

func checkDeleteBranch(t *testing.T, f Fixture) {
	if f.Admin == nil || f.Branch == nil {
		t.Skip("the fixture has no administration or cannot create branches")
	}
	ctx := context.Background()
	branch := unique("forgetest-delete")
	f.Branch(t, branch)
	must(t, f.Admin.DeleteBranch(ctx, branch), "delete branch")
	if err := f.Admin.DeleteBranch(ctx, branch); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("delete a branch that is gone: got %v, want ErrNotFound", err)
	}
	if err := f.Admin.DeleteBranch(ctx, unique("forgetest-no-such-branch")); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("delete a branch that never existed: got %v, want ErrNotFound", err)
	}
}

// checkFiles reads a file through the bot's Forge: its content, its git blob sha (the engine compares
// it with the blobs of a patch), and ErrNotFound for a path the branch lacks.
func checkFiles(t *testing.T, f Fixture) {
	if f.Branch == nil {
		t.Skip("the fixture cannot create branches")
	}
	ctx := context.Background()
	branch := unique("forgetest-files")
	f.Branch(t, branch)
	content, sha, err := f.Forge.FileContent(ctx, branch, BranchFile(branch))
	must(t, err, "read the branch's file")
	if content != BranchFileContent {
		t.Errorf("content = %q, want %q", content, BranchFileContent)
	}
	if want := forge.BlobSHA(BranchFileContent); sha != want {
		t.Errorf("sha = %q, want the blob sha %q", sha, want)
	}
	if _, _, err := f.Forge.FileContent(ctx, branch, unique("forgetest/no-such-file")+".txt"); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("read a missing file: got %v, want ErrNotFound", err)
	}
	if f.Admin != nil {
		_ = f.Admin.DeleteBranch(ctx, branch) // tidy a live scratch repository; not part of the check
	}
}

// An adapter reads its own platform's attachments only: a link to another site is not one, and is
// refused when asked for.
func checkAttachments(t *testing.T, f Fixture) {
	const other = "https://example.com/attachments/0c7fa0bd-64cd-4a91-a96a-ad0f3241fd3d"
	if got := f.Forge.FindAttachments("![x](" + other + ") and " + other); len(got) != 0 {
		t.Errorf("attachments of another site = %+v, want none", got)
	}
	if data, err := f.Forge.ReadAttachment(context.Background(), other, 1<<20); err == nil {
		t.Errorf("read of another site's URL returned %d bytes, want an error", len(data))
	}
}

func checkAccess(t *testing.T, f Fixture) {
	writer := f.Writer
	if writer == "" {
		writer = f.Login
	}
	got, err := f.Forge.Permission(context.Background(), writer)
	must(t, err, "permission")
	if !forge.CanWrite(got) {
		t.Errorf("permission of %s: got %q, want write or more", writer, got)
	}
	user, token, err := f.Forge.GitCredentials(context.Background())
	must(t, err, "git credentials")
	if user == "" || token == "" {
		t.Errorf("git credentials = %q, %q: want a user and a token", user, token)
	}
}

// checkWorkflowPush pins that the call answers, or says it cannot tell (a GitHub client without the
// App's key); it does not pin the answer, which depends on the platform's grants. The fixture's
// account is set up to write the repository, and an installed App that cannot be read is no failure
// of the contract.
func checkWorkflowPush(t *testing.T, f Fixture) {
	_, err := f.Forge.CanPushWorkflows(context.Background())
	if err != nil && !errors.Is(err, forge.ErrUnsupported) {
		t.Errorf("can push workflows: %v, want an answer or ErrUnsupported", err)
	}
}

func checkPlatform(t *testing.T, f Fixture) {
	login, err := f.Forge.Login(context.Background())
	must(t, err, "login")
	if !strings.EqualFold(login, f.Login) {
		t.Errorf("login = %q, want %q", login, f.Login)
	}
	if !slices.Contains(forge.Kinds, f.Forge.Kind()) {
		t.Errorf("kind = %q, want one of %v", f.Forge.Kind(), forge.Kinds)
	}
	if owner, name, ok := strings.Cut(f.Forge.Repo(), "/"); !ok || owner == "" || name == "" {
		t.Errorf("repo = %q, want owner/name", f.Forge.Repo())
	}
	if dir := f.Forge.CIDir(); dir != ".gitea" && dir != ".github" {
		t.Errorf("CI directory = %q", dir)
	}
	if run := f.Forge.RunURL("4242"); !strings.HasPrefix(run, "http") || !strings.HasSuffix(run, "4242") {
		t.Errorf("run URL = %q, want an http link ending with the run id", run)
	}
	if email := f.Forge.CommitEmail(f.Login); !strings.Contains(email, "@") || !strings.Contains(strings.ToLower(email), strings.ToLower(f.Login)) {
		t.Errorf("commit e-mail = %q, want an address naming %s", email, f.Login)
	}
}

// checkParts pins what a split relies on: a part is created linked, with its labels, found from its
// parent (open or closed, in creation order) and from itself, and an unknown label creates nothing.
func checkParts(t *testing.T, f Fixture) {
	ctx := context.Background()
	label := newLabel(t, f, ScopeA+"/"+unique("parts"), true)
	parent := newIssue(t, f)
	other := newIssue(t, f)

	first, err := f.Forge.CreatePart(ctx, parent.Number, unique("forgetest part"), "Split from #parent.\n\nThe first part.", []string{label})
	must(t, err, "create a part")
	closeAtEnd(t, f, first.Number)
	second, err := f.Forge.CreatePart(ctx, parent.Number, unique("forgetest part"), "The second part.", nil)
	must(t, err, "create a second part")
	closeAtEnd(t, f, second.Number)
	if !first.Open || !first.HasLabel(label) {
		t.Errorf("created part: got %+v, want it open with %s", first, label)
	}
	got, err := f.Forge.GetIssue(ctx, first.Number)
	must(t, err, "get the part")
	if !strings.HasPrefix(got.Body, "Split from #parent.\n\nThe first part.") {
		t.Errorf("part body = %q, want it to start with the body given", got.Body)
	}

	for _, p := range []forge.Issue{first, second} {
		if n, err := f.Forge.PartOf(ctx, p.Number); err != nil || n != parent.Number {
			t.Errorf("part of #%d: got %d, %v, want #%d", p.Number, n, err, parent.Number)
		}
	}
	for _, n := range []int64{parent.Number, other.Number} {
		if _, err := f.Forge.PartOf(ctx, n); !errors.Is(err, forge.ErrNotFound) {
			t.Errorf("part of #%d, no part: got %v, want ErrNotFound", n, err)
		}
	}
	if _, err := f.Forge.PartOf(ctx, 999_999_999); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("part of a missing issue: got %v, want ErrNotFound", err)
	}

	must(t, f.Forge.CloseIssue(ctx, first.Number), "close the first part")
	numbers := func() []int64 {
		t.Helper()
		parts, err := f.Forge.ListParts(ctx, parent.Number)
		must(t, err, "list parts")
		out := make([]int64, len(parts))
		for i, p := range parts {
			out[i] = p.Number
		}
		return out
	}
	if want := []int64{first.Number, second.Number}; !slices.Equal(numbers(), want) {
		t.Errorf("parts = %v, want %v (closed ones too, in creation order)", numbers(), want)
	}
	if parts, err := f.Forge.ListParts(ctx, other.Number); err != nil || len(parts) != 0 {
		t.Errorf("parts of a ticket that has none: got %v, %v", parts, err)
	}

	if _, err := f.Forge.CreatePart(ctx, parent.Number, unique("forgetest part"), "x", []string{ScopeA + "/" + unique("missing")}); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("create a part with an unknown label: got %v, want ErrNotFound", err)
	}
	if want := []int64{first.Number, second.Number}; !slices.Equal(numbers(), want) {
		t.Errorf("a refused part was created: parts = %v", numbers())
	}
}
