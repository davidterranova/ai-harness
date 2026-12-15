package gitea

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

var _ forge.LineComments = (*Client)(nil)

// canReplyInThread is whether the harness answers in a line's thread on Gitea. Gitea's API has no
// call that replies in a thread: ReplyInThread opens a review with one comment on the same file and
// line, which the web interface shows in the same conversation, but that has not been measured on a
// live Gitea (FR-9). Until `make test-forge-it` shows, in the "line comments" check, that it works
// and that the reply can be edited and deleted, the harness answers in the pull request's
// conversation. Then make this true.
const canReplyInThread = false

// apiLineComment is a Gitea pull request review comment. Its id is the one of the issue comment of
// the same line comment, so EditComment and DeleteComment work on it.
type apiLineComment struct {
	ID               int64     `json:"id"`
	Body             string    `json:"body"`
	Path             string    `json:"path"`
	DiffHunk         string    `json:"diff_hunk"`
	Position         int       `json:"position"`
	OriginalPosition int       `json:"original_position"`
	CommitID         string    `json:"commit_id"`
	OriginalCommitID string    `json:"original_commit_id"`
	HTMLURL          string    `json:"html_url"`
	CreatedAt        time.Time `json:"created_at"`
	User             struct {
		Login string `json:"login"`
	} `json:"user"`
}

// abs reads a line number: Gitea gives a comment on the old side of the diff a negative one.
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func (l apiLineComment) toDomain() forge.LineComment {
	line := abs(l.Position)
	if line == 0 {
		line = abs(l.OriginalPosition)
	}
	return forge.LineComment{
		ID: l.ID, Author: l.User.Login, Body: l.Body, Path: l.Path, Line: line, DiffHunk: l.DiffHunk,
		ThreadID: l.ID, URL: l.HTMLURL, CreatedAt: l.CreatedAt,
		Outdated: l.CommitID != "" && l.OriginalCommitID != "" && l.CommitID != l.OriginalCommitID,
	}
}

// reviewComments returns the line comments of one review.
func (c *Client) reviewComments(ctx context.Context, number, review int64) ([]apiLineComment, error) {
	var raw []apiLineComment
	if err := c.do(ctx, http.MethodGet, c.repoPath("/pulls/%d/reviews/%d/comments", number, review), nil, &raw); err != nil {
		return nil, fmt.Errorf("list the comments of review %d of #%d: %w", review, number, err)
	}
	return raw, nil
}

// ListLineComments returns the line comments of the submitted reviews of a pull request, oldest
// first. Gitea lists them per review, and has no thread: comments on the same file and line are one
// conversation in its interface, so the oldest of them starts the thread.
func (c *Client) ListLineComments(ctx context.Context, number int64) ([]forge.LineComment, error) {
	reviews, err := pages[apiReview](ctx, c, c.repoPath("/pulls/%d/reviews", number), url.Values{})
	if err != nil {
		return nil, err
	}
	var out []forge.LineComment
	for _, r := range reviews {
		if r.State == "PENDING" {
			continue
		}
		raw, err := c.reviewComments(ctx, number, r.ID)
		if err != nil {
			return nil, err
		}
		for _, l := range raw {
			out = append(out, l.toDomain())
		}
	}
	slices.SortFunc(out, func(a, b forge.LineComment) int { return cmp.Compare(a.ID, b.ID) })
	type spot struct {
		path string
		line int
	}
	first := map[spot]int64{}
	for i := range out {
		k := spot{out[i].Path, out[i].Line}
		if id, ok := first[k]; ok {
			out[i].ThreadID = id
		} else {
			first[k] = out[i].ID
		}
	}
	return out, nil
}

func (c *Client) CanReplyInThread() bool { return canReplyInThread }

// ReplyInThread comments on the file and line of the comment that starts the thread, in a review of
// its own.
func (c *Client) ReplyInThread(ctx context.Context, number, threadID int64, body string) (forge.LineComment, error) {
	all, err := c.ListLineComments(ctx, number)
	if err != nil {
		return forge.LineComment{}, err
	}
	i := slices.IndexFunc(all, func(l forge.LineComment) bool { return l.ID == threadID })
	if i < 0 {
		return forge.LineComment{}, fmt.Errorf("thread %d of #%d: %w", threadID, number, forge.ErrNotFound)
	}
	return c.createLineComment(ctx, number, all[i].Path, all[i].Line, body)
}

// createLineComment adds a comment on a line of the new side of a pull request's diff, through a
// review that holds only that comment.
func (c *Client) createLineComment(ctx context.Context, number int64, path string, line int, body string) (forge.LineComment, error) {
	in := map[string]any{
		"event":    "COMMENT",
		"comments": []map[string]any{{"path": path, "body": body, "new_position": line}},
	}
	var review apiReview
	if err := c.do(ctx, http.MethodPost, c.repoPath("/pulls/%d/reviews", number), in, &review); err != nil {
		return forge.LineComment{}, fmt.Errorf("comment on %s:%d of #%d: %w", path, line, number, err)
	}
	made, err := c.reviewComments(ctx, number, review.ID)
	if err != nil {
		return forge.LineComment{}, err
	}
	if len(made) != 1 {
		return forge.LineComment{}, fmt.Errorf("comment on %s:%d of #%d: the review holds %d line comments, want 1", path, line, number, len(made))
	}
	all, err := c.ListLineComments(ctx, number)
	if err != nil {
		return forge.LineComment{}, err
	}
	if i := slices.IndexFunc(all, func(l forge.LineComment) bool { return l.ID == made[0].ID }); i >= 0 {
		return all[i], nil
	}
	return made[0].toDomain(), nil
}

// EditLineComment edits the issue comment that a line comment is.
func (c *Client) EditLineComment(ctx context.Context, id int64, body string) error {
	return c.EditComment(ctx, id, body)
}

func (c *Client) DeleteLineComment(ctx context.Context, id int64) error {
	return c.DeleteComment(ctx, id)
}
