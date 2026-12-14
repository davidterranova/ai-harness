package dispatch

import (
	"context"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestMergedPartCloses(t *testing.T) {
	tests := []struct {
		name     string
		pr       forge.PullRequest
		wantOpen bool
		wantDone bool
	}{
		{"merged into a parent branch", forge.PullRequest{Number: 901, Head: "ai/6-x", Base: "ai/5-parent", Merged: true}, false, true},
		{"merged into the default branch", forge.PullRequest{Number: 901, Head: "ai/6-x", Base: "main", Merged: true}, true, false},
		{"closed without a merge", forge.PullRequest{Number: 901, Head: "ai/6-x", Base: "ai/5-parent"}, true, false},
		{"linked to no ticket", forge.PullRequest{Number: 901, Head: "other", Base: "ai/5-parent", Merged: true}, true, false},
	}
	for _, tt := range tests {
		for _, via := range []string{"event", "reconcile"} {
			t.Run(tt.name+"/"+via, func(t *testing.T) {
				mem, pd := splitFixture(t)
				addPart(t, mem, 6, 5, true)
				mem.Pulls = append(mem.Pulls, tt.pr)
				ctx := context.Background()
				for i := 0; i < 2; i++ { // running it again changes nothing
					var err error
					if via == "event" {
						err = pd.AfterMerge(ctx, tt.pr.Number)
					} else {
						err = pd.CloseMerged(ctx)
					}
					if err != nil {
						t.Fatal(err)
					}
				}
				open, label := state(t, mem, 6)
				if open != tt.wantOpen {
					t.Errorf("part open = %t, want %t", open, tt.wantOpen)
				}
				if done := label == "status/done"; done != tt.wantDone {
					t.Errorf("part label = %q, done want %t", label, tt.wantDone)
				}
			})
		}
	}
}

func TestMergedPartChecksItsParent(t *testing.T) {
	mem, pd := splitFixture(t)
	addPart(t, mem, 6, 5, true)
	mem.Pulls = append(mem.Pulls, forge.PullRequest{Number: 901, Head: "ai/6-x", Base: "ai/5-parent", Merged: true})
	if err := pd.AfterMerge(context.Background(), 901); err != nil {
		t.Fatal(err)
	}
	if open, label := state(t, mem, 5); open || label != "status/done" {
		t.Fatalf("parent open=%t label=%q, want closed in done", open, label)
	}
}

func TestMergedNonPartIsUntouched(t *testing.T) {
	mem, pd := splitFixture(t)
	mem.AddIssue(7, true, "workflow/feature@6", "status/refinement") // not linked as a part
	mem.Pulls = append(mem.Pulls, forge.PullRequest{Number: 901, Head: "ai/7-x", Base: "ai/5-parent", Merged: true})
	if err := pd.AfterMerge(context.Background(), 901); err != nil {
		t.Fatal(err)
	}
	if open, label := state(t, mem, 7); !open || label != "status/refinement" {
		t.Fatalf("issue open=%t label=%q, want unchanged", open, label)
	}
}

func TestMergedClosedPartIsUntouched(t *testing.T) {
	mem, pd := splitFixture(t)
	addPart(t, mem, 6, 5, false)
	addPart(t, mem, 7, 5, true) // keeps the parent waiting
	mem.Pulls = append(mem.Pulls, forge.PullRequest{Number: 901, Head: "ai/6-x", Base: "ai/5-parent", Merged: true})
	if err := pd.AfterMerge(context.Background(), 901); err != nil {
		t.Fatal(err)
	}
	if _, label := state(t, mem, 6); label != "status/refinement" {
		t.Fatalf("label = %q, want unchanged", label)
	}
	if n := len(mem.Comments[6]); n != 0 {
		t.Fatalf("%d comment(s) on a closed part, want none", n)
	}
}
