package dispatch

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

const parentOf30 = "feature/30-issue-30"

// catchUpFixture is mergeFixture with two open parts of #5 (#7 and #8) whose branches hold the tip of
// the parent branch, and a second split ticket #30 with part #31, also up to date.
func catchUpFixture(t *testing.T) (*forge.Memory, PartsDone, *fakeCopy, []string) {
	t.Helper()
	mem, pd, fake := mergeFixture(t)
	b7 := addMergePart(t, mem, 7, 5, "status/in-progress", true)
	b8 := addMergePart(t, mem, 8, 5, "status/in-review", true)
	mem.AddIssue(30, true, "workflow/feature@7", "status/split")
	recordBranch(mem, 30, parentOf30)
	b31 := addMergePart(t, mem, 31, 30, "status/in-progress", true)
	for b, parent := range map[string]string{b7: parentOf5, b8: parentOf5, b31: parentOf30} {
		mem.MergeBranch(b, parent)
	}
	return mem, pd, fake, []string{b7, b8, b31}
}

// holdsTip fails the test unless the branch holds the tip of its parent branch.
func holdsTip(t *testing.T, mem *forge.Memory, branch, parent string) {
	t.Helper()
	ok, err := mem.BranchContains(context.Background(), branch, parent)
	if err != nil || !ok {
		t.Errorf("%s holds the tip of %s: %t, %v; want it to", branch, parent, ok, err)
	}
}

func movesOn(t *testing.T, mem *forge.Memory, branch string) {
	t.Helper()
	if _, err := mem.CommitToBranch(context.Background(), branch, "moved", map[string]string{"moved": branch + "x"}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestCatchUpWithEveryPartUpToDateMakesNoCopy(t *testing.T) {
	mem, pd, fake, _ := catchUpFixture(t)
	// An ignored ticket and a ticket with no recorded parent branch, both with a part behind.
	mem.AddIssue(40, true, "workflow/feature@7", "status/split", labelIgnore)
	recordBranch(mem, 40, "feature/40-issue-40")
	addMergePart(t, mem, 41, 40, "status/in-progress", true)
	mem.AddIssue(50, true, "workflow/feature@7", "status/split")
	addMergePart(t, mem, 51, 50, "status/in-progress", true)
	comments := len(mem.Comments[7]) + len(mem.Comments[8]) + len(mem.Comments[31])

	if err := pd.CatchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fake.opened != 0 || len(fake.pushed) != 0 || fake.discards != 0 {
		t.Fatalf("copies %d, pushed %v, discards %d: want no git work", fake.opened, fake.pushed, fake.discards)
	}
	if n := len(mem.Comments[7]) + len(mem.Comments[8]) + len(mem.Comments[31]); n != comments {
		t.Errorf("%d new comment(s), want none", n-comments)
	}
}

func TestCatchUpMergesThePartsLeftBehind(t *testing.T) {
	tests := []struct {
		name string
		// moved changes the repository so that parts are behind; it returns the branches that must be
		// merged into.
		moved func(t *testing.T, mem *forge.Memory, b []string) []string
	}{
		{
			// The merge of part #6 into the parent branch was never seen by sync-pull.
			name: "a lost merge event",
			moved: func(t *testing.T, mem *forge.Memory, b []string) []string {
				mem.MergeBranch(parentOf5, BranchName(6, "part 6"))
				return b[:2]
			},
		},
		{
			// A person pushed to the parent branch, or a fix round merged the trunk into it.
			name: "a person's push",
			moved: func(t *testing.T, mem *forge.Memory, b []string) []string {
				movesOn(t, mem, parentOf30)
				addMergePart(t, mem, 32, 30, "status/todo", false) // no branch yet: left out
				return b[2:]
			},
		},
		{
			// The part's own push of an earlier merge was refused, then allowed.
			name: "a part that never got the tip",
			moved: func(t *testing.T, mem *forge.Memory, b []string) []string {
				return []string{addMergePart(t, mem, 9, 5, "status/in-progress", true)}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, pd, fake, branches := catchUpFixture(t)
			want := tt.moved(t, mem, branches)
			if err := pd.CatchUp(context.Background()); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(fake.pushed, want) {
				t.Fatalf("pushed %v, want %v", fake.pushed, want)
			}
			for _, b := range append(branches, want...) {
				parent := parentOf5
				if b == branches[2] {
					parent = parentOf30
				}
				holdsTip(t, mem, b, parent)
			}
			if fake.opened != 1 || fake.closed != 1 {
				t.Errorf("working copies opened %d, removed %d; want one for the whole reconcile", fake.opened, fake.closed)
			}

			// The next reconcile finds every part up to date.
			opened := fake.opened
			if err := pd.CatchUp(context.Background()); err != nil {
				t.Fatal(err)
			}
			if fake.opened != opened || len(fake.pushed) != len(want) {
				t.Errorf("second reconcile: copies %d, pushed %v; want no more git work", fake.opened-opened, fake.pushed)
			}
		})
	}
}

func TestCatchUpMergesAPartOnceItsRunEnded(t *testing.T) {
	mem, pd, fake, branches := catchUpFixture(t)
	b7 := branches[0]
	ctx := context.Background()
	if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: labelWorking}); err != nil {
		t.Fatal(err)
	}
	if err := mem.AddIssueLabels(ctx, 7, []string{labelWorking}); err != nil {
		t.Fatal(err)
	}
	movesOn(t, mem, parentOf5)
	if err := pd.CatchUp(ctx); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(fake.pushed, b7) {
		t.Fatalf("pushed %v: a part an agent works on is left out", fake.pushed)
	}
	if err := mem.RemoveIssueLabel(ctx, 7, labelWorking); err != nil {
		t.Fatal(err)
	}
	if err := pd.CatchUp(ctx); err != nil {
		t.Fatal(err)
	}
	holdsTip(t, mem, b7, parentOf5)
}

func TestCatchUpNotesAConflictOnceForEachTip(t *testing.T) {
	mem, pd, fake, branches := catchUpFixture(t)
	fake.conflicts[branches[0]] = []string{"a.go"}
	movesOn(t, mem, parentOf5)
	for i := 0; i < 2; i++ {
		if err := pd.CatchUp(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if n := countWith(mem, 7, "ai-harness:parent-merge"); n != 1 {
		t.Fatalf("%d conflict comment(s) on #7 for one tip, want 1", n)
	}
	holdsTip(t, mem, branches[1], parentOf5)
}

// failingCompare fails to compare one branch with its parent branch.
type failingCompare struct {
	*forge.Memory
	branch string
}

func (f failingCompare) BranchContains(ctx context.Context, branch, other string) (bool, error) {
	if branch == f.branch {
		return false, errors.New("platform: 502")
	}
	return f.Memory.BranchContains(ctx, branch, other)
}

func TestCatchUpGoesOnAfterAFailure(t *testing.T) {
	tests := []struct {
		name     string
		fail     func(mem *forge.Memory, branches []string) Forge
		wantErr  string
		wantPush []int // indexes in the fixture's branches
	}{
		{
			name:     "the parts of one ticket cannot be listed",
			fail:     func(mem *forge.Memory, _ []string) Forge { return failingParts{mem, 5} },
			wantErr:  "#5",
			wantPush: []int{2},
		},
		{
			name:     "one part cannot be compared",
			fail:     func(mem *forge.Memory, b []string) Forge { return failingCompare{mem, b[0]} },
			wantErr:  "compare " + BranchName(7, "part 7"),
			wantPush: []int{1, 2},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, pd, fake, branches := catchUpFixture(t)
			movesOn(t, mem, parentOf5)
			movesOn(t, mem, parentOf30)
			pd.T = tt.fail(mem, branches)
			err := pd.CatchUp(context.Background())
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) || !strings.Contains(err.Error(), "platform: 502") {
				t.Fatalf("CatchUp = %v, want an error naming %q", err, tt.wantErr)
			}
			var want []string
			for _, i := range tt.wantPush {
				want = append(want, branches[i])
			}
			if !slices.Equal(fake.pushed, want) {
				t.Fatalf("pushed %v, want %v", fake.pushed, want)
			}
		})
	}
}

func TestCatchUpLogsItsCounts(t *testing.T) {
	mem, pd, fake, branches := catchUpFixture(t)
	movesOn(t, mem, parentOf5)
	fake.conflicts[branches[1]] = []string{"a.go"}
	addMergePart(t, mem, 9, 5, "status/in-progress", true, labelWorking)
	// #7 merged, #8 conflicting, #9 skipped, #31 up to date; #6's pull request is merged: skipped.
	wantCounts(t, pd, "tickets=2", "checked=3", "merged=1", "conflicting=1", "skipped=2", "failed_tickets=0")
}

// wantCounts runs the reconcile's catch-up and fails the test unless its log line gives the counts.
func wantCounts(t *testing.T, pd PartsDone, counts ...string) {
	t.Helper()
	var logs bytes.Buffer
	pd.Log = slog.New(slog.NewTextHandler(&logs, nil))
	if err := pd.CatchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
	var line string
	for _, l := range strings.Split(logs.String(), "\n") {
		if strings.Contains(l, "parts caught up with their parent branch") {
			line = l
		}
	}
	for _, want := range counts {
		if !strings.Contains(line, want) {
			t.Errorf("log line %q lacks %s", line, want)
		}
	}
}

// A part split again is reached through its parent's parts and as an open ticket: its own parts are
// still checked once.
func TestCatchUpGoesThroughAPartSplitAgainOnce(t *testing.T) {
	tests := []struct {
		name string
		// moved changes the repository; it returns the branches that must be merged into.
		moved  func(mem *forge.Memory, fake *fakeCopy, inner, b20, b21 string) []string
		counts []string
	}{
		{
			name:   "every part up to date",
			moved:  func(*forge.Memory, *fakeCopy, string, string, string) []string { return nil },
			counts: []string{"tickets=2", "checked=3", "merged=0", "conflicting=0", "skipped=1"},
		},
		{
			name: "the outer parent branch moved",
			moved: func(mem *forge.Memory, _ *fakeCopy, inner, b20, b21 string) []string {
				mem.MergeBranch(parentOf5, BranchName(6, "part 6"))
				return []string{inner, b20, b21}
			},
			counts: []string{"tickets=2", "checked=3", "merged=3", "conflicting=0", "skipped=1"},
		},
		{
			// The outer merge into the part split again conflicts: its own parts still get its new tip.
			name: "both parent branches moved and the outer merge conflicts",
			moved: func(mem *forge.Memory, fake *fakeCopy, inner, b20, b21 string) []string {
				mem.MergeBranch(parentOf5, BranchName(6, "part 6"))
				fake.conflicts[inner] = []string{"a.go"}
				mem.MergeBranch(inner, b20) // a person's push to the inner parent branch
				return []string{b20, b21}
			},
			counts: []string{"tickets=2", "checked=3", "merged=2", "conflicting=1", "skipped=1"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, pd, fake := mergeFixture(t)
			inner, b20, b21 := splitAgain(t, mem)
			mem.MergeBranch(inner, parentOf5)
			mem.MergeBranch(b20, inner)
			mem.MergeBranch(b21, inner)
			want := tt.moved(mem, fake, inner, b20, b21)
			wantCounts(t, pd, tt.counts...)
			if !slices.Equal(fake.pushed, want) {
				t.Fatalf("pushed %v, want %v", fake.pushed, want)
			}
			for _, b := range []string{b20, b21} {
				holdsTip(t, mem, b, inner)
			}
		})
	}
}

func TestCatchUpWithNoWorkingCopyStops(t *testing.T) {
	mem, pd, _, _ := catchUpFixture(t)
	movesOn(t, mem, parentOf5)
	movesOn(t, mem, parentOf30)
	calls := 0
	pd.Copy = func(context.Context) (MergeCopy, func(), error) {
		calls++
		return nil, nil, errors.New("clone: unreachable")
	}
	pd.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	err := pd.CatchUp(context.Background())
	if err == nil || !strings.Contains(err.Error(), "clone: unreachable") {
		t.Fatalf("CatchUp = %v, want the clone's error", err)
	}
	if calls != 1 {
		t.Errorf("clone tried %d time(s), want once for the reconcile", calls)
	}
}
