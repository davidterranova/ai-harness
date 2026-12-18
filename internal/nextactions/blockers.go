package nextactions

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// Blockers is what WaitsFor reads of the repository: issues, their dependencies, and the parts of
// split tickets.
type Blockers interface {
	forge.Issues
	forge.Parts
}

// OpenBlockers returns the open issues that block an issue, in number order. A blocker that no
// longer exists does not count.
func OpenBlockers(ctx context.Context, t forge.Issues, number int64) ([]int64, error) {
	blockers, err := t.ListBlockedBy(ctx, number)
	if err != nil {
		return nil, fmt.Errorf("list the issues blocking #%d: %w", number, err)
	}
	var open []int64
	for _, b := range blockers {
		bi, err := t.GetIssue(ctx, b)
		if errors.Is(err, forge.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("get issue #%d: %w", b, err)
		}
		if bi.Open {
			open = append(open, b)
		}
	}
	slices.Sort(open)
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

// WaitsFor returns the open issues that keep `/ai start` from moving a part of a split ticket, and the
// ticket it is a part of. An issue that is no part, or that `/ai start` would not move (StartWaits),
// waits for nothing, and its blockers are not read: a failure to read them never holds it back. When
// the blockers of a part cannot be read, the error comes with the parent.
func WaitsFor(ctx context.Context, t Blockers, is forge.Issue, w workflow.Workflow, st workflow.State) (parent int64, open []int64, err error) {
	if !StartWaits(is, w, st) {
		return 0, nil, nil
	}
	parent, err = t.PartOf(ctx, is.Number)
	switch {
	case errors.Is(err, forge.ErrNotFound):
		return 0, nil, nil
	case err != nil:
		return 0, nil, fmt.Errorf("parent of #%d: %w", is.Number, err)
	}
	open, err = OpenBlockers(ctx, t, is.Number)
	if err != nil {
		return parent, nil, err
	}
	if len(open) == 0 {
		return 0, nil, nil
	}
	return parent, open, nil
}

// Refs writes issue numbers as "#3, #4".
func Refs(numbers []int64) string {
	refs := make([]string, len(numbers))
	for i, n := range numbers {
		refs[i] = fmt.Sprintf("#%d", n)
	}
	return strings.Join(refs, ", ")
}
