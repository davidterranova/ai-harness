package dispatch

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// A part that `/ai start` on its split ticket left waiting for open blockers starts on its own once
// the last of them closes with a merge. The agents job runs on a closed issue and on a closed pull
// request for it (AfterClose). Hidden markers keep the state between jobs:
//   - waiting: in the `/ai start` reply on the split ticket, one per part it left waiting (FR-19);
//   - auto-started: on the split ticket, the comment that a waiting part started on its own (FR-23);
//   - unmerged-blocker: on the part, the comment that a blocker closed without a merge (FR-24).
//
// The last two name the waiting record they answer, so each is posted once for it.
const (
	waitingFmt         = "<!-- ai-harness:waiting #%d -->"
	autoStartedFmt     = "<!-- ai-harness:auto-started #%d record=%d -->"
	unmergedBlockerFmt = "<!-- ai-harness:unmerged-blocker #%d record=%d -->"
)

var waitingTag = regexp.MustCompile(`<!-- ai-harness:waiting #(\d+) -->`)

// waitingMarker records, in the `/ai start` reply on a split ticket, that the part waits.
func waitingMarker(part int64) string { return fmt.Sprintf(waitingFmt, part) }

// waitingRecords returns the parts the bot's comments record as waiting, each with the id of its
// newest record. A part recorded by several `/ai start` replies counts once.
func waitingRecords(comments []forge.Comment, bot string) map[int64]int64 {
	out := map[int64]int64{}
	for _, c := range comments {
		if c.Author != bot {
			continue
		}
		for _, m := range waitingTag.FindAllStringSubmatch(c.Body, -1) {
			n, _ := strconv.ParseInt(m[1], 10, 64)
			if c.ID > out[n] {
				out[n] = c.ID
			}
		}
	}
	return out
}

// AfterClose runs on a closed issue or pull request. On a pull request merged into a branch other
// than the default one, it closes the part the pull request implements, as `harness sync-pull` does
// (FR-21). Then, for the issue that closed, it moves each part recorded as waiting whose blockers are
// now all closed, each with a merge, as `/ai start` on the part would (FR-22), and queues its agent
// for RunOpened. An open issue, a pull request closed without a merge, and a close that unblocks no
// recorded waiting part change nothing (FR-26). Safe to run again: the board-sync job, the reconcile
// and the agents job of both events may all see the same merge (NFR-2).
func (s *Service) AfterClose(ctx context.Context, number int64) error {
	if s.States == nil {
		return nil
	}
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", number, err)
	}
	if is.Open {
		return nil
	}
	merged := &mergedTickets{t: s.T}
	closed := number
	if is.IsPull {
		var ok bool
		if closed, ok, err = s.closeMergedPart(ctx, number, merged); err != nil || !ok {
			return err
		}
		ci, err := s.T.GetIssue(ctx, closed)
		if errors.Is(err, forge.ErrNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("get issue #%d: %w", closed, err)
		}
		if ci.Open { // the platform refused the close (open blockers), or has not closed it yet
			return nil
		}
	}
	return s.startUnblocked(ctx, closed, merged)
}

// closeMergedPart closes the part a merged pull request implements, when it merged into a branch other
// than the default one, and returns the ticket the pull request is linked to. It reports false for a
// pull request that is not merged or is linked to no ticket.
func (s *Service) closeMergedPart(ctx context.Context, pull int64, merged *mergedTickets) (int64, bool, error) {
	pulls, err := merged.list(ctx)
	if err != nil {
		return 0, false, err
	}
	i := slices.IndexFunc(pulls, func(pr forge.PullRequest) bool { return pr.Number == pull })
	if i < 0 {
		return 0, false, nil
	}
	ticket, ok := LinkedIssue(pulls[i])
	if !ok {
		return 0, false, nil
	}
	trunk, err := s.T.DefaultBranch(ctx)
	if err != nil {
		return 0, false, fmt.Errorf("default branch: %w", err)
	}
	next, _ := s.next()
	pd := PartsDone{T: s.T, Catalog: s.States.Catalog, Next: &next, Cost: s.RefreshCost, Log: s.Log}
	if err := pd.closeMerged(ctx, pulls[i], trunk); err != nil {
		return 0, false, err
	}
	return ticket, true, nil
}

// startUnblocked starts the recorded waiting parts that the close of an issue unblocks. The records
// of a closed part's own split ticket are read; for an issue that is no part, those of every open
// split ticket. A part that fails is logged and the others are still tried; the errors are returned
// together.
func (s *Service) startUnblocked(ctx context.Context, closed int64, merged *mergedTickets) error {
	splits, err := s.splitsWaitingOn(ctx, closed)
	if err != nil {
		return err
	}
	var errs []error
	for _, split := range splits {
		comments, err := s.T.ListComments(ctx, split)
		if err != nil {
			errs = append(errs, fmt.Errorf("list comments of #%d: %w", split, err))
			continue
		}
		records := waitingRecords(comments, s.Bot)
		for _, part := range slices.Sorted(maps.Keys(records)) {
			if err := s.startIfUnblocked(ctx, split, part, records[part], closed, merged); err != nil {
				s.Log.Error("waiting part not started", "issue", split, "part", part, "error", err)
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// splitsWaitingOn returns the split tickets whose waiting records the close of an issue may concern.
func (s *Service) splitsWaitingOn(ctx context.Context, closed int64) ([]int64, error) {
	parent, err := s.T.PartOf(ctx, closed)
	switch {
	case err == nil:
		return []int64{parent}, nil
	case !errors.Is(err, forge.ErrNotFound):
		return nil, fmt.Errorf("parent of #%d: %w", closed, err)
	}
	open, err := s.T.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		return nil, fmt.Errorf("list open issues: %w", err)
	}
	var out []int64
	for _, is := range open {
		if w, st, ok := s.currentState(is); ok && inSplit(w, st) && !is.HasLabel(labelIgnore) {
			out = append(out, is.Number)
		}
	}
	return out, nil
}

// startIfUnblocked moves a recorded waiting part when closed is one of its blockers and every blocker
// is now closed with a merge. A part that is no longer where `/ai start` moves it from stays (EC-16);
// one with a blocker closed without a merge stays too, and gets a comment that says so (FR-24).
func (s *Service) startIfUnblocked(ctx context.Context, split, part, record, closed int64, merged *mergedTickets) error {
	blockers, err := s.T.ListBlockedBy(ctx, part)
	if errors.Is(err, forge.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("list the issues blocking #%d: %w", part, err)
	}
	if !slices.Contains(blockers, closed) {
		return nil // this close does not concern the part (FR-25)
	}
	p, err := s.T.GetIssue(ctx, part)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", part, err)
	}
	m, state, why := s.startMove(p)
	if why != "" {
		s.Log.Info("recorded waiting part not moved", "issue", split, "part", part, "blockers", blockers, "reason", why)
		return nil
	}
	done, unmerged, err := s.closedBlockers(ctx, blockers, merged)
	if err != nil || done == nil {
		return err // done is nil while a blocker is open: the part still waits
	}
	if len(unmerged) > 0 {
		s.Log.Info("waiting part left in place: a blocker closed without a merge", "issue", split, "part", part, "blockers", unmerged)
		return s.sayOnce(ctx, part, fmt.Sprintf(unmergedBlockerFmt, part, record), fmt.Sprintf(
			"**ai-harness**: this part waited for %s, which closed without a merged pull request, so it did not start on its own. Comment `/ai start` on it to start it.",
			nextactions.Refs(unmerged)))
	}
	if s.Paused { // HARNESS_PAUSED: a move now would leave the part with no agent; `/ai start` starts it later
		s.Log.Warn("waiting part left in place: the harness is paused", "issue", split, "part", part, "blockers", done)
		return nil
	}
	if s.jobOver() {
		s.Log.Warn("waiting part not started: the job deadline has passed", "issue", split, "part", part, "blockers", done)
		return nil
	}
	line, _, err := s.movePart(ctx, split, p, state, m)
	if err != nil {
		return fmt.Errorf("move the part #%d to %s: %w", part, m.To.Column, err)
	}
	s.Log.Info("waiting part started on its own", "issue", split, "part", part, "blockers", done, "unblocked_by", closed, "from", state.ID, "to", m.To.ID)
	return s.sayOnce(ctx, split, fmt.Sprintf(autoStartedFmt, part, record), fmt.Sprintf(
		"**ai-harness**: #%d closed with a merge, and it was the last issue blocking part #%d %s, so the part started on its own: %s",
		closed, part, p.Title, line))
}

// closedBlockers returns the blockers that still exist, all closed, and among them those closed
// without a merge (A-10). It returns nil when one of them is open.
func (s *Service) closedBlockers(ctx context.Context, blockers []int64, merged *mergedTickets) (done, unmerged []int64, err error) {
	done = []int64{}
	for _, b := range blockers {
		bi, err := s.T.GetIssue(ctx, b)
		if errors.Is(err, forge.ErrNotFound) {
			continue // a blocker that no longer exists does not count
		}
		if err != nil {
			return nil, nil, fmt.Errorf("get issue #%d: %w", b, err)
		}
		if bi.Open {
			return nil, nil, nil
		}
		done = append(done, b)
		ok, err := s.closedByMerge(ctx, b, merged)
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			unmerged = append(unmerged, b)
		}
	}
	return done, unmerged, nil
}

// closedByMerge tells whether a closed issue closed with a merge: a merged pull request is linked to
// it, or it was split again and closed once its own parts were done (A-10).
func (s *Service) closedByMerge(ctx context.Context, number int64, merged *mergedTickets) (bool, error) {
	ok, err := merged.has(ctx, number)
	if err != nil || ok {
		return ok, err
	}
	parts, err := s.partsOf(ctx, number)
	if err != nil {
		return false, err
	}
	return len(parts) > 0, nil
}

// sayOnce posts the comment with the marker once. Two jobs may post it at once; after posting, a job
// re-reads the thread and deletes its comment when an older one with the marker exists.
func (s *Service) sayOnce(ctx context.Context, number int64, marker, body string) error {
	has := func(cs []forge.Comment, before int64) bool {
		return slices.ContainsFunc(cs, func(c forge.Comment) bool {
			return c.Author == s.Bot && (before == 0 || c.ID < before) && strings.Contains(c.Body, marker)
		})
	}
	comments, err := s.T.ListComments(ctx, number)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", number, err)
	}
	if has(comments, 0) {
		return nil
	}
	mine, err := s.T.Comment(ctx, number, body+"\n\n"+marker)
	if err != nil {
		return fmt.Errorf("comment on #%d: %w", number, err)
	}
	if comments, err = s.T.ListComments(ctx, number); err != nil {
		return fmt.Errorf("list comments of #%d: %w", number, err)
	}
	if has(comments, mine.ID) {
		return s.T.DeleteComment(ctx, mine.ID)
	}
	return nil
}

// mergedTickets reads the merged pull requests once, when first asked.
type mergedTickets struct {
	t       forge.PullRequests
	pulls   []forge.PullRequest
	tickets map[int64]bool
}

func (m *mergedTickets) list(ctx context.Context) ([]forge.PullRequest, error) {
	if m.tickets != nil {
		return m.pulls, nil
	}
	pulls, err := m.t.ListMergedPullRequests(ctx)
	if err != nil {
		return nil, fmt.Errorf("list merged pull requests: %w", err)
	}
	m.pulls, m.tickets = pulls, map[int64]bool{}
	for _, pr := range pulls {
		if n, ok := LinkedIssue(pr); ok {
			m.tickets[n] = true
		}
	}
	return m.pulls, nil
}

// has tells whether a merged pull request is linked to the ticket.
func (m *mergedTickets) has(ctx context.Context, ticket int64) (bool, error) {
	if _, err := m.list(ctx); err != nil {
		return false, err
	}
	return m.tickets[ticket], nil
}
