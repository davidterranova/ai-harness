package project

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

const claudeBase = "workflows: { default: feature, enabled: { feature: 1 } }\n"

// FR-1 to FR-3: claude.models, claude.defaults and the run settings of agents.<name>.
func TestClaudeSettingsDecode(t *testing.T) {
	cfg, err := Decode([]byte(claudeBase + `claude:
  auth: api_key
  models: { strong: claude-strong-9, huge: claude-huge-1.0_b }
  defaults: { model: huge, effort: medium, max_turns: 60, timeout: 45m, subagent_max_turns: 15 }
agents:
  implementer:
    model: strong
    effort: xhigh
    max_turns: 120
    timeout: 90m
    subagent_max_turns: 30
    tools: { allow: ["Bash(make:*)"], deny: ["Bash(rm:*)"] }
  reviewer: { model: claude-opus-5-5 }
`))
	if err != nil {
		t.Fatal(err)
	}
	wantModels := map[string]string{"strong": "claude-strong-9", "huge": "claude-huge-1.0_b"}
	if cfg.Claude.Auth != "api_key" || !reflect.DeepEqual(cfg.Claude.Models, wantModels) {
		t.Errorf("claude = %+v", cfg.Claude)
	}
	if want := (agent.Settings{Model: "huge", Effort: "medium", MaxTurns: 60, Timeout: 45 * time.Minute, SubagentMaxTurns: 15}); cfg.Claude.Defaults != want {
		t.Errorf("claude.defaults = %+v, want %+v", cfg.Claude.Defaults, want)
	}
	r := cfg.Repo()
	want := agent.RepoAgent{Settings: agent.Settings{Model: "strong", Effort: "xhigh", MaxTurns: 120, Timeout: 90 * time.Minute, SubagentMaxTurns: 30}, Allow: []string{"Bash(make:*)"}, Deny: []string{"Bash(rm:*)"}}
	if !reflect.DeepEqual(r.Agents["implementer"], want) || r.Agents["reviewer"].Model != "claude-opus-5-5" {
		t.Errorf("Repo().Agents = %+v", r.Agents)
	}
	if !reflect.DeepEqual(r.Models, wantModels) || r.Defaults != cfg.Claude.Defaults {
		t.Errorf("Repo() = %+v", r)
	}
}

// EC-1: no new key, or empty ones, sets nothing.
func TestClaudeSettingsAbsentOrEmpty(t *testing.T) {
	for name, extra := range map[string]string{
		"absent": "",
		"empty":  "claude: { models: {}, defaults: {} }\nagents: { implementer: {} }\n",
		"null":   "claude: { models: ~, defaults: { effort: ~, max_turns: ~ } }\n",
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := Decode([]byte(claudeBase + extra))
			if err != nil {
				t.Fatal(err)
			}
			r := cfg.Repo()
			if len(r.Models) != 0 || r.Defaults != (agent.Settings{}) || r.Agents["implementer"].Settings != (agent.Settings{}) {
				t.Errorf("Repo() = %+v", r)
			}
		})
	}
}

// FR-8 to FR-12, AC-15 to AC-23, AC-27, EC-11, EC-12, NFR-5: each refusal names the full key.
func TestClaudeSettingsRefused(t *testing.T) {
	tests := map[string]struct {
		yaml string
		want []string
	}{
		"AC-15 a ticket budget":           {"claude: { defaults: { ticket_budget_usd: 20 } }", []string{"claude.defaults.ticket_budget_usd", "limits.ticket_budget_usd"}},
		"AC-16 a budget ceiling":          {"claude: { defaults: { max_ticket_budget_usd: 50 } }", []string{"claude.defaults.max_ticket_budget_usd", "limits.max_ticket_budget_usd"}},
		"AC-17 delegation":                {"claude: { defaults: { delegation: off } }", []string{"claude.defaults.delegation", "the top-level delegation"}},
		"AC-18 the CLI version":           {"claude: { cli: { version: 2.1.1 } }", []string{"claude.cli", "catalog pins the Claude Code CLI version"}},
		"AC-19 auth with a secret":        {"claude: { auth: { mode: api_key, secret: X } }", []string{"claude.auth takes the mode only", "the secret follows the mode"}},
		"AC-20 effort in the defaults":    {"claude: { defaults: { effort: extreme } }", []string{`claude.defaults.effort: "extreme" must be one of`}},
		"AC-20 effort of an agent":        {"agents: { implementer: { effort: extreme } }", []string{`agents.implementer.effort: "extreme"`}},
		"an empty effort":                 {"agents: { implementer: { effort: '' } }", []string{`agents.implementer.effort: ""`}},
		"AC-21 max_turns 0":               {"claude: { defaults: { max_turns: 0 } }", []string{"claude.defaults.max_turns must be 1 or more"}},
		"AC-21 subagent_max_turns 0":      {"agents: { implementer: { subagent_max_turns: 0 } }", []string{"agents.implementer.subagent_max_turns must be 1 or more"}},
		"AC-22 timeout 0s":                {"claude: { defaults: { timeout: 0s } }", []string{"claude.defaults.timeout must be a positive duration"}},
		"AC-22 timeout -5m":               {"agents: { implementer: { timeout: -5m } }", []string{"agents.implementer.timeout must be a positive duration"}},
		"AC-23 max_turns 2.5":             {"agents: { implementer: { max_turns: 2.5 } }", []string{`agents.implementer.max_turns: must be a whole number of 1 or more, not "2.5"`}},
		"EC-11 max_turns many":            {"claude: { defaults: { max_turns: many } }", []string{`claude.defaults.max_turns: must be a whole number of 1 or more, not "many"`}},
		"AC-23 timeout 40":                {"agents: { implementer: { timeout: 40 } }", []string{`agents.implementer.timeout: must be a duration such as 30m, not "40"`}},
		"a timeout that is no duration":   {"claude: { defaults: { timeout: soon } }", []string{`claude.defaults.timeout: must be a duration such as 30m, not "soon"`}},
		"a model that is no word":         {`agents: { implementer: { model: "claude opus" } }`, []string{`agents.implementer.model: "claude opus" is neither`}},
		"a model that is a list":          {"claude: { defaults: { model: [a] } }", []string{"claude.defaults.model: must be a word, not a list"}},
		"AC-27 an empty alias value":      {"claude: { models: { huge: '' } }", []string{"claude.models.huge", "an alias maps to a model id"}},
		"AC-27 an alias of an alias":      {"claude: { models: { huge: strong } }", []string{"claude.models.huge", `"strong" is not a model id`}},
		"AC-27 an alias value with space": {`claude: { models: { huge: "claude-x 1" } }`, []string{"claude.models.huge", `"claude-x 1" is not a model id`}},
		"AC-27 an alias named claude-":    {"claude: { models: { claude-x: claude-x-1 } }", []string{"claude.models.claude-x", "is not an alias name"}},
		"an alias name in capitals":       {"claude: { models: { Huge: claude-x-1 } }", []string{"claude.models.Huge", "is not an alias name"}},
		"an alias value that is a number": {"claude: { models: { huge: 4 } }", []string{"claude.models.huge: must be a word"}},
		"an unknown key under defaults":   {"claude: { defaults: { temperature: 1 } }", []string{"temperature"}},
		"an unknown key under an agent":   {"agents: { implementer: { prompt: x.md } }", []string{"prompt"}},
		"two errors at once":              {"agents: { implementer: { effort: extreme }, reviewer: { max_turns: 0 } }", []string{"agents.implementer.effort", "agents.reviewer.max_turns"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Decode([]byte(claudeBase + tt.yaml + "\n"))
			if err == nil {
				t.Fatal("Decode accepted it")
			}
			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q misses %q", err, want)
				}
			}
		})
	}
}
