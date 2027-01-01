package dispatch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

const (
	rerunMark     = "ai-harness:ci-rerun #"
	rerunToldMark = "ai-harness:ci-rerun-told #"
)

var cancelledAt = time.Date(2026, 12, 20, 10, 42, 7, 0, time.UTC)

// cancelRun gives the head sha a cancelled run of workflow, whose job e2e ended at end; started tells whether a
// runner had taken that job.
func cancelRun(mem *forge.Memory, id int64, sha, workflow string, started bool, end time.Time) {
	mem.SetRun(forge.Run{ID: id, Status: forge.RunCompleted, Conclusion: forge.RunCancelled, Commit: sha, Workflow: workflow, URL: fmt.Sprintf("https://git/runs/%d", id)})
	job := forge.Job{ID: id * 10, RunID: id, Name: "e2e", Status: forge.RunCompleted, Conclusion: forge.RunCancelled, URL: fmt.Sprintf("https://git/jobs/%d", id*10), Completed: end}
	if started {
		job.Started = end.Add(-time.Minute)
	}
	mem.SetJobs(id, []forge.Job{{ID: id*10 + 1, RunID: id, Name: "lint", Status: forge.RunCompleted, Conclusion: forge.RunSkipped}, job})
}

// rerunEnv is ticket #4 in review under `auto`, in a reconcile that knows that the harness is not paused.
type rerunEnv struct{ *restEnv }

func newRerunEnv(t *testing.T) *rerunEnv {
	t.Helper()
	e := &rerunEnv{newRestEnv(t, project.AutonomyAuto)}
	e.svc.Reruns, e.svc.KillSwitch = e.mem, KillSwitchOff
	return e
}

func (e *rerunEnv) cancelled(id int64, workflow string) {
	cancelRun(e.mem, id, shaA, workflow, true, cancelledAt)
}

// reconcile runs the steps of a reconcile that read CI, and its last one.
func (e *rerunEnv) reconcile() {
	e.t.Helper()
	ctx := context.Background()
	if _, err := e.svc.StartCIReruns(ctx); err != nil {
		e.t.Fatalf("StartCIReruns: %v\n%s", err, e.logs)
	}
	if _, err := e.svc.StartCIFixes(ctx, e.copy.open); err != nil {
		e.t.Fatalf("StartCIFixes: %v\n%s", err, e.logs)
	}
	lastSteps(e.t, e.svc, e.copy.open)
}

func (e *rerunEnv) wantAsked(want ...int64) {
	e.t.Helper()
	if !slices.Equal(e.mem.RerunAsked, want) {
		e.t.Errorf("reruns asked = %v, want %v\n%s", e.mem.RerunAsked, want, e.logs)
	}
}

// wantTold checks how many comments hold the record of a rerun, and how many tell that it did not help.
func (e *rerunEnv) wantTold(records, told int) {
	e.t.Helper()
	if r, n := countWith(e.mem, 4, rerunMark), countWith(e.mem, 4, rerunToldMark); r != records || n != told {
		e.t.Errorf("%d records and %d told, want %d and %d:\n%s", r, n, records, told, joinBodies(mustComments(e.t, e.mem, 4)))
	}
}

// comment is the one comment of #4 that holds mark.
func (e *rerunEnv) comment(mark string) string {
	e.t.Helper()
	var out []string
	for _, body := range e.mem.Comments[4] {
		if strings.Contains(body, mark) {
			out = append(out, body)
		}
	}
	if len(out) != 1 {
		e.t.Fatalf("%d comments hold %q, want 1", len(out), mark)
	}
	return out[0]
}

func (e *rerunEnv) wantComment(mark string, holds ...string) {
	e.t.Helper()
	body := e.comment(mark)
	for _, want := range holds {
		if !strings.Contains(body, want) {
			e.t.Errorf("the comment lacks %q:\n%s", want, body)
		}
	}
}

func (e *rerunEnv) turn(label, waits bool, holds ...string) {
	e.t.Helper()
	wantNeedsYou(e.t, e.mem, 4, label, e.logs.String())
	wantStep(e.t, e.mem, 4, waits, holds...)
}

// later moves the clock of the engine d after the comments written so far.
func (e *rerunEnv) later(d time.Duration) {
	e.svc.Now = func() time.Time { return time.Now().Add(d) }
}

// AC-1, AC-2: the whole cancelled run of a part is rerun once, with one comment, and the ticket waits for it.
func TestACancelledCIOfAPartIsRerun(t *testing.T) {
	e := restingPart(t)
	e.svc.Reruns, e.svc.KillSwitch = e.mem, KillSwitchOff
	head := e.head(e.pr.Head)
	cancelRun(e.mem, 900, head, "ci.yaml", true, cancelledAt)

	// Before the reconcile, the rerun is due: another job says so too (FR-7).
	lastSteps(t, e.svc, e.copy.open)
	wantNeedsYou(t, e.mem, 6, false, "the rerun is due")
	wantStep(t, e.mem, 6, true, "CI was cancelled: workflow `ci.yaml`, job `e2e`", "the engine reruns it")

	for range 2 {
		n, err := e.svc.StartCIReruns(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if first := countWith(e.mem, 6, rerunMark) == 1 && len(e.mem.RerunAsked) == 1; !first || n > 1 {
			t.Fatalf("asked %v (%d now):\n%s", e.mem.RerunAsked, n, joinBodies(mustComments(t, e.mem, 6)))
		}
		lastSteps(t, e.svc, e.copy.open)
		wantNeedsYou(t, e.mem, 6, false, "the rerun goes on")
		wantStep(t, e.mem, 6, true, "CI runs: workflow `ci.yaml`", "https://git/runs/900")
	}
	for _, want := range []string{"🤖", e.pr.URL, "`" + shortSHA(head) + "`", "[workflow `ci.yaml`](https://git/runs/900)", "[`e2e`](https://git/jobs/9000)", "`/ai stop`", "`--autonomy guided`",
		fmt.Sprintf("<!-- ai-harness:ci-rerun #6 head=%s runs=900:%d:cancelled:asked -->", head, cancelledAt.Unix())} {
		if !someComment(e.mem, 6, want) {
			t.Errorf("the comment lacks %q:\n%s", want, joinBodies(mustComments(t, e.mem, 6)))
		}
	}
	for _, want := range []string{"issue=6", fmt.Sprintf("pull=%d", e.pr.Number), "head=" + head, "run=900", "cause=cancelled"} {
		if !strings.Contains(e.logs.String(), want) {
			t.Errorf("NFR-6: the log lacks %q:\n%s", want, e.logs)
		}
	}
}

// AC-6: so is the one of a split ticket's parent pull request.
func TestACancelledCIOfAParentIsRerun(t *testing.T) {
	e := newParentEnv(t, "status/in-review")
	e.svc.Reruns, e.svc.KillSwitch = e.mem, KillSwitchOff
	sha, err := e.mem.BranchHead(context.Background(), parentBranchOf5)
	if err != nil {
		t.Fatal(err)
	}
	cancelRun(e.mem, 900, sha, "ci.yaml", true, cancelledAt)
	if n, err := e.svc.StartCIReruns(context.Background()); err != nil || n != 1 || countWith(e.mem, 5, rerunMark) != 1 {
		t.Errorf("reran %d, %v; comments:\n%s", n, err, joinBodies(mustComments(t, e.mem, 5)))
	}
}

// AC-3, EC-4: cancelled again, the head gets no second request, one comment and a person's turn.
func TestARerunThatIsCancelledAgain(t *testing.T) {
	for name, id := range map[string]int64{"under the same id": 900, "under a new id": 901} {
		t.Run(name, func(t *testing.T) {
			e := newRerunEnv(t)
			e.cancelled(900, "ci.yaml")
			e.reconcile()
			if id != 900 { // a platform that keeps the old run
				e.cancelled(900, "ci.yaml")
			}
			cancelRun(e.mem, id, shaA, "ci.yaml", true, cancelledAt.Add(time.Hour))
			e.reconcile()
			e.reconcile()
			e.wantAsked(900)
			e.wantTold(1, 1)
			e.wantComment(rerunToldMark, "🤖", "cancelled again after the rerun", fmt.Sprintf("https://git/runs/%d", id), "check the runner, then rerun the job")
			e.turn(true, false, "CI was cancelled", "rerun the job")
		})
	}
}

// AC-4: one comment for every cancelled workflow of the head, and runs that had not started are named apart.
func TestEveryCancelledRunOfAHeadIsRerun(t *testing.T) {
	e := newRerunEnv(t)
	e.cancelled(900, "ci.yaml")
	e.cancelled(901, "e2e.yaml")
	cancelRun(e.mem, 902, shaA, "late.yaml", false, cancelledAt)
	e.reconcile()
	e.wantAsked(901, 900)
	e.wantTold(1, 0)
	e.wantComment(rerunMark, "`ci.yaml`", "`e2e.yaml`", "[workflow `late.yaml`](https://git/runs/902)", "cancelled before any of its jobs started", "902:"+itoa(cancelledAt.Unix())+":cancelled:unstarted")
	e.turn(false, true)
}

// AC-5, AC-7, AC-15, FR-1, FR-2, FR-4: what keeps the engine from asking for a rerun, with no comment either.
func TestNoRerunIsAsked(t *testing.T) {
	label := func(name string) func(*rerunEnv) {
		return func(e *rerunEnv) {
			if _, err := e.mem.EnsureLabel(context.Background(), forge.LabelSpec{Name: name}); err != nil {
				e.t.Fatal(err)
			}
			addLabel(e.t, e.mem, 4, name)
		}
	}
	running := func(id int64, workflow string) func(*rerunEnv) {
		return func(e *rerunEnv) {
			e.mem.SetRun(forge.Run{ID: id, Status: forge.RunInProgress, Commit: shaA, Workflow: workflow})
		}
	}
	tests := map[string]func(*rerunEnv){
		"AC-5: ai/working":     label(labelWorking),
		"AC-5: ai/paused":      label(labelPaused),
		"AC-5: ai/needs-input": label(labelNeedsInput),
		"AC-5: ai/failed":      label(labelFailed),
		"AC-5: ai/deferred":    label(labelDeferred),
		"AC-5: harness/ignore": label(labelIgnore),
		"AC-5: standard":       func(e *rerunEnv) { e.svc.States.Project.Autonomy = project.AutonomyStandard },
		"AC-5: a fork":         func(e *rerunEnv) { e.mem.Pulls[0].Fork = true },
		"not in review":        label("status/in-progress"),
		"no pull request":      func(e *rerunEnv) { e.mem.Pulls[0].Open = false },
		"AC-7: a newer run": func(e *rerunEnv) {
			e.mem.SetRun(forge.Run{ID: 905, Status: forge.RunCompleted, Conclusion: forge.RunSuccess, Commit: shaA, Workflow: "ci.yaml"})
		},
		"AC-15: a person's run": running(905, "ci.yaml"),
		"another workflow runs": running(905, "other.yaml"),
		"the engine's own run":  func(e *rerunEnv) { cancelRun(e.mem, 900, shaA, "harness.yaml", true, cancelledAt) },
		"the runs are not read": func(e *rerunEnv) { e.f.commitRunsErr = errors.New("runs: 502") },
		"the runs are refused":  func(e *rerunEnv) { e.f.commitRunsErr = fmt.Errorf("HTTP 403: %w", forge.ErrForbidden) },
		"AC-9: HARNESS_PAUSED":  func(e *rerunEnv) { e.svc.KillSwitch = KillSwitchOn },
		"AC-9: no value of it":  func(e *rerunEnv) { e.svc.KillSwitch = KillSwitchUnknown },
		"no role":               func(e *rerunEnv) { e.svc.Reruns = nil },
	}
	for name, arrange := range tests {
		t.Run(name, func(t *testing.T) {
			e := newRerunEnv(t)
			e.cancelled(900, "ci.yaml")
			arrange(e)
			if n, err := e.svc.StartCIReruns(context.Background()); err != nil || n != 0 {
				t.Errorf("reran %d, %v, want none and no error", n, err)
			}
			e.wantAsked()
			e.wantTold(0, 0)
		})
	}
}

// FR-4: what changed since the first read of a ticket holds its rerun: a label, or a new head.
func TestTheTicketIsReadAgainBeforeARerun(t *testing.T) {
	for name, change := range map[string]func(*rerunEnv){
		"a label":    func(e *rerunEnv) { addLabel(e.t, e.mem, 4, labelWorking) },
		"a new head": func(e *rerunEnv) { e.f.heads[e.pr.Head] = shaB },
	} {
		t.Run(name, func(t *testing.T) {
			e := newRerunEnv(t)
			e.cancelled(900, "ci.yaml")
			e.f.onGetIssue = func(int64) { e.f.onGetIssue = nil; change(e) }
			if _, err := e.svc.StartCIReruns(context.Background()); err != nil {
				t.Fatal(err)
			}
			e.wantAsked()
			e.wantTold(0, 0)
		})
	}
}

// AC-8: a run that no runner took is not rerun, and the ticket is told once.
func TestARunCancelledBeforeItStarted(t *testing.T) {
	e := newRerunEnv(t)
	cancelRun(e.mem, 900, shaA, "ci.yaml", false, cancelledAt)
	e.reconcile()
	e.reconcile()
	e.wantAsked()
	e.wantTold(1, 0)
	e.wantComment(rerunMark, "CI not rerun", "cancelled before any of its jobs started", "https://git/runs/900", "**To do:**")
	e.turn(true, false, "CI was cancelled")
}

// AC-9, AC-22, EC-11, TD-8: the kill switch on leaves the turn and names itself; not known, in the reconcile, it
// makes the cancelled CI a person's, and in another job it changes nothing (A-6).
func TestTheKillSwitchHoldsTheRerun(t *testing.T) {
	tests := map[string]struct {
		known        KillSwitch
		other        bool // a job other than the reconcile
		label, waits bool
		holds        []string
		log          string
	}{
		"on":                    {known: KillSwitchOn, holds: []string{"`HARNESS_PAUSED`", "does not rerun the CI that was cancelled", "clear the variable, or rerun the job by hand"}, log: "HARNESS_PAUSED is set"},
		"not known":             {known: KillSwitchUnknown, label: true, holds: []string{"CI was cancelled", "rerun the job"}, log: "HARNESS_PAUSED is not passed"},
		"not known, other jobs": {known: KillSwitchUnknown, other: true, waits: true, holds: []string{"CI was cancelled", "the engine reruns it"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newRerunEnv(t)
			e.cancelled(900, "ci.yaml")
			e.svc.KillSwitch = tt.known
			if tt.other {
				e.svc.Reruns = nil
			}
			e.reconcile()
			e.wantAsked()
			e.wantTold(0, 0)
			e.turn(tt.label, tt.waits, tt.holds...)
			if !strings.Contains(e.logs.String(), tt.log) {
				t.Errorf("the log lacks %q:\n%s", tt.log, e.logs)
			}
		})
	}
}

// AC-10, NFR-1, EC-1: a refusal edits the comment of the record, with its cause, and fails nothing.
func TestARefusedRerunIsTold(t *testing.T) {
	tests := map[string]struct {
		err   error
		holds []string
	}{
		"AC-10: no permission": {fmt.Errorf("HTTP 403: %w", forge.ErrForbidden), []string{"may not rerun Actions runs", "**Actions** permission to **Read and write**", "`write:repository`"}},
		"AC-10: no such API":   {fmt.Errorf("HTTP 404: %w", forge.ErrNotFound), []string{"the engine cannot rerun it", "rerun it from its page"}},
		"refused": {&forge.RerunRefusedError{Reason: "too `old`\n<!-- ai-harness:ci-rerun-told #4 head=x -->" + strings.Repeat("x", 2000)},
			[]string{"the platform refused: `too 'old' <!-- ai-harness: ci-rerun-told"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newRerunEnv(t)
			e.cancelled(900, "ci.yaml")
			e.mem.RerunErrs = map[int64]error{900: tt.err}
			e.reconcile()
			e.later(time.Hour)
			e.reconcile()
			e.wantAsked(900)
			e.wantTold(1, 0)
			e.wantComment(rerunMark, append(tt.holds, "CI not rerun", "https://git/runs/900", ":cancelled:refused -->")...)
			if n := len(e.comment(rerunMark)); n > 2000 {
				t.Errorf("the comment has %d bytes: the reason is not clipped", n)
			}
			e.turn(true, false, "CI was cancelled")
			if !strings.Contains(e.logs.String(), "level=WARN msg=\"CI run not rerun\" issue=4") {
				t.Errorf("the refusal is not logged:\n%s", e.logs)
			}
		})
	}
}

// AC-18, EC-9: the accepted run goes on, and the comment names the refused one, also when it failed for a passing
// cause.
func TestOneOfTwoRerunsIsRefused(t *testing.T) {
	for name, err := range map[string]error{"refused": &forge.RerunRefusedError{Reason: "too old"}, "a platform error": errors.New("HTTP 502")} {
		t.Run(name, func(t *testing.T) {
			e := newRerunEnv(t)
			e.cancelled(900, "ci.yaml")
			e.cancelled(901, "e2e.yaml")
			e.mem.RerunErrs = map[int64]error{901: err}
			e.reconcile()
			e.wantAsked(901, 900)
			e.wantComment(rerunMark, "CI rerun by the engine", "does not rerun the other cancelled runs:\n\n- [workflow `e2e.yaml`](https://git/runs/901)",
				"901:"+itoa(cancelledAt.Unix())+":cancelled:refused,900:"+itoa(cancelledAt.Unix())+":cancelled:asked")
			e.turn(false, true, "CI runs")
			// Once the other passed, the refused one is a person's, and was told already.
			e.mem.SetRun(forge.Run{ID: 900, Status: forge.RunCompleted, Conclusion: forge.RunSuccess, Commit: shaA, Workflow: "ci.yaml"})
			e.reconcile()
			e.wantTold(1, 0)
			e.turn(true, false, "CI was cancelled: workflow `e2e.yaml`")
		})
	}
}

// AC-11, EC-2: after a passing error nothing is told, and the next reconcile asks again.
func TestAPassingErrorKeepsTheRerun(t *testing.T) {
	e := newRerunEnv(t)
	e.cancelled(900, "ci.yaml")
	e.mem.RerunErrs = map[int64]error{900: errors.New("HTTP 502")}
	e.reconcile()
	e.wantTold(0, 0)
	e.turn(false, true, "CI was cancelled")
	e.mem.RerunErrs = nil
	e.reconcile()
	e.wantAsked(900, 900)
	e.wantTold(1, 0)
	e.turn(false, true, "CI runs")
}

// startsThenFails is a platform that starts the rerun, then fails the call.
type startsThenFails struct{ *forge.Memory }

func (f startsThenFails) RerunRun(ctx context.Context, id int64) error {
	if err := f.Memory.RerunRun(ctx, id); err != nil {
		return err
	}
	return errors.New("HTTP 502")
}

// TD-6: a request that failed once the run had started counts as accepted.
func TestARunThatStartedDespiteAnErrorCountsAsAccepted(t *testing.T) {
	e := newRerunEnv(t)
	e.svc.Reruns = startsThenFails{e.mem}
	e.cancelled(900, "ci.yaml")
	e.reconcile()
	e.reconcile()
	e.wantAsked(900)
	e.wantTold(1, 0)
	e.wantComment(rerunMark, "CI rerun by the engine", ":cancelled:asked -->")
}

// overlapping is a platform where another reconcile acts just before or just after a comment.
type overlapping struct {
	*ciFixForge
	before, after func()
}

func (f *overlapping) Comment(ctx context.Context, n int64, body string) (forge.Comment, error) {
	if hook := f.before; hook != nil {
		f.before = nil
		hook()
	}
	c, err := f.ciFixForge.Comment(ctx, n, body)
	if hook := f.after; hook != nil {
		f.after = nil
		hook()
	}
	return c, err
}

// AC-12, NFR-3, EC-3: of two records, the oldest acts.
func TestOverlappingReconcilesRerunOnce(t *testing.T) {
	record := fmt.Sprintf(ciRerunRecordFmt, 4, shaA, "900:1:cancelled:asked")
	for name, asked := range map[string][]int64{"the other is first": nil, "the other is second": {900}} {
		t.Run(name, func(t *testing.T) {
			e := newRerunEnv(t)
			e.cancelled(900, "ci.yaml")
			other := func() { e.mem.AddComment(4, "ai-bot", record) }
			f := &overlapping{ciFixForge: e.f}
			if asked == nil {
				f.before = other
			} else {
				f.after = other
			}
			e.svc.T = f
			if _, err := e.svc.StartCIReruns(context.Background()); err != nil {
				t.Fatal(err)
			}
			e.wantAsked(asked...)
			if asked == nil {
				e.wantTold(1, 0)
			}
		})
	}
}

// staleRuns is a platform that accepts a rerun and still lists the old result.
type staleRuns struct{ asked int }

func (f *staleRuns) RerunRun(context.Context, int64) error { f.asked++; return nil }

// AC-13, AC-21, EC-4, EC-10: the old result is waited for, then tells that the rerun did not help. The jobs of
// the rerun may show before its run does.
func TestTheOldResultAfterARerun(t *testing.T) {
	e := newRerunEnv(t)
	stale := &staleRuns{}
	e.svc.Reruns = stale
	e.cancelled(900, "ci.yaml")
	e.reconcile()
	e.later(29 * time.Minute)
	e.reconcile()
	e.wantTold(1, 0)
	e.turn(false, true, "CI was cancelled", "the engine reruns it")

	e.mem.SetJobs(900, []forge.Job{{ID: 9000, RunID: 900, Name: "e2e", Status: forge.RunQueued}})
	e.reconcile()
	e.wantTold(1, 0)

	e.cancelled(900, "ci.yaml")
	e.later(31 * time.Minute)
	e.reconcile()
	e.reconcile()
	e.wantTold(1, 1)
	e.wantComment(rerunToldMark, "still shows the result from before it", "https://git/runs/900", "**To do:** check the runner, then rerun the job")
	e.turn(true, false, "CI was cancelled")
	if stale.asked != 1 {
		t.Errorf("%d requests, want 1", stale.asked)
	}
}

// fixable makes the head one that the engine pushed and the reviewer approved.
func (e *rerunEnv) fixable() {
	e.pushed(shaA, headByImplementer)
	e.approved(shaA)
}

// AC-14, AC-16, EC-5, EC-7: a failure is the fix round's, beside a cancelled run or after the engine's rerun.
func TestAFailureStartsAFixRoundAndNoRerun(t *testing.T) {
	failed := forge.Run{Status: forge.RunCompleted, Conclusion: forge.RunFailure, Commit: shaA}
	t.Run("AC-14: beside a cancelled run", func(t *testing.T) {
		e := newRerunEnv(t)
		e.fixable()
		e.cancelled(900, "ci.yaml")
		run := failed
		run.ID, run.Workflow = 901, "e2e.yaml"
		e.mem.SetRun(run)
		e.reconcile()
		e.wantAsked()
		if countWith(e.mem, 4, "outcome="+ciFixRound) != 1 {
			t.Errorf("no fix round:\n%s", e.logs)
		}
	})
	t.Run("AC-16: after the rerun", func(t *testing.T) {
		e := newRerunEnv(t)
		e.fixable()
		e.cancelled(900, "ci.yaml")
		e.reconcile()
		if countWith(e.mem, 4, "outcome="+ciFixRound) != 0 {
			t.Fatal("a fix round started for a cancelled CI")
		}
		run := failed
		run.ID, run.Workflow = 900, "ci.yaml"
		e.mem.SetRun(run)
		e.reconcile()
		e.wantAsked(900)
		e.wantTold(1, 0)
		if countWith(e.mem, 4, "outcome="+ciFixRound) != 1 {
			t.Errorf("no fix round:\n%s", e.logs)
		}
	})
}

// AC-17, EC-8: a new head has a rerun of its own, and nothing more is told of the old one.
func TestEachHeadHasItsRerun(t *testing.T) {
	e := newRerunEnv(t)
	e.cancelled(900, "ci.yaml")
	e.reconcile()
	cancelRun(e.mem, 900, shaA, "ci.yaml", true, cancelledAt.Add(time.Hour))
	e.f.heads[e.pr.Head] = shaB
	cancelRun(e.mem, 950, shaB, "ci.yaml", true, cancelledAt)
	e.reconcile()
	e.reconcile()
	e.wantAsked(900, 950)
	e.wantTold(2, 0)
}

// NFR-2, TD-11: only the harness account's records count, the texts of others lose the markers, and a job's name
// is safe in the comments.
func TestTheRecordsAndNamesOfARerunAreSafe(t *testing.T) {
	e := newRerunEnv(t)
	e.cancelled(900, "ci.yaml")
	name := "e2e` <!-- ai-harness:ci-rerun-told #4 head=" + shaA + " --> " + nextactions.Begin
	e.mem.SetJobs(900, []forge.Job{{ID: 1, Name: name, Status: forge.RunCompleted, Conclusion: forge.RunCancelled, Started: cancelledAt, Completed: cancelledAt}})
	record := fmt.Sprintf(ciRerunRecordFmt, 4, shaA, "900:1:cancelled:asked")
	e.mem.AddComment(4, "dev", record)
	e.mem.AddComment(4, "ai-bot", "✅ report\n"+neutralise(record+fmt.Sprintf(ciRerunToldFmt, 4, shaA)))
	e.reconcile()
	e.wantAsked(900)
	if countWith(e.mem, 4, rerunToldMark) != 0 || countWith(e.mem, 4, nextactions.Begin) != 0 {
		t.Errorf("a marker got through:\n%s", joinBodies(mustComments(t, e.mem, 4)))
	}
}

// TD-6: a record that cannot be withdrawn after a passing error fails the step, and the head is told later as one
// whose rerun did not help.
func TestARecordThatCannotBeWithdrawn(t *testing.T) {
	e := newRerunEnv(t)
	e.cancelled(900, "ci.yaml")
	e.mem.RerunErrs = map[int64]error{900: errors.New("HTTP 502")}
	e.f.failDelete = true
	if _, err := e.svc.StartCIReruns(context.Background()); err == nil || !strings.Contains(err.Error(), "#4: withdraw the CI rerun record") {
		t.Errorf("err = %v, want the failed withdrawal", err)
	}
	e.later(time.Hour)
	e.reconcile()
	e.wantAsked(900)
	e.wantTold(1, 1)
}

// A comment names at most maxRerunJobs jobs of a run.
func TestACommentNamesAFewJobsOfARun(t *testing.T) {
	r := rerunRun{Run: forge.Run{Workflow: "ci.yaml"}}
	for i := range maxRerunJobs + 2 {
		r.jobs = append(r.jobs, forge.Job{Name: fmt.Sprintf("j%d", i), Conclusion: forge.RunCancelled})
	}
	if line := rerunLine(r); !strings.HasSuffix(line, "`j9` and 2 more") {
		t.Errorf("line = %q", line)
	}
}
