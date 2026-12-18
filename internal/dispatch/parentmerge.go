package dispatch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// When a part's pull request merges into the parent branch of its ticket, the other parts' branches
// fall behind it. The merge pass below merges the parent branch into each of them, with no agent run:
// a clean merge is pushed as it is, never forced, and a conflict is abandoned and noted on the part,
// once for each tip of the parent branch. A part that owns a parent branch (it was split again) gets
// the merge too, and then its own parts get the merge of its new tip.

// parentMergeMarker is on the comment that notes a parent branch's tip could not be merged into a
// part's branch: one comment for each part, parent branch and tip.
const parentMergeMarker = "<!-- ai-harness:parent-merge #%d %s@%s -->"

// implementerAgent is the agent that works on a ticket's branch.
const implementerAgent = "implementer"

// MergeCopy is the working copy the parent branch is merged in; gitops.Repo implements it.
type MergeCopy interface {
	PrepareBranch(ctx context.Context, branch, base string) (bool, error)
	MergeBase(ctx context.Context, branch, base string) (gitops.MergeResult, error)
	Discard(ctx context.Context) error
	Push(ctx context.Context, branch string) error
}

var _ MergeCopy = gitops.Repo{}

// OpenCopy gets a working copy of the repository for the merge pass, and the function that removes it.
type OpenCopy func(ctx context.Context) (MergeCopy, func(), error)

// errNoCopy is a working copy that could not be opened: the pass stops, as no merge can be made.
var errNoCopy = errors.New("no working copy")

// mergePass is one run of the merge pass. It opens the working copy the first time a part needs a
// merge, and reads the bot's login and the merged pull requests once.
type mergePass struct {
	p     PartsDone
	bot   string
	pulls map[int64][]int64
	copy  MergeCopy
	close func()
}

func (m *mergePass) done() {
	if m.close != nil {
		m.close()
	}
}

func (m *mergePass) workingCopy(ctx context.Context) (MergeCopy, error) {
	if m.copy != nil {
		return m.copy, nil
	}
	if m.p.Copy == nil {
		return nil, fmt.Errorf("%w: none is configured", errNoCopy)
	}
	c, closeCopy, err := m.p.Copy(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errNoCopy, err)
	}
	m.copy, m.close = c, closeCopy
	return c, nil
}

// mergeAfter runs the merge pass for the ticket whose parent branch a part's pull request merged into.
// A pull request that merged elsewhere, or that is no part's, changes nothing.
func (p PartsDone) mergeAfter(ctx context.Context, pr forge.PullRequest, trunk string) error {
	if p.Copy == nil || !pr.Merged || pr.Base == "" || pr.Base == trunk {
		return nil
	}
	n, ok := LinkedIssue(pr)
	if !ok {
		return nil
	}
	ticket, err := p.T.PartOf(ctx, n)
	if errors.Is(err, forge.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("parent of #%d: %w", n, err)
	}
	branch, ok, err := p.recordedBranch(ctx, ticket)
	if err != nil || !ok || branch != pr.Base {
		return err
	}
	return p.MergeParent(ctx, ticket)
}

// MergeParent merges the parent branch of a ticket into the branches of its open parts, and down into
// the parts that were split again. A ticket that is ignored, closed, of a workflow that keeps no parent
// branch, or with none recorded, changes nothing. A part that fails is logged and the others are still
// merged; the errors are returned together.
func (p PartsDone) MergeParent(ctx context.Context, ticket int64) error {
	is, err := p.T.GetIssue(ctx, ticket)
	if errors.Is(err, forge.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", ticket, err)
	}
	w, _, ok := stateOf(p.Catalog, is)
	if !is.Open || is.IsPull || is.HasLabel(labelIgnore) || !ok || !w.KeepsParentBranch() {
		return nil
	}
	if ignored, err := p.ignoredAbove(ctx, is.Number); err != nil || ignored {
		return err
	}
	pass := &mergePass{p: p}
	defer pass.done()
	if pass.bot, err = p.T.Login(ctx); err != nil {
		return fmt.Errorf("login of the harness account: %w", err)
	}
	branch, ok, err := pass.ownBranch(ctx, is.Number, w)
	if err != nil || !ok {
		return err
	}
	return pass.tree(ctx, is, branch)
}

// ignoredAbove reports whether a ticket above the given one, up to the top of its tree, is marked
// harness/ignore: nothing in an ignored ticket's tree is merged into, whichever merge starts the pass.
func (p PartsDone) ignoredAbove(ctx context.Context, ticket int64) (bool, error) {
	seen := map[int64]bool{ticket: true}
	for n := ticket; ; {
		parent, err := p.T.PartOf(ctx, n)
		if errors.Is(err, forge.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("parent of #%d: %w", n, err)
		}
		if seen[parent] {
			return false, nil
		}
		seen[parent] = true
		is, err := p.T.GetIssue(ctx, parent)
		if err != nil {
			return false, fmt.Errorf("get issue #%d: %w", parent, err)
		}
		if is.HasLabel(labelIgnore) {
			p.log().Info("parent branch not merged into the parts: a ticket above is ignored", "issue", ticket, "ignored", parent)
			return true, nil
		}
		n = parent
	}
}

// ownBranch is the parent branch recorded for a ticket of a workflow that keeps one.
func (m *mergePass) ownBranch(ctx context.Context, number int64, w workflow.Workflow) (string, bool, error) {
	return ownParentBranch(ctx, m.p.T, m.bot, number, w)
}

// mergedPulls returns the merged pull requests of each ticket, read once for the pass.
func (m *mergePass) mergedPulls(ctx context.Context) (map[int64][]int64, error) {
	if m.pulls != nil {
		return m.pulls, nil
	}
	pulls, err := m.p.mergedPulls(ctx)
	if err != nil {
		return nil, err
	}
	m.pulls = pulls
	return pulls, nil
}

// tree merges the parent branch of ticket into the branch of each of its parts, then recurses into
// the parts that own a parent branch.
func (m *mergePass) tree(ctx context.Context, ticket forge.Issue, parent string) error {
	log := m.p.log().With("issue", ticket.Number, "parent", parent)
	tip, err := m.p.T.BranchHead(ctx, parent)
	if errors.Is(err, forge.ErrNotFound) {
		log.Warn("parent branch missing: no part is merged into")
		return nil
	}
	if err != nil {
		log.Error("parts not merged into", "branch", parent, "error", err)
		return fmt.Errorf("read the branch %s: %w", parent, err)
	}
	parts, err := m.p.T.ListParts(ctx, ticket.Number)
	if err != nil {
		log.Error("parts not merged into", "branch", parent, "error", err)
		return fmt.Errorf("parts of #%d: %w", ticket.Number, err)
	}
	pulls, err := m.mergedPulls(ctx)
	if err != nil {
		log.Error("parts not merged into", "branch", parent, "error", err)
		return err
	}
	var errs []error
	for _, part := range parts {
		if !part.Open || part.IsPull || part.HasLabel(labelIgnore) {
			continue
		}
		if len(pulls[part.Number]) > 0 {
			log.Info("part not merged into: its pull request is merged", "part", part.Number,
				"branch", BranchName(part.Number, part.Title))
			continue
		}
		err := m.part(ctx, ticket, part, parent, tip)
		if errors.Is(err, errNoCopy) {
			return errors.Join(append(errs, err)...)
		}
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// target is one part's branch the parent branch is merged into.
type target struct {
	ticket int64
	part   forge.Issue
	w      workflow.Workflow
	st     workflow.State
	known  bool // the part's workflow and state are known
	branch string
	parent string
	tip    string
}

func (t target) log(p PartsDone) *slog.Logger {
	return p.log().With("issue", t.ticket, "part", t.part.Number, "branch", t.branch, "parent", t.parent, "tip", t.tip)
}

// part merges the parent branch into one part's branch and, when the part owns a parent branch that
// now holds the tip, runs the pass for its parts.
func (m *mergePass) part(ctx context.Context, ticket, part forge.Issue, parent, tip string) error {
	t := target{ticket: ticket.Number, part: part, parent: parent, tip: tip, branch: BranchName(part.Number, part.Title)}
	t.w, t.st, t.known = stateOf(m.p.Catalog, part)
	own, owns, err := m.ownBranch(ctx, part.Number, t.w)
	if err != nil {
		t.log(m.p).Error("part not merged into", "error", err)
		return err
	}
	if owns {
		t.branch = own
	}
	log := t.log(m.p)
	if part.HasLabel(labelWorking) {
		log.Info("part not merged into: an agent is working on it")
		return nil
	}
	if _, err := m.p.T.BranchHead(ctx, t.branch); errors.Is(err, forge.ErrNotFound) {
		log.Info("part not merged into: it has no branch")
		return nil
	} else if err != nil {
		log.Error("part not merged into", "error", err)
		return fmt.Errorf("read the branch %s: %w", t.branch, err)
	}
	merged, err := m.merge(ctx, t)
	if err != nil {
		log.Error("part not merged into", "error", err)
		return fmt.Errorf("merge %s into %s of #%d: %w", parent, t.branch, part.Number, err)
	}
	if !merged || !owns {
		return nil
	}
	return m.tree(ctx, part, own)
}

// merge merges the parent branch into a part's branch in the working copy and pushes a clean merge.
// It reports whether the branch holds the parent branch afterwards: merged now, or already.
func (m *mergePass) merge(ctx context.Context, t target) (bool, error) {
	log := t.log(m.p)
	branch, parent := t.branch, t.parent
	c, err := m.workingCopy(ctx)
	if err != nil {
		return false, err
	}
	existed, err := c.PrepareBranch(ctx, branch, parent)
	if err != nil {
		return false, fmt.Errorf("fetch %s and %s: %w", branch, parent, err)
	}
	if !existed {
		// PrepareBranch reports any failed fetch of the branch as a missing branch. The pass has just
		// seen it on the remote, so only the platform saying it is gone now counts as a deletion.
		_, err := m.p.T.BranchHead(ctx, branch)
		switch {
		case errors.Is(err, forge.ErrNotFound):
			log.Info("part not merged into: its branch was deleted")
			return false, nil
		case err != nil:
			return false, fmt.Errorf("fetch %s failed; read the branch: %w", branch, err)
		}
		return false, fmt.Errorf("fetch %s: the branch is on the remote but could not be fetched", branch)
	}
	res, err := c.MergeBase(ctx, branch, parent)
	if err != nil {
		return false, err
	}
	switch {
	case len(res.Conflicts) > 0:
		if err := c.Discard(ctx); err != nil {
			return false, fmt.Errorf("abandon the merge: %w", err)
		}
		log.Warn("the parent branch conflicts with the part's branch; it is not merged", "files", len(res.Conflicts))
		why := fmt.Sprintf("merging it into `%s` conflicts in %s", branch, quoteAll(res.Conflicts))
		return false, m.note(ctx, t, why)
	case !res.Merged:
		return true, nil
	}
	err = c.Push(ctx, branch)
	switch {
	case errors.Is(err, gitops.ErrBranchMoved):
		log.Info("merge not pushed: the part's branch moved meanwhile", "error", err)
		return false, nil
	case errors.Is(err, gitops.ErrPushRefused):
		log.Warn("merge not pushed: the platform refused it", "error", err)
		why := fmt.Sprintf("the merge into `%s` is clean, but the platform refused its push: %s", branch, clip(oneLine(err.Error()), 600))
		return false, m.note(ctx, t, why)
	case err != nil:
		return false, fmt.Errorf("push %s: %w", branch, err)
	}
	log.Info("parent branch merged into the part's branch")
	return true, nil
}

// note tells a part, once for each tip of its parent branch, that the tip could not be merged into
// its branch, and how to merge it.
func (m *mergePass) note(ctx context.Context, t target, why string) error {
	marker := fmt.Sprintf(parentMergeMarker, t.part.Number, t.parent, t.tip)
	var b strings.Builder
	fmt.Fprintf(&b, "**ai-harness**: the parent branch `%s` moved, and %s. The branch was left as it is.\n\n", t.parent, why)
	fmt.Fprintf(&b, "Merge it by hand: `git fetch origin`, `git checkout %s`, `git merge origin/%s`, resolve any conflict, commit and push.", t.branch, t.parent)
	if t.known {
		if cmd := resolveCommand(t.w, t.st, t.part); cmd != "" {
			b.WriteString(" Or " + cmd)
		}
	}
	if err := m.noteOnce(ctx, t.part.Number, marker, b.String()); err != nil {
		return err
	}
	t.log(m.p).Info("part told the parent branch is not merged")
	return nil
}

// noteOnce posts the comment unless one of the bot's comments carries the marker. Two jobs may post
// it at once: each checks after posting, and the later comment is deleted.
func (m *mergePass) noteOnce(ctx context.Context, number int64, marker, text string) error {
	first := func() (int64, bool, error) {
		comments, err := m.p.T.ListComments(ctx, number)
		if err != nil {
			return 0, false, fmt.Errorf("list comments of #%d: %w", number, err)
		}
		for _, c := range comments {
			if c.Author == m.bot && strings.Contains(c.Body, marker) {
				return c.ID, true, nil
			}
		}
		return 0, false, nil
	}
	if _, found, err := first(); err != nil || found {
		return err
	}
	mine, err := m.p.T.Comment(ctx, number, text+"\n\n"+marker)
	if err != nil {
		return fmt.Errorf("comment on #%d: %w", number, err)
	}
	id, _, err := first()
	if err != nil {
		return err
	}
	if id != mine.ID {
		if err := m.p.T.DeleteComment(ctx, mine.ID); err != nil {
			return fmt.Errorf("delete the second comment on #%d: %w", number, err)
		}
	}
	return nil
}

// resolveCommand is the command that has the implementer merge the parent branch into the part's
// branch and resolve the conflicts, in the part's state and with its labels, or "" when none does.
func resolveCommand(w workflow.Workflow, st workflow.State, part forge.Issue) string {
	const merges = " the implementer merges the parent branch and resolves the conflicts."
	var cmd string
	switch {
	case implements(st):
		if part.HasLabel(labelNeedsInput) {
			return "answer the implementer's question in a plain comment: on its next run" + merges
		}
		if part.HasLabel(labelPaused) {
			return "comment `/ai resume`:" + merges
		}
		return "comment `/ai retry`:" + merges
	case reviewsWork(w, st):
		cmd = "`/ai fix <what to change>`: the part goes back to its implementer, and"
	case startsWork(w, st):
		cmd = "`/ai start`: the part moves to its implementer, and"
	default:
		return ""
	}
	if part.HasLabel(labelPaused) {
		return "comment `/ai resume`, then " + cmd + merges
	}
	return "comment " + cmd + merges
}

// implements reports whether the implementer works in the state, on the part's branch.
func implements(st workflow.State) bool {
	return st.OnEnter != nil && st.OnEnter.Agent == implementerAgent
}

// reviewsWork reports whether the state's agent reviews the work and `/ai fix` sends it back to the
// implementer.
func reviewsWork(w workflow.Workflow, st workflow.State) bool {
	back, ok := w.ReworkTarget(st)
	return st.OnEnter != nil && ok && implements(back)
}

// startsWork reports whether `/ai start` moves a ticket from the state to the implementer.
func startsWork(w workflow.Workflow, st workflow.State) bool {
	m, ok := w.MoveFor(st, workflow.VerbStart)
	return ok && implements(m.To)
}
