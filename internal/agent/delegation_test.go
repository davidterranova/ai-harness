package agent

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

var testModels = map[string]string{"fast": "haiku", "default": "sonnet", "strong": "opus", "xstrong": "fable"}

func planConfig() Config { return Config{Claude: Claude{Models: testModels}} }

func TestPlan(t *testing.T) {
	tests := map[string]struct {
		agent      Agent
		projectOff bool
		want       Delegation
	}{
		"strong: M-2 fast": {
			agent: Agent{Model: "opus", Delegate: true, SubagentMaxTurns: 20},
			want:  Delegation{On: true, M2: "haiku", MaxTurns: 20},
		},
		"default: M-2 fast, never below": {
			agent: Agent{Model: "sonnet", Delegate: true, SubagentMaxTurns: 20},
			want:  Delegation{On: true, M2: "haiku", MaxTurns: 20},
		},
		"xstrong: M-2 default": {
			agent: Agent{Model: "fable", Delegate: true, SubagentMaxTurns: 20},
			want:  Delegation{On: true, M2: "sonnet", MaxTurns: 20},
		},
		"an own limit": {
			agent: Agent{Model: "opus", Delegate: true, SubagentMaxTurns: 7},
			want:  Delegation{On: true, M2: "haiku", MaxTurns: 7},
		},
		"fast: off": {
			agent: Agent{Model: "haiku", Delegate: true},
			want:  Delegation{Off: ReasonFast},
		},
		"no rank: off": {
			agent: Agent{Model: "claude-other-9", Delegate: true},
			want:  Delegation{Off: ReasonNoRank},
		},
		"catalog off wins over project.yaml": {
			agent:      Agent{Model: "opus", Delegate: false},
			projectOff: true,
			want:       Delegation{Off: ReasonCatalog},
		},
		"catalog off wins over the model": {
			agent: Agent{Model: "haiku", Delegate: false},
			want:  Delegation{Off: ReasonCatalog},
		},
		"project.yaml off": {
			agent:      Agent{Model: "opus", Delegate: true},
			projectOff: true,
			want:       Delegation{Off: ReasonProject},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := planConfig().Plan(tc.agent, tc.projectOff); got != tc.want {
				t.Fatalf("Plan = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestPlanTwoAliasesOnOneIDTakeTheHigherRank(t *testing.T) {
	cfg := Config{Claude: Claude{Models: map[string]string{"fast": "h", "default": "s", "strong": "o", "xstrong": "o"}}}
	got := cfg.Plan(Agent{Model: "o", Delegate: true}, false)
	if got.M2 != "s" {
		t.Fatalf("Plan = %+v, want M-2 s (xstrong's rank 3 minus 2)", got)
	}
}

func TestDelegationString(t *testing.T) {
	for want, d := range map[string]Delegation{
		"delegation on":                 {On: true},
		"delegation off (project.yaml)": {Off: ReasonProject},
		"":                              {},
	} {
		if got := d.String(); got != want {
			t.Errorf("%+v.String() = %q, want %q", d, got, want)
		}
	}
}

func TestLoadDelegation(t *testing.T) {
	cfg, err := Load(harnessFS(nil))
	if err != nil {
		t.Fatal(err)
	}
	a, _ := cfg.Agent("assistant")
	if !a.Delegate || a.SubagentMaxTurns != DefaultSubagentMaxTurns {
		t.Fatalf("an agent that says nothing: %+v, want delegation on with %d turns", a, DefaultSubagentMaxTurns)
	}

	off := strings.Replace(assistantYAML, "can:", "delegation: off\ndelegation_reason: too short to pay\nsubagent_max_turns: 3\ncan:", 1)
	cfg, err = Load(harnessFS(map[string]string{"agents/assistant.yaml": off}))
	if err != nil {
		t.Fatal(err)
	}
	a, _ = cfg.Agent("assistant")
	if a.Delegate || a.DelegateOffReason != "too short to pay" || a.SubagentMaxTurns != 3 {
		t.Fatalf("agent = %+v", a)
	}

	defaultsOff := strings.Replace(claudeYAML, "timeout: 30m", "timeout: 30m, delegation: off, subagent_max_turns: 9", 1)
	cfg, err = Load(harnessFS(map[string]string{"claude.yaml": defaultsOff}))
	if err != nil {
		t.Fatal(err)
	}
	a, _ = cfg.Agent("assistant")
	if a.Delegate || a.DelegateOffReason == "" || a.SubagentMaxTurns != 9 {
		t.Fatalf("agent on defaults that turn it off = %+v", a)
	}
}

func TestLoadRejectsBadDelegation(t *testing.T) {
	agentWith := func(extra string) map[string]string {
		return map[string]string{"agents/assistant.yaml": strings.Replace(assistantYAML, "can:", extra+"\ncan:", 1)}
	}
	tests := map[string]struct {
		files map[string]string
		want  string
	}{
		"turn limit 0 in claude.yaml":  {map[string]string{"claude.yaml": strings.Replace(claudeYAML, "timeout: 30m", "timeout: 30m, subagent_max_turns: 0", 1)}, "defaults.subagent_max_turns must be 1 or more"},
		"unknown value in claude.yaml": {map[string]string{"claude.yaml": strings.Replace(claudeYAML, "timeout: 30m", "timeout: 30m, delegation: maybe", 1)}, `defaults.delegation "maybe"`},
		"turn limit 0 in an agent":     {agentWith("subagent_max_turns: 0"), "subagent_max_turns must be 1 or more"},
		"unknown value in an agent":    {agentWith("delegation: sometimes"), `delegation "sometimes"`},
		"off without a reason":         {agentWith("delegation: off"), "delegation_reason"},
		"the retired patcher key":      {agentWith("delegate_patches: true"), "delegate_patches"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(harnessFS(tc.files)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want error containing %q", err, tc.want)
			}
		})
	}
}

func TestShippedCatalogDelegation(t *testing.T) {
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	assistant, _ := cfg.Agent("assistant")
	if assistant.Delegate || assistant.DelegateOffReason == "" {
		t.Errorf("assistant: delegate %t, reason %q; want off with a reason", assistant.Delegate, assistant.DelegateOffReason)
	}
	implementer, _ := cfg.Agent("implementer")
	if !implementer.Delegate || implementer.SubagentMaxTurns != 20 {
		t.Errorf("implementer: delegate %t, subagent turns %d; want on, 20", implementer.Delegate, implementer.SubagentMaxTurns)
	}
	for _, name := range []string{"refiner", "challenger", "ux-critic", "designer", "architect", "reproducer", "reviewer"} {
		a, _ := cfg.Agent(name)
		if a.Delegate || a.DelegateOffReason == "" {
			t.Errorf("%s: delegate %t, reason %q; want off with a reason", name, a.Delegate, a.DelegateOffReason)
		}
		// The catalog's off comes before project.yaml and the model, whichever they are.
		for _, model := range []string{a.Model, cfg.Claude.Models["xstrong"]} {
			a.Model = model
			if d := cfg.Plan(a, false); d.On || d.String() != "delegation off (catalog)" {
				t.Errorf("%s on %s: plan %+v, want delegation off (catalog)", name, model, d)
			}
		}
	}
}

func TestShippedAgentsButTheImplementerOfferNoSubagent(t *testing.T) {
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"refiner", "challenger", "ux-critic", "designer", "architect", "reproducer", "reviewer", "assistant"} {
		a, _ := cfg.Agent(name)
		args := Args(Request{Agent: a, Task: "t", Delegation: cfg.Plan(a, false)}, InputFiles{Agents: "agents-file"})
		if slices.Contains(args, "--agents") {
			t.Errorf("%s: args %v define subagents", name, args)
		}
		for _, rule := range flagValues(args, "--allowedTools") {
			if strings.HasPrefix(rule, "Agent") {
				t.Errorf("%s: allowed rule %q starts a subagent", name, rule)
			}
		}
	}
}

func TestShippedImplementerOffersTheScoutOnly(t *testing.T) {
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	for alias, want := range map[string]string{"strong": "fast", "xstrong": "default"} {
		a, _ := cfg.Agent("implementer")
		a.Model = cfg.Claude.Models[alias]
		req := Request{Agent: a, Task: "t", Delegation: cfg.Plan(a, false)}
		defs := subagents(t, req)
		if len(defs) != 1 || defs[SubagentScout].Model != cfg.Claude.Models[want] {
			t.Errorf("implementer on %s: subagents %+v, want only the scout on %s", alias, defs, want)
		}
		var agentRules []string
		for _, rule := range flagValues(Args(req, InputFiles{}), "--allowedTools") {
			if strings.HasPrefix(rule, "Agent") {
				agentRules = append(agentRules, rule)
			}
		}
		if !slices.Equal(agentRules, []string{"Agent(" + SubagentScout + ")"}) {
			t.Errorf("implementer on %s: subagent rules %v, want the scout's only", alias, agentRules)
		}
	}
}

// testGuard is the scout guard's command in the definitions the tests read.
const testGuard = "'/usr/bin/harness' scout-guard"

// shippedImplementer is the catalog's implementer with a repository's additions ra, and its
// delegating request.
func shippedImplementer(t *testing.T, ra RepoAgent) (Agent, Request) {
	t.Helper()
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err = cfg.ForRepo(RepoSettings{Agents: map[string]RepoAgent{"implementer": ra}}); err != nil {
		t.Fatal(err)
	}
	a, err := cfg.Agent("implementer")
	if err != nil {
		t.Fatal(err)
	}
	d := cfg.Plan(a, false)
	if !d.On {
		t.Fatalf("the shipped implementer does not delegate: %v", d)
	}
	return a, Request{Agent: a, Task: "t", Delegation: d}
}

// subagents reads the definitions a request's run writes to the file of --agents, and checks that
// the command line names that file and not the definitions themselves.
func subagents(t *testing.T, req Request) map[string]subagentDef {
	t.Helper()
	args := Args(req, InputFiles{Prompt: "prompt-file", Agents: "agents-file"})
	raw, _, _ := req.Delegation.subagentArgs(req.allowed(), req.Agent.Deny, testGuard)
	i := slices.Index(args, "--agents")
	if raw == "" {
		if i >= 0 {
			t.Fatalf("args %v: --agents without definitions", args)
		}
		return nil
	}
	if i < 0 || i+1 >= len(args) || args[i+1] != "agents-file" {
		t.Fatalf("args %v: want --agents agents-file", args)
	}
	if slices.Contains(args, raw) {
		t.Fatalf("args %v: the definitions must not be an argument", args)
	}
	var defs map[string]subagentDef
	if err := json.Unmarshal([]byte(raw), &defs); err != nil {
		t.Fatalf("subagent definitions %q: %v", raw, err)
	}
	return defs
}

// flagValues are the arguments after a flag, up to the next flag.
func flagValues(args []string, flag string) []string {
	i := slices.Index(args, flag)
	if i < 0 {
		return nil
	}
	var out []string
	for _, a := range args[i+1:] {
		if strings.HasPrefix(a, "--") {
			break
		}
		out = append(out, a)
	}
	return out
}

func delegatingRequest(turns int) Request {
	a := Agent{
		Name: "implementer", Model: "sonnet", MaxTurns: 5, Delegate: true, SubagentMaxTurns: turns,
		Allow: []string{"Read", "Edit", "Write", "Grep", "Bash(go test:*)", "Bash(git rm:*)", "Bash(gofmt:*)", "Bash(go mod tidy:*)", "Bash(mkdir:*)", "Bash(make:*)", "Bash(extra:*)"},
		Deny:  []string{"Read(//proc/**)", "Bash(git push:*)", "Bash(curl:*)", "WebFetch"},
	}
	cfg := planConfig()
	return Request{Agent: a, Task: "t", Delegation: cfg.Plan(a, false)}
}

func TestArgsOfADelegatingRun(t *testing.T) {
	t.Run("the scout only, on M-2", func(t *testing.T) {
		req := delegatingRequest(20)
		args := Args(req, InputFiles{})
		defs := subagents(t, req)
		if len(defs) != 1 || defs[SubagentScout].Model != "haiku" {
			t.Fatalf("subagents = %+v, want only the scout on haiku", defs)
		}
		if allow := flagValues(args, "--allowedTools"); !slices.Contains(allow, "Agent("+SubagentScout+")") || slices.Contains(allow, "Agent(harness-patcher)") {
			t.Errorf("allowed = %v", allow)
		}
	})

	t.Run("a subagent has no tool the main agent lacks, and is refused what it is refused", func(t *testing.T) {
		req := delegatingRequest(20)
		for name, d := range subagents(t, req) {
			for _, tool := range d.Tools {
				if !slices.ContainsFunc(req.Agent.Allow, func(rule string) bool { return covers(rule, tool) }) {
					t.Errorf("%s has tool %q outside the main agent's rules", name, tool)
				}
				if tool == "Agent" || tool == "Task" {
					t.Errorf("%s may start subagents", name)
				}
			}
			// A bare name in the definition, a pattern rule on the session's command line (#468).
			session := flagValues(Args(req, InputFiles{}), "--disallowedTools")
			for _, denied := range req.Agent.Deny {
				where := d.DisallowedTools
				if strings.Contains(denied, "(") {
					where = session
				}
				if !slices.Contains(where, denied) {
					t.Errorf("%s is not refused %q", name, denied)
				}
			}
			if !slices.Contains(d.DisallowedTools, "Agent") {
				t.Errorf("%s is not refused the subagent tool", name)
			}
		}
	})

	t.Run("the scout cannot edit", func(t *testing.T) {
		scout := subagents(t, delegatingRequest(20))[SubagentScout]
		for _, tool := range scout.Tools {
			if writes(tool) {
				t.Errorf("scout has %q", tool)
			}
		}
		if !slices.Contains(scout.Tools, "Bash(go test:*)") || !slices.Contains(scout.Tools, "Read") {
			t.Errorf("scout tools = %v, want the read and run tools kept", scout.Tools)
		}
	})

	// #468: the scout's definition refuses the edit tools by name; every pattern rule of the main
	// agent's deny list and of engineDenied holds through the session's --disallowedTools.
	t.Run("the scout of the shipped implementer is refused every write", func(t *testing.T) {
		a, req := shippedImplementer(t, RepoAgent{})
		scout := subagents(t, req)[SubagentScout]
		for _, tool := range scoutDenied {
			if !slices.Contains(scout.DisallowedTools, tool) {
				t.Errorf("scout's definition does not refuse %q", tool)
			}
		}
		session := flagValues(Args(req, InputFiles{}), "--disallowedTools")
		for _, rule := range append(slices.Clone(a.Deny), engineDenied...) {
			if !slices.Contains(session, rule) {
				t.Errorf("the session's --disallowedTools lack %q, which holds for the scout there", rule)
			}
		}
		if hooks := scout.Hooks["PreToolUse"]; len(hooks) != 1 || hooks[0].Matcher != "Bash" || len(hooks[0].Hooks) != 1 || hooks[0].Hooks[0].Command != testGuard {
			t.Errorf("scout hooks = %+v, want the scout guard on Bash", scout.Hooks)
		}
	})

	t.Run("the scout of the shipped implementer keeps no rule that can write", func(t *testing.T) {
		a, req := shippedImplementer(t, RepoAgent{})
		scout := subagents(t, req)[SubagentScout]
		if len(scout.Tools) == 0 {
			t.Fatal("the implementer's scout has no tools")
		}
		for _, tool := range scout.Tools {
			if writes(tool) {
				t.Errorf("scout has %q", tool)
			}
			if !slices.ContainsFunc(a.Allow, func(rule string) bool { return covers(rule, tool) }) {
				t.Errorf("scout rule %q is outside the main agent's rules", tool)
			}
		}
		// The scout's Bash rules narrow no command (#468): the guard refuses each of these.
		for _, cmd := range []string{
			"make fmt", "make clean", "make skill", "make dist", "make build", "make test fmt",
			"golangci-lint fmt", "golangci-lint migrate", "golangci-lint run --fix",
			"gofmt -w .", "git rm a.go", "git mv a.go b.go", "mkdir x", "go mod tidy", "git commit -am x", "git push",
		} {
			if _, refused := ScoutRefuses(cmd); !refused {
				t.Errorf("the scout guard lets %q through", cmd)
			}
		}
	})

	// AC-7, FR-7, NFR-3, EC-1: a pattern rule in a subagent's disallowedTools takes the whole tool from it.
	t.Run("the scout's definition holds bare tool names only and keeps its tools", func(t *testing.T) {
		for name, ra := range map[string]RepoAgent{"as shipped": {}, "with a repository's deny rule": {Deny: []string{"Grep(secrets/**)"}}} {
			_, req := shippedImplementer(t, ra)
			scout := subagents(t, req)[SubagentScout]
			for _, rule := range scout.DisallowedTools {
				if strings.Contains(rule, "(") {
					t.Errorf("%s: the scout's disallowedTools hold %q, which takes the whole tool from it", name, rule)
				}
			}
			for _, tool := range []string{"Read", "Glob", "Grep"} {
				if !slices.Contains(scout.Tools, tool) || slices.Contains(scout.DisallowedTools, tool) {
					t.Errorf("%s: the scout lacks %s: tools %v, disallowed %v", name, tool, scout.Tools, scout.DisallowedTools)
				}
			}
			if !slices.ContainsFunc(scout.Tools, isBash) || slices.Contains(scout.DisallowedTools, "Bash") {
				t.Errorf("%s: the scout lacks Bash: tools %v, disallowed %v", name, scout.Tools, scout.DisallowedTools)
			}
			if ra.Deny != nil && !slices.Contains(flagValues(Args(req, InputFiles{}), "--disallowedTools"), "Grep(secrets/**)") {
				t.Errorf("%s: Grep(secrets/**) is not on the session's --disallowedTools", name)
			}
		}
	})

	// AC-6, FR-5: the main agent's rules are those of its definition, the scout's Agent rule, the
	// refusal of the CLI's own subagents and engineDenied, all of it.
	t.Run("the main agent's rules are unchanged", func(t *testing.T) {
		a, req := shippedImplementer(t, RepoAgent{})
		args := Args(req, InputFiles{})
		wantAllow := append(slices.Clone(a.Allow), "Agent("+SubagentScout+")")
		if got := flagValues(args, "--allowedTools"); !slices.Equal(got, wantAllow) {
			t.Errorf("--allowedTools = %v, want %v", got, wantAllow)
		}
		wantDeny := append(slices.Clone(a.Deny), "Agent(general-purpose)", "Agent(Explore)", "Agent(Plan)", "Agent(statusline-setup)")
		wantDeny = append(wantDeny, engineDenied...)
		if got := flagValues(args, "--disallowedTools"); !slices.Equal(got, wantDeny) {
			t.Errorf("--disallowedTools = %v, want %v", got, wantDeny)
		}
		for _, rule := range []string{"Read(//proc/**)", "Bash(git push:*)", "Bash(git commit:*)", "Read(~/.claude/**)", "Grep(//tmp/ai-harness-*/**)", "Glob(~/.config/claude/**)"} {
			if !slices.Contains(wantDeny, rule) {
				t.Errorf("--disallowedTools lack %q", rule)
			}
		}
	})

	t.Run("without a guard the scout has no Bash", func(t *testing.T) {
		req := delegatingRequest(20)
		raw, _, _ := req.Delegation.subagentArgs(req.Agent.Allow, req.Agent.Deny, "")
		var defs map[string]subagentDef
		if err := json.Unmarshal([]byte(raw), &defs); err != nil {
			t.Fatal(err)
		}
		scout := defs[SubagentScout]
		if slices.ContainsFunc(scout.Tools, isBash) || !slices.Contains(scout.DisallowedTools, "Bash") || scout.Hooks != nil {
			t.Errorf("scout without a guard: tools %v, disallowed %v, hooks %v; want no Bash", scout.Tools, scout.DisallowedTools, scout.Hooks)
		}
		if !slices.Contains(scout.Tools, "Read") {
			t.Errorf("scout without a guard: tools %v, want Read kept", scout.Tools)
		}
	})

	t.Run("the scout's prompt promises no command and states no refusal list", func(t *testing.T) {
		// #445, FR-7: the scout's Bash is #468's; its prompt names no command it may run.
		for _, old := range []string{"refused, and so are pipes", "any other command is refused", "You may run make", "allow list"} {
			if strings.Contains(scoutPrompt, old) {
				t.Errorf("the scout's prompt holds %q", old)
			}
		}
	})

	t.Run("broad rules are narrowed to the checks they cover", func(t *testing.T) {
		for _, tc := range []struct {
			allow []string
			want  []string
		}{
			{[]string{"Bash(make:*)"}, []string{"Bash(make check)", "Bash(make fmt-check)", "Bash(make vet)", "Bash(make lint)", "Bash(make test)", "Bash(make validate)"}},
			{[]string{"Bash(make test:*)"}, []string{"Bash(make test)"}},
			{[]string{"Bash(make test)"}, []string{"Bash(make test)"}},
			{[]string{"Bash(make fmt:*)"}, nil},
			{[]string{"Bash(golangci-lint:*)"}, []string{"Bash(golangci-lint run:*)"}},
			{[]string{"Bash(golangci-lint run:*)"}, []string{"Bash(golangci-lint run:*)"}},
			{[]string{"Bash(golangci-lint fmt:*)"}, nil},
			{[]string{"Read", "Bash(go test:*)", "Bash(makefile-lint:*)"}, []string{"Read", "Bash(go test:*)", "Bash(makefile-lint:*)"}},
			// #445, #468: a main agent's general Bash passes on; the scout guard holds it.
			{[]string{"Read", "Edit", "Write", "Glob", "Grep", "Bash"}, []string{"Read", "Glob", "Grep", "Bash"}},
		} {
			if got := scoutTools(tc.allow); !slices.Equal(got, tc.want) {
				t.Errorf("scoutTools(%v) = %v, want %v", tc.allow, got, tc.want)
			}
		}
	})

	t.Run("only the harness's scout is allowed", func(t *testing.T) {
		args := Args(delegatingRequest(20), InputFiles{})
		var allowed []string
		for _, rule := range flagValues(args, "--allowedTools") {
			if strings.HasPrefix(rule, "Agent") {
				allowed = append(allowed, rule)
			}
		}
		if !slices.Equal(allowed, []string{"Agent(" + SubagentScout + ")"}) {
			t.Errorf("subagent rules allowed = %v, want the scout's only", allowed)
		}
		deny := flagValues(args, "--disallowedTools")
		for _, b := range []string{"general-purpose", "Explore", "Plan"} {
			if !slices.Contains(deny, "Agent("+b+")") {
				t.Errorf("built-in subagent %s is not refused: %v", b, deny)
			}
		}
		if !slices.Contains(deny, "Bash(git push:*)") {
			t.Errorf("the main agent's deny rules are kept: %v", deny)
		}
	})

	for name, turns := range map[string]int{"default limit": 20, "own limit": 7} {
		t.Run(name, func(t *testing.T) {
			for n, d := range subagents(t, delegatingRequest(turns)) {
				if d.MaxTurns != turns {
					t.Errorf("%s maxTurns = %d, want %d", n, d.MaxTurns, turns)
				}
			}
		})
	}
}

func TestArgsOfARunWithoutDelegationOfferNoSubagent(t *testing.T) {
	req := delegatingRequest(20)
	req.Delegation = Delegation{Off: ReasonCatalog}
	args := Args(req, InputFiles{Agents: "agents-file"})
	if slices.Contains(args, "--agents") {
		t.Errorf("args %v define subagents", args)
	}
	for _, rule := range append(flagValues(args, "--allowedTools"), flagValues(args, "--disallowedTools")...) {
		if strings.HasPrefix(rule, "Agent") {
			t.Errorf("rule %q for subagents in a run without delegation", rule)
		}
	}
}

func TestParseResultCoversEveryModel(t *testing.T) {
	out := `{"type":"result","subtype":"success","num_turns":3,"result":"ok","total_cost_usd":0.10,"usage":{"input_tokens":10,"output_tokens":5},` +
		`"modelUsage":{"opus":{"inputTokens":10,"outputTokens":5,"costUSD":0.08},"haiku":{"inputTokens":100,"outputTokens":40,"costUSD":0.04}}}`
	res, err := ParseResult([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Models, []string{"haiku", "opus"}) {
		t.Errorf("models = %v", res.Models)
	}
	if res.InputTokens != 110 || res.OutputTokens != 45 {
		t.Errorf("tokens = %d in / %d out, want 110 / 45", res.InputTokens, res.OutputTokens)
	}
	if res.CostUSD < 0.12-1e-9 || res.CostUSD > 0.12+1e-9 {
		t.Errorf("cost = %v, want the per-model sum 0.12 when the total leaves out the subagent", res.CostUSD)
	}

	// A total that already covers everything stays.
	res, _ = ParseResult([]byte(`{"type":"result","total_cost_usd":0.5,"usage":{"input_tokens":1,"output_tokens":1},"modelUsage":{"opus":{"inputTokens":1,"outputTokens":1,"costUSD":0.3}}}`))
	if res.CostUSD != 0.5 {
		t.Errorf("cost = %v, want 0.5", res.CostUSD)
	}
}

func TestParseResultReadsTheCacheTokens(t *testing.T) {
	tests := map[string]struct {
		out         string
		read, write int
		byModel     map[string]usage.Usage
	}{
		"in total and per model": {
			`{"type":"result","total_cost_usd":0.2,"usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":700,"cache_creation_input_tokens":90},` +
				`"modelUsage":{"opus":{"inputTokens":10,"outputTokens":5,"cacheReadInputTokens":600,"cacheCreationInputTokens":80,"costUSD":0.15},` +
				`"haiku":{"inputTokens":4,"outputTokens":2,"cacheReadInputTokens":300,"cacheCreationInputTokens":20,"costUSD":0.05}}}`,
			900, 100, map[string]usage.Usage{
				"opus":  {InputTokens: 10, OutputTokens: 5, CacheReadTokens: 600, CacheWriteTokens: 80, CostUSD: 0.15},
				"haiku": {InputTokens: 4, OutputTokens: 2, CacheReadTokens: 300, CacheWriteTokens: 20, CostUSD: 0.05},
			},
		},
		"in total only": {
			`{"type":"result","total_cost_usd":0.2,"usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":700,"cache_creation_input_tokens":90}}`,
			700, 90, nil,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			res, err := ParseResult([]byte(tc.out))
			if err != nil {
				t.Fatal(err)
			}
			if res.CacheReadTokens != tc.read || res.CacheWriteTokens != tc.write {
				t.Errorf("cache = %d read / %d write, want %d / %d", res.CacheReadTokens, res.CacheWriteTokens, tc.read, tc.write)
			}
			if !maps.Equal(res.ByModel, tc.byModel) {
				t.Errorf("by model = %+v, want %+v", res.ByModel, tc.byModel)
			}
		})
	}
}

func TestTranscriptMarksASubagentsSteps(t *testing.T) {
	const events = `{"type":"assistant","message":{"model":"opus","content":[{"type":"tool_use","name":"Agent","input":{"subagent_type":"harness-scout"}}]}}
{"type":"assistant","parent_tool_use_id":"toolu_1","message":{"model":"haiku","content":[{"type":"tool_use","name":"Grep","input":{"pattern":"foo"}}]}}
{"type":"user","parent_tool_use_id":"toolu_1","message":{"content":[{"type":"tool_result","is_error":true,"content":"refused"}]}}
{"type":"assistant","message":{"model":"opus","content":[{"type":"text","text":"back"}]}}
`
	var out bytes.Buffer
	w := &transcriptWriter{out: &out, agent: "reviewer"}
	_, _ = w.Write([]byte(events))
	want := []string{
		`[reviewer] → Agent {"subagent_type":"harness-scout"}`,
		"[reviewer ↳ subagent haiku] → Grep foo",
		`[reviewer ↳ subagent haiku] ← tool error: "refused"`,
		"[reviewer] says: back",
	}
	if got := strings.Split(strings.TrimSpace(out.String()), "\n"); !slices.Equal(got, want) {
		t.Fatalf("transcript:\n%s", out.String())
	}
}

func TestTranscriptKeepsInterleavedSubagentsApart(t *testing.T) {
	const events = `{"type":"assistant","parent_tool_use_id":"toolu_1","message":{"model":"haiku","content":[{"type":"text","text":"a"}]}}
{"type":"assistant","parent_tool_use_id":"toolu_2","message":{"model":"sonnet","content":[{"type":"text","text":"b"}]}}
{"type":"user","parent_tool_use_id":"toolu_1","message":{"content":[{"type":"tool_result","is_error":true,"content":"x"}]}}
{"type":"user","parent_tool_use_id":"toolu_2","message":{"content":[{"type":"tool_result","is_error":true,"content":"y"}]}}
`
	var out bytes.Buffer
	w := &transcriptWriter{out: &out, agent: "implementer"}
	_, _ = w.Write([]byte(events))
	want := []string{
		"[implementer ↳ subagent haiku] says: a",
		"[implementer ↳ subagent sonnet] says: b",
		`[implementer ↳ subagent haiku] ← tool error: "x"`,
		`[implementer ↳ subagent sonnet] ← tool error: "y"`,
	}
	if got := strings.Split(strings.TrimSpace(out.String()), "\n"); !slices.Equal(got, want) {
		t.Fatalf("transcript:\n%s", out.String())
	}
}

func TestOnlyTheImplementerPromptMentionsSubagents(t *testing.T) {
	entries, err := os.ReadDir("../../harness/prompts")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		b, err := os.ReadFile("../../harness/prompts/" + e.Name())
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		if strings.Contains(text, "harness-patcher") || strings.Contains(text, "Delegation") {
			t.Errorf("%s mentions the patcher or a Delegation section", e.Name())
		}
		mentions := strings.Contains(text, "subagent") || strings.Contains(text, SubagentScout)
		if e.Name() != "implementer.md" {
			if mentions {
				t.Errorf("%s mentions subagents", e.Name())
			}
			continue
		}
		// One sentence (one line) offers the scout for long command output, and keeps reading the code.
		var lines []string
		for line := range strings.SplitSeq(text, "\n") {
			if strings.Contains(line, "subagent") || strings.Contains(line, SubagentScout) {
				lines = append(lines, line)
			}
		}
		if len(lines) != 1 || strings.Count(strings.TrimSuffix(lines[0], "."), ". ") != 0 {
			t.Fatalf("implementer.md: lines on the scout %q, want one sentence", lines)
		}
		for _, want := range []string{SubagentScout, "build, test or lint", "long output", "read the code yourself"} {
			if !strings.Contains(lines[0], want) {
				t.Errorf("implementer.md: the scout's sentence misses %q", want)
			}
		}
	}
}
