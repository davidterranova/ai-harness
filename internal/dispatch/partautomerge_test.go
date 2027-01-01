package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// mergeForge is a memory forge that counts the merges asked, runs a hook before each, fails some reads
// and hides the merged pull requests from the first reads of their list.
type mergeForge struct {
	*forge.Memory
	asked       int
	beforeMerge func()
	afterErr    error  // returned once the merge is made
	afterCheck  func() // runs once, after the first read of the merge state
	// afterRefusal runs once, after the first merge that failed.
	afterRefusal func()
	hideMerged   int
	listed       int
	stateErr     error
	runsErr      error
	filesErr     error
}

func (f *mergeForge) MergeWithCommit(ctx context.Context, number int64, head string) error {
	f.asked++
	if hook := f.beforeMerge; hook != nil {
		f.beforeMerge = nil
		hook()
	}
	if err := f.Memory.MergeWithCommit(ctx, number, head); err != nil {
		if hook := f.afterRefusal; hook != nil {
			f.afterRefusal = nil
			hook()
		}
		return err
	}
	return f.afterErr
}

func (f *mergeForge) ListMergedPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	f.listed++
	if f.hideMerged > 0 {
		f.hideMerged--
		return nil, nil
	}
	return f.Memory.ListMergedPullRequests(ctx)
}

func (f *mergeForge) PullRequestMergeState(ctx context.Context, number int64) (forge.MergeState, error) {
	if f.stateErr != nil {
		return forge.MergeUnknown, f.stateErr
	}
	st, err := f.Memory.PullRequestMergeState(ctx, number)
	if hook := f.afterCheck; hook != nil {
		f.afterCheck = nil
		hook()
	}
	return st, err
}

func (f *mergeForge) CommitRuns(ctx context.Context, sha string) ([]forge.Run, error) {
	if f.runsErr != nil {
		return nil, f.runsErr
	}
	return f.Memory.CommitRuns(ctx, sha)
}

func (f *mergeForge) WorkflowFiles(ctx context.Context, branch string) ([]forge.WorkflowFile, error) {
	if f.filesErr != nil {
		return nil, f.filesErr
	}
	return f.Memory.WorkflowFiles(ctx, branch)
}

// mergeEnv is ticket #5 on feature@7, split, under `auto`, whose part #6 is ready to merge.
type mergeEnv struct {
	t      *testing.T
	mem    *forge.Memory
	f      *mergeForge
	svc    *Service
	copy   *fakeCopy
	runner *scriptRunner
	work   *fakeWork
	logs   *bytes.Buffer
	waits  int
	parent forge.PullRequest
	pr     forge.PullRequest // part #6's
	runs   int64
}

func newMergeEnv(t *testing.T) *mergeEnv {
	t.Helper()
	runner, work := &scriptRunner{}, &fakeWork{changed: [][]string{{"f.go"}}}
	mem, svc := v7Setup(t, runner, "status/split", work)
	if _, err := mem.EnsureLabel(context.Background(), forge.LabelSpec{Name: labelIgnore}); err != nil {
		t.Fatal(err)
	}
	e := &mergeEnv{t: t, mem: mem, f: &mergeForge{Memory: mem}, svc: svc, copy: newFakeCopy(mem), runner: runner, work: work, logs: &bytes.Buffer{}, runs: 100}
	svc.T, svc.Merges, svc.Copy = e.f, e.f, e.copy.open
	svc.Log = slog.New(slog.NewTextHandler(e.logs, nil))
	svc.Wait = func(context.Context, time.Duration) error { e.waits++; return nil }
	svc.States.Project = project.Config{Autonomy: project.AutonomyAuto}
	e.parent = splitParent(t, mem, parentBranchOf5)
	e.pr = e.part(6, "status/in-review")
	e.ready(6, e.pr.Head)
	return e
}

// part adds an open part of #5 with its branch, taken from the parent branch, and its pull request.
func (e *mergeEnv) part(n int64, status string) forge.PullRequest {
	e.t.Helper()
	ctx := context.Background()
	branch := addMergePart(e.t, e.mem, n, 5, status, false)
	if err := e.mem.CreateBranch(ctx, parentBranchOf5, branch, "feat: x", map[string]string{fmt.Sprintf("part%d.go", n): "package x"}); err != nil {
		e.t.Fatal(err)
	}
	pr, err := e.mem.CreatePullRequest(ctx, forge.PullRequest{Head: branch, Base: parentBranchOf5, Title: branch, Body: fmt.Sprintf("Refs #%d", n)})
	if err != nil {
		e.t.Fatal(err)
	}
	return pr
}

func (e *mergeEnv) head(branch string) string {
	e.t.Helper()
	sha, err := e.mem.BranchHead(context.Background(), branch)
	if err != nil {
		e.t.Fatal(err)
	}
	return sha
}

func (e *mergeEnv) ci(sha, conclusion string) {
	e.runs++
	setCI(e.mem, e.runs, sha, conclusion)
}

// approve records the reviewer's approval of sha on part n.
func (e *mergeEnv) approve(n int64, sha string) {
	e.mem.AddComment(n, "ai-bot", reviewCountBody(n, reviewEvent{Kind: reviewEventApprove, Head: sha}))
}

// ready records an approval and a passed CI on the head of part n's branch.
func (e *mergeEnv) ready(n int64, branch string) {
	e.approve(n, e.head(branch))
	e.ci(e.head(branch), forge.RunSuccess)
}

// commit pushes a commit to a branch.
func (e *mergeEnv) commit(branch, file string) string {
	e.t.Helper()
	if _, err := e.mem.CommitToBranch(context.Background(), branch, "x", map[string]string{file: "content " + file}, nil); err != nil {
		e.t.Fatal(err)
	}
	return e.head(branch)
}

func (e *mergeEnv) check(n int64) {
	e.t.Helper()
	if err := e.svc.MergeReady(context.Background(), n); err != nil {
		e.t.Fatalf("MergeReady(#%d): %v\n%s", n, err, e.logs)
	}
}

func (e *mergeEnv) isMerged(pull int64) bool {
	e.t.Helper()
	return prOf(e.t, e.mem, pull).Merged
}

const (
	mergedMark  = "ai-harness:part-merged"
	refusedMark = "ai-harness:merge-refused"
)

// AC-1, FR-13 to FR-15: a ready part is merged, and what follows a person's merge is done in the job.
func TestMergeReadyMergesAReadyPart(t *testing.T) {
	ctx := context.Background()
	e := newMergeEnv(t)
	sibling := e.part(7, "status/in-progress")
	addMergePart(t, e.mem, 8, 5, "status/todo", false)
	markBlockedBy(t, e.mem, 8, 6)
	e.mem.AddComment(5, "ai-bot", waitingMarker(8))
	head := e.head(e.pr.Head)

	e.check(6)

	if !e.isMerged(e.pr.Number) || e.isMerged(e.parent.Number) {
		t.Fatalf("part merged %t, parent merged %t\n%s", e.isMerged(e.pr.Number), e.isMerged(e.parent.Number), e.logs)
	}
	if commits := e.mem.Commits[parentBranchOf5]; !slices.Contains(commits, fmt.Sprintf("Merge pull request #%d", e.pr.Number)) {
		t.Errorf("no merge commit on the parent branch: %v", commits)
	}
	if open, label := state(t, e.mem, 6); open || label != "status/done" {
		t.Errorf("part #6 open %t in %s, want closed in Done", open, label)
	}
	if n := countWith(e.mem, 6, mergedMark); n != 1 {
		t.Fatalf("%d merge comments, want 1:\n%s", n, joinBodies(mustComments(t, e.mem, 6)))
	}
	for _, want := range []string{"🤖", e.pr.URL, "`" + shortSHA(head) + "`", "head=" + head, "`" + parentBranchOf5 + "`", "`/ai stop`", "`--autonomy guided`"} {
		if !someComment(e.mem, 6, want) {
			t.Errorf("the merge comment lacks %q:\n%s", want, joinBodies(mustComments(t, e.mem, 6)))
		}
	}
	if !slices.Equal(e.copy.pushed, []string{sibling.Head}) || e.copy.opened != e.copy.closed {
		t.Errorf("caught up %v, want %s; copies opened %d, closed %d", e.copy.pushed, sibling.Head, e.copy.opened, e.copy.closed)
	}
	if _, label := state(t, e.mem, 8); label != "status/in-progress" {
		t.Errorf("the waiting part is in %s", label)
	}
	if want := []openedPart{{ticket: 5, part: 8, engine: true}}; !slices.Equal(e.svc.opened, want) {
		t.Errorf("queued %+v, want %+v", e.svc.opened, want)
	}
	for _, want := range []string{`msg="part merged by the engine" issue=6`, fmt.Sprintf("pull=%d", e.pr.Number), "head=" + head} {
		if !strings.Contains(e.logs.String(), want) {
			t.Errorf("the log lacks %q:\n%s", want, e.logs)
		}
	}

	e.check(6) // a later job
	if err := e.svc.AfterClose(ctx, e.pr.Number); err != nil {
		t.Fatal(err)
	}
	if e.f.asked != 1 || countWith(e.mem, 6, mergedMark) != 1 || countWith(e.mem, 5, "ai-harness:auto-started #8") != 1 {
		t.Errorf("a later job acted again: %d merges, %d merge comments", e.f.asked, countWith(e.mem, 6, mergedMark))
	}
}

// AC-2, AC-7, AC-10, AC-11, AC-19: one condition that does not hold, or cannot be
// read, leaves the pull request open, with no comment, and is logged.
func TestMergeReadyHolds(t *testing.T) {
	label := func(n int64, name string) func(*mergeEnv) {
		return func(e *mergeEnv) { addLabel(e.t, e.mem, n, name) }
	}
	latestCI := func(conclusion string) func(*mergeEnv) {
		return func(e *mergeEnv) { e.ci(e.head(e.pr.Head), conclusion) }
	}
	pull := func(change func(*forge.PullRequest)) func(*mergeEnv) {
		return func(e *mergeEnv) {
			for i := range e.mem.Pulls {
				if e.mem.Pulls[i].Number == e.pr.Number {
					change(&e.mem.Pulls[i])
				}
			}
		}
	}
	// noRun moves the approved head to one without any run.
	noRun := func(e *mergeEnv, file, content string) {
		e.mem.SetFile(e.pr.Head, file, content)
		e.approve(6, e.commit(e.pr.Head, "new.go"))
	}
	tests := map[string]struct {
		breaks func(*mergeEnv)
		why    string
		fails  bool
	}{
		"FR-1 the repository is standard": {breaks: func(e *mergeEnv) { e.svc.States.Project.Autonomy = project.AutonomyStandard }, why: condLevel},
		"FR-1 the repository is guided":   {breaks: func(e *mergeEnv) { e.svc.States.Project.Autonomy = project.AutonomyGuided }, why: condLevel},
		"FR-1 the part's latest command set guided": {breaks: func(e *mergeEnv) {
			e.mem.AddComment(6, "dev", "/ai start --autonomy guided")
			if _, err := e.svc.HandleIssue(context.Background(), 6); err != nil {
				e.t.Fatal(err)
			}
		}, why: condLevel},
		"FR-2 a state that reviews no work": {breaks: label(6, "status/in-progress"), why: condState},
		"FR-2 a person's pull request":      {breaks: pull(func(p *forge.PullRequest) { p.Author = "dev" }), why: condNotOurs},
		"FR-2 a fork":                       {breaks: pull(func(p *forge.PullRequest) { p.Fork = true }), why: condNotOurs},
		"FR-2 a branch of another name":     {breaks: pull(func(p *forge.PullRequest) { p.Head, p.Body = parentBranchOf5+"-x", "Closes #6" }), why: condNotOurs},
		"FR-2 no pull request":              {breaks: pull(func(p *forge.PullRequest) { p.Open = false }), why: condNoPull},
		"EC-13 another base":                {breaks: pull(func(p *forge.PullRequest) { p.Base = "develop" }), why: condBase},
		"FR-2 the default branch as base":   {breaks: pull(func(p *forge.PullRequest) { p.Base = "main" }), why: condBase},
		"FR-2 the default branch recorded as the parent branch": {breaks: func(e *mergeEnv) {
			for i, c := range e.mem.Comments[5] {
				e.mem.Comments[5][i] = strings.ReplaceAll(c, parentBranchOf5, "main")
			}
			pull(func(p *forge.PullRequest) { p.Base = "main" })(e)
		}, why: condParentTrunk},
		"EC-12 no parent branch recorded": {breaks: func(e *mergeEnv) { e.mem.Comments[5] = nil }, why: condNoParent},
		"NFR-2 a parent branch recorded by a person": {breaks: func(e *mergeEnv) {
			body := e.mem.Comments[5][0]
			e.mem.Comments[5] = nil
			e.mem.Authors[5] = nil
			e.mem.AddComment(5, "dev", body)
		}, why: condNoParent},
		"EC-12 the parent branch is gone":      {breaks: func(e *mergeEnv) { e.mem.RemoveBranch(parentBranchOf5) }, why: condParentGone},
		"EC-3 AC-7 an approval with no commit": {breaks: func(e *mergeEnv) { e.approve(6, "") }, why: condNotApproved},
		"FR-3 a later request for changes": {breaks: func(e *mergeEnv) {
			e.mem.AddComment(6, "ai-bot", reviewCountBody(6, reviewEvent{Kind: reviewEventChanges, Round: 1, Cap: 3}))
		}, why: condNotApproved},
		"FR-4 a person requests changes": {breaks: func(e *mergeEnv) { e.mem.AddReview(e.pr.Number, "dev", forge.ReviewRequestChanges, "no") }, why: condChanges},
		"FR-4 one person of two approves": {breaks: func(e *mergeEnv) {
			e.mem.AddReview(e.pr.Number, "dev", forge.ReviewRequestChanges, "no")
			e.mem.AddReview(e.pr.Number, "lead", forge.ReviewApproved, "yes")
			e.mem.AddReview(e.pr.Number, "dev", forge.ReviewComment, "still no")
		}, why: condChanges},
		"FR-5 CI failed":                       {breaks: latestCI(forge.RunFailure), why: condCI},
		"FR-5 CI still runs":                   {breaks: latestCI(""), why: condCI},
		"FR-5 CI was cancelled":                {breaks: latestCI(forge.RunCancelled), why: condCI},
		"FR-5 CI ended with startup_failure":   {breaks: latestCI("startup_failure"), why: condCI},
		"FR-5 CI ended with action_required":   {breaks: latestCI("action_required"), why: condCI},
		"FR-5 CI ended with an unknown result": {breaks: latestCI("a_new_one"), why: condCI},
		"EC-4 AC-10 no run where one is expected": {breaks: func(e *mergeEnv) {
			noRun(e, ".gitea/workflows/ci.yaml", "on: pull_request\n")
		}, why: condCI},
		"FR-7 a waiting handoff": {breaks: func(e *mergeEnv) {
			ci := ciChanges{ciFile: patchFor(ciFile, ciBefore, ciAfter)}
			e.mem.AddComment(e.pr.Number, "ai-bot", ciSectionAt(ci, ""))
		}, why: condHandoff},
		"FR-8 a draft":                     {breaks: pull(func(p *forge.PullRequest) { p.Draft = true }), why: condDraft},
		"FR-8 a conflict":                  {breaks: func(e *mergeEnv) { e.mem.SetMergeState(e.pr.Number, forge.MergeConflict) }, why: condNotClean},
		"EC-6 AC-11 no merge state yet":    {breaks: func(e *mergeEnv) { e.mem.SetMergeState(e.pr.Number, forge.MergeUnknown) }, why: condNotClean},
		"FR-9 ai/paused":                   {breaks: label(6, labelPaused), why: labelPaused},
		"FR-9 ai/failed":                   {breaks: label(6, labelFailed), why: labelFailed},
		"FR-9 ai/needs-input":              {breaks: label(6, labelNeedsInput), why: labelNeedsInput},
		"FR-9 ai/working":                  {breaks: label(6, labelWorking), why: labelWorking},
		"FR-9 the part is ignored":         {breaks: label(6, labelIgnore), why: labelIgnore},
		"FR-9 the split ticket is ignored": {breaks: label(5, labelIgnore), why: condIgnoredAbove},
		"FR-9 HARNESS_PAUSED":              {breaks: func(e *mergeEnv) { e.svc.Paused = true }, why: condPaused},
		"FR-9 a pending deferral":          {breaks: func(e *mergeEnv) { deferPartRun(e, 6) }, why: labelDeferred},
		"EC-5 AC-11 the runs are not read": {breaks: func(e *mergeEnv) { e.f.runsErr = errors.New("runs: refused") }, why: "runs: refused", fails: true},
		"#787 the runs are refused, and no approval covers the head": {breaks: func(e *mergeEnv) {
			e.f.runsErr = forge.ErrForbidden
			e.commit(e.pr.Head, "new.go")
		}, why: condNotApproved},
		"#787 another read is refused":      {breaks: func(e *mergeEnv) { e.f.stateErr = fmt.Errorf("state: %w", forge.ErrForbidden) }, why: "state: forbidden", fails: true},
		"AC-11 the merge state is not read": {breaks: func(e *mergeEnv) { e.f.stateErr = errors.New("state: refused") }, why: "state: refused", fails: true},
		"EC-5 AC-11 the files are not read": {breaks: func(e *mergeEnv) {
			noRun(e, "a.go", "a")
			e.f.filesErr = errors.New("files: refused")
		}, why: "files: refused", fails: true},
		"EC-5 AC-11 a workflow has broken triggers": {breaks: func(e *mergeEnv) {
			noRun(e, ".gitea/workflows/ci.yaml", "on: [push\n")
		}, why: "ci.yaml", fails: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newMergeEnv(t)
			tt.breaks(e)
			before := len(e.mem.Comments[6])
			e.logs.Reset()

			err := e.svc.MergeReady(context.Background(), 6)

			if (err != nil) != tt.fails {
				t.Errorf("MergeReady = %v, want an error: %t", err, tt.fails)
			}
			if e.f.asked != 0 || e.isMerged(e.pr.Number) {
				t.Error("the pull request was merged")
			}
			if n := len(e.mem.Comments[6]); n != before {
				t.Errorf("%d comments posted:\n%s", n-before, joinBodies(mustComments(t, e.mem, 6)[before:]))
			}
			for _, want := range []string{`msg="part not merged by the engine"`, "issue=6", tt.why} {
				if !strings.Contains(e.logs.String(), want) {
					t.Errorf("the log lacks %q:\n%s", want, e.logs)
				}
			}
			for _, unread := range []string{"pull=0", `head=""`} {
				if strings.Contains(e.logs.String(), unread) {
					t.Errorf("the log gives a value that was not read, %q:\n%s", unread, e.logs)
				}
			}
		})
	}
}

// deferPartRun gives part n a run that waits for the usage limit to reset.
func deferPartRun(e *mergeEnv, n int64) {
	lim := &agent.UsageLimitError{Agent: "reviewer", ResetAt: time.Now().Add(time.Hour)}
	e.mem.AddComment(n, "ai-bot", "deferred\n\n"+commandDeferralMarker(lim, Command{Verb: "ask", Number: n, CommentID: 1}, 0, ""))
	addLabel(e.t, e.mem, n, labelDeferred)
}

// A transient ai/deferred, with no pending deferral, does not hold the merge; neither does a ticket's level
// other than the part's own (A-10), nor a tip of the parent branch the part does not hold (A-11).
func TestMergeReadyIgnoresWhatDoesNotHold(t *testing.T) {
	for name, change := range map[string]func(*mergeEnv){
		"a transient ai/deferred":          func(e *mergeEnv) { addLabel(e.t, e.mem, 6, labelDeferred) },
		"a newer tip of the parent":        func(e *mergeEnv) { e.commit(parentBranchOf5, "other.go") },
		"a comment review of a person":     func(e *mergeEnv) { e.mem.AddReview(e.pr.Number, "dev", forge.ReviewComment, "hm") },
		"a request for changes of its own": func(e *mergeEnv) { e.mem.AddReview(e.pr.Number, "ai-bot", forge.ReviewRequestChanges, "hm") },
	} {
		t.Run(name, func(t *testing.T) {
			e := newMergeEnv(t)
			change(e)
			e.check(6)
			if !e.isMerged(e.pr.Number) {
				t.Errorf("not merged:\n%s", e.logs)
			}
		})
	}
}

// A ticket that is no part, one that is closed, and a service that may not merge change nothing.
func TestMergeReadyLeavesOtherTicketsAlone(t *testing.T) {
	e := newMergeEnv(t)
	e.check(5)
	e.check(e.pr.Number)
	e.check(4242)
	e.svc.Merges = nil
	e.check(6)
	if e.f.asked != 0 || strings.Contains(e.logs.String(), "part not merged") {
		t.Errorf("%d merges asked:\n%s", e.f.asked, e.logs)
	}
}

// AC-8, FR-4: a person's request for changes stays open through a fix round and the reviewer's approval.
func TestMergeWaitsForThePersonWhoRequestedChanges(t *testing.T) {
	for name, settle := range map[string]func(*mergeEnv){
		"the person approves": func(e *mergeEnv) { e.mem.AddReview(e.pr.Number, "Dev", forge.ReviewApproved, "") },
		"the review is dismissed": func(e *mergeEnv) {
			e.mem.DismissReview(e.pr.Number, e.mem.Reviews[e.pr.Number][0].ID)
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newMergeEnv(t)
			e.mem.AddReview(e.pr.Number, "dev", forge.ReviewRequestChanges, "rename it")
			e.commit(e.pr.Head, "fixed.go")
			e.ready(6, e.pr.Head)
			e.check(6)
			if e.isMerged(e.pr.Number) {
				t.Fatal("merged over an open request for changes")
			}
			settle(e)
			e.check(6)
			if !e.isMerged(e.pr.Number) {
				t.Errorf("not merged once settled:\n%s", e.logs)
			}
		})
	}
}

// AC-9, FR-6: with no run, a repository whose only workflows are the installed ones merges.
func TestMergeReadyWithoutCI(t *testing.T) {
	e := newMergeEnv(t)
	for p, content := range installedWorkflows(t) {
		e.mem.SetFile(e.pr.Head, p, content)
	}
	e.approve(6, e.commit(e.pr.Head, "new.go"))
	e.check(6)
	if !e.isMerged(e.pr.Number) {
		t.Errorf("not merged:\n%s", e.logs)
	}
}

// AC-4: once a waiting handoff is applied and CI passed on the new head, no new review is needed.
func TestMergeAfterAnAppliedHandoff(t *testing.T) {
	e := newMergeEnv(t)
	ci := ciChanges{ciFile: patchFor(ciFile, ciBefore, ciAfter)}
	e.mem.AddComment(e.pr.Number, "ai-bot", ciSectionAt(ci, ""))
	approved := e.head(e.pr.Head)
	e.check(6)
	if e.isMerged(e.pr.Number) {
		t.Fatal("merged with a waiting handoff")
	}

	if _, err := e.mem.CommitToBranch(context.Background(), e.pr.Head, "ci", map[string]string{ciFile: ciAfter}, nil); err != nil {
		t.Fatal(err)
	}
	applied := e.head(e.pr.Head)
	e.mem.AddComment(6, "ai-bot", "applied\n\n"+headRecordLine(6, applied, headByApplyCI))
	last := len(e.mem.Comments[e.pr.Number]) - 1
	e.mem.Comments[e.pr.Number][last] += "\n" + fmt.Sprintf(cihandoff.AppliedMarker, patchDigest(ci.patch()), applied)
	e.copy.onlyMerges = true
	e.check(6)
	if e.isMerged(e.pr.Number) {
		t.Fatal("merged before CI passed on the new head")
	}
	e.ci(applied, forge.RunSuccess)
	e.check(6)
	if !e.isMerged(e.pr.Number) {
		t.Fatalf("not merged:\n%s", e.logs)
	}
	want := strings.Join([]string{e.pr.Head, parentBranchOf5, approved, applied, applied}, " ")
	if !slices.Equal(e.copy.checked, []string{want}) { // the second check reuses the walk
		t.Errorf("walked %q, want once %q", e.copy.checked, want)
	}
}

// AC-5, EC-1: the catch-up of a merge moves an approved part's head; it merges once CI passed there.
func TestTwoApprovedPartsMergeOneAfterTheOther(t *testing.T) {
	e := newMergeEnv(t)
	second := e.part(7, "status/in-review")
	e.ready(7, second.Head)
	e.copy.onlyMerges = true
	before := e.head(second.Head)

	e.check(6)
	moved := e.head(second.Head)
	if !e.isMerged(e.pr.Number) || moved == before {
		t.Fatalf("the first merged %t, the second's head moved %t", e.isMerged(e.pr.Number), moved != before)
	}
	e.ci(moved, "")
	e.check(7)
	if e.isMerged(second.Number) {
		t.Fatal("the second merged before its CI passed")
	}
	e.ci(moved, forge.RunSuccess)
	e.check(7)
	if !e.isMerged(second.Number) {
		t.Errorf("the second did not merge:\n%s", e.logs)
	}
}

// AC-6, EC-2: a commit that is no clean merge of the base is not covered by the approval.
func TestMergeNeedsAnApprovalOfTheHead(t *testing.T) {
	e := newMergeEnv(t)
	e.ci(e.commit(e.pr.Head, "by-hand.go"), forge.RunSuccess)
	e.check(6)
	if e.f.asked != 0 || !strings.Contains(e.logs.String(), condNotApproved) {
		t.Errorf("%d merges asked:\n%s", e.f.asked, e.logs)
	}
}

// AC-12, EC-7: what changes after the check merges nothing and posts nothing.
func TestMergeWhenThePartChangesAfterTheCheck(t *testing.T) {
	tests := map[string]struct {
		hook func(e *mergeEnv)
		why  string
	}{
		"the head moves before the merge": {func(e *mergeEnv) {
			e.f.beforeMerge = func() { e.commit(e.pr.Head, "late.go") }
		}, condHeadMoved},
		"a conflict appears before the merge": {func(e *mergeEnv) {
			e.f.beforeMerge = func() { e.mem.SetMergeState(e.pr.Number, forge.MergeConflict) }
		}, condMergeNotReady},
		"the head moves between the two checks": {func(e *mergeEnv) {
			e.copy.onlyMerges = true
			e.f.afterCheck = func() { e.ready(6, e.pr.Head); e.ci(e.commit(e.pr.Head, "late.go"), forge.RunSuccess) }
		}, condChangedSince},
		"a person pauses the part between the two checks": {func(e *mergeEnv) {
			e.f.afterCheck = func() { addLabel(e.t, e.mem, 6, labelPaused) }
		}, labelPaused},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newMergeEnv(t)
			tt.hook(e)
			e.check(6)
			if e.isMerged(e.pr.Number) || countWith(e.mem, 6, refusedMark)+countWith(e.mem, 6, mergedMark) != 0 {
				t.Errorf("merged %t:\n%s", e.isMerged(e.pr.Number), joinBodies(mustComments(t, e.mem, 6)))
			}
			if !strings.Contains(e.logs.String(), tt.why) {
				t.Errorf("the log lacks %q:\n%s", tt.why, e.logs)
			}
		})
	}
}

// AC-13, NFR-3, EC-8: two jobs on the same part give one merge, one comment and one start.
func TestTwoJobsMergeAPartOnce(t *testing.T) {
	// The other job runs whole at the point the hook is on.
	for name, on := range map[string]func(f *mergeForge, job func()){
		"between the check and the merge": func(f *mergeForge, job func()) { f.beforeMerge = job },
		"between the two checks":          func(f *mergeForge, job func()) { f.afterCheck = job },
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			e := newMergeEnv(t)
			addMergePart(t, e.mem, 8, 5, "status/todo", false)
			markBlockedBy(t, e.mem, 8, 6)
			e.mem.AddComment(5, "ai-bot", waitingMarker(8))
			e.runner.replies = []agent.Result{{Text: "COMMIT: feat: x (#8)\n\nDid it."}}
			other := *e.svc
			on(e.f, func() {
				if err := other.MergeReady(ctx, 6); err != nil {
					t.Error(err)
				}
			})

			e.check(6)
			for _, job := range []*Service{&other, e.svc} {
				job.Merges = nil // #8's own round ends in review; its merge is not the point
				if err := job.RunOpened(ctx); err != nil {
					t.Error(err)
				}
			}

			if n := slices.Index(e.mem.Commits[parentBranchOf5], fmt.Sprintf("Merge pull request #%d", e.pr.Number)); n < 0 {
				t.Errorf("not merged:\n%s", e.logs)
			}
			if m, r := countWith(e.mem, 6, mergedMark), countWith(e.mem, 6, refusedMark); m != 1 || r != 0 {
				t.Errorf("%d merge comments, %d refusals", m, r)
			}
			if n := countWith(e.mem, 5, "ai-harness:auto-started #8"); n != 1 || len(e.runner.tasks) != 1 {
				t.Errorf("part #8: %d start comments, %d agent runs, want one of each", n, len(e.runner.tasks))
			}
		})
	}
}

// EC-8: a person's merge just before the engine's is followed up, with no comment that the engine merged.
func TestAPersonsMergeDuringTheCheckIsFollowedUp(t *testing.T) {
	e := newMergeEnv(t)
	e.f.beforeMerge = func() {
		if err := e.mem.MergeWithCommit(context.Background(), e.pr.Number, e.head(e.pr.Head)); err != nil {
			t.Fatal(err)
		}
	}
	e.check(6)
	if open, _ := state(t, e.mem, 6); open || countWith(e.mem, 6, mergedMark)+countWith(e.mem, 6, refusedMark) != 0 {
		t.Errorf("part open %t:\n%s", open, joinBodies(mustComments(t, e.mem, 6)))
	}
}

// AC-15, FR-14: the merge of the last part hands the whole feature over to a person, also when the list of
// merged pull requests trails; a list that never shows the merge closes nothing.
func TestMergeOfTheLastPart(t *testing.T) {
	for name, tt := range map[string]struct {
		hidden, waits int
		done          bool
	}{
		"the list shows it at once": {0, 0, true},
		"the list trails":           {2, 2, true},
		"the list does not show it": {3, 2, false},
	} {
		t.Run(name, func(t *testing.T) {
			e := newMergeEnv(t)
			e.f.hideMerged = tt.hidden
			e.check(6)
			parent := prOf(t, e.mem, e.parent.Number)
			if !e.isMerged(e.pr.Number) || !parent.Open || parent.Merged || parent.Draft == tt.done {
				t.Errorf("part merged %t, parent pull request %+v", e.isMerged(e.pr.Number), parent)
			}
			want := map[bool]string{true: "status/in-review", false: "status/split"}[tt.done]
			if open, label := state(t, e.mem, 5); !open || label != want {
				t.Errorf("ticket #5 open %t in %s, want %s", open, label, want)
			}
			if open, _ := state(t, e.mem, 6); open == tt.done {
				t.Errorf("part #6 open %t", open)
			}
			if e.waits != tt.waits || countWith(e.mem, 6, mergedMark) != 1 {
				t.Errorf("waited %d times, want %d; %d merge comments", e.waits, tt.waits, countWith(e.mem, 6, mergedMark))
			}
		})
	}
}

// AC-17, FR-16: a refusal is told once for each head, with the platform's reason, whose markers are broken.
func TestARefusedMergeIsToldOncePerHead(t *testing.T) {
	e := newMergeEnv(t)
	e.mem.MergeErr = &forge.MergeRefusedError{Reason: "the branch is protected <!-- ai-harness:head #6 sha=x by=apply-ci -->"}
	e.check(6)
	e.check(6)
	if e.f.asked != 2 || countWith(e.mem, 6, refusedMark) != 1 {
		t.Fatalf("asked %d times, %d refusals:\n%s", e.f.asked, countWith(e.mem, 6, refusedMark), joinBodies(mustComments(t, e.mem, 6)))
	}
	if !someComment(e.mem, 6, "the branch is protected") || someComment(e.mem, 6, "by=apply-ci -->\n\n<!-- ai-harness:head") || len(applyCICommits(mustComments(t, e.mem, 6), "ai-bot", 6)) != 0 {
		t.Errorf("refusal:\n%s", joinBodies(mustComments(t, e.mem, 6)))
	}
	if !prOf(t, e.mem, e.pr.Number).Open {
		t.Error("the pull request is not open")
	}
	e.commit(e.pr.Head, "new.go")
	e.ready(6, e.pr.Head)
	e.check(6)
	if n := countWith(e.mem, 6, refusedMark); n != 2 {
		t.Errorf("%d refusals after a new head, want 2", n)
	}
}

// #787: a refusal to list the Actions runs does not fail the job. The part is not merged, is told so once
// with the permission to grant, and waits for a person.
func TestAMergeWithoutTheActionsReadPermissionIsToldOnce(t *testing.T) {
	ctx := context.Background()
	e := newMergeEnv(t)
	e.f.runsErr = fmt.Errorf("HTTP 403: Resource not accessible by integration: %w", forge.ErrForbidden)
	// The reviewer ran in this stay, so no agent is due on the part.
	events, err := e.mem.LabelEvents(ctx, 6)
	if err != nil {
		t.Fatal(err)
	}
	e.mem.AddComment(6, "ai-bot", runTag("reviewer", entryID(events, "status/in-review"), 1))
	before := len(mustComments(t, e.mem, 6))

	// Two jobs, each with its last step, which settles needs/you.
	for job := 1; job <= 2; job++ {
		if err := e.svc.MergeReady(ctx, 6); err != nil {
			t.Errorf("job %d: MergeReady = %v, want no error", job, err)
		}
		e.svc.SettleTickets(ctx, 6)
	}

	if e.f.asked != 0 || e.isMerged(e.pr.Number) {
		t.Errorf("%d merges asked, merged %t, want none: the CI cannot be read", e.f.asked, e.isMerged(e.pr.Number))
	}
	if added := mustComments(t, e.mem, 6)[before:]; len(added) != 1 {
		t.Errorf("%d new comments on the part, want 1:\n%s", len(added), joinBodies(added))
	} else if body := added[0].Body; !strings.Contains(body, "Actions") || !strings.Contains(body, "read") {
		t.Errorf("the comment does not name the Actions read permission:\n%s", body)
	}
	wantNeedsYou(t, e.mem, 6, true, "after the refusal")
}

// #787: the reconcile tells the part too, and only once, a new head included. The label holds from either
// value while the runs are refused, stays as it is when they fail for another cause, and the part is merged
// once the permission is granted.
func TestTheReconcileMergesOnceTheActionsPermissionIsGranted(t *testing.T) {
	const told = "ai-harness:runs-refused #6"
	e := newMergeEnv(t)
	restsInReview(t, e.mem, 6)
	e.f.runsErr = fmt.Errorf("HTTP 403: %w", forge.ErrForbidden)
	lastSteps(t, e.svc, e.copy.open)
	wantNeedsYou(t, e.mem, 6, false, "before the part is told")

	e.mustReconcile(true)
	e.commit(e.pr.Head, "new.go")
	e.ready(6, e.pr.Head)
	e.mustReconcile(true)
	lastSteps(t, e.svc, e.copy.open)
	if n := countWith(e.mem, 6, told); n != 1 || e.f.asked != 0 {
		t.Fatalf("%d comments, want 1; %d merges asked, want none:\n%s", n, e.f.asked, joinBodies(mustComments(t, e.mem, 6)))
	}
	for _, want := range []string{e.pr.URL, "**Actions**", "**Read-only**", "accept the new permission", "merge the pull request yourself"} {
		if !someComment(e.mem, 6, want) {
			t.Errorf("the comment lacks %q", want)
		}
	}
	wantNeedsYou(t, e.mem, 6, true, "once told")

	e.f.runsErr = errors.New("HTTP 502")
	if err := e.reconcile(true); err == nil {
		t.Error("another error reading the runs does not fail the reconcile")
	}
	lastSteps(t, e.svc, e.copy.open)
	wantNeedsYou(t, e.mem, 6, true, "an unknown answer")

	e.f.runsErr = nil
	lastSteps(t, e.svc, e.copy.open)
	wantNeedsYou(t, e.mem, 6, false, "once granted, the merge is the engine's")
	e.mustReconcile(true)
	if !e.isMerged(e.pr.Number) {
		t.Errorf("not merged once granted:\n%s", e.logs)
	}
}

// AC-18, EC-9: a passing cause posts nothing, and is logged and returned.
func TestAMergeThatFailsForAPassingCause(t *testing.T) {
	e := newMergeEnv(t)
	e.mem.MergeErr = errors.New("HTTP 502")
	before := len(e.mem.Comments[6])
	err := e.svc.MergeReady(context.Background(), 6)
	if !errors.Is(err, e.mem.MergeErr) || len(e.mem.Comments[6]) != before {
		t.Errorf("MergeReady = %v, %d comments, want %d", err, len(e.mem.Comments[6]), before)
	}
	if !strings.Contains(e.logs.String(), "level=ERROR") || !strings.Contains(e.logs.String(), "HTTP 502") {
		t.Errorf("not logged:\n%s", e.logs)
	}
}

// EC-9, FR-14: a call that fails after the platform merged is followed up in the job, with no comment.
func TestAMergeThatFailsButHappenedIsFollowedUp(t *testing.T) {
	e := newMergeEnv(t)
	addMergePart(t, e.mem, 8, 5, "status/todo", false)
	markBlockedBy(t, e.mem, 8, 6)
	e.mem.AddComment(5, "ai-bot", waitingMarker(8))
	e.f.afterErr = errors.New("HTTP 504")
	e.check(6)
	if open, _ := state(t, e.mem, 6); open || countWith(e.mem, 6, mergedMark)+countWith(e.mem, 6, refusedMark) != 0 {
		t.Errorf("part open %t:\n%s", open, joinBodies(mustComments(t, e.mem, 6)))
	}
	if _, label := state(t, e.mem, 8); label != "status/in-progress" {
		t.Errorf("the waiting part is in %s", label)
	}
	if !strings.Contains(e.logs.String(), "HTTP 504") {
		t.Errorf("not logged:\n%s", e.logs)
	}
}

// FR-14: a sibling that the merge leaves in conflict is resolved in the job where the platform starts none
// for the hand-off, and handed over where it does.
func TestAMergeResolvesTheConflictOfASibling(t *testing.T) {
	for name, tt := range map[string]struct {
		labelJobs bool
		runs      int
	}{
		"no label jobs": {false, 1},
		"label jobs":    {true, 0},
	} {
		t.Run(name, func(t *testing.T) {
			e := newMergeEnv(t)
			sibling := e.part(7, "status/in-review")
			e.svc.LabelJobs = tt.labelJobs
			e.copy.conflicts[sibling.Head] = []string{"a.go"}
			e.mem.SetMergeState(sibling.Number, forge.MergeConflict)
			e.work.merge, e.work.merges = gitops.MergeResult{Conflicts: []string{"a.go"}}, conflictIn("a.go")
			e.work.changed, e.work.edited, e.work.resumed = [][]string{{"a.go"}}, []string{"a.go"}, true
			e.runner.replies = []agent.Result{{Text: resolution}}
			e.check(6)
			if !e.isMerged(e.pr.Number) || len(e.runner.tasks) != tt.runs {
				t.Errorf("merged %t, %d agent runs, want %d:\n%s", e.isMerged(e.pr.Number), len(e.runner.tasks), tt.runs, e.logs)
			}
			if handed := strings.Contains(e.logs.String(), "conflict handed off to an agents job"); handed != tt.labelJobs {
				t.Errorf("handed off %t:\n%s", handed, e.logs)
			}
		})
	}
}

// A-4: the parent pull request of a part that was split again merges into its parent's branch.
func TestMergeOfAPartSplitAgain(t *testing.T) {
	ctx := context.Background()
	e := newMergeEnv(t)
	addMergePart(t, e.mem, 7, 5, "status/in-review", false)
	const own = "feature/7-part-7"
	if err := e.mem.CreateBranch(ctx, parentBranchOf5, own, "x", map[string]string{"seven.go": "7"}); err != nil {
		t.Fatal(err)
	}
	e.mem.AddComment(7, "ai-bot", fmt.Sprintf(parentBranchMarker, 7, own))
	pr, err := e.mem.CreatePullRequest(ctx, forge.PullRequest{Head: own, Base: parentBranchOf5, Body: "Closes #7"})
	if err != nil {
		t.Fatal(err)
	}
	e.ready(7, own)
	e.check(7)
	if !e.isMerged(pr.Number) {
		t.Errorf("not merged:\n%s", e.logs)
	}
}

// FR-10, TD-1: a part whose reviewer runs in another ticket's job is merged at the end of its run, and the
// waiting part this unblocks runs in the same job.
func TestRunOpenedMergesThePartsItReviewed(t *testing.T) {
	ctx := context.Background()
	e := newMergeEnv(t)
	e.mem.Comments[6], e.mem.Authors[6] = nil, nil // no approval yet
	e.work.head = e.head(e.pr.Head)
	addMergePart(t, e.mem, 8, 5, "status/todo", true) // the fake checkout pushes no branch
	markBlockedBy(t, e.mem, 8, 6)
	e.mem.AddComment(5, "ai-bot", waitingMarker(8))
	e.runner.replies = []agent.Result{{Text: "Fine.\n\nVERDICT: approve"}, {Text: "COMMIT: feat: x (#8)\n\nDid it."}}
	e.svc.opened = []openedPart{{ticket: 5, part: 6}}

	if err := e.svc.RunOpened(ctx); err != nil {
		t.Fatalf("RunOpened: %v\n%s", err, e.logs)
	}
	if !e.isMerged(e.pr.Number) || len(e.runner.tasks) < 2 || e.runner.agents[1].Name != "implementer" {
		t.Fatalf("merged %t, %d runs\n%s", e.isMerged(e.pr.Number), len(e.runner.tasks), e.logs)
	}
	// AC-25: the reviewer's closing messages say who merges.
	review := e.mem.Reviews[e.pr.Number][0].Body
	if !strings.HasPrefix(review, approveAutoHeading) || !someComment(e.mem, 6, "until the engine merges the pull request by itself") {
		t.Errorf("the review does not say that the engine merges:\n%s\n%s", review, joinBodies(mustComments(t, e.mem, 6)))
	}
}

// FR-10, TD-1: a merge after the job's last queued run may run the implementer on a sibling, to resolve its
// conflict; the sibling then gets its own check in the same job.
func TestRunOpenedChecksASiblingWhoseConflictItResolved(t *testing.T) {
	e := newMergeEnv(t)
	sibling := e.part(7, "status/in-review")
	events, err := e.mem.LabelEvents(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	// The sibling's reviewer ran for this stay: only the conflict is left (a due one starts too, #743).
	e.mem.AddComment(7, "ai-bot", "done\n\n"+runTag("reviewer", entryID(events, "status/in-review"), 1))
	e.mem.Comments[6], e.mem.Authors[6] = nil, nil // no approval yet
	e.work.head = e.head(e.pr.Head)
	e.svc.LabelJobs = false
	e.copy.conflicts[sibling.Head] = []string{"a.go"}
	e.mem.SetMergeState(sibling.Number, forge.MergeConflict)
	e.work.merge, e.work.merges = gitops.MergeResult{Conflicts: []string{"a.go"}}, conflictIn("a.go")
	e.work.changed, e.work.edited, e.work.resumed = [][]string{{"a.go"}}, []string{"a.go"}, true
	e.runner.replies = []agent.Result{{Text: "Fine.\n\nVERDICT: approve"}, {Text: resolution}}
	e.svc.opened = []openedPart{{ticket: 5, part: 6}}

	if err := e.svc.RunOpened(context.Background()); err != nil {
		t.Fatalf("RunOpened: %v\n%s", err, e.logs)
	}
	if !e.isMerged(e.pr.Number) || len(e.runner.tasks) != 2 {
		t.Fatalf("merged %t, %d agent runs, want 2:\n%s", e.isMerged(e.pr.Number), len(e.runner.tasks), e.logs)
	}
	checked := false
	for _, line := range strings.Split(e.logs.String(), "\n") {
		checked = checked || strings.Contains(line, `msg="part not merged by the engine"`) && strings.Contains(line, "issue=7 ")
	}
	if !checked || len(e.svc.ran) != 0 {
		t.Errorf("part #7 checked %t, tickets left to check %v:\n%s", checked, e.svc.ran, e.logs)
	}
}

// AC-25, FR-19: who merges, in the block and in the reviewer's closing message.
func TestTextsSayWhoMerges(t *testing.T) {
	const engine, person = "the engine merges the pull request by itself", "- Merge the pull request."
	for name, tt := range map[string]struct {
		change func(*mergeEnv)
		engine bool
		step   string
	}{
		"auto":                 {func(*mergeEnv) {}, true, engine},
		"standard":             {func(e *mergeEnv) { e.svc.States.Project.Autonomy = project.AutonomyStandard }, false, person},
		"guided":               {func(e *mergeEnv) { e.svc.States.Project.Autonomy = project.AutonomyGuided }, false, person},
		"another base":         {func(e *mergeEnv) { e.mem.Pulls[1].Base = "develop" }, false, condBase},
		"no branch recorded":   {func(e *mergeEnv) { e.mem.Comments[5] = nil }, false, condNoParent},
		"a ticket, not a part": {func(e *mergeEnv) { e.mem.LinkPart(6, 0) }, false, person},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			e := newMergeEnv(t)
			tt.change(e)
			e.svc.Merges = nil // the texts alone
			e.mem.Comments[6], e.mem.Authors[6] = nil, nil
			e.runner.replies = []agent.Result{{Text: "Fine.\n\nVERDICT: approve"}}
			if _, err := e.svc.RunState(ctx, 6); err != nil {
				t.Fatal(err)
			}
			// CI is over on the head: a pull request the engine does not merge waits for a person at once.
			// The fake checkout reviewed another commit than the head: approve the head.
			e.approve(6, e.head(e.pr.Head))
			e.svc.syncNext(ctx, 6)
			is := mustIssue(t, e.mem, 6)
			for _, step := range []string{engine, person, condBase, condNoParent} {
				if strings.Contains(is.Body, step) != (step == tt.step) {
					t.Errorf("the block must hold %q only:\n%s\n%s", tt.step, is.Body, e.logs)
				}
			}
			review, report := e.mem.Reviews[e.pr.Number][0].Body, joinBodies(mustComments(t, e.mem, 6))
			if strings.HasPrefix(review, approveAutoHeading) != tt.engine || strings.HasPrefix(review, approveHeading) == tt.engine {
				t.Errorf("review:\n%s", review)
			}
			if strings.Contains(report, "for a human to approve and merge") == tt.engine {
				t.Errorf("report:\n%s", report)
			}
		})
	}
}

// namedRunner records the names of the agents a runner ran.
type namedRunner struct {
	agent.Runner
	names []string
}

func (r *namedRunner) Run(ctx context.Context, req agent.Request) (agent.Result, error) {
	r.names = append(r.names, req.Agent.Name)
	return r.Runner.Run(ctx, req)
}

// scriptedRun is a run that TestAgentRunsNeverMerge starts, on a ticket.
type scriptedRun struct {
	mem    *forge.Memory
	svc    *Service
	ticket int64
	start  func(ctx context.Context) error
}

// stateRunOn is the run of the ticket's state agent.
func stateRunOn(mem *forge.Memory, svc *Service, ticket int64) scriptedRun {
	return scriptedRun{mem: mem, svc: svc, ticket: ticket, start: func(ctx context.Context) error {
		_, err := svc.RunState(ctx, ticket)
		return err
	}}
}

// runOnReadyPart is a run on part #6, which is ready to merge, by its state or by a command.
func runOnReadyPart(status, command, reply string) func(*testing.T) scriptedRun {
	return func(t *testing.T) scriptedRun {
		e := newMergeEnv(t)
		cfg, err := agent.Load(fsys(map[string]string{
			"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
			"agents/reviewer.yaml":    "name: reviewer\nprompt: p.md\ntools: { allow: [Read] }\ncan: { review: true }\n",
			"agents/assistant.yaml":   "name: assistant\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true }\n",
			decidePrompt:              "Decide.",
		}))
		if err != nil {
			t.Fatal(err)
		}
		e.svc.Agents = cfg
		addLabel(t, e.mem, 6, status)
		e.work.head = e.head(e.pr.Head) // what the reviewer approves
		e.work.merges, e.work.resumed = conflictIn("Makefile"), true
		e.runner.replies = slices.Repeat([]agent.Result{{Text: reply}}, 5)
		if command == "" {
			return stateRunOn(e.mem, e.svc, 6)
		}
		e.mem.AddComment(6, "dev", command)
		return scriptedRun{mem: e.mem, svc: e.svc, ticket: 6, start: func(ctx context.Context) error {
			_, err := e.svc.HandleIssue(ctx, 6)
			return err
		}}
	}
}

// NFR-1, AC-24: no run of any shipped agent reaches the merge. MergeReady logs the outcome of its check, so
// a run that calls it shows in the log, whatever holds the merge of its ticket; each row ends with such a
// call, which proves that it would show.
func TestAgentRunsNeverMerge(t *testing.T) {
	challenged := func(t *testing.T) scriptedRun {
		mem, svc := challengeSetup(t, &roleRunner{replies: map[string][]agent.Result{"refiner": {firstReport}, "challenger": {noFindings}}}, true)
		return stateRunOn(mem, svc, 5)
	}
	tests := map[string]struct {
		agent string // must run
		setup func(*testing.T) scriptedRun
	}{
		"implementer":       {"implementer", runOnReadyPart("status/in-progress", "", "COMMIT: feat: x (#6)\n\nDid it.")},
		"reviewer":          {"reviewer", runOnReadyPart("status/in-review", "", "Fine.\n\nVERDICT: approve")},
		"resolve-conflicts": {"implementer", runOnReadyPart("status/in-review", "/ai resolve-conflicts", "Makefile: kept both")},
		"ask":               {"assistant", runOnReadyPart("status/in-review", "/ai ask what is left?", "nothing")},
		"refiner":           {"refiner", challenged},
		"challenger":        {"challenger", challenged},
		"ux-critic": {uxCriticAgent, func(t *testing.T) scriptedRun {
			mem, svc := verdictSetup(t, &roleRunner{replies: map[string][]agent.Result{
				"refiner": {uxReportOf("light — one more column")}, uxCriticAgent: {reply("CRITIQUE: none", 0.25)},
			}}, 9, originalRequest)
			cfg, err := agent.Load(fsys(map[string]string{
				"agents/refiner.yaml":   "name: refiner\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, refine: true }\n",
				"agents/ux-critic.yaml": "name: ux-critic\nprompt: p.md\ntools: { allow: [Read] }\n",
			}))
			if err != nil {
				t.Fatal(err)
			}
			svc.Agents, svc.Dir, svc.States.Project.Refinement.UX = cfg, t.TempDir(), true
			return stateRunOn(mem, svc, 5)
		}},
		"designer": {"designer", func(t *testing.T) scriptedRun {
			mem, svc, runner, _ := pictureSetup(t, "")
			runner.steps = []runStep{{res: designerReply("first")}}
			return stateRunOn(mem, svc, 5)
		}},
		"architect": {"architect", func(t *testing.T) scriptedRun {
			runner := &scriptRunner{replies: slices.Repeat([]agent.Result{{Text: "a design"}}, 5)}
			mem, svc := autoSetup(t, runner, "feature@11", "status/architecture", splitBody2(), project.AutonomyAuto)
			return stateRunOn(mem, svc, 5)
		}},
		"reproducer": {"reproducer", func(t *testing.T) scriptedRun {
			runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: test: reproduce it (#9)\n\nAdds TestBug.\nTEST: fails go test ./counter -run TestBug"}}}
			mem, svc, _ := bugSetup(t, runner, &fakeWork{changed: [][]string{{"counter/counter_test.go"}}})
			return stateRunOn(mem, svc, 9)
		}},
		"retro": {RetroAgent, func(t *testing.T) scriptedRun {
			mem, svc := retroSetup(t, &retroRunner{replies: []retroReply{retroSays("RETRO: none — nothing recurred")}})
			svc.States = &StateRunner{Catalog: featureV7(t)} // without it, MergeReady checks nothing
			return scriptedRun{mem: mem, svc: svc, ticket: retroDigest, start: func(ctx context.Context) error {
				return svc.Retro(ctx, retroDigest, retroInput(), false).Err
			}}
		}},
	}
	covered := map[string]bool{}
	for name, tt := range tests {
		covered[tt.agent] = true
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			r := tt.setup(t)
			f, runner, logs := &mergeForge{Memory: r.mem}, &namedRunner{Runner: r.svc.Runner}, &bytes.Buffer{}
			r.svc.T, r.svc.Merges, r.svc.Runner = f, f, runner
			r.svc.Log = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

			if err := r.start(ctx); err != nil {
				t.Fatal(err)
			}

			const checked = "merged by the engine"
			if !slices.Contains(runner.names, tt.agent) {
				t.Fatalf("ran %v, want %s:\n%s", runner.names, tt.agent, logs)
			}
			if f.asked != 0 || strings.Contains(logs.String(), checked) {
				t.Errorf("the run reached the merge, %d merges asked:\n%s", f.asked, logs)
			}
			if err := r.svc.MergeReady(ctx, r.ticket); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(logs.String(), checked) {
				t.Errorf("a check of the merge does not show in the log:\n%s", logs)
			}
		})
	}
	shipped, err := filepath.Glob("../../harness/agents/*.yaml")
	if err != nil || len(shipped) == 0 {
		t.Fatalf("shipped agents: %v, %v", shipped, err)
	}
	for _, path := range shipped {
		if name := strings.TrimSuffix(filepath.Base(path), ".yaml"); !covered[name] {
			t.Errorf("no row runs the agent %s", name)
		}
	}
}

// TD-10: neutralise breaks the marks of these comments in agent and person text.
func TestNeutraliseBreaksTheMergeMarks(t *testing.T) {
	text := fmt.Sprintf(partMergedFmt+mergeRefusedFmt+runsRefusedFmt, 6, 901, shaA, 6, shaA, 6)
	if got := neutralise(text); strings.Contains(got, mergedMark) || strings.Contains(got, refusedMark) || strings.Contains(got, "ai-harness:runs-refused") {
		t.Errorf("neutralise = %q", got)
	}
}
