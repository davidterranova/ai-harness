package dispatch

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// A grant of review rounds: `/ai retry --rounds <n>` on a ticket stopped at the review round cap. The
// engine records the grant as an event of the review count (reviewCountBody), which starts the count
// again with n as the cap, then acts on the review posted at the cap without running the reviewer: it
// opens that review's fix part, or sends the ticket to the workflow's rework target. The grant is the
// only restart it writes (TD-4): neither the fix part it opens nor the move records one.
const (
	// legacyStopPhrase is in the reviewer's run comment of every stop at the cap, whatever the engine's
	// version: a ticket that stopped before the review count was recorded is told apart by it.
	legacyStopPhrase = "Changes requested, but this was review round"
	// changesHeading starts every review of the engine that requested changes.
	changesHeading = aiReviewHeading + " changes requested**"
)

// grantPlan is what a grant does once it is recorded.
type grantPlan struct {
	pr     forge.PullRequest
	back   workflow.State // the rework target
	fix    bool           // a fix part opens from the review, instead of the move to back
	parent string         // the parent branch, for a fix part
	to     workflow.State // the state the ticket waits in while the fix part is open
	review forge.Review   // the review posted at the cap, for a fix part
	entry  int64          // the ticket's current stay in review
}

// grant handles `/ai retry --rounds <n>` (FR-5 to FR-18), whose flags handle already checked. number
// is the issue or pull request the command is on; is is the ticket.
func (s *Service) grant(ctx context.Context, number int64, cmd Command, is forge.Issue, w workflow.Workflow, state workflow.State) error {
	ticket := is.Number
	comments, err := s.T.ListComments(ctx, ticket)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", ticket, err)
	}
	if done, err := s.answered(ctx, number, ticket, comments, cmd.CommentID); err != nil || done {
		return err
	}
	// A run of this command that recorded the grant goes on from it, whatever the ticket's labels:
	// the implementer the grant started may be working by now (NFR-3).
	record, recorded := grantRecordOf(comments, s.Bot, ticket, cmd.CommentID)
	grantID := record.ID
	switch {
	case recorded:
	case is.HasLabel(labelPaused):
		return s.refuseGrant(ctx, number, ticket, cmd, "paused", fmt.Sprintf("Ticket #%d is paused: `/ai resume` it first. Nothing was done.", ticket))
	case is.HasLabel(labelWorking):
		return s.refuseGrant(ctx, number, ticket, cmd, "an agent is working", fmt.Sprintf("An agent is already working on ticket #%d, so nothing was done.", ticket))
	}
	reviewer, err := s.reviewsIn(state)
	if err != nil {
		return err
	}
	events, err := s.T.LabelEvents(ctx, ticket)
	if err != nil {
		return fmt.Errorf("label events of #%d: %w", ticket, err)
	}
	entry := entryID(events, state.Label)
	if recorded {
		_, lost, err := s.grantLostTo(ctx, ticket, comments, grantID)
		if err != nil {
			return err
		}
		if lost {
			// The record of a race this command lost, which an earlier run could not delete: it does
			// not count (EC-14), so it goes, and the reply is the loser's.
			if err := s.T.DeleteComment(ctx, grantID); err != nil {
				return fmt.Errorf("withdraw the grant of #%d: %w", ticket, err)
			}
			return s.refuseGrant(ctx, number, ticket, cmd, "another grant came first", notStoppedText(ticket))
		}
		if !reviewer || leftReviewSince(comments, s.Bot, state.OnEnter.Agent, grantID, entry) {
			// An earlier run of this command acted on the grant already: the ticket left review since,
			// and may even be back. Only the reply is missing (FR-15).
			return s.replyNext(ctx, number, cmd, fmt.Sprintf("%s The ticket is in **%s**.", grantedText(cmd, ticket, number), state.Column), ticket, false)
		}
	}
	if !recorded {
		stopped := false
		if reviewer {
			if stopped, err = s.stoppedAtCap(ctx, is, state, entry, comments); err != nil {
				return err
			}
		}
		if !stopped {
			return s.refuseGrant(ctx, number, ticket, cmd, "not stopped at the cap", notStoppedText(ticket))
		}
	}
	plan, why, err := s.planGrant(ctx, ticket, w, state, events, entry)
	if err != nil {
		return err
	}
	if why != "" {
		if recorded {
			// An earlier run recorded the grant but did not act on it: a grant nothing acts on must not
			// count, so it goes before the reply says none was granted.
			if err := s.T.DeleteComment(ctx, grantID); err != nil {
				return fmt.Errorf("withdraw the grant of #%d: %w", ticket, err)
			}
		}
		return s.refuseGrant(ctx, number, ticket, cmd, why, why+" No review rounds were granted.")
	}
	if !recorded {
		id, won, err := s.recordGrant(ctx, number, ticket, cmd)
		if err != nil || !won {
			return err
		}
		grantID = id
	}
	s.Log.Info("review rounds granted", "issue", ticket, "rounds", cmd.Override.Rounds, "author", cmd.Author)
	if plan.fix {
		return s.grantFixPart(ctx, number, cmd, is, w, state, plan, grantID)
	}
	return s.grantSendBack(ctx, number, cmd, ticket, plan, grantID)
}

// refuseGrant answers a grant that does nothing, and logs why.
func (s *Service) refuseGrant(ctx context.Context, number, ticket int64, cmd Command, why, text string) error {
	s.Log.Info("review rounds refused", "issue", ticket, "rounds", cmd.Override.Rounds, "author", cmd.Author, "reason", why)
	return s.refuse(ctx, number, cmd, text)
}

// notStoppedText is the reply to a grant on a ticket that is not stopped at the review round cap (FR-9).
func notStoppedText(ticket int64) string {
	return fmt.Sprintf("Ticket #%d is not stopped at the review round cap, so nothing was done: `--rounds` grants more review rounds only to a ticket whose last review requested changes at the cap, before anyone opened a fix round for it. `/ai retry` without `--rounds` runs the state's agent again.", ticket)
}

// grantedText is the first sentence of the reply to a grant (FR-18).
func grantedText(cmd Command, ticket, number int64) string {
	where := "this ticket"
	if ticket != number {
		where = fmt.Sprintf("ticket #%d", ticket)
	}
	n := cmd.Override.Rounds
	return fmt.Sprintf("➕ @%s granted %s %d more review %s: the review count starts again, and stops at %d.", cmd.Author, where, n, roundsWord(n), n)
}

// answered reports whether the command already has a reply, on the issue or pull request it is on.
func (s *Service) answered(ctx context.Context, number, ticket int64, comments []forge.Comment, cmd int64) (bool, error) {
	if number != ticket {
		var err error
		if comments, err = s.T.ListComments(ctx, number); err != nil {
			return false, fmt.Errorf("list comments of #%d: %w", number, err)
		}
	}
	return repliedTo(comments, s.Bot)[cmd], nil
}

// grantRecordOf returns the comment of the grant record a command left on the ticket, if any.
func grantRecordOf(comments []forge.Comment, bot string, ticket, cmd int64) (forge.Comment, bool) {
	for _, c := range comments {
		if e, ok := reviewRecord(c, bot, ticket); ok && e.Kind == reviewEventGrant && e.Cmd == cmd {
			return c, true
		}
	}
	return forge.Comment{}, false
}

// leftReviewSince reports whether the ticket left the stay in review a grant record was written in:
// the reviewer's newest run before the record, the one that stopped at the cap, is of another stay
// than the current one. A grant moves the ticket when it acts, so a ticket back in review since has
// had the grant acted on.
func leftReviewSince(comments []forge.Comment, bot, reviewer string, record, entry int64) bool {
	stay := int64(-1)
	for _, r := range runRecords(comments, bot, reviewer, -1) {
		if r.comment.ID < record {
			stay = r.entry
		}
	}
	return stay >= 0 && stay != entry
}

// stoppedAtCap reports whether the ticket stopped at the review round cap and nobody acted on the
// review posted there yet: no fix round is open for this stay in review, and the latest event of the
// review count is a review that requested changes at the cap. A grant, a person's restart or an
// approval after the stop ends it (EC-7, EC-15).
func (s *Service) stoppedAtCap(ctx context.Context, is forge.Issue, state workflow.State, entry int64, comments []forge.Comment) (bool, error) {
	ticket := is.Number
	if _, _, _, open := fixRoundClaim(comments, s.Bot, ticket, entry); open {
		return false, nil
	}
	st, err := s.reviewCount(ctx, ticket, comments)
	if err != nil {
		return false, err
	}
	if st.stopped() {
		return true, nil
	}
	// A ticket that stopped before the engine recorded the review count (A-11, EC-12): no record at
	// all, the stop's label, and the stop message in the newest reviewer run of this stay in review.
	if st.Records > 0 || !nextactions.BeforeQueue(is).HasLabel(labelNeedsInput) {
		return false, nil
	}
	runs := runRecords(comments, s.Bot, state.OnEnter.Agent, entry)
	return len(runs) > 0 && strings.Contains(runs[len(runs)-1].comment.Body, legacyStopPhrase), nil
}

// reviewsIn reports whether the agent the state starts is a reviewer.
func (s *Service) reviewsIn(state workflow.State) (bool, error) {
	if state.OnEnter == nil {
		return false, nil
	}
	// Only the agent's role is read, which no question policy changes.
	a, err := s.agentFor(state.OnEnter, s.repoPolicy())
	if err != nil {
		return false, err
	}
	return a.CanReview, nil
}

// planGrant works out what the grant does, or says why it can do nothing: no open pull request
// (EC-10), no state that takes the fix (EC-11), or, on the fix part's path, no review posted at the cap.
func (s *Service) planGrant(ctx context.Context, ticket int64, w workflow.Workflow, state workflow.State, events []forge.LabelEvent, entry int64) (grantPlan, string, error) {
	plan := grantPlan{entry: entry}
	pr, err := s.pullForIssue(ctx, ticket)
	if errors.Is(err, forge.ErrNotFound) {
		return plan, fmt.Sprintf("Ticket #%d has no open pull request to fix.", ticket), nil
	}
	if err != nil {
		return plan, "", err
	}
	plan.pr = pr
	back, ok := w.ReworkTarget(state)
	if !ok {
		return plan, fmt.Sprintf("No state of workflow `%s` takes the fix from **%s**.", w.Ref(), state.Column), nil
	}
	plan.back = back
	parent, fixable, err := s.fixablePull(ctx, ticket, w, state, pr)
	if err != nil || !fixable {
		return plan, "", err
	}
	rv, found, err := s.capReview(ctx, pr, ticket, entry, events, state.Label)
	if err != nil {
		return plan, "", err
	}
	if !found {
		return plan, fmt.Sprintf("The review posted at the cap was not found on %s; `/ai fix <what to do>` still opens a fix round.", pr.URL), nil
	}
	// As the review itself decides: only a review whose blocking findings are all about the pull
	// request sends the ticket back instead.
	_, flat := unfoldReport(rv.Body) // #602: a folded review reads as the same review in the old layout
	if about, code := splitBlocking(flat); len(code) > 0 || len(about) == 0 {
		plan.fix, plan.parent, plan.review = true, parent, rv
		plan.to, _ = w.FixPartTarget(state)
	}
	return plan, "", nil
}

// capReview finds the review posted at the cap: by its marker (TD-6), else, for a review posted
// before the engine marked every review that requests changes, the newest of the engine's reviews
// that requested changes since the ticket entered review.
func (s *Service) capReview(ctx context.Context, pr forge.PullRequest, ticket, entry int64, events []forge.LabelEvent, label string) (forge.Review, bool, error) {
	rv, err := s.findReview(ctx, pr.Number, ticket, entry)
	if err == nil {
		return rv, true, nil
	}
	if !errors.Is(err, forge.ErrNotFound) {
		return forge.Review{}, false, err
	}
	reviews, err := s.T.ListReviews(ctx, pr.Number)
	if err != nil {
		return forge.Review{}, false, fmt.Errorf("list reviews of #%d: %w", pr.Number, err)
	}
	entered := entryTime(events, label)
	for i := len(reviews) - 1; i >= 0; i-- {
		rv := reviews[i]
		if rv.Author == s.Bot && rv.SubmittedAt.After(entered) && strings.HasPrefix(strings.TrimSpace(rv.Body), changesHeading) {
			return rv, true, nil
		}
	}
	return forge.Review{}, false, nil
}

// recordGrant writes the grant on the ticket, then reads the ticket again: when an older grant that
// counts came after the stop, this command lost a race to it, and withdraws its record (EC-14). A loser to a run
// of the same command says nothing; a loser to another command gets the reply of FR-9.
func (s *Service) recordGrant(ctx context.Context, number, ticket int64, cmd Command) (int64, bool, error) {
	// The model id is the one the engine resolved now: a fix part the grant opens trusts the id in its
	// body by this record, whatever the aliases are when it runs (partOverride).
	e := reviewEvent{Kind: reviewEventGrant, Author: cmd.Author, Rounds: cmd.Override.Rounds, Cmd: cmd.CommentID, On: number,
		Model: cmd.Override.Model, Effort: cmd.Override.Effort, Flags: true}
	mine, err := s.recordReviewEvent(ctx, ticket, e)
	if err != nil {
		return 0, false, err
	}
	fresh, err := s.T.ListComments(ctx, ticket)
	if err != nil {
		return 0, false, fmt.Errorf("list comments of #%d: %w", ticket, err)
	}
	rival, lost, err := s.grantLostTo(ctx, ticket, fresh, mine.ID)
	if err != nil {
		return 0, false, err
	}
	if !lost {
		return mine.ID, true, nil
	}
	if err := s.T.DeleteComment(ctx, mine.ID); err != nil {
		return 0, false, fmt.Errorf("withdraw the grant of #%d: %w", ticket, err)
	}
	if rival.Cmd == cmd.CommentID {
		return 0, false, nil
	}
	return 0, false, s.refuseGrant(ctx, number, ticket, cmd, "another grant came first", notStoppedText(ticket))
}

// grantLostTo returns the grant that the grant record mine lost a race to: the latest event that
// counted before mine, when it is a grant. It decides by the rule of reviewCount, where a grant right
// after a counted grant does not count, so a grant record the count ignores is no rival (FR-13).
func (s *Service) grantLostTo(ctx context.Context, ticket int64, comments []forge.Comment, mine int64) (reviewEvent, bool, error) {
	st, err := s.reviewCountBefore(ctx, ticket, comments, mine)
	if err != nil {
		return reviewEvent{}, false, err
	}
	return st.Last, st.Last.Kind == reviewEventGrant, nil
}

// withdrawGrant deletes a grant record when the command could not act on it (EC-17).
func (s *Service) withdrawGrant(ctx context.Context, ticket, id int64) {
	if err := s.T.DeleteComment(ctx, id); err != nil {
		s.Log.Warn("cannot withdraw the grant of a failed command", "issue", ticket, "comment", id, "error", err)
	}
}

// withdrawNotesOf deletes the bot's notes of a command's flags on the ticket (`--budget`, `--model`,
// `--effort`), whichever run of the command posted them, when the command could not act (EC-17).
func (s *Service) withdrawNotesOf(ctx context.Context, ticket, cmd int64) {
	comments, err := s.T.ListComments(ctx, ticket)
	if err != nil {
		s.Log.Warn("cannot withdraw the flags of a failed command", "issue", ticket, "command", cmd, "error", err)
		return
	}
	id := strconv.FormatInt(cmd, 10)
	for _, c := range comments {
		if c.Author != s.Bot || !namesCommand(c.Body, id) {
			continue
		}
		s.withdrawOverride(ctx, c.ID)
	}
}

// namesCommand reports whether a comment holds an override or budget note of command id.
func namesCommand(body, id string) bool {
	for _, m := range overrideMarker.FindAllStringSubmatch(body, -1) {
		if m[2] == id {
			return true
		}
	}
	for _, m := range budgetMarker.FindAllStringSubmatch(body, -1) {
		if m[2] == id {
			return true
		}
	}
	return false
}

// grantBudget records the command's `--budget` on the ticket, alone in its comment (FR-16): the grant
// record is a whole comment of its own, and a fix part takes `--model` and `--effort` in its body.
func (s *Service) grantBudget(ctx context.Context, ticket int64, cmd Command) (int64, error) {
	cmd.Override = Override{Budget: cmd.Override.Budget}
	return s.announceOverride(ctx, ticket, cmd, "")
}

// grantFixPart opens the fix part of the review posted at the cap, as the review does below the cap
// (FR-12), with the command's `--model` and `--effort` for the part's first implementer run (FR-17).
// When the part cannot be made, the ticket says so and gets ai/failed, and the grant stays: `/ai
// retry` finishes the round (EC-16).
func (s *Service) grantFixPart(ctx context.Context, number int64, cmd Command, is forge.Issue, w workflow.Workflow, state workflow.State, plan grantPlan, grantID int64) error {
	ticket := is.Number
	comments, err := s.T.ListComments(ctx, ticket)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", ticket, err)
	}
	commit := s.reviewFixCommit(plan.review, plan.pr, ticket, plan.entry)
	_, kind, source, open := fixRoundClaim(comments, s.Bot, ticket, plan.entry)
	switch {
	case open && (kind != sourceReview || source != plan.review.ID):
		return s.lostToFixRound(ctx, number, ticket, cmd, grantID)
	case !open:
		won, err := s.claimFixRound(ctx, ticket, plan.entry, sourceReview, plan.review.ID, commit)
		if err != nil {
			return err
		}
		if !won {
			return s.lostToFixRound(ctx, number, ticket, cmd, grantID)
		}
	}
	// Recorded once the round is this grant's, so a grant that lost to another round leaves no budget.
	if _, err := s.grantBudget(ctx, ticket, cmd); err != nil {
		return err
	}
	src := fixSourceOf(plan.review, plan.pr)
	src.Commit = commit
	if plan.back.OnEnter != nil {
		src.Override = partOverrideMarker(cmd, number, plan.back.OnEnter.Agent)
	}
	part, err := s.finishFixRound(ctx, is, w, state, plan.parent, plan.entry, src)
	if err != nil {
		failErr := s.failFixRound(ctx, ticket, plan.entry, err)
		text := fmt.Sprintf("%s But the fix round stopped; the reason is in a comment on #%d. Comment `/ai retry` there once it is fixed: it finishes the round, and the grant holds.", grantedText(cmd, ticket, number), ticket)
		return errors.Join(failErr, s.replyNext(ctx, number, cmd, text, ticket, false))
	}
	text := fmt.Sprintf("%s The implementer fixes the findings of the review posted at the cap, without a new review: fix part #%d holds them, and the ticket waits in **%s** until it is done.%s",
		grantedText(cmd, ticket, number), part.Number, plan.to.Column, runFlagsText(cmd, plan.back))
	return s.replyNext(ctx, number, cmd, text, ticket, false)
}

// lostToFixRound answers a grant whose fix round another request claimed first: that round starts the
// count again, so the grant is withdrawn.
func (s *Service) lostToFixRound(ctx context.Context, number, ticket int64, cmd Command, grantID int64) error {
	s.withdrawGrant(ctx, ticket, grantID)
	return s.refuseGrant(ctx, number, ticket, cmd, "a fix round is already open", notStoppedText(ticket))
}

// grantSendBack moves the ticket to the rework target, where the implementer addresses the review
// posted at the cap (FR-12), with the command's flags for its next run (FR-16, FR-17). When the move
// fails, the grant and the flags are withdrawn, and the reply says so (EC-17).
func (s *Service) grantSendBack(ctx context.Context, number int64, cmd Command, ticket int64, plan grantPlan, grantID int64) error {
	var err error
	if plan.back.OnEnter != nil {
		_, err = s.announceOverride(ctx, ticket, cmd, plan.back.OnEnter.Agent)
	} else {
		_, err = s.grantBudget(ctx, ticket, cmd)
	}
	if err == nil {
		if err = s.setStatus(ctx, ticket, plan.back.Label); err != nil {
			err = fmt.Errorf("move #%d to %s: %w", ticket, plan.back.Column, err)
		}
	}
	if err != nil {
		// Also the notes an earlier run of this command posted, which announceOverride did not post again.
		s.withdrawNotesOf(ctx, ticket, cmd.CommentID)
		s.withdrawGrant(ctx, ticket, grantID)
		s.Log.Error("review rounds not granted: the command failed", "issue", ticket, "rounds", cmd.Override.Rounds, "author", cmd.Author, "error", err)
		text := fmt.Sprintf("The command failed: %s. No review rounds were granted; post the command again.", oneLine(err.Error()))
		return errors.Join(err, s.refuse(ctx, number, cmd, text))
	}
	s.setAgentLabel(ctx, ticket, "")
	where := "The ticket"
	if ticket != number {
		where = fmt.Sprintf("Ticket #%d", ticket)
	}
	text := fmt.Sprintf("%s %s goes back to **%s**: the implementer addresses the review posted at the cap, without a new review.%s",
		grantedText(cmd, ticket, number), where, plan.back.Column, runFlagsText(cmd, plan.back))
	return s.replyNext(ctx, number, cmd, text, ticket, false)
}

// runFlagsText says which model and effort the implementer of the granted fix uses, "" for its own.
func runFlagsText(cmd Command, back workflow.State) string {
	if !cmd.Override.forRun() || back.OnEnter == nil {
		return ""
	}
	return fmt.Sprintf(" Its next `%s` run uses %s.", back.OnEnter.Agent, cmd.Override.describe())
}
