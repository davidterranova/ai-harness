package dispatch

import (
	"context"
	"fmt"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// A run fetches its branch at the start and pushes at the end. When someone pushes to the branch in
// between (the engine merging a parent branch into a part's, for one), the push is rejected: the run
// brings in what the branch gained and pushes again, never forced, so its work is not lost (#255).

// maxPushes bounds the pushes of a run whose branch keeps moving.
const maxPushes = 3

// keptWork is the run's commit, pushed to a branch of its own because it could not go onto the
// ticket's branch.
type keptWork struct {
	branch    string   // the ticket's branch, which moved
	kept      string   // the branch that holds the run's commit
	conflicts []string // the files merging the moved branch conflicts in, if it did
}

// keptBranch is the branch a run's commit is kept on: <branch>-kept-<short sha>.
func keptBranch(branch, sha string) string { return branch + "-kept-" + sha }

// push pushes the run's commit sha to the branch. When the push is rejected because the branch gained
// commits, it merges them, has the agent resolve a conflict as at the start of a run, and pushes
// again, up to maxPushes times. When that fails, the run's work goes to a kept branch (keep).
func (r *stateRun) push(ctx context.Context, branch, sha string) error {
	s, work := r.s, r.s.States.Work
	for attempt := 1; ; attempt++ {
		err := work.Push(ctx, branch)
		if err == nil {
			return nil
		}
		if refused := r.workflowsRefusal(ctx, err, sha); refused != nil { // for a merge of the base step (#843)
			return refused
		}
		if !gitops.Rejected(err) { // another refusal (protection, permission) fails the run as it is
			return err
		}
		s.Log.Warn("push rejected: the branch moved during the run", "issue", r.is.Number, "branch", branch, "attempt", attempt, "error", err)
		if attempt == maxPushes {
			return r.keep(ctx, branch, sha, nil, fmt.Errorf("the branch `%s` kept moving during the run: its push was rejected %d times", branch, attempt))
		}
		merge, err := work.MergeRemote(ctx, branch)
		if err != nil {
			return r.keep(ctx, branch, sha, nil, fmt.Errorf("merge what the branch %s gained during the run: %w", branch, err))
		}
		s.Log.Info("merged what the branch gained during the run, pushing again", "issue", r.is.Number, "branch", branch, "conflicts", merge.Conflicts)
		if len(merge.Conflicts) > 0 {
			if err := r.resolveMoved(ctx, branch, merge.Conflicts); err != nil {
				return r.keep(ctx, branch, sha, merge.Conflicts, err)
			}
		}
	}
}

// resolveMoved has the agent resolve the conflicts of the merge of the moved branch, in the same run
// and with the same attempts as a conflict of the merge at its start, then commits the merge. The
// agent's changes to CI files are reverted and handed over, as always (D13). No engine check follows
// these calls, so no time is kept for one; each still needs the time of a further call (#723, TD-3).
func (r *stateRun) resolveMoved(ctx context.Context, branch string, conflicts []string) error {
	s, work, g := r.s, r.s.States.Work, r.resumeGate()
	g.unchecked = true
	t := fixedTask("the conflicts of the merge", movedTask(branch, conflicts))
	for attempt := 1; ; attempt++ {
		if err := s.refuseFurther(r.is.Number, r.agent, g, callMoved, nil); err != nil {
			return err
		}
		res, err := s.runAgent(ctx, r.is.Number, r.agent, t.and(fixed(ciKeptPart, "", r.ciKept())), g, "") // no session resume on its retries (out of scope)
		r.add(res)
		if err != nil {
			return err
		}
		if err := r.checkStopped(ctx); err != nil {
			return err
		}
		if _, err := r.changes(ctx); err != nil {
			return err
		}
		left := work.WithMarkers(conflicts)
		if len(left) == 0 {
			break
		}
		if attempt == MaxAttempts {
			return ofWork(fmt.Errorf("the conflicts of the merge of what the branch `%s` gained during the run are not resolved after %d attempts: %s still hold markers", branch, attempt, quoteAll(left)))
		}
		t = fixedTask(followUpPart, fmt.Sprintf("These files still hold conflict markers (`<<<<<<<` or `>>>>>>>`): %s. Resolve the conflicts in them, keeping the intent of both sides, then finish with a short summary of how you resolved them.", quoteAll(left)))
	}
	if _, err := work.Commit(ctx, fmt.Sprintf("Merge the commits %s gained during the run\n\nRefs #%d", branch, r.is.Number)); err != nil {
		return fmt.Errorf("commit the merge of %s: %w", branch, err)
	}
	return nil
}

// movedTask is the prompt that hands the agent the conflicts of the merge of its moved branch.
func movedTask(branch string, conflicts []string) string {
	return fmt.Sprintf("## Merge conflicts\n\nYour work is committed, but the branch `%s` gained commits on the remote during this run, so the engine merged them into your work, and the merge conflicts in: %s.\nThe merge is in progress, with conflict markers in those files. Resolve each one, keeping the intent of both sides, and remove every marker. Change nothing else, and do not run git commands: the engine commits the merge and pushes. Then finish with a short summary of how you resolved them.\n", branch, quoteAll(conflicts))
}

// keep pushes HEAD, which holds the run's commit sha, to a branch of its own, so that the run ends
// with its work on the remote, and returns cause. A merge left in progress is not part of HEAD.
func (r *stateRun) keep(ctx context.Context, branch, sha string, conflicts []string, cause error) error {
	kept := keptBranch(branch, sha)
	if err := r.s.States.Work.Push(ctx, kept); err != nil {
		r.s.Log.Error("cannot keep the run's commit on a branch of its own", "issue", r.is.Number, "branch", kept, "error", err)
		if refused := r.workflowsRefusal(ctx, err, sha); refused != nil {
			return refused
		}
		return fmt.Errorf("%w; keeping the run's commit on the branch %s failed too: %w", cause, kept, err)
	}
	r.kept = &keptWork{branch: branch, kept: kept, conflicts: conflicts}
	r.s.Log.Warn("kept the run's commit on a branch of its own", "issue", r.is.Number, "branch", kept, "error", cause)
	return cause
}

// failKept reports a run that ended, for whatever reason, with its commit on a kept branch.
func (r *stateRun) failKept(ctx context.Context, err error) error {
	s, number, k := r.s, r.is.Number, r.kept
	s.Log.Error("state run failed, its commit is kept", "issue", number, "agent", r.agent.Name, "branch", k.kept, "error", err)
	if r.work != nil && r.causeOf(err) == usage.CauseJobDeadline {
		r.logNotContinued("its work is on a branch of its own", "kept", k.kept)
	}
	s.setAgentLabel(ctx, number, labelFailed)
	what := fmt.Sprintf("The branch `%s` moved during the run", k.branch)
	if len(k.conflicts) > 0 {
		what += fmt.Sprintf(", and merging what it gained conflicts in %s", quoteAll(k.conflicts))
	}
	next := fmt.Sprintf(", or comment `/ai retry` to run the agent again from `%s`.", k.branch)
	if agent.CannotStart(err) {
		next = ".\n\n" + cannotStartAdvice(err, "comment `/ai retry`")
	}
	if lim, ok := agent.UsageLimit(err); ok {
		// A run with kept work is not deferred (A-10): a person merges the kept branch first.
		next += fmt.Sprintf("\n\nThe agent stopped on the usage limit, which %s: an agent run before then stops on it again.", resetClause(lim))
	}
	body := fmt.Sprintf("**ai-harness**: the `%s` agent stopped: %s\n\n> ⚠️ %s. The run's commit is kept on the branch `%s`, not on `%s`, so its work is not lost. Merge `%s` into `%s` and resolve the conflicts yourself%s\n\n[Run log](%s).",
		r.agent.Name, oneLine(err.Error()), what, k.kept, k.branch, k.kept, k.branch, next, s.RunURL)
	body += r.baseReport(false)
	if ci := r.ciStopped(); ci != "" {
		body += "\n\n" + ci
	}
	body += "\n\n" + r.failedClosing(err)
	return s.finishRun(ctx, number, r.claim.ID, body+"\n\n"+r.tag)
}
