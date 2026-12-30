package gitea

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

var _ forge.Branches = (*Client)(nil)

// fileOp is one change of Gitea's "modify multiple files" call.
type fileOp struct {
	Operation string `json:"operation"`
	Path      string `json:"path"`
	Content   string `json:"content,omitempty"`
	SHA       string `json:"sha,omitempty"`
}

// writeOps returns the operations that make the files what they are on the branch: a create or an
// update for each file that differs, none for a file that is already as wanted.
func (c *Client) writeOps(ctx context.Context, branch string, files map[string]string) ([]fileOp, error) {
	var ops []fileOp
	for _, path := range sortedKeys(files) {
		current, sha, err := c.FileContent(ctx, branch, path)
		encoded := base64.StdEncoding.EncodeToString([]byte(files[path]))
		switch {
		case errors.Is(err, forge.ErrNotFound):
			ops = append(ops, fileOp{Operation: "create", Path: path, Content: encoded})
		case err != nil:
			return nil, err
		case current != files[path]:
			ops = append(ops, fileOp{Operation: "update", Path: path, SHA: sha, Content: encoded})
		}
	}
	return ops, nil
}

// removeOps returns a delete for each of the paths that exist on the branch.
func (c *Client) removeOps(ctx context.Context, branch string, paths []string) ([]fileOp, error) {
	var ops []fileOp
	for _, path := range paths {
		_, sha, err := c.FileContent(ctx, branch, path)
		switch {
		case errors.Is(err, forge.ErrNotFound):
		case err != nil:
			return nil, err
		default:
			ops = append(ops, fileOp{Operation: "delete", Path: path, SHA: sha})
		}
	}
	return ops, nil
}

// BranchHead returns the commit a branch points at, or forge.ErrNotFound.
func (c *Client) BranchHead(ctx context.Context, branch string) (string, error) {
	var b struct {
		Commit struct {
			ID string `json:"id"`
		} `json:"commit"`
	}
	if err := c.do(ctx, http.MethodGet, c.repoPath("/branches/%s", escapePath(branch)), nil, &b); err != nil {
		return "", fmt.Errorf("read branch %s: %w", branch, err)
	}
	return b.Commit.ID, nil
}

// BranchContains compares the branches with branch as the base: the commits Gitea counts are those of
// other that branch lacks, so none means branch holds other's tip. The commits' files and signatures
// are not asked for. Gitea takes a commit's hash for other as it takes a branch.
func (c *Client) BranchContains(ctx context.Context, branch, other string) (bool, error) {
	if branch == other {
		if _, err := c.BranchHead(ctx, branch); err != nil {
			return false, err
		}
		return true, nil
	}
	var cmp struct {
		TotalCommits int `json:"total_commits"`
	}
	path := c.repoPath("/compare/%s...%s?files=false&verification=false", escapePath(branch), escapePath(other))
	if err := c.do(ctx, http.MethodGet, path, nil, &cmp); err != nil {
		return false, fmt.Errorf("compare %s with %s: %w", branch, other, err)
	}
	return cmp.TotalCommits == 0, nil
}

// Commit reads a commit with the files it changes. Gitea also takes a branch or a tag there, so the
// hash it answers is compared with the one asked for.
func (c *Client) Commit(ctx context.Context, sha string) (forge.Commit, error) {
	var raw struct {
		SHA     string `json:"sha"`
		Parents []struct {
			SHA string `json:"sha"`
		} `json:"parents"`
		Files []struct {
			Filename string `json:"filename"`
		} `json:"files"`
	}
	path := c.repoPath("/git/commits/%s?stat=false&verification=false&files=true", url.PathEscape(sha))
	if err := c.do(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return forge.Commit{}, fmt.Errorf("read commit %s: %w", sha, err)
	}
	if raw.SHA != sha {
		return forge.Commit{}, fmt.Errorf("read commit %s: not a full commit hash: %w", sha, forge.ErrNotFound)
	}
	out := forge.Commit{SHA: raw.SHA, Changed: forge.ChangedFiles{Complete: true}}
	for _, p := range raw.Parents {
		out.Parents = append(out.Parents, p.SHA)
	}
	for _, f := range raw.Files {
		out.Changed.Files = append(out.Changed.Files, forge.ChangedFile{Path: f.Filename})
	}
	return out, nil
}

// CreateBranch makes a branch from base with one commit, in a single call: Gitea creates the branch
// as part of the commit, so a failure leaves no branch behind.
func (c *Client) CreateBranch(ctx context.Context, base, branch, message string, files map[string]string) error {
	if _, err := c.BranchHead(ctx, branch); err == nil {
		return fmt.Errorf("branch %s: %w", branch, forge.ErrExists)
	} else if !errors.Is(err, forge.ErrNotFound) {
		return err
	}
	ops, err := c.writeOps(ctx, base, files)
	if err != nil {
		return err
	}
	if len(ops) == 0 {
		return fmt.Errorf("create branch %s: the files are already on %s", branch, base)
	}
	body := map[string]any{"branch": base, "new_branch": branch, "message": message, "files": ops}
	if err := c.do(ctx, http.MethodPost, c.repoPath("/contents"), body, nil); err != nil {
		return fmt.Errorf("create branch %s: %w", branch, err)
	}
	return nil
}

// CommitToBranch writes and deletes files in one commit on an existing branch; false when nothing
// differs. Gitea refuses the whole commit when another job deleted one of the files since the lookup:
// what is left to do is then committed again. The files are looked up again whatever the status of the
// answer, as Gitea may answer such a race with a 500. Each new try needs one more file gone, so the
// tries end.
func (c *Client) CommitToBranch(ctx context.Context, branch, message string, write map[string]string, remove []string) (bool, error) {
	writes, deletes, err := c.commitOps(ctx, branch, write, remove)
	if err != nil {
		return false, err
	}
	for len(writes)+len(deletes) > 0 {
		body := map[string]any{"branch": branch, "message": message, "files": append(writes, deletes...)}
		err := c.do(ctx, http.MethodPost, c.repoPath("/contents"), body, nil)
		if err == nil {
			return true, nil
		}
		refused := fmt.Errorf("commit to %s: %w", branch, err)
		var api *APIError
		if len(deletes) == 0 || !errors.As(err, &api) {
			return false, refused
		}
		before := len(deletes)
		if writes, deletes, err = c.commitOps(ctx, branch, write, remove); err != nil {
			return false, fmt.Errorf("look at %s again after a refused commit (%v): %w", branch, refused, err)
		}
		if len(deletes) >= before {
			return false, refused
		}
	}
	return false, nil
}

// commitOps returns the writes and the deletes that are left to do on an existing branch.
func (c *Client) commitOps(ctx context.Context, branch string, write map[string]string, remove []string) (writes, deletes []fileOp, err error) {
	if _, err := c.BranchHead(ctx, branch); err != nil {
		return nil, nil, err
	}
	if writes, err = c.writeOps(ctx, branch, write); err != nil {
		return nil, nil, err
	}
	if deletes, err = c.removeOps(ctx, branch, remove); err != nil {
		return nil, nil, err
	}
	return writes, deletes, nil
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
