package dispatch

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/optin"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// The review count: a review round is a reviewer run that posted a `changes` review. The count starts
// again after the reviewer's approval, after a fix round a person opened (or a person's request that
// sent the ticket back), and after a person's grant of more rounds (`/ai retry --rounds <n>`), whose
// n is then the cap. The engine records each of these events in a comment of its own on the ticket,
// and reviewCount reads them back. A record counts only when the whole comment is one the engine wrote,
// so agent text and quoted person text, which always sit inside the engine's headings and quotes, can
// never forge one.
const (
	reviewEventChanges = "changes"
	reviewEventApprove = "approve"
	reviewEventRestart = "restart"
	reviewEventGrant   = "grant"

	reviewCountChangesFmt = "**ai-harness**: review round %d of %d counted.\n\n<!-- ai-harness:review-count #%d event=changes round=%d -->"
	reviewCountApproveFmt = "**ai-harness**: the reviewer approved; the review count starts again.\n\n<!-- ai-harness:review-count #%d event=approve%s -->"
	reviewCountRestartFmt = "**ai-harness**: @%s opened a fix round; the review count starts again.\n\n<!-- ai-harness:review-count #%d event=restart source=%s:%d -->"
	reviewCountGrantFmt   = "**ai-harness**: @%s granted %d more review %s by a command on #%d; the review count starts again.\n\n<!-- ai-harness:review-count #%d event=grant rounds=%d cmd=%d on=%d model=%s effort=%s -->"
)

var (
	// reviewCountTag matches a whole record comment. Its groups are the ticket of a changes, an approve
	// and a restart record, in that order, then the author, the ticket, the rounds, the command and the
	// issue it is on of a grant record, and its model and effort, which a record of an engine before
	// them lacks.
	reviewCountTag = regexp.MustCompile(`\A\*\*ai-harness\*\*: (?:` +
		`review round \d+ of \d+ counted\.\n\n<!-- ai-harness:review-count #(\d+) event=changes round=\d+ -->` +
		`|the reviewer approved; the review count starts again\.\n\n<!-- ai-harness:review-count #(\d+) event=approve(?: head=\S+)? -->` +
		`|@\S+ opened a fix round; the review count starts again\.\n\n<!-- ai-harness:review-count #(\d+) event=restart source=(?:review|comment):\d+ -->` +
		`|@(\S+) granted \d+ more review rounds? by a command on #\d+; the review count starts again\.\n\n<!-- ai-harness:review-count #(\d+) event=grant rounds=(\d+) cmd=(\d+) on=(\d+)( model=(\S*) effort=(\S*))? -->` +
		`)\z`)
	// anyReviewCount finds the markers of the review count and of a stop at the cap, which only the
	// engine writes.
	anyReviewCount = regexp.MustCompile(`(?i)ai-harness:review-(?:count|stop)`)
)

// reviewEvent is one event of the review count.
type reviewEvent struct {
	Kind   string // reviewEventChanges, reviewEventApprove, reviewEventRestart or reviewEventGrant
	Round  int    // the round shown, for a changes event
	Cap    int    // the cap in force, the n of "round r of n", for a changes event
	Author string // the person who asked, for a restart or a grant
	Source string // sourceReview or sourceComment, for a restart
	ID     int64  // the review's or the comment's id, for a restart
	Rounds int    // the rounds granted, for a grant
	Cmd    int64  // the command comment that asked for a grant
	On     int64  // the issue or pull request the command is on, for a grant
	// Model and Effort are the command's `--model` (the model id it resolved to when the engine read
	// it) and `--effort`, for a grant; Flags is whether the record holds them, which a record of an
	// engine before them does not.
	Model, Effort string
	Flags         bool
	// Head is the commit the reviewer approved, for an approve event; "" in a record written before
	// #557 (TD-5).
	Head string
}

// reviewCountBody is the comment that records an event on the ticket.
func reviewCountBody(ticket int64, e reviewEvent) string {
	switch e.Kind {
	case reviewEventChanges:
		return fmt.Sprintf(reviewCountChangesFmt, e.Round, e.Cap, ticket, e.Round)
	case reviewEventApprove:
		head := ""
		if e.Head != "" {
			head = " head=" + strings.ToLower(e.Head)
		}
		return fmt.Sprintf(reviewCountApproveFmt, ticket, head)
	case reviewEventGrant:
		return fmt.Sprintf(reviewCountGrantFmt, e.Author, e.Rounds, roundsWord(e.Rounds), e.On, ticket, e.Rounds, e.Cmd, e.On, e.Model, e.Effort)
	}
	return fmt.Sprintf(reviewCountRestartFmt, e.Author, ticket, e.Source, e.ID)
}

// roundsWord is "round" or "rounds", for n.
func roundsWord(n int) string {
	if n == 1 {
		return "round"
	}
	return "rounds"
}

// recordReviewEvent writes one event of the review count on the ticket, and returns its comment.
func (s *Service) recordReviewEvent(ctx context.Context, ticket int64, e reviewEvent) (forge.Comment, error) {
	c, err := s.T.Comment(ctx, ticket, reviewCountBody(ticket, e))
	if err != nil {
		return forge.Comment{}, fmt.Errorf("record the review count event %s of #%d: %w", e.Kind, ticket, err)
	}
	s.Log.Info("review count event recorded", "issue", ticket, "event", e.Kind, "round", e.Round)
	return c, nil
}

// reviewRecord reads the event a comment records for the ticket. It reports false when the comment is
// not a record of the engine for this ticket.
func reviewRecord(c forge.Comment, bot string, ticket int64) (reviewEvent, bool) {
	if c.Author != bot {
		return reviewEvent{}, false
	}
	m := reviewCountTag.FindStringSubmatch(strings.TrimSpace(strings.ReplaceAll(c.Body, "\r\n", "\n")))
	if m == nil {
		return reviewEvent{}, false
	}
	want := strconv.FormatInt(ticket, 10)
	for i, kind := range []string{reviewEventChanges, reviewEventApprove, reviewEventRestart} {
		if m[i+1] != "" {
			e := reviewEvent{Kind: kind}
			if h := approveHeadRe.FindStringSubmatch(m[0]); kind == reviewEventApprove && h != nil {
				e.Head = strings.ToLower(h[1])
			}
			return e, m[i+1] == want
		}
	}
	if m[5] != want {
		return reviewEvent{}, false
	}
	e := reviewEvent{Kind: reviewEventGrant, Author: m[4]}
	e.Rounds, _ = strconv.Atoi(m[6])
	e.Cmd, _ = strconv.ParseInt(m[7], 10, 64)
	e.On, _ = strconv.ParseInt(m[8], 10, 64)
	e.Flags, e.Model, e.Effort = m[9] != "", m[10], m[11]
	return e, true
}

// reviewState is where the ticket stands in the review count.
type reviewState struct {
	Count int         // the changes records since the latest approval, restart or counted grant
	Cap   int         // the cap in force
	Last  reviewEvent // the latest event that counted; its Kind is "" when there is none
	// Records is how many records of the ticket's review count there are, counted or not: 0 for a
	// ticket that stopped at the cap before the engine recorded the count.
	Records int
}

// Round is the round of the next review: this one after the counted ones, never above the cap.
func (st reviewState) Round() int { return min(st.Count+1, st.Cap) }

// stopped reports whether the latest review requested changes at the cap in force.
func (st reviewState) stopped() bool { return st.Last.Kind == reviewEventChanges && st.Count >= st.Cap }

// reviewCount reads the ticket's review count: the changes records since the latest approval, restart
// or counted grant, and the cap in force. That cap is the grant's rounds, at most the grant ceiling,
// when the latest reset is a grant, else the repository's cap. Comments without a record (refusals,
// failures, pauses, runs without a verdict, comments of older versions) add nothing.
//
// A grant counts only when a person who may command agents asked for it with the same `--rounds`, and
// when the event before it is not a grant: two grants in a row are a race of two commands (the second
// one withdraws itself).
func (s *Service) reviewCount(ctx context.Context, ticket int64, comments []forge.Comment) (reviewState, error) {
	return s.reviewCountBefore(ctx, ticket, comments, math.MaxInt64)
}

// reviewCountBefore is reviewCount over the records older than comment before, as the count stood
// when that comment was posted. The commands that grants name are looked up among all the comments.
func (s *Service) reviewCountBefore(ctx context.Context, ticket int64, comments []forge.Comment, before int64) (reviewState, error) {
	return s.walkReviewCount(ctx, ticket, comments, before, nil)
}

// walkReviewCount is reviewCountBefore, calling visit, when not nil, with each record that counts and
// the comment that holds it, oldest first.
func (s *Service) walkReviewCount(ctx context.Context, ticket int64, comments []forge.Comment, before int64, visit func(forge.Comment, reviewEvent)) (reviewState, error) {
	sorted := slices.Clone(comments)
	slices.SortFunc(sorted, func(a, b forge.Comment) int { return cmp.Compare(a.ID, b.ID) })
	st := reviewState{Cap: s.reviewRounds()}
	for _, c := range sorted {
		if c.ID >= before {
			break
		}
		e, ok := reviewRecord(c, s.Bot, ticket)
		if !ok {
			continue
		}
		st.Records++
		switch e.Kind {
		case reviewEventChanges:
			st.Count++
		case reviewEventApprove, reviewEventRestart:
			st.Count, st.Cap = 0, s.reviewRounds()
		case reviewEventGrant:
			counts, err := s.grantCounts(ctx, ticket, comments, e, st.Last)
			if err != nil {
				return reviewState{}, err
			}
			if !counts {
				continue
			}
			st.Count, st.Cap = 0, s.grantedCap(ticket, e.Rounds)
		}
		st.Last = e
		if visit != nil {
			visit(c, e)
		}
	}
	return st, nil
}

// approvalCovers tells whether the latest verdict of the engine's reviewer on the ticket is an approval
// that covers head, the current head of its pull request pr (#694). The newest event of the review count
// must be an approval that names a commit: a later request for changes, restart or grant leaves none. It
// covers head when it names it, or when every commit since is a clean merge of the base or one
// `/ai apply-ci` made. Only that second case opens the working copy of lazy.
func (s *Service) approvalCovers(ctx context.Context, ticket int64, comments []forge.Comment, pr forge.PullRequest, head string, lazy *lazyCopy) (bool, error) {
	st, err := s.reviewCount(ctx, ticket, comments)
	if err != nil {
		return false, fmt.Errorf("review count of #%d: %w", ticket, err)
	}
	approved := st.Last.Head
	if st.Last.Kind != reviewEventApprove || approved == "" {
		return false, nil
	}
	if strings.EqualFold(approved, head) {
		return true, nil
	}
	covers, err := lazy.OnlyMergesBase(ctx, pr.Head, pr.Base, approved, head, applyCICommits(comments, s.Bot, ticket)...)
	if err != nil {
		return false, fmt.Errorf("compare the head %s of #%d with the approved %s: %w", shortSHA(head), pr.Number, shortSHA(approved), err)
	}
	return covers, nil
}

// grantCounts tells whether a grant record counts: a person who may command agents asked for it with
// the same `--rounds` (FR-13), and the event before it is not a grant.
func (s *Service) grantCounts(ctx context.Context, ticket int64, comments []forge.Comment, e, prev reviewEvent) (bool, error) {
	if prev.Kind == reviewEventGrant {
		return false, nil
	}
	asked, err := s.askedFor(ctx, ticket, comments, e.On, e.Cmd, func(verb string, o Override) bool {
		return verb == "retry" && o.Rounds == e.Rounds
	})
	if err != nil {
		return false, err
	}
	if !asked {
		s.Log.Warn("ignoring a grant no person asked for", "issue", ticket, "rounds", e.Rounds, "author", e.Author, "command", e.Cmd, "on", e.On)
	}
	return asked, nil
}

// grantedCap is the cap a grant of n rounds sets: n, at most the grant ceiling in force now (FR-14).
func (s *Service) grantedCap(ticket int64, n int) int {
	if ceiling := s.grantCeiling(); n > ceiling {
		s.Log.Info("a grant above the ceiling counts as the ceiling", "issue", ticket, "rounds", n, "ceiling", ceiling)
		return ceiling
	}
	return n
}

// neutralise breaks the engine's markers that count, the usage record, the review count, the stop at
// the cap, the deferral, the refusal, the CI handoff's applied and dismissed markers, the opt-in
// suites' records (optin.MarkerRe), the head and CI-fix records (#557), the marks of the comments on a
// part's merge (#695), the record and the statement of unfinished work (#724), the marks of a run to
// continue and of one that made no agent call (#841), the line that keeps when a hold began (#821) and the
// mark of its alert (#824), and the record of a partial merge (#814), in text an agent or a person wrote,
// before the engine posts it. It keeps the text readable: "ai-harness:usage" becomes "ai-harness: usage".
func neutralise(text string) string {
	text = usage.Neutralise(text)
	for _, re := range []*regexp.Regexp{anyReviewCount, anyDeferral, anyRefused, anyCIMark, optin.MarkerRe, anyHeadOrCIFix, anyCIRerun, anyMergeMark, anyUnfinished, anyContinuation, anyHold, anyPartialMerge} {
		text = re.ReplaceAllStringFunc(text, func(m string) string {
			return m[:len("ai-harness:")] + " " + m[len("ai-harness:"):]
		})
	}
	return text
}

// anyHold finds the lines of the block that keep when a hold began (nextactions.Answer.Dated) and what the logs of
// a failed CI said (nextactions.CIJudgement), and the mark of a hold's alert (heldFmt), which only the engine writes.
var anyHold = regexp.MustCompile(`(?i)ai-harness:(?:(?:hold|held)\b|ci-judged)`)

// anyDeferral finds the deferral markers, which only the engine writes.
var anyDeferral = regexp.MustCompile(`(?i)ai-harness:deferred`)

// anyCIMark finds the markers that say a CI handoff was applied or dismissed, which only the engine
// writes (cihandoff.AppliedRe, cihandoff.DismissedRe).
var anyCIMark = regexp.MustCompile(`(?i)ai-harness:ci-(?:applied|dismissed)`)
