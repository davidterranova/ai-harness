package dispatch

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// The platform closes a ticket when a pull request that says "Closes #n" merges into the default
// branch. The parts of a split ticket merge into their parent's branch, so nothing closes them: the
// methods below do, through the same path as a close from the platform (the part moves to Done, its
// parent is checked). Both are safe to run again and again.

// AfterMerge closes the part that the pull request with the given number implements, when that pull
// request was merged into a branch other than the default one. When it merged into the parent branch
// of the part's ticket, that branch is then merged into the other parts' branches (MergeParent). A
// pull request that was closed without a merge, one that is not merged yet, or one linked to no part,
// change nothing.
func (p PartsDone) AfterMerge(ctx context.Context, pull int64) error {
	merged, err := p.T.ListMergedPullRequests(ctx)
	if err != nil {
		return fmt.Errorf("list merged pull requests: %w", err)
	}
	trunk, err := p.T.DefaultBranch(ctx)
	if err != nil {
		return fmt.Errorf("default branch: %w", err)
	}
	for _, pr := range merged {
		if pr.Number == pull {
			// The other parts get the merge even when the close failed: they no longer wait for it.
			closeErr := p.closeMerged(ctx, pr, trunk)
			if err := p.mergeAfter(ctx, pr, trunk); err != nil {
				return errors.Join(closeErr, fmt.Errorf("merge the parent branch %s into the other parts: %w", pr.Base, err))
			}
			return closeErr
		}
	}
	return nil
}

// CloseMerged closes every open part whose pull request was merged into a branch other than the
// default one, so a lost pull request event does not leave a part open. A part that fails is logged
// and the others are still checked; the errors are returned together.
func (p PartsDone) CloseMerged(ctx context.Context) error {
	merged, err := p.T.ListMergedPullRequests(ctx)
	if err != nil {
		return fmt.Errorf("list merged pull requests: %w", err)
	}
	trunk, err := p.T.DefaultBranch(ctx)
	if err != nil {
		return fmt.Errorf("default branch: %w", err)
	}
	var errs []error
	for _, pr := range merged {
		if err := p.closeMerged(ctx, pr, trunk); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// closeMerged closes the open part a merged pull request implements, unless it merged into the trunk
// (the platform closes the ticket then) or the issue it is linked to is no open part.
func (p PartsDone) closeMerged(ctx context.Context, pr forge.PullRequest, trunk string) error {
	if !pr.Merged || pr.Base == "" || pr.Base == trunk {
		return nil
	}
	n, ok := LinkedIssue(pr)
	if !ok {
		return nil
	}
	is, err := p.T.GetIssue(ctx, n)
	if errors.Is(err, forge.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", n, err)
	}
	if !is.Open || is.IsPull || is.HasLabel(labelIgnore) {
		return nil
	}
	if _, err := p.T.PartOf(ctx, n); errors.Is(err, forge.ErrNotFound) {
		return nil
	} else if err != nil {
		return fmt.Errorf("parent of #%d: %w", n, err)
	}
	if err := p.closePart(ctx, is, pr); err != nil {
		p.log().Error("part not closed", "issue", n, "pr", pr.Number, "branch", pr.Base, "error", err)
		return err
	}
	return nil
}

// closePart moves a part to its closed state, closes it and checks its parent.
func (p PartsDone) closePart(ctx context.Context, is forge.Issue, pr forge.PullRequest) error {
	n := is.Number
	if w, _, ok := stateOf(p.Catalog, is); ok {
		if done, ok := w.StateByID(w.ClosedState); ok {
			if err := p.setStatus(ctx, n, done.Label); err != nil {
				return fmt.Errorf("move #%d to %s: %w", n, done.Column, err)
			}
		}
	}
	if err := p.T.CloseIssue(ctx, n); errors.Is(err, forge.ErrBlocked) {
		// Each reconcile tries the close again, so the part closes once its last blocker does (FR-10).
		p.log().Warn("part not closed: the tracker refused", "issue", n, "pr", pr.Number, "branch", pr.Base, "error", err)
		return p.sayPartBlocked(ctx, n, pr)
	} else if err != nil {
		return fmt.Errorf("close #%d: %w", n, err)
	}
	p.log().Info("part closed by the merge of its pull request", "issue", n, "pr", pr.Number, "branch", pr.Base)
	if p.Next != nil {
		p.Next.Sync(ctx, p.T, n)
	}
	return p.AfterClose(ctx, n)
}

// sayPartBlocked posts, once, the comment that a merged part is not closed because open issues block
// it, and names them (FR-9).
func (p PartsDone) sayPartBlocked(ctx context.Context, n int64, pr forge.PullRequest) error {
	open, err := nextactions.OpenBlockers(ctx, p.T, n)
	if err != nil {
		return err
	}
	if len(open) == 0 { // the blockers closed in the meantime: the next close goes through
		return nil
	}
	return p.say(ctx, n, partBlockedMarker, func() (string, error) {
		list := make([]string, len(open))
		for i, b := range open {
			list[i] = fmt.Sprintf("#%d", b)
		}
		return fmt.Sprintf("**ai-harness**: the pull request #%d of this part is merged, but the part is not closed: the platform refused, because it is blocked by the open issues %s. It closes once they are closed, at the latest on the next check.",
			pr.Number, strings.Join(list, ", ")), nil
	})
}
