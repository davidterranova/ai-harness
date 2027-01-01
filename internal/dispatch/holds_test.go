package dispatch

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// stepOf is the expected next step of the description of ticket n.
func stepOf(t *testing.T, mem *forge.Memory, n int64) string {
	t.Helper()
	_, rest, ok := strings.Cut(mustIssue(t, mem, n).Body, "**Expected next step:**\n\n")
	if !ok {
		t.Fatalf("#%d has no expected step:\n%s", n, mustIssue(t, mem, n).Body)
	}
	step, _, _ := strings.Cut(rest, "\n**Other commands**")
	return step
}

// wantStep checks the step of ticket n: what it holds, and that it starts with "Wait" or not.
func wantStep(t *testing.T, mem *forge.Memory, n int64, waits bool, holds ...string) {
	t.Helper()
	step := stepOf(t, mem, n)
	if strings.HasPrefix(step, "- Wait") != waits {
		t.Errorf("starts with Wait: %t, want %t:\n%s", !waits, waits, step)
	}
	for _, want := range holds {
		if !strings.Contains(step, want) {
			t.Errorf("the step lacks %q:\n%s", want, step)
		}
	}
}

// endedRun gives the head sha a run of ci.yaml that ended with conclusion, whose job e2e ended so at 10:42 UTC.
func endedRun(mem *forge.Memory, id int64, sha, conclusion, jobURL string) {
	mem.SetRun(forge.Run{ID: id, Status: forge.RunCompleted, Conclusion: conclusion, Commit: sha, Workflow: "ci.yaml", URL: fmt.Sprintf("https://git/runs/%d", id)})
	mem.SetJobs(id, []forge.Job{
		{ID: id*10 + 1, RunID: id, Name: "lint", Status: forge.RunCompleted, Conclusion: forge.RunSuccess},
		{ID: id*10 + 2, RunID: id, Name: "e2e", Status: forge.RunCompleted, Conclusion: conclusion, URL: jobURL, Completed: time.Date(2026, 12, 20, 10, 42, 7, 0, time.UTC)},
	})
}

const e2eJob = "https://git/jobs/e2e"

// restingPart is part #6 under `auto`, at rest in review and ready to merge.
func restingPart(t *testing.T) *mergeEnv {
	t.Helper()
	e := newMergeEnv(t)
	restsInReview(t, e.mem, 6)
	return e
}

// change edits the pull request of the part.
func (e *mergeEnv) change(edit func(*forge.PullRequest)) {
	for i := range e.mem.Pulls {
		if e.mem.Pulls[i].Number == e.pr.Number {
			edit(&e.mem.Pulls[i])
		}
	}
}

func (e *mergeEnv) endedRun(conclusion, jobURL string) {
	e.runs++
	endedRun(e.mem, e.runs, e.head(e.pr.Head), conclusion, jobURL)
}

// reviewerDue takes back the reviewer's run on the part; starts tells whether a job starts the next one.
func (e *mergeEnv) reviewerDue(starts bool) {
	e.svc.LabelJobs = starts
	e.mem.Comments[6], e.mem.Authors[6] = nil, nil
}

// behind moves the parent branch, on a part whose merge is not due.
func (e *mergeEnv) behind() {
	e.approve(6, "")
	e.commit(parentBranchOf5, "other.go")
}

// updateConflicts is behind with the note that the parent branch conflicts, where a job would resolve it.
func (e *mergeEnv) updateConflicts() {
	e.svc.LabelJobs = true
	e.behind()
	e.mem.AddComment(6, "ai-bot", "merging it into `x` "+parentConflictsIn+" `a.go`\n\n"+fmt.Sprintf(parentMergeMarker, 6, parentBranchOf5, e.head(parentBranchOf5)))
}

// AC-1, AC-2, AC-10, AC-13, AC-14, AC-20, NFR-4, EC-3 to EC-5: a part the engine merges, held by each row of the
// table, after the last step of the reconcile.
func TestTheStepNamesWhatHoldsAPart(t *testing.T) {
	const byHand = "merge the pull request by hand"
	tests := map[string]struct {
		arrange      func(*mergeEnv)
		label, waits bool
		holds        []string
	}{
		"EC-3: HARNESS_PAUSED": {arrange: func(e *mergeEnv) { e.svc.KillSwitch = KillSwitchOn },
			holds: []string{"`HARNESS_PAUSED` pauses the harness", "clear the variable", byHand}},
		"FR-6: HARNESS_PAUSED, the reviewer is due": {arrange: func(e *mergeEnv) { e.reviewerDue(true); e.svc.KillSwitch = KillSwitchOn },
			holds: []string{"the reviewer, which is due, does not start", "clear the variable, then comment `/ai retry`", byHand}},
		"FR-6: HARNESS_PAUSED, no job starts the reviewer": {arrange: func(e *mergeEnv) { e.reviewerDue(false); e.svc.KillSwitch = KillSwitchOn }, label: true,
			holds: []string{"the reviewer, which is due, does not start", "clear the variable"}},
		"FR-6: HARNESS_PAUSED, the update conflicts": {arrange: func(e *mergeEnv) { e.updateConflicts(); e.svc.KillSwitch = KillSwitchOn },
			holds: []string{"no run resolves the conflict", "clear the variable, or resolve the conflict by hand"}},
		"HARNESS_PAUSED leaves a clean update": {arrange: func(e *mergeEnv) { e.behind(); e.svc.KillSwitch = KillSwitchOn }, waits: true,
			holds: []string{"the parent branch moved"}},
		"EC-2: the job does not know HARNESS_PAUSED": {arrange: func(*mergeEnv) {}, waits: true, holds: []string{"the merge is due"}},
		"a ticket above is ignored": {arrange: func(e *mergeEnv) { addLabel(e.t, e.mem, 5, labelIgnore) }, label: true,
			holds: []string{"`harness/ignore`", "(#5)", "remove the label there", byHand}},
		"no parent branch recorded": {arrange: func(e *mergeEnv) { e.mem.Comments[5] = nil }, label: true,
			holds: []string{condNoParent, "(#5)", "check the parent branch", byHand}},
		"the parent branch is gone": {arrange: func(e *mergeEnv) { e.mem.RemoveBranch(parentBranchOf5) }, label: true,
			holds: []string{condParentGone, "(#5)", "check the parent branch"}},
		"no open pull request": {arrange: func(e *mergeEnv) { e.change(func(p *forge.PullRequest) { p.Open = false }) }, label: true,
			holds: []string{"no open pull request", "`/ai retry`, or open one"}},
		"a person's pull request": {arrange: func(e *mergeEnv) { e.change(func(p *forge.PullRequest) { p.Author = "dev" }) }, label: true,
			holds: []string{condNotOurs, "#", "`" + parentBranchOf5 + "` as its base"}},
		"another base": {arrange: func(e *mergeEnv) { e.change(func(p *forge.PullRequest) { p.Base = "main" }) }, label: true,
			holds: []string{condBase, "`" + parentBranchOf5 + "` as its base"}},
		"a conflict": {arrange: func(e *mergeEnv) {
			e.mem.SetMergeState(e.pr.Number, forge.MergeConflict)
			e.copy.conflicts[e.pr.Head] = []string{"a.go"}
		}, label: true, holds: []string{"conflicts with its base", "`/ai resolve-conflicts`"}},
		"merge state not computed": {arrange: func(e *mergeEnv) { e.mem.SetMergeState(e.pr.Number, forge.MergeUnknown) }, waits: true,
			holds: []string{"has not computed yet"}},
		"AC-20: a conflict the trial merge does not find": {arrange: func(e *mergeEnv) { e.mem.SetMergeState(e.pr.Number, forge.MergeConflict) }, waits: true,
			holds: []string{"the engine's trial merge does not find", "push to the part's branch, which makes it check again", byHand}},
		"AC-10: CI runs": {arrange: func(e *mergeEnv) {
			e.mem.SetRun(forge.Run{ID: 900, Status: forge.RunInProgress, Commit: e.head(e.pr.Head), Workflow: "ci.yaml", URL: "https://git/runs/900"})
		}, waits: true, holds: []string{"CI runs: workflow `ci.yaml`", "[the run](https://git/runs/900)"}},
		"AC-14: the head moved": {arrange: func(e *mergeEnv) {
			e.mem.SetFile(e.pr.Head, ".gitea/workflows/ci.yaml", ciWorkflow)
			e.commit(e.pr.Head, "new.go")
		}, waits: true, holds: []string{"CI has not started"}},
		"AC-1: CI was cancelled": {arrange: func(e *mergeEnv) { e.endedRun(forge.RunCancelled, e2eJob) }, label: true,
			holds: []string{"CI was cancelled: workflow `ci.yaml`, job `e2e`, since 2026-12-20 10:42 UTC", "[the job](" + e2eJob + ")", "check the runner, then rerun the job"}},
		"AC-13: a job with no link": {arrange: func(e *mergeEnv) { e.endedRun(forge.RunCancelled, "") }, label: true,
			holds: []string{"job `e2e`", "[the run](https://git/runs/"}},
		"CI failed": {arrange: func(e *mergeEnv) { e.endedRun(forge.RunFailure, e2eJob) }, label: true,
			holds: []string{"CI failed: workflow `ci.yaml`, job `e2e`", e2eJob, "`/ai fix`"}},
		"startup_failure": {arrange: func(e *mergeEnv) { e.endedRun("startup_failure", e2eJob) }, label: true,
			holds: []string{"`startup_failure`: workflow `ci.yaml`, job `e2e`, since 2026-12-20 10:42 UTC", "[the run]", "correct the workflow file"}},
		"action_required": {arrange: func(e *mergeEnv) { e.endedRun("action_required", e2eJob) }, label: true,
			holds: []string{"`action_required`: workflow `ci.yaml`", "[the run]", "approve it"}},
		"an unknown result": {arrange: func(e *mergeEnv) { e.endedRun("a_new_one", e2eJob) }, label: true,
			holds: []string{"`a_new_one`", "read its message"}},
		"the runs are refused": {arrange: func(e *mergeEnv) {
			e.f.runsErr = forge.ErrForbidden
			e.mem.AddComment(6, "ai-bot", fmt.Sprintf(runsRefusedFmt, 6))
		}, label: true, holds: []string{"may not read the Actions runs", "#issuecomment-", "grant the permission", byHand}},
		"no approval": {arrange: func(e *mergeEnv) { e.approve(6, "") }, label: true, holds: []string{"No approval of the reviewer covers the head", "`/ai retry`", byHand}},
		"the platform refused the merge": {arrange: func(e *mergeEnv) {
			e.mem.AddComment(6, "ai-bot", fmt.Sprintf(mergeRefusedFmt, 6, e.head(e.pr.Head)))
		}, label: true, holds: []string{"refused the engine's merge", "#issuecomment-", "give the harness account the right", byHand}},
		"an update from the parent branch": {arrange: (*mergeEnv).behind, waits: true, holds: []string{"the parent branch moved"}},
		"an update that conflicts":         {arrange: (*mergeEnv).updateConflicts, waits: true, holds: []string{"the parent branch moved"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := restingPart(t)
			tt.arrange(e)
			lastSteps(t, e.svc, e.copy.open)
			wantNeedsYou(t, e.mem, 6, tt.label, "after the reconcile\n"+e.logs.String())
			wantStep(t, e.mem, 6, tt.waits, tt.holds...)
		})
	}
}

// AC-2, AC-3, AC-4, AC-9, AC-15, AC-16, FR-8, FR-9: the rows that apply to every ticket, on one that is no part.
func TestTheStepNamesWhatHoldsATicket(t *testing.T) {
	const merge = "- Merge the pull request."
	cancelled := func(e *restEnv) { endedRun(e.mem, 900, shaA, forge.RunCancelled, e2eJob) }
	review := func(e *restEnv) { e.mem.AddReview(e.pr.Number, "dev", forge.ReviewRequestChanges, "no") }
	fixDue := func(e *restEnv) {
		e.pushed(shaA, headByImplementer)
		e.approved(shaA)
		endedRun(e.mem, 900, shaA, forge.RunFailure, e2eJob)
	}
	conflict := func(e *restEnv) {
		e.svc.LabelJobs = true
		e.ci(shaA, forge.RunSuccess)
		e.mem.SetMergeState(e.pr.Number, forge.MergeConflict)
		e.copy.conflicts[e.pr.Head] = []string{"a.go"}
	}
	tests := map[string]struct {
		level       project.Autonomy
		arrange     func(*restEnv)
		waits       bool
		holds, not_ []string
	}{
		"AC-3: CI was cancelled": {arrange: cancelled, holds: []string{"CI was cancelled", "`e2e`"}, not_: []string{merge}},
		"AC-4: CI passed":        {arrange: func(e *restEnv) { e.ci(shaA, forge.RunSuccess) }, holds: []string{merge}},
		"AC-9: a request for changes and a cancelled CI": {arrange: func(e *restEnv) { cancelled(e); review(e) },
			holds: []string{"`dev` requests changes", "[the review](https://git/pulls/", "`/ai fix`", "have `dev` approve or dismiss"}, not_: []string{"cancelled", merge}},
		"a draft": {arrange: func(e *restEnv) { e.ci(shaA, forge.RunSuccess); e.mem.Pulls[0].Draft = true },
			holds: []string{"is a draft", "mark it ready"}, not_: []string{merge}},
		"a CI patch": {arrange: func(e *restEnv) {
			e.mem.AddComment(e.pr.Number, "ai-bot", ciSectionAt(ciChanges{ciFile: patchFor(ciFile, ciBefore, ciAfter)}, ""))
		}, holds: []string{"A CI patch waits", "[the patch](", "`/ai apply-ci ", "`/ai dismiss-ci "}, not_: []string{merge}},
		"an opt-in suite": {arrange: func(e *restEnv) { e.ci(shaA, ""); e.optIn("harness/agents/x.yaml") },
			holds: []string{"The opt-in suite `", "`/ai tests-run ", "`/ai dismiss-tests "}, not_: []string{merge}},
		"a fix round is due": {level: project.AutonomyAuto, waits: true, arrange: fixDue, holds: []string{"CI failed", "`e2e`", "starts a fix round"}},
		"FR-6: HARNESS_PAUSED, a fix round is due": {level: project.AutonomyAuto, arrange: func(e *restEnv) { fixDue(e); e.svc.KillSwitch = KillSwitchOn },
			holds: []string{"`HARNESS_PAUSED`", "no fix round starts", "clear the variable, or fix the cause by hand"}},
		"a resolution is due": {level: project.AutonomyAuto, waits: true, arrange: conflict, holds: []string{"conflicts with its base", "resolved by itself"}},
		"FR-6: HARNESS_PAUSED, a resolution is due": {level: project.AutonomyAuto, arrange: func(e *restEnv) { conflict(e); e.svc.KillSwitch = KillSwitchOn },
			holds: []string{"`HARNESS_PAUSED`", "no run resolves the conflict", "clear the variable, or resolve the conflict by hand"}},
		"EC-6: a fork, merge state not computed": {waits: true, arrange: func(e *restEnv) { e.mem.SetMergeState(e.pr.Number, forge.MergeUnknown); e.mem.Pulls[0].Fork = true },
			holds: []string{"has not computed yet"}},
		"EC-6: a fork, a conflict": {arrange: func(e *restEnv) { e.mem.SetMergeState(e.pr.Number, forge.MergeConflict); e.mem.Pulls[0].Fork = true },
			holds: []string{"could not be read"}, not_: []string{"conflict"}},
		"AC-15, EC-6: a fork, CI cancelled": {arrange: func(e *restEnv) { cancelled(e); e.mem.Pulls[0].Fork = true },
			holds: []string{"could not be read"}, not_: []string{"cancelled", merge}},
		"EC-6: a fork, a request for changes": {arrange: func(e *restEnv) { cancelled(e); review(e); e.mem.Pulls[0].Fork = true },
			holds: []string{"`dev` requests changes"}, not_: []string{"cancelled"}},
		"AC-16: ai/failed": {arrange: func(e *restEnv) { cancelled(e); addLabel(e.t, e.mem, 4, labelFailed) },
			holds: []string{"`ai/failed`: the last run failed"}, not_: []string{"cancelled"}},
		"AC-11: the runs fail": {arrange: func(e *restEnv) { e.f.commitRunsErr = errors.New("runs: 502") },
			holds: []string{"could not be read", "checked again at the next sync"}, not_: []string{merge, "CI"}},
		"a hold fails, on a person's turn": {arrange: func(e *restEnv) { e.ci(shaA, forge.RunSuccess); e.svc.T = unreadableReviews{e.f} },
			holds: []string{"could not be read"}, not_: []string{merge}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if tt.level == "" {
				tt.level = project.AutonomyStandard
			}
			e := newRestEnv(t, tt.level)
			tt.arrange(e)
			if name == "AC-16: ai/failed" { // the block of a label comes with the label
				e.svc.syncNext(context.Background(), 4)
			}
			lastSteps(t, e.svc, e.copy.open)
			wantStep(t, e.mem, 4, tt.waits, tt.holds...)
			for _, not := range tt.not_ {
				if step := stepOf(t, e.mem, 4); strings.Contains(step, not) {
					t.Errorf("the step holds %q:\n%s", not, step)
				}
			}
		})
	}
}

// unreadableReviews is a platform that does not give the reviews.
type unreadableReviews struct{ Forge }

func (unreadableReviews) ListReviews(context.Context, int64) ([]forge.Review, error) {
	return nil, errors.New("reviews: 502")
}

// TD-2: a ticket whose reviewer is due waits for it, or asks for it where no job starts it.
func TestTheStepWhileTheReviewerIsDue(t *testing.T) {
	for _, starts := range []bool{true, false} {
		t.Run(fmt.Sprintf("a job starts it: %t", starts), func(t *testing.T) {
			e := newRestEnv(t, project.AutonomyStandard)
			e.mem.Comments[4], e.mem.Authors[4] = nil, nil
			e.ci(shaA, forge.RunSuccess)
			e.svc.LabelJobs = starts
			lastSteps(t, e.svc, e.copy.open)
			wantNeedsYou(t, e.mem, 4, !starts, "the reviewer is due")
			wantStep(t, e.mem, 4, starts, "he reviewer is due")
			if got := strings.Contains(stepOf(t, e.mem, 4), "`/ai retry`"); got == starts {
				t.Errorf("names /ai retry: %t", got)
			}
		})
	}
}

// bodyWrites counts the writes of descriptions.
type bodyWrites struct {
	Forge
	writes int
}

func (f *bodyWrites) EditIssueBody(ctx context.Context, number int64, body string) error {
	f.writes++
	return f.Forge.EditIssueBody(ctx, number, body)
}

// AC-5 to AC-8, AC-18, FR-4, FR-10, NFR-1, NFR-3: what each reconcile writes as the hold stays, moves to a new
// head, and changes under the same label.
func TestTheBlockFollowsTheHold(t *testing.T) {
	e := newRestEnv(t, project.AutonomyStandard)
	writes := &bodyWrites{Forge: e.f}
	e.svc.T = writes
	old, err := nextactions.Apply("The ticket.", nextactions.Begin+"\n---\n- Merge the pull request.\n"+nextactions.End)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.mem.EditIssueBody(context.Background(), 4, old); err != nil {
		t.Fatal(err)
	}
	e.ci(shaA, forge.RunSuccess)
	e.mem.Pulls[0].Draft = true
	at := func(hour, minute, wantWrites int, holds ...string) {
		t.Helper()
		e.svc.Now = func() time.Time { return time.Date(2026, 12, 20, hour, minute, 0, 0, time.UTC) }
		writes.writes = 0
		lastSteps(t, e.svc, e.copy.open)
		wantNeedsYou(t, e.mem, 4, true, "always a person's turn")
		wantStep(t, e.mem, 4, false, holds...)
		if writes.writes != wantWrites {
			t.Errorf("at %d:%02d: %d writes of the description, want %d", hour, minute, writes.writes, wantWrites)
		}
	}
	at(9, 0, 1, "is a draft, since 2026-12-20 09:00 UTC")
	if body := mustIssue(t, e.mem, 4).Body; strings.Contains(body, "Merge the pull request") || !strings.HasPrefix(body, "The ticket.") {
		t.Errorf("AC-18: the old block is still there:\n%s", body)
	}
	at(9, 15, 0, "since 2026-12-20 09:00 UTC")
	at(9, 30, 0, "since 2026-12-20 09:00 UTC")
	e.f.heads[e.pr.Head] = shaB
	e.ci(shaB, forge.RunSuccess)
	at(9, 45, 1, "is a draft, since 2026-12-20 09:45 UTC")
	// What cannot be read names nothing, and keeps the time.
	e.f.commitRunsErr = errors.New("runs: 502")
	lastSteps(t, e.svc, e.copy.open)
	wantStep(t, e.mem, 4, false, "could not be read")
	e.f.commitRunsErr = nil
	at(10, 15, 1, "since 2026-12-20 09:45 UTC")

	e.mem.Pulls[0].Draft = false
	e.mem.AddReview(e.pr.Number, "dev", forge.ReviewRequestChanges, "no")
	endedRun(e.mem, 900, shaB, forge.RunCancelled, e2eJob)
	at(11, 0, 1, "`dev` requests changes")
	e.mem.DismissReview(e.pr.Number, e.mem.Reviews[e.pr.Number][0].ID)
	at(11, 15, 1, "CI was cancelled", "since 2026-12-20 10:42 UTC")
	at(11, 30, 0)
	if pull := mustIssue(t, e.mem, e.pr.Number).Body; !strings.Contains(pull, "CI was cancelled") || strings.Contains(pull, "ai-harness:hold") {
		t.Errorf("TD-3: the pull request's block:\n%s", pull)
	}
}

// FR-4: an ai/* label that comes and goes on the same head does not start the time of the hold again.
func TestAHoldKeepsItsTimeThroughARun(t *testing.T) {
	e := newRestEnv(t, project.AutonomyStandard)
	e.ci(shaA, forge.RunSuccess)
	e.mem.Pulls[0].Draft = true
	hour := 9
	e.svc.Now = func() time.Time { return time.Date(2026, 12, 20, hour, 0, 0, 0, time.UTC) }
	lastSteps(t, e.svc, e.copy.open)
	hour = 10
	addLabel(t, e.mem, 4, labelWorking)
	e.svc.syncNext(context.Background(), 4)
	if step := stepOf(t, e.mem, 4); strings.Contains(step, "is a draft") {
		t.Errorf("EC-7: the step of a ticket an agent works on:\n%s", step)
	}
	if err := e.mem.RemoveIssueLabel(context.Background(), 4, labelWorking); err != nil {
		t.Fatal(err)
	}
	lastSteps(t, e.svc, e.copy.open)
	wantStep(t, e.mem, 4, false, "is a draft, since 2026-12-20 09:00 UTC")
}

// firstGetFails is a platform that fails the first read of an issue.
type firstGetFails struct {
	Forge
	failed bool
}

func (f *firstGetFails) GetIssue(ctx context.Context, number int64) (forge.Issue, error) {
	if !f.failed {
		f.failed = true
		return forge.Issue{}, errors.New("issue: 502")
	}
	return f.Forge.GetIssue(ctx, number)
}

// EC-1, FR-7: a ticket that cannot be read for the label keeps it, and its step says so and keeps the time.
func TestTheStepWhenTheTicketCannotBeRead(t *testing.T) {
	e := newRestEnv(t, project.AutonomyStandard)
	e.ci(shaA, forge.RunSuccess)
	e.mem.Pulls[0].Draft = true
	lastSteps(t, e.svc, e.copy.open)
	e.svc.T = &firstGetFails{Forge: e.f}
	e.svc.syncNext(context.Background(), 4)
	wantNeedsYou(t, e.mem, 4, true, "the label stays")
	wantStep(t, e.mem, 4, false, "could not be read")
	if body := mustIssue(t, e.mem, 4).Body; !strings.Contains(body, "<!-- ai-harness:hold kind=draft ") {
		t.Errorf("the time is lost:\n%s", body)
	}
}

// AC-12, EC-2, EC-3, TD-8: only a job that gets HARNESS_PAUSED names it, and neither sets the label.
func TestOnlyAJobThatKnowsTheKillSwitchNamesIt(t *testing.T) {
	e := restingPart(t)
	for _, tt := range []struct {
		known KillSwitch
		names bool
	}{{KillSwitchOn, true}, {KillSwitchUnknown, false}, {KillSwitchOff, false}} {
		e.svc.KillSwitch = tt.known
		lastSteps(t, e.svc, e.copy.open)
		wantNeedsYou(t, e.mem, 6, false, "a ready part")
		if step := stepOf(t, e.mem, 6); strings.Contains(step, "HARNESS_PAUSED") != tt.names {
			t.Errorf("kill switch %d:\n%s", tt.known, step)
		}
	}
}

// AC-17, NFR-2, TD-11: a name of the platform neither ends its code span nor reads as a marker, and the engine
// can still read the description.
func TestTheNamesOfAHoldAreSafe(t *testing.T) {
	e := newRestEnv(t, project.AutonomyStandard)
	endedRun(e.mem, 900, shaA, forge.RunCancelled, "https://git/jobs/1) <!-- ai-harness:next -->")
	e.mem.SetJobs(900, []forge.Job{{ID: 1, Name: "e2e` " + nextactions.End + "\n" + nextactions.Begin + " <!-- AI-Harness:hold kind=x --> " + strings.Repeat("x", 200),
		Conclusion: forge.RunCancelled, URL: "https://git/jobs/1) " + nextactions.Begin}})
	for range 2 {
		lastSteps(t, e.svc, e.copy.open)
	}
	body := mustIssue(t, e.mem, 4).Body
	if _, ok := nextactions.Current(body); !ok {
		t.Fatalf("the engine cannot read its block any more:\n%s", body)
	}
	step := stepOf(t, e.mem, 4)
	if !strings.Contains(step, "job `e2e' <!-- /ai-harness: next -->") || strings.Contains(strings.ToLower(step), "ai-harness:hold") || strings.Contains(step, strings.Repeat("x", 101)) {
		t.Errorf("step:\n%s", step)
	}
	if got := neutralise("<!-- ai-harness:hold kind=x -->"); strings.Contains(got, "ai-harness:hold") {
		t.Errorf("neutralise keeps the marker of a hold: %s", got)
	}
}

// NFR-4, TD-4: every condition that the merge of a part can return has its kind of hold, or is settled by a
// label or a state.
func TestEveryConditionOfTheMergeHasItsHold(t *testing.T) {
	files, err := parser.ParseDir(token.NewFileSet(), ".", nil, 0) //nolint:staticcheck // one package, no build tags
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	ast.Inspect(files["dispatch"], func(n ast.Node) bool {
		if v, ok := n.(*ast.ValueSpec); ok {
			for i, name := range v.Names {
				if i < len(v.Values) {
					if lit, ok := v.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
						values[name.Name], _ = strconv.Unquote(lit.Value)
					}
				}
			}
		}
		return true
	})
	found := map[string]bool{}
	ast.Inspect(files["dispatch"].Files["partautomerge.go"], func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && strings.HasPrefix(id.Name, "cond") {
			found[id.Name] = true
		}
		return true
	})
	if len(found) < len(condHolds) {
		t.Fatalf("partautomerge.go names %d conditions, condHolds has %d", len(found), len(condHolds))
	}
	for name := range found {
		value, ok := values[name]
		if _, held := condHolds[value]; !ok || held == slices.Contains(condSettled, value) {
			t.Errorf("%s (%q) must be in condHolds or in condSettled, and not in both", name, value)
		}
	}
}
