package dispatch

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// endRunner is a stepRunner that records the end each call was given (zero: none).
type endRunner struct {
	stepRunner
	ends []time.Time
}

func (r *endRunner) Run(ctx context.Context, req agent.Request) (agent.Result, error) {
	end, _ := ctx.Deadline()
	r.ends = append(r.ends, end)
	return r.stepRunner.Run(ctx, req)
}

// checkRun is what one check of a scripted check runner does.
type checkRun struct {
	takes time.Duration
	err   error
}

var errCheck = errors.New("exit status 1")

// reserveEnv is ticket #4 in progress in a 55-minute job, with a runner and checks that move the clock.
type reserveEnv struct {
	mem    *forge.Memory
	svc    *Service
	clock  *jobClock
	runner *endRunner
	work   *fakeWork
	logs   *bytes.Buffer
}

// newReserveEnv has the project checks named by checks; runs are the outcomes of the checks in run
// order, and every later one passes at once.
func newReserveEnv(t *testing.T, checks []string, runs ...checkRun) *reserveEnv {
	t.Helper()
	e := &reserveEnv{runner: &endRunner{}, work: &fakeWork{changed: [][]string{{"x.go"}}}, logs: &bytes.Buffer{}}
	n := 0
	e.mem, e.svc = workSetup(t, e.runner, e.work, func(context.Context, string, string) (string, error) {
		n++
		if n > len(runs) {
			return "ok", nil
		}
		e.clock.t = e.clock.t.Add(runs[n-1].takes)
		return "output", runs[n-1].err
	})
	cfg, err := agent.Load(fsys(map[string]string{
		"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntimeout: 40m\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Agents = cfg
	e.svc.States.Project.Checks = checks
	e.svc.Log = slog.New(slog.NewTextHandler(e.logs, nil))
	e.clock = withJobDeadline(e.svc)
	return e
}

// left moves the clock to d before the job deadline.
func (e *reserveEnv) left(d time.Duration) func() {
	return func() { e.clock.t = jobStart.Add(50*time.Minute - d) }
}

// run runs ticket #4's state agent with these calls and returns its report.
func (e *reserveEnv) run(t *testing.T, steps ...runStep) string {
	t.Helper()
	e.runner.steps = steps
	if ran, err := e.svc.RunState(context.Background(), 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	return lastComment(e.mem, 4)
}

// before is how long before the job deadline the call i had to end.
func (e *reserveEnv) before(t *testing.T, i int) time.Duration {
	t.Helper()
	if len(e.runner.ends) <= i || e.runner.ends[i].IsZero() {
		t.Fatalf("no call %d with an end: %v", i+1, e.runner.ends)
	}
	return jobStart.Add(50 * time.Minute).Sub(e.runner.ends[i])
}

// ending is a call that ends with s after do.
func ending(s runStep, do func()) runStep {
	s.do = do
	return s
}

// #723 AC-12, FR-14 to FR-16: a call ends 5 minutes before the job deadline, and is told so.
func TestACallLeavesTimeForTheChecks(t *testing.T) {
	e := newReserveEnv(t, []string{"a"})
	e.left(30 * time.Minute)()
	e.run(t, finished(implementerReport, sess1, 3, 1))
	if got := e.before(t, 0); got != 5*time.Minute {
		t.Errorf("the call ends %s before the job deadline, want 5m", got)
	}
	if got := limitsOf(e.runner.reqs[0].Task); !strings.Contains(got, "- Time: about 25 min, until the job deadline less the time kept for the engine's checks.") {
		t.Errorf("section = %q, want about 25 min", got)
	}
}

// #723 AC-14, AC-27, FR-15, FR-17: the reserve follows the check steps measured, and a check retry
// needs 5 minutes more.
func TestTheCheckRetryKeepsTheMeasuredReserve(t *testing.T) {
	two := []string{"a", "b"}
	tests := []struct {
		name    string
		checks  []string
		runs    []checkRun
		left    time.Duration // when the first check step starts
		session string
		reserve time.Duration // what the retry leaves; 0 for a refused retry
		needs   string        // what a refused retry needs, and the time left
		has     string
	}{
		// #845 FR-9: the reserve is the step of 3 minutes, without its second run, and the longest check.
		{name: "AC-14: a partial step of 3 minutes, 12 minutes left", checks: two, runs: twice(3*time.Minute, errCheck), left: 18 * time.Minute, session: sess1, reserve: 6 * time.Minute},
		{name: "exactly 11 minutes left", checks: two, runs: twice(3*time.Minute, errCheck), left: 17 * time.Minute, session: sess1, reserve: 6 * time.Minute},
		{name: "10 minutes left", checks: two, runs: twice(3*time.Minute, errCheck), left: 16 * time.Minute, session: sess1, needs: "11m0s", has: "10m0s"},
		{name: "10 minutes left, no session", checks: two, runs: twice(3*time.Minute, errCheck), left: 16 * time.Minute, needs: "11m0s", has: "10m0s"},
		{name: "AC-27: the first check fails after 1 second", checks: two, runs: twice(time.Second, errCheck), left: 30 * time.Minute, session: sess1, reserve: 5 * time.Minute},
		{name: "#845 AC-28: a partial step of 2 minutes", checks: two, runs: twice(2*time.Minute, errCheck), left: 30 * time.Minute, session: sess1, reserve: 5 * time.Minute},
		{name: "a partial step longer than 5 minutes", checks: two, runs: twice(7*time.Minute, errCheck), left: 40 * time.Minute, session: sess1, reserve: 14 * time.Minute},
		{name: "the only check fails after 1 second", checks: []string{"a"}, runs: twice(time.Second, errCheck), left: 30 * time.Minute, session: sess1, reserve: 5 * time.Minute},
		{name: "the last check fails after 2 minutes, 9 minutes left", checks: two, runs: append([]checkRun{{time.Minute, nil}}, twice(time.Minute, errCheck)...), left: 12 * time.Minute, session: sess1, needs: "10m0s", has: "9m0s"},
		{name: "the last check fails after 8 minutes", checks: two, runs: append([]checkRun{{4 * time.Minute, nil}}, twice(4*time.Minute, errCheck)...), left: 40 * time.Minute, session: sess1, reserve: 12 * time.Minute},
		{name: "a second run longer than the first counts as the longest check", checks: two, runs: []checkRun{{4 * time.Minute, errCheck}, {6 * time.Minute, errCheck}}, left: 40 * time.Minute, session: sess1, reserve: 10 * time.Minute},
		{name: "the last check did not run", checks: two, runs: append([]checkRun{{time.Minute, nil}}, twice(time.Minute, errors.New("exit status 127"))...), left: 30 * time.Minute, session: sess1, reserve: 5 * time.Minute},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newReserveEnv(t, tt.checks, tt.runs...)
			report := e.run(t, ending(finished(implementerReport, tt.session, 3, 1), e.left(tt.left)), finished(implementerReport, tt.session, 3, 1))
			if tt.needs == "" {
				if len(e.runner.reqs) != 2 || len(e.work.pushed) != 1 {
					t.Fatalf("%d calls, pushed %v; want the retry and a push:\n%s", len(e.runner.reqs), e.work.pushed, report)
				}
				if got := e.before(t, 1); got != tt.reserve {
					t.Errorf("the retry ends %s before the job deadline, want %s", got, tt.reserve)
				}
				return
			}
			if is, _ := e.mem.GetIssue(context.Background(), 4); len(e.runner.reqs) != 1 || !is.HasLabel("ai/failed") {
				t.Fatalf("%d calls, labels %v; want no retry and a failed run", len(e.runner.reqs), is.Labels)
			}
			mustContain(t, "report", report, "agent was stopped: the job's time ran out",
				"the check retry needs "+tt.needs+" before the job deadline, and "+tt.has+" is left")
			if rec := recordOf(t, report); rec.Cause != usage.CauseJobDeadline {
				t.Errorf("cause = %q, want job_deadline", rec.Cause)
			}
			mustContain(t, "log", e.logs.String(), `call="the check retry" left=`+tt.has+" needed="+tt.needs) // NFR-4
		})
	}
}

// twice are the runs of a check that fails after d, then fails again at its second run (#845).
func twice(d time.Duration, err error) []checkRun { return []checkRun{{d, err}, {d, err}} }

// #723 FR-15, FR-17, #845 FR-9: once a step has passed every check, the reserve is the longest step and the
// longest single check, with no floor of 5 minutes, for every later call of the run.
func TestAPassedCheckStepLiftsTheFloorOfTheReserve(t *testing.T) {
	tests := []struct {
		name    string
		left    time.Duration // when the check step of 2 minutes starts
		calls   int
		refused string // what the report says of the refusal
	}{
		{"8 minutes left", 10 * time.Minute, 2, ""},
		{"7 minutes left", 9 * time.Minute, 1, callReport + " needs 8m0s before the job deadline, and 7m0s is left"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newReserveEnv(t, []string{"a", "b"}, checkRun{time.Minute, nil}, checkRun{time.Minute, nil})
			report := e.run(t, ending(finished("Done.", sess1, 3, 1), e.left(tt.left)), finished(implementerReport, sess1, 3, 1))
			if len(e.runner.reqs) != tt.calls || !strings.Contains(report, tt.refused) {
				t.Fatalf("%d calls, want %d and %q in:\n%s", len(e.runner.reqs), tt.calls, tt.refused, report)
			}
			if tt.calls == 1 {
				return
			}
			if got := e.before(t, 1); got != 3*time.Minute {
				t.Errorf("the retry ends %s before the job deadline, want 3m", got)
			}
		})
	}
}

// #723 FR-17: when the resume of a check retry fails too late, its fresh run is refused.
func TestARetryWithoutASessionIsRefusedForLackOfTime(t *testing.T) {
	e := newReserveEnv(t, []string{"a", "b"}, twice(time.Minute, errCheck)...)
	report := e.run(t, ending(finished(implementerReport, sess1, 3, 1), e.left(20*time.Minute)), ending(resumeFails("implementer", 0), e.left(9*time.Minute)))
	if len(e.runner.reqs) != 2 || !strings.Contains(report, "the retry without a session needs 10m0s before the job deadline, and 9m0s is left") {
		t.Errorf("%d calls, report:\n%s", len(e.runner.reqs), report)
	}
}

// #723 AC-16, FR-15, FR-17, NFR-5: the turn-limit resume needs the reserve only when checks follow, and
// a refused one keeps the cause turn_limit.
func TestTheTurnLimitResumeCountsTheReserve(t *testing.T) {
	tests := []struct {
		name    string
		checks  []string
		left    time.Duration
		resumed bool
		before  time.Duration // how long before the job deadline the resume ends
	}{
		{"AC-16: no check, 6 minutes left", nil, 6 * time.Minute, true, 0},
		{"no check, 4 minutes left", nil, 4 * time.Minute, false, 0},
		{"a check, 10 minutes left", []string{"a"}, 10 * time.Minute, true, 5 * time.Minute},
		{"a check, 9 minutes left", []string{"a"}, 9 * time.Minute, false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newReserveEnv(t, tt.checks)
			report := e.run(t, ending(atTurnLimit("implementer", sess1, 80, 1), e.left(tt.left)), finished(implementerReport, sess1, 3, 1))
			if tt.resumed {
				if len(e.runner.reqs) != 2 {
					t.Fatalf("%d calls, want a resume:\n%s", len(e.runner.reqs), report)
				}
				if got := e.before(t, 1); got != tt.before {
					t.Errorf("the resume ends %s before the job deadline, want %s", got, tt.before)
				}
				return
			}
			if len(e.runner.reqs) != 1 || !strings.Contains(report, "not resumed: the turn-limit resume needs") {
				t.Errorf("%d calls, report:\n%s", len(e.runner.reqs), report)
			}
			if rec := recordOf(t, report); rec.Cause != usage.CauseTurnLimit {
				t.Errorf("cause = %q, want turn_limit", rec.Cause)
			}
			if !strings.Contains(e.logs.String(), `call="the turn-limit resume" left=`+tt.left.String()) {
				t.Errorf("the log misses the refusal:\n%s", e.logs)
			}
		})
	}
}

// #723 AC-22, EC-12: a run due with less than the reserve left does not start; without checks it does.
func TestAStateRunDueWithinTheReserveDoesNotStart(t *testing.T) {
	for name, checks := range map[string][]string{"checks": {"a"}, "no check": nil} {
		t.Run(name, func(t *testing.T) {
			e := newReserveEnv(t, checks)
			e.left(4 * time.Minute)()
			report := e.run(t, finished(implementerReport, sess1, 3, 1))
			refused := len(e.runner.reqs) == 0 && strings.Contains(report, "The job ran out of time")
			if refused != (len(checks) > 0) {
				t.Errorf("%d calls, report:\n%s", len(e.runner.reqs), report)
			}
			if refused && !strings.Contains(e.logs.String(), "left=4m0s needed=5m0s") {
				t.Errorf("the log misses the time left and needed:\n%s", e.logs)
			}
		})
	}
}

// #723 AC-23, EC-13: a Coverage request that does not fit leaves the report, delivered with its gap,
// also when only the fresh run after its failed resume does not fit.
func TestACoverageRequestThatDoesNotFitDeliversTheReport(t *testing.T) {
	report := coverageReport("feat: export (#4)", "- **AC-1** x")
	tests := []struct {
		name  string
		left  time.Duration
		steps func(e *reserveEnv) []runStep
		calls int
	}{
		{"the request", 4 * time.Minute, func(*reserveEnv) []runStep { return nil }, 1},
		{"its fresh run", 20 * time.Minute, func(e *reserveEnv) []runStep {
			return []runStep{ending(resumeFails("implementer", 0), e.left(4*time.Minute))}
		}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newReserveEnv(t, []string{"a"})
			if err := e.mem.EditIssueBody(context.Background(), 4, acTicket("AC-1", "AC-2")); err != nil {
				t.Fatal(err)
			}
			got := e.run(t, append([]runStep{ending(finished(report, sess1, 3, 1), e.left(tt.left))}, tt.steps(e)...)...)
			if len(e.runner.reqs) != tt.calls || len(e.mem.Pulls) != 1 {
				t.Fatalf("%d calls, %d pull requests; want %d and 1:\n%s", len(e.runner.reqs), len(e.mem.Pulls), tt.calls, got)
			}
			if pr := e.mem.Pulls[0]; pr.Draft || !strings.Contains(pr.Body, coverageGapLine([]string{"AC-2"})) {
				t.Errorf("draft %t, body:\n%s", pr.Draft, pr.Body)
			}
		})
	}
}

// #723 AC-24, EC-14: without a job deadline there is no reserve and no refusal.
func TestWithoutAJobDeadlineNothingIsRefused(t *testing.T) {
	e := newReserveEnv(t, []string{"a", "b"}, twice(3*time.Hour, errCheck)...)
	e.svc.Deadline = time.Time{}
	e.run(t, finished(implementerReport, sess1, 3, 1), finished(implementerReport, sess1, 3, 1))
	if len(e.runner.reqs) != 2 || !e.runner.ends[0].IsZero() || !e.runner.ends[1].IsZero() {
		t.Fatalf("%d calls with the ends %v; want two and no end", len(e.runner.reqs), e.runner.ends)
	}
	if got := limitsOf(e.runner.reqs[1].Task); !strings.Contains(got, "- Time: 40 min, the call's timeout.") {
		t.Errorf("section = %q", got)
	}
}

// #723 TD-5, NFR-5: a timeout counts for the limit that was due first when the call started, whatever
// the clock says when it ends.
func TestTheCauseOfATimeoutIsTheLimitDueFirst(t *testing.T) {
	tests := []struct {
		name  string
		start time.Duration // left before the job deadline when the call starts
		end   time.Duration // and when it ends
		cause usage.Cause
		want  string
	}{
		{"the reserve", 30 * time.Minute, 5 * time.Minute, usage.CauseJobDeadline, "The agent's last call had 25m0s"},
		{"the agent's timeout", 50 * time.Minute, 10 * time.Minute, usage.CauseTimeout, "timed out after 40m0s"},
		{"the agent's timeout, reaped after the deadline", 50 * time.Minute, -time.Minute, usage.CauseTimeout, "timed out after 40m0s"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newReserveEnv(t, []string{"a"})
			e.left(tt.start)()
			report := e.run(t, runStep{err: &agent.TimeoutError{Agent: "implementer", Timeout: 40 * time.Minute}, do: e.left(tt.end)})
			if rec := recordOf(t, report); rec.Cause != tt.cause || !strings.Contains(report, tt.want) {
				t.Errorf("cause %q, want %q and %q in:\n%s", rec.Cause, tt.cause, tt.want, report)
			}
		})
	}
}

// #723 TD-3: no check follows the calls that resolve a moved branch, so they keep no time for one, and
// still need 5 minutes; a refused one keeps the run's commit.
func TestAMovedBranchsCallsHaveNoReserve(t *testing.T) {
	for name, tt := range map[string]struct {
		left  time.Duration
		calls int
	}{"6 minutes left": {6 * time.Minute, 2}, "4 minutes left": {4 * time.Minute, 1}} {
		t.Run(name, func(t *testing.T) {
			e := newReserveEnv(t, []string{"a"})
			e.work.pushErrs = []error{errMoved, nil}
			e.work.remote = []gitops.MergeResult{{Conflicts: []string{"x.go"}}}
			report := e.run(t, ending(finished(implementerReport, sess1, 3, 1), e.left(tt.left)), finished("Resolved.", sess2, 3, 1))
			if len(e.runner.reqs) != tt.calls {
				t.Fatalf("%d calls, want %d:\n%s", len(e.runner.reqs), tt.calls, report)
			}
			if tt.calls == 2 {
				if got := e.before(t, 1); got != 0 {
					t.Errorf("the call ends %s before the job deadline, want at it", got)
				}
				return
			}
			if !slices.Equal(e.work.pushed, []string{keptAt}) || !strings.Contains(report, callMoved+" needs 5m0s") {
				t.Errorf("pushed %v, report:\n%s", e.work.pushed, report)
			}
		})
	}
}

// #723 FR-15, FR-17: the reproducer's `TEST:` command is a check step, and its retry follows the rule.
func TestTheReproducersRetryFollowsTheRule(t *testing.T) {
	passing := "COMMIT: test: x (#9)\n\nx\nTEST: go test ./counter"
	for name, tt := range map[string]struct {
		text  string
		left  time.Duration // when the first call ends; the command then takes 2 minutes, or end when longer
		calls int
		end   time.Duration // what the retry leaves before the job deadline
		want  string
	}{
		"a measured command":       {passing, 9 * time.Minute, 2, 2 * time.Minute, ""},
		"a measured command, late": {passing, 7 * time.Minute, 1, 0, callTest + " needs 7m0s before the job deadline, and 5m0s is left"},
		"#845 AC-30: a command of 6 minutes, with no time for a second run": {passing, 20 * time.Minute, 2, 6 * time.Minute, ""},
		"no TEST: line": {"COMMIT: test: x (#9)\n\nx", 9 * time.Minute, 1, 0, callTestLine + " needs 10m0s before the job deadline, and 9m0s is left"},
	} {
		t.Run(name, func(t *testing.T) {
			runner := &endRunner{}
			mem, svc, _ := bugSetup(t, runner, &fakeWork{changed: [][]string{{"a_test.go"}}})
			clock := withJobDeadline(svc)
			inner := svc.States.Checks
			svc.States.Checks = func(ctx context.Context, dir, c string) (string, error) {
				clock.t = clock.t.Add(max(tt.end, 2*time.Minute))
				return inner(ctx, dir, c)
			}
			runner.steps = []runStep{
				ending(finished(tt.text, sess1, 3, 1), func() { clock.t = svc.Deadline.Add(-tt.left) }),
				finished("COMMIT: test: x (#9)\n\nx\nTEST: fails go test ./counter", sess2, 3, 1),
			}
			if ran, err := svc.RunState(context.Background(), 9); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			report := lastComment(mem, 9)
			if len(runner.reqs) != tt.calls || !strings.Contains(report, tt.want) {
				t.Fatalf("%d calls, want %d and %q in:\n%s", len(runner.reqs), tt.calls, tt.want, report)
			}
			if tt.calls == 2 {
				if got := svc.Deadline.Sub(runner.ends[1]); got != tt.end {
					t.Errorf("the retry ends %s before the job deadline, want %s", got, tt.end)
				}
			}
		})
	}
}

// #723 TD-3: `/ai resolve-conflicts` follows the same rule, and its report names the refused call.
func TestResolveConflictsNamesTheRefusedCall(t *testing.T) {
	for name, tt := range map[string]struct {
		start, end time.Duration // left before the job deadline when the command runs, and when its call ends
		calls      int
		want       []string
	}{
		"a check retry that does not fit": {40 * time.Minute, 9 * time.Minute, 1, []string{"The job ran out of time", "the check retry needs 10m0s before the job deadline, and 9m0s is left", "Nothing"}},
		"due within the reserve":          {4 * time.Minute, 4 * time.Minute, 0, []string{"The job ran out of time", "did not start"}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newResolveEnv(t, "status/in-review", &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}}, agent.Result{Text: resolution})
			e.svc.States.Project.Checks = []string{"a", "b"}
			e.svc.States.Checks = checksFailing(1)
			clock := withJobDeadline(e.svc)
			clock.t = e.svc.Deadline.Add(-tt.start)
			e.svc.Runner = &afterRunner{Runner: e.runner, after: func() { clock.t = e.svc.Deadline.Add(-tt.end) }}
			report := e.report(t, e.command(t, 5, ""))
			if len(e.runner.tasks) != tt.calls || slices.Contains(e.work.pushed, "ai/5-x") || len(e.work.pushed) != tt.calls { // #814: the work of a call is kept
				t.Errorf("%d calls, pushed %v; want %d, and no push to the pull request's branch", len(e.runner.tasks), e.work.pushed, tt.calls)
			}
			for _, w := range tt.want {
				if !strings.Contains(strings.ToLower(report), strings.ToLower(w)) {
					t.Errorf("report misses %q:\n%s", w, report)
				}
			}
		})
	}
}
