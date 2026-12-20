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

// controlPaths are the files and directories of the git directory that make git run a command or
// change what it reads and where it sends the token: the configuration, the hooks, the attributes and
// excludes of info/, the alternates of objects/info/, and the shallow file (#445, FR-11).
var controlPaths = []string{"config", "config.worktree", "hooks", "info", "objects/info", "shallow"}

// Guard is what an agent call must leave as it found in a checkout: the control files of the git
// directory, put back as they were whatever the agent did, and the git state (HEAD, the refs, a merge in
// progress), which the agent must not change (#445, FR-10, FR-11).
type Guard struct {
	gitDir string
	// files maps each control path that existed, and every file under one, to its content.
	files map[string]controlFile
	state gitState
}

type controlFile struct {
	mode fs.FileMode
	data []byte // the target of a symbolic link
}

type gitState struct {
	headRef, head, mergeHead string
	refs                     map[string]string
}

// stash is the one ref an agent may change: it may stash and pop its own work.
const stash = "refs/stash"

// Record records the checkout's control files and git state before an agent call.
func (r Repo) Record(ctx context.Context) (*Guard, error) {
	out, err := r.git(ctx, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil, fmt.Errorf("find the git directory: %w", err)
	}
	g := &Guard{gitDir: strings.TrimSpace(out), files: map[string]controlFile{}}
	for _, p := range controlPaths {
		if err := g.recordPath(p); err != nil {
			return nil, fmt.Errorf("record .git/%s: %w", p, err)
		}
	}
	if g.state, err = r.state(ctx, g.gitDir); err != nil {
		return nil, err
	}
	return g, nil
}

func (g *Guard) recordPath(rel string) error {
	root := filepath.Join(g.gitDir, rel)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		name, _ := filepath.Rel(g.gitDir, path)
		f := controlFile{mode: info.Mode()}
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			f.data = []byte(target)
		case info.Mode().IsRegular():
			if f.data, err = os.ReadFile(path); err != nil {
				return err
			}
		case !info.IsDir():
			return nil // a socket or a pipe: nothing git reads as configuration
		}
		g.files[name] = f
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// state reads HEAD (its branch, if any, and its commit), every ref but refs/stash, and MERGE_HEAD.
func (r Repo) state(ctx context.Context, gitDir string) (gitState, error) {
	var s gitState
	if out, err := r.git(ctx, "symbolic-ref", "-q", "HEAD"); err == nil {
		s.headRef = strings.TrimSpace(out)
	}
	if out, err := r.git(ctx, "rev-parse", "-q", "--verify", "HEAD"); err == nil {
		s.head = strings.TrimSpace(out)
	}
	if b, err := os.ReadFile(filepath.Join(gitDir, "MERGE_HEAD")); err == nil {
		s.mergeHead = strings.TrimSpace(string(b))
	}
	out, err := r.git(ctx, "for-each-ref", "--format=%(refname) %(objectname)")
	if err != nil {
		return s, fmt.Errorf("list the refs: %w", err)
	}
	s.refs = map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if name, obj, ok := strings.Cut(strings.TrimSpace(line), " "); ok && name != stash {
			s.refs[name] = obj
		}
	}
	return s, nil
}

// StateChangedError is an agent call that changed the git state: a commit, a moved branch or HEAD, a
// merge in progress it ended, started or replaced (#445, FR-10, A-5). Changes says each in words.
type StateChangedError struct {
	Changes []string
}

func (e *StateChangedError) Error() string {
	return "the agent changed the git state, which only the engine may: " + strings.Join(e.Changes, "; ") + ". Nothing was pushed"
}

// After puts the control files back as Record found them, before any other git command, then compares
// the git state with the recorded one. A change is a *StateChangedError, and the checkout is then reset
// to the recorded HEAD, its refs put back and every uncommitted change dropped, so nothing the agent
// committed is pushed by a later run of the job. The merge in progress, if the agent ended it, is not
// started again: the run fails.
func (g *Guard) After(ctx context.Context, r Repo) error {
	if err := g.restore(); err != nil {
		return err
	}
	now, err := r.state(ctx, g.gitDir)
	if err != nil {
		return err
	}
	changes := g.state.diff(now)
	if len(changes) == 0 {
		return nil
	}
	if err := g.reset(ctx, r, now); err != nil {
		return errors.Join(&StateChangedError{Changes: changes}, fmt.Errorf("reset the checkout: %w", err))
	}
	return &StateChangedError{Changes: changes}
}

// restore removes every control path and writes back what Record found.
func (g *Guard) restore() error {
	for _, p := range controlPaths {
		if err := os.RemoveAll(filepath.Join(g.gitDir, p)); err != nil {
			return fmt.Errorf("restore .git/%s: %w", p, err)
		}
	}
	names := make([]string, 0, len(g.files))
	for n := range g.files {
		names = append(names, n)
	}
	slices.Sort(names) // a directory before what it holds
	for _, n := range names {
		f, path := g.files[n], filepath.Join(g.gitDir, n)
		var err error
		switch {
		case f.mode.IsDir():
			err = os.MkdirAll(path, f.mode.Perm())
		case f.mode&fs.ModeSymlink != 0:
			err = os.Symlink(string(f.data), path)
		default:
			err = os.WriteFile(path, f.data, f.mode.Perm())
		}
		if err != nil {
			return fmt.Errorf("restore .git/%s: %w", n, err)
		}
	}
	return nil
}

// diff words each difference between the recorded state s and now.
func (s gitState) diff(now gitState) []string {
	var out []string
	if s.headRef != now.headRef {
		out = append(out, fmt.Sprintf("HEAD moved from %s to %s", orDetached(s.headRef), orDetached(now.headRef)))
	}
	if s.head != now.head {
		out = append(out, fmt.Sprintf("HEAD's commit moved from %s to %s (a commit, a reset or a checkout)", short(s.head), short(now.head)))
	}
	switch {
	case s.mergeHead != "" && now.mergeHead == "":
		out = append(out, fmt.Sprintf("the merge in progress (MERGE_HEAD %s) was ended", short(s.mergeHead)))
	case s.mergeHead == "" && now.mergeHead != "":
		out = append(out, fmt.Sprintf("a merge was started (MERGE_HEAD %s)", short(now.mergeHead)))
	case s.mergeHead != now.mergeHead:
		out = append(out, fmt.Sprintf("the merge in progress was replaced (MERGE_HEAD %s, now %s)", short(s.mergeHead), short(now.mergeHead)))
	}
	names := make([]string, 0, len(s.refs)+len(now.refs))
	for n := range s.refs {
		names = append(names, n)
	}
	for n := range now.refs {
		if _, ok := s.refs[n]; !ok {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	for _, n := range names {
		was, is := s.refs[n], now.refs[n]
		switch {
		case was == is:
		case was == "":
			out = append(out, fmt.Sprintf("ref %s was created at %s", n, short(is)))
		case is == "":
			out = append(out, fmt.Sprintf("ref %s was deleted (it was at %s)", n, short(was)))
		default:
			out = append(out, fmt.Sprintf("ref %s moved from %s to %s", n, short(was), short(is)))
		}
	}
	return out
}

// reset brings the checkout back to the recorded state: the refs, HEAD, and a clean working tree.
func (g *Guard) reset(ctx context.Context, r Repo, now gitState) error {
	for n := range now.refs {
		if _, ok := g.state.refs[n]; !ok {
			if _, err := r.git(ctx, "update-ref", "-d", n); err != nil {
				return err
			}
		}
	}
	for n, obj := range g.state.refs {
		if now.refs[n] != obj {
			if _, err := r.git(ctx, "update-ref", n, obj); err != nil {
				return err
			}
		}
	}
	switch {
	case g.state.head == "":
	case g.state.headRef != "":
		if _, err := r.git(ctx, "symbolic-ref", "HEAD", g.state.headRef); err != nil {
			return err
		}
	default:
		if _, err := r.git(ctx, "update-ref", "--no-deref", "HEAD", g.state.head); err != nil {
			return err
		}
	}
	return r.Discard(ctx)
}

func orDetached(ref string) string {
	if ref == "" {
		return "a detached HEAD"
	}
	return ref
}

func short(hash string) string {
	if hash == "" {
		return "none"
	}
	if len(hash) > 12 {
		return hash[:12]
	}
	return hash
}
