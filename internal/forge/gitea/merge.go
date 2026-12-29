package gitea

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

// MergeWithCommit asks for a merge commit at the expected head. It says to keep the head branch:
// without the field, Gitea follows the repository's setting. Gitea answers 405 and 409 for several
// causes at once, so the pull request is read again after a refusal. A work-in-progress pull request
// is never mergeable to Gitea, and so gives ErrMergeNotReady.
func (c *Client) MergeWithCommit(ctx context.Context, number int64, head string) error {
	if err := forge.CheckMergeHead(number, head); err != nil {
		return err
	}
	in := map[string]any{"Do": "merge", "head_commit_id": head, "delete_branch_after_merge": false}
	err := c.do(ctx, http.MethodPost, c.repoPath("/pulls/%d/merge", number), in, nil)
	if err == nil {
		return nil
	}
	var api *APIError
	if !errors.As(err, &api) || api.Status < 400 || api.Status >= 500 || api.Status == http.StatusTooManyRequests {
		return fmt.Errorf("merge pull request #%d: %w", number, err)
	}
	cur, readErr := c.mergeability(ctx, number)
	if readErr != nil {
		return fmt.Errorf("merge pull request #%d: %s; then %w", number, api.Message, readErr)
	}
	return forge.MergeAnswer{
		Reason: mergeReason(api), Says: mergeCause(api.Message), Merged: cur.Merged, Head: cur.Head.SHA, State: cur.mergeState(),
	}.Err(number, head)
}

// mergeCause reads the messages of Gitea that name one cause: another head, a base that moved during
// the merge, a conflict check that has not ended.
func mergeCause(msg string) error {
	m := strings.ToLower(msg)
	switch {
	case strings.Contains(m, "head out of date"):
		return forge.ErrHeadMoved
	case strings.Contains(m, "push out of date"), strings.Contains(m, "try again later"):
		return forge.ErrMergeNotReady
	}
	return nil
}

// mergeReason is Gitea's message, or the status when the answer holds none.
func mergeReason(e *APIError) string {
	if e.Message == "" {
		return fmt.Sprintf("HTTP %d", e.Status)
	}
	return e.Message
}

// MergePullRequest merges a pull request at the commit head.
func (c *Client) MergePullRequest(ctx context.Context, number int64, head string) error {
	return forge.MergeAtHead(number, head, func() (forge.PullState, error) {
		var p apiPull
		if err := c.do(ctx, http.MethodGet, c.repoPath("/pulls/%d", number), nil, &p); err != nil {
			return forge.PullState{}, err
		}
		_, draft := splitWIP(p.Title)
		return forge.PullState{Open: p.State == "open", Merged: p.Merged, Draft: draft, Head: p.Head.SHA, Merge: p.mergeState()}, nil
	}, func(method forge.MergeMethod) error {
		body := map[string]any{"Do": string(method), "head_commit_id": head, "force_merge": false}
		return mergeRefusal(c.do(ctx, http.MethodPost, c.repoPath("/pulls/%d/merge", number), body, nil))
	})
}

// mergeRefusal turns Gitea's refusal of a merge into a *forge.MergeRefusal; any other error stays as
// it is. A method the repository does not allow is a 405, and so are a branch protection, a missing
// right, and a conflict check that is running ("Please try again later"). A 409 is a head or a base
// that moved ("head out of date", "merge push out of date"), a conflict found by the merge itself (an
// object with git's output and no message), or a push that a hook refused.
func mergeRefusal(err error) error {
	var api *APIError
	if !errors.As(err, &api) {
		return err
	}
	msg := strings.ToLower(api.Message)
	r := &forge.MergeRefusal{Cause: forge.ErrMergeRefused, Message: api.Message}
	switch api.Status {
	case http.StatusMethodNotAllowed:
		if strings.Contains(msg, "try again later") {
			r.Cause = forge.ErrMergePending
		} else {
			r.TryNext = true
		}
	case http.StatusConflict:
		switch {
		case strings.Contains(msg, "head out of date"):
			r.Cause = forge.ErrHeadMoved
		case strings.Contains(msg, "out of date"), strings.HasPrefix(msg, "{"):
			r.Cause = forge.ErrMergePending
		}
	case http.StatusForbidden, http.StatusUnprocessableEntity, http.StatusLocked: // 423: an archived repository
	default:
		return err
	}
	return r
}
