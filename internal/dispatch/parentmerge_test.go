package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// fakeCopy is a working copy whose branches merge, conflict, or fail as the test sets.
type fakeCopy struct {
	mem       *forge.Memory
	contains  map[string]bool     // the branch already holds its parent branch
	conflicts map[string][]string // the merge into the branch conflicts in these files
	gone      map[string]bool     // the branch is deleted from the remote when it is fetched
	fetchErr  map[string]error    // fetching this branch fails; the branch stays on the remote
	pushErr   map[string]error
	base      map[string]string // the parent branch prepared with each branch
	pushed    []string
	discards  int
	opened    int
	closed    int
	// onlyMerges and mergesErr are returned by OnlyMergesBase; checked are its arguments.
	onlyMerges bool
	mergesErr  error
	checked    []string
}

func (f *fakeCopy) OnlyMergesBase(_ context.Context, branch, base, from, head string, own ...string) (bool, error) {
	f.checked = append(f.checked, strings.Join(append([]string{branch, base, from, head}, own...), " "))
	return f.onlyMerges, f.mergesErr
}

func newFakeCopy(mem *forge.Memory) *fakeCopy {
	return &fakeCopy{mem: mem, contains: map[string]bool{}, conflicts: map[string][]string{}, gone: map[string]bool{},
		fetchErr: map[string]error{}, pushErr: map[string]error{}, base: map[string]string{}}
}

func (f *fakeCopy) open(context.Context) (MergeCopy, func(), error) {
	f.opened++
	return f, func() { f.closed++ }, nil
}

// PrepareBranch behaves as gitops.Repo.PrepareBranch: only a failed fetch of the base is an error; a
// branch that is gone, or whose fetch fails, is reported as missing.
func (f *fakeCopy) PrepareBranch(_ context.Context, branch, base string) (bool, error) {
	if err := f.fetchErr[base]; err != nil {
		return false, err
	}
	f.base[branch] = base
	if f.gone[branch] {
		// Deleted from the remote after the pass saw it.
		f.mem.RemoveBranch(branch)
		return false, nil
	}
	return f.fetchErr[branch] == nil, nil
}

func (f *fakeCopy) MergeBase(_ context.Context, branch, _ string) (gitops.MergeResult, error) {
	if c := f.conflicts[branch]; len(c) > 0 {
		return gitops.MergeResult{Conflicts: c}, nil
	}
	if f.contains[branch] {
		return gitops.MergeResult{}, nil
	}
	return gitops.MergeResult{Merged: true}, nil
}

func (f *fakeCopy) Discard(context.Context) error { f.discards++; return nil }

// HeadCommit is the head of the branch last pushed, as the memory forge has it.
func (f *fakeCopy) HeadCommit(ctx context.Context) (string, error) {
	return f.mem.BranchHead(ctx, f.last())
}

// last is the branch last pushed.
func (f *fakeCopy) last() string {
	if len(f.pushed) == 0 {
		return ""
	}
	return f.pushed[len(f.pushed)-1]
}

func (f *fakeCopy) Push(_ context.Context, branch string) error {
	if err := f.pushErr[branch]; err != nil {
		return err
	}
	f.pushed = append(f.pushed, branch)
	f.contains[branch] = true
	// The pushed merge is a new tip of the branch, which holds the parent branch's.
	f.mem.MergeBranch(branch, f.base[branch])
	return nil
}

const parentOf5 = "feature/5-issue-5"

// mergeFixture is ticket #5 on feature@7, split, with its parent branch recorded and on the remote.
// Part #6's pull request #901 merged into it.
func mergeFixture(t *testing.T) (*forge.Memory, PartsDone, *fakeCopy) {
	t.Helper()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	ctx := context.Background()
	for _, name := range []string{"status/refinement", "status/todo", "status/in-progress", "status/in-review", "status/split", "status/done", "workflow/feature@7", labelIgnore} {
		if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	mem.AddIssue(5, true, "workflow/feature@7", "status/split")
	recordBranch(mem, 5, parentOf5)
	addMergePart(t, mem, 6, 5, "status/in-progress", true)
	mem.Pulls = append(mem.Pulls, forge.PullRequest{Number: 901, Head: BranchName(6, "part 6"), Base: parentOf5, Merged: true})
	fake := newFakeCopy(mem)
	pd := PartsDone{T: mem, Catalog: featureV7(t), Copy: fake.open, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	return mem, pd, fake
}

func recordBranch(mem *forge.Memory, ticket int64, branch string) {
	mem.AddComment(ticket, mem.Bot, fmt.Sprintf("the parent branch is `%s`.\n\n"+parentBranchMarker, branch, ticket, branch))
	mem.SetFile(branch, PlanPath(ticket), "plan")
}

// addMergePart adds an open part of parent in the given state, with its branch on the remote when
// withBranch is set.
func addMergePart(t *testing.T, mem *forge.Memory, number, parent int64, status string, withBranch bool, labels ...string) string {
	t.Helper()
	mem.AddIssue(number, true, append([]string{"workflow/feature@7", status}, labels...)...)
	mem.SetTitle(number, fmt.Sprintf("part %d", number))
	mem.LinkPart(number, parent)
	branch := BranchName(number, fmt.Sprintf("part %d", number))
	if withBranch {
		mem.SetFile(branch, "work.txt", "work")
	}
	return branch
}

func TestAPartsMergeIsMergedIntoTheOtherParts(t *testing.T) {
	mem, pd, fake := mergeFixture(t)
	b7 := addMergePart(t, mem, 7, 5, "status/in-progress", true)
	b8 := addMergePart(t, mem, 8, 5, "status/in-review", true)
	b9 := addMergePart(t, mem, 9, 5, "status/todo", false)                       // no branch yet
	b10 := addMergePart(t, mem, 10, 5, "status/in-progress", true, labelWorking) // an agent works on it
	b11 := addMergePart(t, mem, 11, 5, "status/in-progress", true, labelIgnore)  // out of the harness
	b12 := addMergePart(t, mem, 12, 5, "status/in-review", true)                 // merged, still open
	mem.Pulls = append(mem.Pulls, forge.PullRequest{Number: 902, Head: b12, Base: parentOf5, Merged: true})
	before := map[int64][]string{}
	for _, n := range []int64{7, 8, 9, 10, 11, 12} {
		is, _ := mem.GetIssue(context.Background(), n)
		before[n] = slices.Clone(is.Labels)
	}

	for i := 0; i < 2; i++ { // the second run finds every branch up to date
		if err := pd.AfterMerge(context.Background(), 901); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{b7, b8}; !slices.Equal(fake.pushed, want) {
		t.Fatalf("pushed %v, want %v", fake.pushed, want)
	}
	for _, b := range []string{b9, b10, b11, b12} {
		if slices.Contains(fake.pushed, b) {
			t.Errorf("%s must not be merged into", b)
		}
	}
	if fake.opened != fake.closed {
		t.Errorf("working copies opened %d, removed %d", fake.opened, fake.closed)
	}
	if open, _ := state(t, mem, 6); open {
		t.Error("the merged part must be closed first")
	}
	for n, labels := range before {
		is, _ := mem.GetIssue(context.Background(), n)
		if !slices.Equal(is.Labels, labels) {
			t.Errorf("#%d labels %v, want %v unchanged", n, is.Labels, labels)
		}
		// A part merged into gets one comment, the record of its new head (TD-1 of #557); the others none.
		want := 0
		branch := map[int64]string{7: b7, 8: b8}[n]
		if branch != "" {
			want = 1
		}
		if c := len(mem.Comments[n]); c != want {
			t.Errorf("#%d got %d comment(s), want %d", n, c, want)
			continue
		}
		if want == 1 {
			head, _ := mem.BranchHead(context.Background(), branch)
			comments, _ := mem.ListComments(context.Background(), n)
			if p, ok := readCIFixHistory(comments, mem.Bot, n).push(head); !ok || p.by != headByParentMerge {
				t.Errorf("#%d head record = %q, %t; want %s for %s:\n%s", n, p.by, ok, headByParentMerge, head, mem.Comments[n][0])
			}
		}
	}
}

func TestAPartWithAnAILabelIsMergedInto(t *testing.T) {
	for _, label := range []string{labelPaused, labelNeedsInput, labelFailed} {
		t.Run(label, func(t *testing.T) {
			mem, pd, fake := mergeFixture(t)
			b7 := addMergePart(t, mem, 7, 5, "status/in-progress", true, label)
			if err := pd.AfterMerge(context.Background(), 901); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(fake.pushed, []string{b7}) {
				t.Fatalf("pushed %v, want %s", fake.pushed, b7)
			}
		})
	}
}

func TestAPartThatHoldsTheTipCostsNothing(t *testing.T) {
	tests := []struct {
		name     string
		platform bool // the platform tells the branch holds the tip
		wantCopy bool
	}{
		{name: "told by the platform", platform: true},
		// The platform's answer is older than the fetch: the working copy finds nothing to merge.
		{name: "found in the working copy", wantCopy: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, pd, fake := mergeFixture(t)
			b7 := addMergePart(t, mem, 7, 5, "status/in-progress", true)
			fake.contains[b7] = true
			if tt.platform {
				mem.MergeBranch(b7, parentOf5)
			}
			if err := pd.AfterMerge(context.Background(), 901); err != nil {
				t.Fatal(err)
			}
			if len(fake.pushed) != 0 || fake.discards != 0 || len(mem.Comments[7]) != 0 {
				t.Fatalf("pushed %v, discards %d, comments %v: want nothing", fake.pushed, fake.discards, mem.Comments[7])
			}
			if (fake.opened > 0) != tt.wantCopy {
				t.Errorf("%d working cop(ies) opened, want one %t", fake.opened, tt.wantCopy)
			}
		})
	}
}

func TestAConflictIsNotedOnceForEachTip(t *testing.T) {
	mem, pd, fake := mergeFixture(t)
	b7 := addMergePart(t, mem, 7, 5, "status/in-progress", true)
	b8 := addMergePart(t, mem, 8, 5, "status/in-progress", true)
	fake.conflicts[b7] = []string{"a.go", "b.go"}
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if err := pd.MergeParent(ctx, 5); err != nil {
			t.Fatal(err)
		}
	}
	if slices.Contains(fake.pushed, b7) || !slices.Contains(fake.pushed, b8) {
		t.Fatalf("pushed %v: the conflicting branch must be left as it is, the other merged", fake.pushed)
	}
	if fake.discards != 2 {
		t.Errorf("the conflicting merge was abandoned %d time(s), want 2", fake.discards)
	}
	if n := len(mem.Comments[7]); n != 1 {
		t.Fatalf("%d comment(s) on #7 for one tip, want 1", n)
	}
	for _, want := range []string{"`a.go`", "`b.go`", "git merge origin/" + parentOf5, "git checkout " + b7, "`/ai retry`", "left as it is"} {
		if !strings.Contains(mem.Comments[7][0], want) {
			t.Errorf("comment lacks %q:\n%s", want, mem.Comments[7][0])
		}
	}

	// The parent branch moves on and still conflicts: a comment for the new tip.
	if _, err := mem.CommitToBranch(ctx, parentOf5, "another part", map[string]string{"x": "y"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := pd.MergeParent(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if n := len(mem.Comments[7]); n != 2 {
		t.Fatalf("%d comment(s) on #7 after a new tip, want 2", n)
	}
}

// racingForge posts the same note as another job just before this job's comment.
type racingForge struct{ *forge.Memory }

func (r racingForge) Comment(ctx context.Context, number int64, body string) (forge.Comment, error) {
	r.AddComment(number, r.Bot, body)
	return r.Memory.Comment(ctx, number, body)
}

func TestTwoJobsLeaveOneConflictComment(t *testing.T) {
	mem, pd, fake := mergeFixture(t)
	b7 := addMergePart(t, mem, 7, 5, "status/in-progress", true)
	fake.conflicts[b7] = []string{"a.go"}
	pd.T = racingForge{mem}
	if err := pd.MergeParent(context.Background(), 5); err != nil {
		t.Fatal(err)
	}
	if n := countWith(mem, 7, "ai-harness:parent-merge"); n != 1 {
		t.Fatalf("%d conflict comment(s), want 1", n)
	}
}

func TestResolveCommandFollowsTheState(t *testing.T) {
	cat := featureV7(t)
	w, _ := cat.Get(workflow.Ref{Name: "feature", Version: 7})
	tests := []struct {
		status string
		labels []string
		want   string // "" when only the merge by hand applies
	}{
		{"in-progress", nil, "`/ai retry`"},
		{"in-progress", []string{labelFailed}, "`/ai retry`"},
		{"in-progress", []string{labelNeedsInput}, "answer the implementer's question"},
		{"in-progress", []string{labelPaused}, "`/ai resume`"},
		{"in-review", nil, "comment `/ai resolve-conflicts`: the implementer merges the parent branch"},
		{"in-review", []string{labelPaused}, "`/ai resume`, then `/ai resolve-conflicts`"},
		{"todo", nil, "`/ai start`"},
		{"todo", []string{labelPaused}, "`/ai resume`, then `/ai start`"},
		{"split", nil, ""},
		{"refinement", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.status+strings.Join(tt.labels, ","), func(t *testing.T) {
			st, _ := w.StateByID(tt.status)
			part := forge.Issue{Number: 7, Labels: append([]string{st.Label}, tt.labels...)}
			got := resolveCommand(w, st, part)
			if tt.want == "" {
				if got != "" {
					t.Fatalf("command = %q, want none", got)
				}
				return
			}
			if !strings.Contains(got, tt.want) {
				t.Fatalf("command = %q, want %q", got, tt.want)
			}
			if tt.status == "in-review" && strings.Contains(got, "/ai fix") {
				t.Fatalf("a conflict in review is resolved without a fix round: %q", got)
			}
		})
	}
}

// splitAgain makes part #7 a ticket split in turn: its own parent branch, and parts #20 and #21.
func splitAgain(t *testing.T, mem *forge.Memory) (inner, b20, b21 string) {
	t.Helper()
	addMergePart(t, mem, 7, 5, "status/split", false)
	inner = "feature/7-part-7"
	recordBranch(mem, 7, inner)
	b20 = addMergePart(t, mem, 20, 7, "status/in-progress", true)
	b21 = addMergePart(t, mem, 21, 7, "status/in-review", true)
	return inner, b20, b21
}

func TestTheMergeGoesDownIntoAPartSplitAgain(t *testing.T) {
	mem, pd, fake := mergeFixture(t)
	inner, b20, b21 := splitAgain(t, mem)
	b8 := addMergePart(t, mem, 8, 5, "status/in-progress", true)
	if err := pd.AfterMerge(context.Background(), 901); err != nil {
		t.Fatal(err)
	}
	if want := []string{inner, b20, b21, b8}; !slices.Equal(fake.pushed, want) {
		t.Fatalf("pushed %v, want %v", fake.pushed, want)
	}
}

func TestAConflictOnAnInnerParentBranchStopsItsSubtree(t *testing.T) {
	mem, pd, fake := mergeFixture(t)
	inner, b20, b21 := splitAgain(t, mem)
	b8 := addMergePart(t, mem, 8, 5, "status/in-progress", true)
	fake.conflicts[inner] = []string{"plan.md"}
	if err := pd.AfterMerge(context.Background(), 901); err != nil {
		t.Fatal(err)
	}
	if want := []string{b8}; !slices.Equal(fake.pushed, want) {
		t.Fatalf("pushed %v, want %v: #20 (%s) and #21 (%s) are left alone", fake.pushed, want, b20, b21)
	}
	if n := countWith(mem, 7, "ai-harness:parent-merge"); n != 1 {
		t.Fatalf("%d conflict comment(s) on the owner #7, want 1", n)
	}
	if strings.Contains(mem.Comments[7][len(mem.Comments[7])-1], "/ai ") {
		t.Errorf("a part in Split gets only the merge by hand:\n%s", mem.Comments[7][len(mem.Comments[7])-1])
	}
	if len(mem.Comments[20])+len(mem.Comments[21]) != 0 {
		t.Error("the inner parts get no comment")
	}
}

// failingParts fails to list the parts of one ticket.
type failingParts struct {
	*forge.Memory
	ticket int64
}

func (f failingParts) ListParts(ctx context.Context, n int64) ([]forge.Issue, error) {
	if n == f.ticket {
		return nil, errors.New("platform: 502")
	}
	return f.Memory.ListParts(ctx, n)
}

func TestAFailureInAnInnerPassIsLoggedAndReturned(t *testing.T) {
	mem, pd, fake := mergeFixture(t)
	inner, _, _ := splitAgain(t, mem)
	b8 := addMergePart(t, mem, 8, 5, "status/in-progress", true)
	var logs bytes.Buffer
	pd.Log = slog.New(slog.NewTextHandler(&logs, nil))
	pd.T = failingParts{mem, 7}
	err := pd.AfterMerge(context.Background(), 901)
	if err == nil || !strings.Contains(err.Error(), "platform: 502") {
		t.Fatalf("AfterMerge = %v, want the inner pass's error", err)
	}
	if want := []string{inner, b8}; !slices.Equal(fake.pushed, want) {
		t.Fatalf("pushed %v, want %v", fake.pushed, want)
	}
	var line string
	for _, l := range strings.Split(logs.String(), "\n") {
		if strings.Contains(l, "level=ERROR") {
			line = l
		}
	}
	for _, want := range []string{"issue=7", "branch=" + inner, "error=", "platform: 502"} {
		if !strings.Contains(line, want) {
			t.Errorf("error log line lacks %q: %q", want, line)
		}
	}
}

func TestPushOutcomes(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantNote bool
		wantErr  bool
	}{
		{"the branch moved", fmt.Errorf("%w: git push: [rejected]", gitops.ErrBranchMoved), false, false},
		{"refused", fmt.Errorf("%w: git push: ! [remote rejected] (protected branch hook declined)", gitops.ErrPushRefused), true, false},
		{"unreachable", errors.New("git push: could not resolve host"), false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, pd, fake := mergeFixture(t)
			b7 := addMergePart(t, mem, 7, 5, "status/in-progress", true)
			b8 := addMergePart(t, mem, 8, 5, "status/in-progress", true)
			fake.pushErr[b7] = tt.err
			for i := 0; i < 2; i++ {
				err := pd.AfterMerge(context.Background(), 901)
				if (err != nil) != tt.wantErr {
					t.Fatalf("AfterMerge = %v, want an error %t", err, tt.wantErr)
				}
			}
			if !slices.Equal(fake.pushed, []string{b8}) {
				t.Errorf("pushed %v, want only %s", fake.pushed, b8)
			}
			notes := countWith(mem, 7, "ai-harness:parent-merge")
			if tt.wantNote != (notes == 1) || notes > 1 {
				t.Fatalf("%d note(s) on #7, want one %t", notes, tt.wantNote)
			}
			if tt.wantNote && !strings.Contains(mem.Comments[7][0], "protected branch hook declined") {
				t.Errorf("the note must name the reason:\n%s", mem.Comments[7][0])
			}
		})
	}
}

func TestAMissingParentBranchIsOnlyLogged(t *testing.T) {
	mem, pd, fake := mergeFixture(t)
	addMergePart(t, mem, 7, 5, "status/in-progress", true)
	mem.RemoveBranch(parentOf5)
	var logs bytes.Buffer
	pd.Log = slog.New(slog.NewTextHandler(&logs, nil))
	if err := pd.MergeParent(context.Background(), 5); err != nil {
		t.Fatal(err)
	}
	if fake.opened != 0 || len(mem.Comments[7]) != 0 {
		t.Fatalf("copies %d, comments %v: want none", fake.opened, mem.Comments[7])
	}
	if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), "parent branch missing") {
		t.Errorf("want a warning, got:\n%s", logs.String())
	}
}

func TestAPartFailureDoesNotStopTheOthers(t *testing.T) {
	tests := []struct {
		name    string
		set     func(f *fakeCopy, b7 string)
		wantErr bool
	}{
		{"the branch was deleted before its merge", func(f *fakeCopy, b7 string) { f.gone[b7] = true }, false},
		// The real PrepareBranch hides the failed fetch; the branch is still on the remote.
		{"its fetch fails", func(f *fakeCopy, b7 string) { f.fetchErr[b7] = errors.New("fetch: timeout") }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, pd, fake := mergeFixture(t)
			b7 := addMergePart(t, mem, 7, 5, "status/in-progress", true)
			b8 := addMergePart(t, mem, 8, 5, "status/in-progress", true)
			tt.set(fake, b7)
			err := pd.AfterMerge(context.Background(), 901)
			if (err != nil) != tt.wantErr {
				t.Fatalf("AfterMerge = %v, want an error %t", err, tt.wantErr)
			}
			if tt.wantErr && !strings.Contains(err.Error(), b7) {
				t.Errorf("AfterMerge = %v, want it to name %s", err, b7)
			}
			if !slices.Equal(fake.pushed, []string{b8}) {
				t.Fatalf("pushed %v, want %s", fake.pushed, b8)
			}
			if len(mem.Comments[7]) != 0 {
				t.Errorf("comments on #7: %v", mem.Comments[7])
			}
		})
	}
}

func TestNoWorkingCopyStopsThePass(t *testing.T) {
	mem, pd, fake := mergeFixture(t)
	addMergePart(t, mem, 7, 5, "status/in-progress", true)
	addMergePart(t, mem, 8, 5, "status/in-progress", true)
	calls := 0
	pd.Copy = func(context.Context) (MergeCopy, func(), error) {
		calls++
		return nil, nil, errors.New("clone: unreachable")
	}
	err := pd.AfterMerge(context.Background(), 901)
	if err == nil || !strings.Contains(err.Error(), "clone: unreachable") {
		t.Fatalf("AfterMerge = %v, want the clone's error", err)
	}
	if calls != 1 || len(fake.pushed) != 0 {
		t.Fatalf("clone tried %d time(s), pushed %v: the remaining parts are skipped", calls, fake.pushed)
	}
}

func TestAnIgnoredTicketIsNotMergedInto(t *testing.T) {
	mem, pd, fake := mergeFixture(t)
	addMergePart(t, mem, 7, 5, "status/in-progress", true)
	if err := mem.AddIssueLabels(context.Background(), 5, []string{labelIgnore}); err != nil {
		t.Fatal(err)
	}
	if err := pd.MergeParent(context.Background(), 5); err != nil {
		t.Fatal(err)
	}
	if fake.opened != 0 || len(fake.pushed) != 0 {
		t.Fatalf("copies %d, pushed %v: want none", fake.opened, fake.pushed)
	}
}

func TestAnIgnoredPartKeepsItsSubtreeOut(t *testing.T) {
	mem, pd, fake := mergeFixture(t)
	splitAgain(t, mem)
	if err := mem.AddIssueLabels(context.Background(), 7, []string{labelIgnore}); err != nil {
		t.Fatal(err)
	}
	if err := pd.MergeParent(context.Background(), 5); err != nil {
		t.Fatal(err)
	}
	if len(fake.pushed) != 0 {
		t.Fatalf("pushed %v, want nothing in the ignored part's tree", fake.pushed)
	}
}

// failingPartOf fails to read the ticket a given issue is a part of.
type failingPartOf struct {
	*forge.Memory
	child int64
}

func (f failingPartOf) PartOf(ctx context.Context, n int64) (int64, error) {
	if n == f.child {
		return 0, errors.New("platform: 502")
	}
	return f.Memory.PartOf(ctx, n)
}

func TestAnIgnoredTicketAboveKeepsItsTreeOut(t *testing.T) {
	tests := []struct {
		name       string
		ignored    int64 // the ticket marked harness/ignore, 0 for none
		failPartOf bool
		wantPushed bool
		wantErr    bool
	}{
		{name: "no ticket above is ignored", wantPushed: true},
		{name: "the outer ticket is ignored", ignored: 5},
		{name: "the ticket above cannot be read", failPartOf: true, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, pd, fake := mergeFixture(t)
			inner, b20, b21 := splitAgain(t, mem)
			mem.Pulls = append(mem.Pulls, forge.PullRequest{Number: 910, Head: b20, Base: inner, Merged: true})
			if tt.ignored != 0 {
				if err := mem.AddIssueLabels(context.Background(), tt.ignored, []string{labelIgnore}); err != nil {
					t.Fatal(err)
				}
			}
			if tt.failPartOf {
				pd.T = failingPartOf{mem, 7}
			}
			err := pd.AfterMerge(context.Background(), 910)
			if (err != nil) != tt.wantErr {
				t.Fatalf("AfterMerge = %v, want an error %t", err, tt.wantErr)
			}
			if tt.wantErr && !strings.Contains(err.Error(), "parent of #7") {
				t.Errorf("AfterMerge = %v, want it to name the ticket whose parent failed", err)
			}
			if want := []string{b21}; tt.wantPushed != slices.Equal(fake.pushed, want) {
				t.Fatalf("pushed %v, want %v pushed: %t", fake.pushed, want, tt.wantPushed)
			}
			if !tt.wantPushed && fake.opened != 0 {
				t.Errorf("%d working cop(ies) opened, want none", fake.opened)
			}
		})
	}
}

func TestAMergeIntoAnotherBranchRunsNoPass(t *testing.T) {
	tests := []forge.PullRequest{
		{Number: 903, Head: BranchName(6, "part 6"), Base: "main", Merged: true},
		{Number: 903, Head: BranchName(6, "part 6"), Base: "feature/other", Merged: true},
		{Number: 903, Head: BranchName(6, "part 6"), Base: parentOf5},
	}
	for _, pr := range tests {
		t.Run(pr.Base, func(t *testing.T) {
			mem, pd, fake := mergeFixture(t)
			addMergePart(t, mem, 7, 5, "status/in-progress", true)
			mem.Pulls = append(mem.Pulls, pr)
			if err := pd.AfterMerge(context.Background(), 903); err != nil {
				t.Fatal(err)
			}
			if fake.opened != 0 {
				t.Fatalf("a copy was opened for a pull request into %s (merged %t)", pr.Base, pr.Merged)
			}
		})
	}
}

func TestThePassLogsWithItsFields(t *testing.T) {
	mem, pd, fake := mergeFixture(t)
	addMergePart(t, mem, 7, 5, "status/in-progress", true)
	b8 := addMergePart(t, mem, 8, 5, "status/in-progress", true)
	addMergePart(t, mem, 9, 5, "status/in-progress", true, labelWorking)
	b10 := addMergePart(t, mem, 10, 5, "status/in-review", true) // merged, still open
	mem.Pulls = append(mem.Pulls, forge.PullRequest{Number: 902, Head: b10, Base: parentOf5, Merged: true})
	fake.conflicts[b8] = []string{"a.go"}
	var logs bytes.Buffer
	pd.Log = slog.New(slog.NewTextHandler(&logs, nil))
	if err := pd.AfterMerge(context.Background(), 901); err != nil {
		t.Fatal(err)
	}
	for _, msg := range []string{"parent branch merged into the part's branch", "the parent branch conflicts", "an agent is working on it", "its pull request is merged"} {
		var line string
		for _, l := range strings.Split(logs.String(), "\n") {
			if strings.Contains(l, msg) {
				line = l
			}
		}
		if line == "" {
			t.Errorf("no log line %q in:\n%s", msg, logs.String())
			continue
		}
		for _, field := range []string{"issue=5", "part=", "branch=", "parent=" + parentOf5} {
			if !strings.Contains(line, field) {
				t.Errorf("log line %q lacks %s", line, field)
			}
		}
	}
	if strings.Contains(logs.String(), "memory-token") {
		t.Error("the log holds the token")
	}
}

// handoffCalls records the parts the merge pass hands over, and the parent-merge notes each part
// had when it was handed over.
type handoffCalls struct {
	mem   *forge.Memory
	parts []int64
	notes []int
}

func (h *handoffCalls) handoff(_ context.Context, part int64) {
	h.parts = append(h.parts, part)
	h.notes = append(h.notes, countWith(h.mem, part, "ai-harness:parent-merge"))
}

// FR-2, AC-1, TD-1, TD-8 (#569): the merge pass of sync-pull and of the reconcile's catch-up hands a
// part whose merge conflicts over, once, after its parent-merge note; a clean merge or a part that
// holds the tip is not handed over.
func TestTheMergePassCallsTheHandoffOnAConflict(t *testing.T) {
	tests := map[string]struct {
		catchUp  bool
		conflict bool
		upToDate bool
		want     []int64
	}{
		"sync-pull, a conflict":    {conflict: true, want: []int64{7}},
		"sync-pull, a clean merge": {},
		"sync-pull, up to date":    {upToDate: true},
		"catch-up, a conflict":     {catchUp: true, conflict: true, want: []int64{7}},
		"catch-up, a clean merge":  {catchUp: true},
		"catch-up, up to date":     {catchUp: true, upToDate: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			mem, pd, fake := mergeFixture(t)
			b7 := addMergePart(t, mem, 7, 5, "status/in-review", true)
			if tc.catchUp {
				mem.MergeBranch(b7, parentOf5)
				if !tc.upToDate {
					movesOn(t, mem, parentOf5)
				}
			} else if tc.upToDate {
				fake.contains[b7] = true
				mem.MergeBranch(b7, parentOf5)
			}
			if tc.conflict {
				fake.conflicts[b7] = []string{"a.go"}
			}
			calls := &handoffCalls{mem: mem}
			pd.Handoff = calls.handoff
			var err error
			if tc.catchUp {
				err = pd.CatchUp(ctx)
			} else {
				err = pd.AfterMerge(ctx, 901)
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(calls.parts, tc.want) {
				t.Fatalf("handed over %v, want %v", calls.parts, tc.want)
			}
			for i, n := range calls.notes {
				if n != 1 {
					t.Errorf("#%d handed over with %d parent-merge note(s), want the note first", calls.parts[i], n)
				}
			}
		})
	}
}
