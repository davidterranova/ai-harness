package dispatch

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// A project check that fails runs a second time on the same files, and the engine acts on what that run
// shows (#845). checkRule is the one rule for it: whether the second run starts, and what the check's result
// then is. The reproducer's `TEST:` command never goes through it.

// The results of a failed check, as the log names them.
const (
	settledFailedAgain = "failed_again"
	settledUnstable    = "unstable"
	settledUnconfirmed = "not_confirmed"
)

// checkOutcome is the settled result of one project check, with the output and the error of the failure it
// keeps: the second run's when the check failed again, else the first's. Both are zero when the check never
// failed.
type checkOutcome struct {
	nextactions.CheckResult
	out string
	err error
}

// failure is the output of the failure followed by its error; "" when the check never failed.
func (o checkOutcome) failure() string {
	if o.err == nil {
		return ""
	}
	return o.out + "\n" + o.err.Error()
}

// checkTimes is how long a pass took: in all without its second runs, and its longest run of one check, a
// second run included.
type checkTimes struct{ step, longest time.Duration }

// checkRule settles the project checks of one pass.
type checkRule struct {
	// run runs a check. A *jobDeadlineError tells that the job deadline cut the run, so it gave no verdict; in
	// the Stop hook, that the call's end or the check's own time limit did.
	run func(ctx context.Context, command string) (string, error)
	// tree is a hash of the files that the engine would commit.
	tree func(ctx context.Context) (string, error)
	// left is the time left before the job deadline, or before the Stop hook stops its checks; ok is false
	// without such an end.
	left func() (d time.Duration, ok bool)
	now  func() time.Time
	// margin is the time a second run must leave before the job deadline.
	margin time.Duration
	// all goes on past a failed check. late starts the second runs only after every first run.
	all, late bool
	log       *slog.Logger
}

// firstRun is a check whose first run failed: the files it ran on, and how long it took.
type firstRun struct {
	tree    string
	treeErr error
	took    time.Duration
}

// settle runs the checks in their order and returns the outcome of each. Without all, it stops at the first
// that fails. The error is the *jobDeadlineError of a first run that the job deadline cut: that check and
// those after it are not completed.
func (r checkRule) settle(ctx context.Context, commands []string) ([]checkOutcome, checkTimes, error) {
	var (
		times  checkTimes
		cut    error
		second time.Duration
		failed = map[int]firstRun{}
		start  = r.now()
	)
	outcomes := make([]checkOutcome, len(commands))
	for i, c := range commands {
		outcomes[i].CheckResult = nextactions.CheckResult{Command: c, Result: nextactions.CheckNotCompleted}
	}
	confirm := func(i int) {
		took := r.again(ctx, &outcomes[i], failed[i])
		second += took
		times.longest = max(times.longest, took)
	}
	for i := range outcomes {
		first, err := r.first(ctx, &outcomes[i])
		if err != nil {
			cut = err
			break
		}
		times.longest = max(times.longest, first.took)
		if outcomes[i].Result == nextactions.CheckPassed {
			continue
		}
		failed[i] = first
		if !r.late {
			confirm(i)
		}
		if outcomes[i].Result == nextactions.CheckFailed && !r.all {
			break
		}
	}
	if r.late {
		for i := range outcomes {
			if _, ok := failed[i]; ok {
				confirm(i)
			}
		}
	}
	times.step = r.now().Sub(start) - second
	return outcomes, times, cut
}

// first is the first run of a check, whose result it notes in o. Its error is the *jobDeadlineError of a run
// that was cut.
func (r checkRule) first(ctx context.Context, o *checkOutcome) (firstRun, error) {
	var f firstRun
	f.tree, f.treeErr = r.tree(ctx)
	start := r.now()
	out, err := r.run(ctx, o.Command)
	f.took = r.now().Sub(start)
	var jd *jobDeadlineError
	switch {
	case errors.As(err, &jd):
		return f, err
	case err == nil:
		o.Result = nextactions.CheckPassed
	default:
		o.Result, o.out, o.err = nextactions.CheckFailed, out, err
	}
	return f, nil
}

// again settles the failed check o: with a second run when one may start, whose time it returns.
func (r checkRule) again(ctx context.Context, o *checkOutcome, f firstRun) (took time.Duration) {
	attrs := []any{"check", o.Command, "first_run", f.took.Round(time.Second).String()}
	reason, err := r.refuse(ctx, f)
	if reason == "" {
		start := r.now()
		var out string
		out, err = r.run(ctx, o.Command)
		took = r.now().Sub(start)
		attrs = append(attrs, "second_run", took.Round(time.Second).String())
		var jd *jobDeadlineError
		switch {
		case errors.As(err, &jd):
			reason = nextactions.UnconfirmedCut
		case err != nil:
			o.out, o.err = out, err
			r.log.Warn("project check settled", append(attrs, "result", settledFailedAgain, "error", err)...)
			return took
		default:
			o.Result, o.Unstable = nextactions.CheckPassed, true
			r.log.Warn("project check settled", append(attrs, "result", settledUnstable)...)
			return took
		}
	}
	o.Unconfirmed = reason
	attrs = append(attrs, "result", settledUnconfirmed, "reason", reason)
	if err != nil {
		attrs = append(attrs, "error", err)
	}
	r.log.Warn("project check settled", attrs...)
	return took
}

// refuse is why no second run of a check may start after its first run f, "" when one may. The error is the
// one that kept the files from being compared.
func (r checkRule) refuse(ctx context.Context, f firstRun) (reason string, err error) {
	if left, ok := r.left(); ok && (left <= 0 || left < f.took+r.margin) {
		return nextactions.UnconfirmedNoTime, nil
	}
	if f.treeErr != nil {
		return nextactions.UnconfirmedUnread, f.treeErr
	}
	tree, err := r.tree(ctx)
	switch {
	case err != nil:
		return nextactions.UnconfirmedUnread, err
	case tree != f.tree:
		return nextactions.UnconfirmedChanged, nil
	}
	return "", nil
}

// checkPass is one pass of the engine over the project's checks.
type checkPass struct {
	// issue and agent are what the log names.
	issue int64
	agent string
	// gate is the gate of the run the pass belongs to: it measures the memory, and it keeps the unstable
	// checks and the failures not confirmed for the comment that ends the run. nil for no run.
	gate      *resumeGate
	margin    time.Duration
	all, late bool
}

// runPass runs the project's checks as p says, through checkRule. The error is the *jobDeadlineError of a
// pass that the job deadline cut.
func (s *Service) runPass(ctx context.Context, p checkPass) ([]checkOutcome, checkTimes, error) {
	rule := checkRule{
		run:  func(ctx context.Context, command string) (string, error) { return s.runCheck(ctx, p.gate, command) },
		tree: s.States.Work.WorkTree,
		left: func() (time.Duration, bool) {
			if s.Deadline.IsZero() {
				return 0, false
			}
			return s.Deadline.Sub(s.now()), true
		},
		now: s.now, margin: p.margin, all: p.all, late: p.late,
		log: s.Log.With("issue", p.issue, "agent", p.agent),
	}
	outcomes, times, err := rule.settle(ctx, s.States.Project.Checks)
	p.gate.noteChecks(outcomes)
	return outcomes, times, err
}

// firstFailed is the first failed check of a pass, false when none failed.
func firstFailed(outcomes []checkOutcome) (checkOutcome, bool) {
	for _, o := range outcomes {
		if o.Result == nextactions.CheckFailed {
			return o, true
		}
	}
	return checkOutcome{}, false
}

// resultsOf are the results of a pass, without the outputs.
func resultsOf(outcomes []checkOutcome) []nextactions.CheckResult {
	results := make([]nextactions.CheckResult, len(outcomes))
	for i, o := range outcomes {
		results[i] = o.CheckResult
	}
	return results
}
