// Package gitea implements tracker.Tracker on the Gitea REST API (28.4 or later, for project boards).
package gitea

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/tracker"
)

var _ tracker.Tracker = (*Client)(nil)

const pageSize = 50

// Client talks to one repository of a Gitea instance.
type Client struct {
	base  string // e.g. https://git.example.com/api/v1
	token string
	repo  string // owner/name
	http  *http.Client
}

// New returns a client for the repository "owner/name" on the Gitea server at serverURL.
func New(serverURL, token, repo string) (*Client, error) {
	if serverURL == "" || token == "" || !strings.Contains(repo, "/") {
		return nil, errors.New("gitea: server URL, token and owner/repo are required")
	}
	return &Client{
		base:  strings.TrimRight(serverURL, "/") + "/api/v1",
		token: token,
		repo:  repo,
		http:  &http.Client{Timeout: 30 * time.Second},
	}, nil
}

// Whoami returns the login of the token's owner.
func (c *Client) Whoami(ctx context.Context) (string, error) {
	var u struct {
		Login string `json:"login"`
	}
	if err := c.do(ctx, http.MethodGet, "/user", nil, &u); err != nil {
		return "", err
	}
	return u.Login, nil
}

// APIError is a non-2xx answer from Gitea.
type APIError struct {
	Method, Path string
	Status       int
	Message      string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("gitea: %s %s: HTTP %d: %s", e.Method, e.Path, e.Status, e.Message)
}

// Unwrap maps a 404 to tracker.ErrNotFound, and a 412 on closing an issue (Gitea's "dependencies
// left") to tracker.ErrBlocked, so callers never see HTTP details.
func (e *APIError) Unwrap() error {
	switch e.Status {
	case http.StatusPreconditionFailed:
		if e.Method == http.MethodPatch {
			return tracker.ErrBlocked
		}
	case http.StatusNotFound:
		return tracker.ErrNotFound
	case http.StatusForbidden:
		return tracker.ErrForbidden
	}
	return nil
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "token "+c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("gitea: %s %s: %w%s", method, path, err, localNetworkHint(req.URL.Hostname(), err))
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var msg struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(raw, &msg)
		if msg.Message == "" {
			msg.Message = strings.TrimSpace(string(raw))
		}
		return &APIError{Method: method, Path: path, Status: resp.StatusCode, Message: msg.Message}
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("gitea: %s %s: decode: %w", method, path, err)
		}
	}
	return nil
}

// localNetworkHint explains a timeout reaching a private address: on macOS, a
// freshly built binary can be blocked by the Local Network privacy check.
func localNetworkHint(host string, err error) string {
	var ne net.Error
	if !errors.As(err, &ne) || !ne.Timeout() {
		return ""
	}
	ip := net.ParseIP(host)
	if ip == nil || (!ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast()) {
		return ""
	}
	return " (timed out reaching a private address; on macOS this can be the Local Network privacy check: see \"Operator commands\" in docs/usage.md)"
}

// pages calls fetch with page numbers until a page comes back short.
func pages[T any](ctx context.Context, c *Client, path string, q url.Values) ([]T, error) {
	var all []T
	for page := 1; ; page++ {
		q.Set("page", strconv.Itoa(page))
		q.Set("limit", strconv.Itoa(pageSize))
		var batch []T
		if err := c.do(ctx, http.MethodGet, path+"?"+q.Encode(), nil, &batch); err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if len(batch) < pageSize {
			return all, nil
		}
	}
}

func (c *Client) repoPath(format string, args ...any) string {
	return "/repos/" + c.repo + fmt.Sprintf(format, args...)
}

// --- issues ---------------------------------------------------------------------------------

type apiLabel struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Color       string `json:"color"`
	Description string `json:"description"`
	Exclusive   bool   `json:"exclusive"`
}

func (l apiLabel) toDomain() tracker.Label {
	return tracker.Label{ID: l.ID, Name: l.Name, Color: l.Color, Description: l.Description, Exclusive: l.Exclusive}
}

type apiIssue struct {
	ID          int64      `json:"id"`
	Number      int64      `json:"number"`
	Title       string     `json:"title"`
	Body        string     `json:"body"`
	State       string     `json:"state"`
	Labels      []apiLabel `json:"labels"`
	PullRequest *struct{}  `json:"pull_request"`
}

func (i apiIssue) toDomain() tracker.Issue {
	out := tracker.Issue{ID: i.ID, Number: i.Number, Title: i.Title, Body: i.Body, Open: i.State == "open", IsPull: i.PullRequest != nil}
	for _, l := range i.Labels {
		out.Labels = append(out.Labels, l.Name)
	}
	return out
}

func (c *Client) GetIssue(ctx context.Context, number int64) (tracker.Issue, error) {
	var i apiIssue
	if err := c.do(ctx, http.MethodGet, c.repoPath("/issues/%d", number), nil, &i); err != nil {
		return tracker.Issue{}, err
	}
	return i.toDomain(), nil
}

func (c *Client) ListIssues(ctx context.Context, f tracker.ListFilter) ([]tracker.Issue, error) {
	q := url.Values{"type": {"issues"}, "state": {"closed"}}
	if f.Open {
		q.Set("state", "open")
	}
	if !f.Since.IsZero() {
		q.Set("since", f.Since.UTC().Format(time.RFC3339))
	}
	raw, err := pages[apiIssue](ctx, c, c.repoPath("/issues"), q)
	if err != nil {
		return nil, err
	}
	out := make([]tracker.Issue, 0, len(raw))
	for _, i := range raw {
		if i.PullRequest == nil {
			out = append(out, i.toDomain())
		}
	}
	return out, nil
}

func (c *Client) CreateIssue(ctx context.Context, title, body string, labelIDs []int64) (tracker.Issue, error) {
	in := struct {
		Title  string  `json:"title"`
		Body   string  `json:"body"`
		Labels []int64 `json:"labels,omitempty"`
	}{Title: title, Body: body, Labels: labelIDs}
	var created apiIssue
	if err := c.do(ctx, http.MethodPost, c.repoPath("/issues"), in, &created); err != nil {
		return tracker.Issue{}, err
	}
	return created.toDomain(), nil
}

func (c *Client) EditIssueBody(ctx context.Context, number int64, body string) error {
	return c.do(ctx, http.MethodPatch, c.repoPath("/issues/%d", number), map[string]string{"body": body}, nil)
}

func (c *Client) CloseIssue(ctx context.Context, number int64) error {
	return c.do(ctx, http.MethodPatch, c.repoPath("/issues/%d", number), map[string]string{"state": "closed"}, nil)
}

// AddBlockedBy posts the dependency; Gitea answers 409 when it already exists, which is a success.
func (c *Client) AddBlockedBy(ctx context.Context, number, blocker int64) error {
	owner, name, _ := strings.Cut(c.repo, "/")
	in := struct {
		Index int64  `json:"index"`
		Owner string `json:"owner"`
		Repo  string `json:"repo"`
	}{Index: blocker, Owner: owner, Repo: name}
	err := c.do(ctx, http.MethodPost, c.repoPath("/issues/%d/dependencies", number), in, nil)
	var api *APIError
	if errors.As(err, &api) && api.Status == http.StatusConflict {
		return nil
	}
	return err
}

func (c *Client) ListBlockedBy(ctx context.Context, number int64) ([]int64, error) {
	raw, err := pages[apiIssue](ctx, c, c.repoPath("/issues/%d/dependencies", number), url.Values{})
	if err != nil {
		return nil, err
	}
	out := make([]int64, 0, len(raw))
	for _, i := range raw {
		out = append(out, i.Number)
	}
	return out, nil
}

func (c *Client) AddIssueLabels(ctx context.Context, number int64, ids []int64) error {
	return c.do(ctx, http.MethodPost, c.repoPath("/issues/%d/labels", number), map[string]any{"labels": ids}, nil)
}

func (c *Client) RemoveIssueLabel(ctx context.Context, number, id int64) error {
	return c.do(ctx, http.MethodDelete, c.repoPath("/issues/%d/labels/%d", number, id), nil, nil)
}

func (c *Client) Comment(ctx context.Context, number int64, body string) (tracker.Comment, error) {
	var cm apiComment
	if err := c.do(ctx, http.MethodPost, c.repoPath("/issues/%d/comments", number), map[string]string{"body": body}, &cm); err != nil {
		return tracker.Comment{}, err
	}
	return tracker.Comment{ID: cm.ID, Author: cm.User.Login, Body: cm.Body}, nil
}

func (c *Client) EditComment(ctx context.Context, id int64, body string) error {
	return c.do(ctx, http.MethodPatch, c.repoPath("/issues/comments/%d", id), map[string]string{"body": body}, nil)
}

func (c *Client) DeleteComment(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, c.repoPath("/issues/comments/%d", id), nil, nil)
}

type apiComment struct {
	ID   int64  `json:"id"`
	Body string `json:"body"`
	User struct {
		Login string `json:"login"`
	} `json:"user"`
}

func (c *Client) ListComments(ctx context.Context, number int64) ([]tracker.Comment, error) {
	raw, err := pages[apiComment](ctx, c, c.repoPath("/issues/%d/comments", number), url.Values{})
	if err != nil {
		return nil, err
	}
	out := make([]tracker.Comment, 0, len(raw))
	for _, cm := range raw {
		out = append(out, tracker.Comment{ID: cm.ID, Author: cm.User.Login, Body: cm.Body})
	}
	return out, nil
}

func (c *Client) Permission(ctx context.Context, user string) (string, error) {
	var p struct {
		Permission string `json:"permission"`
	}
	err := c.do(ctx, http.MethodGet, c.repoPath("/collaborators/%s/permission", url.PathEscape(user)), nil, &p)
	if errors.Is(err, tracker.ErrNotFound) {
		return tracker.PermissionNone, nil
	}
	if err != nil {
		return "", err
	}
	return p.Permission, nil
}

type apiTimelineEvent struct {
	ID        int64     `json:"id"`
	Type      string    `json:"type"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
	Label     *struct {
		Name string `json:"name"`
	} `json:"label"`
	User struct {
		Login string `json:"login"`
	} `json:"user"`
}

func (c *Client) LabelEvents(ctx context.Context, number int64) ([]tracker.LabelEvent, error) {
	raw, err := pages[apiTimelineEvent](ctx, c, c.repoPath("/issues/%d/timeline", number), url.Values{})
	if err != nil {
		return nil, err
	}
	var out []tracker.LabelEvent
	for _, e := range raw {
		if e.Type != "label" || e.Label == nil {
			continue
		}
		// Gitea marks an added label with body "1" and a removed one with an empty body.
		out = append(out, tracker.LabelEvent{ID: e.ID, Label: e.Label.Name, Added: e.Body == "1", Actor: e.User.Login, CreatedAt: e.CreatedAt})
	}
	return out, nil
}

func (c *Client) DefaultBranch(ctx context.Context) (string, error) {
	var r struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := c.do(ctx, http.MethodGet, c.repoPath(""), nil, &r); err != nil {
		return "", err
	}
	return r.DefaultBranch, nil
}

type apiPull struct {
	Number  int64  `json:"number"`
	Title   string `json:"title"`
	Body    string `json:"body"`
	HTMLURL string `json:"html_url"`
	State   string `json:"state"`
	Merged  bool   `json:"merged"`
	Head    struct {
		Ref string `json:"ref"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
	User struct {
		Login string `json:"login"`
	} `json:"user"`
}

func (p apiPull) toDomain() tracker.PullRequest {
	return tracker.PullRequest{Number: p.Number, Title: p.Title, Body: p.Body, URL: p.HTMLURL, Open: p.State == "open",
		Head: p.Head.Ref, Base: p.Base.Ref, Author: p.User.Login, Merged: p.Merged}
}

// ListMergedPullRequests reads the closed pull requests and keeps those that were merged.
func (c *Client) ListMergedPullRequests(ctx context.Context) ([]tracker.PullRequest, error) {
	raw, err := pages[apiPull](ctx, c, c.repoPath("/pulls"), url.Values{"state": {"closed"}})
	if err != nil {
		return nil, err
	}
	var out []tracker.PullRequest
	for _, p := range raw {
		if p.Merged {
			out = append(out, p.toDomain())
		}
	}
	return out, nil
}

func (c *Client) ListPullRequests(ctx context.Context) ([]tracker.PullRequest, error) {
	raw, err := pages[apiPull](ctx, c, c.repoPath("/pulls"), url.Values{"state": {"open"}})
	if err != nil {
		return nil, err
	}
	out := make([]tracker.PullRequest, 0, len(raw))
	for _, p := range raw {
		out = append(out, p.toDomain())
	}
	return out, nil
}

func (c *Client) FindPullRequest(ctx context.Context, head string) (tracker.PullRequest, error) {
	all, err := c.ListPullRequests(ctx)
	if err != nil {
		return tracker.PullRequest{}, err
	}
	for _, p := range all {
		if p.Head == head {
			return p, nil
		}
	}
	return tracker.PullRequest{}, fmt.Errorf("pull request from %s: %w", head, tracker.ErrNotFound)
}

type apiReview struct {
	ID          int64     `json:"id"`
	State       string    `json:"state"`
	Body        string    `json:"body"`
	SubmittedAt time.Time `json:"submitted_at"`
	User        struct {
		Login string `json:"login"`
	} `json:"user"`
}

func (c *Client) ListReviews(ctx context.Context, number int64) ([]tracker.Review, error) {
	raw, err := pages[apiReview](ctx, c, c.repoPath("/pulls/%d/reviews", number), url.Values{})
	if err != nil {
		return nil, err
	}
	out := make([]tracker.Review, 0, len(raw))
	for _, r := range raw {
		if r.State == "PENDING" {
			continue
		}
		out = append(out, tracker.Review{ID: r.ID, Author: r.User.Login, State: r.State, Body: r.Body, SubmittedAt: r.SubmittedAt})
	}
	return out, nil
}

func (c *Client) CreateReview(ctx context.Context, number int64, state, body string) error {
	return c.do(ctx, http.MethodPost, c.repoPath("/pulls/%d/reviews", number), map[string]string{"event": state, "body": body}, nil)
}

func (c *Client) CreatePullRequest(ctx context.Context, pr tracker.PullRequest) (tracker.PullRequest, error) {
	var created apiPull
	body := map[string]string{"head": pr.Head, "base": pr.Base, "title": pr.Title, "body": pr.Body}
	if err := c.do(ctx, http.MethodPost, c.repoPath("/pulls"), body, &created); err != nil {
		return tracker.PullRequest{}, err
	}
	return created.toDomain(), nil
}

// --- labels ---------------------------------------------------------------------------------

func (c *Client) ListLabels(ctx context.Context) ([]tracker.Label, error) {
	raw, err := pages[apiLabel](ctx, c, c.repoPath("/labels"), url.Values{})
	if err != nil {
		return nil, err
	}
	out := make([]tracker.Label, 0, len(raw))
	for _, l := range raw {
		out = append(out, l.toDomain())
	}
	return out, nil
}

func (c *Client) CreateLabel(ctx context.Context, l tracker.Label) (tracker.Label, error) {
	var created apiLabel
	in := apiLabel{Name: l.Name, Color: l.Color, Description: l.Description, Exclusive: l.Exclusive}
	if err := c.do(ctx, http.MethodPost, c.repoPath("/labels"), in, &created); err != nil {
		return tracker.Label{}, err
	}
	return created.toDomain(), nil
}

func (c *Client) SetLabelExclusive(ctx context.Context, id int64, exclusive bool) error {
	return c.do(ctx, http.MethodPatch, c.repoPath("/labels/%d", id), map[string]bool{"exclusive": exclusive}, nil)
}

func (c *Client) SetLabelDescription(ctx context.Context, id int64, description string) error {
	return c.do(ctx, http.MethodPatch, c.repoPath("/labels/%d", id), map[string]string{"description": description}, nil)
}

// --- boards ---------------------------------------------------------------------------------

type apiProject struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

type apiColumn struct {
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	Sorting int    `json:"sorting"`
}

func (c *Client) ListBoards(ctx context.Context) ([]tracker.Board, error) {
	projects, err := pages[apiProject](ctx, c, c.repoPath("/projects"), url.Values{"state": {"open"}})
	if err != nil {
		return nil, err
	}
	out := make([]tracker.Board, 0, len(projects))
	for _, p := range projects {
		cols, err := pages[apiColumn](ctx, c, c.repoPath("/projects/%d/columns", p.ID), url.Values{})
		if err != nil {
			return nil, err
		}
		b := tracker.Board{ID: p.ID, Title: p.Title}
		sort.SliceStable(cols, func(i, j int) bool { return cols[i].Sorting < cols[j].Sorting })
		for _, col := range cols {
			b.Columns = append(b.Columns, tracker.Column{ID: col.ID, Title: col.Title})
		}
		out = append(out, b)
	}
	return out, nil
}

func (c *Client) CreateBoard(ctx context.Context, title string) (tracker.Board, error) {
	var p apiProject
	body := map[string]string{"title": title, "template_type": "none", "card_type": "text_only"}
	if err := c.do(ctx, http.MethodPost, c.repoPath("/projects"), body, &p); err != nil {
		return tracker.Board{}, err
	}
	return tracker.Board{ID: p.ID, Title: p.Title}, nil
}

func (c *Client) CreateColumn(ctx context.Context, boardID int64, title string) (tracker.Column, error) {
	var col apiColumn
	if err := c.do(ctx, http.MethodPost, c.repoPath("/projects/%d/columns", boardID), map[string]string{"title": title}, &col); err != nil {
		return tracker.Column{}, err
	}
	return tracker.Column{ID: col.ID, Title: col.Title}, nil
}

func (c *Client) MoveColumns(ctx context.Context, boardID int64, columnIDs []int64) error {
	return c.do(ctx, http.MethodPost, c.repoPath("/projects/%d/columns/move", boardID), map[string][]int64{"column_ids": columnIDs}, nil)
}

func (c *Client) ColumnIssues(ctx context.Context, boardID, columnID int64) ([]int64, error) {
	raw, err := pages[apiIssue](ctx, c, c.repoPath("/projects/%d/columns/%d/issues", boardID, columnID), url.Values{})
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(raw))
	for _, i := range raw {
		ids = append(ids, i.ID)
	}
	return ids, nil
}

func (c *Client) AddToColumn(ctx context.Context, boardID, columnID, issueID int64) error {
	return c.do(ctx, http.MethodPost, c.repoPath("/projects/%d/columns/%d/issues/%d", boardID, columnID, issueID), nil, nil)
}

func (c *Client) MoveIssue(ctx context.Context, boardID, issueID, columnID int64) error {
	return c.do(ctx, http.MethodPost, c.repoPath("/projects/%d/issues/%d/move", boardID, issueID), map[string]int64{"column_id": columnID}, nil)
}

func (c *Client) RemoveFromColumn(ctx context.Context, boardID, columnID, issueID int64) error {
	return c.do(ctx, http.MethodDelete, c.repoPath("/projects/%d/columns/%d/issues/%d", boardID, columnID, issueID), nil, nil)
}
