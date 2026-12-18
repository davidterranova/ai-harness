package dispatch

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// A ticket of a workflow that keeps a parent branch (workflow.KeepsParentBranch, feature@7) gets, when
// `/ai approve` splits it, a branch of its own with a plan file and a draft pull request. Its parts
// branch from it and merge into it; when the last part is done the plan is dropped and the pull
// request is made ready for review.

const (
	// parentBranchMarker is on the bot's comment that fixes the parent branch of a split ticket, so a
	// later title change does not rename it and every step finds it again.
	parentBranchMarker = "<!-- ai-harness:parent-branch #%d %s -->"
	// partsBranchMissingMarker is on the comment that says the parent branch is gone at parts done.
	partsBranchMissingMarker = "<!-- ai-harness:parts-branch-missing #%d -->"
	// planDir holds the plan files of split tickets on their parent branches.
	planDir = ".ai-harness/plans"
)

var recordedBranchMarker = regexp.MustCompile(`<!-- ai-harness:parent-branch #(\d+) (\S+) -->`)

// ParentBranchName is the parent branch of a split ticket: feature/<number>-<slug of the title>.
func ParentBranchName(number int64, title string) string {
	return branchName("feature", number, title)
}

// PlanPath is the plan file of a split ticket on its parent branch.
func PlanPath(number int64) string { return fmt.Sprintf("%s/%d.md", planDir, number) }

// recordedBranch returns the parent branch the bot recorded for a ticket.
func recordedBranch(comments []forge.Comment, bot string, number int64) (string, bool) {
	for _, c := range comments {
		if c.Author != bot {
			continue
		}
		for _, m := range recordedBranchMarker.FindAllStringSubmatch(c.Body, -1) {
			if m[1] == fmt.Sprint(number) {
				return m[2], true
			}
		}
	}
	return "", false
}

// renderPlan is the plan file of a split: the refined ticket, its design when it has one, and the
// parts.
func renderPlan(is forge.Issue, parts []subticket) string {
	body := nextactions.Strip(is.Body)
	ticket := refinedTicket(body)
	if ticket == "" {
		ticket = strings.TrimSpace(withoutDesign(body))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Plan of #%d: %s\n\nThe plan of the split of this ticket. The engine removes this file when the last part is done.\n\n## Ticket\n\n%s\n\n", is.Number, is.Title, ticket)
	if design, ok := currentDesign(body); ok {
		fmt.Fprintf(&b, "## Technical design\n\n%s\n\n", design)
	}
	b.WriteString("## Parts\n\n")
	for _, p := range parts {
		fmt.Fprintf(&b, "- %s\n", p.Title)
	}
	return b.String()
}

// parentPullBody is the description of the draft pull request of a split.
func parentPullBody(number int64, branch string, parts []subticket) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Closes #%d\n\nThe parts of #%d merge into `%s`. This pull request is marked ready for review when they are all done; a human reviews and merges it.\n\nParts:\n\n", number, number, branch)
	for _, p := range parts {
		fmt.Fprintf(&b, "- %s\n", p.Title)
	}
	return b.String()
}

// errBranchWithoutPlan is a branch with the parent branch's name that holds no plan for the ticket:
// it is not ours, so the approval stops.
type errBranchWithoutPlan struct {
	branch string
	number int64
}

func (e errBranchWithoutPlan) Error() string {
	return fmt.Sprintf("the branch `%s` already exists and holds no plan for #%d (%s)", e.branch, e.number, PlanPath(e.number))
}

// parentBranch is what approval makes for a split of a workflow that keeps one.
type parentBranch struct {
	Name string
	PR   forge.PullRequest
}

// prepareParentBranch makes the parent branch of a split, with its plan and its draft pull request,
// and reuses what an earlier approval left: each step is done only when it is missing. base is the
// branch to start from: the trunk, or the parent branch of the ticket when it is a part itself.
func (s *Service) prepareParentBranch(ctx context.Context, is forge.Issue, base string, parts []subticket) (parentBranch, error) {
	n := is.Number
	comments, err := s.T.ListComments(ctx, n)
	if err != nil {
		return parentBranch{}, fmt.Errorf("list comments of #%d: %w", n, err)
	}
	branch, recorded := recordedBranch(comments, s.Bot, n)
	if !recorded {
		branch = ParentBranchName(n, is.Title)
	}
	exists, err := s.branchExists(ctx, branch)
	if err != nil {
		return parentBranch{}, err
	}
	if exists {
		if _, _, err := s.T.FileContent(ctx, branch, PlanPath(n)); errors.Is(err, forge.ErrNotFound) {
			return parentBranch{}, errBranchWithoutPlan{branch: branch, number: n}
		} else if err != nil {
			return parentBranch{}, fmt.Errorf("read the plan on %s: %w", branch, err)
		}
	}
	if !recorded {
		// Recorded before anything is created, so a rerun finds the name even if the title changed.
		if _, err := s.T.Comment(ctx, n, "**ai-harness**: the parent branch of this split is `"+branch+"`.\n\n"+fmt.Sprintf(parentBranchMarker, n, branch)); err != nil {
			return parentBranch{}, fmt.Errorf("record the parent branch of #%d: %w", n, err)
		}
	}
	if !exists {
		msg := fmt.Sprintf("chore: plan the split of #%d\n\nRefs #%d", n, n)
		if err := s.T.CreateBranch(ctx, base, branch, msg, map[string]string{PlanPath(n): renderPlan(is, parts)}); err != nil {
			return parentBranch{}, fmt.Errorf("create the branch %s from %s: %w", branch, base, err)
		}
		s.Log.Info("parent branch created", "issue", n, "branch", branch, "base", base)
	}
	pr, err := s.T.FindPullRequest(ctx, branch)
	if errors.Is(err, forge.ErrNotFound) {
		pr, err = s.T.CreatePullRequest(ctx, forge.PullRequest{
			Head: branch, Base: base, Title: is.Title, Body: parentPullBody(n, branch, parts), Draft: true,
		})
		if err == nil {
			s.Log.Info("parent pull request opened", "issue", n, "branch", branch, "pr", pr.Number)
		}
	}
	if err != nil {
		return parentBranch{}, fmt.Errorf("pull request of %s: %w", branch, err)
	}
	return parentBranch{Name: branch, PR: pr}, nil
}

func (s *Service) branchExists(ctx context.Context, branch string) (bool, error) {
	_, err := s.T.BranchHead(ctx, branch)
	if errors.Is(err, forge.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read the branch %s: %w", branch, err)
	}
	return true, nil
}

// workBase is the branch a ticket's work starts from and its pull request targets: the trunk, or, for
// a part of a split whose workflow keeps a parent branch, that branch. The parent branch must exist.
func (s *Service) workBase(ctx context.Context, is forge.Issue, w workflow.Workflow) (string, error) {
	trunk, err := s.T.DefaultBranch(ctx)
	if err != nil || !w.KeepsParentBranch() {
		return trunk, err
	}
	parent, err := s.T.PartOf(ctx, is.Number)
	if errors.Is(err, forge.ErrNotFound) {
		return trunk, nil
	}
	if err != nil {
		return "", fmt.Errorf("parent of #%d: %w", is.Number, err)
	}
	comments, err := s.T.ListComments(ctx, parent)
	if err != nil {
		return "", fmt.Errorf("list comments of #%d: %w", parent, err)
	}
	branch, ok := recordedBranch(comments, s.Bot, parent)
	if !ok {
		s.Log.Warn("no parent branch recorded; the work goes to the trunk", "issue", is.Number, "parent", parent)
		return trunk, nil
	}
	if exists, err := s.branchExists(ctx, branch); err != nil {
		return "", err
	} else if !exists {
		return "", fmt.Errorf("the parent branch `%s` of #%d is missing: restore it, then comment `/ai retry`", branch, parent)
	}
	return branch, nil
}

// workBranch is the branch a ticket's work is committed on: ai/<n>-<slug>, or the parent branch of
// its own split when its workflow keeps one and it was split (a rework round of the whole feature).
func (s *Service) workBranch(ctx context.Context, is forge.Issue, w workflow.Workflow) (string, error) {
	if branch, ok, err := s.ownParentBranch(ctx, is.Number, w); err != nil || ok {
		return branch, err
	}
	return BranchName(is.Number, is.Title), nil
}

// ownParentBranch is the parent branch recorded for a ticket of a workflow that keeps one.
func (s *Service) ownParentBranch(ctx context.Context, number int64, w workflow.Workflow) (string, bool, error) {
	return ownParentBranch(ctx, s.T, s.Bot, number, w)
}

// ownParentBranch is the parent branch that the bot recorded on a ticket of a workflow that keeps one.
func ownParentBranch(ctx context.Context, comments forge.Comments, bot string, number int64, w workflow.Workflow) (string, bool, error) {
	if !w.KeepsParentBranch() {
		return "", false, nil
	}
	list, err := comments.ListComments(ctx, number)
	if err != nil {
		return "", false, fmt.Errorf("list comments of #%d: %w", number, err)
	}
	branch, ok := recordedBranch(list, bot, number)
	return branch, ok, nil
}

// wholeFeatureTask tells the reviewer that a pull request is the whole of a split ticket.
const wholeFeatureTask = "\n## The whole feature\n\nThis pull request is the parent pull request of a split ticket: its parts were merged into the branch one by one, and each was reviewed alone. Review the feature as a whole against every functional and non-functional requirement of the ticket and every binding decision (TD-n) of its technical design, and report each one that the change does not meet.\n\nOne more rule for this review: a blocking finding that only the pull request description can fix (the description is wrong, incomplete or does not match the change) goes in section A, anchored as `[pull-request] PR description` (the scope tag first, then the anchor, in the one backtick span on the line after the label line). Any other blocking finding keeps its usual anchor.\n"

// finishParent is parts done for a split ticket that has a parent branch: it drops the plan, marks the
// pull request ready, says how the parts ended and moves the ticket to the state parts_done leads to
// (In Review), each step only when it is not done yet. It reports false when no part was merged: the
// ticket then closes as in the other workflows, and its pull request is closed unmerged.
func (p PartsDone) finishParent(ctx context.Context, is forge.Issue, w workflow.Workflow, parts []forge.Issue) (bool, error) {
	n := is.Number
	to, _ := w.PartsDoneState()
	branch, recorded, err := p.recordedBranch(ctx, n)
	if err != nil {
		return false, err
	}
	var pr forge.PullRequest
	havePR := false
	if recorded {
		if _, err := p.T.BranchHead(ctx, branch); errors.Is(err, forge.ErrNotFound) {
			p.log().Warn("parent branch missing: the ticket stays in its split state", "issue", n, "branch", branch)
			text := fmt.Sprintf("**ai-harness**: every part of #%d is done, but its parent branch `%s` is missing, so the plan cannot be dropped and the pull request not marked ready. Restore the branch; the next check goes on.", n, branch)
			return true, p.say(ctx, n, partsBranchMissingMarker, func() (string, error) { return text, nil })
		} else if err != nil {
			return false, fmt.Errorf("read the branch %s: %w", branch, err)
		}
		if pr, havePR, err = p.openPull(ctx, branch); err != nil {
			return false, err
		}
		pulls, err := p.mergedPulls(ctx)
		if err != nil {
			return false, err
		}
		if !anyMerged(parts, pulls) {
			return false, p.closeUnmerged(ctx, n, branch, pr, havePR)
		}
		msg := fmt.Sprintf("chore: drop the plan of #%d\n\nRefs #%d", n, n)
		if changed, err := p.T.CommitToBranch(ctx, branch, msg, nil, []string{PlanPath(n)}); err != nil {
			return false, fmt.Errorf("drop the plan of #%d on %s: %w", n, branch, err)
		} else if changed {
			p.log().Info("plan removed", "issue", n, "branch", branch)
		}
		if havePR {
			if err := p.T.MarkPullRequestReady(ctx, pr.Number); err != nil {
				return false, fmt.Errorf("mark pull request #%d ready: %w", pr.Number, err)
			}
			p.log().Info("parent pull request ready", "issue", n, "branch", branch, "pr", pr.Number)
		}
	} else {
		p.log().Warn("no parent branch recorded for the split ticket", "issue", n)
	}
	lead := "every part of this ticket is done."
	marker := fmt.Sprintf(partsDoneMarker, n)
	reported := parts
	ready := " The plan is dropped and %s is ready for review: the reviewer checks the whole feature, then a human merges it."
	if fix, ok := newestFixPart(parts, n); ok {
		// A fix round: the comment is for the round's part alone, under its own marker.
		marker = fmt.Sprintf(partsDoneFixMarker, n, fix.Number)
		reported = []forge.Issue{fix}
		ready = " %s is ready for review again: the reviewer checks the whole feature, then a human merges it."
		pulls, err := p.mergedPulls(ctx)
		if err != nil {
			return false, err
		}
		if len(pulls[fix.Number]) > 0 {
			lead = fmt.Sprintf("the fix part #%d of this review round is done.", fix.Number)
		} else {
			lead = fmt.Sprintf("the fix part #%d of this review round was closed without a merged pull request; the parent pull request is as it was.", fix.Number)
		}
	}
	if havePR {
		lead += fmt.Sprintf(ready, pr.URL)
	} else {
		lead += " It has no open pull request to review."
	}
	if err := p.sayMarked(ctx, n, marker, func() (string, error) { return p.report(ctx, lead, reported) }); err != nil {
		return false, err
	}
	if err := p.setStatus(ctx, n, to.Label); err != nil {
		return false, fmt.Errorf("move #%d to %s: %w", n, to.Column, err)
	}
	p.log().Info("split ticket moves to review", "issue", n, "parts", len(parts), "state", to.ID)
	if p.Next != nil {
		p.Next.Sync(ctx, p.T, n)
	}
	return true, nil
}

// newestFixPart returns the part of the latest fix round of a ticket: the highest-numbered part whose
// body carries the fix-part marker the engine wrote.
func newestFixPart(parts []forge.Issue, number int64) (forge.Issue, bool) {
	prefix := fmt.Sprintf(fixPartFmt, number, 0)
	prefix = prefix[:strings.Index(prefix, "entry=")]
	var best forge.Issue
	found := false
	for _, part := range parts {
		if strings.Contains(part.Body, prefix) && (!found || part.Number > best.Number) {
			best, found = part, true
		}
	}
	return best, found
}

// anyMerged reports whether a pull request of one of the parts was merged.
func anyMerged(parts []forge.Issue, pulls map[int64][]int64) bool {
	for _, part := range parts {
		if len(pulls[part.Number]) > 0 {
			return true
		}
	}
	return false
}

// closeUnmerged closes the open pull request of a parent branch whose parts merged nothing.
func (p PartsDone) closeUnmerged(ctx context.Context, n int64, branch string, pr forge.PullRequest, open bool) error {
	if !open {
		return nil
	}
	if err := p.T.ClosePullRequest(ctx, pr.Number); err != nil {
		return fmt.Errorf("close pull request #%d: %w", pr.Number, err)
	}
	p.log().Info("parent pull request closed unmerged: no part was merged", "issue", n, "branch", branch, "pr", pr.Number)
	return nil
}

// openPull returns the open pull request of a branch, and false when it has none: a human may have
// closed it, and it is not opened again.
func (p PartsDone) openPull(ctx context.Context, branch string) (forge.PullRequest, bool, error) {
	pr, err := p.T.FindPullRequest(ctx, branch)
	if errors.Is(err, forge.ErrNotFound) {
		p.log().Info("parent pull request is not open; left as it is", "branch", branch)
		return forge.PullRequest{}, false, nil
	}
	if err != nil {
		return forge.PullRequest{}, false, fmt.Errorf("pull request of %s: %w", branch, err)
	}
	return pr, true, nil
}

// recordedBranch reads the parent branch the bot recorded on a ticket.
func (p PartsDone) recordedBranch(ctx context.Context, number int64) (string, bool, error) {
	bot, err := p.T.Login(ctx)
	if err != nil {
		return "", false, fmt.Errorf("login of the harness account: %w", err)
	}
	comments, err := p.T.ListComments(ctx, number)
	if err != nil {
		return "", false, fmt.Errorf("list comments of #%d: %w", number, err)
	}
	branch, ok := recordedBranch(comments, bot, number)
	return branch, ok, nil
}
