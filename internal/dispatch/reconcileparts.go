package dispatch

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// A condition of a part's merge often clears when no agents job runs: CI turns green, or a branch
// protection is fixed. The reconcile then merges the part (MergeReadyParts), and starts the waiting parts
// that a merge unblocked (StartWaitingParts), also when the job that merged stopped before it did (#696).
// The caller runs neither without an explicit HARNESS_PAUSED (TD-9 of #688). No agent runs in this job.

// MergeReadyParts merges every part that is ready, with the check and the merge of the agents job, and
// closes each one it merged. The catch-up of the other parts is left to the caller, once after all the
// merges: it moves the heads of the ready ones (TD-7 of #688). The working copy of open is opened only for
// a part that meets every condition read from the platform and whose head is not the approved commit. A
// part that fails is logged and the others are still checked; the errors are returned together.
func (s *Service) MergeReadyParts(ctx context.Context, open OpenCopy) error {
	if s.Merges == nil || s.States == nil {
		return nil
	}
	issues, err := s.T.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		return fmt.Errorf("list open issues: %w", err)
	}
	lazy := &lazyCopy{open: open}
	defer lazy.done()
	var errs []error
	for _, is := range issues {
		if is.IsPull {
			continue
		}
		errs = append(errs, s.mergePart(ctx, is.Number, lazy, s.closeAfterMerge))
	}
	return errors.Join(errs...)
}

// closeAfterMerge closes a part whose pull request this pass found merged, by its own call or by another
// job or a person meanwhile, and runs Parts done after the last one. While the list of merged pull
// requests does not show the merge, it leaves the close to the next reconcile, as afterPartMerge does.
func (s *Service) closeAfterMerge(ctx context.Context, m partMerge) error {
	s.mergedNow = append(s.mergedNow, m.part)
	_, pr, ok, err := s.awaitMerged(ctx, m)
	if err != nil || !ok {
		return err
	}
	trunk, err := s.T.DefaultBranch(ctx)
	if err != nil {
		return fmt.Errorf("default branch: %w", err)
	}
	return s.partsDone().closeMerged(ctx, pr, trunk)
}

// StartWaitingParts moves the recorded waiting parts of the open split tickets whose blockers are all
// closed with a merge, one of them at least a part at level `auto` (TD-8 of #688). Where the platform
// starts a job for the bot's label change, that job runs the agent. Elsewhere, a part with a blocker that
// MergeReadyParts merged in this pass is left to the agents job of the merged pull request, and the start
// comment of the others asks for `/ai retry`. A part or a ticket that waited for an issue of another
// repository is not started: a comment says that its blockers are closed (#801), as no event of this
// repository does. A part that fails is logged and the others are still tried; the errors are returned
// together.
func (s *Service) StartWaitingParts(ctx context.Context) error {
	if s.States == nil {
		return nil
	}
	s.noAgents = true
	open, err := s.T.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		return fmt.Errorf("list open issues: %w", err)
	}
	merged := &mergedTickets{t: s.T}
	var errs []error
	for _, is := range open {
		w, st, ok := s.currentState(is)
		if is.IsPull || !ok || is.HasLabel(labelIgnore) {
			continue
		}
		if !inSplit(w, st) {
			if !nextactions.StartWaits(is, w, st) {
				continue
			}
			if err := s.tellClosedElsewhere(ctx, is.Number, st, merged); err != nil {
				s.Log.Error("waiting ticket not checked", "issue", is.Number, "error", err)
				errs = append(errs, fmt.Errorf("check the waiting ticket #%d: %w", is.Number, err))
			}
			continue
		}
		split := is.Number
		comments, err := s.T.ListComments(ctx, split)
		if err != nil {
			s.Log.Error("waiting parts not started", "issue", split, "error", err)
			errs = append(errs, fmt.Errorf("list comments of #%d: %w", split, err))
			continue
		}
		records := waitingRecords(comments, s.Bot)
		for _, part := range slices.Sorted(maps.Keys(records)) {
			if part == split || s.startedOnItsOwn(comments, part, records[part]) {
				continue
			}
			if err := s.startWaitingPart(ctx, split, part, records[part], comments, merged); err != nil {
				s.Log.Error("waiting part not started", "issue", split, "part", part, "error", err)
				errs = append(errs, fmt.Errorf("start the waiting part #%d: %w", part, err))
			}
		}
	}
	return errors.Join(errs...)
}

// tellClosedElsewhere says, once, on a ticket in state st that is recorded as waiting on its own account, that
// its blockers are closed, when one of them is an issue of another repository. The others are left to the
// agents job of their blocker's close.
func (s *Service) tellClosedElsewhere(ctx context.Context, ticket int64, st workflow.State, merged *mergedTickets) error {
	blockers, err := s.T.ListBlockedBy(ctx, ticket)
	if errors.Is(err, forge.ErrNotFound) { // Gitea with dependencies disabled
		return nil
	}
	if err != nil {
		return fmt.Errorf("list the issues blocking #%d: %w", ticket, err)
	}
	if !blockers.Elsewhere() {
		return nil
	}
	comments, err := s.T.ListComments(ctx, ticket)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", ticket, err)
	}
	record := waitingRecords(comments, s.Bot)[ticket]
	if record == 0 {
		return nil
	}
	if back, err := s.cameBackSince(ctx, ticket, st.Label, record, comments); err != nil || back {
		return err
	}
	return s.startIfUnblocked(ctx, ticket, ticket, record, 0, merged)
}

// startedOnItsOwn tells whether the waiting record of a part was answered by a start: each starts its part
// once.
func (s *Service) startedOnItsOwn(comments []forge.Comment, part, record int64) bool {
	marker := fmt.Sprintf(autoStartedFmt, part, record)
	return slices.ContainsFunc(comments, func(c forge.Comment) bool {
		return c.Author == s.Bot && strings.Contains(c.Body, marker)
	})
}

// startWaitingPart is StartWaitingParts for one record, on the split ticket whose comments are given.
func (s *Service) startWaitingPart(ctx context.Context, split, part, record int64, comments []forge.Comment, merged *mergedTickets) error {
	p, err := s.T.GetIssue(ctx, part)
	if errors.Is(err, forge.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", part, err)
	}
	_, state, why := s.startMove(p)
	if why != "" {
		return nil // most records are of parts that started long ago
	}
	blockers, err := s.T.ListBlockedBy(ctx, part)
	if err != nil {
		return fmt.Errorf("list the issues blocking #%d: %w", part, err)
	}
	done, unmerged, err := s.closedBlockers(ctx, blockers, merged)
	if err != nil {
		return err
	}
	elsewhere := unmerged.Elsewhere() // then the part only gets a comment, whatever the level
	if len(done) == 0 || (len(unmerged) > 0 && !elsewhere) {
		return nil
	}
	if !elsewhere {
		if auto, err := s.anyAutoPart(ctx, done.Local()); err != nil || !auto {
			return err
		}
	}
	if !elsewhere && !s.LabelJobs && slices.ContainsFunc(done.Local(), func(b int64) bool { return slices.Contains(s.mergedNow, b) }) {
		s.Log.Info("waiting part left to the agents job of the merged pull request", "issue", split, "part", part, "blockers", done)
		return nil
	}
	// Unlike a close event, the reconcile comes back: it must not undo a person's `/ai back`.
	if back, err := s.cameBackSince(ctx, part, state.Label, record, comments); err != nil || back {
		return err
	}
	return s.startIfUnblocked(ctx, split, part, record, 0, merged)
}

// anyAutoPart tells whether one of the issues is a part at level `auto`.
func (s *Service) anyAutoPart(ctx context.Context, issues []int64) (bool, error) {
	for _, n := range issues {
		if _, err := s.T.PartOf(ctx, n); errors.Is(err, forge.ErrNotFound) {
			continue
		} else if err != nil {
			return false, fmt.Errorf("parent of #%d: %w", n, err)
		}
		comments, err := s.T.ListComments(ctx, n)
		if err != nil {
			return false, fmt.Errorf("list comments of #%d: %w", n, err)
		}
		if auto, err := s.autoLevel(ctx, n, comments); err != nil || auto {
			return auto, err
		}
	}
	return false, nil
}

// cameBackSince tells whether a part that is in the state with the given label left it after its waiting
// record was posted: it had started, and someone moved it back. When the part entered the state proves
// nothing: the engine's split writes the record into the comment of the architect's round, which is older
// than the parts.
func (s *Service) cameBackSince(ctx context.Context, part int64, label string, record int64, comments []forge.Comment) (bool, error) {
	i := slices.IndexFunc(comments, func(c forge.Comment) bool { return c.ID == record })
	if i < 0 {
		return false, nil
	}
	events, err := s.T.LabelEvents(ctx, part)
	if err != nil {
		return false, fmt.Errorf("label history of #%d: %w", part, err)
	}
	left := slices.ContainsFunc(events, func(e forge.LabelEvent) bool {
		return !e.Added && e.Label == label && e.CreatedAt.After(comments[i].CreatedAt)
	})
	if left {
		s.Log.Debug("waiting part left in place: it was moved back since its waiting record", "part", part, "state", label)
	}
	return left, nil
}
