package dispatch

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/memwatch"
)

// ResumeReserve is the time a turn-limit resume, or any further call of a delivering run, needs before
// the job deadline (TD-2), over the time kept for the engine's checks after it (#723, TD-3): a resume
// reloads the whole session, and one the deadline cuts at once only costs money.
const ResumeReserve = 5 * time.Minute

// Why a session was not resumed, for the log and the failure.
const (
	reasonNoSession    = "the stream gave no session id"
	reasonResumeFailed = "the resume failed"
	reasonPaused       = "the ticket is paused"
)

// resumeGate is what one run knows to decide on its turn-limit resume (FR-7, FR-11): the ticket's
// budget and spend, how to read its `ai/paused`, and whether the run has used its one resume. Every
// call of the run's agent shares it; the challenger has its own. The zero gate checks only the session
// id and the job deadline.
type resumeGate struct {
	// budget returns the ticket's budget (0: none) and what was spent on it before the current
	// runAgent call; nil when the run counts for no ticket.
	budget func(ctx context.Context) (budget, spent float64, err error)
	// paused reports whether the ticket has `ai/paused`; nil when the run counts for no ticket.
	paused func(ctx context.Context) (bool, error)
	// pauseStops ends the run with errStopped when the ticket is paused, as a state run that was
	// paused ends; otherwise a pause only refuses the resume.
	pauseStops bool
	// used is set once the run has resumed after its turn limit.
	used bool
	// never, when set, refuses every turn-limit resume with this reason: a run that is never resumed,
	// such as the weekly retro (#435, A-10).
	never string
	// calls are the figures of each call of the run's agent, in run order, for the failure of a second
	// turn-limit stop (FR-9).
	calls []agent.Result
	// found is the budget the latest turn-limit refusal check read (nil before one, or when it could
	// not be read), and segBudgets the budget of each resumed segment of the run, in run order: found
	// for a turn-limit resume, nil (the start's budget) for any other (FR-1).
	found      *float64
	segBudgets []*float64
	// longestStep is the longest check step of the engine measured so far in the run, second runs of a
	// check left out, and wholeStep whether one of them measured a whole step (measured); longestCheck is
	// the longest run of a single project check in those steps, second runs included (#845). unchecked is
	// set once no engine check follows the run's calls any more (a moved branch's conflicts). checkReserve
	// reads them (#723).
	longestStep, longestCheck time.Duration
	wholeStep                 bool
	unchecked                 bool
	// notes are the unstable checks and the unconfirmed failures of the run, for the comment that ends it.
	notes checkNotes
	// memory measures the run, and lastCheck tells whether its latest window was a check's, not a call's
	// (#816).
	memory    *memwatch.Measure
	lastCheck bool
}

// measured notes a check step of the engine that took d, second runs left out. whole tells that d is the time of a full step:
// every project check passed, or the reproducer's `TEST:` command ran. A step that stops at a failed
// check is not whole, and leaves the floor of the reserve in place (FR-15).
func (g *resumeGate) measured(d time.Duration, whole bool) {
	g.longestStep = max(g.longestStep, d)
	g.wholeStep = g.wholeStep || whole
}

// resumeGate returns the gate of the state run's agent, made on first use.
func (r *stateRun) resumeGate() *resumeGate {
	if r.gate == nil {
		r.gate = r.newGate()
	}
	return r.gate
}

// newGate is a gate for an agent of the state run: the ticket's budget, with what the run and its
// challenge have spent so far, and a pause that stops the run (errStopped).
func (r *stateRun) newGate() *resumeGate {
	return &resumeGate{
		budget: func(ctx context.Context) (float64, float64, error) {
			budget, before := r.budget, r.spentBefore
			if r.rebudget != nil {
				b, sp, err := r.rebudget(ctx) // the size as it is now (EC-9)
				if err != nil {
					return 0, 0, err
				}
				budget, before = b.USD, sp
			}
			spent := before + r.spent.CostUSD
			if r.cr != nil {
				spent += r.cr.Spent.CostUSD
			}
			return budget, spent, nil
		},
		paused: func(ctx context.Context) (bool, error) {
			err := r.checkStopped(ctx)
			if errors.Is(err, errStopped) {
				return true, nil
			}
			return false, err
		},
		pauseStops: true,
		memory:     r.s.newMemory(),
	}
}

// budgetAgain is the rebudget of a run whose start check found the budget startUSD (0: no limit) and,
// when it had a limit, the earlier spend spent. A run that started with no limit reads the earlier spend
// at the resume, once the fresh budget has one: a size added during the run counts against everything
// spent on the ticket (EC-9, EC-10).
func budgetAgain(startUSD, spent float64, resolve func(context.Context) (resolvedBudget, error), spend func(context.Context) (float64, error)) func(context.Context) (resolvedBudget, float64, error) {
	return func(ctx context.Context) (resolvedBudget, float64, error) {
		b, err := resolve(ctx)
		if err != nil {
			return resolvedBudget{}, 0, err
		}
		if startUSD > 0 || b.USD <= 0 {
			return b, spent, nil
		}
		before, err := spend(ctx)
		if err != nil {
			return resolvedBudget{}, 0, err
		}
		return b, before, nil
	}
}

// commandGate is the gate of a command's run. ticketOf names the ticket the run counts for, 0 for none
// (a pull request linked to no ticket, EC-17); it, the budget and the spend are read only at a
// turn-limit stop (A-4).
func (s *Service) commandGate(ticketOf func(context.Context) int64) *resumeGate {
	var ticket int64
	read := false
	of := func(ctx context.Context) int64 {
		if !read {
			ticket, read = ticketOf(ctx), true
		}
		return ticket
	}
	return &resumeGate{
		memory: s.newMemory(),
		budget: func(ctx context.Context) (float64, float64, error) {
			n := of(ctx)
			if n == 0 {
				return 0, 0, nil
			}
			comments, err := s.T.ListComments(ctx, n)
			if err != nil {
				return 0, 0, fmt.Errorf("list comments of #%d: %w", n, err)
			}
			is, err := s.T.GetIssue(ctx, n) // its size as it is now (FR-5)
			if err != nil {
				return 0, 0, fmt.Errorf("get issue #%d: %w", n, err)
			}
			tb, err := s.ticketBudget(ctx, is, comments)
			if err != nil || tb.USD <= 0 {
				return 0, 0, err
			}
			budget := tb.USD
			spent, err := s.ticketSpend(ctx, n, comments)
			if err != nil {
				return 0, 0, fmt.Errorf("spend of #%d: %w", n, err)
			}
			return budget, spent, nil
		},
		paused: func(ctx context.Context) (bool, error) {
			n := of(ctx)
			if n == 0 {
				return false, nil
			}
			is, err := s.T.GetIssue(ctx, n)
			if err != nil {
				return false, fmt.Errorf("get issue #%d: %w", n, err)
			}
			return is.HasLabel(labelPaused), nil
		},
	}
}

// turnLimitMessage is the task of a turn-limit resume with turns turns (TD-6).
func turnLimitMessage(turns int) string {
	return fmt.Sprintf("Your run stopped at its turn limit. You have %d more turns: continue the task where you left off and finish it. Only if you cannot finish in %d turns, report what is left.", turns, turns)
}

// resumeTurns is the turn limit of a turn-limit resume: half the agent's, rounded up (FR-6).
func resumeTurns(maxTurns int) int { return (maxTurns + 1) / 2 }

// notResumed is the failure of a turn-limit stop that was not resumed: the stop's own text, which it
// unwraps to, and why (FR-8).
func notResumed(stop error, why string) error {
	return fmt.Errorf("%w (not resumed: %s)", stop, why)
}

// turnLimitAgainError ends a run whose segment reached the turn limit after the run had resumed once
// (FR-9). It unwraps to the stop.
type turnLimitAgainError struct {
	agent    string
	segments []agent.Result
	err      error
}

func (e *turnLimitAgainError) Error() string {
	parts := make([]string, len(e.segments))
	for i, c := range e.segments {
		parts[i] = fmt.Sprintf("segment %d: %d turns, $%.2f", i+1, c.Turns, c.CostUSD)
	}
	return fmt.Sprintf("agent %s stopped: error_max_turns again after one resume (%s)", e.agent, strings.Join(parts, "; "))
}

func (e *turnLimitAgainError) Unwrap() error { return e.err }

// agentCalls is one runAgent call: its request, its gate, and the totals of its calls, with a segment
// for each call that resumed a session. files are the full texts its own fitted task names (#548).
type agentCalls struct {
	s     *Service
	issue int64
	req   agent.Request
	gate  *resumeGate
	out   agent.Result
	files []agent.TextFile
}

// call runs one agent call no longer than its callLimit, with its text and error neutralised, and adds
// its figures to the run's. It does not start one whose end has passed while the engine prepared it.
// kind is why it resumes a session, empty for a fresh call; a resume that fails counts as a fresh call,
// so its figures stay in the run's own record. files are the full texts the call relies on, which the
// run scope records under the session the call ends with (TD-2).
func (r *agentCalls) call(ctx context.Context, req agent.Request, kind agent.ResumeKind, files []agent.TextFile) error {
	defer func() { textsOf(ctx).record(r.out.SessionID, files) }()
	limit := r.s.callLimit(req.Agent, r.gate)
	if limit.over() {
		r.s.logNotStarted("agent call not started: the job's time ran out", r.issue, req.Agent, r.gate)
		return &jobDeadlineError{timeout: r.s.JobTimeout}
	}
	if !limit.end.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, limit.end)
		defer cancel()
	}
	r.s.makePictures(r.issue, req.Agent) // before each call: a Discard may have removed it since the last one
	watched, done := r.gate.watch(ctx, false)
	res, err := r.s.Runner.Run(watched, req)
	done()
	if h := res.StopHook; h != nil {
		r.s.Log.Info("stop hook", "issue", r.issue, "agent", req.Agent.Name, "blocks", h.Blocks, "reasons", h.Reasons)
	}
	res.Delegation = req.Delegation
	res.Text = neutralise(res.Text)
	res.Text, res.Problems = ExtractProblems(res.Text)
	res.LastTool = neutraliseTool(res.LastTool)
	var quiet *agent.StalledError
	if errors.As(err, &quiet) {
		quiet.Last = neutraliseTool(quiet.Last) // whoever reads the error posts it
	}
	if err != nil {
		if msg := neutralise(err.Error()); msg != err.Error() {
			err = &neutralisedError{msg: msg, err: err}
		}
	}
	var tl *agent.TurnLimitError
	if res.SessionID == "" && errors.As(err, &tl) {
		res.SessionID = tl.Result.SessionID
	}
	var re *agent.ResumeError
	if errors.As(err, &re) {
		kind = ""
	} else if kind != "" && res.SessionID == "" {
		res.SessionID = req.Resume // a resumed call goes on in the session it resumed
	}
	r.collect(res, kind)
	return ofWork(r.s.stoppedCall(err, limit))
}

// markerStart finds the start of every marker of the engine, a run tag's included.
var markerStart = regexp.MustCompile(`(?i)(ai-harness:)(\S)`)

// neutraliseTool is the tool call c with every marker of the engine in its summary broken (#813, NFR-1):
// more than neutralise breaks, since no reader needs one there.
func neutraliseTool(c *agent.ToolCall) *agent.ToolCall {
	if c == nil {
		return nil
	}
	return &agent.ToolCall{Summary: markerStart.ReplaceAllString(c.Summary, "$1 $2"), Ended: c.Ended}
}

// collect adds a call's figures to the run's totals, and to its segments when it resumed. The run's
// text and session are the latest call's.
func (r *agentCalls) collect(res agent.Result, kind agent.ResumeKind) {
	if kind != "" {
		seg := res
		seg.Resume, seg.Segments, seg.Problems = kind, nil, nil
		r.out.Segments = append(r.out.Segments, seg)
		var b *float64
		if kind == agent.ResumeTurnLimit {
			b = r.gate.found
		}
		r.gate.segBudgets = append(r.gate.segBudgets, b)
	}
	for range res.Segments { // segments a runner reports itself keep the start's budget
		r.gate.segBudgets = append(r.gate.segBudgets, nil)
	}
	addResult(&r.out, res) // with the segments a runner may report itself
	r.out.Text, r.out.IsError, r.out.SessionID = res.Text, res.IsError, res.SessionID
	r.gate.calls = append(r.gate.calls, res)
}

// first runs the run's first call: a check-retry resume of session resume when it is set, and the
// same task fresh when that resume fails (FR-3, FR-4); a fresh call otherwise. runAgent has checked
// the full texts of the first call; the fresh fallback checks its own again (#548, TD-3).
func (r *agentCalls) first(ctx context.Context, resume string) error {
	if resume == "" {
		return r.call(ctx, r.req, "", r.files)
	}
	req := r.req
	req.Resume = resume
	r.s.logResumed(r.issue, req, agent.ResumeCheckRetry)
	err := r.call(ctx, req, agent.ResumeCheckRetry, unionTexts(r.files, textsOf(ctx).of(resume)))
	var re *agent.ResumeError
	if !errors.As(err, &re) {
		return err
	}
	r.s.logNotResumed(r.issue, req.Agent.Name, reasonResumeFailed, err)
	if delivers(req.Agent) { // any other agent's retry starts while the job has time (call)
		if err := r.s.refuseFurther(r.issue, req.Agent, r.gate, callFresh, nil); err != nil {
			return err
		}
	}
	if err := r.s.checkTexts(ctx, r.issue, r.req, r.files); err != nil {
		return err
	}
	return r.call(ctx, r.req, "", r.files)
}

// afterTurnLimit handles a call that stopped at its turn limit: it resumes the session once per run,
// when the gate allows it, with half the agent's turns and TD-6's message (FR-5 to FR-9). It returns
// the run's error: nil when the resumed segment finished.
func (r *agentCalls) afterTurnLimit(ctx context.Context, stop error) error {
	name := r.req.Agent.Name
	if r.gate.used {
		return r.again(stop)
	}
	why, err := r.refusal(ctx, stop)
	if err != nil {
		r.s.logNotResumed(r.issue, name, err.Error(), stop)
		return err
	}
	if why != "" {
		r.s.logNotResumed(r.issue, name, why, stop)
		return notResumed(stop, why)
	}
	req := r.req
	req.Resume, req.MaxTurns = r.out.SessionID, resumeTurns(r.req.Agent.MaxTurns)
	f, err := fitIn(ctx, r.resumeTask(req.MaxTurns))
	if err != nil {
		return notResumed(stop, err.Error())
	}
	req.Task, req.Texts = f.text, textsOf(ctx).path()
	if until, held := r.s.held(ctx, r.issue); held {
		r.s.Log.Warn("run held until the usage limit resets", "issue", r.issue, "agent", name, "until", until.UTC().Format(time.RFC3339))
		return &agent.UsageLimitError{Agent: name, ResetAt: until, Gated: true}
	}
	// The resumed session's full texts can still be read, before the resume is used (#548, FR-7, EC-3).
	files := unionTexts(f.files, textsOf(ctx).of(req.Resume))
	if err := r.s.checkTexts(ctx, r.issue, req, files); err != nil {
		r.s.logNotResumed(r.issue, name, err.Error(), stop)
		return notResumed(stop, err.Error())
	}
	r.gate.used = true
	r.s.logResumed(r.issue, req, agent.ResumeTurnLimit)
	err = r.call(ctx, req, agent.ResumeTurnLimit, files)
	var re *agent.ResumeError
	var tl *agent.TurnLimitError
	switch {
	case errors.As(err, &re):
		r.s.logNotResumed(r.issue, name, reasonResumeFailed, err)
		return notResumed(stop, reasonResumeFailed)
	case errors.As(err, &tl):
		return r.again(err)
	}
	return err
}

// resumeTask is the task of a turn-limit resume with turns turns: TD-6's message, then the segment's
// "Limits of this run" section, measured now, as a fixed part that fit never cuts (#384).
func (r *agentCalls) resumeTask(turns int) task {
	a := r.req.Agent
	a.MaxTurns = turns
	return r.s.withLimits(fixedTask(followUpPart, turnLimitMessage(turns)), a, r.gate)
}

// again is the failure of a turn-limit stop after the run's one resume, with each segment's figures.
func (r *agentCalls) again(stop error) error {
	r.s.logNotResumed(r.issue, r.req.Agent.Name, "the run has resumed once already", stop)
	return &turnLimitAgainError{agent: r.req.Agent.Name, segments: append([]agent.Result(nil), r.gate.calls...), err: stop}
}

// refusal says why the run may not resume after its turn limit, "" when it may, checked in the order
// of the design: the session id, the job deadline, the pause, the budget. Too little time is the
// *refusedCallError of the turn-limit stop, and a paused state run ends with errStopped instead. Once
// the job deadline has passed, runAgent reports the stop as a job-deadline stop, whatever the reason.
func (r *agentCalls) refusal(ctx context.Context, stop error) (string, error) {
	s, g := r.s, r.gate
	if g.never != "" {
		return g.never, nil
	}
	if r.out.SessionID == "" {
		return reasonNoSession, nil
	}
	if err := s.refuseFurther(r.issue, r.req.Agent, g, callTurnLimit, stop); err != nil {
		return "", err
	}
	if g.paused != nil {
		paused, err := g.paused(ctx)
		switch {
		case err != nil:
			return "the ticket's labels could not be read: " + oneLine(err.Error()), nil
		case paused && g.pauseStops:
			return "", errStopped
		case paused:
			return reasonPaused, nil
		}
	}
	if g.budget != nil {
		g.found = nil
		budget, spent, err := g.budget(ctx)
		if err != nil {
			return "the ticket's budget could not be read: " + oneLine(err.Error()), nil
		}
		g.found = &budget
		spent += r.out.CostUSD
		if budget > 0 && spent >= budget {
			return fmt.Sprintf("the agents have spent about $%.2f on this ticket, and its budget is $%.2f", spent, budget), nil
		}
	}
	return "", nil
}

// retrySession is the session a retry resumes: the latest call's. Without one, the retry runs cold and
// the log says why (FR-4).
func (s *Service) retrySession(issue int64, agentName, session string) string {
	if session == "" {
		s.logNotResumed(issue, agentName, reasonNoSession, nil)
	}
	return session
}

// logResumed logs a resume as it starts (FR-15).
func (s *Service) logResumed(issue int64, req agent.Request, kind agent.ResumeKind) {
	turns := req.MaxTurns
	if turns == 0 {
		turns = req.Agent.MaxTurns
	}
	s.Log.Info("agent session resumed", "issue", issue, "agent", req.Agent.Name, "session", req.Resume, "reason", string(kind), "max_turns", turns)
}

// logNotResumed logs a resume that was refused or failed, with the reason (FR-15).
func (s *Service) logNotResumed(issue int64, agentName, reason string, err error) {
	args := []any{"issue", issue, "agent", agentName, "reason", reason}
	if err != nil {
		args = append(args, "error", err)
	}
	s.Log.Warn("agent session not resumed", args...)
}
