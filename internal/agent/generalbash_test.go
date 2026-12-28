package agent

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// #445, AC-5, AC-6, FR-3, FR-4, FR-5, FR-15: every shipped agent's resolved rules, the scout's
// included, refuse the engine's denials, and no definition names a Go tool.
func TestShippedAgentsHaveGeneralBashAndTheEngineDenials(t *testing.T) {
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Bash(git push:*)", "Bash(git commit:*)", "Bash(curl:*)", "Bash(wget:*)", "WebFetch", "WebSearch", "ScheduleWakeup", "CronCreate"}
	for _, name := range []string{"implementer", "reproducer", "reviewer", "refiner", "architect", "challenger", "ux-critic", "designer", "assistant", "retro"} {
		t.Run(name, func(t *testing.T) {
			a, err := cfg.Agent(name)
			if err != nil {
				t.Fatal(err)
			}
			for _, rule := range a.Allow {
				if strings.HasPrefix(rule, "Bash(") {
					t.Errorf("allow rule %q: no per-command Bash rule", rule)
				}
			}
			if name != "retro" && !slices.Contains(a.Allow, GeneralBash) {
				t.Errorf("allow %v has no general Bash", a.Allow)
			}
			denied := flagValues(Args(Request{Agent: a}, InputFiles{}), "--disallowedTools")
			for _, w := range want {
				if !slices.Contains(denied, w) {
					t.Errorf("the run is not refused %q", w)
				}
			}
			if a.Delegate {
				scout := subagents(t, Request{Agent: a, Task: "t", Delegation: cfg.Plan(a, false)})[SubagentScout]
				// A bare name in the scout's definition, a pattern rule on the session's (#468).
				for _, w := range want {
					where := scout.DisallowedTools
					if strings.Contains(w, "(") {
						where = denied
					}
					if !slices.Contains(where, w) {
						t.Errorf("the scout is not refused %q", w)
					}
				}
				if slices.Contains(scout.Tools, GeneralBash) && len(scout.Hooks["PreToolUse"]) == 0 {
					t.Error("the scout has general Bash without the scout guard")
				}
			}
		})
	}
}
