package dispatch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// The automatic `/ai resolve-conflicts` under `auto` (#569): when a part's pull request in review
// conflicts with its parent branch, the engine runs the command's flow by itself, once for each tip of
// the parent branch. The agents job of the ticket runs the pass (AutoResolve, TD-8): it checks every
// condition, makes a trial merge, then claims the run on the ticket with the record of the pull request
// and the tip (TD-4) and runs the shared flow (resolveRun) with the engine as its requester (TD-6).
// `sync-pull` and the reconcile, which cannot run an agent, hand a conflict they find over to an agents
// job (HandOffConflict, TD-1): on Gitea they add ai/deferred and remove it at once, which starts it.
// A ticket's pull request into the trunk gets the same pass (#571): the platform's merge state is the
// cheap filter, and only a conflict that a trial merge confirms counts. The reconcile goes through them
// (TrunkConflicts); a held run gets one comment per tip (FR-9). A split ticket's parent pull request into
// the trunk, from its recorded parent branch, gets the same pass in In Review (#594).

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
	// trunk tells a pull request into the default branch (#571) from a part's into its parent branch.
	trunk bool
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
	// condNoConflict: the platform reports a pull request into the trunk clean, or a draft.
	condNoConflict = "no conflict reported"
	// condStateUnknown: the platform has not computed whether it conflicts; a later job reads it again.
	condStateUnknown = "merge state not computed yet"
	// condNoLabelJobs: the reconcile cannot hand a conflict over on this platform (TD-1).
	condNoLabelJobs = "no label jobs"
)

// autoResolveHeldFmt marks the comment that tells a held run on a pull request into the trunk, once
// for each pull request and tip of its base (FR-9, TD-5).
const autoResolveHeldFmt = "<!-- ai-harness:auto-resolve-held pull=%d base=%s tip=%s -->"

// heldWhy words a condition that holds an automatic run, for the FR-9 comment.
var heldWhy = map[string]string{
	labelWorking:    "an agent is working on the ticket (`" + labelWorking + "`)",
	labelPaused:     "the ticket is paused (`" + labelPaused + "`)",
	labelNeedsInput: "the ticket waits for an answer (`" + labelNeedsInput + "`)",
	labelFailed:     "the ticket's last run failed (`" + labelFailed + "`)",
	labelIgnore:     "the ticket is marked `" + labelIgnore + "`",
	labelDeferred:   "a run of the ticket is deferred until the usage limit resets (`" + labelDeferred + "`)",
	condBudget:      "the ticket's spend has reached its budget",
	condPaused:      "the harness is paused (`HARNESS_PAUSED`)",
	condNoLabelJobs: "this platform starts no agents job for a label change the engine makes",
}

// isHold tells a condition that holds a run in scope (FR-6) from one that leaves it out.
func isHold(cond string) bool {
	_, ok := heldWhy[cond]
	return ok
}

// autoResolvePull is the pull request the automatic run is for, when the ticket is in scope (TD-5): in
// a state that reviews work, under `auto`, the ticket's harness pull request (bot author, `ai/<n>-…`
// head, not a fork, head not the default branch), into the trunk (#571) or, for a part, into its
// parent branch; or a split ticket's parent pull request into the trunk (#594: bot author, head the
// recorded parent branch, not a fork). why says what puts it out of scope; trunk tells a pull request
// into the trunk.
func (s *Service) autoResolvePull(ctx context.Context, is forge.Issue, comments []forge.Comment) (pr forge.PullRequest, trunk bool, why string, err error) {
	n := is.Number
	w, st, ok := s.currentState(is)
	if !ok || !nextactions.ReviewsWork(w, st) {
		return pr, false, condState, nil
	}
	if auto, err := s.autoLevel(ctx, n, comments); err != nil || !auto {
		return pr, false, condLevel, err
	}
	pr, why, err = s.ticketPull(ctx, n)
	if err != nil || why != "" {
		return pr, false, condScope, err
	}
	if !s.isBot(pr.Author) || pr.Fork {
		return pr, false, condScope, nil
	}
	def, err := s.T.DefaultBranch(ctx)
	if err != nil {
		return pr, false, "", fmt.Errorf("default branch: %w", err)
	}
	if pr.Head == def {
		return pr, false, condScope, nil
	}
	if !strings.HasPrefix(pr.Head, fmt.Sprintf("ai/%d-", n)) {
		// #594: a split ticket's parent pull request into the trunk, whose head is the parent branch the
		// engine recorded on the ticket. A part split again, whose one goes into its parent's branch, is
		// left out (FR-7).
		if branch, ok := recordedBranch(comments, s.Bot, n); ok && pr.Head == branch && pr.Base == def {
			return pr, true, "", nil
		}
		return pr, false, condScope, nil
	}
	if pr.Base == def {
		return pr, true, "", nil
	}
	if _, err := s.T.PartOf(ctx, n); errors.Is(err, forge.ErrNotFound) {
		return pr, false, condScope, nil
	} else if err != nil {
		return pr, false, "", fmt.Errorf("parent of #%d: %w", n, err)
	}
	return pr, false, "", nil
}

// mergeRetries is the context key of the reads again of an unknown merge state (TD-8): only the agents
// job of a merged pull request sets it, and the decision of RunState to start a reviewer (#786).
type mergeRetries struct{}

// mergeRetryEvery is the wait between two reads of an unknown merge state.
const mergeRetryEvery = 5 * time.Second

// trunkMergeState reads whether a pull request conflicts with its base, the trunk for the automatic run,
// as the platform computed it (TD-3). Where mergeRetries is set, an unknown state is read again up to
// 3 times, mergeRetryEvery apart: GitHub computes it lazily.
func (s *Service) trunkMergeState(ctx context.Context, pull int64) (forge.MergeState, error) {
	retries, _ := ctx.Value(mergeRetries{}).(int)
	for i := 0; ; i++ {
		st, err := s.T.PullRequestMergeState(ctx, pull)
		if err != nil {
			return forge.MergeUnknown, fmt.Errorf("merge state of pull request #%d: %w", pull, err)
		}
		if st != forge.MergeUnknown || i >= retries {
			return st, nil
		}
		if err := s.wait(ctx, mergeRetryEvery); err != nil {
			return forge.MergeUnknown, err
		}
	}
}

// wait waits for d, or until ctx is done; Service.Wait replaces it in tests.
func (s *Service) wait(ctx context.Context, d time.Duration) error {
	if s.Wait != nil {
		return s.Wait(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// autoResolveHeld is the first condition that holds the run and that every job can read (FR-6): a
// holding label, a pending deferral, harness/ignore, or the ticket's spend at its budget. "" for none.
// ai/deferred holds only with a pending deferral: without one it is the transient label of a hand-off.
func (s *Service) autoResolveHeld(ctx context.Context, is forge.Issue, comments []forge.Comment) (string, error) {
	for _, l := range []string{labelWorking, labelPaused, labelNeedsInput, labelFailed, labelIgnore} {
		if nextactions.BeforeQueue(is).HasLabel(l) {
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
// part's branch is behind its base or the platform reports a conflict with the trunk, and the holds
// every job can read, then jobHold, the one only this job reads ("" for none). It returns the trigger
// when all pass; why is the condition that holds it (isHold) or leaves it out. On a pull request into
// the trunk whose held comment is already posted for the tip, the holds come first, so a hold that
// still lasts costs no read of the merge state (TD-8).
func (s *Service) autoCheck(ctx context.Context, is forge.Issue, comments []forge.Comment, jobHold string) (a autoTrigger, log *slog.Logger, why string, err error) {
	a, why, err = s.autoDue(ctx, is, comments, jobHold)
	log = s.Log.With("issue", is.Number, "agent", implementerAgent)
	if a.pull != 0 {
		log = log.With("pull", a.pull)
	}
	if a.tip != "" {
		log = log.With("base", a.base, "tip", a.tip)
	}
	switch {
	case err != nil || why == "":
	case isHold(why):
		log.Info("automatic resolve-conflicts held", "condition", why)
	default:
		log.Debug("no automatic resolve-conflicts", "condition", why)
	}
	return a, log, why, err
}

// autoDue is autoCheck with no log: the label needs/you reads it too (turnFacts). A check that stops
// before it reads the tip leaves it out of the trigger.
func (s *Service) autoDue(ctx context.Context, is forge.Issue, comments []forge.Comment, jobHold string) (a autoTrigger, why string, err error) {
	pr, trunk, why, err := s.autoResolvePull(ctx, is, comments)
	if err != nil || why != "" {
		return autoTrigger{pull: pr.Number}, why, err
	}
	tip, err := s.T.BranchHead(ctx, pr.Base)
	if err != nil {
		return autoTrigger{pull: pr.Number}, "", fmt.Errorf("read the branch %s: %w", pr.Base, err)
	}
	a = autoTrigger{pull: pr.Number, head: pr.Head, base: pr.Base, tip: strings.ToLower(tip), trunk: trunk}
	if _, done := autoRecorded(comments, s.Bot, a); done {
		return a, condRecorded, nil
	}
	holds := func() (string, error) {
		held, err := s.autoResolveHeld(ctx, is, comments)
		if err != nil || held != "" {
			return held, err
		}
		return jobHold, nil
	}
	held := ""
	if trunk && s.heldTold(comments, a) {
		if held, err = holds(); err != nil {
			return a, "", err
		}
	}
	if held == "" {
		if why, err := s.behindBase(ctx, pr, trunk); err != nil || why != "" {
			return a, why, err
		}
		if held, err = holds(); err != nil {
			return a, "", err
		}
	}
	return a, held, nil
}

// behindBase tells why pr needs no merge of its base: a pull request into the trunk the platform does
// not report conflicting (unknown or clean is read again next time, EC-14), or a part's branch that
// holds its parent branch. It returns "" when pr needs one.
func (s *Service) behindBase(ctx context.Context, pr forge.PullRequest, trunk bool) (string, error) {
	if trunk {
		st, err := s.trunkMergeState(ctx, pr.Number)
		switch {
		case err != nil || st == forge.MergeConflict:
			return "", err
		case st == forge.MergeUnknown:
			return condStateUnknown, nil
		}
		return condNoConflict, nil
	}
	upToDate, err := s.T.BranchContains(ctx, pr.Head, pr.Base)
	if err != nil {
		return "", fmt.Errorf("compare %s with %s: %w", pr.Head, pr.Base, err)
	}
	if upToDate {
		return condUpToDate, nil
	}
	return "", nil
}

// heldMarker is the marker of the comment that tells the held run on a, for its tip (FR-9).
func heldMarker(a autoTrigger) string {
	return fmt.Sprintf(autoResolveHeldFmt, a.pull, a.base, a.tip)
}

// heldTold tells whether a bot comment already tells the held run on a, for its tip (FR-9).
func (s *Service) heldTold(comments []forge.Comment, a autoTrigger) bool {
	marker := heldMarker(a)
	return slices.ContainsFunc(comments, func(c forge.Comment) bool { return s.isBot(c.Author) && strings.Contains(c.Body, marker) })
}

// AutoResolve is the pass of an agents job for a ticket (TD-8): when its part's pull request conflicts
// with its parent branch, or its pull request into the trunk with the trunk, under `auto`, and nothing
// holds it, it runs `/ai resolve-conflicts` with the
// engine as requester, once for each tip of the base. It records nothing when it does not run (FR-8).
func (s *Service) AutoResolve(ctx context.Context, ticket int64) error {
	s.enter(stepConflict)
	return s.autoResolve(ctx, ticket)
}

// autoResolve is AutoResolve within the step the job is in: AutoResolveAfterMerge runs it for each pull
// request the merge concerns.
func (s *Service) autoResolve(ctx context.Context, ticket int64) error {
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
	paused := ""
	if s.Paused {
		paused = condPaused
	}
	a, log, why, err := s.autoCheck(ctx, is, comments, paused)
	if err != nil || why != "" {
		if err == nil && a.trunk && isHold(why) {
			return s.noteHeld(ctx, s.States.Work, comments, ticket, a, why, log)
		}
		return err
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
	conflicts, err := s.trialMerge(ctx, s.States.Work, a)
	if err != nil {
		return err
	}
	if len(conflicts) == 0 {
		log.Info("no automatic resolve-conflicts: the trial merge is clean", "condition", condCleanMerge)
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

// trialCopy is what a trial merge needs of a working copy: the agents job's checkout (Workspace) or
// the reconcile's clone (MergeCopy).
type trialCopy interface {
	PrepareBranch(ctx context.Context, branch, base string) (bool, error)
	MergeBase(ctx context.Context, branch, base string) (gitops.MergeResult, error)
	Discard(ctx context.Context) error
}

// condCleanMerge: the trial merge is clean, so no conflict counts (TD-3).
const condCleanMerge = "clean merge"

// noteHeld tells a held run on a pull request into the trunk, once for each pull request and tip of
// its base (FR-9, TD-5): the conflict, the condition that holds it, and `/ai resolve-conflicts`. The
// conflict counts only once a trial merge in work confirms it, which runs only when the comment is
// not there yet. Two jobs may post it at once; the later comment is deleted (NFR-2).
func (s *Service) noteHeld(ctx context.Context, work trialCopy, comments []forge.Comment, ticket int64, a autoTrigger, cond string, log *slog.Logger) error {
	marker := heldMarker(a)
	if s.heldTold(comments, a) {
		log.Debug("held automatic resolve-conflicts already told", "condition", cond)
		return nil
	}
	if work == nil {
		return nil
	}
	conflicts, err := s.trialMerge(ctx, work, a)
	if err != nil {
		return err
	}
	if len(conflicts) == 0 {
		log.Info("no automatic resolve-conflicts: the trial merge is clean", "condition", condCleanMerge)
		return nil
	}
	body := fmt.Sprintf("**ai-harness**: pull request #%d conflicts with `%s`, which moved to `%s`. Under `autonomy: auto` the engine would bring it up to date, but %s. Post `/ai resolve-conflicts` on this ticket to bring it up to date, once that is over or now.",
		a.pull, a.base, shortSHA(a.tip), heldWhy[cond])
	if err := s.sayOnce(ctx, ticket, marker, body); err != nil {
		return err
	}
	log.Info("held automatic resolve-conflicts told on the ticket", "condition", cond)
	return nil
}

// trialMerge merges the base into the head in the working copy and abandons it (TD-3): the conflicting
// paths, none for a clean merge or a head that is gone. It keeps what it found for the last step of the
// reconcile (conflictConfirmed).
func (s *Service) trialMerge(ctx context.Context, work trialCopy, a autoTrigger) ([]string, error) {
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
	var m gitops.MergeResult
	if existed {
		if m, err = work.MergeBase(ctx, a.head, a.base); err != nil {
			return nil, fmt.Errorf("trial merge of %s into %s: %w", a.base, a.head, err)
		}
	}
	if s.trials == nil {
		s.trials = map[string]bool{}
	}
	s.trials[a.record()] = len(m.Conflicts) > 0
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
// with its own checks; into the trunk, an unknown merge state is read again (trunkMergeState). A pull
// request that is not merged changes nothing.
func (s *Service) AutoResolveAfterMerge(ctx context.Context, number int64) error {
	s.enter(stepClose)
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
	if base == "" {
		return nil
	}
	ctx = context.WithValue(ctx, mergeRetries{}, 3)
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
		if err := s.autoResolve(ctx, ticket); err != nil {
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
	a, alog, why, err := s.autoCheck(ctx, is, comments, "")
	switch {
	case err != nil:
		alog.Error("conflict not handed off", "error", err)
		return
	case why != "", a.trunk: // a pull request into the trunk is the reconcile's (TrunkConflicts)
		return
	case !s.LabelJobs:
		alog.Info("conflict not handed off: the platform starts no agents job for the engine's label change", "condition", condNoLabelJobs)
		return
	}
	if err := s.flipDeferred(ctx, part); err != nil {
		alog.Error("conflict not handed off", "error", err)
		return
	}
	alog.Info("conflict handed off to an agents job", "head", a.head)
}

// flipDeferred adds ai/deferred to a ticket and removes it at once: the unlabeled event starts an
// agents job, which runs the pass (TD-1). It writes no deferral marker, so nothing reads it as one.
func (s *Service) flipDeferred(ctx context.Context, ticket int64) error {
	if err := s.T.AddIssueLabels(ctx, ticket, []string{labelDeferred}); err != nil {
		return fmt.Errorf("add %s: %w", labelDeferred, err)
	}
	if err := s.T.RemoveIssueLabel(ctx, ticket, labelDeferred); err != nil {
		return fmt.Errorf("remove %s: %w", labelDeferred, err)
	}
	return nil
}

// TrunkConflicts is the reconcile's pass over the harness pull requests into the trunk (TD-8, #571).
// For each one whose ticket is in scope, whose tip is not recorded and that the platform reports
// conflicting, a trial merge in the working copy (opened the first time one is needed) confirms the
// conflict. Then, on a platform that starts a job for the bot's label changes, the ticket is handed
// over to an agents job; held, or on a platform that starts none, the ticket gets the FR-9 comment once
// per tip. When none conflicts, no working copy is opened and no label changes (NFR-1). A pull request
// that fails is logged and the others are still gone through; the errors are returned together.
func (s *Service) TrunkConflicts(ctx context.Context, open OpenCopy) error {
	if s.States == nil {
		return nil
	}
	def, err := s.T.DefaultBranch(ctx)
	if err != nil {
		return fmt.Errorf("default branch: %w", err)
	}
	pulls, err := s.T.ListPullRequests(ctx)
	if err != nil {
		return fmt.Errorf("list open pull requests: %w", err)
	}
	lazy := &lazyCopy{open: open}
	defer lazy.done()
	var errs []error
	for _, p := range pulls {
		ticket, linked := LinkedIssue(p)
		if p.Base != def || !linked || !s.isBot(p.Author) {
			continue // a pull request linked to no ticket gets no run (EC-4)
		}
		if err := s.trunkConflict(ctx, ticket, lazy); err != nil {
			s.Log.Error("conflict with the trunk not handed off", "issue", ticket, "pull", p.Number, "base", def, "agent", implementerAgent, "error", err)
			errs = append(errs, fmt.Errorf("#%d: %w", ticket, err))
			if errors.Is(err, errNoCopy) {
				break // no trial merge can be made: the next reconcile tries again
			}
		}
	}
	return errors.Join(errs...)
}

// trunkConflict is TrunkConflicts for one ticket.
func (s *Service) trunkConflict(ctx context.Context, ticket int64, lazy *lazyCopy) error {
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
	noLabelJobs := ""
	if !s.LabelJobs {
		noLabelJobs = condNoLabelJobs // TD-1: the reconcile cannot hand over on this platform
	}
	a, log, why, err := s.autoCheck(ctx, is, comments, noLabelJobs)
	if err != nil || !a.trunk || (why != "" && !isHold(why)) {
		return err
	}
	if why != "" {
		return s.noteHeld(ctx, lazy, comments, ticket, a, why, log)
	}
	conflicts, err := s.trialMerge(ctx, lazy, a)
	if err != nil {
		return err
	}
	if len(conflicts) == 0 {
		log.Info("conflict not handed off: the trial merge is clean", "condition", condCleanMerge)
		return nil
	}
	if err := s.flipDeferred(ctx, ticket); err != nil {
		return err
	}
	log.Info("conflict handed off to an agents job", "head", a.head)
	return nil
}

// lazyCopy is a trialCopy that opens its working copy the first time it is used.
type lazyCopy struct {
	open  OpenCopy
	copy  MergeCopy
	close func()
	// covered holds the walks of OnlyMergesBase that found only merges of the base: the commits do not
	// change, so the same walk is not made again (#695).
	covered map[string]bool
}

func (l *lazyCopy) get(ctx context.Context) (MergeCopy, error) {
	if l.copy != nil {
		return l.copy, nil
	}
	if l.open == nil {
		return nil, fmt.Errorf("%w: none is configured", errNoCopy)
	}
	c, closeCopy, err := l.open(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errNoCopy, err)
	}
	l.copy, l.close = c, closeCopy
	return c, nil
}

func (l *lazyCopy) done() {
	if l.close != nil {
		l.close()
	}
}

func (l *lazyCopy) PrepareBranch(ctx context.Context, branch, base string) (bool, error) {
	c, err := l.get(ctx)
	if err != nil {
		return false, err
	}
	return c.PrepareBranch(ctx, branch, base)
}

func (l *lazyCopy) MergeBase(ctx context.Context, branch, base string) (gitops.MergeResult, error) {
	c, err := l.get(ctx)
	if err != nil {
		return gitops.MergeResult{}, err
	}
	return c.MergeBase(ctx, branch, base)
}

func (l *lazyCopy) Discard(ctx context.Context) error {
	c, err := l.get(ctx)
	if err != nil {
		return err
	}
	return c.Discard(ctx)
}

func (l *lazyCopy) OnlyMergesBase(ctx context.Context, branch, base, from, head string, own ...string) (bool, error) {
	walk := strings.Join(append([]string{branch, base, from, head}, own...), " ")
	if l.covered[walk] {
		return true, nil
	}
	c, err := l.get(ctx)
	if err != nil {
		return false, err
	}
	only, err := c.OnlyMergesBase(ctx, branch, base, from, head, own...)
	if err == nil && only {
		if l.covered == nil {
			l.covered = map[string]bool{}
		}
		l.covered[walk] = true
	}
	return only, err
}

// ShareCopy opens the working copy of open once for several passes of one job, such as the reconcile's
// CatchUp, StartCIFixes and TrunkConflicts (#571, #658): the opener it returns hands the same copy to each, with a close
// that does nothing, and closeAll removes it at the end of the job. Nothing is opened until a pass asks.
func ShareCopy(open OpenCopy) (shared OpenCopy, closeAll func()) {
	var (
		c         MergeCopy
		closeCopy func()
	)
	shared = func(ctx context.Context) (MergeCopy, func(), error) {
		if c == nil {
			got, cl, err := open(ctx)
			if err != nil {
				return nil, nil, err
			}
			c, closeCopy = got, cl
		}
		return c, func() {}, nil
	}
	closeAll = func() {
		if closeCopy != nil {
			closeCopy()
		}
	}
	return shared, closeAll
}
