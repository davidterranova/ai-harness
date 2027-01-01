package dispatch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// The facts of the label needs/you on a ticket that rests in review with an open pull request (TD-7 of
// #715). Each one is read with the check the engine's own step acts on. What cannot be read, or is not
// computed yet, is an error: the label then stays as it is (TD-6).

func (f turnFacts) OpenPull(ctx context.Context, ticket int64) (forge.PullRequest, bool, error) {
	pr, err := f.s.pullForIssue(ctx, ticket)
	if errors.Is(err, forge.ErrNotFound) {
		return forge.PullRequest{}, false, nil
	}
	return pr, err == nil, err
}

// EngineStep asks each step the engine takes by itself under `auto`. One that is due settles the answer,
// even when another cannot be read.
func (f turnFacts) EngineStep(ctx context.Context, is forge.Issue, pr forge.PullRequest) (string, error) {
	comments, err := f.s.T.ListComments(ctx, is.Number)
	if err != nil {
		return "", fmt.Errorf("list comments of #%d: %w", is.Number, err)
	}
	if auto, err := f.s.autoLevel(ctx, is.Number, comments); err != nil || !auto {
		return "", err
	}
	var errs []error
	// Without the CI, the steps that read it are not due.
	noCI, err := f.runsRefused(ctx, is.Number, pr, comments)
	if err != nil {
		errs = append(errs, err)
	}
	var rerun ciRerun
	for _, step := range []struct {
		name string
		due  func() (bool, error)
	}{
		{engineStepCIFix, func() (bool, error) {
			if noCI {
				return false, nil
			}
			p, err := f.s.ciFixCheck(ctx, is, f.copy)
			return p.outcome == ciFixRound, err
		}},
		{engineStepRerun, func() (bool, error) {
			if noCI {
				return false, nil
			}
			var err error
			rerun, err = f.s.ciRerunCheck(ctx, is)
			return rerun.state == rerunDue, err
		}},
		{engineStepRerunResult, func() (bool, error) { return rerun.state == rerunUnderWay, nil }},
		{engineStepConflict, func() (bool, error) { return f.trunkConflictDue(ctx, is, comments) }},
		{engineStepParent, func() (bool, error) { return f.parentUpdateDue(ctx, is, pr, comments) }},
		{engineStepMerge, func() (bool, error) {
			if noCI {
				return false, nil
			}
			return f.s.partMergeDue(ctx, is.Number, comments, f.copy, func(pr forge.PullRequest) (bool, error) {
				return f.conflictConfirmed(ctx, is.Number, pr, comments)
			})
		}},
	} {
		due, err := step.due()
		if due && err == nil {
			return step.name, nil
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", step.name, err))
		}
	}
	// A fact that could not be read comes before one that is only not settled.
	if unread := slices.DeleteFunc(slices.Clone(errs), func(err error) bool { return errors.Is(err, nextactions.ErrUnsettled) }); len(unread) > 0 {
		errs = unread
	}
	return "", errors.Join(errs...)
}

// runsRefused tells whether the ticket waits for a person to let the engine read the Actions runs (#787):
// the engine told it so, and the platform still refuses. On a ticket that was not told, a CI that cannot be
// read stays unknown, as nothing there names the permission.
func (f turnFacts) runsRefused(ctx context.Context, ticket int64, pr forge.PullRequest, comments []forge.Comment) (bool, error) {
	if pr.Fork || !f.s.runsRefusedTold(comments, ticket) {
		return false, nil
	}
	sha, err := f.s.T.BranchHead(ctx, pr.Head)
	if err != nil {
		return false, fmt.Errorf("read the branch %s: %w", pr.Head, err)
	}
	if _, err = f.s.commitRuns(ctx, strings.ToLower(sha)); errors.Is(err, errRunsRefused) {
		return true, nil
	}
	return false, err
}

// trunkConflictDue tells whether the engine will resolve the conflict of the ticket's pull request with the
// trunk. Where the platform starts no job for the engine's label change, the reconcile cannot hand the
// conflict over, so it is never due.
func (f turnFacts) trunkConflictDue(ctx context.Context, is forge.Issue, comments []forge.Comment) (bool, error) {
	if !f.s.LabelJobs {
		return false, nil
	}
	a, why, err := f.s.autoDue(ctx, is, comments, "")
	switch {
	case err != nil:
		return false, err
	case why == condStateUnknown:
		return false, fmt.Errorf("pull request #%d: %s: %w", a.pull, why, nextactions.ErrUnsettled)
	case why != "" || !a.trunk: // parentUpdateDue is for a part's
		return false, nil
	}
	return f.triggerConfirmed(ctx, is.Number, a, comments)
}

// parentUpdateDue tells whether the engine will bring a part's branch up to date with its parent branch: by
// a merge of the next reconcile, or, once a note says that this tip conflicts, by an agents job.
func (f turnFacts) parentUpdateDue(ctx context.Context, is forge.Issue, pr forge.PullRequest, comments []forge.Comment) (bool, error) {
	tip, behind, err := f.s.behindParent(ctx, is, pr)
	if err != nil || !behind {
		return false, err
	}
	switch readParentNote(comments, f.s.Bot, is.Number, pr.Base, tip) {
	case noParentNote:
		return true, nil
	case parentRefusedNote:
		return false, nil
	case parentConflictNote:
	}
	if !f.s.LabelJobs {
		return false, nil
	}
	_, why, err := f.s.autoDue(ctx, is, comments, "")
	return err == nil && why == "", err
}

// behindParent tells whether the reconcile's catch-up would merge the parent branch into the branch of the
// ticket's pull request, and the tip it would merge: the conditions of CatchUp, read for one part.
func (s *Service) behindParent(ctx context.Context, is forge.Issue, pr forge.PullRequest) (tip string, behind bool, err error) {
	n := is.Number
	split, err := s.T.PartOf(ctx, n)
	if errors.Is(err, forge.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("parent of #%d: %w", n, err)
	}
	parent, err := s.T.GetIssue(ctx, split)
	if errors.Is(err, forge.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("get issue #%d: %w", split, err)
	}
	w, _, ok := stateOf(s.States.Catalog, parent)
	if !ok || !parent.Open || pr.Fork {
		return "", false, nil
	}
	pass := &mergePass{p: s.partsDone(), bot: s.Bot}
	branch, ok, err := pass.ownBranch(ctx, split, w)
	if err != nil || !ok || branch != pr.Base {
		return "", false, err
	}
	if ignored, err := pass.p.ignoredAbove(ctx, n); err != nil || ignored {
		return "", false, err
	}
	if tip, err = s.T.BranchHead(ctx, branch); errors.Is(err, forge.ErrNotFound) {
		return "", false, nil
	} else if err != nil {
		return "", false, fmt.Errorf("read the branch %s: %w", branch, err)
	}
	t := target{ticket: split, part: is, parent: branch, tip: tip, branch: BranchName(n, is.Title)}
	t.w, t.st, t.known = stateOf(s.States.Catalog, is)
	holds, err := pass.partHolds(ctx, &t)
	if err != nil || holds || t.skip != "" || t.branch != pr.Head {
		return "", false, err
	}
	pulls, err := pass.mergedPulls(ctx)
	if err != nil {
		return "", false, err
	}
	return tip, len(pulls[n]) == 0, nil // a part with a merged pull request is left out
}

func (f turnFacts) PullWaits(ctx context.Context, ticket int64, pr forge.PullRequest) (string, error) {
	patches, err := f.s.waitingHandoffs(ctx, pr)
	if err != nil {
		return "", fmt.Errorf("CI handoffs of #%d: %w", pr.Number, err)
	}
	if len(patches) > 0 {
		return "a CI patch", nil
	}
	pulls := &nextactions.Pulls{T: f.s.T, Bot: f.s.Bot, Log: f.s.Log, Rules: f.s.States.Project.OptInTests}
	suites, err := pulls.DueSuites(ctx, pr)
	if err != nil {
		return "", err
	}
	if len(suites) > 0 {
		return "the opt-in suite " + suites[0].Name, nil
	}
	comments, err := f.s.T.ListComments(ctx, ticket)
	if err != nil {
		return "", fmt.Errorf("list comments of #%d: %w", ticket, err)
	}
	if refused, err := f.runsRefused(ctx, ticket, pr, comments); err != nil || !refused {
		return "", err
	}
	return "the permission to read Actions runs", nil
}

// PullCI does not read the head of a fork, whose branch is in another repository.
func (f turnFacts) PullCI(ctx context.Context, pr forge.PullRequest) (nextactions.CI, error) {
	if pr.Fork {
		return nextactions.CINotStarted, fmt.Errorf("the pull request comes from a fork, whose head is not read: %w", nextactions.ErrUnsettled)
	}
	sha, err := f.s.T.BranchHead(ctx, pr.Head)
	if err != nil {
		return nextactions.CINotStarted, fmt.Errorf("read the branch %s: %w", pr.Head, err)
	}
	v, err := f.s.headOutcome(ctx, pr, strings.ToLower(sha))
	switch {
	case err != nil:
		return nextactions.CINotStarted, err
	case v.result == ciAbsent || (!v.noRun && v.ended):
		return nextactions.CIOver, nil
	case v.noRun:
		return nextactions.CINotStarted, nil
	}
	return nextactions.CIRunning, nil
}

func (f turnFacts) PullConflicts(ctx context.Context, ticket int64, pr forge.PullRequest) (bool, error) {
	st, err := f.s.T.PullRequestMergeState(ctx, pr.Number)
	if err != nil {
		return false, fmt.Errorf("merge state: %w", err)
	}
	switch st {
	case forge.MergeClean:
		return false, nil
	case forge.MergeUnknown, forge.MergeDraft:
		return false, fmt.Errorf("the platform gives no merge state (%s): %w", st, nextactions.ErrUnsettled)
	case forge.MergeConflict:
	}
	comments, err := f.s.T.ListComments(ctx, ticket)
	if err != nil {
		return false, fmt.Errorf("list comments of #%d: %w", ticket, err)
	}
	return f.conflictConfirmed(ctx, ticket, pr, comments)
}

// conflictConfirmed tells whether a conflict the platform reports is a real one, which on Gitea it may not
// be: a check that still runs, or that failed, reads the same.
func (f turnFacts) conflictConfirmed(ctx context.Context, ticket int64, pr forge.PullRequest, comments []forge.Comment) (bool, error) {
	tip, err := f.s.T.BranchHead(ctx, pr.Base)
	if err != nil {
		return false, fmt.Errorf("read the branch %s: %w", pr.Base, err)
	}
	return f.triggerConfirmed(ctx, ticket, autoTrigger{pull: pr.Number, head: pr.Head, base: pr.Base, tip: strings.ToLower(tip)}, comments)
}

// triggerConfirmed is conflictConfirmed for a tip already read. The trial merge of an earlier step of this
// job settles it, since that step acted on it: a record or a notice for the same tip may tell of a conflict
// that a push to the head has resolved since. Without one, the engine's record or notice confirms the
// conflict, or a question that waits for its answer on the same head and tip, else a trial merge, which
// only the reconcile makes.
func (f turnFacts) triggerConfirmed(ctx context.Context, ticket int64, a autoTrigger, comments []forge.Comment) (bool, error) {
	if conflicts, known := f.s.trials[a.record()]; known {
		return conflicts, nil
	}
	if _, recorded := autoRecorded(comments, f.s.Bot, a); recorded || f.s.heldTold(comments, a) || readParentNote(comments, f.s.Bot, ticket, a.base, a.tip) == parentConflictNote {
		return true, nil
	}
	// The question of `/ai resolve-conflicts` names the head and the tip whose merge conflicted (#786). Once
	// either moved, the question confirms nothing.
	if asked, _, err := f.s.conflictAsked(ctx, ticket, comments); err != nil || asked {
		return asked, err
	}
	if f.copy.open == nil {
		return false, fmt.Errorf("the conflict of pull request #%d is not confirmed: only the reconcile makes a trial merge", a.pull)
	}
	conflicts, err := f.s.trialMerge(ctx, f.copy, a)
	return len(conflicts) > 0, err
}
