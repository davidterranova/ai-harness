// Package project reads the per-repository harness configuration, .ai-harness/project.yaml.
package project

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/optin"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/sandbox"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// Config is the configuration of one onboarded repository.
type Config struct {
	// DefaultWorkflow is used when a new ticket names no workflow.
	DefaultWorkflow string
	// Enabled maps each enabled workflow name to the version new tickets are pinned to. Decode leaves
	// LatestVersion for a workflow that follows the newest version; Resolve replaces it.
	Enabled map[string]int
	// Latest holds the enabled workflows that follow the newest version of the catalog, set by Resolve.
	Latest map[string]bool
	// MocksRender is mocks.render: the command that renders a mock-up of the designer to a PNG, run
	// as `<command> <page.html> <picture.png> <width>`; empty means no previews.
	MocksRender string
	// Checks are the shell commands that must pass before an agent's change is pushed.
	Checks []string
	// Agents adjusts agents for this repository; a workflow state's own override still wins.
	Agents map[string]AgentSettings
	// TicketBudgetUSD replaces the harness's per-ticket budget when set; 0 means no limit.
	TicketBudgetUSD *float64
	// MaxTicketBudgetUSD replaces the harness's ceiling on the budget a command may give a ticket
	// when set; 0 means no ceiling.
	MaxTicketBudgetUSD *float64
	// TicketBudgetBySize gives a ticket the budget of the size in its description's verdict block
	// (limits.ticket_budget_usd_by_size), keyed by agent.Sizes; nil when unset, empty or null. A size
	// it lacks falls back to TicketBudgetUSD, then the harness default.
	TicketBudgetBySize map[string]float64
	// ReviewRounds replaces the engine's review round cap when set: how many reviews that request
	// changes the reviewer may post before the ticket stops for a human.
	ReviewRounds *int
	// MaxReviewRounds replaces the engine's ceiling on the review rounds one command may grant when
	// set. It is the ceiling of a grant, not the cap.
	MaxReviewRounds *int
	// CommandTimeout is limits.command_timeout: how long an agent's Bash command may run; 0 means not set
	// (CommandLimit gives the limit in force).
	CommandTimeout time.Duration
	// Claude holds how this repository's agents reach Claude.
	Claude ClaudeSettings
	// DelegationOff turns off subagent delegation for all of the repository's agents
	// (`delegation: off`); it is on otherwise.
	DelegationOff bool
	// UpgradesOff stops the pull requests that propose a newer harness release (`upgrades: off`).
	UpgradesOff bool
	// UpgradesAuto lets the bot merge such a pull request itself when nothing in it asks for a person
	// (`upgrades: auto`).
	UpgradesAuto bool
	// UpgradesMinAge is how long a release must have been published before the bot moves the repository
	// to it (`upgrades_min_age`); 0 does not wait. It has no effect without UpgradesAuto.
	UpgradesMinAge time.Duration
	// Runners says where the repository's harness jobs run. Unset parts take the defaults of
	// AgentRunner and SyncRunner.
	Runners Runners
	// CIWorkflows holds the `name:` of each CI workflow whose end starts a reconcile (ci_workflows), in the
	// file's order and as written; nil when the key is missing, null or empty.
	CIWorkflows []string
	// Questions is the question policy of the refiner, the architect and the implementer (the
	// top-level questions key): QuestionsAsk or QuestionsDecide; Decode turns a missing or empty key
	// into QuestionsAsk.
	Questions string
	// Refinement holds how the repository's refiner treats open points.
	Refinement RefinementSettings
	// Autonomy is the repository's involvement level (the top-level autonomy key); Decode turns a
	// missing or empty key into AutonomyStandard. A ticket's own level may replace it (dispatch).
	Autonomy Autonomy
	// Sandbox holds the repository's additions to the sandbox's policy.
	Sandbox SandboxSettings
	// OptInTests are the repository's opt-in test suites (opt_in_tests), in the file's order; nil when
	// the key is missing or null.
	OptInTests []optin.Suite
}

// LatestVersion in Enabled stands for the newest version of the catalog in use, until Resolve.
const LatestVersion = 0

// latestWord is LatestVersion in project.yaml, where a workflow with no version means the same.
const latestWord = "latest"

// SandboxSettings are the repository's additions to the sandbox (the sandbox key).
type SandboxSettings struct {
	// AllowDomains are added to sandbox.DefaultDomains: exact domains or "*.domain" patterns.
	AllowDomains []string
}

// Autonomy is an involvement level: how closely a person steers a repository or a ticket.
type Autonomy string

// The values of autonomy.
const (
	// AutonomyGuided: the refiner, the architect and the implementer ask, whatever questions says.
	AutonomyGuided Autonomy = "guided"
	// AutonomyStandard: they follow questions and refinement.questions (also a missing key).
	AutonomyStandard Autonomy = "standard"
	// AutonomyAuto: they decide, whatever questions says.
	AutonomyAuto Autonomy = "auto"
)

// Autonomies are the levels, in the order help texts name them.
var Autonomies = []Autonomy{AutonomyGuided, AutonomyStandard, AutonomyAuto}

// autonomyValues words the accepted levels for an error.
var autonomyValues = fmt.Sprintf("%s, %s or %s", AutonomyGuided, AutonomyStandard, AutonomyAuto)

// ParseAutonomy reads a level, matched exactly.
func ParseAutonomy(v string) (Autonomy, error) {
	if l := Autonomy(v); slices.Contains(Autonomies, l) {
		return l, nil
	}
	return "", fmt.Errorf("%q is not a level: use %s", v, autonomyValues)
}

// Level is the repository's involvement level, AutonomyStandard when it is not set.
func (c Config) Level() Autonomy {
	if c.Autonomy == "" {
		return AutonomyStandard
	}
	return c.Autonomy
}

// Policy is the question policy the agents of a ticket follow.
type Policy struct {
	// Decides: the architect and the implementer decide open points on their own.
	Decides bool
	// RefinerDecides: the refiner decides open points on its own.
	RefinerDecides bool
}

// PolicyAt is the question policy at a level: guided asks, auto decides, and standard (or an empty
// level) follows questions and refinement.questions.
func (c Config) PolicyAt(level Autonomy) Policy {
	switch level {
	case AutonomyGuided:
		return Policy{}
	case AutonomyAuto:
		return Policy{Decides: true, RefinerDecides: true}
	}
	return Policy{Decides: c.Decides(), RefinerDecides: c.RefinerDecides()}
}

// checkAutonomy reads the autonomy key: missing or empty is standard, and only the levels pass. A
// level that contradicts a question key that is set is refused, naming both keys: guided with decide,
// auto with ask.
func checkAutonomy(n, top, refinement yaml.Node) (Autonomy, error) {
	v, ok, err := word("autonomy", n)
	if err != nil {
		return "", fmt.Errorf("autonomy: must be %s, not %s", autonomyValues, describe(n))
	}
	if !ok || v == "" {
		return AutonomyStandard, nil
	}
	level, err := ParseAutonomy(v)
	if err != nil {
		return "", fmt.Errorf("autonomy: %q must be %s", v, autonomyValues)
	}
	contradicts := map[Autonomy]string{AutonomyGuided: QuestionsDecide, AutonomyAuto: QuestionsAsk}[level]
	if contradicts == "" {
		return level, nil
	}
	var errs []error
	for _, k := range []struct {
		key string
		n   yaml.Node
	}{{"questions", top}, {"refinement.questions", refinement}} {
		if q, set, _ := checkQuestions(k.key, k.n); set && q == contradicts {
			errs = append(errs, fmt.Errorf("autonomy (%q) and %s (%q) contradict: %s sets the question policy itself, so remove %s or use autonomy: standard", level, k.key, q, level, k.key))
		}
	}
	return level, errors.Join(errs...)
}

// The values of questions and refinement.questions.
const (
	// QuestionsAsk: an agent asks whenever it cannot go on without guessing (the default).
	QuestionsAsk = "ask"
	// QuestionsDecide: an agent decides open points on its own, records them, and asks only about an
	// unclear goal, a missing threshold or a costly option nothing favours.
	QuestionsDecide = "decide"
)

// RefinementSettings are a repository's choices about the refiner.
type RefinementSettings struct {
	// Questions is the refiner's policy: refinement.questions when it is set, else the top-level
	// questions. Decode turns a missing or empty value into QuestionsAsk.
	Questions string
	// Challenge is which refined tickets a challenger reads in the same job (refinement.challenge);
	// Decode turns a missing key into ChallengeOff.
	Challenge ChallengeMode
	// UX is refinement.ux: the refiner judges how much a ticket changes the user interface, and a
	// ux-critic reads the ones that do.
	UX bool
}

// Decides reports whether the architect and the implementer decide open points on their own (the
// top-level questions: decide). refinement.questions does not reach them.
func (c Config) Decides() bool { return c.Questions == QuestionsDecide }

// RefinerDecides reports whether the refiner decides open points on its own: refinement.questions:
// decide, or the top-level questions: decide.
func (c Config) RefinerDecides() bool { return c.Refinement.Questions == QuestionsDecide }

// ChallengeMode is a value of refinement.challenge.
type ChallengeMode string

// The values of refinement.challenge.
const (
	// ChallengeOff: no round is challenged (also a missing key).
	ChallengeOff ChallengeMode = "off"
	// ChallengeRisky: a round is challenged only when its refined ticket is risky: the refiner's
	// design verdict is required, or the description holds a proposed split.
	ChallengeRisky ChallengeMode = "risky"
	// ChallengeOn: every round is challenged.
	ChallengeOn ChallengeMode = "on"
)

// Challenges is the repository's refinement.challenge, ChallengeOff when it is not set.
func (c Config) Challenges() ChallengeMode {
	if c.Refinement.Challenge == "" {
		return ChallengeOff
	}
	return c.Refinement.Challenge
}

// challengeValues words the accepted values of refinement.challenge for an error.
var challengeValues = fmt.Sprintf("%s, %s or %s", ChallengeOff, ChallengeRisky, ChallengeOn)

// challengeMode is refinement.challenge in the file: a scalar, matched exactly by Decode. yaml.v3
// reads an unquoted on, yes or true into it as that word, so the check is on the text.
type challengeMode string

func (c *challengeMode) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.ScalarNode {
		return fmt.Errorf("line %d: refinement.challenge must be %s", n.Line, challengeValues)
	}
	*c = challengeMode(n.Value)
	return nil
}

// checkChallenge reads refinement.challenge: missing means off, and only off, risky and on pass.
func checkChallenge(v *challengeMode) (ChallengeMode, error) {
	if v == nil {
		return ChallengeOff, nil
	}
	switch m := ChallengeMode(*v); m {
	case ChallengeOff, ChallengeRisky, ChallengeOn:
		return m, nil
	}
	return "", fmt.Errorf("refinement.challenge: %q must be %s", string(*v), challengeValues)
}

// checkUX reads refinement.ux: missing means off, and only off and on pass. It is read as text, for
// the same reason as refinement.challenge.
func checkUX(v *challengeMode) (bool, error) {
	switch {
	case v == nil || *v == "off":
		return false, nil
	case *v == "on":
		return true, nil
	}
	return false, fmt.Errorf("refinement.ux: %q must be off or on", string(*v))
}

// checkQuestions reads one question key (questions or refinement.questions): missing, null or empty
// is not set (ok false), and only ask and decide pass, matched exactly.
func checkQuestions(key string, n yaml.Node) (v string, ok bool, err error) {
	bad := fmt.Errorf("%s: must be %s or %s, not %s", key, QuestionsAsk, QuestionsDecide, describe(n))
	if isSet(n) && n.Kind != yaml.ScalarNode {
		return "", false, bad
	}
	if v, ok, err = word(key, n); err != nil {
		return "", false, bad
	}
	switch {
	case !ok || v == "":
		return "", false, nil
	case v == QuestionsAsk, v == QuestionsDecide:
		return v, true, nil
	}
	return "", false, fmt.Errorf("%s: %q must be %s or %s", key, v, QuestionsAsk, QuestionsDecide)
}

// readQuestions reads both question keys: the top-level policy, and the refiner's, which is
// refinement.questions when set, else the top-level one. Two set keys must agree.
func readQuestions(top, refinement yaml.Node) (all, refiner string, err error) {
	t, tok, terr := checkQuestions("questions", top)
	r, rok, rerr := checkQuestions("refinement.questions", refinement)
	if err := errors.Join(terr, rerr); err != nil {
		return "", "", err
	}
	if tok && rok && t != r {
		return "", "", fmt.Errorf("questions (%q) and refinement.questions (%q) differ: set one key, or the same value in both", t, r)
	}
	all = QuestionsAsk
	if tok {
		all = t
	}
	refiner = all
	if rok {
		refiner = r
	}
	return all, refiner, nil
}

// DefaultRunsOn is the runner label of a job that names none.
const DefaultRunsOn = "ubuntu-latest"

const (
	// DefaultAgentJobTimeout is the time limit of the agents job (its timeout-minutes) in a repository
	// that sets no runners.agent.timeout.
	DefaultAgentJobTimeout = 55 * time.Minute
	// AgentJobReserve is the end of the agents job that the engine keeps for itself: no agent or check
	// runs in it, so the job's limit must be longer.
	AgentJobReserve = 5 * time.Minute
)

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
	// Options are the docker options of Container, on one line; empty keeps the harness's own (those a
	// GitHub-hosted runner needs, else none). Only the agent job has them.
	Options string
	// Setup are shell commands run, in order, before the agents. Only the agent job has them.
	Setup []string
	// Timeout is the time limit of the job, in whole minutes; 0 means not set (AgentJobTimeout gives the
	// limit in force). Only the agent job has one.
	Timeout time.Duration
}

// AgentJobTimeout is the time limit of the agents job in force: runners.agent.timeout, else
// DefaultAgentJobTimeout. The workflows are rendered with it; a running job has the limit of the
// workflow that started it, which may be an older one.
func (c Config) AgentJobTimeout() time.Duration {
	if t := c.Runners.Agent.Timeout; t != 0 {
		return t
	}
	return DefaultAgentJobTimeout
}

// CommandLimit is how long an agent's Bash command may run: limits.command_timeout, else
// agent.DefaultCommandTimeout.
func (c Config) CommandLimit() time.Duration {
	if c.CommandTimeout != 0 {
		return c.CommandTimeout
	}
	return agent.DefaultCommandTimeout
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
	// Models add model aliases, or replace claude.yaml's of the same name (claude.models).
	Models map[string]string
	// Defaults replace claude.yaml's defaults for this repository's agents (claude.defaults).
	Defaults agent.Settings
}

// AgentSettings are a repository's adjustments to one agent.
type AgentSettings struct {
	// Settings replace the agent definition's: a model (an alias or a model id), an effort, turn
	// limits and a time limit.
	agent.Settings
	// Allow and Deny are added to the agent's tool rules.
	Allow, Deny []string
}

// Repo is what the repository changes of the harness's Claude settings, for agent.Config.ForRepo.
func (c Config) Repo() agent.RepoSettings {
	r := agent.RepoSettings{Models: c.Claude.Models, Defaults: c.Claude.Defaults}
	for name, a := range c.Agents {
		if r.Agents == nil {
			r.Agents = map[string]agent.RepoAgent{}
		}
		r.Agents[name] = agent.RepoAgent{Settings: a.Settings, Allow: a.Allow, Deny: a.Deny}
	}
	return r
}

// Pin returns the reference a new ticket of the named workflow is pinned to.
func (c Config) Pin(name string) (workflow.Ref, bool) {
	v, ok := c.Enabled[name]
	return workflow.Ref{Name: name, Version: v}, ok
}

// WorkflowChoice is the workflow version an issue's labels choose (WorkflowFor).
type WorkflowChoice struct {
	Ref workflow.Ref
	// Found are the workflow labels the issue carries, sorted.
	Found []string
	// Problem says why no version applies, "" when Ref does.
	Problem string
}

// WorkflowFor chooses the workflow version of an issue from its labels: the first workflow label,
// pinned by this configuration when it names no version, else the default workflow's pin. The board
// sync and the dispatch's placement of a new issue both choose by it (FR-9 of #438).
func (c Config) WorkflowFor(labels []string, cat workflow.Catalog) WorkflowChoice {
	var ch WorkflowChoice
	for _, l := range labels {
		if strings.HasPrefix(l, workflow.LabelPrefix) {
			ch.Found = append(ch.Found, l)
		}
	}
	sort.Strings(ch.Found)
	if len(ch.Found) == 0 {
		ch.Ref, _ = c.Pin(c.DefaultWorkflow)
	} else {
		name, version, ok := workflow.ParseLabel(ch.Found[0])
		switch {
		case !ok:
			ch.Problem = fmt.Sprintf("`%s` is not a valid workflow label. Use `workflow/<name>`, for example `%s`.", ch.Found[0], workflow.BareLabel(c.DefaultWorkflow))
			return ch
		case version == 0:
			pinned, enabled := c.Pin(name)
			if !enabled {
				quoted := make([]string, 0, len(c.Enabled))
				for _, n := range c.EnabledNames() {
					quoted = append(quoted, "`"+n+"`")
				}
				ch.Problem = fmt.Sprintf("Workflow `%s` is not enabled in this repository. Enabled: %s.", name, strings.Join(quoted, ", "))
				return ch
			}
			ch.Ref = pinned
		default:
			ch.Ref = workflow.Ref{Name: name, Version: version}
		}
	}
	if _, ok := cat.Get(ch.Ref); !ok {
		ch.Problem = fmt.Sprintf("Workflow `%s` does not exist in the harness catalog.", ch.Ref)
	}
	return ch
}

// EntryState is the state a new issue of workflow w enters (FR-9 of #438): under `autonomy: auto`,
// the state `/ai refine` moves the first state to, when the first state has no agent; else the first
// state. The repository's key alone counts: a new issue has no record (A-7).
func (c Config) EntryState(w workflow.Workflow) workflow.State {
	return w.EntryState(c.Autonomy == AutonomyAuto)
}

// SteerLine says how a person steers the engine-made moves (FR-17 of #438).
const SteerLine = "To steer: `/ai stop` pauses the ticket, or add `--autonomy guided` to your next `/ai refine`, `/ai approve` or `/ai start` so the engine moves it no more."

// PlacementMarker is the marker of the engine's placement of a new issue of workflow w in entry
// (FR-9, FR-17 of #438), in the bot's comment about it: the board sync and the dispatch both place a
// new issue, and the one that finds it already posted adds no second note (NFR-3).
func PlacementMarker(w workflow.Workflow, entry workflow.State) string {
	return fmt.Sprintf("<!-- ai-harness:auto-move event=placed from=%s to=%s entry=0 round=0 -->", w.FirstState().ID, entry.ID)
}

// PlacementNote is the note on the engine's placement of a new issue of workflow w in entry, which the
// board sync and the dispatch both post (FR-17 of #438): what moved, why, how to steer, and the marker.
func PlacementNote(w workflow.Workflow, entry workflow.State) string {
	what := ""
	if entry.OnEnter != nil {
		what = fmt.Sprintf(", where the `%s` agent works on it", entry.OnEnter.Agent)
	}
	return fmt.Sprintf("🤖 **Placed by the engine** (`autonomy: auto`): this new issue went from **%s** straight to **%s**%s, because the repository's involvement level is `auto`. %s %s",
		w.FirstState().Column, entry.Column, what, SteerLine, PlacementMarker(w, entry))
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

// Resolve gives each workflow that follows the latest version the newest one of the catalog, then
// validates the configuration. Every reader of Enabled works on a resolved configuration, so the
// version follows the harness release in use.
func (c Config) Resolve(cat workflow.Catalog) (Config, error) {
	out := c
	out.Enabled, out.Latest = maps.Clone(c.Enabled), maps.Clone(c.Latest)
	var errs []error
	for _, name := range c.EnabledNames() {
		if c.Enabled[name] != LatestVersion {
			continue
		}
		versions := cat.Versions(name)
		if len(versions) == 0 {
			errs = append(errs, fmt.Errorf("workflows.enabled: workflow %q is not in the catalog", name))
			continue
		}
		out.Enabled[name] = versions[len(versions)-1].Version
		if out.Latest == nil {
			out.Latest = map[string]bool{}
		}
		out.Latest[name] = true
	}
	if err := errors.Join(errs...); err != nil {
		return Config{}, err
	}
	if err := out.Validate(cat); err != nil {
		return Config{}, err
	}
	return out, nil
}

// VersionText is the version of an enabled workflow as project.yaml writes it: latest or a number.
func (c Config) VersionText(name string) string {
	if v := c.Enabled[name]; v != LatestVersion && !c.Latest[name] {
		return strconv.Itoa(v)
	}
	return latestWord
}

// readEnabled reads workflows.enabled: a version number pins a workflow, latest or no value follows
// the newest version.
func readEnabled(nodes map[string]yaml.Node) (map[string]int, error) {
	if nodes == nil {
		return nil, nil
	}
	out := make(map[string]int, len(nodes))
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(nodes)) {
		n := nodes[name]
		if n.Kind == yaml.AliasNode {
			n = *n.Alias
		}
		var v int
		switch {
		case !isSet(n), n.Kind == yaml.ScalarNode && n.Value == latestWord:
			out[name] = LatestVersion
		case n.Kind == yaml.ScalarNode && n.ShortTag() == "!!int" && n.Decode(&v) == nil && v >= 1:
			out[name] = v
		default:
			errs = append(errs, fmt.Errorf("workflows.enabled.%s: must be %s or a version number of 1 or more, not %s", name, latestWord, describe(n)))
		}
	}
	return out, errors.Join(errs...)
}

// readUpgrades reads the upgrades key: propose (also a missing key), auto or off.
func readUpgrades(n yaml.Node) (off, auto bool, err error) {
	switch {
	case !isSet(n), n.Kind == yaml.ScalarNode && n.Value == "propose":
		return false, false, nil
	case n.Kind == yaml.ScalarNode && n.Value == "auto":
		return false, true, nil
	case n.Kind == yaml.ScalarNode && n.Value == "off":
		return true, false, nil
	}
	return false, false, fmt.Errorf("upgrades: must be propose, auto or off, not %s", describe(n))
}

// readMinAge reads the upgrades_min_age key: a duration of 0 or more; a missing key is 0.
func readMinAge(n yaml.Node) (time.Duration, error) {
	if !isSet(n) {
		return 0, nil
	}
	if n.Kind == yaml.ScalarNode {
		if d, err := time.ParseDuration(n.Value); err == nil && d >= 0 {
			return d, nil
		}
	}
	return 0, fmt.Errorf("upgrades_min_age: must be a duration of 0 or more, such as 6h, not %s", describe(n))
}

// Validate checks a resolved configuration against the catalog.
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
// empty setup command, a valid time limit, and no setup or time limit for the board-sync job.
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
	if strings.ContainsAny(r.Agent.Options, "\r\n") {
		errs = append(errs, errors.New("runners.agent.options: must be one line"))
	}
	if r.Agent.Options != "" && r.Agent.Container == "" {
		errs = append(errs, errors.New("runners.agent.options: they are the options of runners.agent.container, which is not set"))
	}
	if r.Sync.Options != "" {
		errs = append(errs, errors.New("runners.sync.options: only the agent job's container takes options (use runners.agent.options)"))
	}
	if len(r.Sync.Setup) > 0 {
		errs = append(errs, errors.New("runners.sync.setup: setup runs in the agent job only; the board-sync job has none (use runners.agent.setup)"))
	}
	if r.Agent.Timeout != 0 {
		errs = append(errs, checkAgentJobTimeout(r.Agent.Timeout))
	}
	if r.Sync.Timeout != 0 {
		errs = append(errs, errSyncTimeout)
	}
	return errors.Join(errs...)
}

// errSyncTimeout refuses a time limit for the light jobs, whose limits are fixed.
var errSyncTimeout = errors.New("runners.sync.timeout is not accepted: only the agents job's time limit can be set (use runners.agent.timeout)")

// checkAgentJobTimeout checks a time limit of the agents job that is set: whole minutes, as the
// platforms take no less, and longer than the engine's reserve.
func checkAgentJobTimeout(d time.Duration) error {
	switch {
	case d%time.Minute != 0:
		return fmt.Errorf("runners.agent.timeout: must be a whole number of minutes, such as 90m, not %s", d)
	case d <= AgentJobReserve:
		return fmt.Errorf("runners.agent.timeout: must be longer than the %d minutes the engine keeps in reserve, not %s", int(AgentJobReserve.Minutes()), d)
	}
	return nil
}

type runnerFile struct {
	RunsOn    labels   `yaml:"runs_on"`
	Container string   `yaml:"container"`
	Options   string   `yaml:"options"`
	Setup     []string `yaml:"setup"`
	// Read as a node, so that a value that is not a duration is refused with its key.
	Timeout yaml.Node `yaml:"timeout"`
}

func (r runnerFile) runner() Runner {
	return Runner{RunsOn: r.RunsOn, Container: r.Container, Options: strings.TrimSpace(r.Options), Setup: r.Setup}
}

// readRunners reads the runners key. Of its values it checks the time limits only, since a written 0m
// can no longer be told from a missing key afterwards; Runners.Validate checks the rest.
func readRunners(agentFile, syncFile runnerFile) (Runners, error) {
	r := Runners{Agent: agentFile.runner(), Sync: syncFile.runner()}
	var errs []error
	if hasText(agentFile.Timeout) {
		v, _, err := word("runners.agent.timeout", agentFile.Timeout)
		if err == nil {
			r.Agent.Timeout, err = time.ParseDuration(v)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("runners.agent.timeout: must be a duration such as 90m or 2h, not %s", describe(agentFile.Timeout)))
		} else {
			errs = append(errs, checkAgentJobTimeout(r.Agent.Timeout))
		}
	}
	if hasText(syncFile.Timeout) {
		errs = append(errs, errSyncTimeout)
	}
	return r, errors.Join(errs...)
}

// hasText reports whether a key is given a value other than the empty string.
func hasText(n yaml.Node) bool {
	return isSet(n) && (n.Kind != yaml.ScalarNode || n.Value != "")
}

type fileModel struct {
	Workflows struct {
		Default string `yaml:"default"`
		// Read as nodes: a version is a number, latest, or nothing.
		Enabled map[string]yaml.Node `yaml:"enabled"`
	} `yaml:"workflows"`
	Checks         []string                     `yaml:"checks"`
	Delegation     string                       `yaml:"delegation"`
	Upgrades       yaml.Node                    `yaml:"upgrades"`
	UpgradesMinAge yaml.Node                    `yaml:"upgrades_min_age"`
	Agents         map[string]agentSettingsFile `yaml:"agents"`
	Limits         struct {
		TicketBudgetUSD    *float64 `yaml:"ticket_budget_usd"`
		MaxTicketBudgetUSD *float64 `yaml:"max_ticket_budget_usd"`
		// Read as a node, so that a value that is not a number is refused with its key.
		TicketBudgetBySize yaml.Node `yaml:"ticket_budget_usd_by_size"`
		// The round keys are read as nodes: decoded straight into an int, 2.5 or three would fail
		// with a yaml error that names neither key.
		ReviewRounds    yaml.Node `yaml:"review_rounds"`
		MaxReviewRounds yaml.Node `yaml:"max_review_rounds"`
		// Read as a node, so that a value that is not a duration is refused with its key.
		CommandTimeout yaml.Node `yaml:"command_timeout"`
	} `yaml:"limits"`
	// The keys of claude are read as nodes, so that a value of the wrong type is refused with its key,
	// and cli is declared only to be refused with the reason.
	Claude struct {
		Auth     yaml.Node            `yaml:"auth"`
		CLI      yaml.Node            `yaml:"cli"`
		Models   map[string]yaml.Node `yaml:"models"`
		Defaults struct {
			Run settingsFile `yaml:",inline"`
			// Declared only to be refused with the key to use.
			TicketBudgetUSD    yaml.Node `yaml:"ticket_budget_usd"`
			MaxTicketBudgetUSD yaml.Node `yaml:"max_ticket_budget_usd"`
			Delegation         yaml.Node `yaml:"delegation"`
		} `yaml:"defaults"`
	} `yaml:"claude"`
	Runners struct {
		Agent runnerFile `yaml:"agent"`
		Sync  runnerFile `yaml:"sync"`
	} `yaml:"runners"`
	// Read as a node, so that an entry that is not a string is refused instead of converted.
	CIWorkflows yaml.Node `yaml:"ci_workflows"`
	// The question keys and autonomy are read as nodes, so that a list or a mapping is refused with
	// its key.
	Questions  yaml.Node `yaml:"questions"`
	Autonomy   yaml.Node `yaml:"autonomy"`
	Refinement struct {
		Questions yaml.Node      `yaml:"questions"`
		Challenge *challengeMode `yaml:"challenge"`
		UX        *challengeMode `yaml:"ux"`
	} `yaml:"refinement"`
	Mocks struct {
		Render string `yaml:"render"`
	} `yaml:"mocks"`
	Sandbox struct {
		AllowDomains []string `yaml:"allow_domains"`
	} `yaml:"sandbox"`
	// Entries are pointers, so that a null entry is kept, and refused, instead of dropped.
	OptInTests []*suiteFile `yaml:"opt_in_tests"`
}

// engineWorkflows are the names of the workflows onboarding generates. The end of one of them must not
// start the harness, which would then start itself in a loop.
var engineWorkflows = []string{"agents", "harness", "harness-upgrade"}

// readCIWorkflows reads ci_workflows: a list of workflow names, kept as written. Missing, null or empty is
// nil. The names go into the filter of a workflow_run trigger, which reads some characters as a pattern: a
// name that holds one is refused, as it could match a workflow of the engine.
func readCIWorkflows(n yaml.Node) ([]string, error) {
	n = resolveAlias(n)
	if !isSet(n) {
		return nil, nil
	}
	if n.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("ci_workflows: must be a list of workflow names, not %s", describe(n))
	}
	var names []string
	var errs []error
	for i, entry := range n.Content {
		e := resolveAlias(*entry)
		if err := checkCIWorkflow(e, names); err != nil {
			errs = append(errs, fmt.Errorf("ci_workflows[%d]: %w", i, err))
			continue
		}
		names = append(names, e.Value)
	}
	return names, errors.Join(errs...)
}

// checkCIWorkflow checks an entry of ci_workflows against the rules and the names before it.
func checkCIWorkflow(n yaml.Node, before []string) error {
	name := n.Value
	switch {
	case !isSet(n):
		return errors.New("must be the name of a workflow, not empty")
	case n.Kind != yaml.ScalarNode:
		return fmt.Errorf("must be the name of a workflow, not %s", describe(n))
	case n.ShortTag() != "!!str":
		return fmt.Errorf("%s is not a string: quote it", name)
	case slices.Contains(before, name):
		return fmt.Errorf("%q is listed twice", name)
	}
	return CheckCIWorkflowName(name)
}

// CheckCIWorkflowName refuses a workflow name that ci_workflows cannot hold.
func CheckCIWorkflowName(name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return fmt.Errorf("must be the name of a workflow, not the empty name %q", name)
	case strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }):
		return fmt.Errorf("%q holds a line break or another control character", name)
	case strings.ContainsAny(name, `*?+[]\`), strings.HasPrefix(name, "!"):
		return fmt.Errorf(`%q holds a character of a filter pattern (*, ?, +, [, ], \ or a leading !): rename the workflow to list it`, name)
	case slices.ContainsFunc(engineWorkflows, func(w string) bool { return strings.EqualFold(w, strings.TrimSpace(name)) }):
		return fmt.Errorf("%q is a workflow of the harness, which must not start itself", name)
	}
	return nil
}

// resolveAlias returns the node an alias stands for, and any other node as it is.
func resolveAlias(n yaml.Node) yaml.Node {
	if n.Kind == yaml.AliasNode {
		return *n.Alias
	}
	return n
}

// suiteFile is an entry of opt_in_tests.
type suiteFile struct {
	Name    string   `yaml:"name"`
	Command string   `yaml:"command"`
	Paths   []string `yaml:"paths"`
}

// readOptInTests reads opt_in_tests and checks it (optin.ValidateAll); missing or null is nil. A null
// entry reads as an empty one.
func readOptInTests(entries []*suiteFile) ([]optin.Suite, error) {
	var suites []optin.Suite
	for _, e := range entries {
		if e == nil {
			e = &suiteFile{}
		}
		suites = append(suites, optin.Suite{Name: e.Name, Command: e.Command, Paths: e.Paths})
	}
	return suites, optin.ValidateAll(suites)
}

// sizeBudgetsKey is the key of the budgets by size, which names each of its errors.
const sizeBudgetsKey = "limits.ticket_budget_usd_by_size"

// readSizeBudgets reads limits.ticket_budget_usd_by_size: a mapping from the sizes of agent.Sizes to a
// budget in dollars above 0. Missing, null or empty is nil, so that the key changes nothing then.
func readSizeBudgets(n yaml.Node) (map[string]float64, error) {
	if !isSet(n) {
		return nil, nil
	}
	if n.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s: must be a mapping from %s to a budget in dollars, not %s", sizeBudgetsKey, strings.Join(agent.Sizes, ", "), describe(n))
	}
	var out map[string]float64
	var errs []error
	for i := 0; i+1 < len(n.Content); i += 2 {
		size, v := n.Content[i].Value, n.Content[i+1]
		key := sizeBudgetsKey + "." + size
		if !agent.IsSize(size) {
			errs = append(errs, fmt.Errorf("%s: unknown size; the sizes are %s", key, strings.Join(agent.Sizes, ", ")))
			continue
		}
		var usd float64
		if v.Kind != yaml.ScalarNode || (v.ShortTag() != "!!int" && v.ShortTag() != "!!float") || v.Decode(&usd) != nil {
			errs = append(errs, fmt.Errorf("%s: must be a budget in dollars, not %s", key, describe(*v)))
			continue
		}
		if usd <= 0 || math.IsNaN(usd) || math.IsInf(usd, 0) {
			errs = append(errs, fmt.Errorf("%s: must be more than 0, not %s (limits.ticket_budget_usd: 0 already means no limit)", key, v.Value))
			continue
		}
		if out == nil {
			out = map[string]float64{}
		}
		out[size] = usd
	}
	return out, errors.Join(errs...)
}

// BaseBudget is the budget of a ticket that neither its size nor a command sets, from the harness
// default (defaults.ticket_budget_usd of harness/claude.yaml): limits.ticket_budget_usd, else that
// default; 0 means no limit.
func (c Config) BaseBudget(harnessBudget float64) float64 {
	if c.TicketBudgetUSD != nil {
		return *c.TicketBudgetUSD
	}
	return harnessBudget
}

// BudgetCeiling is the ceiling in force on a ticket's budget, from the harness's budget and ceiling
// (defaults of harness/claude.yaml); 0 means no ceiling. It is limits.max_ticket_budget_usd, else the
// harness's, raised to the base budget, and there is none when either is 0, since a budget can then
// only be lowered. The size of a ticket plays no part in it.
func (c Config) BudgetCeiling(harnessBudget, harnessCeiling float64) float64 {
	ceiling := harnessCeiling
	if c.MaxTicketBudgetUSD != nil {
		ceiling = *c.MaxTicketBudgetUSD
	}
	base := c.BaseBudget(harnessBudget)
	if ceiling == 0 || base == 0 {
		return 0
	}
	return math.Max(ceiling, base)
}

// CheckSizeBudgets refuses a budget by size above the ceiling in force (BudgetCeiling), from the
// harness's budget and ceiling. `harness validate` runs it; a job does not, so that a ceiling lowered
// after validation caps the value at run time instead.
func (c Config) CheckSizeBudgets(harnessBudget, harnessCeiling float64) error {
	return c.checkSizeBudgets(c.BudgetCeiling(harnessBudget, harnessCeiling))
}

// checkSizeBudgets refuses a budget by size above ceiling; 0 means no ceiling.
func (c Config) checkSizeBudgets(ceiling float64) error {
	if ceiling <= 0 {
		return nil
	}
	var errs []error
	for _, size := range agent.Sizes {
		if usd, ok := c.TicketBudgetBySize[size]; ok && usd > ceiling {
			errs = append(errs, fmt.Errorf("%s.%s: $%.2f is above $%.2f, the ceiling in force (limits.max_ticket_budget_usd, else max_ticket_budget_usd of harness/claude.yaml)", sizeBudgetsKey, size, usd, ceiling))
		}
	}
	return errors.Join(errs...)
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

// readCommandTimeout reads limits.command_timeout: a positive duration; missing, null or empty is 0.
func readCommandTimeout(n yaml.Node) (time.Duration, error) {
	if !hasText(n) {
		return 0, nil
	}
	const key = "limits.command_timeout"
	if v, _, err := word(key, n); err == nil {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d, nil
		}
	}
	return 0, fmt.Errorf("%s: must be a duration of more than 0, such as 15m, not %s", key, describe(n))
}

type agentSettingsFile struct {
	Run   settingsFile `yaml:",inline"`
	Tools struct {
		Allow []string `yaml:"allow"`
		Deny  []string `yaml:"deny"`
	} `yaml:"tools"`
}

// settingsFile are the run settings of claude.defaults and agents.<name>, read as nodes.
type settingsFile struct {
	Model            yaml.Node `yaml:"model"`
	Effort           yaml.Node `yaml:"effort"`
	MaxTurns         yaml.Node `yaml:"max_turns"`
	Timeout          yaml.Node `yaml:"timeout"`
	SubagentMaxTurns yaml.Node `yaml:"subagent_max_turns"`
}

// isSet reports whether a key is given a value: a missing key is a zero Node, and null counts as
// missing, as for the budget keys.
func isSet(n yaml.Node) bool { return n.Kind != 0 && n.ShortTag() != "!!null" }

// word reads a string value of key; ok is false when the key is not set.
func word(key string, n yaml.Node) (v string, ok bool, err error) {
	if !isSet(n) {
		return "", false, nil
	}
	if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!str" {
		return "", false, fmt.Errorf("%s: must be a word, not %s", key, describe(n))
	}
	return n.Value, true, nil
}

// describe words a node for an error: its text, or its kind.
func describe(n yaml.Node) string {
	switch n.Kind {
	case yaml.ScalarNode:
		return strconv.Quote(n.Value)
	case yaml.MappingNode:
		return "a mapping"
	case yaml.SequenceNode:
		return "a list"
	}
	return "this value"
}

// turns reads a turn limit: a whole number of 1 or more.
func turns(key string, n yaml.Node) (int, error) {
	if !isSet(n) {
		return 0, nil
	}
	var v int
	if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!int" || n.Decode(&v) != nil {
		return 0, fmt.Errorf("%s: must be a whole number of 1 or more, not %s", key, describe(n))
	}
	if err := agent.CheckTurns(v); err != nil {
		return 0, fmt.Errorf("%s %w", key, err)
	}
	return v, nil
}

// readSettings reads the run settings at key (claude.defaults or agents.<name>), with the value rules
// of claude.yaml (agent.Settings.Check).
func readSettings(key string, f settingsFile) (agent.Settings, error) {
	var s agent.Settings
	var errs []error
	if v, ok, err := word(key+".model", f.Model); err != nil {
		errs = append(errs, err)
	} else if ok {
		if err := agent.CheckModelRef(v); err != nil {
			errs = append(errs, fmt.Errorf("%s.model: %w", key, err))
		}
		s.Model = v
	}
	if v, ok, err := word(key+".effort", f.Effort); err != nil {
		errs = append(errs, err)
	} else if ok {
		if err := agent.CheckEffort(v); err != nil || v == "" {
			errs = append(errs, fmt.Errorf("%s.effort: %q must be one of %s", key, v, strings.Join(agent.Efforts, ", ")))
		}
		s.Effort = v
	}
	var err error
	if s.MaxTurns, err = turns(key+".max_turns", f.MaxTurns); err != nil {
		errs = append(errs, err)
	}
	if s.SubagentMaxTurns, err = turns(key+".subagent_max_turns", f.SubagentMaxTurns); err != nil {
		errs = append(errs, err)
	}
	if v, ok, err := word(key+".timeout", f.Timeout); err != nil {
		errs = append(errs, fmt.Errorf("%s: must be a duration such as 30m, not %s", key+".timeout", describe(f.Timeout)))
	} else if ok {
		d, perr := time.ParseDuration(v)
		switch {
		case perr != nil:
			errs = append(errs, fmt.Errorf("%s.timeout: must be a duration such as 30m, not %q", key, v))
		case agent.CheckTimeout(d) != nil:
			errs = append(errs, fmt.Errorf("%s.timeout %w", key, agent.CheckTimeout(d)))
		default:
			s.Timeout = d
		}
	}
	return s, errors.Join(errs...)
}

// readClaude reads the claude key: auth (the mode only), models and defaults. It refuses what a
// repository cannot change, with the reason or the key to use.
func readClaude(m fileModel) (ClaudeSettings, error) {
	var c ClaudeSettings
	var errs []error
	if a := m.Claude.Auth; isSet(a) {
		if a.Kind != yaml.ScalarNode {
			errs = append(errs, errors.New("claude.auth takes the mode only (oauth_token or api_key); the secret follows the mode"))
		} else {
			c.Auth = a.Value
		}
	}
	if isSet(m.Claude.CLI) {
		errs = append(errs, errors.New("claude.cli is not accepted: the harness catalog pins the Claude Code CLI version (cli.version in harness/claude.yaml)"))
	}
	for _, name := range slices.Sorted(maps.Keys(m.Claude.Models)) {
		key := "claude.models." + name
		v, _, err := word(key, m.Claude.Models[name])
		if err == nil {
			err = agent.CheckAlias(name, v)
			if err != nil {
				err = fmt.Errorf("%s: %w", key, err)
			}
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if c.Models == nil {
			c.Models = map[string]string{}
		}
		c.Models[name] = v
	}
	d := m.Claude.Defaults
	for _, refused := range []struct {
		n   yaml.Node
		key string
		use string
	}{
		{d.TicketBudgetUSD, "ticket_budget_usd", "limits.ticket_budget_usd"},
		{d.MaxTicketBudgetUSD, "max_ticket_budget_usd", "limits.max_ticket_budget_usd"},
		{d.Delegation, "delegation", "the top-level delegation"},
	} {
		if isSet(refused.n) {
			errs = append(errs, fmt.Errorf("claude.defaults.%s is not accepted: use %s", refused.key, refused.use))
		}
	}
	var err error
	if c.Defaults, err = readSettings("claude.defaults", d.Run); err != nil {
		errs = append(errs, err)
	}
	return c, errors.Join(errs...)
}

// Decode parses project.yaml. Unknown fields are rejected.
func Decode(raw []byte) (Config, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var m fileModel
	if err := dec.Decode(&m); err != nil {
		return Config{}, fmt.Errorf("decode project config: %w", err)
	}
	enabled, err := readEnabled(m.Workflows.Enabled)
	if err != nil {
		return Config{}, fmt.Errorf("project config: %w", err)
	}
	runners, err := readRunners(m.Runners.Agent, m.Runners.Sync)
	if err != nil {
		return Config{}, fmt.Errorf("project config: %w", err)
	}
	cfg := Config{DefaultWorkflow: m.Workflows.Default, Enabled: enabled, Checks: m.Checks, MocksRender: strings.TrimSpace(m.Mocks.Render), TicketBudgetUSD: m.Limits.TicketBudgetUSD, MaxTicketBudgetUSD: m.Limits.MaxTicketBudgetUSD,
		Runners: runners}
	claude, err := readClaude(m)
	if err != nil {
		return Config{}, fmt.Errorf("project config: %w", err)
	}
	cfg.Claude = claude
	if err := agent.CheckDelegation(m.Delegation); err != nil {
		return Config{}, fmt.Errorf("project config: %w", err)
	}
	cfg.DelegationOff = m.Delegation == agent.DelegationOff
	if cfg.UpgradesOff, cfg.UpgradesAuto, err = readUpgrades(m.Upgrades); err != nil {
		return Config{}, fmt.Errorf("project config: %w", err)
	}
	if cfg.UpgradesMinAge, err = readMinAge(m.UpgradesMinAge); err != nil {
		return Config{}, fmt.Errorf("project config: %w", err)
	}
	if cfg.CIWorkflows, err = readCIWorkflows(m.CIWorkflows); err != nil {
		return Config{}, fmt.Errorf("project config: %w", err)
	}
	if cfg.Questions, cfg.Refinement.Questions, err = readQuestions(m.Questions, m.Refinement.Questions); err != nil {
		return Config{}, fmt.Errorf("project config: %w", err)
	}
	if cfg.Autonomy, err = checkAutonomy(m.Autonomy, m.Questions, m.Refinement.Questions); err != nil {
		return Config{}, fmt.Errorf("project config: %w", err)
	}
	if cfg.Refinement.Challenge, err = checkChallenge(m.Refinement.Challenge); err != nil {
		return Config{}, fmt.Errorf("project config: %w", err)
	}
	if cfg.Refinement.UX, err = checkUX(m.Refinement.UX); err != nil {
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
	if cfg.TicketBudgetBySize, err = readSizeBudgets(m.Limits.TicketBudgetBySize); err != nil {
		return Config{}, fmt.Errorf("project config: %w", err)
	}
	// The ceiling in force is known here only when the repository sets both its budget and its ceiling;
	// otherwise it depends on harness/claude.yaml, and `harness validate` checks it (CheckSizeBudgets).
	if b, c := cfg.TicketBudgetUSD, cfg.MaxTicketBudgetUSD; b != nil && c != nil && *b != 0 && *c > 0 {
		if err := cfg.checkSizeBudgets(math.Max(*b, *c)); err != nil {
			return Config{}, fmt.Errorf("project config: %w", err)
		}
	}
	if cfg.ReviewRounds, err = checkRounds("review_rounds", m.Limits.ReviewRounds); err != nil {
		return Config{}, fmt.Errorf("project config: %w", err)
	}
	if cfg.MaxReviewRounds, err = checkRounds("max_review_rounds", m.Limits.MaxReviewRounds); err != nil {
		return Config{}, fmt.Errorf("project config: %w", err)
	}
	if cfg.CommandTimeout, err = readCommandTimeout(m.Limits.CommandTimeout); err != nil {
		return Config{}, fmt.Errorf("project config: %w", err)
	}
	var errs []error
	for i, d := range m.Sandbox.AllowDomains {
		errs = append(errs, sandbox.ValidateDomain(fmt.Sprintf("sandbox.allow_domains[%d]", i), d))
	}
	cfg.Sandbox.AllowDomains = m.Sandbox.AllowDomains
	suites, err := readOptInTests(m.OptInTests)
	errs = append(errs, err)
	cfg.OptInTests = suites
	for _, name := range slices.Sorted(maps.Keys(m.Agents)) {
		a := m.Agents[name]
		run, err := readSettings("agents."+name, a.Run)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if cfg.Agents == nil {
			cfg.Agents = map[string]AgentSettings{}
		}
		cfg.Agents[name] = AgentSettings{Settings: run, Allow: a.Tools.Allow, Deny: a.Tools.Deny}
	}
	if err := errors.Join(errs...); err != nil {
		return Config{}, fmt.Errorf("project config: %w", err)
	}
	return cfg, nil
}
