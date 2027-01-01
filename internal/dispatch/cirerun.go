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

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// The rerun of a cancelled CI under `auto` (#822): at each reconcile, a ticket in review whose pull request
// head has a CI that ended, with no failure and a cancelled run, gets that CI rerun, once for each head. A run
// that failed only because its jobs lost their runner or its Docker daemon counts as a cancelled one, and shares
// that one rerun (#823, cilost.go). Two hidden records in the bot's comments drive it:
//   - ci-rerun (TD-6 of #810): the engine acted on this head, with what became of each cancelled run. It is
//     written before the platform is asked, so that two reconciles ask once;
//   - ci-rerun-told (TD-7 of #810): the ticket was told that the rerun did not help.
//
// A head with a ci-rerun record never gets a second request. Only the harness account's comments count, and
// neutralise breaks both markers in agent and person text.

const (
	ciRerunRecordFmt = "<!-- ai-harness:ci-rerun #%d head=%s runs=%s -->"
	ciRerunToldFmt   = "<!-- ai-harness:ci-rerun-told #%d head=%s -->"

	// Why a run is in a record: it was cancelled, or it lost its runner or its Docker daemon.
	rerunCancelled = "cancelled"
	rerunLost      = "lost"

	// What became of a run, as a record names it: the platform was asked, it refused, or nothing was asked
	// since no job of the run had started.
	rerunAsked     = "asked"
	rerunRefused   = "refused"
	rerunUnstarted = "unstarted"

	// rerunLimit is how long after its record a rerun may show no new result (EC-10 of #822).
	rerunLimit = 30 * time.Minute

	// maxRerunJobs is how many jobs of a run a comment names, and maxRerunReason the most bytes of
	// the platform's reason.
	maxRerunJobs   = 10
	maxRerunReason = 600
)

var (
	ciRerunRecordRe = regexp.MustCompile(`<!-- ai-harness:ci-rerun #(\d+) head=(\S+) runs=(\S*) -->`)
	ciRerunEntryRe  = regexp.MustCompile(`^(\d+):(\d+):(cancelled|lost):(asked|refused|unstarted)$`)
	// anyCIRerun finds both markers, which only the engine writes (neutralise).
	anyCIRerun = regexp.MustCompile(`(?i)ai-harness:ci-rerun`)
)

// rerunState is where the rerun of a ticket's head stands.
type rerunState int

const (
	// rerunNone is a head with nothing to rerun or to tell.
	rerunNone rerunState = iota
	// rerunDue is a cancelled CI, or one that lost its runner, that the engine can rerun.
	rerunDue
	// rerunNotStarted is a cancelled CI of which no run had started a job: the ticket is told (FR-6).
	rerunNotStarted
	// rerunUnderWay is a rerun that goes on, or whose result the platform does not show yet.
	rerunUnderWay
	// rerunUseless is a rerun that did not help.
	rerunUseless
)

// rerunRun is a cancelled or a failed run of the head.
type rerunRun struct {
	forge.Run
	jobs []forge.Job
	// verdict is why a failed run failed, notJudged on a cancelled one, and causes the cause of each job whose log
	// this reconcile recognised.
	verdict ciVerdictOf
	causes  map[int64]string
	// outcome is the word of the record, and why and action tell a person of a run that is not rerun.
	outcome, why, action string
}

// end is when the run's last job ended, in Unix seconds, 0 when none has an end: with the id, it tells one
// result of a run from the next (TD-7 of #810).
func (r rerunRun) end() int64 {
	if at := lastEnd(r.jobs); !at.IsZero() {
		return at.Unix()
	}
	return 0
}

// cause is why the run is to be rerun, as a record names it.
func (r rerunRun) cause() string {
	if r.verdict == lostRunner {
		return rerunLost
	}
	return rerunCancelled
}

// started tells whether a runner took one of the jobs. One took a job whose log shows that it was lost.
func (r rerunRun) started() bool {
	return r.verdict == lostRunner || slices.ContainsFunc(r.jobs, func(j forge.Job) bool { return !j.Started.IsZero() || len(j.Steps) > 0 })
}

// ciRerun is what the check of a ticket found.
type ciRerun struct {
	state rerunState
	is    forge.Issue
	pr    forge.PullRequest
	sha   string
	// failed are the failed runs of a head whose runs have all ended.
	failed []rerunRun
	// runs are the runs to rerun or to tell of: the cancelled ones, then those that lost their runner.
	runs []rerunRun
	// told tells that the ticket was told of a rerun that did not help.
	told bool
	// why is why such a CI is not rerun now, "" when that is worth no line.
	why string
}

// StartCIReruns is the reconcile step of #822 and #823: for every open ticket in review under `auto` whose pull
// request head has a cancelled CI, or one that failed because it lost its runner, it asks the platform to rerun it,
// or tells the ticket why it cannot, or that it did not help. It comes before StartCIFixes, which starts no round
// for a CI that this step found to have lost its runner. A ticket's error does not stop the others; the errors are
// joined. It returns how many runs the platform accepted to rerun.
func (s *Service) StartCIReruns(ctx context.Context) (int, error) {
	if s.States == nil || s.Reruns == nil {
		return 0, nil
	}
	issues, err := s.T.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		return 0, fmt.Errorf("list open issues: %w", err)
	}
	asked := 0
	var errs []error
	for _, is := range issues {
		if is.IsPull {
			continue
		}
		n, err := s.ciRerunTicket(ctx, is)
		asked += n
		if err != nil {
			s.Log.Error("CI rerun: the ticket is left to the next reconcile", "issue", is.Number, "error", err)
			errs = append(errs, fmt.Errorf("#%d: %w", is.Number, err))
		}
	}
	return asked, errors.Join(errs...)
}

// ciRerunTicket checks one ticket and acts on its head. What cannot be read leaves the ticket to the next
// reconcile, and does not fail the step.
func (s *Service) ciRerunTicket(ctx context.Context, is forge.Issue) (int, error) {
	p, err := s.ciRerunCheck(ctx, is)
	if err == nil && anyNotJudged(p.failed) {
		s.judgeCI(ctx, p)
		p, err = s.ciRerunCheck(ctx, is)
	}
	if err == nil && s.acts(p) {
		// A fresh read before any write: a label, the level, the head or a run may have changed (FR-4).
		if is, err = s.T.GetIssue(ctx, is.Number); err != nil {
			return 0, fmt.Errorf("get issue #%d: %w", p.is.Number, err)
		}
		p, err = s.ciRerunCheck(ctx, is)
	}
	if s.ciUnread == nil {
		s.ciUnread = map[int64]bool{}
	}
	s.ciUnread[p.is.Number] = err != nil
	var unread *ciFixUnread
	if errors.As(err, &unread) {
		s.Log.Warn("CI rerun: "+unread.what, append([]any{"issue", is.Number, "head", p.sha, "error", unread.err}, unread.args...)...)
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if p.why != "" {
		s.logReruns(p, p.runs, p.why)
	}
	switch {
	case !s.acts(p):
		return 0, nil
	case p.state == rerunUseless:
		s.logReruns(p, p.runs, "the rerun did not help")
		return 0, s.sayOnce(ctx, p.is.Number, fmt.Sprintf(ciRerunToldFmt, p.is.Number, p.sha), rerunUselessBody(p))
	}
	return s.claimCIRerun(ctx, p)
}

// acts tells whether the step writes something about what the check found. Nothing starts without a kill switch
// known to be off (FR-9), but a rerun made before is still told of.
func (s *Service) acts(p ciRerun) bool {
	switch p.state {
	case rerunDue, rerunNotStarted:
		return s.KillSwitch == KillSwitchOff
	case rerunUseless:
		return !p.told
	case rerunNone, rerunUnderWay:
	}
	return false
}

func (s *Service) logReruns(p ciRerun, runs []rerunRun, cause string) {
	for _, r := range runs {
		s.Log.Info("CI run not rerun", "issue", p.is.Number, "pull", p.pr.Number, "head", p.sha, "run", r.ID, "cause", cause)
	}
}

// ciRerunCheck decides, only by reading, where the rerun of a ticket stands; the label needs/you reads it too
// (turnFacts). The checks that read no CI come first.
func (s *Service) ciRerunCheck(ctx context.Context, is forge.Issue) (ciRerun, error) {
	p, n := ciRerun{is: is}, is.Number
	w, state, ok := s.currentState(is)
	if !ok || !is.Open || !nextactions.ReviewsWork(w, state) || heldByLabel(is) != "" || is.HasLabel(labelIgnore) {
		return p, nil
	}
	comments, err := s.T.ListComments(ctx, n)
	if err != nil {
		return p, fmt.Errorf("list comments of #%d: %w", n, err)
	}
	if auto, err := s.autoLevel(ctx, n, comments); err != nil || !auto {
		return p, err
	}
	if p.pr, err = s.pullForIssue(ctx, n); errors.Is(err, forge.ErrNotFound) {
		return p, nil
	} else if err != nil {
		return p, fmt.Errorf("pull request of #%d: %w", n, err)
	}
	if p.pr.Fork {
		return p, nil
	}
	sha, err := s.T.BranchHead(ctx, p.pr.Head)
	if err != nil {
		return p, &ciFixUnread{what: "cannot read the head of the pull request", err: err, args: []any{"branch", p.pr.Head}}
	}
	p.sha = strings.ToLower(sha)
	runs, err := s.T.CommitRuns(ctx, p.sha)
	if err != nil {
		return p, &ciFixUnread{what: "cannot list the CI runs of the head", err: err}
	}
	v := ciVerdict(runs)
	rec, acted := readCIRerun(comments, s.Bot, n, p.sha)
	if v.ended {
		if p.failed, err = s.readFailed(ctx, is, p.sha, v.failed, rec); err != nil {
			return p, &ciFixUnread{what: "cannot list the jobs of a failed run", err: err}
		}
	}
	switch {
	case acted && !rec.asked(): // its comment told the ticket
		return p, nil
	case acted && !v.ended:
		p.state = rerunUnderWay
		return p, nil
	case !v.ended || !allLost(p.failed) || len(v.cancelled)+len(p.failed) == 0:
		return p, nil
	}
	for _, r := range v.cancelled {
		jobs, err := s.T.RunJobs(ctx, r.ID)
		if err != nil {
			return p, &ciFixUnread{what: "cannot list the jobs of a cancelled run", err: err, args: []any{"run", r.ID}}
		}
		p.runs = append(p.runs, rerunRun{Run: r, jobs: jobs})
	}
	p.runs = append(p.runs, p.failed...)
	if acted {
		s.readRerunResult(&p, rec)
		told := fmt.Sprintf(ciRerunToldFmt, n, p.sha)
		p.told = slices.ContainsFunc(comments, func(c forge.Comment) bool { return s.isBot(c.Author) && strings.Contains(c.Body, told) })
		return p, nil
	}
	s.planRerun(&p)
	return p, nil
}

// planRerun settles a head that the engine did not act on: each run that had started is to be rerun.
func (s *Service) planRerun(p *ciRerun) {
	switch {
	case s.Reruns != nil && s.KillSwitch == KillSwitchUnknown: // elsewhere, an empty value is a variable that is not set (A-6)
		p.why = "HARNESS_PAUSED is not passed to the reconcile (the harness workflow must set it)"
		return
	case s.Reruns != nil && s.KillSwitch == KillSwitchOn:
		p.why = "HARNESS_PAUSED is set"
	}
	p.state = rerunNotStarted
	for i := range p.runs {
		r := &p.runs[i]
		if r.started() {
			r.outcome, p.state = rerunAsked, rerunDue
			continue
		}
		r.outcome, r.why, r.action = rerunUnstarted, "it was cancelled before any of its jobs started", "check that a runner takes its jobs, then rerun it"
	}
}

// readRerunResult settles a head whose CI the engine reran, and is cancelled or lost its runner (TD-7 of #810): a
// run that shows no new result is waited for until rerunLimit. A run that was not rerun is told by the record's
// comment.
func (s *Service) readRerunResult(p *ciRerun, rec ciRerunRecord) {
	late := s.now().Sub(rec.at) >= rerunLimit
	var useless []rerunRun
	waits := false
	for _, r := range p.runs {
		e, known := rec.runs[r.ID]
		switch {
		case known && e.outcome != rerunAsked:
		case !known || !r.shows(e):
			r.why = r.afterRerun(e)
			useless = append(useless, r)
		case late:
			r.why = fmt.Sprintf("%d minutes after the rerun was asked, the platform still shows the result from before it", int(rerunLimit.Minutes()))
			useless = append(useless, r)
		default:
			waits = true
		}
	}
	p.runs = useless
	switch {
	case waits:
		p.state = rerunUnderWay
	case len(useless) > 0:
		p.state = rerunUseless
	}
}

// afterRerun is what became of the run after a rerun for e, the zero entry for a run with a new id.
func (r rerunRun) afterRerun(e ciRerunEntry) string {
	what := "cancelled"
	if r.verdict == lostRunner {
		what = "its runner or its Docker daemon was lost"
	}
	if e.cause == "" || e.cause == r.cause() {
		what += " again"
	}
	return what + " after the rerun"
}

// shows tells whether the run shows no result newer than the recorded one. The list of runs may trail the jobs:
// jobs that have not ended, or have no end, are those of the rerun, not its result.
func (r rerunRun) shows(e ciRerunEntry) bool {
	goesOn := slices.ContainsFunc(r.jobs, func(j forge.Job) bool { return j.Status != forge.RunCompleted })
	return goesOn || r.end() == 0 || r.end() == e.end
}

// ciRerunEntry is a run of a record: when it had ended, why it is there, and what became of it.
type ciRerunEntry struct {
	end            int64
	cause, outcome string
}

// lostAndAsked tells whether the engine asked for the rerun of a run that had lost its runner.
func (e ciRerunEntry) lostAndAsked() bool { return e.cause == rerunLost && e.outcome == rerunAsked }

// ciRerunRecord is a bot comment that records that the engine acted on a head.
type ciRerunRecord struct {
	comment int64
	at      time.Time
	runs    map[int64]ciRerunEntry
}

// asked tells whether the engine asked for a rerun of one of the runs.
func (r ciRerunRecord) asked() bool {
	for _, e := range r.runs {
		if e.outcome == rerunAsked {
			return true
		}
	}
	return false
}

// leftOut tells whether the record's comment tells a person of a run that is not rerun: refused, or never started.
func (r ciRerunRecord) leftOut() bool {
	for _, e := range r.runs {
		if e.outcome != rerunAsked {
			return true
		}
	}
	return false
}

// readCIRerun is the oldest record of head sha of the ticket. An entry that cannot be read is left out.
func readCIRerun(comments []forge.Comment, bot string, ticket int64, sha string) (ciRerunRecord, bool) {
	var oldest ciRerunRecord
	found := false
	for _, c := range comments {
		if !strings.EqualFold(c.Author, bot) || found && c.ID >= oldest.comment {
			continue
		}
		for _, m := range ciRerunRecordRe.FindAllStringSubmatch(c.Body, -1) {
			if !sameTicket(m[1], ticket) || !strings.EqualFold(m[2], sha) {
				continue
			}
			oldest, found = ciRerunRecord{comment: c.ID, at: c.CreatedAt, runs: map[int64]ciRerunEntry{}}, true
			for _, text := range strings.Split(m[3], ",") {
				e := ciRerunEntryRe.FindStringSubmatch(text)
				if e == nil {
					continue
				}
				id, idErr := strconv.ParseInt(e[1], 10, 64)
				end, endErr := strconv.ParseInt(e[2], 10, 64)
				if idErr == nil && endErr == nil {
					oldest.runs[id] = ciRerunEntry{end: end, cause: e[3], outcome: e[4]}
				}
			}
			break
		}
	}
	return oldest, found
}

// claimCIRerun writes the record, then asks for the reruns, in the order of TD-6 of #810: the comment with the
// record, the oldest record wins, the requests, then the edit that tells of the refused ones. When nothing was
// accepted and a request failed for a passing cause, the comment is withdrawn and the head keeps its rerun.
func (s *Service) claimCIRerun(ctx context.Context, p ciRerun) (int, error) {
	n := p.is.Number
	mine, err := s.T.Comment(ctx, n, rerunBody(p))
	if err != nil {
		return 0, fmt.Errorf("post the CI rerun record of %s on #%d: %w", shortSHA(p.sha), n, err)
	}
	comments, err := s.T.ListComments(ctx, n)
	if err != nil {
		return 0, s.withdrawCIRerun(ctx, p, mine.ID, fmt.Errorf("list comments of #%d: %w", n, err))
	}
	if first, ok := readCIRerun(comments, s.Bot, n, p.sha); ok && first.comment != mine.ID {
		s.logReruns(p, p.runs, "another run acted on this head first")
		if err := s.T.DeleteComment(ctx, mine.ID); err != nil {
			s.Log.Warn("CI rerun: cannot delete a second record", "issue", n, "pull", p.pr.Number, "head", p.sha, "error", err)
		}
		return 0, nil
	}
	accepted, refused, passing := s.askReruns(ctx, p)
	if accepted == 0 && passing > 0 {
		return 0, s.withdrawCIRerun(ctx, p, mine.ID, nil)
	}
	if refused+passing > 0 {
		if err := s.T.EditComment(ctx, mine.ID, rerunBody(p)); err != nil {
			return accepted, fmt.Errorf("tell #%d of the refused CI rerun of %s: %w", n, shortSHA(p.sha), err)
		}
	}
	return accepted, nil
}

// withdrawCIRerun deletes the record of a head whose rerun was not asked, or failed for a passing cause. When
// the delete fails too, the head gets no rerun, and is told as one that did not help. It returns cause, with the
// delete's failure when any.
func (s *Service) withdrawCIRerun(ctx context.Context, p ciRerun, id int64, cause error) error {
	if err := s.T.DeleteComment(ctx, id); err != nil {
		return errors.Join(cause, fmt.Errorf("withdraw the CI rerun record of %s: %w", shortSHA(p.sha), err))
	}
	return cause
}

// askReruns asks the platform to rerun each run of p that is to be, and marks in p.runs the ones that are not.
// It counts the accepted, the refused and the failed for a passing cause. It is the one caller of forge.Reruns.
func (s *Service) askReruns(ctx context.Context, p ciRerun) (accepted, refused, passing int) {
	for i := range p.runs {
		r := &p.runs[i]
		log := s.Log.With("issue", p.is.Number, "pull", p.pr.Number, "head", p.sha, "run", r.ID)
		if r.outcome != rerunAsked {
			log.Info("CI run not rerun", "cause", r.why)
			continue
		}
		err := s.Reruns.RerunRun(ctx, r.ID)
		if err != nil {
			// The platform may have started it before the call failed, or a person did meanwhile.
			if now, readErr := s.T.Run(ctx, r.ID); readErr == nil && !now.Ended() {
				log.Info("the CI run goes on after a failed request", "error", err)
				err = nil
			}
		}
		if err == nil {
			accepted++
			log.Info("CI rerun asked by the engine", "cause", r.cause())
			continue
		}
		log.Warn("CI run not rerun", "cause", err)
		var known bool
		r.outcome = rerunRefused
		if r.why, r.action, known = rerunRefusal(err); known {
			refused++
		} else {
			passing++
		}
	}
	return accepted, refused, passing
}

// rerunRefusal is why the platform does not rerun a run, and what a person does; known is false for a passing
// cause.
func rerunRefusal(err error) (why, action string, known bool) {
	byHand := "rerun it from its page, or push a new commit"
	var refused *forge.RerunRefusedError
	switch {
	case errors.Is(err, forge.ErrForbidden):
		return "the harness account may not rerun Actions runs",
			"rerun it from its page. For the next ones, give the account that right. When it is an App: set its **Actions** permission to **Read and write**, then accept it on the installation of this repository. Otherwise: give the account write access to the repository, and its token the scope `write:repository`", true
	case errors.Is(err, forge.ErrNotFound):
		return "the engine cannot rerun it: the platform offers no rerun, or no longer has this run", byHand, true
	case errors.As(err, &refused):
		return "the platform refused: `" + safeText(refused.Reason, maxRerunReason) + "`", byHand, true
	}
	return "the request to the platform failed", byHand, false
}

// rerunLine names a run and its cancelled jobs, or the failed ones with what each lost, with their links, as the
// start of a list item.
func rerunLine(r rerunRun) string {
	lost := r.verdict == lostRunner
	var jobs []string
	more := 0
	for _, j := range r.jobs {
		switch {
		case lost && !failedConclusion(j.Conclusion) || !lost && j.Conclusion != forge.RunCancelled:
		case len(jobs) == maxRerunJobs:
			more++
		default:
			name := mdLink("`"+safeName(j.Name)+"`", j.URL)
			if lost {
				name += " (" + cmp.Or(r.causes[j.ID], lostUnknown) + ")"
			}
			jobs = append(jobs, name)
		}
	}
	line := "- " + mdLink("workflow `"+safeName(r.Workflow)+"`", r.URL)
	if len(jobs) > 0 {
		kind := "cancelled"
		if lost {
			kind = "failed"
		}
		line += ", " + kind + " jobs: " + strings.Join(jobs, ", ")
	}
	if more > 0 {
		line += fmt.Sprintf(" and %d more", more)
	}
	return line
}

// rerunReason is what happened to the CI of a head, and the word for its runs.
func rerunReason(runs []rerunRun) (what, kind string) {
	lost := slices.ContainsFunc(runs, func(r rerunRun) bool { return r.cause() == rerunLost })
	cancelled := slices.ContainsFunc(runs, func(r rerunRun) bool { return r.cause() == rerunCancelled })
	switch {
	case lost && cancelled:
		return "CI was cancelled, or lost its runner or its Docker daemon,", "runs"
	case lost:
		return "CI lost its runner or its Docker daemon", "runs"
	}
	return "CI was cancelled", "cancelled runs"
}

// rerunBody is the 🤖 comment of a head the engine acted on (FR-5, FR-6): the runs it reruns, then the ones it
// does not with the cause and the action, ending with the record.
func rerunBody(p ciRerun) string {
	var rerun, not strings.Builder
	record := make([]string, 0, len(p.runs))
	for _, r := range p.runs {
		record = append(record, fmt.Sprintf("%d:%d:%s:%s", r.ID, r.end(), r.cause(), r.outcome))
		if r.outcome == rerunAsked {
			rerun.WriteString(rerunLine(r) + "\n")
			continue
		}
		fmt.Fprintf(&not, "%s. Not rerun: %s. **To do:** %s.\n", rerunLine(r), r.why, r.action)
	}
	var b strings.Builder
	what, kind := rerunReason(p.runs)
	if rerun.Len() > 0 {
		fmt.Fprintf(&b, "🤖 **CI rerun by the engine** (`autonomy: auto`): %s on the head `%s` of %s, so the engine reruns it, whole. It does so once for each head.\n\n%s", what, shortSHA(p.sha), p.pr.URL, rerun.String())
		if not.Len() > 0 {
			fmt.Fprintf(&b, "\nThe engine does not rerun the other %s:\n\n%s", kind, not.String())
		}
		b.WriteString("\nTo steer: `/ai stop` pauses the ticket, or add `--autonomy guided` to your next command so that the engine reruns no CI.\n")
	} else {
		fmt.Fprintf(&b, "🤖 **CI not rerun** (`autonomy: auto`): %s on the head `%s` of %s, and the engine does not rerun it.\n\n%s", what, shortSHA(p.sha), p.pr.URL, not.String())
	}
	fmt.Fprintf(&b, "\n"+ciRerunRecordFmt, p.is.Number, p.sha, strings.Join(record, ","))
	return b.String()
}

// rerunUselessBody is the comment on a head whose rerun did not help (FR-6); sayOnce adds its marker.
func rerunUselessBody(p ciRerun) string {
	var b strings.Builder
	fmt.Fprintf(&b, "🤖 **The CI rerun did not help** (`autonomy: auto`): the engine reran the CI of the head `%s` of %s, and does not rerun it a second time.\n\n", shortSHA(p.sha), p.pr.URL)
	for _, r := range p.runs {
		fmt.Fprintf(&b, "%s: %s.\n", rerunLine(r), r.why)
	}
	kind := nextactions.HoldCICancelled
	if slices.ContainsFunc(p.runs, func(r rerunRun) bool { return r.cause() == rerunLost }) {
		kind = nextactions.HoldCILost
	}
	fmt.Fprintf(&b, "\n**To do:** %s.", nextactions.Hold{Kind: kind}.Action())
	return b.String()
}
