package github

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

type apiUser struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
}

type apiIssue struct {
	ID          int64      `json:"id"`
	Number      int64      `json:"number"`
	Title       string     `json:"title"`
	Body        string     `json:"body"`
	State       string     `json:"state"`
	Labels      []apiLabel `json:"labels"`
	PullRequest *struct{}  `json:"pull_request"`
	CreatedAt   time.Time  `json:"created_at"`
	ClosedAt    *time.Time `json:"closed_at"`
	// RepositoryURL is the API address of the issue's repository, ".../repos/owner/name".
	RepositoryURL string `json:"repository_url"`
}

// repo is the repository of the issue as "owner/name", "" when the platform does not name it.
func (i apiIssue) repo() string {
	_, repo, _ := strings.Cut(i.RepositoryURL, "/repos/")
	return repo
}

func (c *Client) issue(i apiIssue) forge.Issue {
	c.mu.Lock()
	c.issueIDs[i.Number] = i.ID
	c.mu.Unlock()
	out := forge.Issue{Number: i.Number, Title: i.Title, Body: i.Body, Open: i.State == "open", IsPull: i.PullRequest != nil, OpenedAt: i.CreatedAt.UTC()}
	if !out.Open && i.ClosedAt != nil { // a reopened issue has no closing date, whatever the platform keeps
		out.ClosedAt = i.ClosedAt.UTC()
	}
	for _, l := range i.Labels {
		out.Labels = append(out.Labels, l.Name)
	}
	return out
}

// issueID returns an issue's id, which the dependency and sub-issue endpoints want.
func (c *Client) issueID(ctx context.Context, number int64) (int64, error) {
	c.mu.Lock()
	id, ok := c.issueIDs[number]
	c.mu.Unlock()
	if ok {
		return id, nil
	}
	if _, err := c.GetIssue(ctx, number); err != nil {
		return 0, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.issueIDs[number], nil
}

func (c *Client) GetIssue(ctx context.Context, number int64) (forge.Issue, error) {
	var i apiIssue
	if err := c.do(ctx, http.MethodGet, c.repoPath("/issues/%d", number), nil, &i); err != nil {
		return forge.Issue{}, err
	}
	return c.issue(i), nil
}

// ListIssues lists issues only: GitHub lists pull requests among issues, and they are dropped.
func (c *Client) ListIssues(ctx context.Context, f forge.ListFilter) ([]forge.Issue, error) {
	q := url.Values{"state": {"closed"}}
	if f.Open {
		q.Set("state", "open")
	}
	if !f.Since.IsZero() {
		q.Set("since", f.Since.UTC().Format(time.RFC3339))
	}
	if f.Label != "" {
		q.Set("labels", f.Label)
	}
	raw, err := pages[apiIssue](ctx, c, c.repoPath("/issues"), q)
	if err != nil {
		return nil, err
	}
	out := make([]forge.Issue, 0, len(raw))
	for _, i := range raw {
		is := c.issue(i)
		if !is.IsPull && (f.Label == "" || is.HasLabel(f.Label)) {
			out = append(out, is)
		}
	}
	return out, nil
}

// CreateIssue opens an issue. Its labels must exist (GitHub would create unknown ones), and of an
// exclusive scope only the last given is kept.
func (c *Client) CreateIssue(ctx context.Context, title, body string, labels []string) (forge.Issue, error) {
	if err := c.requireLabels(ctx, labels); err != nil {
		return forge.Issue{}, err
	}
	in := map[string]any{"title": title, "body": body}
	if set := withLabels(nil, labels, c.exclusive); len(set) > 0 {
		in["labels"] = set
	}
	var created apiIssue
	if err := c.do(ctx, http.MethodPost, c.repoPath("/issues"), in, &created); err != nil {
		return forge.Issue{}, err
	}
	return c.issue(created), nil
}

func (c *Client) EditIssueBody(ctx context.Context, number int64, body string) error {
	return c.do(ctx, http.MethodPatch, c.repoPath("/issues/%d", number), map[string]string{"body": body}, nil)
}

// CloseIssue closes an issue unless an open issue blocks it: GitHub would close it anyway, so the
// adapter checks first and answers ErrBlocked, as Gitea does (Q5).
func (c *Client) CloseIssue(ctx context.Context, number int64) error {
	blockers, err := c.ListBlockedBy(ctx, number)
	if err != nil {
		return err
	}
	for _, b := range blockers {
		open := b.Open
		if b.Local() {
			bi, err := c.GetIssue(ctx, b.Number)
			if errors.Is(err, forge.ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			open = bi.Open
		}
		if open {
			return fmt.Errorf("close #%d: blocked by %s: %w", number, b, forge.ErrBlocked)
		}
	}
	return c.do(ctx, http.MethodPatch, c.repoPath("/issues/%d", number), map[string]string{"state": "closed"}, nil)
}

// AddBlockedBy adds the dependency unless the issue already has it; when the post fails, as when
// another run added it meanwhile, the blockers are read again and its being there is a success.
func (c *Client) AddBlockedBy(ctx context.Context, number, blocker int64) error {
	has := func() (bool, error) {
		blockers, err := c.ListBlockedBy(ctx, number)
		return blockers.HasLocal(blocker), err
	}
	if ok, err := has(); err != nil || ok {
		return err
	}
	id, err := c.issueID(ctx, blocker)
	if err != nil {
		return err
	}
	err = c.do(ctx, http.MethodPost, c.repoPath("/issues/%d/dependencies/blocked_by", number), map[string]int64{"issue_id": id}, nil)
	if err == nil {
		return nil
	}
	if ok, lerr := has(); lerr == nil && ok {
		return nil
	}
	return err
}

// ListBlockedBy returns the issues that block an issue, those of other repositories included.
func (c *Client) ListBlockedBy(ctx context.Context, number int64) (forge.Blockers, error) {
	raw, err := pages[apiIssue](ctx, c, c.repoPath("/issues/%d/dependencies/blocked_by", number), url.Values{})
	if err != nil {
		return nil, err
	}
	out := make(forge.Blockers, 0, len(raw))
	for _, i := range raw {
		b := forge.NewBlocker(c.repo, i.repo(), i.Number, i.State == "open")
		if b.Local() {
			c.issue(i) // keeps its id by its number, which names another issue for one of another repository
		}
		out = append(out, b)
	}
	out.Sort()
	return out, nil
}

// --- parts: sub-issues ------------------------------------------------------------------------

// linkTries is how many times CreatePart tries to link a new part before it gives up.
const linkTries = 3

// CreatePart creates the issue and links it as a sub-issue of parent. A part that cannot be linked
// is closed as not planned, so the next approval does not find it and creates it again cleanly (Q6).
func (c *Client) CreatePart(ctx context.Context, parent int64, title, body string, labels []string) (forge.Issue, error) {
	if _, err := c.issueID(ctx, parent); err != nil {
		return forge.Issue{}, fmt.Errorf("parent #%d: %w", parent, err)
	}
	is, err := c.CreateIssue(ctx, title, body, labels)
	if err != nil {
		return forge.Issue{}, err
	}
	child, err := c.issueID(ctx, is.Number)
	if err != nil {
		return forge.Issue{}, err
	}
	var linkErr error
	for try := range linkTries {
		if try > 0 {
			time.Sleep(time.Duration(try) * c.linkWait)
		}
		linkErr = c.do(ctx, http.MethodPost, c.repoPath("/issues/%d/sub_issues", parent), map[string]int64{"sub_issue_id": child}, nil)
		if linkErr == nil {
			return is, nil
		}
	}
	closeErr := c.do(ctx, http.MethodPatch, c.repoPath("/issues/%d", is.Number), map[string]string{"state": "closed", "state_reason": "not_planned"}, nil)
	if closeErr != nil {
		return forge.Issue{}, fmt.Errorf("link #%d as a part of #%d: %w; and closing it failed, so close it by hand: %w", is.Number, parent, linkErr, closeErr)
	}
	return forge.Issue{}, fmt.Errorf("link #%d as a part of #%d (it was closed as not planned): %w", is.Number, parent, linkErr)
}

// ListParts returns the sub-issues of a ticket, open and closed, by number: the order they were
// created in, whatever order people dragged them into.
func (c *Client) ListParts(ctx context.Context, parent int64) ([]forge.Issue, error) {
	raw, err := pages[apiIssue](ctx, c, c.repoPath("/issues/%d/sub_issues", parent), url.Values{})
	if err != nil {
		return nil, err
	}
	out := make([]forge.Issue, 0, len(raw))
	for _, i := range raw {
		out = append(out, c.issue(i))
	}
	slices.SortFunc(out, func(a, b forge.Issue) int { return cmp.Compare(a.Number, b.Number) })
	return out, nil
}

// PartOf returns the parent of a sub-issue. GitHub answers 404 for an issue without a parent, and
// for one that does not exist: both are ErrNotFound.
func (c *Client) PartOf(ctx context.Context, child int64) (int64, error) {
	var p apiIssue
	if err := c.do(ctx, http.MethodGet, c.repoPath("/issues/%d/parent", child), nil, &p); err != nil {
		return 0, err
	}
	return c.issue(p).Number, nil
}

// --- comments ---------------------------------------------------------------------------------

type apiComment struct {
	ID   int64   `json:"id"`
	Body string  `json:"body"`
	User apiUser `json:"user"`
	// IssueURL is the API link of the issue the comment is on, a pull request's too.
	IssueURL  string    `json:"issue_url"`
	CreatedAt time.Time `json:"created_at"`
}

// toDomain converts a comment on the issue or pull request number.
func (cm apiComment) toDomain(number int64) forge.Comment {
	return forge.Comment{ID: cm.ID, Author: cm.User.Login, Body: cm.Body, Number: number, CreatedAt: cm.CreatedAt.UTC()}
}

// number reads the number of the issue or pull request a comment is on from its issue link, for the
// repository-wide list whose items do not come under an issue.
func (cm apiComment) number() (int64, error) {
	if i := strings.LastIndex(cm.IssueURL, "/"); i >= 0 {
		if n, err := strconv.ParseInt(cm.IssueURL[i+1:], 10, 64); err == nil {
			return n, nil
		}
	}
	return 0, fmt.Errorf("comment %d: no issue number in %q", cm.ID, cm.IssueURL)
}

func (c *Client) Comment(ctx context.Context, number int64, body string) (forge.Comment, error) {
	var cm apiComment
	if err := c.do(ctx, http.MethodPost, c.repoPath("/issues/%d/comments", number), map[string]string{"body": body}, &cm); err != nil {
		return forge.Comment{}, err
	}
	return cm.toDomain(number), nil
}

func (c *Client) EditComment(ctx context.Context, id int64, body string) error {
	return c.do(ctx, http.MethodPatch, c.repoPath("/issues/comments/%d", id), map[string]string{"body": body}, nil)
}

func (c *Client) DeleteComment(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, c.repoPath("/issues/comments/%d", id), nil, nil)
}

func (c *Client) ListComments(ctx context.Context, number int64) ([]forge.Comment, error) {
	raw, err := pages[apiComment](ctx, c, c.repoPath("/issues/%d/comments", number), url.Values{})
	if err != nil {
		return nil, err
	}
	out := make([]forge.Comment, 0, len(raw))
	for _, cm := range raw {
		out = append(out, cm.toDomain(number))
	}
	return out, nil
}

// CommentsSince returns the comments of the repository's issues and pull requests created or
// edited since the given time.
func (c *Client) CommentsSince(ctx context.Context, since time.Time) ([]forge.Comment, error) {
	q := url.Values{"since": {since.UTC().Format(time.RFC3339)}, "sort": {"created"}, "direction": {"asc"}}
	raw, err := pages[apiComment](ctx, c, c.repoPath("/issues/comments"), q)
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
