package main

import (
	"os"
	"slices"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// TestPublishedDefinitionsOfTheArchitect reads the real harness/ directory, as `harness validate`
// does, and checks the architect and feature@6 (AC-1, AC-3, AC-58).
func TestPublishedDefinitionsOfTheArchitect(t *testing.T) {
	cat, err := workflow.LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	agents, err := agent.Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	if err := checkAgentsExist(cat, agents); err != nil {
		t.Fatalf("validate: %v", err)
	}

	a, err := agents.Agent("architect")
	if err != nil || !a.CanDesign || a.CanRefine {
		t.Fatalf("architect = %+v, %v", a, err)
	}
	refiner, _ := agents.Agent("refiner")
	if !slices.Equal(a.Allow, refiner.Allow) || !slices.Equal(a.Deny, refiner.Deny) {
		t.Errorf("the architect has the refiner's tools and denials:\nallow %v / %v\ndeny %v / %v", a.Allow, refiner.Allow, a.Deny, refiner.Deny)
	}
	if a.MaxTurns != 40 || a.Timeout.Minutes() != 20 {
		t.Errorf("limits = %d turns, %s", a.MaxTurns, a.Timeout)
	}

	w, ok := cat.Get(workflow.Ref{Name: "feature", Version: 6})
	if !ok {
		t.Fatal("feature@6 is not published")
	}
	var ids []string
	for _, s := range w.States {
		ids = append(ids, s.ID)
	}
	if want := []string{"refinement", "architecture", "todo", "in-progress", "in-review", "split", "done"}; !slices.Equal(ids, want) {
		t.Fatalf("states = %v, want %v", ids, want)
	}
	if st, _ := w.StateByID("architecture"); st.Label != "status/architecture" || st.Column != "Architecture" || st.OnEnter == nil || st.OnEnter.Agent != "architect" {
		t.Errorf("architecture = %+v", st)
	}
	if st, _ := w.StateByID("split"); w.SplitState != "split" || st.Label != "status/split" || st.Column != "Split" || st.OnEnter != nil {
		t.Errorf("split state %q = %+v", w.SplitState, st)
	}

	v5, _ := cat.Get(workflow.Ref{Name: "feature", Version: 5})
	for _, tr := range v5.Transitions {
		for _, by := range tr.By {
			if !w.Allows(tr.From, tr.To, by) {
				t.Errorf("feature@6 drops the feature@5 transition %s → %s by %s", tr.From, tr.To, by)
			}
		}
	}
	tests := []struct {
		from, to, actor string
		want            bool
	}{
		{"refinement", "architecture", workflow.ActorHuman, true},
		{"architecture", "todo", workflow.ActorHuman, true},
		{"architecture", "refinement", workflow.ActorHuman, true},
		{"todo", "architecture", workflow.ActorHuman, true},
		{"refinement", "split", workflow.EventActor("split_approved"), true},
		{"architecture", "split", workflow.EventActor("split_approved"), true},
		{"split", "done", workflow.EventActor("parts_done"), true},
		{"refinement", "split", workflow.ActorHuman, false},
		{"architecture", "split", workflow.ActorHuman, false},
		{"split", "done", workflow.ActorHuman, false},
		{"split", "todo", workflow.ActorHuman, false},
		{"architecture", "in-progress", workflow.ActorHuman, false},
	}
	for _, tc := range tests {
		if got := w.Allows(tc.from, tc.to, tc.actor); got != tc.want {
			t.Errorf("Allows(%s, %s, %s) = %t, want %t", tc.from, tc.to, tc.actor, got, tc.want)
		}
	}

	for _, old := range []int{4, 5} {
		if prior, ok := cat.Get(workflow.Ref{Name: "feature", Version: old}); !ok || prior.SplitState != "" {
			t.Errorf("feature@%d keeps its rules: split state %q", old, prior.SplitState)
		}
	}
}
