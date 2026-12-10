package dispatch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/tracker"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func splitCatalog(t *testing.T) workflow.Catalog {
	t.Helper()
	cat, err := workflow.NewCatalog(
		workflow.Workflow{
			Name: "feature", Version: 6, Board: "Feature", ClosedState: "done", SplitState: "split",
			States: []workflow.State{
				{ID: "refinement", Label: "status/refinement", Column: "Refinement"},
				{ID: "split", Label: "status/split", Column: "Split"},
				{ID: "done", Label: "status/done", Column: "Done"},
			},
			Transitions: []workflow.Transition{
				{From: "refinement", To: "split", By: []string{"event:split_approved"}},
				{From: "split", To: "done", By: []string{"event:parts_done"}},
			},
		},
		workflow.Workflow{
			Name: "feature", Version: 5, Board: "Feature", ClosedState: "done",
			States: []workflow.State{
				{ID: "refinement", Label: "status/refinement", Column: "Refinement"},
				{ID: "done", Label: "status/done", Column: "Done"},
			},
			Transitions: []workflow.Transition{{From: "refinement", To: "done", By: []string{"human"}}},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// failingMerged is a tracker that cannot list the merged pull requests.
type failingMerged struct{ *tracker.Memory }

func (failingMerged) ListMergedPullRequests(context.Context) ([]tracker.PullRequest, error) {
	return nil, errors.New("tracker unavailable")
}

// splitFixture is parent #5 on feature@6 in Split.
func splitFixture(t *testing.T) (*tracker.Memory, PartsDone) {
	t.Helper()
	mem := tracker.NewMemory()
	for _, name := range []string{"status/refinement", "status/split", "status/done", "workflow/feature@6", "workflow/feature@5"} {
		if _, err := mem.CreateLabel(context.Background(), tracker.Label{Name: name, Exclusive: strings.HasPrefix(name, "status/")}); err != nil {
			t.Fatal(err)
		}
	}
	mem.AddIssue(5, true, "workflow/feature@6", "status/split")
	pd := PartsDone{T: mem, Catalog: splitCatalog(t), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	return mem, pd
}

// addPart adds a ticket split from parent, linked as a blocker of it when blocks is set.
func addPart(t *testing.T, mem *tracker.Memory, number, parent int64, open bool) {
	t.Helper()
	ctx := context.Background()
	mem.AddIssue(number, open, "workflow/feature@6", "status/refinement")
	mem.SetTitle(number, fmt.Sprintf("part %d", number))
	if err := mem.EditIssueBody(ctx, number, fmt.Sprintf("Split from #%d.\n\n"+splitFromMarker, parent, parent)); err != nil {
		t.Fatal(err)
	}
	if err := mem.AddBlockedBy(ctx, parent, number); err != nil {
		t.Fatal(err)
	}
}

func mergePull(mem *tracker.Memory, pr, issue int64) {
	mem.Pulls = append(mem.Pulls, tracker.PullRequest{Number: pr, Head: fmt.Sprintf("ai/%d-x", issue), Merged: true})
}

func state(t *testing.T, mem *tracker.Memory, n int64) (open bool, label string) {
	t.Helper()
	is, err := mem.GetIssue(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range is.Labels {
		if strings.HasPrefix(l, "status/") {
			label = l
		}
	}
	return is.Open, label
}

func countWith(mem *tracker.Memory, n int64, sub string) int {
	c := 0
	for _, body := range mem.Comments[n] {
		if strings.Contains(body, sub) {
			c++
		}
	}
	return c
}

func closePart(t *testing.T, mem *tracker.Memory, pd PartsDone, n int64) error {
	t.Helper()
	mem.SetOpen(n, false)
	return pd.AfterClose(context.Background(), n)
}

func TestLastPartClosesTheParent(t *testing.T) {
	mem, pd := splitFixture(t)
	addPart(t, mem, 6, 5, false)
	addPart(t, mem, 7, 5, true)
	addPart(t, mem, 8, 5, true)
	mergePull(mem, 901, 6)
	mergePull(mem, 903, 7)
	mergePull(mem, 902, 7)                                                                       // a part with several merged pull requests
	mem.Pulls = append(mem.Pulls, tracker.PullRequest{Number: 904, Head: "ai/8-x", Open: false}) // closed, not merged

	if err := closePart(t, mem, pd, 7); err != nil {
		t.Fatal(err)
	}
	if open, label := state(t, mem, 5); !open || label != "status/split" {
		t.Fatalf("one part is still open: parent open %t in %s", open, label)
	}
	if err := closePart(t, mem, pd, 8); err != nil {
		t.Fatal(err)
	}

	if open, label := state(t, mem, 5); open || label != "status/done" {
		t.Fatalf("parent open %t in %s, want closed in status/done", open, label)
	}
	if len(mem.Comments[5]) != 1 {
		t.Fatalf("comments = %q, want one", mem.Comments[5])
	}
	for _, want := range []string{"#6 part 6: merged #901", "#7 part 7: merged #902, #903", "#8 part 8: closed without a merged pull request"} {
		if !strings.Contains(mem.Comments[5][0], want) {
			t.Errorf("comment lacks %q:\n%s", want, mem.Comments[5][0])
		}
	}
}

func TestNestedSplitClosesFromTheBottomUp(t *testing.T) {
	mem, pd := splitFixture(t)
	addPart(t, mem, 6, 5, true) // A
	addPart(t, mem, 7, 5, true) // B, split again: it waits in Split
	id, err := labelID(context.Background(), mem, "status/split")
	if err != nil {
		t.Fatal(err)
	}
	if err := mem.AddIssueLabels(context.Background(), 7, []int64{id}); err != nil {
		t.Fatal(err)
	}
	addPart(t, mem, 8, 7, true) // B1
	addPart(t, mem, 9, 7, true) // B2
	mergePull(mem, 901, 8)

	if err := closePart(t, mem, pd, 6); err != nil {
		t.Fatal(err)
	}
	if open, _ := state(t, mem, 5); !open {
		t.Fatal("P closed while B, in Split, is open")
	}
	for _, n := range []int64{8, 9} {
		if err := closePart(t, mem, pd, n); err != nil {
			t.Fatal(err)
		}
	}

	if open, _ := state(t, mem, 7); open {
		t.Error("B stays open after B1 and B2 closed")
	}
	if open, label := state(t, mem, 5); open || label != "status/done" {
		t.Errorf("P open %t in %s, want closed after B", open, label)
	}
	if !strings.Contains(mem.Comments[5][0], "#7 part 7: split into #8, #9") {
		t.Errorf("P's comment = %s", mem.Comments[5][0])
	}
}

func TestPartsDoneLeavesTheParentAlone(t *testing.T) {
	tests := map[string]struct {
		setup func(t *testing.T, mem *tracker.Memory)
		// close is the part whose close is checked.
		close int64
	}{
		"a workflow without a split state": {
			setup: func(t *testing.T, mem *tracker.Memory) {
				mem.AddIssue(10, true, "workflow/feature@5", "status/done")
				addPart(t, mem, 11, 10, false)
			},
			close: 11,
		},
		"a parent marked harness/ignore": {
			setup: func(t *testing.T, mem *tracker.Memory) {
				mem.AddIssue(10, true, "workflow/feature@6", "status/split", "harness/ignore")
				addPart(t, mem, 11, 10, false)
			},
			close: 11,
		},
		"a closed issue without a marker": {
			setup: func(t *testing.T, mem *tracker.Memory) { mem.AddIssue(11, false) },
			close: 11,
		},
		"a marker naming a missing parent": {
			setup: func(t *testing.T, mem *tracker.Memory) {
				mem.AddIssue(11, false)
				_ = mem.EditIssueBody(context.Background(), 11, fmt.Sprintf(splitFromMarker, 99))
			},
			close: 11,
		},
		"a parent not in Split": {
			setup: func(t *testing.T, mem *tracker.Memory) {
				mem.AddIssue(10, true, "workflow/feature@6", "status/refinement")
				addPart(t, mem, 11, 10, false)
			},
			close: 11,
		},
		"a part that is open again": {
			setup: func(t *testing.T, mem *tracker.Memory) {
				addPart(t, mem, 11, 5, true)
			},
			close: 11,
		},
		"a part reopened before the last one closes": {
			setup: func(t *testing.T, mem *tracker.Memory) {
				addPart(t, mem, 11, 5, false)
				addPart(t, mem, 12, 5, false)
				mem.SetOpen(11, true)
			},
			close: 12,
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			mem, pd := splitFixture(t)
			tt.setup(t, mem)
			before := map[int64]string{}
			for _, n := range []int64{5, 10} {
				if is, err := mem.GetIssue(context.Background(), n); err == nil {
					before[n] = fmt.Sprint(is.Open, is.Labels, mem.Comments[n])
				}
			}

			if err := pd.AfterClose(context.Background(), tt.close); err != nil {
				t.Fatal(err)
			}

			for n, want := range before {
				is, _ := mem.GetIssue(context.Background(), n)
				if got := fmt.Sprint(is.Open, is.Labels, mem.Comments[n]); got != want {
					t.Errorf("#%d changed: %s, was %s", n, got, want)
				}
			}
		})
	}
}

func TestReopeningAPartAfterTheCloseChangesNothing(t *testing.T) {
	mem, pd := splitFixture(t)
	addPart(t, mem, 6, 5, false)
	if err := closePart(t, mem, pd, 6); err != nil {
		t.Fatal(err)
	}

	mem.SetOpen(6, true)
	if err := pd.AfterClose(context.Background(), 6); err != nil {
		t.Fatal(err)
	}

	if open, _ := state(t, mem, 5); open {
		t.Error("the parent was reopened")
	}
	if len(mem.Comments[5]) != 1 {
		t.Errorf("comments = %q", mem.Comments[5])
	}
}

func TestCheckingAgainPostsNoSecondComment(t *testing.T) {
	mem, pd := splitFixture(t)
	addPart(t, mem, 6, 5, false)
	for i := 0; i < 3; i++ {
		if err := pd.AfterClose(context.Background(), 6); err != nil {
			t.Fatal(err)
		}
	}
	if err := pd.CheckOpen(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := countWith(mem, 5, "ai-harness:parts-done"); got != 1 {
		t.Errorf("%d parts-done comments, want 1", got)
	}
}

func TestAnInterruptedCloseIsFinishedWithoutASecondComment(t *testing.T) {
	tests := map[string]func(t *testing.T, mem *tracker.Memory){
		"commented only": func(t *testing.T, mem *tracker.Memory) {
			mem.AddComment(5, "ai-bot", "done\n\n"+fmt.Sprintf(partsDoneMarker, 5))
		},
		"commented and moved to Done": func(t *testing.T, mem *tracker.Memory) {
			mem.AddComment(5, "ai-bot", "done\n\n"+fmt.Sprintf(partsDoneMarker, 5))
			id, _ := labelID(context.Background(), mem, "status/done")
			if err := mem.AddIssueLabels(context.Background(), 5, []int64{id}); err != nil {
				t.Fatal(err)
			}
		},
		"moved to Done only": func(t *testing.T, mem *tracker.Memory) {
			id, _ := labelID(context.Background(), mem, "status/done")
			if err := mem.AddIssueLabels(context.Background(), 5, []int64{id}); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, stop := range tests {
		t.Run(name, func(t *testing.T) {
			mem, pd := splitFixture(t)
			addPart(t, mem, 6, 5, false)
			stop(t, mem)

			if err := pd.AfterClose(context.Background(), 6); err != nil {
				t.Fatal(err)
			}

			if open, label := state(t, mem, 5); open || label != "status/done" {
				t.Errorf("parent open %t in %s", open, label)
			}
			if got := countWith(mem, 5, "ai-harness:parts-done"); got != 1 {
				t.Errorf("%d parts-done comments, want 1", got)
			}
		})
	}
}

func TestAnOpenIssueThatIsNotAPartStillBlocksTheParent(t *testing.T) {
	mem, pd := splitFixture(t)
	addPart(t, mem, 6, 5, false)
	mem.AddIssue(20, true)
	if err := mem.AddBlockedBy(context.Background(), 5, 20); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ {
		if err := pd.AfterClose(context.Background(), 6); err != nil {
			t.Fatal(err)
		}
	}

	if open, label := state(t, mem, 5); !open || label != "status/split" {
		t.Errorf("parent open %t in %s, want open in Split", open, label)
	}
	if len(mem.Comments[5]) != 1 || !strings.Contains(mem.Comments[5][0], "#20") {
		t.Errorf("comments = %q, want one naming #20", mem.Comments[5])
	}
	if countWith(mem, 5, "ai-harness:parts-done") != 0 {
		t.Error("a parts-done comment was posted for a ticket that stays open")
	}

	mem.SetOpen(20, false)
	if err := pd.AfterClose(context.Background(), 20); err != nil {
		t.Fatal(err)
	}
	if err := pd.CheckOpen(context.Background()); err != nil {
		t.Fatal(err)
	}
	if open, _ := state(t, mem, 5); open {
		t.Error("the parent stays open after its blocker closed")
	}
}

func TestPartsDoneFailsWhenTheTrackerFailsAndLeavesTheParent(t *testing.T) {
	mem, pd := splitFixture(t)
	addPart(t, mem, 6, 5, false)
	pd.T = failingMerged{mem}

	err := pd.AfterClose(context.Background(), 6)

	if err == nil || !strings.Contains(err.Error(), "tracker unavailable") {
		t.Fatalf("err = %v", err)
	}
	if open, label := state(t, mem, 5); !open || label != "status/split" || len(mem.Comments[5]) != 0 {
		t.Errorf("parent open %t in %s with comments %q, want unchanged", open, label, mem.Comments[5])
	}
}

func TestCheckOpenClosesAParentWhoseEventWasLost(t *testing.T) {
	mem, pd := splitFixture(t)
	addPart(t, mem, 6, 5, false)
	mem.AddIssue(10, true, "workflow/feature@6", "status/refinement") // not in Split: left alone

	if err := pd.CheckOpen(context.Background()); err != nil {
		t.Fatal(err)
	}

	if open, _ := state(t, mem, 5); open {
		t.Error("parent still open")
	}
	if open, _ := state(t, mem, 10); !open {
		t.Error("a ticket that is not in Split was closed")
	}
}
