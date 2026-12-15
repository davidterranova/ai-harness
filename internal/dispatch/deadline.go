package dispatch

import (
	"context"
	"fmt"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// JobReserve is the time kept free at the end of the agents job, after the job deadline, for what the
// engine does once an agent is stopped: the report, the labels, the card.
const JobReserve = 5 * time.Minute

// jobDeadlineError ends a run that the job deadline stopped or kept from starting. It is not the
// agent's own timeout: the report says the job's time ran out.
type jobDeadlineError struct{ timeout time.Duration }

func (e *jobDeadlineError) Error() string {
	return fmt.Sprintf("the job's time ran out (job timeout %s)", e.timeout)
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// jobOver reports whether the job deadline has passed. Without a deadline it never has.
func (s *Service) jobOver() bool {
	return !s.Deadline.IsZero() && !s.now().Before(s.Deadline)
}

// stopped turns the error of an agent call or a check that failed after the job deadline into a
// *jobDeadlineError. An error before the deadline, such as an agent's own timeout, stays as it is.
func (s *Service) stopped(err error) error {
	if err != nil && s.jobOver() {
		return &jobDeadlineError{timeout: s.JobTimeout}
	}
	return err
}

// withDeadline limits ctx to the job deadline. Only agent calls and checks use it: the engine's own
// steps around them are not cut (FR-11).
func (s *Service) withDeadline(ctx context.Context) (context.Context, context.CancelFunc) {
	if s.Deadline.IsZero() {
		return context.WithCancel(ctx)
	}
	return context.WithDeadline(ctx, s.Deadline)
}

// logJobStop logs a run the job deadline stopped or kept from starting.
func (s *Service) logJobStop(msg string, number int64, agentName string) {
	s.Log.Warn(msg, "issue", number, "agent", agentName, "deadline", s.Deadline.Format(time.RFC3339), "job_timeout", s.JobTimeout.String())
}

// runAgent runs one agent call, no longer than the job deadline; an agent's own timeout that ends
// earlier still applies. It does not start the call once the deadline has passed.
func (s *Service) runAgent(ctx context.Context, req agent.Request) (agent.Result, error) {
	if s.jobOver() {
		return agent.Result{}, &jobDeadlineError{timeout: s.JobTimeout}
	}
	ctx, cancel := s.withDeadline(ctx)
	defer cancel()
	res, err := s.Runner.Run(ctx, req)
	return res, s.stopped(err)
}

// runCheck runs one project check, no longer than the job deadline; the check's own limit that ends
// earlier still applies. A check the deadline stopped returns a *jobDeadlineError, which callers must
// not count as a failing check (FR-7).
func (s *Service) runCheck(ctx context.Context, command string) (string, error) {
	if s.jobOver() {
		return "", &jobDeadlineError{timeout: s.JobTimeout}
	}
	ctx, cancel := s.withDeadline(ctx)
	defer cancel()
	out, err := s.States.Checks(ctx, s.Dir, command)
	return out, s.stopped(err)
}

// jobStopMessage is the report of a run the job deadline stopped.
func (s *Service) jobStopMessage(name string) string {
	return fmt.Sprintf("**ai-harness**: the `%s` agent was stopped: the job's time ran out (job timeout %s). Its work was discarded and nothing was pushed.\n\n[Run log](%s). Comment `/ai retry` to run it again.", name, s.JobTimeout, s.RunURL)
}

// jobRefuseMessage is the reply to a command the job deadline kept from starting.
func (s *Service) jobRefuseMessage(name string) string {
	return fmt.Sprintf("**ai-harness**: the `%s` agent did not start: the job's time ran out (job timeout %s).\n\n[Run log](%s). Post the command again to retry.", name, s.JobTimeout, s.RunURL)
}
