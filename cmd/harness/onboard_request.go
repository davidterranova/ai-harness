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

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboardreq"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// The operator's credentials of the onboard job: secrets and a variable of ai-harness that only the
// onboard workflow reads. They reach the target repository and nothing else.
const (
	giteaTokenVar   = "ONBOARD_GITEA_TOKEN"
	githubTokenVar  = "ONBOARD_GITHUB_TOKEN"
	githubAppIDVar  = "ONBOARD_GITHUB_APP_ID"
	githubAppKeyVar = "ONBOARD_GITHUB_APP_KEY"
	githubURL       = "https://github.com"
)

// operatorTargets opens the targets of an onboarding request with the operator's credentials: a Gitea
// target on the instance that hosts ai-harness, a GitHub target on github.com.
type operatorTargets struct {
	giteaURL string
	getenv   func(string) string
	open     func(forge.Config) (forge.Admin, error)
}

var _ onboardreq.Targets = operatorTargets{}

func (o operatorTargets) value(name string) string { return strings.TrimSpace(o.getenv(name)) }

// Missing names the credentials the platform needs that are not set.
func (o operatorTargets) Missing(platform string) []string {
	need := []string{giteaTokenVar}
	if platform == forge.KindGitHub {
		need = []string{githubTokenVar, githubAppIDVar, githubAppKeyVar}
	}
	var missing []string
	for _, name := range need {
		if o.value(name) == "" {
			missing = append(missing, name)
		}
	}
	return missing
}

func (o operatorTargets) config(platform, repo string) forge.Config {
	cfg := forge.Config{Kind: platform, Repo: repo, Exclusive: workflow.ExclusiveScopes}
	if platform == forge.KindGitHub {
		cfg.URL, cfg.Token = githubURL, o.getenv(githubTokenVar)
		cfg.AppID, cfg.AppKey = o.value(githubAppIDVar), o.getenv(githubAppKeyVar)
		return cfg
	}
	cfg.URL, cfg.Token = o.giteaURL, o.getenv(giteaTokenVar)
	return cfg
}

func (o operatorTargets) Open(platform, repo string) (forge.Admin, error) {
	return o.open(o.config(platform, repo))
}

// AppID is the GitHub App that is the bot on GitHub; Gitea's bot is an account.
func (o operatorTargets) AppID(platform string) string {
	if platform == forge.KindGitHub {
		return o.value(githubAppIDVar)
	}
	return ""
}

func (o operatorTargets) Secrets() []string {
	return []string{o.getenv(giteaTokenVar), o.getenv(githubTokenVar), o.getenv(githubAppKeyVar)}
}

// runOnboardRequest answers an event of an onboarding request, an issue of ai-harness (the onboard
// workflow). It acts on ai-harness as the bot (GITEA_TOKEN) and on the target as the operator
// (ONBOARD_*); no agent runs. The issue text is read through the API, never from the command line.
func runOnboardRequest(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	fs := flag.NewFlagSet("onboard-request", flag.ContinueOnError)
	fs.SetOutput(stderr)
	harnessDir := fs.String("harness", defaultHarnessDir(getenv), "harness directory (for the workflow catalog)")
	issue := fs.Int64("issue", 0, "the request issue")
	comment := fs.Int64("comment", 0, "the id of the `/onboard` comment; none for a newly opened issue")
	opener := fs.String("opener", "", "the login of the issue's opener, for a newly opened issue")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *issue <= 0 {
		return errors.New("onboard-request: --issue is required")
	}
	if *comment == 0 && *opener == "" {
		return errors.New("onboard-request: a new issue needs --opener")
	}
	cat, err := workflow.LoadCatalog(os.DirFS(filepath.Join(*harnessDir, "workflows")))
	if err != nil {
		return err
	}
	cfg, err := forgeConfig(getenv)
	if err != nil {
		return err
	}
	if cfg.Kind != forge.KindGitea {
		return fmt.Errorf("onboard-request: ai-harness is on Gitea, not %s", cfg.Kind)
	}
	client, err := openForge(cfg)
	if err != nil {
		return err
	}
	bot, err := client.Login(ctx)
	if err != nil {
		return err
	}
	svc := &onboardreq.Service{
		T: client, Bot: bot, Catalog: cat,
		Publisher: onboardreq.GitPublisher{
			URL:         strings.TrimSuffix(cfg.URL, "/") + "/" + cfg.Repo + ".git",
			Credentials: client.GitCredentials,
			AuthorName:  bot, AuthorEmail: client.CommitEmail(bot),
		},
		Targets:      operatorTargets{giteaURL: cfg.URL, getenv: getenv, open: openAdmin},
		BotFor:       defaultBot,
		AllowedUsers: splitList(getenv("HARNESS_ALLOWED_USERS")),
		ImageTag:     Version,
		RunURL:       client.RunURL(getenv("GITHUB_RUN_ID")),
		Log:          slog.New(slog.NewTextHandler(stderr, nil)),
	}
	if err := svc.Handle(ctx, onboardreq.Event{Issue: *issue, Comment: *comment, Opener: *opener}); err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "#%d: handled\n", *issue)
	return err
}
