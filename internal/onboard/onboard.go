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
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/boardsync"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/tracker"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

//go:embed templates/*
var templates embed.FS

// Image is the runner image repository; onboarded repos pin a version tag of it (D3).
const Image = "git.cbx95.kitesize.fr/ai-bot/harness-runner"

// Secrets every onboarded repository needs, at repository or organisation level.
var Secrets = []string{"AI_BOT_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN"}

// OnboardingBranch carries the onboarding pull request.
const OnboardingBranch = "harness/onboarding"

// RepoInfo describes the repository being onboarded.
type RepoInfo struct {
	FullName      string
	Owner         string
	OwnerIsOrg    bool
	DefaultBranch string
	Private       bool
}

// Forge is the forge seen with the operator's token: the tracker of the repository plus the
// administration onboarding needs. gitea.Client implements it.
type Forge interface {
	tracker.Tracker
	RepoInfo(ctx context.Context) (RepoInfo, error)
	CollaboratorPermission(ctx context.Context, user string) (string, error)
	AddCollaborator(ctx context.Context, user, permission string) error
	// SecretNames lists the repository's secrets, or its organisation's when org is set.
	SecretNames(ctx context.Context, org bool) ([]string, error)
	Variables(ctx context.Context, org bool) (map[string]string, error)
	SetVariable(ctx context.Context, name, value string, exists bool) error
	BranchProtected(ctx context.Context, branch string) (bool, error)
	ProtectBranch(ctx context.Context, branch string, users []string) error
	// FileContent returns a file's content on a branch, or tracker.ErrNotFound.
	FileContent(ctx context.Context, branch, path string) (content, sha string, err error)
	// CommitFiles commits the files on a new branch from base; false when nothing differs.
	CommitFiles(ctx context.Context, base, branch, message string, files map[string]string) (bool, error)
}

// Options are the choices of one onboarding.
type Options struct {
	Bot string
	// Workflows to enable; each is pinned to its latest version in the catalog.
	Workflows []string
	// ImageTag is the harness version the repository pins, for example v0.5.0.
	ImageTag string
	// Toolchain picks the image variant: "go" (Go toolchain) or "base".
	Toolchain string
	// Checks must pass before an agent's change is pushed.
	Checks []string
	// Maintainers may push to and merge into the default branch; AllowedUsers may command agents.
	Maintainers  []string
	AllowedUsers []string
	DryRun       bool
}

// Step is one line of the onboarding report.
type Step struct {
	Name   string
	Status string // "ok" (already in place), "done" (changed now), "todo" (needs the operator), "dry-run"
	Detail string
}

// Report is what an onboarding did and what is left to the operator.
type Report struct {
	Repo     RepoInfo
	Steps    []Step
	PullURL  string
	Registry string // content of projects/<owner>__<name>.yaml in ai-harness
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

// checkImageTag refuses a release older than MultiArchSince. Tags that are not a release
// (main, dev-<branch>) pass: they are built for both architectures.
func checkImageTag(tag string) error {
	var major, minor, patch int
	if n, _ := fmt.Sscanf(tag, "v%d.%d.%d", &major, &minor, &patch); n != 3 {
		return nil
	}
	if major == 0 && minor < 9 {
		return fmt.Errorf("image tag %s is built for arm64 only and the workflows may run agents on amd64: use %s or later", tag, MultiArchSince)
	}
	return nil
}

// Run onboards the repository the forge points at.
func Run(ctx context.Context, f Forge, cat workflow.Catalog, opt Options, operator string) (Report, error) {
	var rep Report
	if err := checkImageTag(opt.ImageTag); err != nil {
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
	files, err := Render(cat, proj, opt, info.DefaultBranch)
	if err != nil {
		return rep, err
	}

	steps := []func(context.Context, Forge, RepoInfo, Options, *Report) error{collaborator, secrets, variables, protection}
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
	rep.Registry = registry(info, opt, proj, rep.PullURL)
	return rep, nil
}

func collaborator(ctx context.Context, f Forge, _ RepoInfo, opt Options, rep *Report) error {
	p, err := f.CollaboratorPermission(ctx, opt.Bot)
	if err != nil {
		return fmt.Errorf("permission of %s: %w", opt.Bot, err)
	}
	if tracker.CanWrite(p) {
		rep.add("bot access", "ok", "%s has %s", opt.Bot, p)
		return nil
	}
	if opt.DryRun {
		rep.add("bot access", "dry-run", "would add %s as a write collaborator (now: %s)", opt.Bot, p)
		return nil
	}
	if err := f.AddCollaborator(ctx, opt.Bot, "write"); err != nil {
		return fmt.Errorf("add %s: %w", opt.Bot, err)
	}
	rep.add("bot access", "done", "added %s as a write collaborator", opt.Bot)
	return nil
}

func secrets(ctx context.Context, f Forge, info RepoInfo, _ Options, rep *Report) error {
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
	for _, s := range Secrets {
		if where := have[s]; where != "" {
			rep.add("secret "+s, "ok", "set at %s level", where)
			continue
		}
		rep.add("secret "+s, "todo", "missing: %s", secretHelp(s, info))
	}
	return nil
}

func secretHelp(name string, info RepoInfo) string {
	where := "the repository's Settings › Actions › Secrets"
	if info.OwnerIsOrg {
		where = fmt.Sprintf("the organisation %s's Settings › Actions › Secrets (shared by all its repositories)", info.Owner)
	}
	switch name {
	case "AI_BOT_TOKEN":
		return fmt.Sprintf("add a token of the bot (scopes write:repository, write:issue, read:user, read:package) in %s; see docs/onboarding.md", where)
	default:
		return fmt.Sprintf("add the Claude token from `claude setup-token` (one line, 108 characters) in %s", where)
	}
}

func variables(ctx context.Context, f Forge, _ RepoInfo, opt Options, rep *Report) error {
	vars, err := f.Variables(ctx, false)
	if err != nil {
		return fmt.Errorf("list variables: %w", err)
	}
	want := map[string]string{"HARNESS_BOT_LOGIN": opt.Bot, "HARNESS_ALLOWED_USERS": strings.Join(opt.AllowedUsers, ",")}
	for _, name := range []string{"HARNESS_BOT_LOGIN", "HARNESS_ALLOWED_USERS"} {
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

func protection(ctx context.Context, f Forge, info RepoInfo, opt Options, rep *Report) error {
	ok, err := f.BranchProtected(ctx, info.DefaultBranch)
	if err != nil {
		return fmt.Errorf("branch protections: %w", err)
	}
	switch {
	case ok:
		rep.add("branch protection", "ok", "%s already has a protection rule (left as is)", info.DefaultBranch)
	case opt.DryRun:
		rep.add("branch protection", "dry-run", "would protect %s: push and merge by %s only", info.DefaultBranch, strings.Join(opt.Maintainers, ", "))
	default:
		if err := f.ProtectBranch(ctx, info.DefaultBranch, opt.Maintainers); err != nil {
			return fmt.Errorf("protect %s: %w", info.DefaultBranch, err)
		}
		rep.add("branch protection", "done", "%s: push and merge by %s only; the bot pushes ai/* branches", info.DefaultBranch, strings.Join(opt.Maintainers, ", "))
	}
	return nil
}

func labelsAndBoards(ctx context.Context, f Forge, cat workflow.Catalog, proj project.Config, opt Options, rep *Report) error {
	if opt.DryRun {
		rep.add("labels and boards", "dry-run", "would create %d labels and %d board(s)", len(boardsync.LabelSpecs(cat, proj)), len(boardsync.BoardSpecs(cat, proj)))
		return nil
	}
	svc := boardsync.New(f, cat, proj, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := svc.SyncLabels(ctx); err != nil {
		return fmt.Errorf("labels: %w", err)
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

func pullRequest(ctx context.Context, f Forge, info RepoInfo, opt Options, files map[string]string, rep *Report) error {
	if pr, err := f.FindPullRequest(ctx, OnboardingBranch); err == nil {
		rep.PullURL = pr.URL
		rep.add("onboarding pull request", "ok", "already open: %s", pr.URL)
		return nil
	} else if !errors.Is(err, tracker.ErrNotFound) {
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
	pr, err := f.CreatePullRequest(ctx, tracker.PullRequest{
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
	fmt.Fprintf(&b, "- **Harness version**: the workflows run `%s:%s`. Upgrading later means changing that tag.\n", Image, imageTag(opt))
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
	proj := project.Config{DefaultWorkflow: opt.Workflows[0], Enabled: map[string]int{}, Checks: opt.Checks}
	for _, name := range opt.Workflows {
		versions := cat.Versions(name)
		if len(versions) == 0 {
			return project.Config{}, fmt.Errorf("workflow %q is not in the catalog", name)
		}
		proj.Enabled[name] = versions[len(versions)-1].Version
	}
	return proj, proj.Validate(cat)
}

func imageTag(opt Options) string {
	if opt.Toolchain == "go" {
		return opt.ImageTag + "-go"
	}
	return opt.ImageTag
}

type renderData struct {
	BaseImage, AgentImage string
	Bot, DefaultBranch    string
	Project               project.Config
	Workflows             []workflow.Workflow
}

// Render produces the files of the onboarding pull request.
func Render(cat workflow.Catalog, proj project.Config, opt Options, defaultBranch string) (map[string]string, error) {
	data := renderData{BaseImage: Image + ":" + opt.ImageTag, AgentImage: Image + ":" + imageTag(opt), Bot: opt.Bot, DefaultBranch: defaultBranch, Project: proj}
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
	if err := render(".gitea/workflows/harness.yaml", "harness.yaml.tmpl", data); err != nil {
		return nil, err
	}
	if err := render(".gitea/workflows/agents.yaml", "agents.yaml.tmpl", data); err != nil {
		return nil, err
	}
	if err := render(".ai-harness/project.yaml", "project.yaml.tmpl", data); err != nil {
		return nil, err
	}
	for _, w := range data.Workflows {
		if err := render(".gitea/ISSUE_TEMPLATE/"+w.Name+".md", "issue_template.md.tmpl", w); err != nil {
			return nil, err
		}
	}
	return files, nil
}

// yamlString quotes a value for YAML (double quotes, with \ and " escaped).
func yamlString(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}

func registry(info RepoInfo, opt Options, proj project.Config, pullURL string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Onboarded by `harness onboard` (docs/onboarding.md). One file per onboarded repository.\n")
	fmt.Fprintf(&b, "repository: %s\nonboarded: %s\nimage: %s:%s\nworkflows:\n", info.FullName, time.Now().UTC().Format("2006-01-02"), Image, imageTag(opt))
	for _, n := range proj.EnabledNames() {
		fmt.Fprintf(&b, "  %s: %d\n", n, proj.Enabled[n])
	}
	fmt.Fprintf(&b, "maintainers: [%s]\nallowed_users: [%s]\n", strings.Join(opt.Maintainers, ", "), strings.Join(opt.AllowedUsers, ", "))
	if pullURL != "" {
		fmt.Fprintf(&b, "onboarding_pull_request: %s\n", pullURL)
	}
	return b.String()
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
