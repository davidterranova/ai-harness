package dispatch

import (
	"context"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// uxReportOf is a refiner's report that needs no design and gives the UX verdict ux.
func uxReportOf(ux string) agent.Result {
	line := ""
	if ux != "" {
		line = "UX: " + ux + "\n"
	}
	return reply("SUMMARY: refined\nDESIGN: not needed — one package\nSIZE: small — one file\n"+line+"TICKET:\n"+ticket("v1"), 0.5)
}

func TestUXCritiqueRound(t *testing.T) {
	const (
		points = "- **List view**: nothing says what an empty board shows."
		light  = "light — one more column"
	)
	tests := []struct {
		name      string
		off       bool
		refiner   []agent.Result
		critic    []agent.Result
		critiques int
		report    []string
		absent    []string
	}{
		{name: "off: no verdict asked, no critic", off: true, refiner: []agent.Result{uxReportOf("required — a new screen")}, absent: []string{"**UX"}},
		{name: "none: no critic", refiner: []agent.Result{uxReportOf("none — no screen changes")}, report: []string{"**UX:** none."}, absent: []string{"UX critique"}},
		{
			name: "light: the points are in the report, with the critic's footer", refiner: []agent.Result{uxReportOf(light)},
			critic: []agent.Result{reply("I read the code.\n\nCRITIQUE:\n"+points, 0.25)}, critiques: 1,
			report: []string{"**UX:** light. one more column", "**UX critique** (nothing is applied", points, "<sub>refiner", "<sub>ux-critic"},
		},
		{
			name: "required with no UX state: the critic reads it", refiner: []agent.Result{uxReportOf("required — a new screen")},
			critic: []agent.Result{reply("CRITIQUE: none", 0.25)}, critiques: 1, report: []string{"**UX critique:** nothing to change."},
		},
		{
			name: "no usable report: the refinement stands", refiner: []agent.Result{uxReportOf(light)},
			critic: []agent.Result{garbage, garbage}, critiques: 2, report: []string{"refined this ticket", "**UX critique:** it did not run", "<sub>ux-critic"},
		},
		{
			name: "a report with no UX line is asked for again", refiner: []agent.Result{uxReportOf(""), uxReportOf("none — no screen")},
			report: []string{"**UX:** none."},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &roleRunner{replies: map[string][]agent.Result{"refiner": tt.refiner, uxCriticAgent: tt.critic}}
			mem, svc := verdictSetup(t, runner, 9, originalRequest)
			cfg, err := agent.Load(fsys(map[string]string{
				"agents/refiner.yaml":   "name: refiner\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, refine: true }\n",
				"agents/ux-critic.yaml": "name: ux-critic\nprompt: p.md\ntools: { allow: [Read] }\n",
			}))
			if err != nil {
				t.Fatal(err)
			}
			svc.Agents = cfg
			svc.Dir = t.TempDir()
			svc.States.Project.Refinement.UX = !tt.off
			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if n := runner.count(uxCriticAgent); n != tt.critiques {
				t.Errorf("the ux-critic ran %d times, want %d", n, tt.critiques)
			}
			report := lastComment(mem, 5)
			for _, want := range tt.report {
				if !strings.Contains(report, want) {
					t.Errorf("the report lacks %q:\n%s", want, report)
				}
			}
			for _, not := range tt.absent {
				if strings.Contains(report, not) {
					t.Errorf("the report holds %q:\n%s", not, report)
				}
			}
			// The verdict block holds the UX line, and the design verdict is still read from it.
			b := body(t, mem, 5)
			if held := strings.Contains(b, "**UX:**"); held == tt.off {
				t.Errorf("the description holds a UX line: %t\n%s", held, b)
			}
			if v, ok := currentVerdict(rawBody(t, mem, 5)); !ok || !v.notNeeded() {
				t.Errorf("design verdict = %+v, %t", v, ok)
			}
		})
	}
}
