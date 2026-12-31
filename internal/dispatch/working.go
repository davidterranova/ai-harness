package dispatch

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// One agent works on a ticket at a time (#743): ai/working belongs to the run that set it. A run of another
// job that is due meanwhile is held (heldByOther): it leaves no trace, so it stays due, and starts once the
// label goes. Where the platform starts a job for the label's removal, that job or this one runs it; where it
// starts none, only this job can (RunOpened), when it has the agent's time.

// workHold is what this job knows of a ticket whose ai/working its own run set.
type workHold struct {
	// status is the ticket's status label as last read or set by this job, and start the one the run began in.
	start, status string
	// moved tells that a move of this job led to status: the work due there is the move's, not a held run.
	moved bool
	// state tells a run of the state's agent, which leaves nothing due in its own stay.
	state bool
	// deferral is the reset time of a command that waits on the ticket, zero for none.
	deferral time.Time
	// since is the last add of ai/working before this run's, 0 for none: the first add after it is this run's.
	since int64
	// claim is the comment on the ticket that claims the run, 0 when it is elsewhere.
	claim int64
}

// see records the status label the ticket has now.
func (h *workHold) see(status string) {
	if h.status != status {
		h.status, h.moved = status, false
	}
}

// hold records that this job's run, which claim claims, holds ai/working on ticket is, whose comments are
// given. Which add of the label is the run's stays as recorded before.
func (s *Service) hold(is forge.Issue, comments []forge.Comment, claim int64, state bool) {
	h := &workHold{start: statusLabel(is), status: statusLabel(is), state: state, claim: claim}
	if old := s.holds[is.Number]; old != nil {
		h.since = old.since
	}
	if d, ok := pendingDeferral(comments, s.Bot, is.Number, anyStay); ok && d.command() {
		h.deferral = d.until
	}
	if s.holds == nil {
		s.holds = map[int64]*workHold{}
	}
	s.holds[is.Number] = h
}

// checkHold drops this job's hold of ticket is when the ai/working on it is not the one its run set: `/ai stop`
// or the sweep took that one off, and the run of another job set its own since.
func (s *Service) checkHold(ctx context.Context, is forge.Issue) error {
	h := s.holds[is.Number]
	if h == nil || !is.HasLabel(labelWorking) {
		return nil
	}
	events, err := s.T.LabelEvents(ctx, is.Number)
	if err != nil {
		return fmt.Errorf("label events of #%d: %w", is.Number, err)
	}
	if first, last := workingAdds(events, h.since); first == last {
		return nil
	}
	// The queue pass may have replaced the run's own label by ai/queued, then put it back (giveBack).
	mine, _, err := s.requeuedFor(ctx, is.Number, events, h.claim)
	if err == nil && !mine {
		delete(s.holds, is.Number)
	}
	return err
}

// workingAdds are the IDs of the first and the last add of ai/working after the event since, 0 for none.
func workingAdds(events []forge.LabelEvent, since int64) (first, last int64) {
	for _, e := range events {
		if !e.Added || e.Label != labelWorking || e.ID <= since {
			continue
		}
		if first == 0 || e.ID < first {
			first = e.ID
		}
		last = max(last, e.ID)
	}
	return first, last
}

// release ends this job's hold of ai/working, if any, on ticket is, read just before the label went. Where no job
// starts for the label change, it notes what may have been held meanwhile, for this job to start: the state's
// agent, unless the run itself led to the ticket's stay, and a deferred command whose reset has passed.
func (s *Service) release(is forge.Issue) {
	h := s.holds[is.Number]
	delete(s.holds, is.Number)
	if h == nil || s.LabelJobs || is.IsPull {
		return
	}
	h.see(statusLabel(is))
	if !h.moved && (!h.state || h.status != h.start) {
		if s.released == nil {
			s.released = map[int64]bool{}
		}
		s.released[is.Number] = true
	}
	if !h.deferral.IsZero() && !h.deferral.After(s.now()) {
		s.heldCommands = append(s.heldCommands, is.Number)
	}
}

// movedTicket records that this job moved a ticket to the state of a status label.
func (s *Service) movedTicket(number int64, label string) {
	delete(s.released, number) // what is due now comes from this move
	if h := s.holds[number]; h != nil && h.status != label {
		h.status, h.moved = label, true
	}
}

// logHeld logs a run that waits for ai/working to go, once per job. key is "agent" or, for a command,
// "verb".
func (s *Service) logHeld(number int64, key, name string) {
	run := fmt.Sprintf("%d %s %s", number, key, name)
	if s.heldLogged[run] {
		return
	}
	if s.heldLogged == nil {
		s.heldLogged = map[string]bool{}
	}
	s.heldLogged[run] = true
	s.Log.Info("run held: another run works on the ticket", "issue", number, key, name, "condition", labelWorking)
}

// claimStands reads the ticket again once a run is claimed: when the run of another job set ai/working
// meanwhile, the claim is withdrawn, so the run stays due. key and name are those of logHeld.
func (s *Service) claimStands(ctx context.Context, number, claim int64, key, name string) (bool, error) {
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		err = fmt.Errorf("get issue #%d: %w", number, err)
	}
	other := false
	if err == nil {
		other, err = s.otherWorks(ctx, is, claim)
	}
	if err == nil && !other {
		return true, nil
	}
	if derr := s.T.DeleteComment(ctx, claim); derr != nil {
		err = errors.Join(err, fmt.Errorf("withdraw the claim on #%d: %w", number, derr))
	}
	if err == nil {
		s.logHeld(number, key, name)
	}
	return false, err
}

// otherWorks tells whether the run of another job holds ai/working on ticket is, on which this job posted
// claim. The queue pass replaces ai/queued by ai/working when it finds a claim whose job has not set the label
// yet (queuePass.settle): when that claim can only be this one, the label is this job's.
func (s *Service) otherWorks(ctx context.Context, is forge.Issue, claim int64) (bool, error) {
	if !s.heldByOther(is) {
		return false, nil
	}
	events, err := s.T.LabelEvents(ctx, is.Number)
	if err != nil {
		return false, fmt.Errorf("label events of #%d: %w", is.Number, err)
	}
	mine, comments, err := s.requeuedFor(ctx, is.Number, events, claim)
	if err != nil {
		return false, err
	}
	if !mine {
		return true, nil
	}
	s.hold(is, comments, claim, false)
	s.holds[is.Number].since = labelBeforeWorking(events).ID
	return false, nil
}

// requeuedFor tells whether the queue pass set the ai/working of a ticket, in place of ai/queued, for the run
// that claim claims: no other run has a claim there. It then returns the ticket's comments too.
func (s *Service) requeuedFor(ctx context.Context, number int64, events []forge.LabelEvent, claim int64) (bool, []forge.Comment, error) {
	queued := labelBeforeWorking(events)
	if queued.Label != labelQueued {
		return false, nil, nil
	}
	comments, err := s.T.ListComments(ctx, number)
	if err != nil {
		return false, nil, fmt.Errorf("list comments of #%d: %w", number, err)
	}
	if slices.ContainsFunc(comments, func(c forge.Comment) bool {
		return c.ID != claim && (runningClaim(c, s.Bot) || quotedClaim(c, s.Bot) && !c.CreatedAt.Before(queued.CreatedAt))
	}) {
		return false, nil, nil
	}
	return true, comments, nil
}

// quotedClaim tells a claim that quotes its command first (replyBody), which the sweep does not read: one that
// a lost job left stays, so only a recent one tells that a run is under way.
func quotedClaim(c forge.Comment, bot string) bool {
	if !strings.HasPrefix(c.Body, "> @") {
		return false
	}
	_, c.Body, _ = strings.Cut(c.Body, "\n\n")
	return runningClaim(c, bot)
}

// labelBeforeWorking is the add of an ai/* label that came last before the latest add of ai/working, the zero
// event for none.
func labelBeforeWorking(events []forge.LabelEvent) forge.LabelEvent {
	var working, before forge.LabelEvent
	for _, e := range events {
		if e.Added && e.Label == labelWorking && e.ID > working.ID {
			working = e
		}
	}
	for _, e := range events {
		if e.Added && strings.HasPrefix(e.Label, agentPrefix) && e.ID < working.ID && e.ID > before.ID {
			before = e
		}
	}
	return before
}

// resumeHeld runs again the deferred commands that this job's runs may have held (release), each only while
// the job has its agent's time.
func (s *Service) resumeHeld(ctx context.Context) error {
	tickets := s.heldCommands
	s.heldCommands = nil
	if s.Paused || len(tickets) == 0 {
		return nil
	}
	ctx, closeTexts := s.openTexts(ctx)
	defer closeTexts()
	var errs []error
	for _, n := range tickets {
		if err := s.resumeHeldCommand(ctx, n); err != nil {
			errs = append(errs, fmt.Errorf("resume the deferred command of #%d: %w", n, err))
		}
	}
	return errors.Join(errs...)
}

func (s *Service) resumeHeldCommand(ctx context.Context, number int64) error {
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", number, err)
	}
	if !is.Open || is.HasLabel(labelPaused) || s.heldByOther(is) {
		return nil
	}
	comments, err := s.T.ListComments(ctx, number)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", number, err)
	}
	d, due := s.dueCommand(number, comments)
	if !due {
		return nil
	}
	a, err := s.Agents.Agent(d.agent)
	if err != nil {
		return err
	}
	if left, ok := s.startsInJob(a); !ok {
		return s.sayNotStarted(ctx, number, a, left, "")
	}
	return s.resumeCommand(ctx, number, 0, nil)
}

// queueReleased queues, for RunOpened, the tickets whose state's agent this job's runs may have held.
func (s *Service) queueReleased() {
	for _, n := range slices.Sorted(maps.Keys(s.released)) {
		s.queue(openedPart{ticket: n, part: n})
	}
}
