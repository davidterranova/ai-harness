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
// request for it (AfterClose); under `auto`, the reconcile starts the parts no job started
// (StartWaitingParts). Hidden markers keep the state between jobs:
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
	s.enter(stepClose)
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
	if err := s.partsDone().closeMerged(ctx, pulls[i], trunk); err != nil {
		return 0, false, err
	}
	return ticket, true, nil
}

// partsDone closes the merged parts of this service's repository, which must be onboarded.
func (s *Service) partsDone() PartsDone {
	next, _ := s.next()
	return PartsDone{T: s.T, Catalog: s.States.Catalog, Next: &next, Cost: s.RefreshCost, Log: s.Log}
}

// startUnblocked starts the recorded waiting tickets that the close of an issue unblocks (TD-3 of
// #490): the waiting parts recorded on split tickets (a closed part's own split ticket; for an issue
// that is no part, every open split ticket), and the tickets that are not parts recorded as waiting on
// their own, among the open tickets that `/ai start` would move and that the closed issue blocks. A
// ticket that fails is logged and the others are still tried; the errors are returned together.
func (s *Service) startUnblocked(ctx context.Context, closed int64, merged *mergedTickets) error {
	open, err := s.T.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		return fmt.Errorf("list open issues: %w", err)
	}
	splits, err := s.splitsWaitingOn(ctx, closed, open)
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
			if part == split {
				continue // a record of the split ticket on its own account is no part's
			}
			if err := s.startIfUnblocked(ctx, split, part, records[part], closed, merged); err != nil {
				s.Log.Error("waiting part not started", "issue", split, "part", part, "error", err)
				errs = append(errs, err)
			}
		}
	}
	for _, is := range open {
		if err := s.startSelfWaiting(ctx, is, closed, merged); err != nil {
			s.Log.Error("waiting ticket not started", "issue", is.Number, "blockers", []int64{closed}, "error", err)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// splitsWaitingOn returns the split tickets whose waiting records the close of an issue may concern.
func (s *Service) splitsWaitingOn(ctx context.Context, closed int64, open []forge.Issue) ([]int64, error) {
	parent, err := s.T.PartOf(ctx, closed)
	switch {
	case err == nil:
		return []int64{parent}, nil
	case !errors.Is(err, forge.ErrNotFound):
		return nil, fmt.Errorf("parent of #%d: %w", closed, err)
	}
	var out []int64
	for _, is := range open {
		if w, st, ok := s.currentState(is); ok && inSplit(w, st) && !is.HasLabel(labelIgnore) {
			out = append(out, is.Number)
		}
	}
	return out, nil
}

// startSelfWaiting starts an open ticket that is recorded as waiting on its own account, when the
// closed issue blocks it (TD-3 of #490). A ticket `/ai start` would not move, one the closed issue
// does not block, and one with no record of its own are left alone; only a matching one costs the
// read of its comments.
func (s *Service) startSelfWaiting(ctx context.Context, is forge.Issue, closed int64, merged *mergedTickets) error {
	if is.IsPull || is.HasLabel(labelIgnore) {
		return nil
	}
	w, st, ok := s.currentState(is)
	if !ok || !nextactions.StartWaits(is, w, st) {
		return nil
	}
	blockers, err := s.T.ListBlockedBy(ctx, is.Number)
	if err != nil {
		// A repository with dependencies disabled has no waiting ticket of this kind (A-4 of #490).
		s.Log.Warn("waiting ticket not checked: its blockers cannot be read", "issue", is.Number, "blockers", []int64{closed}, "error", err)
		return nil
	}
	if !blockers.HasLocal(closed) {
		return nil
	}
	comments, err := s.T.ListComments(ctx, is.Number)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", is.Number, err)
	}
	record := waitingRecords(comments, s.Bot)[is.Number]
	if record == 0 {
		return nil
	}
	return s.startIfUnblocked(ctx, is.Number, is.Number, record, closed, merged)
}

// startIfUnblocked moves a recorded waiting ticket when every blocker is now closed with a merge, and
// closed, when not 0, is one of them. holder is the ticket the record is on: the split ticket of a
// part, or the ticket itself when it waits on its own account (then its run is queued as an engine
// run, TD-4 of #490). closed is 0 for the recheck of the job that wrote the record (recheckWaiting) and
// for the reconcile (StartWaitingParts). A ticket that is no longer where `/ai start` moves it from stays (EC-16); one with a blocker closed
// without a merge stays too, and gets a comment that says so (FR-24). So does one with a closed blocker of
// another repository, whose merge the engine cannot see (#801).
func (s *Service) startIfUnblocked(ctx context.Context, holder, part, record, closed int64, merged *mergedTickets) error {
	self := holder == part
	kind := "part"
	if self {
		kind = "ticket"
	}
	blockers, err := s.T.ListBlockedBy(ctx, part)
	if errors.Is(err, forge.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("list the issues blocking #%d: %w", part, err)
	}
	if closed != 0 && !blockers.HasLocal(closed) {
		return nil // this close does not concern the part (FR-25)
	}
	p, err := s.T.GetIssue(ctx, part)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", part, err)
	}
	m, state, why := s.startMove(p)
	if why != "" {
		s.Log.Info("recorded waiting "+kind+" not moved", "issue", holder, "part", part, "blockers", blockers, "reason", why)
		return nil
	}
	done, unmerged, err := s.closedBlockers(ctx, blockers, merged)
	if err != nil || done == nil {
		return err // done is nil while a blocker is open: the part still waits
	}
	if len(unmerged) > 0 {
		s.Log.Info("waiting "+kind+" left in place: a blocker closed without a merge", "issue", holder, "part", part, "blockers", unmerged)
		how, on := "which closed without a merged pull request", ""
		if unmerged.Elsewhere() {
			how = "now closed, but the harness found no merged pull request for it (it does not look in other repositories)"
		}
		if !self {
			on = " on it"
		}
		text := fmt.Sprintf("**ai-harness**: this %s waited for %s, %s, so it did not start on its own. Comment `/ai start`%s to start it.", kind, unmerged, how, on)
		return s.sayOnce(ctx, part, fmt.Sprintf(unmergedBlockerFmt, part, record), text)
	}
	if s.Paused { // HARNESS_PAUSED: a move now would leave the part with no agent; `/ai start` starts it later
		s.Log.Warn("waiting "+kind+" left in place: the harness is paused", "issue", holder, "part", part, "blockers", done)
		return nil
	}
	if s.jobOver() {
		s.Log.Warn("waiting "+kind+" not started: the job deadline has passed", "issue", holder, "part", part, "blockers", done)
		return nil
	}
	line, _, err := s.movePart(ctx, holder, p, state, m)
	if err != nil {
		return fmt.Errorf("move the %s #%d to %s: %w", kind, part, m.To.Column, err)
	}
	s.Log.Info("waiting "+kind+" started on its own", "issue", holder, "part", part, "blockers", done, "unblocked_by", closed, "from", state.ID, "to", m.To.ID)
	marker := fmt.Sprintf(autoStartedFmt, part, record)
	switch {
	case !self && closed == 0:
		return s.sayOnce(ctx, holder, marker, fmt.Sprintf(
			"**ai-harness**: %s, the issues blocking part #%d %s, are closed with a merge, so the part started on its own: %s",
			done, part, p.Title, line))
	case !self:
		return s.sayOnce(ctx, holder, marker, fmt.Sprintf(
			"**ai-harness**: #%d closed with a merge, and it was the last issue blocking part #%d %s, so the part started on its own: %s",
			closed, part, p.Title, line))
	case closed != 0:
		return s.sayOnce(ctx, holder, marker, fmt.Sprintf(
			"**ai-harness**: #%d closed with a merge, and it was the last issue blocking this ticket, so it started on its own: %s", closed, line))
	}
	return s.sayOnce(ctx, holder, marker, fmt.Sprintf(
		"**ai-harness**: %s, the issues blocking this ticket, are closed with a merge, so it started on its own: %s", done, line))
}

// closedBlockers returns the blockers that still exist, all closed, and among them those closed
// without a merge that the engine sees (A-10), which it never does for one of another repository. It returns
// nil when one of them is open.
func (s *Service) closedBlockers(ctx context.Context, blockers forge.Blockers, merged *mergedTickets) (done, unmerged forge.Blockers, err error) {
	done = forge.Blockers{}
	for _, b := range blockers {
		if !b.Local() {
			if b.Open {
				return nil, nil, nil
			}
			done, unmerged = append(done, b), append(unmerged, b)
			continue
		}
		bi, err := s.T.GetIssue(ctx, b.Number)
		if errors.Is(err, forge.ErrNotFound) {
			continue // a blocker that no longer exists does not count
		}
		if err != nil {
			return nil, nil, fmt.Errorf("get issue %s: %w", b, err)
		}
		if bi.Open {
			return nil, nil, nil
		}
		done = append(done, b)
		ok, err := s.closedByMerge(ctx, b.Number, merged)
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
	_, err := s.saidOnce(ctx, number, marker, body)
	return err
}

// saidOnce is sayOnce that also tells whether this call posted the comment that stays.
func (s *Service) saidOnce(ctx context.Context, number int64, marker, body string) (bool, error) {
	has := func(cs []forge.Comment, before int64) bool {
		return slices.ContainsFunc(cs, func(c forge.Comment) bool {
			return c.Author == s.Bot && (before == 0 || c.ID < before) && strings.Contains(c.Body, marker)
		})
	}
	comments, err := s.T.ListComments(ctx, number)
	if err != nil {
		return false, fmt.Errorf("list comments of #%d: %w", number, err)
	}
	if has(comments, 0) {
		return false, nil
	}
	mine, err := s.T.Comment(ctx, number, body+"\n\n"+marker)
	if err != nil {
		return false, fmt.Errorf("comment on #%d: %w", number, err)
	}
	if comments, err = s.T.ListComments(ctx, number); err != nil {
		return true, fmt.Errorf("list comments of #%d: %w", number, err)
	}
	if has(comments, mine.ID) {
		return false, s.T.DeleteComment(ctx, mine.ID)
	}
	return true, nil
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

// waitingFlags says that the flags of a refused command do not apply to the start on its own (A-9 of
// #490); empty for a command with none.
func waitingFlags(cmd Command) string {
	if cmd.Override.empty() {
		return ""
	}
	return "\n\nIts flags (`--model`, `--effort`, `--budget`) will not apply when it starts on its own."
}

// startsLater says what starts a ticket that is not a part once its open blockers are closed. With one that is
// not of this repository, a person does, once the reconcile says that they are closed (tellClosedElsewhere).
func startsLater(open forge.Blockers) string {
	if open.Elsewhere() {
		text := "A comment here says when they are all closed: comment `/ai start` then, since the harness cannot see whether an issue of another repository closed with a merge."
		if slices.ContainsFunc(open, forge.Blocker.Unread) {
			text += " That comment cannot come while the bot cannot read a blocker: give the bot read access to its repository, or remove the dependency."
		}
		return text
	}
	return "It starts on its own once they are all closed with a merge."
}

// leftWaiting notes, for the recheck of this job (recheckWaiting), a ticket that is not a part that a
// start left waiting for its open blockers, with the waiting record in its reply or note (TD-5 of #490).
func (s *Service) leftWaiting(number int64, blockers forge.Blockers) {
	s.Log.Info("ticket recorded as waiting", "issue", number, "blockers", blockers)
	if !slices.Contains(s.waited, number) {
		s.waited = append(s.waited, number)
	}
}

// recheckWaiting reads again the blockers of each ticket this job left waiting, once its record is
// posted: a blocker that closed with a merge between the first read and the record leaves no close
// event to start the ticket, so the ticket starts here, as the job of the close would, under the same
// record (NFR-1 of #490).
func (s *Service) recheckWaiting(ctx context.Context) error {
	waited := s.waited
	s.waited = nil
	var errs []error
	for _, n := range waited {
		comments, err := s.T.ListComments(ctx, n)
		if err != nil {
			errs = append(errs, fmt.Errorf("list comments of #%d: %w", n, err))
			continue
		}
		record := waitingRecords(comments, s.Bot)[n]
		if record == 0 {
			continue // the reply that holds the record was not posted
		}
		if err := s.startIfUnblocked(ctx, n, n, record, 0, &mergedTickets{t: s.T}); err != nil {
			s.Log.Error("waiting ticket not started", "issue", n, "error", err)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
