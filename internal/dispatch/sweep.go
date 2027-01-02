package dispatch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

var (
	hiddenMarker = regexp.MustCompile(`<!-- ai-harness:[^>]*-->`)
	runLogLink   = regexp.MustCompile(`\[Run log\]\(([^)]+)\)`)
	// lostMarker is on a state run's claim that the sweep found lost the first time: the run's agent is
	// due again once (due, resumeFixRound).
	lostMarker = regexp.MustCompile(`<!-- ai-harness:lost run=(\d+) -->`)
)

// claimPrefix starts the placeholder comment a run posts before its agent starts.
const claimPrefix = "⏳"

// sweptPrefix starts every text the sweep writes over a claim, lost or stale.
const sweptPrefix = "⚠️ **This run"

// sweptClaim reports whether the sweep rewrote a claim: it carries the loss marker or the sweep's text.
func sweptClaim(body string) bool {
	return lostMarker.MatchString(body) || strings.HasPrefix(strings.TrimSpace(body), sweptPrefix)
}

// Sweep ends the runs that never reported. When the runner kills a job (its time limit, a lost
// runner), the engine cannot edit its placeholder: the ticket keeps ai/working and a "working" comment
// for good. Two rules end such a run, on open issues and open pull requests alike:
//   - the status rule: the platform reports the run that a "⏳" claim links as ended. A state run of
//     the ticket's current stay is run again once (the claim gets the loss marker and ai/working goes);
//     a command, a run of an earlier stay or a re-run that was lost too fails (ai/failed);
//   - the age rule: ai/working is older than the maximum age, for a run the status rule does not end.
//
// It also completes a hand-over, of a lost run or of one that the next job continues (#841), whose job ended
// after the comment was marked and before ai/working went.
type Sweep struct {
	T   Forge
	Bot string
	// Catalog tells the ticket's current stay in its state, so a run of an earlier one is not re-run.
	Catalog workflow.Catalog
	// Next, when not nil, adds the "Next possible actions" block to a failure comment and brings the
	// description block up to date.
	Next *NextActions
	// Log may be nil.
	Log *slog.Logger
	// beforeAct, when set, is called after the run statuses are read and before the comments are read
	// again (a test's hook).
	beforeAct func()
}

const (
	// minStaleAfter is the least StaleAfter gives.
	minStaleAfter = 70 * time.Minute
	// staleMargin is what StaleAfter leaves a job past its time limit.
	staleMargin = 15 * time.Minute
)

// StaleAfter is the maximum age of a run for Sweep.Run, in a repository whose agents job may last
// jobTimeout: longer than the job, so that the age rule fails no run that is still alive.
func StaleAfter(jobTimeout time.Duration) time.Duration {
	return max(minStaleAfter, jobTimeout+staleMargin)
}

// SweepResult counts what a sweep did.
type SweepResult struct {
	// Stale counts the runs the age rule failed.
	Stale int
	// LostRerun counts the lost runs handed to a re-run, LostFailed those failed as lost.
	LostRerun, LostFailed int
	// Continued counts the runs that the job deadline stopped and that the sweep released for the next job
	// to continue, as their own job ended before it did.
	Continued int
}

// claimState is what the sweep knows of a claim's run.
type claimState int

const (
	claimUnknown claimState = iota // no run id, or a status that could not be read
	claimLive                      // queued or in progress
	claimLost                      // ended, while the claim still says it works
)

// runClaim is an unreplaced "⏳" claim of the bot, with its run.
type runClaim struct {
	comment forge.Comment
	runID   int64
	run     forge.Run
	state   claimState
}

func (w Sweep) log() *slog.Logger {
	if w.Log == nil {
		return slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return w.Log
}

// Run sweeps the open issues and pull requests that carry ai/working. A ticket that cannot be swept
// is logged, and its error returned with the others once every ticket was tried; only a failure to
// list them ends the sweep at once.
func (w Sweep) Run(ctx context.Context, now time.Time, maxAge time.Duration) (SweepResult, error) {
	var res SweepResult
	issues, err := w.T.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		return res, fmt.Errorf("list open issues: %w", err)
	}
	// ListIssues never returns pull requests: a pull request is an issue for its labels and
	// comments, so each open one is fetched as an issue.
	pulls, err := w.T.ListPullRequests(ctx)
	if err != nil {
		return res, fmt.Errorf("list open pull requests: %w", err)
	}
	var errs []error
	for _, pr := range pulls {
		is, err := w.T.GetIssue(ctx, pr.Number)
		if err != nil {
			errs = append(errs, fmt.Errorf("get pull request #%d: %w", pr.Number, err))
			continue
		}
		issues = append(issues, is)
	}
	for _, is := range issues {
		if !is.HasLabel(labelWorking) {
			continue
		}
		if err := w.sweepOne(ctx, is, now, maxAge, &res); err != nil {
			w.log().Error("cannot sweep the ticket", "issue", is.Number, "error", err)
			errs = append(errs, err)
		}
	}
	return res, errors.Join(errs...)
}

// sweepOne sweeps one ticket with ai/working.
func (w Sweep) sweepOne(ctx context.Context, is forge.Issue, now time.Time, maxAge time.Duration, res *SweepResult) error {
	events, err := w.T.LabelEvents(ctx, is.Number)
	if err != nil {
		return fmt.Errorf("label events of #%d: %w", is.Number, err)
	}
	var since time.Time
	for _, e := range events {
		if e.Added && e.Label == labelWorking {
			since = e.CreatedAt
		}
	}
	aged := !since.IsZero() && now.Sub(since) >= maxAge
	entry := int64(-1) // no current stay: a state run is never re-run
	if _, st, ok := stateOf(w.Catalog, is); ok {
		entry = entryID(events, st.Label)
	}
	comments, err := w.T.ListComments(ctx, is.Number)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", is.Number, err)
	}
	claims := w.readClaims(ctx, is.Number, comments)
	var lost []runClaim
	others := false // a claim whose run may still be going
	for _, c := range claims {
		if c.state == claimLost {
			lost = append(lost, c)
		} else {
			others = true
		}
	}
	if len(lost) == 0 {
		if last := w.lastRecord(comments, entry); len(claims) == 0 && last != nil {
			switch {
			case lostMarker.MatchString(last.Body):
				// A reconcile marked the run lost, then stopped before ai/working went (EC-14).
				if err := w.release(ctx, is.Number); err != nil {
					return err
				}
				w.log().Info("lost run handed to a re-run", "issue", is.Number, "outcome", "re-run")
				res.LostRerun++
				return nil
			case toContinue(last.Body):
				// A job reported the run that the next one continues, then ended before ai/working went (EC-13 of #841).
				if err := w.release(ctx, is.Number); err != nil {
					return err
				}
				w.log().Info("stopped run handed over: the next job continues it", "issue", is.Number)
				res.Continued++
				return nil
			}
		}
		if !aged {
			return nil
		}
		return w.failStale(ctx, is, since, res)
	}
	return w.handleLost(ctx, is, lost, others, aged, since, entry, res)
}

// readClaims returns the bot's unreplaced run claims, with the status of the run each links: one
// read per claim with a run id (NFR-1). A status that cannot be read leaves the claim unknown.
func (w Sweep) readClaims(ctx context.Context, number int64, comments []forge.Comment) []runClaim {
	var out []runClaim
	for _, c := range comments {
		if !w.isClaim(c) {
			continue
		}
		rc := runClaim{comment: c, runID: linkedRunID(c.Body)}
		if rc.runID != 0 {
			run, err := w.T.Run(ctx, rc.runID)
			switch {
			case err != nil:
				w.log().Warn("cannot read the run's status: the age rule applies", "issue", number, "run", rc.runID, "error", err)
			case run.Ended():
				rc.run, rc.state = run, claimLost
			default:
				rc.run, rc.state = run, claimLive
			}
		}
		out = append(out, rc)
	}
	return out
}

// isClaim tells a run claim: a bot comment that starts with "⏳" and links its run's log. The link
// tells it from the "⏳ This part waits for …" notice, which is no run.
func (w Sweep) isClaim(c forge.Comment) bool { return runningClaim(c, w.Bot) }

// runningClaim is isClaim for the bot of that login.
func runningClaim(c forge.Comment, bot string) bool {
	return c.Author == bot && strings.HasPrefix(strings.TrimSpace(c.Body), claimPrefix) && runLogLink.MatchString(c.Body)
}

// linkedRunID is the run id that ends a claim's [Run log] link, 0 when it has none (A-9).
func linkedRunID(body string) int64 {
	m := runLogLink.FindStringSubmatch(body)
	if m == nil {
		return 0
	}
	link := strings.TrimRight(m[1], "/")
	id, err := strconv.ParseInt(link[strings.LastIndex(link, "/")+1:], 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

// lastRecord is the latest run record of the ticket's current stay, nil for none. With the loss marker or
// the mark of a run to continue, that run was not run again yet.
func (w Sweep) lastRecord(comments []forge.Comment, entry int64) *forge.Comment {
	if entry < 0 {
		return nil
	}
	var last *forge.Comment
	for i, c := range comments {
		if c.Author != w.Bot {
			continue
		}
		if m := runMarker.FindStringSubmatch(c.Body); m != nil && m[2] == strconv.FormatInt(entry, 10) {
			last = &comments[i]
		}
	}
	return last
}

// failStale is the age rule: the latest claim says the run never reported, and the ticket gets
// ai/failed.
func (w Sweep) failStale(ctx context.Context, is forge.Issue, since time.Time, res *SweepResult) error {
	if err := failClaim(ctx, w.T, w.Bot, is.Number, since, failedBlock(ctx, w.T, w.Next, is)); err != nil {
		return err
	}
	if err := w.T.AddIssueLabels(ctx, is.Number, []string{labelFailed}); err != nil { // ai/* is exclusive: replaces ai/working
		return fmt.Errorf("label #%d: %w", is.Number, err)
	}
	if w.Next != nil {
		w.Next.Sync(ctx, w.T, is.Number)
	}
	res.Stale++
	return nil
}

// lostOutcome is what the sweep does with a lost claim.
type lostOutcome int

const (
	lostRerun       lostOutcome = iota // a first loss of a state run of the current stay
	lostFailState                      // a second loss, or a run of an earlier stay
	lostFailCommand                    // a command's run
)

// handleLost acts on the lost claims of a ticket, once the comments, read again, show them still
// unreplaced (FR-5). others tells that another claim's run may still be going: ai/working then stays,
// unless the age rule has fired (FR-17).
func (w Sweep) handleLost(ctx context.Context, is forge.Issue, lost []runClaim, others, aged bool, since time.Time, entry int64, res *SweepResult) error {
	if w.beforeAct != nil {
		w.beforeAct()
	}
	fresh, err := w.T.ListComments(ctx, is.Number)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", is.Number, err)
	}
	byID := map[int64]forge.Comment{}
	for _, c := range fresh {
		byID[c.ID] = c
	}
	type act struct {
		claim   runClaim
		outcome lostOutcome
		agent   string
	}
	var acts []act
	rerun := false
	for _, c := range lost {
		now, ok := byID[c.comment.ID]
		if !ok || !w.isClaim(now) {
			continue // the run reported meanwhile (EC-4)
		}
		c.comment = now
		a := act{claim: c, outcome: lostFailCommand}
		if m := runMarker.FindStringSubmatch(now.Body); m != nil {
			a.agent = m[1]
			e, _ := strconv.ParseInt(m[2], 10, 64)
			switch {
			case e != entry:
				a.outcome = lostFailState
			case !w.latestRecord(fresh, now, m[1], e):
				a.outcome = lostFailState // a later run of the stay superseded it: due never reads it
			case w.secondLoss(fresh, now, m[1], e):
				a.outcome = lostFailState
			default:
				a.outcome = lostRerun
			}
		}
		if a.outcome == lostRerun {
			rerun = true
		}
		acts = append(acts, a)
	}
	if len(acts) == 0 {
		return nil
	}
	// The labels are decided before any claim is written, so a claim never says it runs again on a
	// ticket that gets ai/failed. A re-run releases ai/working whatever else failed beside it.
	keep := others && !aged
	toFailed := !keep && (others || !rerun)
	if toFailed {
		for i := range acts {
			if acts[i].outcome == lostRerun {
				acts[i].outcome = lostFailState
			}
		}
	}
	block := ""
	if toFailed {
		block = failedBlock(ctx, w.T, w.Next, is)
	}
	for _, a := range acts {
		w.log().Warn("lost run: its job ended without a report", "issue", is.Number, "agent", a.agent, "run", a.claim.runID, "conclusion", a.claim.run.Conclusion)
		var body string
		outcome := "failed"
		if a.outcome == lostRerun {
			body = lostRerunBody(a.claim)
			outcome = "re-run"
		} else {
			body = nextactions.AppendTo(lostFailBody(a.claim, a.outcome), block)
		}
		if err := w.T.EditComment(ctx, a.claim.comment.ID, body); err != nil {
			return fmt.Errorf("rewrite the claim of the lost run %d on #%d: %w", a.claim.runID, is.Number, err)
		}
		w.log().Info("lost run handled", "issue", is.Number, "agent", a.agent, "run", a.claim.runID, "outcome", outcome)
		if a.outcome == lostRerun {
			res.LostRerun++
		} else {
			res.LostFailed++
		}
	}
	switch {
	case keep:
		return nil // another run still works on the ticket, and reports for it
	case others:
		// The age rule has fired for the claims left: the latest one says it never reported.
		if err := failClaim(ctx, w.T, w.Bot, is.Number, since, failedBlock(ctx, w.T, w.Next, is)); err != nil {
			return err
		}
		res.Stale++
		fallthrough
	case toFailed:
		if err := w.T.AddIssueLabels(ctx, is.Number, []string{labelFailed}); err != nil { // ai/* is exclusive: replaces ai/working
			return fmt.Errorf("label #%d: %w", is.Number, err)
		}
		if w.Next != nil {
			w.Next.Sync(ctx, w.T, is.Number)
		}
		return nil
	}
	return w.release(ctx, is.Number)
}

// latestRecord reports whether a claim is the latest run record of its agent and stay, the only one
// due reads.
func (w Sweep) latestRecord(comments []forge.Comment, claim forge.Comment, agentName string, entry int64) bool {
	runs := claimRecords(comments, w.Bot, agentName, entry)
	return len(runs) > 0 && runs[len(runs)-1].comment.ID == claim.ID
}

// secondLoss reports whether the run record before a lost claim, for the same agent and stay, was
// itself marked lost with no retry marker since: the claim is the automatic re-run of a lost run
// (A-3, A-8). Any other record in between (a deferral, a report) makes it a first loss.
func (w Sweep) secondLoss(comments []forge.Comment, claim forge.Comment, agentName string, entry int64) bool {
	runs := runRecords(comments, w.Bot, agentName, entry)
	var prev *forge.Comment
	for i := range runs {
		if runs[i].comment.ID == claim.ID {
			break
		}
		prev = &runs[i].comment
	}
	if prev == nil || !lostMarker.MatchString(prev.Body) {
		return false
	}
	for _, c := range comments {
		if c.Author == w.Bot && c.ID > prev.ID && c.ID < claim.ID && strings.Contains(c.Body, retryMarker) {
			return false
		}
	}
	return true
}

// release removes ai/working, so the label event starts the ticket's job, which runs the lost run's
// agent again. A label already gone counts as removed.
func (w Sweep) release(ctx context.Context, number int64) error {
	if err := w.T.RemoveIssueLabel(ctx, number, labelWorking); err != nil && !errors.Is(err, forge.ErrNotFound) {
		return fmt.Errorf("remove %s from #%d: %w", labelWorking, number, err)
	}
	if w.Next != nil {
		w.Next.Sync(ctx, w.T, number)
	}
	return nil
}

// lostLine says what the platform reported, with the link to the run's log.
func lostLine(c runClaim) string {
	conclusion := c.run.Conclusion
	if conclusion == "" {
		conclusion = "no conclusion"
	}
	line := fmt.Sprintf("The platform reports its job ended (%s) while this comment still said it was working, so the run's cost was not recorded.", conclusion)
	if m := runLogLink.FindStringSubmatch(c.comment.Body); m != nil {
		line += fmt.Sprintf(" [Run log](%s).", m[1])
	}
	return line
}

// lostRerunBody is a first lost state run's claim: the text, its hidden markers and the loss marker.
func lostRerunBody(c runClaim) string {
	return fmt.Sprintf("⚠️ **This run's job ended without a report: its runner was lost. Running it again once.** %s\n\n%s\n<!-- ai-harness:lost run=%d -->",
		lostLine(c), strings.Join(hiddenMarker.FindAllString(c.comment.Body, -1), "\n"), c.runID)
}

// lostFailBody is a lost run's claim that is not run again: a command, a run of an earlier stay, or a
// re-run that was lost too. It keeps the hidden markers, and gets no loss marker.
func lostFailBody(c runClaim, outcome lostOutcome) string {
	next := "Post the command again to retry."
	if outcome == lostFailState {
		next = "Comment `/ai retry` to run it again."
	}
	return fmt.Sprintf("⚠️ **This run never reported.** Its job ended without a report: its runner was most likely lost. %s %s\n\n%s",
		lostLine(c), next, strings.Join(hiddenMarker.FindAllString(c.comment.Body, -1), "\n"))
}

// failedBlock is the block for an issue the sweep is about to mark ai/failed: its labels as they will
// be, since the comment is rewritten before the label is set. It is empty without a builder.
func failedBlock(ctx context.Context, t Forge, next *NextActions, is forge.Issue) string {
	if next == nil {
		return ""
	}
	labels := make([]string, 0, len(is.Labels)+1)
	for _, l := range is.Labels {
		if !strings.HasPrefix(l, agentPrefix) { // the ai/* labels are one exclusive scope
			labels = append(labels, l)
		}
	}
	is.Labels = append(labels, labelFailed)
	block, _ := next.Block(ctx, t, is, 0, false)
	return block
}

// failClaim rewrites the issue's last placeholder, keeping its hidden markers so the run or the
// command still counts as handled. A non-empty block is added to the comment.
func failClaim(ctx context.Context, t Forge, bot string, number int64, since time.Time, block string) error {
	comments, err := t.ListComments(ctx, number)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", number, err)
	}
	for i := len(comments) - 1; i >= 0; i-- {
		c := comments[i]
		if c.Author != bot || !strings.HasPrefix(strings.TrimSpace(c.Body), claimPrefix) {
			continue
		}
		next := "Post the command again to retry."
		switch {
		case runMarker.MatchString(c.Body):
			next = "Comment `/ai retry` to run it again."
		case strings.Contains(c.Body, autoResolveLead):
			// An automatic `/ai resolve-conflicts` (TD-7 of #569): its record stays, so the tip gets no
			// second automatic run.
			next = "The engine does not start it again for this tip: post `/ai resolve-conflicts` to run it."
		}
		log := ""
		if m := runLogLink.FindStringSubmatch(c.Body); m != nil {
			log = fmt.Sprintf(" [Run log](%s).", m[1])
		}
		body := fmt.Sprintf("⚠️ **This run never reported.** It has been working since %s UTC: its job most likely hit the runner's time limit or lost its runner.%s %s\n\n%s",
			since.UTC().Format("2006-01-02 15:04"), log, next, strings.Join(hiddenMarker.FindAllString(c.Body, -1), "\n"))
		return t.EditComment(ctx, c.ID, nextactions.AppendTo(body, block))
	}
	return nil // no placeholder: the label alone was left behind
}
