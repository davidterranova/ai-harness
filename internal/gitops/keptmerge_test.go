package gitops

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	keptHead = "ai/6-x"
	keptCI   = ".gitea/workflows/ci.yaml"
)

// keptEnv is a partial merge of main into ai/6-x, kept on a branch of its own: a.go is resolved, b.go is
// not, and the engine's clone r is as the next run finds it.
type keptEnv struct {
	t    *testing.T
	r    Repo
	seed string
	kept KeptMerge
}

// commit writes the files ("" deletes one) on a branch of origin and returns the commit.
func (e keptEnv) commit(branch string, files map[string]string) string {
	e.t.Helper()
	run(e.t, e.seed, "git", "fetch", "--quiet", "origin")
	run(e.t, e.seed, "git", "checkout", "--quiet", "-B", branch, "origin/"+branch)
	e.write(e.seed, files)
	run(e.t, e.seed, "git", "add", "--all")
	run(e.t, e.seed, "git", "commit", "--quiet", "-m", "change "+branch)
	run(e.t, e.seed, "git", "push", "--quiet", "origin", branch)
	return strings.TrimSpace(run(e.t, e.seed, "git", "rev-parse", "HEAD"))
}

func (e keptEnv) write(dir string, files map[string]string) {
	e.t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if content == "" {
			if err := os.Remove(path); err != nil {
				e.t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			e.t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			e.t.Fatal(err)
		}
	}
}

func (e keptEnv) read(name string) string {
	b, err := os.ReadFile(filepath.Join(e.r.Dir, name))
	if err != nil {
		return ""
	}
	return string(b)
}

// merge prepares the branch and merges main into it.
func (e keptEnv) merge() MergeResult {
	e.t.Helper()
	ctx := context.Background()
	if err := e.r.Discard(ctx); err != nil {
		e.t.Fatal(err)
	}
	if existed, err := e.r.PrepareBranch(ctx, keptHead, "main"); err != nil || !existed {
		e.t.Fatalf("PrepareBranch = %t, %v", existed, err)
	}
	m, err := e.r.MergeBase(ctx, keptHead, "main")
	if err != nil || len(m.Conflicts) == 0 {
		e.t.Fatalf("MergeBase = %+v, %v; want conflicts", m, err)
	}
	return m
}

func newKeptEnv(t *testing.T) *keptEnv {
	t.Helper()
	ctx := context.Background()
	r := setup(t)
	e := &keptEnv{t: t, r: r, seed: filepath.Join(filepath.Dir(r.Dir), "seed")}
	e.commit("main", map[string]string{"a.go": "start\n", "b.go": "start\n", "gone.go": "start\n", "same.go": "start\n"})
	run(t, e.seed, "git", "push", "--quiet", "origin", "main:"+keptHead)
	head := e.commit(keptHead, map[string]string{"a.go": "head\n", "b.go": "head\n", "gone.go": "head\n", keptCI: "on: head\n"})
	base := e.commit("main", map[string]string{"a.go": "main\n", "b.go": "main\n", "gone.go": "", keptCI: "on: main\n"})

	m := e.merge()
	if m.Base != base || !slices.Equal(m.Conflicts, []string{keptCI, "a.go", "b.go", "gone.go"}) || !slices.Equal(m.Unmarked, []string{"gone.go"}) {
		t.Fatalf("merge = %+v, base %s", m, base)
	}
	before, err := r.WorkTree(ctx)
	if err != nil {
		t.Fatal(err)
	}
	e.write(r.Dir, map[string]string{"a.go": "both\n", "helper.go": "new\n", "same.go": "", "dir/x.go": "x\n"})
	if after, err := r.WorkTree(ctx); err != nil || after == before {
		t.Fatalf("WorkTree = %s, %v; want it changed", after, err)
	}
	if err := r.Restore(ctx, []string{keptCI}); err != nil {
		t.Fatal(err)
	}
	short, err := r.Commit(ctx, "partial")
	if err != nil {
		t.Fatal(err)
	}
	sha, _ := r.HeadCommit(ctx)
	e.kept = KeptMerge{Branch: keptHead + "-kept-" + short, SHA: sha, Head: head, Base: base, Unresolved: []string{keptCI, "b.go", "gone.go"}}
	if err := r.Push(ctx, e.kept.Branch); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestContinueMerge(t *testing.T) {
	ctx := context.Background()
	for name, tt := range map[string]struct {
		then      func(e *keptEnv)
		files     map[string]string // content after the continuation; "" for a file that is not there
		conflicts []string          // besides the CI file, a.go, b.go and gone.go
		marked    []string
		unmarked  []string
	}{
		"nothing gained": {marked: []string{keptCI, "b.go"}, unmarked: []string{"gone.go"}},
		"the head gained": {then: func(e *keptEnv) { e.commit(keptHead, map[string]string{"h.go": "h\n"}) },
			files: map[string]string{"h.go": "h\n"}, marked: []string{keptCI, "b.go"}, unmarked: []string{"gone.go"}},
		"the base gained": {then: func(e *keptEnv) { e.commit("main", map[string]string{"m.go": "m\n"}) },
			files: map[string]string{"m.go": "m\n"}, marked: []string{keptCI, "b.go"}, unmarked: []string{"gone.go"}},
		"both gained": {then: func(e *keptEnv) {
			e.commit(keptHead, map[string]string{"h.go": "h\n"})
			e.commit("main", map[string]string{"m.go": "m\n"})
		}, files: map[string]string{"h.go": "h\n", "m.go": "m\n"}, marked: []string{keptCI, "b.go"}, unmarked: []string{"gone.go"}},
		"a new conflict in a resolved file": {then: func(e *keptEnv) { e.commit("main", map[string]string{"a.go": "main again\n"}) },
			files: map[string]string{"a.go": "*"}, marked: []string{keptCI, "a.go", "b.go"}, unmarked: []string{"gone.go"}},
		"a file the run deleted was changed on the base": {then: func(e *keptEnv) { e.commit("main", map[string]string{"same.go": "main\n"}) },
			files: map[string]string{"same.go": "main\n"}, conflicts: []string{"same.go"}, marked: []string{keptCI, "b.go"}, unmarked: []string{"gone.go", "same.go"}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newKeptEnv(t)
			if tt.then != nil {
				tt.then(e)
			}
			fresh := e.merge()
			ci := e.read(keptCI)
			m, why, err := e.r.ContinueMerge(ctx, "main", e.kept, fresh)
			if err != nil || why != "" {
				t.Fatalf("ContinueMerge = %q, %v", why, err)
			}
			want := uniq(append([]string{keptCI, "a.go", "b.go", "gone.go"}, tt.conflicts...))
			if !slices.Equal(m.Conflicts, want) || !slices.Equal(m.Unmarked, tt.unmarked) || m.Base != fresh.Base {
				t.Errorf("merge = %+v, want conflicts %v, unmarked %v", m, want, tt.unmarked)
			}
			if got := e.r.WithMarkers(m.Conflicts); !slices.Equal(got, tt.marked) {
				t.Errorf("markers in %v, want %v", got, tt.marked)
			}
			files := map[string]string{"a.go": "both\n", "helper.go": "new\n", "same.go": "", "dir/x.go": "x\n", "gone.go": "head\n", keptCI: ci}
			for f, c := range tt.files {
				files[f] = c
			}
			for f, c := range files {
				if got := e.read(f); c != "*" && got != c {
					t.Errorf("%s = %q, want %q", f, got, c)
				}
			}
			// What the earlier run changed besides the conflicts is an edit of this merge too.
			if edited, err := e.r.Edited(ctx); err != nil || !slices.Contains(edited, "helper.go") || slices.Contains(edited, "h.go") || slices.Contains(edited, "m.go") {
				t.Errorf("Edited = %v, %v", edited, err)
			}

			head, _ := e.r.HeadCommit(ctx)
			e.write(e.r.Dir, map[string]string{"a.go": "done\n", "b.go": "done\n", keptCI: "on: main\n"})
			if _, err := e.r.Commit(ctx, "the merge"); err != nil {
				t.Fatal(err)
			}
			parents := strings.Fields(run(t, e.r.Dir, "git", "rev-list", "--parents", "-n1", "HEAD"))[1:]
			if !slices.Equal(parents, []string{head, fresh.Base}) {
				t.Errorf("parents = %v, want %s and %s", parents, head, fresh.Base)
			}
			if in, err := e.r.contains(ctx, "HEAD", e.kept.SHA); err != nil || in {
				t.Errorf("the kept commit is in the history: %t, %v", in, err)
			}
		})
	}
}

func TestContinueMergeRefusesWorkItCannotUse(t *testing.T) {
	ctx := context.Background()
	for name, tt := range map[string]struct {
		then func(e *keptEnv)
		want string
	}{
		"a deleted kept branch": {func(e *keptEnv) { run(t, e.seed, "git", "push", "--quiet", "origin", ":"+e.kept.Branch) }, "no longer exists"},
		"a kept branch that was replaced": {func(e *keptEnv) {
			run(t, e.seed, "git", "push", "--quiet", "--force", "origin", "main:"+e.kept.Branch)
		}, "no longer holds the commit"},
		"a rebased head": {func(e *keptEnv) {
			run(t, e.seed, "git", "checkout", "--quiet", "-B", "again", e.kept.Head+"^")
			e.write(e.seed, map[string]string{"b.go": "rebased\n"})
			run(t, e.seed, "git", "commit", "--quiet", "-am", "rebased")
			run(t, e.seed, "git", "push", "--quiet", "--force", "origin", "again:"+keptHead)
		}, "no longer contains"},
		"a base merged by hand": {func(e *keptEnv) {
			run(t, e.seed, "git", "checkout", "--quiet", "-B", keptHead, e.kept.Head)
			run(t, e.seed, "git", "merge", "--quiet", "-X", "ours", "-s", "ours", "-m", "by hand", e.kept.Base)
			run(t, e.seed, "git", "push", "--quiet", "origin", keptHead)
			e.commit("main", map[string]string{"b.go": "main again\n"})
		}, "already contains"},
		"a rewritten base": {func(e *keptEnv) {
			run(t, e.seed, "git", "checkout", "--quiet", "-B", "again", e.kept.Base+"^")
			e.write(e.seed, map[string]string{"b.go": "rewritten\n"})
			run(t, e.seed, "git", "commit", "--quiet", "-am", "rewritten")
			run(t, e.seed, "git", "push", "--quiet", "--force", "origin", "again:main")
		}, "`main` no longer contains"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newKeptEnv(t)
			tt.then(e)
			fresh := e.merge()
			before, err := e.r.WorkTree(ctx)
			if err != nil {
				t.Fatal(err)
			}
			m, why, err := e.r.ContinueMerge(ctx, "main", e.kept, fresh)
			if err != nil || !strings.Contains(why, tt.want) || !slices.Equal(m.Conflicts, fresh.Conflicts) {
				t.Errorf("ContinueMerge = %+v, %q, %v; want %q", m, why, err, tt.want)
			}
			if after, err := e.r.WorkTree(ctx); err != nil || after != before {
				t.Errorf("the working tree changed: %s, %s, %v", before, after, err)
			}
		})
	}
}

func TestContinueMergeErrors(t *testing.T) {
	e := newKeptEnv(t)
	fresh := e.merge()
	bad := e.kept
	bad.SHA = "--upload-pack=x"
	if _, _, err := e.r.ContinueMerge(context.Background(), "main", bad, fresh); err == nil || !strings.Contains(err.Error(), "not a full commit hash") {
		t.Errorf("a value that is no hash: %v", err)
	}
	run(t, e.r.Dir, "git", "remote", "set-url", "origin", filepath.Join(t.TempDir(), "none.git"))
	if _, why, err := e.r.ContinueMerge(context.Background(), "main", e.kept, fresh); err == nil {
		t.Errorf("an unreachable remote is no deleted branch: %q", why)
	}
}

// WorkTree sees what an agent may push: new, deleted and changed files, not ignored ones nor CI files.
func TestWorkTreeLeavesOutCIAndIgnoredFiles(t *testing.T) {
	ctx := context.Background()
	e := newKeptEnv(t)
	e.commit("main", map[string]string{".gitignore": "*.log\n"})
	e.merge()
	hash := func() string {
		t.Helper()
		h, err := e.r.WorkTree(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	before, status := hash(), run(t, e.r.Dir, "git", "status", "--porcelain")
	e.write(e.r.Dir, map[string]string{keptCI: "on: agent\n", ".github/workflows/x.yaml": "on: push\n", "x.log": "x\n"})
	if hash() != before {
		t.Error("a CI file or an ignored one counts as a change")
	}
	e.write(e.r.Dir, map[string]string{"gone.go": ""})
	if hash() == before {
		t.Error("a deleted file counts as no change")
	}
	e.write(e.r.Dir, map[string]string{"gone.go": "head\n", keptCI: "on: push\n"})
	if got := run(t, e.r.Dir, "git", "status", "--porcelain"); !strings.Contains(got, strings.TrimSpace(strings.Split(status, "\n")[0])) {
		t.Errorf("the index changed:\n%s\nwas\n%s", got, status)
	}
}
