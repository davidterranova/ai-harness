package dispatch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// `/ai resolve-conflicts [guidance]` brings the pull request of a ticket in review up to date with its
// base, with no fix round (#307). The engine merges the base into the pull request's branch: a clean
// merge is pushed as it is, with no agent run; a conflicting one goes to the implementer with only the
// merge task, through the loop of the state run (resolveAndCheck), and the checks run. The ticket stays
// where it is: no status move, no pull request, no review-count event, and no reviewer run. Its ai/*
// label is put back whatever the outcome, and every ending names this command, never `/ai retry`.
//
// The run is reported on the ticket, in a placeholder with the command's reply marker and no run tag,
// so a lost job is swept with "Post the command again" (failClaim).

const resolveVerb = "resolve-conflicts"

// The outcomes of the command, as logged.
const (
	resolveUpToDate = "up to date"
	resolveClean    = "clean merge"
	resolveResolved = "resolved"
	resolveQuestion = "question"
	resolveStopped  = "stopped"
	resolveBudget   = "budget reached"
	resolveFailed   = "failed"
)

// resolveRun is one run of the command, once its checks passed.
type resolveRun struct {
	// run is the implementer's run on the ticket: its agent, the placeholder on the ticket (claim),
	// the CI changes it hands over and what it spent. Its tag is empty: the command leaves no run record.
	run    *stateRun
	cmd    Command
	pr     forge.PullRequest
	onPull bool // the command was written on the pull request
	// label is the ai/* label the ticket had before the command, put back when it ends (FR-16).
	label     string
	conflicts []string
	ranAgent  bool
	// err is what the command failed with, when an error ended it: the cause of the agent run's record.
	err error
}

// resolveConflicts answers `/ai resolve-conflicts`.
func (s *Service) resolveConflicts(ctx context.Context, number int64, cmd Command) error {
	mine, won, err := s.claimReply(ctx, number, cmd, fmt.Sprintf("%s Bringing the pull request's branch up to date… This comment will be replaced by the result. [Run log](%s)\n\n%s", claimPrefix, s.RunURL, cmd.marker()))
	if err != nil || !won {
		return err
	}
	return s.resolveClaimed(ctx, number, cmd, mine, nil)
}

// resolveClaimed runs `/ai resolve-conflicts` written on issue or pull request number, whose claim mine
// is posted. restore is set for a deferred command run again (resumeCommand): its claim is on the
// ticket already, and the command puts back that label when it ends (FR-29).
func (s *Service) resolveClaimed(ctx context.Context, number int64, cmd Command, mine forge.Comment, restore *string) error {
	rr, why, err := s.resolveTarget(ctx, number, cmd)
	if err == nil && why == "" {
		if restore != nil {
			rr.onPull = false // the claim is the report's placeholder, on the ticket
		}
		err = rr.start(ctx, mine)
		if restore != nil {
			rr.label = *restore
		}
	}
	if err != nil {
		// Leave the command pending, so a later run completes it, as `/ai apply-ci` does.
		if derr := s.T.DeleteComment(ctx, mine.ID); derr != nil {
			s.Log.Warn("cannot withdraw the claim of a failed command", "issue", number, "command", cmd.CommentID, "error", derr)
		}
		return fmt.Errorf("resolve the conflicts of #%d: %w", number, err)
	}
	if why != "" {
		s.Log.Info("refused /ai resolve-conflicts", "issue", number, "author", cmd.Author, "reason", why)
		if restore != nil {
			// The wake took ai/deferred off the ticket, which holds the claim: the command ends here.
			s.setAgentLabel(ctx, mine.Number, *restore)
		}
		return s.T.EditComment(ctx, mine.ID, replyBody(cmd, refusal(why)))
	}
	return rr.execute(ctx)
}

// resolveTarget finds the ticket and its pull request, and checks that the command may run on them.
// why is the refusal, when it may not; errors are the forge failing.
func (s *Service) resolveTarget(ctx context.Context, number int64, cmd Command) (rr *resolveRun, why string, err error) {
	if s.States == nil {
		return nil, "`/ai resolve-conflicts` needs a repository the harness is onboarded in, with a workflow.", nil
	}
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return nil, "", fmt.Errorf("get issue #%d: %w", number, err)
	}
	var pr forge.PullRequest
	onPull := is.IsPull
	if onPull {
		p, open, err := s.openPull(ctx, is)
		if err != nil {
			return nil, "", err
		}
		if !open {
			return nil, fmt.Sprintf("Pull request #%d is not open: there is nothing to bring up to date.", number), nil
		}
		ticket, linked := LinkedIssue(p)
		if !linked {
			return nil, fmt.Sprintf("Pull request #%d is not linked to a ticket (its branch is not `ai/<n>-…` and its description has no `Closes #<n>`), so `/ai resolve-conflicts` has no ticket to work for.", number), nil
		}
		if is, err = s.T.GetIssue(ctx, ticket); err != nil {
			return nil, "", fmt.Errorf("get issue #%d: %w", ticket, err)
		}
		pr = p
	}
	if !is.Open {
		return nil, fmt.Sprintf("Ticket #%d is closed: there is nothing to bring up to date.", is.Number), nil
	}
	w, st, ok := s.currentState(is)
	if !ok {
		return nil, fmt.Sprintf("Ticket #%d has no workflow state the harness knows, so `/ai resolve-conflicts` does not run on it.", is.Number), nil
	}
	if !nextactions.ReviewsWork(w, st) {
		return nil, wrongStateReply(is, st.Column, implements(st), startsWork(w, st), inSplit(w, st)), nil
	}
	switch {
	case is.HasLabel(labelWorking):
		return nil, fmt.Sprintf("An agent is working on ticket #%d. Post `/ai resolve-conflicts` again once its report is in.", is.Number), nil
	case is.HasLabel(labelPaused):
		return nil, fmt.Sprintf("Ticket #%d is paused: `/ai resume` it first.", is.Number), nil
	}
	if !onPull {
		pr, err = s.pullForIssue(ctx, is.Number)
		if errors.Is(err, forge.ErrNotFound) {
			return nil, fmt.Sprintf("Ticket #%d has no open pull request: there is nothing to bring up to date.", is.Number), nil
		}
		if err != nil {
			return nil, "", err
		}
	}
	if !s.isBot(pr.Author) {
		return nil, fmt.Sprintf("Pull request #%d was not opened by the harness account: `/ai resolve-conflicts` works on the harness's pull requests only. Merge `%s` into `%s` by hand.", pr.Number, pr.Base, pr.Head), nil
	}
	back, _ := w.ReworkTarget(st)
	a, err := s.agentFor(back.OnEnter)
	if err != nil {
		return nil, "", err
	}
	comments, err := s.T.ListComments(ctx, is.Number)
	if err != nil {
		return nil, "", fmt.Errorf("list comments of #%d: %w", is.Number, err)
	}
	// The flags' model and effort are for this run only, never recorded: the command leaves no run
	// record, so a recorded override would be taken up by the next state run (pendingOverride).
	r := &stateRun{s: s, is: is, w: w, state: st, agent: cmd.Override.apply(a), comments: comments}
	return &resolveRun{run: r, cmd: cmd, pr: pr, onPull: onPull}, "", nil
}

// wrongStateReply says which step applies to a ticket in a state the command does not run in (FR-4).
func wrongStateReply(is forge.Issue, column string, implemented, startable, split bool) string {
	switch {
	case implemented && is.HasLabel(labelNeedsInput):
		return fmt.Sprintf("Ticket #%d is in **%s**, where the implementer waits for an answer: reply to its question in a plain comment. Its next run merges the base into the branch and resolves the conflicts.", is.Number, column)
	case implemented:
		return fmt.Sprintf("Ticket #%d is in **%s**, where the implementer works: comment `/ai retry`. Its run merges the base into the branch and resolves the conflicts.", is.Number, column)
	case startable:
		return fmt.Sprintf("Ticket #%d is in **%s**: comment `/ai start` to have the implementer work on it.", is.Number, column)
	case split:
		return fmt.Sprintf("Ticket #%d is split (**%s**): the engine does not merge the trunk into its parent branch while its parts are open. Post `/ai resolve-conflicts` on a part in review instead.", is.Number, column)
	}
	return fmt.Sprintf("`/ai resolve-conflicts` works on a ticket in review whose rework goes to the implementer, and ticket #%d is in **%s**.", is.Number, column)
}

// start puts the report's placeholder on the ticket and marks the ticket ai/working. Until it
// returns, a failure leaves the command pending; from then on, every ending is a report (end).
func (rr *resolveRun) start(ctx context.Context, claim forge.Comment) error {
	r, s := rr.run, rr.run.s
	placeholder := fmt.Sprintf("%s The `%s` agent's `/ai resolve-conflicts` brings `%s` up to date with `%s` (pull request #%d), as @%s asked. This comment will be replaced by the report. [Run log](%s)\n\n%s\n\n%s",
		claimPrefix, r.agent.Name, rr.pr.Head, rr.pr.Base, rr.pr.Number, rr.cmd.Author, s.RunURL, s.placeholderLine(r.agent), rr.cmd.marker())
	if rr.onPull {
		c, err := s.T.Comment(ctx, r.is.Number, placeholder)
		if err != nil {
			return fmt.Errorf("post the placeholder on #%d: %w", r.is.Number, err)
		}
		r.claim = c
	} else {
		if err := s.T.EditComment(ctx, claim.ID, placeholder); err != nil {
			return fmt.Errorf("edit the placeholder on #%d: %w", r.is.Number, err)
		}
		r.claim = claim
	}
	for _, l := range []string{labelFailed, labelNeedsInput, labelDeferred} {
		if r.is.HasLabel(l) {
			rr.label = l
			break
		}
	}
	s.setAgentLabel(ctx, r.is.Number, labelWorking)
	if rr.onPull {
		// The one line on the pull request (FR-13); nothing there stays in ⏳ if the job is lost.
		where := fmt.Sprintf("#%d", r.is.Number)
		if url := issueCommentURL(rr.pr.URL, r.is.Number, r.claim.ID); url != "" {
			where = fmt.Sprintf("[ticket #%d](%s)", r.is.Number, url)
		}
		if err := s.T.EditComment(ctx, claim.ID, replyBody(rr.cmd, "🔀 On it: the report of `/ai resolve-conflicts` goes on "+where+".")); err != nil {
			s.Log.Warn("cannot point the command's reply at the report", "issue", rr.pr.Number, "error", err)
		}
	}
	return nil
}

// issueCommentURL is the address of a comment on an issue of the repository a pull request's URL is
// in, "" when the URL has no form it knows (Gitea's /pulls/<n>, GitHub's /pull/<n>).
func issueCommentURL(prURL string, issue, comment int64) string {
	for _, seg := range []string{"/pulls/", "/pull/"} {
		if i := strings.LastIndex(prURL, seg); i >= 0 {
			return fmt.Sprintf("%s/issues/%d#issuecomment-%d", prURL[:i], issue, comment)
		}
	}
	return ""
}

// execute records the budget the command asked for, then merges.
func (rr *resolveRun) execute(ctx context.Context) error {
	r, s := rr.run, rr.run.s
	if rr.cmd.Override.Budget > 0 {
		c := rr.cmd
		c.Override = Override{Budget: c.Override.Budget}
		if _, err := s.announceOverride(ctx, r.is.Number, c, r.agent.Name); err != nil {
			return rr.fail(ctx, err)
		}
	}
	return rr.merge(ctx)
}

// message is the merge commit's message (A-10).
func (rr *resolveRun) message() string {
	return fmt.Sprintf("Merge %s into %s\n\nRequested by @%s\nRefs #%d", rr.pr.Base, rr.pr.Head, rr.cmd.Author, rr.run.is.Number)
}

// merge merges the base into the pull request's branch. A clean merge is pushed, never forced; when
// the push is rejected because the branch moved, the merge starts again from the new tip, up to
// maxPushes pushes (FR-21). A conflict goes to the agent (resolve).
func (rr *resolveRun) merge(ctx context.Context) error {
	s, work := rr.run.s, rr.run.s.States.Work
	head, base := rr.pr.Head, rr.pr.Base
	for push := 1; ; push++ {
		if err := work.Discard(ctx); err != nil {
			return rr.fail(ctx, err)
		}
		existed, err := work.PrepareBranch(ctx, head, base)
		if err != nil {
			if ok, berr := s.branchExists(ctx, base); berr == nil && !ok {
				return rr.end(ctx, resolveFailed, fmt.Sprintf("❌ The base branch `%s` of pull request #%d no longer exists, so there is nothing to merge. Restore `%s`, then post `/ai resolve-conflicts` again. Nothing was pushed: `%s` is as it was.", base, rr.pr.Number, base, head))
			}
			return rr.fail(ctx, fmt.Errorf("prepare the branch %s: %w", head, err))
		}
		if !existed {
			return rr.fail(ctx, fmt.Errorf("the branch %s of pull request #%d is not on the remote", head, rr.pr.Number))
		}
		m, err := work.MergeBaseAs(ctx, head, base, rr.message())
		if err != nil {
			return rr.fail(ctx, fmt.Errorf("merge %s into %s: %w", base, head, err))
		}
		switch {
		case len(m.Conflicts) > 0:
			rr.conflicts = m.Conflicts
			return rr.resolve(ctx)
		case !m.Merged:
			return rr.end(ctx, resolveUpToDate, fmt.Sprintf("✅ `%s` already holds `%s`: it is up to date, and nothing was pushed.", head, base))
		}
		sha, err := work.Commit(ctx, rr.message()) // nothing to commit: the merge's own commit
		if err != nil {
			return rr.fail(ctx, err)
		}
		err = work.Push(ctx, head)
		switch {
		case err == nil:
			return rr.end(ctx, resolveClean, fmt.Sprintf("✅ Merged `%s` into `%s` in `%s`, without conflicts and with no agent run. The ticket stays in **%s**, and no review round is counted.", base, head, sha, rr.run.state.Column))
		case errors.Is(err, gitops.ErrPushRefused) || workflowsDenied(err):
			return rr.refused(ctx, err)
		case !gitops.Rejected(err):
			return rr.fail(ctx, fmt.Errorf("push %s: %w", head, err))
		case push == maxPushes:
			return rr.end(ctx, resolveFailed, fmt.Sprintf("❌ `%s` kept moving: the push of the merge was rejected %d times. Nothing was pushed. Post `/ai resolve-conflicts` again.", head, push))
		}
		s.Log.Warn("push rejected: the branch moved, merging its base into the new tip", "issue", rr.run.is.Number, "branch", head, "base", base, "attempt", push, "error", err)
	}
}

// resolve has the implementer resolve the conflicts of the merge, then commits and pushes it.
func (rr *resolveRun) resolve(ctx context.Context) error {
	r, s, work := rr.run, rr.run.s, rr.run.s.States.Work
	head, base, n := rr.pr.Head, rr.pr.Base, r.is.Number
	abandoned := fmt.Sprintf("The merge of `%s` into `%s`, which conflicts in %s, was abandoned: nothing was pushed, and `%s` is as it was.", base, head, quoteAll(rr.conflicts), head)
	if s.jobOver() {
		s.logJobStop("resolve-conflicts not started: the job's time ran out", n, r.agent.Name)
		return rr.end(ctx, resolveFailed, fmt.Sprintf("⏱️ **The job ran out of time** (job timeout %s): the `%s` agent did not start. %s Post `/ai resolve-conflicts` again.", s.JobTimeout, r.agent.Name, abandoned))
	}
	comments, err := s.T.ListComments(ctx, n) // fresh: a `--budget` of this command counts
	if err != nil {
		return rr.fail(ctx, fmt.Errorf("list comments of #%d: %w", n, err))
	}
	budget, err := s.ticketBudget(ctx, n, comments)
	if err != nil {
		return rr.fail(ctx, err)
	}
	if budget > 0 {
		spent, err := s.ticketSpend(ctx, n, comments)
		if err != nil {
			return rr.fail(ctx, fmt.Errorf("spend of #%d: %w", n, err))
		}
		if spent >= budget {
			return rr.end(ctx, resolveBudget, fmt.Sprintf("💸 **Ticket budget reached**: agents have spent about $%.2f on this ticket and its pull requests, and its budget is $%.2f, so the `%s` agent did not start. %s\n\n%s",
				spent, budget, r.agent.Name, abandoned, s.howToGoOn(resolveVerb, spent, budget)))
		}
		r.budget, r.spentBefore = budget, spent // for the turn-limit resume (resumeGate)
	}
	rr.ranAgent = true
	t := task{fixed("the conflicts and your guidance", "shorten the guidance after the command", resolveTask(s.Repo, base, head, rr.conflicts, rr.cmd))}
	out, err := r.resolveAndCheck(ctx, t, gitops.MergeResult{Conflicts: rr.conflicts}, false)
	if err != nil {
		return rr.failRun(ctx, err)
	}
	if out.question != nil {
		return rr.asked(ctx, *out.question)
	}
	edited, err := work.Edited(ctx)
	if err != nil {
		return rr.fail(ctx, err)
	}
	var other []string
	for _, p := range edited {
		if _, ci := r.ci[p]; !ci && !slices.Contains(rr.conflicts, p) {
			other = append(other, p)
		}
	}
	sha, err := work.Commit(ctx, rr.message())
	if err != nil {
		return rr.fail(ctx, err)
	}
	if err := r.push(ctx, head, sha); err != nil {
		return rr.failRun(ctx, err)
	}
	note := ""
	if len(r.ci) > 0 {
		handoff := ciSection(r.ci, ciNotInDiff, fmt.Sprintf("on the branch `%s`, before you merge", head))
		if _, err := s.T.Comment(ctx, rr.pr.Number, handoff+"\n\n"+r.closing(usage.OK)); err != nil {
			s.Log.Error("cannot hand the CI changes over", "issue", n, "pull", rr.pr.Number, "error", err)
			note = ciNote(r.ci, "the report below, since the comment on "+rr.pr.URL+" failed") + "\n\n" + handoff
		} else {
			note = ciNote(r.ci, "a comment on "+rr.pr.URL)
		}
	}
	return rr.end(ctx, resolveResolved, rr.report(sha, out, other, note))
}

// resolveTask is the agent's prompt: the merge, and nothing else (FR-9).
func resolveTask(repo, base, head string, conflicts []string, cmd Command) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Resolve the conflicts of a merge in the repository %s. The repository is checked out in the current directory, on the branch `%s`.\n\n", repo, head)
	fmt.Fprintf(&b, "## Merge conflicts\n\nThe engine merged `%s`, the base of the pull request, into `%s`, and the merge conflicts in: %s.\nThe merge is in progress, with conflict markers in those files. This is the whole task:\n\n", base, head, quoteAll(conflicts))
	b.WriteString("- Resolve each conflict, keeping the intent of both sides, and remove every marker (`<<<<<<<`, `=======`, `>>>>>>>`).\n")
	b.WriteString("- Change nothing else, except what the project's checks require after the merge (a test the merge broke, for example).\n")
	b.WriteString("- Do not run git commands: the engine commits the merge and pushes it.\n")
	if g := strings.TrimSpace(cmd.Args); g != "" {
		fmt.Fprintf(&b, "\n## Guidance from @%s\n\n%s\n", cmd.Author, g)
	}
	b.WriteString("\n## Report\n\nThis report replaces the `COMMIT:` report of your instructions: write no `COMMIT:` line, the engine writes the merge's message. Finish with one line per conflicting file, `<path>: <how you resolved it>`, then the other files you changed and why. If a conflict needs a decision only a person can make, end with a `NEEDS_INPUT:` line that asks it instead.\n")
	return b.String()
}

// resolutions reads the agent's report: the line that starts with each conflicting path (`<path>:
// <how>`), and the rest of the text.
func resolutions(report string, conflicts []string) (map[string]string, string) {
	found := map[string]string{}
	var rest []string
	for _, line := range strings.Split(unwrapFence(report), "\n") {
		l := strings.TrimSpace(line)
		l = strings.TrimSpace(strings.TrimLeft(l, "-*•"))
		if i := strings.Index(l, ":"); i > 0 {
			p := strings.Trim(l[:i], "`* ")
			if slices.Contains(conflicts, p) && found[p] == "" {
				found[p] = strings.TrimSpace(strings.Trim(l[i+1:], "`* "))
				continue
			}
		}
		rest = append(rest, line)
	}
	return found, strings.TrimSpace(strings.Join(rest, "\n"))
}

// report is the text of a resolved merge (FR-12).
func (rr *resolveRun) report(sha string, out attemptOutcome, other []string, ciNote string) string {
	r, s := rr.run, rr.run.s
	var b strings.Builder
	fmt.Fprintf(&b, "✅ **Merged `%s` into `%s`** (pull request #%d) in `%s`, with the conflicts resolved by the `%s` agent. The ticket stays in **%s**, and no review round is counted.\n\n",
		rr.pr.Base, rr.pr.Head, rr.pr.Number, sha, r.agent.Name, r.state.Column)
	first := out.first
	if first == "" {
		first = out.text
	}
	how, rest := resolutions(first, rr.conflicts)
	b.WriteString("**Conflicting files**\n\n")
	for _, p := range rr.conflicts {
		h := how[p]
		switch {
		case r.ci[p] != "":
			h = "the base's version is kept: the agent's resolution changes a CI file, so it is handed over as a patch (see below)"
		case h == "":
			h = "not described by the agent"
		}
		fmt.Fprintf(&b, "- `%s`: %s\n", p, h)
	}
	b.WriteString("\n**Other files the agent changed:** ")
	if len(other) == 0 {
		b.WriteString("none.\n")
	} else {
		b.WriteString(quoteAll(other) + ".\n")
	}
	b.WriteString("\n**Checks:** ")
	if checks := s.States.Project.Checks; len(checks) == 0 {
		b.WriteString("the repository has no project check.\n")
	} else {
		passed := make([]string, len(checks))
		for i, c := range checks {
			passed[i] = "`" + c + "` passed"
		}
		b.WriteString(strings.Join(passed, ", ") + ".")
		if out.lastFailed != "" {
			fmt.Fprintf(&b, " `%s` failed on the first attempt, and the agent fixed it.", out.lastFailed)
		}
		b.WriteString("\n")
	}
	if fix := strings.TrimSpace(out.text); out.lastFailed != "" && out.text != first && fix != "" {
		rest = strings.TrimSpace(rest + "\n\n**The fix the check required:** " + unwrapFence(fix))
	}
	if rest != "" {
		fmt.Fprintf(&b, "\n<details><summary>The agent's other notes</summary>\n\n%s\n\n</details>\n", rest)
	}
	if ciNote != "" {
		fmt.Fprintf(&b, "\n> ⚠️ %s\n", ciNote)
	}
	return b.String()
}

// asked ends a run whose agent asked a question (EC-13): the command has no question round, so the
// answer comes as guidance after the command.
func (rr *resolveRun) asked(ctx context.Context, q agentQuestion) error {
	text := q.Text
	if q.Context != "" {
		text += "\n\n**What the agent found:**\n\n" + clip(q.Context, questionContextLimit)
	}
	return rr.end(ctx, resolveQuestion, fmt.Sprintf("❓ **The `%s` agent asked a question** instead of resolving the conflicts of the merge of `%s` into `%s` (in %s). Nothing was pushed: `%s` is as it was.\n\n%s\n\nTo go on, post `/ai resolve-conflicts <your answer>`: the text after the command reaches the agent as guidance.",
		rr.run.agent.Name, rr.pr.Base, rr.pr.Head, quoteAll(rr.conflicts), rr.pr.Head, text))
}

// failRun ends a run the agent's loop or the push ended with an error.
func (rr *resolveRun) failRun(ctx context.Context, err error) error {
	r, s := rr.run, rr.run.s
	rr.err = err
	head, base := rr.pr.Head, rr.pr.Base
	var jd *jobDeadlineError
	switch {
	case r.kept != nil:
		k := r.kept
		what := fmt.Sprintf("`%s` moved during the run", k.branch)
		if len(k.conflicts) > 0 {
			what += fmt.Sprintf(", and merging what it gained conflicts in %s", quoteAll(k.conflicts))
		}
		next := ", or post `/ai resolve-conflicts` again."
		if agent.CannotStart(err) {
			s.Log.Error("resolve-conflicts failed: the agent cannot start, its merge is kept", "issue", r.is.Number, "agent", r.agent.Name, "branch", k.kept, "error", err)
			next = ".\n\n" + cannotStartAdvice(err, "post `/ai resolve-conflicts` again")
		}
		return rr.end(ctx, resolveFailed, fmt.Sprintf("❌ **`/ai resolve-conflicts` failed:** %s\n\n> ⚠️ %s. The merge of `%s`, with the conflicts in %s resolved, is kept on the branch `%s`, not on `%s`, so it is not lost. Merge `%s` into `%s` by hand%s",
			oneLine(err.Error()), what, base, quoteAll(rr.conflicts), k.kept, k.branch, k.kept, k.branch, next))
	}
	if lim, ok := agent.UsageLimit(err); ok {
		return rr.deferRun(ctx, lim)
	}
	switch {
	case errors.Is(err, errStopped):
		return rr.end(ctx, resolveStopped, fmt.Sprintf("⏹️ `/ai resolve-conflicts` was stopped (`ai/paused`): the agent's work was discarded, and nothing was pushed or posted. `%s` is as it was. Comment `/ai resume`, then post `/ai resolve-conflicts` again.", head))
	case errors.As(err, &jd):
		s.logJobStop("resolve-conflicts stopped: the job's time ran out", r.is.Number, r.agent.Name)
		return rr.end(ctx, resolveFailed, fmt.Sprintf("⏱️ **The job ran out of time** (job timeout %s): the `%s` agent was stopped, its work was discarded, and nothing was pushed. `%s` is as it was. Post `/ai resolve-conflicts` again.", s.JobTimeout, r.agent.Name, head))
	case errors.Is(err, gitops.ErrPushRefused) || workflowsDenied(err):
		return rr.refused(ctx, err)
	case agent.CannotStart(err):
		s.Log.Error("resolve-conflicts failed: the agent cannot start", "issue", r.is.Number, "agent", r.agent.Name, "error", err)
		return rr.end(ctx, resolveFailed, fmt.Sprintf("❌ **`/ai resolve-conflicts` failed:** %s\n\nNothing was pushed: `%s` is as it was. You can merge `%s` into `%s` by hand.\n\n%s\n\n[Run log](%s).",
			oneLine(err.Error()), head, base, head, cannotStartAdvice(err, "post `/ai resolve-conflicts` again"), s.RunURL))
	}
	return rr.end(ctx, resolveFailed, fmt.Sprintf("❌ **`/ai resolve-conflicts` failed:** %s\n\nNothing was pushed: `%s` is as it was. Post `/ai resolve-conflicts <guidance>` again, with what the agent should do differently after the command, or merge `%s` into `%s` by hand. [Run log](%s).",
		err.Error(), head, base, head, s.RunURL))
}

// deferRun ends a run the usage limit stopped, or the gate held (FR-6): nothing was pushed, the ticket
// gets ai/deferred, and the report becomes the deferral comment, whose marker names the command and the
// label it puts back, so the command runs again once the limit resets (resumeCommand). On a ticket that
// already waits for a reset, the report asks to post the command again after it instead (TD-2).
func (rr *resolveRun) deferRun(ctx context.Context, lim *agent.UsageLimitError) error {
	r, s, n := rr.run, rr.run.s, rr.run.is.Number
	entry, ok, waiting := s.commandDeferral(ctx, r.is)
	if !ok {
		rr.ranAgent = limitSpent(lim, r.spent)
		return rr.end(ctx, resolveFailed, limitReply(r.agent.Name, resolveVerb, lim, waiting))
	}
	if err := s.States.Work.Discard(ctx); err != nil {
		s.Log.Error("cannot reset the working tree after /ai resolve-conflicts", "issue", n, "error", err)
	}
	s.Log.Warn("resolve-conflicts", "issue", n, "branch", rr.pr.Head, "base", rr.pr.Base, "conflicts", rr.conflicts, "outcome", "deferred")
	body := s.deferralBody(r.agent.Name, lim) + fmt.Sprintf("\n\nNothing was pushed: `%s` is as it was.", rr.pr.Head)
	if len(r.ci) > 0 {
		body += "\n\n" + ciSection(r.ci, "The command stopped before it pushed, so they are kept here", fmt.Sprintf("on the branch `%s`", rr.pr.Head))
	}
	if limitSpent(lim, r.spent) {
		body += "\n\n" + r.deferredClosing(lim.ResetAt)
	}
	s.deferTicket(ctx, n, lim)
	return s.finishRun(ctx, n, r.claim.ID, replyBody(rr.cmd, body)+"\n"+commandDeferralMarker(lim, rr.cmd, entry, rr.label))
}

// refused ends a run whose push the platform refused (EC-10): protection, or on GitHub a workflow
// file the App may not change.
func (rr *resolveRun) refused(ctx context.Context, err error) error {
	head, base := rr.pr.Head, rr.pr.Base
	why := fmt.Sprintf("the platform refused the push to `%s`: %s", head, oneLine(err.Error()))
	if workflowsDenied(err) {
		why = fmt.Sprintf("the platform refused the push to `%s`: `%s` changes a workflow file, which the App the harness acts as can push only with the **Workflows** permission (read and write). See `docs/onboarding.md`", head, base)
	}
	return rr.end(ctx, resolveFailed, fmt.Sprintf("❌ **`/ai resolve-conflicts` failed:** %s.\n\nNothing was pushed: `%s` is as it was. Merge `%s` into `%s` by hand.", why, head, base, head))
}

// fail ends the command on an error of the engine, the forge or git.
func (rr *resolveRun) fail(ctx context.Context, err error) error {
	rr.err = err
	return rr.end(ctx, resolveFailed, fmt.Sprintf("❌ **`/ai resolve-conflicts` failed:** %s\n\n`%s` is as it was. [Run log](%s). Post `/ai resolve-conflicts` again, or merge `%s` into `%s` by hand.",
		oneLine(err.Error()), rr.pr.Head, rr.run.s.RunURL, rr.pr.Base, rr.pr.Head))
}

// end is every ending once the command started: it discards the tree, logs the outcome, puts the
// ticket's ai/* label back and writes the report on the ticket (FR-16, FR-27).
func (rr *resolveRun) end(ctx context.Context, outcome, text string) error {
	r, s, n := rr.run, rr.run.s, rr.run.is.Number
	if err := s.States.Work.Discard(ctx); err != nil {
		s.Log.Error("cannot reset the working tree after /ai resolve-conflicts", "issue", n, "error", err)
	}
	level := slog.LevelInfo
	ok := outcome == resolveUpToDate || outcome == resolveClean || outcome == resolveResolved
	if !ok {
		level = slog.LevelWarn
	}
	s.Log.Log(ctx, level, "resolve-conflicts", "issue", n, "branch", rr.pr.Head, "base", rr.pr.Base, "conflicts", rr.conflicts, "outcome", outcome)
	s.setAgentLabel(ctx, n, rr.label)
	body := text
	if !ok && len(r.ci) > 0 {
		body += "\n\n" + ciSection(r.ci, "The command stopped before it pushed, so they are kept here", fmt.Sprintf("on the branch `%s`", rr.pr.Head))
	}
	if rr.ranAgent {
		if outcome == resolveFailed {
			body += "\n\n" + r.failedClosing(rr.err)
		} else {
			body += "\n\n" + r.closing(usage.OK)
		}
	}
	return s.finishRun(ctx, n, r.claim.ID, replyBody(rr.cmd, body))
}
