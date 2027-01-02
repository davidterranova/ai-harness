package dispatch

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

// The tips of these tests: a merged one shows in fakeBase.tree.
const (
	tip1 = "1111111111111111111111111111111111111111"
	tip2 = "2222222222222222222222222222222222222222"
	tip3 = "3333333333333333333333333333333333333333"
	tip4 = "4444444444444444444444444444444444444444"
)

// baseEnv is a reserveEnv with one check, which fails on the trees failsOn picks and takes takes. ran are the
// trees it ran on.
type baseEnv struct {
	*reserveEnv
	ran   []string
	takes []time.Duration // of each run of the check, the later ones none
}

// untilStopped, in baseEnv.takes, is a check that runs until its context stops it, and then takes the check
// runner's 10 seconds to end.
const untilStopped time.Duration = -1

func newBaseEnv(t *testing.T, failsOn func(tree string) bool, tips ...string) *baseEnv {
	t.Helper()
	e := &baseEnv{reserveEnv: newReserveEnv(t, []string{"a"})}
	e.work.tips = tips
	e.svc.States.Checks = func(ctx context.Context, _, _ string) (string, error) {
		e.ran = append(e.ran, e.work.tree)
		if n := len(e.ran); n <= len(e.takes) {
			takes := e.takes[n-1]
			if takes == untilStopped {
				end, ok := ctx.Deadline()
				if !ok {
					t.Error("the check has no limit that stops it")
				}
				takes = time.Until(end) + 10*time.Second
			}
			e.clock.t = e.clock.t.Add(takes)
		}
		if failsOn(e.work.tree) {
			return "--- FAIL", errCheck
		}
		return "ok", nil
	}
	return e
}

// body gives ticket 4 its description.
func (e *baseEnv) body(t *testing.T, body string) {
	t.Helper()
	if err := e.mem.EditIssueBody(context.Background(), 4, body); err != nil {
		t.Fatal(err)
	}
}

func never(string) bool  { return false }
func always(string) bool { return true }

func holds(tip string) func(string) bool {
	return func(tree string) bool { return strings.Contains(tree, tip) }
}

func (e *baseEnv) wantRan(t *testing.T, trees ...string) {
	t.Helper()
	if !slices.Equal(e.ran, trees) {
		t.Errorf("the check ran on %q, want %q", e.ran, trees)
	}
}

// delivered holds that the run opened its pull request.
func (e *baseEnv) delivered(t *testing.T, report string) {
	t.Helper()
	if len(e.mem.Pulls) != 1 || e.mem.Pulls[0].Draft || !strings.HasPrefix(report, "✅") {
		t.Fatalf("no delivery, %d pull requests:\n%s", len(e.mem.Pulls), report)
	}
	for what, text := range map[string]string{"description": e.mem.Pulls[0].Body, "commit": e.work.commits[0]} {
		mustNotContain(t, what, text, "The engine merged", "moved during the run")
	}
}

func report1() runStep { return finished(implementerReport, sess1, 3, 1) }

// #843 AC-2, FR-11, TD-8, NFR-6: a clean merge before the checks is named in the report.
func TestTheBaseIsMergedBeforeTheChecks(t *testing.T) {
	e := newBaseEnv(t, never, tip1)
	report := e.run(t, report1())
	e.delivered(t, report)
	e.wantRan(t, "+"+tip1)
	mustContain(t, "report", report, "The engine merged `main` at `111111111111` into the change")
	mustContain(t, "log", e.logs.String(), `msg="merged the base before the checks" issue=4 agent=implementer base=main commit=`+tip1)
	if e.work.always != 1 {
		t.Error("the delivery did not make a commit of its own")
	}
}

// #843 AC-4, FR-3, NFR-2: a base that did not move costs one fetch and changes nothing.
func TestABaseThatDidNotMove(t *testing.T) {
	e := newBaseEnv(t, never)
	report := e.run(t, report1())
	e.delivered(t, report)
	e.wantRan(t, "")
	if !slices.Equal(e.work.fetched, []string{"main"}) || len(e.runner.reqs) != 1 || e.work.always != 0 {
		t.Errorf("fetched %v, %d calls, %d commits of a merge", e.work.fetched, len(e.runner.reqs), e.work.always)
	}
	mustNotContain(t, "report", report, "merged `main`", "`main` moved", "could not be")
}

// #843 AC-7, AC-8, AC-9, AC-18, TD-4, FR-6: each ending of a merge that is not made. The run goes on with its
// own change, and the report says why.
func TestAMergeThatIsNotMade(t *testing.T) {
	const marked = "x<!-- ai-harness:usage {} -->.go"
	conflict := map[string][]string{tip1: {"x.go", marked}}
	named := []string{"`x.go`", "ai-harness: usage", "/ai resolve-conflicts", "The merge was undone"}
	failing := func(err error) runStep { return runStep{res: agent.Result{SessionID: sess1}, err: err} }
	for name, tt := range map[string]struct {
		set   func(e *baseEnv)
		first runStep
		steps []runStep // the calls of the resolution
		want  []string
		log   string
	}{
		"no time for a call (AC-7)": {
			first: report1(), set: func(e *baseEnv) { e.runner.steps[0].do = e.left(9 * time.Minute) },
			want: append([]string{"the resolution of the base's conflicts needs 10m0s before the job deadline, and 9m0s is left"}, named...)},
		"markers left after 2 calls": {
			set:   func(e *baseEnv) { e.work.unresolved = []string{"x.go"} },
			first: report1(), steps: []runStep{finished("Kept both.", sess1, 1, 1), finished("Really.", sess1, 1, 1)},
			want: append([]string{"conflict markers are left in `x.go` after 2 calls"}, named...)},
		"a question": {first: report1(), steps: []runStep{finished("NEEDS_INPUT: Which side <!-- ai-harness:usage {} --> wins?", sess1, 1, 1)},
			want: append([]string{"What the agent asked:", "Which side", "wins?"}, named...)},
		"the agent's timeout":  {first: report1(), steps: []runStep{failing(&agent.TimeoutError{Agent: "implementer", Timeout: 40 * time.Minute})}, want: named},
		"a stall":              {first: report1(), steps: []runStep{failing(&agent.StalledError{Agent: "implementer"})}, want: named},
		"the turn limit":       {first: report1(), steps: []runStep{atTurnLimit("implementer", sess1, 9, 1), atTurnLimit("implementer", sess1, 5, 1)}, want: named},
		"the usage limit":      {first: report1(), steps: []runStep{failing(&agent.UsageLimitError{Agent: "implementer"})}, want: named},
		"another error":        {first: report1(), steps: []runStep{failing(errors.New("the CLI broke"))}, want: append([]string{"the CLI broke"}, named...)},
		"a failed fetch":       {first: report1(), set: func(e *baseEnv) { e.work.fetchErr = errors.New("no route <!-- ai-harness:usage {} -->") }, want: []string{"`main` could not be read before the checks", "no route", "ai-harness: usage"}, log: "no route"},
		"a merge that crashes": {first: report1(), set: func(e *baseEnv) { e.work.bringErr = errors.New("unrelated histories") }, want: []string{"`main` could not be merged before the checks", "unrelated histories"}, log: "unrelated histories"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newBaseEnv(t, never, tip1)
			e.work.conflicts = conflict
			steps := append([]runStep{tt.first}, tt.steps...)
			e.runner.steps = steps
			if tt.set != nil {
				tt.set(e)
			}
			report := e.run(t, steps...)
			e.delivered(t, report)
			e.wantRan(t, "")
			if got := len(e.runner.reqs); got != len(steps) {
				t.Errorf("%d calls, want %d", got, len(steps))
			}
			mustContain(t, "report", report, tt.want...)
			mustNotContain(t, "report", report, "ai-harness:usage {}")
			mustContain(t, "log", e.logs.String(), "level=WARN", "base=main", tt.log)
		})
	}
}

// #843 AC-6, TD-4: the agent resolves the conflict in a call that is no check attempt and no report.
func TestTheAgentResolvesTheBasesConflict(t *testing.T) {
	e := newBaseEnv(t, never, tip1)
	e.work.conflicts = map[string][]string{tip1: {"x.go"}}
	report := e.run(t, report1(), finished("COMMIT: fix: not a report\n\nKept both.", sess2, 1, 1))
	e.delivered(t, report)
	e.wantRan(t, "+"+tip1)
	mustContain(t, "task", e.runner.reqs[1].Task, "issue #4", "`x.go`", "`main` moved during the run", "needs no `COMMIT:` line")
	if e.runner.reqs[1].Resume != sess1 {
		t.Errorf("the resolution resumed %q", e.runner.reqs[1].Resume)
	}
	mustContain(t, "report", report, "The agent resolved the conflicts in `x.go`")
	mustNotContain(t, "report", report, "not a report")
}

// #843 AC-10, EC-5: a pause during the resolution ends the run as any pause.
func TestAPauseDuringTheResolution(t *testing.T) {
	e := newBaseEnv(t, never, tip1)
	e.work.conflicts = map[string][]string{tip1: {"x.go"}}
	report := e.run(t, report1(), ending(finished("Kept both.", sess1, 1, 1), func() { addLabel(t, e.mem, 4, labelPaused) }))
	if len(e.work.pushed) != 0 || len(e.ran) != 0 {
		t.Errorf("pushed %v, checked %v", e.work.pushed, e.ran)
	}
	mustContain(t, "report", report, "was stopped (`ai/paused`)")
	mustNotContain(t, "report", report, "resolve-conflicts")
}

// #843 EC-6, TD-4: the job deadline stops the resolution, and the change is kept without the merge.
func TestTheDeadlineDuringTheResolution(t *testing.T) {
	e := newBaseEnv(t, never, tip1)
	e.work.conflicts = map[string][]string{tip1: {"x.go"}}
	killed := ending(runStep{err: errors.New("signal: killed")}, e.left(-time.Second))
	report := e.run(t, report1(), killed)
	if !slices.Equal(e.work.pushed, []string{implementerBranch}) || e.work.tree != "" {
		t.Fatalf("pushed %v, the tree %q:\n%s", e.work.pushed, e.work.tree, report)
	}
	mustContain(t, "report", report, "the job's time ran out", "in the draft pull request", "`x.go`", "/ai resolve-conflicts")
	keptRecord(t, e.svc, e.mem, 4)
}

// #843 TD-5, AC-12, AC-14, AC-15: what the comparison finds, in the retry task.
func TestAFailureAfterAMergeIsCompared(t *testing.T) {
	const blames, unknown = "fails only after the engine merged `main` at `111111111111`", "it is not known whether that merge makes the check fail"
	for name, tt := range map[string]struct {
		fails     func(string) bool
		takes     []time.Duration
		left      time.Duration // when the first check step starts
		want, not []string
		ran       []string // before the retry
	}{
		// A failed check runs twice before it is compared (#845).
		"only after the merge (AC-12)": {holds(tip1), nil, 40 * time.Minute, []string{blames, "`main`"}, []string{unknown}, []string{"+" + tip1, "+" + tip1, ""}},
		"without it too (AC-14)":       {always, nil, 40 * time.Minute, nil, []string{blames, unknown, "`main`"}, []string{"+" + tip1, "+" + tip1, ""}},
		"no time for it (AC-15)":       {holds(tip1), []time.Duration{time.Minute}, 11 * time.Minute, []string{unknown}, []string{blames}, []string{"+" + tip1, "+" + tip1}},
		"no time to stop it":           {holds(tip1), []time.Duration{time.Minute}, 11*time.Minute + 30*time.Second, []string{unknown}, []string{blames}, []string{"+" + tip1, "+" + tip1}},
		"cut by the time it has":       {always, []time.Duration{2 * time.Minute, 0, untilStopped}, 14 * time.Minute, []string{unknown}, []string{blames}, []string{"+" + tip1, "+" + tip1, ""}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newBaseEnv(t, tt.fails, tip1)
			e.takes = tt.takes
			e.work.returning = func() { e.clock.t = e.clock.t.Add(5 * time.Second) }
			ran := 0
			e.run(t, ending(report1(), e.left(tt.left)), ending(report1(), func() { ran = len(e.ran) }))
			if len(e.runner.reqs) != 2 {
				t.Fatalf("%d calls, want the retry", len(e.runner.reqs))
			}
			if !slices.Equal(e.ran[:ran], tt.ran) {
				t.Errorf("the check ran on %q before the retry, want %q", e.ran[:ran], tt.ran)
			}
			task := e.runner.reqs[1].Task
			mustContain(t, "task", task, append([]string{"The project check `a` failed"}, tt.want...)...)
			mustNotContain(t, "task", task, tt.not...)
		})
	}
}

// #843 AC-13, EC-13, TD-6: a run that ends on a failed check keeps its change when a merge causes the failure
// or may cause it, and no comparison is made without a new merge.
func TestARunThatEndsOnAFailureOfTheMerge(t *testing.T) {
	for name, tt := range map[string]struct {
		fails func(string) bool
		tips  []string
		left  time.Duration // when the last check step starts
		want  string        // "" when the work is discarded
		ran   []string
	}{
		"found before, no new merge (AC-13)": {holds(tip1), []string{tip1}, 30 * time.Minute, "fails only after the engine merged `main` at `111111111111`", []string{"+" + tip1, "+" + tip1, "", "+" + tip1, "+" + tip1}},
		"found before, a later merge is not the cause": {holds(tip1), []string{tip1, tip2}, 30 * time.Minute, "merged `main` at `111111111111`",
			[]string{"+" + tip1, "+" + tip1, "", "+" + tip1 + "+" + tip2, "+" + tip1 + "+" + tip2, "+" + tip1}},
		"merged before the last step": {func(tree string) bool { return tree == "" || strings.Contains(tree, tip2) }, []string{"", tip2}, 30 * time.Minute, "", []string{"", "", "+" + tip2, "+" + tip2, ""}},
		"unknown":                     {always, []string{"", tip2}, 9 * time.Minute, "it is not known whether", []string{"", "", "+" + tip2, "+" + tip2}},
		"fails without it too":        {always, []string{tip1}, 30 * time.Minute, "", []string{"+" + tip1, "+" + tip1, "", "+" + tip1, "+" + tip1}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newBaseEnv(t, tt.fails, tt.tips...)
			report := e.run(t, report1(), ending(report1(), e.left(tt.left)))
			e.wantRan(t, tt.ran...)
			failedInProgress(t, e.mem)
			mustContain(t, "report", report, "the check `a` still fails after 2 attempts")
			mustContain(t, "usage record", report, `"cause":"checks"`)
			if tt.want == "" {
				noRecord(t, e.svc, e.mem, 4)
				if len(e.work.pushed) != 0 {
					t.Errorf("pushed %v", e.work.pushed)
				}
				return
			}
			mustContain(t, "report", report, tt.want, "in the draft pull request", "/ai retry")
			rec := keptRecord(t, e.svc, e.mem, 4)
			mustContain(t, "stop", rec.Stop, "still fails after 2 attempts", tt.want)
			if rec.Cause != "checks" || len(rec.Checks) != 1 || rec.Checks[0].Result != "failed" {
				t.Errorf("record = %+v", rec)
			}
			mustContain(t, "description", e.mem.Pulls[0].Body, tt.want)
			mustNotContain(t, "commit", e.work.commits[0], "merged")
		})
	}
}

// #843 AC-16, FR-10, AC-17: a base that always moves is merged before each of the 3 check steps, and not after.
func TestABusyBaseIsMergedABoundedNumberOfTimes(t *testing.T) {
	e := newBaseEnv(t, func(tree string) bool { return tree == "+"+tip1 }, tip1, tip2, tip3, tip4)
	e.body(t, acTicket("AC-1"))
	covered := finished(coverageReport("fix: x", "- **AC-1** a: T"), sess1, 1, 1)
	report := e.run(t, report1(), report1(), covered)
	e.delivered(t, report)
	e.wantRan(t, "+"+tip1, "+"+tip1, "", "+"+tip1+"+"+tip2, "+"+tip1+"+"+tip2+"+"+tip3)
	if len(e.work.fetched) != 3 {
		t.Errorf("%d fetches, want 3", len(e.work.fetched))
	}
}

// #843 TD-6: the check step after the Coverage request fails because of a merge: the finished change is kept.
func TestTheWorkIsKeptAfterTheCoverageRequest(t *testing.T) {
	e := newBaseEnv(t, func(tree string) bool { return tree == "first" || strings.Contains(tree, tip3) }, "", "", tip3)
	e.work.tree = "first"
	e.body(t, acTicket("AC-1"))
	report := e.run(t, report1(), ending(report1(), func() { e.work.tree = "" }), report1())
	keptRecord(t, e.svc, e.mem, 4)
	mustContain(t, "report", report, "fails only after the engine merged")
}

// #843 TD-4: after a resolution that hit the usage limit, no Coverage request would get through.
func TestNoCoverageRequestAfterTheUsageLimit(t *testing.T) {
	e := newBaseEnv(t, never, tip1)
	e.work.conflicts = map[string][]string{tip1: {"x.go"}}
	e.body(t, acTicket("AC-1"))
	report := e.run(t, report1(), runStep{err: &agent.UsageLimitError{Agent: "implementer"}})
	e.delivered(t, report)
	mustContain(t, "report", report, "no line for AC-1")
}

// #843 AC-26, EC-17, TD-4: a tip whose merge was undone is not tried again, and the agent is told once.
func TestAnUndoneTipIsNotTriedAgain(t *testing.T) {
	e := newBaseEnv(t, func(string) bool { return false }, tip1, tip1, tip2)
	e.work.conflicts = map[string][]string{tip1: {"x.go"}}
	e.svc.States.Checks = checksFailingAt(1)
	report := e.run(t, report1(), finished("NEEDS_INPUT: which?", sess1, 1, 1), report1())
	e.delivered(t, report)
	if len(e.runner.reqs) != 3 {
		t.Errorf("%d calls, want no second resolution", len(e.runner.reqs))
	}
	mustContain(t, "task", e.runner.reqs[2].Task, "the engine undid its merge of `main`", "`x.go`")
	if n := strings.Count(report, "The merge was undone"); n != 1 {
		t.Errorf("the report names the undone merge %d times", n)
	}
}

// #843 AC-20, EC-8: a reply that changes nothing after a merge does not end the run.
func TestAReplyWithoutAChangeAfterAMerge(t *testing.T) {
	e := newBaseEnv(t, holds("never"), tip1)
	e.work.changed = [][]string{{"x.go"}, nil}
	e.svc.States.Checks = checksFailingAt(1)
	e.delivered(t, e.run(t, report1(), report1()))
}

// #843 AC-21, EC-9: without a check step the base is not fetched.
func TestNoCheckStepNoMerge(t *testing.T) {
	for name, changed := range map[string][][]string{"no file": nil, "only CI files": {{".gitea/workflows/ci.yaml"}, nil}} {
		t.Run(name, func(t *testing.T) {
			e := newBaseEnv(t, never, tip1)
			e.work.changed = changed
			e.run(t, report1())
			if len(e.work.fetched) != 0 || len(e.ran) != 0 {
				t.Errorf("fetched %v, checked %v", e.work.fetched, e.ran)
			}
		})
	}
}

// #843 AC-23, EC-14: a repository with no check has its base merged too.
func TestTheBaseIsMergedWithoutAProjectCheck(t *testing.T) {
	e := newBaseEnv(t, never, tip1)
	e.svc.States.Project.Checks = nil
	report := e.run(t, report1())
	e.delivered(t, report)
	if e.work.tree != "+"+tip1 {
		t.Errorf("the tree is %q", e.work.tree)
	}
}

// #843 TD-3, A-1: `/ai resolve-conflicts` shares the loop, without the base step.
func TestResolveConflictsMakesNoBaseStep(t *testing.T) {
	work := &fakeWork{changed: [][]string{{"a.go"}}, fakeBase: fakeBase{tips: []string{tip1}}}
	_, svc := workSetup(t, &scriptRunner{replies: []agent.Result{{Text: "Done."}}}, work, nil)
	a, err := svc.agentNamed("implementer", "", "")
	if err != nil {
		t.Fatal(err)
	}
	is, _ := svc.T.GetIssue(context.Background(), 4)
	r := &stateRun{s: svc, is: is, agent: a, work: &runWork{branch: implementerBranch, base: "main"}}
	if _, err := r.resolveAndCheck(context.Background(), fixedTask("task", "Merge."), gitops.MergeResult{Conflicts: []string{"a.go"}}, false); err != nil {
		t.Fatal(err)
	}
	if len(work.fetched) != 0 {
		t.Errorf("fetched %v", work.fetched)
	}
}

// #843 AC-25, EC-16: the retry is refused after a merge, and the change is kept though no file changed since.
func TestARefusedRetryAfterAMergeKeepsTheWork(t *testing.T) {
	e := newBaseEnv(t, always, tip1)
	e.work.changed = [][]string{{"x.go"}, nil}
	report := e.run(t, ending(report1(), e.left(9*time.Minute)))
	if !slices.Equal(e.work.pushed, []string{implementerBranch}) || e.work.always != 1 || e.work.tree != "+"+tip1 {
		t.Fatalf("pushed %v, tree %q:\n%s", e.work.pushed, e.work.tree, report)
	}
	mustContain(t, "report", report, "Its unfinished work is on the branch")
}

var errWorkflows = errors.New("git push: exit status 1: ! [remote rejected] HEAD -> ai/4-issue-4 (refusing to allow a GitHub App to create or update workflow `.github/workflows/ci.yaml` without `workflows` permission)")

// #843 AC-24, EC-15, TD-7: a push refused because a merge carries a workflow file.
func TestAPushRefusedForAWorkflowFile(t *testing.T) {
	stopped := func(e *baseEnv) []runStep { return []runStep{ending(report1(), e.left(9*time.Minute))} }
	done := func(*baseEnv) []runStep { return []runStep{report1()} }
	for name, tt := range map[string]struct {
		fails    func(string) bool
		steps    func(e *baseEnv) []runStep
		pushErrs []error
		brought  []string
		left     []string
		kept     bool
	}{
		"of a delivery":         {never, done, []error{errWorkflows}, []string{".github/workflows/ci.yaml"}, nil, true},
		"with edits left out":   {never, done, []error{errWorkflows}, []string{".github/workflows/ci.yaml"}, []string{"y.go"}, true},
		"of unfinished work":    {always, stopped, []error{errWorkflows}, []string{".github/workflows/ci.yaml"}, nil, true},
		"of a kept branch":      {never, done, []error{errMoved, errMoved, errMoved, errWorkflows}, []string{".github/workflows/ci.yaml"}, nil, true},
		"no workflow file":      {never, done, []error{errWorkflows}, []string{"x.go"}, nil, false},
		"for another reason":    {never, done, []error{errDenied}, []string{".github/workflows/ci.yaml"}, nil, false},
		"without the merge too": {never, done, []error{errWorkflows, errWorkflows}, []string{".github/workflows/ci.yaml"}, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			e := newBaseEnv(t, tt.fails, tip1)
			e.work.pushErrs, e.work.brought, e.work.left = tt.pushErrs, tt.brought, tt.left
			report := e.run(t, tt.steps(e)...)
			failedInProgress(t, e.mem)
			if !tt.kept {
				if len(e.work.pushed) != 0 {
					t.Errorf("pushed %v", e.work.pushed)
				}
				noRecord(t, e.svc, e.mem, 4)
				return
			}
			if !slices.Equal(e.work.pushed, []string{implementerBranch}) || e.work.tree != "" {
				t.Fatalf("pushed %v, tree %q:\n%s", e.work.pushed, e.work.tree, report)
			}
			mustContain(t, "report", report, "**Workflows** permission", "docs/onboarding.md", "`main`", "refused", "in the draft pull request", "before `/ai retry`")
			if len(tt.left) > 0 {
				mustContain(t, "report", report, "left out: `y.go`")
			}
			if last := e.ran[len(e.ran)-1]; last != "" {
				t.Errorf("the checks last ran on %q, want the pushed tree", last)
			}
			keptRecord(t, e.svc, e.mem, 4)
		})
	}
}

// The tests below are whole runs on a real repository, with a scripted agent (TD-9).

// baseMoves commits files to a branch of origin.
func baseMoves(t *testing.T, origin, branch string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(dir), "clone", "--quiet", "--branch", branch, origin, dir)
	for name, content := range files {
		writeFile(t, filepath.Join(dir, name), content)
	}
	gitIn(t, dir, "add", "--all")
	gitIn(t, dir, "commit", "--quiet", "-m", "the base moves")
	gitIn(t, dir, "push", "--quiet", "origin", "HEAD:"+branch)
	return strings.TrimSpace(gitIn(t, dir, "rev-parse", "HEAD"))
}

// realEnv is a run whose calls may move the base; check is the one project check.
type realEnv struct {
	mem    *forge.Memory
	svc    *Service
	runner *checkoutRunner
	origin string
}

func newRealEnv(t *testing.T, check func(dir string) error) *realEnv {
	t.Helper()
	e := &realEnv{runner: &checkoutRunner{t: t}}
	e.mem, e.svc, _, e.origin = guardSetup(t, e.runner, []string{"a"})
	e.svc.States.Checks = func(_ context.Context, dir, _ string) (string, error) { return "output", check(dir) }
	return e
}

// during is the step with more done in it.
func during(s checkoutStep, more func(dir string)) checkoutStep {
	do := s.do
	s.do = func(t *testing.T, dir string) {
		if do != nil {
			do(t, dir)
		}
		more(dir)
	}
	return s
}

func (e *realEnv) branchHolds(t *testing.T, commit string) bool {
	t.Helper()
	return strings.Contains(gitIn(t, e.origin, "branch", "--list", "--contains", commit), implementerBranch)
}

// #843 AC-1, AC-2, AC-3, AC-22: the checks run on both changes, and the commit holds the run's only.
func TestARealRunWhoseBaseMoves(t *testing.T) {
	var tip string
	checked := 0
	e := newRealEnv(t, func(dir string) error {
		checked++
		files := gitIn(t, dir, "ls-files", "--cached", "--others")
		if base := strings.TrimSpace(gitIn(t, dir, "rev-parse", "origin/main")); base != tip || !strings.Contains(files, "base.go") || !strings.Contains(files, "b.go") {
			return fmt.Errorf("origin/main at %s, files %s", base, files)
		}
		return nil
	})
	e.runner.steps = []checkoutStep{during(implementB(), func(string) {
		tip = baseMoves(t, e.origin, "main", map[string]string{"base.go": "package a\n", ".gitea/workflows/ci.yaml": "on: [push]\n"})
	})}
	runState(t, e.svc)
	report := lastComment(e.mem, 4)
	if checked != 1 || len(e.mem.Pulls) != 1 || !e.branchHolds(t, tip) {
		t.Fatalf("%d checks, %d pull requests:\n%s", checked, len(e.mem.Pulls), report)
	}
	mustContain(t, "report", report, "merged `main` at `"+shortSHA(tip)+"`", "b.go")
	mustNotContain(t, "report", report, "base.go", "CI files")
	if files := strings.TrimSpace(gitIn(t, e.origin, "show", "--format=", "--name-only", implementerBranch)); files != "b.go" {
		t.Errorf("the commit changes %q", files)
	}
	if got := remoteFile(t, e.origin, implementerBranch, ".gitea/workflows/ci.yaml"); got != "on: [push]\n" {
		t.Errorf("ci.yaml = %q", got)
	}
}

// #843 AC-5: a part's base is its parent branch; a move of the default branch is not merged.
func TestARealPartMergesItsParentBranchOnly(t *testing.T) {
	e := newRealEnv(t, func(string) error { return nil })
	gitIn(t, e.origin, "branch", "feature/x", "main")
	a, err := e.svc.agentNamed("implementer", "", "")
	if err != nil {
		t.Fatal(err)
	}
	r := &stateRun{s: e.svc, agent: a}
	r.is, _ = e.svc.T.GetIssue(context.Background(), 4)
	work := e.svc.States.Work
	if _, err := work.PrepareBranch(context.Background(), implementerBranch, "feature/x"); err != nil {
		t.Fatal(err)
	}
	r.work = &runWork{branch: implementerBranch, base: "feature/x", steps: baseSteps{on: true}}
	parent := baseMoves(t, e.origin, "feature/x", map[string]string{"parent.go": "package a\n"})
	baseMoves(t, e.origin, "main", map[string]string{"trunk.go": "package a\n"})
	writeFile(t, filepath.Join(e.svc.Dir, "b.go"), "package a\n")
	if _, err := r.baseStep(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if head, _ := work.HeadCommit(context.Background()); head != parent {
		t.Errorf("HEAD = %s, want the parent's tip %s", head, parent)
	}
}

// #843 AC-6, AC-19, AC-20: a conflict of the run's start and one of the base step are both resolved, a check
// fails once, and a reply that changes nothing delivers the work.
func TestARealRunResolvesTheBasesConflict(t *testing.T) {
	checks := 0
	e := newRealEnv(t, func(string) error {
		if checks++; checks <= 3 { // the first check step, with its second run (#845), and its comparison
			return errCheck
		}
		return nil
	})
	baseMoves(t, e.origin, "main", map[string]string{"z.go": "package z\n"})
	branchOnOrigin(t, e.origin, implementerBranch, func(dir string) { writeFile(t, filepath.Join(dir, "a.go"), "package ours\n") })
	first := baseMoves(t, e.origin, "main", map[string]string{"a.go": "package theirs\n"})
	var second string
	start := during(writes(map[string]string{"a.go": "package both\n", "b.go": "package run\n"}), func(string) {
		second = baseMoves(t, e.origin, "main", map[string]string{"b.go": "package base\n"})
	})
	start.res, start.err = implementB().res, nil
	resolve := writes(map[string]string{"b.go": "package resolved\n"})
	resolve.res, resolve.err = agent.Result{Text: "Kept both."}, nil
	e.runner.steps = []checkoutStep{start, resolve, {res: implementB().res}}
	runState(t, e.svc)
	report := lastComment(e.mem, 4)
	if len(e.mem.Pulls) != 1 || !e.branchHolds(t, first) || !e.branchHolds(t, second) {
		t.Fatalf("%d pull requests:\n%s", len(e.mem.Pulls), report)
	}
	for name, want := range map[string]string{"a.go": "package both\n", "b.go": "package resolved\n"} {
		if got := remoteFile(t, e.origin, implementerBranch, name); got != want {
			t.Errorf("%s = %q", name, got)
		}
	}
}

// #843 AC-11, AC-25, EC-16: what a stopped run leaves on the branch, with real time limits.
func TestARealStoppedRunKeepsItsChange(t *testing.T) {
	for name, tt := range map[string]struct {
		start  bool // the branch is resumed, and a.go conflicts with the base: resolving it is the run's only change
		base   map[string]string
		second func(e *realEnv, late func()) []checkoutStep
		first  bool // the clock moves during the first call
		merged bool
	}{
		"EC-16: the start's merge completed, the newer one undone": {start: true, base: map[string]string{"a.go": "package newer\n"}, first: true},
		"AC-11: the deadline during the resolution": {base: map[string]string{"b.go": "package base\n"},
			second: func(_ *realEnv, late func()) []checkoutStep {
				return []checkoutStep{{do: func(*testing.T, string) { late() }, err: errors.New("signal: killed")}}
			}},
		"AC-25: the retry refused after a clean merge": {base: map[string]string{"base.go": "package a\n"}, first: true, merged: true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newRealEnv(t, func(string) error { return errCheck })
			var skipped time.Duration
			e.svc.Now = func() time.Time { return time.Now().Add(skipped) }
			e.svc.JobTimeout, e.svc.Deadline = 55*time.Minute, time.Now().Add(50*time.Minute)
			var tip, startTip string
			call, file, want := implementB(), "b.go", "package a // b\n"
			if tt.start {
				branchOnOrigin(t, e.origin, implementerBranch, func(dir string) { writeFile(t, filepath.Join(dir, "a.go"), "package ours\n") })
				startTip = baseMoves(t, e.origin, "main", map[string]string{"a.go": "package theirs\n"})
				file, want = "a.go", "package both\n"
				call.do = writes(map[string]string{file: want}).do
			}
			e.runner.steps = []checkoutStep{during(call, func(string) {
				tip = baseMoves(t, e.origin, "main", tt.base)
				if tt.first {
					skipped = 41 * time.Minute
				}
			})}
			if tt.second != nil {
				e.runner.steps = append(e.runner.steps, tt.second(e, func() { skipped = 51 * time.Minute })...)
			}
			runState(t, e.svc)
			report := lastComment(e.mem, 4)
			if got := remoteFile(t, e.origin, implementerBranch, file); got != want {
				t.Errorf("%s = %q, want %q", file, got, want)
			}
			if tt.start && !e.branchHolds(t, startTip) {
				t.Error("the branch does not hold the merge of the run's start")
			}
			if e.branchHolds(t, tip) != tt.merged {
				t.Errorf("the branch holds the base's tip: %t, want %t", !tt.merged, tt.merged)
			}
			mustContain(t, "report", report, "Its unfinished work is on the branch")
			keptRecord(t, e.svc, e.mem, 4)
		})
	}
}
