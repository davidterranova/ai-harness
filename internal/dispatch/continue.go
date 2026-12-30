package dispatch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/optin"
)

// A run on a branch that holds unfinished work (unfinished.go) goes on from it, and may find it complete:
// a report with no file change is then checked and delivered as any other (#725, TD-9). A delivery settles
// the work: the record says so, the statement leaves the pull request, and the pull request is ready
// unless a CI handoff is pending.

// readUnfinished notes the unfinished work the run's branch holds, from the ticket's newest record.
// resumed tells whether the branch is on the remote: without it there is nothing to go on from, but the
// record is settled all the same, since the delivery puts the branch back.
func (r *stateRun) readUnfinished(branch string, resumed bool) {
	u, ok := r.s.latestUnfinished(r.comments, r.is.Number)
	if !ok || u.State != unfinishedKept || u.Branch != branch {
		return
	}
	r.unfinished = &u
	if r.continues = resumed && u.Agent == r.agent.Name; r.continues {
		r.s.Log.Info("continuing from unfinished work", "issue", r.is.Number, "agent", r.agent.Name, "branch", branch, "pull", u.Pull, "sha", u.SHA)
	}
}

// opened tells whether pr was opened for the unfinished work: its description covers no delivered change.
func (u unfinishedRecord) opened(pr forge.PullRequest) bool { return u.Opened && u.Pull == pr.Number }

// settledRecord is the line, after the run tag of a delivery's report, that settles the unfinished work
// of the branch, now in pull request pull (0 for none); "" when the branch held none.
func (r *stateRun) settledRecord(ctx context.Context, pull int64) string {
	if r.unfinished == nil {
		return ""
	}
	u := *r.unfinished
	u.State, u.Pull = unfinishedSettled, pull
	if head, err := r.s.States.Work.HeadCommit(ctx); err != nil {
		r.s.Log.Warn("cannot read the pushed head: the settled record keeps the earlier commit", "issue", r.is.Number, "branch", u.Branch, "error", err)
	} else {
		u.SHA = head
	}
	line, err := u.line()
	if err != nil {
		r.s.Log.Error("cannot settle the record of unfinished work", "issue", r.is.Number, "branch", u.Branch, "error", err)
		return ""
	}
	return "\n" + line
}

// settlePull brings pr, whose branch held unfinished work, in line with its delivery: the statement goes,
// and the pull request is marked ready unless a CI handoff is pending. The description of one opened for
// the unfinished work is replaced (replaced is true) by one of the whole change: description, the agent's
// PR_DESCRIPTION:, else summary, its report. The work is delivered by now, so a failure is a note for the
// report.
func (r *stateRun) settlePull(ctx context.Context, pr forge.PullRequest, description, summary string) (replaced bool, notes []string) {
	s, number := r.s, r.is.Number
	failed := func(msg, note string, err error) {
		s.Log.Warn(msg, "issue", number, "pull", pr.Number, "error", err)
		notes = append(notes, fmt.Sprintf(note, pr.URL, neutralise(oneLine(err.Error()))))
	}
	whole := r.unfinished.opened(pr)
	text, footer := description, ""
	if text == "" {
		text, footer = summary, fmt.Sprintf("---\nDelivered by the `%s` agent ([run](%s)). It is reviewed before it is merged.", r.agent.Name, s.RunURL)
	}
	if _, err := s.writeChecked(ctx, pr.Number, 0, func(cur string) (string, error) {
		if whole {
			return s.wholeDescription(ctx, pr, number, cur, text, footer)
		}
		return nextactions.ApplyUnfinished(cur, "")
	}); err != nil {
		failed("cannot take the statement of unfinished work out of the description", "The description of %s could not be brought up to date (%s): it may still say that its work is unfinished, which is no longer so.", err)
	} else {
		replaced = whole
	}

	if !pr.Draft { // holdPull made it one only for a handoff that is pending
		return replaced, notes
	}
	const byHand = "%s stays a draft: the engine could not tell whether a CI change waits on it (%s). If none does, mark it ready by hand."
	body, err := s.readText(ctx, pr.Number, 0)
	if err != nil {
		failed("cannot read the pull request for its draft status", byHand, err)
		return replaced, notes
	}
	pending, err := s.pendingPatches(ctx, pr, body)
	if err != nil {
		failed("cannot tell whether a CI change waits on the pull request", byHand, err)
		return replaced, notes
	}
	if len(pending) > 0 {
		// Settling the last handoff marks it ready, but for a split ticket's parent pull request (gated).
		if parent, err := s.isParentHead(ctx, number, pr.Head); err != nil || parent {
			notes = append(notes, fmt.Sprintf("%s stays a draft while its CI changes wait. When it is the parent pull request of a split ticket, the engine does not mark it ready then: do it by hand once each one is applied or dismissed.", pr.URL))
		}
		return replaced, notes
	}
	if err := s.T.MarkPullRequestReady(ctx, pr.Number); err != nil {
		failed("cannot mark the pull request ready once its unfinished work is delivered", "The work of %s is delivered, but it could not be marked ready (%s): mark it ready by hand.", err)
		return replaced, notes
	}
	s.Log.Info("marked the pull request ready: its unfinished work is delivered", "issue", number, "pull", pr.Number)
	return replaced, notes
}

// wholeDescription is the description that replaces cur, the one of a pull request opened for unfinished
// work: text and footer, with the ticket's link, the pending CI handoffs of cur, copied byte for byte
// (EC-15), its records of opt-in suites and its blocks, without the statement.
func (s *Service) wholeDescription(ctx context.Context, pr forge.PullRequest, number int64, cur, text, footer string) (string, error) {
	comments, err := s.T.ListComments(ctx, pr.Number)
	if err != nil {
		return "", fmt.Errorf("list comments of #%d: %w", pr.Number, err)
	}
	pr.Body = nextactions.Strip(cur)
	var sections []string
	for _, h := range cihandoff.Current(cihandoff.Read(nextactions.BotTexts(pr, comments, s.Bot))) {
		if h.Text.CommentID == 0 {
			section := cihandoff.Section(h)
			sections = append(sections, section)
			text = strings.ReplaceAll(text, section, "") // the agent may have copied it from its task
		}
	}
	slices.Reverse(sections) // Current gives the newest first
	parts := append([]string{withCloses(strings.TrimSpace(cihandoff.BreakMarkers(text)), number)}, sections...)
	if footer != "" {
		parts = append(parts, footer)
	}
	body := keepRecords(cur, strings.Join(parts, "\n\n"))
	if _, ok := nextactions.Current(cur); !ok {
		body = s.withNext(ctx, number, body)
	}
	return nextactions.ApplyUnfinished(nextactions.Carry(cur, body), "")
}

// settleReproduction settles the unfinished work a reproducer's delivery found on its branch. Only an
// implementer's has a pull request, whose number it returns.
func (r *stateRun) settleReproduction(ctx context.Context, branch, summary string) (pull int64, notes []string) {
	if r.unfinished == nil || r.unfinished.Pull == 0 {
		return 0, nil
	}
	pr, err := r.s.T.FindPullRequest(ctx, branch)
	if errors.Is(err, forge.ErrNotFound) {
		return 0, nil // closed since
	}
	if err != nil {
		r.s.Log.Warn("cannot read the pull request of the unfinished work", "issue", r.is.Number, "branch", branch, "error", err)
		return r.unfinished.Pull, []string{fmt.Sprintf("The pull request of `%s` could not be read (%s): it may still be a draft that says its work is unfinished.", branch, neutralise(oneLine(err.Error())))}
	}
	_, notes = r.settlePull(ctx, pr, "", summary)
	return pr.Number, notes
}

// unfinishedTask takes the place of descriptionTask in the task of a run that goes on from unfinished
// work on pr, which was opened for it (FR-21): what stopped the earlier run, the results of the checks on
// its work, and a report that covers the whole change, since no delivered one describes it yet.
func unfinishedTask(pr forge.PullRequest, u unfinishedRecord) section {
	n, _ := LinkedIssue(pr)
	var b strings.Builder
	fmt.Fprintf(&b, `
## Unfinished work on this branch

An earlier run of the %s was stopped before it finished, and the engine pushed what it had done to this branch, as the draft pull request #%d. Continue from it: read the change of the branch against its base `+"`%s`"+`, then finish what is missing. If nothing is missing, change no file and give your report: the engine then runs the checks on the branch and delivers it as it is.

What stopped it: %s

`, u.Agent, pr.Number, pr.Base, u.Stop)
	if len(u.Checks) == 0 {
		b.WriteString("The repository has no project check.\n")
	} else {
		b.WriteString("The project checks on that work:\n\n")
	}
	for _, c := range u.Checks {
		result := "not completed"
		switch c.Result {
		case nextactions.CheckPassed, nextactions.CheckFailed:
			result = c.Result
		}
		fmt.Fprintf(&b, "- `%s`: %s\n", oneLine(c.Command), result)
	}
	b.WriteString("\nThe description of the pull request covers the unfinished work only. It is now:\n\n")
	tail := fmt.Sprintf(`

Your report must cover the whole change of the branch against its base, the earlier run's work included, not only what you change now. End it with a line `+"`PR_DESCRIPTION:`"+` followed by the whole new description of that whole change, in Markdown, after everything else. The engine replaces the description with it; keep the line `+"`Closes #%d`"+`. Leave out any section "%s": the engine keeps it itself.
`, n, strings.TrimPrefix(cihandoff.SectionTitle, "### "))
	s := clipped(descriptionPart, rankDescription, b.String(), optin.StripRecords(nextactions.Strip(pr.Body)), noLimit, tail)
	s.wrap = quoteBlock
	return s
}
