package dispatch

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/ciruns"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// The automatic CI fix round under `auto` (#557, #658): at each reconcile, a ticket in review whose pull
// request head the engine pushed, and whose CI failed there, goes back to the implementer once for that
// head, as `/ai fix` with no text sends it back. So does a head where a person only merged the base on top
// of the engine's. At most maxCIFixRounds run in a row. Two hidden records in the bot's comments drive it:
//   - head (TD-1): the engine pushed this commit for the ticket, and how (by=);
//   - ci-fix (TD-2): the engine acted on this head already, by a round, by a D13 comment, or by a comment
//     that the head holds commits of its own.
//
// Only the harness account's comments count, and neutralise breaks both markers in agent and person text.

const (
	headRecordFmt  = "<!-- ai-harness:head #%d sha=%s by=%s -->"
	ciFixRecordFmt = "<!-- ai-harness:ci-fix #%d head=%s outcome=%s -->"

	// The kinds of push a head record names.
	headByImplementer = "implementer"
	headByCIFix       = "ci-fix"
	headByResolve     = "resolve"
	headByParentMerge = "parent-merge"
	// headByApplyCI is a commit `/ai apply-ci` made and pushed (#694). Only the reading of an approval
	// uses it: to the automatic round, such a head is still not one the engine pushed.
	headByApplyCI = "apply-ci"

	// The outcomes of a CI-fix record: a round started, a D13 comment, or a head that holds more than
	// merges of the base on top of the engine's (TD-8 of #658), which is no round.
	ciFixRound      = "round"
	ciFixHandoff    = "handoff"
	ciFixOwnCommits = "own-commits"

	// maxCIFixRounds is how many automatic rounds run in a row on a ticket (FR-12 of #658).
	maxCIFixRounds = 2

	// ciFixAim is the sentence the automatic round's task holds (FR-5, TD-7).
	ciFixAim = "This round was started by the engine because CI failed on the pull request's head. Its only aim is to make the failed jobs pass: change nothing else."
)

var (
	headRecordRe  = regexp.MustCompile(`<!-- ai-harness:head #(\d+) sha=(\S+) by=(implementer|ci-fix|resolve|parent-merge|apply-ci) -->`)
	ciFixRecordRe = regexp.MustCompile(`<!-- ai-harness:ci-fix #(\d+) head=(\S+) outcome=(round|handoff|own-commits) -->`)
	// anyHeadOrCIFix finds the markers of both records, the automatic resolve-conflicts record of #569
	// and the mark of a resolve-conflicts question (#786), which only the engine writes (neutralise).
	anyHeadOrCIFix = regexp.MustCompile(`(?i)ai-harness:(?:head|ci-fix|auto-resolve|resolve-question)`)
)

// headRecordLine is the head record of a push the engine made to the ticket's branch.
func headRecordLine(ticket int64, sha, by string) string {
	return fmt.Sprintf(headRecordFmt, ticket, strings.ToLower(sha), by)
}

// enginePush is a commit the engine pushed for a ticket: the first head record that names it.
type enginePush struct {
	sha, by string
	comment int64
	at      time.Time // when the record's comment was made
}

// byImplementer tells whether an implementer round pushed the commit, automatic or not.
func (p enginePush) byImplementer() bool { return p.by == headByImplementer || p.by == headByCIFix }

// ciFixHistory is what the bot's records tell of a ticket, in the order of their comments (TD-6 of
// #658).
type ciFixHistory struct {
	// pushes are the commits the engine pushed. A record that names a commit again is no push.
	pushes []enginePush
	// rounds are the automatic rounds since the last push of an implementer round that was not
	// automatic: for each, the head it pushed, "" when it pushed nothing.
	rounds []string
	// acted are the heads a ci-fix record names: they failed CI, whatever a later rerun says.
	acted map[string]bool
}

// readCIFixHistory reads the head and ci-fix records of the ticket, those of `/ai apply-ci` left out.
func readCIFixHistory(comments []forge.Comment, bot string, ticket int64) ciFixHistory {
	h := ciFixHistory{acted: map[string]bool{}}
	sorted := slices.Clone(comments)
	slices.SortStableFunc(sorted, func(a, b forge.Comment) int { return cmp.Compare(a.ID, b.ID) })
	for _, c := range sorted {
		if c.Author != bot {
			continue
		}
		for _, m := range ciFixRecordRe.FindAllStringSubmatch(c.Body, -1) {
			if !sameTicket(m[1], ticket) {
				continue
			}
			h.acted[strings.ToLower(m[2])] = true
			if m[3] == ciFixRound {
				h.rounds = append(h.rounds, "")
			}
		}
		for _, m := range headRecordRe.FindAllStringSubmatch(c.Body, -1) {
			if sameTicket(m[1], ticket) && m[3] != headByApplyCI {
				h.addPush(enginePush{sha: strings.ToLower(m[2]), by: m[3], comment: c.ID, at: c.CreatedAt})
			}
		}
	}
	return h
}

func (h *ciFixHistory) addPush(p enginePush) {
	if _, known := h.push(p.sha); known {
		return
	}
	h.pushes = append(h.pushes, p)
	switch {
	case p.by == headByImplementer:
		h.rounds = nil // a round that is not automatic ends the row
	case p.by == headByCIFix && len(h.rounds) > 0:
		h.rounds[len(h.rounds)-1] = p.sha
	}
}

// push is the engine's push of commit sha, false when no record names it: a person's commit (FR-2).
func (h ciFixHistory) push(sha string) (enginePush, bool) {
	i := slices.IndexFunc(h.pushes, func(p enginePush) bool { return strings.EqualFold(p.sha, sha) })
	if i < 0 {
		return enginePush{}, false
	}
	return h.pushes[i], true
}

// lastPush is the engine's last head as seen from head sha: sha itself when the engine pushed it, else
// the newest push (TD-7 of #658). False when the engine pushed none.
func (h ciFixHistory) lastPush(sha string) (enginePush, bool) {
	if p, own := h.push(sha); own || len(h.pushes) == 0 {
		return p, own
	}
	return h.pushes[len(h.pushes)-1], true
}

// applyCICommits are the commits `/ai apply-ci` made and pushed for the ticket, as the bot's head records
// name them (#694).
func applyCICommits(comments []forge.Comment, bot string, ticket int64) []string {
	var out []string
	for _, c := range comments {
		if c.Author != bot {
			continue
		}
		for _, m := range headRecordRe.FindAllStringSubmatch(c.Body, -1) {
			if sameTicket(m[1], ticket) && m[3] == headByApplyCI {
				out = append(out, strings.ToLower(m[2]))
			}
		}
	}
	return out
}

// ciFixRecord is the oldest bot comment that records the engine acted on head sha of the ticket.
func ciFixRecord(comments []forge.Comment, bot string, ticket int64, sha string) (forge.Comment, bool) {
	var oldest forge.Comment
	found := false
	for _, c := range comments {
		if c.Author != bot || found && c.ID >= oldest.ID {
			continue
		}
		for _, m := range ciFixRecordRe.FindAllStringSubmatch(c.Body, -1) {
			if sameTicket(m[1], ticket) && strings.EqualFold(m[2], sha) {
				oldest, found = c, true
				break
			}
		}
	}
	return oldest, found
}

func sameTicket(s string, ticket int64) bool { return s == strconv.FormatInt(ticket, 10) }

// isCIFixEntry tells whether the ticket's stay entry in the state of label is the automatic CI round
// (TD-7): the first entry into the state after the newest ci-fix record with outcome=round.
func isCIFixEntry(comments []forge.Comment, bot string, ticket int64, events []forge.LabelEvent, label string, entry int64) bool {
	var rec time.Time
	found := false
	for _, c := range comments {
		if c.Author != bot {
			continue
		}
		for _, m := range ciFixRecordRe.FindAllStringSubmatch(c.Body, -1) {
			if sameTicket(m[1], ticket) && m[3] == ciFixRound && (!found || c.CreatedAt.After(rec)) {
				rec, found = c.CreatedAt, true
			}
		}
	}
	if !found || entry == 0 {
		return false
	}
	mine := slices.DeleteFunc(slices.Clone(events), func(e forge.LabelEvent) bool { return e.Label != label })
	slices.SortFunc(mine, func(a, b forge.LabelEvent) int { return cmp.Compare(a.ID, b.ID) })
	present := false
	for _, e := range mine {
		switch {
		case !e.Added:
			present = false
		case !present:
			present = true
			if !e.CreatedAt.Before(rec) {
				return e.ID == entry
			}
		}
	}
	return false
}

// ciResult is what the CI of a commit says (FR-8 of #658).
type ciResult int

const (
	// ciNone is a commit whose CI has no result: no run, runs still going, or one that ended with a
	// conclusion that is neither a pass nor a failure, such as a cancelled one.
	ciNone ciResult = iota
	// ciFailed is a commit where the latest run of at least one workflow failed, ended or not the others.
	ciFailed
	// ciPassed is a commit where every latest run has ended with a conclusion that passes
	// (passedConclusion).
	ciPassed
	// ciAbsent is a pull request's head with no run, where no workflow would start one. Only headCI
	// gives it.
	ciAbsent
)

// ciOutcome is the CI of a commit: its result, the runs that failed, newest first, whether the latest
// run of every workflow has ended, and whether there is no run at all.
type ciOutcome struct {
	result ciResult
	failed []forge.Run
	ended  bool
	noRun  bool
	// running, cancelled and other are the latest runs that go on, that were cancelled, and that ended with
	// another result that is no pass, newest first (holds.go).
	running, cancelled, other []forge.Run
	// refused says that the platform refused to list the runs, which only holdReader sets.
	refused bool
}

// ciVerdict reads the runs of a commit: the latest run of each workflow, the engine's own left out
// (TD-4). It is the one rule of what CI says, for the task's section, the automatic round (NFR-6) and
// headCI.
func ciVerdict(runs []forge.Run) ciOutcome {
	latest := ciruns.Latest(runs)
	v := ciOutcome{ended: true, noRun: len(latest) == 0}
	passed := !v.noRun
	for _, r := range latest {
		switch {
		case !r.Ended():
			v.ended, passed = false, false
			v.running = append(v.running, r)
		case failedConclusion(r.Conclusion):
			v.failed = append(v.failed, r)
		case r.Conclusion == forge.RunCancelled:
			v.cancelled, passed = append(v.cancelled, r), false
		case !passedConclusion(r.Conclusion):
			v.other, passed = append(v.other, r), false
		}
	}
	switch {
	case len(v.failed) > 0:
		v.result = ciFailed
	case passed:
		v.result = ciPassed
	}
	return v
}

// headCI reads the CI of sha, the head of pull request pr: what ciVerdict says of its runs. With no run,
// it is ciAbsent when no workflow file of the head branch would start for a push to the pull request, else
// ciNone, not reported yet (#694). The branch of a fork is not read, so its CI is never absent. What cannot
// be read is an error, never a result.
func (s *Service) headCI(ctx context.Context, pr forge.PullRequest, sha string) (ciResult, error) {
	v, err := s.headOutcome(ctx, pr, sha)
	return v.result, err
}

// errRunsRefused is the platform's refusal to list the Actions runs of a commit: a permission that only a
// person can grant (#787).
var errRunsRefused = errors.New("the harness account may not read Actions runs")

// commitRuns lists the runs of a commit. A refusal of the platform is errRunsRefused.
func (s *Service) commitRuns(ctx context.Context, sha string) ([]forge.Run, error) {
	runs, err := s.T.CommitRuns(ctx, sha)
	if err == nil {
		return runs, nil
	}
	err = fmt.Errorf("list the CI runs of %s: %w", shortSHA(sha), err)
	if errors.Is(err, forge.ErrForbidden) {
		return nil, fmt.Errorf("%w: %w", errRunsRefused, err)
	}
	return nil, err
}

// headOutcome is headCI with the whole outcome of the runs.
func (s *Service) headOutcome(ctx context.Context, pr forge.PullRequest, sha string) (ciOutcome, error) {
	runs, err := s.commitRuns(ctx, sha)
	if err != nil {
		return ciOutcome{}, err
	}
	v := ciVerdict(runs)
	if !v.noRun || pr.Fork {
		return v, nil
	}
	files, err := s.T.WorkflowFiles(ctx, pr.Head)
	if err != nil {
		return ciOutcome{}, fmt.Errorf("read the workflow files of %s: %w", pr.Head, err)
	}
	v.result = ciAbsent
	for _, f := range files {
		if ciruns.IsEngineWorkflow(f.Name) {
			continue
		}
		starts, err := startsForPull(f, pr.Head, pr.Base)
		if err != nil {
			return ciOutcome{}, err
		}
		if starts {
			v.result = ciNone // go on: a later file that cannot be read is still an error
		}
	}
	return v, nil
}

// ciJob is a failed job, named in the comments of the automatic round (no log is read, NFR-1).
type ciJob struct{ workflow, job string }

// ciFailedJobs lists the failed jobs of the failed runs, without their logs. A run whose jobs cannot be
// listed is an error: the caller starts nothing (EC-6).
func (s *Service) ciFailedJobs(ctx context.Context, runs []forge.Run) ([]ciJob, error) {
	var out []ciJob
	for _, run := range runs {
		jobs, err := s.T.RunJobs(ctx, run.ID)
		if err != nil {
			return nil, fmt.Errorf("list the jobs of run %d: %w", run.ID, err)
		}
		named := false
		for _, j := range jobs {
			if failedConclusion(j.Conclusion) {
				out, named = append(out, ciJob{run.Workflow, j.Name}), true
			}
		}
		if !named {
			out = append(out, ciJob{workflow: run.Workflow})
		}
	}
	return out, nil
}

// ciHoldLabels are the labels that hold the automatic round (FR-6, A-7).
var ciHoldLabels = []string{labelWorking, labelPaused, labelNeedsInput, labelFailed, labelDeferred}

// heldByLabel is the first label of ciHoldLabels the ticket carries, "" for none.
func heldByLabel(is forge.Issue) string {
	for _, l := range ciHoldLabels {
		if nextactions.BeforeQueue(is).HasLabel(l) {
			return l
		}
	}
	return ""
}

// ciFixCandidate is a ticket whose head failed CI, and what the step read about it.
type ciFixCandidate struct {
	is     forge.Issue
	w      workflow.Workflow
	state  workflow.State
	back   workflow.State
	pr     forge.PullRequest
	sha    string
	failed []forge.Run
	// history is what the ticket's records tell, and last the engine's last head: sha itself, unless a
	// person pushed sha on top of it.
	history ciFixHistory
	last    enginePush
	// round is the number of the round in its row, from 1 to maxCIFixRounds.
	round int
}

// ownHead tells whether the engine pushed the failed head.
func (c ciFixCandidate) ownHead() bool { return c.last.sha == c.sha }

// StartCIFixes is the reconcile step of #557 (TD-4): for every open ticket under `auto` in a state its
// workflow sends back to the implementer, whose pull request head failed CI, it starts one implementer
// round, or posts the D13 comment. The head is one the engine pushed, or one that only merges the base on
// top of it (#658), which the working copy of open tells: it is opened for a person's failed head only. A
// ticket's error does not stop the others; the errors are joined (NFR-3). It returns how many rounds it
// started.
func (s *Service) StartCIFixes(ctx context.Context, open OpenCopy) (int, error) {
	if s.States == nil {
		return 0, nil
	}
	issues, err := s.T.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		return 0, fmt.Errorf("list open issues: %w", err)
	}
	lazy := &lazyCopy{open: open}
	defer lazy.done()
	started := 0
	var errs []error
	for _, is := range issues {
		if is.IsPull {
			continue
		}
		ok, head, err := s.ciFixTicket(ctx, is, lazy)
		if err != nil {
			s.Log.Error("CI fix round not started", "issue", is.Number, "head", head, "error", err)
			errs = append(errs, fmt.Errorf("#%d: %w", is.Number, err))
		}
		if ok {
			started++
		}
	}
	return started, errors.Join(errs...)
}

// ciFixPlan is what the check of a ticket found: what the step does about the head.
type ciFixPlan struct {
	c ciFixCandidate
	// outcome is the record the step writes: ciFixRound starts a round, the others only comment. "" when
	// the step writes nothing.
	outcome string
	// why says why a failed head gets no round, "" when that is worth no line. held tells a passing hold.
	why  string
	held bool
	// jobs are the failed jobs, and pending the waiting CI handoffs, for the comment.
	jobs    []ciJob
	pending []cihandoff.Pending
}

// ciFixUnread is a failed read that leaves a ticket to the next reconcile: the step logs it, and does not
// fail for it (EC-6). args are more fields of the log.
type ciFixUnread struct {
	what string
	err  error
	args []any
}

func (e *ciFixUnread) Error() string { return e.what + ": " + e.err.Error() }
func (e *ciFixUnread) Unwrap() error { return e.err }

// ciFixTicket checks one ticket and starts its round when its head failed. It reports whether a round
// started, and the head it read ("" before it read one), which the caller logs with an error.
func (s *Service) ciFixTicket(ctx context.Context, is forge.Issue, lazy *lazyCopy) (started bool, head string, err error) {
	if s.ciUnread[is.Number] { // StartCIReruns logged why: whether the CI lost its runner is not known
		return false, "", nil
	}
	p, err := s.ciFixCheck(ctx, is, lazy)
	head = p.c.sha
	if err == nil && p.outcome != "" {
		var settled bool
		if settled, err = s.failureSettled(ctx, is, head); err == nil && !settled {
			s.logNoCIFix(p.c, "the CI changed since its logs were read: the next reconcile checks it")
			return false, head, nil
		}
	}
	var unread *ciFixUnread
	if errors.As(err, &unread) {
		args := append([]any{"issue", is.Number, "head", head}, unread.args...)
		s.Log.Warn("CI fix: "+unread.what, append(args, "error", unread.err)...)
		return false, head, nil
	}
	if err != nil {
		return false, head, err
	}
	started, err = s.actOnFailedHead(ctx, p)
	return started, head, err
}

// ciFixCheck decides, only by reading, what the step does about a ticket; the label needs/you reads it too
// (turnFacts). The checks that read no CI come first (NFR-1).
func (s *Service) ciFixCheck(ctx context.Context, is forge.Issue, lazy *lazyCopy) (ciFixPlan, error) {
	n := is.Number
	w, state, ok := s.currentState(is)
	if !ok {
		return ciFixPlan{}, nil
	}
	back, ok := w.ReworkTarget(state)
	if !ok || inSplit(w, state) || heldByLabel(is) != "" {
		return ciFixPlan{}, nil
	}
	comments, err := s.T.ListComments(ctx, n)
	if err != nil {
		return ciFixPlan{}, fmt.Errorf("list comments of #%d: %w", n, err)
	}
	if auto, err := s.autoLevel(ctx, n, comments); err != nil || !auto {
		return ciFixPlan{}, err
	}
	pr, err := s.pullForIssue(ctx, n)
	if errors.Is(err, forge.ErrNotFound) {
		return ciFixPlan{}, nil
	}
	if err != nil {
		return ciFixPlan{}, fmt.Errorf("pull request of #%d: %w", n, err)
	}
	if pr.Fork {
		return ciFixPlan{}, nil
	}
	if _, parent, err := s.fixablePull(ctx, n, w, state, pr); err != nil || parent {
		return ciFixPlan{}, err // a split ticket's parent pull request: `/ai fix` there needs text (EC-12)
	}
	sha, err := s.T.BranchHead(ctx, pr.Head)
	if err != nil {
		return ciFixPlan{}, &ciFixUnread{what: "cannot read the head of the pull request", err: err, args: []any{"branch", pr.Head}}
	}
	p := ciFixPlan{c: ciFixCandidate{is: is, w: w, state: state, back: back, pr: pr, sha: strings.ToLower(sha), history: readCIFixHistory(comments, s.Bot, n)}}
	if p.c.history.acted[p.c.sha] {
		return p, nil
	}
	err = s.ciFixHead(ctx, &p, comments, lazy)
	return p, err
}

// ciFixHead goes on with a ticket whose head no ci-fix record names: when the head failed CI, it checks
// the row of rounds, the holds and, last, what a person's head holds (TD-10 of #658).
func (s *Service) ciFixHead(ctx context.Context, p *ciFixPlan, comments []forge.Comment, lazy *lazyCopy) error {
	c := &p.c
	runs, err := s.T.CommitRuns(ctx, c.sha)
	if err != nil {
		return &ciFixUnread{what: "cannot list the CI runs of the head", err: err}
	}
	v := ciVerdict(runs)
	if v.result != ciFailed || !v.ended {
		return nil
	}
	c.failed = v.failed
	if lost, err := s.failedOnlyByLoss(ctx, c.is, comments, c.sha, v.failed); err != nil {
		return &ciFixUnread{what: "cannot list the jobs of a failed run", err: err}
	} else if lost {
		p.why = "every failed job lost its runner or its Docker daemon"
		return nil
	}
	last, ok := c.history.lastPush(c.sha)
	if !ok {
		p.why = "the engine pushed no head of this ticket"
		return nil
	}
	c.last = last
	row, err := s.ciFixRow(ctx, c.history)
	if err != nil {
		return &ciFixUnread{what: "cannot count the automatic rounds in a row", err: err}
	}
	if row >= maxCIFixRounds {
		p.why = fmt.Sprintf("%d automatic rounds in a row", row)
		return nil
	}
	c.round = row + 1
	if p.why, err = s.ciFixHold(ctx, *c, comments); err != nil || p.why != "" {
		p.held = true
		return err
	}
	return s.ciFixOutcome(ctx, p, lazy)
}

// logNoCIFix logs why a failed head gets no automatic round (NFR-6 of #658).
func (s *Service) logNoCIFix(c ciFixCandidate, why string) {
	s.Log.Info("CI fix round not started", "issue", c.is.Number, "head", c.sha, "reason", why)
}

// ciFixRow is how many automatic rounds the current row holds, maxCIFixRounds when it is full (TD-6 of
// #658). A push by an implementer round that is not automatic ended the row before h.rounds; a round whose
// head passed CI ends it too. Only when h.rounds could fill the row is the CI of its last heads read, and
// a head the engine acted on is not: it failed, whatever a rerun says.
func (s *Service) ciFixRow(ctx context.Context, h ciFixHistory) (int, error) {
	if len(h.rounds) < maxCIFixRounds {
		return len(h.rounds), nil
	}
	for row := range maxCIFixRounds {
		pushed := h.rounds[len(h.rounds)-1-row]
		if pushed == "" || h.acted[pushed] {
			continue
		}
		runs, err := s.T.CommitRuns(ctx, pushed)
		if err != nil {
			return 0, fmt.Errorf("list the CI runs of %s: %w", shortSHA(pushed), err)
		}
		if ciVerdict(runs).result == ciPassed {
			return row, nil
		}
	}
	return maxCIFixRounds, nil
}

// autoLevel tells whether the ticket's level, read now from its comments, is `auto` (FR-12).
func (s *Service) autoLevel(ctx context.Context, n int64, comments []forge.Comment) (bool, error) {
	level, err := s.ticketAutonomy(ctx, n, comments)
	if err != nil {
		return false, fmt.Errorf("involvement level of #%d: %w", n, err)
	}
	return project.Autonomy(level.Level) == project.AutonomyAuto, nil
}

// ciFixHold is why a failed head waits (FR-6): the ticket's spend reached its budget, or a review of
// the head is due (TD-5). "" when nothing holds it.
func (s *Service) ciFixHold(ctx context.Context, c ciFixCandidate, comments []forge.Comment) (string, error) {
	n := c.is.Number
	tb, err := s.ticketBudget(ctx, c.is, comments)
	if err != nil {
		return "", fmt.Errorf("budget of #%d: %w", n, err)
	}
	if tb.USD > 0 {
		spent, err := s.ticketSpend(ctx, n, comments)
		if err != nil {
			return "", fmt.Errorf("spend of #%d: %w", n, err)
		}
		if spent >= tb.USD {
			return "budget reached", nil
		}
	}
	due, err := s.reviewDue(ctx, c, comments)
	if err != nil {
		return "", err
	}
	if due {
		return "review of the head due", nil
	}
	return "", nil
}

// approveHeadRe reads the head an approval record names (TD-5); a record before #557 names none.
var approveHeadRe = regexp.MustCompile(`event=approve head=(\S+) -->`)

// reviewDue tells whether a reviewer round is due on the engine's last head (TD-5, TD-9 of #658): an
// implementer round pushed it, automatic or not, the state has an agent of its own, and no approval record
// nor bot review counts for it. For a head a person pushed on top of it, a review of a later commit counts
// too: without a clone, that is one recorded after the engine's head and of a commit the engine did not
// push.
func (s *Service) reviewDue(ctx context.Context, c ciFixCandidate, comments []forge.Comment) (bool, error) {
	n := c.is.Number
	if !c.last.byImplementer() || c.state.OnEnter == nil {
		return false, nil
	}
	counts := func(reviewed string, after bool) bool {
		if strings.EqualFold(reviewed, c.last.sha) {
			return true
		}
		_, engines := c.history.push(reviewed)
		return !c.ownHead() && reviewed != "" && after && !engines
	}
	for _, cm := range comments {
		if e, ok := reviewRecord(cm, s.Bot, n); ok && e.Kind == reviewEventApprove && counts(e.Head, cm.ID > c.last.comment) {
			return false, nil
		}
	}
	reviews, err := s.T.ListReviews(ctx, c.pr.Number)
	if err != nil {
		return false, fmt.Errorf("reviews of #%d: %w", c.pr.Number, err)
	}
	for _, rv := range reviews {
		if rv.Author != s.Bot {
			continue
		}
		for _, m := range reviewMarker.FindAllStringSubmatch(rv.Body, -1) {
			if sameTicket(m[1], n) && counts(m[4], rv.SubmittedAt.After(c.last.at)) {
				return false, nil
			}
		}
	}
	return true, nil
}

// ciFixOutcome reads the failed jobs and the waiting handoffs, and checks what a person's head holds, to
// settle what the step writes: a round, or a comment (FR-8). A failed read settles nothing (EC-6): the
// next reconcile checks again (EC-13 of #658).
func (s *Service) ciFixOutcome(ctx context.Context, p *ciFixPlan, lazy *lazyCopy) (err error) {
	c := p.c
	if p.jobs, err = s.ciFailedJobs(ctx, c.failed); err != nil {
		return &ciFixUnread{what: "cannot list the failed jobs of the head", err: err}
	}
	if p.pending, err = s.waitingHandoffs(ctx, c.pr); err != nil {
		return &ciFixUnread{what: "cannot read the CI handoffs of the pull request", err: err}
	}
	if d13Held(p.pending, c.failed) {
		p.why = "waiting CI handoff"
		if c.ownHead() {
			p.outcome = ciFixHandoff
		}
		return nil
	}
	if !c.ownHead() {
		only, err := lazy.OnlyMergesBase(ctx, c.pr.Head, c.pr.Base, c.last.sha, c.sha)
		if err != nil {
			return &ciFixUnread{what: "cannot tell whether the head only merges the base", err: err, args: []any{"engine_head", c.last.sha}}
		}
		if !only {
			p.outcome, p.why = ciFixOwnCommits, "the head holds commits other than merges of the base"
			return nil
		}
	}
	p.outcome = ciFixRound
	return nil
}

// actOnFailedHead does what the check of a ticket settled: it starts the round, posts a comment, or logs
// why there is neither.
func (s *Service) actOnFailedHead(ctx context.Context, p ciFixPlan) (bool, error) {
	c, n := p.c, p.c.is.Number
	switch p.outcome {
	case "":
		if p.held && p.why != "" {
			s.Log.Info("CI fix round held", "issue", n, "head", c.sha, "reason", p.why)
		} else if p.why != "" {
			s.logNoCIFix(c, p.why)
		}
		return false, nil
	case ciFixHandoff:
		posted, err := s.claimCIFix(ctx, c, ciFixHandoff, handoffHoldBody(c, p.jobs, p.pending))
		if posted {
			s.Log.Info("CI fix round held by a waiting CI handoff: comment posted", "issue", n, "head", c.sha, "reason", p.why, "handoffs", len(p.pending))
		}
		return false, err
	case ciFixOwnCommits:
		posted, err := s.claimCIFix(ctx, c, ciFixOwnCommits, ownCommitsBody(c, p.jobs))
		if posted {
			s.logNoCIFix(c, p.why)
		}
		return false, err
	}
	started, err := s.claimCIFix(ctx, c, ciFixRound, s.ciFixRoundBody(c, p.jobs))
	if started {
		s.Log.Info("CI fix round started by the engine", "issue", n, "head", c.sha, "reason", "CI failed", "to", c.back.ID, "failed_workflows", len(c.failed), "round", c.round)
	}
	return started, err
}

// waitingHandoffs are the CI handoffs of the pull request that wait for a person (TD-6), read as
// `/ai dismiss-ci` and the next-actions block read them.
func (s *Service) waitingHandoffs(ctx context.Context, pr forge.PullRequest) ([]cihandoff.Pending, error) {
	comments, err := s.T.ListComments(ctx, pr.Number)
	if err != nil {
		return nil, fmt.Errorf("list comments of #%d: %w", pr.Number, err)
	}
	pr.Body = nextactions.Strip(pr.Body)
	hs := cihandoff.Read(nextactions.BotTexts(pr, comments, s.Bot))
	if len(hs) == 0 {
		return nil, nil
	}
	base, err := s.T.DefaultBranch(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the default branch: %w", err)
	}
	return cihandoff.Waiting(ctx, hs, nextactions.DefaultTree(s.T, base))
}

// d13Held tells whether the failure waits on a CI change only a person can apply (TD-6): a waiting
// handoff changes a file under a CI directory that is not a workflow, or every failed workflow's file.
func d13Held(pending []cihandoff.Pending, failed []forge.Run) bool {
	files := map[string]bool{}
	for _, p := range pending {
		for _, f := range p.Latest {
			files[f] = true
		}
	}
	// The CI directories whose files an agent may not push (D13), each ending in a slash.
	dirs := gitops.ProtectedPrefixes
	for f := range files {
		for _, dir := range dirs {
			if strings.HasPrefix(f, dir) && !strings.HasPrefix(f, dir+"workflows/") {
				return true
			}
		}
	}
	if len(failed) == 0 || len(files) == 0 {
		return false
	}
	for _, r := range failed {
		if !slices.ContainsFunc(dirs, func(dir string) bool { return files[dir+"workflows/"+r.Workflow] }) {
			return false
		}
	}
	return true
}

// ciName is a name from the repository's CI, safe inside a code span of a bot comment (TD-2).
func ciName(name string) string {
	return "`" + neutralise(strings.ReplaceAll(oneLine(name), "`", "'")) + "`"
}

// failedList is the list of the failed workflows and jobs of a comment.
func failedList(jobs []ciJob) string {
	var b strings.Builder
	for _, j := range jobs {
		if j.job == "" {
			fmt.Fprintf(&b, "- workflow %s\n", ciName(j.workflow))
			continue
		}
		fmt.Fprintf(&b, "- workflow %s, job %s\n", ciName(j.workflow), ciName(j.job))
	}
	return b.String()
}

// ciFixRoundBody is the 🤖 comment of the round (FR-9), ending with its record (TD-2).
func (s *Service) ciFixRoundBody(c ciFixCandidate, jobs []ciJob) string {
	var b strings.Builder
	who := "the implementer"
	if c.back.OnEnter != nil {
		who = fmt.Sprintf("the `%s` agent", c.back.OnEnter.Agent)
	}
	fmt.Fprintf(&b, "🤖 **CI fix round started by the engine** (`autonomy: auto`): CI failed on the head `%s` of %s, so the ticket goes back to **%s**, where %s works only on making the failed jobs pass. The engine starts this round once for this head; it is automatic round %d of at most %d in a row.\n\n",
		shortSHA(c.sha), c.pr.URL, c.back.Column, who, c.round, maxCIFixRounds)
	b.WriteString(failedList(jobs))
	b.WriteString("\nTo steer: `/ai stop` pauses the ticket, or add `--autonomy guided` to your next command so the engine starts no such round.\n")
	if !s.LabelJobs {
		b.WriteString("\nThe platform starts no job on the engine's label change: comment `/ai retry` to start it.\n")
	}
	fmt.Fprintf(&b, "\n"+ciFixRecordFmt, c.is.Number, c.sha, ciFixRound)
	return b.String()
}

// handoffHoldBody is the D13 comment (FR-8), ending with its record (TD-2).
func handoffHoldBody(c ciFixCandidate, jobs []ciJob, pending []cihandoff.Pending) string {
	var b strings.Builder
	fmt.Fprintf(&b, "🤖 **No CI fix round** (`autonomy: auto`): CI failed on the head `%s` of %s, but the failure waits on a CI change that only a person can apply (D13), so the engine starts no round for this head.\n\n",
		shortSHA(c.sha), c.pr.URL)
	b.WriteString(failedList(jobs))
	b.WriteString("\nWaiting CI handoffs:\n\n")
	for _, p := range pending {
		files := quoteAll(p.Latest)
		if p.Digest == "" {
			fmt.Fprintf(&b, "- %s, in %s: too large to apply by command; apply it by hand from there.\n", files, p.Text.Where)
			continue
		}
		fmt.Fprintf(&b, "- %s, in %s: `/ai apply-ci %s`\n", files, p.Text.Where, p.Digest)
	}
	b.WriteString("\nOnce it is applied, comment `/ai fix` if CI still fails.\n")
	fmt.Fprintf(&b, "\n"+ciFixRecordFmt, c.is.Number, c.sha, ciFixHandoff)
	return b.String()
}

// ownCommitsBody is the comment on a head that holds more than merges of the base (TD-8 of #658), ending
// with its record. It names no author: `/ai apply-ci` pushes such a commit too.
func ownCommitsBody(c ciFixCandidate, jobs []ciJob) string {
	var b strings.Builder
	fmt.Fprintf(&b, "🤖 **No CI fix round** (`autonomy: auto`): CI failed on the head `%s` of %s, but since the engine's last push (`%s`) the head holds commits other than merges of `%s`, so the engine starts no round for this head.\n\n",
		shortSHA(c.sha), c.pr.URL, shortSHA(c.last.sha), c.pr.Base)
	b.WriteString(failedList(jobs))
	b.WriteString("\nComment `/ai fix` to have the implementer fix it.\n")
	fmt.Fprintf(&b, "\n"+ciFixRecordFmt, c.is.Number, c.sha, ciFixOwnCommits)
	return b.String()
}

// claimCIFix writes the record and, for a round, moves the ticket, in the order of TD-3: a fresh read
// of the ticket, the comment with the record, the oldest claim wins, then the move, whose failure
// withdraws the comment. It reports whether this reconcile acted.
func (s *Service) claimCIFix(ctx context.Context, c ciFixCandidate, outcome, body string) (bool, error) {
	n := c.is.Number
	if ok, err := s.stillEligible(ctx, c); err != nil || !ok {
		return false, err
	}
	mine, err := s.T.Comment(ctx, n, body)
	if err != nil {
		return false, fmt.Errorf("post the CI fix record of %s on #%d: %w", shortSHA(c.sha), n, err)
	}
	comments, err := s.T.ListComments(ctx, n)
	if err != nil {
		return false, s.withdrawCIFix(ctx, c, mine.ID, fmt.Errorf("list comments of #%d: %w", n, err))
	}
	if first, ok := ciFixRecord(comments, s.Bot, n, c.sha); ok && first.ID != mine.ID {
		s.Log.Info("CI fix: another run acted on this head first", "issue", n, "head", c.sha, "reason", "claimed by another run")
		if err := s.T.DeleteComment(ctx, mine.ID); err != nil {
			s.Log.Warn("CI fix: cannot delete a second record", "issue", n, "head", c.sha, "error", err)
		}
		return false, nil
	}
	if outcome != ciFixRound {
		return true, nil
	}
	// No review-count record: the automatic round neither counts nor restarts the count (FR-10).
	if err := s.setStatus(ctx, n, c.back.Label); err != nil {
		return false, s.withdrawCIFix(ctx, c, mine.ID, fmt.Errorf("send #%d back to %s: %w", n, c.back.Column, err))
	}
	return true, nil
}

// withdrawCIFix deletes the record of a move that failed (EC-8); when the delete fails too, the head
// keeps its record and gets no round (FR-7). It returns cause, with the delete's failure when any.
func (s *Service) withdrawCIFix(ctx context.Context, c ciFixCandidate, id int64, cause error) error {
	if err := s.T.DeleteComment(ctx, id); err != nil {
		s.Log.Error("CI fix: cannot withdraw the record; the head gets no automatic round", "issue", c.is.Number, "head", c.sha, "error", err)
		return errors.Join(cause, fmt.Errorf("withdraw the CI fix record: %w", err))
	}
	return cause
}

// stillEligible reads the ticket again before any write (TD-3, EC-7): open, in the same state, under
// `auto`, without a holding label, and with no record for the head.
func (s *Service) stillEligible(ctx context.Context, c ciFixCandidate) (bool, error) {
	n := c.is.Number
	is, err := s.T.GetIssue(ctx, n)
	if err != nil {
		return false, fmt.Errorf("get issue #%d: %w", n, err)
	}
	_, now, known := s.currentState(is)
	why := ""
	switch {
	case !is.Open:
		why = "the ticket is closed"
	case !known || now.ID != c.state.ID:
		why = "the ticket left its state"
	case heldByLabel(is) != "":
		why = "the ticket carries " + heldByLabel(is)
	}
	if why == "" {
		comments, err := s.T.ListComments(ctx, n)
		if err != nil {
			return false, fmt.Errorf("list comments of #%d: %w", n, err)
		}
		auto, err := s.autoLevel(ctx, n, comments)
		switch {
		case err != nil:
			return false, err
		case !auto:
			why = "the involvement level is no longer auto"
		default:
			if _, done := ciFixRecord(comments, s.Bot, n, c.sha); done {
				why = "another run acted on this head"
			}
		}
	}
	if why != "" {
		s.Log.Info("CI fix round not started", "issue", n, "head", c.sha, "reason", why)
		return false, nil
	}
	return true, nil
}
