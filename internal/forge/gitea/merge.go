package gitea

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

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
