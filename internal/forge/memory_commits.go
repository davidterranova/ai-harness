package forge

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"
)

// memCommit is a commit of the in-memory forge: the index-th one made on branch, 0 for the tip of a
// branch no commit was made on.
type memCommit struct {
	Commit
	branch string
	index  int
	files  map[string]string
}

// commitAt finds a commit by its hash. The tip of a branch has the branch's files as they are now, so
// what SetFile wrote since is in it. The caller holds m.mu.
func (m *Memory) commitAt(sha string) (memCommit, bool) {
	c, ok := m.commits[sha]
	for _, branch := range append(slices.Collect(maps.Keys(m.Files)), memoryTrunk) {
		if m.head(branch) != sha {
			continue
		}
		if !ok {
			c.Commit = Commit{SHA: sha, Changed: diffFiles(nil, m.Files[branch])}
		}
		c.branch, c.index, c.files = branch, len(m.Commits[branch]), m.Files[branch]
		return c, true
	}
	return c, ok
}

// keepTip records the tip of a branch, so that it stays readable by its hash once the branch moves on,
// and returns that hash. The caller holds m.mu.
func (m *Memory) keepTip(branch string) string {
	sha := m.head(branch)
	if c, ok := m.commitAt(sha); ok {
		c.files = maps.Clone(c.files)
		m.commits[sha] = c
	}
	return sha
}

// addCommit makes a commit on a branch, which then holds the files. The first parent is recorded
// already (keepTip). The caller holds m.mu.
func (m *Memory) addCommit(branch, message string, files map[string]string, parents ...string) {
	m.Files[branch] = files
	m.Commits[branch] = append(m.Commits[branch], message)
	sha := m.head(branch)
	m.commits[sha] = memCommit{
		Commit: Commit{SHA: sha, Parents: parents, Changed: diffFiles(m.commits[parents[0]].files, files)},
		branch: branch, index: len(m.Commits[branch]), files: maps.Clone(files),
	}
}

func (m *Memory) Commit(_ context.Context, sha string) (Commit, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.commitAt(sha)
	if !ok {
		return Commit{}, fmt.Errorf("commit %s: %w", sha, ErrNotFound)
	}
	out := c.Commit
	out.Parents = slices.Clone(out.Parents)
	out.Changed.Files = slices.Clone(out.Changed.Files)
	return out, nil
}

// MergePullRequest merges like a platform: the base takes what the head changed since it last took the
// base in, in one merge commit. A draft is refused, and so is every merge while MergeRefused is set.
func (m *Memory) MergePullRequest(_ context.Context, number int64, head string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.Pulls, func(p PullRequest) bool { return p.Number == number })
	if i < 0 {
		return fmt.Errorf("merge pull request #%d: %w", number, ErrNotFound)
	}
	pr := &m.Pulls[i]
	return MergeAtHead(number, head, func() (PullState, error) {
		s := PullState{Open: pr.Open, Merged: pr.Merged, Draft: pr.Draft, Merge: m.mergeState(*pr)}
		if !pr.Fork && m.hasBranch(pr.Head) {
			s.Head = m.head(pr.Head)
		}
		return s, nil
	}, func(MergeMethod) error {
		switch {
		case m.MergeRefused != "":
			return &MergeRefusal{Cause: ErrMergeRefused, Message: m.MergeRefused}
		case pr.Draft:
			return &MergeRefusal{Cause: ErrMergeRefused, Message: "the pull request is a draft"}
		}
		m.mergePull(pr)
		return nil
	})
}

// mergePull merges a pull request's head into its base. The caller holds m.mu.
func (m *Memory) mergePull(pr *PullRequest) {
	files := mergeFiles(m.synced[pr.Head][pr.Base], m.Files[pr.Base], m.Files[pr.Head])
	m.hold(pr.Base, pr.Head)
	m.addCommit(pr.Base, fmt.Sprintf("Merge pull request #%d", pr.Number), files, m.keepTip(pr.Base), m.keepTip(pr.Head))
	pr.Open, pr.Merged, pr.MergeCommit = false, true, m.head(pr.Base)
	if is, ok := m.issues[pr.Number]; ok {
		is.Open = false
		is.updated = time.Now()
	}
}

// mergeFiles is base with what head changed since mergeBase. The caller has checked for conflicts.
func mergeFiles(mergeBase, base, head map[string]string) map[string]string {
	out := map[string]string{}
	for p, content := range base {
		_, inHead := head[p]
		if _, inMergeBase := mergeBase[p]; inHead || !inMergeBase { // otherwise head deleted it
			out[p] = content
		}
	}
	for p, content := range head {
		if was, ok := mergeBase[p]; !ok || was != content {
			out[p] = content
		}
	}
	return out
}
