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
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// The automatic CI fix round under `auto` (#557): at each reconcile, a ticket in review whose pull
// request head the engine pushed, and whose CI failed there, goes back to the implementer once for that
// head, as `/ai fix` with no text sends it back. Two hidden records in the bot's comments drive it:
//   - head (TD-1): the engine pushed this commit for the ticket, and how (by=);
//   - ci-fix (TD-2): the engine acted on this head already, by a round or by a D13 comment.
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

	// The outcomes of a CI-fix record: a round started, or a D13 comment.
	ciFixRound   = "round"
	ciFixHandoff = "handoff"

	// ciFixAim is the sentence the automatic round's task holds (FR-5, TD-7).
	ciFixAim = "This round was started by the engine because CI failed on the pull request's head. Its only aim is to make the failed jobs pass: change nothing else."
)

var (
	headRecordRe  = regexp.MustCompile(`<!-- ai-harness:head #(\d+) sha=(\S+) by=(implementer|ci-fix|resolve|parent-merge) -->`)
	ciFixRecordRe = regexp.MustCompile(`<!-- ai-harness:ci-fix #(\d+) head=(\S+) outcome=(round|handoff) -->`)
	// anyHeadOrCIFix finds the markers of both records, and the automatic resolve-conflicts record of
	// #569, which only the engine writes (neutralise).
	anyHeadOrCIFix = regexp.MustCompile(`(?i)ai-harness:(?:head|ci-fix|auto-resolve)`)
)

// headRecordLine is the head record of a push the engine made to the ticket's branch.
func headRecordLine(ticket int64, sha, by string) string {
	return fmt.Sprintf(headRecordFmt, ticket, strings.ToLower(sha), by)
}

// headRecord is how the engine pushed commit sha for the ticket, from the bot's records: false when no
// record names it, so the head is not the engine's (FR-2, EC-5). ci-fix wins over the other kinds.
func headRecord(comments []forge.Comment, bot string, ticket int64, sha string) (string, bool) {
	kind, found := "", false
	for _, c := range comments {
		if c.Author != bot {
			continue
		}
		for _, m := range headRecordRe.FindAllStringSubmatch(c.Body, -1) {
			if !sameTicket(m[1], ticket) || !strings.EqualFold(m[2], sha) {
				continue
			}
			if !found || m[3] == headByCIFix {
				kind, found = m[3], true
			}
		}
	}
	return kind, found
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

// ciVerdict reads the runs of a commit: the latest run of each workflow, the engine's own left out
// (TD-4). ended tells whether all of them have ended; failed are those that ended with a failed
// conclusion, newest first. failedCIRuns is built on it, so there is one rule (NFR-6).
func ciVerdict(runs []forge.Run) (failed []forge.Run, ended bool) {
	latest := map[string]forge.Run{}
	for _, r := range runs {
		if isEngineWorkflow(r.Workflow) {
			continue
		}
		if l, ok := latest[r.Workflow]; !ok || r.ID > l.ID {
			latest[r.Workflow] = r
		}
	}
	ended = true
	for _, r := range latest {
		if !r.Ended() {
			ended = false
			continue
		}
		if failedConclusion(r.Conclusion) {
			failed = append(failed, r)
		}
	}
	slices.SortFunc(failed, func(a, b forge.Run) int { return cmp.Compare(b.ID, a.ID) })
	return failed, ended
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
		if is.HasLabel(l) {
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
}

// StartCIFixes is the reconcile step of #557 (TD-4): for every open ticket under `auto` in a state its
// workflow sends back to the implementer, whose pull request head the engine pushed and failed CI, it
// starts one implementer round, or posts the D13 comment. A ticket's error does not stop the others;
// the errors are joined (NFR-3). It returns how many rounds it started.
func (s *Service) StartCIFixes(ctx context.Context) (int, error) {
	if s.States == nil {
		return 0, nil
	}
	issues, err := s.T.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		return 0, fmt.Errorf("list open issues: %w", err)
	}
	started := 0
	var errs []error
	for _, is := range issues {
		if is.IsPull {
			continue
		}
		ok, head, err := s.ciFixTicket(ctx, is)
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

// ciFixTicket checks one ticket, the checks that read no CI first (NFR-1), and starts its round when
// its head failed. It reports whether a round started, and the head it read ("" before it read one),
// which the caller logs with an error.
func (s *Service) ciFixTicket(ctx context.Context, is forge.Issue) (started bool, head string, err error) {
	n := is.Number
	w, state, ok := s.currentState(is)
	if !ok {
		return false, head, nil
	}
	back, ok := w.ReworkTarget(state)
	if !ok || inSplit(w, state) || heldByLabel(is) != "" {
		return false, head, nil
	}
	comments, err := s.T.ListComments(ctx, n)
	if err != nil {
		return false, head, fmt.Errorf("list comments of #%d: %w", n, err)
	}
	if auto, err := s.autoLevel(ctx, n, comments); err != nil || !auto {
		return false, head, err
	}
	pr, err := s.pullForIssue(ctx, n)
	if errors.Is(err, forge.ErrNotFound) {
		return false, head, nil
	}
	if err != nil {
		return false, head, fmt.Errorf("pull request of #%d: %w", n, err)
	}
	if pr.Fork {
		return false, head, nil
	}
	if _, parent, err := s.fixablePull(ctx, n, w, state, pr); err != nil || parent {
		return false, head, err // a split ticket's parent pull request: `/ai fix` there needs text (EC-12)
	}
	sha, err := s.T.BranchHead(ctx, pr.Head)
	if err != nil {
		s.Log.Warn("CI fix: cannot read the head of the pull request", "issue", n, "branch", pr.Head, "error", err)
		return false, head, nil
	}
	sha = strings.ToLower(sha)
	head = sha
	kind, ok := headRecord(comments, s.Bot, n, sha)
	if !ok || kind == headByCIFix {
		return false, head, nil // a person's head, or one an automatic round pushed (FR-2, EC-11)
	}
	if _, done := ciFixRecord(comments, s.Bot, n, sha); done {
		return false, head, nil
	}
	runs, err := s.T.CommitRuns(ctx, sha)
	if err != nil {
		s.Log.Warn("CI fix: cannot list the CI runs of the head", "issue", n, "head", sha, "error", err)
		return false, head, nil
	}
	failed, ended := ciVerdict(runs)
	if !ended || len(failed) == 0 {
		return false, head, nil
	}
	c := ciFixCandidate{is: is, w: w, state: state, back: back, pr: pr, sha: sha, failed: failed}
	if why, err := s.ciFixHold(ctx, c, kind, comments); err != nil || why != "" {
		if why != "" {
			s.Log.Info("CI fix round held", "issue", n, "head", sha, "reason", why)
		}
		return false, head, err
	}
	started, err = s.actOnFailedHead(ctx, c)
	return started, head, err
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
func (s *Service) ciFixHold(ctx context.Context, c ciFixCandidate, kind string, comments []forge.Comment) (string, error) {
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
	due, err := s.reviewDue(ctx, n, c.state, kind, c.sha, comments, c.pr)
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

// reviewDue tells whether a reviewer round of head sha is due (TD-5): an implementer pushed it, the
// state has an agent of its own, and no approval record nor bot review names the head.
func (s *Service) reviewDue(ctx context.Context, n int64, state workflow.State, kind, sha string, comments []forge.Comment, pr forge.PullRequest) (bool, error) {
	if kind != headByImplementer || state.OnEnter == nil {
		return false, nil
	}
	for _, c := range comments {
		if e, ok := reviewRecord(c, s.Bot, n); ok && e.Kind == reviewEventApprove && strings.EqualFold(e.Head, sha) {
			return false, nil
		}
	}
	reviews, err := s.T.ListReviews(ctx, pr.Number)
	if err != nil {
		return false, fmt.Errorf("reviews of #%d: %w", pr.Number, err)
	}
	for _, rv := range reviews {
		if rv.Author != s.Bot {
			continue
		}
		for _, m := range reviewMarker.FindAllStringSubmatch(rv.Body, -1) {
			if sameTicket(m[1], n) && strings.EqualFold(m[4], sha) {
				return false, nil
			}
		}
	}
	return true, nil
}

// actOnFailedHead reads the failed jobs and the waiting handoffs, then starts the round or posts the
// D13 comment (FR-8). A failed read starts nothing and writes nothing (EC-6).
func (s *Service) actOnFailedHead(ctx context.Context, c ciFixCandidate) (bool, error) {
	n := c.is.Number
	jobs, err := s.ciFailedJobs(ctx, c.failed)
	if err != nil {
		s.Log.Warn("CI fix: cannot list the failed jobs of the head", "issue", n, "head", c.sha, "error", err)
		return false, nil
	}
	pending, err := s.waitingHandoffs(ctx, c.pr)
	if err != nil {
		s.Log.Warn("CI fix: cannot read the CI handoffs of the pull request", "issue", n, "head", c.sha, "error", err)
		return false, nil
	}
	if d13Held(pending, c.failed) {
		posted, err := s.claimCIFix(ctx, c, ciFixHandoff, handoffHoldBody(c, jobs, pending))
		if posted {
			s.Log.Info("CI fix round held by a waiting CI handoff: comment posted", "issue", n, "head", c.sha, "reason", "waiting CI handoff", "handoffs", len(pending))
		}
		return false, err
	}
	started, err := s.claimCIFix(ctx, c, ciFixRound, s.ciFixRoundBody(c, jobs))
	if started {
		s.Log.Info("CI fix round started by the engine", "issue", n, "head", c.sha, "reason", "CI failed", "to", c.back.ID, "failed_workflows", len(c.failed))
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
	fmt.Fprintf(&b, "🤖 **CI fix round started by the engine** (`autonomy: auto`): CI failed on the head `%s` of %s, so the ticket goes back to **%s**, where %s works only on making the failed jobs pass. The engine starts this round once for this head.\n\n",
		shortSHA(c.sha), c.pr.URL, c.back.Column, who)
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
