package gitea

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// The reporting side of the client, used by the weekly digest.

// CommentsSince returns the comments of every issue and pull request of the repository that were
// created or edited since the given time.
func (c *Client) CommentsSince(ctx context.Context, since time.Time) ([]forge.Comment, error) {
	raw, err := pages[apiComment](ctx, c, c.repoPath("/issues/comments"), url.Values{"since": {since.UTC().Format(time.RFC3339)}})
	if err != nil {
		return nil, err
	}
	out := make([]forge.Comment, 0, len(raw))
	for _, cm := range raw {
		number, err := cm.number()
		if err != nil {
			return nil, fmt.Errorf("comments since %s: %w", since.UTC().Format(time.RFC3339), err)
		}
		out = append(out, cm.toDomain(number))
	}
	return out, nil
}
