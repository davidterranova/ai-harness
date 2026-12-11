package main

import (
	"fmt"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge/gitea"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge/github"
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

// openAdmin is openForge with the administration onboarding needs. Only Gitea has it so far:
// onboarding a GitHub repository comes with Inc 9's iteration 7.
func openAdmin(cfg forge.Config) (forge.Admin, error) {
	switch cfg.Kind {
	case forge.KindGitea:
		c, err := gitea.New(cfg)
		if err != nil {
			return nil, err
		}
		return c, nil
	default:
		return nil, fmt.Errorf("onboarding a %s repository is not supported yet", cfg.Kind)
	}
}
