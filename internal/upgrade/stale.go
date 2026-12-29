package upgrade

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

// replacedMarker is in the bot's comment on a proposal that the system closes itself: such a closed
// pull request declines nothing.
const replacedMarker = "<!-- ai-harness:upgrade-replaced -->"

// headMarker is in the description of a proposal: the commit the bot made for it. Another head means
// that a person pushed. It protects that work only; it proves nothing about the content.
func headMarker(head string) string {
	return fmt.Sprintf("<!-- ai-harness:upgrade head=%s -->", head)
}

// proposalState is what a run may do with an open proposal.
type proposalState int

const (
	// proposalKept: it is not the bot's own upgrade as the bot made it, so the bot leaves it alone.
	proposalKept proposalState = iota
	// proposalWaits: the platform cannot tell yet whether it merges, or its branch has just moved.
	proposalWaits
	// proposalStale: the bot must make it again.
	proposalStale
	// proposalDraft: its content is what the target release renders, but it is a draft, for which the
	// platform gives no merge state until a person marks it ready.
	proposalDraft
	// proposalCurrent: its head is one commit on the default branch, with exactly what the target
	// release renders, and it merges without a conflict.
	proposalCurrent
)

// proposalCheck is what a run finds about the open pull request of its target release.
type proposalCheck struct {
	// head is the commit of the proposal that was checked.
	head  string
	state proposalState
	// why says what makes it stale, or why it stays as it is; empty when there is nothing to say.
	why string
}

// checkProposal tells what to do with an open proposal. It is to be made again from base when its head
// is still the commit the bot made, and either its content is no longer the files the target release
// renders, or it really conflicts with base.
func checkProposal(ctx context.Context, f forge.Admin, pr forge.PullRequest, base string, files map[string]string) (proposalCheck, error) {
	bot, err := f.Login(ctx)
	if err != nil {
		return proposalCheck{}, fmt.Errorf("read the bot's login: %w", err)
	}
	head, err := f.BranchHead(ctx, pr.Head)
	if err != nil {
		return proposalCheck{}, fmt.Errorf("read the head of #%d: %w", pr.Number, err)
	}
	leave := func(format string, args ...any) (proposalCheck, error) {
		return proposalCheck{head: head, state: proposalKept, why: fmt.Sprintf(format, args...)}, nil
	}
	wait := func(why string) (proposalCheck, error) {
		return proposalCheck{head: head, state: proposalWaits, why: why}, nil
	}
	if !strings.EqualFold(pr.Author, bot) {
		return leave("%s opened it, not the bot", pr.Author)
	}
	if pr.Base != base {
		return leave("it goes into %s, not %s", pr.Base, base)
	}
	if !strings.Contains(pr.Body, headMarker(head)) {
		return leave("its head %s is not the commit the bot recorded", head)
	}
	commit, err := f.Commit(ctx, head)
	if err != nil {
		return proposalCheck{}, fmt.Errorf("read the head of #%d: %w", pr.Number, err)
	}
	if len(commit.Parents) != 1 || !commit.Changed.Complete {
		return leave("its head %s is not a commit the bot makes", head)
	}
	switch held, err := f.BranchContains(ctx, base, commit.Parents[0]); {
	case err != nil:
		return proposalCheck{}, fmt.Errorf("look for the parent of #%d's head on %s: %w", pr.Number, base, err)
	case !held:
		return leave("%s does not hold the parent of its head %s", base, head)
	}

	outdated, err := outdatedFiles(ctx, f, commit, files)
	if err != nil {
		return proposalCheck{}, err
	}
	if len(outdated) > 0 {
		return proposalCheck{head: head, state: proposalStale, why: "it no longer holds what the release renders for " + strings.Join(outdated, ", ")}, nil
	}

	state, err := f.PullRequestMergeState(ctx, pr.Number)
	if err != nil {
		return proposalCheck{}, err
	}
	switch state {
	case forge.MergeClean:
		return proposalCheck{head: head, state: proposalCurrent}, nil
	case forge.MergeDraft:
		return proposalCheck{head: head, state: proposalDraft, why: "it is a draft, and the platform does not tell whether a draft merges"}, nil
	case forge.MergeUnknown:
		return wait("the platform cannot tell yet whether it merges; the next run looks again")
	}
	conflicts, err := conflictingFiles(ctx, f, commit, base)
	if err != nil {
		return proposalCheck{}, err
	}
	if len(conflicts) == 0 {
		return wait("the platform reports a conflict that no file shows, as while it checks; the next run looks again")
	}
	return proposalCheck{head: head, state: proposalStale, why: fmt.Sprintf("it conflicts with %s in %s", base, strings.Join(conflicts, ", "))}, nil
}

// outdatedFiles lists, sorted, where a proposal's commit differs from the files the target release
// renders now: a file with other content, or one the release no longer writes.
func outdatedFiles(ctx context.Context, f forge.Admin, commit forge.Commit, files map[string]string) ([]string, error) {
	out, err := changedFiles(ctx, f, commit.SHA, files)
	if err != nil {
		return nil, err
	}
	for _, p := range commit.Changed.Paths() {
		if _, ok := files[p]; !ok {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out, nil
}

// conflictingFiles lists the files of a proposal's commit that a three-way merge into base, from the
// commit's parent, cannot merge.
func conflictingFiles(ctx context.Context, f forge.Admin, commit forge.Commit, base string) ([]string, error) {
	type version struct {
		content string
		exists  bool
	}
	read := func(ref, path string) (version, error) {
		content, _, err := f.FileContent(ctx, ref, path)
		if errors.Is(err, forge.ErrNotFound) {
			return version{}, nil
		}
		if err != nil {
			return version{}, fmt.Errorf("read %s at %s: %w", path, ref, err)
		}
		return version{content, true}, nil
	}
	var out []string
	for _, p := range commit.Changed.Paths() {
		var v [3]version
		for i, ref := range []string{commit.Parents[0], base, commit.SHA} {
			var err error
			if v[i], err = read(ref, p); err != nil {
				return nil, err
			}
		}
		was, ours, theirs := v[0], v[1], v[2]
		if ours == was || theirs == was || ours == theirs {
			continue // at most one side changed it, or both did the same
		}
		conflict := !ours.exists || !theirs.exists // deleted on one side, changed on the other
		if !conflict {
			var err error
			if conflict, err = gitops.FileConflicts(ctx, was.content, ours.content, theirs.content); err != nil {
				return nil, fmt.Errorf("merge %s: %w", p, err)
			}
		}
		if conflict {
			out = append(out, p)
		}
	}
	return out, nil
}

// withdraw closes a stale proposal, so that a new one can be opened. It reports false, and changes
// nothing, when the branch moved since it was checked: a person has just pushed.
func withdraw(ctx context.Context, f forge.Admin, pr forge.PullRequest, check proposalCheck, base string) (bool, error) {
	head, err := f.BranchHead(ctx, pr.Head)
	if err != nil {
		return false, fmt.Errorf("read the head of #%d: %w", pr.Number, err)
	}
	if head != check.head {
		return false, nil
	}
	return true, closeReplaced(ctx, f, pr, fmt.Sprintf("This proposal is out of date: %s. The bot closes it and opens a new one from `%s`. That does not decline the release.", check.why, base))
}

// closeReplaced closes a proposal of the bot's with a comment that says why and holds replacedMarker.
// The comment comes first, so that a run that fails in between never leaves a closed pull request that
// reads as declined. A proposal that stays open loses the marker again, at once or in the next run.
func closeReplaced(ctx context.Context, f forge.Admin, pr forge.PullRequest, why string) error {
	said, err := replacedByBot(ctx, f, pr.Number)
	if err != nil {
		return err
	}
	if !said {
		if _, err := f.Comment(ctx, pr.Number, replacedMarker+"\n"+why); err != nil {
			return fmt.Errorf("comment on #%d: %w", pr.Number, err)
		}
	}
	if err := f.ClosePullRequest(ctx, pr.Number); err != nil {
		return errors.Join(fmt.Errorf("close #%d: %w", pr.Number, err), retractIfOpen(ctx, f, pr))
	}
	return nil
}

// retractIfOpen retracts the marker of a proposal whose close failed. The platform may have closed it
// all the same, and the marker must then stay.
func retractIfOpen(ctx context.Context, f forge.Admin, pr forge.PullRequest) error {
	open, err := f.FindPullRequest(ctx, pr.Head)
	if errors.Is(err, forge.ErrNotFound) || err == nil && open.Number != pr.Number {
		return nil
	}
	if err != nil {
		return fmt.Errorf("look whether #%d is still open: %w", pr.Number, err)
	}
	_, err = retractReplaced(ctx, f, pr.Number)
	return err
}

// retractReplaced takes replacedMarker out of the bot's comments on a proposal that stays open, so that
// a person who closes it declines the release. It reports whether there was one.
func retractReplaced(ctx context.Context, f forge.Admin, number int64) (bool, error) {
	said, err := replacedComments(ctx, f, number)
	if err != nil {
		return false, err
	}
	for _, c := range said {
		if err := f.EditComment(ctx, c.ID, "The bot was about to replace this pull request, but did not close it. It stays open for now, and closing it declines the release."); err != nil {
			return false, fmt.Errorf("edit the comment on #%d: %w", number, err)
		}
	}
	return len(said) > 0, nil
}

// replacedByBot reports whether the bot said on a pull request that it replaces it.
func replacedByBot(ctx context.Context, f forge.Admin, number int64) (bool, error) {
	said, err := replacedComments(ctx, f, number)
	return len(said) > 0, err
}

// replacedComments returns the comments of a pull request that hold replacedMarker.
func replacedComments(ctx context.Context, f forge.Admin, number int64) ([]forge.Comment, error) {
	comments, err := botComments(ctx, f, number)
	return slices.DeleteFunc(comments, func(c forge.Comment) bool {
		return !strings.Contains(c.Body, replacedMarker)
	}), err
}

// botComments returns the bot's own comments on a pull request, the only ones whose markers count.
func botComments(ctx context.Context, f forge.Admin, number int64) ([]forge.Comment, error) {
	bot, err := f.Login(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the bot's login: %w", err)
	}
	comments, err := f.ListComments(ctx, number)
	if err != nil {
		return nil, fmt.Errorf("list the comments of #%d: %w", number, err)
	}
	return slices.DeleteFunc(comments, func(c forge.Comment) bool {
		return !strings.EqualFold(c.Author, bot)
	}), nil
}

// keepBranch says why the branch of the target release, which has no open pull request, must not be
// deleted: after a closed pull request, its head may be a person's commit (FR-7). It returns "" when
// nothing would be lost: there is no such branch, no pull request from it was closed, or its head is
//   - the commit the bot recorded in the closed pull request, or in a merged one;
//   - a commit base already holds;
//   - one commit on base with only the files the target release renders now, which a run made that then
//     failed to open its pull request.
//
// withdrawn is the pull request this run has just closed, if any.
func keepBranch(ctx context.Context, f forge.Admin, branch, base string, files map[string]string, withdrawn *forge.PullRequest) (string, error) {
	closed := withdrawn
	if closed == nil {
		pr, err := f.FindClosedPullRequest(ctx, branch)
		if errors.Is(err, forge.ErrNotFound) {
			return "", nil
		}
		if err != nil {
			return "", fmt.Errorf("find the closed pull request of %s: %w", branch, err)
		}
		closed = &pr
	}
	head, err := f.BranchHead(ctx, branch)
	if errors.Is(err, forge.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the head of %s: %w", branch, err)
	}
	if strings.Contains(closed.Body, headMarker(head)) {
		return "", nil
	}
	held, err := f.BranchContains(ctx, base, head)
	if err != nil {
		return "", fmt.Errorf("look for the head of %s on %s: %w", branch, base, err)
	}
	if held {
		return "", nil
	}
	rendered, err := isRendered(ctx, f, head, base, files)
	if err != nil || rendered {
		return "", err
	}
	merged, err := f.ListMergedPullRequests(ctx)
	if err != nil {
		return "", fmt.Errorf("list the merged pull requests: %w", err)
	}
	if slices.ContainsFunc(merged, func(pr forge.PullRequest) bool {
		return !pr.Fork && pr.Head == branch && strings.Contains(pr.Body, headMarker(head))
	}) {
		return "", nil
	}
	return fmt.Sprintf("its head %s is not the commit the bot recorded in %s", head, closed.URL), nil
}

// isRendered reports whether a commit is one commit on base that holds what the target release renders
// now and changes nothing else.
func isRendered(ctx context.Context, f forge.Admin, sha, base string, files map[string]string) (bool, error) {
	commit, err := f.Commit(ctx, sha)
	if err != nil {
		return false, fmt.Errorf("read the commit %s: %w", sha, err)
	}
	if len(commit.Parents) != 1 || !commit.Changed.Complete {
		return false, nil
	}
	held, err := f.BranchContains(ctx, base, commit.Parents[0])
	if err != nil {
		return false, fmt.Errorf("look for the parent of %s on %s: %w", sha, base, err)
	}
	if !held {
		return false, nil
	}
	outdated, err := outdatedFiles(ctx, f, commit, files)
	return err == nil && len(outdated) == 0, err
}
