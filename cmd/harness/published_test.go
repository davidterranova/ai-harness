package main

import (
	"os"
	"slices"
	"strings"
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

// TestPublishedFeature7 reads the real harness/ directory: feature@7 is feature@6 except that a split
// ticket moves from Split to In Review when its parts are done, and the older versions keep their rules.
func TestPublishedFeature7(t *testing.T) {
	cat, err := workflow.LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	v6, ok6 := cat.Get(workflow.Ref{Name: "feature", Version: 6})
	v7, ok7 := cat.Get(workflow.Ref{Name: "feature", Version: 7})
	if !ok6 || !ok7 {
		t.Fatal("feature@6 and feature@7 must be published")
	}
	partsDone := workflow.EventActor(workflow.EventPartsDone)
	if !v7.Allows("split", "in-review", partsDone) || v7.Allows("split", "done", partsDone) {
		t.Error("feature@7 moves split → in-review by parts_done, and not split → done")
	}
	for _, tr := range v6.Transitions {
		if tr.From == "split" && tr.To == "done" {
			continue
		}
		for _, by := range tr.By {
			if !v7.Allows(tr.From, tr.To, by) {
				t.Errorf("feature@7 drops the feature@6 transition %s → %s by %s", tr.From, tr.To, by)
			}
		}
	}
	if len(v7.Transitions) != len(v6.Transitions) || len(v7.States) != len(v6.States) {
		t.Errorf("feature@7 has %d states and %d transitions, feature@6 %d and %d", len(v7.States), len(v7.Transitions), len(v6.States), len(v6.Transitions))
	}
	for _, v := range []int{4, 5, 6} {
		if w, _ := cat.Get(workflow.Ref{Name: "feature", Version: v}); w.KeepsParentBranch() {
			t.Errorf("feature@%d keeps no parent branch", v)
		}
	}
	if !v7.KeepsParentBranch() {
		t.Error("feature@7 keeps a parent branch")
	}
}

// TestPublishedFeature8 reads the real harness/ directory: feature@8 is feature@7 plus a move from
// In Review to Split that only the engine makes (fix_part_opened); feature@4 to feature@7 have none.
func TestPublishedFeature8(t *testing.T) {
	cat, err := workflow.LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	v7, ok7 := cat.Get(workflow.Ref{Name: "feature", Version: 7})
	v8, ok8 := cat.Get(workflow.Ref{Name: "feature", Version: 8})
	if !ok7 || !ok8 {
		t.Fatal("feature@7 and feature@8 must be published")
	}
	event := workflow.EventActor(workflow.EventFixPartOpened)
	if !v8.Allows("in-review", "split", event) {
		t.Error("feature@8 moves in-review → split by fix_part_opened")
	}
	for _, actor := range []string{workflow.ActorHuman, workflow.AgentActor("reviewer")} {
		if v8.Allows("in-review", "split", actor) {
			t.Errorf("feature@8 must not let %s move in-review → split", actor)
		}
	}
	if !v8.Allows("in-review", "in-progress", workflow.ActorHuman) {
		t.Error("feature@8 keeps in-review → in-progress")
	}
	for _, tr := range v7.Transitions {
		for _, by := range tr.By {
			if !v8.Allows(tr.From, tr.To, by) {
				t.Errorf("feature@8 drops the feature@7 transition %s → %s by %s", tr.From, tr.To, by)
			}
		}
	}
	if len(v8.Transitions) != len(v7.Transitions)+1 || len(v8.States) != len(v7.States) {
		t.Errorf("feature@8 has %d states and %d transitions, feature@7 %d and %d", len(v8.States), len(v8.Transitions), len(v7.States), len(v7.Transitions))
	}
	if !v8.KeepsParentBranch() {
		t.Error("feature@8 keeps a parent branch")
	}
	for v := 4; v <= 7; v++ {
		w, _ := cat.Get(workflow.Ref{Name: "feature", Version: v})
		review, _ := w.StateByID("in-review")
		if _, ok := w.FixPartTarget(review); ok && v != 8 {
			t.Errorf("feature@%d has no fix part", v)
		}
	}
	review, _ := v8.StateByID("in-review")
	if to, ok := v8.FixPartTarget(review); !ok || to.ID != "split" {
		t.Errorf("feature@8 FixPartTarget = %q, %t", to.ID, ok)
	}
}

// TestPublishedFeature9 reads the real harness/ directory: feature@9 is feature@8 plus a move from
// Refinement to Architecture by the design_required event; feature@4 to feature@8 have none.
func TestPublishedFeature9(t *testing.T) {
	cat, err := workflow.LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	v8, ok8 := cat.Get(workflow.Ref{Name: "feature", Version: 8})
	v9, ok9 := cat.Get(workflow.Ref{Name: "feature", Version: 9})
	if !ok8 || !ok9 {
		t.Fatal("feature@8 and feature@9 must be published")
	}
	if !v9.Allows("refinement", "architecture", workflow.EventActor(workflow.EventDesignRequired)) {
		t.Error("feature@9 moves refinement → architecture by design_required")
	}
	if !v9.Allows("refinement", "architecture", workflow.ActorHuman) || !v9.Allows("architecture", "todo", workflow.ActorHuman) {
		t.Error("feature@9 keeps the human moves refinement → architecture and architecture → todo")
	}
	for _, tr := range v8.Transitions {
		for _, by := range tr.By {
			if !v9.Allows(tr.From, tr.To, by) {
				t.Errorf("feature@9 drops the feature@8 transition %s → %s by %s", tr.From, tr.To, by)
			}
		}
	}
	if len(v9.Transitions) != len(v8.Transitions)+1 || len(v9.States) != len(v8.States) {
		t.Errorf("feature@9 has %d states and %d transitions, feature@8 %d and %d", len(v9.States), len(v9.Transitions), len(v8.States), len(v8.Transitions))
	}
	for i, st := range v8.States {
		if got := v9.States[i]; got.ID != st.ID || got.Label != st.Label || got.Column != st.Column {
			t.Errorf("feature@9 state %d = %+v, feature@8 %+v", i, v9.States[i], st)
		}
	}
	for v := 4; v <= 8; v++ {
		w, _ := cat.Get(workflow.Ref{Name: "feature", Version: v})
		refinement, _ := w.StateByID("refinement")
		if _, ok := w.DesignRequiredTarget(refinement); ok {
			t.Errorf("feature@%d has no design_required move", v)
		}
	}
	refinement, _ := v9.StateByID("refinement")
	if to, ok := v9.DesignRequiredTarget(refinement); !ok || to.ID != "architecture" {
		t.Errorf("feature@9 DesignRequiredTarget = %q, %t", to.ID, ok)
	}
}

// TestPublishedFeature10 reads the real harness/ directory: feature@10 is feature@9 with Backlog
// first, the moves out of and back to Backlog, and the moves of the `auto` involvement level (AC-8).
func TestPublishedFeature10(t *testing.T) {
	cat, err := workflow.LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	v9, ok9 := cat.Get(workflow.Ref{Name: "feature", Version: 9})
	v10, ok10 := cat.Get(workflow.Ref{Name: "feature", Version: 10})
	if !ok9 || !ok10 {
		t.Fatal("feature@9 and feature@10 must be published")
	}
	if first := v10.FirstState(); first.ID != "backlog" || first.Label != "status/triage" || first.Column != "Backlog" || first.OnEnter != nil {
		t.Errorf("feature@10 first state = %+v, want Backlog (status/triage) with no agent", first)
	}
	if len(v10.States) != len(v9.States)+1 {
		t.Fatalf("feature@10 has %d states, feature@9 %d", len(v10.States), len(v9.States))
	}
	for i, st := range v9.States {
		got := v10.States[i+1]
		if got.ID != st.ID || got.Label != st.Label || got.Column != st.Column || (got.OnEnter == nil) != (st.OnEnter == nil) ||
			(got.OnEnter != nil && *got.OnEnter != *st.OnEnter) {
			t.Errorf("feature@10 state %d = %+v, feature@9 %+v", i+1, got, st)
		}
	}
	for _, tr := range v9.Transitions {
		for _, by := range tr.By {
			if !v10.Allows(tr.From, tr.To, by) {
				t.Errorf("feature@10 drops the feature@9 transition %s → %s by %s", tr.From, tr.To, by)
			}
		}
	}
	added := []struct{ from, to, by string }{
		{"backlog", "refinement", workflow.ActorHuman},
		{"backlog", "architecture", workflow.ActorHuman},
		{"todo", "backlog", workflow.ActorHuman},
		{"refinement", "todo", workflow.EventActor(workflow.EventAutoApproved)},
		{"architecture", "todo", workflow.EventActor(workflow.EventAutoApproved)},
		{"todo", "in-progress", workflow.EventActor(workflow.EventAutoStarted)},
	}
	for _, a := range added {
		if !v10.Allows(a.from, a.to, a.by) {
			t.Errorf("feature@10 does not allow %s → %s by %s", a.from, a.to, a.by)
		}
		if v9.Allows(a.from, a.to, a.by) {
			t.Errorf("feature@9 allows %s → %s by %s", a.from, a.to, a.by)
		}
	}
}

// TestPublishedBug2 reads the real harness/ directory: bug@2 is bug@1 plus Confirm → Fix by
// `event:auto_approved` (AC-11 of the third part of #422).
func TestPublishedBug2(t *testing.T) {
	cat, err := workflow.LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	v1, ok1 := cat.Get(workflow.Ref{Name: "bug", Version: 1})
	v2, ok2 := cat.Get(workflow.Ref{Name: "bug", Version: 2})
	if !ok1 || !ok2 {
		t.Fatal("bug@1 and bug@2 must be published")
	}
	if len(v2.States) != len(v1.States) || v2.ClosedState != v1.ClosedState || v2.Board != v1.Board {
		t.Fatalf("bug@2 has %d states, closed %q, board %q; bug@1 %d, %q, %q", len(v2.States), v2.ClosedState, v2.Board, len(v1.States), v1.ClosedState, v1.Board)
	}
	for i, st := range v1.States {
		if got := v2.States[i]; got.ID != st.ID || got.Label != st.Label || got.Column != st.Column {
			t.Errorf("bug@2 state %d = %+v, bug@1 %+v", i, got, st)
		}
	}
	n1, n2 := 0, 0
	for _, tr := range v1.Transitions {
		n1 += len(tr.By)
		for _, by := range tr.By {
			if !v2.Allows(tr.From, tr.To, by) {
				t.Errorf("bug@2 drops the bug@1 transition %s → %s by %s", tr.From, tr.To, by)
			}
		}
	}
	for _, tr := range v2.Transitions {
		n2 += len(tr.By)
	}
	auto := workflow.EventActor(workflow.EventAutoApproved)
	if !v2.Allows("confirm", "in-progress", auto) || v1.Allows("confirm", "in-progress", auto) {
		t.Error("confirm → in-progress by event:auto_approved: want it in bug@2 only")
	}
	if n2 != n1+1 {
		t.Errorf("bug@2 has %d actor moves, bug@1 %d: want exactly one more", n2, n1)
	}
}

// TestPublishedAutoMovesNeverMergeNorClose reads the real harness/ directory: in every published
// version, no move by an `event:auto_*` actor leads to the closed state or out of In Review, so the
// engine never merges nor moves a ticket to Done by itself, at any involvement level (FR-9, AC-6).
func TestPublishedAutoMovesNeverMergeNorClose(t *testing.T) {
	cat, err := workflow.LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	autoMoves := 0
	for _, w := range cat.All() {
		for _, tr := range w.Transitions {
			for _, by := range tr.By {
				if !strings.HasPrefix(by, workflow.EventActor("auto_")) {
					continue
				}
				autoMoves++
				if tr.To == w.ClosedState || tr.From == "in-review" {
					t.Errorf("%s@%d: %s → %s by %s; the engine must never close a ticket nor move it out of review by itself",
						w.Name, w.Version, tr.From, tr.To, by)
				}
			}
		}
	}
	if autoMoves == 0 {
		t.Error("no published version has an event:auto_* move: the test checks nothing")
	}
}

// TestPublishedModelAliases reads the real harness/claude.yaml: each alias that `--model` and the
// agent definitions name resolves to its model id.
func TestPublishedModelAliases(t *testing.T) {
	agents, err := agent.Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct{ alias, want string }{
		{"fast", "claude-haiku-5-5"},
		{"default", "claude-sonnet-5-5"},
		{"strong", "claude-opus-5-5"},
		{"xstrong", "claude-fable-5-2"},
	}
	for _, tc := range tests {
		if got, err := agents.ResolveModel(tc.alias); err != nil || got != tc.want {
			t.Errorf("ResolveModel(%q) = %q, %v; want %q", tc.alias, got, err, tc.want)
		}
	}
	if n := len(agents.Claude.Models); n != len(tests) {
		t.Errorf("claude.yaml has %d aliases, the test checks %d", n, len(tests))
	}
}
