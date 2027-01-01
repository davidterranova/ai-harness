// Package gitea implements forge.Forge and forge.Admin on the Gitea REST API (28.4 or later, for project boards).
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
	"sync"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

var _ forge.Forge = (*Client)(nil)

const pageSize = 50

// Client talks to one repository of a Gitea instance.
type Client struct {
	web       string // e.g. https://git.example.com
	base      string // e.g. https://git.example.com/api/v1
	token     string
	repo      string   // owner/name
	exclusive []string // the label scopes the domain wants exclusive
	http      *http.Client

	// The port speaks in label names and issue numbers; Gitea's API wants label ids, and its board
	// endpoints want the issue's global id. Both are looked up once and kept for the client's life.
	mu       sync.Mutex
	labelIDs map[string]int64 // label name -> id
	issueIDs map[int64]int64  // issue number -> global id
	login    string           // the token's owner, once Login has run
}

// New returns a client for the repository cfg.Repo ("owner/name") on the Gitea server at cfg.URL.
// Labels in cfg.Exclusive's scopes are made exclusive (Gitea's own feature) when they are ensured.
func New(cfg forge.Config) (*Client, error) {
	if cfg.URL == "" || cfg.Token == "" || !strings.Contains(cfg.Repo, "/") {
		return nil, errors.New("gitea: server URL, token and owner/repo are required")
	}
	web := strings.TrimRight(cfg.URL, "/")
	return &Client{
		web:       web,
		base:      web + "/api/v1",
		token:     cfg.Token,
		repo:      cfg.Repo,
		exclusive: cfg.Exclusive,
		http:      &http.Client{Timeout: 30 * time.Second},
		labelIDs:  map[string]int64{},
		issueIDs:  map[int64]int64{},
	}, nil
}

// Kind is Gitea.
func (c *Client) Kind() string { return forge.KindGitea }

// Repo is owner/name.
func (c *Client) Repo() string { return c.repo }

// RunURL links an Actions run in Gitea's web interface.
func (c *Client) RunURL(runID string) string { return c.web + "/" + c.repo + "/actions/runs/" + runID }

// CommitEmail is the bot's no-reply address on the instance's host.
func (c *Client) CommitEmail(login string) string {
	host := "localhost"
	if u, err := url.Parse(c.web); err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	return login + "@noreply." + host
}

// CIDir is where Gitea Actions reads workflows and issue templates.
func (c *Client) CIDir() string { return ".gitea" }

// GitCredentials are the token's owner and the token: Gitea takes them as HTTP basic auth.
func (c *Client) GitCredentials(ctx context.Context) (string, string, error) {
	login, err := c.Login(ctx)
	if err != nil {
		return "", "", err
	}
	return login, c.token, nil
}

// Login returns the login of the token's owner, read once.
func (c *Client) Login(ctx context.Context) (string, error) {
	c.mu.Lock()
	login := c.login
	c.mu.Unlock()
	if login != "" {
		return login, nil
	}
	var u struct {
		Login string `json:"login"`
	}
	if err := c.do(ctx, http.MethodGet, "/user", nil, &u); err != nil {
		return "", err
	}
	c.mu.Lock()
	c.login = u.Login
	c.mu.Unlock()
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

// Unwrap maps a 404 to forge.ErrNotFound, and a 412 on closing an issue (Gitea's "dependencies
// left") to forge.ErrBlocked, so callers never see HTTP details.
func (e *APIError) Unwrap() error {
	switch e.Status {
	case http.StatusPreconditionFailed:
		if e.Method == http.MethodPatch {
			return forge.ErrBlocked
		}
	case http.StatusNotFound:
		return forge.ErrNotFound
	case http.StatusForbidden:
		return forge.ErrForbidden
	}
	return nil
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	_, err := c.doHeader(ctx, method, path, body, out)
	return err
}

// doHeader is do that also returns the response's header, for the calls that read one.
func (c *Client) doHeader(ctx context.Context, method, path string, body, out any) (http.Header, error) {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "token "+c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("gitea: %s %s: %w%s", method, path, err, localNetworkHint(req.URL.Hostname(), err))
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, apiError(method, path, resp.StatusCode, raw)
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return nil, fmt.Errorf("gitea: %s %s: decode: %w", method, path, err)
		}
	}
	return resp.Header, nil
}

// apiError is the error of a non-2xx answer, with the message of its JSON body, or the body itself.
func apiError(method, path string, status int, raw []byte) *APIError {
	var msg struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &msg)
	if msg.Message == "" {
		msg.Message = strings.TrimSpace(string(raw))
	}
	return &APIError{Method: method, Path: path, Status: status, Message: msg.Message}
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

func (l apiLabel) toDomain() forge.Label {
	return forge.Label{Name: l.Name, Color: l.Color, Description: l.Description, Exclusive: l.Exclusive}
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
	Repository  struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
}

func (i apiIssue) toDomain() forge.Issue {
	out := forge.Issue{Number: i.Number, Title: i.Title, Body: i.Body, Open: i.State == "open", IsPull: i.PullRequest != nil, OpenedAt: i.CreatedAt.UTC()}
	if !out.Open && i.ClosedAt != nil { // a reopened issue has no closing date, whatever the platform keeps
		out.ClosedAt = i.ClosedAt.UTC()
	}
	for _, l := range i.Labels {
		out.Labels = append(out.Labels, l.Name)
	}
	return out
}

func (c *Client) GetIssue(ctx context.Context, number int64) (forge.Issue, error) {
	var i apiIssue
	if err := c.do(ctx, http.MethodGet, c.repoPath("/issues/%d", number), nil, &i); err != nil {
		return forge.Issue{}, err
	}
	c.rememberIssue(i)
	return i.toDomain(), nil
}

func (c *Client) rememberIssue(i apiIssue) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.issueIDs[i.Number] = i.ID
}

// issueID returns the global id of an issue, which Gitea's board endpoints want.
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

func (c *Client) ListIssues(ctx context.Context, f forge.ListFilter) ([]forge.Issue, error) {
	q := url.Values{"type": {"issues"}, "state": {"closed"}}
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
		c.rememberIssue(i)
		if i.PullRequest != nil {
			continue
		}
		// Gitea discards a label it does not know and then filters nothing: keep the filter's word.
		if is := i.toDomain(); f.Label == "" || is.HasLabel(f.Label) {
			out = append(out, is)
		}
	}
	return out, nil
}

func (c *Client) CreateIssue(ctx context.Context, title, body string, labels []string) (forge.Issue, error) {
	labelIDs, err := c.labelIDsOf(ctx, labels)
	if err != nil {
		return forge.Issue{}, err
	}
	in := struct {
		Title  string  `json:"title"`
		Body   string  `json:"body"`
		Labels []int64 `json:"labels,omitempty"`
	}{Title: title, Body: body, Labels: labelIDs}
	var created apiIssue
	if err := c.do(ctx, http.MethodPost, c.repoPath("/issues"), in, &created); err != nil {
		return forge.Issue{}, err
	}
	c.rememberIssue(created)
	return created.toDomain(), nil
}

func (c *Client) EditIssueBody(ctx context.Context, number int64, body string) error {
	return c.do(ctx, http.MethodPatch, c.repoPath("/issues/%d", number), map[string]string{"body": body}, nil)
}

func (c *Client) CloseIssue(ctx context.Context, number int64) error {
	return c.do(ctx, http.MethodPatch, c.repoPath("/issues/%d", number), map[string]string{"state": "closed"}, nil)
}

// AddBlockedBy adds the dependency unless the issue already has it. Gitea answers a duplicate with
// an error, a 500 on 28.4 and a 409 on some versions, so the blockers are read first; when the post
// still fails, as when another run added the same dependency meanwhile, they are read again and
// the dependency being there is a success.
func (c *Client) AddBlockedBy(ctx context.Context, number, blocker int64) error {
	has := func() (bool, error) {
		blockers, err := c.ListBlockedBy(ctx, number)
		return blockers.HasLocal(blocker), err
	}
	if ok, err := has(); err != nil || ok {
		return err
	}
	owner, name, _ := strings.Cut(c.repo, "/")
	in := struct {
		Index int64  `json:"index"`
		Owner string `json:"owner"`
		Repo  string `json:"repo"`
	}{Index: blocker, Owner: owner, Repo: name}
	err := c.do(ctx, http.MethodPost, c.repoPath("/issues/%d/dependencies", number), in, nil)
	if err == nil {
		return nil
	}
	if ok, lerr := has(); lerr == nil && ok {
		return nil
	}
	return err
}

// ListBlockedBy lists the dependencies. Gitea can hide one that the account may not read: its entry then has
// neither a number nor a repository.
func (c *Client) ListBlockedBy(ctx context.Context, number int64) (forge.Blockers, error) {
	raw, err := pages[apiIssue](ctx, c, c.repoPath("/issues/%d/dependencies", number), url.Values{})
	if err != nil {
		return nil, err
	}
	out := make(forge.Blockers, 0, len(raw))
	for _, i := range raw {
		out = append(out, forge.NewBlocker(c.repo, i.Repository.FullName, i.Number, i.State == "open"))
	}
	out.Sort()
	return out, nil
}

// AddIssueLabels adds the labels to the issue. Gitea sometimes answers the post with a 500 after it
// has stored the labels (seen when an exclusive scope swaps the old label out), so when the post
// fails the issue is read again and every label being there is a success.
func (c *Client) AddIssueLabels(ctx context.Context, number int64, labels []string) error {
	ids, err := c.labelIDsOf(ctx, labels)
	if err != nil {
		return err
	}
	err = c.do(ctx, http.MethodPost, c.repoPath("/issues/%d/labels", number), map[string]any{"labels": ids}, nil)
	if err == nil {
		return nil
	}
	if is, gerr := c.GetIssue(ctx, number); gerr == nil && hasAllLabels(is, labels) {
		return nil
	}
	return err
}

func hasAllLabels(is forge.Issue, labels []string) bool {
	for _, l := range labels {
		if !is.HasLabel(l) {
			return false
		}
	}
	return true
}

func (c *Client) RemoveIssueLabel(ctx context.Context, number int64, label string) error {
	ids, err := c.labelIDsOf(ctx, []string{label})
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodDelete, c.repoPath("/issues/%d/labels/%d", number, ids[0]), nil, nil)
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

type apiComment struct {
	ID   int64  `json:"id"`
	Body string `json:"body"`
	User struct {
		Login string `json:"login"`
	} `json:"user"`
	// Gitea fills IssueURL for a comment on an issue and PullURL for one on a pull request.
	IssueURL  string    `json:"issue_url"`
	PullURL   string    `json:"pull_request_url"`
	CreatedAt time.Time `json:"created_at"`
}

// toDomain converts a comment on the issue or pull request number.
func (cm apiComment) toDomain(number int64) forge.Comment {
	return forge.Comment{ID: cm.ID, Author: cm.User.Login, Body: cm.Body, Number: number, CreatedAt: cm.CreatedAt.UTC()}
}

// number reads the number of the issue or pull request a comment is on from its API links, for the
// repository-wide list whose items do not come under an issue.
func (cm apiComment) number() (int64, error) {
	for _, link := range []string{cm.IssueURL, cm.PullURL} {
		if i := strings.LastIndex(link, "/"); i >= 0 {
			if n, err := strconv.ParseInt(link[i+1:], 10, 64); err == nil {
				return n, nil
			}
		}
	}
	return 0, fmt.Errorf("comment %d: no issue or pull request number in %q or %q", cm.ID, cm.IssueURL, cm.PullURL)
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

func (c *Client) Permission(ctx context.Context, user string) (string, error) {
	var p struct {
		Permission string `json:"permission"`
	}
	err := c.do(ctx, http.MethodGet, c.repoPath("/collaborators/%s/permission", url.PathEscape(user)), nil, &p)
	if errors.Is(err, forge.ErrNotFound) {
		return forge.PermissionNone, nil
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

func (c *Client) LabelEvents(ctx context.Context, number int64) ([]forge.LabelEvent, error) {
	raw, err := pages[apiTimelineEvent](ctx, c, c.repoPath("/issues/%d/timeline", number), url.Values{})
	if err != nil {
		return nil, err
	}
	var out []forge.LabelEvent
	for _, e := range raw {
		if e.Type != "label" || e.Label == nil {
			continue
		}
		// Gitea marks an added label with body "1" and a removed one with an empty body.
		out = append(out, forge.LabelEvent{ID: e.ID, Label: e.Label.Name, Added: e.Body == "1", Actor: e.User.Login, CreatedAt: e.CreatedAt})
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
	// MergeCommitSHA is null until the pull request is merged.
	MergeCommitSHA string `json:"merge_commit_sha"`
	// Mergeable is read from a single pull request only, never from a list.
	Mergeable bool `json:"mergeable"`
	Head      struct {
		Label  string       `json:"label"`
		Ref    string       `json:"ref"`
		SHA    string       `json:"sha"`
		RepoID int64        `json:"repo_id"`
		Repo   *apiPullRepo `json:"repo"`
	} `json:"head"`
	Base struct {
		Ref    string `json:"ref"`
		RepoID int64  `json:"repo_id"`
	} `json:"base"`
	User struct {
		Login string `json:"login"`
	} `json:"user"`
}

// apiPullRepo is the repository a pull request's head is in; null for a deleted fork.
type apiPullRepo struct {
	FullName string `json:"full_name"`
}

// fork tells whether the head is in another repository than the base, or in one Gitea no longer
// returns, and names it when it can.
func (p apiPull) fork() (bool, string) {
	switch {
	case p.Head.Repo == nil:
		return true, ""
	case p.Head.RepoID != p.Base.RepoID:
		return true, p.Head.Repo.FullName
	}
	return false, ""
}

// headBranch is the name of the head branch. Once that branch is deleted, Gitea gives the pull
// request's own ref (refs/pull/<n>/head) as the head's ref, and the name only as its label.
func (p apiPull) headBranch() string {
	if p.Head.Label != "" && p.Head.Ref == fmt.Sprintf("refs/pull/%d/head", p.Number) {
		return p.Head.Label
	}
	return p.Head.Ref
}

// Gitea has no draft flag in its API: a pull request is a draft when its title starts with one of
// the work-in-progress prefixes (its default ones). The adapter writes wipPrefix and hides the
// prefix from the domain.
const wipPrefix = "WIP: "

var wipPrefixes = []string{"WIP:", "[WIP]"}

// splitWIP returns the title without its work-in-progress prefix, and whether it had one.
func splitWIP(title string) (string, bool) {
	for _, p := range wipPrefixes {
		if len(title) >= len(p) && strings.EqualFold(title[:len(p)], p) {
			return strings.TrimSpace(title[len(p):]), true
		}
	}
	return title, false
}

func (p apiPull) toDomain() forge.PullRequest {
	title, draft := splitWIP(p.Title)
	fork, headRepo := p.fork()
	out := forge.PullRequest{Number: p.Number, Title: title, Body: p.Body, URL: p.HTMLURL, Open: p.State == "open",
		Head: p.headBranch(), Base: p.Base.Ref, Author: p.User.Login, Merged: p.Merged, Draft: draft,
		Fork: fork, HeadRepo: headRepo}
	if out.Merged {
		out.MergeCommit = p.MergeCommitSHA
	}
	return out
}

// ListMergedPullRequests reads the closed pull requests and keeps those that were merged.
func (c *Client) ListMergedPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	raw, err := pages[apiPull](ctx, c, c.repoPath("/pulls"), url.Values{"state": {"closed"}})
	if err != nil {
		return nil, err
	}
	var out []forge.PullRequest
	for _, p := range raw {
		if p.Merged {
			out = append(out, p.toDomain())
		}
	}
	return out, nil
}

func (c *Client) ListPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	raw, err := pages[apiPull](ctx, c, c.repoPath("/pulls"), url.Values{"state": {"open"}})
	if err != nil {
		return nil, err
	}
	out := make([]forge.PullRequest, 0, len(raw))
	for _, p := range raw {
		out = append(out, p.toDomain())
	}
	return out, nil
}

func (c *Client) FindPullRequest(ctx context.Context, head string) (forge.PullRequest, error) {
	all, err := c.ListPullRequests(ctx)
	if err != nil {
		return forge.PullRequest{}, err
	}
	for _, p := range all {
		if p.Head == head && !p.Fork { // a fork's branch of the same name is not the repository's
			return p, nil
		}
	}
	return forge.PullRequest{}, fmt.Errorf("pull request from %s: %w", head, forge.ErrNotFound)
}

// FindClosedPullRequest reads every closed pull request: Gitea has no filter on the head branch.
func (c *Client) FindClosedPullRequest(ctx context.Context, head string) (forge.PullRequest, error) {
	raw, err := pages[apiPull](ctx, c, c.repoPath("/pulls"), url.Values{"state": {"closed"}})
	if err != nil {
		return forge.PullRequest{}, err
	}
	closed := make([]forge.PullRequest, 0, len(raw))
	for _, p := range raw {
		closed = append(closed, p.toDomain())
	}
	var found *forge.PullRequest
	for _, p := range closed {
		if p.Head == head && !p.Fork && !p.Open && !p.Merged && (found == nil || p.Number > found.Number) {
			found = &p
		}
	}
	if found == nil {
		return forge.PullRequest{}, fmt.Errorf("closed pull request from %s: %w", head, forge.ErrNotFound)
	}
	return *found, nil
}

// apiPullFile is an entry of pulls/{n}/files.
type apiPullFile struct {
	Filename         string `json:"filename"`
	PreviousFilename string `json:"previous_filename"`
}

// ListPullRequestFiles reads every page of pulls/{n}/files. The listing is incomplete when fewer
// files came back than the X-Total-Count header of the first page says; without the header, it is
// taken as complete.
func (c *Client) ListPullRequestFiles(ctx context.Context, number int64) (forge.ChangedFiles, error) {
	path := c.repoPath("/pulls/%d/files", number)
	total := -1
	var raw []apiPullFile
	for page := 1; ; page++ {
		q := url.Values{"page": {strconv.Itoa(page)}, "limit": {strconv.Itoa(pageSize)}}
		var batch []apiPullFile
		h, err := c.doHeader(ctx, http.MethodGet, path+"?"+q.Encode(), nil, &batch)
		if err != nil {
			return forge.ChangedFiles{}, fmt.Errorf("list the files of pull request #%d: %w", number, err)
		}
		if page == 1 {
			if n, err := strconv.Atoi(h.Get("X-Total-Count")); err == nil {
				total = n
			}
		}
		raw = append(raw, batch...)
		if len(batch) < pageSize {
			break
		}
	}
	out := forge.ChangedFiles{Files: make([]forge.ChangedFile, 0, len(raw)), Complete: total < 0 || len(raw) >= total}
	for _, f := range raw {
		out.Files = append(out.Files, forge.ChangedFile{Path: f.Filename, PreviousPath: f.PreviousFilename})
	}
	return out, nil
}

type apiReview struct {
	ID          int64     `json:"id"`
	State       string    `json:"state"`
	Body        string    `json:"body"`
	SubmittedAt time.Time `json:"submitted_at"`
	HTMLURL     string    `json:"html_url"`
	CommitID    string    `json:"commit_id"`
	Dismissed   bool      `json:"dismissed"`
	User        struct {
		Login string `json:"login"`
	} `json:"user"`
}

// ListReviews returns the submitted reviews of a pull request, oldest first. Pending reviews are not
// submitted and dismissed ones, which Gitea lists with their state unchanged, no longer count: both
// are left out.
func (c *Client) ListReviews(ctx context.Context, number int64) ([]forge.Review, error) {
	raw, err := pages[apiReview](ctx, c, c.repoPath("/pulls/%d/reviews", number), url.Values{})
	if err != nil {
		return nil, err
	}
	out := make([]forge.Review, 0, len(raw))
	for _, r := range raw {
		if r.State == "PENDING" || r.Dismissed {
			continue
		}
		out = append(out, forge.Review{ID: r.ID, Author: r.User.Login, State: r.State, Body: r.Body, SubmittedAt: r.SubmittedAt, URL: r.HTMLURL, Commit: r.CommitID})
	}
	return out, nil
}

func (c *Client) CreateReview(ctx context.Context, number int64, state, body string) error {
	return c.do(ctx, http.MethodPost, c.repoPath("/pulls/%d/reviews", number), map[string]string{"event": state, "body": body}, nil)
}

func (c *Client) CreatePullRequest(ctx context.Context, pr forge.PullRequest) (forge.PullRequest, error) {
	var created apiPull
	title := pr.Title
	if pr.Draft {
		title = wipPrefix + title
	}
	body := map[string]string{"head": pr.Head, "base": pr.Base, "title": title, "body": pr.Body}
	if err := c.do(ctx, http.MethodPost, c.repoPath("/pulls"), body, &created); err != nil {
		return forge.PullRequest{}, err
	}
	return created.toDomain(), nil
}

// MarkPullRequestReady removes the work-in-progress prefix from the title of a draft pull request.
func (c *Client) MarkPullRequestReady(ctx context.Context, number int64) error {
	var cur apiPull
	if err := c.do(ctx, http.MethodGet, c.repoPath("/pulls/%d", number), nil, &cur); err != nil {
		return fmt.Errorf("read pull request #%d: %w", number, err)
	}
	if cur.State != "open" {
		return fmt.Errorf("pull request #%d is not open", number)
	}
	title, draft := splitWIP(cur.Title)
	if !draft {
		return nil
	}
	if err := c.do(ctx, http.MethodPatch, c.repoPath("/pulls/%d", number), map[string]string{"title": title}, nil); err != nil {
		return fmt.Errorf("mark pull request #%d ready: %w", number, err)
	}
	return nil
}

// MarkPullRequestDraft adds the work-in-progress prefix to the title of a pull request ready for
// review.
func (c *Client) MarkPullRequestDraft(ctx context.Context, number int64) error {
	var cur apiPull
	if err := c.do(ctx, http.MethodGet, c.repoPath("/pulls/%d", number), nil, &cur); err != nil {
		return fmt.Errorf("read pull request #%d: %w", number, err)
	}
	if cur.State != "open" {
		return fmt.Errorf("pull request #%d is not open", number)
	}
	if _, draft := splitWIP(cur.Title); draft {
		return nil
	}
	if err := c.do(ctx, http.MethodPatch, c.repoPath("/pulls/%d", number), map[string]string{"title": wipPrefix + cur.Title}, nil); err != nil {
		return fmt.Errorf("make pull request #%d a draft: %w", number, err)
	}
	return nil
}

// PullRequestMergeState reads mergeable from pulls/{n}. Gitea reports false for a conflict, a
// conflict check that is running or failed, and a work-in-progress pull request: the last reads as
// a draft, the others as a conflict that the caller confirms with a trial merge.
func (c *Client) PullRequestMergeState(ctx context.Context, number int64) (forge.MergeState, error) {
	cur, err := c.mergeability(ctx, number)
	if err != nil {
		return forge.MergeUnknown, err
	}
	return cur.mergeState(), nil
}

func (p apiPull) mergeState() forge.MergeState {
	if p.Mergeable {
		return forge.MergeClean
	}
	if _, wip := splitWIP(p.Title); wip {
		return forge.MergeDraft
	}
	return forge.MergeConflict
}

func (c *Client) EditPullRequestBody(ctx context.Context, number int64, body string) error {
	if err := c.do(ctx, http.MethodPatch, c.repoPath("/pulls/%d", number), map[string]string{"body": body}, nil); err != nil {
		return fmt.Errorf("edit the description of pull request #%d: %w", number, err)
	}
	return nil
}

// --- labels ---------------------------------------------------------------------------------

func (c *Client) listAPILabels(ctx context.Context) ([]apiLabel, error) {
	raw, err := pages[apiLabel](ctx, c, c.repoPath("/labels"), url.Values{})
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, l := range raw {
		c.labelIDs[l.Name] = l.ID
	}
	return raw, nil
}

func (c *Client) ListLabels(ctx context.Context) ([]forge.Label, error) {
	raw, err := c.listAPILabels(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]forge.Label, 0, len(raw))
	for _, l := range raw {
		out = append(out, l.toDomain())
	}
	return out, nil
}

// labelIDsOf maps label names to Gitea ids, listing the labels again when one is not known yet. A
// label that does not exist is ErrNotFound.
func (c *Client) labelIDsOf(ctx context.Context, names []string) ([]int64, error) {
	lookup := func() ([]int64, string) {
		c.mu.Lock()
		defer c.mu.Unlock()
		ids := make([]int64, 0, len(names))
		for _, n := range names {
			id, ok := c.labelIDs[n]
			if !ok {
				return nil, n
			}
			ids = append(ids, id)
		}
		return ids, ""
	}
	ids, missing := lookup()
	if missing == "" {
		return ids, nil
	}
	if _, err := c.listAPILabels(ctx); err != nil {
		return nil, err
	}
	if ids, missing = lookup(); missing != "" {
		return nil, fmt.Errorf("label %q: %w", missing, forge.ErrNotFound)
	}
	return ids, nil
}

// EnsureLabel creates the label, or patches its description and exclusivity. The colour is only
// set at creation, so a colour changed by hand stays. A label in an exclusive scope is made
// exclusive; one already exclusive is never made otherwise.
func (c *Client) EnsureLabel(ctx context.Context, spec forge.LabelSpec) (forge.Label, error) {
	exclusive := forge.InScopes(c.exclusive, spec.Name)
	raw, err := c.listAPILabels(ctx)
	if err != nil {
		return forge.Label{}, err
	}
	for _, l := range raw {
		if l.Name != spec.Name {
			continue
		}
		patch := map[string]any{}
		if spec.Description != "" && l.Description != spec.Description {
			patch["description"] = spec.Description
		}
		if exclusive && !l.Exclusive {
			patch["exclusive"] = true
		}
		if len(patch) == 0 {
			return l.toDomain(), nil
		}
		var patched apiLabel
		if err := c.do(ctx, http.MethodPatch, c.repoPath("/labels/%d", l.ID), patch, &patched); err != nil {
			return forge.Label{}, err
		}
		return patched.toDomain(), nil
	}
	color := spec.Color
	if color == "" {
		color = "#cccccc" // Gitea requires one
	}
	var created apiLabel
	in := apiLabel{Name: spec.Name, Color: color, Description: spec.Description, Exclusive: exclusive}
	if err := c.do(ctx, http.MethodPost, c.repoPath("/labels"), in, &created); err != nil {
		return forge.Label{}, err
	}
	c.mu.Lock()
	c.labelIDs[created.Name] = created.ID
	c.mu.Unlock()
	return created.toDomain(), nil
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

func (c *Client) ListBoards(ctx context.Context) ([]forge.Board, error) {
	projects, err := pages[apiProject](ctx, c, c.repoPath("/projects"), url.Values{"state": {"open"}})
	if err != nil {
		return nil, err
	}
	out := make([]forge.Board, 0, len(projects))
	for _, p := range projects {
		cols, err := pages[apiColumn](ctx, c, c.repoPath("/projects/%d/columns", p.ID), url.Values{})
		if err != nil {
			return nil, err
		}
		b := forge.Board{ID: idString(p.ID), Title: p.Title}
		sort.SliceStable(cols, func(i, j int) bool { return cols[i].Sorting < cols[j].Sorting })
		for _, col := range cols {
			b.Columns = append(b.Columns, forge.Column{ID: idString(col.ID), Title: col.Title})
		}
		out = append(out, b)
	}
	return out, nil
}

// Boards are Gitea's repository projects (28.4 or later).
func (c *Client) Boards() (forge.Boards, bool) { return c, true }

// Board and column ids are Gitea's numeric ids, as strings in the port.
func idString(id int64) string { return strconv.FormatInt(id, 10) }

func parseID(kind, id string) (int64, error) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s %q: %w", kind, id, forge.ErrNotFound)
	}
	return n, nil
}

// boardPath resolves a board id, and optionally a column id, into the path under /projects.
func (c *Client) boardPath(boardID, columnID string, format string, args ...any) (string, error) {
	b, err := parseID("board", boardID)
	if err != nil {
		return "", err
	}
	path := fmt.Sprintf("/projects/%d", b)
	if columnID != "" {
		col, err := parseID("column", columnID)
		if err != nil {
			return "", err
		}
		path += fmt.Sprintf("/columns/%d", col)
	}
	return c.repoPath("%s", path+fmt.Sprintf(format, args...)), nil
}

func (c *Client) CreateBoard(ctx context.Context, title string) (forge.Board, error) {
	var p apiProject
	body := map[string]string{"title": title, "template_type": "none", "card_type": "text_only"}
	if err := c.do(ctx, http.MethodPost, c.repoPath("/projects"), body, &p); err != nil {
		return forge.Board{}, err
	}
	return forge.Board{ID: idString(p.ID), Title: p.Title}, nil
}

func (c *Client) CreateColumn(ctx context.Context, boardID, title string) (forge.Column, error) {
	path, err := c.boardPath(boardID, "", "/columns")
	if err != nil {
		return forge.Column{}, err
	}
	var col apiColumn
	if err := c.do(ctx, http.MethodPost, path, map[string]string{"title": title}, &col); err != nil {
		return forge.Column{}, err
	}
	return forge.Column{ID: idString(col.ID), Title: col.Title}, nil
}

func (c *Client) MoveColumns(ctx context.Context, boardID string, columnIDs []string) error {
	path, err := c.boardPath(boardID, "", "/columns/move")
	if err != nil {
		return err
	}
	ids := make([]int64, len(columnIDs))
	for i, id := range columnIDs {
		if ids[i], err = parseID("column", id); err != nil {
			return err
		}
	}
	return c.do(ctx, http.MethodPost, path, map[string][]int64{"column_ids": ids}, nil)
}

func (c *Client) ColumnIssues(ctx context.Context, boardID, columnID string) ([]int64, error) {
	path, err := c.boardPath(boardID, columnID, "/issues")
	if err != nil {
		return nil, err
	}
	raw, err := pages[apiIssue](ctx, c, path, url.Values{})
	if err != nil {
		return nil, err
	}
	numbers := make([]int64, 0, len(raw))
	for _, i := range raw {
		c.rememberIssue(i)
		numbers = append(numbers, i.Number)
	}
	return numbers, nil
}

func (c *Client) AddToColumn(ctx context.Context, boardID, columnID string, number int64) error {
	id, err := c.issueID(ctx, number)
	if err != nil {
		return err
	}
	path, err := c.boardPath(boardID, columnID, "/issues/%d", id)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, path, nil, nil)
}

func (c *Client) MoveIssue(ctx context.Context, boardID string, number int64, columnID string) error {
	col, err := parseID("column", columnID)
	if err != nil {
		return err
	}
	id, err := c.issueID(ctx, number)
	if err != nil {
		return err
	}
	path, err := c.boardPath(boardID, "", "/issues/%d/move", id)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, path, map[string]int64{"column_id": col}, nil)
}

func (c *Client) RemoveFromColumn(ctx context.Context, boardID, columnID string, number int64) error {
	id, err := c.issueID(ctx, number)
	if err != nil {
		return err
	}
	path, err := c.boardPath(boardID, columnID, "/issues/%d", id)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodDelete, path, nil, nil)
}
