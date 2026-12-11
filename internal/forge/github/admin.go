package github

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// The administration side of the client, used by onboarding and upgrade with an operator's token.

var _ forge.Admin = (*Client)(nil)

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

// isAppBot tells a GitHub App's bot (<slug>[bot]) from a user.
func isAppBot(login string) bool { return strings.HasSuffix(login, "[bot]") }

// AppBot returns the login of the client's App's bot, <slug>[bot]; onboarding sets it as the bot.
func (c *Client) AppBot(ctx context.Context) (string, error) {
	if c.app == nil {
		return "", fmt.Errorf("%w: no GitHub App to name the bot (set FORGE_APP_ID and FORGE_APP_KEY)", forge.ErrUnsupported)
	}
	login, _, err := c.appLogin(ctx)
	return login, err
}

// CollaboratorPermission is a user's permission on the repository. For the App's bot, which is no
// collaborator, it is write when the App is installed on the repository and none when it is not;
// checking that needs the App's id and key.
func (c *Client) CollaboratorPermission(ctx context.Context, user string) (string, error) {
	if !isAppBot(user) {
		return c.Permission(ctx, user)
	}
	bot, err := c.AppBot(ctx)
	if err != nil {
		return "", err
	}
	if bot != user {
		return "", fmt.Errorf("the GitHub App's bot is %s, not %s", bot, user)
	}
	if _, err := c.installationToken(ctx); err != nil {
		if errors.Is(err, forge.ErrNotFound) {
			return forge.PermissionNone, nil
		}
		return "", err
	}
	return forge.PermissionWrite, nil
}

// AddCollaborator invites a user with the permission. The App's bot cannot be invited: the App is
// installed on the repository by hand, and the error says where.
func (c *Client) AddCollaborator(ctx context.Context, user, permission string) error {
	if isAppBot(user) {
		slug := strings.TrimSuffix(user, "[bot]")
		return fmt.Errorf("%w: install the GitHub App on %s: %s/apps/%s/installations/new", forge.ErrUnsupported, c.repo, c.web, slug)
	}
	perm := map[string]string{"read": "pull", "write": "push", "admin": "admin"}[permission]
	if perm == "" {
		perm = permission
	}
	return c.do(ctx, http.MethodPut, c.repoPath("/collaborators/%s", url.PathEscape(user)), map[string]string{"permission": perm}, nil)
}

// SecretNames lists the repository's Actions secrets, or, with org, the organisation's secrets that
// the repository can use.
func (c *Client) SecretNames(ctx context.Context, org bool) ([]string, error) {
	path := c.repoPath("/actions/secrets")
	if org {
		path = c.repoPath("/actions/organization-secrets")
	}
	var names []string
	for page := 1; ; page++ {
		var r struct {
			Secrets []struct {
				Name string `json:"name"`
			} `json:"secrets"`
		}
		if err := c.do(ctx, http.MethodGet, fmt.Sprintf("%s?per_page=%d&page=%d", path, pageSize, page), nil, &r); err != nil {
			return nil, err
		}
		for _, s := range r.Secrets {
			names = append(names, s.Name)
		}
		if len(r.Secrets) < pageSize {
			return names, nil
		}
	}
}

// Variables lists the repository's Actions variables, or, with org, the organisation's variables
// that the repository can use.
func (c *Client) Variables(ctx context.Context, org bool) (map[string]string, error) {
	path := c.repoPath("/actions/variables")
	if org {
		path = c.repoPath("/actions/organization-variables")
	}
	out := map[string]string{}
	for page := 1; ; page++ {
		var r struct {
			Variables []struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			} `json:"variables"`
		}
		if err := c.do(ctx, http.MethodGet, fmt.Sprintf("%s?per_page=30&page=%d", path, page), nil, &r); err != nil {
			return nil, err
		}
		for _, v := range r.Variables {
			out[v.Name] = v.Value
		}
		if len(r.Variables) < 30 {
			return out, nil
		}
	}
}

func (c *Client) SetVariable(ctx context.Context, name, value string, exists bool) error {
	body := map[string]string{"name": name, "value": value}
	if exists {
		return c.do(ctx, http.MethodPatch, c.repoPath("/actions/variables/%s", url.PathEscape(name)), body, nil)
	}
	return c.do(ctx, http.MethodPost, c.repoPath("/actions/variables"), body, nil)
}

// BranchProtected reports whether a branch protection rule or an active ruleset applies to the
// branch; either is left as it is. ErrUnsupported means the plan has no rulesets at all.
func (c *Client) BranchProtected(ctx context.Context, branch string) (bool, error) {
	var b struct {
		Protected bool `json:"protected"`
	}
	if err := c.do(ctx, http.MethodGet, c.repoPath("/branches/%s", contentPath(branch)), nil, &b); err != nil {
		return false, err
	}
	if b.Protected {
		return true, nil
	}
	var rules []struct {
		Type string `json:"type"`
	}
	err := c.do(ctx, http.MethodGet, c.repoPath("/rules/branches/%s", contentPath(branch)), nil, &rules)
	if err := planRefusal(err); err != nil {
		return false, err
	}
	if err != nil {
		return false, err
	}
	return len(rules) > 0, nil
}

// planRefusal turns GitHub's refusal of rulesets on this repository's plan (a private repository of
// a free personal account: "Upgrade to GitHub Pro or make this repository public") into
// ErrUnsupported; any other error, or none, gives nil. GitHub refuses even to read the rules there.
func planRefusal(err error) error {
	var api *APIError
	if errors.As(err, &api) && (api.Status == http.StatusForbidden || api.Status == http.StatusNotFound) && strings.Contains(strings.ToLower(api.Message), "upgrade") {
		return fmt.Errorf("%w: GitHub offers rulesets on this repository only with a paid plan or if it is public (%s)", forge.ErrUnsupported, api.Message)
	}
	return nil
}

// repositoryAdmin is the repository role GitHub's rulesets name admins by.
const repositoryAdmin = 5

// ProtectBranch adds a ruleset that lets only the repository's admins update, delete or force-push
// the branch: the bot pushes its ai/* branches and cannot merge. A ruleset names roles, not users,
// so users are not used. GitHub offers rulesets on public repositories and on paid plans; elsewhere
// the error is ErrUnsupported.
func (c *Client) ProtectBranch(ctx context.Context, branch string, _ []string) error {
	body := map[string]any{
		"name": "ai-harness: " + branch, "target": "branch", "enforcement": "active",
		"conditions": map[string]any{"ref_name": map[string][]string{"include": {"refs/heads/" + branch}, "exclude": {}}},
		"rules":      []map[string]string{{"type": "update"}, {"type": "deletion"}, {"type": "non_fast_forward"}},
		"bypass_actors": []map[string]any{
			{"actor_id": repositoryAdmin, "actor_type": "RepositoryRole", "bypass_mode": "always"},
		},
	}
	err := c.do(ctx, http.MethodPost, c.repoPath("/rulesets"), body, nil)
	if err := planRefusal(err); err != nil {
		return err
	}
	return err
}

// contentPath escapes each segment of a file path or a branch name, keeping its slashes, as the
// contents, refs and branches endpoints want them.
func contentPath(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}

// FileContent returns a file's content and blob sha on a branch, or ErrNotFound.
func (c *Client) FileContent(ctx context.Context, branch, path string) (string, string, error) {
	var f struct {
		Type     string `json:"type"`
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
		SHA      string `json:"sha"`
	}
	q := url.Values{"ref": {branch}}
	if err := c.do(ctx, http.MethodGet, c.repoPath("/contents/%s?%s", contentPath(path), q.Encode()), nil, &f); err != nil {
		return "", "", err
	}
	if f.Type != "file" {
		return "", "", fmt.Errorf("%s on %s is a %s: %w", path, branch, f.Type, forge.ErrNotFound)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(f.Content, "\n", ""))
	if err != nil {
		return "", "", fmt.Errorf("decode %s: %w", path, err)
	}
	return string(raw), f.SHA, nil
}

// CommitFiles commits the files that differ from base in one commit on a new branch, through the
// Git data API; false when nothing differs, and then no branch is made.
func (c *Client) CommitFiles(ctx context.Context, base, branch, message string, files map[string]string) (bool, error) {
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var tree []map[string]string
	for _, p := range paths {
		current, _, err := c.FileContent(ctx, base, p)
		switch {
		case errors.Is(err, forge.ErrNotFound):
		case err != nil:
			return false, err
		case current == files[p]:
			continue
		}
		tree = append(tree, map[string]string{"path": p, "mode": "100644", "type": "blob", "content": files[p]})
	}
	if len(tree) == 0 {
		return false, nil
	}
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	if err := c.do(ctx, http.MethodGet, c.repoPath("/git/ref/heads/%s", contentPath(base)), nil, &ref); err != nil {
		return false, fmt.Errorf("read %s: %w", base, err)
	}
	var parent struct {
		Tree struct {
			SHA string `json:"sha"`
		} `json:"tree"`
	}
	if err := c.do(ctx, http.MethodGet, c.repoPath("/git/commits/%s", ref.Object.SHA), nil, &parent); err != nil {
		return false, fmt.Errorf("read the head of %s: %w", base, err)
	}
	var newTree, commit struct {
		SHA string `json:"sha"`
	}
	if err := c.do(ctx, http.MethodPost, c.repoPath("/git/trees"), map[string]any{"base_tree": parent.Tree.SHA, "tree": tree}, &newTree); err != nil {
		return false, fmt.Errorf("write the tree: %w", err)
	}
	in := map[string]any{"message": message, "tree": newTree.SHA, "parents": []string{ref.Object.SHA}}
	if err := c.do(ctx, http.MethodPost, c.repoPath("/git/commits"), in, &commit); err != nil {
		return false, fmt.Errorf("write the commit: %w", err)
	}
	if err := c.do(ctx, http.MethodPost, c.repoPath("/git/refs"), map[string]string{"ref": "refs/heads/" + branch, "sha": commit.SHA}, nil); err != nil {
		return false, fmt.Errorf("create %s: %w", branch, err)
	}
	return true, nil
}

// DeleteBranch deletes a branch, or returns ErrNotFound when it does not exist (GitHub answers 422).
func (c *Client) DeleteBranch(ctx context.Context, branch string) error {
	err := c.do(ctx, http.MethodDelete, c.repoPath("/git/refs/heads/%s", contentPath(branch)), nil, nil)
	var api *APIError
	if errors.As(err, &api) && api.Status == http.StatusUnprocessableEntity && strings.Contains(api.Message, "does not exist") {
		return fmt.Errorf("branch %s: %w", branch, forge.ErrNotFound)
	}
	return err
}
