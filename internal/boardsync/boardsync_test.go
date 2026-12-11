package boardsync

import (
	"context"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func states(ids ...string) []workflow.State {
	cols := map[string]string{"refinement": "Refinement", "architecture": "Architecture", "split": "Split", "todo": "Todo", "in-progress": "In Progress", "in-review": "In Review", "done": "Done", "triage": "Triage"}
	out := make([]workflow.State, 0, len(ids))
	for _, id := range ids {
		out = append(out, workflow.State{ID: id, Label: "status/" + id, Column: cols[id]})
	}
	return out
}

func fixture(t *testing.T) (workflow.Catalog, project.Config) {
	t.Helper()
	cat, err := workflow.NewCatalog(
		workflow.Workflow{Name: "feature", Version: 1, Board: "Feature", ClosedState: "done", States: states("todo", "in-progress", "in-review", "done")},
		workflow.Workflow{Name: "feature", Version: 2, Board: "Feature", ClosedState: "done", States: states("todo", "in-progress", "in-review", "done")},
		workflow.Workflow{Name: "bug", Version: 1, Board: "Bugs", ClosedState: "done", States: states("triage", "in-progress", "done")},
	)
	if err != nil {
		t.Fatal(err)
	}
	return cat, project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 2, "bug": 1}}
}

func TestDecide(t *testing.T) {
	cat, proj := fixture(t)
	tests := map[string]struct {
		issue      forge.Issue
		loc        *Location
		wantRef    string
		wantState  string
		wantAdd    []string
		wantRemove []string
		wantSkip   bool
		wantNote   string
	}{
		"new issue gets the default workflow and its first state": {
			issue:   forge.Issue{Open: true},
			wantRef: "feature@2", wantState: "todo",
			wantAdd: []string{"workflow/feature@2", "status/todo"},
		},
		"a bare template label is pinned to the enabled version": {
			issue:   forge.Issue{Open: true, Labels: []string{"workflow/bug"}},
			wantRef: "bug@1", wantState: "triage",
			wantAdd: []string{"workflow/bug@1", "status/triage"}, wantRemove: []string{"workflow/bug"},
		},
		"a ticket pinned to an older version stays on it": {
			issue:   forge.Issue{Open: true, Labels: []string{"workflow/feature@1", "status/in-review"}},
			wantRef: "feature@1", wantState: "in-review",
		},
		"a closed issue goes to the closed state": {
			issue:   forge.Issue{Labels: []string{"workflow/feature@2", "status/in-review"}},
			wantRef: "feature@2", wantState: "done",
			wantAdd: []string{"status/done"}, wantRemove: []string{"status/in-review"},
		},
		"a closed issue loses its agent-state label": {
			issue:   forge.Issue{Labels: []string{"workflow/feature@2", "status/done", "ai/failed"}},
			wantRef: "feature@2", wantState: "done",
			wantRemove: []string{"ai/failed"},
		},
		"an open issue keeps its agent-state label": {
			issue:   forge.Issue{Open: true, Labels: []string{"workflow/feature@2", "status/in-progress", "ai/needs-input"}},
			wantRef: "feature@2", wantState: "in-progress",
		},
		"a status outside the workflow goes back to the card's column": {
			issue:   forge.Issue{Open: true, Labels: []string{"workflow/bug@1", "status/in-review"}},
			loc:     &Location{Board: "Bugs", Column: "In Progress"},
			wantRef: "bug@1", wantState: "in-progress",
			wantAdd: []string{"status/in-progress"}, wantRemove: []string{"status/in-review"},
			wantNote: "is not a status of workflow `bug@1`",
		},
		"a status outside the workflow with no card goes to the first state": {
			issue:   forge.Issue{Open: true, Labels: []string{"workflow/bug@1", "status/in-review"}},
			wantRef: "bug@1", wantState: "triage",
			wantAdd: []string{"status/triage"}, wantRemove: []string{"status/in-review"},
			wantNote: "stays in **Triage**",
		},
		"a workflow that is not enabled is skipped": {
			issue:    forge.Issue{Open: true, Labels: []string{"workflow/research"}},
			wantSkip: true, wantNote: "not enabled",
		},
		"a version missing from the catalog is skipped": {
			issue:    forge.Issue{Open: true, Labels: []string{"workflow/feature@9"}},
			wantSkip: true, wantNote: "does not exist",
		}, "an issue marked harness/ignore is left alone": {
			issue:    forge.Issue{Open: true, Labels: []string{"harness/ignore"}},
			wantSkip: true,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			d := Decide(tc.issue, tc.loc, "", cat, proj)
			if d.Skip != tc.wantSkip {
				t.Fatalf("Skip = %t, notes %v", d.Skip, d.Notes)
			}
			if tc.wantNote != "" && !strings.Contains(strings.Join(d.Notes, "\n"), tc.wantNote) {
				t.Errorf("notes %v do not mention %q", d.Notes, tc.wantNote)
			}
			if tc.wantSkip {
				return
			}
			if d.Workflow.String() != tc.wantRef || d.State.ID != tc.wantState {
				t.Errorf("got %s / %s, want %s / %s", d.Workflow, d.State.ID, tc.wantRef, tc.wantState)
			}
			if !reflect.DeepEqual(d.AddLabels, tc.wantAdd) {
				t.Errorf("AddLabels = %v, want %v", d.AddLabels, tc.wantAdd)
			}
			if !reflect.DeepEqual(d.RemoveLabels, tc.wantRemove) {
				t.Errorf("RemoveLabels = %v, want %v", d.RemoveLabels, tc.wantRemove)
			}
		})
	}
}

func newService(t *testing.T, mem *forge.Memory) *Service {
	t.Helper()
	cat, proj := fixture(t)
	return New(mem, cat, proj, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestSyncIssueWalksTheBoard(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	is := mem.AddIssue(1, true)
	if err := newService(t, mem).SyncLabels(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := newService(t, mem).SyncIssue(ctx, 1, "", true); err != nil {
		t.Fatal(err)
	}
	got, _ := mem.GetIssue(ctx, 1)
	if !got.HasLabel("workflow/feature@2") || !got.HasLabel("status/todo") {
		t.Fatalf("labels = %v", got.Labels)
	}
	if b, c := mem.Card(is.Number); b != "Feature" || c != "Todo" {
		t.Fatalf("card at %s/%s, want Feature/Todo", b, c)
	}

	// A human sets the next status: the exclusive label replaces the old one, the card follows.
	labels, _ := mem.ListLabels(ctx)
	for _, l := range labels {
		if l.Name == "status/in-review" {
			_ = mem.AddIssueLabels(ctx, 1, []string{l.Name})
		}
	}
	if _, err := newService(t, mem).SyncIssue(ctx, 1, "", true); err != nil {
		t.Fatal(err)
	}
	if b, c := mem.Card(is.Number); b != "Feature" || c != "In Review" {
		t.Fatalf("card at %s/%s, want Feature/In Review", b, c)
	}

	// Closing the issue (a merged "Closes #1") lands it in Done.
	mem.SetOpen(1, false)
	if _, err := newService(t, mem).SyncIssue(ctx, 1, "", true); err != nil {
		t.Fatal(err)
	}
	got, _ = mem.GetIssue(ctx, 1)
	if b, c := mem.Card(is.Number); c != "Done" || !got.HasLabel("status/done") || got.HasLabel("status/in-review") {
		t.Fatalf("card at %s/%s, labels %v", b, c, got.Labels)
	}
	if len(mem.Comments[1]) != 0 {
		t.Fatalf("no comment expected, got %v", mem.Comments[1])
	}
}

func TestSyncIssueIsIdempotent(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(1, true, "workflow/bug")
	if _, err := newService(t, mem).SyncIssue(ctx, 1, "", true); err != nil {
		t.Fatal(err)
	}
	res, err := newService(t, mem).SyncIssue(ctx, 1, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Changes) != 0 {
		t.Fatalf("second sync changed %v", res.Changes)
	}
	boards, _ := mem.ListBoards(ctx)
	if len(boards) != 1 || boards[0].Title != "Bugs" {
		t.Fatalf("want only the Bugs board, created once; got %+v", boards)
	}
}

func TestSyncIssueRevertsAnInvalidStatusWithAComment(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	is := mem.AddIssue(1, true, "workflow/bug")
	if err := newService(t, mem).SyncLabels(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := newService(t, mem).SyncIssue(ctx, 1, "", true); err != nil { // lands in Triage
		t.Fatal(err)
	}
	labels, _ := mem.ListLabels(ctx)
	for _, l := range labels {
		if l.Name == "status/in-review" { // not a bug status
			_ = mem.AddIssueLabels(ctx, 1, []string{l.Name})
		}
	}
	if _, err := newService(t, mem).SyncIssue(ctx, 1, "", true); err != nil {
		t.Fatal(err)
	}
	got, _ := mem.GetIssue(ctx, 1)
	if !got.HasLabel("status/triage") || got.HasLabel("status/in-review") {
		t.Fatalf("labels = %v", got.Labels)
	}
	if b, c := mem.Card(is.Number); b != "Bugs" || c != "Triage" {
		t.Fatalf("card at %s/%s", b, c)
	}
	if len(mem.Comments[1]) != 1 || !strings.Contains(mem.Comments[1][0], "is not a status of workflow") {
		t.Fatalf("comments = %v", mem.Comments[1])
	}
}

func TestReconcileRepairsACardMovedByHand(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	is := mem.AddIssue(1, true)
	if _, _, err := newService(t, mem).Reconcile(ctx, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	// Someone drags the card to Done without changing the label.
	boards, _ := mem.ListBoards(ctx)
	for _, b := range boards {
		if b.Title == "Feature" {
			_ = mem.MoveIssue(ctx, b.ID, is.Number, b.Column("Done").ID)
		}
	}
	synced, failed, err := newService(t, mem).Reconcile(ctx, time.Now().Add(-time.Hour))
	if err != nil || synced != 1 || failed != 0 {
		t.Fatalf("Reconcile = %d, %d, %v", synced, failed, err)
	}
	if _, c := mem.Card(is.Number); c != "Todo" {
		t.Fatalf("card in %s, want it back in Todo", c)
	}
}

func TestSkippedIssueCommentsOnlyWhenNotified(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(1, true, "workflow/research")
	if _, _, err := newService(t, mem).Reconcile(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(mem.Comments[1]) != 0 {
		t.Fatalf("reconcile must not repeat comments, got %v", mem.Comments[1])
	}
	if _, err := newService(t, mem).SyncIssue(ctx, 1, "", true); err != nil {
		t.Fatal(err)
	}
	if len(mem.Comments[1]) != 1 {
		t.Fatalf("an event on the issue must explain the skip, got %v", mem.Comments[1])
	}
}

func TestSyncLabelsCreatesExclusiveLabelsOnce(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(1, true, "status/todo") // exists, not exclusive yet
	for i := 0; i < 2; i++ {
		if err := newService(t, mem).SyncLabels(ctx); err != nil {
			t.Fatal(err)
		}
	}
	labels, _ := mem.ListLabels(ctx)
	byName := map[string]forge.Label{}
	for _, l := range labels {
		if _, dup := byName[l.Name]; dup {
			t.Fatalf("label %q created twice", l.Name)
		}
		byName[l.Name] = l
	}
	for _, name := range []string{"status/todo", "status/triage", "workflow/feature", "workflow/feature@1", "workflow/feature@2", "workflow/bug@1", "ai/needs-input"} {
		if !byName[name].Exclusive {
			t.Errorf("label %q missing or not exclusive", name)
		}
	}
}

func TestSharedStatusLabelNamesEveryColumnAndIsUpdated(t *testing.T) {
	ctx := context.Background()
	bugStates := states("triage", "in-progress", "done")
	bugStates[1].Column = "Fix"
	cat, err := workflow.NewCatalog(
		workflow.Workflow{Name: "feature", Version: 1, Board: "Feature", ClosedState: "done", States: states("todo", "in-progress", "done")},
		workflow.Workflow{Name: "feature", Version: 2, Board: "Feature", ClosedState: "done", States: states("todo", "in-progress", "done")},
		workflow.Workflow{Name: "bug", Version: 1, Board: "Bugs", ClosedState: "done", States: bugStates},
	)
	if err != nil {
		t.Fatal(err)
	}
	proj := project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 2, "bug": 1}}
	const want = "Status: Fix (bug), In Progress (feature)" // workflows in name order
	desc := map[string]string{}
	for _, l := range LabelSpecs(cat, proj) {
		desc[l.Name] = l.Description
	}
	if desc["status/in-progress"] != want {
		t.Errorf("shared label description = %q, want %q", desc["status/in-progress"], want)
	}
	if desc["status/todo"] != "Status: Todo" {
		t.Errorf("unshared label description = %q", desc["status/todo"])
	}

	// An existing label with the old description is updated.
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: "status/in-progress", Description: "Status: In Progress"}); err != nil {
		t.Fatal(err)
	}
	svc := New(mem, cat, proj, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := svc.SyncLabels(ctx); err != nil {
		t.Fatal(err)
	}
	labels, _ := mem.ListLabels(ctx)
	for _, l := range labels {
		if l.Name == "status/in-progress" && l.Description != want {
			t.Errorf("stored description = %q, want %q", l.Description, want)
		}
	}
}

func TestTransitionsAreEnforcedForHumans(t *testing.T) {
	ctx := context.Background()
	cat, err := workflow.NewCatalog(workflow.Workflow{
		Name: "feature", Version: 2, Board: "Feature", ClosedState: "done",
		States: states("todo", "in-progress", "in-review", "done"),
		Transitions: []workflow.Transition{
			{From: "todo", To: "in-progress", By: []string{"human"}},
			{From: "in-progress", To: "in-review", By: []string{"agent:implementer"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	proj := project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 2}}
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	is := mem.AddIssue(1, true)
	svc := func() *Service { return New(mem, cat, proj, slog.New(slog.NewTextHandler(io.Discard, nil))) }
	if err := svc().SyncLabels(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := svc().SyncIssue(ctx, 1, workflow.ActorHuman, true); err != nil { // Todo
		t.Fatal(err)
	}
	setStatus := func(name string) {
		labels, _ := mem.ListLabels(ctx)
		for _, l := range labels {
			if l.Name == name {
				_ = mem.AddIssueLabels(ctx, 1, []string{l.Name})
			}
		}
	}

	setStatus("status/in-review") // a human skipping In Progress
	if _, err := svc().SyncIssue(ctx, 1, workflow.ActorHuman, true); err != nil {
		t.Fatal(err)
	}
	got, _ := mem.GetIssue(ctx, 1)
	if _, c := mem.Card(is.Number); c != "Todo" || !got.HasLabel("status/todo") {
		t.Fatalf("card %s, labels %v: the change must be reverted", c, got.Labels)
	}
	if len(mem.Comments[1]) != 1 || !strings.Contains(mem.Comments[1][0], "Allowed next: `status/in-progress`") {
		t.Fatalf("comments = %v", mem.Comments[1])
	}

	setStatus("status/in-progress") // allowed
	if _, err := svc().SyncIssue(ctx, 1, workflow.ActorHuman, true); err != nil {
		t.Fatal(err)
	}
	if _, c := mem.Card(is.Number); c != "In Progress" {
		t.Fatalf("card in %s, want In Progress", c)
	}

	setStatus("status/in-review") // the bot's change after the agent: not checked again
	if _, err := svc().SyncIssue(ctx, 1, "", true); err != nil {
		t.Fatal(err)
	}
	if _, c := mem.Card(is.Number); c != "In Review" {
		t.Fatalf("card in %s, want In Review", c)
	}
}

func columnTitles(t *testing.T, mem *forge.Memory, board string) []string {
	t.Helper()
	boards, err := mem.ListBoards(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range boards {
		if b.Title == board {
			var out []string
			for _, c := range b.Columns {
				out = append(out, c.Title)
			}
			return out
		}
	}
	t.Fatalf("no board %q", board)
	return nil
}

func TestSyncBoardsPutsTheNewestVersionsColumnsInItsOrder(t *testing.T) {
	ctx := context.Background()
	cat, err := workflow.NewCatalog(
		workflow.Workflow{Name: "feature", Version: 4, Board: "Feature", ClosedState: "done", States: states("todo", "in-progress", "in-review", "done")},
		workflow.Workflow{Name: "feature", Version: 5, Board: "Feature", ClosedState: "done", States: states("refinement", "todo", "in-progress", "in-review", "done")},
	)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mem := forge.NewMemory(workflow.ExclusiveScopes)

	// The board as feature@4 made it, plus a column someone added by hand.
	v4 := project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 4}}
	if err := New(mem, cat, v4, log).SyncBoards(ctx); err != nil {
		t.Fatal(err)
	}
	boards, _ := mem.ListBoards(ctx)
	if _, err := mem.CreateColumn(ctx, boards[0].ID, "Icebox"); err != nil {
		t.Fatal(err)
	}
	if got := columnTitles(t, mem, "Feature"); !reflect.DeepEqual(got, []string{"Todo", "In Progress", "In Review", "Done", "Icebox"}) {
		t.Fatalf("feature@4 board = %v", got)
	}

	// Enabling feature@5 adds Refinement, in front; the hand-made column stays last.
	v5 := project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 5}}
	want := []string{"Refinement", "Todo", "In Progress", "In Review", "Done", "Icebox"}
	for round := 1; round <= 2; round++ {
		if err := New(mem, cat, v5, log).SyncBoards(ctx); err != nil {
			t.Fatal(err)
		}
		if got := columnTitles(t, mem, "Feature"); !reflect.DeepEqual(got, want) {
			t.Fatalf("round %d: board = %v, want %v", round, got, want)
		}
	}
	if specs := BoardSpecs(cat, v5); len(specs) != 1 || !reflect.DeepEqual(specs[0].Columns, want[:5]) {
		t.Fatalf("specs = %+v", specs)
	}
}

// architectureCatalog is feature@5 and feature@6 as far as the board needs them.
func architectureCatalog(t *testing.T) workflow.Catalog {
	t.Helper()
	cat, err := workflow.NewCatalog(
		workflow.Workflow{Name: "feature", Version: 5, Board: "Feature", ClosedState: "done", States: states("refinement", "todo", "in-progress", "in-review", "done")},
		workflow.Workflow{
			Name: "feature", Version: 6, Board: "Feature", ClosedState: "done", SplitState: "split",
			States: states("refinement", "architecture", "todo", "in-progress", "in-review", "split", "done"),
			Transitions: []workflow.Transition{
				{From: "refinement", To: "todo", By: []string{"human"}},
				{From: "refinement", To: "split", By: []string{"event:split_approved"}},
				{From: "split", To: "done", By: []string{"event:parts_done"}},
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

func TestTheArchitectureColumnAndLabelsComeWithFeature6(t *testing.T) {
	ctx := context.Background()
	cat := architectureCatalog(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	tests := []struct {
		name        string
		version     int
		wantColumns []string
		wantLabels  bool
	}{
		{name: "feature@5 only: no Architecture, no Split", version: 5, wantColumns: []string{"Refinement", "Todo", "In Progress", "In Review", "Done"}},
		{name: "feature@6: Architecture after Refinement, Split before Done", version: 6, wantColumns: []string{"Refinement", "Architecture", "Todo", "In Progress", "In Review", "Split", "Done"}, wantLabels: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			svc := New(mem, cat, project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": tt.version}}, log)
			if err := svc.SyncLabels(ctx); err != nil {
				t.Fatal(err)
			}
			if err := svc.SyncBoards(ctx); err != nil {
				t.Fatal(err)
			}
			if got := columnTitles(t, mem, "Feature"); !reflect.DeepEqual(got, tt.wantColumns) {
				t.Errorf("columns = %v, want %v", got, tt.wantColumns)
			}
			labels, _ := mem.ListLabels(ctx)
			has := map[string]bool{}
			for _, l := range labels {
				has[l.Name] = true
			}
			for _, name := range []string{"status/architecture", "status/split", "workflow/feature@6"} {
				if has[name] != tt.wantLabels {
					t.Errorf("label %s exists = %t, want %t", name, has[name], tt.wantLabels)
				}
			}
		})
	}
}

func TestAHumanCannotMoveATicketIntoOrOutOfSplit(t *testing.T) {
	ctx := context.Background()
	cat := architectureCatalog(t)
	proj := project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 6}}
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	svc := func() *Service { return New(mem, cat, proj, slog.New(slog.NewTextHandler(io.Discard, nil))) }
	if err := svc().SyncLabels(ctx); err != nil {
		t.Fatal(err)
	}
	is := mem.AddIssue(1, true, "workflow/feature@6", "status/refinement")
	if _, err := svc().SyncIssue(ctx, 1, "", true); err != nil {
		t.Fatal(err)
	}
	setStatus := func(name string) {
		labels, _ := mem.ListLabels(ctx)
		for _, l := range labels {
			if l.Name == name {
				_ = mem.AddIssueLabels(ctx, 1, []string{l.Name})
			}
		}
	}

	setStatus("status/split") // a human, by label: only the split_approved event may
	if _, err := svc().SyncIssue(ctx, 1, workflow.ActorHuman, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := mem.GetIssue(ctx, 1); !got.HasLabel("status/refinement") || got.HasLabel("status/split") {
		t.Fatalf("a human move into Split is reverted: %v", got.Labels)
	}

	setStatus("status/split") // the engine, after `/ai approve`: not checked
	if _, err := svc().SyncIssue(ctx, 1, "", true); err != nil {
		t.Fatal(err)
	}
	if _, c := mem.Card(is.Number); c != "Split" {
		t.Fatalf("card in %s, want Split", c)
	}

	setStatus("status/todo") // a human, out of Split
	if _, err := svc().SyncIssue(ctx, 1, workflow.ActorHuman, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := mem.GetIssue(ctx, 1); !got.HasLabel("status/split") || got.HasLabel("status/todo") {
		t.Fatalf("a human move out of Split is reverted: %v", got.Labels)
	}
	if _, c := mem.Card(is.Number); c != "Split" {
		t.Fatalf("card in %s, want Split", c)
	}
}

func TestATicketMigratedAheadGetsItsColumn(t *testing.T) {
	ctx := context.Background()
	cat, err := workflow.NewCatalog(
		workflow.Workflow{Name: "feature", Version: 4, Board: "Feature", ClosedState: "done", States: states("todo", "in-progress", "in-review", "done")},
		workflow.Workflow{Name: "feature", Version: 5, Board: "Feature", ClosedState: "done", States: states("refinement", "todo", "in-progress", "in-review", "done")},
	)
	if err != nil {
		t.Fatal(err)
	}
	v4 := project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 4}}
	svc := New(forge.NewMemory(workflow.ExclusiveScopes), cat, v4, slog.New(slog.NewTextHandler(io.Discard, nil)))
	mem := svc.t.(*forge.Memory)
	if err := svc.SyncLabels(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.SyncBoards(ctx); err != nil {
		t.Fatal(err)
	}
	if got := columnTitles(t, mem, "Feature"); !reflect.DeepEqual(got, []string{"Todo", "In Progress", "In Review", "Done"}) {
		t.Fatalf("a repository on feature@4 does not get feature@5's columns: %v", got)
	}

	is := mem.AddIssue(1, true, "workflow/feature@5", "status/refinement")
	if _, err := svc.SyncIssue(ctx, 1, "", true); err != nil {
		t.Fatal(err)
	}
	if b, c := mem.Card(is.Number); b != "Feature" || c != "Refinement" {
		t.Fatalf("card at %s/%s, want Feature/Refinement", b, c)
	}
}
