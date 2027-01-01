package workflow

import (
	"os"
	"reflect"
	"slices"
	"testing"
)

// AC-11 of #438: bug@2, as published, allows every transition of bug@1, and Confirm → Fix by the
// engine's `auto_approved` event.
func TestBug2ExtendsBug1(t *testing.T) {
	cat, err := LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	v1, ok1 := cat.Get(Ref{Name: "bug", Version: 1})
	v2, ok2 := cat.Get(Ref{Name: "bug", Version: 2})
	if !ok1 || !ok2 {
		t.Fatalf("bug@1 %t, bug@2 %t", ok1, ok2)
	}
	for _, tr := range v1.Transitions {
		for _, actor := range tr.By {
			if !v2.Allows(tr.From, tr.To, actor) {
				t.Errorf("bug@2 does not allow %s → %s by %s", tr.From, tr.To, actor)
			}
		}
	}
	if !v2.Allows("confirm", "in-progress", EventActor(EventAutoApproved)) || v1.Allows("confirm", "in-progress", EventActor(EventAutoApproved)) {
		t.Error("Confirm → Fix by event:auto_approved must be new in bug@2")
	}
	if !slices.EqualFunc(v1.States, v2.States, func(a, b State) bool { return a.ID == b.ID && a.Label == b.Label }) {
		t.Error("bug@2 has the states of bug@1")
	}
}

// FR-1, NFR-1, AC-20 of #552: feature@11, as published, is feature@10 plus Refinement → Architecture
// by `event:auto_approved`, with the same states, labels, columns and board; every published version
// validates (LoadCatalog validates each).
func TestFeature11ExtendsFeature10(t *testing.T) {
	cat, err := LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	v10, ok10 := cat.Get(Ref{Name: "feature", Version: 10})
	v11, ok11 := cat.Get(Ref{Name: "feature", Version: 11})
	if !ok10 || !ok11 {
		t.Fatalf("feature@10 %t, feature@11 %t", ok10, ok11)
	}
	if v11.Board != v10.Board || v11.ClosedState != v10.ClosedState || v11.SplitState != v10.SplitState {
		t.Errorf("feature@11 board %q, closed %q, split %q; feature@10 %q, %q, %q", v11.Board, v11.ClosedState, v11.SplitState, v10.Board, v10.ClosedState, v10.SplitState)
	}
	if !slices.EqualFunc(v10.States, v11.States, func(a, b State) bool {
		return a.ID == b.ID && a.Label == b.Label && a.Column == b.Column && (a.OnEnter == nil) == (b.OnEnter == nil) && (a.OnEnter == nil || *a.OnEnter == *b.OnEnter)
	}) {
		t.Errorf("feature@11 states %+v, feature@10 %+v", v11.States, v10.States)
	}
	added := Transition{From: "refinement", To: "architecture", By: []string{EventActor(EventAutoApproved)}}
	want := append(slices.Clone(v10.Transitions), added)
	if !slices.EqualFunc(v11.Transitions, want, func(a, b Transition) bool {
		return a.From == b.From && a.To == b.To && slices.Equal(a.By, b.By)
	}) {
		t.Errorf("feature@11 transitions = %+v,\nwant feature@10's plus %+v", v11.Transitions, added)
	}
	refinement, _ := v11.StateByID("refinement")
	if to, ok := v11.EventTarget(refinement, EventAutoApproved); !ok || to.ID != "todo" {
		t.Errorf("feature@11 first auto_approved target out of Refinement = %q, %t; want todo", to.ID, ok)
	}
}

// AC-1 of #664: feature@13, as published, is feature@12 plus `event:auto_approved` on UX → Todo and
// UX → Architecture, with the same states, labels, columns and board.
func TestFeature13ExtendsFeature12(t *testing.T) {
	cat, err := LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	v12, ok12 := cat.Get(Ref{Name: "feature", Version: 12})
	v13, ok13 := cat.Get(Ref{Name: "feature", Version: 13})
	if !ok12 || !ok13 {
		t.Fatalf("feature@12 %t, feature@13 %t", ok12, ok13)
	}
	want := v12
	want.Version = 13
	want.Transitions = slices.Clone(v12.Transitions)
	for i, tr := range want.Transitions {
		if tr.From == "ux" && (tr.To == "todo" || tr.To == "architecture") {
			want.Transitions[i].By = append(slices.Clone(tr.By), EventActor(EventAutoApproved))
		}
	}
	if !reflect.DeepEqual(v13, want) {
		t.Errorf("feature@13 = %+v,\nwant %+v", v13, want)
	}
}

// AC-1 of #838: feature@14, as published, is feature@13 plus a person's move from Architecture to UX.
func TestFeature14ExtendsFeature13(t *testing.T) {
	cat, err := LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	v13, ok13 := cat.Get(Ref{Name: "feature", Version: 13})
	v14, ok14 := cat.Get(Ref{Name: "feature", Version: 14})
	if !ok13 || !ok14 {
		t.Fatalf("feature@13 %t, feature@14 %t", ok13, ok14)
	}
	added := Transition{From: "architecture", To: "ux", By: []string{ActorHuman}}
	at := slices.IndexFunc(v14.Transitions, func(tr Transition) bool { return reflect.DeepEqual(tr, added) })
	if at < 0 {
		t.Fatalf("feature@14 lacks %+v", added)
	}
	got := v14
	got.Version = 13
	got.Transitions = slices.Delete(slices.Clone(v14.Transitions), at, at+1)
	if !reflect.DeepEqual(got, v13) {
		t.Errorf("feature@14 without its new move = %+v,\nwant %+v", got, v13)
	}
}

// TD-2 of #838: over the published versions, only a ticket in UX of feature@14 can return to its design
// state, and only there does `/ai ux` leave Architecture.
func TestReturnsToDesign(t *testing.T) {
	cat, err := LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range cat.All() {
		newer := w.Name == "feature" && w.Version >= 14
		for _, st := range w.States {
			design, ok := w.ReturnsToDesign(st)
			if want := newer && st.ID == "ux"; ok != want || (ok && design.ID != "architecture") {
				t.Errorf("%s, %s: returns to %q, %t; want %t", w.Ref(), st.ID, design.ID, ok, want)
			}
		}
		if design, ok := w.StateByID("architecture"); ok {
			if m, ok := w.MoveFor(design, VerbUX); ok != newer || (ok && m.To.ID != "ux") {
				t.Errorf("%s: /ai ux in Architecture goes to %q, %t; want %t", w.Ref(), m.To.ID, ok, newer)
			}
		}
	}
}

// FR-9, EC-18 of #438: under `auto`, a new ticket enters the state `/ai refine` leaves its first state
// for, when that state starts no agent; else its first state.
func TestEntryState(t *testing.T) {
	cat, err := LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		ref  Ref
		skip bool
		want string
	}{
		{Ref{Name: "feature", Version: 10}, true, "refinement"},
		{Ref{Name: "feature", Version: 10}, false, "backlog"},
		{Ref{Name: "feature", Version: 9}, true, "refinement"}, // its first state has an agent
		{Ref{Name: "bug", Version: 2}, true, "triage"},         // `/ai refine` does not leave Triage
	}
	for _, tt := range tests {
		w, ok := cat.Get(tt.ref)
		if !ok {
			t.Fatalf("%s is not in the catalog", tt.ref)
		}
		if got := w.EntryState(tt.skip).ID; got != tt.want {
			t.Errorf("%s, skip %t: entry %s, want %s", tt.ref, tt.skip, got, tt.want)
		}
	}
}
