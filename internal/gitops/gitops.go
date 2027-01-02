// Package gitops is the engine's git: it prepares the agent's branch, inspects and commits what the
// agent changed, and pushes. Agents never get git write access or the token (D5).
package gitops

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
)

// ProtectedPrefixes are paths an agent may not change: a same-repository pull request runs CI with
// the repository's secrets, so a changed workflow file could leak them.
var ProtectedPrefixes = []string{".gitea/", ".github/"}

// Credentials returns the user and token git authenticates with over HTTPS. It is asked before each
// git command that may reach the remote, so a short-lived token can be renewed between them.
type Credentials func(ctx context.Context) (user, token string, err error)

// Repo is a checkout the engine works in.
type Repo struct {
	Dir string
	// Credentials authenticate fetch and push through a one-off header, never stored in .git/config.
	// When it is nil, the fixed User and Token do, if Token is set.
	Credentials Credentials
	User, Token string
	// AuthorName and AuthorEmail sign the commits.
	AuthorName, AuthorEmail string
	// ForgeURL is the forge's base URL, the only one the auth header is sent to (TD-7). When it is
	// empty, it is the scheme and host of the checkout's origin remote; a remote that is not HTTP(S)
	// gets no header.
	ForgeURL string
}

// hardening are the options of every engine git call (TD-7, FR-6): the checkout's hooks and
// core.fsmonitor never run, whatever its .git/config or .git/hooks hold. The engine's git runs with the
// forge token, and an agent could write those before part 2's read-only mounts.
var hardening = []string{"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false"}

// authHeader is the one-off header git sends, scoped to the forge's base URL
// (http.<url>.extraHeader), or "" without credentials or without an HTTP(S) forge URL.
func (r Repo) authHeader(ctx context.Context) (string, error) {
	user, token := r.User, r.Token
	if r.Credentials != nil {
		var err error
		if user, token, err = r.Credentials(ctx); err != nil {
			return "", fmt.Errorf("git credentials: %w", err)
		}
	}
	if token == "" {
		return "", nil
	}
	base, err := r.forgeBase(ctx)
	if err != nil || base == "" {
		return "", err
	}
	return "http." + base + ".extraHeader=Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+token)), nil
}

// forgeBase is the scheme and host of ForgeURL, else of the origin remote, as "scheme://host[:port]/";
// "" when neither is an HTTP(S) URL. User information in the URL is dropped.
func (r Repo) forgeBase(ctx context.Context) (string, error) {
	raw := r.ForgeURL
	if raw == "" {
		cmd := exec.CommandContext(ctx, "git", append(slices.Clone(hardening), "config", "--get", "remote.origin.url")...)
		cmd.Dir = r.Dir
		out, err := cmd.Output()
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return "", nil // no origin remote
		}
		if err != nil {
			return "", fmt.Errorf("read the origin remote: %w", err)
		}
		raw = strings.TrimSpace(string(out))
	}
	return baseURL(raw), nil
}

// baseURL is "scheme://host[:port]/" of an HTTP(S) URL, or "".
func baseURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + u.Host + "/"
}

func (r Repo) git(ctx context.Context, args ...string) (string, error) {
	return r.gitIn(ctx, "", args...)
}

// gitIn runs git with stdin as its standard input, hardened (TD-7).
func (r Repo) gitIn(ctx context.Context, stdin string, args ...string) (string, error) {
	out, err := r.gitEnv(ctx, nil, stdin, args...)
	if err != nil {
		return "", err
	}
	return out, nil
}

// gitEnv is gitIn with env added to git's environment. It returns what git printed even when git fails.
func (r Repo) gitEnv(ctx context.Context, env []string, stdin string, args ...string) (string, error) {
	full := slices.Clone(hardening)
	header, err := r.authHeader(ctx)
	if err != nil {
		return "", err
	}
	if header != "" {
		full = append(full, "-c", header)
	}
	full = append(full, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Dir = r.Dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1")
	cmd.Env = append(cmd.Env, env...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		// Never echo the arguments: they carry the auth header.
		return out.String(), fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(errOut.String()))
	}
	return out.String(), nil
}

// PrepareBranch checks out the branch: the remote one if it exists (a resumed or reworked run),
// otherwise a new one from the base branch.
//
// Fetches name their refspec in full: the jobs check out with a shallow clone, which is
// single-branch, so a bare "git fetch origin <branch>" would only fill FETCH_HEAD and leave
// origin/<branch> missing.
func (r Repo) PrepareBranch(ctx context.Context, branch, base string) (existed bool, err error) {
	if err := r.fetchBase(ctx, base); err != nil {
		return false, err
	}
	if _, err := r.git(ctx, "fetch", "--quiet", "origin", remoteRef(branch)); err == nil {
		_, err = r.git(ctx, "checkout", "--quiet", "-B", branch, "origin/"+branch)
		return true, err
	}
	_, err = r.git(ctx, "checkout", "--quiet", "-B", branch, "origin/"+base)
	return false, err
}

// ResetBranch checks out the branch as a new one from the remote base branch, whatever the remote
// holds under that name: unlike PrepareBranch it never resumes the remote branch.
func (r Repo) ResetBranch(ctx context.Context, branch, base string) error {
	if err := r.fetchBase(ctx, base); err != nil {
		return err
	}
	_, err := r.git(ctx, "checkout", "--quiet", "-B", branch, "origin/"+base)
	return err
}

// fetchBase fetches the base branch as origin/<base>; its error names the base, which git's own does not
// (#461, EC-4).
func (r Repo) fetchBase(ctx context.Context, base string) error {
	if _, err := r.git(ctx, "fetch", "--quiet", "origin", remoteRef(base)); err != nil {
		return fmt.Errorf("fetch the base %s: %w", base, err)
	}
	return nil
}

// ForcePush pushes the current HEAD to the branch on origin, replacing what the branch held. It is
// for a branch the engine rebuilds from the base each time (a pull request's head stays open).
func (r Repo) ForcePush(ctx context.Context, branch string) error {
	_, err := r.git(ctx, "push", "--quiet", "--force", "origin", "HEAD:refs/heads/"+branch)
	return err
}

// MergeResult is the outcome of merging the base branch into the agent's branch.
type MergeResult struct {
	// Base is the full hash of the base commit that was merged; empty when nothing was.
	Base string
	// Merged is set when a clean merge commit was made.
	Merged bool
	// Conflicts lists the paths the merge could not combine. The merge is left in progress, with
	// conflict markers in the working tree, for the agent to resolve; Commit then completes it.
	Conflicts []string
	// Unmarked are the Conflicts git left without conflict markers: a file modified on one side and
	// deleted on the other, a binary file. Nothing in such a file tells later whether it is resolved.
	Unmarked []string
}

// MergeBase merges origin/<base> into the checked-out branch, which PrepareBranch resumed. Nothing
// happens when the branch already contains it. A merge that fails for a reason other than conflicts
// is aborted and returned as an error.
func (r Repo) MergeBase(ctx context.Context, branch, base string) (MergeResult, error) {
	return r.MergeBaseAs(ctx, branch, base, "")
}

// MergeBaseAs is MergeBase with the message of a clean merge's commit; an empty message keeps git's
// own ("Merge remote-tracking branch …"). A conflicting merge is committed later, by Commit, with the
// message given there.
func (r Repo) MergeBaseAs(ctx context.Context, branch, base, message string) (MergeResult, error) {
	// A shallow clone may lack the common ancestor, and git then refuses to merge.
	if err := r.unshallow(ctx, branch, base); err != nil {
		return MergeResult{}, err
	}
	if _, err := r.git(ctx, "merge-base", "--is-ancestor", "origin/"+base, "HEAD"); err == nil {
		return MergeResult{}, nil
	}
	return r.mergeOrigin(ctx, base, message)
}

// mergeOrigin merges origin/<base>, which HEAD lacks, as MergeBaseAs does, without a fetch.
func (r Repo) mergeOrigin(ctx context.Context, base, message string) (MergeResult, error) {
	args := []string{"-c", "user.name=" + r.AuthorName, "-c", "user.email=" + r.AuthorEmail, "merge", "--quiet", "--no-edit"}
	if message != "" {
		args = append(args, "-m", message)
	}
	merged, err := r.git(ctx, "rev-parse", "--verify", "origin/"+base+"^{commit}")
	if err != nil {
		return MergeResult{}, err
	}
	merged = strings.TrimSpace(merged)
	_, err = r.git(ctx, append(args, "origin/"+base)...)
	if err == nil {
		return MergeResult{Base: merged, Merged: true}, nil
	}
	out, derr := r.git(ctx, "diff", "--name-only", "--diff-filter=U")
	var conflicts []string
	for _, p := range strings.Split(out, "\n") {
		if p = strings.TrimSpace(p); p != "" {
			conflicts = append(conflicts, p)
		}
	}
	if derr != nil || len(conflicts) == 0 {
		_, _ = r.git(ctx, "merge", "--abort")
		return MergeResult{}, err
	}
	sort.Strings(conflicts)
	marked := r.WithMarkers(conflicts)
	unmarked := slices.DeleteFunc(slices.Clone(conflicts), func(p string) bool { return slices.Contains(marked, p) })
	return MergeResult{Base: merged, Conflicts: conflicts, Unmarked: unmarked}, nil
}

// unshallow fetches the whole history of the base and the branch when the checkout is a shallow clone,
// and does nothing otherwise.
func (r Repo) unshallow(ctx context.Context, branch, base string) error {
	if out, _ := r.git(ctx, "rev-parse", "--is-shallow-repository"); strings.TrimSpace(out) != "true" {
		return nil
	}
	refs := []string{remoteRef(base)}
	// The branch may exist only locally (a part's first round): fetching it would fail. It is the
	// base itself in MergeRemote, already in refs.
	if branch != base {
		if _, err := r.git(ctx, "ls-remote", "--exit-code", "--heads", "origin", branch); err == nil {
			refs = append(refs, remoteRef(branch))
		}
	}
	args := append([]string{"fetch", "--quiet", "--unshallow", "origin"}, refs...)
	_, err := r.git(ctx, args...)
	return err
}

// HeadCommit returns the full hash of the checked-out HEAD.
func (r Repo) HeadCommit(ctx context.Context) (string, error) {
	out, err := r.git(ctx, "rev-parse", "--verify", "HEAD")
	return strings.TrimSpace(out), err
}

// HeadFile is a file of the checked-out HEAD; Found is false when HEAD has no such file. It is the
// file cihandoff's rule reads (TD-6), so a checkout is a tree like the default branch.
type HeadFile = cihandoff.File

// FileAtHead reads a file of the checked-out HEAD, its content and its blob, without touching the
// working tree.
func (r Repo) FileAtHead(ctx context.Context, path string) (HeadFile, error) {
	out, err := r.git(ctx, "ls-tree", "-z", "HEAD", "--", path)
	if err != nil {
		return HeadFile{}, err
	}
	meta, name, ok := strings.Cut(strings.TrimSuffix(out, "\x00"), "\t")
	fields := strings.Fields(meta) // mode type blob
	if !ok || name != path || len(fields) != 3 || fields[1] != "blob" {
		return HeadFile{}, nil
	}
	content, err := r.git(ctx, "cat-file", "blob", fields[2])
	if err != nil {
		return HeadFile{}, err
	}
	return HeadFile{Content: content, SHA: fields[2], Found: true}, nil
}

// Ancestry is how a commit stands to the checked-out HEAD.
type Ancestry int

const (
	// Ancestor is a commit HEAD contains.
	Ancestor Ancestry = iota + 1
	// NotAncestor is a commit the checkout holds but HEAD does not contain (a rebased branch).
	NotAncestor
	// Missing is a commit the checkout does not hold, even after fetching the whole history.
	Missing
)

// String names the outcome, for logs and tests.
func (a Ancestry) String() string {
	switch a {
	case Ancestor:
		return "ancestor"
	case NotAncestor:
		return "not an ancestor"
	case Missing:
		return "missing"
	}
	return fmt.Sprintf("Ancestry(%d)", int(a))
}

// IsCommitHash reports whether s is a full commit hash: 40 (SHA-1) or 64 (SHA-256) hexadecimal
// characters, so that it can never be read as an option or a revision expression.
func IsCommitHash(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return false
		}
	}
	return true
}

// Ancestry reports whether the commit is an ancestor of the checked-out HEAD, the branch checked out
// from origin's branch onto base. A shallow clone first fetches the whole history of the base and the
// branch, as MergeBaseAs does. A commit that is not a full hash is refused without a git call.
func (r Repo) Ancestry(ctx context.Context, branch, base, commit string) (Ancestry, error) {
	if !IsCommitHash(commit) {
		return 0, fmt.Errorf("not a full commit hash: %q", commit)
	}
	if err := r.unshallow(ctx, branch, base); err != nil {
		return 0, err
	}
	if _, err := r.git(ctx, "cat-file", "-e", commit+"^{commit}"); err != nil {
		return Missing, nil
	}
	_, err := r.git(ctx, "merge-base", "--is-ancestor", commit, "HEAD")
	var exit *exec.ExitError
	switch {
	case err == nil:
		return Ancestor, nil
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		return NotAncestor, nil
	}
	return 0, err
}

// EarlierCommits lists the commits of the branch below the commit, nearest first, that origin's base does
// not hold (#658). It follows first parents only, so the commits a merge brought in are left out. A
// shallow clone first fetches the whole history of the base and the branch, as Ancestry does; nothing
// else changes. A commit that is not a full hash is refused without a git call.
func (r Repo) EarlierCommits(ctx context.Context, branch, base, commit string) ([]string, error) {
	if !IsCommitHash(commit) {
		return nil, fmt.Errorf("not a full commit hash: %q", commit)
	}
	if err := r.unshallow(ctx, branch, base); err != nil {
		return nil, err
	}
	out, err := r.git(ctx, "rev-list", "--first-parent", "--skip=1", commit, "^refs/remotes/origin/"+base, "--")
	if err != nil {
		return nil, err
	}
	return strings.Fields(out), nil
}

// OnlyMergesBase reports whether every commit of the branch after from, up to head, is a clean merge of
// the base (#658): walking first parents from head down to from, each commit has two parents, the
// second one is in the base's history, and its content is what git produces by merging the two without
// a conflict. own are the full hashes of commits the engine made itself: one of them with a single parent
// is accepted too (#694). A from that this walk does not meet (a rebased branch) gives false. A failed
// fetch, a head the clone does not hold, or a git without `merge-tree --write-tree` (before 2.38) is an
// error. The working tree, the index and the local branches stay as they are.
func (r Repo) OnlyMergesBase(ctx context.Context, branch, base, from, head string, own ...string) (bool, error) {
	for _, c := range []string{from, head} {
		if !IsCommitHash(c) {
			return false, fmt.Errorf("not a full commit hash: %q", c)
		}
	}
	if err := r.fetchBase(ctx, base); err != nil {
		return false, err
	}
	if _, err := r.git(ctx, "fetch", "--quiet", "origin", remoteRef(branch)); err != nil {
		return false, fmt.Errorf("fetch the branch %s: %w", branch, err)
	}
	if err := r.unshallow(ctx, branch, base); err != nil {
		return false, err
	}
	out, err := r.git(ctx, "rev-list", "--first-parent", "--parents", head, "--")
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		fields := strings.Fields(line) // the commit, then its parents
		if len(fields) > 0 && strings.EqualFold(fields[0], from) {
			return true, nil
		}
		if len(fields) == 2 && slices.ContainsFunc(own, func(c string) bool { return strings.EqualFold(c, fields[0]) }) {
			continue
		}
		if len(fields) != 3 {
			return false, nil
		}
		if ok, err := r.cleanBaseMerge(ctx, base, fields[0], fields[1], fields[2]); err != nil || !ok {
			return false, err
		}
	}
	return false, nil
}

// cleanBaseMerge reports whether the merge commit, of parents ours and theirs, merges a commit of
// origin's base and holds exactly what git makes of that merge.
func (r Repo) cleanBaseMerge(ctx context.Context, base, commit, ours, theirs string) (bool, error) {
	if _, err := r.git(ctx, "merge-base", "--is-ancestor", theirs, "refs/remotes/origin/"+base); err != nil {
		return false, unlessExitOne(err)
	}
	merged, err := r.git(ctx, "merge-tree", "--write-tree", "--no-messages", ours, theirs)
	if err != nil {
		return false, unlessExitOne(err) // 1: the merge conflicts, so a person resolved it
	}
	tree, err := r.git(ctx, "rev-parse", "--verify", commit+"^{tree}")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(merged) == strings.TrimSpace(tree), nil
}

// unlessExitOne is err, or nil when it is git's exit code 1, a plain "no" of the commands that answer by
// their exit code.
func unlessExitOne(err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil
	}
	return err
}

// MergeRemote fetches the branch from origin and merges it into the checked-out HEAD, as MergeBase
// merges a base branch: it brings in what the remote branch gained since PrepareBranch fetched it,
// after a push was Rejected. Only origin's branch is merged.
func (r Repo) MergeRemote(ctx context.Context, branch string) (MergeResult, error) {
	if _, err := r.git(ctx, "fetch", "--quiet", "origin", remoteRef(branch)); err != nil {
		return MergeResult{}, err
	}
	return r.MergeBase(ctx, branch, branch)
}

// Rejected reports whether a Push failed because the remote branch has commits HEAD lacks, as
// opposed to a refusal by the remote (protection, permission).
func Rejected(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrBranchMoved) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "non-fast-forward") || strings.Contains(msg, "fetch first") || strings.Contains(msg, "[rejected]")
}

// WithMarkers returns the paths that still hold a conflict marker.
func (r Repo) WithMarkers(paths []string) []string {
	var out []string
	for _, p := range paths {
		data, err := os.ReadFile(filepath.Join(r.Dir, p))
		if err != nil {
			continue // deleted: resolved
		}
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "<<<<<<< ") || strings.HasPrefix(line, ">>>>>>> ") {
				out = append(out, p)
				break
			}
		}
	}
	return out
}

// remoteRef is the refspec that fetches a branch into its remote-tracking ref.
func remoteRef(branch string) string {
	return "+refs/heads/" + branch + ":refs/remotes/origin/" + branch
}

// Changed returns the paths changed in the working tree, including new files.
func (r Repo) Changed(ctx context.Context) ([]string, error) {
	out, err := r.git(ctx, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, line := range strings.Split(out, "\n") {
		if len(line) < 4 {
			continue
		}
		p := strings.TrimSpace(line[3:])
		if i := strings.Index(p, " -> "); i >= 0 { // rename: keep both ends
			paths = append(paths, strings.Trim(p[:i], `"`))
			p = p[i+4:]
		}
		paths = append(paths, strings.Trim(p, `"`))
	}
	sort.Strings(paths)
	return paths, nil
}

// Edited returns the paths whose working tree differs from the index, and the untracked files. During
// a merge in progress, what the merge brought in is staged and what was edited after it is not, so
// these are the edits made after the merge. Unmerged paths are listed too.
func (r Repo) Edited(ctx context.Context) ([]string, error) {
	changed, err := r.git(ctx, "diff", "--name-only", "--no-renames")
	if err != nil {
		return nil, err
	}
	untracked, err := r.git(ctx, "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, p := range strings.Split(changed+"\n"+untracked, "\n") {
		if p = strings.TrimSpace(p); p != "" && !slices.Contains(paths, p) {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	return paths, nil
}

// Protected returns the changed paths under a protected prefix.
func Protected(paths []string) []string {
	var out []string
	for _, p := range paths {
		for _, prefix := range ProtectedPrefixes {
			if strings.HasPrefix(p, prefix) {
				out = append(out, p)
				break
			}
		}
	}
	return out
}

// reference is the commit an agent's changes are measured against: HEAD, or MERGE_HEAD during a
// merge in progress (see Restore). During one that BringBase left, it is the commit that holds the CI files
// of that merge: one that merged without a conflict keeps the merged content.
func (r Repo) reference(ctx context.Context) string {
	tip, err := r.commitOf(ctx, "MERGE_HEAD")
	if err != nil {
		return "HEAD"
	}
	// A merge that was given up may have left the ref: its parents tell which merge it is of.
	head, herr := r.commitOf(ctx, "HEAD")
	if out, err := r.git(ctx, "rev-list", "--parents", "-n", "1", openMerge, "--"); err == nil && herr == nil {
		if f := strings.Fields(out); len(f) == 3 && f[1] == head && f[2] == tip {
			return openMerge
		}
	}
	return "MERGE_HEAD"
}

// Patch returns the changes to the given paths, against the commit Restore brings them back to, as
// a patch `git apply` takes: new, deleted and binary files included, renames as a deletion and an
// addition. It stages the paths to see new files and deletions alike, so call Restore after it.
func (r Repo) Patch(ctx context.Context, paths []string) (string, error) {
	if len(paths) == 0 {
		return "", nil
	}
	for _, p := range paths {
		if _, err := os.Lstat(filepath.Join(r.Dir, p)); err == nil {
			if _, err := r.git(ctx, "add", "--all", "--", p); err != nil {
				return "", err
			}
			continue
		}
		if _, err := r.git(ctx, "rm", "--quiet", "--cached", "-r", "--ignore-unmatch", "--", p); err != nil {
			return "", err
		}
	}
	args := append([]string{"diff", "--cached", "--binary", "--full-index", "--no-renames", "--no-color", r.reference(ctx), "--"}, paths...)
	return r.git(ctx, args...)
}

// Restore undoes the changes to the given paths, in the index as well as the working tree (the
// implementer may run git rm and git mv): a path in HEAD goes back to its HEAD content, and any
// other path is unstaged and deleted.
//
// During a merge in progress, the merged-in side is the reference: the base branch's own changes to
// a protected path are part of the merge, not the agent's.
func (r Repo) Restore(ctx context.Context, paths []string) error {
	ref := r.reference(ctx)
	for _, p := range paths {
		if _, err := r.git(ctx, "cat-file", "-e", ref+":"+p); err == nil {
			if _, err := r.git(ctx, "checkout", "--quiet", ref, "--", p); err != nil {
				return err
			}
			continue
		}
		if _, err := r.git(ctx, "rm", "--quiet", "--cached", "-r", "--ignore-unmatch", "--", p); err != nil {
			return err
		}
		if err := os.RemoveAll(filepath.Join(r.Dir, p)); err != nil {
			return err
		}
	}
	return nil
}

// Discard drops every uncommitted change: the index and the tracked files go back to HEAD, and every
// untracked file goes, ignored ones and nested repositories included (#445, FR-9).
func (r Repo) Discard(ctx context.Context) error {
	if _, err := r.git(ctx, "reset", "--quiet", "--hard"); err != nil {
		return err
	}
	_, err := r.git(ctx, "clean", "--quiet", "-ffdx")
	return err
}

// Commit stages everything and commits it, completing a merge in progress; it returns the short
// hash. With nothing to commit (a clean merge already made its own commit) it returns HEAD's.
func (r Repo) Commit(ctx context.Context, message string) (string, error) {
	if out, err := r.git(ctx, "status", "--porcelain"); err == nil && strings.TrimSpace(out) == "" {
		out, err := r.git(ctx, "rev-parse", "--short=12", "HEAD")
		return strings.TrimSpace(out), err
	}
	return r.commitAll(ctx, message)
}

// CommitAlways is Commit, but it makes a commit with the message even when there is nothing to commit: after
// a merge of the base, whose own commit is not the run's, and which may hold the run's whole change already.
func (r Repo) CommitAlways(ctx context.Context, message string) (string, error) {
	return r.commitAll(ctx, message, "--allow-empty")
}

// commitAll stages everything and commits it, with these options of git commit too.
func (r Repo) commitAll(ctx context.Context, message string, options ...string) (string, error) {
	before, _ := r.git(ctx, "rev-parse", "-q", "--verify", "HEAD") // "" on an unborn branch
	if _, err := r.git(ctx, "add", "--all"); err != nil {
		return "", err
	}
	args := append([]string{"-c", "user.name=" + r.AuthorName, "-c", "user.email=" + r.AuthorEmail, "commit", "--quiet", "-m", message}, options...)
	if _, err := r.git(ctx, args...); err != nil {
		return "", err
	}
	if err := r.checkCommitted(ctx, strings.TrimSpace(before)); err != nil {
		return "", err
	}
	out, err := r.git(ctx, "rev-parse", "--short=12", "HEAD")
	return strings.TrimSpace(out), err
}

// ProtectedCommitError is a commit that changed a protected path: an agent's change there is handed
// off, never pushed (D13), so the commit is undone (#445, FR-16).
type ProtectedCommitError struct {
	Paths []string
}

func (e *ProtectedCommitError) Error() string {
	return fmt.Sprintf("the commit changes %s, which the engine hands off as a patch and never pushes (D13): the commit was undone and nothing was pushed", strings.Join(e.Paths, ", "))
}

// checkCommitted refuses the commit just made when it changes a protected path, that is when a
// protected path of HEAD differs from its content in every parent: index tricks (a skip-worktree or
// assume-unchanged flag, a blob staged with update-index) hide such a change from the working-tree
// check of the handoff. HEAD then goes back to before, the commit that was there.
func (r Repo) checkCommitted(ctx context.Context, before string) error {
	out, err := r.git(ctx, "rev-list", "--parents", "-n", "1", "HEAD")
	if err != nil {
		return err
	}
	fields := strings.Fields(out)
	var changed []string
	for i, parent := range fields[1:] {
		diff, err := r.git(ctx, "diff", "--name-only", "--no-renames", parent, "HEAD", "--")
		if err != nil {
			return err
		}
		paths := Protected(strings.Fields(diff))
		if i == 0 {
			changed = paths
			continue
		}
		changed = slices.DeleteFunc(changed, func(p string) bool { return !slices.Contains(paths, p) })
	}
	if len(fields) == 1 { // a root commit: every path is new
		diff, err := r.git(ctx, "ls-tree", "-r", "--name-only", "HEAD")
		if err != nil {
			return err
		}
		changed = Protected(strings.Fields(diff))
	}
	if len(changed) == 0 {
		return nil
	}
	if before == "" {
		return &ProtectedCommitError{Paths: changed}
	}
	if _, err := r.git(ctx, "reset", "--quiet", "--soft", before); err != nil {
		return errors.Join(&ProtectedCommitError{Paths: changed}, err)
	}
	return &ProtectedCommitError{Paths: changed}
}

var (
	// ErrBranchMoved is a push git refused because the remote branch holds commits HEAD lacks.
	ErrBranchMoved = errors.New("the remote branch moved")
	// ErrPushRefused is a push the remote refused for a reason of its own: a protected branch, or on
	// GitHub a workflow file the token may not change. The error's text gives the reason.
	ErrPushRefused = errors.New("the remote refused the push")
)

// Push pushes the current HEAD to the branch on origin, never forced. A push that git or the remote
// rejects is an ErrBranchMoved or an ErrPushRefused.
func (r Repo) Push(ctx context.Context, branch string) error {
	_, err := r.git(ctx, "push", "--quiet", "origin", "HEAD:refs/heads/"+branch)
	switch {
	case err == nil:
		return nil
	case strings.Contains(err.Error(), "[rejected]"), lostRace(err):
		return fmt.Errorf("%w: %w", ErrBranchMoved, err)
	case strings.Contains(err.Error(), "[remote rejected]"):
		return fmt.Errorf("%w: %w", ErrPushRefused, err)
	}
	return err
}

// lostRace reports whether the remote rejected a push because another one moved the branch while this one
// was under way. Git checked the push against the tip it had read, so the remote reports the rejection.
func lostRace(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "cannot lock ref") && strings.Contains(msg, "but expected") ||
		strings.Contains(msg, "incorrect old value provided")
}

// Diffstat summarises the last commit.
func (r Repo) Diffstat(ctx context.Context) (string, error) {
	out, err := r.git(ctx, "show", "--stat", "--format=", "HEAD")
	return strings.TrimSpace(out), err
}

// ErrNoCommit is a commit the checkout does not hold, or a ref with no commit before a time.
var ErrNoCommit = errors.New("no such commit")

// FetchRef fetches remoteRef from origin into localRef, replacing what localRef held, such as a pull
// request's refs/pull/<n>/head, which a clone does not fetch.
func (r Repo) FetchRef(ctx context.Context, remoteRef, localRef string) error {
	_, err := r.git(ctx, "fetch", "--quiet", "origin", "+"+remoteRef+":"+localRef)
	return err
}

// RefExists reports whether the checkout holds the ref, given in full (refs/…).
func (r Repo) RefExists(ctx context.Context, ref string) (bool, error) {
	_, err := r.git(ctx, "show-ref", "--verify", "--quiet", ref)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, err
}

// LastCommitBefore is the last commit of ref committed before t, following only first parents when
// firstParent is set (a base branch's own history). It wraps ErrNoCommit when there is none.
func (r Repo) LastCommitBefore(ctx context.Context, ref string, t time.Time, firstParent bool) (string, error) {
	args := []string{"rev-list", "-1"}
	if firstParent {
		args = append(args, "--first-parent")
	}
	args = append(args, fmt.Sprintf("--before=@%d", t.Unix()), ref, "--")
	out, err := r.git(ctx, args...)
	if err != nil {
		return "", err
	}
	commit := strings.TrimSpace(out)
	if commit == "" {
		return "", fmt.Errorf("last commit of %s before %s: %w", ref, t.UTC().Format(time.RFC3339), ErrNoCommit)
	}
	return commit, nil
}

// CommonAncestor is the best common ancestor of two revisions (git merge-base), such as the commit a
// branch started from on its base. Two revisions without one wrap ErrNoCommit.
func (r Repo) CommonAncestor(ctx context.Context, a, b string) (string, error) {
	out, err := r.git(ctx, "merge-base", a, b)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", fmt.Errorf("common ancestor of %s and %s: %w", a, b, ErrNoCommit)
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// BranchFiles are the files that the branch's own commits from the commit from up to to change, sorted:
// the non-merge commits on to's first-parent line. A merge of the base into the branch does not add
// the base's files.
func (r Repo) BranchFiles(ctx context.Context, from, to string) ([]string, error) {
	out, err := r.git(ctx, "log", "--first-parent", "--no-merges", "--no-renames", "--name-only", "--format=", from+".."+to, "--")
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, p := range strings.Split(out, "\n") {
		if p = strings.TrimSpace(p); p != "" && !slices.Contains(paths, p) {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	return paths, nil
}

// CheckoutDetached checks out the commit with a detached HEAD. A value that is not a full commit hash
// is refused without a git call, and a commit the checkout does not hold; both wrap ErrNoCommit.
func (r Repo) CheckoutDetached(ctx context.Context, commit string) error {
	if !IsCommitHash(commit) {
		return fmt.Errorf("%q is not a full commit hash: %w", commit, ErrNoCommit)
	}
	if _, err := r.git(ctx, "cat-file", "-e", commit+"^{commit}"); err != nil {
		return fmt.Errorf("commit %s: %w", commit, ErrNoCommit)
	}
	_, err := r.git(ctx, "checkout", "--quiet", "--detach", commit)
	return err
}

// SetRef points ref at the commit.
func (r Repo) SetRef(ctx context.Context, ref, commit string) error {
	_, err := r.git(ctx, "update-ref", ref, commit)
	return err
}

// Clone clones url into dir, shallow when depth is positive, authenticating through the same one-off
// header: the token never lands in dir/.git/config, where an agent could read it.
func Clone(ctx context.Context, url, dir string, depth int, creds Credentials) error {
	args := []string{"clone", "--quiet"}
	if depth > 0 {
		args = append(args, "--depth", fmt.Sprint(depth))
	}
	// There is no origin remote yet to take the forge from: without ForgeURL no header is sent, and
	// the clone of a private repository fails.
	_, err := Repo{ForgeURL: url, Credentials: creds}.git(ctx, append(args, url, dir)...)
	return err
}
