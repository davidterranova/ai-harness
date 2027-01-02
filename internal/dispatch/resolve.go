package dispatch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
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
//
// A pull request linked to no ticket is a context of its own (#420, resolveRun.own): the command's
// reply on it is the placeholder and the report, its own labels and budget guard the run, and no text
// names a ticket or a state. The engine pushes only to a head in the repository that is not its
// default branch, and on a pull request a person opened, only for its author or a writer.

const resolveVerb = "resolve-conflicts"

// resolveQuestionFmt marks the report of a run that ended with a question, with its pull request and the
// latest head and tip of the base whose merge is known to conflict: the reviewer waits for the answer while
// the pull request conflicts (conflictAsked, #786). resolveOverFmt marks the report of a later run that
// found the branch up to date, which ends the wait.
const (
	resolveQuestionFmt = "<!-- ai-harness:resolve-question pull=%d head=%s tip=%s -->"
	resolveOverFmt     = "<!-- ai-harness:resolve-question pull=%d over -->"
)

// resolveQuestionRe captures the pull request, then `over` or the head and the tip.
var resolveQuestionRe = regexp.MustCompile(`<!-- ai-harness:resolve-question pull=(\d+) (?:(over)|head=(\S*) tip=(\S*)) -->`)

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
	onPull bool // the command was written on the pull request of a ticket, and is reported on the ticket
	// own is set for a pull request linked to no ticket, which is the run's context of its own (#420):
	// run.is is the pull request, with no workflow and no state, the report is the command's reply,
	// and nothing names a ticket.
	own bool
	// label is the ai/* label the ticket had before the command, put back when it ends (FR-16).
	label     string
	conflicts []string
	// merging is the merge in progress the agent works on, whose files in conflict are conflicts.
	merging gitops.MergeResult
	// earlier is the newest record of a stopped run of the pull request (#814), nil for none. settled is set
	// when the pull request's branch already contains the base commit it merged. continued is set when this
	// run goes on from the work it kept, unused says why it does not, and taken are the conflicts that work
	// had resolved.
	earlier   *partialRecord
	settled   bool
	continued bool
	unused    string
	taken     []string
	// before is the working tree before the first agent call (WorkTree), and commit the merge once committed.
	before, commit string
	// partial is the record of this run's own stop by a time limit, and lost why it kept no new work.
	partial *partialRecord
	lost    string
	// conflicted is the head whose merge with the base conflicts, and baseTip the base's tip, read just
	// before the merge fetched it; each is "" when it cannot be read.
	conflicted, baseTip string
	ranAgent            bool
	// err is what the command failed with, when an error ended it: the cause of the agent run's record.
	err error
	// pushed is the commit the branch points to after the command's push, "" when nothing was pushed
	// or it cannot be read: the report records it as the engine's head (TD-1 of #557).
	pushed string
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
		attrs := []any{"issue", number, "author", cmd.Author, "reason", why}
		if rr != nil && rr.pr.Number != 0 {
			attrs = append(attrs, "pull", rr.pr.Number)
		}
		s.Log.Info("refused /ai resolve-conflicts", attrs...)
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
		if why, err := s.resolvablePull(ctx, p, cmd); why != "" || err != nil {
			return &resolveRun{pr: p}, why, err
		}
		ticket, linked := LinkedIssue(p)
		if !linked {
			return s.ownPullTarget(ctx, is, p, cmd)
		}
		if is, err = s.T.GetIssue(ctx, ticket); err != nil {
			return nil, "", fmt.Errorf("get issue #%d: %w", ticket, err)
		}
		pr = p
	}
	// refused carries the pull request, when known, for the refusal's log.
	refused := &resolveRun{pr: pr}
	if !is.Open {
		return refused, fmt.Sprintf("Ticket #%d is closed: there is nothing to bring up to date.", is.Number), nil
	}
	w, st, ok := s.currentState(is)
	if !ok {
		return refused, fmt.Sprintf("Ticket #%d has no workflow state the harness knows, so `/ai resolve-conflicts` does not run on it.", is.Number), nil
	}
	if !nextactions.ReviewsWork(w, st) {
		return refused, wrongStateReply(is, st.Column, implements(st), startsWork(w, st), inSplit(w, st)), nil
	}
	switch {
	case s.heldByOther(is):
		return refused, fmt.Sprintf("An agent is working on ticket #%d. Post `/ai resolve-conflicts` again once its report is in.", is.Number), nil
	case is.HasLabel(labelPaused):
		return refused, fmt.Sprintf("Ticket #%d is paused: `/ai resume` it first.", is.Number), nil
	}
	if !onPull {
		var why string
		if pr, why, err = s.ticketPull(ctx, is.Number); why != "" || err != nil {
			return nil, why, err
		}
		if why, err := s.resolvablePull(ctx, pr, cmd); why != "" || err != nil {
			return &resolveRun{pr: pr}, why, err
		}
	}
	back, _ := w.ReworkTarget(st)
	comments, err := s.T.ListComments(ctx, is.Number)
	if err != nil {
		return nil, "", fmt.Errorf("list comments of #%d: %w", is.Number, err)
	}
	policy, err := s.ticketPolicy(ctx, is.Number, comments)
	if err != nil {
		return nil, "", err
	}
	a, err := s.agentFor(back.OnEnter, policy)
	if err != nil {
		return nil, "", err
	}
	// The flags' model and effort are for this run only, never recorded: the command leaves no run
	// record, so a recorded override would be taken up by the next state run (pendingOverride).
	r := &stateRun{s: s, is: is, w: w, state: st, agent: cmd.Override.apply(a), comments: comments}
	return &resolveRun{run: r, cmd: cmd, pr: pr, onPull: onPull}, "", nil
}

// resolvablePull checks that the engine may push to a pull request's head (#420): a branch of the
// repository that is not its default branch, and, on a pull request the harness did not open, a
// command from its author or from a user with write access. why is the refusal.
func (s *Service) resolvablePull(ctx context.Context, pr forge.PullRequest, cmd Command) (why string, err error) {
	byHand := fmt.Sprintf("Merge `%s` into `%s` by hand.", pr.Base, pr.Head)
	switch {
	case pr.Fork && pr.HeadRepo != "":
		return fmt.Sprintf("The branch `%s` of pull request #%d is in the fork `%s`, and the harness pushes only to branches of this repository. %s", pr.Head, pr.Number, pr.HeadRepo, byHand), nil
	case pr.Fork:
		return fmt.Sprintf("The branch `%s` of pull request #%d is in a fork that no longer exists, and the harness pushes only to branches of this repository. %s", pr.Head, pr.Number, byHand), nil
	}
	trunk, err := s.T.DefaultBranch(ctx)
	if err != nil {
		return "", fmt.Errorf("default branch: %w", err)
	}
	if pr.Head == trunk {
		return fmt.Sprintf("The branch of pull request #%d is `%s`, the repository's default branch: `/ai resolve-conflicts` does not push a merge onto it. %s", pr.Number, trunk, byHand), nil
	}
	if s.isBot(pr.Author) || strings.EqualFold(cmd.Author, pr.Author) {
		return "", nil
	}
	ok, err := s.mayWrite(ctx, cmd.Author)
	if err != nil || ok {
		return "", err
	}
	return fmt.Sprintf("Pull request #%d was opened by @%s: on a pull request the harness did not open, `/ai resolve-conflicts` takes the command from its author or from a user with write access to the repository, and the harness cannot see that @%s has it.", pr.Number, pr.Author, cmd.Author), nil
}

// ticketPull is the pull request the command brings up to date when it is posted on a ticket
// (FR-16): the open ai/<n>-… pull request the harness opened, else the one open linked pull request.
// why refuses none, or several with no harness's one among them.
func (s *Service) ticketPull(ctx context.Context, ticket int64) (pr forge.PullRequest, why string, err error) {
	prs, err := s.T.ListPullRequests(ctx)
	if err != nil {
		return forge.PullRequest{}, "", fmt.Errorf("list open pull requests: %w", err)
	}
	var linked []forge.PullRequest
	for _, p := range prs {
		if n, ok := LinkedIssue(p); !ok || n != ticket {
			continue
		}
		if s.isBot(p.Author) && strings.HasPrefix(p.Head, fmt.Sprintf("ai/%d-", ticket)) && !p.Fork {
			return p, "", nil
		}
		linked = append(linked, p)
	}
	switch len(linked) {
	case 0:
		return forge.PullRequest{}, fmt.Sprintf("Ticket #%d has no open pull request: there is nothing to bring up to date.", ticket), nil
	case 1:
		return linked[0], "", nil
	}
	names := make([]string, len(linked))
	for i, p := range linked {
		names[i] = fmt.Sprintf("#%d", p.Number)
	}
	return forge.PullRequest{}, fmt.Sprintf("Ticket #%d has %d open pull requests (%s) and none is the harness's `ai/%d-…` one. Post `/ai resolve-conflicts` on the pull request to bring up to date.", ticket, len(linked), strings.Join(names, ", "), ticket), nil
}

// ownPullTarget checks a pull request linked to no ticket, which is the command's context of its own
// (FR-3, FR-4): its ai/* labels decline the command as a ticket's do.
func (s *Service) ownPullTarget(ctx context.Context, is forge.Issue, pr forge.PullRequest, cmd Command) (*resolveRun, string, error) {
	switch {
	case is.HasLabel(labelWorking):
		return &resolveRun{pr: pr}, fmt.Sprintf("An agent is working on pull request #%d. Post `/ai resolve-conflicts` again once its report is in.", pr.Number), nil
	case is.HasLabel(labelPaused):
		return &resolveRun{pr: pr}, fmt.Sprintf("Pull request #%d is paused: `/ai resume` it first.", pr.Number), nil
	}
	a, err := s.pullAgent()
	if err != nil {
		return nil, "", err
	}
	comments, err := s.T.ListComments(ctx, is.Number)
	if err != nil {
		return nil, "", fmt.Errorf("list comments of #%d: %w", is.Number, err)
	}
	r := &stateRun{s: s, is: is, agent: cmd.Override.apply(a), comments: comments}
	return &resolveRun{run: r, cmd: cmd, pr: pr, own: true}, "", nil
}

// pullAgent is the agent that resolves a pull request linked to no ticket (A-3): the implementer with
// the hook of the state that the first review state whose rework goes to the implementer sends work
// back to, in the pinned version of the default workflow; else the implementer as configured.
func (s *Service) pullAgent() (agent.Agent, error) {
	ref, _ := s.States.Project.Pin(s.States.Project.DefaultWorkflow)
	if w, ok := s.States.Catalog.Get(ref); ok {
		for _, st := range w.States {
			if nextactions.ReviewsWork(w, st) {
				back, _ := w.ReworkTarget(st)
				return s.agentFor(back.OnEnter, s.repoPolicy())
			}
		}
	}
	return s.agentFor(&workflow.Hook{Agent: nextactions.Implementer}, s.repoPolicy())
}

// wrongStateReply says which step applies to a ticket in a state the command does not run in (FR-4).
func wrongStateReply(is forge.Issue, column string, implemented, startable, split bool) string {
	switch {
	case implemented && nextactions.BeforeQueue(is).HasLabel(labelNeedsInput):
		return fmt.Sprintf("Ticket #%d is in **%s**, where the implementer waits for an answer: reply to its question in a plain comment. Its next run merges the base into the branch and resolves the conflicts.", is.Number, column)
	case implemented:
		return fmt.Sprintf("Ticket #%d is in **%s**, where the implementer works: comment `/ai retry`. Its run merges the base into the branch and resolves the conflicts.", is.Number, column)
	case startable:
		return fmt.Sprintf("Ticket #%d is in **%s**: comment `/ai start` to have the implementer work on it.", is.Number, column)
	case split:
		return fmt.Sprintf("Ticket #%d is split (**%s**): meanwhile, the engine merges the trunk into its parent branch only when it opens a fix part (from `feature@8`) or starts a part whose blocker's work is on the trunk and missing there. Post `/ai resolve-conflicts` on a part in review instead.", is.Number, column)
	}
	return fmt.Sprintf("`/ai resolve-conflicts` works on a ticket in review whose rework goes to the implementer, and ticket #%d is in **%s**.", is.Number, column)
}

// start puts the report's placeholder on the ticket and marks the ticket ai/working. Until it
// returns, a failure leaves the command pending; from then on, every ending is a report (end).
func (rr *resolveRun) start(ctx context.Context, claim forge.Comment) error {
	r, s := rr.run, rr.run.s
	asked := fmt.Sprintf("as @%s asked", rr.cmd.Author)
	if rr.cmd.auto != nil {
		asked = "as the engine started it"
	}
	placeholder := fmt.Sprintf("%s The `%s` agent's `/ai resolve-conflicts` brings `%s` up to date with `%s` (pull request #%d), %s. This comment will be replaced by the report. [Run log](%s)\n\n%s\n\n%s",
		claimPrefix, r.agent.Name, rr.pr.Head, rr.pr.Base, rr.pr.Number, asked, s.RunURL, s.claimDetails(r.agent, commandAfterCancel(rr.cmd.Verb)), rr.cmd.marker())
	if rr.cmd.auto != nil {
		// The 🤖 line after the prefix, which the sweep reads the claim by (FR-11).
		placeholder = strings.Replace(placeholder, "\n\n"+rr.cmd.marker(), "\n\n"+rr.cmd.auto.line()+"\n\n"+rr.cmd.marker(), 1)
	}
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
		// An automatic run starts only on a ticket with none of them, but the transient ai/deferred of a
		// hand-off (TD-1 of #569), which is never put back.
		if nextactions.BeforeQueue(r.is).HasLabel(l) && rr.cmd.auto == nil {
			rr.label = l
			break
		}
	}
	if s.setAgentLabel(ctx, r.is.Number, labelWorking) {
		s.hold(r.is, r.comments, r.claim.ID, false)
	}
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

// stays is the sentence of a report that says the ticket did not move; none in the pull request's
// own context, which has no ticket and no state (FR-9).
func (rr *resolveRun) stays() string {
	if rr.own {
		return ""
	}
	return fmt.Sprintf(" The ticket stays in **%s**, and no review round is counted.", rr.run.state.Column)
}

// logAttrs are the fields of the run's logs: the pull request, and the ticket in its context (NFR-4).
func (rr *resolveRun) logAttrs(more ...any) []any {
	attrs := []any{"pull", rr.pr.Number}
	if !rr.own {
		attrs = []any{"issue", rr.run.is.Number}
	}
	attrs = append(attrs, more...)
	if !rr.own {
		attrs = append(attrs, "pull", rr.pr.Number)
	}
	if a := rr.cmd.auto; a != nil { // the engine's run names its tip and its agent (NFR-5 of #569)
		attrs = append(attrs, "tip", a.tip, "auto", true)
		if !hasLogKey(more, "agent") {
			attrs = append(attrs, "agent", implementerAgent)
		}
	}
	return attrs
}

// hasLogKey reports whether the key/value pairs of a log call hold the key.
func hasLogKey(attrs []any, key string) bool {
	for i := 0; i < len(attrs); i += 2 {
		if k, ok := attrs[i].(string); ok && k == key {
			return true
		}
	}
	return false
}

// ciSection is the handoff of the run's CI changes, applied by hand on a pull request the harness
// did not open (FR-13).
func (rr *resolveRun) ciSection(status, where string) string {
	return ciSectionFor(rr.run.ci, status, where, rr.run.s.isBot(rr.pr.Author))
}

// execute records the budget the command asked for, then merges.
func (rr *resolveRun) execute(ctx context.Context) error {
	r, s := rr.run, rr.run.s
	if rr.cmd.Override.Budget > 0 {
		c := rr.cmd
		c.Override = Override{Budget: c.Override.Budget}
		noun := "ticket"
		if rr.own {
			noun = "pull request"
		}
		if _, err := s.announceOverrideFor(ctx, r.is.Number, c, r.agent.Name, noun); err != nil {
			return rr.fail(ctx, err)
		}
	}
	return rr.merge(ctx)
}

// message is the merge commit's message (A-10).
func (rr *resolveRun) message() string {
	if a := rr.cmd.auto; a != nil {
		return fmt.Sprintf("Merge %s into %s\n\nRequested by the engine (autonomy: auto, %s at %s)\nRefs #%d", rr.pr.Base, rr.pr.Head, a.base, shortSHA(a.tip), rr.run.is.Number)
	}
	return fmt.Sprintf("Merge %s into %s\n\nRequested by @%s\nRefs #%d", rr.pr.Base, rr.pr.Head, rr.cmd.Author, rr.run.is.Number)
}

// merge merges the base into the pull request's branch. A clean merge is pushed, never forced; when
// the push is rejected because the branch moved, the merge starts again from the new tip, up to
// maxPushes pushes (FR-21). A conflict goes to the agent (resolve).
func (rr *resolveRun) merge(ctx context.Context) error {
	s, work := rr.run.s, rr.run.s.States.Work
	head, base := rr.pr.Head, rr.pr.Base
	ctx = WithBase(ctx, base)
	for push := 1; ; push++ {
		if err := work.Discard(ctx); err != nil {
			return rr.fail(ctx, err)
		}
		// Read before the fetch: a base that moves in between then counts as moved, and a trial merge
		// checks it (conflictStays). A base that is gone is told below.
		tip, err := s.T.BranchHead(ctx, base)
		if err != nil && !errors.Is(err, forge.ErrNotFound) {
			s.Log.Warn("cannot read the tip of the base: a question will not name it", rr.logAttrs("base", base, "error", err)...)
		}
		rr.baseTip = tip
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
		if err := rr.readEarlier(ctx); err != nil {
			return rr.fail(ctx, err)
		}
		m, err := work.MergeBaseAs(ctx, head, base, rr.message())
		if err != nil {
			return rr.fail(ctx, fmt.Errorf("merge %s into %s: %w", base, head, err))
		}
		switch {
		case len(m.Conflicts) > 0:
			rr.conflicts, rr.merging = m.Conflicts, m
			// A conflicting merge makes no commit: HEAD is still the pull request's head.
			if rr.conflicted, err = work.HeadCommit(ctx); err != nil {
				s.Log.Warn("cannot read the conflicting head: a question will not name it", rr.logAttrs("error", err)...)
				rr.conflicted = ""
			}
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
			rr.pushed = sha
			return rr.end(ctx, resolveClean, fmt.Sprintf("✅ Merged `%s` into `%s` in `%s`, without conflicts and with no agent run.%s", base, head, sha, rr.stays()))
		case errors.Is(err, gitops.ErrPushRefused) || workflowsDenied(err):
			return rr.refused(ctx, err)
		case !gitops.Rejected(err):
			return rr.fail(ctx, fmt.Errorf("push %s: %w", head, err))
		case push == maxPushes:
			return rr.end(ctx, resolveFailed, fmt.Sprintf("❌ `%s` kept moving: the push of the merge was rejected %d times. Nothing was pushed. Post `/ai resolve-conflicts` again.", head, push))
		}
		s.Log.Warn("push rejected: the branch moved, merging its base into the new tip", rr.logAttrs("branch", head, "base", base, "attempt", push, "error", err)...)
	}
}

// resolve has the implementer resolve the conflicts of the merge, then commits and pushes it.
func (rr *resolveRun) resolve(ctx context.Context) error {
	r, s, work := rr.run, rr.run.s, rr.run.s.States.Work
	head, base, n := rr.pr.Head, rr.pr.Base, r.is.Number
	abandoned := fmt.Sprintf("The merge of `%s` into `%s`, which conflicts in %s, was abandoned: nothing was pushed, and `%s` is as it was.", base, head, quoteAll(rr.conflicts), head)
	if s.callLimit(r.agent, nil).over() {
		s.logNotStarted("resolve-conflicts not started: the job's time ran out", n, r.agent, nil)
		return rr.end(ctx, resolveFailed, fmt.Sprintf("⏱️ **The job ran out of time** (job timeout %s): the `%s` agent did not start. %s Post `/ai resolve-conflicts` again.", s.JobTimeout, r.agent.Name, abandoned))
	}
	comments, err := s.T.ListComments(ctx, n) // fresh: a `--budget` of this command counts
	if err != nil {
		return rr.fail(ctx, fmt.Errorf("list comments of #%d: %w", n, err))
	}
	subject, err := rr.budgetSubject(ctx)
	if err != nil {
		return rr.fail(ctx, err)
	}
	tb, err := s.ticketBudget(ctx, subject, comments)
	if err != nil {
		return rr.fail(ctx, err)
	}
	var spent float64
	if budget := tb.USD; budget > 0 {
		if spent, err = rr.spend(ctx, comments); err != nil {
			return rr.fail(ctx, fmt.Errorf("spend of #%d: %w", n, err))
		}
		switch {
		case spent >= budget && rr.own:
			return rr.end(ctx, resolveBudget, fmt.Sprintf("💸 **Budget reached**: agents have spent about $%.2f on this pull request, and its budget is $%.2f, so the `%s` agent did not start. %s\n\n%s",
				spent, budget, r.agent.Name, abandoned, s.howToGoOnFor("pull request", resolveVerb, spent, budget, budgetFromRepo)))
		case spent >= budget:
			return rr.end(ctx, resolveBudget, s.ticketBudgetReached(r.agent.Name, resolveVerb, abandoned, spent, tb))
		}
	}
	// For the turn-limit resume (resumeGate), whatever the start budget: a size added during the run
	// counts there (EC-9, EC-10).
	r.budget, r.spentBefore, r.budgetSettled = tb.USD, spent, true
	r.rebudget = budgetAgain(tb.USD, spent,
		func(ctx context.Context) (resolvedBudget, error) {
			subject, err := rr.budgetSubject(ctx)
			if err != nil {
				return resolvedBudget{}, err
			}
			return s.ticketBudget(ctx, subject, comments)
		},
		func(ctx context.Context) (float64, error) {
			sp, err := rr.spend(ctx, comments)
			if err != nil {
				return 0, fmt.Errorf("spend of #%d: %w", n, err)
			}
			return sp, nil
		})
	open, err := rr.continueKept(ctx)
	if err != nil {
		return rr.fail(ctx, err)
	}
	rr.ranAgent = true
	defer func() { s.logMemory(n, r.agent.Name, r.gate) }()
	t := task{fixed("the conflicts and your guidance", "shorten the guidance after the command", resolveTask(s.Repo, base, head, open, rr.earlierTask(open), rr.cmd))}
	out, err := r.resolveAndCheck(ctx, t, rr.merging, false)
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
	r.work.committed = true
	if rr.commit, err = work.HeadCommit(ctx); err != nil {
		return rr.fail(ctx, err)
	}
	if err := r.push(ctx, head, sha); err != nil {
		return rr.failRun(ctx, err)
	}
	// The push may have merged what the branch gained meanwhile: the record names the branch's head.
	if rr.pushed, err = work.HeadCommit(ctx); err != nil {
		s.Log.Warn("cannot read the pushed head: it gets no head record", rr.logAttrs("error", err)...)
		rr.pushed = ""
	}
	note := ""
	if len(r.ci) > 0 {
		byCommand := s.isBot(rr.pr.Author)
		handoff := rr.ciSection(ciNotInDiff, fmt.Sprintf("on the branch `%s`, before you merge", head))
		if posted, err := s.T.Comment(ctx, rr.pr.Number, handoff+"\n\n"+r.closing(usage.OK)); err != nil {
			s.Log.Error("cannot hand the CI changes over", rr.logAttrs("error", err)...)
			note = ciNoteFor(r.ci, "the report below, since the comment on "+rr.pr.URL+" failed", byCommand) + "\n\n" + handoff
		} else {
			s.markReplaced(ctx, r.is.Number, rr.pr, posted)
			note = ciNoteFor(r.ci, "a comment on "+rr.pr.URL, byCommand)
			if hold := s.holdPull(ctx, r.is.Number, rr.pr); hold != "" {
				note += "\n\n> ⚠️ " + hold
			}
		}
	}
	e := rr.report(sha, out, other, note)
	if !rr.own { // else the report is on the pull request itself, and names the unstable checks there
		if n := r.nameUnstable(ctx, rr.pr); n != "" {
			e.CI += fmt.Sprintf("\n> ⚠️ %s\n", n)
		}
	}
	return rr.endWith(ctx, resolveResolved, e)
}

// resolveTask is the agent's prompt: the merge, and nothing else (FR-9). open are the files to resolve,
// none when an earlier run resolved them all, and earlier the section on that run (earlierTask).
func resolveTask(repo, base, head string, open []string, earlier string, cmd Command) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Resolve the conflicts of a merge in the repository %s. The repository is checked out in the current directory, on the branch `%s`.\n\n", repo, head)
	fmt.Fprintf(&b, "## Merge conflicts\n\nThe engine merged `%s`, the base of the pull request, into `%s`, and ", base, head)
	if len(open) == 0 {
		b.WriteString("an earlier run resolved every conflict: the conflicts are resolved but untested.\nThe merge is in progress. This is the whole task:\n\n")
		b.WriteString("- Check the resolutions, and correct one only where it is wrong. Changing no file is fine: the engine then runs the project's checks on the merge as it is.\n")
	} else {
		fmt.Fprintf(&b, "the merge conflicts in: %s.\nThe merge is in progress, with conflict markers in those files. This is the whole task:\n\n", quoteAll(open))
		b.WriteString("- Resolve each conflict, keeping the intent of both sides, and remove every marker (`<<<<<<<`, `=======`, `>>>>>>>`).\n")
	}
	b.WriteString("- Change nothing else, except what the project's checks require after the merge (a test the merge broke, for example).\n")
	b.WriteString("- Do not run git commands: the engine commits the merge and pushes it.\n")
	b.WriteString(earlier)
	if g := strings.TrimSpace(cmd.Args); g != "" {
		fmt.Fprintf(&b, "\n## Guidance from @%s\n\n%s\n", cmd.Author, g)
	}
	b.WriteString("\n## Report\n\nThis report replaces the `COMMIT:` report of your instructions: write no `COMMIT:` line, the engine writes the merge's message. Start it with a `TLDR:` block of at most 5 lines, in the language of the pull request, ended by a blank line: what happened, and what is asked of the reader, each line starting with one mark of the legend and following the rule of your instructions. Then finish with one line per conflicting file, `<path>: <how you resolved it>`, then the other files you changed and why. If a conflict needs a decision only a person can make, end with a `NEEDS_INPUT:` line that asks it instead.\n")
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
func (rr *resolveRun) report(sha string, out attemptOutcome, other []string, ciNote string) runEnding {
	r, s := rr.run, rr.run.s
	var b strings.Builder
	fmt.Fprintf(&b, "✅ **Merged `%s` into `%s`** (pull request #%d) in `%s`, with the conflicts resolved by the `%s` agent.%s\n\n",
		rr.pr.Base, rr.pr.Head, rr.pr.Number, sha, r.agent.Name, rr.stays())
	first := out.first
	if first == "" {
		first = out.text
	}
	tldr, bad := r.reportTLDR(first) // #602: for the comment, not the agent's notes
	_, first = parseTLDR(first)
	how, rest := resolutions(first, rr.conflicts)
	b.WriteString("**Conflicting files**\n\n")
	for _, p := range rr.conflicts {
		h := how[p]
		switch {
		case r.ci[p] != "":
			h = "the base's version is kept: the agent's resolution changes a CI file, so it is handed over as a patch (see below)"
		case h == "" && slices.Contains(rr.taken, p):
			h = "resolved in the partial merge that an earlier run kept"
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
	if bad != "" {
		rest = strings.TrimSpace(bad + "\n\n" + rest)
	}
	if rest != "" {
		fmt.Fprintf(&b, "\n<details><summary>The agent's other notes</summary>\n\n%s\n\n</details>\n", rest)
	}
	v := newReportView(b.String())
	v.TLDR = tldr
	if ciNote != "" { // it may hold the CI handoff section, which stays whole after "Full report" (FR-17)
		v.CI = fmt.Sprintf("\n> ⚠️ %s\n", ciNote)
	}
	return runEnding{reportView: v, fold: true}
}

// asked ends a run whose agent asked a question (EC-13): the command has no question round, so the
// answer comes as guidance after the command.
func (rr *resolveRun) asked(ctx context.Context, q agentQuestion) error {
	text := q.Text
	if q.Context != "" {
		text += "\n\n**What the agent found:**\n\n" + clip(q.Context, questionContextLimit)
	}
	held := ""
	if !rr.own {
		held = " Until the conflicts are resolved, no review starts by itself."
	}
	return rr.endWith(ctx, resolveQuestion, runEnding{reportView: reportView{
		Lead: fmt.Sprintf("❓ **The `%s` agent asked a question** instead of resolving the conflicts of the merge of `%s` into `%s` (in %s). Nothing was pushed: `%s` is as it was.\n\n",
			rr.run.agent.Name, rr.pr.Base, rr.pr.Head, quoteAll(rr.conflicts), rr.pr.Head),
		Full: text,
		CI:   "\n\nTo go on, post `/ai resolve-conflicts <your answer>`: the text after the command reaches the agent as guidance." + held,
	}})
}

// failRun ends a run the agent's loop or the push ended with an error.
func (rr *resolveRun) failRun(ctx context.Context, err error) error {
	r, s := rr.run, rr.run.s
	if endedByTime(err) {
		if stop := rr.keepPartial(ctx, err); stop != nil {
			err = stop
		}
	}
	rr.err = err
	head, base := rr.pr.Head, rr.pr.Base
	switch {
	case r.kept != nil:
		k := r.kept
		what := fmt.Sprintf("`%s` moved during the run", k.branch)
		if len(k.conflicts) > 0 {
			what += fmt.Sprintf(", and merging what it gained conflicts in %s", quoteAll(k.conflicts))
		}
		next := ", or post `/ai resolve-conflicts` again."
		if agent.CannotStart(err) {
			s.Log.Error("resolve-conflicts failed: the agent cannot start, its merge is kept", rr.logAttrs("agent", r.agent.Name, "branch", k.kept, "error", err)...)
			next = ".\n\n" + cannotStartAdvice(err, "post `/ai resolve-conflicts` again")
		}
		if rr.partial != nil {
			next = fmt.Sprintf(", or post `/ai resolve-conflicts` again to continue from it. With what `%s` gained, it is **untested**.%s", k.branch, rr.partial.lastTool())
		}
		return rr.end(ctx, resolveFailed, fmt.Sprintf("❌ **`/ai resolve-conflicts` failed:** %s\n\n> ⚠️ %s. The merge of `%s`, with the conflicts in %s resolved, is kept on the branch `%s`, not on `%s`, so it is not lost. Merge `%s` into `%s` by hand%s",
			oneLine(err.Error()), what, base, quoteAll(rr.conflicts), k.kept, k.branch, k.kept, k.branch, next))
	}
	if lim, ok := agent.UsageLimit(err); ok {
		if rr.own { // no deferral: it is tied to a ticket's stay in a state (FR-12, A-6)
			rr.ranAgent = limitSpent(lim, r.spent)
			return rr.end(ctx, resolveFailed, limitReply(r.agent.Name, resolveVerb, lim, false)+fmt.Sprintf(" Nothing was pushed: `%s` is as it was.", head))
		}
		return rr.deferRun(ctx, lim)
	}
	switch {
	case errors.Is(err, errStopped):
		return rr.end(ctx, resolveStopped, fmt.Sprintf("⏹️ `/ai resolve-conflicts` was stopped (`ai/paused`): the agent's work was discarded, and nothing was pushed or posted. `%s` is as it was. Comment `/ai resume`, then post `/ai resolve-conflicts` again.", head))
	case rr.partial != nil:
		return rr.end(ctx, resolveFailed, rr.stoppedText(err))
	case errors.Is(err, gitops.ErrPushRefused) || workflowsDenied(err):
		return rr.refused(ctx, err)
	case agent.CannotStart(err):
		s.Log.Error("resolve-conflicts failed: the agent cannot start", rr.logAttrs("agent", r.agent.Name, "error", err)...)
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
	s.Log.Warn("resolve-conflicts", rr.logAttrs("branch", rr.pr.Head, "base", rr.pr.Base, "conflicts", rr.conflicts, "outcome", "deferred")...)
	e := runEnding{reportView: reportView{Full: s.deferralBody(r.agent.Name, lim) + fmt.Sprintf("\n\nNothing was pushed: `%s` is as it was.", rr.pr.Head)}}
	if len(r.ci) > 0 {
		e.CI = "\n\n" + rr.ciSection("The command stopped before it pushed, so they are kept here", fmt.Sprintf("on the branch `%s`", rr.pr.Head))
	}
	if limitSpent(lim, r.spent) {
		e.Tail = "\n\n" + r.deferredClosing(lim.ResetAt)
	}
	s.deferTicket(ctx, n, lim)
	return s.finishFitted(ctx, n, r.claim.ID, rr.reply(e, "\n"+commandDeferralMarker(lim, rr.cmd, entry, rr.label)))
}

// reply is the command's reply with the comment e, which names the run's unstable checks and unconfirmed
// failures, and the hidden lines after: fitted to a room in bytes.
func (rr *resolveRun) reply(e runEnding, after string) func(room int) string {
	around := len(replyBody(rr.cmd, "")) + len(after)
	return func(room int) string {
		return replyBody(rr.cmd, e.with(rr.run.gate.checkNotes(), room-around)) + after
	}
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

// end is endWith for a comment that is one text.
func (rr *resolveRun) end(ctx context.Context, outcome, text string) error {
	return rr.endWith(ctx, outcome, runEnding{reportView: reportView{Full: text}})
}

// endWith is every ending once the command started: it discards the tree, logs the outcome, puts the
// ticket's ai/* label back and writes the report on the ticket (FR-16, FR-27).
func (rr *resolveRun) endWith(ctx context.Context, outcome string, e runEnding) error {
	r, s, n := rr.run, rr.run.s, rr.run.is.Number
	if err := s.States.Work.Discard(ctx); err != nil {
		s.Log.Error("cannot reset the working tree after /ai resolve-conflicts", rr.logAttrs("error", err)...)
	}
	level := slog.LevelInfo
	ok := outcome == resolveUpToDate || outcome == resolveClean || outcome == resolveResolved
	if !ok {
		level = slog.LevelWarn
	}
	s.Log.Log(ctx, level, "resolve-conflicts", rr.logAttrs("branch", rr.pr.Head, "base", rr.pr.Base, "conflicts", rr.conflicts, "outcome", outcome)...)
	s.setAgentLabel(ctx, n, rr.label)
	// After the text, and never cut: the note on earlier work and the CI changes, then the footer.
	if note := rr.earlierNote(outcome); note != "" {
		e.Tail += "\n\n" + note
	}
	if !ok && len(r.ci) > 0 {
		e.Tail += "\n\n" + rr.ciSection("The command stopped before it pushed, so they are kept here", fmt.Sprintf("on the branch `%s`", rr.pr.Head))
	}
	if rr.ranAgent {
		if outcome == resolveFailed {
			e.Tail += "\n\n" + r.failedClosing(rr.err)
		} else {
			e.Tail += "\n\n" + r.closing(usage.OK)
		}
	}
	after := ""
	if rr.partial != nil {
		if line, err := rr.partial.line(); err != nil { // the report still goes out
			s.Log.Error("the next run cannot continue from this one", rr.logAttrs("error", err)...)
		} else {
			after += "\n" + line
		}
	}
	if rr.own {
		return s.finishOwn(ctx, n, r.claim.ID, rr.reply(e, after)(maxCommentBody))
	}
	if ok && rr.pushed != "" {
		after += "\n" + headRecordLine(n, rr.pushed, headByResolve)
	}
	if outcome == resolveUpToDate {
		after += "\n" + fmt.Sprintf(resolveOverFmt, rr.pr.Number)
	}
	if outcome == resolveQuestion {
		after += "\n" + fmt.Sprintf(resolveQuestionFmt, rr.pr.Number, strings.ToLower(rr.conflicted), strings.ToLower(rr.baseTip))
		// The label needs/you and the block that finishRun builds read whether the reviewer waits from the
		// ticket's comments, so the report holds the mark before. finishRun reports a claim it cannot check.
		if lost, err := s.claimSwept(ctx, n, r.claim.ID); err == nil && !lost {
			if err := s.T.EditComment(ctx, r.claim.ID, rr.reply(e, after)(maxCommentBody)); err != nil {
				return fmt.Errorf("record the question of /ai resolve-conflicts on #%d: %w", n, err)
			}
		}
	}
	return s.finishFitted(ctx, n, r.claim.ID, rr.reply(e, after))
}

// finishOwn replaces the claim of a run on a pull request linked to no ticket with its report: there
// is no ticket, so no next possible actions block and no cost section (FR-8). A claim the sweep
// rewrote is left as it is, as finishRun does.
func (s *Service) finishOwn(ctx context.Context, pull, commentID int64, body string) error {
	if lost, err := s.claimSwept(ctx, pull, commentID); err != nil {
		s.Log.Warn("cannot tell whether the run was marked lost", "pull", pull, "error", err)
	} else if lost {
		s.Log.Warn("run marked lost: its report is not posted", "pull", pull, "run", s.RunID)
		return nil
	}
	return s.T.EditComment(ctx, commentID, body)
}

// budgetSubject is what the budget check resolves the run's budget for, read now so that an edited
// size counts (FR-5): the ticket, or for a pull request linked to no ticket an issue with no
// description, so no size (EC-8); a pull request's own body never sets a size.
func (rr *resolveRun) budgetSubject(ctx context.Context) (forge.Issue, error) {
	n := rr.run.is.Number
	if rr.own {
		return forge.Issue{Number: n}, nil
	}
	is, err := rr.run.s.T.GetIssue(ctx, n)
	if err != nil {
		return forge.Issue{}, fmt.Errorf("get issue #%d: %w", n, err)
	}
	return is, nil
}

// spend is what the runs done for the run's context spent: the ticket and its pull requests, or the
// pull request of its own (FR-6).
func (rr *resolveRun) spend(ctx context.Context, comments []forge.Comment) (float64, error) {
	if rr.own {
		return rr.run.s.pullSpend(ctx, rr.pr.Number)
	}
	return rr.run.s.ticketSpend(ctx, rr.run.is.Number, comments)
}
