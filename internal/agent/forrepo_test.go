package agent

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// levelsClaudeYAML and levelsAgentYAML set every key at level 1 (claude.yaml) and level 3 (the
// definition); the tests below strip what a row does not set.
const levelsClaudeYAML = `
auth: { mode: oauth_token }
models: { fast: claude-haiku-5-5, default: claude-sonnet-5-5, strong: claude-opus-5-5 }
defaults: { model: fast, effort: low, max_turns: 10, timeout: 10m, subagent_max_turns: 10 }
`

const levelsAgentYAML = `
name: implementer
prompt: prompts/assistant.md
tools: { allow: [Read] }
can: { open_pr: true }
`

// TestForRepoOrder (AC-29, FR-4, NFR-6): for each key, the strongest level that sets it wins: (1)
// claude.yaml's defaults, (2) claude.defaults, (3) the definition, (4) agents.<name>, then (5) a
// workflow state's model (WithOverrides) and (6) a command's model and effort (applied by dispatch over
// the agent, as here).
func TestForRepoOrder(t *testing.T) {
	type levels struct {
		def  string    // level 3: a line of the definition
		repo Settings  // level 2
		ag   *Settings // level 4
		st   string    // level 5: a state's model
		cmd  string    // level 6: a command's model id or effort
	}
	tests := []struct {
		key  string
		name string
		l    levels
		want any
	}{
		{"model", "1 claude.yaml", levels{}, "claude-haiku-5-5"},
		{"model", "2 claude.defaults", levels{repo: Settings{Model: "default"}}, "claude-sonnet-5-5"},
		{"model", "3 definition", levels{repo: Settings{Model: "default"}, def: "model: strong"}, "claude-opus-5-5"},
		{"model", "4 agents.<name>", levels{repo: Settings{Model: "default"}, def: "model: strong", ag: &Settings{Model: "claude-x-1"}}, "claude-x-1"},
		{"model", "5 state", levels{def: "model: strong", ag: &Settings{Model: "claude-x-1"}, st: "default"}, "claude-sonnet-5-5"},
		{"model", "6 command", levels{def: "model: strong", ag: &Settings{Model: "claude-x-1"}, st: "default", cmd: "claude-y-2"}, "claude-y-2"},
		{"effort", "1 claude.yaml", levels{}, "low"},
		{"effort", "2 claude.defaults", levels{repo: Settings{Effort: "medium"}}, "medium"},
		{"effort", "3 definition", levels{repo: Settings{Effort: "medium"}, def: "effort: high"}, "high"},
		{"effort", "4 agents.<name>", levels{repo: Settings{Effort: "medium"}, def: "effort: high", ag: &Settings{Effort: "xhigh"}}, "xhigh"},
		{"effort", "6 command", levels{def: "effort: high", ag: &Settings{Effort: "xhigh"}, cmd: "max"}, "max"},
		{"max_turns", "1 claude.yaml", levels{}, 10},
		{"max_turns", "2 claude.defaults", levels{repo: Settings{MaxTurns: 20}}, 20},
		{"max_turns", "3 definition", levels{repo: Settings{MaxTurns: 20}, def: "max_turns: 30"}, 30},
		{"max_turns", "4 agents.<name>", levels{repo: Settings{MaxTurns: 20}, def: "max_turns: 30", ag: &Settings{MaxTurns: 40}}, 40},
		{"timeout", "1 claude.yaml", levels{}, 10 * time.Minute},
		{"timeout", "2 claude.defaults", levels{repo: Settings{Timeout: 20 * time.Minute}}, 20 * time.Minute},
		{"timeout", "3 definition", levels{repo: Settings{Timeout: 20 * time.Minute}, def: "timeout: 30m"}, 30 * time.Minute},
		{"timeout", "4 agents.<name>", levels{repo: Settings{Timeout: 20 * time.Minute}, def: "timeout: 30m", ag: &Settings{Timeout: 90 * time.Minute}}, 90 * time.Minute},
		{"subagent_max_turns", "1 claude.yaml", levels{}, 10},
		{"subagent_max_turns", "2 claude.defaults", levels{repo: Settings{SubagentMaxTurns: 20}}, 20},
		{"subagent_max_turns", "3 definition", levels{repo: Settings{SubagentMaxTurns: 20}, def: "subagent_max_turns: 30"}, 30},
		{"subagent_max_turns", "4 agents.<name>", levels{repo: Settings{SubagentMaxTurns: 20}, def: "subagent_max_turns: 30", ag: &Settings{SubagentMaxTurns: 40}}, 40},
	}
	for _, tt := range tests {
		t.Run(tt.key+"/"+tt.name, func(t *testing.T) {
			cfg, err := Load(harnessFS(map[string]string{
				"claude.yaml":             levelsClaudeYAML,
				"agents/implementer.yaml": levelsAgentYAML + tt.l.def + "\n",
			}))
			if err != nil {
				t.Fatal(err)
			}
			r := RepoSettings{Defaults: tt.l.repo}
			if tt.l.ag != nil {
				r.Agents = map[string]RepoAgent{"implementer": {Settings: *tt.l.ag}}
			}
			if cfg, err = cfg.ForRepo(r); err != nil {
				t.Fatal(err)
			}
			a, err := cfg.WithOverrides("implementer", "", tt.l.st)
			if err != nil {
				t.Fatal(err)
			}
			if tt.l.cmd != "" { // what dispatch's Override.apply does
				if tt.key == "model" {
					a.Model = tt.l.cmd
				} else {
					a.Effort = tt.l.cmd
				}
			}
			got := map[string]any{"model": a.Model, "effort": a.Effort, "max_turns": a.MaxTurns, "timeout": a.Timeout, "subagent_max_turns": a.SubagentMaxTurns}[tt.key]
			if got != tt.want {
				t.Errorf("%s = %v, want %v", tt.key, got, tt.want)
			}
		})
	}
}

// AC-28, FR-13, NFR-4, EC-1: without settings, or with empty ones, the shipped harness builds the same
// agents as Load.
func TestForRepoWithoutSettingsChangesNothing(t *testing.T) {
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]RepoSettings{
		"none":  {},
		"empty": {Models: map[string]string{}, Agents: map[string]RepoAgent{}},
	} {
		t.Run(name, func(t *testing.T) {
			merged, err := cfg.ForRepo(r)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(merged.Claude, cfg.Claude) {
				t.Errorf("claude = %+v, want %+v", merged.Claude, cfg.Claude)
			}
			for _, n := range cfg.Names() {
				want, _ := cfg.Agent(n)
				if got, _ := merged.Agent(n); !reflect.DeepEqual(got, want) {
					t.Errorf("agent %s = %+v, want %+v", n, got, want)
				}
			}
		})
	}
}

// AC-1, AC-3 to AC-6, AC-10, AC-11, AC-35, A-9: the repository's settings on the shipped harness.
func TestForRepoOnTheShippedAgents(t *testing.T) {
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	implementer, _ := cfg.Agent("implementer")
	merged, err := cfg.ForRepo(RepoSettings{
		Models:   map[string]string{"strong": "claude-strong-9", "huge": "claude-huge-1"},
		Defaults: Settings{Model: "huge", Effort: "medium", MaxTurns: 99},
		Agents: map[string]RepoAgent{
			"implementer": {Settings: Settings{MaxTurns: 120}, Allow: []string{"Bash(make:*)"}},
			"architect":   {Settings: Settings{Model: "huge"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	get := func(name string) Agent {
		a, err := merged.Agent(name)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	if a := get("assistant"); a.Effort != "medium" || a.MaxTurns != 25 || a.Model != "claude-sonnet-5-5" {
		t.Errorf("AC-1, A-9: assistant = %s, effort %q, %d turns", a.Model, a.Effort, a.MaxTurns)
	}
	if a := get("refiner"); a.Effort != "high" {
		t.Errorf("AC-3: refiner effort = %q, want its definition's high", a.Effort)
	}
	if a := get("implementer"); a.MaxTurns != 120 || a.Model != "claude-strong-9" {
		t.Errorf("AC-4, AC-6: implementer = %s, %d turns", a.Model, a.MaxTurns)
	}
	if a := get("implementer"); !slices.Equal(a.Deny, implementer.Deny) || !slices.Contains(a.Allow, "Bash(make:*)") {
		t.Errorf("AC-35: implementer allow %v, deny %v; want its definition's deny %v", a.Allow, a.Deny, implementer.Deny)
	}
	if a := get("reviewer"); a.MaxTurns != 40 || a.Model != "claude-strong-9" {
		t.Errorf("AC-5: reviewer = %s, %d turns", a.Model, a.MaxTurns)
	}
	if a := get("architect"); a.Model != "claude-huge-1" {
		t.Errorf("AC-10: architect model = %s", a.Model)
	}
	if merged.Claude.Model != "claude-huge-1" {
		t.Errorf("AC-11: default model = %s", merged.Claude.Model)
	}
	// AC-7: a workflow state that names strong.
	if a, err := merged.WithOverrides("implementer", "", "strong"); err != nil || a.Model != "claude-strong-9" {
		t.Errorf("AC-7: state model = %s, %v", a.Model, err)
	}
	if id, err := merged.ResolveModel("huge"); err != nil || id != "claude-huge-1" {
		t.Errorf("ResolveModel(huge) = %s, %v", id, err)
	}
	// The harness's own configuration is not changed.
	if a, _ := cfg.Agent("implementer"); a.Model != "claude-opus-5-5" || cfg.Claude.Models["strong"] != "claude-opus-5-5" {
		t.Errorf("Load's configuration changed: %s, %v", a.Model, cfg.Claude.Models)
	}
}

// AC-14, FR-6, EC-10: a delegating run picks its subagents' models from the merged aliases, and a run
// on an alias outside the tiers has no rank.
func TestForRepoPlansWithTheMergedAliases(t *testing.T) {
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	merged, err := cfg.ForRepo(RepoSettings{
		Models: map[string]string{"fast": "claude-quick-1", "huge": "claude-huge-1"},
		Agents: map[string]RepoAgent{"reviewer": {Settings: Settings{Model: "huge"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	impl, _ := merged.Agent("implementer")
	if d := merged.Plan(impl, false); !d.On || d.M2 != "claude-quick-1" {
		t.Errorf("AC-14: plan = %+v, want M-2 on the repository's fast", d)
	}
	rev, _ := merged.Agent("reviewer")
	if d := merged.Plan(rev, false); d.On || d.Off != ReasonCatalog {
		t.Errorf("plan of the reviewer on huge = %+v, want the catalog's off first", d)
	}
	impl.Model = rev.Model
	if d := merged.Plan(impl, false); d.On || d.Off != ReasonNoRank {
		t.Errorf("EC-10: plan of the implementer on huge = %+v, want no rank", d)
	}
}

func TestSubagentTurnsOfAnAgentThatDoesNotDelegate(t *testing.T) {
	// The setting is still accepted for an agent the catalog keeps from delegating, and does nothing.
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	merged, err := cfg.ForRepo(RepoSettings{Agents: map[string]RepoAgent{"reviewer": {Settings: Settings{SubagentMaxTurns: 30}}}})
	if err != nil {
		t.Fatalf("ForRepo: %v", err)
	}
	rev, _ := merged.Agent("reviewer")
	if rev.SubagentMaxTurns != 30 {
		t.Errorf("subagent_max_turns = %d, want 30", rev.SubagentMaxTurns)
	}
	if d := merged.Plan(rev, false); d.On || d.Off != ReasonCatalog {
		t.Errorf("plan = %+v, want delegation off (catalog)", d)
	}
}

// AC-25, FR-12: a model reference that resolves to nothing is refused with its key.
func TestForRepoRefuses(t *testing.T) {
	cfg, err := Load(harnessFS(nil))
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]struct {
		r    RepoSettings
		want string
	}{
		"unknown alias in agents.<name>.model":   {RepoSettings{Agents: map[string]RepoAgent{"assistant": {Settings: Settings{Model: "huge"}}}}, `agents.assistant.model: "huge" is neither`},
		"unknown alias in claude.defaults.model": {RepoSettings{Defaults: Settings{Model: "huge"}}, `claude.defaults.model: "huge" is neither`},
		"an alias of another alias":              {RepoSettings{Models: map[string]string{"huge": "default"}}, `claude.models.huge: an alias maps to a model id`},
		"an alias named claude-":                 {RepoSettings{Models: map[string]string{"claude-x": "claude-x-1"}}, `claude.models.claude-x: "claude-x" is not an alias name`},
		"an id with a space":                     {RepoSettings{Models: map[string]string{"huge": "claude-x 1"}}, `claude.models.huge`},
		"an effort":                              {RepoSettings{Defaults: Settings{Effort: "extreme"}}, `claude.defaults.effort "extreme"`},
		"negative turns":                         {RepoSettings{Agents: map[string]RepoAgent{"assistant": {Settings: Settings{MaxTurns: -1}}}}, `agents.assistant.max_turns must be 1 or more`},
		"negative timeout":                       {RepoSettings{Agents: map[string]RepoAgent{"assistant": {Settings: Settings{Timeout: -time.Minute}}}}, `agents.assistant.timeout must be a positive duration`},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := cfg.ForRepo(tt.r); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, want an error containing %q", err, tt.want)
			}
		})
	}
	// A-8: settings for an agent the harness lacks are skipped here; validate refuses them.
	if _, err := cfg.ForRepo(RepoSettings{Agents: map[string]RepoAgent{"nobody": {Settings: Settings{MaxTurns: 3}}}}); err != nil {
		t.Errorf("an unknown agent: %v", err)
	}
}

// NFR-2, NFR-6: the value rules of claude.yaml and of agent definitions, shared with project.yaml.
func TestLoadAppliesTheSharedRules(t *testing.T) {
	tests := map[string]struct {
		files map[string]string
		want  string
	}{
		"a model id with a quote":   {map[string]string{"claude.yaml": strings.Replace(claudeYAML, "claude-haiku-5-5", `"claude-haiku\"5"`, 1)}, "models.fast"},
		"an alias of another alias": {map[string]string{"claude.yaml": strings.Replace(claudeYAML, "claude-haiku-5-5", "default", 1)}, "models.fast: an alias maps to a model id"},
		"a zero agent timeout":      {map[string]string{"agents/assistant.yaml": assistantYAML + "timeout: 0s\n"}, "timeout must be a positive duration"},
		"negative agent turns":      {map[string]string{"agents/assistant.yaml": strings.Replace(assistantYAML, "max_turns: 5", "max_turns: -2", 1)}, "max_turns must be 1 or more"},
		"a model id with a space":   {map[string]string{"agents/assistant.yaml": strings.Replace(assistantYAML, "model: fast", `model: "claude-x y"`, 1)}, "is neither"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(harnessFS(tc.files)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want an error containing %q", err, tc.want)
			}
		})
	}
}
