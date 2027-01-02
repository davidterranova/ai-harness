package main

import (
	"context"
	"fmt"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge/gitea"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge/github"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// This file is the only place that picks a platform adapter (Inc 9, G1). The forge package cannot:
// the adapters import it.

// forgeConfig reads the platform and repository from the environment (FORGE_*, or GITEA_* for the
// repositories onboarded before Inc 9), with the harness's exclusive label scopes.
func forgeConfig(getenv func(string) string) (forge.Config, error) {
	cfg, err := forge.ConfigFromEnv(getenv)
	if err != nil {
		return forge.Config{}, err
	}
	cfg.Exclusive = workflow.ExclusiveScopes
	return cfg, nil
}

// openForge returns the repository cfg names, through the adapter of its platform.
func openForge(cfg forge.Config) (forge.Forge, error) {
	switch cfg.Kind {
	case forge.KindGitea:
		return openAdmin(cfg)
	case forge.KindGitHub:
		c, err := github.New(cfg)
		if err != nil {
			return nil, err
		}
		return c, nil
	default:
		return nil, fmt.Errorf("forge %q is not supported", cfg.Kind)
	}
}

// readOnly is a repository that can only be read, by the methods of stats.Source: the client inside is out
// of reach, so no type assertion gives its writes back (#840, NFR-2).
type readOnly struct{ stats.Source }

// openSource opens another repository of cfg's platform, with the same credentials, to read it only.
func openSource(cfg forge.Config, repo string) (stats.Source, error) {
	f, err := openForge(cfg.ForRepo(repo))
	if err != nil {
		return nil, err
	}
	return readOnly{f}, nil
}

// openAdmin is openForge with the administration onboarding and upgrade need, as the operator. On
// GitHub, the App's id and key, when given, check its installation and name its bot.
func openAdmin(cfg forge.Config) (forge.Admin, error) {
	switch cfg.Kind {
	case forge.KindGitea:
		c, err := gitea.New(cfg)
		if err != nil {
			return nil, err
		}
		return c, nil
	case forge.KindGitHub:
		c, err := github.New(cfg)
		if err != nil {
			return nil, err
		}
		return c, nil
	default:
		return nil, fmt.Errorf("forge %q is not supported", cfg.Kind)
	}
}

// startsLabelJobs tells whether the platform starts a workflow for a label change the bot makes: Gitea
// does, GitHub does not (a change made with the workflow's token starts none).
// dispatch.Service.LabelJobs says what depends on it.
func startsLabelJobs(kind string) bool {
	return kind == forge.KindGitea
}

// defaultBot is the bot onboarding sets up when none is named: ai-bot on Gitea, and on GitHub the
// bot of the GitHub App whose id and key were given.
func defaultBot(ctx context.Context, f forge.Admin) (string, error) {
	app, ok := f.(interface {
		AppBot(context.Context) (string, error)
	})
	if f.Kind() != forge.KindGitHub || !ok {
		return "ai-bot", nil
	}
	bot, err := app.AppBot(ctx)
	if err != nil {
		return "", fmt.Errorf("name the bot: pass --bot <slug>[bot], or the App's --app-id and --app-key-file: %w", err)
	}
	return bot, nil
}
