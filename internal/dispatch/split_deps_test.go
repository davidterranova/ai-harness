package dispatch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/tracker"
)

// refusingDeps is a tracker whose dependency call fails, as when Gitea has dependencies disabled.
type refusingDeps struct{ *tracker.Memory }

func (refusingDeps) AddBlockedBy(context.Context, int64, int64) error {
	return errors.New("dependencies are disabled")
}

func partNumbers(t *testing.T, mem *tracker.Memory) []int64 {
	t.Helper()
	var out []int64
	for _, p := range parts(t, mem) {
		out = append(out, p.Number)
	}
	slices.Sort(out)
	return out
}

func blockers(t *testing.T, mem *tracker.Memory) []int64 {
	t.Helper()
	got, err := mem.ListBlockedBy(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	return got
}

func TestApproveBlocksTheParentByItsParts(t *testing.T) {
	mem, svc := designSetup(t, &scriptRunner{}, "status/architecture")
	withDesignBlock(t, mem, twoParts, designDoc("agreed", noOptions, oneDecision, allCovered))

	reply := command(t, mem, svc, "/ai approve")

	if got, want := blockers(t, mem), partNumbers(t, mem); len(want) != 2 || !slices.Equal(got, want) {
		t.Fatalf("blocked by %v, want the parts %v", got, want)
	}
	if strings.Contains(reply, "not linked") {
		t.Errorf("reply = %q", reply)
	}
	if err := mem.CloseIssue(context.Background(), 5); !errors.Is(err, tracker.ErrBlocked) {
		t.Errorf("closing the parent before its parts: %v", err)
	}
}

func TestApproveAgainAddsNoDuplicateDependency(t *testing.T) {
	ctx := context.Background()
	mem, svc := designSetup(t, &scriptRunner{}, "status/architecture")
	withDesignBlock(t, mem, twoParts, designDoc("agreed", noOptions, oneDecision, allCovered))
	// An earlier approval made the parts and linked them, then failed before moving the parent.
	for _, p := range twoParts.Subtickets {
		part, err := mem.CreateIssue(ctx, p.Title, "Split from #5.\n\nx\n\n"+fmt.Sprintf(splitFromMarker, 5), nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := mem.AddBlockedBy(ctx, 5, part.Number); err != nil {
			t.Fatal(err)
		}
	}

	reply := command(t, mem, svc, "/ai approve")

	if got, want := blockers(t, mem), partNumbers(t, mem); len(want) != 2 || !slices.Equal(got, want) {
		t.Fatalf("blocked by %v, want each part once: %v", got, want)
	}
	if strings.Contains(reply, "not linked") {
		t.Errorf("reply = %q", reply)
	}
}

func TestApproveWithoutASplitStateAddsNoDependency(t *testing.T) {
	ctx := context.Background()
	mem, svc := refineSetup(t, &scriptRunner{}, &fakeWork{})
	_ = mem.EditIssueBody(ctx, 5, splitBody2())

	command(t, mem, svc, "/ai approve")

	if len(parts(t, mem)) != 2 {
		t.Fatalf("parts = %v", parts(t, mem))
	}
	if got := blockers(t, mem); len(got) != 0 {
		t.Fatalf("blocked by %v", got)
	}
}

func TestApproveSplitsEvenWhenTheDependenciesAreRefused(t *testing.T) {
	mem, svc := designSetup(t, &scriptRunner{}, "status/architecture")
	svc.T = refusingDeps{mem}
	withDesignBlock(t, mem, twoParts, designDoc("agreed", noOptions, oneDecision, allCovered))

	reply := command(t, mem, svc, "/ai approve")

	is, _ := mem.GetIssue(context.Background(), 5)
	if len(parts(t, mem)) != 2 || !is.Open || !is.HasLabel("status/split") {
		t.Fatalf("the split completes: parts %v, open %t, labels %v", parts(t, mem), is.Open, is.Labels)
	}
	if !strings.Contains(reply, "not linked to this ticket as dependencies") {
		t.Errorf("reply = %q", reply)
	}
	if got := blockers(t, mem); len(got) != 0 {
		t.Errorf("blocked by %v", got)
	}
}
