package dispatch

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// When a part's pull request merges into the parent branch of its ticket, the other parts' branches
// fall behind it. The merge pass below merges the parent branch into each of them, with no agent run:
// a clean merge is pushed as it is, never forced, and a conflict is abandoned and noted on the part,
// once for each tip of the parent branch. A part that owns a parent branch (it was split again) gets
// the merge too, and then its own parts get the merge of its new tip. Before any git work, the pass asks
// the platform whether a part's branch holds the tip already, so the reconcile (CatchUp) can run it
// for every ticket at the cost of one comparison per part when none is behind.

// parentMergeMarker is on the comment that notes a parent branch's tip could not be merged into a
// part's branch: one comment for each part, parent branch and tip.
const parentMergeMarker = "<!-- ai-harness:parent-merge #%d %s@%s -->"

// parentConflictsIn is in the note of a conflict, and not in the one of a push the platform refused.
const parentConflictsIn = "conflicts in"

// parentNote is what the bot's note on a part says of the merge of a tip of its parent branch.
type parentNote int

const (
	noParentNote       parentNote = iota
	parentConflictNote            // the merge conflicts
	parentRefusedNote             // the merge is clean, but the platform refused its push
)

// readParentNote reads the note of the part for that tip among its comments.
func readParentNote(comments []forge.Comment, bot string, part int64, parent, tip string) parentNote {
	marker := fmt.Sprintf(parentMergeMarker, part, parent, tip)
	for _, c := range comments {
		if c.Author != bot || !strings.Contains(c.Body, marker) {
			continue
		}
		if strings.Contains(c.Body, " "+parentConflictsIn+" ") {
			return parentConflictNote
		}
		return parentRefusedNote
	}
	return noParentNote
}

// implementerAgent is the agent that works on a ticket's branch.
const implementerAgent = nextactions.Implementer

// MergeCopy is the working copy the parent branch is merged in; gitops.Repo implements it.
type MergeCopy interface {
	PrepareBranch(ctx context.Context, branch, base string) (bool, error)
	MergeBase(ctx context.Context, branch, base string) (gitops.MergeResult, error)
	Discard(ctx context.Context) error
	Push(ctx context.Context, branch string) error
	// HeadCommit is the full hash of the checked-out HEAD: after a push, the part's new head.
	HeadCommit(ctx context.Context) (string, error)
	// OnlyMergesBase tells whether the branch's commits after from, up to head, only merge the base
	// without a conflict (#658), or are among own, commits the engine made itself (#694). It changes
	// neither the branch nor the working tree.
	OnlyMergesBase(ctx context.Context, branch, base, from, head string, own ...string) (bool, error)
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
	n     passCounts
	// seen is the tip of its parent branch each ticket's parts were last gone through for: the
	// reconcile reaches a part split again both through its parent's parts and as an open ticket,
	// and goes through its parts once for each tip.
	seen map[int64]string
}

// passCounts counts the parts of a pass: compared with their parent branch, merged into, left with a
// conflict, and skipped (left out, or failed).
type passCounts struct {
	checked, merged, conflicting, skipped int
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
	pass := &mergePass{p: p}
	defer pass.done()
	if pass.bot, err = p.T.Login(ctx); err != nil {
		return fmt.Errorf("login of the harness account: %w", err)
	}
	_, err = pass.ticket(ctx, is, w)
	return err
}

// CatchUp runs the merge pass for every open ticket of a workflow that keeps a parent branch, so a part
// left behind its parent branch catches up, whatever moved that branch: a lost merge event, a part
// skipped while an agent worked on it, a refused push, a person's push. A part whose branch holds the
// tip already costs one comparison through the platform: when none is behind, no working copy is
// made. A ticket that fails is logged and the others are still merged; the errors are returned
// together.
func (p PartsDone) CatchUp(ctx context.Context) error {
	open, err := p.T.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		return fmt.Errorf("list open issues: %w", err)
	}
	// A part is numbered after its ticket: in this order, a part split again is usually reached through
	// its parent first, and its own parts are gone through once.
	slices.SortFunc(open, func(a, b forge.Issue) int { return cmp.Compare(a.Number, b.Number) })
	pass := &mergePass{p: p}
	defer pass.done()
	if pass.bot, err = p.T.Login(ctx); err != nil {
		return fmt.Errorf("login of the harness account: %w", err)
	}
	var errs []error
	tickets := 0
	for _, is := range open {
		w, _, ok := stateOf(p.Catalog, is)
		if is.IsPull || is.HasLabel(labelIgnore) || !ok || !w.KeepsParentBranch() {
			continue
		}
		has, err := pass.ticket(ctx, is, w)
		if has {
			tickets++
		}
		if err == nil {
			continue
		}
		p.log().Error("parts not caught up with the parent branch", "issue", is.Number, "error", err)
		errs = append(errs, fmt.Errorf("catch up the parts of #%d: %w", is.Number, err))
		if errors.Is(err, errNoCopy) {
			break // no merge can be made: the next reconcile tries again
		}
	}
	p.log().Info("parts caught up with their parent branch", "tickets", tickets, "checked", pass.n.checked,
		"merged", pass.n.merged, "conflicting", pass.n.conflicting, "skipped", pass.n.skipped, "failed_tickets", len(errs))
	return errors.Join(errs...)
}

// ticket merges the parent branch recorded for a ticket into its parts, unless a ticket above it is
// ignored. It reports whether the ticket has a parent branch recorded.
func (m *mergePass) ticket(ctx context.Context, is forge.Issue, w workflow.Workflow) (bool, error) {
	branch, ok, err := m.ownBranch(ctx, is.Number, w)
	if err != nil || !ok {
		return false, err
	}
	if ignored, err := m.p.ignoredAbove(ctx, is.Number); err != nil || ignored {
		return true, err
	}
	return true, m.tree(ctx, is, branch)
}

// ignoredAbove reports whether a ticket above the given one, up to the top of its tree, is marked
// harness/ignore: nothing in an ignored ticket's tree is merged into, whichever merge starts the pass.
func (p PartsDone) ignoredAbove(ctx context.Context, ticket int64) (bool, error) {
	above, err := p.ignoredTicket(ctx, ticket)
	if above != 0 {
		p.log().Info("nothing is merged in the ticket's tree: a ticket above is ignored", "issue", ticket, "ignored", above)
	}
	return above != 0, err
}

// ignoredTicket is the ticket that ignoredAbove finds, 0 for none.
func (p PartsDone) ignoredTicket(ctx context.Context, ticket int64) (int64, error) {
	seen := map[int64]bool{ticket: true}
	for n := ticket; ; {
		parent, err := p.T.PartOf(ctx, n)
		if errors.Is(err, forge.ErrNotFound) {
			return 0, nil
		}
		if err != nil {
			return 0, fmt.Errorf("parent of #%d: %w", n, err)
		}
		if seen[parent] {
			return 0, nil
		}
		seen[parent] = true
		is, err := p.T.GetIssue(ctx, parent)
		if err != nil {
			return 0, fmt.Errorf("get issue #%d: %w", parent, err)
		}
		if is.HasLabel(labelIgnore) {
			return parent, nil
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
	if last, ok := m.seen[ticket.Number]; ok && last == tip {
		return nil // its parts were gone through for this tip earlier in the pass
	}
	if m.seen == nil {
		m.seen = map[int64]string{}
	}
	m.seen[ticket.Number] = tip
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
		if !part.Open || part.IsPull {
			continue
		}
		if part.HasLabel(labelIgnore) {
			m.n.skipped++
			continue
		}
		if len(pulls[part.Number]) > 0 {
			m.n.skipped++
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
	own    string // the parent branch the part owns, when it was split again
	parent string
	tip    string
	skip   string // why the part is left out, when it is
}

func (t target) log(p PartsDone) *slog.Logger {
	return p.log().With("issue", t.ticket, "part", t.part.Number, "branch", t.branch, "parent", t.parent, "tip", t.tip)
}

// part merges the parent branch into one part's branch and, when the part owns a parent branch that
// now holds the tip, runs the pass for its parts.
func (m *mergePass) part(ctx context.Context, ticket, part forge.Issue, parent, tip string) error {
	t := target{ticket: ticket.Number, part: part, parent: parent, tip: tip, branch: BranchName(part.Number, part.Title)}
	t.w, t.st, t.known = stateOf(m.p.Catalog, part)
	holds, err := m.partHolds(ctx, &t)
	if err != nil {
		m.n.skipped++
		t.log(m.p).Error("part not merged into", "error", err)
		return err
	}
	if t.skip != "" {
		m.n.skipped++
		t.log(m.p).Info("part not merged into: " + t.skip)
		return nil
	}
	merged := holds
	if !holds {
		before := m.n
		if merged, err = m.merge(ctx, t); err != nil {
			if m.n == before { // a conflict, or a refused push, whose note failed is counted already
				m.n.skipped++
			}
			t.log(m.p).Error("part not merged into", "error", err)
			return fmt.Errorf("merge %s into %s of #%d: %w", parent, t.branch, part.Number, err)
		}
	}
	if !merged || t.own == "" {
		return nil
	}
	return m.tree(ctx, part, t.own)
}

// partHolds finds the branch of a part and reports whether it holds the parent branch's tip, through
// the platform: a part that does needs no working copy. It sets t.skip when the part is left out.
func (m *mergePass) partHolds(ctx context.Context, t *target) (bool, error) {
	own, owns, err := m.ownBranch(ctx, t.part.Number, t.w)
	if err != nil {
		return false, err
	}
	if owns {
		t.branch, t.own = own, own
	}
	if t.part.HasLabel(labelWorking) {
		t.skip = "an agent is working on it"
		return false, nil
	}
	if _, err := m.p.T.BranchHead(ctx, t.branch); errors.Is(err, forge.ErrNotFound) {
		t.skip = "it has no branch"
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("read the branch %s: %w", t.branch, err)
	}
	m.n.checked++
	holds, err := m.p.T.BranchContains(ctx, t.branch, t.parent)
	if err != nil {
		return false, fmt.Errorf("compare %s with %s: %w", t.branch, t.parent, err)
	}
	if holds {
		t.log(m.p).Debug("the part's branch holds the parent branch's tip")
	}
	return holds, nil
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
			m.n.skipped++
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
		m.n.conflicting++
		log.Warn("the parent branch conflicts with the part's branch; it is not merged", "files", len(res.Conflicts))
		why := fmt.Sprintf("merging it into `%s` %s %s", branch, parentConflictsIn, quoteAll(res.Conflicts))
		if err := m.note(ctx, t, why); err != nil {
			return false, err
		}
		if m.p.Handoff != nil {
			m.p.Handoff(ctx, t.part.Number) // under `auto`, an agents job resolves it (#569)
		}
		return false, nil
	case !res.Merged:
		return true, nil
	}
	err = c.Push(ctx, branch)
	switch {
	case errors.Is(err, gitops.ErrBranchMoved):
		m.n.skipped++
		log.Info("merge not pushed: the part's branch moved meanwhile", "error", err)
		return false, nil
	case errors.Is(err, gitops.ErrPushRefused):
		m.n.skipped++
		log.Warn("merge not pushed: the platform refused it", "error", err)
		why := fmt.Sprintf("the merge into `%s` is clean, but the platform refused its push: %s", branch, clip(oneLine(err.Error()), 600))
		return false, m.note(ctx, t, why)
	case err != nil:
		return false, fmt.Errorf("push %s: %w", branch, err)
	}
	m.n.merged++
	log.Info("parent branch merged into the part's branch")
	m.recordHead(ctx, t, c)
	return true, nil
}

// recordHead posts the short comment that records the merge as the engine's head of the part (TD-1
// of #557). A failure is only logged: that head then gets no automatic CI round (fail safe).
func (m *mergePass) recordHead(ctx context.Context, t target, c MergeCopy) {
	log := t.log(m.p)
	sha, err := c.HeadCommit(ctx)
	if err != nil {
		log.Warn("cannot read the pushed merge: it gets no head record", "error", err)
		return
	}
	body := fmt.Sprintf("🔀 Merged the parent branch `%s` into `%s` (`%s`).\n\n%s", t.parent, t.branch, shortSHA(sha), headRecordLine(t.part.Number, sha, headByParentMerge))
	if _, err := m.p.T.Comment(ctx, t.part.Number, body); err != nil {
		log.Warn("cannot record the pushed merge: it gets no head record", "error", err)
	}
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
		if nextactions.BeforeQueue(part).HasLabel(labelNeedsInput) {
			return "answer the implementer's question in a plain comment: on its next run" + merges
		}
		if part.HasLabel(labelPaused) {
			return "comment `/ai resume`:" + merges
		}
		return "comment `/ai retry`:" + merges
	case nextactions.ReviewsWork(w, st):
		const resolves = "`/ai resolve-conflicts`: the implementer merges the parent branch into the part's branch and resolves the conflicts, and the part stays in review."
		if part.HasLabel(labelPaused) {
			return "comment `/ai resume`, then " + resolves
		}
		return "comment " + resolves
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

// startsWork reports whether `/ai start` moves a ticket from the state to the implementer.
func startsWork(w workflow.Workflow, st workflow.State) bool {
	m, ok := w.MoveFor(st, workflow.VerbStart)
	return ok && implements(m.To)
}
