package agent

import (
	"encoding/json"
	"fmt"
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
	// Checks are the repository's checks (project.yaml): the scout may run them (#445, FR-6).
	Checks []string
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

// scoutDenied are rules the searching subagent is refused on top of the main agent's deny list: every
// file-writing tool, and the allowed commands that can rewrite the checkout (`make fmt` runs `gofmt -w`,
// `golangci-lint run --fix` fixes in place). A deny rule wins over an allow rule, so this holds even when
// the main agent allows `Bash(make:*)` or `Bash(golangci-lint:*)`.
var scoutDenied = []string{
	"Edit", "Write", "MultiEdit", "NotebookEdit",
	"Bash(gofmt:*)", "Bash(git rm:*)", "Bash(git mv:*)", "Bash(mkdir:*)", "Bash(go mod tidy:*)",
	"Bash(make fmt:*)", "Bash(make clean:*)", "Bash(make build:*)", "Bash(make dist:*)", "Bash(make skill:*)", "Bash(make install-skill:*)",
	"Bash(golangci-lint fmt:*)", "Bash(golangci-lint migrate:*)", "Bash(golangci-lint custom:*)",
	"Bash(golangci-lint run --fix:*)", "Bash(golangci-lint run * --fix:*)", "Bash(golangci-lint --fix:*)",
}

func writes(rule string) bool {
	return slices.ContainsFunc(writingRules, func(p string) bool { return strings.HasPrefix(rule, p) })
}

// scoutChecks are the check targets the scout may run. The make targets are exact rules, not prefixes,
// so that `make test fmt` matches none of them.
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

// covers reports whether the main agent's rule allows every command the narrower rule allows. General
// Bash covers every Bash rule.
func covers(rule, narrow string) bool {
	if rule == narrow {
		return true
	}
	if rule == GeneralBash && strings.HasPrefix(narrow, "Bash(") {
		return true
	}
	cmd, prefix, ok := bashCommand(rule)
	ncmd, _, nok := bashCommand(narrow)
	if !ok || !nok || !prefix {
		return false
	}
	return ncmd == cmd || strings.HasPrefix(ncmd, cmd+" ")
}

// scoutReads are the read commands the scout may run, whatever the language of the repository.
var scoutReads = []string{
	"Bash(git log:*)", "Bash(git show:*)", "Bash(git diff:*)", "Bash(git status:*)", "Bash(git ls-files:*)",
	"Bash(git grep:*)", "Bash(git blame:*)",
	"Bash(ls:*)", "Bash(cat:*)", "Bash(head:*)", "Bash(tail:*)", "Bash(wc:*)", "Bash(grep:*)", "Bash(rg:*)",
}

// scoutTools are the scout's tools (#445, FR-6): the main agent's tools that are not Bash rules,
// without those that write, then a closed list of Bash rules, each kept only when one of the main
// agent's rules covers it: the read commands of scoutReads, the check targets of scoutChecks, and a rule
// for each of the repository's checks (checkRule). The scout never gets general Bash, nor a main agent's
// Bash rule as it stands, so a command off that list is refused, and it never gets more than the main
// agent.
func scoutTools(allow, checks []string) []string {
	var tools []string
	for _, rule := range allow {
		if _, _, isBash := bashCommand(rule); !isBash && rule != GeneralBash && !writes(rule) {
			tools = append(tools, rule)
		}
	}
	candidates := slices.Concat(scoutReads, scoutChecks)
	for _, c := range checks {
		if r, ok := checkRule(c); ok {
			candidates = append(candidates, r)
		}
	}
	for _, c := range candidates {
		if slices.Contains(tools, c) {
			continue
		}
		if slices.ContainsFunc(allow, func(rule string) bool { return covers(rule, c) }) {
			tools = append(tools, c)
		}
	}
	return tools
}

// checkRule is the scout's Bash rule for one of the repository's checks: an exact rule for a make
// check, so that only its own targets run; a prefix rule on the words before the first flag, path,
// pattern or shell character when there are at least two (`go test ./...` gives `Bash(go test:*)`);
// else an exact rule for a check with no shell character; else none.
func checkRule(command string) (string, bool) {
	command = strings.TrimSpace(command)
	words := strings.Fields(command)
	if len(words) == 0 {
		return "", false
	}
	plain := !strings.ContainsAny(command, "|&;<>$`'\"()\\*?[]{}~!\n")
	if words[0] == "make" {
		return "Bash(" + strings.Join(words, " ") + ")", plain
	}
	var lead []string
	for _, w := range words {
		if strings.HasPrefix(w, "-") || strings.ContainsAny(w, "/.=*?[]{}~$`'\"|&;<>()\\!") {
			break
		}
		lead = append(lead, w)
	}
	switch {
	case len(lead) >= 2:
		return "Bash(" + strings.Join(lead, " ") + ":*)", true
	case plain:
		return "Bash(" + strings.Join(words, " ") + ")", true
	}
	return "", false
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
}

const scoutPrompt = `You are a scout working for a main agent that has briefed you. Do exactly what the brief asks: search the checkout, read files, git history and command output, or run the build, test, vet and lint commands the brief names. You cannot edit files and you must not try. You may read (git log, show, diff, status, ls-files, grep, blame, ls, cat, head, tail, wc, grep, rg) and run the repository's checks; any other command is refused, and so are pipes and chains that hold one.
Return only what the main agent needs: file paths with line numbers, short quotes, the failing tests or errors with their messages. Do not paste whole files or full command output. If you could not finish or a command was refused, say so plainly.`

// subagentArgs are what offers the plan's scout: its definition as JSON (for the file of --agents),
// and the tool rule that allows only it. The scout's tools are the main agent's (allow and deny, with
// the repository's additions) and never more: it loses what writes, may not start subagents, and is
// refused the tools of engineDenied. A run without delegation gets no JSON and no rules.
func (d Delegation) subagentArgs(allow, deny []string) (defs string, allowRules, denyRules []string) {
	if !d.On {
		return "", nil, nil
	}
	subDeny := append(slices.Clone(deny), "Agent", "Task")
	subDeny = append(subDeny, engineDenied...)
	subagents := map[string]subagentDef{
		SubagentScout: {
			Description:     "Searches the checkout, extracts from files, git history and command output, and runs build, test, vet and lint commands, returning only what matters. Cannot edit files.",
			Prompt:          scoutPrompt,
			Tools:           scoutTools(allow, d.Checks),
			DisallowedTools: append(slices.Clone(subDeny), scoutDenied...),
			Model:           d.M2,
			MaxTurns:        d.MaxTurns,
		},
	}
	allowRules = []string{"Agent(" + SubagentScout + ")"}
	raw, err := json.Marshal(subagents)
	if err != nil {
		// Strings, string slices and ints always marshal: a failure is a programming error, and a run
		// must not start with a broken --agents file.
		panic(fmt.Sprintf("marshal subagent definitions: %v", err))
	}
	for _, b := range builtinSubagents {
		denyRules = append(denyRules, "Agent("+b+")")
	}
	return string(raw), allowRules, denyRules
}
