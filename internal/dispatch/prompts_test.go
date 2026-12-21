package dispatch

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

const (
	// sandboxNote opens the note every agent with Bash carries (#445, FR-8).
	sandboxNote = "Bash runs in a sandbox"
	// editGuidance opens the implementer's and the reproducer's guidance on editing files (#445, FR-13).
	editGuidance = "Edit and create files with the Edit and Write tools"
)

// oldBashRules are phrases of the per-command rules #445 removed: none may be left in a prompt (FR-7,
// FR-13).
var oldBashRules = []string{
	"Only the commands in your allow list",
	"one command per",
	"those are refused",
	"is refused. A refused command",
}

// TestPromptsOfTheAgentsWithBash resolves each agent with Bash from the shipped harness, on the paths
// the engine uses, and checks its system prompt: the sandbox note, none of the old rules, and, for the
// agents that edit, the Edit and Write guidance (#445, AC-12, AC-13).
func TestPromptsOfTheAgentsWithBash(t *testing.T) {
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
		edits   bool
	}{
		"implementer":                     {hook("implementer", ""), true},
		"implementer, ask-first override": {hook("implementer", askFirstPrompt), true},
		"reproducer":                      {hook("reproducer", ""), true},
		"reviewer":                        {hook("reviewer", ""), false},
		"refiner":                         {hook("refiner", ""), false},
		"architect":                       {hook("architect", ""), false},
		"challenger":                      {named(challengerAgent), false},
		"assistant":                       {named("assistant"), false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			a, err := tc.resolve()
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(a.Prompt, sandboxNote) {
				t.Errorf("the %s's prompt lacks the sandbox note %q", a.Name, sandboxNote)
			}
			for _, old := range oldBashRules {
				if strings.Contains(a.Prompt, old) {
					t.Errorf("the %s's prompt still holds %q", a.Name, old)
				}
			}
			if got := strings.Contains(a.Prompt, editGuidance); got != tc.edits {
				t.Errorf("the %s's prompt holds the Edit and Write guidance: %t, want %t", a.Name, got, tc.edits)
			}
		})
	}
}

// TestNoPromptHoldsTheOldBashRules: prompts/bash.md is gone, and no file under harness/prompts holds
// one of the removed rules (#445, FR-7, AC-12).
func TestNoPromptHoldsTheOldBashRules(t *testing.T) {
	harness := os.DirFS("../../harness")
	if _, err := fs.Stat(harness, "prompts/bash.md"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("prompts/bash.md: err = %v, want it gone", err)
	}
	files, err := fs.Glob(harness, "prompts/*.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		raw, err := fs.ReadFile(harness, f)
		if err != nil {
			t.Fatal(err)
		}
		for _, old := range oldBashRules {
			if strings.Contains(string(raw), old) {
				t.Errorf("%s still holds %q", f, old)
			}
		}
	}
}
