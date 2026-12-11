package gitea

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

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

// FileContent returns a file's content and blob sha on a branch, or forge.ErrNotFound.
func (c *Client) FileContent(ctx context.Context, branch, path string) (string, string, error) {
	var f struct {
		Content string `json:"content"`
		SHA     string `json:"sha"`
		Type    string `json:"type"`
	}
	err := c.do(ctx, http.MethodGet, c.repoPath("/contents/%s?ref=%s", escapePath(path), url.QueryEscape(branch)), nil, &f)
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

// CommitFiles writes files in one commit on a new branch made from base. Unchanged files are left
// out; it returns false when nothing differed.
func (c *Client) CommitFiles(ctx context.Context, base, branch, message string, files map[string]string) (bool, error) {
	type op struct {
		Operation string `json:"operation"`
		Path      string `json:"path"`
		Content   string `json:"content"`
		SHA       string `json:"sha,omitempty"`
	}
	var ops []op
	for _, path := range sortedKeys(files) {
		current, sha, err := c.FileContent(ctx, base, path)
		switch {
		case errors.Is(err, forge.ErrNotFound):
			ops = append(ops, op{Operation: "create", Path: path, Content: base64.StdEncoding.EncodeToString([]byte(files[path]))})
		case err != nil:
			return false, err
		case current != files[path]:
			ops = append(ops, op{Operation: "update", Path: path, SHA: sha, Content: base64.StdEncoding.EncodeToString([]byte(files[path]))})
		}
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
