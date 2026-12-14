package dispatch

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// A fix round opens one fix part when the reviewer requests changes on the parent pull request of a
// split ticket. Each step leaves a hidden marker, so a rerun (`/ai retry`) finds what is done:
//   - review: in the AI review's body, so the engine finds the review again (CreateReview returns no ID);
//   - fix-round: on the ticket, the claim of the round for the current stay in In Review; the oldest wins;
//   - fix-resume: on the ticket, the claim of one `/ai retry` that finishes a stopped round;
//   - fix-part: in the part's body, so the part of the round is found again;
//   - merge-trunk: in the part's body, when the trunk could not be merged into the parent branch.
const (
	reviewMarkerFmt  = "<!-- ai-harness:review #%d entry=%d round=%d -->"
	fixRoundFmt      = "<!-- ai-harness:fix-round #%d entry=%d source=review:%d -->"
	fixResumeFmt     = "<!-- ai-harness:fix-resume #%d entry=%d retry=%d -->"
	fixPartFmt       = "<!-- ai-harness:fix-part #%d entry=%d -->"
	mergeTrunkMarker = "<!-- ai-harness:merge-trunk -->"
)

var (
	reviewMarker = regexp.MustCompile(`<!-- ai-harness:review #(\d+) entry=(\d+) round=(\d+) -->`)
	fixRoundTag  = regexp.MustCompile(`<!-- ai-harness:fix-round #(\d+) entry=(\d+) source=review:(\d+) -->`)
)

// fixSource is what a fix part is made from: a review of the parent pull request.
type fixSource struct {
	ReviewID int64
	Round    int
	Findings []finding // the blocking findings about the code
	URL      string    // the review's link, or the pull request's when the platform gives none
	PullURL  string
}

// fixSourceOf reads the code findings and the round out of a review the engine posted.
func fixSourceOf(rv forge.Review, pr forge.PullRequest) fixSource {
	src := fixSource{ReviewID: rv.ID, URL: rv.URL, PullURL: pr.URL}
	if src.URL == "" {
		src.URL = pr.URL
	}
	text := rv.Body
	if loc := reviewMarker.FindStringSubmatchIndex(text); loc != nil {
		src.Round, _ = strconv.Atoi(text[loc[6]:loc[7]])
		text = text[:loc[0]]
	}
	_, src.Findings = splitBlocking(text)
	return src
}

// findReview returns the newest review of the pull request that the engine posted for this stay of
// the ticket in review.
func (s *Service) findReview(ctx context.Context, pull, number, entry int64) (forge.Review, error) {
	reviews, err := s.T.ListReviews(ctx, pull)
	if err != nil {
		return forge.Review{}, fmt.Errorf("list reviews of #%d: %w", pull, err)
	}
	for i := len(reviews) - 1; i >= 0; i-- {
		m := reviewMarker.FindStringSubmatch(reviews[i].Body)
		if m != nil && m[1] == strconv.FormatInt(number, 10) && m[2] == strconv.FormatInt(entry, 10) {
			return reviews[i], nil
		}
	}
	return forge.Review{}, fmt.Errorf("the review of #%d for this round: %w", number, forge.ErrNotFound)
}

// fixRoundClaim returns the oldest claim of a fix round for this stay of the ticket in review: the
// claim's comment, and the review it is made from.
func fixRoundClaim(comments []forge.Comment, bot string, number, entry int64) (claim, review int64, ok bool) {
	for _, c := range comments {
		if c.Author != bot || (ok && c.ID > claim) {
			continue
		}
		for _, m := range fixRoundTag.FindAllStringSubmatch(c.Body, -1) {
			if m[1] == strconv.FormatInt(number, 10) && m[2] == strconv.FormatInt(entry, 10) {
				claim, ok = c.ID, true
				review, _ = strconv.ParseInt(m[3], 10, 64)
			}
		}
	}
	return claim, review, ok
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

// claimFixRound records that this job opens the fix part of the round. It reports false when an older
// claim exists: that job does the work, and this claim is withdrawn, as claimRun does.
func (s *Service) claimFixRound(ctx context.Context, number, entry, review int64) (bool, error) {
	mine, err := s.T.Comment(ctx, number, "**ai-harness**: opening the fix part for this review.\n\n"+fmt.Sprintf(fixRoundFmt, number, entry, review))
	if err != nil {
		return false, fmt.Errorf("claim the fix round of #%d: %w", number, err)
	}
	comments, err := s.T.ListComments(ctx, number)
	if err != nil {
		return false, fmt.Errorf("list comments of #%d: %w", number, err)
	}
	if id, _, ok := fixRoundClaim(comments, s.Bot, number, entry); ok && id != mine.ID {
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
		conflicts, err := s.mergeTrunk(ctx, n, parent)
		if err != nil {
			return forge.Issue{}, err
		}
		body := fixPartBody(is, parent, entry, src, conflicts)
		title := fmt.Sprintf("Review round %d of #%d: changes requested", src.Round, n)
		if part, err = s.T.CreatePart(ctx, n, title, body, []string{w.Ref().Label(), back.Label}); err != nil {
			return forge.Issue{}, fmt.Errorf("create the fix part of #%d: %w", n, err)
		}
	}
	if err := s.T.AddBlockedBy(ctx, n, part.Number); err != nil {
		return forge.Issue{}, fmt.Errorf("block #%d by its fix part #%d: %w", n, part.Number, err)
	}
	if err := s.setStatus(ctx, n, to.Label); err != nil {
		return forge.Issue{}, fmt.Errorf("move #%d to %s: %w", n, to.Column, err)
	}
	s.setAgentLabel(ctx, n, "")
	s.Log.Info("fix part opened", "issue", n, "part", part.Number, "round", src.Round)
	if o := (openedPart{ticket: n, part: part.Number}); !slices.Contains(s.opened, o) {
		s.opened = append(s.opened, o)
	}
	return part, nil
}

// openedPart is a fix part this job opened, with the ticket it was split from.
type openedPart struct{ ticket, part int64 }

// RunOpened starts the implementer of each fix part this job opened, one after another, in the same
// job: on GitHub the part's label event starts no workflow, and on Gitea the job it starts may also
// run, but claimRun lets only one run win, so the part runs once.
func (s *Service) RunOpened(ctx context.Context) error {
	parts := s.opened
	s.opened = nil
	for _, o := range parts {
		ran, err := s.RunState(ctx, o.part)
		if err != nil {
			return fmt.Errorf("start the fix part #%d: %w", o.part, err)
		}
		if ran {
			s.Log.Info("fix part started", "issue", o.ticket, "part", o.part)
		}
	}
	return nil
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

// mergeTrunk merges the trunk into the parent branch with the engine's checkout, and pushes a clean
// merge as it is, trunk CI files included: they are already on the trunk (TD-3). On a conflict the
// merge is abandoned, the parent branch stays as it is, and the conflicting files are returned.
func (s *Service) mergeTrunk(ctx context.Context, number int64, parent string) ([]string, error) {
	trunk, err := s.T.DefaultBranch(ctx)
	if err != nil {
		return nil, fmt.Errorf("default branch: %w", err)
	}
	work := s.States.Work
	if _, err := work.PrepareBranch(ctx, parent, trunk); err != nil {
		return nil, fmt.Errorf("check out %s: %w", parent, err)
	}
	res, err := work.MergeBase(ctx, parent, trunk)
	if err != nil {
		return nil, fmt.Errorf("merge %s into %s: %w", trunk, parent, err)
	}
	switch {
	case len(res.Conflicts) > 0:
		if err := work.Discard(ctx); err != nil {
			return nil, fmt.Errorf("abandon the merge of %s into %s: %w", trunk, parent, err)
		}
		s.Log.Warn("the trunk conflicts with the parent branch; it is not merged", "issue", number, "branch", parent, "files", len(res.Conflicts))
		return res.Conflicts, nil
	case res.Merged:
		if err := work.Push(ctx, parent); err != nil {
			return nil, fmt.Errorf("push %s: %w", parent, err)
		}
		s.Log.Info("trunk merged into the parent branch", "issue", number, "branch", parent, "trunk", trunk)
	}
	return nil, nil
}

// fixPartBody is the description of a fix part: where it comes from, one acceptance criterion for each
// blocking code finding, the design link, and the markers.
func fixPartBody(parent forge.Issue, branch string, entry int64, src fixSource, conflicts []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Split from #%d.\n\nThe review of %s (round %d) requested changes. Fix the blocking findings below on top of the parent branch `%s`: this part's pull request targets it.\n\n## Acceptance criteria\n\n",
		parent.Number, src.PullURL, src.Round, branch)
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
	return b.String()
}

// fixSummary is what the reviewer's summary says once the fix part exists.
func fixSummary(part forge.Issue, findings int, to workflow.State) string {
	return fmt.Sprintf("Changes requested: fix part #%d holds the %d blocking code finding(s); the ticket waits in **%s** until it is done.", part.Number, findings, to.Column)
}

// resumeFixRound finishes a fix round that stopped midway, when `/ai retry` asks for it: the reviewer
// does not run again, so no review round is spent. It reports whether the ticket has a fix round for
// this stay in review (then the reviewer never runs for it) and whether it did work.
func (s *Service) resumeFixRound(ctx context.Context, is forge.Issue, w workflow.Workflow, state workflow.State, entry int64, comments []forge.Comment) (claimed, ran bool, err error) {
	n := is.Number
	to, ok := w.FixPartTarget(state)
	if !ok {
		return false, false, nil
	}
	claimID, reviewID, ok := fixRoundClaim(comments, s.Bot, n, entry)
	if !ok {
		return false, false, nil
	}
	var retry int64
	for _, c := range comments {
		if c.Author == s.Bot && c.ID > claimID && strings.Contains(c.Body, retryMarker) && c.ID > retry {
			retry = c.ID
		}
	}
	if retry == 0 {
		return true, false, nil
	}
	tag := fmt.Sprintf(fixResumeFmt, n, entry, retry)
	mine, err := s.T.Comment(ctx, n, "🔁 Finishing the fix round of this review.\n\n"+tag)
	if err != nil {
		return true, false, fmt.Errorf("claim the resume of the fix round of #%d: %w", n, err)
	}
	fresh, err := s.T.ListComments(ctx, n)
	if err != nil {
		return true, false, fmt.Errorf("list comments of #%d: %w", n, err)
	}
	for _, c := range fresh {
		if c.Author == s.Bot && c.ID < mine.ID && strings.Contains(c.Body, tag) {
			return true, false, s.T.DeleteComment(ctx, mine.ID)
		}
	}
	part, count, err := s.resumeFixParts(ctx, is, w, state, entry, reviewID)
	if err != nil {
		s.Log.Error("fix round failed", "issue", n, "error", err)
		s.setAgentLabel(ctx, n, labelFailed)
		body := fmt.Sprintf("**ai-harness**: the fix round stopped: %s\n\n[Run log](%s). Comment `/ai retry` to run it again.", oneLine(err.Error()), s.RunURL)
		return true, true, s.finishRun(ctx, n, mine.ID, body)
	}
	return true, true, s.finishRun(ctx, n, mine.ID, "🔎 "+fixSummary(part, count, to))
}

// resumeFixParts rebuilds the source of a stopped round from its review and runs the rest of it.
func (s *Service) resumeFixParts(ctx context.Context, is forge.Issue, w workflow.Workflow, state workflow.State, entry, reviewID int64) (forge.Issue, int, error) {
	n := is.Number
	pr, err := s.pullForIssue(ctx, n)
	if err != nil {
		return forge.Issue{}, 0, err
	}
	reviews, err := s.T.ListReviews(ctx, pr.Number)
	if err != nil {
		return forge.Issue{}, 0, fmt.Errorf("list reviews of #%d: %w", pr.Number, err)
	}
	var src fixSource
	found := false
	for _, rv := range reviews {
		if rv.ID == reviewID {
			src, found = fixSourceOf(rv, pr), true
		}
	}
	if !found {
		return forge.Issue{}, 0, fmt.Errorf("review %d of #%d: %w", reviewID, pr.Number, forge.ErrNotFound)
	}
	parent, ok, err := s.ownParentBranch(ctx, n, w)
	if err != nil {
		return forge.Issue{}, 0, err
	}
	if !ok {
		return forge.Issue{}, 0, fmt.Errorf("#%d has no parent branch recorded", n)
	}
	part, err := s.finishFixRound(ctx, is, w, state, parent, entry, src)
	return part, len(src.Findings), err
}

// pullRequestTag marks a finding about the parent pull request itself (its description) rather than
// the code. The reviewer of a parent pull request writes it in the anchor of a blocking finding, as
// `[pull-request] PR description` (wholeFeatureTask); the engine reads it from the report.
const pullRequestTag = "pull-request"

// finding is one Conventional Comment of a review report.
type finding struct {
	Label      string   // issue, suggestion, …
	Blocking   bool     // the decorations hold the exact token "blocking"
	Subject    string   // the one-sentence subject after the label
	Anchor     string   // path:line or "PR description", without its scope tag
	Tag        string   // the scope tag of the anchor: pull-request, affected, pre-existing, or ""
	Discussion string   // the text after the anchor
	IDs        []string // requirement and decision IDs cited (FR-1, TD-2, …)
}

// AboutPullRequest reports whether the finding concerns the parent pull request itself.
func (f finding) AboutPullRequest() bool { return f.Tag == pullRequestTag }

var (
	// findingHead is the first line of a comment: **issue (blocking, test):** subject.
	findingHead = regexp.MustCompile(`^\s*(?:[-*]\s+)?\*\*([A-Za-z]+)\s*\(([^)]*)\):?\*\*:?\s*(.*)$`)
	// anchorLine is the line after the label line: `[tag] anchor`.
	anchorLine = regexp.MustCompile("^\\s*`(?:\\[([A-Za-z-]+)\\]\\s*)?([^`]*)`\\s*$")
	citedID    = regexp.MustCompile(`\b(?:FR|NFR|EC|AC|TD)-\d+\b`)
)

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
			cur = &finding{Label: strings.ToLower(m[1]), Subject: strings.TrimSpace(m[3]), Blocking: hasDecoration(m[2], "blocking")}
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
