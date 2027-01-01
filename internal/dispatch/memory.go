package dispatch

import (
	"context"
	"errors"
	"fmt"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/memwatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// The memory of a run (#816): its gate holds one measure, with a window per call of its agent and per check
// of the engine. The measurement and its thresholds are memwatch's; here are the cause it gives a failed
// run, the sentence of its report, and the warning in the log.

// workError marks an error an agent call or a check ended with, or a result of one that the engine
// refused, to tell it from the error of an engine step. It shows and unwraps to the error.
type workError struct{ err error }

func (e *workError) Error() string { return e.err.Error() }
func (e *workError) Unwrap() error { return e.err }

// ofWork marks err as a call's or a check's; nil stays nil.
func ofWork(err error) error {
	if err == nil {
		return nil
	}
	return &workError{err}
}

// newMemory is the measure of a new run; nil, which measures nothing, without a source.
func (s *Service) newMemory() *memwatch.Measure { return memwatch.New(s.Memory, s.memoryEvery) }

// watch opens the window of an agent call, or of a check, which runs with the returned context; close ends
// the window once it has returned.
func (g *resumeGate) watch(ctx context.Context, check bool) (_ context.Context, done func()) {
	if g == nil {
		return ctx, func() {}
	}
	g.lastCheck = check
	w := g.memory.Open()
	return memwatch.OnProcessesEnd(ctx, w.End), w.Close
}

// figures are the memory figures of the gate's run so far; the zero value when it was not measured.
func (g *resumeGate) figures() memwatch.Figures {
	if g == nil {
		return memwatch.Figures{}
	}
	return g.memory.Figures()
}

// causeOf is the cause of the gate's run that failed with err: usage.CauseMemory when sustained pressure was
// in progress as the processes of its last call or check ended, and that call or check made the run fail
// (#816, TD-4); else causeOf's. A stall keeps its own cause (TD-5 of #808).
func (g *resumeGate) causeOf(err error) usage.Cause {
	cause := causeOf(err)
	if g == nil || cause == usage.CauseCannotStart || cause == usage.CauseStalled || !g.memory.Short() || !g.failedByWork(err) {
		return cause
	}
	return usage.CauseMemory
}

// failedByWork tells whether the run's last call or check made it fail with err: it returned the error, the
// engine refused its result, or the job had no time for what follows it.
func (g *resumeGate) failedByWork(err error) bool {
	var (
		work    *workError
		jd      *jobDeadlineError
		refused *refusedCallError
		checks  *checksError
		report  *reportError
		unused  *unusableError
	)
	switch {
	case errors.As(err, &work), errors.As(err, &jd), errors.As(err, &refused), errors.As(err, &checks):
		return true
	case errors.As(err, &report), errors.As(err, &unused):
		return !g.lastCheck // the report is the call's: a check that passed after it did not fail the run
	}
	return false
}

// causeOf is the cause of the run that failed with err. It is settled the first time it is asked, when the
// failure is known: the checks that describe the unfinished work run after it, and never change it.
func (r *stateRun) causeOf(err error) usage.Cause {
	if r.cause == "" {
		r.cause = r.gate.causeOf(err)
	}
	return r.cause
}

const mib = 1 << 20

// memorySentence says that the run of the agent name ran short of memory, with its figures f.
func memorySentence(name string, f memwatch.Figures) string {
	peak, limit := (f.Peak+mib/2)/mib, (f.Limit+mib/2)/mib
	if f.Scope == memwatch.ScopeMachine {
		return fmt.Sprintf("⚠️ The machine ran short of memory while the `%s` agent's run was under way: its use peaked at %d MiB of %d MiB. These figures include whatever else ran on it.", name, peak, limit)
	}
	return fmt.Sprintf("⚠️ The job ran short of memory while the `%s` agent's run was under way: its use peaked at %d MiB of a limit of %d MiB, without the file cache that can be reclaimed.", name, peak, limit)
}

// recordMemory puts the figures f in the run's own record, each only when it was measured.
func recordMemory(rec *usage.Record, f memwatch.Figures) {
	if !f.Measured {
		return
	}
	rec.MemoryPeakBytes, rec.MemoryLimitBytes, rec.MemoryScope = &f.Peak, &f.Limit, string(f.Scope)
	if f.Pressure != nil {
		seconds := f.Pressure.Seconds()
		rec.MemoryPressureS = &seconds
	}
}

// logMemory ends the measure of the run of gate g, once: a warning when it met sustained pressure at any
// time, whatever its outcome (NFR-4).
func (s *Service) logMemory(issue int64, agentName string, g *resumeGate) {
	if g == nil {
		return
	}
	f := g.figures()
	if !f.Measured {
		if err := g.memory.Err(); err != nil {
			s.Log.Debug("the memory of the run was not measured", "issue", issue, "agent", agentName, "error", err)
		}
		return
	}
	if !f.Sustained {
		return
	}
	args := []any{"issue", issue, "agent", agentName, "peak_bytes", f.Peak, "limit_bytes", f.Limit, "scope", string(f.Scope), "pressure_s", f.Pressure.Seconds()}
	if f.OOMKills != nil {
		args = append(args, "oom_kills", *f.OOMKills)
	}
	s.Log.Warn("the run was short of memory", args...)
}
