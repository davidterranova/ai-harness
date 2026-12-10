package dispatch

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/tracker"
)

var twoParts = refinement{
	Ticket:     ticket("parent"),
	Subtickets: []subticket{{Title: "Export open cards", Body: ticket("part 1")}, {Title: "Schedule the export", Body: ticket("part 2")}},
}

func TestApproveInArchitecture(t *testing.T) {
	design := designDoc("agreed", twoOptions, oneDecision, uncovered) // options still open: approving goes on
	tests := []struct {
		name      string
		rf        refinement
		wantState string
		wantParts int
		wantLink  bool
	}{
		{name: "no split moves on to Todo, with options still open", rf: refinement{Ticket: ticket("v1")}, wantState: "status/todo"},
		{name: "a split creates the parts and keeps the parent open in Split", rf: twoParts, wantState: "status/split", wantParts: 2, wantLink: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc := designSetup(t, &scriptRunner{}, "status/architecture")
			withDesignBlock(t, mem, tt.rf, design)
			addLabel(t, mem, 5, "ai/needs-input")

			reply := command(t, mem, svc, "/ai approve")

			is, _ := mem.GetIssue(ctx, 5)
			if !is.Open || !is.HasLabel(tt.wantState) || is.HasLabel("status/architecture") || is.HasLabel("ai/needs-input") {
				t.Fatalf("open %t, labels %v, want %s", is.Open, is.Labels, tt.wantState)
			}
			got := parts(t, mem)
			if len(got) != tt.wantParts {
				t.Fatalf("parts = %v", got)
			}
			for title, p := range got {
				if !p.Open || !p.HasLabel("workflow/feature@6") || !p.HasLabel("status/todo") {
					t.Errorf("part %q: open %t, labels %v", title, p.Open, p.Labels)
				}
				if !strings.HasPrefix(p.Body, "Split from #5.\n\n## Summary") || !strings.Contains(p.Body, "\n\nTechnical design: #5\n\n"+fmt.Sprintf(splitFromMarker, 5)) {
					t.Errorf("part %q links to the design after its text:\n%s", title, p.Body)
				}
				if strings.Contains(p.Body, designBegin) || strings.Contains(p.Body, "### Agreed decisions") || strings.Contains(p.Body, "**TD-1**") {
					t.Errorf("part %q holds the design block:\n%s", title, p.Body)
				}
			}
			if tt.wantParts == 0 {
				if !strings.Contains(reply, "moves to **Todo**") {
					t.Errorf("reply = %q", reply)
				}
				return
			}
			for _, want := range []string{"split into 2 tickets, each in **Todo**", "stays open in **Split** until its parts are done"} {
				if !strings.Contains(reply, want) {
					t.Errorf("reply misses %q:\n%s", want, reply)
				}
			}
			if strings.Contains(reply, "closed") {
				t.Errorf("the ticket is not closed:\n%s", reply)
			}
		})
	}
}

func TestApproveInArchitectureNeedsADesign(t *testing.T) {
	ctx := context.Background()
	mem, svc := designSetup(t, &scriptRunner{}, "status/architecture")
	if err := mem.EditIssueBody(ctx, 5, refinedBody(twoParts, originalRequest)); err != nil {
		t.Fatal(err)
	}

	reply := command(t, mem, svc, "/ai approve")

	is, _ := mem.GetIssue(ctx, 5)
	if !strings.Contains(reply, "no design yet") || !is.HasLabel("status/architecture") || !is.Open || len(parts(t, mem)) != 0 {
		t.Fatalf("the ticket stays and nothing is created: %q, labels %v, parts %v", reply, is.Labels, parts(t, mem))
	}
}

func TestApproveInRefinementOnTheDesignWorkflow(t *testing.T) {
	design := designDoc("kept", twoOptions, noDecisions, uncovered)
	tests := []struct {
		name      string
		rf        refinement
		wantState string
		wantParts int
	}{
		{name: "no split goes to Todo, not to Architecture", rf: refinement{Ticket: ticket("v1")}, wantState: "status/todo"},
		{name: "a split makes parts without a design link, even when a design was kept", rf: twoParts, wantState: "status/split", wantParts: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc := designSetup(t, &scriptRunner{}, "status/refinement")
			withDesignBlock(t, mem, tt.rf, design)

			command(t, mem, svc, "/ai approve")

			is, _ := mem.GetIssue(ctx, 5)
			if !is.Open || !is.HasLabel(tt.wantState) {
				t.Fatalf("open %t, labels %v, want %s", is.Open, is.Labels, tt.wantState)
			}
			got := parts(t, mem)
			if len(got) != tt.wantParts {
				t.Fatalf("parts = %v", got)
			}
			for title, p := range got {
				if strings.Contains(p.Body, "Technical design") || strings.Contains(p.Body, designBegin) || !p.HasLabel("status/todo") {
					t.Errorf("part %q: labels %v, body:\n%s", title, p.Labels, p.Body)
				}
			}
		})
	}
}

func TestApproveAfterAFailedSplitInArchitectureCreatesTheMissingParts(t *testing.T) {
	ctx := context.Background()
	mem, svc := designSetup(t, &scriptRunner{}, "status/architecture")
	withDesignBlock(t, mem, twoParts, designDoc("agreed", noOptions, oneDecision, allCovered))
	// An earlier approval created the first part, then failed before the second.
	first, err := mem.CreateIssue(ctx, "Export open cards", "Split from #5.\n\nx\n\n"+fmt.Sprintf(splitFromMarker, 5), nil)
	if err != nil {
		t.Fatal(err)
	}
	if is, _ := mem.GetIssue(ctx, 5); !is.HasLabel("status/architecture") || !is.Open {
		t.Fatalf("the parent stayed in its state: %v", is.Labels)
	}

	command(t, mem, svc, "/ai approve")

	got := parts(t, mem)
	if len(got) != 2 || got["Export open cards"].Number != first.Number {
		t.Fatalf("parts = %v", got)
	}
	if is, _ := mem.GetIssue(ctx, 5); !is.Open || !is.HasLabel("status/split") {
		t.Fatalf("once every part exists the parent moves to Split: open %t, %v", is.Open, is.Labels)
	}
}

func TestACommandOnASplitTicketNamesItsParts(t *testing.T) {
	tests := []struct {
		name    string
		command string
	}{
		{name: "fix", command: "/ai fix x"},
		{name: "approve", command: "/ai approve"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{}
			mem, svc := designSetup(t, runner, "status/architecture")
			withDesignBlock(t, mem, twoParts, designDoc("agreed", noOptions, oneDecision, allCovered))
			command(t, mem, svc, "/ai approve")
			created := parts(t, mem)
			before, _ := mem.GetIssue(ctx, 5)

			reply := command(t, mem, svc, tt.command)

			if strings.Contains(reply, retryMarker) || !strings.Contains(reply, "is split") || !strings.Contains(reply, "in **Split**") {
				t.Fatalf("reply = %q", reply)
			}
			for title, p := range created {
				if !strings.Contains(reply, fmt.Sprintf("- #%d %s", p.Number, title)) {
					t.Errorf("the reply names part %q:\n%s", title, reply)
				}
			}
			after, _ := mem.GetIssue(ctx, 5)
			if len(runner.tasks) != 0 || len(parts(t, mem)) != 2 || strings.Join(after.Labels, ",") != strings.Join(before.Labels, ",") || !after.Open {
				t.Fatalf("nothing runs, nothing is created: runs %d, parts %d, labels %v -> %v", len(runner.tasks), len(parts(t, mem)), before.Labels, after.Labels)
			}
			if ran, err := svc.RunState(ctx, 5); err != nil || ran {
				t.Fatalf("no agent runs in Split: %t %v", ran, err)
			}
		})
	}
}

func TestAskStillAnswersOnASplitTicket(t *testing.T) {
	mem, svc := designSetup(t, &scriptRunner{replies: []agent.Result{{Text: "Both parts are in Todo."}}}, "status/split")

	if reply := command(t, mem, svc, "/ai ask where are the parts?"); !strings.Contains(reply, "Both parts are in Todo.") {
		t.Fatalf("reply = %q", reply)
	}
}

func TestFixInArchitectureIsRefused(t *testing.T) {
	tests := []struct {
		name    string
		command string
		label   string
		want    string
	}{
		{name: "no instruction", command: "/ai fix", want: "Say what to change"},
		{name: "while the architect works", command: "/ai fix x", label: "ai/working", want: "The architect is already working"},
		{name: "paused", command: "/ai fix x", label: "ai/paused", want: "remove `ai/paused` first"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc := designSetup(t, &scriptRunner{}, "status/architecture")
			if tt.label != "" {
				addLabel(t, mem, 5, tt.label)
			}
			reply := command(t, mem, svc, tt.command)
			if !strings.Contains(reply, tt.want) || strings.Contains(reply, retryMarker) {
				t.Fatalf("reply = %q, want %q and no rerun", reply, tt.want)
			}
		})
	}
}

func TestFixOnTheTicketsPullRequestPointsToTheTicket(t *testing.T) {
	ctx := context.Background()
	mem, svc := designSetup(t, &scriptRunner{}, "status/architecture")
	pr, err := mem.CreatePullRequest(ctx, tracker.PullRequest{Title: "x", Head: "ai/5-x", Base: "main", Body: "Closes #5"})
	if err != nil {
		t.Fatal(err)
	}
	mem.AddComment(pr.Number, "dev", "/ai fix x")
	if _, err := svc.HandleIssue(ctx, pr.Number); err != nil {
		t.Fatal(err)
	}
	if reply := lastComment(mem, pr.Number); !strings.Contains(reply, "Ticket #5 is in **Architecture**: comment `/ai fix` on the ticket itself") || strings.Contains(reply, retryMarker) {
		t.Fatalf("reply = %q", reply)
	}
}

func TestApproveIsRefusedWhileTheArchitectWorks(t *testing.T) {
	mem, svc := designSetup(t, &scriptRunner{}, "status/architecture")
	withDesignBlock(t, mem, twoParts, designDoc("v1", twoOptions, noDecisions, uncovered))
	addLabel(t, mem, 5, "ai/working")

	reply := command(t, mem, svc, "/ai approve")

	if is, _ := mem.GetIssue(context.Background(), 5); !strings.Contains(reply, "The architect is still working") || !is.HasLabel("status/architecture") || len(parts(t, mem)) != 0 {
		t.Fatalf("reply = %q, labels %v", reply, is.Labels)
	}
}
