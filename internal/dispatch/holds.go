package dispatch

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"regexp"
	"slices"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// What holds a ticket in review (#821), read with the checks the engine's own steps act on. The rule of
// internal/nextactions chooses the hold that the expected next step names. Every name and link is made safe
// here, before it enters a hold (TD-11 of #810).

// KillSwitch is what a job knows of the HARNESS_PAUSED variable (TD-8 of #810). Service.Paused is apart: it
// says whether the job itself may act.
type KillSwitch int

const (
	// KillSwitchUnknown is a job that gets no value: it names the variable nowhere.
	KillSwitchUnknown KillSwitch = iota
	KillSwitchOff
	KillSwitchOn
)

// The engine's own steps on a ticket in review, as turnFacts.EngineStep names them.
const (
	engineStepCIFix = "a CI fix round"
	engineStepRerun = "a rerun of CI"
	// engineStepRerunResult is due while the rerun goes on, or the platform does not show it yet.
	engineStepRerunResult = "the result of a rerun of CI"

	engineStepConflict = "the resolution of a conflict"
	engineStepParent   = "an update from the parent branch"
	engineStepMerge    = "the merge of the part"
)

// condHolds is the kind of hold of each condition of the merge of a part (readyPart, mergeReady). Those of
// condSettled need none: a label or a state of the ticket says them already. A condition is in one of the two
// (NFR-4 of #821).
var condHolds = map[string]nextactions.HoldKind{
	condPaused:       nextactions.HoldPaused,
	condIgnoredAbove: nextactions.HoldIgnoredAbove,
	condNoParent:     nextactions.HoldNoParent,
	condParentGone:   nextactions.HoldNoParent,
	condParentTrunk:  nextactions.HoldNoParent,
	condNoPull:       nextactions.HoldNoPull,
	condNotOurs:      nextactions.HoldNotOurs,
	condBase:         nextactions.HoldNotOurs,
	condDraft:        nextactions.HoldDraft,
	condChanges:      nextactions.HoldChanges,
	condHandoff:      nextactions.HoldPatch,
	// The merge state or the trial merge tells which of the three.
	condNotClean: nextactions.HoldConflict,
	// The runs tell which of the five.
	condCI:          nextactions.HoldCIFailed,
	condNotApproved: nextactions.HoldNotApproved,
	// The next reconcile checks again.
	condChangedSince:  nextactions.HoldMergeDue,
	condHeadMoved:     nextactions.HoldMergeDue,
	condMergeNotReady: nextactions.HoldMergeDue,
}

var condSettled = []string{condNoPart, condState, condLevel}

// holdReader reads the holds of one ticket.
type holdReader struct {
	turnFacts
	is   forge.Issue
	seen nextactions.Seen
	// head is the head of the pull request, "" without one and on a fork, whose head is not read.
	head     string
	comments []forge.Comment
	// part tells a part under `auto`; why is then the condition of mergePull that does not hold, and engine
	// tells that none does: the engine is the one who merges it.
	part, engine bool
	why          string
	merge        partMerge
	// ci is the CI of the head, once read.
	ci *ciOutcome
}

// Holds reads the holds one by one, and stops when the rule has its own.
func (f turnFacts) Holds(ctx context.Context, is forge.Issue, seen nextactions.Seen) iter.Seq2[nextactions.Hold, error] {
	return func(yield func(nextactions.Hold, error) bool) {
		r := &holdReader{turnFacts: f, is: is, seen: seen}
		if err := r.open(ctx); err != nil {
			yield(nextactions.Hold{}, err)
			return
		}
		reads := []func(context.Context) (*nextactions.Hold, error){r.waited}
		if seen.Turn != nextactions.TurnOther {
			reads = []func(context.Context) (*nextactions.Hold, error){
				r.paused, r.ignored, r.noTarget, r.noPull, r.draft, r.changes, r.patch, r.suite, r.mergeState,
				r.ciRuns, r.ciFailed, r.ciLost, r.ciCancelled, r.ciOther, r.runsUnread, r.notReviewed, r.mergeRefused, r.mergeDue,
			}
		}
		for _, read := range reads {
			h, err := read(ctx)
			if err != nil {
				yield(nextactions.Hold{}, err)
				return
			}
			if h == nil {
				continue
			}
			h.Head = r.head
			if r.seen.Pull != nil {
				h.Pull = r.seen.Pull.Number
			}
			if !yield(*h, nil) {
				return
			}
		}
	}
}

// open reads what every hold needs: the pull request, its head, and who merges it.
func (r *holdReader) open(ctx context.Context) error {
	if r.seen.Pull == nil && r.seen.Due { // the rule did not look for it
		if pr, ok, err := r.OpenPull(ctx, r.is.Number); err != nil {
			return fmt.Errorf("whether the ticket has an open pull request: %w", err)
		} else if ok {
			r.seen.Pull = &pr
		}
	}
	if pr := r.seen.Pull; pr != nil && !pr.Fork {
		sha, err := r.s.T.BranchHead(ctx, pr.Head)
		if err != nil {
			return fmt.Errorf("read the branch %s: %w", pr.Head, err)
		}
		r.head = strings.ToLower(sha)
	}
	if r.seen.Turn == nextactions.TurnOther && r.seen.Step == "" {
		return nil
	}
	n := r.is.Number
	var err error
	if r.comments, err = r.s.T.ListComments(ctx, n); err != nil {
		return fmt.Errorf("list comments of #%d: %w", n, err)
	}
	if auto, err := r.s.autoLevel(ctx, n, r.comments); err != nil || !auto {
		return err
	}
	split, err := r.s.T.PartOf(ctx, n)
	if errors.Is(err, forge.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("parent of #%d: %w", n, err)
	}
	r.part, r.merge = true, partMerge{part: n, split: split}
	r.why, err = r.s.mergePull(ctx, &r.merge, r.comments)
	r.engine = err == nil && r.why == ""
	return err
}

// pullLink names the pull request, which the platform links; "" without one.
func (r *holdReader) pullLink() string {
	if r.seen.Pull == nil {
		return ""
	}
	return fmt.Sprintf("#%d", r.seen.Pull.Number)
}

func (r *holdReader) hold(kind nextactions.HoldKind) *nextactions.Hold {
	return &nextactions.Hold{Kind: kind, Link: r.pullLink()}
}

func (r *holdReader) waiting(kind nextactions.HoldKind) *nextactions.Hold {
	h := r.hold(kind)
	h.Waits = true
	return h
}

// waited is what a ticket that is no person's turn waits for, or the kill switch when it stops that: no agent
// starts and no part is merged while the variable pauses the harness.
func (r *holdReader) waited(ctx context.Context) (*nextactions.Hold, error) {
	on := r.s.KillSwitch == KillSwitchOn
	if r.seen.Due {
		if on {
			return pausedHold(nextactions.HoldReviewer), nil
		}
		return r.waiting(nextactions.HoldReviewer), nil
	}
	switch r.seen.Step {
	case engineStepCIFix:
		if on {
			return pausedHold(nextactions.HoldCIFailed), nil
		}
		h, err := r.ciFailed(ctx)
		if h != nil {
			h.Waits = true
		}
		return h, err
	case engineStepRerun:
		h, err := r.rerunning(ctx)
		if err != nil || h == nil || !on {
			return h, err
		}
		paused := pausedHold(h.Kind)
		paused.Names.Workflow, paused.Names.Job = h.Names.Workflow, h.Names.Job
		return paused, nil
	case engineStepRerunResult: // asked already: the kill switch stops nothing
		if h, err := r.ciRuns(ctx); err != nil || h != nil {
			return h, err
		}
		h, err := r.rerunning(ctx)
		// The wait for the result began with the request, not with the cancelled job: an old cancellation would be
		// told at once as held for long (#824).
		if rec, ok := readCIRerun(r.comments, r.s.Bot, r.is.Number, r.head); ok && h != nil {
			h.Since = rec.at
		}
		return h, err
	case engineStepConflict:
		if on {
			return pausedHold(nextactions.HoldConflict), nil
		}
		return r.waiting(nextactions.HoldConflict), nil
	case engineStepParent:
		if on { // the reconcile still makes a clean update: only the run that a conflict needs does not start
			if conflicts, err := r.parentConflictNoted(ctx); err != nil {
				return nil, err
			} else if conflicts {
				return pausedHold(nextactions.HoldConflict), nil
			}
		}
		return r.waiting(nextactions.HoldParentUpdate), nil
	case engineStepMerge:
		if on {
			return pausedHold(nextactions.HoldMergeDue), nil
		}
		return r.waiting(nextactions.HoldMergeDue), nil
	}
	return r.ciRuns(ctx)
}

// rerunning is the CI that the engine reruns: one that lost its runner, or a cancelled one.
func (r *holdReader) rerunning(ctx context.Context) (*nextactions.Hold, error) {
	h, err := r.ciLost(ctx)
	if h == nil && err == nil {
		h, err = r.ciCancelled(ctx)
	}
	if h != nil {
		h.Waits = true
	}
	return h, err
}

// pausedHold is the kill switch as the hold of what it keeps from going on.
func pausedHold(what nextactions.HoldKind) *nextactions.Hold {
	return &nextactions.Hold{Kind: nextactions.HoldPaused, Names: nextactions.HoldNames{Stopped: what}}
}

// parentConflictNoted tells whether a note says that the parent branch, as it is now, conflicts with the part.
func (r *holdReader) parentConflictNoted(ctx context.Context) (bool, error) {
	base := r.seen.Pull.Base
	tip, err := r.s.T.BranchHead(ctx, base)
	if err != nil {
		return false, fmt.Errorf("read the branch %s: %w", base, err)
	}
	return readParentNote(r.comments, r.s.Bot, r.is.Number, base, tip) == parentConflictNote, nil
}

// paused is the kill switch on a person's turn, for what the engine merges.
func (r *holdReader) paused(context.Context) (*nextactions.Hold, error) {
	switch {
	case !r.engine || r.s.KillSwitch != KillSwitchOn:
		return nil, nil
	case r.seen.Due:
		return pausedHold(nextactions.HoldReviewer), nil
	}
	return pausedHold(nextactions.HoldMergeDue), nil
}

func (r *holdReader) ignored(ctx context.Context) (*nextactions.Hold, error) {
	if !r.engine {
		return nil, nil
	}
	above, err := r.s.partsDone().ignoredTicket(ctx, r.is.Number)
	if err != nil || above == 0 {
		return nil, err
	}
	return &nextactions.Hold{Kind: nextactions.HoldIgnoredAbove, Link: fmt.Sprintf("#%d", above)}, nil
}

// noTarget is what keeps the engine from merging a part under `auto`: its parent branch, or a pull request
// that is not the harness's into that branch.
func (r *holdReader) noTarget(ctx context.Context) (*nextactions.Hold, error) {
	kind := condHolds[r.why]
	switch kind {
	case nextactions.HoldNoParent:
		return &nextactions.Hold{Kind: kind, Link: fmt.Sprintf("#%d", r.merge.split), Names: nextactions.HoldNames{Why: r.why}}, nil
	case nextactions.HoldNotOurs:
		above, err := r.s.T.ListComments(ctx, r.merge.split)
		if err != nil {
			return nil, fmt.Errorf("list comments of #%d: %w", r.merge.split, err)
		}
		branch, _ := recordedBranch(above, r.s.Bot, r.merge.split)
		h := r.hold(kind)
		h.Names = nextactions.HoldNames{Why: r.why, Branch: safeName(branch)}
		return h, nil
	}
	return nil, nil
}

func (r *holdReader) noPull(context.Context) (*nextactions.Hold, error) {
	if r.seen.Pull != nil {
		return nil, nil
	}
	return r.hold(nextactions.HoldNoPull), nil
}

func (r *holdReader) draft(context.Context) (*nextactions.Hold, error) {
	if pr := r.seen.Pull; pr == nil || !pr.Draft {
		return nil, nil
	}
	return r.hold(nextactions.HoldDraft), nil
}

func (r *holdReader) changes(ctx context.Context) (*nextactions.Hold, error) {
	if r.seen.Pull == nil {
		return nil, nil
	}
	reviews, err := r.s.T.ListReviews(ctx, r.seen.Pull.Number)
	if err != nil {
		return nil, fmt.Errorf("reviews of #%d: %w", r.seen.Pull.Number, err)
	}
	rv, open := r.s.openRequest(reviews)
	if !open {
		return nil, nil
	}
	h := &nextactions.Hold{Kind: nextactions.HoldChanges, Since: rv.SubmittedAt, Link: r.link("the review", rv.URL),
		Names: nextactions.HoldNames{Person: safeName(rv.Author)}}
	// A review of an earlier commit is older than the hold on this head, whose start the platform does not give:
	// without this, a new push would be told at once as held for long (FR-1 of #824).
	if rv.Commit != "" && r.head != "" && !strings.EqualFold(rv.Commit, r.head) {
		h.Since = time.Time{}
	}
	return h, nil
}

func (r *holdReader) patch(ctx context.Context) (*nextactions.Hold, error) {
	if r.seen.Pull == nil {
		return nil, nil
	}
	pr := *r.seen.Pull
	patches, err := r.s.waitingHandoffs(ctx, pr)
	if err != nil {
		return nil, fmt.Errorf("CI handoffs of #%d: %w", pr.Number, err)
	}
	if len(patches) == 0 {
		return nil, nil
	}
	url := pr.URL
	if id := patches[0].Text.CommentID; id != 0 {
		url = issueCommentURL(pr.URL, pr.Number, id)
	}
	return &nextactions.Hold{Kind: nextactions.HoldPatch, Link: r.link("the patch", url),
		Names: nextactions.HoldNames{Digest: patches[0].Digest}}, nil
}

func (r *holdReader) suite(ctx context.Context) (*nextactions.Hold, error) {
	if r.seen.Pull == nil {
		return nil, nil
	}
	pulls := &nextactions.Pulls{T: r.s.T, Bot: r.s.Bot, Log: r.s.Log, Rules: r.s.States.Project.OptInTests}
	suites, err := pulls.DueSuites(ctx, *r.seen.Pull)
	if err != nil || len(suites) == 0 {
		return nil, err
	}
	h := r.hold(nextactions.HoldSuite)
	h.Names.Suite = safeName(suites[0].Name)
	return h, nil
}

// mergeState is a conflict, or a merge state that settles nothing. A conflict of the platform that the trial
// merge does not find holds only what the engine merges: a person may merge the others. The conflict of a fork
// is not named: its head is in another repository, so no trial merge can confirm it.
func (r *holdReader) mergeState(ctx context.Context) (*nextactions.Hold, error) {
	pr := r.seen.Pull
	if pr == nil || pr.Draft {
		return nil, nil
	}
	st, err := r.s.T.PullRequestMergeState(ctx, pr.Number)
	if err != nil {
		return nil, fmt.Errorf("merge state of pull request #%d: %w", pr.Number, err)
	}
	switch st {
	case forge.MergeClean, forge.MergeDraft:
		return nil, nil
	case forge.MergeUnknown:
		return r.waiting(nextactions.HoldMergeUnknown), nil
	case forge.MergeConflict:
	}
	if pr.Fork {
		return nil, nil
	}
	conflicts, err := r.conflictConfirmed(ctx, r.is.Number, *pr, r.comments)
	switch {
	case err != nil:
		return nil, err
	case conflicts:
		return r.hold(nextactions.HoldConflict), nil
	case r.engine:
		return r.waiting(nextactions.HoldConflictUnconfirmed), nil
	}
	return nil, nil
}

// outcome is the CI of the head, read once. The one of a fork is not read, nor the one the platform refuses
// to show once the ticket was told so (runsUnread): both give an outcome that holds nothing.
func (r *holdReader) outcome(ctx context.Context) (ciOutcome, error) {
	if r.ci != nil {
		return *r.ci, nil
	}
	none := ciOutcome{result: ciAbsent, ended: true, noRun: true}
	if r.seen.Pull == nil || r.seen.Pull.Fork {
		return none, nil
	}
	v, err := r.s.headOutcome(ctx, *r.seen.Pull, r.head)
	if errors.Is(err, errRunsRefused) && r.s.runsRefusedTold(r.comments, r.is.Number) {
		v, err = none, nil
		v.refused = true
	}
	if err != nil {
		return none, err
	}
	r.ci = &v
	return v, nil
}

func (r *holdReader) ciRuns(ctx context.Context) (*nextactions.Hold, error) {
	v, err := r.outcome(ctx)
	if err != nil || v.result == ciAbsent || (!v.noRun && v.ended) {
		return nil, err
	}
	h := r.waiting(nextactions.HoldCIRunning)
	if len(v.running) > 0 {
		h.Link = r.link("the run", v.running[0].URL)
		h.Names.Workflow = safeName(v.running[0].Workflow)
	}
	return h, nil
}

// ciFailed is a CI that failed for another reason than the loss of its runner, which is ciLost.
func (r *holdReader) ciFailed(ctx context.Context) (*nextactions.Hold, error) {
	return r.failure(ctx, nextactions.HoldCIFailed, false)
}

func (r *holdReader) ciLost(ctx context.Context) (*nextactions.Hold, error) {
	return r.failure(ctx, nextactions.HoldCILost, true)
}

// failure is the hold of a failed CI of which every failed job lost its runner, or not, as lost says.
func (r *holdReader) failure(ctx context.Context, kind nextactions.HoldKind, lost bool) (*nextactions.Hold, error) {
	v, err := r.outcome(ctx)
	if err != nil || len(v.failed) == 0 {
		return nil, err
	}
	if is, err := r.s.failedOnlyByLoss(ctx, r.is, r.comments, r.head, v.failed); err != nil || is != lost {
		return nil, err
	}
	return r.ended(ctx, kind, v.failed, failedConclusion)
}

func (r *holdReader) ciCancelled(ctx context.Context) (*nextactions.Hold, error) {
	v, err := r.outcome(ctx)
	if err != nil {
		return nil, err
	}
	return r.ended(ctx, nextactions.HoldCICancelled, v.cancelled, func(c string) bool { return c == forge.RunCancelled })
}

func (r *holdReader) ciOther(ctx context.Context) (*nextactions.Hold, error) {
	v, err := r.outcome(ctx)
	if err != nil {
		return nil, err
	}
	h, err := r.ended(ctx, nextactions.HoldCIOther, v.other, func(c string) bool { return c == v.other[0].Conclusion })
	if h != nil { // the run, not the job, has the message and the approval
		h.Link = r.link("the run", v.other[0].URL)
	}
	return h, err
}

// ended is the hold of the first of the runs that ended without a pass, nil for none: it names and links the
// first job that match finds, and began when that job ended. Without one, it links the run, and began when its
// last job ended.
func (r *holdReader) ended(ctx context.Context, kind nextactions.HoldKind, runs []forge.Run, match func(conclusion string) bool) (*nextactions.Hold, error) {
	if len(runs) == 0 {
		return nil, nil
	}
	run := runs[0]
	jobs, err := r.s.T.RunJobs(ctx, run.ID)
	if err != nil {
		return nil, fmt.Errorf("list the jobs of run %d: %w", run.ID, err)
	}
	h := r.hold(kind)
	h.Link = r.link("the run", run.URL)
	h.Names = nextactions.HoldNames{Workflow: safeName(run.Workflow), Result: safeName(run.Conclusion)}
	if i := slices.IndexFunc(jobs, func(j forge.Job) bool { return match(j.Conclusion) }); i >= 0 {
		h.Names.Job, h.Since = safeName(jobs[i].Name), jobs[i].Completed
		if jobs[i].URL != "" {
			h.Link = r.link("the job", jobs[i].URL)
		}
		return h, nil
	}
	h.Since = lastEnd(jobs)
	return h, nil
}

// lastEnd is when the last job of a run ended, the zero time when none has an end.
func lastEnd(jobs []forge.Job) time.Time {
	var last time.Time
	for _, j := range jobs {
		if j.Completed.After(last) {
			last = j.Completed
		}
	}
	return last
}

func (r *holdReader) runsUnread(ctx context.Context) (*nextactions.Hold, error) {
	v, err := r.outcome(ctx)
	if err != nil || !v.refused {
		return nil, err
	}
	return r.told(nextactions.HoldRunsRefused, fmt.Sprintf(runsRefusedFmt, r.is.Number)), nil
}

// notReviewed is a reviewer that is due and that no job starts, or, on what the engine merges, no approval of
// the head.
func (r *holdReader) notReviewed(ctx context.Context) (*nextactions.Hold, error) {
	if r.seen.Due {
		if r.s.KillSwitch == KillSwitchOn { // `/ai retry` is refused too
			return pausedHold(nextactions.HoldReviewer), nil
		}
		return r.hold(nextactions.HoldReviewer), nil
	}
	if !r.engine {
		return nil, nil
	}
	covered, err := r.s.approvalCovers(ctx, r.is.Number, r.comments, *r.seen.Pull, r.head, r.copy)
	if err != nil || covered {
		return nil, err
	}
	return r.hold(nextactions.HoldNotApproved), nil
}

func (r *holdReader) mergeRefused(context.Context) (*nextactions.Hold, error) {
	if !r.engine {
		return nil, nil
	}
	return r.told(nextactions.HoldMergeRefused, fmt.Sprintf(mergeRefusedFmt, r.is.Number, r.head)), nil
}

// mergeDue is what is left on a pull request the engine merges: its next check.
func (r *holdReader) mergeDue(context.Context) (*nextactions.Hold, error) {
	if !r.engine {
		return nil, nil
	}
	return r.waiting(nextactions.HoldMergeDue), nil
}

// told is the hold that the bot's first comment with marker told the ticket, nil without one.
func (r *holdReader) told(kind nextactions.HoldKind, marker string) *nextactions.Hold {
	i := slices.IndexFunc(r.comments, func(c forge.Comment) bool { return r.s.isBot(c.Author) && strings.Contains(c.Body, marker) })
	if i < 0 {
		return nil
	}
	h := r.hold(kind)
	h.Since = r.comments[i].CreatedAt
	h.Link = r.link("the comment", issueCommentURL(r.seen.Pull.URL, r.is.Number, r.comments[i].ID))
	return h
}

// link is a Markdown link to a page of the platform, or the pull request when the platform gives no address.
func (r *holdReader) link(text, url string) string {
	if url == "" {
		return r.pullLink()
	}
	return mdLink(text, url)
}

// mdLink is a Markdown link to an address of the platform, or the text alone without one.
func mdLink(text, url string) string {
	if url == "" {
		return text
	}
	return fmt.Sprintf("[%s](%s)", text, urlEscapes.Replace(url))
}

// urlEscapes keeps an address from ending its Markdown link, or from holding a marker.
var urlEscapes = strings.NewReplacer(" ", "%20", "\t", "%09", "\n", "%0A", "\r", "%0D", "(", "%28", ")", "%29", "<", "%3C", ">", "%3E", "`", "%60")

// anyMarker finds every marker of the engine, those of the block itself included.
var anyMarker = regexp.MustCompile(`(?i)ai-harness:`)

// maxSafeName is how many bytes of a name the block shows.
const maxSafeName = 100

// safeName is a name from the platform, the repository or a person, safe inside a code span of the block: one
// line, clipped, with no backtick and no marker.
func safeName(name string) string { return safeText(name, maxSafeName) }

// safeText is safeName for a text of at most limit bytes, such as the platform's reason for a refusal.
func safeText(text string, limit int) string {
	text = truncate(strings.ReplaceAll(oneLine(text), "`", "'"), limit)
	return anyMarker.ReplaceAllStringFunc(text, func(m string) string { return m + " " })
}
