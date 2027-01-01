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
	"regexp"
	"sort"
	"strconv"
	"strings"
	"text/template"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/boardsync"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/sandbox"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

//go:embed templates/*
var templates embed.FS

// DefaultDownloadURL is where the releases of the harness are downloaded from: the base of
// <base>/<version>/<file>. The generated workflows and release/install.sh share it, and a test
// checks they agree. HARNESS_DOWNLOAD_URL replaces it with a mirror that keeps the layout.
const DefaultDownloadURL = "https://git.cbx95.kitesize.fr/homelab/ai-harness/releases/download"

// DownloadTokenSecret is the optional Actions secret of a read-only token of the release host, for a
// host that requires sign-in. The install step alone reads it.
const DownloadTokenSecret = "HARNESS_DOWNLOAD_TOKEN"

// SecretsFor lists the secrets an onboarded repository's jobs need, at repository or organisation
// level: on Gitea, the bot's token; on GitHub, the GitHub App's key; and the Claude credential of
// the repository's claude.auth (empty means the default, oauth_token). DownloadTokenSecret is
// optional and not listed.
func SecretsFor(kind, claudeAuth string) []string {
	claude := agent.SecretFor(ResolveClaudeAuth(claudeAuth))
	if kind == forge.KindGitHub {
		return []string{"AI_BOT_APP_KEY", claude}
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

// OnboardingBranch carries the onboarding pull request.
const OnboardingBranch = "harness/onboarding"

// Options are the choices of one onboarding.
type Options struct {
	Bot string
	// AppID is, on GitHub, the GitHub App the bot is: the jobs read it from the AI_BOT_APP_ID
	// variable (G14).
	AppID string
	// Workflows to enable; each follows its latest version (ReadsLatest).
	Workflows []string
	// Version is the harness release the repository installs, for example v0.14.0.
	Version string
	// Sums finds the checksum of the release, which Run writes into the workflows (HARNESS_SHA256SUMS).
	Sums ReleaseSums
	// SumsSHA256 is that checksum, when it is already known; Render reads it. Run sets it from Sums.
	SumsSHA256 string
	// Runners are written into project.yaml, and the workflows follow them.
	Runners project.Runners
	// Checks must pass before an agent's change is pushed; a Go repository that gave none gets GoChecks.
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

// InstallSince is the first release the generated workflows work with: it ships install.sh, and its
// engine installs the Claude Code CLI when an agent needs it (HARNESS_INSTALL_CLAUDE). With v0.14.0
// the agent job would have no CLI; an older release has no install.sh either.
const InstallSince = "v0.14.1"

var releaseVersion = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// LastNumbered is the last release whose engine reads only numbers in workflows.enabled, and whose
// onboarding wrote them there. A number under a later release is a pin somebody chose.
const LastNumbered = "v0.15.1"

// ReadsLatest reports whether the engine of a release reads `latest` in workflows.enabled: a release
// after LastNumbered. Anything that is not a release does not.
func ReadsLatest(version string) bool { return Newer(version, LastNumbered) }

// LastWithoutProposals is the last release that cannot propose its own upgrade: its engine has no
// new-release command, so a repository that installs it gets no upgrade workflow.
const LastWithoutProposals = "v0.15.2"

// LastWithoutOptions is the last release whose engine refuses runners.agent.options.
const LastWithoutOptions = "v0.16.0"

// LastWithoutPlan is the last release whose engine has no `harness dispatch --plan`: a repository that
// installs it gets an agents workflow with no decision job (#712).
const LastWithoutPlan = "v0.21.0"

// LastWithoutTimeout is the last release whose engine refuses runners.agent.timeout (#719).
const LastWithoutTimeout = "v0.21.0"

// LastWithoutCIWorkflows is the last release whose engine refuses ci_workflows (#794).
const LastWithoutCIWorkflows = "v0.24.0"

// FirstWithTimeout and FirstWithCIWorkflows are the releases that follow LastWithoutTimeout and
// LastWithoutCIWorkflows: the oldest ones that read the key.
const (
	FirstWithTimeout     = "v0.22.0"
	FirstWithCIWorkflows = "v0.25.0"
)

// VersionEnv is the variable of a generated job that names the release it installs.
const VersionEnv = "HARNESS_VERSION"

// Newer reports whether version is a release after than; false when either is not a release.
func Newer(version, than string) bool {
	a, b := releaseVersion.FindStringSubmatch(version), releaseVersion.FindStringSubmatch(than)
	if a == nil || b == nil {
		return false
	}
	for i := 1; i < len(a); i++ {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return false
}

// CheckVersion refuses a version that cannot be installed: one that is not a release (vMAJOR.MINOR.PATCH,
// as install.sh requires) or that predates InstallSince.
func CheckVersion(version string) error {
	m := releaseVersion.FindStringSubmatch(version)
	if m == nil {
		return fmt.Errorf("version %q is not a release (vMAJOR.MINOR.PATCH): the workflows install a published release", version)
	}
	var have, since [3]int
	for i := range have {
		have[i], _ = strconv.Atoi(m[i+1])
	}
	_, _ = fmt.Sscanf(InstallSince, "v%d.%d.%d", &since[0], &since[1], &since[2])
	for i := range have {
		if have[i] != since[i] {
			if have[i] > since[i] {
				return nil
			}
			return fmt.Errorf("version %s is too old for the workflows harness onboard writes (they need its install.sh, and an engine that installs the Claude Code CLI): use %s or later", version, InstallSince)
		}
	}
	return nil
}

// ReleaseSums finds the checksum a release's workflows pin.
type ReleaseSums interface {
	// SumsSHA256 returns the SHA-256, in hex, of harness_<version>_checksums.txt, read from the
	// release host. The error names what it could not read.
	SumsSHA256(ctx context.Context, version string) (string, error)
}

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// PinSums asks the finder for the release's checksum and checks its shape.
func PinSums(ctx context.Context, sums ReleaseSums, version string) (string, error) {
	if sums == nil {
		return "", errors.New("no way to read the release's checksum file (Options.Sums is not set)")
	}
	sum, err := sums.SumsSHA256(ctx, version)
	if err != nil {
		return "", fmt.Errorf("pin the checksum file of %s: %w", version, err)
	}
	sum = strings.ToLower(strings.TrimSpace(sum))
	if !sha256Hex.MatchString(sum) {
		return "", fmt.Errorf("pin the checksum file of %s: %q is not a SHA-256", version, sum)
	}
	return sum, nil
}

// GoChecks are the default checks of a Go repository.
var GoChecks = []string{`test -z "$(gofmt -l .)"`, "go vet ./...", "go test ./..."}

// IsGo reports whether the branch has a go.mod.
func IsGo(ctx context.Context, f forge.Files, branch string) (bool, error) {
	_, _, err := f.FileContent(ctx, branch, "go.mod")
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, forge.ErrNotFound):
		return false, nil
	}
	return false, fmt.Errorf("look for go.mod on %s: %w", branch, err)
}

// DefaultChecks is the checks given, or GoChecks for a Go repository that gave none.
func DefaultChecks(checks []string, isGo bool) []string {
	if len(checks) == 0 && isGo {
		return GoChecks
	}
	return checks
}

// Run onboards the repository the forge points at.
func Run(ctx context.Context, f forge.Admin, cat workflow.Catalog, opt Options, operator string) (Report, error) {
	var rep Report
	if err := CheckVersion(opt.Version); err != nil {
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
	isGo, err := IsGo(ctx, f, info.DefaultBranch)
	if err != nil {
		return rep, err
	}
	opt.Checks = DefaultChecks(opt.Checks, isGo)
	proj, err := projectConfig(cat, opt)
	if err != nil {
		return rep, err
	}
	if err := runnerNote(proj, isGo, opt, &rep); err != nil {
		return rep, err
	}
	if opt.SumsSHA256 == "" {
		if opt.SumsSHA256, err = pinRelease(ctx, opt, &rep); err != nil {
			return rep, err
		}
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

// pinRelease reads the checksum of the release and reports it. Reading changes nothing, so a dry
// run does it too: it proves the release can be fetched.
func pinRelease(ctx context.Context, opt Options, rep *Report) (string, error) {
	sum, err := PinSums(ctx, opt.Sums, opt.Version)
	if err != nil {
		return "", err
	}
	if opt.DryRun {
		rep.add("release checksum", "dry-run", "would write HARNESS_SHA256SUMS=%s into the workflows (the SHA-256 of harness_%s_checksums.txt)", sum, opt.Version)
		return sum, nil
	}
	rep.add("release checksum", "ok", "HARNESS_SHA256SUMS=%s in the workflows (the SHA-256 of harness_%s_checksums.txt)", sum, opt.Version)
	return sum, nil
}

// runnerNote tells, in a dry run, what the agent job will run on, and warns when a Go repository's
// agent job brings no Go: the runner must have it.
func runnerNote(proj project.Config, isGo bool, opt Options, rep *Report) error {
	if !opt.DryRun {
		return nil
	}
	agentRunner := proj.AgentRunner()
	rep.add("agent runner", "dry-run", "the agent job runs on %s%s", strings.Join(agentRunner.RunsOn, ", "), inContainer(agentRunner.Container))
	if isGo && agentRunner.Container == "" {
		rep.add("agent toolchain", "dry-run", "the repository has a go.mod, and the agent job runs on the runner itself: the runner must have Go, or set --agent-container (for example golang:1.27) or --setup")
	}
	return nil
}

func inContainer(image string) string {
	if image == "" {
		return ""
	}
	return " in the container " + image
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
// needs, and so does a merge that carries a workflow file, such as the trunk's into a parent branch
// (#737). It is a to-do, never a failure: a repository without the permission works, and only those
// pushes are refused. A Gitea bot's token needs nothing, so nothing is reported there.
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
		rep.add(name, "todo", "the App lacks the Workflows permission (read and write), so `/ai apply-ci` cannot push workflow files, and a part of a split ticket whose blocker's work is missing from its parent branch cannot start when the default branch changed one, until it is granted; see docs/onboarding.md")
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
		rep.add("secret "+s, "todo", "missing: %s", secretHelp(s, info))
	}
	// Optional: never a to-do. Only a host that requires sign-in needs it.
	if where := have[DownloadTokenSecret]; where != "" {
		rep.add("secret "+DownloadTokenSecret, "ok", "set at %s level: the install step sends it on the release downloads", where)
	} else {
		rep.add("secret "+DownloadTokenSecret, "ok", "not set (optional): add a read-only token of the release host only if it requires sign-in; see docs/onboarding.md")
	}
	return nil
}

func secretHelp(name string, info forge.RepoInfo) string {
	where := "the repository's Settings › Actions › Secrets"
	if info.OwnerIsOrg {
		where = fmt.Sprintf("the organisation %s's Settings › Actions › Secrets (shared by all its repositories)", info.Owner)
	}
	switch name {
	case "AI_BOT_TOKEN":
		return fmt.Sprintf("add a token of the bot (scopes write:repository, write:issue, read:user) in %s; see docs/onboarding.md", where)
	case "AI_BOT_APP_KEY":
		return fmt.Sprintf("add the bot App's private key (the whole .pem file) in %s; see docs/onboarding.md", where)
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
			// merges nothing but its own upgrade, and only under upgrades: auto, and agents never hold
			// the token; the protection is a second line.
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
	runner, sync := opt.projectRunners()
	fmt.Fprintf(&b, "- **Runners**: agents run on %s%s and board sync on %s%s (`runners` in the same file). The jobs install the harness; the runners need sh, curl, tar, git and sha256sum or shasum.\n",
		strings.Join(runner.RunsOn, ", "), inContainer(runner.Container), strings.Join(sync.RunsOn, ", "), inContainer(sync.Container))
	fmt.Fprintf(&b, "- **Harness version**: the workflows install `%s` from its release and check it against the checksum pinned in `HARNESS_SHA256SUMS`. Upgrading later means `harness upgrade`.\n", opt.Version)
	if Newer(opt.Version, LastWithoutProposals) {
		b.WriteString("- **Upgrades**: every half hour, `harness-upgrade.yaml` looks for a newer release and opens a pull request to move to it; you merge it or close it. `upgrades: off` in `.ai-harness/project.yaml` stops that.\n")
	}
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

// projectConfig is the starting .ai-harness/project.yaml: each workflow follows its latest version,
// or has that version's number when the installed release reads only numbers.
func projectConfig(cat workflow.Catalog, opt Options) (project.Config, error) {
	if len(opt.Workflows) == 0 {
		return project.Config{}, errors.New("at least one workflow is required")
	}
	proj := project.Config{DefaultWorkflow: opt.Workflows[0], Enabled: map[string]int{}, Checks: opt.Checks,
		Claude: project.ClaudeSettings{Auth: ResolveClaudeAuth(opt.ClaudeAuth)}, Runners: opt.Runners}
	for _, name := range opt.Workflows {
		proj.Enabled[name] = project.LatestVersion
	}
	proj, err := proj.Resolve(cat)
	if err != nil {
		return project.Config{}, err
	}
	if !ReadsLatest(opt.Version) {
		proj.Latest = nil
	}
	return proj, nil
}

// projectRunners are the runners project.yaml will name, with the defaults applied.
func (o Options) projectRunners() (agent, sync project.Runner) {
	c := project.Config{Runners: o.Runners}
	return c.AgentRunner(), c.SyncRunner()
}

// runnerView is a job's runner as the templates write it.
type runnerView struct {
	RunsOn    string // a YAML value: a label, or a flow list of them
	Container string
	// SetupBlock is the setup commands, indented as the lines of a `run: |` block of a step.
	SetupBlock string
	HasSetup   bool
	// InstallSandbox has the agent job install bubblewrap on the runner, with no kernel setting
	// changed: a GitHub-hosted Ubuntu runner with no container (TD-5 as decided after S-2).
	InstallSandbox bool
	// ContainerOptions are the docker options of the job container: runners.agent.options, else the
	// unconfined set of
	// internal/sandbox/container-options on a GitHub-hosted Ubuntu runner (O-9, EC-17), else none.
	ContainerOptions string
	// OwnOptions are runners.agent.options, as project.yaml writes them.
	OwnOptions string
}

// githubHosted matches the label of a GitHub-hosted Ubuntu runner, the one runner S-2 measured.
var githubHosted = regexp.MustCompile(`^ubuntu-(latest|[0-9]+\.[0-9]+)(-arm)?$`)

// HostedRunner tells whether the labels of a job select a runner that the platform of kind hosts itself:
// one label of a GitHub-hosted Ubuntu runner, on GitHub. Elsewhere the same label names a runner of the
// instance.
func HostedRunner(kind string, labels []string) bool {
	return kind == forge.KindGitHub && len(labels) == 1 && githubHosted.MatchString(labels[0])
}

// withSandbox fills in what the agent job of kind needs for the sandbox to start on r. Only a
// GitHub-hosted Ubuntu runner is known: on it, the job installs bubblewrap, or, in a job container,
// runs it with the options S-2 measured. Anywhere else the runner or its image provides bwrap and user
// namespaces (docs/onboarding.md), and the probe fails closed, naming the fix, when they lack.
// The repository's own runners.agent.options replace the options.
func (v runnerView) withSandbox(kind string, r project.Runner) (runnerView, error) {
	if r.Options != "" {
		v.ContainerOptions = r.Options
		return v, nil
	}
	if !HostedRunner(kind, r.RunsOn) {
		return v, nil
	}
	if r.Container == "" {
		v.InstallSandbox = true
		return v, nil
	}
	opts, err := sandbox.ContainerOptions(sandbox.Unconfined)
	if err != nil {
		return v, fmt.Errorf("the agent job's container options: %w", err)
	}
	v.ContainerOptions = opts
	return v, nil
}

// ContainerOptions are the docker options Render gives the agent job's container on the platform.
func ContainerOptions(kind string, r project.Runner) (string, error) {
	v, err := runnerView{}.withSandbox(kind, r)
	return v.ContainerOptions, err
}

func newRunnerView(r project.Runner) runnerView {
	v := runnerView{RunsOn: yamlLabels(r.RunsOn), Container: r.Container, OwnOptions: r.Options, HasSetup: len(r.Setup) > 0}
	var lines []string
	for _, cmd := range r.Setup {
		for _, l := range strings.Split(strings.TrimRight(cmd, "\n"), "\n") {
			if l != "" {
				l = setupIndent + l
			}
			lines = append(lines, l)
		}
	}
	v.SetupBlock = strings.Join(lines, "\n")
	return v
}

// setupIndent is the indent of the lines of the setup step's script in agents.yaml.tmpl.
const setupIndent = "          "

type renderData struct {
	Kind           string // the platform, which the jobs pass on as FORGE_KIND
	App            bool   // the bot is a GitHub App, whose id and key the jobs pass on
	DefaultBranch  string
	Agent, Sync    runnerView
	Plan           bool   // the release can decide whether work is due, on the sync runner
	ClaudeAuth     string // the credential mode, from project.yaml
	ClaudeSecret   string // the secret and variable that carry it
	Version        string // the release the jobs install
	SumsSHA256     string // the SHA-256 of that release's checksum file
	DownloadURL    string // the default of HARNESS_DOWNLOAD_URL
	DownloadSecret string // the optional secret of the install step
	Project        project.Config
	Workflows      []workflow.Workflow

	// AgentMinutes is the time limit of the agents job in force, for its timeout-minutes and, when
	// runners.agent.timeout is set, the --job-timeout of its command.
	AgentMinutes int
	// LastWithoutTimeout is the constant of that name, for the commented key of project.yaml.
	LastWithoutTimeout string
	// LastWithoutCIWorkflows is the constant of that name, for the commented key of project.yaml.
	LastWithoutCIWorkflows string
}

// Render produces the files of the onboarding pull request, in the platform's CI directory. The
// jobs run where project.yaml's runners say and install opt.Version, whose checksum file must
// have the digest opt.SumsSHA256. For a release after LastWithoutRecord, RecordFile records the others.
func Render(p forge.Platform, cat workflow.Catalog, proj project.Config, opt Options, defaultBranch string) (map[string]string, error) {
	ci := p.CIDir()
	claudeAuth := ResolveClaudeAuth(proj.Claude.Auth)
	if err := agent.CheckAuthMode(claudeAuth); err != nil {
		return nil, fmt.Errorf("claude.auth: %w", err)
	}
	if !releaseVersion.MatchString(opt.Version) {
		return nil, fmt.Errorf("version %q is not a release (vMAJOR.MINOR.PATCH)", opt.Version)
	}
	if !sha256Hex.MatchString(opt.SumsSHA256) {
		return nil, fmt.Errorf("the checksum of %s is not pinned: %q is not a SHA-256", opt.Version, opt.SumsSHA256)
	}
	if proj.Runners.Agent.Options != "" && !Newer(opt.Version, LastWithoutOptions) {
		return nil, fmt.Errorf("runners.agent.options needs a release after %s: %s refuses the key", LastWithoutOptions, opt.Version)
	}
	if proj.Runners.Agent.Timeout != 0 && !Newer(opt.Version, LastWithoutTimeout) {
		return nil, fmt.Errorf("runners.agent.timeout needs a release after %s: %s refuses the key", LastWithoutTimeout, opt.Version)
	}
	if len(proj.CIWorkflows) > 0 && !Newer(opt.Version, LastWithoutCIWorkflows) {
		return nil, fmt.Errorf("ci_workflows needs a release after %s: %s refuses the key", LastWithoutCIWorkflows, opt.Version)
	}
	data := renderData{AgentMinutes: int(proj.AgentJobTimeout() / time.Minute), LastWithoutTimeout: LastWithoutTimeout,
		LastWithoutCIWorkflows: LastWithoutCIWorkflows, ClaudeAuth: claudeAuth, ClaudeSecret: agent.SecretFor(claudeAuth), Kind: p.Kind(), DefaultBranch: defaultBranch, Project: proj,
		Agent: newRunnerView(proj.AgentRunner()), Sync: newRunnerView(proj.SyncRunner()),
		Version: opt.Version, SumsSHA256: opt.SumsSHA256, DownloadURL: DefaultDownloadURL, DownloadSecret: DownloadTokenSecret,
		App: p.Kind() == forge.KindGitHub, Plan: Newer(opt.Version, LastWithoutPlan)}
	var err error
	if data.Agent, err = data.Agent.withSandbox(p.Kind(), proj.AgentRunner()); err != nil {
		return nil, err
	}
	for _, name := range proj.EnabledNames() {
		ref, _ := proj.Pin(name)
		w, _ := cat.Get(ref)
		data.Workflows = append(data.Workflows, w)
	}
	files := map[string]string{}
	render := func(path, tmpl string, d any) error {
		t, err := template.New(tmpl).Delims("[[", "]]").Funcs(template.FuncMap{"yamlString": yamlString}).ParseFS(templates, "templates/"+tmpl, "templates/install_step.tmpl")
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
	if Newer(opt.Version, LastWithoutProposals) {
		if err := render(ci+"/workflows/harness-upgrade.yaml", "upgrade.yaml.tmpl", data); err != nil {
			return nil, err
		}
	}
	if err := render(projectFile, "project.yaml.tmpl", data); err != nil {
		return nil, err
	}
	for _, w := range data.Workflows {
		if err := render(ci+"/ISSUE_TEMPLATE/"+w.Name+".md", "issue_template.md.tmpl", w); err != nil {
			return nil, err
		}
	}
	if Newer(opt.Version, LastWithoutRecord) {
		files[RecordFile] = record(files)
	}
	return files, nil
}

var plainLabel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// yamlLabels writes runner labels as a YAML value: a plain label for one, a flow list for several.
func yamlLabels(labels []string) string {
	q := make([]string, len(labels))
	for i, l := range labels {
		q[i] = l
		if !plainLabel.MatchString(l) {
			q[i] = yamlString(l)
		}
	}
	if len(q) == 1 {
		return q[0]
	}
	return "[" + strings.Join(q, ", ") + "]"
}

// yamlString quotes a value for YAML (double quotes, with \ and " escaped).
func yamlString(s string) string {
	s = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`).Replace(s)
	return `"` + s + `"`
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
