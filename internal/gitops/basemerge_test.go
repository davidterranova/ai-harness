package gitops

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const mergeBranch = "ai/7-x"

// history builds the branches of the base-merge tests in the seed clone of setup.
type history struct {
	t    *testing.T
	seed string
}

func (h history) git(args ...string) string {
	h.t.Helper()
	return strings.TrimSpace(run(h.t, h.seed, append([]string{"git"}, args...)...))
}

// commit writes a file on the checked-out branch, commits it, and returns the commit.
func (h history) commit(file, content string) string {
	h.t.Helper()
	if err := os.WriteFile(filepath.Join(h.seed, file), []byte(content), 0o644); err != nil {
		h.t.Fatal(err)
	}
	h.git("add", ".")
	h.git("commit", "--quiet", "-m", file)
	return h.git("rev-parse", "HEAD")
}

// onMain commits a file on main and goes back to the branch.
func (h history) onMain(file, content string) string {
	h.t.Helper()
	h.git("checkout", "--quiet", "main")
	sha := h.commit(file, content)
	h.git("checkout", "--quiet", mergeBranch)
	return sha
}

func (h history) merge(ref string) string {
	h.t.Helper()
	h.git("merge", "--quiet", "--no-ff", "--no-edit", ref)
	return h.git("rev-parse", "HEAD")
}

// newHistory is a main branch and the engine's first commit on mergeBranch, which is checked out.
func newHistory(t *testing.T) (history, string) {
	t.Helper()
	r := setup(t)
	h := history{t: t, seed: filepath.Join(filepath.Dir(r.Dir), "seed")}
	h.git("checkout", "--quiet", "-B", "main")
	h.commit("shared.txt", "1\n2\n3\n4\n5\n6\n7\n")
	h.git("checkout", "--quiet", "-b", mergeBranch)
	return h, h.commit("shared.txt", "1\n2\n3\n4\n5\n6\nengine\n")
}

func (h history) push() {
	h.t.Helper()
	h.git("push", "--quiet", "--force", "origin", "main", mergeBranch)
}

// shallowClone is a depth-1 clone of main, as the reconcile's working copy is.
func (h history) shallowClone() Repo {
	h.t.Helper()
	root := filepath.Dir(h.seed)
	dir := filepath.Join(root, "shallow")
	run(h.t, root, "git", "clone", "--quiet", "--depth", "1", "file://"+filepath.Join(root, "origin.git"), dir)
	return Repo{Dir: dir}
}

// AC-23, AC-24, EC-11, EC-12, EC-17, TD-7: only clean merges of the base on top of the engine's head
// count, read from a depth-1 clone.
func TestOnlyMergesBase(t *testing.T) {
	tests := []struct {
		name string
		// build adds commits after the engine's head and returns the head to check.
		build func(h history) string
		want  bool
	}{
		{"one clean merge", func(h history) string {
			h.onMain("base.txt", "base\n")
			return h.merge("main")
		}, true},
		{"two clean merges in a row", func(h history) string {
			h.onMain("base.txt", "base\n")
			h.merge("main")
			h.onMain("base2.txt", "base\n")
			return h.merge("main")
		}, true},
		{"both sides changed one file, without a conflict", func(h history) string {
			h.onMain("shared.txt", "base\n2\n3\n4\n5\n6\n7\n")
			return h.merge("main")
		}, true},
		{"a resolved conflict", func(h history) string {
			h.onMain("shared.txt", "1\n2\n3\n4\n5\n6\nbase\n")
			h.git("merge", "--quiet", "--no-commit", "-s", "ours", "main")
			return h.commit("shared.txt", "1\n2\n3\n4\n5\n6\nboth\n")
		}, false},
		{"an extra change inside a clean merge", func(h history) string {
			h.onMain("base.txt", "base\n")
			h.git("merge", "--quiet", "--no-ff", "--no-commit", "main")
			return h.commit("extra.txt", "a person's own\n")
		}, false},
		{"a person's own commit", func(h history) string { return h.commit("own.txt", "own\n") }, false},
		{"a merge on top of a person's own commit", func(h history) string {
			h.commit("own.txt", "own\n")
			h.onMain("base.txt", "base\n")
			return h.merge("main")
		}, false},
		{"a merge of a branch that is not the base", func(h history) string {
			h.git("checkout", "--quiet", "-b", "other", "main")
			h.commit("other.txt", "other\n")
			h.git("checkout", "--quiet", mergeBranch)
			return h.merge("other")
		}, false},
		{"a merge made from the base's side", func(h history) string {
			h.onMain("base.txt", "base\n")
			h.git("checkout", "--quiet", "--detach", "main")
			head := h.merge(mergeBranch)
			h.git("branch", "--force", mergeBranch, head)
			return head
		}, false},
		{"a rebased branch", func(h history) string {
			h.onMain("base.txt", "base\n")
			h.git("rebase", "--quiet", "main")
			return h.git("rev-parse", "HEAD")
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, engine := newHistory(t)
			head := tt.build(h)
			h.push()
			clone := h.shallowClone()
			before := run(t, clone.Dir, "git", "rev-parse", "HEAD")
			got, err := clone.OnlyMergesBase(context.Background(), mergeBranch, "main", engine, head)
			if err != nil || got != tt.want {
				t.Fatalf("OnlyMergesBase = %t, %v; want %t", got, err, tt.want)
			}
			if after := run(t, clone.Dir, "git", "rev-parse", "HEAD"); after != before || run(t, clone.Dir, "git", "status", "--porcelain") != "" {
				t.Error("the check changed the checkout")
			}
		})
	}
}

// AC-4, AC-5, AC-6 of #688: with the engine's own commits given, one of them with a single parent is
// accepted among the clean merges, and nothing else is.
func TestOnlyMergesBaseWithOwnCommits(t *testing.T) {
	const message = "ci: apply the CI changes handed over in #5"
	applied := func(h history, content string) string {
		h.commit("ci.yaml", content)
		h.git("commit", "--quiet", "--amend", "-m", message)
		return h.git("rev-parse", "HEAD")
	}
	tests := map[string]struct {
		// build adds commits after the approved one and returns the head and the engine's own commits.
		build func(h history) (head string, own []string)
		want  bool
	}{
		"an own commit": {func(h history) (string, []string) {
			sha := applied(h, "new\n")
			return sha, []string{strings.ToUpper(sha)}
		}, true},
		"own commits and clean merges, mixed": {func(h history) (string, []string) {
			h.onMain("base.txt", "base\n")
			h.merge("main")
			first := applied(h, "new\n")
			second := applied(h, "newer\n")
			h.onMain("base2.txt", "base\n")
			return h.merge("main"), []string{second, first}
		}, true},
		"a person's commit with the message of an apply": {func(h history) (string, []string) {
			return applied(h, "new\n"), nil
		}, false},
		"a person's commit under an own one": {func(h history) (string, []string) {
			h.commit("own.txt", "a person's\n")
			sha := applied(h, "new\n")
			return sha, []string{sha}
		}, false},
		"a person's commit on top of an own one": {func(h history) (string, []string) {
			sha := applied(h, "new\n")
			return h.commit("own.txt", "a person's\n"), []string{sha}
		}, false},
		"a resolved conflict under an own one": {func(h history) (string, []string) {
			h.onMain("shared.txt", "1\n2\n3\n4\n5\n6\nbase\n")
			h.git("merge", "--quiet", "--no-commit", "-s", "ours", "main")
			h.commit("shared.txt", "1\n2\n3\n4\n5\n6\nboth\n")
			sha := applied(h, "new\n")
			return sha, []string{sha}
		}, false},
		"a merge named as an own commit": {func(h history) (string, []string) {
			h.git("checkout", "--quiet", "-b", "other", "main")
			h.commit("other.txt", "other\n")
			h.git("checkout", "--quiet", mergeBranch)
			sha := h.merge("other")
			return sha, []string{sha}
		}, false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			h, approved := newHistory(t)
			head, own := tt.build(h)
			h.push()
			got, err := h.shallowClone().OnlyMergesBase(context.Background(), mergeBranch, "main", approved, head, own...)
			if err != nil || got != tt.want {
				t.Fatalf("OnlyMergesBase = %t, %v; want %t", got, err, tt.want)
			}
		})
	}
}

// EC-13: what the engine cannot tell is an error, never an answer.
func TestOnlyMergesBaseErrors(t *testing.T) {
	h, engine := newHistory(t)
	h.push()
	clone := h.shallowClone()
	tests := map[string]struct{ branch, base, from, head string }{
		"a head the clone does not hold": {mergeBranch, "main", engine, strings.Repeat("ab", 20)},
		"a branch that is gone":          {"gone", "main", engine, engine},
		"a base that is gone":            {mergeBranch, "gone", engine, engine},
		"a head that is not a hash":      {mergeBranch, "main", engine, "HEAD"},
		"a start that is not a hash":     {mergeBranch, "main", "--all", engine},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got, err := clone.OnlyMergesBase(context.Background(), tt.branch, tt.base, tt.from, tt.head); err == nil || got {
				t.Errorf("OnlyMergesBase = %t, %v; want an error", got, err)
			}
		})
	}
}

// FR-8, AC-32, A-14: the earlier commits follow first parents, stop at the base, and are read from a
// shallow clone too.
func TestEarlierCommits(t *testing.T) {
	ctx := context.Background()
	h, first := newHistory(t)
	second := h.commit("second.txt", "2\n")
	h.git("checkout", "--quiet", "-b", "part", first)
	h.commit("part.txt", "part\n")
	h.git("checkout", "--quiet", mergeBranch)
	partMerge := h.merge("part")
	h.onMain("base.txt", "base\n")
	head := h.merge("main")
	h.push()
	clone := h.shallowClone()
	if _, err := clone.PrepareBranch(ctx, mergeBranch, "main"); err != nil {
		t.Fatal(err)
	}
	tests := map[string]struct {
		commit string
		want   []string
	}{
		"the head":               {head, []string{partMerge, second, first}},
		"a commit in the middle": {second, []string{first}},
		"the first commit":       {first, nil},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := clone.EarlierCommits(ctx, mergeBranch, "main", tt.commit)
			if err != nil || !slices.Equal(got, tt.want) {
				t.Errorf("EarlierCommits = %v, %v; want %v", got, err, tt.want)
			}
		})
	}
	for _, commit := range []string{"HEAD", strings.Repeat("ab", 20)} {
		if got, err := clone.EarlierCommits(ctx, mergeBranch, "main", commit); err == nil {
			t.Errorf("EarlierCommits(%s) = %v; want an error", commit, got)
		}
	}
}
