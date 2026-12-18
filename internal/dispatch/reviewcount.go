package dispatch

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// The review count: a review round is a reviewer run that posted a `changes` review. The count starts
// again after the reviewer's approval and after a fix round a person opened (or a person's request that
// sent the ticket back). The engine records each of these events in a comment of its own on the ticket,
// and reviewCount reads them back. A record counts only when the whole comment is one the engine wrote,
// so agent text and quoted person text, which always sit inside the engine's headings and quotes, can
// never forge one.
const (
	reviewEventChanges = "changes"
	reviewEventApprove = "approve"
	reviewEventRestart = "restart"

	reviewCountChangesFmt = "**ai-harness**: review round %d of %d counted.\n\n<!-- ai-harness:review-count #%d event=changes round=%d -->"
	reviewCountApproveFmt = "**ai-harness**: the reviewer approved; the review count starts again.\n\n<!-- ai-harness:review-count #%d event=approve -->"
	reviewCountRestartFmt = "**ai-harness**: @%s opened a fix round; the review count starts again.\n\n<!-- ai-harness:review-count #%d event=restart source=%s:%d -->"
)

var (
	// reviewCountTag matches a whole record comment; its groups are the ticket of a changes, an approve
	// and a restart record, in that order.
	reviewCountTag = regexp.MustCompile(`\A\*\*ai-harness\*\*: (?:` +
		`review round \d+ of \d+ counted\.\n\n<!-- ai-harness:review-count #(\d+) event=changes round=\d+ -->` +
		`|the reviewer approved; the review count starts again\.\n\n<!-- ai-harness:review-count #(\d+) event=approve -->` +
		`|@\S+ opened a fix round; the review count starts again\.\n\n<!-- ai-harness:review-count #(\d+) event=restart source=(?:review|comment):\d+ -->` +
		`)\z`)
	anyReviewCount = regexp.MustCompile(`(?i)ai-harness:review-count`)
)

// reviewEvent is one event of the review count.
type reviewEvent struct {
	Kind   string // reviewEventChanges, reviewEventApprove or reviewEventRestart
	Round  int    // the round shown, for a changes event
	Cap    int    // the cap in force, the n of "round r of n", for a changes event
	Author string // the person who asked, for a restart
	Source string // sourceReview or sourceComment, for a restart
	ID     int64  // the review's or the comment's id, for a restart
}

// reviewCountBody is the comment that records an event on the ticket.
func reviewCountBody(ticket int64, e reviewEvent) string {
	switch e.Kind {
	case reviewEventChanges:
		return fmt.Sprintf(reviewCountChangesFmt, e.Round, e.Cap, ticket, e.Round)
	case reviewEventApprove:
		return fmt.Sprintf(reviewCountApproveFmt, ticket)
	}
	return fmt.Sprintf(reviewCountRestartFmt, e.Author, ticket, e.Source, e.ID)
}

// recordReviewEvent writes one event of the review count on the ticket.
func (s *Service) recordReviewEvent(ctx context.Context, ticket int64, e reviewEvent) error {
	if _, err := s.T.Comment(ctx, ticket, reviewCountBody(ticket, e)); err != nil {
		return fmt.Errorf("record the review count event %s of #%d: %w", e.Kind, ticket, err)
	}
	s.Log.Info("review count event recorded", "issue", ticket, "event", e.Kind, "round", e.Round)
	return nil
}

// reviewRecord reads the event a comment records for the ticket: its kind, or "" when the comment is
// not a record of the engine for this ticket.
func reviewRecord(c forge.Comment, bot string, ticket int64) string {
	if c.Author != bot {
		return ""
	}
	m := reviewCountTag.FindStringSubmatch(strings.TrimSpace(strings.ReplaceAll(c.Body, "\r\n", "\n")))
	if m == nil {
		return ""
	}
	want := strconv.FormatInt(ticket, 10)
	for i, kind := range []string{reviewEventChanges, reviewEventApprove, reviewEventRestart} {
		if m[i+1] != "" {
			if m[i+1] != want {
				return ""
			}
			return kind
		}
	}
	return ""
}

// reviewState is where the ticket stands in the review count.
type reviewState struct {
	Count int // the changes records since the latest approval or restart
	Cap   int // the cap in force
}

// Round is the round of the next review: this one after the counted ones, never above the cap.
func (st reviewState) Round() int { return min(st.Count+1, st.Cap) }

// reviewCount reads the ticket's review count: the changes records since the latest approval or
// restart, and the cap in force, which is the repository's cap. Comments without a record (refusals,
// failures, pauses, runs without a verdict, comments of older versions) add nothing.
func (s *Service) reviewCount(comments []forge.Comment, ticket int64) reviewState {
	sorted := slices.Clone(comments)
	slices.SortFunc(sorted, func(a, b forge.Comment) int { return cmp.Compare(a.ID, b.ID) })
	count := 0
	for _, c := range sorted {
		switch reviewRecord(c, s.Bot, ticket) {
		case reviewEventChanges:
			count++
		case reviewEventApprove, reviewEventRestart:
			count = 0
		}
	}
	return reviewState{Count: count, Cap: s.reviewRounds()}
}

// neutralise breaks the engine's markers that count, the usage record and the review count, in text an
// agent or a person wrote, before the engine posts it. It keeps the text readable: "ai-harness:usage"
// becomes "ai-harness: usage".
func neutralise(text string) string {
	return anyReviewCount.ReplaceAllStringFunc(usage.Neutralise(text), func(m string) string {
		return m[:len("ai-harness:")] + " " + m[len("ai-harness:"):]
	})
}
