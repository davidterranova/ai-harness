package workflow

import (
	"os"
	"reflect"
	"testing"
)

func TestEngineMoves(t *testing.T) {
	cat, err := LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatalf("LoadCatalog: %v", err)
	}
	type move struct {
		Event, To string
		Design    bool
	}
	tests := []struct {
		ref   Ref
		from  string
		moves []move
	}{
		{Ref{"feature", 11}, "refinement", []move{{EventAutoApproved, "todo", false}, {EventAutoApproved, "architecture", true}}},
		{Ref{"feature", 11}, "architecture", []move{{EventAutoApproved, "todo", false}}},
		{Ref{"feature", 11}, "todo", []move{{EventAutoStarted, "in-progress", false}}},
		{Ref{"feature", 11}, "in-review", nil},
		{Ref{"feature", 9}, "refinement", nil}, // EC-6: no engine move before feature@11
		{Ref{"feature", 9}, "todo", nil},
		{Ref{"feature", 12}, "ux", nil},
		{Ref{"feature", 13}, "ux", []move{{EventAutoApproved, "todo", false}, {EventAutoApproved, "architecture", true}}},
		{Ref{"feature", 13}, "architecture", []move{{EventAutoApproved, "todo", false}}},
	}
	for _, tc := range tests {
		t.Run(tc.ref.String()+"/"+tc.from, func(t *testing.T) {
			w, ok := cat.Get(tc.ref)
			if !ok {
				t.Fatalf("no %s", tc.ref)
			}
			from, ok := w.StateByID(tc.from)
			if !ok {
				t.Fatalf("no state %s", tc.from)
			}
			var got []move
			for _, m := range w.EngineMoves(from) {
				got = append(got, move{m.Event, m.To.ID, m.Design})
			}
			if !reflect.DeepEqual(got, tc.moves) {
				t.Errorf("EngineMoves = %v, want %v", got, tc.moves)
			}
			for _, m := range w.EngineMoves(from) { // #664: only a move out of UX follows a person's answers
				if m.FromUX != (tc.from == "ux") {
					t.Errorf("move to %s: FromUX = %t", m.To.ID, m.FromUX)
				}
			}
		})
	}
}
