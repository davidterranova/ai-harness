package gitea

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
	Title     string `json:"title"`
	Merged    bool   `json:"merged"`
	Mergeable bool   `json:"mergeable"`
	Head      struct {
		SHA string `json:"sha"`
	} `json:"head"`
}

// state is the merge state, as PullRequestMergeState documents it.
func (m apiMergeability) state() forge.MergeState {
	if m.Mergeable {
		return forge.MergeClean
	}
	if _, wip := splitWIP(m.Title); wip {
		return forge.MergeUnknown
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

// MergePullRequest asks for a merge commit at the expected head. It says to keep the head branch:
// without the field, Gitea follows the repository's setting. Gitea answers 405 and 409 for several
// causes at once, so the pull request is read again after a refusal. A work-in-progress pull request
// is never mergeable to Gitea, and so gives ErrMergeNotReady.
func (c *Client) MergePullRequest(ctx context.Context, number int64, head string) error {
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
		Reason: mergeReason(api), Says: mergeCause(api.Message), Merged: cur.Merged, Head: cur.Head.SHA, State: cur.state(),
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
