package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// listFlag collects a repeatable flag.
type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ", ") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

func splitList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
}

// goChecks are the default checks of a Go repository.
var goChecks = []string{`test -z "$(gofmt -l .)"`, "go vet ./...", "go test ./..."}

// runOnboard prepares a repository for the harness. It uses the operator's FORGE_TOKEN, never the
// bot's: it changes the repository's settings. On GitHub, the bot is a GitHub App: with its id and
// key, onboarding checks the App is installed and names the bot after it.
func runOnboard(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	fs := flag.NewFlagSet("onboard", flag.ContinueOnError)
	fs.SetOutput(stderr)
	harnessDir := fs.String("harness", defaultHarnessDir(getenv), "harness directory (for the workflow catalog)")
	workflows := fs.String("workflows", "feature", "workflows to enable, comma-separated; the first is the default")
	imageTag := fs.String("image-tag", Version, "harness version the repository pins")
	toolchain := fs.String("toolchain", "auto", "runner image variant: go, base, or auto (go when the repository has go.mod)")
	bot := fs.String("bot", "", "the harness bot account (default: ai-bot on Gitea, the GitHub App's <slug>[bot] on GitHub)")
	appID := fs.String("app-id", "", "GitHub: the GitHub App's App ID (default: FORGE_APP_ID)")
	appKeyFile := fs.String("app-key-file", "", "GitHub: the GitHub App's private key file, to check its installation (default: FORGE_APP_KEY)")
	registryUser := fs.String("registry-user", onboard.DefaultRegistryUser, "GitHub: the Gitea account whose read-only token pulls the runner image")
	maintainers := fs.String("maintainers", "", "users who may push to and merge into the default branch (default: the owner, or you for an organisation)")
	allowed := fs.String("allowed-users", "", "users who may command agents (default: the maintainers)")
	registryDir := fs.String("registry", "projects", "where to write the registry file of the repository")
	dryRun := fs.Bool("dry-run", false, "report what would change without changing anything")
	var checks listFlag
	fs.Var(&checks, "check", "a check that must pass before an agent's change is pushed (repeatable; default for Go: gofmt, go vet, go test)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 || !strings.Contains(fs.Arg(0), "/") {
		return errors.New("usage: harness onboard [flags] <owner>/<repository>")
	}
	repo := fs.Arg(0)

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
	info, err := client.RepoInfo(ctx)
	if err != nil {
		return fmt.Errorf("read %s: %w", repo, err)
	}
	if *toolchain == "auto" {
		*toolchain = "base"
		if _, _, err := client.FileContent(ctx, info.DefaultBranch, "go.mod"); err == nil {
			*toolchain = "go"
		} else if !errors.Is(err, forge.ErrNotFound) {
			return err
		}
	}
	if len(checks) == 0 && *toolchain == "go" {
		checks = goChecks
	}

	opt := onboard.Options{
		Bot: *bot, AppID: cfg.AppID, RegistryUser: *registryUser,
		Workflows: splitList(*workflows), ImageTag: *imageTag, Toolchain: *toolchain, Checks: checks,
		Maintainers: splitList(*maintainers), AllowedUsers: splitList(*allowed), DryRun: *dryRun,
	}
	rep, err := onboard.Run(ctx, client, cat, opt, operator)
	printReport(stdout, rep)
	if err != nil {
		return err
	}
	if !*dryRun {
		path := filepath.Join(*registryDir, strings.ReplaceAll(info.FullName, "/", "__")+".yaml")
		if err := os.MkdirAll(*registryDir, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(rep.Registry), 0o644); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(stdout, "\nRegistry: wrote %s; commit it to ai-harness.\n", path); err != nil {
			return err
		}
	}
	if rep.Pending() {
		return errors.New("onboarding is not complete: see the steps marked todo")
	}
	return nil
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
