package dispatch

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// A fix round opens one fix part when the reviewer requests changes on the parent pull request of a
// split ticket. Each step leaves a hidden marker, so a rerun (`/ai retry`) finds what is done:
//   - review: in the AI review's body, so the engine finds the review again (CreateReview returns no ID);
//   - fix-round: on the ticket, the claim of the round for the current stay in In Review; the oldest wins;
//   - fix-commit: in that claim, the commit the request was made on (fixcommit.go);
//   - fix-resume: on the ticket, the claim of one `/ai retry` that finishes a stopped round;
//   - fix-part: in the part's body, so the part of the round is found again;
//   - merge-trunk: in the part's body, when the trunk could not be merged into the parent branch.
const (
	reviewMarkerFmt  = "<!-- ai-harness:review #%d entry=%d round=%d head=%s -->"
	fixRoundFmt      = "<!-- ai-harness:fix-round #%d entry=%d source=%s:%d -->"
	fixBusyFmt       = "<!-- ai-harness:fix-busy #%d entry=%d source=%s:%d -->"
	fixResumeFmt     = "<!-- ai-harness:fix-resume #%d entry=%d retry=%d -->"
	fixPartFmt       = "<!-- ai-harness:fix-part #%d entry=%d -->"
	mergeTrunkMarker = "<!-- ai-harness:merge-trunk -->"
)

var (
	// reviewMarker reads both forms of the review marker: the commit the review looked at (head=, group
	// 4) is missing from a review posted before the engine recorded it.
	reviewMarker = regexp.MustCompile(`<!-- ai-harness:review #(\d+) entry=(\d+) round=(\d+)(?: head=(\S+))? -->`)
	fixRoundTag  = regexp.MustCompile(`<!-- ai-harness:fix-round #(\d+) entry=(\d+) source=(review|comment):(\d+) -->`)
	// headingRound is the round in the heading of an AI review that requested changes.
	headingRound = regexp.MustCompile(`\A🤖 \*\*AI review: changes requested\*\* \(round (\d+) of \d+\)`)
)

// reviewedCommit is the commit a review marker records, in lower case, or "" when the value is not a
// full commit hash: such a value counts as no recorded commit (EC-4) and never reaches git.
func reviewedCommit(value string) string {
	if !gitops.IsCommitHash(value) {
		return ""
	}
	return strings.ToLower(value)
}

// reviewMark is what a review marker records.
type reviewMark struct {
	Ticket, Entry int64
	Round         int
	Head          string // the commit as written; "" when the marker records none
	At            int    // where the marker starts in the body
}

// of reports whether the marker is of this stay of the ticket in review.
func (m reviewMark) of(ticket, entry int64) bool { return m.Ticket == ticket && m.Entry == entry }

// lastReviewMarker reads the last review marker of a review's body, the only one that counts: the engine
// appends its own after the reviewer's text, which may quote another (NFR-3).
func lastReviewMarker(body string) (reviewMark, bool) {
	all := reviewMarker.FindAllStringSubmatchIndex(body, -1)
	if len(all) == 0 {
		return reviewMark{}, false
	}
	loc := all[len(all)-1]
	m := reviewMark{At: loc[0]}
	m.Ticket, _ = strconv.ParseInt(body[loc[2]:loc[3]], 10, 64)
	m.Entry, _ = strconv.ParseInt(body[loc[4]:loc[5]], 10, 64)
	m.Round, _ = strconv.Atoi(body[loc[6]:loc[7]])
	if loc[8] >= 0 {
		m.Head = body[loc[8]:loc[9]]
	}
	return m, true
}

// The kinds of source a fix round is claimed for: a review of the parent pull request (the AI's or a
// person's), or a person's `/ai fix` comment.
const (
	sourceReview  = "review"
	sourceComment = "comment"
)

// fixSource is what a fix part is made from: a review of the parent pull request, or a `/ai fix`.
type fixSource struct {
	Kind     string // sourceReview or sourceComment
	ID       int64  // the review's or the comment's id
	Round    int    // the review round of an AI review; 0 for a person's source
	Author   string // the person who asked; empty for an AI review
	Findings []finding
	// Criteria are the ready-made acceptance criteria of a person's source, each with its link.
	Criteria []string
	URL      string // the review's link, or the pull request's when the platform gives none
	PullURL  string
	// Override is the marker of the `--model` and `--effort` the part's first implementer run takes
	// (partOverrideMarker), from a grant of review rounds; "" for none.
	Override string
	// Commit is the commit of the parent pull request the request was made on.
	Commit fixCommit
}

// human reports whether a person made the source.
func (src fixSource) human() bool { return src.Author != "" }

// count is how many acceptance criteria the source gives.
func (src fixSource) count() int { return len(src.Findings) + len(src.Criteria) }

// title is the fix part's title.
func (src fixSource) title(number int64) string {
	if src.human() {
		return fmt.Sprintf("Changes requested on #%d by @%s", number, src.Author)
	}
	return fmt.Sprintf("Review round %d of #%d: changes requested", src.Round, number)
}

// intro says where the part comes from.
func (src fixSource) intro(branch string) string {
	switch {
	case src.Kind == sourceComment:
		return fmt.Sprintf("@%s asked for a fix on %s. Do what the acceptance criteria say on top of the parent branch `%s`: this part's pull request targets it.", src.Author, src.PullURL, branch)
	case src.human():
		return fmt.Sprintf("@%s requested changes on %s. Address the acceptance criteria below on top of the parent branch `%s`: this part's pull request targets it.", src.Author, src.URL, branch)
	}
	return fmt.Sprintf("The review of %s (round %d) requested changes. Fix the blocking findings below on top of the parent branch `%s`: this part's pull request targets it.", src.PullURL, src.Round, branch)
}

// criterion formats text as one acceptance criterion that ends with a link.
func criterion(text, label, link string) string {
	return fmt.Sprintf("%s [%s](%s)", strings.ReplaceAll(strings.TrimSpace(text), "\n", "\n  "), label, link)
}

// commentSource is the source of a person's `/ai fix <what>`.
func commentSource(id int64, author, instruction string, pr forge.PullRequest) fixSource {
	return fixSource{
		Kind: sourceComment, ID: id, Author: author, URL: pr.URL, PullURL: pr.URL,
		Criteria: []string{criterion(instruction, "asked by @"+author, pr.URL)},
	}
}

// humanReviewSource is the source of a person's request-changes review: its body, and the line
// comments its author made on the pull request since the ticket entered review (TD-4). The line
// comments carry no review id, so the time and the author select them; commands are left out.
func (s *Service) humanReviewSource(ctx context.Context, rv forge.Review, pr forge.PullRequest, since time.Time) (fixSource, error) {
	src := fixSource{Kind: sourceReview, ID: rv.ID, Author: rv.Author, URL: rv.URL, PullURL: pr.URL}
	if src.URL == "" {
		src.URL = pr.URL
	}
	if strings.TrimSpace(rv.Body) != "" {
		src.Criteria = append(src.Criteria, criterion(rv.Body, "Review", src.URL))
	}
	lines, err := s.T.ListLineComments(ctx, pr.Number)
	if err != nil {
		return fixSource{}, fmt.Errorf("list line comments of #%d: %w", pr.Number, err)
	}
	for _, c := range lines {
		if c.Author != rv.Author || !c.CreatedAt.After(since) {
			continue
		}
		if _, _, isCommand := ParseCommand(c.Body); isCommand {
			continue
		}
		where := fmt.Sprintf("`%s:%d`", c.Path, c.Line)
		if c.Line == 0 {
			where = fmt.Sprintf("`%s`", c.Path)
		}
		if c.Outdated {
			where += " (outdated)"
		}
		link := c.URL
		if link == "" {
			link = src.URL
		}
		src.Criteria = append(src.Criteria, criterion(where+": "+c.Body, "Comment", link))
	}
	if len(src.Criteria) == 0 {
		src.Criteria = []string{criterion("Address the changes requested in the review.", "Review", src.URL)}
	}
	return src, nil
}

// fixSourceOf reads the code findings and the round out of a review the engine posted.
func fixSourceOf(rv forge.Review, pr forge.PullRequest) fixSource {
	src := fixSource{Kind: sourceReview, ID: rv.ID, URL: rv.URL, PullURL: pr.URL}
	if src.URL == "" {
		src.URL = pr.URL
	}
	text := rv.Body
	if mark, ok := lastReviewMarker(text); ok {
		src.Round = mark.Round
		text = text[:mark.At]
	} else if m := headingRound.FindStringSubmatch(text); m != nil {
		// A review posted before every review that requests changes carried the marker: the round is
		// in its heading.
		src.Round, _ = strconv.Atoi(m[1])
	}
	_, text = unfoldReport(text) // #602: a folded review reads as the same review in the old layout
	_, src.Findings = splitBlocking(text)
	if len(src.Findings) == 0 {
		// The engine read no blocking finding: the part quotes the review's findings text whole.
		if _, findings, ok := strings.Cut(text, "\n\n"); ok { // the first paragraph is the engine's heading
			text = findings
		}
		text = strings.TrimSpace(text)
		if text == "" {
			text = "Address the changes requested in the review."
		}
		src.Criteria = []string{criterion(clip(text, commentLimit), "Review", src.URL)}
	}
	return src
}

// findReview returns the newest review of the pull request that the engine posted for this stay of
// the ticket in review. Only the engine's own reviews count: a person's review that carries a copied
// marker would otherwise become the fix part's criteria (NFR-1).
func (s *Service) findReview(ctx context.Context, pull, number, entry int64) (forge.Review, error) {
	reviews, err := s.T.ListReviews(ctx, pull)
	if err != nil {
		return forge.Review{}, fmt.Errorf("list reviews of #%d: %w", pull, err)
	}
	for i := len(reviews) - 1; i >= 0; i-- {
		if reviews[i].Author != s.Bot {
			continue
		}
		if m, ok := lastReviewMarker(reviews[i].Body); ok && m.of(number, entry) {
			return reviews[i], nil
		}
	}
	return forge.Review{}, fmt.Errorf("the review of #%d for this round: %w", number, forge.ErrNotFound)
}

// fixRoundClaim returns the oldest claim of a fix round for this stay of the ticket in review: the
// claim's comment, and the source it is made from (its kind and id).
func fixRoundClaim(comments []forge.Comment, bot string, number, entry int64) (claim int64, kind string, source int64, ok bool) {
	for _, c := range comments {
		if c.Author != bot || (ok && c.ID > claim) {
			continue
		}
		for _, m := range fixRoundTag.FindAllStringSubmatch(c.Body, -1) {
			if m[1] == strconv.FormatInt(number, 10) && m[2] == strconv.FormatInt(entry, 10) {
				claim, ok, kind = c.ID, true, m[3]
				source, _ = strconv.ParseInt(m[4], 10, 64)
			}
		}
	}
	return claim, kind, source, ok
}

// requireParentBranch fails, naming the branch, when the parent branch of a ticket is gone.
func (s *Service) requireParentBranch(ctx context.Context, number int64, branch string) error {
	if exists, err := s.branchExists(ctx, branch); err != nil {
		return err
	} else if !exists {
		return fmt.Errorf("the parent branch `%s` of #%d is missing: restore it, then comment `/ai retry`", branch, number)
	}
	return nil
}

// claimFixRound records that this job opens the fix part of the round, with the commit the request was
// made on when it is known. It reports false when an older claim exists: that job does the work, and
// this claim is withdrawn, as claimRun does.
func (s *Service) claimFixRound(ctx context.Context, number, entry int64, kind string, source int64, commit fixCommit) (bool, error) {
	mine, err := s.T.Comment(ctx, number, fixClaimBody(number, entry, kind, source, commit))
	if err != nil {
		return false, fmt.Errorf("claim the fix round of #%d: %w", number, err)
	}
	comments, err := s.T.ListComments(ctx, number)
	if err != nil {
		return false, fmt.Errorf("list comments of #%d: %w", number, err)
	}
	if id, _, _, ok := fixRoundClaim(comments, s.Bot, number, entry); ok && id != mine.ID {
		return false, s.T.DeleteComment(ctx, mine.ID)
	}
	return true, nil
}

// finishFixRound does what follows the claim of a fix round, each step only when it is not done yet:
// merge the trunk into the parent branch, create the part from it, block the ticket by the part and
// move the ticket to the state fix_part_opened leads to. It returns the part.
func (s *Service) finishFixRound(ctx context.Context, is forge.Issue, w workflow.Workflow, state workflow.State, parent string, entry int64, src fixSource) (forge.Issue, error) {
	n := is.Number
	to, ok := w.FixPartTarget(state)
	if !ok {
		return forge.Issue{}, fmt.Errorf("workflow %s has no fix_part_opened move from %s", w.Ref(), state.Column)
	}
	back, ok := w.ReworkTarget(state)
	if !ok {
		return forge.Issue{}, fmt.Errorf("workflow %s has no state to start a fix part in", w.Ref())
	}
	if err := s.requireParentBranch(ctx, n, parent); err != nil {
		return forge.Issue{}, err
	}
	part, found, err := s.findFixPart(ctx, n, entry)
	if err != nil {
		return forge.Issue{}, err
	}
	if !found {
		conflicts, err := s.mergeTrunk(ctx, trunkMerge{ticket: n, parent: parent})
		if err != nil {
			return forge.Issue{}, err
		}
		s.settleFixCommit(ctx, n, entry, src)
		body := fixPartBody(is, parent, entry, src, conflicts)
		if part, err = s.T.CreatePart(ctx, n, src.title(n), body, []string{w.Ref().Label(), back.Label}); err != nil {
			return forge.Issue{}, fmt.Errorf("create the fix part of #%d: %w", n, err)
		}
		s.changed(part.Number)
	}
	if err := s.T.AddBlockedBy(ctx, n, part.Number); err != nil {
		return forge.Issue{}, fmt.Errorf("block #%d by its fix part #%d: %w", n, part.Number, err)
	}
	if err := s.setStatus(ctx, n, to.Label); err != nil {
		return forge.Issue{}, fmt.Errorf("move #%d to %s: %w", n, to.Column, err)
	}
	s.setAgentLabel(ctx, n, "")
	s.Log.Info("fix part opened", "issue", n, "part", part.Number, "round", src.Round, "source", src.Kind)
	s.queue(openedPart{ticket: n, part: part.Number, fix: true})
	return part, nil
}

// openedPart is a part this job opened (a fix part) or moved (`/ai start` on a split ticket), with
// the ticket it was split from.
// A ticket the engine moved under `auto` (#438) is queued as its own part, with engine set: its run
// starts only while the job has the agent's time (startGate, TD-1).
// A fix part has fix set: its run too starts only with that time (#789), checked once the run is known to
// be due (runState), since the job of the part's own label event may have claimed it.
type openedPart struct {
	ticket, part int64
	engine, fix  bool
}

// maxRunPasses bounds the passes of RunOpened: each run it starts may queue the next state's run.
const maxRunPasses = 10

// RunOpened runs the state agent of each part this job opened or started, and of each ticket the
// engine moved, one after another, in the same job: on GitHub the part's label event starts no
// workflow, and on Gitea the job it starts may also run, but claimRun lets only one run win, so the
// part runs once. A run it starts may queue another (an engine-made move at the end of a round), which
// runs after it. A part that fails does not keep the next ones from starting; the errors are returned
// together. Under `auto`, a part whose agent ran in this job is merged once it is ready (mergeRan), before
// the next run starts: the parts its merge unblocks are queued too (#695). Where no job starts for a label
// change, it also runs what this job's own runs held back on their tickets (#743).
func (s *Service) RunOpened(ctx context.Context) error {
	var errs []error
	if err := s.mergeRan(ctx); err != nil {
		errs = append(errs, err)
	}
	for pass := 0; pass < maxRunPasses; pass++ {
		if err := s.recheckWaiting(ctx); err != nil { // the tickets left waiting so far (TD-5 of #490)
			errs = append(errs, err)
		}
		if err := s.resumeHeld(ctx); err != nil {
			errs = append(errs, err)
		}
		s.queueReleased()
		if len(s.opened) == 0 {
			break
		}
		parts := s.opened
		s.opened = nil
		for _, o := range parts {
			if o.engine && !s.startGate(ctx, o.part) {
				delete(s.released, o.part) // the ticket has its note
				continue
			}
			ran, err := s.runState(ctx, o.part, o.fix)
			if mergeErr := s.mergeRan(ctx); mergeErr != nil {
				errs = append(errs, mergeErr)
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("start the part #%d: %w", o.part, err))
				continue
			}
			if ran {
				s.Log.Info("part started", "issue", o.ticket, "part", o.part)
			}
		}
	}
	if len(s.opened) > 0 {
		left := make([]int64, 0, len(s.opened))
		for _, o := range s.opened {
			left = append(left, o.part)
		}
		s.Log.Warn("queued runs not started: too many runs chained in one job", "issues", left, "passes", maxRunPasses)
	}
	s.opened = nil
	return errors.Join(errs...)
}

// findFixPart finds the part this stay of the ticket in review opened, by the marker in its body.
func (s *Service) findFixPart(ctx context.Context, number, entry int64) (forge.Issue, bool, error) {
	parts, err := s.partsOf(ctx, number)
	if err != nil {
		return forge.Issue{}, false, err
	}
	tag := fmt.Sprintf(fixPartFmt, number, entry)
	for _, p := range parts {
		if strings.Contains(p.Body, tag) {
			return p, true, nil
		}
	}
	return forge.Issue{}, false, nil
}

// trunkMerge is a merge of the trunk into the parent branch of a split ticket: for a fix round, or for
// the start of a part whose blockers are missing from the parent branch (#737).
type trunkMerge struct {
	ticket int64 // the split ticket
	parent string
	// part and blockers are set for the start of a part: the part, and the missing blockers.
	part     int64
	blockers []int64
}

// message is the merge commit's message; "" keeps git's own.
func (m trunkMerge) message(trunk string) string {
	if m.part == 0 {
		return ""
	}
	return fmt.Sprintf("Merge %s into %s\n\nBrings in %s, which part #%d waited for.\n\nRefs #%d", trunk, m.parent, nextactions.Refs(m.blockers), m.part, m.part)
}

// mergeTrunk merges the trunk into the parent branch with the engine's checkout, and pushes a clean
// merge as it is, never forced, trunk CI files included: they are already on the trunk (TD-3). When the
// push is rejected because the parent branch moved, it merges again on the new tip, up to maxPushes
// pushes. On a conflict the merge is abandoned, the parent branch stays as it is, and the conflicting
// files are returned. A parent branch that holds the trunk's tip is not pushed.
func (s *Service) mergeTrunk(ctx context.Context, m trunkMerge) ([]string, error) {
	trunk, err := s.T.DefaultBranch(ctx)
	if err != nil {
		return nil, fmt.Errorf("default branch: %w", err)
	}
	log := s.Log.With("issue", m.ticket, "branch", m.parent, "trunk", trunk)
	if m.part != 0 {
		log = log.With("part", m.part, "blockers", m.blockers)
	}
	work := s.States.Work
	for push := 1; ; push++ {
		existed, err := work.PrepareBranch(ctx, m.parent, trunk)
		if err != nil {
			return nil, fmt.Errorf("check out %s: %w", m.parent, err)
		}
		if !existed {
			// The checkout is the trunk's then: a branch that could not be fetched must not pass for one
			// that holds the trunk.
			if err := s.requireParentBranch(ctx, m.ticket, m.parent); err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("fetch %s: the branch is on the remote but could not be fetched", m.parent)
		}
		res, err := work.MergeBaseAs(ctx, m.parent, trunk, m.message(trunk))
		if err != nil {
			return nil, fmt.Errorf("merge %s into %s: %w", trunk, m.parent, err)
		}
		switch {
		case len(res.Conflicts) > 0:
			if err := work.Discard(ctx); err != nil {
				return nil, fmt.Errorf("abandon the merge of %s into %s: %w", trunk, m.parent, err)
			}
			log.Warn("the trunk conflicts with the parent branch; it is not merged", "files", len(res.Conflicts))
			return res.Conflicts, nil
		case !res.Merged:
			log.Info("the parent branch holds the trunk already")
			return nil, nil
		}
		err = work.Push(ctx, m.parent)
		switch {
		case err == nil:
			log.Info("trunk merged into the parent branch")
			return nil, nil
		case errors.Is(err, gitops.ErrPushRefused) || workflowsDenied(err):
			log.Warn("trunk not merged into the parent branch: the platform refused the push", "error", err)
			return nil, trunkPushRefused(trunk, m.parent, err)
		case !gitops.Rejected(err):
			return nil, fmt.Errorf("push %s: %w", m.parent, err)
		}
		log.Warn("push rejected: the parent branch moved", "attempt", push, "error", err)
		if push == maxPushes {
			return nil, fmt.Errorf("the parent branch `%s` kept moving: the push of the merge of `%s` was rejected %d times. Use `/ai retry` to try again: %w", m.parent, trunk, push, err)
		}
	}
}

// trunkPushRefused is the error of a merge of the trunk whose push the platform refused: its reason, and
// what a person does about it.
func trunkPushRefused(trunk, parent string, err error) error {
	hint := ""
	if workflowsDenied(err) {
		hint = fmt.Sprintf(" `%s` changes a workflow file, which the App the harness acts as can push only with the **Workflows** permission (read and write): see `docs/onboarding.md`.", trunk)
	}
	return fmt.Errorf("the platform refused the push of the merge of `%s` into the parent branch `%s`.%s Fix the cause or merge `%s` into `%s` by hand, then comment `/ai retry`. The platform's reason: %w", trunk, parent, hint, trunk, parent, err)
}

// fixPartBody is the description of a fix part: where it comes from, one acceptance criterion for each
// blocking code finding, the design link, and the markers.
func fixPartBody(parent forge.Issue, branch string, entry int64, src fixSource, conflicts []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Split from #%d.\n\n%s\n\n## Acceptance criteria\n\n", parent.Number, src.intro(branch))
	for _, c := range src.Criteria {
		fmt.Fprintf(&b, "- %s\n", c)
	}
	for _, f := range src.Findings {
		fmt.Fprintf(&b, "- %s", f.Subject)
		if f.Anchor != "" {
			fmt.Fprintf(&b, " (`%s`)", f.Anchor)
		}
		if len(f.IDs) > 0 {
			fmt.Fprintf(&b, " [%s]", strings.Join(f.IDs, ", "))
		}
		fmt.Fprintf(&b, ". [Review](%s)\n", src.URL)
		for _, line := range strings.Split(f.Discussion, "\n") {
			if strings.TrimSpace(line) != "" {
				fmt.Fprintf(&b, "  %s\n", line)
			}
		}
	}
	if len(conflicts) > 0 {
		fmt.Fprintf(&b, "\n## Trunk merge\n\nThe trunk could not be merged into `%s`: it conflicts in %s. The parent branch was left as it is.\n", branch, quoteAll(conflicts))
	}
	if _, designed := currentDesign(parent.Body); designed {
		b.WriteString("\n" + fmt.Sprintf(designLinkFormat, parent.Number) + "\n")
	}
	b.WriteString("\n" + fmt.Sprintf(fixPartFmt, parent.Number, entry))
	if len(conflicts) > 0 {
		b.WriteString("\n" + mergeTrunkMarker)
	}
	if src.Override != "" {
		b.WriteString("\n" + src.Override)
	}
	return b.String()
}

// FixPartFinding is a blocking code finding as fixPartBody writes it into a fix part's acceptance
// criteria: its subject and its anchor, without a scope tag.
type FixPartFinding struct {
	Subject, Anchor string
}

// fixPartCriterion reads one criterion line fixPartBody writes for a finding:
// "- <subject> (`<anchor>`) [IDs]. [Review](<url>)", the anchor and the IDs optional.
var fixPartCriterion = regexp.MustCompile("^- (.+?)(?: \\(`([^`]*)`\\))?(?: \\[[^\\]]*\\])?\\. \\[Review\\]\\([^)\\s]*\\)$")

// ParseFixPartFindings reads the findings a fix part's description lists under its acceptance
// criteria, the reader of fixPartBody. A criterion of another form (a person's request, a review's
// text quoted whole) is not a finding and is left out.
func ParseFixPartFindings(body string) []FixPartFinding {
	var out []FixPartFinding
	in := false
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimRight(line, " \r")
		if strings.HasPrefix(line, "## ") {
			in = line == "## Acceptance criteria"
			continue
		}
		if !in {
			continue
		}
		if m := fixPartCriterion.FindStringSubmatch(line); m != nil {
			out = append(out, FixPartFinding{Subject: strings.TrimSpace(m[1]), Anchor: strings.TrimSpace(m[2])})
		}
	}
	return out
}

// fixSummary is what the reviewer's summary says once the fix part exists.
func fixSummary(part forge.Issue, src fixSource, to workflow.State) string {
	if src.human() {
		return fmt.Sprintf("Changes requested by @%s: fix part #%d holds the %d acceptance criteria; the ticket waits in **%s** until it is done.", src.Author, part.Number, src.count(), to.Column)
	}
	return fmt.Sprintf("Changes requested: fix part #%d holds the %d blocking code finding(s); the ticket waits in **%s** until it is done.", part.Number, src.count(), to.Column)
}

// fixablePull returns the parent branch when a request on the ticket's pull request opens a fix part:
// the workflow has a fix_part_opened move from the state, and the ticket owns the pull request's head
// as its parent branch.
func (s *Service) fixablePull(ctx context.Context, number int64, w workflow.Workflow, state workflow.State, pr forge.PullRequest) (string, bool, error) {
	if _, ok := w.FixPartTarget(state); !ok {
		return "", false, nil
	}
	own, ok, err := s.ownParentBranch(ctx, number, w)
	if err != nil || !ok || own != pr.Head {
		return "", false, err
	}
	return own, true, nil
}

// openHumanFix claims the fix round of a person's request, reads the source, and finishes the round.
// It claims first, so that a failure after it leaves a claim that `/ai retry` resumes. It reports
// false, with no part, when an older claim for this stay in review exists: that round is the one that
// runs. An error after the claim is already on the ticket as a failure comment (NFR-4).
func (s *Service) openHumanFix(ctx context.Context, is forge.Issue, w workflow.Workflow, state workflow.State, parent string, entry int64, kind string, id int64, commit fixCommit, build func() (fixSource, error)) (forge.Issue, fixSource, bool, error) {
	won, err := s.claimFixRound(ctx, is.Number, entry, kind, id, commit)
	if err != nil || !won {
		return forge.Issue{}, fixSource{}, false, err
	}
	src, err := build()
	if err == nil {
		src.Commit = commit
		var part forge.Issue
		if part, err = s.finishFixRound(ctx, is, w, state, parent, entry, src); err == nil {
			return part, src, true, nil
		}
	}
	return forge.Issue{}, fixSource{}, true, s.failFixRound(ctx, is.Number, entry, err)
}

// recordHumanRestart records that a person's request opened a fix round, which starts the review count
// again. The AI review's own fix round records nothing. Callers still post their reply to the person
// when it fails, and return its error after, so the job log shows it.
func (s *Service) recordHumanRestart(ctx context.Context, ticket int64, src fixSource) error {
	if !src.human() {
		return nil
	}
	_, err := s.recordReviewEvent(ctx, ticket, reviewEvent{Kind: reviewEventRestart, Author: src.Author, Source: src.Kind, ID: src.ID})
	return err
}

// failFixRound tells the ticket that a fix round stopped: a comment, and ai/failed (NFR-4). Comment
// `/ai retry` finishes the round without asking for anything again. A round the usage limit stopped is
// deferred instead: its comment carries the deferral marker, which resumeFixRound takes up once the
// limit resets.
func (s *Service) failFixRound(ctx context.Context, number, entry int64, cause error) error {
	if lim, ok := agent.UsageLimit(cause); ok {
		s.supersedeCommand(ctx, number)
		s.deferTicket(ctx, number, lim)
		_, err := s.T.Comment(ctx, number, s.fixDeferralBody(lim, entry))
		return err
	}
	s.Log.Error("fix round failed", "issue", number, "error", cause)
	s.setAgentLabel(ctx, number, labelFailed)
	_, err := s.T.Comment(ctx, number, fmt.Sprintf("**ai-harness**: the fix round stopped: %s\n\n[Run log](%s). Comment `/ai retry` to run it again.", oneLine(cause.Error()), s.RunURL))
	return err
}

// fixDeferralBody is the comment of a fix round the usage limit stopped, with its deferral marker.
func (s *Service) fixDeferralBody(lim *agent.UsageLimitError, entry int64) string {
	return s.deferralBody(lim.Agent, lim) + "\n\n" + deferralMarker(lim, deferralFix, entry)
}

// openRoundText says that a fix round is already open for this stay in review, and links its part when
// the part exists.
func (s *Service) openRoundText(ctx context.Context, number, entry int64) (string, error) {
	part, found, err := s.findFixPart(ctx, number, entry)
	if err != nil {
		return "", err
	}
	text := "A fix round is already open for this stay in review"
	if found {
		text += fmt.Sprintf(": fix part #%d holds it", part.Number)
	}
	return text + ". This request is not in it; it counts in the next review, once the round is done.", nil
}

// noteFixRoundOpen posts openRoundText once for each source (a person's review that lost the claim to
// an open round).
func (s *Service) noteFixRoundOpen(ctx context.Context, number, entry int64, src fixSource) error {
	tag := fmt.Sprintf(fixBusyFmt, number, entry, src.Kind, src.ID)
	comments, err := s.T.ListComments(ctx, number)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", number, err)
	}
	for _, c := range comments {
		if c.Author == s.Bot && strings.Contains(c.Body, tag) {
			return nil
		}
	}
	text, err := s.openRoundText(ctx, number, entry)
	if err != nil {
		return err
	}
	_, err = s.T.Comment(ctx, number, fmt.Sprintf("**ai-harness**: @%s requested changes. %s\n\n%s", src.Author, text, tag))
	return err
}

// fixResume is what is left to do of the fix round of a ticket's stay in review.
type fixResume struct {
	// claimed tells that the stay has a fix round: the reviewer then never runs for it.
	claimed bool
	to      workflow.State
	kind    string
	source  int64
	// tag is the marker the claim of the resume is told by, "" when nothing is due; tags are all the
	// markers that claim carries, one a line, tag first.
	tag, tags string
}

// due tells whether the round must be finished now.
func (f fixResume) due() bool { return f.tag != "" }

// fixRoundDue reads the fix round of ticket n in this stay in review, and whether it must be finished:
// it stopped midway, and `/ai retry` asked for the rest, the usage limit has reset, or its run was lost.
func (s *Service) fixRoundDue(n int64, w workflow.Workflow, state workflow.State, entry int64, comments []forge.Comment) fixResume {
	to, ok := w.FixPartTarget(state)
	if !ok {
		return fixResume{}
	}
	claimID, kind, sourceID, ok := fixRoundClaim(comments, s.Bot, n, entry)
	if !ok {
		return fixResume{}
	}
	f := fixResume{claimed: true, to: to, kind: kind, source: sourceID}
	var retry int64
	for _, c := range comments {
		if c.Author == s.Bot && c.ID > claimID && strings.Contains(c.Body, retryMarker) && c.ID > retry {
			retry = c.ID
		}
	}
	// A round the usage limit stopped is taken up once the limit has reset, as after a retry marker.
	d, deferred := pendingDeferral(comments, s.Bot, n, entry)
	deferred = deferred && d.kind == deferralFix && d.comment.ID > claimID
	if deferred && d.comment.ID > retry && !d.until.After(s.now()) {
		retry = d.comment.ID
	}
	if retry == 0 && state.OnEnter != nil {
		// The reviewer's run was lost during its fix round: the sweep marked its claim, which is older
		// than the round's, and the round is finished once, as after a retry (FR-8).
		if runs := runRecords(comments, s.Bot, state.OnEnter.Agent, entry); len(runs) > 0 {
			if last := runs[len(runs)-1].comment; last.ID < claimID && lostMarker.MatchString(last.Body) {
				retry = last.ID
			}
		}
	}
	if retry == 0 {
		return f
	}
	tag := fmt.Sprintf(fixResumeFmt, n, entry, retry)
	if slices.ContainsFunc(comments, func(c forge.Comment) bool { return c.Author == s.Bot && strings.Contains(c.Body, tag) }) {
		return f // claimed already: each retry, reset or loss finishes the round once
	}
	// The claim retires the pending deferral it takes up, whichever comment set retry: a later
	// retry marker (`/ai retry` before the reset) runs the deferred round too. Every body of the
	// claim keeps these tags, so the deferral stays retired once the resume ends.
	f.tag, f.tags = tag, tag
	if deferred && d.comment.ID != retry {
		f.tags += "\n" + fmt.Sprintf(fixResumeFmt, n, entry, d.comment.ID)
	}
	return f
}

// resumeFixRound finishes the fix round f, which is due (fixRoundDue): the reviewer does not run again,
// so no review round is spent. It reports whether it did work.
func (s *Service) resumeFixRound(ctx context.Context, is forge.Issue, w workflow.Workflow, state workflow.State, entry int64, f fixResume) (ran bool, err error) {
	n, tag, tags := is.Number, f.tag, f.tags
	mine, err := s.T.Comment(ctx, n, "🔁 Finishing the fix round of this review.\n\n"+tags)
	if err != nil {
		return false, fmt.Errorf("claim the resume of the fix round of #%d: %w", n, err)
	}
	fresh, err := s.T.ListComments(ctx, n)
	if err != nil {
		return false, fmt.Errorf("list comments of #%d: %w", n, err)
	}
	for _, c := range fresh {
		if c.Author == s.Bot && c.ID < mine.ID && strings.Contains(c.Body, tag) {
			return false, s.T.DeleteComment(ctx, mine.ID)
		}
	}
	if stands, err := s.claimStands(ctx, n, mine.ID, "agent", state.OnEnter.Agent); err != nil || !stands {
		return false, err
	}
	part, src, err := s.resumeFixParts(ctx, is, w, state, entry, f.kind, f.source)
	if lim, ok := agent.UsageLimit(err); ok {
		// The claim keeps its tag, so this resume is not run again before the reset.
		s.supersedeCommand(ctx, n)
		s.deferTicket(ctx, n, lim)
		return true, s.finishRun(ctx, n, mine.ID, s.fixDeferralBody(lim, entry)+"\n"+tags)
	}
	if err != nil {
		s.Log.Error("fix round failed", "issue", n, "error", err)
		s.setAgentLabel(ctx, n, labelFailed)
		body := fmt.Sprintf("**ai-harness**: the fix round stopped: %s\n\n[Run log](%s). Comment `/ai retry` to run it again.\n\n%s", oneLine(err.Error()), s.RunURL, tags)
		return true, s.finishRun(ctx, n, mine.ID, body)
	}
	restartErr := s.recordHumanRestart(ctx, n, src)
	return true, errors.Join(restartErr, s.finishRun(ctx, n, mine.ID, "🔎 "+fixSummary(part, src, f.to)+"\n\n"+tags))
}

// resumeFixParts rebuilds the source of a stopped round from its review or its comment and runs the
// rest of it.
func (s *Service) resumeFixParts(ctx context.Context, is forge.Issue, w workflow.Workflow, state workflow.State, entry int64, kind string, id int64) (forge.Issue, fixSource, error) {
	n := is.Number
	pr, err := s.pullForIssue(ctx, n)
	if err != nil {
		return forge.Issue{}, fixSource{}, err
	}
	src, err := s.rebuildSource(ctx, n, pr, state, entry, kind, id)
	if err != nil {
		return forge.Issue{}, fixSource{}, err
	}
	parent, ok, err := s.ownParentBranch(ctx, n, w)
	if err != nil {
		return forge.Issue{}, fixSource{}, err
	}
	if !ok {
		return forge.Issue{}, fixSource{}, fmt.Errorf("#%d has no parent branch recorded", n)
	}
	part, err := s.finishFixRound(ctx, is, w, state, parent, entry, src)
	return part, src, err
}

// rebuildSource reads again what a claimed round is made from: an AI review, a person's review (with
// its line comments since the ticket entered review), or a `/ai fix` comment on the ticket or on its
// pull request. A review gives its commit again. A comment gives none: the head it was made on is gone
// (EC-10 of #628).
func (s *Service) rebuildSource(ctx context.Context, ticket int64, pr forge.PullRequest, state workflow.State, entry int64, kind string, id int64) (fixSource, error) {
	if kind == sourceComment {
		for _, number := range []int64{ticket, pr.Number} {
			comments, err := s.T.ListComments(ctx, number)
			if err != nil {
				return fixSource{}, fmt.Errorf("list comments of #%d: %w", number, err)
			}
			for _, c := range comments {
				if verb, args, ok := ParseCommand(c.Body); ok && c.ID == id && verb == "fix" {
					_, rest, err := s.parseOverride(args)
					if err != nil {
						rest = args
					}
					return commentSource(id, c.Author, rest, pr), nil
				}
			}
		}
		return fixSource{}, fmt.Errorf("fix comment %d of #%d: %w", id, ticket, forge.ErrNotFound)
	}
	reviews, err := s.T.ListReviews(ctx, pr.Number)
	if err != nil {
		return fixSource{}, fmt.Errorf("list reviews of #%d: %w", pr.Number, err)
	}
	for _, rv := range reviews {
		switch {
		case rv.ID != id:
		case rv.Author == s.Bot:
			src := fixSourceOf(rv, pr)
			src.Commit = s.reviewFixCommit(rv, pr, ticket, entry)
			return src, nil
		default:
			events, err := s.T.LabelEvents(ctx, ticket)
			if err != nil {
				return fixSource{}, fmt.Errorf("label events of #%d: %w", ticket, err)
			}
			src, err := s.humanReviewSource(ctx, rv, pr, entryTime(events, state.Label))
			if err != nil {
				return fixSource{}, err
			}
			src.Commit = s.reviewFixCommit(rv, pr, ticket, entry)
			return src, nil
		}
	}
	return fixSource{}, fmt.Errorf("review %d of #%d: %w", id, pr.Number, forge.ErrNotFound)
}

// pullRequestTag marks a finding about the parent pull request itself (its description) rather than
// the code. The reviewer of a parent pull request writes it in the anchor of a blocking finding, as
// `[pull-request] PR description` (wholeFeatureTask); the engine reads it from the report.
const pullRequestTag = "pull-request"

// Finding is one Conventional Comment of a review report. `harness eval` reads it through
// ParseFindings (#410); finding is its name inside the package.
type Finding struct {
	Label      string   // issue, suggestion, …
	Blocking   bool     // the decorations hold the exact token "blocking"
	Subject    string   // the one-sentence subject after the label, without its class tag
	Class      string   // the class tag that opens the subject (findingClasses), or "" when it has none
	Anchor     string   // path:line or "PR description", without its scope tag
	Tag        string   // the scope tag of the anchor: pull-request, affected, pre-existing, or ""
	Discussion string   // the text after the anchor
	IDs        []string // requirement and decision IDs cited (FR-1, TD-2, UX-3, …)
}

type finding = Finding

// AboutPullRequest reports whether the finding concerns the parent pull request itself.
func (f finding) AboutPullRequest() bool { return f.Tag == pullRequestTag }

// TaggedAnchor is the anchor with its scope tag, as a review task lists a previous finding and the
// reviewer writes it back under **Previous findings**: `[tag] anchor`, or the anchor alone.
func (f Finding) TaggedAnchor() string {
	if f.Tag == "" || f.Anchor == "" {
		return f.Anchor
	}
	return "[" + f.Tag + "] " + f.Anchor
}

// ParseFindings reads the Conventional Comments of a review report, as the engine does (parseFindings).
func ParseFindings(report string) []Finding { return parseFindings(report) }

var (
	// findingHead is the first line of a comment: **issue (blocking, test):** subject.
	findingHead = regexp.MustCompile(`^\s*(?:[-*]\s+)?\*\*([A-Za-z]+)\s*\(([^)]*)\):?\*\*:?\s*(.*)$`)
	// anchorLine is the line after the label line: `[tag] anchor`.
	anchorLine = regexp.MustCompile("^\\s*`(?:\\[([A-Za-z-]+)\\]\\s*)?([^`]*)`\\s*$")
	citedID    = regexp.MustCompile(`\b(?:FR|NFR|EC|AC|TD|UX)-\d+\b`)
	// classTag is a bracket tag that opens a subject: [bug] the export drops closed cards.
	classTag = regexp.MustCompile(`^\[([A-Za-z-]+)\]\s*`)
)

// findingClasses are the classes the reviewer gives a blocking finding, as a tag that opens its
// subject (harness/prompts/reviewer.md). The class is a separate axis from the topic decoration.
var findingClasses = []string{"bug", "test", "requirement", "check", "design", "ci-handoff", "sandbox"}

// FindingClasses are the classes a blocking finding can have (findingClasses), in a copy.
func FindingClasses() []string { return slices.Clone(findingClasses) }

// splitClass takes the class tag off a subject. A tag outside findingClasses, or a second class tag
// after the first, gives no class and leaves the subject as written.
func splitClass(subject string) (class, rest string) {
	m := classTag.FindStringSubmatch(subject)
	if m == nil || !slices.Contains(findingClasses, strings.ToLower(m[1])) {
		return "", subject
	}
	rest = subject[len(m[0]):]
	if n := classTag.FindStringSubmatch(rest); n != nil && slices.Contains(findingClasses, strings.ToLower(n[1])) {
		return "", subject // two classes: none is readable
	}
	return strings.ToLower(m[1]), rest
}

// parseFindings reads the Conventional Comments of a review report. A finding that cannot be read is
// not returned as blocking about the pull request: callers treat any blocking finding without the
// tag as code, so an unreadable one is never lost. A `[pre-existing]` finding is never blocking.
func parseFindings(report string) []finding {
	var out []finding
	var cur *finding
	var discussion []string
	flush := func() {
		if cur == nil {
			return
		}
		cur.Discussion = strings.TrimSpace(strings.Join(discussion, "\n"))
		cur.IDs = citedIDs(cur.Subject + "\n" + cur.Anchor + "\n" + cur.Discussion)
		out = append(out, *cur)
		cur, discussion = nil, nil
	}
	lines := strings.Split(report, "\n")
	for i := 0; i < len(lines); i++ {
		if m := findingHead.FindStringSubmatch(lines[i]); m != nil {
			flush()
			cur = &finding{Label: strings.ToLower(m[1]), Blocking: hasDecoration(m[2], "blocking")}
			cur.Class, cur.Subject = splitClass(strings.TrimSpace(m[3]))
			if i+1 < len(lines) {
				if a := anchorLine.FindStringSubmatch(lines[i+1]); a != nil {
					cur.Tag, cur.Anchor = strings.ToLower(a[1]), strings.TrimSpace(a[2])
					i++
				}
			}
			if cur.Tag == "pre-existing" {
				cur.Blocking = false
			}
			continue
		}
		if cur != nil && strings.HasPrefix(strings.TrimSpace(lines[i]), "**") {
			// A section heading or an undecorated label ends the finding's discussion.
			flush()
		}
		if cur != nil {
			discussion = append(discussion, lines[i])
		}
	}
	flush()
	return out
}

func hasDecoration(decorations, want string) bool {
	for _, d := range strings.Split(decorations, ",") {
		if strings.EqualFold(strings.TrimSpace(d), want) {
			return true
		}
	}
	return false
}

func citedIDs(text string) []string {
	var ids []string
	seen := map[string]bool{}
	for _, id := range citedID.FindAllString(text, -1) {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

// splitBlocking separates the blocking findings of a report into those about the parent pull request
// and the code ones. A finding that cannot be told apart counts as code.
func splitBlocking(report string) (pullRequest, code []finding) {
	for _, f := range parseFindings(report) {
		switch {
		case !f.Blocking:
		case f.AboutPullRequest():
			pullRequest = append(pullRequest, f)
		default:
			code = append(code, f)
		}
	}
	return pullRequest, code
}
