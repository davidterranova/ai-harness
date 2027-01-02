package dispatch

import (
	"errors"
	"fmt"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// checksError ends a run whose project check still fails after the last attempt.
type checksError struct {
	msg string
	// stop is msg without the check's output. finding is set when a merge of the base makes the check fail,
	// or may make it fail (#843): the run's change is then kept (keepsFailedWork).
	stop    string
	finding *baseFinding
}

func (e *checksError) Error() string { return e.msg }

// newChecksError is the error of the check that still fails after attempts attempts, with its output and what
// the comparison without the merge of the base found, if anything.
func newChecksError(check string, attempts int, output string, f *baseFinding) *checksError {
	e := &checksError{stop: fmt.Sprintf("the check `%s` still fails after %d attempts", check, attempts), finding: f}
	e.msg = e.stop
	if f != nil {
		e.msg += ". " + f.sentence() + " Its output"
	}
	e.msg += fmt.Sprintf(":\n\n```\n%s\n```", tail(output, 3000))
	return e
}

// reportError ends a run whose agent gave no report the engine can use: a missing `COMMIT:`,
// `VERDICT:` or `TEST:` line, or a run that changed nothing and asked nothing.
type reportError struct{ msg string }

func (e *reportError) Error() string { return e.msg }

// causeOf is the cause the usage record of a run that failed with err carries: the one place that maps
// the engine's errors to usage causes. The job deadline wins over what it interrupted.
func causeOf(err error) usage.Cause {
	var (
		jd     *jobDeadlineError
		turns  *agent.TurnLimitError
		tout   *agent.TimeoutError
		quiet  *agent.StalledError
		checks *checksError
		report *reportError
		unused *unusableError
	)
	switch {
	case errors.As(err, &jd):
		return usage.CauseJobDeadline
	case errors.As(err, &turns):
		return usage.CauseTurnLimit
	case errors.As(err, &tout):
		return usage.CauseTimeout
	case errors.As(err, &quiet):
		return usage.CauseStalled
	case agent.CannotStart(err):
		return usage.CauseCannotStart
	case errors.As(err, &checks):
		return usage.CauseChecks
	case errors.As(err, &report), errors.As(err, &unused):
		return usage.CauseReport
	}
	return usage.CauseOther
}
