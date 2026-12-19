package agent

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"regexp"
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
		"strong: M-1 default, M-2 fast": {
			agent: Agent{Model: "opus", Delegate: true, SubagentMaxTurns: 20},
			want:  Delegation{On: true, M1: "sonnet", M2: "haiku", MaxTurns: 20},
		},
		"default: both fast": {
			agent: Agent{Model: "sonnet", Delegate: true, SubagentMaxTurns: 20},
			want:  Delegation{On: true, M1: "haiku", M2: "haiku", MaxTurns: 20},
		},
		"xstrong: M-1 strong, M-2 default": {
			agent: Agent{Model: "fable", Delegate: true, SubagentMaxTurns: 20},
			want:  Delegation{On: true, M1: "opus", M2: "sonnet", MaxTurns: 20},
		},
		"patches and an own limit": {
			agent: Agent{Model: "opus", Delegate: true, DelegatePatches: true, SubagentMaxTurns: 7},
			want:  Delegation{On: true, M1: "sonnet", M2: "haiku", Patches: true, MaxTurns: 7},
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
	cfg := Config{Claude: Claude{Models: map[string]string{"fast": "h", "default": "s", "strong": "s", "xstrong": "f"}}}
	got := cfg.Plan(Agent{Model: "s", Delegate: true}, false)
	if got.M1 != "s" || got.M2 != "h" {
		t.Fatalf("Plan = %+v, want M-1 s (strong's rank 2 minus 1) and M-2 h", got)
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
	if !a.Delegate || a.SubagentMaxTurns != DefaultSubagentMaxTurns || a.DelegatePatches {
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
	for _, name := range []string{"refiner", "challenger", "architect", "implementer", "reproducer", "reviewer"} {
		a, _ := cfg.Agent(name)
		if !a.Delegate || a.SubagentMaxTurns != 20 {
			t.Errorf("%s: delegate %t, subagent turns %d; want on, 20", name, a.Delegate, a.SubagentMaxTurns)
		}
		if patches := name == "implementer"; a.DelegatePatches != patches {
			t.Errorf("%s: DelegatePatches = %t, want %t", name, a.DelegatePatches, patches)
		}
	}
}

// subagents reads the definitions a request's run writes to the file of --agents, and checks that
// the command line names that file and not the definitions themselves.
func subagents(t *testing.T, req Request) map[string]subagentDef {
	t.Helper()
	args := Args(req, InputFiles{Prompt: "prompt-file", Agents: "agents-file"})
	raw, _, _ := req.Delegation.subagentArgs(req.Agent.Allow, req.Agent.Deny)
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

// allowsCommand reports whether a Bash rule matches a command, as the CLI reads rules: an exact rule
// matches that command only, `:*` matches the command followed by anything, and `*` matches any text.
func allowsCommand(rule, command string) bool {
	cmd, prefix, ok := bashCommand(rule)
	if !ok {
		return false
	}
	pattern := strings.ReplaceAll(regexp.QuoteMeta(cmd), `\*`, `.*`)
	if prefix {
		pattern += `( .*)?`
	}
	return regexp.MustCompile("^" + pattern + "$").MatchString(command)
}

func delegatingRequest(patches bool, turns int) Request {
	a := Agent{
		Name: "implementer", Model: "sonnet", MaxTurns: 5, Delegate: true, DelegatePatches: patches, SubagentMaxTurns: turns,
		Allow: []string{"Read", "Edit", "Write", "Grep", "Bash(go test:*)", "Bash(git rm:*)", "Bash(gofmt:*)", "Bash(go mod tidy:*)", "Bash(mkdir:*)", "Bash(make:*)", "Bash(extra:*)"},
		Deny:  []string{"Read(//proc/**)", "Bash(git push:*)", "Bash(curl:*)", "WebFetch"},
	}
	cfg := planConfig()
	return Request{Agent: a, Task: "t", Delegation: cfg.Plan(a, false)}
}

func TestArgsOfADelegatingRun(t *testing.T) {
	t.Run("M-2 only for an agent without patches", func(t *testing.T) {
		req := delegatingRequest(false, 20)
		args := Args(req, InputFiles{})
		defs := subagents(t, req)
		if len(defs) != 1 || defs[SubagentScout].Model != "haiku" {
			t.Fatalf("subagents = %+v, want only the scout on haiku", defs)
		}
		if allow := flagValues(args, "--allowedTools"); !slices.Contains(allow, "Agent("+SubagentScout+")") || slices.Contains(allow, "Agent("+SubagentPatcher+")") {
			t.Errorf("allowed = %v", allow)
		}
	})

	t.Run("M-1 too for the implementer", func(t *testing.T) {
		defs := subagents(t, delegatingRequest(true, 20))
		if len(defs) != 2 || defs[SubagentPatcher].Model != "haiku" || defs[SubagentScout].Model != "haiku" {
			t.Fatalf("subagents = %+v", defs)
		}
	})

	t.Run("M-1 and M-2 differ on a strong agent", func(t *testing.T) {
		req := delegatingRequest(true, 20)
		req.Agent.Model = "opus"
		req.Delegation = planConfig().Plan(req.Agent, false)
		defs := subagents(t, req)
		if defs[SubagentPatcher].Model != "sonnet" || defs[SubagentScout].Model != "haiku" {
			t.Fatalf("subagents = %+v", defs)
		}
	})

	t.Run("a subagent has no tool the main agent lacks, and is refused what it is refused", func(t *testing.T) {
		req := delegatingRequest(true, 20)
		for name, d := range subagents(t, req) {
			for _, tool := range d.Tools {
				if !slices.ContainsFunc(req.Agent.Allow, func(rule string) bool { return covers(rule, tool) }) {
					t.Errorf("%s has tool %q outside the main agent's rules", name, tool)
				}
				if tool == "Agent" || tool == "Task" {
					t.Errorf("%s may start subagents", name)
				}
			}
			for _, denied := range req.Agent.Deny {
				if !slices.Contains(d.DisallowedTools, denied) {
					t.Errorf("%s is not refused %q", name, denied)
				}
			}
			if !slices.Contains(d.DisallowedTools, "Agent") {
				t.Errorf("%s is not refused the subagent tool", name)
			}
		}
	})

	t.Run("the scout cannot edit", func(t *testing.T) {
		scout := subagents(t, delegatingRequest(true, 20))[SubagentScout]
		for _, tool := range scout.Tools {
			if writes(tool) {
				t.Errorf("scout has %q", tool)
			}
		}
		if !slices.Contains(scout.Tools, "Bash(go test:*)") || !slices.Contains(scout.Tools, "Read") {
			t.Errorf("scout tools = %v, want the read and run tools kept", scout.Tools)
		}
		patcher := subagents(t, delegatingRequest(true, 20))[SubagentPatcher]
		if !slices.Contains(patcher.Tools, "Edit") {
			t.Errorf("patcher tools = %v, want Edit", patcher.Tools)
		}
	})

	t.Run("the scout of the shipped agents is refused every write", func(t *testing.T) {
		cfg, err := Load(os.DirFS("../../harness"))
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"implementer", "reproducer", "reviewer"} {
			a, _ := cfg.Agent(name)
			req := Request{Agent: a, Task: "t", Delegation: cfg.Plan(a, false)}
			scout := subagents(t, req)[SubagentScout]
			for _, rule := range scoutDenied {
				if !slices.Contains(scout.DisallowedTools, rule) {
					t.Errorf("%s: scout is not refused %q", name, rule)
				}
			}
			for _, rule := range a.Deny {
				if !slices.Contains(scout.DisallowedTools, rule) {
					t.Errorf("%s: scout is not refused %q", name, rule)
				}
			}
		}
	})

	t.Run("the scout of the shipped agents keeps no rule that can write", func(t *testing.T) {
		cfg, err := Load(os.DirFS("../../harness"))
		if err != nil {
			t.Fatal(err)
		}
		// Commands an allowed rule of the scout must not match: each writes to the checkout.
		writing := []string{
			"make fmt", "make clean", "make skill", "make dist", "make build", "make test fmt", "make format",
			"golangci-lint fmt", "golangci-lint migrate", "golangci-lint run --fix",
			"gofmt -w .", "git rm a.go", "git mv a.go b.go", "mkdir x", "go mod tidy",
		}
		for _, name := range []string{"refiner", "challenger", "architect", "implementer", "reproducer", "reviewer"} {
			a, _ := cfg.Agent(name)
			scout := subagents(t, Request{Agent: a, Task: "t", Delegation: cfg.Plan(a, false)})[SubagentScout]
			for _, tool := range scout.Tools {
				switch tool {
				case "Edit", "Write", "MultiEdit", "NotebookEdit":
					t.Errorf("%s: scout has %q", name, tool)
				}
				for _, cmd := range writing {
					if !allowsCommand(tool, cmd) {
						continue
					}
					if !slices.ContainsFunc(scout.DisallowedTools, func(d string) bool { return allowsCommand(d, cmd) }) {
						t.Errorf("%s: scout rule %q allows %q and nothing refuses it", name, tool, cmd)
					}
				}
				if !slices.ContainsFunc(a.Allow, func(rule string) bool { return covers(rule, tool) }) {
					t.Errorf("%s: scout rule %q is outside the main agent's rules", name, tool)
				}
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
		} {
			if got := scoutTools(tc.allow); !slices.Equal(got, tc.want) {
				t.Errorf("scoutTools(%v) = %v, want %v", tc.allow, got, tc.want)
			}
		}
	})

	t.Run("only the harness's subagents are allowed", func(t *testing.T) {
		args := Args(delegatingRequest(true, 20), InputFiles{})
		allowed := 0
		for _, rule := range flagValues(args, "--allowedTools") {
			if strings.HasPrefix(rule, "Agent") {
				allowed++
				if rule != "Agent("+SubagentScout+")" && rule != "Agent("+SubagentPatcher+")" {
					t.Errorf("allowed subagent rule %q", rule)
				}
			}
		}
		if allowed != 2 {
			t.Errorf("%d subagent rules allowed, want 2", allowed)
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
			for n, d := range subagents(t, delegatingRequest(true, turns)) {
				if d.MaxTurns != turns {
					t.Errorf("%s maxTurns = %d, want %d", n, d.MaxTurns, turns)
				}
			}
		})
	}
}

func TestArgsOfARunWithoutDelegationOfferNoSubagent(t *testing.T) {
	req := delegatingRequest(true, 20)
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

func TestPromptsTellAgentsWhatToDelegate(t *testing.T) {
	// Each delegating agent: what it hands over, and what it keeps.
	tests := map[string][]string{
		"refiner":     {"harness-scout", "wide searches", "long files or git history", "Read every file you cite yourself"},
		"challenger":  {"harness-scout", "wide searches", "long files or git history", "Read every file you cite yourself"},
		"architect":   {"harness-scout", "wide searches", "long files or git history", "Read every file you cite yourself"},
		"reviewer":    {"harness-scout", "build, vet, test and lint", "only the failures", "callers of the changed code", "Read the diff and the code you judge yourself"},
		"implementer": {"harness-scout", "searches", "long files", "build, test and lint", "only the failures", "harness-patcher", "mechanical patches you specify exactly", "read the resulting diff"},
		"reproducer":  {"harness-scout", "searches and test runs", "Write the failing test yourself"},
	}
	for name, wants := range tests {
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile("../../harness/prompts/" + name + ".md")
			if err != nil {
				t.Fatal(err)
			}
			text := string(b)
			wants = append(wants, "Brief each subagent", "check what it returns", "ask again", "do the work yourself", "You keep all your own tools")
			for _, want := range wants {
				if !strings.Contains(text, want) {
					t.Errorf("%s prompt misses %q", name, want)
				}
			}
		})
	}
}
