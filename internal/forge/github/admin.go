package github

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

// CanPushWorkflows reports whether the App's installation on the repository grants Workflows write,
// which GitHub requires to push under .github/workflows. Reading the installation needs the App's
// id and key (ErrUnsupported without them); ErrNotFound means the App is not installed.
func (c *Client) CanPushWorkflows(ctx context.Context) (bool, error) {
	if c.app == nil {
		return false, fmt.Errorf("%w: reading the installation's permissions needs the GitHub App (set FORGE_APP_ID and FORGE_APP_KEY)", forge.ErrUnsupported)
	}
	var inst struct {
		Permissions map[string]string `json:"permissions"`
	}
	if err := c.asApp(ctx, http.MethodGet, c.repoPath("/installation"), nil, &inst); err != nil {
		return false, fmt.Errorf("the App's installation on %s: %w", c.repo, err)
	}
	return inst.Permissions["workflows"] == "write", nil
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

// FileContent returns a file's content and blob sha on a branch or at a commit, or ErrNotFound.
func (c *Client) FileContent(ctx context.Context, ref, path string) (string, string, error) {
	var f struct {
		Type     string `json:"type"`
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
		SHA      string `json:"sha"`
	}
	q := url.Values{"ref": {ref}}
	if err := c.do(ctx, http.MethodGet, c.repoPath("/contents/%s?%s", contentPath(path), q.Encode()), nil, &f); err != nil {
		return "", "", err
	}
	if f.Type != "file" {
		return "", "", fmt.Errorf("%s on %s is a %s: %w", path, ref, f.Type, forge.ErrNotFound)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(f.Content, "\n", ""))
	if err != nil {
		return "", "", fmt.Errorf("decode %s: %w", path, err)
	}
	return string(raw), f.SHA, nil
}

// workflowDir is the one directory GitHub reads workflows from, without its subdirectories.
var workflowDir = forge.WorkflowDirsOf(forge.KindGitHub).Paths[0]

// WorkflowFiles reads the workflow files of a branch.
func (c *Client) WorkflowFiles(ctx context.Context, branch string) ([]forge.WorkflowFile, error) {
	var entries []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	q := url.Values{"ref": {branch}}
	err := c.do(ctx, http.MethodGet, c.repoPath("/contents/%s?%s", workflowDir, q.Encode()), nil, &entries)
	if errors.Is(err, forge.ErrNotFound) {
		// A missing branch and a missing directory give the same 404.
		_, err := c.BranchHead(ctx, branch)
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("list the workflow files of %s: %w", branch, err)
	}
	var out []forge.WorkflowFile
	for _, e := range entries {
		if e.Type == "dir" || !forge.IsWorkflowFile(e.Name) {
			continue
		}
		content, _, err := c.FileContent(ctx, branch, workflowDir+"/"+e.Name)
		if err != nil {
			return nil, fmt.Errorf("read the workflow file %s of %s: %w", e.Name, branch, err)
		}
		out = append(out, forge.WorkflowFile{Name: e.Name, Content: content})
	}
	slices.SortFunc(out, func(a, b forge.WorkflowFile) int { return strings.Compare(a.Name, b.Name) })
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

// TagCommitDate reads the tag's ref, peels an annotated tag to its commit, then reads that commit's
// committer date. The tag list gives no date, so only the tag asked for costs these calls.
func (c *Client) TagCommitDate(ctx context.Context, name string) (time.Time, error) {
	type object struct {
		Type string `json:"type"`
		SHA  string `json:"sha"`
	}
	var ref struct {
		Object object `json:"object"`
	}
	if err := c.do(ctx, http.MethodGet, c.repoPath("/git/ref/tags/%s", contentPath(name)), nil, &ref); err != nil {
		return time.Time{}, fmt.Errorf("read tag %s: %w", name, err)
	}
	obj := ref.Object
	for obj.Type == "tag" { // an annotated tag, possibly of another tag
		var tag struct {
			Object object `json:"object"`
		}
		if err := c.do(ctx, http.MethodGet, c.repoPath("/git/tags/%s", obj.SHA), nil, &tag); err != nil {
			return time.Time{}, fmt.Errorf("read annotated tag %s: %w", name, err)
		}
		obj = tag.Object
	}
	if obj.Type != "commit" {
		return time.Time{}, fmt.Errorf("tag %s points to a %s, not a commit", name, obj.Type)
	}
	var commit struct {
		Committer struct {
			Date time.Time `json:"date"`
		} `json:"committer"`
	}
	if err := c.do(ctx, http.MethodGet, c.repoPath("/git/commits/%s", obj.SHA), nil, &commit); err != nil {
		return time.Time{}, fmt.Errorf("read the commit of tag %s: %w", name, err)
	}
	return commit.Committer.Date.UTC(), nil
}

// CommitFiles commits the files that differ from base in one commit on a new branch, through the
// Git data API; false when nothing differs, and then no branch is made.
func (c *Client) CommitFiles(ctx context.Context, base, branch, message string, files map[string]string) (bool, error) {
	tree, err := c.writeEntries(ctx, base, files)
	if err != nil {
		return false, err
	}
	if len(tree) == 0 {
		return false, nil
	}
	head, err := c.BranchHead(ctx, base)
	if err != nil {
		return false, err
	}
	commit, err := c.commitOn(ctx, head, message, tree)
	if err != nil {
		return false, err
	}
	if err := c.do(ctx, http.MethodPost, c.repoPath("/git/refs"), map[string]string{"ref": "refs/heads/" + branch, "sha": commit}, nil); err != nil {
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
