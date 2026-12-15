package dispatch

import (
	"context"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// newPart creates a part of #5 on feature@6 in a status, with extra labels.
func newPart(t *testing.T, mem *forge.Memory, title, status string, extra ...string) int64 {
	t.Helper()
	p, err := mem.CreatePart(context.Background(), 5, title, "Split from #5.\n\nx", []string{"workflow/feature@6", "status/" + status})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range extra {
		addLabel(t, mem, p.Number, l)
	}
	return p.Number
}

func statusOfIssue(t *testing.T, mem *forge.Memory, n int64) string {
	t.Helper()
	is, err := mem.GetIssue(context.Background(), n)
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

func TestStartOnASplitTicketStartsItsPartsInTodo(t *testing.T) {
	ctx := context.Background()
	mem, svc, _ := moveSetup(t, "feature@6", "split")
	first := newPart(t, mem, "Export cards", "todo", "ai/failed")
	second := newPart(t, mem, "Schedule the export", "todo")
	paused := newPart(t, mem, "Paused part", "todo", "ai/paused")
	working := newPart(t, mem, "Busy part", "todo", "ai/working")
	review := newPart(t, mem, "Reviewed part", "in-review")
	started := newPart(t, mem, "Started part", "in-progress")
	refining := newPart(t, mem, "Refining part", "refinement")
	closed := newPart(t, mem, "Closed part", "done")
	if err := mem.CloseIssue(ctx, closed); err != nil {
		t.Fatal(err)
	}

	reply := command(t, mem, svc, "/ai start")

	if got := statusOf(t, mem); got != "status/split" {
		t.Errorf("the parent moved to %s; it stays in Split", got)
	}
	for n, want := range map[int64]string{
		first: "status/in-progress", second: "status/in-progress", paused: "status/in-progress",
		working: "status/todo", review: "status/in-review", started: "status/in-progress", refining: "status/refinement", closed: "status/done",
	} {
		if got := statusOfIssue(t, mem, n); got != want {
			t.Errorf("part #%d is in %s, want %s", n, got, want)
		}
	}
	if is, _ := mem.GetIssue(ctx, first); is.HasLabel("ai/failed") {
		t.Error("a started part keeps the ai/failed of its old state")
	}
	for _, w := range []string{
		"✅ Started the parts of this ticket",
		"Export cards: moved from **Todo** to **In Progress**; the `implementer` agent starts.",
		"Paused part: moved from **Todo** to **In Progress**; it is paused (`ai/paused`)",
		"Not started:",
		"Busy part: an agent is working on it.",
		"Reviewed part: in **In Review**, which `/ai start` does not move a ticket out of.",
		"Started part: already in **In Progress**.",
		"Refining part: in **Refinement**",
		"Closed part: closed.",
		"Next possible actions",
	} {
		if !strings.Contains(reply, w) {
			t.Errorf("reply misses %q:\n%s", w, reply)
		}
	}
	want := []openedPart{{ticket: 5, part: first}, {ticket: 5, part: second}}
	if !slices.Equal(svc.opened, want) {
		t.Errorf("parts queued for their agents = %v, want %v (a paused part waits for /ai resume)", svc.opened, want)
	}
	if n := len(mem.Comments[5]); n != 2 {
		t.Errorf("the parent's thread has %d comments, want the command and one reply", n)
	}
}

func TestStartOnASplitTicketRecordsTheFlagsOnEachStartedPart(t *testing.T) {
	mem, svc, _ := moveSetup(t, "feature@6", "split")
	first := newPart(t, mem, "Export cards", "todo")
	second := newPart(t, mem, "Schedule the export", "todo")
	review := newPart(t, mem, "Reviewed part", "in-review")

	command(t, mem, svc, "/ai start --effort high")

	for _, n := range []int64{first, second} {
		if !someComment(mem, n, "<!-- ai-harness:override agent=implementer") {
			t.Errorf("part #%d has no record of the flags: %q", n, mem.Comments[n])
		}
	}
	if len(mem.Comments[review]) != 0 {
		t.Errorf("a part that did not move got comments: %q", mem.Comments[review])
	}
}

func TestStartOnASplitTicketWithNothingToStart(t *testing.T) {
	tests := []struct {
		name  string
		parts []string
		want  string
	}{
		{name: "no parts", want: "it has no parts to start"},
		{name: "no part in Todo", parts: []string{"in-review", "in-progress"}, want: "No part was started"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc, _ := moveSetup(t, "feature@6", "split")
			var nums []int64
			for i, st := range tt.parts {
				nums = append(nums, newPart(t, mem, "part "+string(rune('a'+i)), st))
			}

			reply := command(t, mem, svc, "/ai start --model default")

			if !strings.Contains(reply, tt.want) {
				t.Errorf("reply misses %q:\n%s", tt.want, reply)
			}
			if tt.parts != nil && !strings.Contains(reply, "change nothing") {
				t.Errorf("the reply does not say the flags were not used:\n%s", reply)
			}
			if got := statusOf(t, mem); got != "status/split" {
				t.Errorf("the parent moved to %s", got)
			}
			for i, n := range nums {
				if got := statusOfIssue(t, mem, n); got != "status/"+tt.parts[i] {
					t.Errorf("part #%d moved to %s", n, got)
				}
			}
			if len(svc.opened) != 0 {
				t.Errorf("parts queued: %v", svc.opened)
			}
		})
	}
}

func TestRunOpenedStartsEveryPartWhenOneFails(t *testing.T) {
	_, svc, _ := moveSetup(t, "feature@6", "split")
	svc.opened = []openedPart{{ticket: 5, part: 998}, {ticket: 5, part: 999}}

	err := svc.RunOpened(context.Background())

	if err == nil || !strings.Contains(err.Error(), "#998") || !strings.Contains(err.Error(), "#999") {
		t.Errorf("RunOpened = %v, want the error of each part", err)
	}
	if len(svc.opened) != 0 {
		t.Errorf("RunOpened kept %v", svc.opened)
	}
}
