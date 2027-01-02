package eval

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
)

// The outcomes of a run in the report.
const (
	OutcomeOK          = "ok"
	OutcomeFailed      = "failed"
	OutcomeSkipped     = "skipped"
	OutcomeNotRun      = "not run"
	OutcomeDryRun      = "dry run"
	OutcomeInterrupted = "interrupted"
)

// The flags of a run in the report.
const (
	FlagSubstituted    = "estimate substituted"
	FlagEstimateCount  = "unknown (estimate counted)"
	FlagDesignMismatch = "design mismatch"
)

// Options is what an eval runs with.
type Options struct {
	// Forge is the repository; the eval only reads it, through a View.
	Forge dispatch.Forge
	// Service is the engine the replays build their requests with: the candidate's agents config (the
	// prompts of --harness), the bot, the catalog, the project and its checks. Its T, Dir and
	// States.Work are replaced for each run.
	Service *dispatch.Service
	Runner  agent.Runner
	Scorer  Scorer
	Set     Set
	// Tickets are the tickets --tickets names; empty selects every ticket of the set.
	Tickets []int64
	// Model and Effort override the agent's, when set (FR-2); Harness names the prompts' directory.
	Model, Effort, Harness string
	// DryRun lists the runs with their estimate and checks that each one's checkout can be prepared; no
	// agent and no project check runs.
	DryRun bool
	// MaxUSD is the ceiling of the spend; 0 means none (A-7).
	MaxUSD float64
	// Checkout gives the clone URL and the credentials of each run's checkout.
	Checkout CheckoutSpec
	// Prepare checks a run's commit out (eval.Prepare when nil), and Replay rebuilds its request
	// (Service.ReplayRequest when nil): seams for tests.
	Prepare func(ctx context.Context, spec CheckoutSpec) (Scratch, func() error, error)
	Replay  func(ctx context.Context, svc *dispatch.Service, spec dispatch.ReplaySpec) (dispatch.Replay, error)
	Log     *slog.Logger
}

// RefusalError is an eval refused before any run (EC-3), with every reason.
type RefusalError struct{ Reasons []string }

func (e *RefusalError) Error() string {
	return fmt.Sprintf("eval refused: %s", joinReasons(e.Reasons))
}

func joinReasons(rs []string) string {
	out := ""
	for i, r := range rs {
		if i > 0 {
			out += "; "
		}
		out += r
	}
	return out
}

// Guard is the cost guard (FR-16): it lets a run start only while the spend plus its estimate stays
// within Max, so the spend passes Max by at most the last run's excess over its estimate (NFR-3).
type Guard struct {
	Max, Spent float64
}

// Allows tells whether a run of this estimate may start.
func (g Guard) Allows(estimate float64) bool { return g.Max <= 0 || g.Spent+estimate <= g.Max+1e-9 }

// FarFuture is the cutoff of a view that keeps everything: the view the history is read through, and
// the one `harness eval` reads the bot's login and project.yaml through.
var FarFuture = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)

// Evaluate replays the selected runs one at a time, in the order of the set (A-13), and returns the
// report. A refusal (EC-3) comes before any run. A run that fails or is skipped does not stop the eval
// (NFR-2). On an interruption, the report covers the runs done and the error is the context's.
func Evaluate(ctx context.Context, o Options) (Report, error) {
	o.defaults()
	hist := *o.Service
	hist.T = NewView(o.Forge, FarFuture)
	agentName := o.Scorer.Agent()
	rep := Report{Agent: agentName, Candidate: Candidate{Model: o.Model, Effort: o.Effort, Harness: o.Harness}, DryRun: o.DryRun, Counts: map[string]int{}}

	tickets, err := o.selection(ctx, agentName)
	if err != nil {
		return Report{}, err
	}
	var originals []Original
	var refusals []string
	for _, t := range tickets {
		xs, counts, err := o.Scorer.Originals(ctx, &hist, t)
		if err != nil {
			// EC-13: a forge error skips the ticket's runs, with the error.
			for _, r := range t.Runs {
				if r.Agent == agentName {
					o.Log.Info("eval run started", "issue", t.ID, "agent", agentName, "round", r.Round)
					o.Log.Warn("eval run skipped", "issue", t.ID, "agent", agentName, "round", r.Round, "error", err)
					// The description could not be read: the set's value is all there is.
					rep.Runs = append(rep.Runs, RunLine{Ticket: t.ID, Round: r.Round, Designed: t.Designed, SetDesigned: t.Designed, Size: t.Size, Outcome: OutcomeSkipped, Reason: err.Error()})
				}
			}
			continue
		}
		if allNoReview(xs) {
			// EC-3: no run of the agent posted anything to replay (TD-3: failed runs posted nothing).
			refusals = append(refusals, fmt.Sprintf("#%d has no %s run to replay (%s)", t.ID, agentName, skipReasons(xs)))
			continue
		}
		for k, v := range counts {
			rep.Counts[k] += v
		}
		originals = append(originals, xs...)
	}
	if len(refusals) > 0 {
		return Report{}, &RefusalError{Reasons: refusals}
	}
	substitute(originals)

	guard := Guard{Max: o.MaxUSD}
	stopped := false
	for i, orig := range originals {
		line := newLine(orig, o)
		switch {
		case orig.Skip != "":
			line.Outcome, line.Reason = OutcomeSkipped, orig.Skip
			o.Log.Info("eval run started", "issue", orig.Ticket, "agent", agentName, "round", orig.Round)
			o.Log.Warn("eval run skipped", "issue", orig.Ticket, "agent", agentName, "round", orig.Round, "error", orig.Skip)
		case stopped || !guard.Allows(orig.Estimate()):
			stopped = true
			line.Outcome = OutcomeNotRun
		default:
			if err := ctx.Err(); err != nil {
				rep.Runs = append(rep.Runs, line.notRun())
				rep.addNotRun(originals[i+1:], o)
				rep.Spent = guard.Spent
				return rep, err
			}
			if o.DryRun {
				o.tryCheckout(ctx, orig, &line)
			} else {
				o.replay(ctx, orig, &line, &rep, &guard)
			}
			if err := ctx.Err(); err != nil { // EC-11: the runs done, and the rest not run
				rep.Runs = append(rep.Runs, line)
				rep.addNotRun(originals[i+1:], o)
				rep.Spent = guard.Spent
				return rep, err
			}
		}
		rep.Runs = append(rep.Runs, line)
	}
	rep.Spent = guard.Spent
	return rep, nil
}

// allNoReview reports whether no listed run has a review to replay.
func allNoReview(xs []Original) bool {
	for _, x := range xs {
		if x.Skip == "" {
			return false
		}
	}
	return true
}

// skipReasons are the distinct reasons the runs are skipped for.
func skipReasons(xs []Original) string {
	var rs []string
	for _, x := range xs {
		if x.Skip != "" && !slices.Contains(rs, x.Skip) {
			rs = append(rs, x.Skip)
		}
	}
	return joinReasons(rs)
}

func (o *Options) defaults() {
	if o.Prepare == nil {
		o.Prepare = Prepare
	}
	if o.Replay == nil {
		o.Replay = func(ctx context.Context, svc *dispatch.Service, spec dispatch.ReplaySpec) (dispatch.Replay, error) {
			return svc.ReplayRequest(ctx, spec)
		}
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
}

// selection returns the tickets to replay, in the set's order, or refuses with every reason (EC-3):
// a ticket not in the set, a ticket the set lists no run of the agent for, and an open ticket.
func (o Options) selection(ctx context.Context, agentName string) ([]Ticket, error) {
	view := NewView(o.Forge, FarFuture) // FR-4: every read goes through a view
	var picked []Ticket
	var reasons []string
	hasRun := func(t Ticket) bool {
		return slices.ContainsFunc(t.Runs, func(r Run) bool { return r.Agent == agentName })
	}
	if len(o.Tickets) == 0 {
		for _, t := range o.Set.Tickets {
			if hasRun(t) {
				picked = append(picked, t)
			}
		}
	} else {
		for _, id := range o.Tickets {
			i := slices.IndexFunc(o.Set.Tickets, func(t Ticket) bool { return t.ID == id })
			switch {
			case i < 0:
				reasons = append(reasons, fmt.Sprintf("#%d is not in the set", id))
			case !hasRun(o.Set.Tickets[i]):
				reasons = append(reasons, fmt.Sprintf("#%d has no %s run in the set", id, agentName))
			default:
				picked = append(picked, o.Set.Tickets[i])
			}
		}
		// The set's order (A-13).
		slices.SortStableFunc(picked, func(a, b Ticket) int {
			return slices.IndexFunc(o.Set.Tickets, func(t Ticket) bool { return t.ID == a.ID }) -
				slices.IndexFunc(o.Set.Tickets, func(t Ticket) bool { return t.ID == b.ID })
		})
	}
	var kept []Ticket
	for _, t := range picked {
		if r, ok := laterRefinement(t, agentName); ok { // EC-1
			reasons = append(reasons, fmt.Sprintf("#%d: refiner round %d is not the ticket's first refinement: only the first replays, since the forge keeps no history of the description", t.ID, r.Round))
			continue
		}
		is, err := view.GetIssue(ctx, t.ID)
		switch {
		case err != nil:
			reasons = append(reasons, fmt.Sprintf("#%d cannot be read: %v", t.ID, err))
		case is.Open:
			reasons = append(reasons, fmt.Sprintf("#%d is open", t.ID))
		default:
			kept = append(kept, t)
		}
	}
	if len(reasons) > 0 {
		return nil, &RefusalError{Reasons: reasons}
	}
	if len(kept) == 0 {
		return nil, &RefusalError{Reasons: []string{fmt.Sprintf("the set lists no %s run", agentName)}}
	}
	return kept, nil
}

// laterRefinement returns a refiner run of the ticket past the first refinement, when the eval is the
// refiner's. LoadSet refuses such a set; this holds for a set built otherwise.
func laterRefinement(t Ticket, agentName string) (Run, bool) {
	if agentName != AgentRefiner {
		return Run{}, false
	}
	for _, r := range t.Runs {
		if r.Agent == AgentRefiner && r.Round != 1 {
			return r, true
		}
	}
	return Run{}, false
}

// substitute gives each original without a readable cost the highest known cost of the selection
// (EC-12).
func substitute(xs []Original) {
	highest := 0.0
	for _, x := range xs {
		if x.CostKnown {
			highest = max(highest, x.CostUSD)
		}
	}
	for i := range xs {
		if !xs[i].CostKnown && xs[i].Skip == "" {
			xs[i].CostUSD, xs[i].Substituted = highest, true
		}
	}
}

// prepare checks the commit of an original out. The pull request of a deleted parent branch is searched
// through a read-only view (#623 NFR-1). The cleanup removes the scratch directory, and logs a failure.
func (o Options) prepare(ctx context.Context, orig Original) (Scratch, func(), error) {
	name := o.Scorer.Agent()
	spec := orig.Checkout
	spec.URL, spec.Creds = o.Checkout.URL, o.Checkout.Creds
	spec.ParentPull = func(ctx context.Context, base string) (int64, error) {
		return parentPull(ctx, NewView(o.Forge, FarFuture), base)
	}
	sc, remove, err := o.Prepare(ctx, spec)
	if err != nil {
		return Scratch{}, nil, err
	}
	if sc.ParentPull != 0 {
		o.Log.Info("eval base read from the parent pull request", "issue", orig.Ticket, "agent", name, "round", orig.Round, "base", spec.Base, "pull", sc.ParentPull)
	}
	cleanup := func() {
		if err := remove(); err != nil {
			o.Log.Warn("remove the scratch directory", "issue", orig.Ticket, "agent", name, "error", err)
		}
	}
	return sc, cleanup, nil
}

// skip marks an original that cannot be replayed, with the reason.
func (o Options) skip(orig Original, line *RunLine, err error) {
	line.Outcome, line.Reason = OutcomeSkipped, err.Error()
	o.Log.Warn("eval run skipped", "issue", orig.Ticket, "agent", o.Scorer.Agent(), "round", orig.Round, "error", err)
}

// tryCheckout is the dry run of one original: it prepares its checkout, as replay does, and removes it.
// An interrupted checkout says nothing about the run, so the run is not run rather than skipped.
func (o Options) tryCheckout(ctx context.Context, orig Original, line *RunLine) {
	_, cleanup, err := o.prepare(ctx, orig)
	switch {
	case err == nil:
		cleanup()
		line.Outcome = OutcomeDryRun
	case ctx.Err() != nil:
		line.Outcome = OutcomeNotRun
	default:
		o.skip(orig, line, err)
	}
}

// replay runs one original: checks its commit out, rebuilds its request, runs the candidate once, with
// no resume (A-9), and scores it. The scratch directory is removed whatever happens.
func (o Options) replay(ctx context.Context, orig Original, line *RunLine, rep *Report, guard *Guard) {
	name := o.Scorer.Agent()
	o.Log.Info("eval run started", "issue", orig.Ticket, "agent", name, "round", orig.Round, "model", o.Model, "effort", o.Effort)
	sc, cleanup, err := o.prepare(ctx, orig)
	if err != nil {
		o.skip(orig, line, err)
		return
	}
	defer cleanup()
	svc := *o.Service
	svc.T, svc.Dir, svc.Log = NewView(o.Forge, orig.Cutoff), sc.Dir, o.Log
	if o.Service.States != nil {
		states := *o.Service.States
		states.Work = sc.Repo
		svc.States = &states
	}
	// The full texts of the request's cut parts live until the candidate has run (#466).
	ctx, closeTexts := svc.OpenTexts(ctx)
	defer closeTexts()
	replay, err := o.Replay(ctx, &svc, orig.Spec)
	if err != nil {
		o.skip(orig, line, err)
		return
	}
	rep.CurrentText = rep.CurrentText || replay.CurrentText
	rep.Replayed = true
	req := replay.Request
	req.Dir = sc.Dir
	if o.Model != "" {
		req.Agent.Model = o.Model
	}
	if o.Effort != "" {
		req.Agent.Effort = o.Effort
	}
	line.Candidate.Model, line.Candidate.Effort = req.Agent.Model, req.Agent.Effort
	res, runErr := o.Runner.Run(ctx, req)
	if h := res.StopHook; h != nil {
		o.Log.Info("stop hook", "issue", orig.Ticket, "agent", name, "blocks", h.Blocks, "reasons", h.Reasons)
	}
	res.Text, _ = dispatch.ExtractProblems(res.Text) // as the engine does, so problem lines never change a score (FR-12)
	line.Candidate.Turns = res.Turns
	if res.CostUSD > 0 || res.Turns > 0 {
		line.Candidate.CostUSD, line.Candidate.CostKnown = res.CostUSD, true
		guard.Spent += res.CostUSD
	} else {
		// EC-14: no cost reported; the estimate counts.
		line.Candidate.CostUSD = orig.Estimate()
		guard.Spent += orig.Estimate()
		line.Flags = append(line.Flags, FlagEstimateCount)
	}
	line.Outcome = OutcomeOK
	if runErr != nil {
		line.Outcome, line.Reason = OutcomeFailed, runErr.Error()
		if errors.Is(runErr, context.Canceled) || ctx.Err() != nil {
			line.Outcome = OutcomeInterrupted
		}
	}
	at := Attempt{Result: res, Err: runErr, Scratch: sc}
	if svc.States != nil {
		at.Checks = func(ctx context.Context) (failed, output string, err error) {
			return svc.RunChecks(ctx, orig.Ticket, name) // in the scratch checkout, through the engine's check runner (NFR-1)
		}
	}
	sc2 := o.Scorer.Score(ctx, orig, at)
	line.Score = &sc2
	fields := []any{"issue", orig.Ticket, "agent", name, "round", orig.Round, "model", req.Agent.Model, "effort", req.Agent.Effort,
		"outcome", line.Outcome, "cost_usd", res.CostUSD, "turns", res.Turns}
	if runErr != nil {
		o.Log.Warn("eval run ended", append(fields, "error", runErr)...)
		return
	}
	o.Log.Info("eval run ended", fields...)
}

// newLine is a run's report line before it runs. The ticket counts as designed when its description
// holds a design block (FR-14); the set's value only raises the mismatch flag.
func newLine(orig Original, o Options) RunLine {
	l := RunLine{Ticket: orig.Ticket, Round: orig.Round, Designed: orig.HasDesign, SetDesigned: orig.Designed, Size: orig.Size,
		Original: Side{Model: orig.Model, Effort: orig.Effort, CostUSD: orig.CostUSD, CostKnown: orig.CostKnown, Turns: orig.Turns, Resumed: orig.Resumed},
		Estimate: orig.Estimate(), Candidate: Side{Model: o.Model, Effort: o.Effort}}
	if orig.Resumed > 0 {
		l.Flags = append(l.Flags, fmt.Sprintf("resumed ×%d", orig.Resumed))
	}
	if orig.Substituted {
		l.Flags = append(l.Flags, FlagSubstituted)
	}
	if orig.Designed != orig.HasDesign {
		l.Flags = append(l.Flags, FlagDesignMismatch)
	}
	l.Flags = append(l.Flags, orig.Flags...)
	return l
}

func (l RunLine) notRun() RunLine {
	l.Outcome = OutcomeNotRun
	return l
}

// addNotRun lists the runs an interruption left.
func (r *Report) addNotRun(rest []Original, o Options) {
	for _, x := range rest {
		r.Runs = append(r.Runs, newLine(x, o).notRun())
	}
}
