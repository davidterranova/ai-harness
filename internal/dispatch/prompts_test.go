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

// TestThePromptsOnOptInSuites reads the reviewer's and the implementer's prompts: each tells the
// agent to write no PROBLEM: line for an opt-in suite it cannot run, and the reviewer's asks for one
// note comment that names the suites of its task (#530, AC-25, FR-12).
func TestThePromptsOnOptInSuites(t *testing.T) {
	const noProblem = "An opt-in test suite you cannot run (a suite the repository runs by hand, such as `make test-claude-it`) is not a problem of the harness: write no `PROBLEM:` line for it."
	tests := map[string][]string{
		"prompts/reviewer.md":    {noProblem, `When your task has a section "Opt-in test suites", name every suite it lists, with its command, in one ` + "`note`" + ` comment, which never blocks.`},
		"prompts/implementer.md": {noProblem},
	}
	harness := os.DirFS("../../harness")
	for file, want := range tests {
		t.Run(file, func(t *testing.T) {
			raw, err := fs.ReadFile(harness, file)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range want {
				if !strings.Contains(string(raw), w) {
					t.Errorf("%s lacks %q", file, w)
				}
			}
			for _, line := range strings.Split(string(raw), "\n") {
				if strings.Contains(line, "PROBLEM:") && strings.Contains(strings.ToLower(line), "opt-in") && !strings.Contains(line, "no `PROBLEM:` line") {
					t.Errorf("%s asks for a PROBLEM: line about an opt-in suite: %q", file, line)
				}
			}
		})
	}
}

// legendMarks are the five marks every TLDR line starts with (#609, FR-1).
var legendMarks = []string{"✅", "❓", "👉", "⚠️", "❌"}

// legendRules are the phrases of the rules on where a mark goes, on the ticket's language and on a line
// that fits several marks (#609, FR-2 to FR-5).
var legendRules = []string{
	"exactly one mark",
	"right after `- `",
	"right after `TLDR: `",
	"whatever the ticket's language",
	"in the ticket's language",
	"❌, ❓, 👉, ⚠️, ✅",
	"only states a fact or a result takes ✅",
}

// missingFromLegend lists what a prompt that asks for a `TLDR:` block lacks of the legend and its rules.
func missingFromLegend(prompt string) []string {
	var out []string
	for _, w := range append(append([]string{}, legendMarks...), legendRules...) {
		if !strings.Contains(prompt, w) {
			out = append(out, w)
		}
	}
	return out
}

// TestTLDRPromptsHoldTheLegend reads each prompt that asks for a `TLDR:` block from the shipped harness
// and checks that it holds the five marks and the rules (#609, AC-1, AC-3, AC-4, AC-5, NFR-3).
func TestTLDRPromptsHoldTheLegend(t *testing.T) {
	harness := os.DirFS("../../harness")
	for _, file := range []string{"refiner", "architect", "implementer", "reviewer", "reproducer"} {
		t.Run(file, func(t *testing.T) {
			raw, err := fs.ReadFile(harness, "prompts/"+file+".md")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), "`TLDR:`") {
				t.Fatalf("prompts/%s.md asks for no TLDR block", file)
			}
			if missing := missingFromLegend(string(raw)); len(missing) > 0 {
				t.Errorf("prompts/%s.md lacks %q", file, missing)
			}
		})
	}
}

// TestMissingFromLegendNamesTheMark checks the test's measure: a prompt with one mark removed lacks it
// (#609, AC-2).
func TestMissingFromLegendNamesTheMark(t *testing.T) {
	raw, err := fs.ReadFile(os.DirFS("../../harness"), "prompts/implementer.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, mark := range legendMarks {
		stripped := strings.ReplaceAll(string(raw), mark, "")
		if missing := missingFromLegend(stripped); len(missing) == 0 || missing[0] != mark {
			t.Errorf("without %q the prompt lacks %q", mark, missing)
		}
	}
}
