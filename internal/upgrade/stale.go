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

// proposalCheck is what a run finds about the open pull request of its target release.
type proposalCheck struct {
	// head is the commit of the proposal that was checked.
	head string
	// stale is set when the bot must make the proposal again, which it may.
	stale bool
	// why says what makes it stale, or why it stays as it is; empty when there is nothing to say.
	why string
}

// checkProposal tells whether an open proposal is to be made again from base: its head is still the
// commit the bot made, and either its content is no longer the files the target release renders, or it
// really conflicts with base.
func checkProposal(ctx context.Context, f forge.Admin, pr forge.PullRequest, base string, files map[string]string) (proposalCheck, error) {
	leave := func(format string, args ...any) (proposalCheck, error) {
		return proposalCheck{why: "left alone: " + fmt.Sprintf(format, args...)}, nil
	}
	bot, err := f.Login(ctx)
	if err != nil {
		return proposalCheck{}, fmt.Errorf("read the bot's login: %w", err)
	}
	if !strings.EqualFold(pr.Author, bot) {
		return leave("%s opened it, not the bot", pr.Author)
	}
	if pr.Base != base {
		return leave("it goes into %s, not %s", pr.Base, base)
	}
	head, err := f.BranchHead(ctx, pr.Head)
	if err != nil {
		return proposalCheck{}, fmt.Errorf("read the head of #%d: %w", pr.Number, err)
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
		return proposalCheck{head: head, stale: true, why: "it no longer holds what the release renders for " + strings.Join(outdated, ", ")}, nil
	}

	state, err := f.PullRequestMergeState(ctx, pr.Number)
	if err != nil {
		return proposalCheck{}, err
	}
	switch state {
	case forge.MergeClean:
		return proposalCheck{head: head}, nil
	case forge.MergeUnknown:
		return leave("the platform cannot tell yet whether it merges; the next run looks again")
	}
	conflicts, err := conflictingFiles(ctx, f, commit, base)
	if err != nil {
		return proposalCheck{}, err
	}
	if len(conflicts) == 0 {
		return leave("the platform reports a conflict that no file shows, as while it checks; the next run looks again")
	}
	return proposalCheck{head: head, stale: true, why: fmt.Sprintf("it conflicts with %s in %s", base, strings.Join(conflicts, ", "))}, nil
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
	return true, closeReplaced(ctx, f, pr.Number, fmt.Sprintf("This proposal is out of date: %s. The bot closes it and opens a new one from `%s`. That does not decline the release.", check.why, base))
}

// closeReplaced closes a proposal of the bot's with a comment that says why and holds replacedMarker.
// The comment comes first, so that a run that fails in between never leaves a closed pull request that
// reads as declined; the next run then closes it without a second comment.
func closeReplaced(ctx context.Context, f forge.Admin, number int64, why string) error {
	said, err := replacedByBot(ctx, f, number)
	if err != nil {
		return err
	}
	if !said {
		if _, err := f.Comment(ctx, number, replacedMarker+"\n"+why); err != nil {
			return fmt.Errorf("comment on #%d: %w", number, err)
		}
	}
	if err := f.ClosePullRequest(ctx, number); err != nil {
		return fmt.Errorf("close #%d: %w", number, err)
	}
	return nil
}

// replacedByBot reports whether the bot said on a pull request that it replaces it. The marker counts
// in the bot's own comments only.
func replacedByBot(ctx context.Context, f forge.Admin, number int64) (bool, error) {
	bot, err := f.Login(ctx)
	if err != nil {
		return false, fmt.Errorf("read the bot's login: %w", err)
	}
	comments, err := f.ListComments(ctx, number)
	if err != nil {
		return false, fmt.Errorf("list the comments of #%d: %w", number, err)
	}
	return slices.ContainsFunc(comments, func(c forge.Comment) bool {
		return strings.EqualFold(c.Author, bot) && strings.Contains(c.Body, replacedMarker)
	}), nil
}
