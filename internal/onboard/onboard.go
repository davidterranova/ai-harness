// Package onboard prepares a repository for the harness (Inc 5): the bot's access, the secrets and
// variables the jobs need, labels and boards, branch protection, and one pull request that adds
// the trigger workflows, the project config and the issue templates. Every step is idempotent, so
// running it again only reports what is already in place.
package onboard

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"
	"text/template"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/boardsync"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

//go:embed templates/*
var templates embed.FS

// Image is the runner image repository; onboarded repos pin a version tag of it (D3).
const Image = "git.cbx95.kitesize.fr/ai-bot/harness-runner"

// SecretsFor lists the secrets an onboarded repository's jobs read, at repository or organisation
// level: on Gitea, the bot's token; on GitHub, the GitHub App's key and a read-only token of the
// Gitea registry the image comes from (G14, G15); and the Claude credential of the repository's
// claude.auth (empty means the default, oauth_token).
func SecretsFor(kind, claudeAuth string) []string {
	claude := agent.SecretFor(ResolveClaudeAuth(claudeAuth))
	if kind == forge.KindGitHub {
		return []string{"AI_BOT_APP_KEY", claude, RegistrySecret}
	}
	return []string{"AI_BOT_TOKEN", claude}
}

// ResolveClaudeAuth returns the credential mode of a repository that chose none: oauth_token, the
// default of the harness's catalog.
func ResolveClaudeAuth(mode string) string {
	if mode == "" {
		return agent.AuthOAuthToken
	}
	return mode
}

// RegistrySecret holds, on GitHub, a read-only token of the Gitea registry the runner image is
// pulled from (G15); DefaultRegistryUser is the Gitea account it belongs to.
const (
	RegistrySecret      = "HARNESS_REGISTRY_TOKEN"
	DefaultRegistryUser = "ai-bot"
)

// Runners the generated jobs ask for. On Gitea, the homelab's labels; on GitHub, the self-hosted
// runner scale sets of local-k3s (G15).
var runners = map[string]struct{ agent, sync string }{
	forge.KindGitea:  {agent: "agent", sync: "ubuntu-latest"},
	forge.KindGitHub: {agent: "harness-agent", sync: "harness-sync"},
}

// OnboardingBranch carries the onboarding pull request.
const OnboardingBranch = "harness/onboarding"

// Options are the choices of one onboarding.
type Options struct {
	Bot string
	// AppID is, on GitHub, the GitHub App the bot is: the jobs read it from the AI_BOT_APP_ID
	// variable (G14).
	AppID string
	// RegistryUser is, on GitHub, the Gitea account whose read-only token (RegistrySecret) pulls
	// the runner image; DefaultRegistryUser when empty.
	RegistryUser string
	// Workflows to enable; each is pinned to its latest version in the catalog.
	Workflows []string
	// ImageTag is the harness version the repository pins, for example v0.5.0.
	ImageTag string
	// Toolchain picks the image variant: "go" (Go toolchain) or "base".
	Toolchain string
	// Checks must pass before an agent's change is pushed.
	Checks []string
	// ClaudeAuth is the Claude credential agents run with, oauth_token or api_key (agent.AuthModes);
	// oauth_token when empty. It goes into project.yaml, and decides the secret the jobs read.
	ClaudeAuth string
	// Maintainers may push to and merge into the default branch; AllowedUsers may command agents.
	Maintainers  []string
	AllowedUsers []string
	DryRun       bool
}

// Step is one line of the onboarding report.
type Step struct {
	Name string
	// "ok" (already in place), "done" (changed now), "todo" (needs the operator), "dry-run", or
	// "unavailable" (the platform or the repository's plan cannot; reported, not pending)
	Status string
	Detail string
}

// Report is what an onboarding did and what is left to the operator.
type Report struct {
	Repo    forge.RepoInfo
	Steps   []Step
	PullURL string
}

// Pending reports whether the operator still has something to do.
func (r Report) Pending() bool {
	for _, s := range r.Steps {
		if s.Status == "todo" {
			return true
		}
	}
	return false
}

func (r *Report) add(name, status, format string, args ...any) {
	r.Steps = append(r.Steps, Step{Name: name, Status: status, Detail: fmt.Sprintf(format, args...)})
}

// MultiArchSince is the first release whose runner image is built for amd64 and arm64. The
// templates send agent runs to the `agent` runners, one of them amd64, which cannot run an older,
// arm64-only image.
const MultiArchSince = "v0.9.0"

// ForgeSince is the first release whose engine runs the workflows these templates write: it reads
// the FORGE_* variables and has `harness clone` and the GitHub adapter (Inc 9). An older image
// would fail on the first step of every job.
const ForgeSince = "v0.10.0"

// CheckImageTag refuses a release older than ForgeSince, and so older than MultiArchSince too. Tags
// that are not a release (main, dev-<branch>) pass: they are built from the code that writes the
// templates, for both architectures.
func CheckImageTag(tag string) error {
	var major, minor, patch int
	if n, _ := fmt.Sscanf(tag, "v%d.%d.%d", &major, &minor, &patch); n != 3 {
		return nil
	}
	if major == 0 && minor < 9 {
		return fmt.Errorf("image tag %s is built for arm64 only and the workflows may run agents on amd64: use %s or later", tag, ForgeSince)
	}
	if major == 0 && minor < 10 {
		return fmt.Errorf("image tag %s predates the workflows harness onboard writes (FORGE_* variables, `harness clone`): use %s or later, or main until it is released", tag, ForgeSince)
	}
	return nil
}

// GoChecks are the default checks of a Go repository.
var GoChecks = []string{`test -z "$(gofmt -l .)"`, "go vet ./...", "go test ./..."}

// ResolveToolchain turns "auto" into "go" when the branch has a go.mod, and "base" otherwise; any
// other value is returned as it is.
func ResolveToolchain(ctx context.Context, f forge.Files, branch, toolchain string) (string, error) {
	if toolchain != "auto" {
		return toolchain, nil
	}
	_, _, err := f.FileContent(ctx, branch, "go.mod")
	switch {
	case err == nil:
		return "go", nil
	case errors.Is(err, forge.ErrNotFound):
		return "base", nil
	}
	return "", fmt.Errorf("look for go.mod on %s: %w", branch, err)
}

// DefaultChecks is the checks given, or GoChecks for a Go repository that gave none.
func DefaultChecks(checks []string, toolchain string) []string {
	if len(checks) == 0 && toolchain == "go" {
		return GoChecks
	}
	return checks
}

// Run onboards the repository the forge points at.
func Run(ctx context.Context, f forge.Admin, cat workflow.Catalog, opt Options, operator string) (Report, error) {
	var rep Report
	if err := CheckImageTag(opt.ImageTag); err != nil {
		return rep, err
	}
	info, err := f.RepoInfo(ctx)
	if err != nil {
		return rep, fmt.Errorf("read the repository: %w", err)
	}
	rep.Repo = info
	if len(opt.Maintainers) == 0 {
		opt.Maintainers = []string{operator}
		if !info.OwnerIsOrg {
			opt.Maintainers = []string{info.Owner}
		}
	}
	if len(opt.AllowedUsers) == 0 {
		opt.AllowedUsers = opt.Maintainers
	}
	proj, err := projectConfig(cat, opt)
	if err != nil {
		return rep, err
	}
	files, err := Render(f, cat, proj, opt, info.DefaultBranch)
	if err != nil {
		return rep, err
	}

	steps := []func(context.Context, forge.Admin, forge.RepoInfo, Options, *Report) error{collaborator, workflowPush, secrets, variables, protection}
	for _, step := range steps {
		if err := step(ctx, f, info, opt, &rep); err != nil {
			return rep, err
		}
	}
	if err := labelsAndBoards(ctx, f, cat, proj, opt, &rep); err != nil {
		return rep, err
	}
	if err := pullRequest(ctx, f, info, opt, files, &rep); err != nil {
		return rep, err
	}
	return rep, nil
}

func collaborator(ctx context.Context, f forge.Admin, _ forge.RepoInfo, opt Options, rep *Report) error {
	p, err := f.CollaboratorPermission(ctx, opt.Bot)
	if errors.Is(err, forge.ErrUnsupported) {
		rep.add("bot access", "todo", "cannot check %s: %v", opt.Bot, err)
		return nil
	}
	if err != nil {
		return fmt.Errorf("permission of %s: %w", opt.Bot, err)
	}
	if forge.CanWrite(p) {
		rep.add("bot access", "ok", "%s has %s", opt.Bot, p)
		return nil
	}
	if opt.DryRun {
		rep.add("bot access", "dry-run", "would add %s as a write collaborator (now: %s)", opt.Bot, p)
		return nil
	}
	if err := f.AddCollaborator(ctx, opt.Bot, "write"); errors.Is(err, forge.ErrUnsupported) {
		// A GitHub App is installed by hand; the error says where.
		rep.add("bot access", "todo", "%v", err)
		return nil
	} else if err != nil {
		return fmt.Errorf("add %s: %w", opt.Bot, err)
	}
	rep.add("bot access", "done", "added %s as a write collaborator", opt.Bot)
	return nil
}

// workflowPush reports, on GitHub, whether the App may push workflow files, which `/ai apply-ci`
// needs. It is a to-do, never a failure: a repository without the permission works, and only that
// command refuses. A Gitea bot's token needs nothing, so nothing is reported there.
func workflowPush(ctx context.Context, f forge.Admin, _ forge.RepoInfo, _ Options, rep *Report) error {
	const name = "workflows permission"
	if f.Kind() != forge.KindGitHub {
		return nil
	}
	can, err := f.CanPushWorkflows(ctx)
	switch {
	case errors.Is(err, forge.ErrNotFound):
		return nil // the App is not installed: the bot access step says so
	case err != nil: // no App key (ErrUnsupported) or a failed read: not checked, onboarding goes on
		rep.add(name, "unavailable", "not checked: %v", err)
	case can:
		rep.add(name, "ok", "the App has Workflows write: `/ai apply-ci` can push workflow files")
	default:
		rep.add(name, "todo", "the App lacks the Workflows permission (read and write), so `/ai apply-ci` cannot push workflow files until it is granted; see docs/onboarding.md")
	}
	return nil
}

func secrets(ctx context.Context, f forge.Admin, info forge.RepoInfo, opt Options, rep *Report) error {
	have := map[string]string{}
	names, err := f.SecretNames(ctx, false)
	if err != nil {
		return fmt.Errorf("list secrets: %w", err)
	}
	for _, n := range names {
		have[n] = "repository"
	}
	if info.OwnerIsOrg {
		names, err := f.SecretNames(ctx, true)
		if err != nil {
			return fmt.Errorf("list organisation secrets: %w", err)
		}
		for _, n := range names {
			if have[n] == "" {
				have[n] = "organisation"
			}
		}
	}
	for _, s := range SecretsFor(f.Kind(), opt.ClaudeAuth) {
		if where := have[s]; where != "" {
			rep.add("secret "+s, "ok", "set at %s level", where)
			continue
		}
		rep.add("secret "+s, "todo", "missing: %s", secretHelp(s, opt, info))
	}
	return nil
}

func secretHelp(name string, opt Options, info forge.RepoInfo) string {
	where := "the repository's Settings › Actions › Secrets"
	if info.OwnerIsOrg {
		where = fmt.Sprintf("the organisation %s's Settings › Actions › Secrets (shared by all its repositories)", info.Owner)
	}
	switch name {
	case "AI_BOT_TOKEN":
		return fmt.Sprintf("add a token of the bot (scopes write:repository, write:issue, read:user, read:package) in %s; see docs/onboarding.md", where)
	case "AI_BOT_APP_KEY":
		return fmt.Sprintf("add the bot App's private key (the whole .pem file) in %s; see docs/onboarding.md", where)
	case RegistrySecret:
		user := opt.RegistryUser
		if user == "" {
			user = DefaultRegistryUser
		}
		registry, _, _ := strings.Cut(Image, "/")
		return fmt.Sprintf("add a read-only package token of %s on %s, the image's registry (scope read:package), in %s; see docs/onboarding.md", user, registry, where)
	case agent.SecretFor(agent.AuthAPIKey):
		return fmt.Sprintf("add an Anthropic API key (one line, starting with sk-ant-api03-) in %s", where)
	default:
		return fmt.Sprintf("add the Claude token from `claude setup-token` (one line, 108 characters) in %s", where)
	}
}

func variables(ctx context.Context, f forge.Admin, _ forge.RepoInfo, opt Options, rep *Report) error {
	vars, err := f.Variables(ctx, false)
	if err != nil {
		return fmt.Errorf("list variables: %w", err)
	}
	want := map[string]string{"HARNESS_BOT_LOGIN": opt.Bot, "HARNESS_ALLOWED_USERS": strings.Join(opt.AllowedUsers, ",")}
	names := []string{"HARNESS_BOT_LOGIN", "HARNESS_ALLOWED_USERS"}
	if f.Kind() == forge.KindGitHub {
		if opt.AppID == "" {
			rep.add("variable AI_BOT_APP_ID", "todo", "the bot App's id is unknown: pass --app-id or set FORGE_APP_ID")
		} else {
			want["AI_BOT_APP_ID"] = opt.AppID
			names = append(names, "AI_BOT_APP_ID")
		}
	}
	for _, name := range names {
		cur, exists := vars[name]
		switch {
		case exists && cur == want[name]:
			rep.add("variable "+name, "ok", "%s", cur)
		case opt.DryRun:
			rep.add("variable "+name, "dry-run", "would set %q (now %q)", want[name], cur)
		default:
			if err := f.SetVariable(ctx, name, want[name], exists); err != nil {
				return fmt.Errorf("set %s: %w", name, err)
			}
			rep.add("variable "+name, "done", "set to %s", want[name])
		}
	}
	return nil
}

func protection(ctx context.Context, f forge.Admin, info forge.RepoInfo, opt Options, rep *Report) error {
	ok, err := f.BranchProtected(ctx, info.DefaultBranch)
	if errors.Is(err, forge.ErrUnsupported) {
		// Nothing the operator can fix short of changing plan: reported, not pending, in a dry run too.
		rep.add("branch protection", "unavailable", "%v; the bot could merge into %s", err, info.DefaultBranch)
		return nil
	}
	if err != nil {
		return fmt.Errorf("branch protections: %w", err)
	}
	switch {
	case ok:
		rep.add("branch protection", "ok", "%s already has a protection rule (left as is)", info.DefaultBranch)
	case opt.DryRun:
		rep.add("branch protection", "dry-run", "would protect %s: push and merge by %s only", info.DefaultBranch, strings.Join(opt.Maintainers, ", "))
	default:
		err := f.ProtectBranch(ctx, info.DefaultBranch, opt.Maintainers)
		if errors.Is(err, forge.ErrUnsupported) {
			// Nothing the operator can fix short of changing plan: reported, not pending. The engine
			// never merges and agents never hold the token; the protection is a second line.
			rep.add("branch protection", "unavailable", "%v; the bot could merge into %s", err, info.DefaultBranch)
			return nil
		}
		if err != nil {
			return fmt.Errorf("protect %s: %w", info.DefaultBranch, err)
		}
		if f.Kind() == forge.KindGitHub {
			rep.add("branch protection", "done", "%s: a ruleset lets only the repository's admins push and merge (rulesets name roles, not users); the bot pushes ai/* branches", info.DefaultBranch)
		} else {
			rep.add("branch protection", "done", "%s: push and merge by %s only; the bot pushes ai/* branches", info.DefaultBranch, strings.Join(opt.Maintainers, ", "))
		}
	}
	return nil
}

func labelsAndBoards(ctx context.Context, f forge.Admin, cat workflow.Catalog, proj project.Config, opt Options, rep *Report) error {
	_, hasBoards := f.Boards()
	if opt.DryRun {
		if !hasBoards {
			rep.add("labels and boards", "dry-run", "would create %d labels; no boards on this platform", len(boardsync.LabelSpecs(cat, proj)))
			return nil
		}
		rep.add("labels and boards", "dry-run", "would create %d labels and %d board(s)", len(boardsync.LabelSpecs(cat, proj)), len(boardsync.BoardSpecs(cat, proj)))
		return nil
	}
	svc := boardsync.New(f, cat, proj, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := svc.SyncLabels(ctx); err != nil {
		return fmt.Errorf("labels: %w", err)
	}
	if !hasBoards {
		rep.add("labels and boards", "done", "labels in place; no boards on this platform, the labels carry each ticket's state")
		return nil
	}
	if err := svc.SyncBoards(ctx); err != nil {
		return fmt.Errorf("boards: %w", err)
	}
	var boards []string
	for _, b := range boardsync.BoardSpecs(cat, proj) {
		boards = append(boards, b.Title)
	}
	rep.add("labels and boards", "done", "labels in place; board(s): %s", strings.Join(boards, ", "))
	return nil
}

func pullRequest(ctx context.Context, f forge.Admin, info forge.RepoInfo, opt Options, files map[string]string, rep *Report) error {
	if pr, err := f.FindPullRequest(ctx, OnboardingBranch); err == nil {
		rep.PullURL = pr.URL
		rep.add("onboarding pull request", "ok", "already open: %s", pr.URL)
		return nil
	} else if !errors.Is(err, forge.ErrNotFound) {
		return err
	}
	if opt.DryRun {
		rep.add("onboarding pull request", "dry-run", "would open a pull request adding %s", strings.Join(sortedKeys(files), ", "))
		return nil
	}
	changed, err := f.CommitFiles(ctx, info.DefaultBranch, OnboardingBranch, "ci: onboard this repository to the ai-harness", files)
	if err != nil {
		return fmt.Errorf("commit the onboarding files: %w", err)
	}
	if !changed {
		rep.add("onboarding pull request", "ok", "the files are already on %s", info.DefaultBranch)
		return nil
	}
	pr, err := f.CreatePullRequest(ctx, forge.PullRequest{
		Head: OnboardingBranch, Base: info.DefaultBranch, Title: "ci: onboard this repository to the ai-harness",
		Body: onboardingBody(opt, files),
	})
	if err != nil {
		return fmt.Errorf("open the pull request: %w", err)
	}
	rep.PullURL = pr.URL
	rep.add("onboarding pull request", "done", "%s", pr.URL)
	return nil
}

func onboardingBody(opt Options, files map[string]string) string {
	var b strings.Builder
	b.WriteString("Onboards this repository to the [ai-harness](https://git.cbx95.kitesize.fr/homelab/ai-harness): tickets move on the board through status labels, `/ai ask` and `/ai fix` work in comments, and moving a ticket to In Progress has the implementer open a pull request that the reviewer then reviews. See `docs/usage.md` in ai-harness.\n\n")
	b.WriteString("## Files\n\n")
	for _, p := range sortedKeys(files) {
		fmt.Fprintf(&b, "- `%s`\n", p)
	}
	fmt.Fprintf(&b, "\n## Review before merging\n\n- **Checks** in `.ai-harness/project.yaml`: they must pass before an agent's change is pushed. Currently: %s.\n", quoteAll(opt.Checks))
	fmt.Fprintf(&b, "- **Claude credential**: agents run with the `%s` secret (`claude.auth: %s` in the same file).\n", agent.SecretFor(ResolveClaudeAuth(opt.ClaudeAuth)), ResolveClaudeAuth(opt.ClaudeAuth))
	fmt.Fprintf(&b, "- **Harness version**: the workflows run `%s:%s`. Upgrading later means changing that tag.\n", Image, ImageTag(opt))
	b.WriteString("- Merging activates the harness: issue events start runs from the default branch only.\n\n")
	b.WriteString("Generated by `harness onboard`.")
	return b.String()
}

func quoteAll(items []string) string {
	q := make([]string, len(items))
	for i, s := range items {
		q[i] = "`" + s + "`"
	}
	return strings.Join(q, ", ")
}

// projectConfig is the starting .ai-harness/project.yaml: each workflow at its latest version.
func projectConfig(cat workflow.Catalog, opt Options) (project.Config, error) {
	if len(opt.Workflows) == 0 {
		return project.Config{}, errors.New("at least one workflow is required")
	}
	proj := project.Config{DefaultWorkflow: opt.Workflows[0], Enabled: map[string]int{}, Checks: opt.Checks,
		Claude: project.ClaudeSettings{Auth: ResolveClaudeAuth(opt.ClaudeAuth)}}
	for _, name := range opt.Workflows {
		versions := cat.Versions(name)
		if len(versions) == 0 {
			return project.Config{}, fmt.Errorf("workflow %q is not in the catalog", name)
		}
		proj.Enabled[name] = versions[len(versions)-1].Version
	}
	return proj, proj.Validate(cat)
}

// ImageTag is the tag of the agents' image: the release, with the "-go" suffix for the Go toolchain.
func ImageTag(opt Options) string {
	if opt.Toolchain == "go" {
		return opt.ImageTag + "-go"
	}
	return opt.ImageTag
}

type renderData struct {
	Kind                  string // the platform, which the jobs pass on as FORGE_KIND
	App                   bool   // the bot is a GitHub App, whose id and key the jobs pass on
	BaseImage, AgentImage string
	Bot, DefaultBranch    string
	RunsOnAgent           string
	RunsOnSync            string
	RegistryUser          string
	RegistrySecret        string
	ClaudeAuth            string // the credential mode, from project.yaml
	ClaudeSecret          string // the secret and variable that carry it
	Project               project.Config
	Workflows             []workflow.Workflow
}

// Render produces the files of the onboarding pull request, in the platform's CI directory.
func Render(p forge.Platform, cat workflow.Catalog, proj project.Config, opt Options, defaultBranch string) (map[string]string, error) {
	ci := p.CIDir()
	claudeAuth := ResolveClaudeAuth(proj.Claude.Auth)
	if err := agent.CheckAuthMode(claudeAuth); err != nil {
		return nil, fmt.Errorf("claude.auth: %w", err)
	}
	data := renderData{ClaudeAuth: claudeAuth, ClaudeSecret: agent.SecretFor(claudeAuth), Kind: p.Kind(), BaseImage: Image + ":" + opt.ImageTag, AgentImage: Image + ":" + ImageTag(opt), Bot: opt.Bot, DefaultBranch: defaultBranch, Project: proj}
	r, ok := runners[p.Kind()]
	if !ok {
		return nil, fmt.Errorf("no runners for a %s repository", p.Kind())
	}
	data.RunsOnAgent, data.RunsOnSync = r.agent, r.sync
	// On Gitea the bot's token pulls the image too; on GitHub a Gitea registry token does (G15).
	data.RegistryUser, data.RegistrySecret = opt.Bot, "AI_BOT_TOKEN"
	if p.Kind() == forge.KindGitHub {
		data.App = true
		data.RegistryUser, data.RegistrySecret = opt.RegistryUser, RegistrySecret
		if data.RegistryUser == "" {
			data.RegistryUser = DefaultRegistryUser
		}
	}
	for _, name := range proj.EnabledNames() {
		ref, _ := proj.Pin(name)
		w, _ := cat.Get(ref)
		data.Workflows = append(data.Workflows, w)
	}
	files := map[string]string{}
	render := func(path, tmpl string, d any) error {
		t, err := template.New(tmpl).Delims("[[", "]]").Funcs(template.FuncMap{"yamlString": yamlString}).ParseFS(templates, "templates/"+tmpl)
		if err != nil {
			return err
		}
		var b bytes.Buffer
		if err := t.Execute(&b, d); err != nil {
			return fmt.Errorf("render %s: %w", path, err)
		}
		files[path] = b.String()
		return nil
	}
	if err := render(ci+"/workflows/harness.yaml", "harness.yaml.tmpl", data); err != nil {
		return nil, err
	}
	if err := render(ci+"/workflows/agents.yaml", "agents.yaml.tmpl", data); err != nil {
		return nil, err
	}
	if err := render(".ai-harness/project.yaml", "project.yaml.tmpl", data); err != nil {
		return nil, err
	}
	for _, w := range data.Workflows {
		if err := render(ci+"/ISSUE_TEMPLATE/"+w.Name+".md", "issue_template.md.tmpl", w); err != nil {
			return nil, err
		}
	}
	return files, nil
}

// yamlString quotes a value for YAML (double quotes, with \ and " escaped).
func yamlString(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
