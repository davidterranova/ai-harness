package agent

import (
	"os"
	"strings"
	"testing"
)

// limitsLine is the one sentence each agent's prompt holds on what happens at each of its limits
// (FR-11, A-5 to A-7): the engine's task gives the values in its "Limits of this run" section.
const limitsLine = `- The task's "Limits of this run" section gives your turn limit and your time. At the turn limit, the engine may resume your session once with half the turns, and a second stop fails the run. At the timeout or the job deadline, the run stops and fails, and nothing of its work is pushed or posted apart from the failure.`

// TestEveryPromptStatesWhatHappensAtItsLimits holds AC-16: each of the seven shipped agents' prompts
// holds the limits line once, under "How your tools work:" or, for the assistant, under "Limits:"
// (A-6), and the refiner's after shared:end, so the refine-ticket skill does not get it.
func TestEveryPromptStatesWhatHappensAtItsLimits(t *testing.T) {
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		agent, section string
	}{
		{"refiner", "How your tools work:"},
		{"challenger", "How your tools work:"},
		{"architect", "How your tools work:"},
		{"implementer", "How your tools work:"},
		{"reviewer", "How your tools work:"},
		{"reproducer", "How your tools work:"},
		{"assistant", "Limits:"},
	}
	for _, tt := range tests {
		t.Run(tt.agent, func(t *testing.T) {
			a, err := cfg.Agent(tt.agent)
			if err != nil {
				t.Fatal(err)
			}
			if n := strings.Count(a.Prompt, limitsLine); n != 1 {
				t.Fatalf("the prompt holds the limits line %d times, want 1", n)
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
