package project

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func catalog(t *testing.T) workflow.Catalog {
	t.Helper()
	cat, err := workflow.NewCatalog(workflow.Workflow{
		Name: "feature", Version: 1, Board: "Feature", ClosedState: "done",
		States: []workflow.State{{ID: "todo", Label: "status/todo", Column: "Todo"}, {ID: "done", Label: "status/done", Column: "Done"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

func TestDecodeAndValidate(t *testing.T) {
	cfg, err := Decode([]byte("workflows:\n  default: feature\n  enabled:\n    feature: 1\n"))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if err := cfg.Validate(catalog(t)); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if ref, ok := cfg.Pin("feature"); !ok || ref.String() != "feature@1" {
		t.Fatalf("Pin = %v %t", ref, ok)
	}
}

func TestDelegation(t *testing.T) {
	const base = "workflows:\n  default: feature\n  enabled:\n    feature: 1\n"
	tests := map[string]struct {
		extra   string
		off     bool
		wantErr string
	}{
		"not set: on":       {"", false, ""},
		"on":                {"delegation: on\n", false, ""},
		"off":               {"delegation: off\n", true, ""},
		"unknown value":     {"delegation: sometimes\n", false, `delegation "sometimes"`},
		"a per-agent value": {"agents:\n  reviewer:\n    delegation: off\n", false, "field delegation not found"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			cfg, err := Decode([]byte(base + tc.extra))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Decode error = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || cfg.DelegationOff != tc.off {
				t.Fatalf("Decode = off %t, %v; want off %t", cfg.DelegationOff, err, tc.off)
			}
		})
	}
}

// #448 FR-10, EC-7, AC-10: sandbox.allow_domains adds domains; an invalid entry is refused with its key
// and index.
func TestSandboxAllowDomains(t *testing.T) {
	const base = "workflows:\n  default: feature\n  enabled:\n    feature: 1\n"
	tests := map[string]struct {
		extra   string
		want    []string
		wantErr string
	}{
		"not set":          {"", nil, ""},
		"domains":          {"sandbox:\n  allow_domains: [registry.npmjs.org, '*.example.com']\n", []string{"registry.npmjs.org", "*.example.com"}, ""},
		"a URL":            {"sandbox:\n  allow_domains: [a.example.com, b.example.com, 'https://x.example.com']\n", nil, "sandbox.allow_domains[2]"},
		"an empty string":  {"sandbox:\n  allow_domains: ['']\n", nil, "sandbox.allow_domains[0]"},
		"a bare star":      {"sandbox:\n  allow_domains: ['*']\n", nil, "sandbox.allow_domains[0]"},
		"an IP":            {"sandbox:\n  allow_domains: [10.0.0.1]\n", nil, "sandbox.allow_domains[0]"},
		"a port":           {"sandbox:\n  allow_domains: ['x.example.com:8080']\n", nil, "sandbox.allow_domains[0]"},
		"an unknown field": {"sandbox:\n  deny_domains: [x.example.com]\n", nil, "field deny_domains not found"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			cfg, err := Decode([]byte(base + tc.extra))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Decode error = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || !slices.Equal(cfg.Sandbox.AllowDomains, tc.want) {
				t.Fatalf("Decode = %q, %v; want %q", cfg.Sandbox.AllowDomains, err, tc.want)
			}
		})
	}
}

// #527 FR-1, FR-2, NFR-1, EC-14, AC-23: opt_in_tests declares suites in the file's order; a missing or
// null key leaves none, and an invalid entry is refused with the key and the entry.
func TestOptInTests(t *testing.T) {
	const base = "workflows:\n  default: feature\n  enabled:\n    feature: 1\n"
	const claude = "  - name: claude-it\n    command: make test-claude-it\n    paths: [harness/claude.yaml, harness/agents/**]\n"
	const sandbox = "  - name: sandbox-it\n    command: make test-sandbox-it\n    paths: [internal/sandbox/**]\n"
	tests := map[string]struct {
		extra   string
		want    []string // the suites' names
		wantErr string
	}{
		"not set":            {"", nil, ""},
		"null":               {"opt_in_tests:\n", nil, ""},
		"empty":              {"opt_in_tests: []\n", nil, ""},
		"two suites":         {"opt_in_tests:\n" + sandbox + claude, []string{"sandbox-it", "claude-it"}, ""},
		"no command":         {"opt_in_tests:\n" + sandbox + "  - name: claude-it\n    paths: [harness/**]\n", nil, "opt_in_tests[1] (claude-it): no command"},
		"a duplicate name":   {"opt_in_tests:\n" + claude + sandbox + claude, nil, `opt_in_tests[2]: name "claude-it" is used twice`},
		"no paths":           {"opt_in_tests:\n  - name: x\n    command: make x\n", nil, "opt_in_tests[0] (x): no paths"},
		"an invalid pattern": {"opt_in_tests:\n  - name: x\n    command: make x\n    paths: [ok, '[']\n", nil, `opt_in_tests[0] (x).paths[1]: invalid pattern "["`},
		"a bad name":         {"opt_in_tests:\n  - name: Claude\n    command: make x\n    paths: [a]\n", nil, `opt_in_tests[0]: name "Claude"`},
		"a null entry":       {"opt_in_tests:\n  -\n", nil, "opt_in_tests[0]: no name"},
		"an unknown field":   {"opt_in_tests:\n  - name: x\n    command: make x\n    paths: [a]\n    when: always\n", nil, "field when not found"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			cfg, err := Decode([]byte(base + tc.extra))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Decode error = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Decode: %v", err)
			}
			var got []string
			for _, s := range cfg.OptInTests {
				got = append(got, s.Name)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("suites = %q, want %q", got, tc.want)
			}
		})
	}
	cfg, err := Decode([]byte(base + "opt_in_tests:\n" + claude))
	if err != nil {
		t.Fatal(err)
	}
	if s := cfg.OptInTests[0]; s.Command != "make test-claude-it" || !slices.Equal(s.Paths, []string{"harness/claude.yaml", "harness/agents/**"}) {
		t.Errorf("suite = %+v", s)
	}
}

// TestQuestions holds FR-1 to FR-3 of #373: the top-level questions key sets the policy of every agent,
// refinement.questions that of the refiner only (F-5 (b)), a missing or empty key means ask, two set
// keys must agree, and a bad value names its key (AC-1 to AC-3, AC-5 to AC-7, EC-8, EC-9).
func TestQuestions(t *testing.T) {
	const base = "workflows:\n  default: feature\n  enabled:\n    feature: 1\n"
	tests := map[string]struct {
		extra        string
		all, refiner string
		wantErr      string
	}{
		"not set: ask":           {"", QuestionsAsk, QuestionsAsk, ""},
		"refinement only":        {"refinement:\n", QuestionsAsk, QuestionsAsk, ""},
		"empty refinement":       {"refinement: {}\n", QuestionsAsk, QuestionsAsk, ""},
		"empty value":            {"refinement:\n  questions:\n", QuestionsAsk, QuestionsAsk, ""},
		"empty string":           {"refinement:\n  questions: \"\"\n", QuestionsAsk, QuestionsAsk, ""},
		"null at the top":        {"questions: null\n", QuestionsAsk, QuestionsAsk, ""},
		"empty at the top":       {"questions: \"\"\n", QuestionsAsk, QuestionsAsk, ""},
		"ask":                    {"refinement:\n  questions: ask\n", QuestionsAsk, QuestionsAsk, ""},
		"refiner decides":        {"refinement:\n  questions: decide\n", QuestionsAsk, QuestionsDecide, ""},
		"top ask":                {"questions: ask\n", QuestionsAsk, QuestionsAsk, ""},
		"top decide":             {"questions: decide\n", QuestionsDecide, QuestionsDecide, ""},
		"both decide":            {"questions: decide\nrefinement:\n  questions: decide\n", QuestionsDecide, QuestionsDecide, ""},
		"both ask":               {"questions: ask\nrefinement:\n  questions: ask\n", QuestionsAsk, QuestionsAsk, ""},
		"top decide, empty alt":  {"questions: decide\nrefinement:\n  questions:\n", QuestionsDecide, QuestionsDecide, ""},
		"differ":                 {"questions: decide\nrefinement:\n  questions: ask\n", "", "", `questions ("decide") and refinement.questions ("ask") differ`},
		"differ the other way":   {"questions: ask\nrefinement:\n  questions: decide\n", "", "", `questions ("ask") and refinement.questions ("decide") differ`},
		"capitalised":            {"refinement:\n  questions: Decide\n", "", "", `refinement.questions: "Decide" must be ask or decide`},
		"capitalised at the top": {"questions: Decide\n", "", "", `questions: "Decide" must be ask or decide`},
		"yes":                    {"refinement:\n  questions: yes\n", "", "", `refinement.questions: "yes" must be ask or decide`},
		"true at the top":        {"questions: true\n", "", "", `questions: must be ask or decide, not "true"`},
		"a list":                 {"refinement:\n  questions: [ask, decide]\n", "", "", "refinement.questions: must be ask or decide, not a list"},
		"a list at the top":      {"questions: [ask]\n", "", "", "questions: must be ask or decide, not a list"},
		"a mapping at the top":   {"questions: {mode: decide}\n", "", "", "questions: must be ask or decide, not a mapping"},
		"unknown key":            {"refinement:\n  mode: decide\n", "", "", "field mode not found"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			cfg, err := Decode([]byte(base + tc.extra))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Decode error = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || cfg.Questions != tc.all || cfg.Refinement.Questions != tc.refiner {
				t.Fatalf("Decode = %q, %q, %v; want %q, %q", cfg.Questions, cfg.Refinement.Questions, err, tc.all, tc.refiner)
			}
			if cfg.Decides() != (tc.all == QuestionsDecide) || cfg.RefinerDecides() != (tc.refiner == QuestionsDecide) {
				t.Errorf("Decides() = %t, RefinerDecides() = %t for %q, %q", cfg.Decides(), cfg.RefinerDecides(), tc.all, tc.refiner)
			}
		})
	}
}

// TestAutonomy holds FR-1 to FR-3 of #430: autonomy is guided, standard or auto, missing or empty
// means standard, any other value names the key and the levels, and a level that contradicts a set
// question key names both keys (AC-1 to AC-3).
func TestAutonomy(t *testing.T) {
	const base = "workflows:\n  default: feature\n  enabled:\n    feature: 1\n"
	tests := map[string]struct {
		extra   string
		want    Autonomy
		wantErr []string
	}{
		"not set: standard (AC-1)":       {"", AutonomyStandard, nil},
		"empty":                          {"autonomy: \"\"\n", AutonomyStandard, nil},
		"null":                           {"autonomy: null\n", AutonomyStandard, nil},
		"guided":                         {"autonomy: guided\n", AutonomyGuided, nil},
		"standard":                       {"autonomy: standard\n", AutonomyStandard, nil},
		"auto (AC-1)":                    {"autonomy: auto\n", AutonomyAuto, nil},
		"standard with decide":           {"autonomy: standard\nquestions: decide\n", AutonomyStandard, nil},
		"guided with ask":                {"autonomy: guided\nquestions: ask\nrefinement:\n  questions: ask\n", AutonomyGuided, nil},
		"auto with decide":               {"autonomy: auto\nrefinement:\n  questions: decide\n", AutonomyAuto, nil},
		"a word that is no level (AC-2)": {"autonomy: sometimes\n", "", []string{"autonomy", `"sometimes"`, "guided, standard or auto"}},
		"capitalised":                    {"autonomy: Auto\n", "", []string{"autonomy", "guided, standard or auto"}},
		"a list":                         {"autonomy: [auto]\n", "", []string{"autonomy", "not a list"}},
		"guided and refinement decide (AC-3)": {"autonomy: guided\nrefinement:\n  questions: decide\n", "",
			[]string{"autonomy", "refinement.questions", "decide"}},
		"guided and questions decide": {"autonomy: guided\nquestions: decide\n", "", []string{"autonomy", "questions (\"decide\")"}},
		"auto and questions ask":      {"autonomy: auto\nquestions: ask\n", "", []string{"autonomy", "questions (\"ask\")"}},
		"auto and refinement ask":     {"autonomy: auto\nrefinement:\n  questions: ask\n", "", []string{"autonomy", "refinement.questions (\"ask\")"}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			cfg, err := Decode([]byte(base + tc.extra))
			if tc.wantErr != nil {
				if err == nil {
					t.Fatalf("Decode = %q, want an error", cfg.Autonomy)
				}
				for _, w := range tc.wantErr {
					if !strings.Contains(err.Error(), w) {
						t.Errorf("Decode error = %v, want it to name %q", err, w)
					}
				}
				return
			}
			if err != nil || cfg.Level() != tc.want {
				t.Fatalf("Decode = %q, %v; want %q", cfg.Level(), err, tc.want)
			}
		})
	}
}

// TestPolicyAt holds FR-8 of #430: guided asks and auto decides whatever the question keys say, and
// standard follows them.
func TestPolicyAt(t *testing.T) {
	decide := Config{Questions: QuestionsDecide, Refinement: RefinementSettings{Questions: QuestionsDecide}}
	refiner := Config{Questions: QuestionsAsk, Refinement: RefinementSettings{Questions: QuestionsDecide}}
	tests := map[string]struct {
		cfg   Config
		level Autonomy
		want  Policy
	}{
		"guided under decide (EC-10)": {decide, AutonomyGuided, Policy{}},
		"auto under ask":              {Config{}, AutonomyAuto, Policy{Decides: true, RefinerDecides: true}},
		"standard under decide":       {decide, AutonomyStandard, Policy{Decides: true, RefinerDecides: true}},
		"standard, refiner decides":   {refiner, AutonomyStandard, Policy{RefinerDecides: true}},
		"no level is standard":        {refiner, "", Policy{RefinerDecides: true}},
		"standard under ask":          {Config{}, AutonomyStandard, Policy{}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := tc.cfg.PolicyAt(tc.level); got != tc.want {
				t.Errorf("PolicyAt(%q) = %+v, want %+v", tc.level, got, tc.want)
			}
		})
	}
}

// TestThisRepositoryQuestions holds FR-8 of #473: this repository runs at autonomy: auto, so its
// refiner, architect and implementer decide, and it keeps refinement.questions: decide (A-2) so that a
// ticket set to --autonomy standard still has a deciding refiner (EC-3).
func TestThisRepositoryQuestions(t *testing.T) {
	cfg := thisRepository(t)
	if got := cfg.Level(); got != AutonomyAuto {
		t.Errorf("the level is %q in .ai-harness/project.yaml, want %q", got, AutonomyAuto)
	}
	if got, want := cfg.PolicyAt(cfg.Level()), (Policy{Decides: true, RefinerDecides: true}); got != want {
		t.Errorf("the policy at the level of .ai-harness/project.yaml is %+v, want %+v", got, want)
	}
	if !cfg.RefinerDecides() {
		t.Errorf("the refiner's questions setting is %q in .ai-harness/project.yaml, want decide", cfg.Refinement.Questions)
	}
}

// TestThisRepositoryWorkflows: new tickets of this repository follow the latest feature and bug
// versions.
func TestThisRepositoryWorkflows(t *testing.T) {
	cfg := thisRepository(t)
	want := map[string]int{"feature": LatestVersion, "bug": LatestVersion}
	if !maps.Equal(cfg.Enabled, want) {
		t.Errorf("the enabled workflows of .ai-harness/project.yaml are %v, want %v", cfg.Enabled, want)
	}
}

// thisRepository decodes this repository's .ai-harness/project.yaml.
func thisRepository(t *testing.T) Config {
	t.Helper()
	raw, err := os.ReadFile("../../.ai-harness/project.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// TestRefinementChallenge holds FR-1 to FR-3 of #334: refinement.challenge is off, risky or on, missing
// means off, and any other value, or a value that is not a scalar, fails with an error that names the
// key and the three values (AC-1 to AC-3, EC-8).
func TestRefinementChallenge(t *testing.T) {
	const base = "workflows:\n  default: feature\n  enabled:\n    feature: 1\n"
	const values = "must be off, risky or on"
	tests := map[string]struct {
		extra   string
		want    ChallengeMode
		wantErr string
	}{
		"not set: off":         {"", ChallengeOff, ""},
		"refinement only":      {"refinement:\n  questions: decide\n", ChallengeOff, ""},
		"empty value: off":     {"refinement:\n  challenge:\n", ChallengeOff, ""},
		"off":                  {"refinement:\n  challenge: off\n", ChallengeOff, ""},
		"risky":                {"refinement:\n  challenge: risky\n", ChallengeRisky, ""},
		"quoted risky":         {"refinement:\n  challenge: \"risky\"\n", ChallengeRisky, ""},
		"on":                   {"refinement:\n  challenge: on\n", ChallengeOn, ""},
		"quoted on":            {"refinement:\n  challenge: \"on\"\n", ChallengeOn, ""},
		"with questions":       {"refinement:\n  questions: ask\n  challenge: on\n", ChallengeOn, ""},
		"yes":                  {"refinement:\n  challenge: yes\n", "", `refinement.challenge: "yes" ` + values},
		"true":                 {"refinement:\n  challenge: true\n", "", `refinement.challenge: "true" ` + values},
		"empty string":         {"refinement:\n  challenge: \"\"\n", "", `refinement.challenge: "" ` + values},
		"capitalised":          {"refinement:\n  challenge: On\n", "", `refinement.challenge: "On" ` + values},
		"capitalised risky":    {"refinement:\n  challenge: Risky\n", "", `refinement.challenge: "Risky" ` + values},
		"a mapping":            {"refinement:\n  challenge: {mode: on}\n", "", "refinement.challenge " + values},
		"a list":               {"refinement:\n  challenge: [risky, on]\n", "", "refinement.challenge " + values},
		"misplaced at the top": {"challenge: on\n", "", "field challenge not found"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			cfg, err := Decode([]byte(base + tc.extra))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Decode error = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || cfg.Challenges() != tc.want {
				t.Fatalf("Decode = %q, %v; want %q", cfg.Challenges(), err, tc.want)
			}
		})
	}
}

// TestChallengesOfAZeroConfig: a Config built without Decode challenges no round.
func TestChallengesOfAZeroConfig(t *testing.T) {
	if got := (Config{}).Challenges(); got != ChallengeOff {
		t.Errorf("Challenges = %q, want %q", got, ChallengeOff)
	}
}

// TestThisRepositoryChallenges holds FR-31: the harness's own project.yaml turns the challenge on, for
// every round or for the risky ones (AC-46; #334 AC-27).
func TestThisRepositoryChallenges(t *testing.T) {
	if m := thisRepository(t).Challenges(); m != ChallengeOn && m != ChallengeRisky {
		t.Errorf("refinement.challenge is %q in .ai-harness/project.yaml, want on or risky", m)
	}
}

// A workflow follows the newest version of the catalog when it says latest or names no version; a
// number pins it.
func TestEnabledVersions(t *testing.T) {
	two := func(name string, versions ...int) []workflow.Workflow {
		var out []workflow.Workflow
		for _, v := range versions {
			out = append(out, workflow.Workflow{Name: name, Version: v, Board: "B", ClosedState: "done",
				States: []workflow.State{{ID: "todo", Label: "status/todo", Column: "Todo"}, {ID: "done", Label: "status/done", Column: "Done"}}})
		}
		return out
	}
	cat, err := workflow.NewCatalog(append(two("feature", 9, 10, 11), two("bug", 1, 2)...)...)
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]struct {
		enabled string
		want    map[string]int
		texts   string // VersionText of bug and feature
		wantErr string
	}{
		"latest":           {"{feature: latest, bug: latest}", map[string]int{"feature": 11, "bug": 2}, "latest latest", ""},
		"no version":       {"{feature: , bug: ~}", map[string]int{"feature": 11, "bug": 2}, "latest latest", ""},
		"one pinned":       {"{feature: 10, bug: latest}", map[string]int{"feature": 10, "bug": 2}, "latest 10", ""},
		"an alias":         {"{bug: &v 1, feature: latest, chore: *v}", nil, "", "chore@1 is not in the catalog"},
		"unknown number":   {"{feature: 12}", nil, "", "feature@12 is not in the catalog"},
		"unknown workflow": {"{feature: latest, chore: latest}", nil, "", `workflow "chore" is not in the catalog`},
		"zero":             {"{feature: 0}", nil, "", `workflows.enabled.feature: must be latest or a version number of 1 or more, not "0"`},
		"negative":         {"{feature: -1}", nil, "", "workflows.enabled.feature: must be latest"},
		"another word":     {"{feature: newest}", nil, "", `not "newest"`},
		"a list":           {"{feature: [1]}", nil, "", "not a list"},
		"none":             {"{}", nil, "", "at least one workflow"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			cfg, err := Decode([]byte("workflows: { default: feature, enabled: " + tc.enabled + " }\n"))
			if err == nil {
				cfg, err = cfg.Resolve(cat)
			}
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || !maps.Equal(cfg.Enabled, tc.want) {
				t.Fatalf("Enabled = %v, %v; want %v", cfg.Enabled, err, tc.want)
			}
			if got := cfg.VersionText("bug") + " " + cfg.VersionText("feature"); got != tc.texts {
				t.Errorf("VersionText = %q, want %q", got, tc.texts)
			}
		})
	}
}

func TestValidateRejects(t *testing.T) {
	tests := map[string]struct {
		cfg  Config
		want string
	}{
		"default not enabled": {Config{DefaultWorkflow: "bug", Enabled: map[string]int{"feature": 1}}, `"bug" is not enabled`},
		"unknown version":     {Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 2}}, "feature@2 is not in the catalog"},
		"nothing enabled":     {Config{DefaultWorkflow: "feature"}, "at least one workflow"},
		"unknown claude auth": {Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 1}, Claude: ClaudeSettings{Auth: "password"}}, `claude.auth: "password" must be oauth_token or api_key`},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if err := tc.cfg.Validate(catalog(t)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want error containing %q", err, tc.want)
			}
		})
	}
}

func TestDecodeRejectsUnknownFields(t *testing.T) {
	if _, err := Decode([]byte("workflow:\n  default: feature\n")); err == nil {
		t.Fatal("a typo in a field name must be rejected")
	}
}

func TestTicketBudget(t *testing.T) {
	base := "workflows: { default: feature, enabled: { feature: 1 } }\n"
	cfg, err := Decode([]byte(base))
	if err != nil || cfg.TicketBudgetUSD != nil {
		t.Fatalf("no limit set: %v, %v", cfg.TicketBudgetUSD, err)
	}
	cfg, err = Decode([]byte(base + "limits: { ticket_budget_usd: 0 }\n"))
	if err != nil || cfg.TicketBudgetUSD == nil || *cfg.TicketBudgetUSD != 0 {
		t.Fatalf("0 means no limit, and must be kept apart from unset: %v, %v", cfg.TicketBudgetUSD, err)
	}
	if _, err = Decode([]byte(base + "limits: { ticket_budget_usd: -1 }\n")); err == nil {
		t.Fatal("a negative budget must be rejected")
	}
}

func TestMaxTicketBudget(t *testing.T) {
	base := "workflows: { default: feature, enabled: { feature: 1 } }\n"
	tests := []struct {
		name, limits string
		want         *float64
		wantErr      string
	}{
		{"unset", "", nil, ""},
		{"a ceiling", "limits: { max_ticket_budget_usd: 30 }\n", ptr(30), ""},
		{"no ceiling", "limits: { max_ticket_budget_usd: 0 }\n", ptr(0), ""},
		{"a ceiling above the budget", "limits: { ticket_budget_usd: 5, max_ticket_budget_usd: 30 }\n", ptr(30), ""},
		{"a ceiling equal to the budget", "limits: { ticket_budget_usd: 5, max_ticket_budget_usd: 5 }\n", ptr(5), ""},
		{"negative", "limits: { max_ticket_budget_usd: -1 }\n", nil, "must be 0 (no ceiling) or more"},
		{"below the budget", "limits: { ticket_budget_usd: 10, max_ticket_budget_usd: 5 }\n", nil, "must be at least limits.ticket_budget_usd"},
		{"with no budget limit", "limits: { ticket_budget_usd: 0, max_ticket_budget_usd: 5 }\n", nil, "must be at least limits.ticket_budget_usd"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Decode([]byte(base + tt.limits))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			got := cfg.MaxTicketBudgetUSD
			if err != nil || (got == nil) != (tt.want == nil) || (got != nil && *got != *tt.want) {
				t.Fatalf("MaxTicketBudgetUSD = %v, %v; want %v", got, err, tt.want)
			}
		})
	}
}

func ptr(v float64) *float64 { return &v }

// TestReviewRounds holds FR-1 to FR-3 of #302: both round keys are optional whole numbers of 1 or
// more, checked apart from each other, and any other value fails with an error naming the key (AC-5).
func TestReviewRounds(t *testing.T) {
	base := "workflows: { default: feature, enabled: { feature: 1 } }\n"
	tests := []struct {
		name, limits string
		rounds, max  int // 0: unset
		wantErr      string
	}{
		{"unset", "", 0, 0, ""},
		{"empty values", "limits:\n  review_rounds:\n  max_review_rounds:\n", 0, 0, ""},
		{"a cap of 1", "limits: { review_rounds: 1 }\n", 1, 0, ""},
		{"a cap of 5", "limits: { review_rounds: 5 }\n", 5, 0, ""},
		{"a ceiling of 1", "limits: { max_review_rounds: 1 }\n", 0, 1, ""},
		{"a ceiling of 5", "limits: { max_review_rounds: 5 }\n", 0, 5, ""},
		{"a ceiling below the cap", "limits: { review_rounds: 5, max_review_rounds: 1 }\n", 5, 1, ""},
		{"with the budget keys", "limits: { ticket_budget_usd: 5, max_ticket_budget_usd: 30, review_rounds: 4, max_review_rounds: 2 }\n", 4, 2, ""},
	}
	for _, key := range []string{"review_rounds", "max_review_rounds"} {
		for _, bad := range []struct{ name, value, shown string }{
			{"0", "0", `, not "0"`},
			{"negative", "-1", `, not "-1"`},
			{"fractional", "2.5", `, not "2.5"`},
			{"a word", "three", `, not "three"`},
			{"a quoted number", `"3"`, `, not "3"`},
			{"a boolean", "true", `, not "true"`},
			{"too large", "99999999999999999999", `, not "99999999999999999999"`},
			{"a list", "[3]", ""},
			{"a mapping", "{n: 3}", ""},
		} {
			tests = append(tests, struct {
				name, limits string
				rounds, max  int
				wantErr      string
			}{
				name:    key + " " + bad.name,
				limits:  "limits: { " + key + ": " + bad.value + " }\n",
				wantErr: "limits." + key + ": must be a whole number of 1 or more" + bad.shown,
			})
		}
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Decode([]byte(base + tt.limits))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range []struct {
				key  string
				got  *int
				want int
			}{{"ReviewRounds", cfg.ReviewRounds, tt.rounds}, {"MaxReviewRounds", cfg.MaxReviewRounds, tt.max}} {
				if (c.got == nil) != (c.want == 0) || (c.got != nil && *c.got != c.want) {
					t.Errorf("%s = %v, want %d (0: unset)", c.key, c.got, c.want)
				}
			}
		})
	}
}

func TestClaudeAuth(t *testing.T) {
	const base = "workflows: { default: feature, enabled: { feature: 1 } }\n"
	tests := map[string]struct {
		yaml    string
		want    string
		invalid bool
	}{
		"absent":      {base, "", false},
		"oauth_token": {base + "claude:\n  auth: oauth_token\n", "oauth_token", false},
		"api_key":     {base + "claude:\n  auth: api_key\n", "api_key", false},
		"empty":       {base + "claude: {}\n", "", false},
		"unknown":     {base + "claude:\n  auth: bedrock\n", "bedrock", true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			cfg, err := Decode([]byte(tc.yaml))
			if err != nil {
				t.Fatalf("Decode: %v", err)
			}
			if cfg.Claude.Auth != tc.want {
				t.Errorf("Claude.Auth = %q, want %q", cfg.Claude.Auth, tc.want)
			}
			if err := cfg.Validate(catalog(t)); (err != nil) != tc.invalid {
				t.Errorf("Validate = %v, want an error: %t", err, tc.invalid)
			}
		})
	}
}

func TestDecodeRejectsUnknownClaudeFields(t *testing.T) {
	if _, err := Decode([]byte("workflows: { default: feature, enabled: { feature: 1 } }\nclaude:\n  secret: X\n")); err == nil {
		t.Fatal("an unknown field under claude must be rejected")
	}
}

func TestRunners(t *testing.T) {
	const base = "workflows: { default: feature, enabled: { feature: 1 } }\n"
	tests := map[string]struct {
		yaml          string
		agent, sync   Runner // after the defaults
		wantErr       string // in Decode or Validate
		wantErrDecode bool
	}{
		"absent": {yaml: base,
			agent: Runner{RunsOn: []string{"ubuntu-latest"}}, sync: Runner{RunsOn: []string{"ubuntu-latest"}}},
		"empty sections": {yaml: base + "runners: { agent: {}, sync: {} }\n",
			agent: Runner{RunsOn: []string{"ubuntu-latest"}}, sync: Runner{RunsOn: []string{"ubuntu-latest"}}},
		"one label": {yaml: base + "runners:\n  agent:\n    runs_on: my-runner\n",
			agent: Runner{RunsOn: []string{"my-runner"}}, sync: Runner{RunsOn: []string{"ubuntu-latest"}}},
		"a list of labels, a container and setup": {
			yaml:  base + "runners:\n  agent:\n    runs_on: [self-hosted, linux, x64]\n    container: golang:1.27-trixie\n    setup:\n      - go install x@v1\n      - make deps\n  sync:\n    runs_on: small\n    container: alpine:3\n",
			agent: Runner{RunsOn: []string{"self-hosted", "linux", "x64"}, Container: "golang:1.27-trixie", Setup: []string{"go install x@v1", "make deps"}},
			sync:  Runner{RunsOn: []string{"small"}, Container: "alpine:3"}},
		"an empty label":         {yaml: base + "runners:\n  agent:\n    runs_on: [linux, \"\"]\n", wantErr: "runners.agent.runs_on: a label is empty"},
		"an empty scalar label":  {yaml: base + "runners:\n  sync:\n    runs_on: \"\"\n", wantErr: "runners.sync.runs_on: a label is empty"},
		"an empty list":          {yaml: base + "runners:\n  agent:\n    runs_on: []\n", wantErr: "at least one label", wantErrDecode: true},
		"a map for the labels":   {yaml: base + "runners:\n  agent:\n    runs_on: {a: b}\n", wantErr: "a label or a list of labels", wantErrDecode: true},
		"setup under sync":       {yaml: base + "runners:\n  sync:\n    setup: [make]\n", wantErr: "runners.sync.setup: setup runs in the agent job only"},
		"an empty setup command": {yaml: base + "runners:\n  agent:\n    setup: [\" \"]\n", wantErr: "runners.agent.setup: a command is empty"},
		"a container with space": {yaml: base + "runners:\n  agent:\n    container: golang 1.27\n", wantErr: "runners.agent.container"},
		"an unknown key":         {yaml: base + "runners:\n  agent:\n    image: x\n", wantErr: "image", wantErrDecode: true},
		"an unknown job":         {yaml: base + "runners:\n  review: {}\n", wantErr: "review", wantErrDecode: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			cfg, err := Decode([]byte(tc.yaml))
			if tc.wantErrDecode {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Decode = %v, want an error containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Decode: %v", err)
			}
			err = cfg.Validate(catalog(t))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Validate = %v, want an error containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Validate: %v", err)
			}
			if got := cfg.AgentRunner(); !equalRunner(got, tc.agent) {
				t.Errorf("AgentRunner = %+v, want %+v", got, tc.agent)
			}
			if got := cfg.SyncRunner(); !equalRunner(got, tc.sync) {
				t.Errorf("SyncRunner = %+v, want %+v", got, tc.sync)
			}
		})
	}
}

func equalRunner(a, b Runner) bool {
	return slices.Equal(a.RunsOn, b.RunsOn) && a.Container == b.Container && a.Options == b.Options && slices.Equal(a.Setup, b.Setup)
}

func TestUpgrades(t *testing.T) {
	const base = "workflows: { default: feature, enabled: { feature: 1 } }\n"
	for extra, want := range map[string]struct{ off, auto bool }{
		"": {}, "upgrades:\n": {}, "upgrades: propose\n": {},
		"upgrades: auto\n": {auto: true},
		"upgrades: off\n":  {off: true}, "upgrades: \"off\"\n": {off: true},
	} {
		if cfg, err := Decode([]byte(base + extra)); err != nil || cfg.UpgradesOff != want.off || cfg.UpgradesAuto != want.auto {
			t.Errorf("%q: off %t, auto %t, %v; want %+v", extra, cfg.UpgradesOff, cfg.UpgradesAuto, err, want)
		}
	}
	for _, extra := range []string{"upgrades: on\n", "upgrades: false\n", "upgrades: v0.16.0\n", "upgrades: [off]\n"} {
		if _, err := Decode([]byte(base + extra)); err == nil || !strings.Contains(err.Error(), "upgrades: must be propose, auto or off") {
			t.Errorf("%q: err = %v", extra, err)
		}
	}
}

func TestUpgradesMinAge(t *testing.T) {
	const base = "workflows: { default: feature, enabled: { feature: 1 } }\n"
	for extra, want := range map[string]time.Duration{
		"": 0, "upgrades_min_age:\n": 0, "upgrades_min_age: 0\n": 0, "upgrades_min_age: 0h\n": 0,
		"upgrades_min_age: 6h\n":                  6 * time.Hour,
		"upgrades: auto\nupgrades_min_age: 90m\n": 90 * time.Minute,
	} {
		if cfg, err := Decode([]byte(base + extra)); err != nil || cfg.UpgradesMinAge != want {
			t.Errorf("%q: %s, %v; want %s", extra, cfg.UpgradesMinAge, err, want)
		}
	}
	for _, v := range []string{"-6h", "6", "1d", "soon", "\"\"", "[6h]", "{hours: 6}"} {
		if _, err := Decode([]byte(base + "upgrades_min_age: " + v + "\n")); err == nil || !strings.Contains(err.Error(), "upgrades_min_age: must be a duration of 0 or more, such as 6h") {
			t.Errorf("%s: err = %v", v, err)
		}
	}
}

func TestAgentContainerOptions(t *testing.T) {
	const base = "workflows: { default: feature, enabled: { feature: 1 } }\nrunners:\n"
	for name, tc := range map[string]struct{ runners, want, wantErr string }{
		"set":          {"  agent: {container: a, options: --privileged}\n", "--privileged", ""},
		"empty":        {"  agent: {container: a, options: \"\"}\n", "", ""},
		"no container": {"  agent: {options: --privileged}\n", "", "runners.agent.container, which is not set"},
		"two lines":    {"  agent: {container: a, options: \"--a\\n--b\"}\n", "", "must be one line"},
		"sync":         {"  sync: {container: a, options: --privileged}\n", "", "runners.sync.options: only the agent job"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := Decode([]byte(base + tc.runners))
			if err != nil {
				t.Fatal(err)
			}
			err = cfg.Runners.Validate()
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("err = %v, want %q", err, tc.wantErr)
			}
			if tc.wantErr == "" && cfg.Runners.Agent.Options != tc.want {
				t.Errorf("options = %q, want %q", cfg.Runners.Agent.Options, tc.want)
			}
		})
	}
}
