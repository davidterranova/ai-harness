package dispatch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// The automatic `/ai resolve-conflicts` under `auto` (#569): when a part's pull request in review
// conflicts with its parent branch, the engine runs the command's flow by itself, once for each tip of
// the parent branch. The agents job of the ticket runs the pass (AutoResolve, TD-8): it checks every
// condition, makes a trial merge, then claims the run on the ticket with the record of the pull request
// and the tip (TD-4) and runs the shared flow (resolveRun) with the engine as its requester (TD-6).
// `sync-pull` and the reconcile, which cannot run an agent, hand a conflict they find over to an agents
// job (HandOffConflict, TD-1): on Gitea they add ai/deferred and remove it at once, which starts it.

const (
	// autoResolveFmt is the record of an automatic run (TD-4): the pull request, its base and the tip of
	// the base it ran for. Only the bot's comments count.
	autoResolveFmt = "<!-- ai-harness:auto-resolve pull=%d base=%s tip=%s -->"
	// autoResolveLead starts the 🤖 line of an automatic run's placeholder and report (FR-11).
	autoResolveLead = "🤖 **Started by the engine**"
)

var autoResolveRe = regexp.MustCompile(`<!-- ai-harness:auto-resolve pull=(\d+) base=(\S+) tip=(\S+) -->`)

// autoTrigger is what an automatic run is for: the pull request, its head and base, and the base's tip.
type autoTrigger struct {
	pull       int64
	head, base string
	tip        string
}

// record is the hidden marker of the run's claim (TD-4).
func (a autoTrigger) record() string {
	return fmt.Sprintf(autoResolveFmt, a.pull, a.base, strings.ToLower(a.tip))
}

// line is the 🤖 line (FR-11, TD-6): who started the run, for which tip, and how to steer it.
func (a autoTrigger) line() string {
	head := fmt.Sprintf("pull request #%d", a.pull)
	if a.head != "" {
		head = "`" + a.head + "`"
	}
	return fmt.Sprintf("%s (`autonomy: auto`): `%s` moved to `%s` and conflicts with %s. To steer: `/ai resolve-conflicts <guidance>`, `/ai stop`, or `--autonomy guided` on your next command.",
		autoResolveLead, a.base, shortSHA(a.tip), head)
}

// autoRecorded is the oldest of the bot's comments that records an automatic run for the pull
// request and the tip of its base.
func autoRecorded(comments []forge.Comment, bot string, a autoTrigger) (forge.Comment, bool) {
	for _, c := range comments { // oldest first
		if c.Author != bot {
			continue
		}
		for _, m := range autoResolveRe.FindAllStringSubmatch(c.Body, -1) {
			if m[1] == fmt.Sprint(a.pull) && m[2] == a.base && strings.EqualFold(m[3], a.tip) {
				return c, true
			}
		}
	}
	return forge.Comment{}, false
}

// The conditions of TD-5 that are logged, as the "condition" field (NFR-5).
const (
	condLevel    = "level not auto"
	condState    = "not in a state that reviews work"
	condScope    = "pull request not in scope"
	condRecorded = "tip already recorded"
	condUpToDate = "up to date"
	condBudget   = "budget reached"
	condPaused   = "HARNESS_PAUSED"
	condJobTime  = "too little job time"
)

// autoResolvePull is the part's pull request the automatic run is for, when the ticket is in scope
// (TD-5): in a state that reviews work, under `auto`, a part whose harness pull request (bot author,
// `ai/<n>-…` head, not a fork, head not the default branch) has its parent branch as base. why says
// what puts it out of scope.
func (s *Service) autoResolvePull(ctx context.Context, is forge.Issue, comments []forge.Comment) (pr forge.PullRequest, why string, err error) {
	n := is.Number
	w, st, ok := s.currentState(is)
	if !ok || !nextactions.ReviewsWork(w, st) {
		return pr, condState, nil
	}
	if auto, err := s.autoLevel(ctx, n, comments); err != nil || !auto {
		return pr, condLevel, err
	}
	pr, why, err = s.ticketPull(ctx, n)
	if err != nil || why != "" {
		return pr, condScope, err
	}
	if !s.isBot(pr.Author) || !strings.HasPrefix(pr.Head, fmt.Sprintf("ai/%d-", n)) || pr.Fork {
		return pr, condScope, nil
	}
	trunk, err := s.T.DefaultBranch(ctx)
	if err != nil {
		return pr, "", fmt.Errorf("default branch: %w", err)
	}
	if pr.Head == trunk || pr.Base == trunk {
		return pr, condScope, nil // a pull request into the trunk is another part of #554
	}
	if _, err := s.T.PartOf(ctx, n); errors.Is(err, forge.ErrNotFound) {
		return pr, condScope, nil
	} else if err != nil {
		return pr, "", fmt.Errorf("parent of #%d: %w", n, err)
	}
	return pr, "", nil
}

// autoResolveHeld is the first condition that holds the run and that every job can read (FR-6): a
// holding label, a pending deferral, harness/ignore, or the ticket's spend at its budget. "" for none.
// ai/deferred holds only with a pending deferral: without one it is the transient label of a hand-off.
func (s *Service) autoResolveHeld(ctx context.Context, is forge.Issue, comments []forge.Comment) (string, error) {
	for _, l := range []string{labelWorking, labelPaused, labelNeedsInput, labelFailed, labelIgnore} {
		if is.HasLabel(l) {
			return l, nil
		}
	}
	if is.HasLabel(labelDeferred) {
		if _, pending := pendingDeferral(comments, s.Bot, is.Number, anyStay); pending {
			return labelDeferred, nil
		}
	}
	tb, err := s.ticketBudget(ctx, is, comments)
	if err != nil {
		return "", fmt.Errorf("budget of #%d: %w", is.Number, err)
	}
	if tb.USD > 0 {
		spent, err := s.ticketSpend(ctx, is.Number, comments)
		if err != nil {
			return "", fmt.Errorf("spend of #%d: %w", is.Number, err)
		}
		if spent >= tb.USD {
			return condBudget, nil
		}
	}
	return "", nil
}

// autoCheck is the part of the pass every job runs (TD-5): the scope, the tip, the record, whether the
// part's branch is behind its base, and the holds every job can read. It returns the trigger when all
// pass; held is the condition that holds it, why the one that leaves it out.
func (s *Service) autoCheck(ctx context.Context, is forge.Issue, comments []forge.Comment) (a autoTrigger, log *slog.Logger, why string, err error) {
	n := is.Number
	log = s.Log.With("issue", n, "agent", implementerAgent)
	pr, why, err := s.autoResolvePull(ctx, is, comments)
	if err != nil || why != "" {
		if why != "" {
			log.Debug("no automatic resolve-conflicts", "pull", pr.Number, "condition", why)
		}
		return a, log, why, err
	}
	tip, err := s.T.BranchHead(ctx, pr.Base)
	if err != nil {
		return a, log, "", fmt.Errorf("read the branch %s: %w", pr.Base, err)
	}
	a = autoTrigger{pull: pr.Number, head: pr.Head, base: pr.Base, tip: strings.ToLower(tip)}
	log = log.With("pull", pr.Number, "base", pr.Base, "tip", a.tip)
	if _, done := autoRecorded(comments, s.Bot, a); done {
		log.Debug("no automatic resolve-conflicts", "condition", condRecorded)
		return a, log, condRecorded, nil
	}
	holds, err := s.T.BranchContains(ctx, pr.Head, pr.Base)
	if err != nil {
		return a, log, "", fmt.Errorf("compare %s with %s: %w", pr.Head, pr.Base, err)
	}
	if holds {
		log.Debug("no automatic resolve-conflicts", "condition", condUpToDate)
		return a, log, condUpToDate, nil
	}
	held, err := s.autoResolveHeld(ctx, is, comments)
	if err != nil || held != "" {
		if held != "" {
			log.Info("automatic resolve-conflicts held", "condition", held)
		}
		return a, log, held, err
	}
	return a, log, "", nil
}

// AutoResolve is the pass of an agents job for a ticket (TD-8): when its part's pull request conflicts
// with its parent branch under `auto`, and nothing holds it, it runs `/ai resolve-conflicts` with the
// engine as requester, once for each tip of the base. It records nothing when it does not run (FR-8).
func (s *Service) AutoResolve(ctx context.Context, ticket int64) error {
	if s.States == nil || s.States.Work == nil {
		return nil
	}
	is, err := s.T.GetIssue(ctx, ticket)
	if errors.Is(err, forge.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", ticket, err)
	}
	if !is.Open || is.IsPull {
		return nil
	}
	comments, err := s.T.ListComments(ctx, ticket)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", ticket, err)
	}
	a, log, why, err := s.autoCheck(ctx, is, comments)
	if err != nil || why != "" {
		return err
	}
	if s.Paused {
		log.Info("automatic resolve-conflicts held", "condition", condPaused)
		return nil
	}
	w, st, _ := s.currentState(is)
	back, _ := w.ReworkTarget(st)
	policy, err := s.ticketPolicy(ctx, ticket, comments)
	if err != nil {
		return err
	}
	ag, err := s.agentFor(back.OnEnter, policy)
	if err != nil {
		return err
	}
	if left, ok := s.startsInJob(ag); !ok {
		log.Info("automatic resolve-conflicts held", "condition", condJobTime, "left", left.String(), "timeout", ag.Timeout.String())
		return nil
	}
	conflicts, err := s.trialMerge(ctx, a)
	if err != nil {
		return err
	}
	if len(conflicts) == 0 {
		log.Info("no automatic resolve-conflicts: the trial merge is clean", "condition", "clean merge")
		return nil
	}
	cmd := Command{Verb: resolveVerb, Number: ticket, auto: &a}
	mine, won, err := s.claimAuto(ctx, ticket, a, log)
	if err != nil || !won {
		return err
	}
	log.Info("automatic resolve-conflicts started", "conflicts", len(conflicts))
	return s.resolveClaimed(ctx, ticket, cmd, mine, nil)
}

// trialMerge merges the base into the head in the working copy and abandons it (TD-3): the conflicting
// paths, none for a clean merge or a head that is gone.
func (s *Service) trialMerge(ctx context.Context, a autoTrigger) ([]string, error) {
	work := s.States.Work
	ctx = WithBase(ctx, a.base)
	if err := work.Discard(ctx); err != nil {
		return nil, fmt.Errorf("reset the working tree: %w", err)
	}
	defer func() {
		if err := work.Discard(ctx); err != nil {
			s.Log.Error("cannot reset the working tree after a trial merge", "pull", a.pull, "error", err)
		}
	}()
	existed, err := work.PrepareBranch(ctx, a.head, a.base)
	if err != nil {
		return nil, fmt.Errorf("prepare the branch %s: %w", a.head, err)
	}
	if !existed {
		return nil, nil
	}
	m, err := work.MergeBase(ctx, a.head, a.base)
	if err != nil {
		return nil, fmt.Errorf("trial merge of %s into %s: %w", a.base, a.head, err)
	}
	return m.Conflicts, nil
}

// claimAuto posts the run's claim with its record (FR-5, TD-4), before any merge or push, and keeps it
// only if no older bot comment records the same pull request and tip (NFR-2): two jobs may post at once.
func (s *Service) claimAuto(ctx context.Context, ticket int64, a autoTrigger, log *slog.Logger) (forge.Comment, bool, error) {
	body := fmt.Sprintf("%s Bringing the pull request's branch up to date… This comment will be replaced by the result. [Run log](%s)\n\n%s\n\n%s", claimPrefix, s.RunURL, a.line(), a.record())
	mine, err := s.T.Comment(ctx, ticket, body)
	if err != nil {
		return forge.Comment{}, false, fmt.Errorf("claim the automatic resolve-conflicts of #%d: %w", ticket, err)
	}
	comments, err := s.T.ListComments(ctx, ticket)
	if err != nil {
		return forge.Comment{}, false, fmt.Errorf("list comments of #%d: %w", ticket, err)
	}
	if first, _ := autoRecorded(comments, s.Bot, a); first.ID != 0 && first.ID != mine.ID {
		log.Info("no automatic resolve-conflicts", "condition", "claimed by another job")
		return mine, false, s.T.DeleteComment(ctx, mine.ID)
	}
	return mine, true, nil
}

// AutoResolveAfterMerge is the pass of the agents job of a merged pull request (TD-8): every open
// pull request with the same base goes through AutoResolve for its ticket, one after another, each
// with its own checks. A pull request that is not merged, or merged into the trunk, changes nothing.
func (s *Service) AutoResolveAfterMerge(ctx context.Context, number int64) error {
	if s.States == nil || s.States.Work == nil {
		return nil
	}
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", number, err)
	}
	if !is.IsPull || is.Open {
		return nil
	}
	merged, err := s.T.ListMergedPullRequests(ctx)
	if err != nil {
		return fmt.Errorf("list merged pull requests: %w", err)
	}
	base := ""
	for _, p := range merged {
		if p.Number == number {
			base = p.Base
		}
	}
	trunk, err := s.T.DefaultBranch(ctx)
	if err != nil {
		return fmt.Errorf("default branch: %w", err)
	}
	if base == "" || base == trunk {
		return nil
	}
	open, err := s.T.ListPullRequests(ctx)
	if err != nil {
		return fmt.Errorf("list open pull requests: %w", err)
	}
	var errs []error
	for _, p := range open {
		ticket, linked := LinkedIssue(p)
		if p.Base != base || !linked {
			continue
		}
		if err := s.AutoResolve(ctx, ticket); err != nil {
			s.Log.Error("automatic resolve-conflicts failed", "issue", ticket, "pull", p.Number, "base", base, "agent", implementerAgent, "error", err)
			errs = append(errs, fmt.Errorf("#%d: %w", ticket, err))
		}
	}
	return errors.Join(errs...)
}

// HandOffConflict is the hand-off of a part's conflict that `sync-pull` or the reconcile found (TD-1,
// TD-2): after the cheap checks of TD-5 (level, state, scope, labels, budget, the record), on a
// platform that starts a job for the bot's label changes, it adds ai/deferred to the part and removes
// it at once, so an agents job runs the pass. It writes no comment. Failures are logged.
func (s *Service) HandOffConflict(ctx context.Context, part int64) {
	log := s.Log.With("issue", part, "agent", implementerAgent)
	if s.States == nil {
		return
	}
	is, err := s.T.GetIssue(ctx, part)
	if err != nil {
		log.Error("conflict not handed off", "error", err)
		return
	}
	comments, err := s.T.ListComments(ctx, part)
	if err != nil {
		log.Error("conflict not handed off", "error", fmt.Errorf("list comments of #%d: %w", part, err))
		return
	}
	a, alog, why, err := s.autoCheck(ctx, is, comments)
	switch {
	case err != nil:
		alog.Error("conflict not handed off", "error", err)
		return
	case why != "":
		return
	case !s.LabelJobs:
		alog.Info("conflict not handed off: the platform starts no agents job for the engine's label change", "condition", "no label jobs")
		return
	}
	if err := s.T.AddIssueLabels(ctx, part, []string{labelDeferred}); err != nil {
		alog.Error("conflict not handed off", "error", fmt.Errorf("add %s: %w", labelDeferred, err))
		return
	}
	if err := s.T.RemoveIssueLabel(ctx, part, labelDeferred); err != nil {
		alog.Error("conflict hand-off: cannot remove the label", "label", labelDeferred, "error", err)
		return
	}
	alog.Info("conflict handed off to an agents job", "head", a.head)
}
