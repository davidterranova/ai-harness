package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// mergeability reads what pulls/{n} says about merging the pull request.
func (c *Client) mergeability(ctx context.Context, number int64) (apiPull, error) {
	var cur apiPull
	if err := c.do(ctx, http.MethodGet, c.repoPath("/pulls/%d", number), nil, &cur); err != nil {
		return apiPull{}, fmt.Errorf("read the merge state of pull request #%d: %w", number, err)
	}
	return cur, nil
}

// MergeWithCommit asks for a merge commit at the expected head. The call has no say on the head
// branch: GitHub keeps it unless the repository's own setting deletes the head branches of merged
// pull requests. GitHub answers 405 for several causes at once, so the pull request is read again
// after a refusal.
func (c *Client) MergeWithCommit(ctx context.Context, number int64, head string) error {
	if err := forge.CheckMergeHead(number, head); err != nil {
		return err
	}
	err := c.do(ctx, http.MethodPut, c.repoPath("/pulls/%d/merge", number), map[string]string{"sha": head, "merge_method": "merge"}, nil)
	if err == nil {
		return nil
	}
	var api *APIError
	if !errors.As(err, &api) || api.Status < 400 || api.Status >= 500 || rateLimited(api) {
		return fmt.Errorf("merge pull request #%d: %w", number, err)
	}
	cur, readErr := c.mergeability(ctx, number)
	if readErr != nil {
		return fmt.Errorf("merge pull request #%d: %s; then %w", number, api.Message, readErr)
	}
	return forge.MergeAnswer{
		Reason: mergeReason(api), Says: mergeCause(api.Message), Merged: cur.MergedAt != nil, Head: cur.Head.SHA, State: cur.mergeState(),
	}.Err(number, head)
}

// rateLimited tells a rate limit from a refusal: GitHub answers both with a 403, and names the limit
// in the message only.
func rateLimited(e *APIError) bool {
	return e.Status == http.StatusTooManyRequests ||
		(e.Status == http.StatusForbidden && strings.Contains(strings.ToLower(e.Message), "rate limit"))
}

// mergeCause reads the messages of GitHub that name one cause: "Head branch was modified. Review and
// try the merge again.", the same for the base branch, and "Pull Request is not mergeable", for a
// conflict or a merge state not computed yet, which may be computed by the time of the second read.
// A rule or a missing right that refuses the merge has another message.
func mergeCause(msg string) error {
	m := strings.ToLower(msg)
	switch {
	case strings.Contains(m, "head branch was modified"):
		return forge.ErrHeadMoved
	case strings.Contains(m, "base branch was modified"), strings.Contains(m, "pull request is not mergeable"):
		return forge.ErrMergeNotReady
	}
	return nil
}

// mergeReason is GitHub's message with its details, such as the ruleset's rule that refuses, or the
// status when the answer holds none.
func mergeReason(e *APIError) string {
	reason := strings.Join(append([]string{e.Message}, e.Details...), "; ")
	if reason == "" {
		return fmt.Sprintf("HTTP %d", e.Status)
	}
	return reason
}

// MergePullRequest merges a pull request at the commit head.
func (c *Client) MergePullRequest(ctx context.Context, number int64, head string) error {
	return forge.MergeAtHead(number, head, func() (forge.PullState, error) {
		var p apiPull
		if err := c.do(ctx, http.MethodGet, c.repoPath("/pulls/%d", number), nil, &p); err != nil {
			return forge.PullState{}, err
		}
		return forge.PullState{Open: p.State == "open", Merged: p.MergedAt != nil, Draft: p.Draft, Head: p.Head.SHA, Merge: p.mergeState()}, nil
	}, func(method forge.MergeMethod) error {
		body := map[string]string{"sha": head, "merge_method": string(method)}
		return mergeRefusal(c.do(ctx, http.MethodPut, c.repoPath("/pulls/%d/merge", number), body, nil))
	})
}

// mergeRefusal turns GitHub's refusal of a merge into a *forge.MergeRefusal; any other error stays as
// it is. A method the repository does not allow is a 405, and so are a branch protection or a ruleset,
// and a base that moved during the merge ("Base branch was modified. Review and try the merge
// again."). A 409 is a head that is not the given sha, or another merge that is running.
func mergeRefusal(err error) error {
	var api *APIError
	if !errors.As(err, &api) {
		return err
	}
	msg := strings.Join(append([]string{api.Message}, api.Details...), ": ")
	r := &forge.MergeRefusal{Cause: forge.ErrMergeRefused, Message: msg}
	switch api.Status {
	case http.StatusMethodNotAllowed:
		if strings.Contains(strings.ToLower(msg), "base branch was modified") {
			r.Cause = forge.ErrMergePending
		} else {
			r.TryNext = true
		}
	case http.StatusConflict:
		r.Cause = forge.ErrHeadMoved
		if strings.Contains(strings.ToLower(msg), "already in progress") {
			r.Cause = forge.ErrMergePending
		}
	case http.StatusForbidden, http.StatusUnprocessableEntity:
	default:
		return err
	}
	return r
}
