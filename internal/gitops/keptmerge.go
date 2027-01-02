package gitops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// A `/ai resolve-conflicts` that a time limit stops keeps its partial merge as one merge commit on a
// branch of its own (TD-7 of #808). The next attempt makes a fresh merge and lays over it the kept tree,
// into which git has merged what the head and then the base gained: the fresh merge stays in progress, so
// the kept commit never enters the history of the pull request.

// KeptMerge is a partial merge an earlier run kept: the branch and the commit that hold it, the pull
// request's head and the base commit it merged, and the files it left unresolved.
type KeptMerge struct {
	Branch, SHA string
	Head, Base  string
	Unresolved  []string
}

// ContinueMerge continues the merge of origin/<base> in progress, which MergeBaseAs left with the
// conflicts fresh, from the kept one. It returns the merge with every conflict of the fresh merge, of the
// kept one and of what the branches gained since; Unmarked are those still open that hold no marker. When
// the kept merge cannot be used (TD-9 of #808), why says it and the working tree stays as it is. A head
// that already holds the kept base commit is among these cases.
//
// Protected paths always come from the fresh merge. The index stays the fresh merge's too, so Edited lists
// what the earlier run changed besides the conflicts.
func (r Repo) ContinueMerge(ctx context.Context, base string, kept KeptMerge, fresh MergeResult) (m MergeResult, why string, err error) {
	if why, err := r.keptUnusable(ctx, base, kept); err != nil || why != "" {
		return fresh, why, err
	}
	tree, gained, err := r.combine(ctx, kept.SHA, "HEAD", "refs/remotes/origin/"+base)
	if err != nil {
		return fresh, "", fmt.Errorf("merge what the branches gained into the kept merge: %w", err)
	}
	if err := r.overlay(ctx, tree); err != nil {
		return fresh, "", fmt.Errorf("put the kept merge in the working tree: %w", err)
	}
	agents := func(paths []string) []string { // without the protected ones, which are the fresh merge's
		prot := Protected(paths)
		return slices.DeleteFunc(slices.Clone(paths), func(p string) bool { return slices.Contains(prot, p) })
	}
	open := slices.Concat(agents(kept.Unresolved), agents(gained), Protected(fresh.Conflicts))
	all := uniq(slices.Concat(fresh.Conflicts, open))
	marked := r.WithMarkers(all)
	unmarked := slices.DeleteFunc(uniq(open), func(p string) bool { return slices.Contains(marked, p) })
	return MergeResult{Base: fresh.Base, Conflicts: all, Unmarked: unmarked}, "", nil
}

// keptUnusable says why the kept merge cannot be continued, "" when it can. It fetches the kept branch.
func (r Repo) keptUnusable(ctx context.Context, base string, kept KeptMerge) (string, error) {
	for _, c := range []string{kept.SHA, kept.Head, kept.Base} {
		if !IsCommitHash(c) {
			return "", fmt.Errorf("not a full commit hash: %q", c)
		}
	}
	var exit *exec.ExitError
	_, err := r.git(ctx, "ls-remote", "--exit-code", "origin", "refs/heads/"+kept.Branch)
	if errors.As(err, &exit) && exit.ExitCode() == 2 {
		return fmt.Sprintf("the branch `%s` no longer exists", kept.Branch), nil
	}
	if err != nil {
		return "", fmt.Errorf("look for the kept branch %s: %w", kept.Branch, err)
	}
	if _, err := r.git(ctx, "fetch", "--quiet", "origin", remoteRef(kept.Branch)); err != nil {
		return "", fmt.Errorf("fetch the kept branch %s: %w", kept.Branch, err)
	}
	for _, c := range []struct {
		commit, in string
		want       bool
		why        string
	}{
		{kept.SHA, "refs/remotes/origin/" + kept.Branch, true, fmt.Sprintf("the branch `%s` no longer holds the commit `%s`", kept.Branch, short(kept.SHA))},
		{kept.Head, "HEAD", true, fmt.Sprintf("the pull request's branch no longer contains `%s`, the commit it started from", short(kept.Head))},
		{kept.Base, "HEAD", false, fmt.Sprintf("the pull request's branch already contains `%s`, the base commit it merged", short(kept.Base))},
		{kept.Base, "refs/remotes/origin/" + base, true, fmt.Sprintf("`%s` no longer contains `%s`, the base commit it merged", base, short(kept.Base))},
	} {
		in, err := r.contains(ctx, c.in, c.commit)
		if err != nil {
			return "", err
		}
		if in != c.want {
			return c.why, nil
		}
	}
	return "", nil
}

// contains tells whether the history of ref holds the commit; a commit the checkout lacks is in none.
func (r Repo) contains(ctx context.Context, ref, commit string) (bool, error) {
	if _, err := r.git(ctx, "cat-file", "-e", commit+"^{commit}"); err != nil {
		if ctx.Err() != nil {
			return false, err
		}
		return false, nil
	}
	if _, err := r.git(ctx, "merge-base", "--is-ancestor", commit, ref); err != nil {
		return false, unlessExitOne(err)
	}
	return true, nil
}

// combine merges each ref into the commit, one after the other, without a working tree. It returns the
// resulting tree, with conflict markers where the merges conflict, and the paths they conflict in. The
// commits it makes on the way are on no ref.
func (r Repo) combine(ctx context.Context, commit string, refs ...string) (tree string, conflicts []string, err error) {
	for _, ref := range refs {
		merged, clash, err := r.mergeTrees(ctx, commit, ref)
		if err != nil {
			return "", nil, err
		}
		tree, conflicts = merged, append(conflicts, clash...)
		if commit, err = r.commitTree(ctx, tree, "Kept merge with "+ref, commit, ref); err != nil {
			return "", nil, err
		}
	}
	return tree, uniq(conflicts), nil
}

// mergeTrees merges two commits without a working tree. It returns the resulting tree, with conflict markers
// where the merge conflicts, and the paths it conflicts in.
func (r Repo) mergeTrees(ctx context.Context, ours, theirs string) (tree string, conflicts []string, err error) {
	var exit *exec.ExitError
	out, err := r.gitEnv(ctx, nil, "", "merge-tree", "--write-tree", "--name-only", "--no-messages", "-z", ours, theirs)
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) { // 1: the merge conflicts
		return "", nil, err
	}
	fields := splitZ(out) // the tree, then the conflicting paths
	if len(fields) == 0 {
		return "", nil, fmt.Errorf("git merge-tree of %s gave no tree", theirs)
	}
	return fields[0], uniq(fields[1:]), nil
}

// commitTree makes a commit of the tree-ish with these parents, on no ref, and returns its hash.
func (r Repo) commitTree(ctx context.Context, tree, message string, parents ...string) (string, error) {
	args := []string{"-c", "user.name=" + r.AuthorName, "-c", "user.email=" + r.AuthorEmail, "commit-tree", tree, "-m", message}
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	out, err := r.git(ctx, args...)
	return strings.TrimSpace(out), err
}

// overlay makes the files of the working tree those of tree, but for the protected paths, and leaves the
// index as it is.
func (r Repo) overlay(ctx context.Context, tree string) error {
	now, err := r.WorkTree(ctx)
	if err != nil {
		return err
	}
	return r.replaceFiles(ctx, now, tree, isProtected)
}

// replaceFiles turns the files of the working tree, which are those of the tree now, into those of tree, but
// for the paths skip picks (nil: none). The index and the ignored files stay as they are.
func (r Repo) replaceFiles(ctx context.Context, now, tree string, skip func(path string) bool) error {
	out, err := r.git(ctx, "diff-tree", "-r", "--no-renames", "--name-status", "-z", now, tree)
	if err != nil {
		return err
	}
	var write strings.Builder
	fields := splitZ(out)
	for i := 0; i+1 < len(fields); i += 2 {
		status, path := fields[i], fields[i+1]
		if skip != nil && skip(path) {
			continue
		}
		if status != "D" {
			write.WriteString(path + "\x00")
			continue
		}
		if err := os.Remove(filepath.Join(r.Dir, path)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
			if os.Remove(filepath.Join(r.Dir, dir)) != nil {
				break // not empty: git, too, keeps a directory that still holds files
			}
		}
	}
	if write.Len() == 0 {
		return nil
	}
	return r.withIndex(func(env []string) error {
		if _, err := r.gitEnv(ctx, env, "", "read-tree", tree); err != nil {
			return err
		}
		_, err := r.gitEnv(ctx, env, write.String(), "checkout-index", "--force", "-z", "--stdin")
		return err
	})
}

// WorkTree is the hash of the tree that Commit would record for the working tree, without the protected
// paths: equal hashes mean that nothing an agent may push changed in between. The index stays as it is.
func (r Repo) WorkTree(ctx context.Context) (string, error) {
	return r.treeOfIndex(ctx, func(env []string) error {
		args := append([]string{"rm", "--quiet", "--cached", "--force", "-r", "--ignore-unmatch", "--"}, ProtectedPrefixes...)
		_, err := r.gitEnv(ctx, env, "", args...)
		return err
	})
}

// treeOfIndex is the hash of the tree of the whole working tree, after edit changed it: edit gets the
// environment of an index of its own, which holds every file but the ignored ones.
func (r Repo) treeOfIndex(ctx context.Context, edit func(env []string) error) (string, error) {
	out, err := r.git(ctx, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	index, err := os.ReadFile(filepath.Join(strings.TrimSpace(out), "index"))
	if err != nil {
		return "", fmt.Errorf("read the index: %w", err)
	}
	var tree string
	err = r.withIndex(func(env []string) error {
		if err := os.WriteFile(strings.TrimPrefix(env[0], indexEnv), index, 0o600); err != nil {
			return err
		}
		if _, err := r.gitEnv(ctx, env, "", "add", "--all"); err != nil {
			return err
		}
		if err := edit(env); err != nil {
			return err
		}
		out, err := r.gitEnv(ctx, env, "", "write-tree")
		tree = strings.TrimSpace(out)
		return err
	})
	return tree, err
}

// indexEnv starts the variable that names git's index file.
const indexEnv = "GIT_INDEX_FILE="

// withIndex calls do with the environment that has git use an index file of its own, removed afterwards.
func (r Repo) withIndex(do func(env []string) error) error {
	dir, err := os.MkdirTemp("", "harness-index-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	return do([]string{indexEnv + filepath.Join(dir, "index")})
}

// splitZ splits the NUL-terminated output of git.
func splitZ(out string) []string {
	return slices.DeleteFunc(strings.Split(out, "\x00"), func(s string) bool { return s == "" })
}

// uniq is the paths sorted, each once.
func uniq(paths []string) []string {
	out := slices.Clone(paths)
	sort.Strings(out)
	return slices.Compact(out)
}
