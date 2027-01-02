package gitops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const ciFile = ".gitea/workflows/ci.yaml"

// stepEnv is a checkout on the run's branch, with a base that moves in the seed clone.
type stepEnv struct {
	t *testing.T
	r Repo
	h history
}

// newStep is a run on a new branch, or on a resumed one that holds a commit of its own (branch.txt).
func newStep(t *testing.T, resumed bool) stepEnv {
	t.Helper()
	r := setup(t)
	h := history{t: t, seed: filepath.Join(filepath.Dir(r.Dir), "seed")}
	h.git("checkout", "--quiet", "-B", "main")
	h.write(map[string]string{"shared.txt": "1\n2\n3\n4\n5\n6\n7\n", "doomed.txt": "x\n", ".gitignore": "*.log\n", ciFile: "on: push\n1\n2\n3\n4\n5\n"})
	h.git("push", "--quiet", "origin", "main")
	if resumed {
		h.git("checkout", "--quiet", "-b", mergeBranch)
		h.write(map[string]string{"branch.txt": "earlier work\n"})
		h.git("push", "--quiet", "origin", mergeBranch)
		h.git("checkout", "--quiet", "main")
	}
	if existed, err := r.PrepareBranch(context.Background(), mergeBranch, "main"); err != nil || existed != resumed {
		t.Fatalf("PrepareBranch = %t, %v", existed, err)
	}
	return stepEnv{t, r, h}
}

// write commits files on the checked-out branch of the seed; an empty content deletes the file.
func (h history) write(files map[string]string) string {
	h.t.Helper()
	putFiles(h.t, h.seed, files)
	h.git("add", "--all")
	h.git("commit", "--quiet", "-m", "change")
	return h.git("rev-parse", "HEAD")
}

func putFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if content == "" {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// base moves the base on origin and returns its tip.
func (e stepEnv) base(files map[string]string) string {
	e.t.Helper()
	sha := e.h.write(files)
	e.h.git("push", "--quiet", "origin", "main")
	return sha
}

func (e stepEnv) git(args ...string) string {
	e.t.Helper()
	return strings.TrimSpace(run(e.t, e.r.Dir, append([]string{"git"}, args...)...))
}

func (e stepEnv) read(name string) string {
	e.t.Helper()
	b, err := os.ReadFile(filepath.Join(e.r.Dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		e.t.Fatal(err)
	}
	return string(b)
}

func (e stepEnv) want(files map[string]string) {
	e.t.Helper()
	for name, content := range files {
		if got := e.read(name); got != content {
			e.t.Errorf("%s = %q, want %q", name, got, content)
		}
	}
}

func (e stepEnv) changed(want ...string) {
	e.t.Helper()
	if got, err := e.r.Changed(context.Background()); err != nil || !slices.Equal(got, want) {
		e.t.Errorf("Changed = %v, %v; want %v", got, err, want)
	}
}

func (e stepEnv) point() Point {
	e.t.Helper()
	p, err := e.r.Point(context.Background(), "main")
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

// bring runs a base step to the tip and returns the point before it.
func (e stepEnv) bring(tip string) (Point, MergeResult) {
	e.t.Helper()
	ctx := context.Background()
	got, held, err := e.r.FetchBase(ctx, mergeBranch, "main")
	if err != nil || held || got != tip {
		e.t.Fatalf("FetchBase = %s, %t, %v; want %s", got, held, err, tip)
	}
	before := e.point()
	if before.BaseCommit == tip {
		e.t.Fatal("the fetch moved origin/main")
	}
	m, err := e.r.BringBase(ctx, before, tip)
	if err != nil {
		e.t.Fatal(err)
	}
	return before, m
}

func (e stepEnv) settle(head string) {
	e.t.Helper()
	if err := e.r.SettleMerge(context.Background(), "main", head); err != nil {
		e.t.Fatal(err)
	}
}

// at holds that the checkout is at the point again, with no merge in progress.
func (e stepEnv) at(p Point) {
	e.t.Helper()
	if now := e.point(); now != p {
		e.t.Errorf("the checkout is at %+v, want %+v", now, p)
	}
	if _, err := e.r.git(context.Background(), "rev-parse", "-q", "--verify", "MERGE_HEAD"); err == nil {
		e.t.Error("a merge is in progress")
	}
}

// #843 AC-1, AC-3, TD-1: the base goes under the change, which stays uncommitted whatever it does to files.
func TestTheBaseGoesUnderTheChange(t *testing.T) {
	for name, resumed := range map[string]bool{"new branch": false, "resumed branch": true} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			e := newStep(t, resumed)
			head := e.git("rev-parse", "HEAD")
			tip := e.base(map[string]string{"shared.txt": "base\n2\n3\n4\n5\n6\n7\n", "base.txt": "b\n", ".gitignore": "*.log\n*.gen\n", ciFile: "on: [push]\n"})

			binary := "\x00\x01\x02\xff"
			putFiles(t, e.r.Dir, map[string]string{"shared.txt": "1\n2\n3\n4\n5\n6\nrun\n", "new/file name.txt": "n\n", "bin": binary, "doomed.txt": "", "kept.log": "ignored\n", "now.gen": "g\n", "tool.sh": "#!/bin/sh\n"})
			if err := os.Rename(filepath.Join(e.r.Dir, "README.md"), filepath.Join(e.r.Dir, "READ.md")); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(filepath.Join(e.r.Dir, "tool.sh"), 0o755); err != nil {
				t.Fatal(err)
			}
			before, m := e.bring(tip)
			if !m.Merged || m.Base != tip || len(m.Conflicts) > 0 {
				t.Fatalf("result = %+v", m)
			}
			merged := map[string]string{"shared.txt": "base\n2\n3\n4\n5\n6\nrun\n", "base.txt": "b\n", "new/file name.txt": "n\n", "bin": binary, "doomed.txt": "", "README.md": "", "READ.md": "hello\n", "kept.log": "ignored\n", "now.gen": "g\n", ciFile: "on: [push]\n"}
			e.want(merged)
			if e.git("rev-parse", "origin/main") != tip {
				t.Error("origin/main does not name the merged tip")
			}
			parents := strings.Fields(e.git("rev-list", "--parents", "-n", "1", "HEAD"))[1:]
			if resumed && !slices.Equal(parents, []string{head, tip}) {
				t.Errorf("HEAD's parents = %v, want %s and %s", parents, head, tip)
			}
			if !resumed && e.git("rev-parse", "HEAD") != tip {
				t.Error("HEAD is not the tip on a new branch")
			}
			after := e.point()

			if err := e.r.ReturnTo(ctx, before); err != nil {
				t.Fatal(err)
			}
			e.at(before)
			e.want(map[string]string{"shared.txt": "1\n2\n3\n4\n5\n6\nrun\n", "base.txt": "", "kept.log": "ignored\n", "now.gen": "g\n", ciFile: "on: push\n1\n2\n3\n4\n5\n"})
			if err := e.r.ReturnTo(ctx, after); err != nil {
				t.Fatal(err)
			}
			e.at(after)
			e.want(merged)

			if _, err := e.r.CommitAlways(ctx, "feat: the run"); err != nil {
				t.Fatal(err)
			}
			files := strings.Split(e.git("show", "--no-renames", "--format=", "--name-only", "HEAD"), "\n")
			if want := []string{"READ.md", "README.md", "bin", "doomed.txt", "new/file name.txt", "now.gen", "shared.txt", "tool.sh"}; !slices.Equal(files, want) {
				t.Errorf("the commit changes %v, want %v", files, want)
			}
			if mode := e.git("ls-tree", "HEAD", "tool.sh"); !strings.HasPrefix(mode, "100755") {
				t.Errorf("tool.sh = %s", mode)
			}
			if err := e.r.Push(ctx, mergeBranch); err != nil {
				t.Error(err)
			}
		})
	}
}

// #843 AC-4, FR-3: a base that did not move is one fetch, and changes nothing.
func TestABaseTheBranchHolds(t *testing.T) {
	e := newStep(t, true)
	putFiles(t, e.r.Dir, map[string]string{"new.txt": "n\n"})
	before := e.point()
	if tip, held, err := e.r.FetchBase(context.Background(), mergeBranch, "main"); err != nil || !held || tip != before.BaseCommit {
		t.Fatalf("FetchBase = %s, %t, %v", tip, held, err)
	}
	e.at(before)
	if _, _, err := e.r.FetchBase(context.Background(), mergeBranch, "gone"); err == nil || !strings.Contains(err.Error(), "fetch the base gone") {
		t.Errorf("a base that is gone: %v", err)
	}
	e.at(before)
}

// #843 TD-1: an ignored file in the way of a file the base adds is not overwritten, and nothing changes.
func TestAnIgnoredFileIsNotOverwritten(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"the file itself":       {"out.log": "mine\n"},
		"a file in its place":   {"out.log/x.log": "mine\n"},
		"a file above its path": {"dir.log": "mine\n"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			e := newStep(t, true)
			e.h.git("config", "core.excludesFile", "/dev/null")
			putFiles(t, e.h.seed, map[string]string{"out.log": "base\n", "dir.log/a.txt": "base\n"})
			e.h.git("add", "--force", "out.log", "dir.log/a.txt")
			e.base(map[string]string{"base.txt": "b\n"})
			putFiles(t, e.r.Dir, files)
			putFiles(t, e.r.Dir, map[string]string{"new.txt": "n\n"})
			tip, _, err := e.r.FetchBase(ctx, mergeBranch, "main")
			if err != nil {
				t.Fatal(err)
			}
			before := e.point()
			if _, err := e.r.BringBase(ctx, before, tip); err == nil || errors.Is(err, ErrCheckoutBroken) || !strings.Contains(err.Error(), "ignored file") {
				t.Fatalf("BringBase = %v", err)
			}
			e.at(before)
			e.want(files)
		})
	}
}

// #843 AC-6, NFR-1, TD-2, TD-4: a conflict is left in progress; it can be undone with a half-made resolution,
// and resolved into a merge with the change still uncommitted.
func TestAConflictingBase(t *testing.T) {
	for name, resumed := range map[string]bool{"new branch": false, "resumed branch": true} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			e := newStep(t, resumed)
			head := e.git("rev-parse", "HEAD")
			tip := e.base(map[string]string{"shared.txt": "base\n2\n3\n4\n5\n6\n7\n", "base.txt": "b\n", "doomed.txt": "changed\n", ciFile: "on: [push]\n"})
			putFiles(t, e.r.Dir, map[string]string{"shared.txt": "run\n2\n3\n4\n5\n6\n7\n", "new.txt": "n\n", "doomed.txt": ""})
			before, m := e.bring(tip)
			if m.Merged || !slices.Equal(m.Conflicts, []string{"doomed.txt", "shared.txt"}) || !slices.Equal(m.Unmarked, []string{"doomed.txt"}) {
				t.Fatalf("result = %+v", m)
			}
			if e.git("rev-parse", "origin/main") != tip || !strings.Contains(e.read("shared.txt"), ">>>>>>> origin/main") {
				t.Errorf("no merge in progress with the tip:\n%s", e.read("shared.txt"))
			}
			putFiles(t, e.r.Dir, map[string]string{"half.txt": "h\n", "shared.txt": "half\n"})
			if err := e.r.ReturnTo(ctx, before); err != nil {
				t.Fatal(err)
			}
			e.at(before)
			e.want(map[string]string{"half.txt": "", "shared.txt": "run\n2\n3\n4\n5\n6\n7\n", "base.txt": "", "new.txt": "n\n", "doomed.txt": ""})

			if m, err := e.r.BringBase(ctx, before, tip); err != nil || len(m.Conflicts) != 2 {
				t.Fatalf("BringBase = %+v, %v", m, err)
			}
			// The CI file the base changed is part of the merge, not the agent's (AC-22).
			if p, err := e.r.Patch(ctx, []string{ciFile}); err != nil || p != "" {
				t.Errorf("patch of the base's CI file = %q, %v", p, err)
			}
			putFiles(t, e.r.Dir, map[string]string{"shared.txt": "base and run\n2\n3\n4\n5\n6\n7\n"})
			if err := os.RemoveAll(filepath.Join(e.r.Dir, "doomed.txt")); err != nil {
				t.Fatal(err)
			}
			e.settle(head)
			e.changed("doomed.txt", "new.txt", "shared.txt")
			e.want(map[string]string{ciFile: "on: [push]\n", "base.txt": "b\n"})
			if e.git("show", "HEAD:shared.txt") != "base\n2\n3\n4\n5\n6\n7" {
				t.Error("the run's change is in the merge commit")
			}
			if got := e.git("rev-parse", "HEAD"); !resumed && got != tip {
				t.Errorf("HEAD = %s, want the tip", got)
			}
			for _, c := range []string{head, tip} {
				if in, err := e.r.contains(ctx, "HEAD", c); err != nil || !in {
					t.Errorf("HEAD holds %s: %t, %v", c, in, err)
				}
			}
		})
	}
}

// #843 TD-1: when the branch's own commits conflict with the base, the merge takes the resolved files.
func TestTheBranchsCommitsConflictWithTheBase(t *testing.T) {
	e := newStep(t, true)
	tip := e.base(map[string]string{"branch.txt": "the base's\n"})
	_, m := e.bring(tip)
	if !slices.Equal(m.Conflicts, []string{"branch.txt"}) {
		t.Fatalf("result = %+v", m)
	}
	head := e.git("rev-parse", "origin/"+mergeBranch)
	putFiles(t, e.r.Dir, map[string]string{"branch.txt": "both\n", "new.txt": "n\n"})
	e.settle(head)
	e.changed("new.txt")
	if got := e.git("show", "HEAD:branch.txt"); got != "both" {
		t.Errorf("branch.txt of the merge = %q", got)
	}
}

// #843 AC-19, EC-7: the merge at the run's start is completed, then the newer tip is merged.
func TestAStartMergeIsCompletedBeforeTheNext(t *testing.T) {
	ctx := context.Background()
	e := newStep(t, true)
	first := e.base(map[string]string{"branch.txt": "the base's\n"})
	if _, err := e.r.PrepareBranch(ctx, mergeBranch, "main"); err != nil {
		t.Fatal(err)
	}
	if m, err := e.r.MergeBase(ctx, mergeBranch, "main"); err != nil || len(m.Conflicts) != 1 {
		t.Fatalf("MergeBase = %+v, %v", m, err)
	}
	if tip, held, err := e.r.FetchBase(ctx, mergeBranch, "main"); err != nil || !held || tip != first {
		t.Fatalf("FetchBase during the merge = %s, %t, %v; want the base held", tip, held, err)
	}
	putFiles(t, e.r.Dir, map[string]string{"branch.txt": "both\n", "new.txt": "n\n"})
	second := e.base(map[string]string{"base.txt": "b\n"})
	e.settle(e.git("rev-parse", "HEAD"))
	e.changed("new.txt")
	e.bring(second)
	e.changed("new.txt")
	e.want(map[string]string{"branch.txt": "both\n", "base.txt": "b\n"})
	for _, c := range []string{first, second} {
		if in, err := e.r.contains(ctx, "HEAD", c); err != nil || !in {
			t.Errorf("HEAD holds %s: %t, %v", c, in, err)
		}
	}
}

// #843 AC-22, NFR-4, D13: what becomes of a CI file that the branch holds a change of.
func TestTheCIFilesOfAMerge(t *testing.T) {
	const bases, branchs, both = "on: push\n1\n2\n3\n4\nbase\n", "on: branch\n1\n2\n3\n4\n5\n", "on: branch\n1\n2\n3\n4\nbase\n"
	for _, tt := range []struct {
		name, base, edit, want string
		patch                  bool
	}{
		{name: "merged without a conflict", base: bases, want: both},
		{name: "merged, then edited by the agent", base: bases, edit: "on: agent\n", want: both, patch: true},
		{name: "in conflict", base: "on: base\n1\n2\n3\n4\n5\n", edit: "on: [base, branch]\n", want: "on: base\n1\n2\n3\n4\n5\n", patch: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			e := newStep(t, true)
			e.h.git("checkout", "--quiet", mergeBranch)
			e.h.write(map[string]string{ciFile: branchs}) // as `/ai apply-ci` puts it there
			e.h.git("push", "--quiet", "origin", mergeBranch)
			e.h.git("checkout", "--quiet", "main")
			if _, err := e.r.PrepareBranch(ctx, mergeBranch, "main"); err != nil {
				t.Fatal(err)
			}
			head := e.git("rev-parse", "HEAD")
			tip := e.base(map[string]string{ciFile: tt.base, "shared.txt": "base\n"})
			putFiles(t, e.r.Dir, map[string]string{"shared.txt": "run\n"})
			if _, m := e.bring(tip); len(m.Conflicts) == 0 {
				t.Fatalf("result = %+v", m)
			}
			putFiles(t, e.r.Dir, map[string]string{"shared.txt": "both\n"})
			if tt.edit != "" {
				putFiles(t, e.r.Dir, map[string]string{ciFile: tt.edit})
			}
			patch, err := e.r.Patch(ctx, []string{ciFile})
			if err != nil || (patch != "") != tt.patch {
				t.Errorf("patch = %q, %v; want one: %t", patch, err, tt.patch)
			}
			if err := e.r.Restore(ctx, []string{ciFile}); err != nil {
				t.Fatal(err)
			}
			e.settle(head)
			e.changed("shared.txt")
			e.want(map[string]string{ciFile: tt.want})
			if _, err := e.r.CommitAlways(ctx, "feat: x"); err != nil {
				t.Error(err)
			}
		})
	}
}

// #843 TD-2: the whole history of a shallow clone is fetched without moving origin/<base>.
func TestTheBaseStepOfAShallowClone(t *testing.T) {
	ctx := context.Background()
	e := newStep(t, true)
	dir := filepath.Join(filepath.Dir(e.r.Dir), "shallow")
	run(t, filepath.Dir(dir), "git", "clone", "--quiet", "--depth", "1", "file://"+filepath.Join(filepath.Dir(e.r.Dir), "origin.git"), dir)
	e.r.Dir = dir
	if _, err := e.r.PrepareBranch(ctx, mergeBranch, "main"); err != nil {
		t.Fatal(err)
	}
	tip := e.base(map[string]string{"base.txt": "b\n"})
	putFiles(t, dir, map[string]string{"new.txt": "n\n"})
	if _, m := e.bring(tip); !m.Merged { // bring holds that origin/main did not move
		t.Fatalf("result = %+v", m)
	}
	e.changed("new.txt")
}

// #843 TD-7: the run's change without the merges, with the edits made after them when they apply.
func TestWithoutMerges(t *testing.T) {
	for _, tt := range []struct {
		name  string
		edits map[string]string // after the first merge
		want  map[string]string
		left  []string
	}{
		{"no later edit", nil, map[string]string{"new.txt": "n\n", "shared.txt": "1\n2\n3\n4\n5\n6\n7\n"}, nil},
		{"an edit that applies", map[string]string{"new.txt": "later\n"}, map[string]string{"new.txt": "later\n"}, nil},
		{"an edit of what the merge brought", map[string]string{"new.txt": "later\n", "base.txt": "edited\n"}, map[string]string{"new.txt": "n\n"}, []string{"base.txt", "new.txt"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			e := newStep(t, true)
			putFiles(t, e.r.Dir, map[string]string{"new.txt": "n\n"})
			var merges []BaseMerge
			before, _ := e.bring(e.base(map[string]string{"base.txt": "b\n", "shared.txt": "base\n", ciFile: "on: [push]\n"}))
			merges = append(merges, BaseMerge{before, e.point()})
			putFiles(t, e.r.Dir, tt.edits)
			second, _ := e.bring(e.base(map[string]string{"other.txt": "o\n"}))
			merges = append(merges, BaseMerge{second, e.point()})
			sha, err := e.r.CommitAlways(ctx, "feat: x")
			if err != nil {
				t.Fatal(err)
			}
			if files, err := e.r.ChangedBetween(ctx, before.Head, merges[0].After.Head); err != nil || !slices.Contains(files, ciFile) {
				t.Errorf("ChangedBetween = %v, %v", files, err)
			}
			left, err := e.r.WithoutMerges(ctx, merges, sha)
			if err != nil || !slices.Equal(left, tt.left) {
				t.Fatalf("WithoutMerges = %v, %v; want %v", left, err, tt.left)
			}
			if e.git("rev-parse", "HEAD") != before.Head || e.git("rev-parse", "origin/main") != before.BaseCommit {
				t.Error("HEAD or origin/main still holds the merge")
			}
			e.changed("new.txt")
			e.want(tt.want)
			e.want(map[string]string{"base.txt": "", "other.txt": "", ciFile: "on: push\n1\n2\n3\n4\n5\n"})
		})
	}
}

// #843 TD-1: a run whose whole change is in the base by now still makes its commit.
func TestAChangeTheBaseHoldsMakesAnEmptyCommit(t *testing.T) {
	ctx := context.Background()
	e := newStep(t, false)
	putFiles(t, e.r.Dir, map[string]string{"new.txt": "n\n"})
	tip := e.base(map[string]string{"new.txt": "n\n"})
	e.bring(tip)
	e.changed()
	if _, err := e.r.CommitAlways(ctx, "feat: x"); err != nil {
		t.Fatal(err)
	}
	if got := e.git("log", "-1", "--format=%s %P"); got != "feat: x "+tip {
		t.Errorf("last commit = %s", got)
	}
}
