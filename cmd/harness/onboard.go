package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// listFlag collects a repeatable flag.
type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ", ") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

func splitList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
}

// runOnboard prepares a repository for the harness. It uses the operator's FORGE_TOKEN, never the
// bot's: it changes the repository's settings. On GitHub, the bot is a GitHub App: with its id and
// key, onboarding checks the App is installed and names the bot after it.
func runOnboard(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	fs := flag.NewFlagSet("onboard", flag.ContinueOnError)
	fs.SetOutput(stderr)
	harnessDir := fs.String("harness", defaultHarnessDir(getenv), "harness directory (for the workflow catalog)")
	workflows := fs.String("workflows", "feature", "workflows to enable, comma-separated; the first is the default")
	version := fs.String("version", Version, "harness release the repository installs, vX.Y.Z of "+onboard.InstallSince+" or later")
	imageTag := fs.String("image-tag", "", "deprecated: use --version")
	runsOnAgent := fs.String("runs-on-agent", "", "runner labels of the agent job, comma-separated (default "+project.DefaultRunsOn+")")
	runsOnSync := fs.String("runs-on-sync", "", "runner labels of the light jobs, comma-separated: the board sync and the decision before an agent job (default "+project.DefaultRunsOn+")")
	agentOptions := fs.String("agent-container-options", "", "docker options of the agent job's container, such as --privileged where the sandbox needs it (default: what a GitHub-hosted runner needs, else none)")
	agentContainer := fs.String("agent-container", "", "image the agent job runs in, with the repository's toolchain (default: none, the job runs on the runner)")
	claudeAuth := fs.String("claude-auth", agent.AuthOAuthToken, "Claude credential the agents run with: oauth_token (CLAUDE_CODE_OAUTH_TOKEN, from `claude setup-token`) or api_key (ANTHROPIC_API_KEY)")
	bot := fs.String("bot", "", "the harness bot account (default: ai-bot on Gitea, the GitHub App's <slug>[bot] on GitHub)")
	appID := fs.String("app-id", "", "GitHub: the GitHub App's App ID (default: FORGE_APP_ID)")
	appKeyFile := fs.String("app-key-file", "", "GitHub: the GitHub App's private key file, to check its installation (default: FORGE_APP_KEY)")
	maintainers := fs.String("maintainers", "", "users who may push to and merge into the default branch (default: the owner, or you for an organisation)")
	allowed := fs.String("allowed-users", "", "users who may command agents (default: the maintainers)")
	removedRegistry := removedFlags(fs, noRegistryOnboard, "registry")
	removedToolchain := removedFlags(fs, noToolchain, "toolchain")
	removedRegistryUser := removedFlags(fs, noRegistryUser, "registry-user")
	dryRun := fs.Bool("dry-run", false, "report what would change without changing anything")
	var checks listFlag
	fs.Var(&checks, "check", "a check that must pass before an agent's change is pushed (repeatable; default for Go: gofmt, go vet, go test)")
	var setup listFlag
	fs.Var(&setup, "setup", "a command the agent job runs before the agents, such as installing a tool (repeatable)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	for _, removed := range []func() error{removedRegistry, removedToolchain, removedRegistryUser} {
		if err := removed(); err != nil {
			return err
		}
	}
	releaseVersion, err := versionFlag(fs, *version, *imageTag, stderr)
	if err != nil {
		return err
	}
	if fs.NArg() != 1 || !strings.Contains(fs.Arg(0), "/") {
		return errors.New("usage: harness onboard [flags] <owner>/<repository>")
	}
	repo := fs.Arg(0)
	if err := agent.CheckAuthMode(*claudeAuth); err != nil {
		return fmt.Errorf("--claude-auth: %w", err)
	}

	cat, err := workflow.LoadCatalog(os.DirFS(filepath.Join(*harnessDir, "workflows")))
	if err != nil {
		return err
	}
	cfg, err := forgeConfig(getenv)
	if err != nil {
		return err
	}
	if *appID != "" {
		cfg.AppID = *appID
	}
	if *appKeyFile != "" {
		key, err := os.ReadFile(*appKeyFile)
		if err != nil {
			return err
		}
		cfg.AppKey = string(key)
	}
	client, err := openAdmin(cfg.ForRepo(repo))
	if err != nil {
		return err
	}
	if *bot == "" {
		if *bot, err = defaultBot(ctx, client); err != nil {
			return err
		}
	}
	operator, err := client.Login(ctx)
	if err != nil {
		return err
	}

	opt := onboard.Options{
		Bot: *bot, AppID: cfg.AppID,
		Workflows: splitList(*workflows), Version: releaseVersion, Checks: checks, ClaudeAuth: *claudeAuth,
		Sums: newReleaseSums(getenv, cfg, slog.New(slog.NewTextHandler(stderr, nil))),
		Runners: project.Runners{
			Agent: project.Runner{RunsOn: splitList(*runsOnAgent), Container: *agentContainer, Options: strings.TrimSpace(*agentOptions), Setup: setup},
			Sync:  project.Runner{RunsOn: splitList(*runsOnSync)},
		},
		Maintainers: splitList(*maintainers), AllowedUsers: splitList(*allowed), DryRun: *dryRun,
	}
	rep, err := onboard.Run(ctx, client, cat, opt, operator)
	printReport(stdout, rep)
	if err != nil {
		return err
	}
	if rep.Pending() {
		return errors.New("onboarding is not complete: see the steps marked todo")
	}
	return nil
}

// versionFlag is the release to install: --version, or the deprecated --image-tag that said the same.
func versionFlag(fs *flag.FlagSet, version, imageTag string, stderr io.Writer) (string, error) {
	if imageTag == "" {
		return version, nil
	}
	versionGiven := false
	fs.Visit(func(f *flag.Flag) { versionGiven = versionGiven || f.Name == "version" })
	if versionGiven && version != imageTag {
		return "", fmt.Errorf("--image-tag %s and --version %s differ: --image-tag is deprecated, give --version only", imageTag, version)
	}
	_, _ = fmt.Fprintln(stderr, "harness: --image-tag is deprecated and will be removed: use --version")
	return imageTag, nil
}

func printReport(w io.Writer, rep onboard.Report) {
	_, _ = fmt.Fprintf(w, "Onboarding %s (default branch %s)\n\n", rep.Repo.FullName, rep.Repo.DefaultBranch)
	for _, s := range rep.Steps {
		_, _ = fmt.Fprintf(w, "  %-10s %-36s %s\n", "["+s.Status+"]", s.Name, s.Detail)
	}
	if rep.PullURL != "" {
		_, _ = fmt.Fprintf(w, "\nNext: review and merge %s to activate the harness.\n", rep.PullURL)
	}
}

func defaultHarnessDir(getenv func(string) string) string {
	if h := getenv("HARNESS_HOME"); h != "" {
		return h
	}
	return "harness"
}
