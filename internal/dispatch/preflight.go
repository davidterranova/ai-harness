package dispatch

import (
	"context"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/preflight"
)

// Preflight checks the environment of a run of req (#474): it writes the call's files as a real call
// does and runs the preflight's commands through their shell prefix, with no Claude call.
type Preflight func(ctx context.Context, req agent.Request) preflight.Report

// TextProbe is Service.TextProbe: the first of paths a call of req cannot read inside the job's
// sandbox, "" when it can read them all (#548).
type TextProbe func(ctx context.Context, req agent.Request, paths []string) (unreadable string, err error)

// preflightKey tells runs whose preflight is the same apart (FR-12, A-6): the run's base and the
// subagent definitions of its plan, which follow the agent's tools as well as the plan.
type preflightKey struct {
	base, subagents string
}

// keyExe stands for the harness executable in a preflight key: it is the same for every run of a job,
// so any name keeps the definitions of two runs apart exactly when their calls' definitions differ. An
// empty one would drop the scout's Bash, and with it the difference between two Bash allow lists.
const keyExe = "harness"

// preflight runs the gate before a run's first agent call (FR-11): once per job for each run base
// and set of subagent definitions, the outcome reused by every later run with the same ones, a failure
// included (FR-14). It returns the preflight's error, which matches agent.ErrCannotStart; nil without
// a Preflight.
func (s *Service) preflight(ctx context.Context, issue int64, req agent.Request) error {
	if s.Preflight == nil {
		return nil
	}
	key := preflightKey{base: req.Base, subagents: req.Delegation.Definitions(req.Agent.Allow, req.Agent.Deny, keyExe)}
	rep, ok := s.preflights[key]
	if !ok {
		ctx, cancel := s.withDeadline(ctx)
		rep = s.Preflight(ctx, req)
		cancel()
		if s.preflights == nil {
			s.preflights = map[preflightKey]preflight.Report{}
		}
		s.preflights[key] = rep
		s.logPreflight(issue, req.Agent.Name, rep)
	}
	return rep.Err()
}

// logPreflight logs a preflight that ran, with its duration and outcome; a failure at error level,
// with the failed check (NFR-4).
func (s *Service) logPreflight(issue int64, agentName string, rep preflight.Report) {
	f := rep.Failed()
	if f == nil {
		s.Log.Info("preflight", "issue", issue, "agent", agentName, "duration", rep.Duration.String(), "outcome", "passed")
		return
	}
	s.Log.Error("preflight", "issue", issue, "agent", agentName, "duration", rep.Duration.String(), "outcome", "failed", "check", f.Check, "error", rep.Err())
}
