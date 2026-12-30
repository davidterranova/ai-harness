package agent

import (
	"os"
	"strings"
	"testing"
)

// limitsLine is the one sentence each agent's prompt holds on what happens at each of its limits
// (FR-11, A-5 to A-7), up to what becomes of its work: the engine's task gives the values in its "Limits
// of this run" section.
const limitsLine = `- The task's "Limits of this run" section gives your turn limit and your time. At the turn limit, the engine may resume your session once with half the turns, and a second stop fails the run. At the timeout or the job deadline, the run stops and fails`

// How the limits line ends: the engine keeps the unfinished work of the agents that deliver (#724).
const (
	limitsLost     = ", and nothing of its work is pushed or posted apart from the failure."
	limitsDraft    = "; the engine then pushes your changed files as unfinished work, in a draft pull request, and a later run continues from them."
	limitsOnBranch = "; the engine then pushes your changed files to the ticket's branch as unfinished work, and a later run continues from them."
)

// TestEveryPromptStatesWhatHappensAtItsLimits holds AC-16: each of the seven shipped agents' prompts
// holds the limits line once, under "How your tools work:" or, for the assistant, under "Limits:"
// (A-6), and the refiner's after shared:end, so the refine-ticket skill does not get it.
func TestEveryPromptStatesWhatHappensAtItsLimits(t *testing.T) {
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		agent, section, work string
	}{
		{"refiner", "How your tools work:", limitsLost},
		{"challenger", "How your tools work:", limitsLost},
		{"architect", "How your tools work:", limitsLost},
		{"implementer", "How your tools work:", limitsDraft},
		{"reviewer", "How your tools work:", limitsLost},
		{"reproducer", "How your tools work:", limitsOnBranch},
		{"assistant", "Limits:", limitsLost},
	}
	for _, tt := range tests {
		t.Run(tt.agent, func(t *testing.T) {
			a, err := cfg.Agent(tt.agent)
			if err != nil {
				t.Fatal(err)
			}
			if n := strings.Count(a.Prompt, limitsLine); n != 1 || !strings.Contains(a.Prompt, limitsLine+tt.work+"\n") {
				t.Fatalf("the prompt holds the limits line %d times, want 1, ending with %q", n, tt.work)
			}
			line := strings.Index(a.Prompt, limitsLine)
			heading := strings.LastIndex(a.Prompt[:line], "\n\n")
			if !strings.HasSuffix(a.Prompt[:heading], tt.section) {
				t.Errorf("the limits line is not in the %q list", tt.section)
			}
			if end := strings.Index(a.Prompt, "<!-- shared:end -->"); end > line {
				t.Error("the limits line comes before shared:end, so the refine-ticket skill would get it")
			}
		})
	}
}

// problemLine is the one sentence each agent's prompt holds on problem lines (FR-13).
const problemLine = "- If the harness gets in your way, add a line `PROBLEM: <one line>` to your reply: a tool you needed and do not have, a command you needed that the harness refused, context missing from your task, or a premise of the task that is false. Do not report the ticket's own difficulties. A problem line never replaces your report or a question; write at most five."

// TestEveryPromptExplainsProblemLines holds AC-18: each of the seven prompts holds the problem line
// once, in its "Limits:" list, and the refiner's after shared:end, so the refine-ticket skill, which has
// no engine to take the lines out, does not get it (A-1).
func TestEveryPromptExplainsProblemLines(t *testing.T) {
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"refiner", "challenger", "architect", "implementer", "reviewer", "reproducer", "assistant"} {
		t.Run(name, func(t *testing.T) {
			a, err := cfg.Agent(name)
			if err != nil {
				t.Fatal(err)
			}
			if n := strings.Count(a.Prompt, problemLine); n != 1 {
				t.Fatalf("the prompt holds the problem line %d times, want 1", n)
			}
			line := strings.Index(a.Prompt, problemLine)
			heading := strings.LastIndex(a.Prompt[:line], "\n\n")
			if !strings.HasSuffix(a.Prompt[:heading], "Limits:") {
				t.Error(`the problem line is not in the "Limits:" list`)
			}
			if end := strings.Index(a.Prompt, "<!-- shared:end -->"); end > line {
				t.Error("the problem line comes before shared:end, so the refine-ticket skill would get it")
			}
		})
	}
}
