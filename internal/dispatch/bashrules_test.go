package dispatch

import (
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// bashRuleSentence opens the rule on compound Bash commands in prompts/bash.md.
const bashRuleSentence = "Run one command per Bash call."

// TestBashRuleIsInOnePromptFile: the rule exists in one file under harness/prompts, prompts/bash.md
// (#388, NFR-4, AC-4).
func TestBashRuleIsInOnePromptFile(t *testing.T) {
	harness := os.DirFS("../../harness")
	files, err := fs.Glob(harness, "prompts/*.md")
	if err != nil {
		t.Fatal(err)
	}
	var holders []string
	for _, f := range files {
		raw, err := fs.ReadFile(harness, f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), bashRuleSentence) {
			holders = append(holders, f)
		}
	}
	if len(holders) != 1 || holders[0] != bashPrompt {
		t.Errorf("the rule is in %v, want only %s", holders, bashPrompt)
	}
}

// TestBashRuleReachesTheSixAgentsOnce resolves the agents of the real harness on each path, and counts
// the rule in their system prompts: once for the six, never for the assistant (#388, FR-9, EC-5, AC-5).
func TestBashRuleReachesTheSixAgentsOnce(t *testing.T) {
	agents, err := agent.Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{Agents: agents}
	hook := func(name, prompt string) func() (agent.Agent, error) {
		return func() (agent.Agent, error) {
			return questionRules(agents, &workflow.Hook{Agent: name, Prompt: prompt}, project.Policy{})
		}
	}
	named := func(name string) func() (agent.Agent, error) {
		return func() (agent.Agent, error) { return svc.agentNamed(name, "", "") }
	}
	tests := map[string]struct {
		resolve func() (agent.Agent, error)
		want    int
	}{
		"refiner":                          {hook("refiner", ""), 1},
		"architect":                        {hook("architect", ""), 1},
		"implementer, ask-first override":  {hook("implementer", askFirstPrompt), 1},
		"implementer, fix override":        {hook("implementer", "prompts/fix.md"), 1},
		"reproducer":                       {hook("reproducer", ""), 1},
		"reviewer":                         {hook("reviewer", ""), 1},
		"challenger, through agentNamed":   {named(challengerAgent), 1},
		"assistant never carried the rule": {named("assistant"), 0},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			a, err := tc.resolve()
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(a.Prompt, bashRuleSentence); got != tc.want {
				t.Errorf("the %s's system prompt holds the rule %d times, want %d", a.Name, got, tc.want)
			}
		})
	}
}

// TestMissingBashPromptNamesTheFile: without prompts/bash.md, resolving one of the six fails with an
// error that names the file, on either path; the assistant still resolves (#388, EC-6, AC-6).
func TestMissingBashPromptNamesTheFile(t *testing.T) {
	files := fstest.MapFS{
		"claude.yaml":            {Data: []byte("auth: { mode: oauth_token }\nmodels: { default: claude-sonnet-5-5 }\ndefaults: { model: default, max_turns: 5, timeout: 1m }\n")},
		"p.md":                   {Data: []byte("prompt")},
		"agents/reviewer.yaml":   {Data: []byte("name: reviewer\nprompt: p.md\ntools: { allow: [Read] }\ncan: { review: true }\n")},
		"agents/challenger.yaml": {Data: []byte("name: challenger\nprompt: p.md\ntools: { allow: [Read] }\n")},
		"agents/assistant.yaml":  {Data: []byte("name: assistant\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true }\n")},
	}
	agents, err := agent.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{Agents: agents}
	tests := map[string]struct {
		resolve func() (agent.Agent, error)
		fails   bool
	}{
		"the reviewer, through a hook": {func() (agent.Agent, error) {
			return questionRules(agents, &workflow.Hook{Agent: "reviewer"}, project.Policy{})
		}, true},
		"the challenger, through agentNamed": {func() (agent.Agent, error) { return svc.agentNamed(challengerAgent, "", "") }, true},
		"the assistant":                      {func() (agent.Agent, error) { return svc.agentNamed("assistant", "", "") }, false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := tc.resolve()
			if !tc.fails {
				if err != nil {
					t.Fatalf("the assistant does not need %s: %v", bashPrompt, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), bashPrompt) {
				t.Fatalf("err = %v, want one that names %s", err, bashPrompt)
			}
		})
	}
}
