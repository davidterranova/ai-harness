package boardsync

import (
	"reflect"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// backlogFixture is feature@9, feature@10 (Backlog first, on status/triage) and bug@1 (Triage).
func backlogFixture(t *testing.T) (workflow.Catalog, project.Config) {
	t.Helper()
	v9 := states("refinement", "architecture", "todo", "in-progress", "in-review", "split", "done")
	v10 := append([]workflow.State{{ID: "backlog", Label: "status/triage", Column: "Backlog"}}, v9...)
	cat, err := workflow.NewCatalog(
		workflow.Workflow{Name: "feature", Version: 9, Board: "Feature", ClosedState: "done", States: v9},
		workflow.Workflow{Name: "feature", Version: 10, Board: "Feature", ClosedState: "done", States: v10},
		workflow.Workflow{Name: "bug", Version: 1, Board: "Bugs", ClosedState: "done", States: states("triage", "in-progress", "done")},
	)
	if err != nil {
		t.Fatal(err)
	}
	return cat, project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 10, "bug": 1}}
}

// AC-1, AC-15 (FR-3, NFR-1): a new ticket waits in Backlog; a feature@9 ticket keeps its state.
func TestNewTicketWaitsInBacklog(t *testing.T) {
	cat, proj := backlogFixture(t)
	tests := map[string]struct {
		issue     forge.Issue
		wantRef   string
		wantState string
	}{
		"a new issue":                       {issue: forge.Issue{Open: true}, wantRef: "feature@10", wantState: "backlog"},
		"a bare template label":             {issue: forge.Issue{Open: true, Labels: []string{"workflow/feature"}}, wantRef: "feature@10", wantState: "backlog"},
		"a feature@9 ticket stays":          {issue: forge.Issue{Open: true, Labels: []string{"workflow/feature@9", "status/refinement"}}, wantRef: "feature@9", wantState: "refinement"},
		"a feature@9 ticket with no status": {issue: forge.Issue{Open: true, Labels: []string{"workflow/feature@9"}}, wantRef: "feature@9", wantState: "refinement"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			d := Decide(tc.issue, nil, cat, proj)
			if d.Skip || d.Workflow.String() != tc.wantRef || d.State.ID != tc.wantState {
				t.Fatalf("got %s / %s (skip %t, notes %v), want %s / %s", d.Workflow, d.State.ID, d.Skip, d.Notes, tc.wantRef, tc.wantState)
			}
			if tc.wantState == "backlog" && d.State.Label != "status/triage" {
				t.Errorf("Backlog label = %q", d.State.Label)
			}
		})
	}
}

// AC-9 (FR-9, EC-5): the Feature board shows Backlog first, then the columns of feature@9.
func TestFeatureBoardGetsBacklogFirst(t *testing.T) {
	cat, proj := backlogFixture(t)
	want := []string{"Backlog", "Refinement", "Architecture", "Todo", "In Progress", "In Review", "Split", "Done"}
	for _, b := range BoardSpecs(cat, proj) {
		if b.Title == "Feature" {
			if !reflect.DeepEqual(b.Columns, want) {
				t.Errorf("Feature columns = %v, want %v", b.Columns, want)
			}
			return
		}
	}
	t.Fatal("no Feature board")
}

// AC-10 (FR-10): status/triage names both its uses.
func TestTriageLabelNamesBacklogAndTriage(t *testing.T) {
	cat, proj := backlogFixture(t)
	for _, l := range LabelSpecs(cat, proj) {
		if l.Name == "status/triage" {
			if want := "Status: Triage (bug), Backlog (feature)"; l.Description != want {
				t.Errorf("description = %q, want %q", l.Description, want)
			}
			return
		}
	}
	t.Fatal("no status/triage label")
}
