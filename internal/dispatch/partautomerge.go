package dispatch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// Under `auto`, the engine merges a part's pull request into its parent branch once every condition
// holds (#695). readyPart is the one check, which only reads, and MergeReady the one place that merges:
// no other code calls forge.Merges (NFR-1 of #688). It then does what follows a person's merge, with the
// same code, so nothing waits for a job of the platform (TD-7 of #688). An unmet condition is logged
// only; a refusal of the platform gets one comment for each head, and a refusal to list the Actions runs
// one comment for the part (#787).

const (
	// partMergedFmt is on the comment that the engine merged a part: the part, the pull request and the
	// merged head. mergeRefusedFmt is on the comment that the platform refused it: the part and the head.
	// These two only prevent a second comment: nothing reads them as proof (TD-10 of #688).
	partMergedFmt   = "<!-- ai-harness:part-merged #%d pull=%d head=%s -->"
	mergeRefusedFmt = "<!-- ai-harness:merge-refused #%d head=%s -->"
	// runsRefusedFmt is on the comment that the engine may not read the Actions runs: the part. It names no
	// head, since a new one changes nothing. The label needs/you reads it, with the refusal itself.
	runsRefusedFmt = "<!-- ai-harness:runs-refused #%d -->"

	// mergedListReads is how many times the engine reads the list of merged pull requests for the one it
	// merged, mergedListEvery apart: a list may trail a write.
	mergedListReads = 3
	mergedListEvery = 5 * time.Second
)

// anyMergeMark finds the markers of these comments, which only the engine writes (neutralise).
var anyMergeMark = regexp.MustCompile(`(?i)ai-harness:(?:part-merged|merge-refused|runs-refused)`)

// The conditions of the merge that do not hold, as the "condition" field of the log; condLevel, condState,
// condPaused and the holding labels are shared with the automatic resolve-conflicts. Each one needs its hold in
// condHolds (holds.go), which the ticket's expected next step words.
const (
	condNoPart        = "not an open part"
	condIgnoredAbove  = "a ticket above is ignored"
	condNoParent      = "no parent branch recorded"
	condParentGone    = "the parent branch does not exist"
	condParentTrunk   = "the parent branch is the default branch"
	condNoPull        = "no open pull request"
	condNotOurs       = "not a pull request of the harness"
	condBase          = "the base is not the parent branch"
	condDraft         = "the pull request is a draft"
	condChanges       = "a person requests changes"
	condHandoff       = "a CI handoff waits"
	condNotClean      = "no clean merge reported"
	condCI            = "CI has not passed on the head"
	condNotApproved   = "no approval covers the head"
	condChangedSince  = "the pull request, its head or its base changed since the check"
	condHeadMoved     = "the head moved"
	condMergeNotReady = "the platform does not report the pull request ready"
)

// partMerge is what the check read of a part: the pull request to merge, its head and the ticket the part
// was split from. Its base is the parent branch. A check that stops early leaves out what it did not read.
type partMerge struct {
	part, split int64
	pr          forge.PullRequest
	head        string
	// state is the merge state the platform reports, for condNotClean.
	state forge.MergeState
}

// log is the logger of the merge, with the pull request and the head once they are read.
func (m partMerge) log(s *Service) *slog.Logger {
	log := s.Log.With("issue", m.part)
	if m.pr.Number != 0 {
		log = log.With("pull", m.pr.Number)
	}
	if m.head != "" {
		log = log.With("head", m.head)
	}
	return log
}

// same tells whether two checks are for the same merge.
func (m partMerge) same(o partMerge) bool {
	return m.pr.Number == o.pr.Number && m.head == o.head && m.pr.Base == o.pr.Base
}

// readyPart checks every condition of the merge of a part, in the order of their cost (TD-1 of #688). It
// returns the first one that does not hold, "" when the pull request is ready. What cannot be read is an
// error, which holds the merge too. Only the approval may open the working copy of lazy.
func (s *Service) readyPart(ctx context.Context, n int64, lazy *lazyCopy) (partMerge, string, error) {
	m := partMerge{part: n}
	is, err := s.T.GetIssue(ctx, n)
	if errors.Is(err, forge.ErrNotFound) {
		return m, condNoPart, nil
	}
	if err != nil {
		return m, "", fmt.Errorf("get issue #%d: %w", n, err)
	}
	if !is.Open || is.IsPull {
		return m, condNoPart, nil
	}
	if m.split, err = s.T.PartOf(ctx, n); errors.Is(err, forge.ErrNotFound) {
		return m, condNoPart, nil
	} else if err != nil {
		return m, "", fmt.Errorf("parent of #%d: %w", n, err)
	}
	comments, err := s.T.ListComments(ctx, n)
	if err != nil {
		return m, "", fmt.Errorf("list comments of #%d: %w", n, err)
	}
	if why, err := s.mergeHeld(ctx, is, comments); err != nil || why != "" {
		return m, why, err
	}
	if why, err := s.mergePull(ctx, &m, comments); err != nil || why != "" {
		return m, why, err
	}
	if why, err := s.pullNotReady(ctx, &m); err != nil || why != "" {
		return m, why, err
	}
	why, err := s.headNotReady(ctx, m, comments, lazy)
	return m, why, err
}

// partMergeDue tells whether the engine will merge the part by itself, for the label needs/you: every
// condition of readyPart holds, and the platform has not refused the merge of this head. A pull request
// that only lacks a clean merge state is an error, not an answer: the state may not be computed yet, and a
// reported conflict may be a check that still runs (TD-6 of #715). conflicts tells whether such a conflict
// is confirmed.
func (s *Service) partMergeDue(ctx context.Context, n int64, comments []forge.Comment, lazy *lazyCopy, conflicts func(forge.PullRequest) (bool, error)) (bool, error) {
	m, why, err := s.readyPart(ctx, n, lazy)
	if err != nil {
		return false, err
	}
	refused := fmt.Sprintf(mergeRefusedFmt, n, m.head)
	if slices.ContainsFunc(comments, func(c forge.Comment) bool { return s.isBot(c.Author) && strings.Contains(c.Body, refused) }) {
		return false, nil
	}
	if why != condNotClean {
		return why == "", nil
	}
	if why, err = s.headNotReady(ctx, m, comments, lazy); err != nil || why != "" {
		return false, err
	}
	if m.state == forge.MergeConflict {
		if confirmed, err := conflicts(m.pr); err != nil || confirmed {
			return false, err
		}
	}
	return false, fmt.Errorf("merge state of pull request #%d: the platform reports %q, with no conflict confirmed: %w", m.pr.Number, m.state, nextactions.ErrUnsettled)
}

// mergeHeld is what holds the merge on the tickets: the kill switch, a label, the state, the level, or an
// ignored ticket above the part. ai/deferred holds with a pending deferral only: without one, it is the
// transient label of a hand-off.
func (s *Service) mergeHeld(ctx context.Context, is forge.Issue, comments []forge.Comment) (string, error) {
	if s.Paused {
		return condPaused, nil
	}
	for _, l := range []string{labelWorking, labelPaused, labelNeedsInput, labelFailed, labelIgnore} {
		if nextactions.BeforeQueue(is).HasLabel(l) {
			return l, nil
		}
	}
	if _, pending := pendingDeferral(comments, s.Bot, is.Number, anyStay); pending && is.HasLabel(labelDeferred) {
		return labelDeferred, nil
	}
	if w, st, ok := s.currentState(is); !ok || !nextactions.ReviewsWork(w, st) {
		return condState, nil
	}
	if auto, err := s.autoLevel(ctx, is.Number, comments); err != nil {
		return "", err
	} else if !auto {
		return condLevel, nil
	}
	ignored, err := s.partsDone().ignoredAbove(ctx, is.Number)
	if err != nil {
		return "", err
	}
	if ignored {
		return condIgnoredAbove, nil
	}
	return "", nil
}

// mergePull finds the pull request to merge and its head: the one the harness opened for the part, from
// the part's own branch, or from its parent branch when it was split again (A-4), into the parent branch
// recorded on the ticket it was split from, never the default branch.
func (s *Service) mergePull(ctx context.Context, m *partMerge, comments []forge.Comment) (string, error) {
	above, err := s.T.ListComments(ctx, m.split)
	if err != nil {
		return "", fmt.Errorf("list comments of #%d: %w", m.split, err)
	}
	parent, ok := recordedBranch(above, s.Bot, m.split)
	if !ok {
		return condNoParent, nil
	}
	trunk, err := s.T.DefaultBranch(ctx)
	if err != nil {
		return "", fmt.Errorf("default branch: %w", err)
	}
	if parent == trunk {
		return condParentTrunk, nil
	}
	if exists, err := s.branchExists(ctx, parent); err != nil {
		return "", err
	} else if !exists {
		return condParentGone, nil
	}
	pr, err := s.pullForIssue(ctx, m.part)
	if errors.Is(err, forge.ErrNotFound) {
		return condNoPull, nil
	}
	if err != nil {
		return "", fmt.Errorf("pull request of #%d: %w", m.part, err)
	}
	m.pr = pr
	ours := strings.HasPrefix(pr.Head, fmt.Sprintf("ai/%d-", m.part))
	if own, owns := recordedBranch(comments, s.Bot, m.part); owns {
		ours = pr.Head == own
	}
	if !ours || !s.isBot(pr.Author) || pr.Fork {
		return condNotOurs, nil
	}
	if pr.Base != parent {
		return condBase, nil
	}
	head, err := s.T.BranchHead(ctx, pr.Head)
	if err != nil {
		return "", fmt.Errorf("read the branch %s: %w", pr.Head, err)
	}
	m.head = strings.ToLower(head)
	return "", nil
}

// pullNotReady is what holds the merge on the pull request itself: a draft, a person's open request for
// changes, a waiting CI handoff, or the platform's merge state, which it keeps in m.
func (s *Service) pullNotReady(ctx context.Context, m *partMerge) (string, error) {
	if m.pr.Draft {
		return condDraft, nil
	}
	reviews, err := s.T.ListReviews(ctx, m.pr.Number)
	if err != nil {
		return "", fmt.Errorf("reviews of #%d: %w", m.pr.Number, err)
	}
	if s.changesRequested(reviews) {
		return condChanges, nil
	}
	waiting, err := s.waitingHandoffs(ctx, m.pr)
	if err != nil {
		return "", fmt.Errorf("CI handoffs of #%d: %w", m.pr.Number, err)
	}
	if len(waiting) > 0 {
		return condHandoff, nil
	}
	if m.state, err = s.T.PullRequestMergeState(ctx, m.pr.Number); err != nil {
		return "", fmt.Errorf("merge state of pull request #%d: %w", m.pr.Number, err)
	}
	if m.state != forge.MergeClean {
		return condNotClean, nil
	}
	return "", nil
}

// headNotReady is what holds the merge on the head: CI, or no approval that covers it. A refusal to list
// the runs (errRunsRefused) is returned only once the approval covers the head: it is then the one thing
// that holds the merge.
func (s *Service) headNotReady(ctx context.Context, m partMerge, comments []forge.Comment, lazy *lazyCopy) (string, error) {
	ci, ciErr := s.headCI(ctx, m.pr, m.head)
	if ciErr != nil && !errors.Is(ciErr, errRunsRefused) {
		return "", ciErr
	}
	if ciErr == nil && ci != ciPassed && ci != ciAbsent {
		return condCI, nil
	}
	covered, err := s.approvalCovers(ctx, m.part, comments, m.pr, m.head, lazy)
	if err != nil {
		return "", err
	}
	if !covered {
		return condNotApproved, nil
	}
	return "", ciErr
}

// changesRequested tells whether a person's request for changes is open (openRequest).
func (s *Service) changesRequested(reviews []forge.Review) bool {
	_, open := s.openRequest(reviews)
	return open
}

// openRequest is the oldest open request for changes of a person, false for none: for each author other than
// the bot, the latest approval or request for changes counts (TD-6 of #688). reviews are oldest first, without
// the dismissed ones.
func (s *Service) openRequest(reviews []forge.Review) (forge.Review, bool) {
	latest := map[string]int64{}
	for _, rv := range reviews {
		if rv.State == forge.ReviewRequestChanges || rv.State == forge.ReviewApproved {
			latest[strings.ToLower(rv.Author)] = rv.ID
		}
	}
	i := slices.IndexFunc(reviews, func(rv forge.Review) bool {
		return !s.isBot(rv.Author) && rv.State == forge.ReviewRequestChanges && latest[strings.ToLower(rv.Author)] == rv.ID
	})
	if i < 0 {
		return forge.Review{}, false
	}
	return reviews[i], true
}

// MergeReady merges the pull request of a part into its parent branch when every condition holds, checked
// twice, the second time just before the merge, and does what follows the merge. A ticket that is no part,
// a condition that does not hold, a head that moved and a merge the platform is not ready for change
// nothing and are logged. A refusal is told on the part, once for each head, and a refusal to list the
// Actions runs once. Any other error is logged and returned, with no comment.
func (s *Service) MergeReady(ctx context.Context, ticket int64) error {
	s.enter(stepMerge)
	s.ran = slices.DeleteFunc(s.ran, func(n int64) bool { return n == ticket })
	if s.Merges == nil || s.States == nil {
		return nil
	}
	lazy := &lazyCopy{}
	if s.Copy != nil {
		shared, closeAll := ShareCopy(s.Copy)
		defer closeAll()
		lazy.open = shared
	}
	return s.mergePart(ctx, ticket, lazy, func(ctx context.Context, m partMerge) error {
		return s.afterPartMerge(ctx, m, lazy.open)
	})
}

// afterMerge does what follows the merge of a part, whoever made it: afterPartMerge in an agents job,
// closeAfterMerge in the reconcile.
type afterMerge func(ctx context.Context, m partMerge) error

// mergePart is the check and the merge of one part, for the agents job and the reconcile (TD-1 of #688). It
// logs an error with what the check read, and returns it. A refusal to list the Actions runs is no error of
// the job: a person must grant the permission, and the part says so (#787).
func (s *Service) mergePart(ctx context.Context, ticket int64, lazy *lazyCopy, after afterMerge) error {
	m, err := s.mergeReady(ctx, ticket, lazy, after)
	if errors.Is(err, errRunsRefused) {
		m.log(s).Warn("part not merged by the engine: a person must grant the Actions permission (read)", "error", err)
		err = s.sayRunsRefused(ctx, m)
	}
	if err != nil {
		m.log(s).Error("part not merged by the engine", "error", err)
		return fmt.Errorf("merge the part #%d: %w", ticket, err)
	}
	return nil
}

func (s *Service) mergeReady(ctx context.Context, ticket int64, lazy *lazyCopy, after afterMerge) (partMerge, error) {
	m, why, err := s.readyPart(ctx, ticket, lazy)
	if err != nil || why != "" {
		s.logNotMerged(m, why)
		return m, err
	}
	now, why, err := s.readyPart(ctx, ticket, lazy)
	switch {
	case err != nil:
		return now, err
	case why == condNoPull:
		// Another job, or a person, merged it since the first check, or closed it (EC-8).
		return m, after(ctx, m)
	case why != "":
		s.logNotMerged(now, why)
		return now, nil
	case !m.same(now):
		s.logNotMerged(now, condChangedSince)
		return now, nil
	}
	err = s.Merges.MergeWithCommit(ctx, m.pr.Number, m.head)
	var refused *forge.MergeRefusedError
	switch {
	case err == nil:
		m.log(s).Info("part merged by the engine", "branch", m.pr.Base)
		// The steps after the merge run even when its comment could not be posted.
		return m, errors.Join(s.sayMerged(ctx, m), after(ctx, m))
	case errors.Is(err, forge.ErrAlreadyMerged):
		m.log(s).Info("part merged by another job or a person", "branch", m.pr.Base)
		return m, after(ctx, m)
	case errors.Is(err, forge.ErrHeadMoved):
		s.logNotMerged(m, condHeadMoved)
		return m, nil
	case errors.Is(err, forge.ErrMergeNotReady):
		s.logNotMerged(m, condMergeNotReady)
		return m, nil
	case errors.As(err, &refused):
		m.log(s).Warn("part not merged by the engine: the platform refused", "branch", m.pr.Base, "reason", refused.Reason)
		return m, s.sayRefused(ctx, m, refused.Reason)
	}
	return m, s.afterFailedMerge(ctx, m, after, err)
}

// afterFailedMerge is what a merge that failed for a passing cause leaves to do (EC-9). The platform may
// have merged before the call failed, and no later check would see it, as the pull request is no longer
// open: the steps after the merge then run here. Otherwise it returns the cause, and a later check tries
// again.
func (s *Service) afterFailedMerge(ctx context.Context, m partMerge, after afterMerge, cause error) error {
	pull, err := s.T.GetIssue(ctx, m.pr.Number)
	if err != nil {
		return errors.Join(cause, fmt.Errorf("read pull request #%d after the failed merge: %w", m.pr.Number, err))
	}
	if pull.Open {
		return cause
	}
	m.log(s).Warn("the merge of the part failed, but its pull request is no longer open", "branch", m.pr.Base, "error", cause)
	return after(ctx, m)
}

// logNotMerged logs the condition that does not hold; most tickets are no part, which is worth no line.
func (s *Service) logNotMerged(m partMerge, why string) {
	switch why {
	case "": // an error, which the caller logs
	case condNoPart:
		m.log(s).Debug("part not merged by the engine", "condition", why)
	default:
		m.log(s).Info("part not merged by the engine", "condition", why)
	}
}

// sayMerged posts the 🤖 comment of a merge the engine made (FR-15 of #688).
func (s *Service) sayMerged(ctx context.Context, m partMerge) error {
	body := fmt.Sprintf("🤖 **Pull request merged by the engine** (`autonomy: auto`): %s is merged into the parent branch `%s`, at its head `%s`: the reviewer approved it, and every other condition of the merge held.\n\nTo steer: `/ai stop` pauses a ticket, or add `--autonomy guided` to your next command on a ticket so that a person merges its pull request.",
		m.pr.URL, m.pr.Base, shortSHA(m.head))
	return s.sayOnce(ctx, m.part, fmt.Sprintf(partMergedFmt, m.part, m.pr.Number, m.head), body)
}

// sayRefused tells the part that the platform refused the merge at its head, with the platform's reason.
func (s *Service) sayRefused(ctx context.Context, m partMerge, reason string) error {
	body := fmt.Sprintf("🤖 **Pull request not merged** (`autonomy: auto`): every condition of the merge holds for %s at its head `%s`, but the platform refused to merge it into `%s`: %s\n\nThe pull request stays open: merge it yourself, or give the harness account the right to merge into that branch.",
		m.pr.URL, shortSHA(m.head), m.pr.Base, neutralise(clip(oneLine(reason), 600)))
	return s.sayOnce(ctx, m.part, fmt.Sprintf(mergeRefusedFmt, m.part, m.head), body)
}

// sayRunsRefused tells the part, once, that the engine may not read the Actions runs, so it cannot tell
// whether CI passed, with the permission to grant and how to go on (#787).
func (s *Service) sayRunsRefused(ctx context.Context, m partMerge) error {
	body := fmt.Sprintf("🤖 **Pull request not merged** (`autonomy: auto`): the platform does not let the harness account read the Actions runs of this repository, so the engine cannot tell whether CI passed on %s. It never merges without knowing.\n\n"+
		"**What to do:** grant the harness account the **Actions** permission (read). When that account is an App: in the App's settings, under **Repository permissions**, set **Actions** to **Read-only**, then accept the new permission on the installation of this repository.\n\n"+
		"**Then:** the engine checks again at each reconcile (every 15 minutes) and merges the pull request once CI has passed, with no command. Or merge the pull request yourself.",
		m.pr.URL)
	return s.sayOnce(ctx, m.part, fmt.Sprintf(runsRefusedFmt, m.part), body)
}

// runsRefusedTold tells whether sayRunsRefused told the ticket.
func (s *Service) runsRefusedTold(comments []forge.Comment, ticket int64) bool {
	marker := fmt.Sprintf(runsRefusedFmt, ticket)
	return slices.ContainsFunc(comments, func(c forge.Comment) bool { return s.isBot(c.Author) && strings.Contains(c.Body, marker) })
}

// afterPartMerge does what follows the merge of a part, whoever made it, with the code that follows a
// person's merge: it closes the part (and runs Parts done after the last one), merges the parent branch
// into the other parts in the working copy of open, and queues the waiting parts the close unblocks for
// RunOpened. Where the platform starts no job for the label change that hands a conflict over, it then
// resolves the conflicts of the other parts itself, as the agents job of a person's merge does; that comes
// last, as it may run agents. It does nothing until the list of merged pull requests shows the merge: Parts
// done reads that list, and closes the parent pull request when no part is in it. The next reconcile then
// finishes the steps.
func (s *Service) afterPartMerge(ctx context.Context, m partMerge, open OpenCopy) error {
	merged, pr, ok, err := s.awaitMerged(ctx, m)
	if err != nil || !ok {
		return err
	}
	trunk, err := s.T.DefaultBranch(ctx)
	if err != nil {
		return fmt.Errorf("default branch: %w", err)
	}
	pd := s.partsDone()
	pd.Copy, pd.Handoff = open, s.HandOffConflict
	// As after a person's merge, the other parts get the merge even when the close failed.
	errs := []error{pd.closeMerged(ctx, pr, trunk)}
	if err := pd.mergeAfter(ctx, pr, trunk); err != nil {
		errs = append(errs, fmt.Errorf("merge the parent branch %s into the other parts: %w", pr.Base, err))
	}
	is, err := s.T.GetIssue(ctx, m.part)
	if err != nil {
		return errors.Join(append(errs, fmt.Errorf("get issue #%d: %w", m.part, err))...)
	}
	if !is.Open { // else the platform refused the close (open blockers), or the close failed
		queued := len(s.opened)
		errs = append(errs, s.startUnblocked(ctx, m.part, merged))
		for i := queued; i < len(s.opened); i++ {
			s.opened[i].engine = true // nobody asked for them in this job: they start only with its time left
		}
	}
	if !s.LabelJobs {
		errs = append(errs, s.AutoResolveAfterMerge(ctx, pr.Number))
	}
	return errors.Join(errs...)
}

// awaitMerged reads the list of merged pull requests until it shows the part's one, at most
// mergedListReads times, and logs when it does not. It returns the list as read, so the steps that follow
// read no older one.
func (s *Service) awaitMerged(ctx context.Context, m partMerge) (*mergedTickets, forge.PullRequest, bool, error) {
	for read := 1; ; read++ {
		merged := &mergedTickets{t: s.T}
		pulls, err := merged.list(ctx)
		if err != nil {
			return nil, forge.PullRequest{}, false, err
		}
		if i := slices.IndexFunc(pulls, func(p forge.PullRequest) bool { return p.Number == m.pr.Number }); i >= 0 {
			return merged, pulls[i], true, nil
		}
		if read == mergedListReads {
			m.log(s).Warn("part not closed: the list of merged pull requests does not show its pull request", "reads", mergedListReads)
			return nil, forge.PullRequest{}, false, nil
		}
		if err := s.wait(ctx, mergedListEvery); err != nil {
			return nil, forge.PullRequest{}, false, err
		}
	}
}

// noteRan records that an agent runs for a ticket in this job, whose part mergeRan then checks.
func (s *Service) noteRan(ticket int64) {
	if !slices.Contains(s.ran, ticket) {
		s.ran = append(s.ran, ticket)
	}
}

// mergeRan is MergeReady for each ticket whose agent ran in this job since its last check: on GitHub, a
// part's reviewer often runs in the job of another ticket. A merge may itself run an agent for another part,
// to resolve its conflict, so it goes on until no ticket is left. A part that fails does not stop the others.
func (s *Service) mergeRan(ctx context.Context) error {
	var errs []error
	for len(s.ran) > 0 {
		n := s.ran[0]
		s.ran = s.ran[1:]
		errs = append(errs, s.MergeReady(ctx, n))
	}
	return errors.Join(errs...)
}

// saysEngineMerges is engineMerges for the reviewer's closing message, at the level the ticket has now;
// false when the level cannot be read.
func (s *Service) saysEngineMerges(ctx context.Context, ticket int64) bool {
	level, err := s.TicketAutonomy(ctx, ticket)
	if err != nil {
		s.Log.Warn("cannot read the involvement level for the reviewer's closing message", "issue", ticket, "error", err)
		return false
	}
	return level.EngineMerges
}

// engineMerges tells whether the engine is the one who merges the ticket's pull request (TD-11 of #688):
// the ticket is a part in review, at level `auto`, whose pull request goes into the recorded parent branch.
// It only words the texts, the next-actions block and the reviewer's closing message.
func (s *Service) engineMerges(ctx context.Context, ticket int64, level nextactions.Autonomy) (bool, error) {
	if project.Autonomy(level.Level) != project.AutonomyAuto || s.States == nil {
		return false, nil
	}
	split, err := s.T.PartOf(ctx, ticket)
	if errors.Is(err, forge.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("parent of #%d: %w", ticket, err)
	}
	is, err := s.T.GetIssue(ctx, ticket)
	if err != nil {
		return false, fmt.Errorf("get issue #%d: %w", ticket, err)
	}
	if w, st, ok := s.currentState(is); !ok || !nextactions.ReviewsWork(w, st) {
		return false, nil
	}
	comments, err := s.T.ListComments(ctx, split)
	if err != nil {
		return false, fmt.Errorf("list comments of #%d: %w", split, err)
	}
	branch, ok := recordedBranch(comments, s.Bot, split)
	if !ok {
		return false, nil
	}
	pr, err := s.pullForIssue(ctx, ticket)
	if errors.Is(err, forge.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("pull request of #%d: %w", ticket, err)
	}
	return pr.Base == branch, nil
}
