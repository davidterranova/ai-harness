// Package project reads the per-repository harness configuration, .ai-harness/project.yaml.
package project

import (
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"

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
	// ReviewRounds replaces the engine's review round cap when set: how many reviews that request
	// changes the reviewer may post before the ticket stops for a human.
	ReviewRounds *int
	// MaxReviewRounds replaces the engine's ceiling on the review rounds one command may grant when
	// set. It is the ceiling of a grant, not the cap.
	MaxReviewRounds *int
	// Claude holds how this repository's agents reach Claude.
	Claude ClaudeSettings
	// DelegationOff turns off subagent delegation for all of the repository's agents
	// (`delegation: off`); it is on otherwise.
	DelegationOff bool
	// Runners says where the repository's harness jobs run. Unset parts take the defaults of
	// AgentRunner and SyncRunner.
	Runners Runners
	// Refinement holds how the repository's refiner treats open points.
	Refinement RefinementSettings
}

// The values of refinement.questions.
const (
	// QuestionsAsk: the refiner asks whenever it cannot refine without guessing (the default).
	QuestionsAsk = "ask"
	// QuestionsDecide: the refiner decides open points on its own, and asks only about an unclear
	// goal, a missing threshold or a costly option nothing favours.
	QuestionsDecide = "decide"
)

// RefinementSettings are a repository's choices about the refiner.
type RefinementSettings struct {
	// Questions is QuestionsAsk or QuestionsDecide; Decode turns an empty value into QuestionsAsk.
	Questions string
	// Challenge is whether a challenger reads each refined ticket in the same job
	// (refinement.challenge: on); a missing key is off.
	Challenge bool
}

// Decides reports whether the refiner decides open points on its own (refinement.questions: decide).
func (c Config) Decides() bool { return c.Refinement.Questions == QuestionsDecide }

// Challenges reports whether a challenger reads each refined ticket (refinement.challenge: on).
func (c Config) Challenges() bool { return c.Refinement.Challenge }

// The values of refinement.challenge.
const (
	ChallengeOff = "off"
	ChallengeOn  = "on"
)

// challengeMode is refinement.challenge in the file: a scalar, matched exactly by Decode. yaml.v3
// reads an unquoted on, yes or true into it as that word, so the check is on the text.
type challengeMode string

func (c *challengeMode) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.ScalarNode {
		return fmt.Errorf("line %d: refinement.challenge must be %s or %s", n.Line, ChallengeOff, ChallengeOn)
	}
	*c = challengeMode(n.Value)
	return nil
}

// checkChallenge reads refinement.challenge: missing means off, and only off and on pass.
func checkChallenge(v *challengeMode) (bool, error) {
	if v == nil {
		return false, nil
	}
	switch *v {
	case ChallengeOff:
		return false, nil
	case ChallengeOn:
		return true, nil
	}
	return false, fmt.Errorf("refinement.challenge: %q must be %s or %s", string(*v), ChallengeOff, ChallengeOn)
}

// questionsMode is refinement.questions in the file: a scalar, matched exactly by Decode.
type questionsMode string

func (q *questionsMode) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.ScalarNode {
		return fmt.Errorf("line %d: refinement.questions must be %s or %s", n.Line, QuestionsAsk, QuestionsDecide)
	}
	*q = questionsMode(n.Value)
	return nil
}

// checkQuestions reads refinement.questions: empty means QuestionsAsk, and only the two values pass.
func checkQuestions(v questionsMode) (string, error) {
	switch v {
	case "":
		return QuestionsAsk, nil
	case QuestionsAsk, QuestionsDecide:
		return string(v), nil
	}
	return "", fmt.Errorf("refinement.questions: %q must be %s or %s", string(v), QuestionsAsk, QuestionsDecide)
}

// DefaultRunsOn is the runner label of a job that names none.
const DefaultRunsOn = "ubuntu-latest"

// Runners are the repository's choices about the two harness jobs: the one that runs agents
// (agents.yaml) and board sync (harness.yaml).
type Runners struct {
	Agent, Sync Runner
}

// Runner is one job's runner. The zero value is a job on DefaultRunsOn, outside a container.
type Runner struct {
	// RunsOn are the labels of the runner, all of which it must have; empty means DefaultRunsOn.
	RunsOn []string
	// Container is the image the job runs in; empty runs it on the runner itself.
	Container string
	// Setup are shell commands run, in order, before the agents. Only the agent job has them.
	Setup []string
}

// AgentRunner is the runner of the agent job, with the defaults applied.
func (c Config) AgentRunner() Runner { return withDefaults(c.Runners.Agent) }

// SyncRunner is the runner of the board-sync job, with the defaults applied.
func (c Config) SyncRunner() Runner { return withDefaults(c.Runners.Sync) }

func withDefaults(r Runner) Runner {
	if len(r.RunsOn) == 0 {
		r.RunsOn = []string{DefaultRunsOn}
	}
	return r
}

// labels is runs_on in the file: one label, or a list of them.
type labels []string

func (l *labels) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		*l = labels{n.Value}
		return nil
	case yaml.SequenceNode:
		var ls []string
		if err := n.Decode(&ls); err != nil {
			return err
		}
		if len(ls) == 0 {
			return errors.New("runs_on: a list needs at least one label (leave it out for " + DefaultRunsOn + ")")
		}
		*l = ls
		return nil
	}
	return fmt.Errorf("line %d: runs_on is a label or a list of labels", n.Line)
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
	if err := c.Runners.Validate(); err != nil {
		errs = append(errs, err)
	}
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

// Validate checks both jobs' runners: no empty label, a container that is one image reference, no
// empty setup command, and no setup for the board-sync job.
func (r Runners) Validate() error {
	var errs []error
	for _, job := range []struct {
		key    string
		runner Runner
	}{{"runners.agent", r.Agent}, {"runners.sync", r.Sync}} {
		for _, l := range job.runner.RunsOn {
			if strings.TrimSpace(l) == "" {
				errs = append(errs, fmt.Errorf("%s.runs_on: a label is empty", job.key))
			}
		}
		if strings.ContainsFunc(job.runner.Container, unicode.IsSpace) {
			errs = append(errs, fmt.Errorf("%s.container: %q is not an image reference (it has a space)", job.key, job.runner.Container))
		}
		for _, cmd := range job.runner.Setup {
			if strings.TrimSpace(cmd) == "" {
				errs = append(errs, fmt.Errorf("%s.setup: a command is empty", job.key))
			}
		}
	}
	if len(r.Sync.Setup) > 0 {
		errs = append(errs, errors.New("runners.sync.setup: setup runs in the agent job only; the board-sync job has none (use runners.agent.setup)"))
	}
	return errors.Join(errs...)
}

type runnerFile struct {
	RunsOn    labels   `yaml:"runs_on"`
	Container string   `yaml:"container"`
	Setup     []string `yaml:"setup"`
}

func (r runnerFile) runner() Runner {
	return Runner{RunsOn: r.RunsOn, Container: r.Container, Setup: r.Setup}
}

type fileModel struct {
	Workflows struct {
		Default string         `yaml:"default"`
		Enabled map[string]int `yaml:"enabled"`
	} `yaml:"workflows"`
	Checks     []string                     `yaml:"checks"`
	Delegation string                       `yaml:"delegation"`
	Agents     map[string]agentSettingsFile `yaml:"agents"`
	Limits     struct {
		TicketBudgetUSD    *float64 `yaml:"ticket_budget_usd"`
		MaxTicketBudgetUSD *float64 `yaml:"max_ticket_budget_usd"`
		// The round keys are read as nodes: decoded straight into an int, 2.5 or three would fail
		// with a yaml error that names neither key.
		ReviewRounds    yaml.Node `yaml:"review_rounds"`
		MaxReviewRounds yaml.Node `yaml:"max_review_rounds"`
	} `yaml:"limits"`
	Claude struct {
		Auth string `yaml:"auth"`
	} `yaml:"claude"`
	Runners struct {
		Agent runnerFile `yaml:"agent"`
		Sync  runnerFile `yaml:"sync"`
	} `yaml:"runners"`
	Refinement struct {
		Questions questionsMode  `yaml:"questions"`
		Challenge *challengeMode `yaml:"challenge"`
	} `yaml:"refinement"`
}

// checkRounds reads a round key of limits: missing or empty is nil, as for the budget keys, and only
// a whole number of 1 or more passes. The two round keys are checked apart: neither bounds the other.
func checkRounds(key string, n yaml.Node) (*int, error) {
	if n.Kind == 0 || n.ShortTag() == "!!null" { // a zero Node: the key is missing
		return nil, nil
	}
	bad := fmt.Errorf("limits.%s: must be a whole number of 1 or more", key)
	if n.Kind != yaml.ScalarNode {
		return nil, bad
	}
	bad = fmt.Errorf("limits.%s: must be a whole number of 1 or more, not %q", key, n.Value)
	var v int
	if n.ShortTag() != "!!int" || n.Decode(&v) != nil || v < 1 {
		return nil, bad
	}
	return &v, nil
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
	cfg := Config{DefaultWorkflow: m.Workflows.Default, Enabled: m.Workflows.Enabled, Checks: m.Checks, TicketBudgetUSD: m.Limits.TicketBudgetUSD, MaxTicketBudgetUSD: m.Limits.MaxTicketBudgetUSD, Claude: ClaudeSettings{Auth: m.Claude.Auth},
		Runners: Runners{Agent: m.Runners.Agent.runner(), Sync: m.Runners.Sync.runner()}}
	if err := agent.CheckDelegation(m.Delegation); err != nil {
		return Config{}, fmt.Errorf("project config: %w", err)
	}
	cfg.DelegationOff = m.Delegation == agent.DelegationOff
	questions, err := checkQuestions(m.Refinement.Questions)
	if err != nil {
		return Config{}, fmt.Errorf("project config: %w", err)
	}
	cfg.Refinement.Questions = questions
	if cfg.Refinement.Challenge, err = checkChallenge(m.Refinement.Challenge); err != nil {
		return Config{}, fmt.Errorf("project config: %w", err)
	}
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
	if cfg.ReviewRounds, err = checkRounds("review_rounds", m.Limits.ReviewRounds); err != nil {
		return Config{}, fmt.Errorf("project config: %w", err)
	}
	if cfg.MaxReviewRounds, err = checkRounds("max_review_rounds", m.Limits.MaxReviewRounds); err != nil {
		return Config{}, fmt.Errorf("project config: %w", err)
	}
	for name, a := range m.Agents {
		if cfg.Agents == nil {
			cfg.Agents = map[string]AgentSettings{}
		}
		cfg.Agents[name] = AgentSettings{Model: a.Model, Allow: a.Tools.Allow, Deny: a.Tools.Deny}
	}
	return cfg, nil
}
