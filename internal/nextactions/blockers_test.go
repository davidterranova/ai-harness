package nextactions

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// partsFail is a forge whose ListBlockedBy or PartOf fails.
type partsFail struct {
	*forge.Memory
	blockers, partOf bool
}

func (f partsFail) ListBlockedBy(ctx context.Context, n int64) (forge.Blockers, error) {
	if f.blockers {
		return nil, errors.New("boom")
	}
	return f.Memory.ListBlockedBy(ctx, n)
}

func (f partsFail) PartOf(ctx context.Context, n int64) (int64, error) {
	if f.partOf {
		return 0, errors.New("boom")
	}
	return f.Memory.PartOf(ctx, n)
}

func TestWaitsFor(t *testing.T) {
	ctx := context.Background()
	w := decode(t, featureV6)
	tests := []struct {
		name       string
		state      string
		closed     bool
		part       bool
		blockers   []int64
		fail       partsFail
		want       []int64
		wantParent int64
		wantErr    bool
		wantUnread bool // the error wraps ErrBlockersUnread
	}{
		{name: "a part in Todo waits for its open blockers", state: "todo", part: true, blockers: []int64{21, 20, 30, 40}, want: []int64{20, 21}, wantParent: 5},
		{name: "a part with no blocker", state: "todo", part: true},
		{name: "a part whose blockers are closed or deleted", state: "todo", part: true, blockers: []int64{30, 40}},
		{name: "a part `/ai start` does not move", state: "in-progress", part: true, blockers: []int64{20}},
		{name: "a closed part", state: "todo", closed: true, part: true, blockers: []int64{20}},
		{name: "a ticket that is no part waits for its open blockers", state: "todo", blockers: []int64{21, 20, 30, 40}, want: []int64{20, 21}},
		{name: "a ticket that is no part with closed or deleted blockers", state: "todo", blockers: []int64{30, 40}},
		{name: "a ticket that is no part `/ai start` does not move", state: "in-progress", blockers: []int64{20}},
		{name: "blockers cannot be listed", state: "todo", part: true, fail: partsFail{blockers: true}, wantParent: 5, wantErr: true},
		{name: "the blockers of a ticket that is no part cannot be listed", state: "todo", fail: partsFail{blockers: true}, wantErr: true, wantUnread: true},
		{name: "the parent cannot be read", state: "todo", part: true, blockers: []int64{20}, fail: partsFail{partOf: true}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			mem.AddIssue(5, true)
			is := mem.AddIssue(8, !tt.closed)
			for _, n := range []int64{20, 21, 40} {
				mem.AddIssue(n, true)
			}
			mem.AddIssue(30, false)
			if tt.part {
				mem.LinkPart(8, 5)
			}
			for _, b := range tt.blockers {
				if err := mem.AddBlockedBy(ctx, 8, b); err != nil {
					t.Fatal(err)
				}
			}
			mem.DeleteIssue(40)
			st, _ := w.StateByID(tt.state)
			f := tt.fail
			f.Memory = mem

			parent, got, err := WaitsFor(ctx, f, is, w, st)

			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, want an error: %t", err, tt.wantErr)
			}
			if errors.Is(err, ErrBlockersUnread) != tt.wantUnread {
				t.Errorf("err = %v, wraps ErrBlockersUnread: want %t", err, tt.wantUnread)
			}
			if !slices.Equal(got.Local(), tt.want) || parent != tt.wantParent {
				t.Errorf("WaitsFor = #%d, %v; want #%d, %v", parent, got, tt.wantParent, tt.want)
			}
		})
	}
}

func TestBuildSaysWhatAPartWaitsFor(t *testing.T) {
	w := decode(t, featureV6)
	st, _ := w.StateByID("todo")
	waits := "⏳ It waits for #3, #4, the open issues that block it: `/ai start` moves it only once they are closed or the dependency is removed."
	if got := Build(Ticket{Workflow: w, State: st, Open: true, Blocked: Blocked{By: local(3, 4)}}); !strings.Contains(got, waits) {
		t.Errorf("block misses %q:\n%s", waits, got)
	}
	if got := Build(Ticket{Workflow: w, State: st, Open: true}); strings.Contains(got, "⏳") {
		t.Errorf("a ticket that waits for nothing says it waits:\n%s", got)
	}
}

func TestRefs(t *testing.T) {
	for _, tt := range []struct {
		in   []int64
		want string
	}{{nil, ""}, {[]int64{3}, "#3"}, {[]int64{3, 12}, "#3, #12"}} {
		if got := Refs(tt.in); got != tt.want {
			t.Errorf("Refs(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// local are open blockers of the ticket's own repository.
func local(numbers ...int64) forge.Blockers {
	var out forge.Blockers
	for _, n := range numbers {
		out = append(out, forge.Blocker{Number: n, Open: true})
	}
	return out
}

// #801: a blocker of another repository counts by the state in the list, whatever the local issue of its
// number is, and one that cannot be read counts as open.
func TestOpenBlockersElsewhere(t *testing.T) {
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(8, true)
	mem.AddIssue(20, false)
	mem.AddIssue(21, true)
	mem.SetBlockedElsewhere(8,
		forge.Blocker{Repo: "o/other", Number: 20, Open: true}, // #20 is closed here
		forge.Blocker{Repo: "o/other", Number: 21},             // #21 is open here
		forge.Blocker{Repo: "o/other", Number: 99, Open: true}, // no #99 here
		forge.Blocker{Open: true})

	got, err := OpenBlockers(context.Background(), mem, 8)

	if want := "o/other#20, o/other#99, a blocker that the bot's token cannot read"; err != nil || got.String() != want {
		t.Errorf("open blockers = %q, %v; want %q", got, err, want)
	}
}
