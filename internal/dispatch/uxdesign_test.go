package dispatch

import (
	"context"
	"os"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// designerReply is a designer's report whose interface design holds marker.
func designerReply(marker string) agent.Result {
	return reply("SUMMARY: the export button\n\nINTERFACE:\n## Interface design\nA button ("+marker+").\n\n### Screens\nThe list.\n\n### States\nEmpty: disabled.\n\n### Phone width and accessibility\nFull width.\n\n### Decisions\n- **UX-1** (decided) A button above the list.\n\n### Open questions\nNone.", 0.5)
}

// uxSetup is ticket #5 on the published feature@12, in Refinement.
func uxSetup(t *testing.T, runner agent.Runner, autonomy project.Autonomy) (*forge.Memory, *Service) {
	t.Helper()
	cat, err := workflow.LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	mem, svc := verdictSetup(t, runner, 9, originalRequest)
	cfg, err := agent.Load(fsys(map[string]string{
		"agents/refiner.yaml":       "name: refiner\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, refine: true }\n",
		"agents/designer.yaml":      "name: designer\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, ux: true }\n",
		"agents/architect.yaml":     "name: architect\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, design: true }\n",
		"prompts/refiner-decide.md": "decide", "prompts/questions.md": "ask", "prompts/architect-decide.md": "decide",
	}))
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents, svc.Dir = cfg, t.TempDir()
	svc.States.Catalog = cat
	svc.States.Project.Autonomy = autonomy
	ctx := context.Background()
	for _, name := range []string{"status/ux", "status/in-progress", "workflow/feature@12"} {
		if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	if err := mem.AddIssueLabels(ctx, 5, []string{"workflow/feature@12"}); err != nil {
		t.Fatal(err)
	}
	return mem, svc
}

func TestUXStateRound(t *testing.T) {
	const required = "required — a new screen"
	for _, autonomy := range []project.Autonomy{project.AutonomyStandard, project.AutonomyAuto} {
		t.Run(string(autonomy), func(t *testing.T) {
			ctx := context.Background()
			runner := &roleRunner{replies: map[string][]agent.Result{
				"refiner":  {uxReportOf(required), uxReportOf(required)},
				"designer": {designerReply("first"), designerReply("second")},
			}}
			mem, svc := uxSetup(t, runner, autonomy)
			status := func() string {
				is, err := mem.GetIssue(ctx, 5)
				if err != nil {
					t.Fatal(err)
				}
				for _, l := range is.Labels {
					if strings.HasPrefix(l, "status/") {
						return l
					}
				}
				return ""
			}
			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("refinement: RunState = %t, %v", ran, err)
			}
			if autonomy == project.AutonomyStandard {
				if got := status(); got != "status/refinement" {
					t.Fatalf("after the refinement: %s", got)
				}
				reply := command(t, mem, svc, "/ai approve")
				if !strings.Contains(reply, "the interface needs designing") {
					t.Fatalf("approval reply:\n%s", reply)
				}
			}
			if got := status(); got != "status/ux" {
				t.Fatalf("the ticket is in %s, want status/ux:\n%s", got, lastComment(mem, 5))
			}
			if runner.count("designer") == 0 {
				if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
					t.Fatalf("design: RunState = %t, %v", ran, err)
				}
			}
			b := body(t, mem, 5)
			if !strings.Contains(b, "A button (first).") {
				t.Fatalf("the description lacks the interface design:\n%s", b)
			}
			// On feature@12 the engine never accepts an interface, whatever the involvement level.
			if got := status(); got != "status/ux" {
				t.Fatalf("after the designer's round: %s", got)
			}
			reply := command(t, mem, svc, "/ai approve")
			want := "status/todo"
			if autonomy == project.AutonomyAuto {
				want = "status/in-progress" // accepted by a person, then started by the engine or left in Todo
				if status() == "status/todo" {
					want = "status/todo"
				}
			}
			if got := status(); got != want {
				t.Errorf("after the approval: %s, want %s:\n%s", got, want, reply)
			}
		})
	}
}

// A later refinement keeps the agreed interface, and the architect is given it.
func TestInterfaceDesignIsKept(t *testing.T) {
	block := uxBegin + "\n## Interface design\nkept\n" + uxEnd
	body := insertUX(verdictTicketBody(requiredLine, authorRefiner, true), block)
	start, _, ok := findUX(body)
	design, _, hasDesign := findDesign(body)
	split, _, hasSplit := findSplit(body)
	if !ok || !hasDesign || !hasSplit || start > design || start > split {
		t.Fatalf("ux %t at %d, design %t at %d, split %t at %d", ok, start, hasDesign, design, hasSplit, split)
	}
	if strings.Contains(refinedTicket(body), "kept") || uxSection(body) == nil {
		t.Errorf("the refined ticket must leave the block out and the architect's task hold it:\n%s", refinedTicket(body))
	}
	if uxNeeded(body) {
		t.Error("a ticket with an interface design needs none")
	}
}

// `/ai ux` sends a ticket to the designer whatever its verdict.
func TestUXCommand(t *testing.T) {
	ctx := context.Background()
	runner := &roleRunner{replies: map[string][]agent.Result{"refiner": {uxReportOf("none — no screen")}, "designer": {designerReply("asked")}}}
	mem, svc := uxSetup(t, runner, project.AutonomyStandard)
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("refinement: RunState = %t, %v", ran, err)
	}
	command(t, mem, svc, "/ai ux")
	is, err := mem.GetIssue(ctx, 5)
	if err != nil || !is.HasLabel("status/ux") {
		t.Fatalf("after /ai ux: %v %v\n%s", is.Labels, err, lastComment(mem, 5))
	}
}
