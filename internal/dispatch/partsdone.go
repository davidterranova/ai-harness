package dispatch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

const (
	// partsDoneMarker tells that the parts-done comment of a ticket is posted; with it the check
	// can run any number of times and the ticket still gets one comment.
	partsDoneMarker = "<!-- ai-harness:parts-done #%d -->"
	// partsDoneFixMarker is the same for a fix round: one comment for each fix part. It does not
	// contain partsDoneMarker, so the first round's comment is told apart from it.
	partsDoneFixMarker = "<!-- ai-harness:parts-done #%d fix=%d -->"
	// partsBlockedMarker is the same for the comment that says an open issue blocks the close.
	partsBlockedMarker = "<!-- ai-harness:parts-blocked #%d -->"
	// partBlockedMarker is the same for the comment on a merged part that open issues keep from
	// closing (FR-9).
	partBlockedMarker = "<!-- ai-harness:part-blocked #%d -->"
	// labelIgnore keeps an issue out of the harness (boardsync.IgnoreLabel; not imported to keep
	// the packages apart).
	labelIgnore = "harness/ignore"
)

// PartsDone closes a split ticket when its last part is closed. Every method is safe to run again
// and again: a ticket gets one comment and one close.
type PartsDone struct {
	T       Forge
	Catalog workflow.Catalog
	// Next, when set, brings the description block of a closed ticket up to date.
	Next *NextActions
	// Cost, when set, refreshes the cost section of a split ticket that closed, then of its parents
	// (Service.RefreshCost). It logs its own failures.
	Cost func(ctx context.Context, number int64)
	// Copy, when set, gets the working copy the parent branch of a split ticket is merged in, the
	// first time a part needs that merge. Without it, a merged part is only closed.
	Copy OpenCopy
	// Handoff, when set, hands a part whose merge conflicts over to an agents job, after its note
	// (Service.HandOffConflict, TD-1 of #569). It logs its own failures.
	Handoff func(ctx context.Context, part int64)
	// Log may be nil.
	Log *slog.Logger
}

func (p PartsDone) log() *slog.Logger {
	if p.Log == nil {
		return slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return p.Log
}

// AfterClose checks the parent of a part that was closed: when the issue is closed and is a part of
// a ticket (forge.Parts), that ticket is closed too if every part is done. Any other issue, and a
// parent that does not exist, change nothing. A parent that closes is a part in turn, and its own
// parent is checked next.
func (p PartsDone) AfterClose(ctx context.Context, number int64) error {
	is, err := p.T.GetIssue(ctx, number)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", number, err)
	}
	if is.Open {
		return nil
	}
	parent, err := p.T.PartOf(ctx, number)
	if errors.Is(err, forge.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("parent of #%d: %w", number, err)
	}
	pis, err := p.T.GetIssue(ctx, parent)
	if errors.Is(err, forge.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get parent #%d of #%d: %w", parent, number, err)
	}
	return p.check(ctx, pis)
}

// CheckOpen checks every open ticket, so a close that a run missed or did not finish is done by the
// next reconcile. A ticket that fails is logged and the others are still checked; the errors are
// returned together.
func (p PartsDone) CheckOpen(ctx context.Context) error {
	open, err := p.T.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		return fmt.Errorf("list open issues: %w", err)
	}
	var errs []error
	for _, is := range open {
		if err := p.check(ctx, is); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// splitTicket is the workflow and the state of a ticket that waits for its parts: open, in the split
// state of its workflow, or (after a run that stopped half way) already moved to the closed state
// and still open. Anything else is not for this check.
func (p PartsDone) splitTicket(is forge.Issue) (workflow.Workflow, workflow.State, bool) {
	if !is.Open || is.IsPull || is.HasLabel(labelIgnore) {
		return workflow.Workflow{}, workflow.State{}, false
	}
	w, st, ok := stateOf(p.Catalog, is)
	if !ok || w.SplitState == "" || (st.ID != w.SplitState && st.ID != w.ClosedState) {
		return workflow.Workflow{}, workflow.State{}, false
	}
	if _, ok := w.PartsDoneState(); st.ID == w.SplitState && !ok {
		return workflow.Workflow{}, workflow.State{}, false
	}
	return w, st, true
}

// check closes a ticket whose parts are all closed: it comments, moves it to the closed state and
// closes it, in that order, each step only when it is not done yet.
func (p PartsDone) check(ctx context.Context, is forge.Issue) error {
	w, st, ok := p.splitTicket(is)
	if !ok {
		return nil
	}
	parts, err := p.T.ListParts(ctx, is.Number)
	if err != nil {
		return fmt.Errorf("parts of #%d: %w", is.Number, err)
	}
	if len(parts) == 0 {
		return nil
	}
	for _, part := range parts {
		if part.Open { // a part that is split again is open until it closes
			return nil
		}
	}
	if err := p.finish(ctx, is, w, st, parts); err != nil {
		p.log().Error("split ticket not closed", "issue", is.Number, "error", err)
		return err
	}
	return nil
}

func (p PartsDone) finish(ctx context.Context, is forge.Issue, w workflow.Workflow, st workflow.State, parts []forge.Issue) error {
	n := is.Number
	if w.KeepsParentBranch() && st.ID == w.SplitState {
		if handled, err := p.finishParent(ctx, is, w, parts); err != nil || handled {
			return err
		}
		// Nothing was merged into the parent branch: there is nothing to review, so the ticket closes.
	}
	open, err := nextactions.OpenBlockers(ctx, p.T, n)
	if err != nil {
		return err
	}
	if len(open) > 0 {
		p.log().Warn("split ticket not closed: open issues block it", "issue", n, "blockers", open)
		return p.say(ctx, n, partsBlockedMarker, func() (string, error) { return blockedComment(n, open), nil })
	}
	lead := "every part of this ticket is done, so it is closed."
	if err := p.say(ctx, n, partsDoneMarker, func() (string, error) { return p.report(ctx, lead, parts) }); err != nil {
		return err
	}
	if st.ID != w.ClosedState {
		done, _ := w.StateByID(w.ClosedState)
		if err := p.setStatus(ctx, n, done.Label); err != nil {
			return fmt.Errorf("move #%d to %s: %w", n, done.Column, err)
		}
	}
	if err := p.closeMoved(ctx, n); errors.Is(err, forge.ErrBlocked) {
		p.log().Warn("split ticket not closed: the tracker refused", "issue", n, "error", err)
		return nil
	} else if err != nil {
		return fmt.Errorf("close #%d: %w", n, err)
	}
	p.log().Info("split ticket closed", "issue", n, "parts", len(parts))
	if p.Cost != nil {
		p.Cost(ctx, n)
	}
	// A closed ticket may be a part of another one.
	parent, err := p.T.PartOf(ctx, n)
	if errors.Is(err, forge.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("parent of #%d: %w", n, err)
	}
	pis, err := p.T.GetIssue(ctx, parent)
	if errors.Is(err, forge.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get parent #%d of #%d: %w", parent, n, err)
	}
	return p.check(ctx, pis)
}

// closeMoved closes a ticket that was moved to its closed state, then brings its label needs/you and its
// block up to date: also when the close failed, since the move stands.
func (p PartsDone) closeMoved(ctx context.Context, number int64) error {
	err := p.T.CloseIssue(ctx, number)
	if p.Next != nil {
		p.Next.Sync(ctx, p.T, number)
	}
	return err
}

// say posts the comment that body builds, unless one with the marker is already on the ticket.
func (p PartsDone) say(ctx context.Context, number int64, markerFormat string, body func() (string, error)) error {
	return p.sayMarked(ctx, number, fmt.Sprintf(markerFormat, number), body)
}

// sayMarked is say with the marker already built. Two jobs may post the comment at once: after posting,
// a job reads the thread again and deletes its comment when an older one has the marker.
func (p PartsDone) sayMarked(ctx context.Context, number int64, marker string, body func() (string, error)) error {
	marked := func(c forge.Comment) bool { return strings.Contains(c.Body, marker) }
	comments, err := p.T.ListComments(ctx, number)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", number, err)
	}
	if slices.ContainsFunc(comments, marked) {
		return nil
	}
	text, err := body()
	if err != nil {
		return err
	}
	mine, err := p.T.Comment(ctx, number, text+"\n\n"+marker)
	if err != nil {
		return fmt.Errorf("comment on #%d: %w", number, err)
	}
	if comments, err = p.T.ListComments(ctx, number); err != nil {
		return fmt.Errorf("list comments of #%d: %w", number, err)
	}
	if slices.ContainsFunc(comments, func(c forge.Comment) bool { return c.ID < mine.ID && marked(c) }) {
		if err := p.T.DeleteComment(ctx, mine.ID); err != nil {
			return fmt.Errorf("delete the second comment on #%d: %w", number, err)
		}
	}
	return nil
}

// setStatus moves a ticket to the state with the given status label; status labels are exclusive.
func (p PartsDone) setStatus(ctx context.Context, number int64, label string) error {
	return p.T.AddIssueLabels(ctx, number, []string{label})
}

func blockedComment(number int64, open []int64) string {
	return fmt.Sprintf("**ai-harness**: every part of #%d is done, but it is not closed: the open issues blocking it are %s. Close them or remove the dependency; the ticket closes on the next check.",
		number, nextactions.Refs(open))
}

// report is the comment that says how each part ended: its merged pull requests, the parts it was
// split into, or that it was closed without a merged pull request. lead is its first paragraph.
func (p PartsDone) report(ctx context.Context, lead string, parts []forge.Issue) (string, error) {
	pulls, err := p.mergedPulls(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "**ai-harness**: %s\n\n", lead)
	for _, part := range parts {
		children, err := p.T.ListParts(ctx, part.Number)
		if err != nil {
			return "", fmt.Errorf("parts of #%d: %w", part.Number, err)
		}
		fmt.Fprintf(&b, "- #%d %s: %s\n", part.Number, part.Title, outcome(children, pulls[part.Number]))
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

// mergedPulls returns the numbers of the merged pull requests of each ticket, by ticket number.
func (p PartsDone) mergedPulls(ctx context.Context) (map[int64][]int64, error) {
	merged, err := p.T.ListMergedPullRequests(ctx)
	if err != nil {
		return nil, fmt.Errorf("list merged pull requests: %w", err)
	}
	pulls := map[int64][]int64{}
	for _, pr := range merged {
		if n, ok := LinkedIssue(pr); ok {
			pulls[n] = append(pulls[n], pr.Number)
		}
	}
	return pulls, nil
}

// outcome says how a closed part ended.
func outcome(children []forge.Issue, pulls []int64) string {
	switch {
	case len(children) > 0:
		refs := make([]string, len(children))
		for i, c := range children {
			refs[i] = fmt.Sprintf("#%d", c.Number)
		}
		return "split into " + strings.Join(refs, ", ")
	case len(pulls) > 0:
		slices.Sort(pulls)
		refs := make([]string, len(pulls))
		for i, n := range pulls {
			refs[i] = fmt.Sprintf("#%d", n)
		}
		return "merged " + strings.Join(refs, ", ")
	}
	return "closed without a merged pull request"
}
