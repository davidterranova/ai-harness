package dispatch

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// Workspace is the engine's checkout; gitops.Repo implements it.
type Workspace interface {
	PrepareBranch(ctx context.Context, branch, base string) (bool, error)
	MergeBase(ctx context.Context, branch, base string) (gitops.MergeResult, error)
	MergeBaseAs(ctx context.Context, branch, base, message string) (gitops.MergeResult, error)
	MergeRemote(ctx context.Context, branch string) (gitops.MergeResult, error)
	// ContinueMerge continues the merge of the base in progress from a kept partial merge; why says why it
	// cannot be used.
	ContinueMerge(ctx context.Context, base string, kept gitops.KeptMerge, fresh gitops.MergeResult) (m gitops.MergeResult, why string, err error)
	// WorkTree is a hash of what Commit would record, CI files left out.
	WorkTree(ctx context.Context) (string, error)
	WithMarkers(paths []string) []string
	Changed(ctx context.Context) ([]string, error)
	// Edited lists the paths edited after a merge in progress: unstaged and untracked ones.
	Edited(ctx context.Context) ([]string, error)
	Restore(ctx context.Context, paths []string) error
	Patch(ctx context.Context, paths []string) (string, error)
	Discard(ctx context.Context) error
	Commit(ctx context.Context, message string) (string, error)
	Push(ctx context.Context, branch string) error
	// ApplyCI is for `/ai apply-ci` alone (D13): an agent run never calls it.
	ApplyCI(ctx context.Context, patch, message string, want []gitops.PathBlob, include []string) (string, error)
	Diffstat(ctx context.Context) (string, error)
	// HeadCommit is the full hash of the checked-out HEAD: the commit a review looked at.
	HeadCommit(ctx context.Context) (string, error)
	// Ancestry tells whether a commit is an ancestor of HEAD, fetching the history a shallow checkout
	// lacks first.
	Ancestry(ctx context.Context, branch, base, commit string) (gitops.Ancestry, error)
	// EarlierCommits lists the commits of the branch below the commit, nearest first and by first parent,
	// that the base does not hold, fetching the history a shallow checkout lacks first.
	EarlierCommits(ctx context.Context, branch, base, commit string) ([]string, error)
	// FileAtHead reads a file of the checked-out HEAD, read-only: the reviewer's CI-handoff section
	// tells by it whether the branch holds a handoff's change.
	FileAtHead(ctx context.Context, path string) (gitops.HeadFile, error)

	// The base step (basemerge.go). gitops says what each leaves after an error.

	// FetchBase fetches the base without moving origin/<base>, and tells whether HEAD holds its tip.
	FetchBase(ctx context.Context, branch, base string) (tip string, held bool, err error)
	// Point records the checkout, and ReturnTo puts it back to a recorded state.
	Point(ctx context.Context, base string) (gitops.Point, error)
	ReturnTo(ctx context.Context, p gitops.Point) error
	// BringBase merges the tip under the uncommitted change, or leaves a conflicting merge in progress,
	// which SettleMerge completes onto head, the branch's commit from before it.
	BringBase(ctx context.Context, before gitops.Point, tip string) (gitops.MergeResult, error)
	SettleMerge(ctx context.Context, base, head string) error
	// WithoutMerges puts the checkout on the change of a commit without these merges.
	WithoutMerges(ctx context.Context, merges []gitops.BaseMerge, change string) (left []string, err error)
	// ChangedBetween lists the paths that differ between two commits.
	ChangedBetween(ctx context.Context, from, to string) ([]string, error)
	// CommitAlways is Commit that makes a commit even of no change.
	CommitAlways(ctx context.Context, message string) (string, error)
}

var _ Workspace = gitops.Repo{}

// CheckRunner runs one project check in the checkout and returns its output.
type CheckRunner func(ctx context.Context, dir, command string) (string, error)

// StateRunner runs the agents that workflow states start (on_enter). It is set only in onboarded
// repositories, which have a project config.
type StateRunner struct {
	Catalog workflow.Catalog
	Project project.Config
	Work    Workspace
	Checks  CheckRunner
}

const (
	labelNeedsInput = "ai/needs-input"
	labelPaused     = "ai/paused"
	// MaxAttempts bounds how often an agent may try to make the checks pass in one round.
	MaxAttempts = 2
)

var (
	runMarker      = regexp.MustCompile(`<!-- ai-harness:run agent=([a-z][a-z0-9-]*) entry=(\d+) round=(\d+) -->`)
	questionMarker = "<!-- ai-harness:question -->"
	// noPRMarker is on the bot's notice that a ticket entered review with no pull request.
	noPRMarker = "<!-- ai-harness:no-pr entry=%d -->"
	// retryMarker is on the bot's acknowledgement of `/ai retry`, on the ticket: the state's agent
	// is due again once after it.
	retryMarker    = "<!-- ai-harness:retry -->"
	commitLine     = regexp.MustCompile(`(?m)^COMMIT:\s*(.+)$`)
	needsInputLine = regexp.MustCompile(`(?ms)^NEEDS_INPUT:\s*(.+)$`)
)

// agentQuestion is what an agent's reply asks the maintainer.
type agentQuestion struct {
	// Text is what follows the NEEDS_INPUT: line, to the end of the reply.
	Text string
	// Context is what the reply says before that line: what the agent found, and often answers or
	// options the question refers to ("confirm my answers to 2 and 3").
	Context string
}

// needsInput returns the question an agent's reply asks, if it asks one.
func needsInput(reply string) (agentQuestion, bool) {
	m := needsInputLine.FindStringSubmatchIndex(reply)
	if m == nil {
		return agentQuestion{}, false
	}
	return agentQuestion{
		Text:    strings.TrimSpace(reply[m[2]:m[3]]),
		Context: strings.TrimSpace(reply[:m[0]]),
	}, true
}

func runTag(agentName string, entry int64, round int) string {
	return fmt.Sprintf("%sagent=%s entry=%d round=%d -->", nextactions.RunTagPrefix, agentName, entry, round)
}

// notStartedTag is on the note of a run that did not start in its job and that no other job will start
// (LabelJobs is off). It is no run tag: the run is not claimed, and stays due.
func notStartedTag(agentName string, entry int64, round int) string {
	return fmt.Sprintf("<!-- ai-harness:not-started agent=%s entry=%d round=%d -->", agentName, entry, round)
}

// leftForRetry tells whether the bot's note that holds tag (notStartedTag) still asks for `/ai retry`: none
// was acknowledged since.
func leftForRetry(comments []forge.Comment, bot, tag string) bool {
	var noted, retried int64
	for _, c := range comments {
		if c.Author != bot {
			continue
		}
		if strings.Contains(c.Body, tag) {
			noted = max(noted, c.ID)
		}
		if strings.Contains(c.Body, retryMarker) {
			retried = max(retried, c.ID)
		}
	}
	return noted > retried
}

type runRecord struct {
	comment  forge.Comment
	entry    int64
	round    int
	question bool
}

// runRecords returns the runs of an agent in a stay (a negative entry: in every stay), oldest first. A
// run the queue pass reported as never started is none (TD-5 of #711).
func runRecords(comments []forge.Comment, bot, agentName string, entry int64) []runRecord {
	return slices.DeleteFunc(claimRecords(comments, bot, agentName, entry), func(r runRecord) bool { return unstarted(r.comment) })
}

// claimRecords is runRecords with the runs that never started: what tells which round is taken, and
// which one is due next.
func claimRecords(comments []forge.Comment, bot, agentName string, entry int64) []runRecord {
	var out []runRecord
	for _, c := range comments {
		if c.Author != bot {
			continue
		}
		m := runMarker.FindStringSubmatch(c.Body)
		if m == nil || m[1] != agentName {
			continue
		}
		e, _ := strconv.ParseInt(m[2], 10, 64)
		r, _ := strconv.Atoi(m[3])
		if entry >= 0 && e != entry { // a negative entry counts every entry
			continue
		}
		out = append(out, runRecord{comment: c, entry: e, round: r, question: strings.Contains(c.Body, questionMarker)})
	}
	return out
}

// entryID identifies the ticket's current stay in a state: the timeline id of the latest time its
// status label was added. A ticket that comes back to the state later gets a new entry, and a new run.
// An add counts only when the label was removed since its previous add: two jobs that add the same
// label (the board sync and the dispatch placing a new issue, #438) make one stay, and one run.
func entryID(events []forge.LabelEvent, label string) int64 {
	mine := make([]forge.LabelEvent, 0, len(events))
	for _, e := range events {
		if e.Label == label {
			mine = append(mine, e)
		}
	}
	slices.SortFunc(mine, func(a, b forge.LabelEvent) int { return cmp.Compare(a.ID, b.ID) })
	var id int64
	present := false
	for _, e := range mine {
		switch {
		case !e.Added:
			present = false
		case !present:
			id, present = e.ID, true
		}
	}
	return id
}

// stay is a time the ticket spent in a state: its status label, and the timeline id of the event that
// started it.
type stay struct {
	label string
	since int64
}

// staysOf is the ticket's history of states, oldest first (TD-1 of #838): the status labels that the bot, or
// nobody in particular, added. A person's status change does not count, as board sync reverts it. Equal
// labels in a row are one stay, so such a revert starts no new one.
func staysOf(events []forge.LabelEvent, bot string) []stay {
	var adds []forge.LabelEvent
	for _, e := range events {
		if e.Added && strings.HasPrefix(e.Label, workflow.StatusPrefix) && (e.Actor == "" || strings.EqualFold(e.Actor, bot)) {
			adds = append(adds, e)
		}
	}
	slices.SortFunc(adds, func(a, b forge.LabelEvent) int { return cmp.Compare(a.ID, b.ID) })
	var out []stay
	for _, e := range adds {
		if len(out) == 0 || out[len(out)-1].label != e.Label {
			out = append(out, stay{label: e.Label, since: e.ID})
		}
	}
	return out
}

// due decides whether the state's agent should run now: never yet for this entry (round 1), a
// retry was asked since the last run, the last run was lost or is to be continued (continuation.go), the
// last run was deferred and the usage limit has reset since, or the last run asked a question and an
// allowed human has answered since (the next round).
func (s *Service) due(ctx context.Context, comments []forge.Comment, agentName string, entry int64) (round int, answer *forge.Comment, err error) {
	runs := claimRecords(comments, s.Bot, agentName, entry)
	if len(runs) == 0 {
		return 1, nil, nil
	}
	last := runs[len(runs)-1]
	for _, c := range comments {
		if c.ID > last.comment.ID && c.Author == s.Bot && strings.Contains(c.Body, retryMarker) {
			return last.round + 1, nil, nil
		}
	}
	if lostMarker.MatchString(last.comment.Body) {
		// The sweep found the last run's job ended without a report (a lost runner): it runs again, once.
		return last.round + 1, nil, nil
	}
	if toContinue(last.comment.Body) {
		// The job deadline stopped the last run and its work is on the branch: it is continued, once (#841).
		return last.round + 1, nil, nil
	}
	if d, ok := parseDeferral(last.comment); ok && d.kind == deferralState && !d.until.After(s.now()) {
		// The last run was deferred and the usage limit has reset since: it runs again, once.
		return last.round + 1, nil, nil
	}
	if !last.question {
		return 0, nil, nil
	}
	answer, err = s.answerAfter(ctx, comments, last.comment.ID)
	if err != nil || answer == nil {
		return 0, nil, err
	}
	return last.round + 1, answer, nil
}

// answerAfter is the answer to the question asked in comment id: the first plain comment after it by
// someone who may command agents, nil when there is none yet.
func (s *Service) answerAfter(ctx context.Context, comments []forge.Comment, id int64) (*forge.Comment, error) {
	for _, c := range comments {
		if c.ID <= id || c.Author == s.Bot {
			continue
		}
		if _, _, isCmd := ParseCommand(c.Body); isCmd {
			continue
		}
		ok, err := s.mayCommand(ctx, c.Author)
		if err != nil {
			return nil, err
		}
		if ok {
			return &c, nil
		}
	}
	return nil, nil
}

// RunState runs the agent the issue's current state starts, if it is due. It returns whether an
// agent ran.
func (s *Service) RunState(ctx context.Context, number int64) (bool, error) {
	return s.runState(ctx, number, false)
}

// runState is RunState. With timed set, a due agent starts only while the job has its timeout left
// (startsInJob); otherwise the ticket is told so, and the run stays due.
func (s *Service) runState(ctx context.Context, number int64, timed bool) (bool, error) {
	s.enter(stepState)
	ctx, closeTexts := s.openTexts(ctx) // the full texts of every agent call of the run (#466)
	defer closeTexts()
	if s.States == nil || s.Paused {
		return false, nil
	}
	if s.handedOver[number] {
		return false, nil // a run of this job is continued in the next one, never in this one (#841)
	}
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return false, fmt.Errorf("get issue #%d: %w", number, err)
	}
	released := s.released[number]
	delete(s.released, number)
	if !is.Open || is.HasLabel(labelPaused) || is.HasLabel(labelIgnore) {
		return false, nil // dueRuns starts nothing on them either
	}
	held := s.heldByOther(is)
	if p, ok := s.placement(is); held && ok && p.entry.OnEnter != nil {
		s.logHeld(number, "agent", p.entry.OnEnter.Agent)
		return false, nil
	}
	is, placed, err := s.placeNew(ctx, is)
	if err != nil {
		return false, err
	}
	w, state, ok := s.currentState(is)
	if !ok || state.OnEnter == nil {
		return false, nil
	}
	events, err := s.T.LabelEvents(ctx, number)
	if err != nil {
		return false, fmt.Errorf("label events of #%d: %w", number, err)
	}
	comments, err := s.T.ListComments(ctx, number)
	if err != nil {
		return false, fmt.Errorf("list comments of #%d: %w", number, err)
	}
	// The decision that starts the agent reads an unknown merge state again (conflictAsked).
	d, err := s.stateDue(context.WithValue(ctx, mergeRetries{}, 3), is, w, state, events, comments)
	if err != nil {
		return false, err
	}
	hook, entry, round, answer := state.OnEnter, d.entry, d.round, d.answer
	switch {
	case held && d.any():
		s.logHeld(number, "agent", hook.Agent) // no claim and no comment: the run stays due
		return false, nil
	case d.fix.due():
		return s.resumeFixRound(ctx, is, w, state, entry, d.fix)
	case d.notice != "":
		s.Log.Info("agent not started: the ticket is not ready for it", "issue", number, "agent", hook.Agent)
		if _, err := s.T.Comment(ctx, number, d.notice); err != nil {
			return false, fmt.Errorf("comment on #%d: %w", number, err)
		}
		return false, nil
	case round == 0:
		return false, nil
	}
	if d.moved != nil {
		if stays, err := s.conflictStays(ctx, number, *d.moved); err != nil || stays {
			return false, err
		}
	}
	answer = withOKNote(comments, s.Bot, answer)
	policy, err := s.ticketPolicy(ctx, number, comments)
	if err != nil {
		return false, err
	}
	a, sized, err := s.stateAgent(ctx, is, hook, policy)
	if err != nil {
		return false, err
	}
	o, ok, err := s.pendingOverride(ctx, is, comments, a.Name)
	if err != nil {
		return false, err
	}
	if ok {
		a, sized = o.apply(a), sized.after(o)
		s.Log.Info("model and effort set by a command", "issue", number, "agent", a.Name, "model", a.Model, "effort", a.Effort)
	}
	if sized.Chose {
		s.Log.Info("model chosen by the ticket's size", "issue", number, "agent", a.Name, "model", a.Model, "effort", a.Effort, "size", sized.Size, "designed", sized.Designed)
	}
	if placed {
		// TD-1: the agent of the placement starts in this job only with its timeout left (FR-19). The
		// placement is noted either way (FR-17).
		left, starts := s.startsInJob(a)
		if err := s.notePlacement(ctx, number, w, state, a, left, starts); err != nil {
			return false, err
		}
		if !starts {
			return false, nil
		}
	} else if timed || released {
		// A fix part's agent (#789), or one that this job's own run held back and that no other job will
		// start (FR-7 of #743).
		if left, ok := s.startsInJob(a); !ok {
			return false, s.sayNotStarted(ctx, number, a, left, notStartedTag(a.Name, entry, round))
		}
	}
	// Read before the claim: a failed lookup must not leave a claimed run behind.
	tb, err := s.ticketBudget(ctx, is, comments)
	if err != nil {
		return false, err
	}
	var spent float64
	if tb.USD > 0 {
		if spent, err = s.ticketSpend(ctx, number, comments); err != nil {
			return false, fmt.Errorf("spend of #%d: %w", number, err)
		}
	}
	claim, won, err := s.claimRun(ctx, number, a, entry, round)
	if err != nil || !won {
		return false, err
	}
	if stands, err := s.claimStands(ctx, number, claim.ID, "agent", a.Name); err != nil || !stands {
		return false, err
	}
	if s.callLimit(a, nil).over() {
		// Claimed first, so only one job reports on the ticket; refused before the agent starts.
		s.logNotStarted("state run not started: the job's time ran out", number, a, nil)
		s.setAgentLabel(ctx, number, labelFailed)
		body := fmt.Sprintf("⏱️ **The job ran out of time**: the `%s` agent did not start (job timeout %s). Comment `/ai retry` to start it.", a.Name, s.JobTimeout)
		return true, s.finishRun(ctx, number, claim.ID, body+"\n\n"+runTag(a.Name, entry, round))
	}
	if tb.USD > 0 && spent >= tb.USD {
		s.setAgentLabel(ctx, number, labelFailed)
		body := s.ticketBudgetReached(a.Name, "retry", "", spent, tb)
		return true, s.finishRun(ctx, number, claim.ID, body+"\n\n"+runTag(a.Name, entry, round))
	}
	if s.setAgentLabel(ctx, number, labelWorking) {
		s.hold(is, comments, claim.ID, true)
	}
	defer delete(s.holds, number) // a run that ends without touching the label (stopped, lost) holds it no more
	r := &stateRun{s: s, is: is, w: w, state: state, agent: a, claim: claim, tag: runTag(a.Name, entry, round), entry: entry, round: round, comments: comments, answer: answer,
		policy: policy, budget: tb.USD, spentBefore: spent, budgetSettled: true, sizing: sized,
		ciFix:        a.CanOpenPR && isCIFixEntry(comments, s.Bot, number, events, state.Label, entry),
		revisesForUX: a.CanDesign && s.revisesForUX(w, state, events, comments, a.Name),
		rebudget: budgetAgain(tb.USD, spent,
			func(ctx context.Context) (resolvedBudget, error) {
				fresh, err := s.T.GetIssue(ctx, number)
				if err != nil {
					return resolvedBudget{}, fmt.Errorf("get issue #%d: %w", number, err)
				}
				return s.ticketBudget(ctx, fresh, comments)
			},
			func(ctx context.Context) (float64, error) {
				sp, err := s.ticketSpend(ctx, number, comments)
				if err != nil {
					return 0, fmt.Errorf("spend of #%d: %w", number, err)
				}
				return sp, nil
			})}
	defer func() { s.logMemory(number, a.Name, r.gate) }()
	if err := r.execute(ctx); err != nil {
		var saved *savedWork
		if r.stoppedByTime(err) {
			saved, err = r.saveUnfinished(ctx, err) // before the checkout is discarded
		}
		_ = s.States.Work.Discard(ctx)
		if errors.Is(err, errLost) || r.markedLost(ctx) {
			// The sweep took this run for lost and handed the ticket to a re-run, or failed it: this
			// job's runner came back too late, and leaves the claim and the labels as they are (FR-16).
			s.logLost(number, a.Name)
			return true, nil
		}
		if r.kept != nil { // whatever stopped the run, its commit is on a branch of its own
			return true, r.failKept(ctx, err)
		}
		if errors.Is(err, errStopped) {
			// A person's `ai/paused` is reverted by board sync, so there is nothing to resume: run again.
			next := "Comment `/ai resume` to resume."
			if fresh, err := s.T.LabelEvents(ctx, number); err != nil {
				s.Log.Warn("cannot tell who paused the ticket", "issue", number, "error", err)
			} else if s.setByPerson(labelPaused, fresh) {
				next = "`ai/paused` was added by hand, and the harness removes it. Comment `/ai retry` to run the agent again."
			}
			body := fmt.Sprintf("⏹️ The `%s` agent was stopped (`ai/paused`): its work was discarded and nothing was pushed or posted. %s", a.Name, next)
			return true, r.finish(ctx, r.ending(body, "", r.closing(usage.OK)))
		}
		if saved != nil {
			return true, r.failUnfinished(ctx, err, saved)
		}
		var (
			jd    *jobDeadlineError
			guard *checkoutError
		)
		if errors.As(err, &jd) && !errors.As(err, &guard) { // the guard's message is never left out (#724, EC-3)
			s.logJobStop("state run stopped: the job's time ran out", number, a.Name)
			s.setAgentLabel(ctx, number, labelFailed)
			body := s.jobStopMessage(a.Name)
			if detail := jobStopDetail(err); detail != "" {
				body += "\n\n" + detail
			}
			return true, r.finish(ctx, r.ending(body+r.baseReport(false), r.ciStopped(), r.failedClosing(err)))
		}
		if lim, ok := agent.UsageLimit(err); ok {
			return true, r.deferRun(ctx, lim)
		}
		s.Log.Error("state run failed", "issue", number, "agent", a.Name, "error", err)
		s.setAgentLabel(ctx, number, labelFailed)
		next := fmt.Sprintf("[Run log](%s). Comment `/ai retry` to run it again.", s.RunURL)
		if agent.CannotStart(err) {
			next = cannotStartAdvice(err, "comment `/ai retry`") + fmt.Sprintf("\n\n[Run log](%s).", s.RunURL)
		}
		next += r.baseReport(false)
		if ci := r.ciStopped(); ci != "" {
			next += "\n\n" + ci
		}
		body := fmt.Sprintf("**ai-harness**: the `%s` agent stopped: %s", a.Name, oneLine(err.Error()))
		return true, r.finish(ctx, r.ending(body, next, r.failedClosing(err)))
	}
	return true, nil
}

// deferRun ends a state run that the usage limit stopped, or that the gate held: the ticket gets
// ai/deferred, and the claim becomes the deferral comment, with the run tag and the deferral marker,
// so the run is due again once the limit resets (due). A run that spent something, which a held run
// before its first attempt has not, records it with the reset time.
func (r *stateRun) deferRun(ctx context.Context, lim *agent.UsageLimitError) error {
	s, number := r.s, r.is.Number
	closing := ""
	if !lim.Gated || r.spent.Turns > 0 || r.spent.CostUSD > 0 {
		closing = r.deferredClosing(lim.ResetAt)
	}
	e := r.ending(s.deferralBody(r.agent.Name, lim), r.ciStopped(), closing)
	e.Tail += "\n" + deferralMarker(lim, deferralState, 0)
	s.supersedeCommand(ctx, number)
	s.deferTicket(ctx, number, lim)
	return r.finish(ctx, e)
}

// setByPerson reports whether the latest event that added the label was a person's: not the bot's,
// and not unattributed. Board sync reverts such a change, so no agent starts on it.
func (s *Service) setByPerson(label string, events []forge.LabelEvent) bool {
	var latest *forge.LabelEvent
	for i := range events {
		if e := events[i]; e.Added && e.Label == label && (latest == nil || e.ID > latest.ID) {
			latest = &events[i]
		}
	}
	return latest != nil && latest.Actor != "" && !strings.EqualFold(latest.Actor, s.Bot)
}

// agentNamed resolves an agent by name: as s.Agents holds it, with the repository's settings already
// applied (agent.Config.ForRepo), then the given prompt and model, which win when not empty.
func (s *Service) agentNamed(name, prompt, model string) (agent.Agent, error) {
	return s.Agents.WithOverrides(name, prompt, model)
}

func (s *Service) currentState(is forge.Issue) (workflow.Workflow, workflow.State, bool) {
	return stateOf(s.States.Catalog, is)
}

func (s *Service) claimRun(ctx context.Context, number int64, a agent.Agent, entry int64, round int) (forge.Comment, bool, error) {
	tag := runTag(a.Name, entry, round)
	mine, err := s.T.Comment(ctx, number, fmt.Sprintf("⏳ The `%s` agent is working on this ticket. This comment will be replaced by its report. [Run log](%s)\n\n%s\n\n%s", a.Name, s.RunURL, s.claimDetails(a, stateAfterCancel), tag))
	if err != nil {
		return forge.Comment{}, false, fmt.Errorf("claim run: %w", err)
	}
	comments, err := s.T.ListComments(ctx, number)
	if err != nil {
		return forge.Comment{}, false, err
	}
	for _, c := range comments {
		if c.Author == s.Bot && c.ID < mine.ID && strings.Contains(c.Body, tag) {
			return mine, false, s.T.DeleteComment(ctx, mine.ID)
		}
	}
	return mine, true, nil
}

type stateRun struct {
	s        *Service
	is       forge.Issue
	w        workflow.Workflow
	state    workflow.State
	agent    agent.Agent
	claim    forge.Comment
	tag      string
	entry    int64 // the ticket's current stay in the state (entryID)
	round    int   // the round of the run in this stay
	comments []forge.Comment
	answer   *forge.Comment
	policy   project.Policy // the question policy the agent was given (ticketPolicy)
	spent    agent.Result
	ci       ciChanges // the agent's reverted changes to CI files, handed to a human
	kept     *keptWork // the run's commit, pushed to a branch of its own when its branch moved
	// budget is the ticket's budget (0: none), and spentBefore what was spent on it before the run;
	// a later run of the same round starts only while the spend stays below the budget (FR-25).
	budget, spentBefore float64
	// budgetSettled is set when the budget check settled budget at the run's start (a state run, an
	// `/ai resolve-conflicts` run): only then do its usage records hold the budget (FR-1).
	budgetSettled bool
	// rebudget, when set, resolves the ticket's budget again, from a fresh read of its description, for
	// a turn-limit resume (resumeGate): an edited size counts from that check (FR-5, EC-9). It also
	// gives what was spent on the ticket before the run, read then when the start had no limit.
	rebudget func(ctx context.Context) (b resolvedBudget, spentBefore float64, err error)
	// gate decides on the turn-limit resume of the run's agent (resumeGate); cr is the round's
	// challenge once it starts, whose spend the gates count.
	gate *resumeGate
	cr   *challengeRound
	// sizing is the ticket's size, its design, and whether a cell chose the agent's model; its records
	// and footers carry it. Zero outside a state run (eval's replay, `/ai resolve-conflicts`).
	sizing sizing
	// ciFix is set for the automatic CI fix round (TD-7 of #557): its task names its one aim, and its
	// push is recorded by=ci-fix, so it counts in the row of automatic rounds (TD-6 of #658).
	ciFix bool
	// revisesForUX is set while the architect owes a revision to an interface that `/ai ux` had changed
	// (Service.revisesForUX): its task says so when the ticket holds a technical design.
	revisesForUX bool
	// work is the run's work on the ticket's branch, once an implementer or a reproducer has it checked
	// out; nil before that, and for every other agent. saveUnfinished keeps it when the run is stopped.
	work *runWork
	// unfinished is the ticket's record of unfinished work when it is kept for the run's branch: a delivery
	// settles it. nil otherwise. continues is set when the run goes on from that work (#725).
	unfinished *unfinishedRecord
	continues  bool
	// cause is why the run failed, once it is settled (stateRun.causeOf).
	cause usage.Cause
}

func (r *stateRun) execute(ctx context.Context) error {
	switch {
	case r.agent.CanReview:
		return r.review(ctx)
	case r.agent.CanReproduce:
		return r.reproduce(ctx)
	case r.agent.CanRefine:
		return r.refine(ctx)
	case r.agent.CanDesign:
		return r.design(ctx)
	case r.agent.CanUX:
		return r.designUX(ctx)
	case !r.agent.CanOpenPR:
		return fmt.Errorf("agent %s has no kind of work a state can start (can.open_pr, review, reproduce, refine, design or ux)", r.agent.Name)
	}
	s := r.s
	base, err := s.workBase(ctx, r.is, r.w)
	if err != nil {
		return err
	}
	branch, err := s.workBranch(ctx, r.is, r.w)
	if err != nil {
		return err
	}
	late, err := r.bringBlockersIn(ctx, branch, base)
	if err != nil {
		return err
	}
	resumed, err := s.States.Work.PrepareBranch(ctx, branch, base)
	if err != nil {
		return err
	}
	ctx = WithBase(ctx, base)
	r.readUnfinished(branch, resumed)

	merge, err := r.bringUpToDate(ctx, branch, base, resumed)
	if err != nil {
		return err
	}
	mergedFrom := base
	if !resumed && (late.found() || strings.Contains(r.is.Body, mergeTrunkMarker)) {
		// The trunk conflicted with the parent branch, now (#737) or when this fix part was opened, so
		// the part's first round merges it (FR-7).
		if mergedFrom, err = s.T.DefaultBranch(ctx); err != nil {
			return fmt.Errorf("default branch: %w", err)
		}
		if merge, err = s.States.Work.MergeBase(ctx, branch, mergedFrom); err != nil {
			return fmt.Errorf("merge %s into %s: %w", mergedFrom, branch, err)
		}
		if late.found() && len(merge.Conflicts) > 0 {
			if err := r.tellTrunkConflict(ctx, late, base, merge.Conflicts); err != nil {
				return err
			}
		}
	}
	r.work = &runWork{branch: branch, base: base, mergedFrom: mergedFrom, merge: merge, steps: baseSteps{on: true}}
	in, err := r.gatherWork(ctx, branch, resumed, true, mergedFrom, merge)
	if err != nil {
		return err
	}
	pr, hasPR := in.pr, in.hasPR
	out, err := r.resolveAndCheck(ctx, in.task, merge, true)
	switch {
	case err != nil:
		return err
	case out.question != nil:
		return r.ask(ctx, *out.question)
	case out.noChange:
		if len(r.ci) > 0 {
			// A later round's branch has its pull request: the CI changes are handed over there (#540).
			open, err := s.T.FindPullRequest(ctx, branch)
			if errors.Is(err, forge.ErrNotFound) {
				return r.waitForPerson(ctx, out.text)
			}
			if err != nil {
				return fmt.Errorf("pull request of %s: %w", branch, err)
			}
			description := ""
			if hasPR && pr.Number == open.Number { // the agent was shown this description
				description = out.description
			}
			return r.handOver(ctx, branch, open, out.text, description)
		}
		if out.description != "" && hasPR { // a first round's report is the description already
			return r.describe(ctx, pr, out.text, out.description)
		}
		return &reportError{"the agent finished without changing any file and without asking a question"}
	}
	description := ""
	if hasPR {
		description = out.description
	}
	if len(out.gap) > 0 {
		s.Log.Warn("report posted with a coverage gap", "issue", r.is.Number, "agent", r.agent.Name, "missing", strings.Join(out.gap, ","))
	}
	if fix, check := out.fix(); fix != "" {
		return r.deliver(ctx, branch, base, out.first, fix, check, description, out.gap)
	}
	return r.deliver(ctx, branch, base, out.text, "", "", description, out.gap)
}

// workInputs is what an implementation round's task is built from: the task, and the ticket's pull
// request when it has one (a later round).
type workInputs struct {
	task  task
	pr    forge.PullRequest
	hasPR bool
}

// gatherWork builds the task of an implementation round on branch, as the real run and a replay
// (ReplayRequest) both do: the ticket and its discussion with the answer to the last question, the
// technical design, the review to address, the description of the pull request and the CI failure of
// its pushed head when the ticket has one and lookupPR is set, the CI failure of the parent pull request
// for a fix part without one, and the merge of mergedFrom. A replay of a first run sets no lookupPR: the
// pull request it opened is merged by now, and would otherwise read as a later round's.
func (r *stateRun) gatherWork(ctx context.Context, branch string, resumed, lookupPR bool, mergedFrom string, merge gitops.MergeResult) (workInputs, error) {
	s := r.s
	in := workInputs{task: WorkTask(s.Repo, r.is, r.comments, branch, resumed, r.answer).and(s.technicalDesign(ctx, r.is.Body)...)}
	if lookupPR {
		pr, err := s.pullForIssue(ctx, r.is.Number)
		if err != nil && !errors.Is(err, forge.ErrNotFound) {
			return workInputs{}, err
		}
		in.pr, in.hasPR = pr, err == nil
	}
	if in.hasPR { // a later round: the review to address, and the description the agent may rewrite
		feedback, err := s.reviewFeedback(ctx, in.pr)
		if err != nil {
			return workInputs{}, err
		}
		description := descriptionTask(in.pr)
		if r.continues && r.unfinished.opened(in.pr) {
			description = unfinishedTask(in.pr, *r.unfinished)
		}
		in.task = in.task.and(feedback, description).and(s.prCIFailureTask(ctx, r.is.Number, in.pr)...)
		if r.ciFix {
			in.task = in.task.and(fixed(ciFixAimPart, "", "\n## Why this round\n\n"+ciFixAim+"\n"))
		}
	} else {
		in.task = in.task.and(s.fixPartCIFailureTask(ctx, r.is)...)
	}
	in.task = in.task.and(fixed(mergePart, "", mergeTask(mergedFrom, merge)))
	return in, nil
}

// attemptOutcome is how the agent's attempts at a task ended, when no error ended them.
type attemptOutcome struct {
	// question is the agent's question (NEEDS_INPUT:); nothing else is set with it.
	question *agentQuestion
	// noChange is set when the agent changed no file, outside a merge and outside a run that goes on from
	// unfinished work, whose branch may be complete as it is.
	noChange bool
	// text is the last reply, without its PR_DESCRIPTION: section; description is that section.
	text, description string
	// first is the first reply that passed the marker check (with a report line when one is needed):
	// it describes the whole change, and later replies only the fix a failed check required.
	first string
	// lastFailed is the check that failed on an earlier attempt, if any.
	lastFailed string
	// carried and carriedCheck are the fix report and its check from before the Coverage request,
	// whose note deliver still adds once the reply to that request replaced first (FR-7).
	carried, carriedCheck string
	// gap are the AC IDs the report to post leaves without a Coverage line, after the one Coverage
	// request (FR-8).
	gap []string
}

// fix is the report of the fix that a failed check required, and that check, when deliver adds its
// note to the report: the last reply when it followed a failed check, else the one carried over a
// Coverage request.
func (o attemptOutcome) fix() (report, check string) {
	if o.first != "" && o.first != o.text && o.lastFailed != "" {
		return o.text, o.lastFailed
	}
	return o.carried, o.carriedCheck
}

// posted are the reports deliver posts: the first, and the fix's if any.
func (o attemptOutcome) posted() []string {
	fix, _ := o.fix()
	return []string{o.first, fix}
}

// unanswered is the outcome o from before the Coverage request, when that request got no report: o's
// report stands, with the ACs it leaves out as its gap. description is the latest PR_DESCRIPTION:.
func (o attemptOutcome) unanswered(acs []string, description string) attemptOutcome {
	o.description = description
	o.gap = uncoveredACs(acs, o.posted()...)
	return o
}

// resolveAndCheck runs the agent on the task until no conflict marker of the merge is left and every
// project check passes, at most MaxAttempts times: the loop the implementer's state run and
// `/ai resolve-conflicts` share. The agent's changes to CI files are reverted and kept (changes). With
// needReport, a reply without a `COMMIT:` line costs an attempt. The note on the kept CI changes is
// added to t at each attempt. An attempt after the first resumes the latest call's session, and runs
// cold without one (FR-3, FR-4).
//
// With needReport and a ticket that defines AC IDs, a report that passed the checks and leaves an AC
// without a Coverage line gets one Coverage request (#481), outside the MaxAttempts: its reply goes
// through the same steps and becomes the report. A reply to it with no `COMMIT:` line leaves the
// earlier report. The ACs the report still leaves out are in the outcome's gap.
//
// A further call that does not fit before the job deadline ends the run with a *refusedCallError
// (#723, FR-17), but for the Coverage request, without which the earlier report stands (EC-13).
//
// In an implementer's state run, the base that moved meanwhile is merged right before each check step
// (baseStep, #843), and a check that fails right after such a merge is compared without it (compare).
func (r *stateRun) resolveAndCheck(ctx context.Context, t task, merge gitops.MergeResult, needReport bool) (attemptOutcome, error) {
	s := r.s
	var out attemptOutcome
	var acs []string
	if needReport {
		acs = acceptanceIDs(r.is.Body)
	}
	var before *attemptOutcome // the outcome when the Coverage request was sent
	coverageReply := false
	session, next := "", "" // next names the further call, for a refusal
	for call, attempt := 1, 1; ; call, attempt = call+1, attempt+1 {
		replyToCoverage := coverageReply
		coverageReply = false
		resume := ""
		if call > 1 {
			if err := s.refuseFurther(r.is.Number, r.agent, r.resumeGate(), next, nil); err != nil {
				if replyToCoverage {
					return before.unanswered(acs, out.description), nil
				}
				return out, err
			}
			resume = s.retrySession(r.is.Number, r.agent.Name, session)
		}
		res, err := s.runAgent(ctx, r.is.Number, r.agent, r.withUndone(r.withCIKept(t)), r.resumeGate(), resume)
		r.add(res)
		session = res.SessionID
		// Only the error itself, never one joined with a change of the checkout's git state: the resume of
		// the Coverage request did nothing, and its fresh run does not fit.
		if late, ok := err.(*refusedCallError); ok && replyToCoverage && late.call == callFresh {
			if err := r.checkStopped(ctx); err != nil {
				return out, err
			}
			return before.unanswered(acs, out.description), nil
		}
		if err != nil {
			return out, err
		}
		r.work.answered(res.Text)
		if err := r.checkStopped(ctx); err != nil {
			return out, err
		}
		if q, ok := needsInput(res.Text); ok {
			return attemptOutcome{question: &q}, nil
		}
		var d string
		res.Text, d = splitDescription(res.Text)
		if d != "" {
			out.description = d
		}
		out.text = res.Text
		changed, err := r.changes(ctx)
		if err != nil {
			return out, err
		}
		if len(changed) == 0 && !r.continues && !merge.Merged && len(merge.Conflicts) == 0 && !r.work.merged() {
			out.noChange = true
			return out, nil
		}
		if left := s.States.Work.WithMarkers(merge.Conflicts); len(left) > 0 {
			if attempt == MaxAttempts {
				return out, ofWork(fmt.Errorf("the merge conflicts in %s are not resolved after %d attempts", quoteAll(left), attempt))
			}
			t = fixedTask(followUpPart, fmt.Sprintf("These files still hold conflict markers (`<<<<<<<` or `>>>>>>>`): %s. Resolve the conflicts in them, keeping the intent of both sides, then finish with the same report format as before.", quoteAll(left)))
			next = callMarkers
			continue
		}
		reported := !needReport || commitLine.MatchString(res.Text)
		if reported && (out.first == "" || replyToCoverage) { // the reply to the Coverage request is the report (A-7)
			out.first = res.Text
		}
		if session, err = r.baseStep(ctx, session); err != nil {
			return out, err
		}
		failed, fails, err := r.runChecks(ctx)
		if err != nil {
			return out, err
		}
		if !fails {
			if err := r.checkStopped(ctx); err != nil { // the checks take a while
				return out, err
			}
			if !reported && replyToCoverage { // the earlier report stands (EC-3), only for the reply to the request itself
				return before.unanswered(acs, out.description), nil
			}
			if !reported {
				if attempt == MaxAttempts {
					return out, &reportError{"the agent gave no report (a `COMMIT:` line)"}
				}
				t = fixedTask(followUpPart, "Your last message has no `COMMIT:` line, so it is not a report. Finish with the report in the format of the task: a `COMMIT: <Conventional Commits subject>` line, then what you changed and why, how you verified it, and what the reviewer should look at.")
				next = callReport
				continue
			}
			missing := uncoveredACs(acs, out.posted()...)
			if len(missing) > 0 && before == nil && !r.work.limitReached() {
				s.Log.Info("coverage request: the report leaves acceptance criteria without a line", "issue", r.is.Number, "agent", r.agent.Name, "missing", strings.Join(missing, ","))
				kept := out
				before = &kept
				out.carried, out.carriedCheck = out.fix()
				t = fixedTask(followUpPart, coverageTask(missing))
				coverageReply, next = true, callCoverage
				attempt-- // the Coverage request is not a check attempt (FR-6)
				continue
			}
			out.gap = missing
			return out, nil
		}
		out.lastFailed = failed.Command
		finding, err := r.compare(ctx, failed.Command)
		if err != nil {
			return out, err
		}
		if attempt == MaxAttempts {
			return out, stillFails(failed, attempt, finding)
		}
		t = fixedTask(followUpPart, fixTask(failed, finding))
		next = callCheck
	}
}

// bringUpToDate merges the base branch (the default one, or the parent branch of a part) into a
// resumed branch (rework, `/ai fix`, a fix after a reproduction) so the pull request does not
// conflict with what was merged since. A clean merge is committed as it is; a conflicting one is left
// for the agent to resolve.
func (r *stateRun) bringUpToDate(ctx context.Context, branch, base string, resumed bool) (gitops.MergeResult, error) {
	if !resumed {
		return gitops.MergeResult{}, nil
	}
	res, err := r.s.States.Work.MergeBase(ctx, branch, base)
	if err != nil {
		return gitops.MergeResult{}, fmt.Errorf("merge %s into %s: %w", base, branch, err)
	}
	return res, nil
}

// mergeTask is the part of the prompt that tells the agent about the merge of the default branch.
func mergeTask(base string, m gitops.MergeResult) string {
	switch {
	case len(m.Conflicts) > 0:
		return fmt.Sprintf("\n## Merge conflicts\n\nThe engine merged `%s` into this branch and the merge conflicts in: %s.\nThe merge is in progress, with conflict markers in those files. Resolve each one, keeping the intent of both sides, and remove every marker. Do not run git commands: the engine commits the merge. Then do the rest of the task, if any.\n", base, quoteAll(m.Conflicts))
	case m.Merged:
		return fmt.Sprintf("\nThe engine merged `%s` into this branch without conflicts; the merge is already committed. If the task is only to bring the branch up to date, there is nothing to change: say so in your report.\n", base)
	}
	return ""
}

// The sources of a ticket's budget (resolvedBudget.Source).
const (
	budgetFromCommand = "--budget"                   // the newest accepted `--budget` record
	budgetFromSize    = "size"                       // limits.ticket_budget_usd_by_size.<size>
	budgetFromRepo    = "limits.ticket_budget_usd"   // the repository's budget
	budgetFromHarness = "defaults.ticket_budget_usd" // the harness default, in harness/claude.yaml
)

// resolvedBudget is a ticket's budget as the budget check resolves it (ticketBudget).
type resolvedBudget struct {
	// USD is the budget; 0 means no limit.
	USD float64
	// Size is the size of the ticket's verdict block (its parent's for a fix part), "" for none. It is
	// read even when a `--budget` applies, since the refusal names it.
	Size string
	// Source is where USD comes from: one of the budgetFrom constants.
	Source string
	// Capped is set when USD is the ceiling in force, in place of a higher value of its source.
	Capped bool
}

// key is the key of .ai-harness/project.yaml that sets a budget from this source, for the advice of
// the budget-reached reply: the size's key, else limits.ticket_budget_usd.
func (b resolvedBudget) key() string {
	if b.Source == budgetFromSize {
		return "limits.ticket_budget_usd_by_size." + b.Size
	}
	return "limits.ticket_budget_usd"
}

// explain is the sentence of the budget-reached reply that says the ticket's size and where its
// budget comes from (TD-4).
func (b resolvedBudget) explain(ceiling float64) string {
	size := "The ticket has no size in its description"
	if b.Size != "" {
		size = fmt.Sprintf("The ticket's size is `%s`", b.Size)
	}
	var from string
	switch b.Source {
	case budgetFromCommand:
		from = "a `--budget` given by a command on the ticket"
	case budgetFromHarness:
		from = "the harness default (`defaults.ticket_budget_usd` in `harness/claude.yaml`)"
	default:
		from = fmt.Sprintf("`%s` in `.ai-harness/project.yaml`", b.key())
	}
	held := ""
	if b.Capped {
		held = fmt.Sprintf(", held at the ceiling of $%.2f", ceiling)
	}
	return fmt.Sprintf("%s, and its budget comes from %s%s.", size, from, held)
}

// ticketBudget is the budget of ticket is: the newest one a person set on it with `--budget`, else
// the budget of the size in its description (limits.ticket_budget_usd_by_size), else the
// repository's per-ticket budget, else the harness default; at most the ceiling in force. is must be
// the ticket as read for this check, so that an edited size counts from the next check (TD-1).
func (s *Service) ticketBudget(ctx context.Context, is forge.Issue, comments []forge.Comment) (resolvedBudget, error) {
	return s.ticketBudgetFrom(ctx, is, comments, nil)
}

// commentReader reads the comments of an issue or pull request; nil reads them from the forge.
type commentReader func(ctx context.Context, number int64) ([]forge.Comment, error)

// ticketBudgetFrom is ticketBudget, reading the comments of another issue or pull request that a
// budget record names with read: the cost section reads them through its cache, once. A size that
// cannot be read, other than a fix part's parent that is gone, is an error.
func (s *Service) ticketBudgetFrom(ctx context.Context, is forge.Issue, comments []forge.Comment, read commentReader) (resolvedBudget, error) {
	size, err := s.issueSize(ctx, is)
	if err != nil {
		return resolvedBudget{}, fmt.Errorf("size of #%d: %w", is.Number, err)
	}
	usd, capped, err := s.raisedBudget(ctx, is.Number, comments, read)
	if err != nil {
		return resolvedBudget{}, err
	}
	if usd > 0 {
		return resolvedBudget{USD: usd, Size: size, Source: budgetFromCommand, Capped: capped}, nil
	}
	return s.sizedBudget(is.Number, size), nil
}

// sizedBudget is the budget of a ticket of that size no command changed: the map's value for the
// size, at most the ceiling in force, else the base budget.
func (s *Service) sizedBudget(ticket int64, size string) resolvedBudget {
	if s.States != nil && size != "" {
		if usd, ok := s.States.Project.TicketBudgetBySize[size]; ok {
			b := resolvedBudget{USD: usd, Size: size, Source: budgetFromSize}
			if ceiling := s.budgetCeiling(); ceiling > 0 && usd > ceiling {
				s.Log.Warn("a budget by size above the ceiling counts as the ceiling", "issue", ticket, "size", size, "value", usd, "ceiling", ceiling)
				b.USD, b.Capped = ceiling, true
			}
			return b
		}
	}
	b := resolvedBudget{USD: s.baseBudget(), Size: size, Source: budgetFromHarness}
	if s.States != nil && s.States.Project.TicketBudgetUSD != nil {
		b.Source = budgetFromRepo
	}
	return b
}

// TicketBudget is the budget of ticket is whose comments are given, as the budget check resolves it
// (0 means no limit): `harness stats` and the digest report spend against it.
func (s *Service) TicketBudget(ctx context.Context, is forge.Issue, comments []forge.Comment) (float64, error) {
	b, err := s.ticketBudget(ctx, is, comments)
	return b.USD, err
}

// raisedBudget returns the newest budget recorded on the ticket that a person asked for, 0 if none,
// and whether the ceiling capped it. A record counts only when the command it names says the same
// `--budget`, and its author may command agents: the bot also posts agents' reports, which could
// carry a forged record.
func (s *Service) raisedBudget(ctx context.Context, ticket int64, comments []forge.Comment, read commentReader) (float64, bool, error) {
	records := s.budgetRecords(comments)
	for i := len(records) - 1; i >= 0; i-- {
		usd, ok, err := s.acceptedBudget(ctx, ticket, comments, read, records[i])
		if err != nil {
			return 0, false, err
		}
		if !ok {
			s.ignoredBudget(ticket, records[i])
			continue
		}
		capped := usd < records[i].usd
		if capped {
			s.Log.Info("a budget above the ceiling counts as the ceiling", "issue", ticket, "budget", records[i].usd, "ceiling", usd)
		}
		return usd, capped, nil
	}
	return 0, false, nil
}

// ignoredBudget logs a budget record the budget check does not accept.
func (s *Service) ignoredBudget(ticket int64, r budgetRecord) {
	s.Log.Warn("ignoring a budget no person asked for", "issue", ticket, "budget", r.raw, "command", r.cmd, "on", r.on)
}

// budgetRecord is a budget record the bot wrote on a ticket, in the comment that holds it.
type budgetRecord struct {
	comment forge.Comment
	usd     float64
	raw     string // the usd as written
	cmd, on int64
}

// budgetRecords are the budget records of the bot's comments, oldest first.
func (s *Service) budgetRecords(comments []forge.Comment) []budgetRecord {
	var out []budgetRecord
	for _, c := range comments {
		if c.Author != s.Bot {
			continue
		}
		for _, m := range budgetMarker.FindAllStringSubmatch(c.Body, -1) {
			r := budgetRecord{comment: c, raw: m[1]}
			r.usd, _ = strconv.ParseFloat(m[1], 64)
			r.cmd, _ = strconv.ParseInt(m[2], 10, 64)
			r.on, _ = strconv.ParseInt(m[3], 10, 64)
			out = append(out, r)
		}
	}
	return out
}

// acceptedBudget tells whether the budget check accepts a budget record, and the budget it sets: at
// most the ceiling. A record counts only when the command it names says the same `--budget`, and its
// author may command agents. It logs nothing: its callers log what they ignore, so that a record read
// by both the budget check and BudgetRaises is logged once.
func (s *Service) acceptedBudget(ctx context.Context, ticket int64, comments []forge.Comment, read commentReader, r budgetRecord) (float64, bool, error) {
	ok, err := s.askedForFrom(ctx, ticket, comments, read, r.on, r.cmd, func(_ string, o Override) bool {
		return fmt.Sprintf("%.2f", o.Budget) == fmt.Sprintf("%.2f", r.usd)
	})
	if err != nil || !ok {
		return 0, false, err
	}
	usd := r.usd
	if ceiling := s.budgetCeiling(); ceiling > 0 && usd > ceiling {
		usd = ceiling
	}
	return usd, true, nil
}

// askedFor tells whether comment cmd, on issue or pull request on, is a command by a person who may
// command agents, whose verb takes flags and whose flags match: the check behind a record the bot
// wrote for a command (a budget, a grant of review rounds), since the bot also posts agents' reports,
// which could carry a forged record. match gets the flags as written (readFlags): a `--model` alias
// is not resolved, since the aliases may have changed since the command was read.
func (s *Service) askedFor(ctx context.Context, ticket int64, comments []forge.Comment, on, cmd int64, match func(verb string, o Override) bool) (bool, error) {
	return s.askedForFrom(ctx, ticket, comments, nil, on, cmd, match)
}

// askedForFrom is askedFor, reading the comments of on, when it is not the ticket, with read (nil
// reads them from the forge).
func (s *Service) askedForFrom(ctx context.Context, ticket int64, comments []forge.Comment, read commentReader, on, cmd int64, match func(verb string, o Override) bool) (bool, error) {
	if read == nil {
		read = s.T.ListComments
	}
	if on != ticket {
		var err error
		if comments, err = read(ctx, on); err != nil {
			if errors.Is(err, forge.ErrNotFound) {
				return false, nil
			}
			return false, fmt.Errorf("list comments of #%d: %w", on, err)
		}
	}
	for _, c := range comments {
		if c.ID != cmd {
			continue
		}
		verb, args, ok := ParseCommand(c.Body)
		if !ok || !overridable[verb] || strings.EqualFold(c.Author, s.Bot) {
			return false, nil
		}
		o, _, err := readFlags(args)
		if err != nil || !match(verb, o) {
			return false, nil
		}
		return s.mayCommand(ctx, c.Author)
	}
	return false, nil
}

// baseBudget is the budget of a ticket no command changed: the repository's, or the harness default.
func (s *Service) baseBudget() float64 {
	return s.project().BaseBudget(s.Agents.Claude.TicketBudgetUSD)
}

// budgetCeiling is the highest budget a ticket may get (`--budget`, a size), 0 for no ceiling: the
// repository's, or the harness default (project.Config.BudgetCeiling). It is never below the budget
// tickets get anyway, and there is none when that budget is no limit, since a command can then only
// lower it.
func (s *Service) budgetCeiling() float64 {
	return s.project().BudgetCeiling(s.Agents.Claude.TicketBudgetUSD, s.Agents.Claude.MaxTicketBudgetUSD)
}

// project is the repository's configuration; the zero one without a workflow.
func (s *Service) project() project.Config {
	if s.States == nil {
		return project.Config{}
	}
	return s.States.Project
}

// checkBudget refuses a `--budget` above the ceiling.
func (s *Service) checkBudget(usd float64) error {
	if ceiling := s.budgetCeiling(); ceiling > 0 && usd > ceiling {
		return fmt.Errorf("`--budget`: $%.2f is above $%.2f, the most a command may give a ticket here (`limits.max_ticket_budget_usd` in `.ai-harness/project.yaml`)", usd, ceiling)
	}
	return nil
}

// howToGoOn is what the budget-reached comment says to do: raise the ticket's budget with a command,
// up to the ceiling, or the ceiling itself once the ticket is at it. verb is the command that runs the
// agent again (`retry`, `resolve-conflicts`). It names the key that set the budget (resolvedBudget.key).
func (s *Service) howToGoOn(verb string, spent float64, b resolvedBudget) string {
	return s.howToGoOnFor("ticket", verb, spent, b.USD, b.key())
}

// ticketBudgetReached is the budget-reached reply of a ticket's agent that did not start: the first
// sentence the statistics readers look for (NFR-3), then where the budget comes from (TD-4), extra
// (what else did not happen, "" for nothing), and how to go on.
func (s *Service) ticketBudgetReached(agentName, verb, extra string, spent float64, b resolvedBudget) string {
	if extra != "" {
		extra = " " + extra
	}
	return fmt.Sprintf("💸 **Ticket budget reached**: agents have spent about $%.2f on this ticket and its pull requests, and its budget is $%.2f, so the `%s` agent did not start. %s%s\n\n%s",
		spent, b.USD, agentName, b.explain(s.budgetCeiling()), extra, s.howToGoOn(verb, spent, b))
}

// howToGoOnFor is howToGoOn for what the budget is of: "ticket", or "pull request" for one linked to
// no ticket, with key the key of .ai-harness/project.yaml that raises it for every ticket.
func (s *Service) howToGoOnFor(noun, verb string, spent, budget float64, key string) string {
	ceiling := s.budgetCeiling()
	every := "every ticket"
	if strings.HasPrefix(key, "limits.ticket_budget_usd_by_size.") {
		every = "every ticket of this size"
	}
	switch {
	case ceiling > 0 && spent >= ceiling:
		return fmt.Sprintf("A command cannot give a %s more than $%.2f here, and agents have already spent that. To go on, raise `limits.max_ticket_budget_usd` in `.ai-harness/project.yaml`, then comment `/ai %s --budget <usd>`.", noun, ceiling, verb)
	case ceiling > 0:
		return fmt.Sprintf("To go on, give the %s a higher budget and run the agent again: comment `/ai %s --budget <usd>` with more than $%.2f and at most $%.2f, for example `/ai %s --budget %.0f`. To raise it for %s, set `%s` in `.ai-harness/project.yaml`.",
			noun, verb, spent, ceiling, verb, s.suggestedBudget(spent, budget), every, key)
	}
	return fmt.Sprintf("To go on, give the %s a higher budget and run the agent again: comment `/ai %s --budget <usd>` with more than $%.2f, for example `/ai %s --budget %.0f`. To raise it for %s, set `%s` in `.ai-harness/project.yaml`.",
		noun, verb, spent, verb, s.suggestedBudget(spent, budget), every, key)
}

// suggestedBudget is the budget the engine suggests for a ticket with no better estimate: twice the
// budget, and at least $5 over the spend, in whole dollars, at most the ceiling.
func (s *Service) suggestedBudget(spent, budget float64) float64 {
	suggest := math.Ceil(math.Max(2*budget, spent+5))
	if ceiling := s.budgetCeiling(); ceiling > 0 {
		return math.Min(suggest, math.Floor(ceiling))
	}
	return suggest
}

// errStopped ends a run that a human paused while it worked.
var errStopped = errors.New("stopped: the ticket was paused")

// errLost ends a run whose claim the sweep rewrote while it worked: its job was reported ended (a
// lost runner), and the ticket is another run's now.
var errLost = errors.New("stopped: the sweep marked this run lost")

// checkStopped re-reads the ticket: a human may have paused it (`/ai stop`) while the agent worked,
// or the sweep may have marked the run lost, when its runner went away and came back.
func (r *stateRun) checkStopped(ctx context.Context) error {
	is, err := r.s.T.GetIssue(ctx, r.is.Number)
	if err != nil {
		return err
	}
	if h := r.s.holds[r.is.Number]; h != nil {
		h.see(statusLabel(is)) // a person may have moved the ticket
	}
	if is.HasLabel(labelPaused) {
		return errStopped
	}
	lost, err := r.s.claimSwept(ctx, r.is.Number, r.claim.ID)
	if err != nil {
		return err
	}
	if lost {
		return errLost
	}
	return nil
}

// markedLost reports whether the sweep rewrote the run's claim; a failed read counts as not.
func (r *stateRun) markedLost(ctx context.Context) bool {
	lost, err := r.s.claimSwept(ctx, r.is.Number, r.claim.ID)
	if err != nil {
		r.s.Log.Warn("cannot tell whether the run was marked lost", "issue", r.is.Number, "agent", r.agent.Name, "error", err)
	}
	return lost
}

// claimSwept reports whether the sweep rewrote the claim comment: it carries the loss marker, or the
// sweep's "never reported" text. A claim id of 0 is none.
func (s *Service) claimSwept(ctx context.Context, number, claimID int64) (bool, error) {
	if claimID == 0 {
		return false, nil
	}
	comments, err := s.T.ListComments(ctx, number)
	if err != nil {
		return false, fmt.Errorf("list comments of #%d: %w", number, err)
	}
	for _, c := range comments {
		if c.ID == claimID {
			return sweptClaim(c.Body), nil
		}
	}
	return false, nil
}

// logLost logs that a run stopped because the sweep had marked it lost.
func (s *Service) logLost(number int64, agentName string) {
	s.Log.Warn("run marked lost: stopping without a report", "issue", number, "agent", agentName, "run", s.RunID)
}

func (r *stateRun) add(res agent.Result) { addResult(&r.spent, res) }

// addResult adds a run's figures to dst, which sums the runs of one agent, and its resumed segments
// to dst's, in run order.
func addResult(dst *agent.Result, res agent.Result) {
	dst.Segments = append(dst.Segments, res.Segments...)
	dst.Turns += res.Turns
	dst.Duration += res.Duration
	dst.CostUSD += res.CostUSD
	dst.InputTokens += res.InputTokens
	dst.OutputTokens += res.OutputTokens
	dst.CacheReadTokens += res.CacheReadTokens
	dst.CacheWriteTokens += res.CacheWriteTokens
	dst.Delegation = res.Delegation
	if res.LastTool != nil { // the newest
		dst.LastTool = res.LastTool
	}
	dst.Problems = mergeProblems(dst.Problems, res.Problems)
	for _, m := range res.Models {
		if !slices.Contains(dst.Models, m) {
			dst.Models = append(dst.Models, m)
		}
	}
	for m, u := range res.ByModel {
		if dst.ByModel == nil {
			dst.ByModel = map[string]usage.Usage{}
		}
		dst.ByModel[m] = dst.ByModel[m].Add(u)
	}
}

// runChecks runs the project's checks, a check step of the run whose time it measures (FR-15), and
// returns the first that fails, as checkRule settled it; fails is false when none does. A check the job
// deadline stopped at its first run is no failing check: it returns the *jobDeadlineError, and the run
// ends. Only a step where every check passed, an unstable one included, is a whole one: any failed check,
// the last one included, may have stopped early and measures only a part.
func (r *stateRun) runChecks(ctx context.Context) (failed checkOutcome, fails bool, err error) {
	g := r.resumeGate()
	outcomes, times, err := r.s.runPass(ctx, r.checkPass())
	r.work.checked(resultsOf(outcomes), len(g.calls))
	if err != nil {
		return checkOutcome{}, false, err
	}
	failed, fails = firstFailed(outcomes)
	g.measured(times.step, !fails)
	g.longestCheck = max(g.longestCheck, times.longest)
	return failed, fails, nil
}

// checkPass is a pass over the project's checks for the run, which stops at the first that fails.
func (r *stateRun) checkPass() checkPass {
	return checkPass{issue: r.is.Number, agent: r.agent.Name, gate: r.resumeGate()}
}

// RunChecks runs the project's checks in Dir, in their order, and returns the first that fails with
// its output, "" when every one passes: what a run of the implementer does after the agent, and what
// `harness eval` scores a replayed change by. issue and agentName are what the log names. A check the job
// deadline stopped is no failing check: it returns the *jobDeadlineError.
func (s *Service) RunChecks(ctx context.Context, issue int64, agentName string) (failed, output string, err error) {
	outcomes, _, err := s.runPass(ctx, checkPass{issue: issue, agent: agentName})
	if err != nil {
		return "", "", err
	}
	first, _ := firstFailed(outcomes)
	return first.Command, first.failure(), nil
}

// checksNotCompleted are the project's checks, in its order, each as not completed.
func (s *Service) checksNotCompleted() []nextactions.CheckResult {
	results := make([]nextactions.CheckResult, 0, len(s.States.Project.Checks))
	for _, c := range s.States.Project.Checks {
		results = append(results, nextactions.CheckResult{Command: c, Result: nextactions.CheckNotCompleted})
	}
	return results
}

// ask posts the agent's question and waits for a human answer (the next round). The question comes
// first; what the agent wrote before it follows, since the question may refer to it.
func (r *stateRun) ask(ctx context.Context, q agentQuestion) error {
	s := r.s
	if err := s.States.Work.Discard(ctx); err != nil {
		return err
	}
	s.setAgentLabel(ctx, r.is.Number, labelNeedsInput)
	if r.agent.CanUX {
		q = r.questionMockups(ctx, q)
	}
	question := q.Text
	if q.Context != "" {
		question += "\n\n**What the agent found:**\n\n" + clip(q.Context, questionContextLimit)
	}
	// The ok line follows the instruction, which questionEnds and challengeDiscussion cut at.
	reply := "Reply in a comment; the agent resumes with your answer."
	if offersOK(r.agent) {
		reply += "\n" + okLine
	}
	reply += r.baseReport(false)
	if ci := r.ciStopped(); ci != "" {
		reply += "\n\n" + strings.TrimRight(ci, "\n")
	}
	e := r.ending(question, reply, r.closing(usage.OK))
	e.Lead = fmt.Sprintf("❓ **The `%s` agent needs an answer before it can continue.**\n\n", r.agent.Name)
	e.Tail += "\n" + questionMarker
	return r.finish(ctx, e)
}

// deliver commits and pushes the change. report is the report that describes the whole change; fix,
// when not empty, is the later report written after the check failedCheck failed, and only adds
// what the check required. description, when not empty, replaces the description of the pull
// request that an earlier round opened. gap, when not empty, are the AC IDs the report gives no
// Coverage line for: a line naming them follows the report wherever it goes (FR-8). On a branch that
// held unfinished work, it settles that work too, with a file change or without one (settlePull). A
// round on a pull request that was already open ends by bringing its "Before merging" block up to date
// (endGate).
func (r *stateRun) deliver(ctx context.Context, branch, base, report, fix, failedCheck, description string, gap []string) error {
	s, number := r.s, r.is.Number
	subject, summary, ok := reportParts(report)
	if !ok { // run never gets here without a report; never make a subject up
		return &reportError{"the agent gave no report (a `COMMIT:` line)"}
	}
	if fix != "" {
		_, fixSummary, _ := reportParts(fix)
		summary += fmt.Sprintf("\n\nThe check `%s` failed on this change and required a fix: %s", failedCheck, fixSummary)
	}
	if len(gap) > 0 {
		summary += "\n\n" + coverageGapLine(gap)
	}
	sha, err := r.commit(ctx, subject+"\n\n"+summary+fmt.Sprintf("\n\nRefs #%d", number))
	if err != nil {
		return err
	}
	r.work.committed = true
	stat := r.diffstat(ctx) // before push: a merge of the moved branch may follow
	if err := r.push(ctx, branch, sha); err != nil {
		return err
	}

	handoff := ""
	if len(r.ci) > 0 {
		handoff = ciSection(r.ci, ciNotInDiff, fmt.Sprintf("on the branch `%s`, before you merge", branch)) + "\n"
	}
	pr, err := s.T.FindPullRequest(ctx, branch)
	created := false
	var notes []string
	if errors.Is(err, forge.ErrNotFound) {
		var note string
		pr = forge.PullRequest{Head: branch, Base: base, Title: subject}
		// The section on the unstable checks goes before the handoff, so that no output reads as its patch.
		pr.Body, err = r.newDescription(ctx, pr, runEnding{reportView: reportView{
			Lead: fmt.Sprintf("Closes #%d\n\n", number),
			Full: summary,
			Tail: fmt.Sprintf("\n\n%s---\nOpened by the `%s` agent ([run](%s)). It is reviewed before it is merged.", handoff, r.agent.Name, s.RunURL),
		}})
		if err == nil {
			pr, note, err = s.createPull(ctx, number, pr)
		}
		if note != "" {
			notes = append(notes, note)
		}
		created = true
	}
	if err != nil {
		return fmt.Errorf("pull request: %w", err)
	}
	settles := r.unfinished != nil && !created
	// settlePull replaces the description of a pull request opened for unfinished work, in any case.
	replaces := settles && r.unfinished.opened(pr)
	var round *roundGate // nil on a pull request this round opened
	if !created {
		round = s.readGate(ctx, number, pr)
		round.settled = settles
	}
	described := false
	if description != "" && !created && !replaces {
		// The change is on the branch by now, so a refused description is a line of the report (#749, TD-5).
		if err := s.rewrite(ctx, pr, number, description, round); err != nil {
			notes = addNotes(notes, s.notRewritten(number, pr, err))
		} else {
			described = true
		}
	}
	if handoff != "" {
		at := "the description of " + pr.URL
		var hold []string
		if !created { // the description is the first run's: the handoff goes in a comment
			posted, err := s.T.Comment(ctx, pr.Number, handoff+"\n"+r.closing(usage.OK))
			if err != nil {
				return fmt.Errorf("hand the CI changes over on %s: %w", pr.URL, err)
			}
			s.markReplaced(ctx, number, pr, posted)
			hold = s.holdGate(ctx, number, pr, round).lines()
			at = "a comment on " + pr.URL
		}
		notes = addNotes(append(notes, ciNote(r.ci, at)), hold...)
	}

	next := r.nextState()
	if next != nil {
		if err := s.setStatus(ctx, number, next.Label); err != nil {
			return err
		}
	}
	s.setAgentLabel(ctx, number, "")
	notReady := ""
	if settles {
		var replaced bool
		var failures []string
		replaced, failures, notReady = r.settlePull(ctx, pr, description, summary, round)
		described = described || replaced
		notes = append(notes, failures...)
	}
	if !created {
		end := s.endGate(ctx, number, pr, round)
		// The end step decided the draft status again: its result replaces settlePull's failure.
		if notReady != "" && !end.settledDraft(round) {
			notes = append(notes, notReady)
		}
		notes = addNotes(notes, end.lines()...)
		if note := r.nameUnstable(ctx, pr); note != "" {
			notes = append(notes, note)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "✅ **The `%s` agent opened %s** on `%s`.\n\n%s\n", r.agent.Name, pr.URL, branch, summary)
	if described {
		b.WriteString("\nIt also rewrote the description of the pull request.\n")
	}
	for _, n := range notes {
		fmt.Fprintf(&b, "\n> ⚠️ %s\n", n)
	}
	if steps := r.baseReport(true); steps != "" {
		b.WriteString(strings.TrimPrefix(steps, "\n") + "\n")
	}
	if stat != "" {
		fmt.Fprintf(&b, "\n<details><summary>Files changed</summary>\n\n```\n%s\n```\n</details>\n", stat)
	}
	if next != nil {
		fmt.Fprintf(&b, "\nThe ticket moves to **%s**.\n", next.Column)
	}
	tail := fmt.Sprintf("\n%s\n\n%s", r.closing(usage.OK), r.tag) + r.headRecord(ctx, branch) + r.settledRecord(ctx, pr.Number)
	return r.finish(ctx, r.foldRun(report, b.String(), "", tail))
}

// headRecord is the record of the commit the branch points to after the round's push (TD-1): "" when
// it cannot be read, so that head is not taken for the engine's (fail safe).
func (r *stateRun) headRecord(ctx context.Context, branch string) string {
	head, err := r.s.States.Work.HeadCommit(ctx)
	if err != nil {
		r.s.Log.Warn("cannot read the pushed head: it gets no head record", "issue", r.is.Number, "branch", branch, "error", err)
		return ""
	}
	by := headByImplementer
	if r.ciFix {
		by = headByCIFix
	}
	return "\n" + headRecordLine(r.is.Number, head, by)
}

// diffstat is the last commit's list of files for the run's report, "" when it cannot be read. An agent
// chooses the names, so the engine's markers in them are neutralised.
func (r *stateRun) diffstat(ctx context.Context) string {
	stat, err := r.s.States.Work.Diffstat(ctx)
	if err != nil {
		r.s.Log.Warn("cannot list the changed files for the report", "issue", r.is.Number, "error", err)
	}
	return neutralise(stat)
}

// nextState is the state the workflow lets this agent move the ticket to, if exactly one.
func (r *stateRun) nextState() *workflow.State {
	var found *workflow.State
	for _, st := range r.w.States {
		if st.ID != r.state.ID && r.w.Allows(r.state.ID, st.ID, workflow.AgentActor(r.agent.Name)) {
			if found != nil {
				return nil
			}
			st := st
			found = &st
		}
	}
	return found
}

// setStatus moves a ticket to the state with the given status label; status labels are exclusive.
func (s *Service) setStatus(ctx context.Context, number int64, label string) error {
	s.changed(number)
	if err := s.addLabelByName(ctx, number, label); err != nil {
		return err
	}
	s.movedTicket(number, label)
	return nil
}

// addLabelByName adds an existing label to an issue.
func (s *Service) addLabelByName(ctx context.Context, number int64, label string) error {
	err := s.T.AddIssueLabels(ctx, number, []string{label})
	if errors.Is(err, forge.ErrNotFound) {
		return fmt.Errorf("label %q does not exist; run harness sync-labels: %w", label, err)
	}
	return err
}

var slugUnsafe = regexp.MustCompile(`[^a-z0-9]+`)

// BranchName is the agent's branch for an issue: ai/<number>-<slug of the title>.
func BranchName(number int64, title string) string { return branchName("ai", number, title) }

// branchName is <prefix>/<number>-<slug of the title>, or <prefix>/<number> when the title leaves no
// slug. The slug follows the Conventional Branch rules: lowercase letters, digits and single hyphens.
func branchName(prefix string, number int64, title string) string {
	slug := strings.Trim(slugUnsafe.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if len(slug) > 40 {
		slug = slug[:40]
		if i := strings.LastIndex(slug, "-"); i > 20 { // end on a whole word
			slug = slug[:i]
		}
		slug = strings.TrimRight(slug, "-")
	}
	if slug == "" {
		return fmt.Sprintf("%s/%d", prefix, number)
	}
	return fmt.Sprintf("%s/%d-%s", prefix, number, slug)
}

// WorkTask is the prompt of an implementation round.
func WorkTask(repo string, is forge.Issue, comments []forge.Comment, branch string, resumed bool, answer *forge.Comment) task {
	return ticketTask("Implement", repo, is, comments, branch, resumed, answer)
}

// ticketTask is the prompt of an agent that works on a ticket's branch: what to do and the answer to
// the agent's last question, which are never cut, and the ticket and its discussion, which fit cuts
// at their ranks (A-1).
func ticketTask(verb, repo string, is forge.Issue, comments []forge.Comment, branch string, resumed bool, answer *forge.Comment) task {
	instructions := fmt.Sprintf("%s issue #%d of the repository %s. The repository is checked out in the current directory, on the branch `%s`.\n\n", verb, is.Number, repo, branch)
	if resumed {
		instructions += "The branch already holds earlier work on this issue: continue from it.\n\n"
	}
	t := task{
		fixed(instructionsPart, "", instructions),
		clipped(ticketBodyPart, rankTicketBody, fmt.Sprintf("## Issue #%d: %s\n\n", is.Number, is.Title), taskDescription(is.Body), noLimit, "\n"),
		discussionSection(comments),
	}
	return t.and(answerSection(answer)...)
}

// unwrapFence removes a code fence that wraps the whole of s: agents copy the fences that frame the
// report template in their prompt. Text with no wrapping fence comes back trimmed and unchanged.
func unwrapFence(s string) string {
	s = strings.TrimSpace(s)
	lines := strings.Split(s, "\n")
	if len(lines) < 2 || !strings.HasPrefix(lines[0], "```") || strings.TrimSpace(lines[len(lines)-1]) != "```" {
		return s
	}
	inner := lines[1 : len(lines)-1]
	for _, l := range inner {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			return s // inner fences: the outer pair is not a wrapper
		}
	}
	return strings.TrimSpace(strings.Join(inner, "\n"))
}

// reportParts splits a report into its subject (the COMMIT: line) and its summary, with the code
// fence an agent may have put around the whole report, or around the summary, removed.
// The report's TLDR is never part of the summary: it is not in the commit message nor in the pull
// request description (#602 TD-3); reportTLDR reads it for the comment.
func reportParts(report string) (subject, summary string, ok bool) {
	_, report = parseTLDR(unwrapFence(report))
	m := commitLine.FindStringSubmatch(report)
	if m == nil {
		return "", unwrapFence(report), false
	}
	return strings.TrimSpace(m[1]), unwrapFence(commitLine.ReplaceAllString(report, "")), true
}

// FixTask is the prompt of a retry after a project check failed.
func FixTask(check, output string) string {
	return fmt.Sprintf("The project check `%s` failed on your change:\n\n```\n%s\n```\n\nFix the cause in the code (do not weaken or skip the check), then finish with the same report format as before.", check, tail(output, 4000))
}

// fixTaskOf is FixTask for the failed check o, and says when its failure was not confirmed (TD-3 of #842).
func fixTaskOf(o checkOutcome) string {
	return fixTaskFor(o, nextactions.UnconfirmedReason(o.Unconfirmed))
}

// fixTaskFor is fixTaskOf with why, in words, the failure was not confirmed, when it was not.
func fixTaskFor(o checkOutcome, why string) string {
	t := FixTask(o.Command, o.failure())
	if o.Unconfirmed != "" {
		t += fmt.Sprintf("\n\nThis failure was not confirmed by a second run: %s.", why)
	}
	return t
}

// stillFails ends a run whose check o still fails at its last attempt. f is what the comparison without the
// merge of the base found, nil for nothing.
func stillFails(o checkOutcome, attempts int, f *baseFinding) *checksError {
	unsure := ""
	if o.Unconfirmed != "" {
		unsure = fmt.Sprintf(" (this failure was not confirmed: %s)", nextactions.UnconfirmedReason(o.Unconfirmed))
	}
	output, cut := lastRunes(strings.TrimSpace(o.failure()), checkOutputLimit)
	if cut {
		output = "…" + output
	}
	e := &checksError{stop: fmt.Sprintf("the check %s still fails after %d attempts%s", checkName(o.Command), attempts, unsure), finding: f}
	e.msg = e.stop
	if f != nil {
		e.msg += ". " + f.sentence() + " Its output"
	}
	e.msg += ":\n\n" + quoteOutput(output)
	return e
}

// quoteAll lists items as Markdown code. They are often file names, which an agent chooses: the engine's
// markers in them are neutralised (#724, NFR-3).
func quoteAll(items []string) string {
	q := make([]string, len(items))
	for i, s := range items {
		q[i] = "`" + neutralise(s) + "`"
	}
	return strings.Join(q, ", ")
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}
