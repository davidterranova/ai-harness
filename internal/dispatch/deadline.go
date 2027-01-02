package dispatch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// JobReserve is the time kept free at the end of the agents job, after the job deadline, for what the
// engine does once an agent is stopped: the report, the labels, the card.
const JobReserve = project.AgentJobReserve

// minCheckReserve is the least time kept before the job deadline for the engine's checks after an agent
// call, a second run included, until one check step of the run was a whole one (resumeGate.measured; #723, TD-3).
const minCheckReserve = 5 * time.Minute

// jobDeadlineError ends a run that the job deadline, or the time kept before it for the engine's
// checks, stopped or kept from starting. It is not the agent's own timeout: the report says the job's
// time ran out.
type jobDeadlineError struct {
	timeout time.Duration // the job's
	had     time.Duration // the time the stopped agent call had; 0 when no call was stopped
}

func (e *jobDeadlineError) Error() string {
	if e.had > 0 {
		return fmt.Sprintf("the job's time ran out (job timeout %s; the agent's call had %s)", e.timeout, e.had.Round(time.Second))
	}
	return fmt.Sprintf("the job's time ran out (job timeout %s)", e.timeout)
}

// The further calls of a delivering run, as a refusal names them.
const (
	callTurnLimit = "the turn-limit resume"
	callCheck     = "the check retry"
	callMarkers   = "the retry for the conflict markers"
	callReport    = "the retry for the missing report"
	callCoverage  = "the Coverage request"
	callFresh     = "the retry without a session"
	callTestLine  = "the retry for the missing `TEST:` line"
	callTest      = "the retry for the `TEST:` command"
	callMoved     = "the resolution of the moved branch's conflicts"
	callBase      = "the resolution of the base's conflicts"
)

// refusedCallError ends a run whose further call does not fit before the job deadline (#723, TD-5). It
// unwraps to its cause: a *jobDeadlineError, or for a turn-limit resume the stop that asked for it.
type refusedCallError struct {
	call         string
	left, needed time.Duration
	cause        error
}

func (e *refusedCallError) Error() string {
	if e.call == callTurnLimit {
		return notResumed(e.cause, e.why()).Error()
	}
	return e.cause.Error() + ": " + e.why()
}

func (e *refusedCallError) Unwrap() error { return e.cause }

// why names the call, the time it needs and the time left.
func (e *refusedCallError) why() string {
	return fmt.Sprintf("%s needs %s before the job deadline, and %s is left", e.call, e.needed.Round(time.Second), max(e.left, 0).Round(time.Second))
}

// checkReserve is the time kept before the job deadline for the engine's checks after a call of agent a
// in the run of gate g (nil: a run that starts): the longest check step of the run, plus its longest single
// check, for the second run of one that fails (#845, TD-4). It is 0 without a job deadline, or when no engine
// check follows the call. The engine checks what a call did exactly when the call has a Stop hook, but for the
// calls that resolve a moved branch (resumeGate.unchecked).
func (s *Service) checkReserve(a agent.Agent, g *resumeGate) time.Duration {
	switch {
	case s.Deadline.IsZero(), s.stopHookFor(a) == nil:
		return 0
	case g == nil:
		return minCheckReserve
	case g.unchecked:
		return 0
	case g.wholeStep:
		return g.longestStep + g.longestCheck
	}
	return max(minCheckReserve, g.longestStep+g.longestCheck)
}

// callLimit is what the job gives an agent call that starts now: its end, the job deadline less the
// check reserve (zero without a deadline), the time until then, and whether that end is due before the
// agent's own timeout, which is then the limit that stops the call (TD-5).
type callLimit struct {
	end  time.Time
	left time.Duration
	job  bool
}

// callLimit is the limit of a call of agent a that starts now in the run of gate g. The one rule for the
// end of the call, its "Limits of this run" section and its start (TD-3).
func (s *Service) callLimit(a agent.Agent, g *resumeGate) callLimit {
	if s.Deadline.IsZero() {
		return callLimit{}
	}
	end := s.Deadline.Add(-s.checkReserve(a, g))
	left := end.Sub(s.now())
	return callLimit{end: end, left: left, job: a.Timeout <= 0 || left < a.Timeout}
}

// over reports whether the call's end has passed, so that it does not start.
func (l callLimit) over() bool { return !l.end.IsZero() && l.left <= 0 }

// stoppedCall turns the error of an agent call that l bounded into a *jobDeadlineError when the job's
// time ended it: a timeout counts for the limit that was due first when the call started, whatever the
// clock says now (TD-5). A stall, which came before the call's end (TD-5 of #808), a stop at the turn limit
// and a failed resume stay as they are, for the caller to handle.
func (s *Service) stoppedCall(err error, l callLimit) error {
	var (
		tout   *agent.TimeoutError
		quiet  *agent.StalledError
		turns  *agent.TurnLimitError
		resume *agent.ResumeError
	)
	if _, limited := agent.UsageLimit(err); err == nil || limited || !l.job || errors.As(err, &quiet) || errors.As(err, &turns) || errors.As(err, &resume) {
		return err
	}
	if errors.As(err, &tout) || !s.now().Before(l.end) {
		return &jobDeadlineError{timeout: s.JobTimeout, had: l.left}
	}
	return err
}

// refuseFurther is the *refusedCallError of a further call of agent a that does not fit: it needs
// ResumeReserve and the check reserve before the job deadline (FR-17). nil when it fits, always without
// a deadline. cause is what the refusal unwraps to, a *jobDeadlineError when nil.
func (s *Service) refuseFurther(issue int64, a agent.Agent, g *resumeGate, call string, cause error) error {
	if s.Deadline.IsZero() {
		return nil
	}
	left, needed := s.Deadline.Sub(s.now()), ResumeReserve+s.checkReserve(a, g)
	if left >= needed {
		return nil
	}
	s.Log.Warn("agent call refused: too little time before the job deadline", "issue", issue, "agent", a.Name, "call", call,
		"left", left.Round(time.Second).String(), "needed", needed.Round(time.Second).String())
	if cause == nil {
		cause = &jobDeadlineError{timeout: s.JobTimeout}
	}
	return &refusedCallError{call: call, left: left, needed: needed, cause: cause}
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
// *jobDeadlineError. An error before the deadline stays as it is, and so does one that says which limit
// ended the call (stoppedCall): an agent's own timeout, a stall, or a *jobDeadlineError.
func (s *Service) stopped(err error) error {
	if _, limited := agent.UsageLimit(err); limited {
		return err // the run is deferred, whatever the clock says
	}
	var (
		tout  *agent.TimeoutError
		quiet *agent.StalledError
		jd    *jobDeadlineError
	)
	if errors.As(err, &tout) || errors.As(err, &quiet) || errors.As(err, &jd) {
		return err
	}
	if err != nil && s.jobOver() {
		return &jobDeadlineError{timeout: s.JobTimeout}
	}
	return err
}

// withDeadline limits ctx to the job deadline. Only checks and what prepares an agent call use it: the
// engine's own steps around them are not cut (FR-11), and a call ends at its callLimit.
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

// logNotStarted logs a call of agent a that is not started, since only the time for the engine's checks,
// or none, is left before the job deadline (NFR-4).
func (s *Service) logNotStarted(msg string, number int64, a agent.Agent, g *resumeGate) {
	s.Log.Warn(msg, "issue", number, "agent", a.Name, "deadline", s.Deadline.Format(time.RFC3339), "job_timeout", s.JobTimeout.String(),
		"left", s.Deadline.Sub(s.now()).Round(time.Second).String(), "needed", s.checkReserve(a, g).Round(time.Second).String())
}

// runAgent runs agent a on task t for the ticket issue, no longer than the job deadline less the time
// kept for the engine's checks (callLimit); an agent's own timeout that ends earlier still applies. It
// does not start the call once that end has passed, nor when t does not fit in taskLimit (a
// *taskTooLargeError, so no agent cost is spent); t ends with the attachments its text links, downloaded
// here (withAttachments), and the fixed "Limits of this run" section (limitsSection), measured here. The
// usage and review count markers in what the agent wrote, its text and the error that may quote it,
// are neutralised here, before the engine posts any of it: only the engine's own records count (FR-7).
// While a ticket of the repository, this one included, waits for the usage limit to reset, the call
// does not start either: it returns an *agent.UsageLimitError with Gated set and the latest reset time
// (held).
//
// With resume set, the first call is a check-retry resume of that session, and the same task runs
// fresh when the resume fails (FR-3, FR-4). A call that stops at its turn limit is resumed once per
// run, when the gate g allows it (FR-5 to FR-11, TD-1), with a task that ends with the resumed
// segment's own section (agentCalls.resumeTask). Every call runs in s.Dir, where the CLI keeps
// its sessions. The result holds the totals of every call, a segment for each call that resumed, and
// the latest call's text and session, also with an error.
func (s *Service) runAgent(ctx context.Context, issue int64, a agent.Agent, t task, g *resumeGate, resume string) (agent.Result, error) {
	if g == nil {
		g = &resumeGate{memory: s.newMemory()}
	}
	ctx, closeTexts := s.openTexts(ctx) // a run that opened none owns this call's texts
	defer closeTexts()
	req := agent.Request{Agent: a, Dir: s.Dir, Delegation: s.delegationFor(a), StopHook: s.stopHookFor(a), Base: RunBase(ctx),
		Log: s.Log.With("issue", issue, "agent", a.Name)}
	if s.callLimit(a, g).over() {
		s.logNotStarted("agent call not started: the job's time ran out", issue, a, g)
		return agent.Result{Delegation: req.Delegation}, &jobDeadlineError{timeout: s.JobTimeout}
	}
	t = s.withAttachments(ctx, issue, t)
	f, size, err := s.fitTask(ctx, t, a, g)
	if err != nil {
		return agent.Result{Delegation: req.Delegation}, err
	}
	if f.cut {
		s.Log.Warn("task cut to fit", "issue", issue, "agent", a.Name, "size", size, "limit", taskLimit)
	}
	req.Task, req.Texts = f.text, textsOf(ctx).path()
	if until, held := s.held(ctx, issue); held {
		// A run of this or another ticket waits for the usage limit to reset: this one waits as long, at no cost.
		s.Log.Warn("run held until the usage limit resets", "issue", issue, "agent", a.Name, "until", until.UTC().Format(time.RFC3339))
		return agent.Result{Delegation: req.Delegation}, &agent.UsageLimitError{Agent: a.Name, ResetAt: until, Gated: true}
	}
	// The full texts the first call relies on, a resumed session's included, can be read (#548, TD-3).
	if err := s.checkTexts(ctx, issue, req, unionTexts(f.files, textsOf(ctx).of(resume))); err != nil {
		return agent.Result{Delegation: req.Delegation}, err
	}
	// After the refusals at no cost, before the first call: a broken environment starts no agent (#474).
	if err := s.preflight(ctx, issue, req); err != nil {
		return agent.Result{Delegation: req.Delegation}, err
	}
	s.logDelegation(req.Agent, req.Delegation)
	guard, err := s.recordCheckout(ctx)
	if err != nil {
		return agent.Result{Delegation: req.Delegation}, err
	}
	s.noteRan(issue) // its part may be ready to merge once the run is over (#695)
	run := &agentCalls{s: s, issue: issue, req: req, gate: g, files: f.files, out: agent.Result{Delegation: req.Delegation}}
	err = run.first(ctx, resume)
	var tl *agent.TurnLimitError
	if errors.As(err, &tl) {
		err = run.afterTurnLimit(ctx, err)
	}
	if gerr := s.afterCall(ctx, guard, a); gerr != nil {
		s.Log.Error("agent run changed the checkout's git state", "issue", issue, "agent", a.Name, "error", gerr)
		// Neither cause is lost: a usage limit the call also hit still defers the run.
		return run.out, errors.Join(&checkoutError{gerr}, s.stopped(err))
	}
	return run.out, s.stopped(err)
}

// checkoutError is an error of the engine's guard around an agent call (afterCall). Nothing of a run that
// carries one is pushed, whatever else stopped it (#724, EC-3).
type checkoutError struct{ err error }

func (e *checkoutError) Error() string { return e.err.Error() }
func (e *checkoutError) Unwrap() error { return e.err }

// guardedWork is the git checkout of the job's agent calls, which the engine guards around each call
// (#445): Work, else States.Work. ok is false for a checkout that is not a gitops.Repo (a test's fake).
func (s *Service) guardedWork() (repo gitops.Repo, ok bool) {
	w := s.Work
	if w == nil && s.States != nil {
		w = s.States.Work
	}
	repo, ok = w.(gitops.Repo)
	return repo, ok
}

// recordCheckout records the checkout's .git control files and git state before an agent call; nil
// when the checkout is not one the engine guards.
func (s *Service) recordCheckout(ctx context.Context) (*gitops.Guard, error) {
	repo, ok := s.guardedWork()
	if !ok {
		return nil, nil
	}
	g, err := repo.Record(ctx)
	if err != nil {
		return nil, fmt.Errorf("record the checkout before the agent run: %w", err)
	}
	return g, nil
}

// delivers tells whether the engine commits the changes of agent a: it opens pull requests or reproduces.
func delivers(a agent.Agent) bool { return a.CanOpenPR || a.CanReproduce }

// afterCall runs once the agent call has ended, on every outcome, and once no process of the call is
// left (the runner reaps them): it puts back the .git control files the agent may have written (FR-11),
// fails the run with a *gitops.StateChangedError when the agent changed the git state (FR-10), and drops
// every change in the checkout of an agent that does not deliver, so nothing it wrote reaches a commit
// (FR-9).
func (s *Service) afterCall(ctx context.Context, g *gitops.Guard, a agent.Agent) error {
	if g == nil {
		return nil
	}
	repo, _ := s.guardedWork()
	if err := g.After(ctx, repo); err != nil {
		return err
	}
	if delivers(a) {
		return nil
	}
	if err := repo.Discard(ctx); err != nil {
		return fmt.Errorf("discard what agent %s changed in the checkout: %w", a.Name, err)
	}
	return nil
}

// fitTask is the text a call of agent a in the run of gate g gets for task t: t ending with the "Limits
// of this run" section, fitted to taskLimit, with the full texts of its cut parts written in ctx's run
// scope (fitIn). It returns the size before the cut.
func (s *Service) fitTask(ctx context.Context, t task, a agent.Agent, g *resumeGate) (f fitted, size int, err error) {
	t = s.withLimits(t, a, g)
	f, err = fitIn(ctx, t)
	return f, len(t.String()), err
}

// limitsSection is the "Limits of this run" section of a call of agent a, whose settings are final, in
// the run of gate g: its turn limit, the time it has, the smaller of its timeout and the time left
// before the job deadline less the check reserve, measured now and named by the limit it is, and the job's
// memory limit. A value the engine does not know (0) is left out; with none known, the section is empty. It holds the values
// only: no budget, no advice, but for a call with a Stop hook, the line that says what runs at a stop
// (stopLine).
func (s *Service) limitsSection(a agent.Agent, g *resumeGate) string {
	var lines []string
	if a.MaxTurns > 0 {
		lines = append(lines, fmt.Sprintf("- Turns: %d.", a.MaxTurns))
	}
	if l := s.callLimit(a, g); l.job {
		until := "the job deadline"
		if s.checkReserve(a, g) > 0 {
			until += " less the time kept for the engine's checks"
		}
		lines = append(lines, fmt.Sprintf("- Time: %s, until %s.", approxMinutes(l.left), until))
	} else if a.Timeout > 0 {
		lines = append(lines, fmt.Sprintf("- Time: %s, the call's timeout.", minutes(a.Timeout)))
	}
	if s.MemoryLimit > 0 {
		lines = append(lines, fmt.Sprintf("- Memory: %d MiB, the job's limit, which the whole job shares: your commands, your own process and the engine.", s.MemoryLimit>>20))
	}
	if line := stopLine(s.stopHookFor(a)); line != "" {
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return ""
	}
	return "\n\n## Limits of this run\n\n" + strings.Join(lines, "\n") + "\n"
}

// stopLine is the line of the "Limits of this run" section that says what runs at each stop of a call
// with the Stop hook h (#423, FR-15); "" without a hook. It is the one line of the section that is not
// a value.
func stopLine(h *agent.StopHook) string {
	switch {
	case h == nil:
		return ""
	case h.Mode == agent.HookTest:
		return fmt.Sprintf("- At stop: your `TEST:` command runs each time you try to stop, at most %d times; until it fails, you are sent back to work. Its time counts against the time above.", agent.MaxHookBlocks)
	}
	return fmt.Sprintf("- At stop: the project's checks run each time you try to stop, at most %d times; a failing check sends you back to work. Their time counts against the time above.", agent.MaxHookBlocks)
}

// stopHookFor is the Stop hook of a call of agent a (#423): test mode for an agent that reproduces;
// checks mode, with the checks of the engine's loaded project.yaml, for an agent that opens a pull
// request when the project has at least one check (EC-1); nil for every other call.
func (s *Service) stopHookFor(a agent.Agent) *agent.StopHook {
	switch {
	case a.CanReproduce:
		return &agent.StopHook{Mode: agent.HookTest}
	case a.CanOpenPR && s.States != nil && len(s.States.Project.Checks) > 0:
		return &agent.StopHook{Mode: agent.HookChecks, Checks: slices.Clone(s.States.Project.Checks)}
	}
	return nil
}

// withLimits is t ending with the "Limits of this run" section of a call of agent a in the run of gate
// g, as a fixed part that fit never cuts; t as it is when the section is empty.
func (s *Service) withLimits(t task, a agent.Agent, g *resumeGate) task {
	if limits := s.limitsSection(a, g); limits != "" {
		t = t.and(fixed(limitsPart, "", limits))
	}
	return t
}

// minutes writes d in whole minutes, rounded down, with hours from 60 minutes on ("45 min",
// "1 h 20 min"), and "less than 1 min" below one minute.
func minutes(d time.Duration) string {
	m := int(d / time.Minute)
	switch {
	case m < 1:
		return "less than 1 min"
	case m < 60:
		return fmt.Sprintf("%d min", m)
	case m%60 == 0:
		return fmt.Sprintf("%d h", m/60)
	}
	return fmt.Sprintf("%d h %d min", m/60, m%60)
}

// approxMinutes is minutes for a time that moves, such as the time to the job deadline: "about 25 min".
func approxMinutes(d time.Duration) string {
	if d < time.Minute {
		return minutes(d)
	}
	return "about " + minutes(d)
}

// neutralisedError is an agent's error whose message quoted a usage marker: it shows the message with
// the marker broken, and unwraps to the error.
type neutralisedError struct {
	msg string
	err error
}

func (e *neutralisedError) Error() string { return e.msg }
func (e *neutralisedError) Unwrap() error { return e.err }

// delegationFor is the subagent plan of a run of agent a, whose model is final: the workflow state's,
// the repository's and the command's overrides are applied.
func (s *Service) delegationFor(a agent.Agent) agent.Delegation {
	return s.Agents.Plan(a, s.States != nil && s.States.Project.DelegationOff)
}

// logDelegation logs once per run whether it delegates, why not, and the scout's model.
func (s *Service) logDelegation(a agent.Agent, d agent.Delegation) {
	s.Log.Info("delegation", "agent", a.Name, "model", a.Model, "delegation", d.On, "reason", d.Off, "m2", d.M2)
}

// runCheck runs one project check, no longer than the job deadline; the check's own limit that ends
// earlier still applies. A check the deadline stopped returns a *jobDeadlineError, which callers must
// not count as a failing check (FR-7). An agent controls what a check prints, so the engine's markers in
// the output are neutralised here, before any of it is posted (#724, NFR-3). The memory of the run of gate g
// is measured meanwhile; nil measures none (#816).
func (s *Service) runCheck(ctx context.Context, g *resumeGate, command string) (string, error) {
	if s.jobOver() {
		return "", &jobDeadlineError{timeout: s.JobTimeout}
	}
	ctx, cancel := s.withDeadline(ctx)
	defer cancel()
	watched, done := g.watch(ctx, true)
	out, err := s.States.Checks(watched, s.Dir, command)
	done()
	return neutralise(out), ofWork(s.stopped(err))
}

// jobStopMessage is the report of a run the job deadline stopped.
func (s *Service) jobStopMessage(name string) string {
	return s.jobStopLead(name) + fmt.Sprintf(" Its work was discarded and nothing was pushed.\n\n[Run log](%s). Comment `/ai retry` to run it again.", s.RunURL)
}

// jobStopLead is the first sentence of the report of such a run. internal/usage knows a report without a
// record by its words.
func (s *Service) jobStopLead(name string) string {
	return fmt.Sprintf("**ai-harness**: the `%s` agent was stopped: the job's time ran out (job timeout %s).", name, s.JobTimeout)
}

// jobStopDetail is the sentence of a stopped run's report on what the job's time stopped: the call that
// was not started, or the time the stopped call had; "" when err says neither.
func jobStopDetail(err error) string {
	var refused *refusedCallError
	if errors.As(err, &refused) {
		return fmt.Sprintf("A further agent call was not started: %s.", refused.why())
	}
	var jd *jobDeadlineError
	if errors.As(err, &jd) && jd.had > 0 {
		return fmt.Sprintf("The agent's last call had %s, less than its own timeout.", jd.had.Round(time.Second))
	}
	return ""
}

// jobRefuseMessage is the reply to a command the job deadline kept from starting.
func (s *Service) jobRefuseMessage(name string) string {
	return fmt.Sprintf("**ai-harness**: the `%s` agent did not start: the job's time ran out (job timeout %s).\n\n[Run log](%s). Post the command again to retry.", name, s.JobTimeout, s.RunURL)
}
