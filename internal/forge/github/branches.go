package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

var _ forge.Branches = (*Client)(nil)

// treeEntry is one path of a tree written on top of a parent's: a file's content, or a nil SHA to
// delete the path.
type treeEntry map[string]any

// BranchHead returns the commit a branch points at, or ErrNotFound.
func (c *Client) BranchHead(ctx context.Context, branch string) (string, error) {
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	if err := c.do(ctx, http.MethodGet, c.repoPath("/git/ref/heads/%s", contentPath(branch)), nil, &ref); err != nil {
		return "", fmt.Errorf("read branch %s: %w", branch, err)
	}
	return ref.Object.SHA, nil
}

// BranchContains compares the branches with branch as the base: ahead_by counts the commits of other
// that branch lacks, so none means branch holds other's tip. One commit per page is enough: only the
// count is read. GitHub takes a commit's hash for other as it takes a branch.
func (c *Client) BranchContains(ctx context.Context, branch, other string) (bool, error) {
	if branch == other {
		if _, err := c.BranchHead(ctx, branch); err != nil {
			return false, err
		}
		return true, nil
	}
	var cmp struct {
		AheadBy int `json:"ahead_by"`
	}
	path := c.repoPath("/compare/%s...%s?per_page=1", contentPath(branch), contentPath(other))
	if err := c.do(ctx, http.MethodGet, path, nil, &cmp); err != nil {
		return false, fmt.Errorf("compare %s with %s: %w", branch, other, err)
	}
	return cmp.AheadBy == 0, nil
}

// commitFilesLimit is the most files GitHub lists for a commit.
const commitFilesLimit = 3000

// Commit reads a commit with the files it changes, page after page. GitHub also takes a branch or a
// tag there, so the hash it answers is compared with the one asked for; it answers an unknown hash
// with a 422.
func (c *Client) Commit(ctx context.Context, sha string) (forge.Commit, error) {
	out := forge.Commit{SHA: sha}
	for page := 1; ; page++ {
		var raw struct {
			SHA     string `json:"sha"`
			Parents []struct {
				SHA string `json:"sha"`
			} `json:"parents"`
			Files []apiPullFile `json:"files"`
		}
		err := c.do(ctx, http.MethodGet, c.repoPath("/commits/%s?per_page=%d&page=%d", url.PathEscape(sha), pageSize, page), nil, &raw)
		var api *APIError
		if errors.As(err, &api) && api.Status == http.StatusUnprocessableEntity {
			return forge.Commit{}, fmt.Errorf("read commit %s: %w: %s", sha, forge.ErrNotFound, api.Message)
		}
		if err != nil {
			return forge.Commit{}, fmt.Errorf("read commit %s: %w", sha, err)
		}
		if raw.SHA != sha {
			return forge.Commit{}, fmt.Errorf("read commit %s: not a full commit hash: %w", sha, forge.ErrNotFound)
		}
		if page == 1 {
			for _, p := range raw.Parents {
				out.Parents = append(out.Parents, p.SHA)
			}
		}
		for _, f := range raw.Files {
			out.Changed.Files = append(out.Changed.Files, forge.ChangedFile{Path: f.Filename, PreviousPath: f.PreviousFilename})
		}
		if len(raw.Files) < pageSize {
			out.Changed.Complete = len(out.Changed.Files) < commitFilesLimit
			return out, nil
		}
	}
}

// writeEntries returns a tree entry for each file that differs from what ref, a branch or a commit, holds.
func (c *Client) writeEntries(ctx context.Context, ref string, files map[string]string) ([]treeEntry, error) {
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var tree []treeEntry
	for _, p := range paths {
		current, _, err := c.FileContent(ctx, ref, p)
		switch {
		case errors.Is(err, forge.ErrNotFound):
		case err != nil:
			return nil, err
		case current == files[p]:
			continue
		}
		tree = append(tree, treeEntry{"path": p, "mode": "100644", "type": "blob", "content": files[p]})
	}
	return tree, nil
}

// removeEntries returns a deleting entry for each of the paths that exist at ref, a branch or a commit.
func (c *Client) removeEntries(ctx context.Context, ref string, paths []string) ([]treeEntry, error) {
	var tree []treeEntry
	for _, p := range paths {
		_, _, err := c.FileContent(ctx, ref, p)
		switch {
		case errors.Is(err, forge.ErrNotFound):
		case err != nil:
			return nil, err
		default:
			tree = append(tree, treeEntry{"path": p, "mode": "100644", "type": "blob", "sha": nil})
		}
	}
	return tree, nil
}

// commitOn writes a commit on top of the parent commit, with the tree entries applied to its tree,
// and returns the new commit's sha. No ref points at it yet.
func (c *Client) commitOn(ctx context.Context, parent, message string, tree []treeEntry) (string, error) {
	var base struct {
		Tree struct {
			SHA string `json:"sha"`
		} `json:"tree"`
	}
	if err := c.do(ctx, http.MethodGet, c.repoPath("/git/commits/%s", parent), nil, &base); err != nil {
		return "", fmt.Errorf("read the commit %s: %w", parent, err)
	}
	var newTree, commit struct {
		SHA string `json:"sha"`
	}
	if err := c.do(ctx, http.MethodPost, c.repoPath("/git/trees"), map[string]any{"base_tree": base.Tree.SHA, "tree": tree}, &newTree); err != nil {
		return "", fmt.Errorf("write the tree: %w", err)
	}
	in := map[string]any{"message": message, "tree": newTree.SHA, "parents": []string{parent}}
	if err := c.do(ctx, http.MethodPost, c.repoPath("/git/commits"), in, &commit); err != nil {
		return "", fmt.Errorf("write the commit: %w", err)
	}
	return commit.SHA, nil
}

// CreateBranch makes a branch from base with one commit. The ref is made last, so a failure on the
// way leaves no branch.
func (c *Client) CreateBranch(ctx context.Context, base, branch, message string, files map[string]string) error {
	if _, err := c.BranchHead(ctx, branch); err == nil {
		return fmt.Errorf("branch %s: %w", branch, forge.ErrExists)
	} else if !errors.Is(err, forge.ErrNotFound) {
		return err
	}
	head, err := c.BranchHead(ctx, base)
	if err != nil {
		return err
	}
	tree, err := c.writeEntries(ctx, base, files)
	if err != nil {
		return err
	}
	if len(tree) == 0 {
		return fmt.Errorf("create branch %s: the files are already on %s", branch, base)
	}
	commit, err := c.commitOn(ctx, head, message, tree)
	if err != nil {
		return err
	}
	err = c.do(ctx, http.MethodPost, c.repoPath("/git/refs"), map[string]string{"ref": "refs/heads/" + branch, "sha": commit}, nil)
	var api *APIError
	if errors.As(err, &api) && api.Status == http.StatusUnprocessableEntity && strings.Contains(api.Message, "already exists") {
		return fmt.Errorf("branch %s: %w", branch, forge.ErrExists)
	}
	if err != nil {
		return fmt.Errorf("create %s: %w", branch, err)
	}
	return nil
}

// CommitToBranch writes and deletes files in one commit on an existing branch, and moves the branch
// to it as a fast-forward; false when nothing differs. GitHub refuses the move when another job
// deleted one of the files since the head was read: what is left to do is then committed again, on the
// new head. The files are looked up again whatever the status of the refusal. Each new try needs one
// more file gone, so the tries end.
func (c *Client) CommitToBranch(ctx context.Context, branch, message string, write map[string]string, remove []string) (bool, error) {
	head, writes, deletes, err := c.commitEntries(ctx, branch, write, remove)
	if err != nil {
		return false, err
	}
	for len(writes)+len(deletes) > 0 {
		commit, err := c.commitOn(ctx, head, message, append(writes, deletes...))
		if err != nil {
			return false, err
		}
		err = c.do(ctx, http.MethodPatch, c.repoPath("/git/refs/heads/%s", contentPath(branch)), map[string]any{"sha": commit, "force": false}, nil)
		if err == nil {
			return true, nil
		}
		refused := fmt.Errorf("move %s to the new commit: %w", branch, err)
		var api *APIError
		if len(deletes) == 0 || !errors.As(err, &api) {
			return false, refused
		}
		before := len(deletes)
		if head, writes, deletes, err = c.commitEntries(ctx, branch, write, remove); err != nil {
			return false, fmt.Errorf("look at %s again after a refused commit (%v): %w", branch, refused, err)
		}
		if len(deletes) >= before {
			return false, refused
		}
	}
	return false, nil
}

// commitEntries returns the head of an existing branch, and the writes and the deletes that are left to
// do on it. The files are read at that head, not on the branch, which may move meanwhile.
func (c *Client) commitEntries(ctx context.Context, branch string, write map[string]string, remove []string) (head string, writes, deletes []treeEntry, err error) {
	if head, err = c.BranchHead(ctx, branch); err != nil {
		return "", nil, nil, err
	}
	if writes, err = c.writeEntries(ctx, head, write); err != nil {
		return "", nil, nil, err
	}
	if deletes, err = c.removeEntries(ctx, head, remove); err != nil {
		return "", nil, nil, err
	}
	return head, writes, deletes, nil
}

// ClosePullRequest closes an open pull request without merging it.
func (c *Client) ClosePullRequest(ctx context.Context, number int64) error {
	var cur apiPull
	if err := c.do(ctx, http.MethodGet, c.repoPath("/pulls/%d", number), nil, &cur); err != nil {
		return fmt.Errorf("read pull request #%d: %w", number, err)
	}
	if cur.State != "open" {
		return nil
	}
	if err := c.do(ctx, http.MethodPatch, c.repoPath("/pulls/%d", number), map[string]string{"state": "closed"}, nil); err != nil {
		return fmt.Errorf("close pull request #%d: %w", number, err)
	}
	return nil
}
