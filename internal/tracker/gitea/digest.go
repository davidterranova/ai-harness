package gitea

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/tracker"
)

// The reporting side of the client, used by the weekly digest.

// CommentsSince returns the comments of every issue and pull request of the repository that were
// created or edited since the given time.
func (c *Client) CommentsSince(ctx context.Context, since time.Time) ([]tracker.Comment, error) {
	raw, err := pages[apiComment](ctx, c, c.repoPath("/issues/comments"), url.Values{"since": {since.UTC().Format(time.RFC3339)}})
	if err != nil {
		return nil, err
	}
	out := make([]tracker.Comment, 0, len(raw))
	for _, cm := range raw {
		out = append(out, tracker.Comment{ID: cm.ID, Author: cm.User.Login, Body: cm.Body})
	}
	return out, nil
}

// CreateIssue opens an issue with the given labels.
func (c *Client) CreateIssue(ctx context.Context, title, body string, labelIDs []int64) (tracker.Issue, error) {
	var out apiIssue
	err := c.do(ctx, http.MethodPost, c.repoPath("/issues"), map[string]any{"title": title, "body": body, "labels": labelIDs}, &out)
	return out.toDomain(), err
}

// CloseIssue closes an issue.
func (c *Client) CloseIssue(ctx context.Context, number int64) error {
	return c.do(ctx, http.MethodPatch, c.repoPath("/issues/%d", number), map[string]string{"state": "closed"}, nil)
}
