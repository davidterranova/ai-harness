package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// apiMergeability is what pulls/{n} says about merging the pull request.
type apiMergeability struct {
	Merged    bool  `json:"merged"`
	Mergeable *bool `json:"mergeable"`
	Head      struct {
		SHA string `json:"sha"`
	} `json:"head"`
}

// state is the merge state, as PullRequestMergeState documents it.
func (m apiMergeability) state() forge.MergeState {
	switch {
	case m.Mergeable == nil:
		return forge.MergeUnknown
	case *m.Mergeable:
		return forge.MergeClean
	}
	return forge.MergeConflict
}

func (c *Client) mergeability(ctx context.Context, number int64) (apiMergeability, error) {
	var cur apiMergeability
	if err := c.do(ctx, http.MethodGet, c.repoPath("/pulls/%d", number), nil, &cur); err != nil {
		return apiMergeability{}, fmt.Errorf("read the merge state of pull request #%d: %w", number, err)
	}
	return cur, nil
}

// MergePullRequest asks for a merge commit at the expected head. The call has no say on the head
// branch: GitHub keeps it unless the repository's own setting deletes the head branches of merged
// pull requests. GitHub answers 405 for several causes at once, so the pull request is read again
// after a refusal.
func (c *Client) MergePullRequest(ctx context.Context, number int64, head string) error {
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
		Reason: mergeReason(api), Says: mergeCause(api.Message), Merged: cur.Merged, Head: cur.Head.SHA, State: cur.state(),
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
