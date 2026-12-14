package onboardreq

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/boardsync"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// Forge is ai-harness as the bot sees it: the roles the requests need.
type Forge interface {
	forge.Issues
	forge.Comments
	forge.PullRequests
	forge.Files
	forge.Platform
}

// Publisher writes a file on a branch of ai-harness, made again from base, as the bot.
type Publisher interface {
	Publish(ctx context.Context, base, branch, message, path, content string) error
}

// Targets are the platforms a repository can be onboarded on, with the operator's credentials for
// each. The credentials are used against the target only, never on ai-harness.
type Targets interface {
	// Missing names the secrets and variables the platform needs that are not set; empty when the
	// platform can be reached.
	Missing(platform string) []string
	// Open returns the repository on the platform, as the operator.
	Open(platform, repo string) (forge.Admin, error)
	// AppID is the id of the GitHub App that is the bot on the platform; empty when it has none.
	AppID(platform string) string
	// Secrets are the values that must never be written anywhere.
	Secrets() []string
}

// Event is what started a run.
type Event struct {
	Issue int64
	// Comment is the id of the `/onboard` comment; zero for a newly opened issue.
	Comment int64
	// Opener is who opened the issue, for a new issue.
	Opener string
}

// Service answers the requests of ai-harness.
type Service struct {
	T         Forge
	Publisher Publisher
	Targets   Targets
	// BotFor names the bot account onboarding sets up on the target.
	BotFor  func(context.Context, forge.Admin) (string, error)
	Catalog workflow.Catalog
	// Bot is the account ai-harness comments as; its own comments never start a run.
	Bot string
	// AllowedUsers are HARNESS_ALLOWED_USERS of ai-harness; its owner is allowed too.
	AllowedUsers []string
	// ImageTag is the harness version a request pins when it names none.
	ImageTag string
	// RunURL links the log of the run.
	RunURL string
	Log    *slog.Logger
}

// call is one event being handled.
type call struct {
	ev      Event
	author  string
	command string // the subcommand, or "new" for a new request
	req     Request
}

// Handle answers an event of an issue: a new request, or a `/onboard` comment. It posts one reply
// and returns nil, except when the run failed: the reply then carries the error, which is returned
// too, so the job fails.
func (s *Service) Handle(ctx context.Context, ev Event) error {
	issue, err := s.T.GetIssue(ctx, ev.Issue)
	if err != nil {
		return fmt.Errorf("read #%d: %w", ev.Issue, err)
	}
	c := &call{ev: ev, author: ev.Opener, command: "new"}
	if ev.Comment != 0 {
		comment, err := s.comment(ctx, ev)
		if err != nil {
			return err
		}
		sub, ok := ParseCommand(comment.Body)
		if !ok {
			s.Log.Info("not an onboarding command", "issue", ev.Issue, "outcome", "ignored")
			return nil
		}
		c.author, c.command = comment.Author, sub
	}
	var problems []string
	var isRequest bool
	c.req, problems, isRequest = Parse(issue.Body, s.Catalog, s.ImageTag)
	outcome, err := s.dispatch(ctx, c, issue, problems, isRequest)
	// The request text is a user's: it is logged through the same filter as the replies.
	log := s.Log.With("issue", ev.Issue, "repo", s.redact(c.req.Repo), "platform", s.redact(c.req.Platform),
		"command", s.redact(c.command), "author", s.redact(c.author), "outcome", outcome)
	if err != nil {
		log.Error("onboarding request failed", "error", s.redact(err.Error()))
		return err
	}
	log.Info("onboarding request handled")
	return nil
}

func (s *Service) comment(ctx context.Context, ev Event) (forge.Comment, error) {
	comments, err := s.T.ListComments(ctx, ev.Issue)
	if err != nil {
		return forge.Comment{}, fmt.Errorf("list comments of #%d: %w", ev.Issue, err)
	}
	for _, c := range comments {
		if c.ID == ev.Comment {
			return c, nil
		}
	}
	return forge.Comment{}, fmt.Errorf("comment %d of #%d: %w", ev.Comment, ev.Issue, forge.ErrNotFound)
}

// dispatch decides what an event gets, and returns the outcome for the log.
func (s *Service) dispatch(ctx context.Context, c *call, issue forge.Issue, problems []string, isRequest bool) (string, error) {
	switch {
	case !issue.HasLabel(boardsync.IgnoreLabel):
		return "ignored", nil
	case s.Bot != "" && strings.EqualFold(c.author, s.Bot):
		return "ignored", nil
	case c.command == "new" && !isRequest:
		// The digest and other harness/ignore issues: nothing to do.
		return "ignored", nil
	case !s.allowed(c.author):
		return "not-allowed", s.reply(ctx, c, "You are not allowed to onboard repositories: only the owner of ai-harness and the users of its `HARNESS_ALLOWED_USERS` are. Nothing ran.")
	case c.command != "new" && c.command != "dry-run" && c.command != "apply":
		return "unknown-command", s.reply(ctx, c, "Unknown command. Use `/onboard dry-run` to see what would change, or `/onboard apply` to onboard the repository. Nothing ran.")
	case !isRequest:
		return "not-a-request", s.reply(ctx, c, "This issue is not an onboarding request: it lacks the `platform` and `repository` options. Open one from the *Onboard repository* issue template. Nothing ran.")
	case len(problems) > 0:
		return "invalid-request", s.reply(ctx, c, "The request is not valid, so nothing reached the repository:\n\n- "+strings.Join(problems, "\n- ")+"\n\nEdit the issue, then post `/onboard dry-run`.")
	case c.req.Platform == forge.KindGitea && strings.EqualFold(c.req.Repo, s.T.Repo()):
		return "self", s.reply(ctx, c, fmt.Sprintf("`%s` is ai-harness itself: it is onboarded by hand, see `docs/onboarding.md` (ai-harness itself). Nothing ran.", c.req.Repo))
	}
	if missing := s.Targets.Missing(c.req.Platform); len(missing) > 0 {
		return "missing-credentials", s.reply(ctx, c, "A credential the "+c.req.Platform+" platform needs is not set on ai-harness, so nothing ran. Missing: `"+strings.Join(missing, "`, `")+"`. See `docs/onboarding.md`.")
	}
	return s.execute(ctx, c)
}

// allowed is the rule of `/ai` commands without the fallback to users with write access: the run
// holds an admin token.
func (s *Service) allowed(user string) bool {
	if user == "" {
		return false
	}
	if owner, _, _ := strings.Cut(s.T.Repo(), "/"); strings.EqualFold(user, owner) {
		return true
	}
	for _, u := range s.AllowedUsers {
		if u = strings.TrimSpace(u); u != "" && strings.EqualFold(u, user) {
			return true
		}
	}
	return false
}

// execute runs the onboarding of the target: a dry run, then, on apply, the onboarding itself and
// the registry pull request. The reply holds every report.
func (s *Service) execute(ctx context.Context, c *call) (string, error) {
	var parts []string
	failed := func(err error) (string, error) {
		err = fmt.Errorf("onboard %s: %w", c.req.Repo, err)
		parts = append(parts, "### Failed\n\n"+s.redact(err.Error()))
		return "failed", errors.Join(err, s.reply(ctx, c, parts...))
	}
	adm, err := s.Targets.Open(c.req.Platform, c.req.Repo)
	if err != nil {
		return failed(fmt.Errorf("open the repository: %w", err))
	}
	opt, operator, err := s.options(ctx, adm, c.req)
	if err != nil {
		return failed(err)
	}
	opt.DryRun = true
	dry, err := onboard.Run(ctx, adm, s.Catalog, opt, operator)
	parts = append(parts, section("Dry run", dry))
	if err != nil {
		return failed(fmt.Errorf("dry run: %w", err))
	}
	if c.command != "apply" {
		if t := todo(dry); t != "" {
			parts = append(parts, t)
		}
		parts = append(parts, "Nothing changed. Post `/onboard apply` to onboard the repository.")
		return "dry-run", s.reply(ctx, c, parts...)
	}
	opt.DryRun = false
	applied, err := onboard.Run(ctx, adm, s.Catalog, opt, operator)
	parts = append(parts, section("Apply", applied))
	if err != nil {
		return failed(fmt.Errorf("apply: %w", err))
	}
	registry, err := s.registry(ctx, c, applied)
	if err != nil {
		return failed(fmt.Errorf("registry: %w", err))
	}
	if t := todo(applied); t != "" {
		parts = append(parts, t)
	}
	parts = append(parts, "### Registry\n\n"+registry)
	return "applied", s.reply(ctx, c, parts...)
}

// options reads the target and turns the request into the options of `harness onboard`, with the
// same defaults.
func (s *Service) options(ctx context.Context, adm forge.Admin, req Request) (onboard.Options, string, error) {
	operator, err := adm.Login(ctx)
	if err != nil {
		return onboard.Options{}, "", fmt.Errorf("log in to %s: %w", req.Platform, err)
	}
	info, err := adm.RepoInfo(ctx)
	if err != nil {
		return onboard.Options{}, "", fmt.Errorf("read %s: %w", req.Repo, err)
	}
	bot, err := s.BotFor(ctx, adm)
	if err != nil {
		return onboard.Options{}, "", err
	}
	toolchain, err := onboard.ResolveToolchain(ctx, adm, info.DefaultBranch, req.Toolchain)
	if err != nil {
		return onboard.Options{}, "", err
	}
	opt := onboard.Options{
		Bot: bot, RegistryUser: onboard.DefaultRegistryUser,
		Workflows: req.Workflows, ImageTag: req.ImageTag, Toolchain: toolchain,
		Checks:      onboard.DefaultChecks(req.Checks, toolchain),
		Maintainers: req.Maintainers, AllowedUsers: req.AllowedUsers,
		AppID: s.Targets.AppID(req.Platform),
	}
	return opt, operator, nil
}

// registry opens or updates the pull request that registers the repository in ai-harness, as the
// bot, and returns what to tell about it. The file is built from the default branch, never from an
// open registry branch.
func (s *Service) registry(ctx context.Context, c *call, rep onboard.Report) (string, error) {
	name := strings.ReplaceAll(rep.Repo.FullName, "/", "__")
	path, branch := "projects/"+name+".yaml", "onboard/"+name
	base, err := s.T.DefaultBranch(ctx)
	if err != nil {
		return "", fmt.Errorf("default branch of ai-harness: %w", err)
	}
	content := rep.Registry
	existing, _, err := s.T.FileContent(ctx, base, path)
	exists := err == nil
	switch {
	case exists:
		content = MergeRegistry(existing, rep.Registry)
	case !errors.Is(err, forge.ErrNotFound):
		return "", fmt.Errorf("read %s on %s: %w", path, base, err)
	}
	if exists && content == existing {
		return fmt.Sprintf("`%s` on `%s` is up to date: no pull request.", path, base), nil
	}

	pr, err := s.T.FindPullRequest(ctx, branch)
	open := err == nil
	if err != nil && !errors.Is(err, forge.ErrNotFound) {
		return "", fmt.Errorf("find the pull request of %s: %w", branch, err)
	}
	if open {
		if have, _, err := s.T.FileContent(ctx, branch, path); err == nil && have == content {
			return fmt.Sprintf("Pull request %s already holds this file.", pr.URL), nil
		}
	}
	title := "chore(projects): onboard " + rep.Repo.FullName
	if err := s.Publisher.Publish(ctx, base, branch, title, path, content); err != nil {
		return "", fmt.Errorf("write %s on %s: %w", path, branch, err)
	}
	if open {
		return fmt.Sprintf("Updated the branch `%s` of %s.", branch, pr.URL), nil
	}
	pr, err = s.T.CreatePullRequest(ctx, forge.PullRequest{Head: branch, Base: base, Title: title, Body: s.registryBody(c, rep.Repo.FullName, path)})
	if err != nil {
		// A run that overlapped this one may have opened it first.
		if other, ferr := s.T.FindPullRequest(ctx, branch); ferr == nil {
			return fmt.Sprintf("Pull request %s was opened by another run.", other.URL), nil
		}
		return "", fmt.Errorf("open the pull request of %s: %w", branch, err)
	}
	return fmt.Sprintf("Opened %s: merge it to register `%s`.", pr.URL, rep.Repo.FullName), nil
}

func (s *Service) registryBody(c *call, repo, path string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Registers `%s` in ai-harness: `%s`.\n\nOnboarded on request #%d by @%s.", repo, path, c.ev.Issue, c.author)
	if s.RunURL != "" {
		fmt.Fprintf(&b, " [Run log](%s).", s.RunURL)
	}
	return b.String()
}

// reply posts one comment on the request: it names the author of the event and links the run's log.
func (s *Service) reply(ctx context.Context, c *call, parts ...string) error {
	what := "New request"
	if c.command != "new" {
		what = "`/onboard " + c.command + "`"
	}
	head := fmt.Sprintf("@%s: %s", c.author, what)
	if c.req.Repo != "" {
		head += " on `" + c.req.Repo + "`"
	}
	if s.RunURL != "" {
		head += fmt.Sprintf(" · [run log](%s)", s.RunURL)
	}
	body := s.redact(head + "\n\n" + strings.Join(parts, "\n\n"))
	if _, err := s.T.Comment(ctx, c.ev.Issue, body); err != nil {
		return fmt.Errorf("reply on #%d: %w", c.ev.Issue, err)
	}
	return nil
}

func (s *Service) redact(text string) string { return redact(text, s.Targets.Secrets()...) }
