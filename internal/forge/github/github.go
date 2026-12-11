// Package github implements forge.Forge on the GitHub REST API (github.com, or GitHub Enterprise
// Server at <url>/api/v3). GitHub has no exclusive labels, so the adapter keeps the domain's
// exclusive scopes on every write it makes (Q1); it refuses to close a blocked issue, which GitHub
// allows (Q5); and it links parts as sub-issues (G8, Q6). It has no boards for the harness yet (G7).
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

var _ forge.Forge = (*Client)(nil)

const (
	pageSize   = 100
	apiVersion = "2022-11-28"
)

// Client talks to one repository on GitHub.
type Client struct {
	web       string // e.g. https://github.com
	api       string // e.g. https://api.github.com
	token     string
	repo      string // owner/name
	exclusive []string
	http      *http.Client
	// linkWait is the pause before retrying to link a part; tests set it to zero.
	linkWait time.Duration

	mu       sync.Mutex
	labels   map[string]forge.Label // by name, once listed
	issueIDs map[int64]int64        // issue number -> id, which the dependency and sub-issue endpoints want
	login    string
	userID   int64
}

// New returns a client for the repository cfg.Repo on the GitHub at cfg.URL: https://github.com, or
// a GitHub Enterprise Server's URL.
func New(cfg forge.Config) (*Client, error) {
	if cfg.URL == "" || cfg.Token == "" || !strings.Contains(cfg.Repo, "/") {
		return nil, errors.New("github: URL, token and owner/repo are required")
	}
	web := strings.TrimRight(cfg.URL, "/")
	u, err := url.Parse(web)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("github: URL %q is not one", cfg.URL)
	}
	api := web + "/api/v3"
	if h := strings.ToLower(u.Hostname()); h == "github.com" || h == "www.github.com" {
		web, api = "https://github.com", "https://api.github.com"
	}
	return &Client{
		web: web, api: api, token: cfg.Token, repo: cfg.Repo, exclusive: cfg.Exclusive,
		http:     &http.Client{Timeout: 30 * time.Second},
		linkWait: time.Second,
		issueIDs: map[int64]int64{},
	}, nil
}

// APIError is a non-2xx answer from GitHub.
type APIError struct {
	Method, Path string
	Status       int
	Message      string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("github: %s %s: HTTP %d: %s", e.Method, e.Path, e.Status, e.Message)
}

// Unwrap maps a 404 or a 410 (a deleted issue) to forge.ErrNotFound and a 403 to forge.ErrForbidden.
func (e *APIError) Unwrap() error {
	switch e.Status {
	case http.StatusNotFound, http.StatusGone:
		return forge.ErrNotFound
	case http.StatusForbidden:
		return forge.ErrForbidden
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
	req, err := http.NewRequestWithContext(ctx, method, c.api+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", apiVersion)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("github: %s %s: %w", method, path, err)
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
			return fmt.Errorf("github: %s %s: decode: %w", method, path, err)
		}
	}
	return nil
}

// pages reads a list page after page until a page comes back short.
func pages[T any](ctx context.Context, c *Client, path string, q url.Values) ([]T, error) {
	var all []T
	for page := 1; ; page++ {
		q.Set("page", strconv.Itoa(page))
		q.Set("per_page", strconv.Itoa(pageSize))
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

// --- platform and access ----------------------------------------------------------------------

func (c *Client) Kind() string                 { return forge.KindGitHub }
func (c *Client) Repo() string                 { return c.repo }
func (c *Client) RunURL(runID string) string   { return c.web + "/" + c.repo + "/actions/runs/" + runID }
func (c *Client) CIDir() string                { return ".github" }
func (c *Client) Boards() (forge.Boards, bool) { return nil, false }

// CommitEmail is GitHub's no-reply address. For the token's owner, once Login has run, it is the
// id+login form that links commits to the account whatever its age.
func (c *Client) CommitEmail(login string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.userID != 0 && strings.EqualFold(login, c.login) {
		return fmt.Sprintf("%d+%s@users.noreply.github.com", c.userID, login)
	}
	return login + "@users.noreply.github.com"
}

// Login returns the login of the token's owner.
func (c *Client) Login(ctx context.Context) (string, error) {
	var u struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	}
	if err := c.do(ctx, http.MethodGet, "/user", nil, &u); err != nil {
		return "", err
	}
	c.mu.Lock()
	c.login, c.userID = u.Login, u.ID
	c.mu.Unlock()
	return u.Login, nil
}

// Permission is the user's permission on the repository: admin, write, read or none (GitHub folds
// maintain into write and triage into read).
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
