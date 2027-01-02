package dispatch

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

const byItself = "The engine continues this run once by itself"

// contEnv is reserveEnv on a platform that starts a job for the engine's label changes, for whole jobs.
type contEnv struct{ *reserveEnv }

func newContEnv(t *testing.T) *contEnv {
	t.Helper()
	e := &contEnv{newReserveEnv(t, []string{"a"})}
	e.svc.LabelJobs = true
	contLabels(t, e.mem)
	return e
}

func contLabels(t *testing.T, mem *forge.Memory) {
	t.Helper()
	for _, spec := range []forge.LabelSpec{{Name: labelQueued}, nextactions.NeedsYouSpec} {
		if _, err := mem.EnsureLabel(context.Background(), spec); err != nil {
			t.Fatal(err)
		}
	}
}

// job is a whole new agents job on ticket 4, started at the offset from jobStart, whose agent calls are steps.
// It returns how many calls it made.
func (e *contEnv) job(t *testing.T, at time.Duration, steps ...runStep) int {
	t.Helper()
	e.clock.t = jobStart.Add(at)
	e.runner.reqs, e.runner.steps, e.work.calls = nil, steps, 0
	return wholeJob(t, e.svc, 4, e.runner)
}

func wholeJob(t *testing.T, svc *Service, n int64, runner *endRunner) int {
	t.Helper()
	ctx, j := context.Background(), nextJob(svc)
	before := len(runner.reqs)
	steps(t, j, n)
	j.SettleQueue(ctx, n)
	j.SettleTickets(ctx, n)
	return len(runner.reqs) - before
}

// cut is a call that the job deadline stops, after do.
func (e *contEnv) cut(do func()) runStep {
	return runStep{res: agent.Result{CostUSD: 2}, err: errors.New("signal: killed"), do: func() {
		if do != nil {
			do()
		}
		e.left(-time.Minute)()
	}}
}

// stop has the job deadline stop the ticket's run, whose work is pushed, and the branch exist from then on. It
// returns the run's report.
func (e *contEnv) stop(t *testing.T) string {
	t.Helper()
	if calls := e.job(t, 0, e.cut(nil)); calls != 1 {
		t.Fatalf("%d agent calls, want 1:\n%s", calls, lastComment(e.mem, 4))
	}
	e.work.resumed = true
	return lastComment(e.mem, 4)
}

func (e *contEnv) command(body string) { e.mem.AddComment(4, "dev", body) }

func (e *contEnv) sweep(t *testing.T) SweepResult {
	t.Helper()
	w := Sweep{T: e.mem, Bot: "ai-bot", Catalog: e.svc.States.Catalog, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	got, err := w.Run(context.Background(), jobStart.Add(time.Hour), 1000*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func dueOn(t *testing.T, mem *forge.Memory, svc *Service, n int64) []dueRun {
	t.Helper()
	is, err := mem.GetIssue(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	v, err := nextJob(svc).viewTicket(context.Background(), is)
	if err != nil {
		t.Fatal(err)
	}
	return v.due
}

// handedOver holds that ticket n waits for the job that continues its run.
func handedOver(t *testing.T, mem *forge.Memory, svc *Service, n int64, agentName string) {
	t.Helper()
	is, _ := mem.GetIssue(context.Background(), n)
	if len(agentLabelsOf(is)) != 0 || is.HasLabel(nextactions.LabelNeedsYou) {
		t.Errorf("labels = %v, want no ai/* and no needs/you", is.Labels)
	}
	if due := dueOn(t, mem, svc, n); len(due) != 1 || due[0].agent != agentName {
		t.Errorf("due = %+v, want the %s", due, agentName)
	}
}

// waits holds that ticket 4 waits for a person, and that a later job starts no agent on it.
func (e *contEnv) waits(t *testing.T) {
	t.Helper()
	is, _ := e.mem.GetIssue(context.Background(), 4)
	if !is.HasLabel(labelFailed) || is.HasLabel(labelWorking) || !is.HasLabel(nextactions.LabelNeedsYou) {
		t.Errorf("labels = %v, want ai/failed and needs/you", is.Labels)
	}
	if calls := e.job(t, 0); calls != 0 {
		t.Errorf("a later job made %d agent calls", calls)
	}
}

// AC-1 to AC-3, AC-22, AC-28 of #841, and AC-24: every involvement level.
func TestADeadlineStopIsContinuedInTheNextJob(t *testing.T) {
	for _, level := range []project.Autonomy{project.AutonomyGuided, project.AutonomyStandard, project.AutonomyAuto} {
		t.Run(string(level), func(t *testing.T) {
			e := newContEnv(t)
			e.svc.States.Project.Autonomy = level
			report := e.stop(t)
			handedOver(t, e.mem, e.svc, 4, "implementer")
			mustContain(t, "report", report, "the job's time ran out", "`"+implementerBranch+"`", byItself)
			if strings.Contains(nextactions.Strip(report), "/ai retry") {
				t.Errorf("the report asks for /ai retry:\n%s", report)
			}
			mustContain(t, "log", e.logs.String(), `msg="stopped run handed over: the next job continues it" issue=4 agent=implementer branch=`+implementerBranch+" cause=job_deadline")
			if rec := recordOf(t, report); rec.Outcome != usage.Failed || rec.Cause != usage.CauseJobDeadline || rec.CostUSD != 2 {
				t.Errorf("record = %+v", rec)
			}

			if calls := e.job(t, 0, finished(wholeReport, sess1, 3, 1)); calls != 1 {
				t.Fatalf("the next job made %d agent calls", calls)
			}
			if e.work.branch != implementerBranch {
				t.Errorf("branch %q", e.work.branch)
			}
			mustContain(t, "task", e.runner.reqs[0].Task, "## Unfinished work on this branch", "What stopped it: The job's time ran out")
			e.delivered(t, lastComment(e.mem, 4))
		})
	}
}

// AC-2: a further state step of the stopped job starts nothing, though the agent is due and time is left.
func TestTheStoppedJobNeverContinuesItsRun(t *testing.T) {
	e := newContEnv(t)
	job := nextJob(e.svc)
	e.runner.steps = []runStep{e.cut(nil)}
	steps(t, job, 4)
	e.left(50 * time.Minute)()
	steps(t, job, 4)
	if len(e.runner.reqs) != 1 {
		t.Errorf("%d agent calls, want 1", len(e.runner.reqs))
	}
	handedOver(t, e.mem, e.svc, 4, "implementer")
}

// AC-4: a reproducer is continued too.
func TestAReproducerStoppedAtTheDeadlineIsContinued(t *testing.T) {
	runner := &endRunner{}
	work := &fakeWork{changed: [][]string{{"a_test.go"}}}
	mem, svc, _ := bugSetup(t, runner, work)
	contLabels(t, mem)
	svc.LabelJobs = true
	clock := withJobDeadline(svc)
	runner.steps = []runStep{
		{err: errors.New("signal: killed"), do: func() { clock.t = jobStart.Add(51 * time.Minute) }},
		finished("NEEDS_INPUT: which event?", sess1, 1, 1),
	}
	if calls := wholeJob(t, svc, 9, runner); calls != 1 {
		t.Fatalf("%d agent calls", calls)
	}
	handedOver(t, mem, svc, 9, "reproducer")
	mustContain(t, "report", lastComment(mem, 9), byItself)

	clock.t, work.resumed = jobStart, true
	if calls := wholeJob(t, svc, 9, runner); calls != 1 || runner.reqs[1].Agent.Name != "reproducer" || work.branch != "ai/9-issue-9" {
		t.Errorf("%d agent calls on %s", calls, work.branch)
	}
	mustContain(t, "task", runner.reqs[1].Task, "already holds earlier work")
}

// AC-5: the continuation is stopped too.
func TestASecondDeadlineStopWaitsForAPerson(t *testing.T) {
	e := newContEnv(t)
	e.stop(t)
	report := e.stop(t)
	mustContain(t, "report", report, "does not continue it again by itself", "`/ai retry` to continue from it")
	mustContain(t, "log", e.logs.String(), `msg="stopped run not continued by itself" issue=4 agent=implementer branch=`+implementerBranch+` cause=job_deadline reason="the job deadline stopped an earlier run of this stay"`)
	e.waits(t)
}

// AC-6, A-4: `/ai retry` gives no second continuation, whether the first stop kept its work or not.
func TestARetryGivesNoSecondContinuation(t *testing.T) {
	for name, kept := range map[string]bool{"after a continued stop": true, "after a stop that kept nothing": false} {
		t.Run(name, func(t *testing.T) {
			e := newContEnv(t)
			if kept {
				e.stop(t)
				e.job(t, 0, runStep{err: errors.New("the CLI broke")})
			} else {
				changed := e.work.changed
				e.work.changed = nil
				e.job(t, 0, e.cut(nil))
				e.work.changed = changed
			}
			e.command("/ai retry")
			mustContain(t, "report", e.stop(t), "does not continue it again by itself")
			e.waits(t)
		})
	}
}

// AC-7: a new stay in the state has a continuation of its own.
func TestANewStayIsContinuedAgain(t *testing.T) {
	e := newContEnv(t)
	e.stop(t)
	e.job(t, 0, finished(wholeReport, sess1, 3, 1))
	e.delivered(t, lastComment(e.mem, 4))
	addLabel(t, e.mem, 4, "status/in-progress")
	e.stop(t)
	handedOver(t, e.mem, e.svc, 4, "implementer")
}

// AC-8, EC-1, EC-2: a deadline stop whose work is not on the ticket's branch.
func TestADeadlineStopWithoutItsWorkIsNotContinued(t *testing.T) {
	for name, tt := range map[string]struct {
		arrange func(w *fakeWork)
		want    string
		log     string
	}{
		"no file changed":     {func(w *fakeWork) { w.changed = nil }, "changed no file", "no unfinished work kept"},
		"only CI files":       {func(w *fakeWork) { w.changed = [][]string{{".gitea/workflows/ci.yaml"}, nil} }, "changed only CI files", "no unfinished work kept"},
		"an unresolved merge": {func(w *fakeWork) { w.resumed, w.merge, w.stuck = true, conflictIn("a.go")[0], []string{"a.go"} }, "is not resolved", "no unfinished work kept"},
		"a refused push":      {func(w *fakeWork) { w.pushErr = errDenied }, "was not kept", "unfinished work could not be kept"},
		"a moved branch":      {func(w *fakeWork) { w.pushErrs = []error{errMoved} }, "`" + keptAt + "`", `reason="its work is on a branch of its own" kept=` + keptAt},
	} {
		t.Run(name, func(t *testing.T) {
			e := newContEnv(t)
			tt.arrange(e.work)
			e.job(t, 0, e.cut(nil))
			report := lastComment(e.mem, 4)
			mustContain(t, "report", report, tt.want, "/ai retry")
			mustContain(t, "log", e.logs.String(), tt.log)
			if strings.Contains(report, byItself) {
				t.Errorf("the report announces a continuation:\n%s", report)
			}
			if rec := recordOf(t, report); rec.Cause != usage.CauseJobDeadline {
				t.Errorf("cause = %q", rec.Cause)
			}
			e.waits(t)
		})
	}
}

// AC-9, EC-3: work kept after a stop with another cause.
func TestAStopWithAnotherCauseIsNotContinued(t *testing.T) {
	for cause, arrange := range map[usage.Cause]func(e *contEnv) []runStep{
		usage.CauseTimeout: func(e *contEnv) []runStep { return []runStep{timedOut(nil)} },
		usage.CauseStalled: func(*contEnv) []runStep {
			return []runStep{{err: &agent.StalledError{Agent: "implementer", Silence: 12 * time.Minute}}}
		},
		usage.CauseTurnLimit: func(e *contEnv) []runStep {
			return []runStep{ending(atTurnLimit("implementer", sess1, 80, 1), e.left(7*time.Minute))}
		},
		usage.CauseMemory: func(e *contEnv) []runStep {
			withMemory(e.svc, []memPlay{stalledFor(120)}, nil)
			return []runStep{e.cut(nil)}
		},
	} {
		t.Run(string(cause), func(t *testing.T) {
			e := newContEnv(t)
			steps := arrange(e)
			e.job(t, 0, steps...)
			report := lastComment(e.mem, 4)
			if rec := recordOf(t, report); rec.Cause != cause {
				t.Fatalf("cause = %q, want %q", rec.Cause, cause)
			}
			if u := keptRecord(t, e.svc, e.mem, 4); u.State != unfinishedKept {
				t.Errorf("record = %+v", u)
			}
			mustContain(t, "report", report, "`/ai retry` to continue from it")
			e.waits(t)
		})
	}
}

// slowWork takes until at to prepare the branch.
type slowWork struct {
	*fakeWork
	clock *jobClock
	at    time.Time
}

func (w slowWork) PrepareBranch(ctx context.Context, branch, base string) (bool, error) {
	w.clock.t = w.at
	return w.fakeWork.PrepareBranch(ctx, branch, base)
}

// AC-10, EC-4: an agent that the job's time kept from starting, before its run or before its first call, was
// not stopped by the deadline.
func TestAnAgentThatNeverStartedUsesNoContinuation(t *testing.T) {
	for name, late := range map[string]bool{"before the run": false, "before the first call": true} {
		t.Run(name, func(t *testing.T) {
			e := newContEnv(t)
			at := 47 * time.Minute
			if late {
				at = 0
				e.work.changed = nil
				e.svc.States.Work = slowWork{e.work, e.clock, jobStart.Add(47 * time.Minute)}
			}
			if calls := e.job(t, at); calls != 0 {
				t.Fatalf("%d agent calls", calls)
			}
			e.svc.States.Work, e.work.changed = e.work, [][]string{{"x.go"}}
			e.waits(t)
			e.command("/ai retry")
			e.stop(t)
			handedOver(t, e.mem, e.svc, 4, "implementer")
		})
	}
}

// AC-11, EC-5: the pull request cannot be opened.
func TestAStopWithoutItsPullRequestIsContinued(t *testing.T) {
	e := newContEnv(t)
	e.svc.T = &saveRefusedForge{Memory: e.mem, create: errors.New("the platform said no")}
	mustContain(t, "report", e.stop(t), "could not be opened: the platform said no", byItself)
	handedOver(t, e.mem, e.svc, 4, "implementer")
}

// AC-12, EC-6.
func TestAContinuationStopsAtTheBudget(t *testing.T) {
	e := newContEnv(t)
	budget := 1.0
	e.svc.States.Project.TicketBudgetUSD = &budget
	e.stop(t) // spends 2
	if calls := e.job(t, 0); calls != 0 {
		t.Errorf("%d agent calls over the budget", calls)
	}
	mustContain(t, "report", lastComment(e.mem, 4), "Ticket budget reached")
	e.waits(t)
}

// AC-13, EC-7.
func TestAStoppedTicketIsContinuedOnceResumed(t *testing.T) {
	e := newContEnv(t)
	e.stop(t)
	e.command("/ai stop")
	if calls := e.job(t, 0); calls != 0 || !hasLabel(t, e.mem, 4, labelPaused) {
		t.Fatalf("%d agent calls on a paused ticket", calls)
	}
	e.command("/ai resume")
	if calls := e.job(t, 0, finished(wholeReport, sess1, 3, 1)); calls != 1 {
		t.Errorf("%d agent calls after the resume", calls)
	}
}

// AC-14, EC-8.
func TestTheKillSwitchHoldsAContinuation(t *testing.T) {
	e := newContEnv(t)
	e.stop(t)
	e.svc.Paused = true
	if calls := e.job(t, 0); calls != 0 {
		t.Fatalf("%d agent calls while the harness is paused", calls)
	}
	e.svc.Paused = false
	if calls := e.job(t, 0, finished(wholeReport, sess1, 3, 1)); calls != 1 {
		t.Errorf("%d agent calls once it runs again", calls)
	}
}

// AC-15, EC-9: the deferred continuation is the one of the stay.
func TestTheUsageLimitDefersAContinuation(t *testing.T) {
	e := newContEnv(t)
	e.stop(t)
	reset := jobStart.Add(10 * time.Minute)
	e.job(t, 0, runStep{err: &agent.UsageLimitError{Agent: "implementer", ResetAt: reset}})
	if !hasLabel(t, e.mem, 4, labelDeferred) {
		t.Fatalf("not deferred:\n%s", lastComment(e.mem, 4))
	}
	if calls := e.job(t, 5*time.Minute); calls != 0 {
		t.Errorf("%d agent calls before the reset", calls)
	}
	if woke, err := WakeDeferred(context.Background(), e.mem, "ai-bot", reset.Add(time.Minute), slog.New(slog.DiscardHandler)); err != nil || woke != 1 {
		t.Fatalf("wake = %d, %v", woke, err)
	}
	if calls := e.job(t, 11*time.Minute, e.cut(nil)); calls != 1 {
		t.Errorf("%d agent calls after the reset", calls)
	}
	e.waits(t)
}

// AC-16, EC-10.
func TestALostContinuationIsRunAgainOnce(t *testing.T) {
	e := newContEnv(t)
	e.stop(t)
	tag := dueOn(t, e.mem, e.svc, 4)[0].markers[0]
	e.mem.AddComment(4, "ai-bot", claimBody("12", tag))
	e.mem.SetRun(failed(12))
	addLabel(t, e.mem, 4, labelWorking)
	if got := e.sweep(t); got != (SweepResult{LostRerun: 1}) {
		t.Fatalf("sweep = %+v", got)
	}
	if calls := e.job(t, 0, finished(wholeReport, sess1, 3, 1)); calls != 1 {
		t.Errorf("%d agent calls", calls)
	}
}

// racingClaim is a forge where another job runs, once, just before this job posts its claim: both jobs read the
// ticket while no claim was on it.
type racingClaim struct {
	*forge.Memory
	other func()
}

func (r *racingClaim) Comment(ctx context.Context, number int64, body string) (forge.Comment, error) {
	if other := r.other; other != nil && strings.HasPrefix(body, claimPrefix) {
		r.other = nil
		other()
	}
	return r.Memory.Comment(ctx, number, body)
}

// AC-17, NFR-2: two jobs decide to run the continuation before either has claimed it.
func TestTwoJobsAtOnceContinueARunOnce(t *testing.T) {
	e := newContEnv(t)
	e.stop(t)
	raced := false
	e.svc.T = &racingClaim{Memory: e.mem, other: func() {
		raced = true
		if ran, err := nextJob(e.svc).RunState(context.Background(), 4); err != nil || !ran {
			t.Errorf("the other job: RunState = %t, %v", ran, err)
		}
	}}
	broke := runStep{err: errors.New("the CLI broke")}
	if calls := e.job(t, 0, broke, broke); calls != 1 || !raced {
		t.Errorf("%d agent calls (raced: %t), want 1 by the other job", calls, raced)
	}
	for _, c := range mustComments(t, e.mem, 4) {
		if strings.HasPrefix(c.Body, claimPrefix) {
			t.Errorf("a claim is left:\n%s", c.Body)
		}
	}
	e.waits(t)
}

// AC-17, EC-11: a `/ai retry` beside the due continuation, and another job that starts while the agent works.
func TestADueContinuationRunsOnce(t *testing.T) {
	for name, retry := range map[string]bool{"with /ai retry": true, "with a job while the agent works": false} {
		t.Run(name, func(t *testing.T) {
			e := newContEnv(t)
			e.stop(t)
			if retry {
				e.command("/ai retry")
			}
			other := func() { // another job, while the agent works
				if ran, err := nextJob(e.svc).RunState(context.Background(), 4); err != nil || ran {
					t.Errorf("the other job: RunState = %t, %v", ran, err)
				}
			}
			if calls := e.job(t, 0, runStep{err: errors.New("the CLI broke"), do: other}); calls != 1 {
				t.Errorf("%d agent calls, want 1", calls)
			}
			e.waits(t)
		})
	}
}

// AC-18, EC-12.
func TestARunWhoseTicketLeftIsNotContinued(t *testing.T) {
	for name, tt := range map[string]struct {
		leave  func(t *testing.T, e *contEnv)
		reason string
	}{
		"closed": {func(_ *testing.T, e *contEnv) { e.mem.SetOpen(4, false) }, "the ticket is closed"},
		"moved":  {func(t *testing.T, e *contEnv) { addLabel(t, e.mem, 4, "status/todo") }, "the ticket left the state"},
		"moved and back": {func(t *testing.T, e *contEnv) {
			addLabel(t, e.mem, 4, "status/todo")
			addLabel(t, e.mem, 4, "status/in-progress")
		}, "the ticket left the state"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newContEnv(t)
			e.job(t, 0, e.cut(func() { tt.leave(t, e) }))
			report := lastComment(e.mem, 4)
			if strings.Contains(report, byItself) || toContinue(report) {
				t.Errorf("the report announces a continuation:\n%s", report)
			}
			mustContain(t, "log", e.logs.String(), `reason="`+tt.reason+`"`)
			if name != "moved and back" { // a new stay starts its agent anyway
				if calls := e.job(t, 0); calls != 0 {
					t.Errorf("%d agent calls", calls)
				}
			}
		})
	}
}

// AC-19, EC-13: the job ended after its report, before ai/working went.
func TestTheSweepCompletesAHandOver(t *testing.T) {
	e := newContEnv(t)
	e.svc.T = &countingRuns{Memory: e.mem, removeErr: errors.New("the job is gone")}
	e.stop(t)
	e.svc.T = e.mem
	if !hasLabel(t, e.mem, 4, labelWorking) {
		t.Fatal("ai/working is gone")
	}
	if got := e.sweep(t); got != (SweepResult{Continued: 1}) {
		t.Errorf("sweep = %+v", got)
	}
	handedOver(t, e.mem, e.svc, 4, "implementer")
	if got := e.sweep(t); got != (SweepResult{}) {
		t.Errorf("second sweep = %+v", got)
	}
}

// The report of the stopped run cannot be posted: ai/working stays, so that no job finds the ticket free with
// nothing due, and the rule of lost runs starts the agent again.
func TestAStopWhoseReportIsNotPostedIsALostRun(t *testing.T) {
	e := newContEnv(t)
	e.svc.RunURL = "https://git/o/r/actions/runs/12"
	e.svc.T = &editCounter{Memory: e.mem, fail: errors.New("the platform is down")}
	e.runner.steps = []runStep{e.cut(nil)}
	if _, err := nextJob(e.svc).RunState(context.Background(), 4); err == nil {
		t.Error("RunState = nil, want the error of the report")
	}
	e.svc.T, e.work.resumed = e.mem, true
	if !hasLabel(t, e.mem, 4, labelWorking) {
		t.Fatal("ai/working is gone, though the report was not posted")
	}
	e.mem.SetRun(failed(12))
	if got := e.sweep(t); got != (SweepResult{LostRerun: 1}) {
		t.Fatalf("sweep = %+v", got)
	}
	if calls := e.job(t, 0, finished(wholeReport, sess1, 3, 1)); calls != 1 {
		t.Errorf("%d agent calls after the sweep, want 1", calls)
	}
}

// AC-20, EC-14: a report with the record alone, as an earlier engine wrote it.
func TestAnOlderReportContinuesNothing(t *testing.T) {
	e := newContEnv(t)
	report := e.stop(t)
	comments := mustComments(t, e.mem, 4)
	if err := e.mem.EditComment(context.Background(), comments[len(comments)-1].ID, strings.ReplaceAll(report, continueMark, "")); err != nil {
		t.Fatal(err)
	}
	nextJob(e.svc).setAgentLabel(context.Background(), 4, labelFailed)
	if u := keptRecord(t, e.svc, e.mem, 4); u.Cause != string(usage.CauseJobDeadline) {
		t.Fatalf("record = %+v", u)
	}
	if got := e.sweep(t); got != (SweepResult{}) {
		t.Errorf("sweep = %+v", got)
	}
	e.waits(t)
}

// AC-21, EC-15.
func TestAContinuationThatNoJobTakesIsReported(t *testing.T) {
	ctx := context.Background()
	e := newContEnv(t)
	e.stop(t)
	nextJob(e.svc).QueueTickets(ctx, nil)
	if !hasLabel(t, e.mem, 4, labelQueued) {
		t.Fatal("the due continuation is not queued")
	}
	j := nextJob(e.svc)
	if n := j.QueueTickets(ctx, j.QueuedBefore(ctx)); n != 1 {
		t.Errorf("%d tickets failed, want 1", n)
	}
	mustContain(t, "comment", lastComment(e.mem, 4), "Never started", "/ai retry")
	settleReconcile(t, nextJob(e.svc))
	e.waits(t)
}

// AC-23, FR-10, FR-11.
func TestTheStatisticsOfAContinuedRun(t *testing.T) {
	e := newContEnv(t)
	e.stop(t)
	e.job(t, 0, finished(wholeReport, sess1, 3, 1))
	e.delivered(t, lastComment(e.mem, 4))

	tickets, err := stats.Collect(context.Background(), e.mem, "ai-bot", e.svc, time.Time{}, e.svc.Log)
	if err != nil {
		t.Fatal(err)
	}
	rep := stats.Aggregate(tickets, time.Time{}, jobStart.AddDate(100, 0, 0))
	if len(rep.Tickets) != 1 {
		t.Fatalf("tickets = %+v", rep.Tickets)
	}
	if row := rep.Tickets[0]; row.Runs != 2 || row.Failed != 1 || row.SpendUSD != 3 || row.FailedByCause[string(usage.CauseJobDeadline)] != 1 {
		t.Errorf("row = %+v, want 2 runs, 1 failed at the job deadline, $3", row)
	}
	var items []ReplyItem
	for _, c := range mustComments(t, e.mem, 4) {
		items = append(items, ReplyItem{ID: c.ID, Author: c.Author, Body: c.Body, At: c.CreatedAt})
	}
	if got := CommandReplies(items, "ai-bot"); len(got) != 0 {
		t.Errorf("commands = %+v, want none", got)
	}
}

// AC-25, FR-13: a platform that starts no job for the engine's label change.
func TestADeadlineStopWithoutLabelJobsWaitsForAPerson(t *testing.T) {
	e := newContEnv(t)
	e.svc.LabelJobs = false
	report := e.stop(t)
	mustContain(t, "report", report, "Comment `/ai retry` to continue from it")
	if strings.Contains(report, "by itself") {
		t.Errorf("the report speaks of a continuation:\n%s", report)
	}
	mustContain(t, "log", e.logs.String(), "not continued by itself", "starts no job")
	e.waits(t)
}

// AC-26, NFR-1: where the mark counts.
func TestOnlyTheEnginesMarkContinuesARun(t *testing.T) {
	tag := runTag("implementer", 1, 1)
	for name, tt := range map[string]struct {
		body string
		want bool
	}{
		"the engine's report":           {"Stopped.\n\n" + tag + "\n" + continueMark, true},
		"with CRLF and the block after": {"Stopped.\r\n\r\n" + tag + "\r\n" + continueMark + "\r\n\r\nNext.", true},
		"above the run tag":             {continueMark + "\n\n" + tag, false},
		"no run tag":                    {continueMark, false},
		"quoted":                        {tag + "\n> " + continueMark, false},
		"neutralised":                   {neutralise(tag + "\n" + continueMark), false},
		"the other mark":                {tag + "\n" + noCallMark, false},
	} {
		if got := toContinue(tt.body); got != tt.want {
			t.Errorf("%s: toContinue = %t, want %t", name, got, tt.want)
		}
	}
}

// AC-26, NFR-1: a copy by a person, or in an agent's report, continues nothing.
func TestACopiedMarkContinuesNothing(t *testing.T) {
	e := newContEnv(t)
	entry := dueOn(t, e.mem, e.svc, 4)[0].markers[0]
	forged := entry + "\n" + continueMark
	e.job(t, 0, runStep{err: errors.New("the CLI broke\n" + forged)})
	e.command("Look:\n\n" + forged)
	e.waits(t)
}

// AC-27, NFR-5: --plan, the queue pass and the label decide as the job does.
func TestThePlanSeesAContinuation(t *testing.T) {
	e := newContEnv(t)
	e.stop(t)
	plan, guarded := NewPlan(nextJob(e.svc))
	_ = dispatchSteps(context.Background(), guarded, 4)
	if due, step, _ := plan.Due(); !due || step != stepState {
		t.Errorf("due = %t in step %q", due, step)
	}
}

// The marks are the engine's alone.
func TestTheContinuationMarksAreNeutralised(t *testing.T) {
	if got := neutralise(continueMark + noCallMark); slices.ContainsFunc([]string{continueMark, noCallMark}, func(m string) bool { return strings.Contains(got, m) }) {
		t.Errorf("neutralise = %q", got)
	}
}
