package dispatch

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

// The base branch may move while an implementer works, so the engine brings it in again right before each
// check step of its state run (#843): the base step. The base goes under the run's change, which stays
// uncommitted (gitops.BringBase), so the delivery, the CI handoff and the save of unfinished work go on as
// without it. A conflict goes to the agent, and a merge that cannot be made is undone: it never ends the run.

// baseResult is what became of a base that had moved.
type baseResult int

const (
	baseMerged  baseResult = iota + 1
	baseUndone             // it conflicted, and the conflict was not resolved
	baseMissing            // it could not be fetched, or merged for another reason than a conflict
)

// baseEntry is one base step that found something to tell.
type baseEntry struct {
	base, tip string // tip is empty when the base could not be fetched
	result    baseResult
	conflicts []string
	reason    string           // why it was undone or is missing
	question  string           // what the agent asked instead of resolving the conflict
	merge     gitops.BaseMerge // the checkout around a merge
}

// baseSteps is what the base steps of a run did (TD-8).
type baseSteps struct {
	// on is set for an implementer's state run; `/ai resolve-conflicts` and a reproducer make no base step.
	on      bool
	entries []baseEntry
	// open is the merge in progress, while the agent resolves it.
	open *openBase
	// fresh is the merge made right before the current check step, nil for none.
	fresh *baseEntry
	// finding is what the last comparison found of a failed check.
	finding *baseFinding
	// settled is set once the merge of the run's start was completed for a newer one.
	settled bool
	// limited is set once a resolution ended on the usage limit: the next call would too.
	limited bool
	// untold is the undone merge the next task tells the agent about.
	untold *baseEntry
}

// openBase is a merge in progress: how to undo it, and the CI changes kept before it.
type openBase struct {
	entry  baseEntry
	before gitops.Point
	ci     ciChanges
}

// baseFinding says whether a merge of the base makes a check fail (FR-7).
type baseFinding struct {
	check, base, tip string
	// known is set when the check passed without the merge; otherwise nobody knows.
	known bool
}

// sentence says it, for the agent and the reports.
func (f *baseFinding) sentence() string {
	at := fmt.Sprintf("%s at `%s`", quoteAll([]string{f.base}), shortSHA(f.tip))
	if f.known {
		return fmt.Sprintf("The check fails only after the engine merged %s into this change: it passes on the change without that merge.", at)
	}
	return fmt.Sprintf("The engine had merged %s into this change just before, and it is not known whether that merge makes the check fail.", at)
}

// merges are the merges the base steps made, in order.
func (b *baseSteps) merges() []gitops.BaseMerge {
	var out []gitops.BaseMerge
	for _, e := range b.entries {
		if e.result == baseMerged {
			out = append(out, e.merge)
		}
	}
	return out
}

// merged tells whether a base step committed a merge, the one of the run's start included (settleStart): the
// run's change can then be in it or in the base, so a working tree without a change is no run without one.
// Nil-safe, as the other methods of runWork.
func (w *runWork) merged() bool {
	return w != nil && (w.steps.settled || len(w.steps.merges()) > 0)
}

// limitReached tells whether the usage limit ended a resolution.
func (w *runWork) limitReached() bool { return w != nil && w.steps.limited }

// commit commits the run's change, always with a commit of its own after a merge of the base step (TD-1).
func (r *stateRun) commit(ctx context.Context, message string) (string, error) {
	if r.work.merged() {
		return r.s.States.Work.CommitAlways(ctx, message)
	}
	return r.s.States.Work.Commit(ctx, message)
}

// baseStep brings the current base in before a check step. session is the latest call's, and the returned one
// takes its place. An error ends the run: a time limit, a pause, a loss or a broken checkout.
func (r *stateRun) baseStep(ctx context.Context, session string) (string, error) {
	s, w := r.s, r.work
	if w == nil || !w.steps.on || s.jobOver() {
		return session, nil
	}
	work, b := s.States.Work, &w.steps
	b.fresh = nil
	e := baseEntry{base: w.base}
	fetchCtx, cancel := s.withDeadline(ctx)
	tip, held, err := work.FetchBase(fetchCtx, w.branch, w.base)
	cancel()
	if err != nil {
		if ctx.Err() != nil {
			return session, err
		}
		r.baseMissed(e, err)
		return session, nil
	}
	if held || slices.ContainsFunc(b.entries, func(e baseEntry) bool { return e.result == baseUndone && e.tip == tip }) {
		return session, nil
	}
	e.tip = tip
	if len(w.merge.Conflicts) > 0 && !b.settled { // the merge of the run's start, which the agent resolved (EC-7)
		if err := r.settleStart(ctx); err != nil {
			if errors.Is(err, gitops.ErrCheckoutBroken) {
				return session, err
			}
			r.baseMissed(e, err)
			return session, nil
		}
		b.settled = true
	}
	before, err := work.Point(ctx, w.base)
	if err != nil {
		r.baseMissed(e, err)
		return session, nil
	}
	m, err := work.BringBase(ctx, before, tip)
	if errors.Is(err, gitops.ErrCheckoutBroken) {
		return session, fmt.Errorf("merge %s before the checks: %w", w.base, err)
	}
	if err != nil {
		r.baseMissed(e, err)
		return session, nil
	}
	if len(m.Conflicts) == 0 {
		return session, r.baseMade(ctx, e, before)
	}
	e.conflicts = m.Conflicts
	b.open = &openBase{entry: e, before: before, ci: maps.Clone(r.ci)}
	return r.resolveBase(ctx, session)
}

// settleStart completes the merge in progress since the run's start.
func (r *stateRun) settleStart(ctx context.Context) error {
	work := r.s.States.Work
	head, err := work.HeadCommit(ctx)
	if err != nil {
		return err
	}
	if err := work.SettleMerge(ctx, r.work.mergedFrom, head); err != nil {
		return fmt.Errorf("complete the merge of %s: %w", r.work.mergedFrom, err)
	}
	return nil
}

// baseMissed notes a base that could not be fetched or merged: the checks run without it (EC-1, EC-2).
func (r *stateRun) baseMissed(e baseEntry, err error) {
	e.result, e.reason = baseMissing, oneLine(err.Error())
	r.work.steps.entries = append(r.work.steps.entries, e)
	r.s.Log.Warn("the base was not merged before the checks", r.baseAttrs(e, "error", err)...)
}

// baseMade notes the merge now in place, which before precedes.
func (r *stateRun) baseMade(ctx context.Context, e baseEntry, before gitops.Point) error {
	work, b := r.s.States.Work, &r.work.steps
	after, err := work.Point(ctx, e.base)
	if err != nil {
		if b.open != nil {
			return r.undoBase(ctx, oneLine(err.Error()), "")
		}
		if rerr := work.ReturnTo(ctx, before); rerr != nil {
			return errors.Join(err, rerr)
		}
		r.baseMissed(e, err)
		return nil
	}
	e.result, e.merge = baseMerged, gitops.BaseMerge{Before: before, After: after}
	b.entries, b.fresh, b.open, b.untold = append(b.entries, e), &e, nil, nil
	r.s.Log.Info("merged the base before the checks", r.baseAttrs(e)...)
	return nil
}

func (r *stateRun) baseAttrs(e baseEntry, more ...any) []any {
	return append([]any{"issue", r.is.Number, "agent", r.agent.Name, "base", e.base, "commit", e.tip, "conflicts", e.conflicts}, more...)
}

// resolveBase has the agent resolve the open merge, in at most MaxAttempts calls that are no check attempts
// (TD-4). Whatever keeps it from a resolution undoes the merge and the run goes on, but for a time limit of
// the job, a pause, a loss and a change of the git state.
func (r *stateRun) resolveBase(ctx context.Context, session string) (string, error) {
	s, work, open := r.s, r.s.States.Work, r.work.steps.open
	conflicts := open.entry.conflicts
	t := fixedTask("the conflicts of the merge", baseTask(s.Repo, r.is.Number, open.entry.base, conflicts))
	for attempt := 1; ; attempt++ {
		if err := s.refuseFurther(r.is.Number, r.agent, r.resumeGate(), callBase, nil); err != nil {
			return session, r.undoBase(ctx, baseReason(err), "")
		}
		res, err := s.runAgent(ctx, r.is.Number, r.agent, r.withCIKept(t), r.resumeGate(), s.retrySession(r.is.Number, r.agent.Name, session))
		r.add(res)
		if res.SessionID != "" {
			session = res.SessionID
		}
		if err != nil {
			return session, r.baseCallFailed(ctx, err)
		}
		if err := r.checkStopped(ctx); err != nil {
			return session, err
		}
		if q, ok := needsInput(res.Text); ok {
			return session, r.undoBase(ctx, "the agent asked a question instead of resolving it", q.Text)
		}
		// Before changes, which would put a half-merged CI file back and so drop its markers.
		if left := work.WithMarkers(conflicts); len(left) > 0 {
			if attempt == MaxAttempts {
				return session, r.undoBase(ctx, fmt.Sprintf("conflict markers are left in %s after %d calls", quoteAll(left), attempt), "")
			}
			t = fixedTask(followUpPart, fmt.Sprintf("These files still hold conflict markers (`<<<<<<<` or `>>>>>>>`): %s. Resolve the conflicts in them, keeping the intent of both sides, then finish with a short summary of how you resolved them.", quoteAll(left)))
			continue
		}
		if _, err := r.changes(ctx); err != nil {
			return session, r.undoBase(ctx, oneLine(err.Error()), "")
		}
		if err := work.SettleMerge(ctx, open.entry.base, open.before.Head); err != nil {
			return session, r.undoBase(ctx, oneLine(err.Error()), "")
		}
		return session, r.baseMade(ctx, open.entry, open.before)
	}
}

// baseCallFailed settles a call of the resolution that ended with err.
func (r *stateRun) baseCallFailed(ctx context.Context, err error) error {
	var (
		guard   *checkoutError
		refused *refusedCallError
		jd      *jobDeadlineError
	)
	if errors.As(err, &guard) || ctx.Err() != nil {
		return err
	}
	if _, limited := agent.UsageLimit(err); limited {
		r.work.steps.limited = true
	}
	// A refused call unwraps to a *jobDeadlineError, but the run still has the time for its checks.
	ends := !errors.As(err, &refused) && errors.As(err, &jd)
	if uerr := r.undoBase(ctx, baseReason(err), ""); uerr != nil {
		return errors.Join(err, uerr)
	}
	if ends {
		return err
	}
	return nil
}

// baseReason is err as the reason of an undone merge.
func baseReason(err error) string {
	var refused *refusedCallError
	if errors.As(err, &refused) {
		return refused.why()
	}
	return oneLine(err.Error())
}

// undoBase undoes the open merge, if any, and notes why: the run's change, and its kept CI changes, are as
// they were before it (TD-2).
func (r *stateRun) undoBase(ctx context.Context, reason, question string) error {
	if r.work == nil || r.work.steps.open == nil {
		return nil
	}
	b := &r.work.steps
	open := b.open
	if err := r.s.States.Work.ReturnTo(ctx, open.before); err != nil {
		return fmt.Errorf("undo the merge of %s: %w", open.entry.base, err)
	}
	e := open.entry
	e.result, e.reason, e.question = baseUndone, reason, question
	r.ci, b.open, b.untold, b.entries = open.ci, nil, &e, append(b.entries, e)
	r.s.Log.Warn("undid the merge of the base before the checks", r.baseAttrs(e, "reason", reason)...)
	return nil
}

// withUndone is t with a note on the merge that was undone since the agent's last task, told once: without
// it, the agent sees its resolution gone.
func (r *stateRun) withUndone(t task) task {
	if r.work == nil || r.work.steps.untold == nil {
		return t
	}
	e := r.work.steps.untold
	r.work.steps.untold = nil
	return t.and(fixed("the undone merge", "", fmt.Sprintf("\n\nNote: the engine undid its merge of %s, which conflicts in %s. The working tree holds your change without that merge, and the checks ran on it. Do not resolve these conflicts now.", quoteAll([]string{e.base}), quoteAll(e.conflicts))))
}

// baseTask is the prompt that hands the agent the conflicts of the base step. It stands alone, for a call
// that starts without a session.
func baseTask(repo string, issue int64, base string, conflicts []string) string {
	return fmt.Sprintf("## Merge conflicts\n\nThe working tree holds your finished change for issue #%d of the repository %s. `%s` moved during the run, so the engine merged it into that change before it runs the project's checks, and the merge conflicts in: %s.\nThe merge is in progress, with conflict markers in those files. Resolve each one, keeping the intent of both sides, and remove every marker. Change nothing else, and do not run git commands that change anything: the engine completes the merge, runs the checks and commits. Then finish with a short summary of how you resolved them: it is not the report of your change, so it needs no `COMMIT:` line.\n", issue, repo, base, quoteAll(conflicts))
}

// compare tells whether the merge made right before the failed check step makes the check fail, by one run
// of the check without that merge (TD-5). nil means that it does not, or that no merge is in question. With
// no new merge it repeats what was found of the same check. An error is a broken checkout.
func (r *stateRun) compare(ctx context.Context, check string) (*baseFinding, error) {
	if r.work == nil {
		return nil, nil
	}
	b := &r.work.steps
	earlier := b.finding
	if earlier != nil && earlier.check != check {
		earlier = nil
	}
	if b.fresh == nil {
		return earlier, nil
	}
	e := *b.fresh
	passes, known, err := r.passesWithout(ctx, check, e.merge.Before)
	if err != nil {
		return nil, err
	}
	switch f := (&baseFinding{check: check, base: e.base, tip: e.tip, known: known}); {
	case known && !passes:
		// It fails without this merge too: what an earlier merge was found to cause stays.
		b.finding = earlier
		r.s.Log.Info("the check fails without the merge of the base too", r.baseAttrs(e, "check", check)...)
	case known:
		b.finding = f
		r.s.Log.Warn("the check fails only after the merge of the base", r.baseAttrs(e, "check", check)...)
	default:
		b.finding = f
		r.s.Log.Warn("cannot tell whether the merge of the base makes the check fail", r.baseAttrs(e, "check", check)...)
	}
	return b.finding, nil
}

// compareMargin is the time kept between the end of a comparison and the last moment a check retry may start:
// stopping the check, for which the check runner waits up to 10 seconds, and putting the checkout back, a few
// git commands over the whole tree. Without it, a comparison stopped by its limit costs the retry (NFR-3).
const compareMargin = time.Minute

// passesWithout runs the check at the point before, then puts the checkout back. known is false when it did
// not run, or did not end in the time a check retry and compareMargin leave. The run counts in no result, no
// reserve and no memory figure of the run.
func (r *stateRun) passesWithout(ctx context.Context, check string, before gitops.Point) (passes, known bool, err error) {
	s, work := r.s, r.s.States.Work
	cancel := context.CancelFunc(func() {})
	checkCtx := ctx
	end := s.Deadline.Add(-ResumeReserve - s.checkReserve(r.agent, r.resumeGate()) - compareMargin)
	over := func() bool { return !s.Deadline.IsZero() && !s.now().Before(end) }
	if over() {
		return false, false, nil
	}
	now, err := work.Point(ctx, before.Base)
	if err != nil {
		r.s.Log.Warn("cannot record the checkout to compare a check", "issue", r.is.Number, "agent", r.agent.Name, "error", err)
		return false, false, nil
	}
	if err := work.ReturnTo(ctx, before); err != nil {
		return false, false, fmt.Errorf("take the merge of %s out: %w", before.Base, err)
	}
	if !s.Deadline.IsZero() {
		checkCtx, cancel = context.WithTimeout(ctx, end.Sub(s.now()))
	}
	defer cancel()
	_, failed := s.States.Checks(checkCtx, s.Dir, check)
	known = failed == nil || checkCtx.Err() == nil && !over()
	if err := work.ReturnTo(ctx, now); err != nil {
		return false, false, fmt.Errorf("put the merge of %s back: %w", before.Base, err)
	}
	return failed == nil, known, nil
}

// fixTask is the task of the retry after the check o failed, with what the comparison found (FR-8).
func fixTask(o checkOutcome, f *baseFinding) string {
	t := fixTaskOf(o)
	if f == nil {
		return t
	}
	t += "\n\n" + f.sentence()
	if f.known {
		t += " So look at what that merge brought in, not only at your own change."
	}
	return t
}

// baseReport is what a report says of the base steps (TD-8): with delivered set, the merges made, and always
// those undone or not made, each once. "" when there is nothing to say.
func (r *stateRun) baseReport(delivered bool) string {
	if r.work == nil {
		return ""
	}
	var lines []string
	for _, e := range r.work.steps.entries {
		base, line := quoteAll([]string{e.base}), ""
		switch e.result {
		case baseMerged:
			if !delivered {
				continue
			}
			line = fmt.Sprintf("🔀 The engine merged %s at `%s` into the change before the checks.", base, shortSHA(e.tip))
			if len(e.conflicts) > 0 {
				line += fmt.Sprintf(" The agent resolved the conflicts in %s.", quoteAll(e.conflicts))
			}
		case baseUndone:
			line = fmt.Sprintf("⚠️ %s moved during the run, to `%s`, and merging it conflicts in %s. The merge was undone, and the checks ran without it: %s. `/ai resolve-conflicts` brings the pull request up to date.", base, shortSHA(e.tip), quoteAll(e.conflicts), neutralise(e.reason))
			if e.question != "" {
				line += "\n\n**What the agent asked:**\n\n" + neutralise(clip(e.question, questionContextLimit))
			}
		case baseMissing:
			what := "read"
			if e.tip != "" {
				what = "merged"
			}
			line = fmt.Sprintf("⚠️ %s could not be %s before the checks, which ran without its latest commits: %s.", base, what, neutralise(e.reason))
		}
		line = "\n\n> " + strings.ReplaceAll(line, "\n", "\n> ")
		if !slices.Contains(lines, line) {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "")
}

// workflowsError is a push GitHub refused because a merge of the base step carries a workflow file and the
// App may not push one. The run's change is then kept without those merges (TD-7).
type workflowsError struct {
	entry baseEntry
	sha   string // the commit that holds the run's change
	err   error
}

func (e *workflowsError) Error() string { return e.sentence() + " " + oneLine(e.err.Error()) }
func (e *workflowsError) Unwrap() error { return e.err }

// sentence says it without git's own words.
func (e *workflowsError) sentence() string {
	return fmt.Sprintf("The push was refused: it holds the merge of %s at `%s`, which changes a workflow file, and the App the harness acts as lacks the **Workflows** permission (read and write). See `docs/onboarding.md`.", quoteAll([]string{e.entry.base}), shortSHA(e.entry.tip))
}

// workflowsRefusal is err, of a push of the commit sha, as a *workflowsError when a merge of the base step is
// what the push was refused for; nil otherwise.
func (r *stateRun) workflowsRefusal(ctx context.Context, err error, sha string) *workflowsError {
	if r.work == nil || r.work.rebuilt || !workflowsDenied(err) {
		return nil
	}
	for _, e := range r.work.steps.entries {
		if e.result != baseMerged {
			continue
		}
		files, derr := r.s.States.Work.ChangedBetween(ctx, e.merge.Before.Head, e.merge.After.Head)
		if derr != nil {
			r.s.Log.Warn("cannot tell whether the merge of the base carries a workflow file", r.baseAttrs(e, "error", derr)...)
			continue
		}
		if slices.ContainsFunc(files, needsWorkflows) {
			return &workflowsError{entry: e, sha: sha, err: err}
		}
	}
	return nil
}

// saveWithoutMerges keeps the run's change without the merges of the base steps, which the platform refused.
// The tree is not the one that was checked, so the checks run on it, until the job deadline.
func (r *stateRun) saveWithoutMerges(ctx context.Context, cause error, refused *workflowsError) (*savedWork, error) {
	s, w := r.s, r.work
	base := quoteAll([]string{refused.entry.base})
	left, err := s.States.Work.WithoutMerges(ctx, w.steps.merges(), refused.sha)
	if err != nil {
		return nil, fmt.Errorf("take the merges of %s out: %w", refused.entry.base, err)
	}
	w.rebuilt, w.committed = true, false
	var quiet *agent.StalledError
	results := s.checksNotCompleted()
	if !errors.As(cause, &quiet) { // after a stall no check runs (finalChecks)
		p := r.checkPass()
		p.gate, p.all, p.late = nil, true, true // no gate: this pass measures no memory of the run
		outcomes, _, _ := s.runPass(ctx, p)     // an error is the deadline's: the rest is not completed
		r.resumeGate().noteChecks(outcomes)
		results = resultsOf(outcomes)
	}
	note := fmt.Sprintf("%s The change was pushed without the merges of %s made before the checks. Grant the permission before `/ai retry`: the next run merges %s again at its start.", refused.sentence(), base, base)
	if len(left) > 0 {
		note += fmt.Sprintf(" The edits made after a merge do not apply without it, so they were left out: %s.", quoteAll(left))
	}
	s.Log.Warn("the push was refused for a workflow file: keeping the change without the merges of the base", r.baseAttrs(refused.entry, "left_out", left, "error", refused.err)...)
	return r.pushUnfinished(ctx, cause, &savedWork{stop: stopSentence(s, cause), checks: slices.Clone(results), notes: []string{note}})
}

// keepsFailedWork tells whether err is a failure of a state run that keeps its change: a check that fails
// because of a merge of the base step, or perhaps because of it (TD-6), or a push refused for one (TD-7).
func keepsFailedWork(err error) bool {
	var (
		checks  *checksError
		refused *workflowsError
	)
	return errors.As(err, &checks) && checks.finding != nil || errors.As(err, &refused)
}

// needsWorkflows tells whether GitHub lets an App push a change to the file only with the Workflows
// permission.
func needsWorkflows(path string) bool {
	return slices.ContainsFunc(forge.WorkflowDirsOf(forge.KindGitHub).Paths, func(dir string) bool { return strings.HasPrefix(path, dir+"/") })
}
