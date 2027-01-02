package dispatch

import (
	"context"
	"slices"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

// fakeBase is the part of fakeWork the base step (#843) uses. Real repositories test the git side.
type fakeBase struct {
	tips     []string // the base's tip at each FetchBase; "" and every later one is held by the branch
	fetchErr error
	// conflicts are the files BringBase leaves in conflict with a tip; bringErr is returned by BringBase.
	conflicts map[string][]string
	bringErr  error
	// unresolved are the conflicts the agent never resolves (WithMarkers, when it is asked about files).
	unresolved []string
	brought    []string // what every merge of the base changed (ChangedBetween)
	left       []string // returned by WithoutMerges
	// tree names what the checkout holds: "" for the run's change alone, then "+<tip>" for each merge, and
	// "!<tip>" for one in progress.
	tree    string
	fetched []string // the bases FetchBase was called with
	settled []string // the bases SettleMerge was called with
	always  int      // the calls of CommitAlways
	// returning, when set, is called by each ReturnTo, which takes time on a real repository.
	returning func()
}

func (f *fakeBase) FetchBase(_ context.Context, _, base string) (string, bool, error) {
	f.fetched = append(f.fetched, base)
	if f.fetchErr != nil {
		return "", false, f.fetchErr
	}
	if n := len(f.fetched); n <= len(f.tips) && f.tips[n-1] != "" {
		return f.tips[n-1], false, nil
	}
	return "held", true, nil
}

func (f *fakeBase) Point(_ context.Context, base string) (gitops.Point, error) {
	return gitops.Point{Head: "head" + f.tree, Base: base, Tree: f.tree}, nil
}

func (f *fakeBase) ReturnTo(_ context.Context, p gitops.Point) error {
	if f.returning != nil {
		f.returning()
	}
	f.tree = p.Tree
	return nil
}

func (f *fakeBase) BringBase(_ context.Context, before gitops.Point, tip string) (gitops.MergeResult, error) {
	if f.bringErr != nil {
		return gitops.MergeResult{}, f.bringErr
	}
	if c := f.conflicts[tip]; len(c) > 0 {
		f.tree = before.Tree + "!" + tip
		return gitops.MergeResult{Base: tip, Conflicts: slices.Clone(c)}, nil
	}
	f.tree = before.Tree + "+" + tip
	return gitops.MergeResult{Base: tip, Merged: true}, nil
}

func (f *fakeBase) SettleMerge(_ context.Context, base, _ string) error {
	f.settled = append(f.settled, base)
	for i := range f.tree {
		if f.tree[i] == '!' {
			f.tree = f.tree[:i] + "+" + f.tree[i+1:]
			break
		}
	}
	return nil
}

func (f *fakeBase) WithoutMerges(_ context.Context, merges []gitops.BaseMerge, _ string) ([]string, error) {
	f.tree = merges[0].Before.Tree
	return f.left, nil
}

func (f *fakeBase) ChangedBetween(context.Context, string, string) ([]string, error) {
	return f.brought, nil
}

func (f *fakeWork) CommitAlways(ctx context.Context, m string) (string, error) {
	f.always++
	return f.Commit(ctx, m)
}
