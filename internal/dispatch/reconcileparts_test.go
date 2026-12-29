package dispatch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// reconcile runs the reconcile's steps on the parts, in the order of cmd/harness (reconcileParts), with a
// service of its own, which runs no agent.
func (e *mergeEnv) reconcile(labelJobs bool) error {
	ctx := context.Background()
	svc := &Service{
		T: e.f, Merges: e.f, Agents: e.svc.Agents, Bot: e.svc.Bot, Log: e.svc.Log, Repo: e.svc.Repo,
		AllowedUsers: e.svc.AllowedUsers, LabelJobs: labelJobs, Wait: e.svc.Wait,
		States: &StateRunner{Catalog: e.svc.States.Catalog, Project: e.svc.States.Project},
	}
	shared, closeAll := ShareCopy(e.copy.open)
	defer closeAll()
	pd := PartsDone{T: e.f, Catalog: svc.States.Catalog, Copy: shared, Log: svc.Log}
	return errors.Join(pd.CloseMerged(ctx), svc.MergeReadyParts(ctx, shared), pd.CatchUp(ctx), pd.CheckOpen(ctx), svc.StartWaitingParts(ctx))
}

func (e *mergeEnv) mustReconcile(labelJobs bool) {
	e.t.Helper()
	if err := e.reconcile(labelJobs); err != nil {
		e.t.Fatalf("reconcile: %v\n%s", err, e.logs)
	}
}

// waiting adds part n, in Todo and recorded as waiting for the blockers. As after the engine's split, the
// comment that holds the record is older than the part.
func (e *mergeEnv) waiting(n int64, blockers ...int64) {
	e.t.Helper()
	addMergePart(e.t, e.mem, n, 5, "status/todo", false)
	markBlockedBy(e.t, e.mem, n, blockers...)
	e.mem.AddComment(5, "ai-bot", waitingMarker(n))
	e.recordedAt(e.mem.Events[n][0].CreatedAt.Add(-time.Minute))
}

// recordedAt dates the last comment of #5, the waiting record, on the clock of the label events, which the
// memory forge keeps apart from that of the comments.
func (e *mergeEnv) recordedAt(at time.Time) {
	e.mem.SetCreated(5, len(e.mem.Comments[5])-1, at)
}

// startedAndMovedBack moves part n to In Progress, then back to Todo.
func (e *mergeEnv) startedAndMovedBack(n int64) {
	e.t.Helper()
	addLabel(e.t, e.mem, n, "status/in-progress")
	addLabel(e.t, e.mem, n, "status/todo")
}

// lastEvent is the time of part n's last label change.
func (e *mergeEnv) lastEvent(n int64) time.Time {
	events := e.mem.Events[n]
	return events[len(events)-1].CreatedAt
}

// mergeOnly merges part #6 as a job that stops right after the merge.
func (e *mergeEnv) mergeOnly() {
	e.t.Helper()
	if err := e.mem.MergePullRequest(context.Background(), e.pr.Number, e.head(e.pr.Head)); err != nil {
		e.t.Fatal(err)
	}
}

func (e *mergeEnv) wantStatus(n int64, want string) {
	e.t.Helper()
	if got := statusOfIssue(e.t, e.mem, n); got != want {
		e.t.Errorf("#%d is in %s, want %s\n%s", n, got, want, e.logs)
	}
}

const startedMark = "ai-harness:auto-started #8"

// AC-3, FR-10: the merge follows the condition that clears, with no command.
func TestReconcileMergesOnceCIPasses(t *testing.T) {
	e := newMergeEnv(t)
	e.ci(e.head(e.pr.Head), "")
	e.mustReconcile(true)
	if e.isMerged(e.pr.Number) {
		t.Fatal("merged while CI runs")
	}
	for _, want := range []string{"issue=6", fmt.Sprintf("pull=%d", e.pr.Number), "head=" + e.head(e.pr.Head), condCI} { // NFR-7
		if !strings.Contains(e.logs.String(), want) {
			t.Errorf("the log lacks %q:\n%s", want, e.logs)
		}
	}
	e.ci(e.head(e.pr.Head), forge.RunSuccess)
	e.mustReconcile(true)
	if !e.isMerged(e.pr.Number) || countWith(e.mem, 6, mergedMark) != 1 {
		t.Errorf("merged %t, %d merge comments:\n%s", e.isMerged(e.pr.Number), countWith(e.mem, 6, mergedMark), e.logs)
	}
	// It was the last part: Parts done hands the feature over (FR-14).
	e.wantStatus(5, "status/in-review")
}

// AC-14, AC-28, FR-14: with no label jobs, the pass that merges leaves the waiting part to the agents job of
// the merged pull request, and a later one starts it with a comment that says how to run its agent.
func TestReconcileWithoutLabelJobs(t *testing.T) {
	e := newMergeEnv(t)
	sibling := e.part(7, "status/in-progress")
	e.waiting(8, 6)

	e.mustReconcile(false)
	if open, _ := state(t, e.mem, 6); open || !e.isMerged(e.pr.Number) {
		t.Fatalf("part open %t, merged %t:\n%s", open, e.isMerged(e.pr.Number), e.logs)
	}
	if !slices.Equal(e.copy.pushed, []string{sibling.Head}) {
		t.Errorf("caught up %v, want %s", e.copy.pushed, sibling.Head)
	}
	e.wantStatus(8, "status/todo")
	if n := countWith(e.mem, 5, startedMark); n != 0 {
		t.Errorf("%d start comments in the pass that merged", n)
	}

	for range 2 { // the third pass finds nothing left to do
		e.mustReconcile(false)
		e.wantStatus(8, "status/in-progress")
		if n := countWith(e.mem, 5, startedMark); n != 1 || !someComment(e.mem, 5, "comment `/ai retry` on #8 to start the `implementer` agent") {
			t.Errorf("%d start comments:\n%s", n, joinBodies(mustComments(t, e.mem, 5)))
		}
	}
}

// AC-27: the agents job of the pull request that the reconcile merged starts the part left in place.
func TestAgentsJobStartsThePartTheReconcileLeft(t *testing.T) {
	e := newMergeEnv(t)
	e.waiting(8, 6)
	e.runner.replies = []agent.Result{{Text: "COMMIT: feat: x (#8)\n\nDid it."}}
	e.mustReconcile(false)

	e.svc.Merges = nil // #8's own round ends in review; its merge is not the point
	agentsJob(t, e.svc, e.pr.Number)

	if len(e.runner.tasks) == 0 || e.runner.agents[0].Name != "implementer" || countWith(e.mem, 5, startedMark) != 1 {
		t.Errorf("%d agent runs, %d start comments:\n%s", len(e.runner.tasks), countWith(e.mem, 5, startedMark), e.logs)
	}
	if statusOfIssue(t, e.mem, 8) == "status/todo" {
		t.Error("part #8 stayed in Todo")
	}
}

// AC-29: where a label change starts a job, the waiting part moves in the pass that merges.
func TestReconcileWithLabelJobs(t *testing.T) {
	e := newMergeEnv(t)
	e.waiting(8, 6)
	e.mustReconcile(true)
	e.wantStatus(8, "status/in-progress")
	if countWith(e.mem, 5, startedMark) != 1 || someComment(e.mem, 5, "/ai retry") || !someComment(e.mem, 5, "#6, the issues blocking part #8") {
		t.Errorf("start comment:\n%s", joinBodies(mustComments(t, e.mem, 5)))
	}
}

// AC-16, EC-11: the pass after a job that stopped right after its merge finishes the steps.
func TestReconcileFinishesAStoppedJob(t *testing.T) {
	for _, labelJobs := range []bool{true, false} {
		t.Run(fmt.Sprintf("label jobs %t", labelJobs), func(t *testing.T) {
			e := newMergeEnv(t)
			e.waiting(8, 6)
			e.mergeOnly()
			e.mustReconcile(labelJobs)
			if open, _ := state(t, e.mem, 6); open {
				t.Error("part #6 is open")
			}
			e.wantStatus(8, "status/in-progress")
		})
	}
}

// AC-17, FR-16, EC-10: one comment for a head the platform refuses, then the merge once it allows it.
func TestReconcileTriesARefusedMergeAgain(t *testing.T) {
	e := newMergeEnv(t)
	e.mem.MergeErr = &forge.MergeRefusedError{Reason: "the branch is protected"}
	e.mustReconcile(true)
	e.mustReconcile(true)
	if e.f.asked != 2 || countWith(e.mem, 6, refusedMark) != 1 || !someComment(e.mem, 6, "the branch is protected") {
		t.Fatalf("asked %d times:\n%s", e.f.asked, joinBodies(mustComments(t, e.mem, 6)))
	}
	e.mem.MergeErr = nil
	e.mustReconcile(true)
	if !e.isMerged(e.pr.Number) {
		t.Errorf("not merged once allowed:\n%s", e.logs)
	}
}

// AC-18, NFR-4, EC-9: a part whose merge fails gets no comment, and the others are still merged.
func TestReconcileGoesOnAfterAFailedMerge(t *testing.T) {
	e := newMergeEnv(t)
	second := e.part(7, "status/in-review")
	e.ready(7, second.Head)
	failure := errors.New("HTTP 502")
	e.mem.MergeErr = failure
	e.f.afterRefusal = func() { e.mem.MergeErr = nil } // the first call only

	err := e.reconcile(true)

	if !errors.Is(err, failure) || !strings.Contains(e.logs.String(), "HTTP 502") {
		t.Errorf("reconcile = %v\n%s", err, e.logs)
	}
	// The catch-up after #7's merge records its push on #6: only the comments of a merge are not due.
	if countWith(e.mem, 6, mergedMark)+countWith(e.mem, 6, refusedMark) != 0 || someComment(e.mem, 6, "502") {
		t.Errorf("comments on #6:\n%s", joinBodies(mustComments(t, e.mem, 6)))
	}
	if e.isMerged(e.pr.Number) || !e.isMerged(second.Number) {
		t.Errorf("#6 merged %t, #7 merged %t\n%s", e.isMerged(e.pr.Number), e.isMerged(second.Number), e.logs)
	}
}

// AC-23, NFR-5: a working copy is opened only for a part that meets every condition of the platform and
// whose head is not the approved commit.
func TestReconcileOpensACopyOnlyForTheApproval(t *testing.T) {
	e := newMergeEnv(t)
	second := e.part(7, "status/in-review")
	e.ready(7, second.Head)
	e.ci(e.commit(e.pr.Head, "late.go"), "")                                // another head, CI running
	e.mem.AddReview(second.Number, "dev", forge.ReviewRequestChanges, "no") // the approved head, held
	e.mustReconcile(true)
	if e.copy.opened != 0 || e.f.asked != 0 {
		t.Fatalf("%d copies opened, %d merges asked:\n%s", e.copy.opened, e.f.asked, e.logs)
	}
	e.ci(e.head(e.pr.Head), forge.RunSuccess)
	e.mustReconcile(true)
	if e.copy.opened != 1 || e.copy.closed != 1 || !strings.Contains(e.logs.String(), condNotApproved) {
		t.Errorf("%d copies opened, %d closed, want 1:\n%s", e.copy.opened, e.copy.closed, e.logs)
	}
}

// NFR-3: an agents job that merges the part while the reconcile is about to gives one merge, one comment of
// each kind and one run of the waiting part.
func TestReconcileAndAgentsJobMergeOnce(t *testing.T) {
	e := newMergeEnv(t)
	e.waiting(8, 6)
	e.mem.SetFile(BranchName(8, "part 8"), "work.txt", "work") // the fake checkout pushes no branch
	e.runner.replies = []agent.Result{{Text: "COMMIT: feat: x (#8)\n\nDid it."}}
	e.f.beforeMerge = func() {
		e.check(6)
		e.svc.Merges = nil
		if err := e.svc.RunOpened(context.Background()); err != nil {
			t.Error(err)
		}
	}
	e.mustReconcile(true)
	if m, r, s := countWith(e.mem, 6, mergedMark), countWith(e.mem, 6, refusedMark), countWith(e.mem, 5, startedMark); m != 1 || r != 0 || s != 1 {
		t.Errorf("%d merge comments, %d refusals, %d starts", m, r, s)
	}
	implementer := 0
	for _, a := range e.runner.agents {
		if a.Name == "implementer" {
			implementer++
		}
	}
	if implementer != 1 {
		t.Errorf("%d implementer runs, want 1", implementer)
	}
}

// A list of merged pull requests that trails leaves the close to the next pass; no waiting part starts.
func TestReconcileWaitsForTheMergedList(t *testing.T) {
	e := newMergeEnv(t)
	e.waiting(8, 6)
	e.f.hideMerged = 100
	e.mustReconcile(true)
	if open, _ := state(t, e.mem, 6); !open || !e.isMerged(e.pr.Number) {
		t.Fatalf("part open %t, merged %t", open, e.isMerged(e.pr.Number))
	}
	e.wantStatus(8, "status/todo")
	e.f.hideMerged = 0
	e.mustReconcile(true)
	if open, _ := state(t, e.mem, 6); open {
		t.Error("part #6 is open after the next pass")
	}
	e.wantStatus(8, "status/in-progress")
}

// TD-8: what the reconcile leaves in place, with no comment.
func TestReconcileLeavesAWaitingPart(t *testing.T) {
	ctx := context.Background()
	tests := map[string]func(e *mergeEnv){
		"standard": func(e *mergeEnv) { e.svc.States.Project.Autonomy = project.AutonomyStandard },
		"another blocker is open": func(e *mergeEnv) {
			e.mem.AddIssue(20, true)
			markBlockedBy(e.t, e.mem, 8, 20)
		},
		"another blocker closed without a merge": func(e *mergeEnv) {
			e.mem.AddIssue(20, false)
			markBlockedBy(e.t, e.mem, 8, 20)
		},
		"no record": func(e *mergeEnv) {
			e.mem.Comments[5][len(e.mem.Comments[5])-1] = "nothing"
		},
		"the split ticket is ignored":             func(e *mergeEnv) { addLabel(e.t, e.mem, 5, labelIgnore) },
		"a person started it, then moved it back": func(e *mergeEnv) { e.startedAndMovedBack(8) },
		"the same, recorded by a reply newer than the part": func(e *mergeEnv) {
			e.recordedAt(e.lastEvent(8))
			e.startedAndMovedBack(8)
		},
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			e := newMergeEnv(t)
			e.waiting(8, 6)
			e.mergeOnly()
			change(e)
			if err := e.mem.CloseIssue(ctx, 6); err != nil {
				t.Fatal(err)
			}
			e.mustReconcile(true)
			e.wantStatus(8, "status/todo")
			if countWith(e.mem, 5, startedMark) != 0 || len(e.mem.Comments[8]) != 0 {
				t.Errorf("comments:\n%s\n%s", joinBodies(mustComments(t, e.mem, 5)), joinBodies(mustComments(t, e.mem, 8)))
			}
		})
	}
}

// FR-14, EC-11: a part recorded by the engine's own split starts, though the comment that holds the record,
// the claim of the architect's round, was posted before the part existed.
func TestReconcileStartsAPartOfTheEnginesSplit(t *testing.T) {
	ctx := context.Background()
	mem, svc, report, _ := splitRound(t, "feature@10", project.AutonomyAuto, cleanDesign, threeParts(), nil)
	split := parts(t, mem)
	a, b := split["A"].Number, split["B"].Number
	i := slices.Index(mem.Comments[5], report)
	if i < 0 || !strings.Contains(report, waitingMarker(b)) {
		t.Fatalf("the round's report does not record #%d:\n%s", b, report)
	}
	mem.SetCreated(5, i, mem.Events[b][0].CreatedAt.Add(-time.Minute))
	mem.Pulls = append(mem.Pulls, forge.PullRequest{Number: 900, Head: BranchName(a, "A"), Base: parentBranchOf5, Body: fmt.Sprintf("Refs #%d", a), Merged: true})
	if err := mem.CloseIssue(ctx, a); err != nil {
		t.Fatal(err)
	}

	reconcile := &Service{T: mem, Agents: svc.Agents, Bot: svc.Bot, Log: svc.Log, Repo: svc.Repo, LabelJobs: true, States: svc.States}
	if err := reconcile.StartWaitingParts(ctx); err != nil {
		t.Fatal(err)
	}
	if got := statusOfIssue(t, mem, b); got != "status/in-progress" {
		t.Errorf("part #%d is in %s, want status/in-progress", b, got)
	}
}

// A part moved back before its record was posted waits by that record: the reconcile starts it.
func TestReconcileStartsAPartRecordedAfterItCameBack(t *testing.T) {
	e := newMergeEnv(t)
	e.waiting(8, 6)
	e.startedAndMovedBack(8)
	e.recordedAt(e.lastEvent(8))
	e.mergeOnly()
	e.mustReconcile(true)
	e.wantStatus(8, "status/in-progress")
}

// A paused waiting part moves, and its comment asks for `/ai resume` rather than `/ai retry`.
func TestReconcileStartsAPausedPartWithoutItsAgent(t *testing.T) {
	e := newMergeEnv(t)
	e.waiting(8, 6)
	addLabel(t, e.mem, 8, labelPaused)
	e.mergeOnly()
	e.mustReconcile(false)
	e.wantStatus(8, "status/in-progress")
	if !someComment(e.mem, 5, "`/ai resume` on it") || someComment(e.mem, 5, "/ai retry") {
		t.Errorf("comments:\n%s", joinBodies(mustComments(t, e.mem, 5)))
	}
}
