package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// When the job deadline, the agent's timeout, a stall or a call refused for lack of time stops an
// implementer's or a reproducer's state run, the engine keeps its unfinished work (#724): it pushes the
// changes to the ticket's branch, and an implementer's go into a draft pull request that says they are unfinished. The
// run still fails, and the next run continues from the branch: after `/ai retry`, or once by itself after a
// stop by the job deadline (continuation.go). One place does it, saveUnfinished, after the run has failed and
// before its checkout is discarded (TD-4).

// saveLimit is how long after the job deadline the save may go on: the rest of JobReserve is for the
// report, the labels and the card (TD-7).
const saveLimit = 3 * time.Minute

// The states of a record of unfinished work.
const (
	unfinishedKept    = "kept"    // the branch holds unfinished work
	unfinishedSettled = "settled" // a later run delivered it
)

// unfinishedVersion is the version of the record this engine writes, and the only one it reads.
const unfinishedVersion = 1

var (
	// anyUnfinished finds the record and the markers of the statement (nextactions.UnfinishedBegin), which
	// only the engine writes (neutralise).
	anyUnfinished = regexp.MustCompile(`(?i)ai-harness:unfinished`)
	// unfinishedRe is the record, on a line of its own.
	unfinishedRe = regexp.MustCompile(`(?m)^<!-- ai-harness:unfinished (\{.*\}) -->$`)
)

// unfinishedRecord is the proof that a ticket's branch holds unfinished work (TD-1): hidden JSON in the
// run's report on the ticket, after its run tag. The statement in the pull request is for people only.
type unfinishedRecord struct {
	V      int    `json:"v"`
	State  string `json:"state"`
	Ticket int64  `json:"ticket"`
	Agent  string `json:"agent"`
	Branch string `json:"branch"`
	Pull   int64  `json:"pull"`   // 0 for none
	Opened bool   `json:"opened"` // the pull request was opened for unfinished work
	SHA    string `json:"sha"`
	Cause  string `json:"cause"`
	// Stop is the engine's sentence on what stopped the run.
	Stop   string                    `json:"stop"`
	Checks []nextactions.CheckResult `json:"checks"`
}

// line is the record as a report holds it. The JSON encoding escapes < and >, so nothing in it closes the
// comment.
func (u unfinishedRecord) line() (string, error) {
	b, err := json.Marshal(u)
	if err != nil {
		return "", fmt.Errorf("encode the record of unfinished work: %w", err)
	}
	return "<!-- ai-harness:unfinished " + string(b) + " -->", nil
}

// latestUnfinished is the newest record of the ticket among its comments; false when there is none. Only
// a comment of the harness account counts, and only a record after the comment's last run tag, where the
// engine puts nothing an agent or a person wrote (TD-2).
func (s *Service) latestUnfinished(comments []forge.Comment, ticket int64) (unfinishedRecord, bool) {
	var (
		newest unfinishedRecord
		id     int64
	)
	for _, c := range comments {
		if !s.isBot(c.Author) || c.ID < id {
			continue
		}
		body := strings.ReplaceAll(c.Body, "\r\n", "\n")
		tags := runMarker.FindAllStringIndex(body, -1)
		if len(tags) == 0 {
			continue
		}
		m := unfinishedRe.FindStringSubmatch(body[tags[len(tags)-1][1]:])
		if m == nil {
			continue
		}
		var u unfinishedRecord
		if err := json.Unmarshal([]byte(m[1]), &u); err != nil {
			s.Log.Warn("ignoring a record of unfinished work that cannot be read", "issue", ticket, "comment", c.ID, "error", err)
			continue
		}
		if u.V != unfinishedVersion || u.Ticket != ticket {
			continue
		}
		newest, id = u, c.ID
	}
	return newest, id != 0
}

// holdsUnfinished tells whether the head branch of the open pull request pr holds unfinished work of the
// ticket it implements, which it returns too.
func (s *Service) holdsUnfinished(ctx context.Context, pr forge.PullRequest) (ticket int64, kept bool, err error) {
	ticket, ok := LinkedIssue(pr)
	if !ok {
		return 0, false, nil
	}
	comments, err := s.T.ListComments(ctx, ticket)
	if err != nil {
		return ticket, false, fmt.Errorf("list comments of #%d: %w", ticket, err)
	}
	u, ok := s.latestUnfinished(comments, ticket)
	return ticket, ok && u.State == unfinishedKept && u.Branch == pr.Head, nil
}

// runWork is what an implementer's or a reproducer's run did on the ticket's branch: what saveUnfinished
// needs of it, and for `/ai resolve-conflicts`, keepPartial. Its methods do nothing on a nil one, which a
// run with no branch has.
type runWork struct {
	branch, base string
	// merge is the merge at the run's start, of mergedFrom.
	merge      gitops.MergeResult
	mergedFrom string
	// finished is set once an agent call of the run ended by itself.
	finished bool
	// report is the first reply with a `COMMIT:` line, which describes the whole change, without its
	// PR_DESCRIPTION: block: it goes into the commit message.
	report string
	// checks are the results of the last check step, made after the first calls agent calls of the run.
	checks []nextactions.CheckResult
	calls  int
	// committed is set once the run's change is committed for its delivery: push has its own way to keep
	// it (keep).
	committed bool
	// steps is what the base steps did (#843). rebuilt is set once the change was taken out of their merges,
	// for a push refused because of one (saveWithoutMerges).
	steps   baseSteps
	rebuilt bool
}

// answered notes an agent call that ended by itself with text.
func (w *runWork) answered(text string) {
	if w == nil {
		return
	}
	w.finished = true
	text, _ = splitDescription(text)
	if w.report == "" && commitLine.MatchString(text) {
		w.report = text
	}
}

// checked notes the results of a check step, made after calls agent calls.
func (w *runWork) checked(results []nextactions.CheckResult, calls int) {
	if w != nil {
		w.checks, w.calls = results, calls
	}
}

// unresolved are the files whose conflict of the merge at the run's start is not resolved (EC-5): those
// with conflict markers left, and until an agent call has finished, those git left without markers.
func (w *runWork) unresolved(work Workspace) []string {
	if len(w.merge.Conflicts) == 0 {
		return nil
	}
	left := slices.Clone(work.WithMarkers(w.merge.Conflicts))
	if !w.finished {
		left = append(left, w.merge.Unmarked...)
	}
	slices.Sort(left)
	return slices.Compact(left)
}

// stoppedByTime tells whether err ended a run whose unfinished work the engine keeps (TD-4): an
// implementer's or a reproducer's, stopped by the job deadline, by the agent's own timeout, by a stall
// (#813), or by a further call refused for lack of time. A run that also changed the git state, reached the usage limit,
// was paused or was marked lost never qualifies, nor one whose commit push has kept already. Two failures
// that a merge of the base step causes count as such a stop (keepsFailedWork, #843).
func (r *stateRun) stoppedByTime(err error) bool {
	return r.work != nil && r.kept == nil && (endedByTime(err) || keepsFailedWork(err))
}

// endedByTime tells whether a time limit ended the run, and nothing that rules out keeping its work: the
// rule of stoppedByTime and of `/ai resolve-conflicts` (#814).
func endedByTime(err error) bool {
	var (
		guard   *checkoutError
		jd      *jobDeadlineError
		tout    *agent.TimeoutError
		quiet   *agent.StalledError
		refused *refusedCallError
	)
	if _, limited := agent.UsageLimit(err); limited || errors.As(err, &guard) || errors.Is(err, errStopped) || errors.Is(err, errLost) {
		return false
	}
	return errors.As(err, &jd) || errors.As(err, &tout) || errors.As(err, &quiet) || errors.As(err, &refused)
}

// savedWork is what became of a stopped run's unfinished work, for its report.
type savedWork struct {
	// lost says why nothing was pushed; the fields below are empty then.
	lost string
	sha  string
	pull forge.PullRequest // the zero one for none
	// draft is whether pull is a draft; opened whether it was opened for unfinished work.
	draft, opened bool
	// earlier is the branch's kept record, if any, when the pull request was not read: its read failed, or
	// the agent opens none (a reproducer). The new record repeats its pull request, which pull leaves out.
	// It is nil otherwise.
	earlier      *unfinishedRecord
	ciHandedOver bool     // the run's CI changes are handed over in pull
	notes        []string // what went wrong after the push, and the CI handoff
	checks       []nextactions.CheckResult
	stop         string
}

// saveUnfinished keeps the unfinished work of a run that cause stopped, and says what became of it. The
// returned error is what the run ends with: cause, or errStopped or errLost when the ticket was paused or
// the run marked lost meanwhile, with no savedWork then. There is none either when the branch moved and
// the work went to a branch of its own (r.kept): failKept reports it.
func (r *stateRun) saveUnfinished(ctx context.Context, cause error) (*savedWork, error) {
	s, w := r.s, r.work
	if !s.Deadline.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.Deadline.Add(saveLimit).Sub(s.now()))
		defer cancel()
	}
	log := []any{"issue", r.is.Number, "agent", r.agent.Name, "branch", w.branch, "cause", string(r.causeOf(cause))}
	saved, err := r.save(ctx, cause)
	switch {
	case errors.Is(err, errStopped), errors.Is(err, errLost):
		return nil, err
	case err != nil:
		s.Log.Error("unfinished work could not be kept", append(log, "error", err)...)
		return &savedWork{lost: "Its work was not kept: " + neutralise(oneLine(err.Error())) + "."}, cause
	case r.kept != nil:
		s.Log.Warn("unfinished work kept on a branch of its own", append(log, "kept", r.kept.kept, "pull", int64(0))...)
		return nil, cause
	case saved.lost != "":
		s.Log.Warn("no unfinished work kept", append(log, "reason", saved.lost)...)
		return saved, cause
	}
	s.Log.Warn("unfinished work kept", append(log, "pull", saved.pull.Number, "sha", saved.sha)...)
	return saved, cause
}

// save does the steps of TD-7, in order. An error means that nothing was pushed: what fails after the
// push is a note of the result.
func (r *stateRun) save(ctx context.Context, cause error) (*savedWork, error) {
	w, work := r.work, r.s.States.Work
	var refused *workflowsError
	if w.committed && !errors.As(cause, &refused) { // stopped in push, whose keep failed too
		return nil, cause
	}
	if err := r.checkStopped(ctx); err != nil {
		return nil, err
	}
	if refused != nil {
		return r.saveWithoutMerges(ctx, cause, refused)
	}
	if err := r.undoBase(ctx, "the run was stopped while the agent resolved it", ""); err != nil {
		return nil, err
	}
	unresolved := w.unresolved(work) // before changes puts a CI file back
	changed, err := r.changes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list what the run changed: %w", err)
	}
	switch {
	case len(unresolved) > 0:
		for _, p := range unresolved {
			delete(r.ci, p) // a half-merged CI file is no change to hand over
		}
		return &savedWork{lost: fmt.Sprintf("Its work was not kept and nothing was pushed: the merge of `%s` into `%s` is not resolved in %s.", w.mergedFrom, w.branch, quoteAll(unresolved))}, nil
	case w.merged(): // the run had a change before it, now perhaps all in the base or in that merge (EC-16 of #843)
	case len(changed) == 0 && len(r.ci) > 0:
		return &savedWork{lost: "It changed only CI files, which agents may not push, so nothing was pushed."}, nil
	case len(changed) == 0:
		return &savedWork{lost: "It had changed no file, so there was no work to keep and nothing was pushed."}, nil
	}
	return r.pushUnfinished(ctx, cause, &savedWork{stop: stopSentence(r.s, cause), checks: r.finalChecks(ctx, cause)})
}

// pushUnfinished commits the working tree and pushes it as the run's unfinished work, whose stop sentence,
// checks and notes saved holds.
func (r *stateRun) pushUnfinished(ctx context.Context, cause error, saved *savedWork) (*savedWork, error) {
	s, w, work := r.s, r.work, r.s.States.Work
	subject, summary := r.unfinishedText()
	message := fmt.Sprintf("%s\n\nUnfinished work of the %s agent. %s", subject, r.agent.Name, commitStop(saved.stop, cause))
	if summary != "" {
		message += "\n\n" + summary
	}
	short, err := r.commit(ctx, message+fmt.Sprintf("\n\nRefs #%d", r.is.Number))
	if err != nil {
		return nil, fmt.Errorf("commit it: %w", err)
	}
	if err := r.checkStopped(ctx); err != nil { // the checks and the commit take a while
		return nil, err
	}
	if err := work.Push(ctx, w.branch); err != nil {
		if refused := r.workflowsRefusal(ctx, err, short); refused != nil {
			return r.saveWithoutMerges(ctx, cause, refused)
		}
		if !gitops.Rejected(err) {
			return nil, fmt.Errorf("push it to %s: %w", w.branch, err)
		}
		if err := r.keep(ctx, w.branch, short, nil, err); r.kept == nil {
			var refused *workflowsError
			if errors.As(err, &refused) {
				return r.saveWithoutMerges(ctx, cause, refused)
			}
			return nil, err
		}
		return nil, nil // no merge and no agent call (EC-6): failKept names the branch
	}
	saved.sha = short
	if head, err := work.HeadCommit(ctx); err != nil {
		s.Log.Warn("cannot read the pushed head: the record of the unfinished work has its short hash", "issue", r.is.Number, "branch", w.branch, "error", err)
	} else {
		saved.sha = head
	}
	if r.agent.CanOpenPR {
		r.draftUnfinished(ctx, saved, subject, summary)
	} else {
		// An implementer stopped earlier may have left its draft on the branch: the newest record wins, so
		// this one must still name it for the delivery that settles it.
		saved.earlier = r.unfinished
	}
	return saved, nil
}

// finalChecks are the results of the project's checks on the tree to push (TD-6): those of the last check
// step when no agent call ran since, else of one more run of every check, past a failing one, until the
// job deadline. After a stall no check runs and every one is not completed, whatever an earlier step gave:
// its results are those of an older tree (TD-6 of #808). A reproducer's work gets none.
func (r *stateRun) finalChecks(ctx context.Context, cause error) []nextactions.CheckResult {
	if !r.agent.CanOpenPR {
		return []nextactions.CheckResult{}
	}
	var quiet *agent.StalledError
	if errors.As(cause, &quiet) {
		return r.s.checksNotCompleted()
	}
	if calls := len(r.resumeGate().calls); calls > r.work.calls {
		// Its error is only the deadline's, which leaves the checks from there on not completed.
		results, _, _, _ := r.s.checkStep(ctx, r.resumeGate(), true)
		r.work.checked(results, calls)
	}
	if r.work.checks == nil {
		return []nextactions.CheckResult{}
	}
	return r.work.checks
}

// unfinishedText is the subject of the commit, also the title of a new pull request, and the summary:
// the agent's when it gave a report before it was stopped, else the ticket's title and no summary (A-9).
func (r *stateRun) unfinishedText() (subject, summary string) {
	if subject, summary, ok := reportParts(r.work.report); ok {
		return subject, strings.TrimSpace(testLine.ReplaceAllString(summary, ""))
	}
	return fmt.Sprintf("%s (#%d)", oneLine(r.is.Title), r.is.Number), ""
}

// draftUnfinished puts the pushed work in a draft pull request with the statement at the top: the open
// one of the branch, turned into a draft, else a new one. The CI changes are handed over there, as a
// delivery does. The work is on the branch by now, so a failure is a note of saved (EC-8).
func (r *stateRun) draftUnfinished(ctx context.Context, saved *savedWork, subject, summary string) {
	s, w, number := r.s, r.work, r.is.Number
	failed := func(msg, note string, err error) {
		s.Log.Error(msg, "issue", number, "agent", r.agent.Name, "branch", w.branch, "pull", saved.pull.Number, "error", err)
		saved.notes = append(saved.notes, fmt.Sprintf("%s: %s.", note, neutralise(oneLine(err.Error()))))
	}
	statement := nextactions.BuildUnfinished(nextactions.Unfinished{Agent: r.agent.Name, Stop: saved.stop, Checks: saved.checks})
	handoff := ""
	if len(r.ci) > 0 {
		handoff = ciSection(r.ci, ciNotInDiff, fmt.Sprintf("on the branch `%s`, before you merge", w.branch)) + "\n"
	}

	pr, err := s.T.FindPullRequest(ctx, w.branch)
	if errors.Is(err, forge.ErrNotFound) {
		if summary != "" {
			summary += "\n\n"
		}
		body, err := nextactions.ApplyUnfinished(s.withNext(ctx, number, fmt.Sprintf("Closes #%d\n\n%s%s---\nOpened by the `%s` agent ([run](%s)) with unfinished work.",
			number, summary, handoff, r.agent.Name, s.RunURL)), statement)
		var note string
		if err == nil {
			pr, note, err = s.createPull(ctx, number, forge.PullRequest{Head: w.branch, Base: w.base, Title: subject, Body: body, Draft: true})
		}
		if err != nil {
			failed("cannot open the pull request of the unfinished work", "The pull request could not be opened", err)
			return
		}
		saved.pull, saved.opened, saved.draft, saved.ciHandedOver = pr, true, note == "", handoff != ""
		if note != "" {
			saved.notes = append(saved.notes, note)
		}
		if handoff != "" {
			saved.notes = append(saved.notes, ciNote(r.ci, "the description of "+pr.URL))
		}
		return
	}
	if err != nil {
		failed("cannot read the pull request of the unfinished work", fmt.Sprintf("The pull request of `%s` could not be read, so an open one does not say that its work is unfinished", w.branch), err)
		// The newest record wins, so this one must not lose what the earlier one says. Its number is
		// compared again before it is used (unfinishedRecord.opened).
		saved.earlier = r.unfinished
		return
	}

	saved.pull, saved.draft = pr, pr.Draft
	if before, ok := s.latestUnfinished(r.comments, number); ok && before.State == unfinishedKept && before.Pull == pr.Number {
		saved.opened = before.Opened
	}
	if !pr.Draft {
		if err := s.T.MarkPullRequestDraft(ctx, pr.Number); err != nil {
			s.Log.Warn("cannot make the pull request a draft while it holds unfinished work", "issue", number, "pull", pr.Number, "error", err)
			saved.notes = append(saved.notes, draftNote(pr, err, draftForUnfinished))
		} else {
			saved.draft = true
		}
	}
	if _, err := s.writeChecked(ctx, pr.Number, 0, func(cur string) (string, error) {
		return nextactions.ApplyUnfinished(cur, statement)
	}); err != nil {
		failed("cannot write the statement of the unfinished work", "The description of "+pr.URL+" could not be changed to say that its work is unfinished", err)
	}
	if handoff == "" {
		return
	}
	posted, err := s.T.Comment(ctx, pr.Number, handoff+fmt.Sprintf("\n[Run log](%s)", s.RunURL))
	if err != nil {
		failed("cannot hand the CI changes over", "The CI changes could not be handed over on "+pr.URL, err)
		return
	}
	saved.ciHandedOver = true
	s.markReplaced(ctx, number, pr, posted)
	saved.notes = append(saved.notes, ciNote(r.ci, "a comment on "+pr.URL))
	if hold := s.holdPull(ctx, number, pr); hold != "" {
		saved.notes = append(saved.notes, hold)
	}
}

// stopSentence says what stopped the run, for the statement and the record: the engine's own words, with
// the time a call the job's time ended had (TD-5).
func stopSentence(s *Service, err error) string {
	var (
		jd      *jobDeadlineError
		tout    *agent.TimeoutError
		quiet   *agent.StalledError
		refused *refusedCallError
		checks  *checksError
		push    *workflowsError
	)
	switch {
	case errors.As(err, &checks) && checks.finding != nil:
		return upperFirst(checks.stop) + ". " + checks.finding.sentence()
	case errors.As(err, &push):
		return push.sentence()
	case errors.As(err, &jd):
		return strings.TrimSpace(fmt.Sprintf("The job's time ran out (job timeout %s). %s", s.JobTimeout, jobStopDetail(err)))
	case errors.As(err, &refused):
		return fmt.Sprintf("The agent stopped at its turn limit, and its session was not resumed: %s.", refused.why())
	case errors.As(err, &tout):
		return fmt.Sprintf("The agent's call reached its own timeout of %s.", tout.Timeout)
	case errors.As(err, &quiet):
		return fmt.Sprintf("The agent's call stalled: %s.", quiet.Detail())
	}
	return oneLine(err.Error()) + "."
}

// commitStop is stop, the sentence on what stopped the run, for the commit message. A stall's leaves out
// the last tool call: a closing keyword in a command would count once the branch is merged. What a merge of
// the base step did is left out too: the commit speaks of the change (TD-8 of #843).
func commitStop(stop string, cause error) string {
	var (
		quiet  *agent.StalledError
		checks *checksError
		push   *workflowsError
	)
	switch {
	case errors.As(cause, &quiet):
		return fmt.Sprintf("The agent's call stalled: its CLI sent no event for %s.", quiet.Silence.Round(time.Second))
	case errors.As(cause, &checks):
		return "A project check still fails."
	case errors.As(cause, &push):
		return "The push of the finished run was refused."
	}
	return stop
}

// upperFirst is s with its first letter in upper case.
func upperFirst(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

// failUnfinished reports a run that its time stopped, with what became of its unfinished work, and the
// record of the work when it is on the ticket's branch. The ticket gets ai/failed, unless the next job
// continues the run (continuation): the report is then posted before ai/working goes, so that this job finds
// the agent due.
func (r *stateRun) failUnfinished(ctx context.Context, err error, saved *savedWork) error {
	s, number, name := r.s, r.is.Number, r.agent.Name
	again, note := r.continuation(ctx, err, saved)
	if !again {
		s.setAgentLabel(ctx, number, labelFailed)
	}
	var (
		b  strings.Builder
		jd *jobDeadlineError
	)
	if errors.As(err, &jd) {
		s.logJobStop("state run stopped: the job's time ran out", number, name)
		b.WriteString(s.jobStopLead(name))
		if detail := jobStopDetail(err); detail != "" {
			b.WriteString("\n\n" + detail)
		}
	} else {
		s.Log.Error("state run failed", "issue", number, "agent", name, "error", err)
		fmt.Fprintf(&b, "**ai-harness**: the `%s` agent stopped: %s", name, oneLine(err.Error()))
	}
	next := "to run it again"
	if saved.lost != "" {
		b.WriteString("\n\n" + saved.lost)
	} else {
		next = "to continue from it"
		b.WriteString("\n\n" + r.savedLine(saved))
	}
	for _, n := range saved.notes {
		b.WriteString("\n\n> ⚠️ " + n)
	}
	b.WriteString(r.baseReport(false))
	if note != "" {
		b.WriteString("\n\n" + note)
	}
	if again {
		fmt.Fprintf(&b, "\n\n🔁 The engine continues this run once by itself, from that work, in a new job: no command is needed. [Run log](%s).", s.RunURL)
	} else {
		fmt.Fprintf(&b, "\n\n[Run log](%s). Comment `/ai retry` %s.", s.RunURL, next)
	}
	if ci := r.ciStopped(); ci != "" && !saved.ciHandedOver {
		b.WriteString("\n\n" + ci)
	}
	b.WriteString("\n\n" + r.failedClosing(err) + "\n\n" + r.tag)
	if saved.lost == "" {
		pull, opened := saved.pull.Number, saved.opened
		if saved.earlier != nil {
			pull, opened = saved.earlier.Pull, saved.earlier.Opened
		}
		line, err := unfinishedRecord{V: unfinishedVersion, State: unfinishedKept, Ticket: number, Agent: name, Branch: r.work.branch,
			Pull: pull, Opened: opened, SHA: saved.sha, Cause: string(r.causeOf(err)), Stop: saved.stop, Checks: saved.checks}.line()
		if err != nil {
			return err
		}
		b.WriteString("\n" + line)
	}
	if jd != nil && len(r.resumeGate().calls) == 0 {
		b.WriteString("\n" + noCallMark)
	}
	if !again {
		return s.finishRun(ctx, number, r.claim.ID, b.String())
	}
	b.WriteString("\n" + continueMark)
	if err := s.finishRun(ctx, number, r.claim.ID, b.String()); err != nil {
		return err // ai/working stays: the sweep finds the run lost, and starts it again
	}
	r.handToNextJob(ctx)
	return nil
}

// savedLine names the branch, and the pull request if any, that hold the unfinished work.
func (r *stateRun) savedLine(saved *savedWork) string {
	line := fmt.Sprintf("🚧 Its unfinished work is on the branch `%s`", r.work.branch)
	switch {
	case saved.pull.Number == 0 && !r.agent.CanOpenPR:
		return line + ". No pull request was opened."
	case saved.pull.Number == 0:
		return line + "."
	case saved.draft:
		return line + ", in the draft pull request " + saved.pull.URL + "."
	}
	return line + ", in the pull request " + saved.pull.URL + "."
}
