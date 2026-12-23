package github

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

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
	Number   int64      `json:"number"`
	NodeID   string     `json:"node_id"`
	Draft    bool       `json:"draft"`
	Title    string     `json:"title"`
	Body     string     `json:"body"`
	HTMLURL  string     `json:"html_url"`
	State    string     `json:"state"`
	MergedAt *time.Time `json:"merged_at"`
	User     apiUser    `json:"user"`
	Head     struct {
		Ref  string   `json:"ref"`
		SHA  string   `json:"sha"`
		Repo *apiRepo `json:"repo"`
	} `json:"head"`
	Base struct {
		Ref  string   `json:"ref"`
		Repo *apiRepo `json:"repo"`
	} `json:"base"`
}

// apiRepo is the repository a pull request's head or base is in; null for a deleted fork.
type apiRepo struct {
	ID       int64  `json:"id"`
	FullName string `json:"full_name"`
}

func (p apiPull) toDomain() forge.PullRequest {
	out := forge.PullRequest{
		Number: p.Number, Title: p.Title, Body: p.Body, URL: p.HTMLURL, Open: p.State == "open",
		Head: p.Head.Ref, Base: p.Base.Ref, Author: p.User.Login, Merged: p.MergedAt != nil,
		Draft: p.Draft,
	}
	switch head := p.Head.Repo; {
	case head == nil:
		out.Fork = true
	case p.Base.Repo == nil || head.ID != p.Base.Repo.ID:
		out.Fork, out.HeadRepo = true, head.FullName
	}
	return out
}

func (c *Client) pulls(ctx context.Context, q url.Values) ([]forge.PullRequest, error) {
	raw, err := pages[apiPull](ctx, c, c.repoPath("/pulls"), q)
	if err != nil {
		return nil, err
	}
	out := make([]forge.PullRequest, 0, len(raw))
	for _, p := range raw {
		out = append(out, p.toDomain())
	}
	return out, nil
}

// FindPullRequest returns the open pull request from a branch of the repository.
func (c *Client) FindPullRequest(ctx context.Context, head string) (forge.PullRequest, error) {
	owner, _, _ := strings.Cut(c.repo, "/")
	found, err := c.pulls(ctx, url.Values{"state": {"open"}, "head": {owner + ":" + head}})
	if err != nil {
		return forge.PullRequest{}, err
	}
	for _, p := range found {
		if p.Head == head && !p.Fork {
			return p, nil
		}
	}
	return forge.PullRequest{}, fmt.Errorf("pull request from %s: %w", head, forge.ErrNotFound)
}

func (c *Client) ListPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	return c.pulls(ctx, url.Values{"state": {"open"}})
}

// ListMergedPullRequests reads the closed pull requests and keeps those that were merged.
func (c *Client) ListMergedPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	closed, err := c.pulls(ctx, url.Values{"state": {"closed"}})
	if err != nil {
		return nil, err
	}
	var out []forge.PullRequest
	for _, p := range closed {
		if p.Merged {
			out = append(out, p)
		}
	}
	return out, nil
}

func (c *Client) CreatePullRequest(ctx context.Context, pr forge.PullRequest) (forge.PullRequest, error) {
	var created apiPull
	in := map[string]any{"title": pr.Title, "head": pr.Head, "base": pr.Base, "body": pr.Body}
	if pr.Draft {
		in["draft"] = true
	}
	if err := c.do(ctx, http.MethodPost, c.repoPath("/pulls"), in, &created); err != nil {
		return forge.PullRequest{}, err
	}
	return created.toDomain(), nil
}

const markReadyMutation = `mutation($id: ID!) { markPullRequestReadyForReview(input: {pullRequestId: $id}) { pullRequest { isDraft } } }`

// MarkPullRequestReady turns a draft pull request into one ready for review. The REST API cannot do
// it, so it goes through GraphQL.
func (c *Client) MarkPullRequestReady(ctx context.Context, number int64) error {
	var cur apiPull
	if err := c.do(ctx, http.MethodGet, c.repoPath("/pulls/%d", number), nil, &cur); err != nil {
		return fmt.Errorf("read pull request #%d: %w", number, err)
	}
	if cur.State != "open" {
		return fmt.Errorf("pull request #%d is not open", number)
	}
	if !cur.Draft {
		return nil
	}
	in := map[string]any{"query": markReadyMutation, "variables": map[string]string{"id": cur.NodeID}}
	var out struct {
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := c.do(ctx, http.MethodPost, c.graphqlURL(), in, &out); err != nil {
		return fmt.Errorf("mark pull request #%d ready: %w", number, err)
	}
	if len(out.Errors) > 0 {
		return fmt.Errorf("mark pull request #%d ready: graphql: %s", number, out.Errors[0].Message)
	}
	return nil
}

// PullRequestMergeState reads mergeable from pulls/{n}. GitHub computes it lazily, in the background
// of this read, and returns null until it has: that reads as unknown.
func (c *Client) PullRequestMergeState(ctx context.Context, number int64) (forge.MergeState, error) {
	var cur struct {
		Mergeable *bool `json:"mergeable"`
	}
	if err := c.do(ctx, http.MethodGet, c.repoPath("/pulls/%d", number), nil, &cur); err != nil {
		return forge.MergeUnknown, fmt.Errorf("read the merge state of pull request #%d: %w", number, err)
	}
	switch {
	case cur.Mergeable == nil:
		return forge.MergeUnknown, nil
	case *cur.Mergeable:
		return forge.MergeClean, nil
	}
	return forge.MergeConflict, nil
}

func (c *Client) EditPullRequestBody(ctx context.Context, number int64, body string) error {
	if err := c.do(ctx, http.MethodPatch, c.repoPath("/pulls/%d", number), map[string]string{"body": body}, nil); err != nil {
		return fmt.Errorf("edit the description of pull request #%d: %w", number, err)
	}
	return nil
}

// apiPullFile is an entry of pulls/{n}/files.
type apiPullFile struct {
	Filename         string `json:"filename"`
	PreviousFilename string `json:"previous_filename"`
}

// ListPullRequestFiles reads every page of pulls/{n}/files. That listing stops at 3000 files, so the
// count is compared with the pull request's changed_files, read first.
func (c *Client) ListPullRequestFiles(ctx context.Context, number int64) (forge.ChangedFiles, error) {
	var pr struct {
		ChangedFiles int `json:"changed_files"`
	}
	if err := c.do(ctx, http.MethodGet, c.repoPath("/pulls/%d", number), nil, &pr); err != nil {
		return forge.ChangedFiles{}, fmt.Errorf("read pull request #%d: %w", number, err)
	}
	raw, err := pages[apiPullFile](ctx, c, c.repoPath("/pulls/%d/files", number), url.Values{})
	if err != nil {
		return forge.ChangedFiles{}, fmt.Errorf("list the files of pull request #%d: %w", number, err)
	}
	out := forge.ChangedFiles{Files: make([]forge.ChangedFile, 0, len(raw)), Complete: len(raw) >= pr.ChangedFiles}
	for _, f := range raw {
		out.Files = append(out.Files, forge.ChangedFile{Path: f.Filename, PreviousPath: f.PreviousFilename})
	}
	return out, nil
}

type apiReview struct {
	ID          int64     `json:"id"`
	User        apiUser   `json:"user"`
	State       string    `json:"state"`
	Body        string    `json:"body"`
	SubmittedAt time.Time `json:"submitted_at"`
	HTMLURL     string    `json:"html_url"`
}

// reviewStates maps GitHub's review states to the port's; a pending review is not submitted.
var reviewStates = map[string]string{
	"COMMENTED":         forge.ReviewComment,
	"CHANGES_REQUESTED": forge.ReviewRequestChanges,
	"APPROVED":          forge.ReviewApproved,
}

// ListReviews returns the submitted reviews of a pull request, oldest first. Pending reviews are not
// submitted and dismissed ones no longer count: both are left out.
func (c *Client) ListReviews(ctx context.Context, number int64) ([]forge.Review, error) {
	raw, err := pages[apiReview](ctx, c, c.repoPath("/pulls/%d/reviews", number), url.Values{})
	if err != nil {
		return nil, err
	}
	out := make([]forge.Review, 0, len(raw))
	for _, r := range raw {
		state, ok := reviewStates[r.State]
		if !ok {
			continue
		}
		out = append(out, forge.Review{ID: r.ID, Author: r.User.Login, State: state, Body: r.Body, SubmittedAt: r.SubmittedAt, URL: r.HTMLURL})
	}
	return out, nil
}

// reviewEvents maps the port's review states to the events GitHub takes when one is submitted.
var reviewEvents = map[string]string{
	forge.ReviewComment:        "COMMENT",
	forge.ReviewRequestChanges: "REQUEST_CHANGES",
	forge.ReviewApproved:       "APPROVE",
}

// CreateReview submits a review. Like Gitea, GitHub refuses changes requested on, or an approval
// of, the token owner's own pull request.
func (c *Client) CreateReview(ctx context.Context, number int64, state, body string) error {
	event, ok := reviewEvents[state]
	if !ok {
		return fmt.Errorf("review state %q: want %s, %s or %s", state, forge.ReviewComment, forge.ReviewRequestChanges, forge.ReviewApproved)
	}
	return c.do(ctx, http.MethodPost, c.repoPath("/pulls/%d/reviews", number), map[string]string{"event": event, "body": body}, nil)
}
