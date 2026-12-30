package digest

import (
	"context"
	"slices"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// Cache is a repository whose repeated reads are made once: the comments, reviews and line comments of
// each issue or pull request, the issues, the open and the merged pull requests, and the comments since
// a given time. One serves a whole collection, both periods of a digest and the dispatch.Service that
// resolves its budgets and signals (NFR-1 of #756). It never keeps an error, so a failed read can be
// tried again. It does not see later writes: what publishes or needs current data uses the repository
// itself. It is not safe for concurrent use.
type Cache struct {
	dispatch.Forge
	issues   map[int64]forge.Issue
	comments map[int64][]forge.Comment
	reviews  map[int64][]forge.Review
	lines    map[int64][]forge.LineComment
	since    map[int64][]forge.Comment // by the start time, in nanoseconds
	open     map[struct{}][]forge.PullRequest
	merged   map[struct{}][]forge.PullRequest
}

// NewCache returns an empty cache of f.
func NewCache(f dispatch.Forge) *Cache {
	return &Cache{
		Forge: f, issues: map[int64]forge.Issue{}, comments: map[int64][]forge.Comment{}, reviews: map[int64][]forge.Review{},
		lines: map[int64][]forge.LineComment{}, since: map[int64][]forge.Comment{},
		open: map[struct{}][]forge.PullRequest{}, merged: map[struct{}][]forge.PullRequest{},
	}
}

// once returns the list kept under key, else the one read gives, which it keeps unless it failed. The
// caller gets a copy: it may sort it or append to it.
func once[K comparable, V any](kept map[K][]V, key K, read func() ([]V, error)) ([]V, error) {
	list, ok := kept[key]
	if !ok {
		var err error
		if list, err = read(); err != nil {
			return nil, err
		}
		kept[key] = list
	}
	return slices.Clone(list), nil
}

func (c *Cache) GetIssue(ctx context.Context, number int64) (forge.Issue, error) {
	if is, ok := c.issues[number]; ok {
		return is, nil
	}
	is, err := c.Forge.GetIssue(ctx, number)
	if err != nil {
		return forge.Issue{}, err
	}
	c.issues[number] = is
	return is, nil
}

func (c *Cache) ListComments(ctx context.Context, number int64) ([]forge.Comment, error) {
	return once(c.comments, number, func() ([]forge.Comment, error) { return c.Forge.ListComments(ctx, number) })
}

func (c *Cache) CommentsSince(ctx context.Context, since time.Time) ([]forge.Comment, error) {
	return once(c.since, since.UnixNano(), func() ([]forge.Comment, error) { return c.Forge.CommentsSince(ctx, since) })
}

func (c *Cache) ListReviews(ctx context.Context, number int64) ([]forge.Review, error) {
	return once(c.reviews, number, func() ([]forge.Review, error) { return c.Forge.ListReviews(ctx, number) })
}

func (c *Cache) ListLineComments(ctx context.Context, number int64) ([]forge.LineComment, error) {
	return once(c.lines, number, func() ([]forge.LineComment, error) { return c.Forge.ListLineComments(ctx, number) })
}

func (c *Cache) ListPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	return once(c.open, struct{}{}, func() ([]forge.PullRequest, error) { return c.Forge.ListPullRequests(ctx) })
}

func (c *Cache) ListMergedPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	return once(c.merged, struct{}{}, func() ([]forge.PullRequest, error) { return c.Forge.ListMergedPullRequests(ctx) })
}
