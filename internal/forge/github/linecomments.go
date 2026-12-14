package github

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

var _ forge.LineComments = (*Client)(nil)

// apiLineComment is a pull request review comment. Its id is in a sequence of its own, apart from
// the ids of the conversation's comments.
type apiLineComment struct {
	ID            int64     `json:"id"`
	User          apiUser   `json:"user"`
	Body          string    `json:"body"`
	Path          string    `json:"path"`
	Line          *int      `json:"line"`
	OriginalLine  int       `json:"original_line"`
	StartLine     *int      `json:"start_line"`
	OriginalStart *int      `json:"original_start_line"`
	DiffHunk      string    `json:"diff_hunk"`
	InReplyTo     int64     `json:"in_reply_to_id"`
	SubjectType   string    `json:"subject_type"`
	HTMLURL       string    `json:"html_url"`
	CreatedAt     time.Time `json:"created_at"`
}

// toDomain reads the line as it is now, and as it was when the comment was made when the diff has
// moved on: GitHub reports a null line then, and the comment is outdated.
func (l apiLineComment) toDomain() forge.LineComment {
	out := forge.LineComment{
		ID: l.ID, Author: l.User.Login, Body: l.Body, Path: l.Path, DiffHunk: l.DiffHunk, URL: l.HTMLURL, ThreadID: l.ID, CreatedAt: l.CreatedAt,
	}
	if l.InReplyTo != 0 {
		out.ThreadID = l.InReplyTo
	}
	if l.SubjectType == "file" {
		return out
	}
	start := l.StartLine
	if l.Line != nil {
		out.Line = *l.Line
	} else {
		out.Line, out.Outdated, start = l.OriginalLine, true, l.OriginalStart
	}
	if start != nil && *start != out.Line {
		out.StartLine = *start
	}
	return out
}

// ListLineComments returns the line comments of a pull request, oldest first (by id, as GitHub
// lists them). Those of a review that is still pending are visible to their author only.
func (c *Client) ListLineComments(ctx context.Context, number int64) ([]forge.LineComment, error) {
	raw, err := pages[apiLineComment](ctx, c, c.repoPath("/pulls/%d/comments", number), url.Values{})
	if err != nil {
		return nil, err
	}
	out := make([]forge.LineComment, 0, len(raw))
	for _, l := range raw {
		out = append(out, l.toDomain())
	}
	return out, nil
}

// CanReplyInThread is true: GitHub replies in the thread of a line comment.
func (c *Client) CanReplyInThread() bool { return true }

// ReplyInThread replies to the comment that starts a thread; GitHub does not nest replies.
func (c *Client) ReplyInThread(ctx context.Context, number, threadID int64, body string) (forge.LineComment, error) {
	var l apiLineComment
	if err := c.do(ctx, http.MethodPost, c.repoPath("/pulls/%d/comments/%d/replies", number, threadID), map[string]string{"body": body}, &l); err != nil {
		return forge.LineComment{}, err
	}
	return l.toDomain(), nil
}

func (c *Client) EditLineComment(ctx context.Context, id int64, body string) error {
	return c.do(ctx, http.MethodPatch, c.repoPath("/pulls/comments/%d", id), map[string]string{"body": body}, nil)
}

func (c *Client) DeleteLineComment(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, c.repoPath("/pulls/comments/%d", id), nil, nil)
}
