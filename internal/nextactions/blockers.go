package nextactions

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// Blockers is what WaitsFor and FillBlocked read of the repository: issues, their dependencies, and the parts of
// split tickets.
type Blockers interface {
	forge.Issues
	forge.Parts
}

// OpenBlockers returns the open issues that block an issue, in the order of Blockers.Sort. A blocker of
// this repository that no longer exists does not count. The state of one of another repository comes from the
// list: here, its number is another issue's (#801). One that cannot be read counts as open.
func OpenBlockers(ctx context.Context, t forge.Issues, number int64) (forge.Blockers, error) {
	blockers, err := t.ListBlockedBy(ctx, number)
	if err != nil {
		return nil, fmt.Errorf("list the issues blocking #%d: %w", number, err)
	}
	var open forge.Blockers
	for _, b := range blockers {
		if b.Local() {
			bi, err := t.GetIssue(ctx, b.Number)
			if errors.Is(err, forge.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("get issue %s: %w", b, err)
			}
			b.Open = bi.Open
		}
		if b.Open {
			open = append(open, b)
		}
	}
	return open, nil
}

// StartWaits tells whether `/ai start` would move a ticket in its state, so that open blockers hold
// it back: the ticket is open and its workflow has a `/ai start` move out of the state.
func StartWaits(is forge.Issue, w workflow.Workflow, st workflow.State) bool {
	if !is.Open || is.IsPull {
		return false
	}
	_, ok := w.MoveFor(st, workflow.VerbStart)
	return ok
}

// ErrBlockersUnread is wrapped by the error of WaitsFor when the blockers of a ticket that is not a
// part cannot be read: its start is not held, and the caller logs a warning (A-4 of #490).
var ErrBlockersUnread = errors.New("the blockers of a ticket that is not a part cannot be read")

// WaitsFor returns the open issues that keep `/ai start` from moving a ticket, and the split ticket
// it is a part of, 0 when it is not a part (TD-1 of #490). A ticket that `/ai start` would not move
// (StartWaits) waits for nothing, and its blockers are not read. When the blockers of a part cannot
// be read, the error comes with the parent, and callers refuse the start. When those of a ticket that
// is not a part cannot be read, the error wraps ErrBlockersUnread, and callers let the start go on.
func WaitsFor(ctx context.Context, t Blockers, is forge.Issue, w workflow.Workflow, st workflow.State) (parent int64, open forge.Blockers, err error) {
	if !StartWaits(is, w, st) {
		return 0, nil, nil
	}
	parent, err = t.PartOf(ctx, is.Number)
	switch {
	case errors.Is(err, forge.ErrNotFound):
		parent = 0
	case err != nil:
		return 0, nil, fmt.Errorf("parent of #%d: %w", is.Number, err)
	}
	open, err = OpenBlockers(ctx, t, is.Number)
	switch {
	case err != nil && parent == 0:
		return 0, nil, fmt.Errorf("%w: %w", ErrBlockersUnread, err)
	case err != nil:
		return parent, nil, err
	case len(open) == 0:
		return 0, nil, nil
	}
	return parent, open, nil
}

// ListedBlockers is OpenBlockers where a dependency list the platform does not have (Gitea with
// dependencies disabled) counts as no blocker (A-3 of #744).
func ListedBlockers(ctx context.Context, t forge.Issues, number int64) (forge.Blockers, error) {
	open, err := OpenBlockers(ctx, t, number)
	if errors.Is(err, forge.ErrNotFound) {
		return nil, nil
	}
	return open, err
}

// Blocked is what the block says of the issues that block a ticket before the work starts (TD-3 of
// #744). The zero value is a ticket that none blocks.
type Blocked struct {
	// By are the open issues that block the ticket, in the order of OpenBlockers.
	By forge.Blockers
	// Mutual are those of By, in this repository, that the ticket blocks in return. Only a ticket with no ai/* label has any.
	Mutual []int64
	// Part says that the ticket is a part of a split, which only `/ai start` starts.
	Part bool
}

// FillBlocked sets t.Blocked for ticket number, where blockers change its block (BlockersShow). Both
// builders of a description's block call it, so they write the same. What cannot be read is logged: the
// block is then the one of a ticket that is not blocked, or only lacks the word on a direct cycle.
func FillBlocked(ctx context.Context, f Blockers, t *Ticket, number int64, log *slog.Logger) {
	t.Blocked = Blocked{}
	if !t.Open || !BlockersShow(t.Workflow, t.State) {
		return
	}
	by, err := ListedBlockers(ctx, f, number)
	if err != nil {
		log.Warn("cannot read the blockers for the next-actions block", "issue", number, "error", err)
		return
	}
	if len(by) == 0 {
		return
	}
	_, err = f.PartOf(ctx, number)
	if err != nil && !errors.Is(err, forge.ErrNotFound) {
		log.Warn("cannot read the blockers for the next-actions block", "issue", number, "error", fmt.Errorf("parent of #%d: %w", number, err))
		return
	}
	t.Blocked = Blocked{By: by, Part: err == nil}
	if !t.waitsForBlockers() {
		return
	}
	for _, b := range by.Local() {
		back, err := f.ListBlockedBy(ctx, b)
		if err != nil {
			if !errors.Is(err, forge.ErrNotFound) {
				log.Warn("cannot tell whether two tickets block each other", "issue", number, "blocker", b, "error", err)
			}
			continue
		}
		if back.HasLocal(number) {
			t.Blocked.Mutual = append(t.Blocked.Mutual, b)
		}
	}
}

// Refs writes issue numbers as "#3, #4".
func Refs(numbers []int64) string {
	refs := make([]string, len(numbers))
	for i, n := range numbers {
		refs[i] = fmt.Sprintf("#%d", n)
	}
	return strings.Join(refs, ", ")
}
