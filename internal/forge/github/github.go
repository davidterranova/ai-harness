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

// Client talks to one repository on GitHub, with a fixed token or as a GitHub App (G14).
type Client struct {
	web       string // e.g. https://github.com
	api       string // e.g. https://api.github.com
	token     string // the fixed token; empty when the client acts as app
	app       *app
	appMu     sync.Mutex       // guards app's token and slug
	now       func() time.Time // the clock the App's tokens are checked against; tests replace it
	repo      string           // owner/name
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
// a GitHub Enterprise Server's URL. It acts with cfg.Token, or, without one, as the GitHub App
// cfg.AppID with the private key cfg.AppKey. With both, it acts with the token (an operator's, for
// onboarding) and uses the App to check its installation and name its bot.
func New(cfg forge.Config) (*Client, error) {
	if cfg.URL == "" || !strings.Contains(cfg.Repo, "/") {
		return nil, errors.New("github: URL and owner/repo are required")
	}
	var a *app
	if cfg.AppID != "" || cfg.AppKey != "" {
		id := strings.TrimSpace(cfg.AppID)
		if !validAppID(id) {
			return nil, fmt.Errorf("github: App id %q is neither the App ID (a number, on the App's settings page) nor its Client ID (Iv…)", cfg.AppID)
		}
		key, err := parseKey(cfg.AppKey)
		if err != nil {
			return nil, err
		}
		a = &app{id: id, key: key}
	}
	if cfg.Token == "" && a == nil {
		return nil, errors.New("github: a token, or a GitHub App's id and key, is required")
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
		web: web, api: api, token: cfg.Token, app: a, now: time.Now, repo: cfg.Repo, exclusive: cfg.Exclusive,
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
	// Details are the messages of the answer's "errors" list, which a 422 such as "Validation Failed"
	// carries: what was refused, and why.
	Details []string
}

func (e *APIError) Error() string {
	msg := fmt.Sprintf("github: %s %s: HTTP %d: %s", e.Method, e.Path, e.Status, e.Message)
	if len(e.Details) > 0 {
		msg += " (" + strings.Join(e.Details, "; ") + ")"
	}
	return msg
}

// Unwrap maps a 404 or a 410 (a deleted issue) to forge.ErrNotFound and a 403 to forge.ErrForbidden,
// except the 403 of a rate limit, which passes by itself and is no missing right.
func (e *APIError) Unwrap() error {
	switch {
	case e.Status == http.StatusNotFound, e.Status == http.StatusGone:
		return forge.ErrNotFound
	case e.Status == http.StatusForbidden && !rateLimited(e):
		return forge.ErrForbidden
	}
	return nil
}

// do calls the API as the client acts: with the fixed token, or the App's installation token.
func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	auth, err := c.authorization(ctx)
	if err != nil {
		return err
	}
	return c.call(ctx, auth, method, path, body, out)
}

// call makes one API request with the given Authorization header value, and decodes its JSON answer.
func (c *Client) call(ctx context.Context, auth, method, path string, body, out any) error {
	raw, err := c.raw(ctx, auth, method, path, body)
	if err != nil {
		return err
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("github: %s %s: decode: %w", method, path, err)
		}
	}
	return nil
}

// raw is call that returns the answer's body as it is: the Markdown API answers with HTML.
func (c *Client) raw(ctx context.Context, auth, method, path string, body any) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(raw)
	}
	target := c.api + path
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		target = path // an absolute URL, such as GraphQL's
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return nil, err
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", apiVersion)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("github: %s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, apiError(method, path, resp.StatusCode, raw)
	}
	return raw, nil
}

// apiError is the error of a non-2xx answer, with the message of its JSON body, or the body itself.
func apiError(method, path string, status int, raw []byte) *APIError {
	var msg struct {
		Message string            `json:"message"`
		Errors  []json.RawMessage `json:"errors"`
	}
	_ = json.Unmarshal(raw, &msg)
	if msg.Message == "" {
		msg.Message = strings.TrimSpace(string(raw))
	}
	return &APIError{Method: method, Path: path, Status: status, Message: msg.Message, Details: errorDetails(msg.Errors)}
}

// errorDetails reads the messages of an answer's "errors" list, whose entries are objects with a
// "message" or, at times, plain strings.
func errorDetails(raw []json.RawMessage) []string {
	var out []string
	for _, e := range raw {
		var obj struct {
			Message string `json:"message"`
		}
		var s string
		switch {
		case json.Unmarshal(e, &obj) == nil && obj.Message != "":
			out = append(out, obj.Message)
		case json.Unmarshal(e, &s) == nil && s != "":
			out = append(out, s)
		}
	}
	return out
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

// graphqlURL is the GraphQL endpoint: next to the REST one on github.com, and at /api/graphql, beside
// /api/v3, on an Enterprise Server.
func (c *Client) graphqlURL() string {
	if base, ok := strings.CutSuffix(c.api, "/v3"); ok {
		return base + "/graphql"
	}
	return c.api + "/graphql"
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

// Login returns the login the client acts as: the token's owner, or the App's bot, <slug>[bot]. It
// is read once.
func (c *Client) Login(ctx context.Context) (string, error) {
	c.mu.Lock()
	login := c.login
	c.mu.Unlock()
	if login != "" {
		return login, nil
	}
	var id int64
	if c.token == "" {
		var err error
		if login, id, err = c.appLogin(ctx); err != nil {
			return "", err
		}
	} else {
		var u apiUser
		if err := c.do(ctx, http.MethodGet, "/user", nil, &u); err != nil {
			return "", err
		}
		login, id = u.Login, u.ID
	}
	c.mu.Lock()
	c.login, c.userID = login, id
	c.mu.Unlock()
	return login, nil
}

// GitCredentials are what GitHub takes over HTTPS for a token, the App's installation token
// included: the user x-access-token and the token, renewed when it expires soon.
func (c *Client) GitCredentials(ctx context.Context) (string, string, error) {
	auth, err := c.authorization(ctx)
	if err != nil {
		return "", "", err
	}
	return "x-access-token", strings.TrimPrefix(auth, "Bearer "), nil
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
