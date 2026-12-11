package boardsync

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// boardless is a forge without boards, as GitHub is to the harness for now (G7).
func boardless(t *testing.T) (*forge.Memory, func() *Service) {
	t.Helper()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.NoBoards = true
	cat, proj := fixture(t)
	svc := func() *Service {
		s := New(mem, cat, proj, slog.New(slog.NewTextHandler(io.Discard, nil)))
		s.Bot = mem.Bot
		return s
	}
	if err := svc().SyncLabels(context.Background()); err != nil {
		t.Fatal(err)
	}
	return mem, svc
}

func statuses(t *testing.T, mem *forge.Memory, n int64) []string {
	t.Helper()
	is, err := mem.GetIssue(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range is.Labels {
		if strings.HasPrefix(l, workflow.StatusPrefix) {
			out = append(out, l)
		}
	}
	return out
}

// C5: without boards, tickets move through their workflow as on Gitea, and a person's status change,
// even one that leaves two status labels, is put back to the last accepted status.
func TestWithoutBoardsTheLabelsCarryTheWorkflow(t *testing.T) {
	ctx := context.Background()
	mem, svc := boardless(t)
	if svc().HasBoards() {
		t.Fatal("the service sees boards on a forge without them")
	}
	if err := svc().SyncBoards(ctx); err != nil {
		t.Fatalf("sync boards without boards: %v", err)
	}

	mem.AddIssue(1, true)
	if _, err := svc().SyncIssue(ctx, 1, "", true); err != nil {
		t.Fatal(err)
	}
	if got := statuses(t, mem, 1); !slices.Equal(got, []string{"status/todo"}) {
		t.Fatalf("a new ticket: statuses %v, want its first state", got)
	}

	// The engine moves it on: kept.
	if err := mem.AddIssueLabels(ctx, 1, []string{"status/in-progress"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc().SyncIssue(ctx, 1, "", true); err != nil {
		t.Fatal(err)
	}
	if got := statuses(t, mem, 1); !slices.Equal(got, []string{"status/in-progress"}) {
		t.Fatalf("after the engine's move: statuses %v", got)
	}

	// A person adds a status in a UI that keeps the old one: two status labels, both put right.
	if err := mem.AddLabelsByHand(1, "dev", "status/in-review"); err != nil {
		t.Fatal(err)
	}
	if got := statuses(t, mem, 1); len(got) != 2 {
		t.Fatalf("the setup must leave two status labels, got %v", got)
	}
	res, err := svc().SyncIssue(ctx, 1, workflow.ActorHuman, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := statuses(t, mem, 1); !slices.Equal(got, []string{"status/in-progress"}) {
		t.Fatalf("after a person's change: statuses %v (changes %v), want the last accepted one", got, res.Changes)
	}
	if n := len(mem.Comments[1]); n != 1 || !strings.Contains(mem.Comments[1][0], "was reverted") {
		t.Fatalf("comments = %q, want one explaining the revert", mem.Comments[1])
	}
	for _, c := range res.Changes {
		if strings.HasPrefix(c, "card") {
			t.Errorf("a card was placed without boards: %v", res.Changes)
		}
	}

	synced, failed, err := svc().Reconcile(ctx, time.Now().Add(-time.Hour))
	if err != nil || failed != 0 || synced != 1 {
		t.Fatalf("reconcile without boards: synced %d, failed %d, err %v", synced, failed, err)
	}
	if boards, _ := mem.ListBoards(ctx); len(boards) != 0 {
		t.Errorf("boards were created: %v", boards)
	}
}

// Without a card, a status of another workflow falls back on the last status the harness accepted,
// not on the first state.
func TestWithoutBoardsAStrayStatusFallsBackOnTheHistory(t *testing.T) {
	ctx := context.Background()
	mem, svc := boardless(t)
	mem.AddIssue(1, true, "workflow/feature@2")
	if err := mem.AddIssueLabels(ctx, 1, []string{"status/in-review"}); err != nil {
		t.Fatal(err)
	}
	// The bug workflow's Triage replaces it, set by no one the history can name (an import, say):
	// the ticket's only status is not one of its workflow's.
	if err := mem.AddLabelsByHand(1, "", "status/triage"); err != nil {
		t.Fatal(err)
	}
	if err := mem.RemoveIssueLabel(ctx, 1, "status/in-review"); err != nil {
		t.Fatal(err)
	}
	if got := statuses(t, mem, 1); !slices.Equal(got, []string{"status/triage"}) {
		t.Fatalf("the setup must leave only the stray status, got %v", got)
	}
	if _, err := svc().SyncIssue(ctx, 1, workflow.ActorHuman, true); err != nil {
		t.Fatal(err)
	}
	if got := statuses(t, mem, 1); !slices.Equal(got, []string{"status/in-review"}) {
		t.Fatalf("statuses %v, want the last accepted status/in-review", got)
	}
}
