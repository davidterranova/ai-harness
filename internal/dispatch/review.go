package dispatch

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/optin"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

var (
	verdictLine = regexp.MustCompile(`(?mi)^VERDICT:\s*(approve|changes)\b.*$`)
	closesIssue = nextactions.ClosesIssue
)

// LinkedIssue returns the ticket a pull request implements: from its ai/<n>-… branch, or from a
// "Closes #n" in its description.
func LinkedIssue(pr forge.PullRequest) (int64, bool) { return nextactions.LinkedIssue(pr) }

// pullForIssue finds the open pull request that implements a ticket.
func (s *Service) pullForIssue(ctx context.Context, number int64) (forge.PullRequest, error) {
	prs, err := s.T.ListPullRequests(ctx)
	if err != nil {
		return forge.PullRequest{}, err
	}
	for _, pr := range prs {
		if n, ok := LinkedIssue(pr); ok && n == number {
			return pr, nil
		}
	}
	return forge.PullRequest{}, fmt.Errorf("pull request for #%d: %w", number, forge.ErrNotFound)
}

// Ticket returns the ticket a number stands for: the number itself, or for a pull request the
// ticket it implements.
func (s *Service) Ticket(ctx context.Context, number int64) (int64, error) {
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return 0, err
	}
	if !is.IsPull {
		return number, nil
	}
	prs, err := s.T.ListPullRequests(ctx)
	if err != nil {
		return 0, err
	}
	for _, pr := range prs {
		if pr.Number == number {
			if n, ok := LinkedIssue(pr); ok {
				return n, nil
			}
		}
	}
	return 0, fmt.Errorf("pull request #%d is not linked to a ticket: %w", number, forge.ErrNotFound)
}

// nothingToReview reports whether the reviewer must not start: the ticket has no linked pull
// request, or the engine already said so for this entry and nobody asked `/ai retry` since. notice is
// what the job then posts, "" when it said so already; it touches no label: this is not a failed run.
func (s *Service) nothingToReview(ctx context.Context, number, entry int64, comments []forge.Comment) (wait bool, notice string, err error) {
	marker := fmt.Sprintf(noPRMarker, entry)
	var noticed, retried int64 // id of the latest notice, and of the latest retry after it
	for _, c := range comments {
		if c.Author != s.Bot {
			continue
		}
		if strings.Contains(c.Body, marker) && c.ID > noticed {
			noticed = c.ID
		}
	}
	for _, c := range comments {
		if c.Author == s.Bot && c.ID > noticed && strings.Contains(c.Body, retryMarker) {
			retried = c.ID
		}
	}
	if noticed != 0 && retried == 0 {
		return true, "", nil // said so already; `/ai retry` starts the reviewer once a pull request exists
	}
	if _, err := s.pullForIssue(ctx, number); err == nil {
		return false, "", nil
	} else if !errors.Is(err, forge.ErrNotFound) {
		return false, "", err
	}
	return true, fmt.Sprintf("**ai-harness**: there is nothing to review yet: no pull request is linked to this ticket. Open one whose description says `Closes #%d` (or whose branch is `ai/%d-…`), then comment `/ai retry` to start the reviewer.\n\n%s", number, number, marker), nil
}

// askedConflict is an open question of `/ai resolve-conflicts` on a pull request the platform reports as
// conflicting, but whose head or base moved since the last merge that is known to conflict. Gitea reports
// a conflict check that runs or that failed the same way, so only a trial merge tells (conflictStays).
type askedConflict struct {
	question forge.Comment
	trigger  autoTrigger
}

// conflictAsked reports whether the reviewer must wait for the answer to a question of
// `/ai resolve-conflicts` (#786): the question is about the ticket's pull request, no later push of the
// engine merged the base, no later run found the branch up to date and nobody asked `/ai retry` since, and
// the pull request still conflicts. A merge state the platform does not give holds nothing back. moved is
// set, and wait is not, when the conflict must be confirmed first. It only reads.
func (s *Service) conflictAsked(ctx context.Context, number int64, comments []forge.Comment) (wait bool, moved *askedConflict, err error) {
	var question forge.Comment // the latest one, or the report that ended it
	var retried int64
	for _, c := range comments {
		if c.Author != s.Bot {
			continue
		}
		if resolveQuestionRe.MatchString(c.Body) && c.ID > question.ID {
			question = c
		}
		if strings.Contains(c.Body, retryMarker) {
			retried = max(retried, c.ID)
		}
	}
	if question.ID == 0 || retried > question.ID {
		return false, nil, nil
	}
	m := resolveQuestionRe.FindStringSubmatch(question.Body)
	over, askedHead, askedTip := m[2] != "", m[3], m[4]
	if over {
		return false, nil, nil
	}
	pushes := readCIFixHistory(comments, s.Bot, number).pushes
	if slices.ContainsFunc(pushes, func(p enginePush) bool { return p.comment > question.ID }) {
		return false, nil, nil
	}
	pr, err := s.pullForIssue(ctx, number)
	if err != nil {
		return false, nil, err
	}
	if m[1] != fmt.Sprint(pr.Number) {
		return false, nil, nil
	}
	if st, err := s.trunkMergeState(ctx, pr.Number); err != nil || st != forge.MergeConflict {
		return false, nil, err
	}
	head, err := s.T.BranchHead(ctx, pr.Head)
	if err != nil && !errors.Is(err, forge.ErrNotFound) {
		return false, nil, fmt.Errorf("read the branch %s: %w", pr.Head, err)
	}
	tip, err := s.T.BranchHead(ctx, pr.Base)
	if err != nil {
		return false, nil, fmt.Errorf("read the branch %s: %w", pr.Base, err)
	}
	if head != "" && strings.EqualFold(askedHead, head) && strings.EqualFold(askedTip, tip) {
		return true, nil, nil
	}
	return false, &askedConflict{question: question, trigger: autoTrigger{pull: pr.Number, head: pr.Head, base: pr.Base, tip: strings.ToLower(tip)}}, nil
}

// conflictStays makes the trial merge that a moved head or base needs, in the job's checkout. When it
// conflicts, the question's mark takes the new head and tip, so that the queue pass and the label
// needs/you, which have no checkout, hold the review too, and no other job starts for them. The tip was
// read before the merge fetched the base, so a base that moved in between is checked again.
func (s *Service) conflictStays(ctx context.Context, number int64, c askedConflict) (bool, error) {
	conflicts, err := s.trialMerge(ctx, s.States.Work, c.trigger)
	if err != nil || len(conflicts) == 0 {
		return false, err
	}
	head, err := s.States.Work.HeadCommit(ctx) // the head the trial merge was made on
	if err != nil {
		return false, fmt.Errorf("read the head of %s: %w", c.trigger.head, err)
	}
	body := resolveQuestionRe.ReplaceAllLiteralString(c.question.Body, fmt.Sprintf(resolveQuestionFmt, c.trigger.pull, strings.ToLower(head), c.trigger.tip))
	if body != c.question.Body {
		if err := s.T.EditComment(ctx, c.question.ID, body); err != nil {
			return false, fmt.Errorf("record the conflicting head of pull request #%d: %w", c.trigger.pull, err)
		}
	}
	s.Log.Info("review held: the pull request still conflicts, and a question of /ai resolve-conflicts is open", "issue", number, "pull", c.trigger.pull, "head", head, "tip", c.trigger.tip, "conflicts", conflicts)
	return true, nil
}

// reviewBodyLimit is how much of one review the implementer's next round gets. A review holds a
// scorecard and labelled comments, and its blocking comments come first, so the cut drops the least.
const reviewBodyLimit = 12000

// reviewFeedback is the conversation of the ticket's pull request, for an implementer round that
// follows a review: its latest 12 entries, each cut, as a thread section that fit shortens second
// (A-1), oldest entries first. It renders as nothing when there is no entry.
func (s *Service) reviewFeedback(ctx context.Context, pr forge.PullRequest) (section, error) {
	reviews, err := s.T.ListReviews(ctx, pr.Number)
	if err != nil {
		return section{}, err
	}
	comments, err := s.T.ListComments(ctx, pr.Number)
	if err != nil {
		return section{}, err
	}
	// Each entry is whole, with its own cut: its header and reviewBodyLimit of a review, commentLimit
	// of a comment. The thread cuts it, so the cut is noted and the whole entry is in the part's
	// full-text file (#466, A-2).
	type entry struct {
		at   time.Time
		text string
		cap  int
	}
	var entries []entry
	for _, r := range reviews {
		if strings.TrimSpace(r.Body) == "" {
			continue
		}
		head := fmt.Sprintf("**Review by %s (%s)**:\n", r.Author, r.State)
		entries = append(entries, entry{r.SubmittedAt, head + r.Body, len(head) + reviewBodyLimit})
	}
	for _, c := range comments {
		body := strings.TrimSpace(replyMarker.ReplaceAllString(nextactions.Strip(c.Body), ""))
		if body != "" {
			head := fmt.Sprintf("**%s** on the pull request: ", c.Author)
			entries = append(entries, entry{c.CreatedAt, head + body, len(head) + commentLimit})
		}
	}
	// Oldest first, so the 12-entry cap and a cut of the thread both drop the oldest entries, and
	// the latest review comes last. Stable, so entries at the same time keep reviews before comments.
	slices.SortStableFunc(entries, func(a, b entry) int { return a.at.Compare(b.at) })
	if n := len(entries); n > 12 {
		entries = entries[n-12:]
	}
	parts := make([]string, len(entries))
	caps := make([]int, len(entries))
	for i, e := range entries {
		parts[i], caps[i] = e.text, e.cap
	}
	head := fmt.Sprintf("\n## Feedback on pull request #%d (`%s`)\n\nAddress it on the same branch; the latest review comes last.\n\n", pr.Number, pr.Head)
	sec := threadOf(reviewFeedbackPart, rankReviewFeedback, head, parts, noLimit, noLimit, "\n")
	sec.caps = caps
	return sec, nil
}

// review runs a reviewing agent on the ticket's pull request and posts its verdict.
func (r *stateRun) review(ctx context.Context) error {
	s, number := r.s, r.is.Number
	pr, err := s.pullForIssue(ctx, number)
	if err != nil {
		return fmt.Errorf("nothing to review: %w", err)
	}
	if _, err := s.States.Work.PrepareBranch(ctx, pr.Head, pr.Base); err != nil {
		return err
	}
	ctx = WithBase(ctx, pr.Base)
	// The commit checked out is the one the review looks at, even when the branch moves during the run.
	reviewed, err := s.States.Work.HeadCommit(ctx)
	if err != nil {
		return fmt.Errorf("read the commit under review: %w", err)
	}
	in, err := r.gatherReview(ctx, pr, reviewed)
	if err != nil {
		return err
	}
	t, rounds, roundCap, parent, fixable := in.task, in.round, in.cap, in.parent, in.fixable
	if fixable {
		if err := s.requireParentBranch(ctx, number, pr.Head); err != nil {
			return err
		}
	}
	res, err := s.runAgent(ctx, number, r.agent, t, r.resumeGate(), "")
	r.add(res)
	if err != nil {
		return err
	}
	if err := s.States.Work.Discard(ctx); err != nil { // a reviewer changes nothing that is kept
		return err
	}
	if err := r.checkStopped(ctx); err != nil {
		return err
	}
	m := verdictLine.FindStringSubmatch(res.Text)
	if m == nil {
		return &reportError{"the reviewer did not end with a VERDICT: approve or VERDICT: changes line"}
	}
	verdict := strings.ToLower(m[1])
	tldr, rest := commentTLDR(res.Text, func(p []string) {
		s.Log.Warn("the report's TLDR is not used", "issue", number, "agent", r.agent.Name, "problems", strings.Join(p, " "))
	})
	body := strings.TrimSpace(verdictLine.ReplaceAllString(rest, ""))

	// The ticket's status, not the review state, sends the work back. Gitea refuses "request changes"
	// from a pull request's own author, which the bot is when the implementer opened it.
	state := forge.ReviewComment
	head, merger := approveHeading, "for a human to approve and merge."
	if verdict == "approve" && s.saysEngineMerges(ctx, number) {
		head = approveAutoHeading
		merger = "until the engine merges the pull request by itself, once its conditions hold (`autonomy: auto`)."
	}
	if verdict == "changes" {
		if pr.Author != s.Bot {
			state = forge.ReviewRequestChanges
		}
		head = fmt.Sprintf("%s (round %d of %d).", changesHeading, rounds, roundCap)
	}
	// A fix part holds the blocking code findings. Without any blocking finding the engine can read, it
	// holds the review's text whole; only when every finding it read is about the pull request does the
	// ticket go back as before.
	about, code := splitBlocking(body)
	fix := fixable && verdict == "changes" && rounds < roundCap && (len(code) > 0 || len(about) == 0)
	// The review is folded as a report comment (#602 TD-5): the heading leads, the marker and the closing
	// stay after "Full report".
	view := reportView{Lead: head, TLDR: tldr, Full: "\n\n" + body}
	var entry int64
	if verdict == "changes" {
		// Every review that requests changes carries the marker, the one at the cap included: a grant of
		// more rounds (`/ai retry --rounds`) acts on that review (findReview).
		events, err := s.T.LabelEvents(ctx, number)
		if err != nil {
			return fmt.Errorf("label events of #%d: %w", number, err)
		}
		entry = entryID(events, r.state.Label)
		view.Tail += "\n\n" + fmt.Sprintf(reviewMarkerFmt, number, entry, rounds, reviewed)
	}
	view.Tail += "\n\n" + r.closing(usage.OK)
	if err := s.T.CreateReview(ctx, pr.Number, state, foldReport(view, reportLimit)); err != nil {
		return fmt.Errorf("post the review: %w", err)
	}
	// Recorded at once, in a comment of its own: a failure later in the run keeps the round counted.
	event := reviewEvent{Kind: reviewEventApprove, Head: reviewed} // the head whose review is no longer due (TD-5)
	if verdict == "changes" {
		event = reviewEvent{Kind: reviewEventChanges, Round: rounds, Cap: roundCap}
	}
	if _, err := s.recordReviewEvent(ctx, number, event); err != nil {
		return err
	}

	var next, stopMarker string
	switch {
	case verdict == "approve":
		s.setAgentLabel(ctx, number, "")
		next = "No blocking issue found: the ticket stays in **" + r.state.Column + "** " + merger
	case rounds >= roundCap:
		s.setAgentLabel(ctx, number, labelNeedsInput)
		hint := r.stopHint(ctx)
		next = stopMessage(rounds, roundCap, r.state.Column, hint)
		stopMarker = hint.Marker(number, entry)
	case fix:
		if next, err = r.openFixPart(ctx, pr, entry); err != nil {
			return err
		}
	default:
		if parent {
			// This branch is the rework of the parent pull request: either every blocking finding is
			// tagged `[pull-request]`, or the workflow has no fix part (below feature@8). The counts
			// are logged to tell the two apart.
			s.Log.Info("parent pull request review classified", "issue", number, "about_pull_request", len(about), "code", len(code))
		}
		back := r.nextState()
		if back == nil {
			s.setAgentLabel(ctx, number, labelNeedsInput)
			next = "Changes requested, but the workflow gives the reviewer no state to send the ticket back to: over to a human."
			break
		}
		if err := s.setStatus(ctx, number, back.Label); err != nil {
			return err
		}
		s.setAgentLabel(ctx, number, "")
		next = "Changes requested: the ticket goes back to **" + back.Column + "** and the implementer addresses the review on the same branch."
	}
	summary := r.ending(fmt.Sprintf("🔎 **The `%s` agent reviewed %s.**\n\n%s", r.agent.Name, pr.URL, next), "", r.closing(usage.OK))
	if stopMarker != "" {
		// The block of the ticket and of its pull requests reads the stop from the run comment, so the
		// comment holds the marker before finishRun builds them.
		summary.Tail += "\n" + stopMarker
		if err := s.T.EditComment(ctx, r.claim.ID, summary.with(r.gate.checkNotes(), maxCommentBody)); err != nil {
			return fmt.Errorf("record the stop at the review round cap on #%d: %w", number, err)
		}
	}
	return r.finish(ctx, summary)
}

// reviewInputs is what a review round is built from: its task, its number and cap, and whether the
// pull request is the ticket's own parent branch (parent) on which a fix part can open (fixable).
type reviewInputs struct {
	task            task
	round, cap      int
	parent, fixable bool
}

// gatherReview gathers a review round's inputs with reviewed checked out: the checks report, the round
// count, the previous review and the round mode, the technical design and the whole-feature section.
// The real run and a replay (Service.ReplayRequest) both build their task here, so they match (FR-7).
func (r *stateRun) gatherReview(ctx context.Context, pr forge.PullRequest, reviewed string) (reviewInputs, error) {
	s, number := r.s, r.is.Number
	checks, err := r.checkReport(ctx)
	if err != nil {
		return reviewInputs{}, err
	}
	// One number feeds the task, the heading, the review marker (the fix part's title) and the stop
	// message, and the cap in force bounds them all (plan, Inc 4: after the cap the ticket waits for a
	// human). It is read before the run, so the task and the heading cannot differ (A-12).
	st, err := s.reviewCount(ctx, number, r.comments)
	if err != nil {
		return reviewInputs{}, err
	}
	in := reviewInputs{round: st.Round(), cap: st.Cap}
	rr := reviewRound{Round: in.round, Cap: in.cap, Head: reviewed}
	prev, found, err := s.previousReview(ctx, pr, number)
	if err != nil {
		return reviewInputs{}, err
	}
	var prevID int64
	if found {
		rr.Prev, prevID = &prev, prev.ID
	}
	rr.Mode, rr.Reason = s.roundMode(ctx, number, pr, rr.Prev, reviewed)
	s.Log.Info("review round", "issue", number, "agent", r.agent.Name, "round", in.round, "cap", in.cap, "mode", rr.Mode, "reason", rr.Reason, "previous_review", prevID)
	in.task = ReviewTask(s.Repo, r.is, pr, checks, rr).and(s.technicalDesign(ctx, r.is.Body)...).and(s.optInSection(ctx, number, pr)...).and(s.ciHandoffSections(ctx, number, pr)...)
	if own, ok, err := s.ownParentBranch(ctx, number, r.w); err != nil {
		return reviewInputs{}, err
	} else if ok && own == pr.Head {
		in.task = in.task.and(fixed(wholeFeaturePart, "", wholeFeatureTask))
		in.parent = true
		_, in.fixable = r.w.FixPartTarget(r.state)
	}
	in.task = in.task.and(s.ciFailureTask(ctx, number, reviewed, ciOfReview, &pr)...)
	return in, nil
}

// stopHint is what the stop at the cap suggests: k more rounds, and a budget when the ticket is close
// to its own. A spend that cannot be read is logged and leaves the budget out: the hint only chooses
// what the message suggests.
func (r *stateRun) stopHint(ctx context.Context) nextactions.ReviewStop {
	s, k := r.s, r.s.suggestedRounds()
	if r.budget <= 0 {
		return nextactions.ReviewStop{Rounds: k}
	}
	sp, err := s.spendOf(ctx, r.is.Number, r.comments)
	if err != nil {
		s.Log.Warn("cannot read the spend for the hint of the stop at the review round cap", "issue", r.is.Number, "error", err)
		return nextactions.ReviewStop{Rounds: k}
	}
	return s.roundsHint(r.budget, sp, k)
}

// stopMessage is the line of the reviewer's report when the round at the cap requested changes. It
// keeps legacyStopPhrase, which a grant looks for on a ticket that has no review count record.
func stopMessage(round, roundCap int, column string, hint nextactions.ReviewStop) string {
	msg := fmt.Sprintf("%s %d of %d: the ticket stays in **%s** for a human. To have the implementer fix this review's findings without a new review, comment `%s`: the reviewer and the implementer then go on for up to %s.",
		legacyStopPhrase, round, roundCap, column, hint.Command(), plural(hint.Rounds, "more round", "more rounds"))
	if hint.RaiseCeiling {
		msg += " " + nextactions.RaiseCeilingAdvice
	}
	return msg + " Or merge it, fix it by hand, or comment `/ai fix <what to do>`: it opens one more fix round and starts the review count again."
}

// openFixPart opens the fix part for the review just posted and moves the ticket to Split. It returns
// the summary's line about it. When another job already claimed the round, it only says so.
func (r *stateRun) openFixPart(ctx context.Context, pr forge.PullRequest, entry int64) (string, error) {
	s, number := r.s, r.is.Number
	rv, err := s.findReview(ctx, pr.Number, number, entry)
	if err != nil {
		return "", err
	}
	commit := s.reviewFixCommit(rv, pr, number, entry)
	won, err := s.claimFixRound(ctx, number, entry, sourceReview, rv.ID, commit)
	if err != nil {
		return "", err
	}
	if !won {
		s.setAgentLabel(ctx, number, "") // the other job leaves this run's ai/working on (FR-8 of #743)
		return "Changes requested: another job is already opening the fix part for this review.", nil
	}
	src := fixSourceOf(rv, pr)
	src.Commit = commit
	part, err := s.finishFixRound(ctx, r.is, r.w, r.state, pr.Head, entry, src)
	if err != nil {
		return "", err
	}
	to, _ := r.w.FixPartTarget(r.state)
	return fixSummary(part, src, to), nil
}

// checkReport runs every project check on the checked-out branch and reports each result, so the
// reviewer judges from evidence instead of the implementer's word, and does not run them again. A failed
// check runs a second time only when that leaves ResumeReserve for the reviewer (#845, FR-13). A check the
// job deadline stopped at its first run ends the run with a *jobDeadlineError.
func (r *stateRun) checkReport(ctx context.Context) (string, error) {
	if len(r.s.States.Project.Checks) == 0 {
		return "The repository defines no checks.", nil
	}
	p := r.checkPass()
	p.all, p.margin = true, ResumeReserve
	outcomes, _, err := r.s.runPass(ctx, p)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("The engine ran the repository's checks on this branch:\n\n")
	for _, o := range outcomes {
		b.WriteString(reportCheck(o))
	}
	return b.String(), nil
}

// reportCheck is the entry of one check in the reviewer's task, with the output of its failure (TD-13 of #842).
func reportCheck(o checkOutcome) string {
	if o.err == nil {
		return fmt.Sprintf("- `%s`: passed\n", o.Command)
	}
	result := "**failed**"
	switch {
	case o.Unstable:
		result = "**passed, unstable**. It failed, then passed when the engine ran it again on the same files: this is no blocking finding by itself. Its failure"
	case o.Unconfirmed != "":
		result = fmt.Sprintf("**failed, not confirmed**: %s. Its failure", nextactions.UnconfirmedReason(o.Unconfirmed))
	}
	out := tail(o.out, 3000)
	fence := codeFence(out)
	return fmt.Sprintf("- `%s`: %s (%v)\n\n%s\n%s\n%s\n", o.Command, result, o.err, fence, out, fence)
}

// approveHeading starts the review of an approval, and approveAutoHeading the one of a part that the engine
// merges (engineMerges).
const (
	approveHeading     = aiReviewHeading + " no blocking issue found.** A human still approves and merges."
	approveAutoHeading = aiReviewHeading + " no blocking issue found.** The engine merges the pull request once its conditions hold."
)

// ReviewTask is the prompt of a review round: the round and its cap (FR-1), where to see the change,
// and in a later round the previous review (FR-6). The pull request description, the previous review
// and the ticket body are cut in the order of A-1; the instructions and the checks report never are.
func ReviewTask(repo string, is forge.Issue, pr forge.PullRequest, checks string, rr reviewRound) task {
	t := task{
		fixed(instructionsPart, "", fmt.Sprintf("This is review round %d of %d.\n\nReview pull request #%d of the repository %s: branch `%s` into `%s`. The branch is checked out in the current directory; %s\n\n",
			rr.Round, rr.Cap, pr.Number, repo, pr.Head, pr.Base, changeInstructions(pr, rr))),
		clipped(ticketBodyPart, rankTicketBody, fmt.Sprintf("## Ticket #%d: %s\n\n", is.Number, is.Title), taskDescription(is.Body), noLimit, "\n\n"),
		clipped(descriptionPart, rankDescription, "## Pull request description\n\n", nextactions.Strip(pr.Body), noLimit, "\n\n"),
		fixed(checksPart, "", "## Checks\n\n"+checks+"\n"),
	}
	if rr.Prev != nil {
		t = t.and(previousReviewSection(*rr.Prev))
	}
	return t
}

// optInSection is the reviewer's fixed section "Opt-in test suites": the suites of the default
// branch's rules that apply to the pull request and have no record (optin.Due, TD-8 of #510), each
// with its command. Records count only in the description of a pull request the harness opened. It
// is nothing when there are no rules or no suite is due; a listing that cannot be read is logged and
// leaves the section out, so the review still runs.
func (s *Service) optInSection(ctx context.Context, issue int64, pr forge.PullRequest) []section {
	var rules []optin.Suite
	if s.States != nil {
		rules = s.States.Project.OptInTests
	}
	if len(rules) == 0 {
		return nil
	}
	files, err := s.T.ListPullRequestFiles(ctx, pr.Number)
	if err != nil {
		s.Log.Warn("cannot list the changed files for the opt-in test suites of the review", "issue", issue, "pull", pr.Number, "error", err)
		return nil
	}
	var records []optin.Record
	if strings.EqualFold(pr.Author, s.Bot) {
		records = nextactions.Records(pr.Body)
	}
	due := optin.Due(rules, files, records)
	if len(due) == 0 {
		return nil
	}
	return []section{fixed(optInPart, "", optInText(due))}
}

// optInText writes the section of optInSection for the due suites.
func optInText(due []optin.Pending) string {
	var b strings.Builder
	b.WriteString("\n## Opt-in test suites\n\nThese opt-in test suites of the repository apply to this pull request, and nobody has recorded them as run or dismissed. The person who merges runs them; you are not expected to. Name each of them, with its command, in one `note` comment, which never blocks, and write no `PROBLEM:` line for them.")
	if due[0].Incomplete {
		b.WriteString(" The changed files could not all be read, so every suite is listed.")
	}
	b.WriteString("\n\n")
	for _, p := range due {
		fmt.Fprintf(&b, "- `%s`: `%s`\n", p.Name, p.Command)
	}
	return b.String()
}

// Rework sends a ticket in review back to the implementer when a human asked for changes, by an
// "/ai fix" command or a review requesting changes submitted after the ticket entered review. It
// returns whether it moved the ticket.
func (s *Service) Rework(ctx context.Context, number int64) (bool, error) {
	s.enter(stepRework)
	ctx, closeTexts := s.openTexts(ctx) // the full texts of every agent call of the run (#466)
	defer closeTexts()
	if s.States == nil || s.Paused {
		return false, nil
	}
	is, err := s.T.GetIssue(ctx, number)
	if err != nil || !is.Open {
		return false, err
	}
	w, state, ok := s.currentState(is)
	if !ok {
		return false, nil
	}
	back, ok := w.ReworkTarget(state)
	if !ok {
		return false, nil
	}
	pr, err := s.pullForIssue(ctx, number)
	if errors.Is(err, forge.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	events, err := s.T.LabelEvents(ctx, number)
	if err != nil {
		return false, err
	}
	entered := entryTime(events, state.Label)
	reviews, err := s.T.ListReviews(ctx, pr.Number)
	if err != nil {
		return false, err
	}
	for _, rv := range reviews {
		if rv.State != forge.ReviewRequestChanges || rv.Author == s.Bot || !rv.SubmittedAt.After(entered) {
			continue
		}
		allowed, err := s.mayCommand(ctx, rv.Author)
		if err != nil {
			return false, err
		}
		if !allowed {
			continue
		}
		parent, fixable, err := s.fixablePull(ctx, number, w, state, pr)
		if err != nil {
			return false, err
		}
		if fixable {
			moved, err := s.reviewFixPart(ctx, is, w, state, parent, pr, entryID(events, state.Label), entered, rv)
			if err != nil || moved {
				return moved, err
			}
			continue
		}
		if err := s.setStatus(ctx, number, back.Label); err != nil {
			return false, err
		}
		// The ticket moved: the comment that says so is posted even when the restart record fails.
		_, restartErr := s.recordReviewEvent(ctx, number, reviewEvent{Kind: reviewEventRestart, Author: rv.Author, Source: sourceReview, ID: rv.ID})
		_, err = s.T.Comment(ctx, number, fmt.Sprintf("**ai-harness**: @%s requested changes on %s; the ticket goes back to **%s** for the implementer.", rv.Author, pr.URL, back.Column))
		return true, errors.Join(restartErr, err)
	}
	return false, nil
}

// reviewFixPart opens a fix part from a person's request-changes review of the parent pull request,
// instead of sending the ticket back to In Progress. It reports whether the ticket moved. When a fix
// round is already open for this stay in review, it does nothing for the round's own review, and says
// once that the other review is not in it.
func (s *Service) reviewFixPart(ctx context.Context, is forge.Issue, w workflow.Workflow, state workflow.State, parent string, pr forge.PullRequest, entry int64, entered time.Time, rv forge.Review) (bool, error) {
	n := is.Number
	comments, err := s.T.ListComments(ctx, n)
	if err != nil {
		return false, fmt.Errorf("list comments of #%d: %w", n, err)
	}
	if _, kind, id, open := fixRoundClaim(comments, s.Bot, n, entry); open {
		if kind == sourceReview && id == rv.ID {
			return false, nil // its round is open; `/ai retry` finishes it
		}
		return false, s.noteFixRoundOpen(ctx, n, entry, fixSource{Kind: sourceReview, ID: rv.ID, Author: rv.Author})
	}
	build := func() (fixSource, error) { return s.humanReviewSource(ctx, rv, pr, entered) }
	part, src, won, err := s.openHumanFix(ctx, is, w, state, parent, entry, sourceReview, rv.ID, s.reviewFixCommit(rv, pr, n, entry), build)
	switch {
	case err != nil:
		return false, err
	case !won:
		return false, s.noteFixRoundOpen(ctx, n, entry, fixSource{Kind: sourceReview, ID: rv.ID, Author: rv.Author})
	case part.Number == 0:
		return true, nil // the failure is on the ticket
	}
	// The part is open: a person's request starts the review count again (FR-5).
	restartErr := s.recordHumanRestart(ctx, n, src)
	to, _ := w.FixPartTarget(state)
	_, err = s.T.Comment(ctx, n, fmt.Sprintf("**ai-harness**: @%s requested changes on %s. %s", rv.Author, pr.URL, fixSummary(part, src, to)))
	return true, errors.Join(restartErr, err)
}

func entryTime(events []forge.LabelEvent, label string) (t time.Time) {
	var id int64
	for _, e := range events {
		if e.Added && e.Label == label && e.ID > id {
			id, t = e.ID, e.CreatedAt
		}
	}
	return t
}

// fix handles "/ai fix <what to do>": it sends the ticket (or the ticket a pull request implements)
// back to the implementer, whose next round reads the command with the rest of the conversation.
// In refinement and architecture it runs the state's agent again instead (planAgain), and in the
// split state it only says where the work is (splitReply).
// retry runs the ticket's current state agent again, after a failure or to start over. The
// acknowledgement on the ticket carries retryMarker, which makes the agent due (Service.due).
func (s *Service) retry(ctx context.Context, number int64, cmd Command) error {
	const noWorkflow = "`/ai retry` needs a repository with a workflow (`.ai-harness/project.yaml`)."
	ticket, err := s.Ticket(ctx, number)
	if err != nil {
		if s.States == nil {
			return s.refuse(ctx, number, cmd, noWorkflow)
		}
		return s.refuse(ctx, number, cmd, "This pull request is not linked to a ticket, so there is nothing to retry.")
	}
	is, err := s.T.GetIssue(ctx, ticket)
	if err != nil {
		return err
	}
	// A deferred run needs no workflow status: an `/ai ask` on an issue is deferred in any repository,
	// and its deferral comment offers `/ai retry` (FR-11). `--rounds` is a grant of the state, below.
	if cmd.Override.Rounds == 0 {
		if handled, err := s.retryDeferred(ctx, number, is, cmd); handled || err != nil {
			return err
		}
	}
	if s.States == nil {
		return s.refuse(ctx, number, cmd, noWorkflow)
	}
	w, state, ok := s.currentState(is)
	switch {
	case !ok:
		return s.refuse(ctx, number, cmd, fmt.Sprintf("Ticket #%d has no workflow status yet, so there is nothing to retry.", ticket))
	case cmd.Override.Rounds > 0:
		return s.grant(ctx, number, cmd, is, w, state)
	}
	switch {
	case state.OnEnter == nil:
		return s.refuse(ctx, number, cmd, fmt.Sprintf("No agent runs in **%s**, where ticket #%d is, so there is nothing to retry.", state.Column, ticket))
	case is.HasLabel(labelPaused):
		return s.refuse(ctx, number, cmd, fmt.Sprintf("Ticket #%d is paused: `/ai resume` it first.", ticket))
	case is.HasLabel(labelWorking):
		return s.refuse(ctx, number, cmd, fmt.Sprintf("An agent is already working on ticket #%d.", ticket))
	}
	ack := fmt.Sprintf("🔁 Running the `%s` agent again in **%s**.", state.OnEnter.Agent, state.Column)
	note := cmd.Override.note(state.OnEnter.Agent, cmd)
	if ticket == number {
		return s.replyNext(ctx, number, cmd, ack+"\n\n"+retryMarker+note, ticket, false)
	}
	if _, err := s.T.Comment(ctx, ticket, fmt.Sprintf("%s @%s asked for it on #%d.\n\n%s%s", ack, cmd.Author, number, retryMarker, note)); err != nil {
		return err
	}
	return s.replyNext(ctx, number, cmd, fmt.Sprintf("🔁 Running the `%s` agent again on ticket #%d.", state.OnEnter.Agent, ticket), ticket, false)
}

// retryDeferred handles `/ai retry` on a ticket with a pending deferral (FR-11): the ticket's runs in
// this job pass the gate, and the deferred run starts now. A state run or fix round is made due by the
// retry marker; a deferred command runs again at the end of HandleIssue, not the state agent (TD-5).
// If the run stops on the limit again, it is deferred anew (EC-6). It reports whether the ticket had
// a pending deferral.
func (s *Service) retryDeferred(ctx context.Context, number int64, is forge.Issue, cmd Command) (bool, error) {
	ticket := is.Number
	comments, err := s.T.ListComments(ctx, ticket)
	if err != nil {
		return false, fmt.Errorf("list comments of #%d: %w", ticket, err)
	}
	entry, err := s.stateEntry(ctx, is)
	if err != nil {
		return false, err
	}
	// A state run or fix round deferred in an earlier stay never runs again (EC-8): not pending.
	d, ok := pendingDeferral(comments, s.Bot, ticket, entry)
	if !ok {
		return false, nil
	}
	if is.HasLabel(labelPaused) {
		return true, s.refuse(ctx, number, cmd, fmt.Sprintf("Ticket #%d is paused: `/ai resume` it first.", ticket))
	}
	if s.heldByOther(is) { // only this job would pass the gate, and the run would be held in it
		return true, s.refuse(ctx, number, cmd, fmt.Sprintf("An agent is already working on ticket #%d.", ticket))
	}
	if s.retried == nil {
		s.retried = map[int64]bool{}
	}
	s.retried[ticket] = true
	s.Log.Info("deferred run retried before the reset", "issue", ticket, "agent", d.agent, "kind", d.kind, "until", d.until.UTC().Format(time.RFC3339), "author", cmd.Author)
	ack := fmt.Sprintf("🔁 Running the deferred `%s` run now, without waiting for the usage limit to reset.", d.agent)
	marker := retryMarker
	o := cmd.Override
	if d.command() {
		ack = fmt.Sprintf("🔁 Running the deferred `/ai %s` now, without waiting for the usage limit to reset.", d.verb)
		marker = "" // the command runs again, not the state's agent (TD-5)
		if o.forRun() {
			// The command runs with its own flags (deferredCommand): record no override for the agent.
			ack += " It keeps its own flags: `--model` and `--effort` of this `/ai retry` do not apply to it."
			o.Model, o.Effort = "", ""
		}
	}
	note := o.note(d.agent, cmd)
	if ticket == number {
		return true, s.replyNext(ctx, number, cmd, strings.TrimSpace(ack+"\n\n"+marker+note), ticket, false)
	}
	if _, err := s.T.Comment(ctx, ticket, strings.TrimSpace(fmt.Sprintf("%s @%s asked for it on #%d.\n\n%s%s", ack, cmd.Author, number, marker, note))); err != nil {
		return true, err
	}
	return true, s.replyNext(ctx, number, cmd, fmt.Sprintf("🔁 Running the deferred run of ticket #%d now.", ticket), ticket, false)
}

func (s *Service) fix(ctx context.Context, number int64, cmd Command) error {
	if s.States == nil {
		return s.refuse(ctx, number, cmd, "`/ai fix` needs a repository with a workflow (`.ai-harness/project.yaml`).")
	}
	ticket, err := s.Ticket(ctx, number)
	if err != nil {
		return s.refuse(ctx, number, cmd, "This pull request is not linked to a ticket, so there is nothing to send back.")
	}
	is, err := s.T.GetIssue(ctx, ticket)
	if err != nil {
		return err
	}
	w, state, ok := s.currentState(is)
	if !ok {
		return s.refuse(ctx, number, cmd, fmt.Sprintf("Ticket #%d has no workflow status yet.", ticket))
	}
	if inSplit(w, state) {
		return s.splitReply(ctx, number, cmd, ticket, "")
	}
	if planner, ok := s.planningAgent(state); ok {
		return s.planAgain(ctx, number, ticket, is, state, planner, cmd)
	}
	if handled, err := s.fixOnParent(ctx, number, cmd, is, w, state); handled || err != nil {
		return err
	}
	back, ok := w.ReworkTarget(state)
	if !ok {
		return s.refuse(ctx, number, cmd, fmt.Sprintf("Ticket #%d is in **%s**, which workflow `%s` does not send back to an agent. `/ai fix` works on tickets in review.", ticket, state.Column, w.Ref()))
	}
	ignored := ignoredOverride(cmd)
	var announced int64
	if back.OnEnter != nil {
		if announced, err = s.announceOverride(ctx, ticket, cmd, back.OnEnter.Agent); err != nil {
			return err
		}
		ignored = ""
	}
	if err := s.setStatus(ctx, ticket, back.Label); err != nil {
		s.withdrawOverride(ctx, announced)
		return err
	}
	// The ticket moved: the reply that says so is posted even when the restart record fails.
	_, restartErr := s.recordReviewEvent(ctx, ticket, reviewEvent{Kind: reviewEventRestart, Author: cmd.Author, Source: sourceComment, ID: cmd.CommentID})
	where := "this ticket"
	if ticket != number {
		where = fmt.Sprintf("ticket #%d", ticket)
	}
	return errors.Join(restartErr, s.replyNext(ctx, number, cmd, fmt.Sprintf("Sent %s back to **%s**: the implementer picks it up with your instructions and the review so far.%s", where, back.Column, ignored), ticket, false))
}

// fixOnParent handles "/ai fix <what>" on a ticket that owns its parent pull request, when the
// workflow opens a fix part from review: the instruction becomes the part's acceptance criterion. It
// reports whether it answered.
func (s *Service) fixOnParent(ctx context.Context, number int64, cmd Command, is forge.Issue, w workflow.Workflow, state workflow.State) (bool, error) {
	ticket := is.Number
	pr, err := s.pullForIssue(ctx, ticket)
	if errors.Is(err, forge.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	parent, fixable, err := s.fixablePull(ctx, ticket, w, state, pr)
	if err != nil || !fixable {
		return false, err
	}
	if strings.TrimSpace(cmd.Args) == "" {
		return true, s.refuse(ctx, number, cmd, "Say what to change after the command, for example `/ai fix closed cards are exported too`.")
	}
	events, err := s.T.LabelEvents(ctx, ticket)
	if err != nil {
		return true, fmt.Errorf("label events of #%d: %w", ticket, err)
	}
	entry := entryID(events, state.Label)
	build := func() (fixSource, error) { return commentSource(cmd.CommentID, cmd.Author, cmd.Args, pr), nil }
	part, src, won, err := s.openHumanFix(ctx, is, w, state, parent, entry, sourceComment, cmd.CommentID, s.headFixCommit(ctx, pr), build)
	switch {
	case err != nil:
		return true, err
	case !won:
		text, err := s.openRoundText(ctx, ticket, entry)
		if err != nil {
			return true, err
		}
		return true, s.refuse(ctx, number, cmd, text)
	case part.Number == 0:
		// The command claimed the round, which failed or was deferred to run later: it was acted on, so
		// the reply carries no refusal marker (FR-8).
		return true, s.replyNext(ctx, number, cmd, fmt.Sprintf("The fix round stopped; the reason is in a comment on #%d. Comment `/ai retry` there once it is fixed.", ticket), ticket, false)
	}
	// The part is open: a person's request starts the review count again (FR-5).
	restartErr := s.recordHumanRestart(ctx, ticket, src)
	to, _ := w.FixPartTarget(state)
	return true, errors.Join(restartErr, s.replyNext(ctx, number, cmd, fixSummary(part, src, to)+ignoredOverride(cmd), ticket, false))
}

// planAgain handles "/ai fix" on a ticket in refinement or architecture: the state's agent (the
// refiner, the architect) runs again, as for `/ai retry`, and reads the instruction in the
// discussion.
func (s *Service) planAgain(ctx context.Context, number, ticket int64, is forge.Issue, state workflow.State, planner agent.Agent, cmd Command) error {
	switch {
	case ticket != number:
		return s.refuse(ctx, number, cmd, fmt.Sprintf("Ticket #%d is in **%s**: comment `/ai fix` on the ticket itself.", ticket, state.Column))
	case strings.TrimSpace(cmd.Args) == "":
		return s.refuse(ctx, number, cmd, "Say what to change after the command, for example `/ai fix closed cards are exported too`.")
	case is.HasLabel(labelPaused):
		return s.refuse(ctx, number, cmd, "This ticket is paused: `/ai resume` it first.")
	case is.HasLabel(labelWorking):
		return s.refuse(ctx, number, cmd, fmt.Sprintf("The %s is already working on this ticket; send your feedback once its report is in.", planner.Name))
	}
	what, marker := "refines this ticket again", ""
	if planner.CanDesign {
		// `/ai fix TD-n: O-m` must name a decision and an option of the current design (FR-12 of #373);
		// refused, it starts no run.
		if why := designSwapRefusal(is.Body, cmd.Args); why != "" {
			s.Log.Info("refused /ai fix TD-n: O-m", "issue", ticket, "author", cmd.Author, "reason", why)
			return s.refuse(ctx, number, cmd, why)
		}
		what = "designs this ticket again"
	} else {
		// The round this answer starts is not challenged (FR-3), and the digest counts the fix after a
		// challenged refinement (FR-29).
		comments, err := s.T.ListComments(ctx, number)
		if err != nil {
			return fmt.Errorf("list comments of #%d: %w", number, err)
		}
		marker = "\n" + fixMarker(lastChallenged(comments, s.Bot, planner.Name))
	}
	return s.replyNext(ctx, number, cmd, fmt.Sprintf("🔁 The %s %s with your instructions.\n\n%s%s%s", planner.Name, what, retryMarker, marker, cmd.Override.note(planner.Name, cmd)), ticket, false)
}
