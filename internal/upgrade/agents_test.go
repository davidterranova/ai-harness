package upgrade

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// targetAgents is a target harness whose aliases are those given.
func targetAgents(t *testing.T, models string) *agent.Config {
	t.Helper()
	cfg, err := agent.Load(fstest.MapFS{
		"claude.yaml":             {Data: []byte("auth: { mode: oauth_token }\nmodels: { " + models + " }\ndefaults: { model: default, max_turns: 5, timeout: 1m }\n")},
		"agents/implementer.yaml": {Data: []byte("name: implementer\nprompt: p.md\ntools: { allow: [Read] }\ncan: { open_pr: true }\n")},
		"p.md":                    {Data: []byte("prompt")},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &cfg
}

// FR-19, AC-41, AC-42: a model the repository's project.yaml names that the target harness cannot
// resolve stops the upgrade, with the key, with or without --dry-run, before any branch or pull request.
func TestUpgradeChecksTheModelsAgainstTheTargetHarness(t *testing.T) {
	for _, dry := range []bool{true, false} {
		t.Run(map[bool]string{true: "dry-run", false: "upgrade"}[dry], func(t *testing.T) {
			f := onboarded(t, "v0.14.1") // agents.implementer.model: strong
			o := opts("v0.15.0")
			o.DryRun = dry
			o.Agents = targetAgents(t, "default: claude-sonnet-5-5")
			_, err := Run(context.Background(), f, catalog(t), o)
			if err == nil || !strings.Contains(err.Error(), "agents.implementer.model") || !strings.Contains(err.Error(), ProjectFile) {
				t.Fatalf("err = %v, want one naming %s and agents.implementer.model", err, ProjectFile)
			}
			if len(f.Pulls) != 0 || len(f.commits) != 0 || len(f.deleted) != 0 {
				t.Errorf("the upgrade went on: pulls %v, commits %v, deleted %v", f.Pulls, f.commits, f.deleted)
			}
		})
	}
	t.Run("the alias is still there", func(t *testing.T) {
		f := onboarded(t, "v0.14.1")
		o := opts("v0.15.0")
		o.Agents = targetAgents(t, "default: claude-sonnet-5-5, strong: claude-opus-5-5")
		if rep, err := Run(context.Background(), f, catalog(t), o); err != nil || !rep.Opened {
			t.Fatalf("Run = %+v, %v", rep, err)
		}
	})
}
