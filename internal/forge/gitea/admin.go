package gitea

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// The administration side of the client, used by onboarding with the operator's token.

var _ forge.Admin = (*Client)(nil)

func (c *Client) owner() string { o, _, _ := strings.Cut(c.repo, "/"); return o }

func (c *Client) RepoInfo(ctx context.Context) (forge.RepoInfo, error) {
	var r struct {
		FullName      string `json:"full_name"`
		DefaultBranch string `json:"default_branch"`
		Private       bool   `json:"private"`
		Owner         struct {
			Login string `json:"login"`
			Type  string `json:"type"`
		} `json:"owner"`
	}
	if err := c.do(ctx, http.MethodGet, c.repoPath(""), nil, &r); err != nil {
		return forge.RepoInfo{}, err
	}
	return forge.RepoInfo{
		FullName: r.FullName, Owner: r.Owner.Login, OwnerIsOrg: r.Owner.Type == "Organization",
		DefaultBranch: r.DefaultBranch, Private: r.Private,
	}, nil
}

func (c *Client) CollaboratorPermission(ctx context.Context, user string) (string, error) {
	return c.Permission(ctx, user)
}

// CanPushWorkflows is always true: the bot's token pushes workflow files like any other.
func (c *Client) CanPushWorkflows(context.Context) (bool, error) { return true, nil }

func (c *Client) AddCollaborator(ctx context.Context, user, permission string) error {
	return c.do(ctx, http.MethodPut, c.repoPath("/collaborators/%s", url.PathEscape(user)), map[string]string{"permission": permission}, nil)
}

type apiNamed struct {
	Name string `json:"name"`
	Data string `json:"data"`
}

func (c *Client) SecretNames(ctx context.Context, org bool) ([]string, error) {
	path := c.repoPath("/actions/secrets")
	if org {
		path = "/orgs/" + url.PathEscape(c.owner()) + "/actions/secrets"
	}
	raw, err := pages[apiNamed](ctx, c, path, url.Values{})
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		out = append(out, s.Name)
	}
	return out, nil
}

func (c *Client) Variables(ctx context.Context, org bool) (map[string]string, error) {
	path := c.repoPath("/actions/variables")
	if org {
		path = "/orgs/" + url.PathEscape(c.owner()) + "/actions/variables"
	}
	raw, err := pages[apiNamed](ctx, c, path, url.Values{})
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(raw))
	for _, v := range raw {
		out[v.Name] = v.Data
	}
	return out, nil
}

func (c *Client) SetVariable(ctx context.Context, name, value string, exists bool) error {
	method := http.MethodPost
	if exists {
		method = http.MethodPut
	}
	return c.do(ctx, method, c.repoPath("/actions/variables/%s", url.PathEscape(name)), map[string]string{"value": value}, nil)
}

func (c *Client) BranchProtected(ctx context.Context, branch string) (bool, error) {
	var rules []struct {
		RuleName string `json:"rule_name"`
	}
	if err := c.do(ctx, http.MethodGet, c.repoPath("/branch_protections"), nil, &rules); err != nil {
		return false, err
	}
	for _, r := range rules {
		if r.RuleName == branch {
			return true, nil
		}
	}
	return false, nil
}

func (c *Client) ProtectBranch(ctx context.Context, branch string, users []string) error {
	body := map[string]any{
		"rule_name": branch, "enable_push": true, "enable_push_whitelist": true, "push_whitelist_usernames": users,
		"enable_merge_whitelist": true, "merge_whitelist_usernames": users,
	}
	return c.do(ctx, http.MethodPost, c.repoPath("/branch_protections"), body, nil)
}

// FileContent returns a file's content and blob sha on a branch or at a commit, or forge.ErrNotFound.
func (c *Client) FileContent(ctx context.Context, ref, path string) (string, string, error) {
	var f struct {
		Content string `json:"content"`
		SHA     string `json:"sha"`
		Type    string `json:"type"`
	}
	err := c.do(ctx, http.MethodGet, c.repoPath("/contents/%s?ref=%s", escapePath(path), url.QueryEscape(ref)), nil, &f)
	if err != nil {
		return "", "", err
	}
	if f.Type != "file" {
		return "", "", fmt.Errorf("%s is a %s, not a file", path, f.Type)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(f.Content, "\n", ""))
	if err != nil {
		return "", "", fmt.Errorf("decode %s: %w", path, err)
	}
	return string(raw), f.SHA, nil
}

// workflowDirs are the directories Gitea reads workflows from by default (its WORKFLOW_DIRS setting):
// it uses the first one that the branch has, even when that one holds no workflow.
var workflowDirs = []string{".gitea/workflows", ".github/workflows"}

// WorkflowFiles reads the workflow files of a branch, those of subdirectories included, as Gitea does.
func (c *Client) WorkflowFiles(ctx context.Context, branch string) ([]forge.WorkflowFile, error) {
	for _, dir := range workflowDirs {
		paths, err := c.filesUnder(ctx, branch, dir)
		if errors.Is(err, forge.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("list the workflow files of %s: %w", branch, err)
		}
		var out []forge.WorkflowFile
		for _, path := range paths {
			if !forge.IsWorkflowFile(path) {
				continue
			}
			content, _, err := c.FileContent(ctx, branch, path)
			if err != nil {
				return nil, fmt.Errorf("read the workflow file %s of %s: %w", path, branch, err)
			}
			out = append(out, forge.WorkflowFile{Name: strings.TrimPrefix(path, dir+"/"), Content: content})
		}
		return out, nil
	}
	// A missing branch and a missing directory give the same 404.
	if _, err := c.BranchHead(ctx, branch); err != nil {
		return nil, err
	}
	return nil, nil
}

// filesUnder lists the paths of the files under a directory of a branch, subdirectories included, or
// forge.ErrNotFound when the branch has no such directory.
func (c *Client) filesUnder(ctx context.Context, branch, dir string) ([]string, error) {
	var entries []struct {
		Path string `json:"path"`
		Type string `json:"type"`
	}
	if err := c.do(ctx, http.MethodGet, c.repoPath("/contents/%s?ref=%s", escapePath(dir), url.QueryEscape(branch)), nil, &entries); err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.Type != "dir" {
			out = append(out, e.Path)
			continue
		}
		under, err := c.filesUnder(ctx, branch, e.Path)
		if err != nil {
			return nil, err
		}
		out = append(out, under...)
	}
	slices.Sort(out)
	return out, nil
}

// Tags lists the name of every tag, page after page.
func (c *Client) Tags(ctx context.Context) ([]string, error) {
	raw, err := pages[struct {
		Name string `json:"name"`
	}](ctx, c, c.repoPath("/tags"), url.Values{})
	if err != nil {
		return nil, fmt.Errorf("list tags: %w", err)
	}
	names := make([]string, 0, len(raw))
	for _, t := range raw {
		names = append(names, t.Name)
	}
	return names, nil
}

// TagCommitDate reads the tag, whose commit Gitea gives peeled, then that commit's committer date.
func (c *Client) TagCommitDate(ctx context.Context, name string) (time.Time, error) {
	var tag struct {
		Commit struct {
			SHA string `json:"sha"`
		} `json:"commit"`
	}
	if err := c.do(ctx, http.MethodGet, c.repoPath("/tags/%s", url.PathEscape(name)), nil, &tag); err != nil {
		return time.Time{}, fmt.Errorf("read tag %s: %w", name, err)
	}
	var commit struct {
		Commit struct {
			Committer struct {
				Date time.Time `json:"date"`
			} `json:"committer"`
		} `json:"commit"`
	}
	if err := c.do(ctx, http.MethodGet, c.repoPath("/git/commits/%s", url.PathEscape(tag.Commit.SHA)), nil, &commit); err != nil {
		return time.Time{}, fmt.Errorf("read the commit of tag %s: %w", name, err)
	}
	return commit.Commit.Committer.Date.UTC(), nil
}

// CommitFiles writes files in one commit on a new branch made from base. Unchanged files are left
// out; it returns false when nothing differed.
func (c *Client) CommitFiles(ctx context.Context, base, branch, message string, files map[string]string) (bool, error) {
	ops, err := c.writeOps(ctx, base, files)
	if err != nil {
		return false, err
	}
	if len(ops) == 0 {
		return false, nil
	}
	body := map[string]any{"branch": base, "new_branch": branch, "message": message, "files": ops}
	return true, c.do(ctx, http.MethodPost, c.repoPath("/contents"), body, nil)
}

// DeleteBranch deletes a branch, or returns forge.ErrNotFound when it does not exist.
func (c *Client) DeleteBranch(ctx context.Context, branch string) error {
	return c.do(ctx, http.MethodDelete, c.repoPath("/branches/%s", escapePath(branch)), nil, nil)
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}
