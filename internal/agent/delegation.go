package agent

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Delegation values of claude.yaml, an agent definition and project.yaml.
const (
	DelegationOn  = "on"
	DelegationOff = "off"
)

// DefaultSubagentMaxTurns is the turn limit of a subagent call when claude.yaml sets none.
const DefaultSubagentMaxTurns = 20

// Reasons a run has delegation off, as the log and the footer give them.
const (
	ReasonCatalog = "catalog"
	ReasonProject = "project.yaml"
	ReasonFast    = "fast"
	ReasonNoRank  = "no rank"
)

// SubagentScout is the one subagent the harness defines, the only one a run may use: it searches,
// extracts and runs commands, on M-2, and cannot edit.
const SubagentScout = "harness-scout"

// tiers are the claude.yaml aliases from the lowest rank to the highest.
var tiers = []string{"fast", "default", "strong", "xstrong"}

// parseDelegation reads a delegation value: "on", "off", or empty for the fallback.
func parseDelegation(v string, fallback bool) (bool, error) {
	switch v {
	case "":
		return fallback, nil
	case DelegationOn:
		return true, nil
	case DelegationOff:
		return false, nil
	}
	return false, fmt.Errorf("delegation %q must be %q or %q", v, DelegationOn, DelegationOff)
}

// CheckDelegation accepts an empty value (delegation stays as it is), "on" or "off".
func CheckDelegation(v string) error {
	_, err := parseDelegation(v, true)
	return err
}

// subagentTurns reads a subagent turn limit: unset takes the fallback, and anything below 1 is refused.
func subagentTurns(v *int, fallback int) (int, error) {
	if v == nil {
		return fallback, nil
	}
	if err := CheckTurns(*v); err != nil {
		return 0, fmt.Errorf("subagent_max_turns %w", err)
	}
	return *v, nil
}

// Delegation is the subagent plan of one run.
type Delegation struct {
	// On is whether the run offers subagents.
	On bool
	// Off is the reason when it does not: ReasonCatalog, ReasonProject, ReasonFast or ReasonNoRank.
	// Empty for a run whose plan was not made.
	Off string
	// M2 is the model id of the searching subagent, set when On.
	M2 string
	// MaxTurns limits each subagent call.
	MaxTurns int
}

// Plan decides whether a run of agent a (with its final model) delegates, and on which models.
// projectOff is the repository's switch in project.yaml. The catalog's choice comes first, then the
// repository's, then the model's rank: M-2 is two ranks below the run's model, never below fast,
// and a run on fast or on a model of no rank does not delegate.
func (c Config) Plan(a Agent, projectOff bool) Delegation {
	switch {
	case !a.Delegate:
		return Delegation{Off: ReasonCatalog}
	case projectOff:
		return Delegation{Off: ReasonProject}
	}
	rank := c.rank(a.Model)
	switch rank {
	case -1:
		return Delegation{Off: ReasonNoRank}
	case 0:
		return Delegation{Off: ReasonFast}
	}
	m2, ok := c.Claude.Models[tiers[max(rank-2, 0)]]
	if !ok {
		return Delegation{Off: ReasonNoRank}
	}
	return Delegation{On: true, M2: m2, MaxTurns: a.SubagentMaxTurns}
}

// rank is the position of the alias a model id resolves to in tiers; -1 when it matches none. When
// two aliases share an id the higher rank wins.
func (c Config) rank(model string) int {
	for i := len(tiers) - 1; i >= 0; i-- {
		if id, ok := c.Claude.Models[tiers[i]]; ok && id == model {
			return i
		}
	}
	return -1
}

// String words the plan for the placeholder and the footer.
func (d Delegation) String() string {
	switch {
	case d.On:
		return "delegation on"
	case d.Off != "":
		return "delegation off (" + d.Off + ")"
	}
	return ""
}

// writingRules are the prefixes of tool rules that write to the checkout; the searching subagent
// never gets them, whatever the main agent allows.
var writingRules = []string{"Edit", "Write", "MultiEdit", "NotebookEdit", "Bash(git rm", "Bash(git mv", "Bash(mkdir", "Bash(go mod tidy", "Bash(gofmt"}

// scoutDenied are the tools the searching subagent is refused on top of the main agent's: every
// file-writing tool. They are bare names, as every entry of the scout's disallowedTools must be (see
// subagentArgs). The commands that can rewrite the checkout (`make fmt` runs `gofmt -w`, `golangci-lint
// run --fix` fixes in place, `git rm`, `mkdir`, …) are refused by the scout guard (ScoutRefuses), the
// PreToolUse hook of the scout's Bash, whatever Bash rules the session allows.
var scoutDenied = []string{"Edit", "Write", "MultiEdit", "NotebookEdit"}

func writes(rule string) bool {
	return slices.ContainsFunc(writingRules, func(p string) bool { return strings.HasPrefix(rule, p) })
}

// broadCommands are commands whose subcommands or targets may write (`make fmt`, `make clean`,
// `golangci-lint fmt`, or any target of a repository's Makefile): the scout never gets a main agent's rule
// for them as it stands, only the checks of scoutChecks that rule covers.
var broadCommands = []string{"make", "golangci-lint"}

// scoutChecks are the narrow rules the scout may get in place of a broad one. The make targets are exact
// rules, not prefixes, so that `make test fmt` matches none of them.
var scoutChecks = []string{
	"Bash(make check)", "Bash(make fmt-check)", "Bash(make vet)", "Bash(make lint)", "Bash(make test)", "Bash(make validate)",
	"Bash(golangci-lint run:*)",
}

// bashCommand splits a Bash rule into its command and whether it is a prefix rule (`:*`).
func bashCommand(rule string) (cmd string, prefix, ok bool) {
	if !strings.HasPrefix(rule, "Bash(") || !strings.HasSuffix(rule, ")") {
		return "", false, false
	}
	cmd = strings.TrimSuffix(strings.TrimPrefix(rule, "Bash("), ")")
	cmd, prefix = strings.CutSuffix(cmd, ":*")
	return cmd, prefix, true
}

// covers reports whether the main agent's rule allows every command the narrower rule allows.
func covers(rule, narrow string) bool {
	if rule == narrow {
		return true
	}
	cmd, prefix, ok := bashCommand(rule)
	ncmd, _, nok := bashCommand(narrow)
	if !ok || !nok || !prefix {
		return false
	}
	return ncmd == cmd || strings.HasPrefix(ncmd, cmd+" ")
}

// broad reports whether a rule runs one of broadCommands.
func broad(rule string) bool {
	cmd, _, ok := bashCommand(rule)
	if !ok {
		return false
	}
	return slices.ContainsFunc(broadCommands, func(b string) bool { return cmd == b || strings.HasPrefix(cmd, b+" ") })
}

// scoutTools are the scout's tools: the main agent's allow list without the rules that write, and with
// each rule for a broad command replaced by the checks of scoutChecks it covers. Every rule it returns is
// covered by one of the main agent's, so the scout never gets more than the main agent. A main agent's
// general Bash (#445) passes on as the scout's Bash, which the scout guard holds read-only.
//
// The CLI reads a `Bash(pattern)` entry of a subagent's tools as the whole Bash tool: it narrows no
// command (#468). The scout's commands are bounded by the session's rules, the sandbox and the scout
// guard; these rules only choose the tools and tell the scout, through the CLI, what it is for.
func scoutTools(allow []string) []string {
	var tools []string
	for _, rule := range allow {
		switch {
		case writes(rule):
		case broad(rule):
			for _, c := range scoutChecks {
				if covers(rule, c) && !slices.Contains(tools, c) {
					tools = append(tools, c)
				}
			}
		default:
			tools = append(tools, rule)
		}
	}
	return tools
}

// builtinSubagents are the CLI's own subagents, refused to every run: their models and tools are
// not the tiers'.
var builtinSubagents = []string{"general-purpose", "Explore", "Plan", "statusline-setup"}

type subagentDef struct {
	Description     string   `json:"description"`
	Prompt          string   `json:"prompt"`
	Tools           []string `json:"tools"`
	DisallowedTools []string `json:"disallowedTools"`
	Model           string   `json:"model"`
	MaxTurns        int      `json:"maxTurns"`
	// Hooks are the subagent's own hooks, which the CLI runs for its calls only: the scout guard.
	Hooks map[string][]hookMatcher `json:"hooks,omitempty"`
}

// hookMatcher is one entry of a hook event in Claude settings: the tools it matches and its commands.
type hookMatcher struct {
	Matcher string        `json:"matcher"`
	Hooks   []hookHandler `json:"hooks"`
}

type hookHandler struct {
	Type    string `json:"type"`
	Command string `json:"command"`
}

// bareNames keeps the rules that name a whole tool, dropping every `Tool(pattern)` rule.
func bareNames(rules []string) []string {
	var out []string
	for _, r := range rules {
		if !strings.Contains(r, "(") && !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out
}

// isBash reports whether a tool entry grants the Bash tool, bare or as a rule.
func isBash(tool string) bool {
	return tool == "Bash" || strings.HasPrefix(tool, "Bash(")
}

const scoutPrompt = `You are a scout working for a main agent that has briefed you. Do exactly what the brief asks: search the checkout and read its files with Read, Grep and Glob. You cannot edit files and you must not try.
Return only what the main agent needs: file paths with line numbers, short quotes, the failing tests or errors with their messages. Do not paste whole files or full command output. If you could not finish or a command was refused, say so plainly.`

// subagentArgs are what offers the plan's scout: its definition as JSON (for the file of --agents),
// and the tool rule that allows only it. The scout's tools are the main agent's (allow and deny, with
// the repository's additions) and never more: it loses what writes, may not start subagents, and is
// refused the tools of engineDenied. A run without delegation gets no JSON and no rules.
//
// The scout's disallowedTools hold bare tool names only (#468): the CLI reads a `Tool(pattern)` entry
// there as the whole tool, so `Read(//proc/**)` took Read from the scout, and with the Grep and Glob
// rules of engineDenied it had no tool left and the CLI refused to start it. The pattern rules of the
// main agent's deny list (with the repository's additions) and of engineDenied hold for the scout
// through the session's --disallowedTools (Args), which the CLI applies to subagents' calls too, with
// those of the call's own temporary directory (engineTempDenied). A
// `Bash(pattern)` entry of its tools narrows no command either, so the scout stays read-only through
// guard, the command of the PreToolUse hook on its Bash (ScoutRefuses). With no guard (no harness
// executable to run it), the scout gets no Bash at all.
func (d Delegation) subagentArgs(allow, deny []string, guard string) (defs string, allowRules, denyRules []string) {
	if !d.On {
		return "", nil, nil
	}
	allowRules = []string{"Agent(" + SubagentScout + ")"}
	for _, b := range builtinSubagents {
		denyRules = append(denyRules, "Agent("+b+")")
	}
	return d.definitions(allow, deny, guard), allowRules, denyRules
}

// subagentDefs are the definitions of the plan's subagents, by name, with guard the command of the
// scout guard's hook (see subagentArgs); nil without delegation.
func (d Delegation) subagentDefs(allow, deny []string, guard string) map[string]subagentDef {
	if !d.On {
		return nil
	}
	subDeny := append(slices.Clone(deny), "Agent", "Task")
	subDeny = append(subDeny, engineDenied...)
	subDeny = append(subDeny, scoutDenied...)
	scout := subagentDef{
		Description: "Searches the checkout, extracts from files, git history and command output, and runs build, test, vet and lint commands, returning only what matters. Cannot edit files.",
		Prompt:      scoutPrompt,
		Tools:       scoutTools(allow),
		Model:       d.M2,
		MaxTurns:    d.MaxTurns,
	}
	if guard != "" {
		scout.Hooks = map[string][]hookMatcher{
			"PreToolUse": {{Matcher: "Bash", Hooks: []hookHandler{{Type: "command", Command: guard}}}},
		}
	} else {
		scout.Tools = slices.DeleteFunc(scout.Tools, isBash)
		subDeny = append(subDeny, "Bash")
	}
	scout.DisallowedTools = bareNames(subDeny)
	return map[string]subagentDef{SubagentScout: scout}
}

// Definitions are the plan's subagent definitions as the JSON of the --agents file, for a main agent
// with the allow and deny lists given, in a call whose harness executable is exe (which runs the scout
// guard; "" for none); "" without delegation. Two runs with the same definitions offer the same
// subagents.
func (d Delegation) Definitions(allow, deny []string, exe string) string {
	return d.definitions(allow, deny, scoutGuard(exe))
}

func (d Delegation) definitions(allow, deny []string, guard string) string {
	defs := d.subagentDefs(allow, deny, guard)
	if defs == nil {
		return ""
	}
	raw, err := json.Marshal(defs)
	if err != nil {
		// Strings, string slices and ints always marshal: a failure is a programming error, and a run
		// must not start with a broken --agents file.
		panic(fmt.Sprintf("marshal subagent definitions: %v", err))
	}
	return string(raw)
}

// Subagent is one subagent a run offers, as the CLI gets it: its name and the tools of its definition.
type Subagent struct {
	Name  string
	Tools []string
}

// Subagents are the subagents the plan offers a main agent with the allow and deny lists given, sorted
// by name, from the same definitions as the --agents file of a call whose harness executable is exe;
// none without delegation.
func (d Delegation) Subagents(allow, deny []string, exe string) []Subagent {
	defs := d.subagentDefs(allow, deny, scoutGuard(exe))
	var out []Subagent
	for _, name := range slices.Sorted(maps.Keys(defs)) {
		out = append(out, Subagent{Name: name, Tools: slices.Clone(defs[name].Tools)})
	}
	return out
}

// Resolves reports whether the subagent gets at least one tool: an entry of its tools that names one
// (the text before any `(`). A subagent without one starts with no tools and can do nothing (#468).
func (s Subagent) Resolves() bool {
	return slices.ContainsFunc(s.Tools, func(t string) bool {
		name, _, _ := strings.Cut(t, "(")
		return strings.TrimSpace(name) != ""
	})
}
