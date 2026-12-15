// Package project reads the per-repository harness configuration, .ai-harness/project.yaml.
package project

import (
	"bytes"
	"errors"
	"fmt"
	"sort"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// Config is the configuration of one onboarded repository.
type Config struct {
	// DefaultWorkflow is used when a new ticket names no workflow.
	DefaultWorkflow string
	// Enabled maps each enabled workflow name to the version new tickets are pinned to.
	Enabled map[string]int
	// Checks are the shell commands that must pass before an agent's change is pushed.
	Checks []string
	// Agents adjusts agents for this repository; a workflow state's own override still wins.
	Agents map[string]AgentSettings
	// TicketBudgetUSD replaces the harness's per-ticket budget when set; 0 means no limit.
	TicketBudgetUSD *float64
	// MaxTicketBudgetUSD replaces the harness's ceiling on the budget a command may give a ticket
	// when set; 0 means no ceiling.
	MaxTicketBudgetUSD *float64
	// Claude holds how this repository's agents reach Claude.
	Claude ClaudeSettings
}

// ClaudeSettings are a repository's choices about Claude.
type ClaudeSettings struct {
	// Auth is the credential the agents run with, oauth_token or api_key (agent.AuthModes); empty
	// keeps the harness's default (agent.Claude.ResolveAuth).
	Auth string
}

// AgentSettings are a repository's adjustments to one agent.
type AgentSettings struct {
	// Model replaces the agent's model: an alias from claude.yaml or a model id.
	Model string
	// Allow and Deny are added to the agent's tool rules.
	Allow, Deny []string
}

// Pin returns the reference a new ticket of the named workflow is pinned to.
func (c Config) Pin(name string) (workflow.Ref, bool) {
	v, ok := c.Enabled[name]
	return workflow.Ref{Name: name, Version: v}, ok
}

// EnabledNames returns the enabled workflow names, sorted.
func (c Config) EnabledNames() []string {
	names := make([]string, 0, len(c.Enabled))
	for n := range c.Enabled {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Validate checks the configuration against the catalog.
func (c Config) Validate(cat workflow.Catalog) error {
	var errs []error
	if c.Claude.Auth != "" {
		if err := agent.CheckAuthMode(c.Claude.Auth); err != nil {
			errs = append(errs, fmt.Errorf("claude.auth: %w", err))
		}
	}
	if len(c.Enabled) == 0 {
		errs = append(errs, errors.New("workflows.enabled: at least one workflow is required"))
	}
	if _, ok := c.Enabled[c.DefaultWorkflow]; !ok {
		errs = append(errs, fmt.Errorf("workflows.default: %q is not enabled", c.DefaultWorkflow))
	}
	for _, name := range c.EnabledNames() {
		ref, _ := c.Pin(name)
		if _, ok := cat.Get(ref); !ok {
			errs = append(errs, fmt.Errorf("workflows.enabled: %s is not in the catalog", ref))
		}
	}
	return errors.Join(errs...)
}

type fileModel struct {
	Workflows struct {
		Default string         `yaml:"default"`
		Enabled map[string]int `yaml:"enabled"`
	} `yaml:"workflows"`
	Checks []string                     `yaml:"checks"`
	Agents map[string]agentSettingsFile `yaml:"agents"`
	Limits struct {
		TicketBudgetUSD    *float64 `yaml:"ticket_budget_usd"`
		MaxTicketBudgetUSD *float64 `yaml:"max_ticket_budget_usd"`
	} `yaml:"limits"`
	Claude struct {
		Auth string `yaml:"auth"`
	} `yaml:"claude"`
}

type agentSettingsFile struct {
	Model string `yaml:"model"`
	Tools struct {
		Allow []string `yaml:"allow"`
		Deny  []string `yaml:"deny"`
	} `yaml:"tools"`
}

// Decode parses project.yaml. Unknown fields are rejected.
func Decode(raw []byte) (Config, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var m fileModel
	if err := dec.Decode(&m); err != nil {
		return Config{}, fmt.Errorf("decode project config: %w", err)
	}
	cfg := Config{DefaultWorkflow: m.Workflows.Default, Enabled: m.Workflows.Enabled, Checks: m.Checks, TicketBudgetUSD: m.Limits.TicketBudgetUSD, MaxTicketBudgetUSD: m.Limits.MaxTicketBudgetUSD, Claude: ClaudeSettings{Auth: m.Claude.Auth}}
	if b := cfg.TicketBudgetUSD; b != nil && *b < 0 {
		return Config{}, errors.New("limits.ticket_budget_usd must be 0 (no limit) or more")
	}
	if c := cfg.MaxTicketBudgetUSD; c != nil {
		if *c < 0 {
			return Config{}, errors.New("limits.max_ticket_budget_usd must be 0 (no ceiling) or more")
		}
		// Below the harness default budget, which is not known here, the engine raises it to that budget.
		if b := cfg.TicketBudgetUSD; b != nil && *c > 0 && (*b == 0 || *b > *c) {
			return Config{}, fmt.Errorf("limits.max_ticket_budget_usd ($%.2f) must be at least limits.ticket_budget_usd ($%.2f, where 0 means no limit)", *c, *b)
		}
	}
	for name, a := range m.Agents {
		if cfg.Agents == nil {
			cfg.Agents = map[string]AgentSettings{}
		}
		cfg.Agents[name] = AgentSettings{Model: a.Model, Allow: a.Tools.Allow, Deny: a.Tools.Deny}
	}
	return cfg, nil
}
