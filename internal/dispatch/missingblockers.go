package dispatch

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// A part may wait for a ticket outside its split, whose work reaches the trunk after the part's parent
// branch was cut (#737). Before the implementer's first run on the part, the engine asks the platform
// whether the parent branch holds the merge that brought each blocker into the trunk. When one is
// missing, it merges the trunk into the parent branch (mergeTrunk), with no agent run. When that
// conflicts, the parent branch is left as it is, and the part's first run merges the trunk into the
// part's own branch, where the implementer resolves it.

// trunkConflictMarker is on the comment that tells a part its first run merges the trunk: one comment
// for each part, parent branch and tip of the trunk.
const trunkConflictMarker = "<!-- ai-harness:trunk-conflict #%d %s@%s -->"

// trunkConflict is a trunk that holds missing blockers and conflicts with the parent branch; the zero
// value is none.
type trunkConflict struct {
	blockers   []int64
	trunk, tip string
}

func (c trunkConflict) found() bool { return len(c.blockers) > 0 }

// bringBlockersIn merges the trunk into the parent branch base when a blocker of the part is missing
// from it, before the part's branch is made from it. It does nothing for a ticket whose work starts from
// the trunk, once the part's branch is on the remote, and in the tree of an ignored ticket. When no
// blocker is missing it only reads the platform (NFR-1). It returns the conflict that left the parent
// branch as it is, if any.
func (r *stateRun) bringBlockersIn(ctx context.Context, branch, base string) (trunkConflict, error) {
	s, part := r.s, r.is.Number
	trunk, err := s.T.DefaultBranch(ctx)
	if err != nil {
		return trunkConflict{}, fmt.Errorf("default branch: %w", err)
	}
	if base == trunk {
		return trunkConflict{}, nil
	}
	if exists, err := s.branchExists(ctx, branch); err != nil || exists {
		return trunkConflict{}, err
	}
	if ignored, err := s.partsDone().ignoredAbove(ctx, part); err != nil || ignored {
		return trunkConflict{}, err
	}
	missing, err := s.missingBlockers(ctx, part, base, trunk)
	if err != nil {
		return trunkConflict{}, fmt.Errorf("check whether the parent branch `%s` holds the work of the issues blocking #%d: %w", base, part, err)
	}
	if len(missing) == 0 {
		return trunkConflict{}, nil
	}
	ticket, err := s.T.PartOf(ctx, part)
	if err != nil {
		return trunkConflict{}, fmt.Errorf("parent of #%d: %w", part, err)
	}
	// Read before the merge: when the trunk moves in between, a later run may tell the part once more,
	// but never leaves a conflict untold.
	tip, err := s.T.BranchHead(ctx, trunk)
	if err != nil {
		return trunkConflict{}, fmt.Errorf("read the branch %s: %w", trunk, err)
	}
	conflicts, err := s.mergeTrunk(ctx, trunkMerge{ticket: ticket, parent: base, part: part, blockers: missing})
	if err != nil || len(conflicts) == 0 {
		return trunkConflict{}, err
	}
	return trunkConflict{blockers: missing, trunk: trunk, tip: tip}, nil
}

// tellTrunkConflict tells the part, once for each parent branch and tip of the trunk, that its first run
// merges the trunk, which conflicts in files.
func (r *stateRun) tellTrunkConflict(ctx context.Context, c trunkConflict, parent string, files []string) error {
	n := r.is.Number
	text := fmt.Sprintf("**ai-harness**: `%s` holds the work of %s, which this part waited for and its parent branch `%s` lacks, but `%s` conflicts with the parent branch, which was left as it is. "+
		"The engine merges `%s` into this part's branch instead, and the implementer resolves the conflicts in %s. The part's pull request will also hold the changes of `%s`.",
		c.trunk, nextactions.Refs(c.blockers), parent, c.trunk, c.trunk, quoteAll(files), c.trunk)
	return r.s.sayOnce(ctx, n, fmt.Sprintf(trunkConflictMarker, n, parent, c.tip), text)
}

// missingBlockers returns the blockers of a part whose work reached the trunk by a merge that the
// parent branch does not hold, sorted.
func (s *Service) missingBlockers(ctx context.Context, part int64, parent, trunk string) ([]int64, error) {
	blockers, err := s.T.ListBlockedBy(ctx, part)
	if errors.Is(err, forge.ErrNotFound) { // Gitea with dependencies disabled
		s.Log.Info("the part has no dependency list: it counts as having no blocker", "part", part, "branch", parent)
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list the issues blocking #%d: %w", part, err)
	}
	merges := trunkMerges{s: s, parent: parent, trunk: trunk, merged: &mergedTickets{t: s.T}, holds: map[string]bool{}}
	var missing []int64
	for _, b := range blockers.Local() { // the work of another repository never reaches this trunk
		if _, err := s.T.GetIssue(ctx, b); errors.Is(err, forge.ErrNotFound) {
			continue // a blocker that no longer exists does not count
		} else if err != nil {
			return nil, fmt.Errorf("get issue #%d: %w", b, err)
		}
		if lacks, err := merges.lacks(ctx, b); err != nil {
			return nil, err
		} else if lacks {
			missing = append(missing, b)
		}
	}
	slices.Sort(missing)
	return missing, nil
}

// trunkMerges finds the merges that brought tickets into the trunk, and tells whether a parent branch
// holds them.
type trunkMerges struct {
	s             *Service
	parent, trunk string
	merged        *mergedTickets
	holds         map[string]bool // whether the parent branch holds a commit, as read so far
}

// lacks tells whether the parent branch lacks a merge that brought the ticket into the trunk.
func (m trunkMerges) lacks(ctx context.Context, ticket int64) (bool, error) {
	brought, err := m.of(ctx, ticket, map[int64]bool{})
	if err != nil {
		return false, err
	}
	for _, pr := range brought {
		if pr.MergeCommit == "" {
			return false, fmt.Errorf("the platform gives no merge commit for pull request #%d, which brought #%d into `%s`", pr.Number, ticket, m.trunk)
		}
		holds, read := m.holds[pr.MergeCommit]
		if !read {
			if holds, err = m.s.T.BranchContains(ctx, m.parent, pr.MergeCommit); err != nil {
				return false, fmt.Errorf("compare `%s` with the merge of pull request #%d, which brought #%d into `%s`: %w", m.parent, pr.Number, ticket, m.trunk, err)
			}
			m.holds[pr.MergeCommit] = holds
		}
		if !holds {
			return true, nil
		}
	}
	return false, nil
}

// of returns the pull requests merged into the trunk that brought the ticket there: its own, or, when
// it was split and none is linked to it, those of its parts.
func (m trunkMerges) of(ctx context.Context, ticket int64, seen map[int64]bool) ([]forge.PullRequest, error) {
	if seen[ticket] {
		return nil, nil
	}
	seen[ticket] = true
	pulls, err := m.merged.list(ctx)
	if err != nil {
		return nil, err
	}
	var out []forge.PullRequest
	linked := false
	for _, pr := range pulls {
		if n, ok := LinkedIssue(pr); ok && n == ticket {
			linked = true
			out = append(out, m.reach(pulls, pr, map[string]bool{})...)
		}
	}
	if linked {
		return out, nil
	}
	parts, err := m.s.partsOf(ctx, ticket)
	if err != nil {
		return nil, err
	}
	for _, part := range parts {
		prs, err := m.of(ctx, part.Number, seen)
		if err != nil {
			return nil, err
		}
		out = append(out, prs...)
	}
	return out, nil
}

// reach follows a merged pull request to the trunk, through the merged pull requests of the branches it
// went into: the ones that merged into the trunk. It returns none when the work has not reached the
// trunk, or went into the parent branch itself, which then holds it.
func (m trunkMerges) reach(pulls []forge.PullRequest, pr forge.PullRequest, seen map[string]bool) []forge.PullRequest {
	switch {
	case pr.Base == m.trunk:
		return []forge.PullRequest{pr}
	case pr.Base == m.parent || seen[pr.Base]:
		return nil
	}
	seen[pr.Base] = true
	var out []forge.PullRequest
	for _, next := range pulls {
		if next.Head == pr.Base && !next.Fork {
			out = append(out, m.reach(pulls, next, seen)...)
		}
	}
	return out
}
