package dispatch

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// command posts an /ai command on #5 as dev and handles it; it returns the reply.
func command(t *testing.T, mem *forge.Memory, svc *Service, text string) string {
	t.Helper()
	mem.AddComment(5, "dev", text)
	if n, err := svc.HandleIssue(context.Background(), 5); err != nil || n != 1 {
		t.Fatalf("HandleIssue(%q) = %d, %v", text, n, err)
	}
	return lastComment(mem, 5)
}

// splitBody2 is #5 refined with two proposed parts.
func splitBody2() string {
	return refinedBody(refinement{
		Ticket:     ticket("parent"),
		Subtickets: []subticket{{Title: "Export <open> cards", Body: ticket("part 1")}, {Title: "Schedule the export", Body: ticket("part 2")}},
	}, originalRequest)
}

// parts returns the tickets split from #5, by title. It fails the test when two parts share a
// title: a split never creates a part twice.
func parts(t *testing.T, mem *forge.Memory) map[string]forge.Issue {
	t.Helper()
	out := map[string]forge.Issue{}
	for _, open := range []bool{true, false} {
		issues, err := mem.ListIssues(context.Background(), forge.ListFilter{Open: open})
		if err != nil {
			t.Fatal(err)
		}
		for _, is := range issues {
			if parent, err := mem.PartOf(context.Background(), is.Number); err != nil || parent != 5 {
				continue
			}
			if dup, ok := out[is.Title]; ok {
				t.Fatalf("parts #%d and #%d are both titled %q", dup.Number, is.Number, is.Title)
			}
			out[is.Title] = is
		}
	}
	return out
}

func TestApproveMovesARefinedTicketOn(t *testing.T) {
	ctx := context.Background()
	mem, svc := refineSetup(t, &scriptRunner{}, &fakeWork{})
	_ = mem.EditIssueBody(ctx, 5, refinedBody(refinement{Ticket: ticket("v1")}, originalRequest))
	addLabel(t, mem, 5, "ai/needs-input")

	reply := command(t, mem, svc, "/ai approve")

	if !strings.Contains(reply, "Approved: the ticket moves to **Todo**") {
		t.Fatalf("reply = %q", reply)
	}
	is, _ := mem.GetIssue(ctx, 5)
	if !is.HasLabel("status/todo") || is.HasLabel("status/refinement") || is.HasLabel("ai/needs-input") || !is.Open {
		t.Fatalf("labels %v, open %t", is.Labels, is.Open)
	}
	if len(parts(t, mem)) != 0 {
		t.Fatal("no split, no new ticket")
	}
}

func TestApproveSplitsTheTicket(t *testing.T) {
	ctx := context.Background()
	mem, svc := refineSetup(t, &scriptRunner{}, &fakeWork{})
	_ = mem.EditIssueBody(ctx, 5, splitBody2())

	reply := command(t, mem, svc, "/ai approve")

	got := parts(t, mem)
	if len(got) != 2 {
		t.Fatalf("parts = %v", got)
	}
	for title, marker := range map[string]string{"Export <open> cards": "(part 1)", "Schedule the export": "(part 2)"} {
		p, ok := got[title]
		if !ok {
			t.Fatalf("no part titled %q in %v", title, got)
		}
		if !strings.HasPrefix(p.Body, "Split from #5.\n\n## Summary") || !strings.Contains(p.Body, marker) || strings.Contains(p.Body, originalBegin) {
			t.Errorf("part %q body:\n%s", title, p.Body)
		}
		if !p.Open || !p.HasLabel("workflow/feature@5") || !p.HasLabel("status/todo") {
			t.Errorf("part %q: open %t, labels %v", title, p.Open, p.Labels)
		}
	}
	for _, want := range []string{"split into 2 tickets, each in **Todo**", fmt.Sprintf("#%d Export <open> cards 🟡 **Todo**\n", got["Export <open> cards"].Number), "closed as split"} {
		if !strings.Contains(reply, want) {
			t.Errorf("reply misses %q:\n%s", want, reply)
		}
	}
	if is, _ := mem.GetIssue(ctx, 5); is.Open {
		t.Fatal("the split ticket must be closed")
	}

	// Approving the closed ticket again is refused and creates nothing more.
	if again := command(t, mem, svc, "/ai approve"); !strings.Contains(again, "This ticket is closed") {
		t.Fatalf("second approval reply = %q", again)
	}
	if n := len(parts(t, mem)); n != 2 {
		t.Fatalf("a second approval made %d parts", n)
	}
}

func TestApproveAfterAFailedSplitCreatesOnlyTheMissingParts(t *testing.T) {
	ctx := context.Background()
	mem, svc := refineSetup(t, &scriptRunner{}, &fakeWork{})
	_ = mem.EditIssueBody(ctx, 5, splitBody2())
	// An earlier approval created the first part, then failed before the second.
	first, err := mem.CreatePart(ctx, 5, "Export <open> cards", "Split from #5.\n\nx", nil)
	if err != nil {
		t.Fatal(err)
	}

	reply := command(t, mem, svc, "/ai approve")

	got := parts(t, mem)
	if len(got) != 2 || got["Export <open> cards"].Number != first.Number {
		t.Fatalf("parts = %v", got)
	}
	if !strings.Contains(reply, fmt.Sprintf("#%d Export <open> cards", first.Number)) {
		t.Errorf("the reply lists the part that already existed:\n%s", reply)
	}
	if is, _ := mem.GetIssue(ctx, 5); is.Open {
		t.Fatal("once every part exists the ticket is closed")
	}
}

func TestApproveIsRefusedOutsideRefinement(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, mem *forge.Memory)
		want  string
	}{
		{
			name:  "in Todo",
			setup: func(t *testing.T, mem *forge.Memory) { addLabel(t, mem, 5, "status/todo") },
			want:  "This ticket is in **Todo**",
		},
		{
			name:  "while the refiner works",
			setup: func(t *testing.T, mem *forge.Memory) { addLabel(t, mem, 5, "ai/working") },
			want:  "still working on this ticket",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc := refineSetup(t, &scriptRunner{}, &fakeWork{})
			_ = mem.EditIssueBody(ctx, 5, splitBody2())
			tt.setup(t, mem)
			before, _ := mem.GetIssue(ctx, 5)

			reply := command(t, mem, svc, "/ai approve")

			if !strings.Contains(reply, tt.want) {
				t.Fatalf("reply = %q, want %q", reply, tt.want)
			}
			after, _ := mem.GetIssue(ctx, 5)
			if len(parts(t, mem)) != 0 || !after.Open || strings.Join(after.Labels, ",") != strings.Join(before.Labels, ",") {
				t.Fatalf("a refused approval changes nothing: parts %d, open %t, labels %v -> %v", len(parts(t, mem)), after.Open, before.Labels, after.Labels)
			}
		})
	}
}

func TestFixInRefinementRunsTheRefinerAgain(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "TICKET:\n" + ticket("v1")},
		{Text: "TICKET:\n" + ticket("v2")},
	}}
	mem, svc := refineSetup(t, runner, &fakeWork{})
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("first refinement: %t %v", ran, err)
	}

	reply := command(t, mem, svc, "/ai fix closed cards are exported too")

	if !strings.Contains(reply, "refines this ticket again") || !strings.Contains(reply, retryMarker) {
		t.Fatalf("reply = %q", reply)
	}
	if name, ok := ParseRefineAgain(reply); !ok || name != "refiner" {
		t.Errorf("ParseRefineAgain = %q, %t; the digest counts a refinement fix", name, ok)
	}
	if is, _ := mem.GetIssue(ctx, 5); !is.HasLabel("status/refinement") {
		t.Fatalf("the ticket stays in Refinement: %v", is.Labels)
	}
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("second refinement: %t %v", ran, err)
	}
	if !strings.Contains(runner.tasks[1], "closed cards are exported too") || !strings.Contains(runner.tasks[1], "### Current refined version") {
		t.Fatalf("the second round reads the feedback and the current version:\n%s", runner.tasks[1])
	}
	if b := body(t, mem, 5); !strings.Contains(b, "(v2)") || !strings.Contains(b, originalRequest) {
		t.Fatalf("body:\n%s", b)
	}
}

func TestFixInRefinementIsRefused(t *testing.T) {
	tests := []struct {
		name    string
		command string
		label   string
		want    string
	}{
		{name: "no instruction", command: "/ai fix", want: "Say what to change"},
		{name: "while the refiner works", command: "/ai fix x", label: "ai/working", want: "already working"},
		{name: "paused", command: "/ai fix x", label: "ai/paused", want: "`/ai resume` it first"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc := refineSetup(t, &scriptRunner{}, &fakeWork{})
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

func TestParseSplit(t *testing.T) {
	body := splitBody2()
	edited := strings.Replace(body, "Schedule the export", "Schedule a weekly export", 1)
	emptied := strings.Replace(body, ticket("part 2"), "", 1)
	tests := []struct {
		name string
		body string
		want []string
	}{
		{name: "never refined", body: originalRequest},
		{name: "refined without a split", body: refinedBody(refinement{Ticket: ticket("x")}, "o")},
		{name: "two parts, titles unescaped", body: body, want: []string{"Export <open> cards", "Schedule the export"}},
		{name: "a title edited by hand", body: edited, want: []string{"Export <open> cards", "Schedule a weekly export"}},
		{name: "a part emptied by hand is dropped", body: emptied, want: []string{"Export <open> cards"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, p := range parseSplit(tt.body) {
				got = append(got, p.Title)
			}
			if strings.Join(got, "|") != strings.Join(tt.want, "|") {
				t.Fatalf("titles = %q, want %q", got, tt.want)
			}
		})
	}
}
