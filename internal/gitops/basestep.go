package gitops

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The base step (#843): right before the engine's checks, the base branch goes under the run's change,
// which stays uncommitted. HEAD then holds the base's tip, the working tree is the merge of the change with
// it, and the difference between the two is still the run's own change (TD-1). A Point records the checkout
// before and after, so a merge can be undone, and taken out again later (TD-2).

const (
	// fetchedBase holds the base the base step fetched, apart from origin/<base>, which names a commit the
	// branch holds except while the agent resolves a conflict.
	fetchedBase = "refs/harness/base"
	// fetchedBranch holds the run's own branch, fetched for the history a shallow clone lacks.
	fetchedBranch = "refs/harness/branch"
	// openMerge is a commit of HEAD and MERGE_HEAD, made when BringBase leaves a conflicting merge in
	// progress. Its tree holds the protected paths as the merge must leave them (reference).
	openMerge = "refs/harness/merging"
)

// ErrCheckoutBroken is an operation of the base step that failed halfway: the checkout is neither as it was
// nor as it should be, so nothing in it may be checked or pushed.
var ErrCheckoutBroken = errors.New("the checkout is in an unknown state")

// Point is a recorded state of a checkout with no merge in progress.
type Point struct {
	// Head is the commit of the checked-out branch.
	Head string
	// Base is the base branch, and BaseCommit the commit of origin/<Base>.
	Base, BaseCommit string
	// Tree holds the whole working tree, new files included and ignored ones left out. Protected paths are as
	// in Head: an agent's change to one is handed off, never kept here (D13).
	Tree string
}

// BaseMerge is a merge the base step made: the checkout right before it and right after it.
type BaseMerge struct{ Before, After Point }

// FetchBase fetches the base into a ref of the engine's own, origin/<base> left where it is, and returns its
// commit and whether the branch holds it, with a merge in progress counted in. A shallow clone fetches the whole history when that is not known.
func (r Repo) FetchBase(ctx context.Context, branch, base string) (tip string, held bool, err error) {
	// An empty refmap: git would otherwise move origin/<base> along.
	fetch := []string{"fetch", "--quiet", "--no-tags", "--refmap=", "origin"}
	spec := "+refs/heads/" + base + ":" + fetchedBase
	if _, err := r.git(ctx, append(slices.Clone(fetch), spec)...); err != nil {
		return "", false, fmt.Errorf("fetch the base %s: %w", base, err)
	}
	if tip, err = r.commitOf(ctx, fetchedBase); err != nil {
		return "", false, err
	}
	if held, err = r.holds(ctx, tip); err != nil || held {
		return tip, held, err
	}
	if out, _ := r.git(ctx, "rev-parse", "--is-shallow-repository"); strings.TrimSpace(out) != "true" {
		return tip, false, nil
	}
	specs := []string{spec}
	if _, err := r.git(ctx, "ls-remote", "--exit-code", "--heads", "origin", "refs/heads/"+branch); err == nil {
		specs = append(specs, "+refs/heads/"+branch+":"+fetchedBranch)
	}
	if _, err := r.git(ctx, append(append(slices.Clone(fetch), "--unshallow"), specs...)...); err != nil {
		return "", false, fmt.Errorf("fetch the history of the base %s: %w", base, err)
	}
	if tip, err = r.commitOf(ctx, fetchedBase); err != nil { // it may have moved again
		return "", false, err
	}
	held, err = r.holds(ctx, tip)
	return tip, held, err
}

// holds tells whether the next commit will hold the commit: HEAD does, or the merge in progress brings it in.
func (r Repo) holds(ctx context.Context, commit string) (bool, error) {
	if in, err := r.contains(ctx, "HEAD", commit); err != nil || in {
		return in, err
	}
	if _, err := r.commitOf(ctx, "MERGE_HEAD"); err != nil {
		return false, nil // no merge is in progress
	}
	return r.contains(ctx, "MERGE_HEAD", commit)
}

// Point records the checkout, which has no merge in progress.
func (r Repo) Point(ctx context.Context, base string) (Point, error) {
	p := Point{Base: base}
	var err error
	if p.Head, err = r.commitOf(ctx, "HEAD"); err != nil {
		return Point{}, err
	}
	if p.BaseCommit, err = r.commitOf(ctx, "refs/remotes/origin/"+base); err != nil {
		return Point{}, err
	}
	tree, err := r.diskTree(ctx)
	if err != nil {
		return Point{}, err
	}
	p.Tree, err = r.graft(ctx, tree, p.Head, isProtected)
	return p, err
}

// ReturnTo puts the checkout back to the point: HEAD, origin/<base> and the working tree, and ends a merge
// in progress. Ignored files stay, but where one is in the way of a file of the point. An error is an
// ErrCheckoutBroken.
func (r Repo) ReturnTo(ctx context.Context, p Point) error {
	now, err := r.diskTree(ctx)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrCheckoutBroken, err)
	}
	return r.place(ctx, now, p)
}

// BringBase merges the commit tip of the base under the run's change, from the point the checkout is at. The
// merge is computed first, outside the working tree. A conflicting one is left in progress for the agent,
// with the run's change as a temporary commit at HEAD and origin/<base> at tip: SettleMerge then completes
// it, or ReturnTo undoes it. After an error the checkout is as it was, unless it is an ErrCheckoutBroken.
func (r Repo) BringBase(ctx context.Context, before Point, tip string) (MergeResult, error) {
	change, err := r.commitTree(ctx, before.Tree, "The run's change, not committed yet", before.Head)
	if err != nil {
		return MergeResult{}, err
	}
	tree, conflicts, err := r.mergeTrees(ctx, change, tip)
	if err != nil {
		return MergeResult{}, err
	}
	if err := r.inTheWay(ctx, before.Tree, tree); err != nil {
		return MergeResult{}, err
	}
	if len(conflicts) == 0 {
		head, err := r.join(ctx, before.Base, before.Head, tip, tree)
		if err != nil {
			return MergeResult{}, err
		}
		// Only a move in the base can take the run's change into a CI file (a renamed directory).
		if kept, err := r.graft(ctx, tree, head, isProtected); err != nil {
			return MergeResult{}, err
		} else if kept != tree {
			return MergeResult{}, fmt.Errorf("the merge moves a change of the run into %s, which an agent may not change", strings.Join(ProtectedPrefixes, " or "))
		}
		if err := r.place(ctx, before.Tree, Point{Head: head, Base: before.Base, BaseCommit: tip, Tree: tree}); err != nil {
			return MergeResult{}, r.back(ctx, before, err)
		}
		return MergeResult{Base: tip, Merged: true}, nil
	}

	// What the merge must leave in the protected paths: git's merge of the two commits, and the base's
	// version where it conflicts.
	ours, clash, err := r.mergeTrees(ctx, before.Head, tip)
	if err != nil {
		return MergeResult{}, err
	}
	ci, err := r.graft(ctx, ours, tip, func(p string) bool { return isProtected(p) && slices.Contains(clash, p) })
	if err != nil {
		return MergeResult{}, err
	}
	open, err := r.commitTree(ctx, ci, "The CI files of the merge in progress", change, tip)
	if err != nil {
		return MergeResult{}, err
	}
	if err := r.place(ctx, before.Tree, Point{Head: change, Base: before.Base, BaseCommit: tip, Tree: before.Tree}); err != nil {
		return MergeResult{}, r.back(ctx, before, err)
	}
	if err := r.SetRef(ctx, openMerge, open); err != nil {
		return MergeResult{}, r.back(ctx, before, err)
	}
	m, err := r.mergeOrigin(ctx, before.Base, "")
	if err == nil && len(m.Conflicts) == 0 {
		err = errors.New("git merge found no conflict where git merge-tree did")
	}
	if err != nil {
		return MergeResult{}, r.back(ctx, before, err)
	}
	return m, nil
}

// SettleMerge completes the merge of the base in progress, which the working tree resolves, in the form
// BringBase gives a clean one: HEAD becomes a merge of head and the merged commit, and the run's change stays
// uncommitted. head is the branch's commit from before the merge. An error that is no ErrCheckoutBroken
// leaves the checkout as it was.
func (r Repo) SettleMerge(ctx context.Context, base, head string) error {
	tip, err := r.commitOf(ctx, "MERGE_HEAD")
	if err != nil {
		return err
	}
	now, err := r.diskTree(ctx)
	if err != nil {
		return err
	}
	merged, err := r.join(ctx, base, head, tip, now)
	if err != nil {
		return err
	}
	tree, err := r.graft(ctx, now, merged, isProtected)
	if err != nil {
		return err
	}
	return r.place(ctx, now, Point{Head: merged, Tree: tree}) // origin/<base> names the merged commit already
}

// WithoutMerges puts the checkout on the run's change, as the commit change holds it, without the merges the
// base steps made: the change from before the first one, and the edits made after each, as an uncommitted
// change on the branch's commit from before them. When an edit does not apply without the merges, every such
// edit is left out, and left names their files (TD-7). Before an error that is no ErrCheckoutBroken, nothing
// moved.
func (r Repo) WithoutMerges(ctx context.Context, merges []BaseMerge, change string) (left []string, err error) {
	if len(merges) == 0 {
		return nil, errors.New("no merge of the base to take out")
	}
	first := merges[0].Before
	tree, applies := first.Tree, true
	for i, m := range merges {
		next := change + "^{tree}"
		if i+1 < len(merges) {
			next = merges[i+1].Before.Tree
		}
		edited, err := r.ChangedBetween(ctx, m.After.Tree, next)
		if err != nil {
			return nil, err
		}
		left = append(left, edited...)
		if len(edited) == 0 || !applies {
			continue
		}
		var conflicts []string
		if tree, conflicts, err = r.applyEdits(ctx, m.After.Tree, next, tree); err != nil {
			return nil, err
		}
		applies = len(conflicts) == 0
	}
	if applies {
		left = nil
	} else {
		tree = first.Tree
	}
	if tree, err = r.graft(ctx, tree, first.Head, isProtected); err != nil {
		return nil, err
	}
	first.Tree = tree
	return uniq(left), r.ReturnTo(ctx, first)
}

// ChangedBetween lists the paths that differ between two commits or trees, a rename as both its paths.
func (r Repo) ChangedBetween(ctx context.Context, from, to string) ([]string, error) {
	out, err := r.git(ctx, "diff-tree", "-r", "--no-renames", "--name-only", "-z", from, to)
	return splitZ(out), err
}

// applyEdits applies what changed from the tree from to the tree to onto the tree onto, by a three-way merge.
func (r Repo) applyEdits(ctx context.Context, from, to, onto string) (tree string, conflicts []string, err error) {
	ancestor, err := r.commitTree(ctx, from, "Before the edits")
	if err != nil {
		return "", nil, err
	}
	ours, err := r.commitTree(ctx, onto, "Without the merge", ancestor)
	if err != nil {
		return "", nil, err
	}
	theirs, err := r.commitTree(ctx, to, "The edits", ancestor)
	if err != nil {
		return "", nil, err
	}
	return r.mergeTrees(ctx, ours, theirs)
}

// join is the commit that holds both the branch's commit head and the base's tip: tip itself when it holds
// head, else a merge of the two. Where git's merge conflicts, the merge takes the file from the tree
// resolved, and a protected one from tip, never from the resolved tree (D13).
func (r Repo) join(ctx context.Context, base, head, tip, resolved string) (string, error) {
	if in, err := r.contains(ctx, tip, head); err != nil || in {
		return tip, err
	}
	tree, conflicts, err := r.mergeTrees(ctx, head, tip)
	if err != nil {
		return "", err
	}
	if len(conflicts) > 0 {
		clash := func(protected bool) func(string) bool {
			return func(p string) bool { return isProtected(p) == protected && slices.Contains(conflicts, p) }
		}
		if tree, err = r.graft(ctx, tree, resolved, clash(false)); err != nil {
			return "", err
		}
		if tree, err = r.graft(ctx, tree, tip, clash(true)); err != nil {
			return "", err
		}
	}
	return r.commitTree(ctx, tree, fmt.Sprintf("Merge remote-tracking branch 'origin/%s'", base), head, tip)
}

// place moves the checkout, whose working tree is the tree now, to the point. An empty BaseCommit leaves
// origin/<base> as it is. An error is an ErrCheckoutBroken.
func (r Repo) place(ctx context.Context, now string, p Point) error {
	steps := []func() error{
		func() error { return r.replaceFiles(ctx, now, p.Tree, nil) },
		func() error { _, err := r.git(ctx, "merge", "--quit"); return err },
		func() error { return r.SetRef(ctx, "HEAD", p.Head) },
		func() error {
			if p.BaseCommit == "" {
				return nil
			}
			return r.SetRef(ctx, "refs/remotes/origin/"+p.Base, p.BaseCommit)
		},
		// The change is unstaged, as an agent leaves it. Its new files are marked for addition (-N), so that one
		// an ignore rule matches still counts as part of it.
		func() error { _, err := r.git(ctx, "read-tree", p.Tree); return err },
		func() error { _, err := r.git(ctx, "reset", "--quiet", "--mixed", "-N", "HEAD"); return err },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return fmt.Errorf("%w: %w", ErrCheckoutBroken, err)
		}
	}
	return nil
}

// back returns to the point after cause stopped a step halfway: the error is no ErrCheckoutBroken once the
// checkout is as it was.
func (r Repo) back(ctx context.Context, p Point, cause error) error {
	if err := r.ReturnTo(ctx, p); err != nil {
		return errors.Join(cause, err)
	}
	return errors.New(cause.Error())
}

// inTheWay refuses to write the files the tree to adds over ignored files of the working tree, whose other
// files are the tree now: git would replace them without a word.
func (r Repo) inTheWay(ctx context.Context, now, to string) error {
	out, err := r.git(ctx, "diff-tree", "-r", "--no-renames", "--diff-filter=A", "--name-only", "-z", now, to)
	if err != nil {
		return err
	}
	added := splitZ(out)
	if len(added) == 0 {
		return nil
	}
	if out, err = r.git(ctx, "ls-tree", "-r", "-z", "--name-only", now); err != nil {
		return err
	}
	known := map[string]bool{}
	for _, p := range splitZ(out) {
		known[p] = true
	}
	refuse := func(p string) error {
		return fmt.Errorf("the merge would overwrite the ignored file %s", p)
	}
	for _, p := range added {
		if file := r.fileAbove(p); file != "" {
			if !known[file] {
				return refuse(file)
			}
			continue // the merge removes it, and nothing is below it
		}
		err := filepath.WalkDir(filepath.Join(r.Dir, p), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(r.Dir, path)
			if err == nil && !d.IsDir() && !known[rel] {
				err = refuse(rel)
			}
			return err
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// fileAbove is the parent of the path p that is a file or a link in the working tree, "" when there is none.
func (r Repo) fileAbove(p string) string {
	for dir := filepath.Dir(p); dir != "."; dir = filepath.Dir(dir) {
		if info, err := os.Lstat(filepath.Join(r.Dir, dir)); err == nil && !info.IsDir() {
			return dir
		}
	}
	return ""
}

// diskTree is the tree of the whole working tree as it is, protected paths included.
func (r Repo) diskTree(ctx context.Context) (string, error) {
	return r.treeOfIndex(ctx, func([]string) error { return nil })
}

// graft is the tree into with the paths that take picks as they are in the tree-ish from, and gone when from
// lacks them.
func (r Repo) graft(ctx context.Context, into, from string, take func(path string) bool) (tree string, err error) {
	entries := func(treeish string) (lines, paths string, err error) {
		out, err := r.git(ctx, "ls-tree", "-r", "-z", treeish)
		for _, line := range splitZ(out) {
			if _, path, _ := strings.Cut(line, "\t"); take(path) {
				lines += line + "\x00"
				paths += path + "\x00"
			}
		}
		return lines, paths, err
	}
	_, gone, err := entries(into)
	if err != nil {
		return "", err
	}
	put, _, err := entries(from)
	if err != nil {
		return "", err
	}
	err = r.withIndex(func(env []string) error {
		if _, err := r.gitEnv(ctx, env, "", "read-tree", into); err != nil {
			return err
		}
		if gone != "" {
			if _, err := r.gitEnv(ctx, env, gone, "update-index", "--force-remove", "-z", "--stdin"); err != nil {
				return err
			}
		}
		if put != "" {
			if _, err := r.gitEnv(ctx, env, put, "update-index", "-z", "--index-info"); err != nil {
				return err
			}
		}
		out, err := r.gitEnv(ctx, env, "", "write-tree")
		tree = strings.TrimSpace(out)
		return err
	})
	return tree, err
}

// commitOf is the full hash of the commit rev names.
func (r Repo) commitOf(ctx context.Context, rev string) (string, error) {
	out, err := r.git(ctx, "rev-parse", "--verify", rev+"^{commit}")
	return strings.TrimSpace(out), err
}

func isProtected(path string) bool { return len(Protected([]string{path})) > 0 }
