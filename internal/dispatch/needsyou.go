package dispatch

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// The label needs/you (#715): the facts its rule asks for, and the places that bring it up to date. The
// rule and the label's one writer are in internal/nextactions.

// turnFacts answers the rule with the checks the engine acts on (TD-3 of #715). Whose turn it is ignores
// HARNESS_PAUSED: the label means the same with the kill switch on. Only what holds a ticket names it
// (Service.KillSwitch).
type turnFacts struct {
	s *Service
	// starts tells whether a job will start an agent that is due (TD-4 of #715).
	starts bool
	// copy opens the working copy of the reconcile; it opens none in the other jobs, where what needs one
	// cannot be read (TD-6 of #715).
	copy *lazyCopy
}

// TurnFacts is the fact reader of the label needs/you. starts tells whether a job will start an agent
// that is due: true during an agents job, in a sync whose event also starts one, and wherever the
// platform starts a job for the engine's label changes (LabelJobs).
func (s *Service) TurnFacts(starts bool) nextactions.Facts { return s.turnFacts(starts, nil) }

// ReconcileFacts is TurnFacts for the last step of the reconcile, the one that confirms a conflict by a
// trial merge, in the working copy of open, which the caller closes. Take it once the other steps have run:
// it uses what they found.
func (s *Service) ReconcileFacts(open OpenCopy) nextactions.Facts {
	return s.turnFacts(s.LabelJobs, open)
}

func (s *Service) turnFacts(starts bool, open OpenCopy) turnFacts {
	reader := *s
	reader.Paused = false
	return turnFacts{s: &reader, starts: starts, copy: &lazyCopy{open: open}}
}

func (f turnFacts) AgentDue(ctx context.Context, is forge.Issue, w workflow.Workflow, st workflow.State) (due, starts bool, err error) {
	events, err := f.s.T.LabelEvents(ctx, is.Number)
	if err != nil {
		return false, false, fmt.Errorf("label events of #%d: %w", is.Number, err)
	}
	comments, err := f.s.T.ListComments(ctx, is.Number)
	if err != nil {
		return false, false, fmt.Errorf("list comments of #%d: %w", is.Number, err)
	}
	d, err := f.s.stateDue(ctx, is, w, st, events, comments)
	return d.fix.due() || d.round > 0, f.starts, err
}

func (f turnFacts) OpenBlockers(ctx context.Context, ticket int64) ([]int64, error) {
	return nextactions.ListedBlockers(ctx, f.s.T, ticket)
}

func (n NextActions) needsYou(t forge.Labels) nextactions.NeedsYou {
	return nextactions.NeedsYou{T: t, Facts: n.Facts, Log: n.log()}
}

// SettleNeedsYou brings the label needs/you of a ticket up to date, and returns the answer it used. An issue
// that is no ticket keeps its labels, and has no answer; one that cannot be read has an unread answer (EC-1 of
// #821). A problem is logged and never fails the caller.
func (n NextActions) SettleNeedsYou(ctx context.Context, t Forge, number int64) *nextactions.Answer {
	is, err := t.GetIssue(ctx, number)
	if err != nil {
		n.log().Warn("cannot read the ticket for the label", "issue", number, "label", nextactions.LabelNeedsYou, "error", err)
		return &nextactions.Answer{Unread: fmt.Errorf("get issue #%d: %w", number, err)}
	}
	w, st, ok := stateOf(n.Catalog, is)
	if !ok {
		return nil
	}
	return n.needsYou(t).Settle(ctx, is, w, st)
}

// refreshWrong brings the label of ticket is up to date when it looks wrong, and with it the block, which
// follows the label. The ticket is read again before the write, since a list may trail the latest changes.
func (n NextActions) refreshWrong(ctx context.Context, t Forge, is forge.Issue) {
	if w, st, ok := stateOf(n.Catalog, is); ok && n.needsYou(t).Wrong(ctx, is, w, st) {
		n.Sync(ctx, t, is.Number)
	}
}

// SettleAllNeedsYou brings the label up to date on the open tickets, and on the closed ones that still
// carry it: the step of the reconcile after every one that can change a ticket. A ticket in review with
// no ai/* label is synced even when its label is right, since what holds it may have changed (FR-10 of #821). It
// returns what holds each ticket it synced, dated as its block says, for AlertHeld.
func (n NextActions) SettleAllNeedsYou(ctx context.Context, t Forge) map[int64]nextactions.Hold {
	n.Answers = map[int64]nextactions.Answer{} // those of this pass only
	for _, f := range []forge.ListFilter{{Open: true}, {Label: nextactions.LabelNeedsYou}} {
		issues, err := t.ListIssues(ctx, f)
		if err != nil {
			n.log().Warn("cannot list the tickets for the label", "open", f.Open, "label", nextactions.LabelNeedsYou, "error", err)
			continue
		}
		for _, is := range issues {
			if w, st, ok := stateOf(n.Catalog, is); ok && nextactions.RestsInReview(is, w, st) {
				n.Sync(ctx, t, is.Number)
				continue
			}
			n.refreshWrong(ctx, t, is)
		}
	}
	held := map[int64]nextactions.Hold{}
	for number, a := range n.Answers {
		if a.Hold != nil {
			held[number] = *a.Hold
		}
	}
	return held
}

// SyncBlockedBy brings the label and the block up to date on the open tickets that the closed issue number
// blocks, in the states where a blocker changes one of them (TD-5 of #744). The block is written even when
// the label is right, since it names the blockers. An open issue changes nothing. A failure is logged, never
// returned, and keeps no other ticket from being updated: the reconcile tries again.
func (n NextActions) SyncBlockedBy(ctx context.Context, t Forge, number int64) {
	closed, err := t.GetIssue(ctx, number)
	if err != nil {
		n.log().Warn("cannot read the issue to refresh the tickets it blocks", "issue", number, "error", err)
		return
	}
	if closed.Open {
		return
	}
	open, err := t.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		n.log().Warn("cannot list the tickets that the closed issue blocks", "issue", number, "error", err)
		return
	}
	for _, is := range open {
		w, st, ok := stateOf(n.Catalog, is)
		if !ok || is.HasLabel(labelIgnore) || !nextactions.BlockersShow(w, st) {
			continue
		}
		blockers, err := t.ListBlockedBy(ctx, is.Number)
		if err != nil {
			if !errors.Is(err, forge.ErrNotFound) { // a platform with no dependency list has no blocked ticket
				n.log().Warn("cannot tell whether the closed issue blocks the ticket", "issue", is.Number, "blocker", number, "error", err)
			}
			continue
		}
		if slices.Contains(blockers, number) {
			n.Sync(ctx, t, is.Number)
		}
	}
}

// changed records that this job changed the state or the ai/* label of a ticket (SettleTickets).
func (s *Service) changed(ticket int64) {
	if s.changedTickets == nil {
		s.changedTickets = map[int64]bool{}
	}
	s.changedTickets[ticket] = true
	delete(s.answers, ticket)
}

// SettleTickets is the last step of an agents job: it brings needs/you up to date on the given ticket (0
// for none) and on each one whose state or ai/* label the job changed. An agent that is still due was not
// started, so it keeps the label off only where the platform starts another job for it. It is no step of
// `harness dispatch --plan`.
func (s *Service) SettleTickets(ctx context.Context, ticket int64) {
	n, ok := s.next()
	if !ok {
		return
	}
	n.Facts = s.TurnFacts(s.LabelJobs)
	if ticket != 0 {
		s.changed(ticket)
	}
	for _, number := range slices.Sorted(maps.Keys(s.changedTickets)) {
		n.settleNumber(ctx, s.T, number)
	}
}

// settleNeedsYou brings the label of a ticket, and the block when the label changes, up to date during
// the job.
func (s *Service) settleNeedsYou(ctx context.Context, ticket int64) {
	if n, ok := s.next(); ok {
		n.settleNumber(ctx, s.T, ticket)
	}
}

// settleNumber is refreshWrong for a ticket not read yet.
func (n NextActions) settleNumber(ctx context.Context, t Forge, number int64) {
	is, err := t.GetIssue(ctx, number)
	if err != nil {
		n.log().Warn("cannot read the ticket for the label", "issue", number, "label", nextactions.LabelNeedsYou, "error", err)
		return
	}
	n.refreshWrong(ctx, t, is)
}

// labelled brings needs/you in line with the ai/* label that ticket is just got, when that label settles
// it alone. An issue that is no ticket keeps its labels.
func (s *Service) labelled(ctx context.Context, is forge.Issue, name string) {
	n, ok := s.next()
	if !ok {
		return
	}
	if _, _, ok := stateOf(n.Catalog, is); !ok {
		return
	}
	is.Labels = append(slices.DeleteFunc(slices.Clone(is.Labels), func(l string) bool { return forge.Scope(l) == forge.Scope(name) }), name)
	n.needsYou(s.T).SettleByLabel(ctx, is)
}
