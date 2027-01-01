// Package agent loads Claude access settings (harness/claude.yaml) and agent definitions
// (harness/agents/<name>.yaml), and runs an agent through a Runner.
package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// ErrUnknownAgent is returned when no definition exists for an agent name.
var ErrUnknownAgent = errors.New("unknown agent")

// ErrUnknownModel is returned when a model reference resolves to no model.
var ErrUnknownModel = errors.New("neither a model alias nor a claude-* model id")

// Efforts are the effort levels the Claude CLI takes (`--effort`), lowest first. An empty effort
// leaves the CLI's default.
var Efforts = []string{"low", "medium", "high", "xhigh", "max"}

// CheckEffort accepts an empty effort (the CLI's default) or one of Efforts.
func CheckEffort(e string) error {
	if e == "" || slices.Contains(Efforts, e) {
		return nil
	}
	return fmt.Errorf("effort %q must be one of %s", e, strings.Join(Efforts, ", "))
}

var (
	// modelID is the form of a model id: one word, so that the override marker, the footer and the usage
	// record read it whole.
	modelID = regexp.MustCompile(`^claude-[A-Za-z0-9._-]+$`)
	// aliasName is the form of a model alias: one word, which `--model` reads.
	aliasName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
)

// CheckModelID accepts a model id: `claude-` followed by letters, digits, `.`, `_` or `-`.
func CheckModelID(id string) error {
	if modelID.MatchString(id) {
		return nil
	}
	return fmt.Errorf("%q is not a model id (claude- followed by letters, digits, ., _ or -)", id)
}

// CheckAliasName accepts the name of a model alias: a lowercase letter, then lowercase letters, digits
// or hyphens, and not `claude-…`, which would hide the model id of that name (aliases are tried first).
func CheckAliasName(name string) error {
	if aliasName.MatchString(name) && !strings.HasPrefix(name, "claude-") {
		return nil
	}
	return fmt.Errorf("%q is not an alias name (a lowercase letter, then lowercase letters, digits or hyphens, not starting with claude-)", name)
}

// CheckAlias accepts one entry of a models map: its name (CheckAliasName) and the model id it maps to
// (CheckModelID), never another alias.
func CheckAlias(name, id string) error {
	if err := CheckAliasName(name); err != nil {
		return err
	}
	if err := CheckModelID(id); err != nil {
		return fmt.Errorf("an alias maps to a model id: %w", err)
	}
	return nil
}

// CheckModelRef accepts what may name a model where an alias is allowed: a model id, or a word that
// can be an alias name. Whether the alias exists is known only once the aliases are merged.
func CheckModelRef(m string) error {
	if CheckModelID(m) == nil || CheckAliasName(m) == nil {
		return nil
	}
	return fmt.Errorf("%q is neither a model alias nor a claude-* model id", m)
}

// CheckTurns accepts a turn limit (max_turns, subagent_max_turns): 1 or more.
func CheckTurns(n int) error {
	if n >= 1 {
		return nil
	}
	return fmt.Errorf("must be 1 or more, not %d", n)
}

// CheckTimeout accepts a run's time limit: a positive duration.
func CheckTimeout(d time.Duration) error {
	if d > 0 {
		return nil
	}
	return fmt.Errorf("must be a positive duration, not %s", d)
}

// CheckBudgetCeiling checks a ceiling on the budget a command may give a ticket against the
// budget tickets get without one: 0 means no ceiling, and a ceiling lower than that budget would
// refuse any raise.
func CheckBudgetCeiling(budget, ceiling float64) error {
	switch {
	case ceiling < 0:
		return errors.New("max_ticket_budget_usd must be 0 (no ceiling) or more")
	case ceiling > 0 && (budget == 0 || budget > ceiling):
		return fmt.Errorf("max_ticket_budget_usd ($%.2f) must be at least ticket_budget_usd ($%.2f, where 0 means no limit)", ceiling, budget)
	}
	return nil
}

// Claude holds how the harness reaches Claude and the defaults every agent inherits.
type Claude struct {
	// AuthMode is the default credential mode, oauth_token or api_key; a repository's project.yaml
	// can choose its own (ResolveAuth). The mode decides the secret (SecretFor).
	AuthMode string
	// Models maps aliases (fast, default, strong, xstrong) to model ids.
	Models map[string]string
	Model  string
	// Effort is the default effort level; empty leaves the CLI's default.
	Effort   string
	MaxTurns int
	Timeout  time.Duration
	// TicketBudgetUSD stops agents on a ticket once their estimated cost there reaches it; 0 means
	// no limit. A repository's project.yaml can set its own.
	TicketBudgetUSD float64
	// MaxTicketBudgetUSD is the highest budget a command may give a ticket (`--budget`); 0 means no
	// ceiling. A repository's project.yaml can set its own.
	MaxTicketBudgetUSD float64
	// CLIVersion is the Claude Code CLI version the release pins (cli.version); empty when the
	// catalog does not pin one.
	CLIVersion string
	// Delegate is whether agents delegate by default (defaults.delegation); an agent definition may
	// turn it off.
	Delegate bool
	// SubagentMaxTurns is the turn limit of each subagent call (defaults.subagent_max_turns).
	SubagentMaxTurns int
}

// Agent is one agent definition, with Claude defaults applied.
type Agent struct {
	Name        string
	Description string
	// Prompt is the harness's system prompt text, read from the file the definition names.
	Prompt string
	// Guidelines is the repository's text for this agent (WithGuidelines), trimmed; empty when it has
	// none. Only SystemPrompt and a run's footer read it: it changes no rule, limit or check.
	Guidelines string
	Model      string // resolved model id
	Effort     string // effort level (Efforts); empty leaves the CLI's default
	MaxTurns   int
	Timeout    time.Duration
	Allow      []string
	Deny       []string
	// What the engine does with the agent's work (D5). The agent itself never writes to Gitea.
	CanComment bool
	// CanOpenPR: the engine commits the agent's changes, pushes its branch and opens a pull request.
	CanOpenPR bool
	// CanReview: the engine posts the agent's verdict as a review of the ticket's pull request.
	CanReview bool
	// CanReproduce: the agent writes a test that fails because of the bug; the engine runs it,
	// requires it to fail, then commits and pushes the branch without opening a pull request.
	CanReproduce bool
	// CanRefine: the agent rewrites the ticket in the refinement template, read-only; the engine
	// replaces the issue body, keeping the author's original request.
	CanRefine bool
	// CanDesign: the agent designs a refined ticket, read-only; the engine writes the design into the
	// issue body between the design markers.
	CanDesign bool
	// CanUX: the agent designs the interface of a refined ticket with a person, read-only; the engine
	// writes the design into the issue body.
	CanUX bool
	// Delegate is whether the agent delegates bulky work to subagents (see Config.Plan). When it is
	// not, DelegateOffReason is the reason the catalog gives.
	Delegate          bool
	DelegateOffReason string
	// SubagentMaxTurns is the turn limit of each of the agent's subagent calls.
	SubagentMaxTurns int
	// BySize are the cells of the definition's `model_by_size`, keyed by Cells, their models resolved;
	// nil when it has none, or when the repository sets the agent's model or effort (Sized).
	BySize map[string]Cell
}

// Config is the loaded harness/ directory: Claude settings and every agent. After ForRepo, they are a
// repository's: its aliases, defaults and agent settings applied.
type Config struct {
	Claude Claude
	agents map[string]Agent
	fsys   fs.FS
	// base is claude.yaml's settings, before any repository's; defaultModel is its defaults.model as
	// written, and defs every agent definition as written. ForRepo builds from them.
	base         Claude
	defaultModel string
	defs         map[string]definition
}

// definition is one agent definition as written, with its file name and its prompt's text.
type definition struct {
	file   string
	af     agentFile
	prompt string
}

// Settings are the run settings one level of a repository's configuration may set
// (`claude.defaults`, `agents.<name>` in project.yaml). A zero value leaves the level below.
type Settings struct {
	// Model is an alias or a model id, as written.
	Model            string
	Effort           string
	MaxTurns         int
	SubagentMaxTurns int
	Timeout          time.Duration
}

// RepoAgent is a repository's settings for one agent: Settings, and tool rules added to the
// definition's.
type RepoAgent struct {
	Settings
	Allow, Deny []string
}

// RepoSettings are what a repository's project.yaml may change of the harness's Claude settings.
type RepoSettings struct {
	// Models adds aliases, or replaces claude.yaml's of the same name.
	Models map[string]string
	// Defaults replace claude.yaml's defaults, below every agent definition.
	Defaults Settings
	// Agents are applied over each named agent's definition.
	Agents map[string]RepoAgent
}

// Check applies the value rules of claude.yaml to a repository's settings, and names the key of each
// value it refuses.
func (r RepoSettings) Check() error {
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(r.Models)) {
		if err := CheckAlias(name, r.Models[name]); err != nil {
			errs = append(errs, fmt.Errorf("claude.models.%s: %w", name, err))
		}
	}
	errs = append(errs, r.Defaults.Check("claude.defaults"))
	for _, name := range slices.Sorted(maps.Keys(r.Agents)) {
		errs = append(errs, r.Agents[name].Check("agents."+name))
	}
	return errors.Join(errs...)
}

// Check applies the value rules to the values that are set; key is where they are, for the errors.
func (s Settings) Check(key string) error {
	var errs []error
	if s.Model != "" {
		if err := CheckModelRef(s.Model); err != nil {
			errs = append(errs, fmt.Errorf("%s.model: %w", key, err))
		}
	}
	if s.Effort != "" {
		if err := CheckEffort(s.Effort); err != nil {
			errs = append(errs, fmt.Errorf("%s.%w", key, err))
		}
	}
	if s.MaxTurns != 0 {
		if err := CheckTurns(s.MaxTurns); err != nil {
			errs = append(errs, fmt.Errorf("%s.max_turns %w", key, err))
		}
	}
	if s.SubagentMaxTurns != 0 {
		if err := CheckTurns(s.SubagentMaxTurns); err != nil {
			errs = append(errs, fmt.Errorf("%s.subagent_max_turns %w", key, err))
		}
	}
	if s.Timeout != 0 {
		if err := CheckTimeout(s.Timeout); err != nil {
			errs = append(errs, fmt.Errorf("%s.timeout %w", key, err))
		}
	}
	return errors.Join(errs...)
}

// ForRepo returns the configuration with a repository's settings applied, from weakest to strongest:
// claude.yaml's defaults, the repository's claude.defaults, the agent's definition, then the
// repository's agents.<name>. Every model reference resolves against claude.yaml's aliases with the
// repository's added or in their place, and so do the readers of the result (ResolveModel,
// WithOverrides, Plan). Settings for an agent the catalog lacks are skipped. The errors name the key.
func (c Config) ForRepo(r RepoSettings) (Config, error) {
	if err := r.Check(); err != nil {
		return Config{}, err
	}
	claude := c.base
	claude.Models = maps.Clone(c.base.Models)
	if claude.Models == nil {
		claude.Models = map[string]string{}
	}
	maps.Copy(claude.Models, r.Models)
	ref, key := c.defaultModel, "defaults.model of claude.yaml"
	if r.Defaults.Model != "" {
		ref, key = r.Defaults.Model, "claude.defaults.model"
	}
	var err error
	if claude.Model, err = resolveModel(ref, claude.Models); err != nil {
		return Config{}, fmt.Errorf("%s: %w", key, err)
	}
	if d := r.Defaults; d.Effort != "" {
		claude.Effort = d.Effort
	}
	if d := r.Defaults; d.MaxTurns != 0 {
		claude.MaxTurns = d.MaxTurns
	}
	if d := r.Defaults; d.SubagentMaxTurns != 0 {
		claude.SubagentMaxTurns = d.SubagentMaxTurns
	}
	if d := r.Defaults; d.Timeout != 0 {
		claude.Timeout = d.Timeout
	}
	out := Config{Claude: claude, agents: map[string]Agent{}, fsys: c.fsys, base: c.base, defaultModel: c.defaultModel, defs: c.defs}
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(c.defs)) {
		d := c.defs[name]
		a, err := build(d, claude)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", d.file, err))
			continue
		}
		if set, ok := r.Agents[name]; ok {
			if a, err = set.apply(a, claude.Models); err != nil {
				errs = append(errs, fmt.Errorf("agents.%s.%w", name, err))
				continue
			}
		}
		out.agents[name] = a
	}
	if err := errors.Join(errs...); err != nil {
		return Config{}, err
	}
	return out, nil
}

// apply returns the agent with the repository's settings over its definition's, its tool rules added.
// A model or an effort the repository sets turns the definition's `model_by_size` off.
func (set RepoAgent) apply(a Agent, aliases map[string]string) (Agent, error) {
	if set.Model != "" || set.Effort != "" {
		a.BySize = nil
	}
	if set.Model != "" {
		id, err := resolveModel(set.Model, aliases)
		if err != nil {
			return Agent{}, fmt.Errorf("model: %w", err)
		}
		a.Model = id
	}
	if set.Effort != "" {
		a.Effort = set.Effort
	}
	if set.MaxTurns != 0 {
		a.MaxTurns = set.MaxTurns
	}
	if set.SubagentMaxTurns != 0 {
		a.SubagentMaxTurns = set.SubagentMaxTurns
	}
	if set.Timeout != 0 {
		a.Timeout = set.Timeout
	}
	a.Allow = append(slices.Clone(a.Allow), set.Allow...)
	a.Deny = append(slices.Clone(a.Deny), set.Deny...)
	return a, nil
}

// ResolveModel turns a model alias or a model id into a model id.
func (c Config) ResolveModel(m string) (string, error) { return resolveModel(m, c.Claude.Models) }

// WithOverrides returns an agent with a workflow state's prompt file appended to its own prompt and
// the state's model in place of its own (an on_enter hook). Empty values keep the agent's.
func (c Config) WithOverrides(name, promptFile, model string) (Agent, error) {
	a, err := c.Agent(name)
	if err != nil {
		return Agent{}, err
	}
	if promptFile != "" {
		if a, err = c.AppendPrompt(a, promptFile); err != nil {
			return Agent{}, fmt.Errorf("agent %s: prompt override: %w", name, err)
		}
	}
	if model != "" {
		if a.Model, err = resolveModel(model, c.Claude.Models); err != nil {
			return Agent{}, fmt.Errorf("agent %s: model override: %w", name, err)
		}
	}
	return a, nil
}

// AppendPrompt returns the agent with a prompt file of the harness directory appended to its system
// prompt.
func (c Config) AppendPrompt(a Agent, promptFile string) (Agent, error) {
	raw, err := fs.ReadFile(c.fsys, promptFile)
	if err != nil {
		return Agent{}, err
	}
	a.Prompt = strings.TrimRight(a.Prompt, "\n") + "\n\n" + strings.TrimSpace(string(raw)) + "\n"
	return a, nil
}

// Agent returns an agent definition by name.
func (c Config) Agent(name string) (Agent, error) {
	a, ok := c.agents[name]
	if !ok {
		return Agent{}, fmt.Errorf("%w: %q", ErrUnknownAgent, name)
	}
	return a, nil
}

// CLIVersion is the Claude Code CLI version this catalog pins, which the install step and the
// runner image install. It fails when the catalog pins none.
func (c Config) CLIVersion() (string, error) {
	if c.Claude.CLIVersion == "" {
		return "", errors.New("claude.yaml: cli.version is not set")
	}
	return c.Claude.CLIVersion, nil
}

// Plans reports whether the named agent refines or designs tickets, the work `/ai approve` and the
// feedback `/ai fix` apply to. An agent that is not defined does not.
func (c Config) Plans(name string) bool {
	a, err := c.Agent(name)
	return err == nil && (a.CanRefine || a.CanDesign || a.CanUX)
}

// Names returns the agent names.
func (c Config) Names() []string {
	out := make([]string, 0, len(c.agents))
	for n := range c.agents {
		out = append(out, n)
	}
	return out
}

type claudeFile struct {
	Auth struct {
		Mode string `yaml:"mode"`
		// Secret is refused: the mode decides it.
		Secret string `yaml:"secret"`
	} `yaml:"auth"`
	CLI *struct {
		Version string `yaml:"version"`
	} `yaml:"cli"`
	Models   map[string]string `yaml:"models"`
	Defaults struct {
		Model              string  `yaml:"model"`
		Effort             string  `yaml:"effort"`
		MaxTurns           int     `yaml:"max_turns"`
		Timeout            string  `yaml:"timeout"`
		TicketBudgetUSD    float64 `yaml:"ticket_budget_usd"`
		MaxTicketBudgetUSD float64 `yaml:"max_ticket_budget_usd"`
		Delegation         string  `yaml:"delegation"`
		SubagentMaxTurns   *int    `yaml:"subagent_max_turns"`
	} `yaml:"defaults"`
}

type agentFile struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Prompt      string `yaml:"prompt"`
	Model       string `yaml:"model"`
	Effort      string `yaml:"effort"`
	MaxTurns    int    `yaml:"max_turns"`
	Timeout     string `yaml:"timeout"`
	// Delegation is "on" or "off"; empty inherits defaults.delegation. Off needs DelegationReason.
	Delegation       string `yaml:"delegation"`
	DelegationReason string `yaml:"delegation_reason"`
	SubagentMaxTurns *int   `yaml:"subagent_max_turns"`
	// ModelBySize chooses the model by the ticket's size and design (Cells).
	ModelBySize map[string]cellFile `yaml:"model_by_size"`
	Tools       struct {
		Allow []string `yaml:"allow"`
		Deny  []string `yaml:"deny"`
	} `yaml:"tools"`
	Can struct {
		Comment   bool `yaml:"comment"`
		OpenPR    bool `yaml:"open_pr"`
		Review    bool `yaml:"review"`
		Reproduce bool `yaml:"reproduce"`
		Refine    bool `yaml:"refine"`
		Design    bool `yaml:"design"`
		UX        bool `yaml:"ux"`
	} `yaml:"can"`
}

var cliVersion = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$`)

var agentName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

func decodeStrict(raw []byte, out any) error {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	return dec.Decode(out)
}

// Load reads claude.yaml and agents/*.yaml from the root of fsys (the harness/ directory).
func Load(fsys fs.FS) (Config, error) {
	raw, err := fs.ReadFile(fsys, "claude.yaml")
	if err != nil {
		return Config{}, err
	}
	var cf claudeFile
	if err := decodeStrict(raw, &cf); err != nil {
		return Config{}, fmt.Errorf("claude.yaml: %w", err)
	}
	claude, err := cf.toDomain()
	if err != nil {
		return Config{}, fmt.Errorf("claude.yaml: %w", err)
	}

	cfg := Config{Claude: claude, agents: map[string]Agent{}, fsys: fsys, base: claude, defaultModel: cf.Defaults.Model, defs: map[string]definition{}}
	files, err := fs.Glob(fsys, "agents/*.yaml")
	if err != nil {
		return Config{}, err
	}
	var errs []error
	for _, f := range files {
		d, err := readDefinition(fsys, f)
		if err == nil {
			var a Agent
			if a, err = build(d, claude); err == nil {
				cfg.defs[a.Name], cfg.agents[a.Name] = d, a
				continue
			}
		}
		errs = append(errs, fmt.Errorf("%s: %w", f, err))
	}
	return cfg, errors.Join(errs...)
}

func (cf claudeFile) toDomain() (Claude, error) {
	c := Claude{AuthMode: cf.Auth.Mode, Models: cf.Models, MaxTurns: cf.Defaults.MaxTurns, TicketBudgetUSD: cf.Defaults.TicketBudgetUSD, MaxTicketBudgetUSD: cf.Defaults.MaxTicketBudgetUSD}
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(cf.Models)) {
		if err := CheckAlias(name, cf.Models[name]); err != nil {
			errs = append(errs, fmt.Errorf("models.%s: %w", name, err))
		}
	}
	if cf.CLI != nil {
		c.CLIVersion = cf.CLI.Version
		if !cliVersion.MatchString(c.CLIVersion) {
			errs = append(errs, fmt.Errorf("cli.version %q must look like 2.1.339", c.CLIVersion))
		}
	}
	if err := CheckAuthMode(c.AuthMode); err != nil {
		errs = append(errs, fmt.Errorf("auth.mode %w", err))
	}
	if cf.Auth.Secret != "" {
		errs = append(errs, errors.New("auth.secret is not accepted: the secret follows auth.mode (oauth_token: CLAUDE_CODE_OAUTH_TOKEN, api_key: ANTHROPIC_API_KEY)"))
	}
	model, err := resolveModel(cf.Defaults.Model, cf.Models)
	if err != nil {
		errs = append(errs, fmt.Errorf("defaults.model: %w", err))
	}
	c.Model = model
	c.Effort = cf.Defaults.Effort
	if err := CheckEffort(c.Effort); err != nil {
		errs = append(errs, fmt.Errorf("defaults.%w", err))
	}
	if err := CheckTurns(c.MaxTurns); err != nil {
		errs = append(errs, fmt.Errorf("defaults.max_turns %w", err))
	}
	if c.TicketBudgetUSD < 0 {
		errs = append(errs, errors.New("defaults.ticket_budget_usd must be 0 (no limit) or more"))
	}
	if err := CheckBudgetCeiling(c.TicketBudgetUSD, c.MaxTicketBudgetUSD); err != nil {
		errs = append(errs, fmt.Errorf("defaults.%w", err))
	}
	if c.Delegate, err = parseDelegation(cf.Defaults.Delegation, true); err != nil {
		errs = append(errs, fmt.Errorf("defaults.%w", err))
	}
	if c.SubagentMaxTurns, err = subagentTurns(cf.Defaults.SubagentMaxTurns, DefaultSubagentMaxTurns); err != nil {
		errs = append(errs, fmt.Errorf("defaults.%w", err))
	}
	c.Timeout, err = time.ParseDuration(cf.Defaults.Timeout)
	if err != nil || CheckTimeout(c.Timeout) != nil {
		errs = append(errs, fmt.Errorf("defaults.timeout %q is not a positive duration", cf.Defaults.Timeout))
	}
	return c, errors.Join(errs...)
}

// resolveModel accepts an alias from models: or a model id (CheckModelID).
func resolveModel(m string, aliases map[string]string) (string, error) {
	if id, ok := aliases[m]; ok {
		return id, nil
	}
	if CheckModelID(m) == nil {
		return m, nil
	}
	return "", fmt.Errorf("%q is %w", m, ErrUnknownModel)
}

// readDefinition reads an agent definition as written, and its prompt.
func readDefinition(fsys fs.FS, file string) (definition, error) {
	raw, err := fs.ReadFile(fsys, file)
	if err != nil {
		return definition{}, err
	}
	var af agentFile
	if err := decodeStrict(raw, &af); err != nil {
		return definition{}, err
	}
	if !agentName.MatchString(af.Name) || af.Name+".yaml" != path.Base(file) {
		return definition{}, fmt.Errorf("name %q must match the file name", af.Name)
	}
	prompt, err := fs.ReadFile(fsys, af.Prompt)
	if err != nil {
		return definition{}, fmt.Errorf("prompt: %w", err)
	}
	return definition{file: file, af: af, prompt: string(prompt)}, nil
}

// build makes an agent from its definition over the defaults of claude, whose aliases its model
// resolves against.
func build(d definition, claude Claude) (Agent, error) {
	af := d.af
	var err error
	a := Agent{
		Name: af.Name, Description: af.Description, Prompt: d.prompt,
		Model: claude.Model, Effort: claude.Effort, MaxTurns: claude.MaxTurns, Timeout: claude.Timeout,
		Allow: af.Tools.Allow, Deny: af.Tools.Deny, CanComment: af.Can.Comment,
		CanOpenPR: af.Can.OpenPR, CanReview: af.Can.Review, CanReproduce: af.Can.Reproduce, CanRefine: af.Can.Refine,
		CanDesign: af.Can.Design,
		CanUX:     af.Can.UX,
	}
	if n := countTrue(a.CanOpenPR, a.CanReview, a.CanReproduce, a.CanRefine, a.CanDesign, a.CanUX); n > 1 {
		return Agent{}, errors.New("can: an agent does one of open_pr, review, reproduce, refine, design and ux, not several")
	}
	if af.Model != "" {
		if a.Model, err = resolveModel(af.Model, claude.Models); err != nil {
			return Agent{}, fmt.Errorf("model: %w", err)
		}
	}
	if af.Effort != "" {
		if err := CheckEffort(af.Effort); err != nil {
			return Agent{}, err
		}
		a.Effort = af.Effort
	}
	if af.MaxTurns != 0 {
		if err := CheckTurns(af.MaxTurns); err != nil {
			return Agent{}, fmt.Errorf("max_turns %w", err)
		}
		a.MaxTurns = af.MaxTurns
	}
	if af.Timeout != "" {
		if a.Timeout, err = time.ParseDuration(af.Timeout); err != nil {
			return Agent{}, fmt.Errorf("timeout: %w", err)
		}
		if err := CheckTimeout(a.Timeout); err != nil {
			return Agent{}, fmt.Errorf("timeout %w", err)
		}
	}
	if len(a.Allow) == 0 {
		return Agent{}, errors.New("tools.allow must list at least one tool")
	}
	if a.Delegate, err = parseDelegation(af.Delegation, claude.Delegate); err != nil {
		return Agent{}, err
	}
	switch {
	case !a.Delegate && af.Delegation == DelegationOff && strings.TrimSpace(af.DelegationReason) == "":
		return Agent{}, errors.New("delegation_reason: an agent with delegation off must say why")
	case !a.Delegate && af.Delegation == DelegationOff:
		a.DelegateOffReason = strings.TrimSpace(af.DelegationReason)
	case !a.Delegate:
		a.DelegateOffReason = "defaults.delegation is off in claude.yaml"
	}
	if a.SubagentMaxTurns, err = subagentTurns(af.SubagentMaxTurns, claude.SubagentMaxTurns); err != nil {
		return Agent{}, err
	}
	if a.BySize, err = buildCells(af.ModelBySize, a, claude.Models); err != nil {
		return Agent{}, err
	}
	return a, nil
}

// Request is one agent run.
type Request struct {
	Agent Agent
	// Task is the user prompt: the question or the work, with the ticket's context.
	Task string
	// Dir is the working directory, a checkout of the repository.
	Dir string
	// Delegation is the run's subagent plan (Config.Plan); the zero value offers no subagent.
	Delegation Delegation
	// Resume, when set, runs the call as a resume of that CLI session (`claude -p --resume <id>`), in
	// Dir, where the CLI stores its sessions. It must be a UUID (ValidSessionID): Run refuses any other
	// with a *ResumeError and starts nothing.
	Resume string
	// MaxTurns is the call's turn limit; 0 means the agent's own (Agent.MaxTurns).
	MaxTurns int
	// StopHook, when set, gives the call a Stop hook that runs `harness check-hook` each time the agent
	// tries to stop (#423); nil gives none.
	StopHook *StopHook
	// Texts, when set, is the run's TextDir, which holds the full texts of the task's cut parts (#466):
	// the call may Read its files, the main agent and its subagents. Empty adds no rule.
	Texts string
	// Base is the branch the run's pull request targets (#461); in the job's sandbox, the call's
	// commands and its Stop hook's checks get HARNESS_BASE=origin/<Base>. Empty sets no variable.
	Base string
	// Log gets an entry for each command of the call stopped at a limit (#812), and for a call stopped at
	// the silence limit (#813); it carries the issue and the agent. Nil discards.
	Log *slog.Logger
}

// ResumeKind says why a call resumed the session of an earlier one; empty for a fresh call.
type ResumeKind string

const (
	// ResumeTurnLimit resumes a run its turn limit stopped.
	ResumeTurnLimit ResumeKind = "turn_limit"
	// ResumeCheckRetry resumes a run whose result failed the engine's checks, to retry it.
	ResumeCheckRetry ResumeKind = "check_retry"
)

// Result is the outcome of a run.
type Result struct {
	Text         string
	Turns        int
	Duration     time.Duration
	CostUSD      float64
	InputTokens  int
	OutputTokens int
	IsError      bool
	// CacheReadTokens and CacheWriteTokens are the input tokens read from and written to the prompt
	// cache, of all models.
	CacheReadTokens  int
	CacheWriteTokens int
	// Models are the model ids that did work in the run, the main agent's and its subagents', as the
	// CLI reports them; empty when it reports none. CostUSD and the tokens cover all of them.
	Models []string
	// ByModel is the CLI's usage per model id, for the usage record; nil when it reports none.
	ByModel map[string]usage.Usage
	// Delegation is the plan the run had; the dispatcher sets it, for the footer.
	Delegation Delegation
	// Resume is set on the result of a call that resumed a session: why it resumed.
	Resume ResumeKind
	// Segments are the figures of each resumed call this result includes, in run order, each with its
	// Resume kind. The figures above stay the totals of every call; each segment gets a usage record
	// of its own.
	Segments []Result
	// SessionID is the CLI's session of the call, which Request.Resume can resume; empty when the
	// stream gives none or gives one that is not a UUID.
	SessionID string
	// StopHook is what the call's Stop hook did, read back from its state after the call; nil for a
	// call without a hook.
	StopHook *HookOutcome
	// LastTool is the last tool call the call started, whatever the outcome; nil when it started none.
	LastTool *ToolCall
	// Problems are the harness problems the reply reported on `PROBLEM:` lines, distinct, in reply
	// order, at most five; the dispatcher fills them when it takes the lines out of Text.
	Problems []string

	// subtype is the result event's subtype ("success", "error_max_turns", …).
	subtype string

	// modelIn and modelCost are the input tokens and cost summed over the CLI's per-model figures, kept
	// for the opt-in real-CLI tests to compare with the totals.
	modelIn   int
	modelCost float64
	// rateLimit is the last rate_limit_event before the result whose status is not "allowed"; nil when
	// there is none.
	rateLimit *rateLimitInfo
}

// Runner runs an agent.
type Runner interface {
	Run(ctx context.Context, req Request) (Result, error)
}

func countTrue(bs ...bool) int {
	n := 0
	for _, b := range bs {
		if b {
			n++
		}
	}
	return n
}
