package workflow

import (
	"os"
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
