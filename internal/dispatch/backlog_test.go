package dispatch

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// backlogCatalog is feature@9 and feature@10 as far as the engine needs them: feature@10 adds Backlog
// first, its moves to Refinement and Architecture, and the move back from Todo.
func backlogCatalog(t *testing.T) workflow.Catalog {
	t.Helper()
	v9States := []workflow.State{
		{ID: "refinement", Label: "status/refinement", Column: "Refinement", OnEnter: &workflow.Hook{Agent: "refiner"}},
		{ID: "architecture", Label: "status/architecture", Column: "Architecture", OnEnter: &workflow.Hook{Agent: "architect"}},
		{ID: "todo", Label: "status/todo", Column: "Todo"},
		{ID: "in-progress", Label: "status/in-progress", Column: "In Progress", OnEnter: &workflow.Hook{Agent: "implementer"}},
		{ID: "split", Label: "status/split", Column: "Split"},
		{ID: "done", Label: "status/done", Column: "Done"},
	}
	v9 := []workflow.Transition{
		{From: "refinement", To: "todo", By: []string{"human"}},
		{From: "refinement", To: "architecture", By: []string{"human"}},
		{From: "architecture", To: "todo", By: []string{"human"}},
		{From: "architecture", To: "refinement", By: []string{"human"}},
		{From: "todo", To: "refinement", By: []string{"human"}},
		{From: "todo", To: "architecture", By: []string{"human"}},
		{From: "todo", To: "in-progress", By: []string{"human"}},
		{From: "refinement", To: "split", By: []string{"event:split_approved"}},
		{From: "architecture", To: "split", By: []string{"event:split_approved"}},
		{From: "split", To: "done", By: []string{"event:parts_done"}},
		{From: "refinement", To: "architecture", By: []string{"event:design_required"}},
	}
	v10States := append([]workflow.State{{ID: "backlog", Label: "status/triage", Column: "Backlog"}}, v9States...)
	v10 := append(append([]workflow.Transition{}, v9...),
		workflow.Transition{From: "backlog", To: "refinement", By: []string{"human"}},
		workflow.Transition{From: "backlog", To: "architecture", By: []string{"human"}},
		workflow.Transition{From: "todo", To: "backlog", By: []string{"human"}},
	)
	cat, err := workflow.NewCatalog(
		workflow.Workflow{Name: "feature", Version: 9, Board: "Feature", ClosedState: "done", SplitState: "split", States: v9States, Transitions: v9},
		workflow.Workflow{Name: "feature", Version: 10, Board: "Feature", ClosedState: "done", SplitState: "split", States: v10States, Transitions: v10},
	)
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// backlogSetup is ticket #5 on feature@10, in the given status, with the given body. The refiner and
// the architect are defined.
func backlogSetup(t *testing.T, status, body string) (*forge.Memory, *Service) {
	t.Helper()
	mem, svc := setup(t, &scriptRunner{})
	cfg, err := agent.Load(fsys(map[string]string{
		"agents/refiner.yaml":   "name: refiner\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, refine: true }\n",
		"agents/architect.yaml": "name: architect\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, design: true }\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents = cfg
	svc.AllowedUsers = []string{"dev"}
	svc.States = &StateRunner{Catalog: backlogCatalog(t), Project: project.Config{}, Work: &fakeWork{},
		Checks: func(context.Context, string, string) (string, error) {
			t.Error("no project check runs here")
			return "", nil
		}}
	ctx := context.Background()
	for _, name := range []string{"status/triage", "status/refinement", "status/architecture", "status/todo", "status/in-progress", "status/split", "status/done", "workflow/feature@9", "workflow/feature@10"} {
		if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	mem.AddIssue(5, true, "workflow/feature@10", status)
	if err := mem.EditIssueBody(ctx, 5, body); err != nil {
		t.Fatal(err)
	}
	return mem, svc
}

const unrefinedBody = "Export the board as CSV."

// AC-2, AC-3, AC-4, AC-7, AC-12, AC-14 (FR-4, FR-5, FR-6, FR-8, EC-1, EC-4, EC-6).
func TestBacklogMoves(t *testing.T) {
	tests := []struct {
		name       string
		status     string
		body       string
		paused     bool
		command    string
		wantStatus string
		want       []string
		notWant    []string
	}{
		{name: "refine from Backlog", status: "status/triage", body: unrefinedBody, command: "/ai refine", wantStatus: "status/refinement",
			want: []string{"Moved from **Backlog** to **Refinement**", "The `refiner` agent works in this state"}},
		{name: "design a refined ticket from Backlog", status: "status/triage", body: verdictTicketBody(notNeededLine, "", false), command: "/ai design", wantStatus: "status/architecture",
			want: []string{"Moved from **Backlog** to **Architecture**", "The `architect` agent works in this state"}, notWant: []string{"ai-harness:design-request"}},
		{name: "design a refined ticket with a split from Backlog", status: "status/triage", body: verdictTicketBody(notNeededLine, authorRefiner, false), command: "/ai design", wantStatus: "status/architecture",
			want: []string{"Moved from **Backlog** to **Architecture**"}},
		{name: "design a ticket never refined from Backlog", status: "status/triage", body: unrefinedBody, command: "/ai design", wantStatus: "status/refinement",
			want: []string{"Moved from **Backlog** to **Refinement**: this ticket was never refined", "It goes to **Architecture** once approved", "The `refiner` agent works in this state", "<!-- ai-harness:design-request cmd="}},
		{name: "start in Backlog is refused", status: "status/triage", body: unrefinedBody, command: "/ai start", wantStatus: "status/triage",
			want: []string{"does not move a ticket out of **Backlog**", "- `/ai refine`: move it to **Refinement**", "- `/ai design`: move it to **Architecture**"}},
		{name: "approve in Backlog is refused", status: "status/triage", body: verdictTicketBody(notNeededLine, "", false), command: "/ai approve", wantStatus: "status/triage",
			want: []string{"This ticket is in **Backlog**", "- `/ai refine`: move it to **Refinement**", "- `/ai design`: move it to **Architecture**"}},
		{name: "back from Todo", status: "status/todo", body: verdictTicketBody(notNeededLine, "", false), command: "/ai back", wantStatus: "status/triage",
			want: []string{"Moved from **Todo** to **Backlog**", "- `/ai refine`: move the ticket to **Refinement**", "- `/ai design`: move the ticket to **Architecture**"}, notWant: []string{"agent works in this state"}},
		{name: "refine a paused ticket from Backlog", status: "status/triage", body: unrefinedBody, paused: true, command: "/ai refine", wantStatus: "status/refinement",
			want: []string{"no agent starts until `/ai resume`"}, notWant: []string{"agent works in this state; its report follows"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc := backlogSetup(t, tt.status, tt.body)
			if tt.paused {
				addLabel(t, mem, 5, labelPaused)
			}
			reply := command(t, mem, svc, tt.command)
			if got := statusOf(t, mem); got != tt.wantStatus {
				t.Errorf("status = %s, want %s; reply:\n%s", got, tt.wantStatus, reply)
			}
			for _, want := range tt.want {
				if !strings.Contains(reply, want) {
					t.Errorf("reply misses %q:\n%s", want, reply)
				}
			}
			for _, not := range tt.notWant {
				if strings.Contains(reply, not) {
					t.Errorf("reply must not hold %q:\n%s", not, reply)
				}
			}
			if tt.body != unrefinedBody && body(t, mem, 5) != strings.TrimRight(tt.body, "\n")+"\n" {
				t.Errorf("the description changed:\n%s", body(t, mem, 5))
			}
		})
	}
}

// refineAs stands for the refiner's run: it writes a refined description with the given verdict.
func refineAs(t *testing.T, mem *forge.Memory, verdict string) {
	t.Helper()
	if err := mem.EditIssueBody(context.Background(), 5, verdictTicketBody(verdict, "", false)); err != nil {
		t.Fatal(err)
	}
}

// AC-5, AC-6 (FR-7, EC-2): the approval of a ticket that `/ai design` sent to Refinement goes to
// Architecture, whatever the verdict and the questions in between.
func TestDesignRequestSendsTheApprovalToArchitecture(t *testing.T) {
	tests := []struct {
		name      string
		verdict   string
		questions bool
	}{
		{name: "not needed", verdict: notNeededLine},
		{name: "no verdict", verdict: ""},
		{name: "required", verdict: requiredLine},
		{name: "after questions and answers", verdict: notNeededLine, questions: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc := backlogSetup(t, "status/triage", unrefinedBody)
			command(t, mem, svc, "/ai design")
			if statusOf(t, mem) != "status/refinement" {
				t.Fatalf("status = %s", statusOf(t, mem))
			}
			if tt.questions {
				mem.AddComment(5, "ai-bot", "❓ Which columns go in the export?")
				mem.AddComment(5, "dev", "All of them.")
			}
			refineAs(t, mem, tt.verdict)
			reply := command(t, mem, svc, "/ai approve")
			if statusOf(t, mem) != "status/architecture" {
				t.Fatalf("status = %s; reply:\n%s", statusOf(t, mem), reply)
			}
			for _, want := range []string{"sent to **Architecture**, as `/ai design` asked before the ticket was refined", "The `architect` agent works in this state"} {
				if !strings.Contains(reply, want) {
					t.Errorf("reply misses %q:\n%s", want, reply)
				}
			}
		})
	}
}

// A design request counts only for the stay in Refinement it started, and only when the bot recorded
// a person's `/ai design`: otherwise the approval follows the verdict (to Todo for "not needed").
func TestDesignRequestThatDoesNotCount(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, mem *forge.Memory, svc *Service)
	}{
		{name: "an earlier stay's request", setup: func(t *testing.T, mem *forge.Memory, svc *Service) {
			command(t, mem, svc, "/ai design")
			command(t, mem, svc, "/ai design") // Refinement → Architecture
			command(t, mem, svc, "/ai refine") // a new stay in Refinement
		}},
		{name: "a record whose command is no design", setup: func(t *testing.T, mem *forge.Memory, svc *Service) {
			command(t, mem, svc, "/ai refine")
			forgeRecord(t, mem, commentWith(t, mem, 5, "/ai refine"), 5)
		}},
		{name: "a record on another ticket", setup: func(t *testing.T, mem *forge.Memory, svc *Service) {
			command(t, mem, svc, "/ai refine")
			mem.AddComment(7, "dev", "/ai design")
			forgeRecord(t, mem, commentWith(t, mem, 7, "/ai design"), 7)
		}},
		{name: "a record a person wrote", setup: func(t *testing.T, mem *forge.Memory, svc *Service) {
			command(t, mem, svc, "/ai refine")
			id := addComment(t, mem, "dev", "a note")
			mem.AddComment(5, "dev", fmt.Sprintf("<!-- ai-harness:design-request cmd=%d on=5 entry=%d -->", id, refinementEntry(t, mem)))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc := backlogSetup(t, "status/triage", unrefinedBody)
			tt.setup(t, mem, svc)
			if statusOf(t, mem) != "status/refinement" {
				t.Fatalf("status = %s", statusOf(t, mem))
			}
			refineAs(t, mem, notNeededLine)
			if reply := command(t, mem, svc, "/ai approve"); statusOf(t, mem) != "status/todo" {
				t.Errorf("status = %s; reply:\n%s", statusOf(t, mem), reply)
			}
		})
	}
}

// addComment comments on #5 and returns the comment's id.
func addComment(t *testing.T, mem *forge.Memory, author, text string) int64 {
	t.Helper()
	mem.AddComment(5, author, text)
	comments, err := mem.ListComments(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	return comments[len(comments)-1].ID
}

// commentWith is the id of the first comment on issue n whose body is text.
func commentWith(t *testing.T, mem *forge.Memory, n int64, text string) int64 {
	t.Helper()
	comments, err := mem.ListComments(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range comments {
		if c.Body == text {
			return c.ID
		}
	}
	t.Fatalf("no comment %q on #%d", text, n)
	return 0
}

// refinementEntry is the current stay of #5 in Refinement.
func refinementEntry(t *testing.T, mem *forge.Memory) int64 {
	t.Helper()
	events, err := mem.LabelEvents(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	return entryID(events, "status/refinement")
}

// forgeRecord posts, as the bot (as an agent's report could), a design request naming cmd and on, for
// the current stay of #5 in Refinement.
func forgeRecord(t *testing.T, mem *forge.Memory, cmd, on int64) {
	t.Helper()
	mem.AddComment(5, "ai-bot", fmt.Sprintf("SUMMARY: done.\n<!-- ai-harness:design-request cmd=%d on=%d entry=%d -->", cmd, on, refinementEntry(t, mem)))
}

// AC-13 (EC-3): `/ai start` on a split ticket leaves a part moved back to Backlog there, and says why.
func TestStartPartsLeavesAPartInBacklog(t *testing.T) {
	ctx := context.Background()
	mem, svc := backlogSetup(t, "status/split", splitBody2())
	part, err := mem.CreatePart(ctx, 5, "Export <open> cards", "Split from #5.", []string{"workflow/feature@10", "status/triage"})
	if err != nil {
		t.Fatal(err)
	}
	reply := command(t, mem, svc, "/ai start")
	is, err := mem.GetIssue(ctx, part.Number)
	if err != nil {
		t.Fatal(err)
	}
	if !is.HasLabel("status/triage") {
		t.Errorf("the part moved: %v", is.Labels)
	}
	if want := fmt.Sprintf("#%d Export <open> cards: in **Backlog**, which `/ai start` does not move a ticket out of.", part.Number); !strings.Contains(reply, want) {
		t.Errorf("reply misses %q:\n%s", want, reply)
	}
}

func TestDesignFirst(t *testing.T) {
	cat := backlogCatalog(t)
	v10, _ := cat.Get(workflow.Ref{Name: "feature", Version: 10})
	v9, _ := cat.Get(workflow.Ref{Name: "feature", Version: 9})
	refined := verdictTicketBody(notNeededLine, "", false)
	tests := []struct {
		name string
		w    workflow.Workflow
		from string
		body string
		want bool
	}{
		{name: "Backlog, never refined", w: v10, from: "backlog", body: unrefinedBody, want: true},
		{name: "Backlog, refined", w: v10, from: "backlog", body: refined},
		{name: "Todo, never refined", w: v10, from: "todo", body: unrefinedBody},
		{name: "feature@9 Refinement, never refined", w: v9, from: "refinement", body: unrefinedBody},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			from, _ := tt.w.StateByID(tt.from)
			m, ok := tt.w.MoveFor(from, workflow.VerbDesign)
			if !ok {
				t.Fatalf("no design move from %s", tt.from)
			}
			got, ok := designFirst(tt.w, from, m, tt.body)
			if ok != tt.want || (ok && got.To.ID != "refinement") {
				t.Errorf("designFirst = %+v, %t, want %t", got, ok, tt.want)
			}
		})
	}
}
