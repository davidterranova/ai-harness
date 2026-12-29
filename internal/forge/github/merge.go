package github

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
