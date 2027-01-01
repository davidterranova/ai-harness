package nextactions

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// LabelNeedsYou is on the tickets whose next step is a person's (#715). It is in no exclusive scope, so
// it stays beside the ai/* and status/* labels.
const LabelNeedsYou = "needs/you"

// NeedsYouSpec is LabelNeedsYou as the harness creates it (TD-9 of #715).
var NeedsYouSpec = forge.LabelSpec{Name: LabelNeedsYou, Color: "#d4237f", Description: "The next step is a person's: see Expected next step in the ticket"}

// ignoreLabel keeps an issue out of the harness (boardsync.IgnoreLabel; boardsync imports this package).
const ignoreLabel = "harness/ignore"

// NeedsYou keeps LabelNeedsYou in step with the rule on who has to act; nothing else writes the label
// (TD-5 of #715). A failure is logged and never returned: the next sync or reconcile tries again.
type NeedsYou struct {
	T forge.Labels
	// Facts is nil without the agents' config: a ticket whose answer needs a fact keeps its label.
	Facts Facts
	Log   *slog.Logger
}

// Settle brings the label of ticket is, just read, in line with the rule. It writes only a difference. It
// returns the answer it used, which the block is built from, or nil for an issue the harness leaves alone.
func (n NeedsYou) Settle(ctx context.Context, is forge.Issue, w workflow.Workflow, st workflow.State) *Answer {
	a, ok := n.decide(ctx, is, w, st)
	if ok {
		n.write(ctx, is, a.Turn, a.Reason)
	}
	return a
}

// Wrong tells whether Settle would write the label of ticket is.
func (n NeedsYou) Wrong(ctx context.Context, is forge.Issue, w workflow.Workflow, st workflow.State) bool {
	a, ok := n.decide(ctx, is, w, st)
	return ok && is.HasLabel(LabelNeedsYou) != (a.Turn == TurnPerson)
}

// SettleByLabel is Settle for ticket is just after it got an ai/* label, which must be in is.Labels: it
// writes only when that label settles whose turn it is, and reads no other fact.
func (n NeedsYou) SettleByLabel(ctx context.Context, is forge.Issue) {
	if turn, label := labelTurn(is.Labels); is.Open && turn != TurnUnknown && !untouched(is) {
		n.write(ctx, is, turn, "the ticket has "+label)
	}
}

// untouched tells whether the harness leaves the label of an issue alone.
func untouched(is forge.Issue) bool { return is.IsPull || is.HasLabel(ignoreLabel) }

// decide is the answer of the rule; ok is false when the label must stay as it is.
func (n NeedsYou) decide(ctx context.Context, is forge.Issue, w workflow.Workflow, st workflow.State) (a *Answer, ok bool) {
	if untouched(is) {
		return nil, false
	}
	got, err := whoseTurn(ctx, is, w, st, n.Facts)
	if err != nil {
		n.Log.Warn("cannot tell whether the ticket needs a person: the label stays as it is", "issue", is.Number, "label", LabelNeedsYou, "error", err)
		return &got, false
	}
	if got.Unread != nil {
		n.Log.Warn("cannot tell what holds the ticket: its next step names nothing", "issue", is.Number, "error", got.Unread)
	}
	return &got, got.Turn != TurnUnknown
}

// write adds or removes the label when is.Labels differ from the turn.
func (n NeedsYou) write(ctx context.Context, is forge.Issue, turn Turn, reason string) {
	want := turn == TurnPerson
	if is.HasLabel(LabelNeedsYou) == want {
		return
	}
	change, set := "removed", n.remove
	if want {
		change, set = "added", n.add
	}
	if err := set(ctx, is.Number); err != nil {
		n.Log.Warn("cannot update the label", "issue", is.Number, "label", LabelNeedsYou, "error", err)
		return
	}
	n.Log.Info("label updated", "issue", is.Number, "label", LabelNeedsYou, "change", change, "reason", reason)
}

func (n NeedsYou) add(ctx context.Context, number int64) error {
	err := n.T.AddIssueLabels(ctx, number, []string{LabelNeedsYou})
	if !errors.Is(err, forge.ErrNotFound) {
		return err
	}
	if _, err := n.T.EnsureLabel(ctx, NeedsYouSpec); err != nil {
		return fmt.Errorf("create the label: %w", err)
	}
	return n.T.AddIssueLabels(ctx, number, []string{LabelNeedsYou})
}

// remove takes the label off; another job may have done so already.
func (n NeedsYou) remove(ctx context.Context, number int64) error {
	if err := n.T.RemoveIssueLabel(ctx, number, LabelNeedsYou); err != nil && !errors.Is(err, forge.ErrNotFound) {
		return err
	}
	return nil
}
