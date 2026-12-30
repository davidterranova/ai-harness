package dispatch

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// The review history of a ticket is what `harness eval` scores a replayed review against (#410): every
// review the engine posted on the ticket's pull requests, with what came after each one. It only
// reads.

// ReviewRecord is one review the engine posted on a pull request of the ticket.
type ReviewRecord struct {
	Pull      forge.PullRequest
	ID        int64
	URL       string
	Submitted time.Time
	// Round is the round of its marker or heading; for an approval, which carries neither, the round
	// after the previous engine review of the pull request, else 1.
	Round int
	// Head is the commit its marker records, "" when it records none.
	Head string
	// Approve is set on an approval.
	Approve bool
	Body    string
	// Blocking are its blocking findings, in the review's order.
	Blocking []Finding
	// Runs are the runs its body reports (usage.ReadAll): the reviewer's record, and one per resumed
	// segment of it.
	Runs []usage.Run
	// Followed is set when a later engine review on the same pull request followed it; Previous are
	// that review's **Previous findings** lines, and Unparsed the list lines of it that cannot be read.
	Followed bool
	Previous []PreviousFinding
	Unparsed int
	// FixParts are the findings of each closed fix part opened from this review.
	FixParts [][]FixPartFinding
}

// ReviewHistory is the review history of a ticket.
type ReviewHistory struct {
	Ticket forge.Issue
	// Reviews are the engine's reviews, pull request by pull request in number order, each in the order
	// they were posted.
	Reviews []ReviewRecord
	// FailedRuns counts the reviewer runs whose usage record says they failed, on the ticket and its
	// pull requests: they posted no review. A run with only a footer is not counted.
	FailedRuns int
}

// fixRoundSource reads the claim of a fix round made from a review: the ticket, the entry and the
// review's id.
var fixRoundSource = regexp.MustCompile(`<!-- ai-harness:fix-round #(\d+) entry=(\d+) source=review:(\d+) -->`)

// ReviewHistory reads every review the engine posted on the open and merged pull requests linked to
// the ticket, approvals included, with the **Previous findings** of the review that followed each one
// and the closed fix parts opened from it.
func (s *Service) ReviewHistory(ctx context.Context, ticket int64) (ReviewHistory, error) {
	is, err := s.T.GetIssue(ctx, ticket)
	if err != nil {
		return ReviewHistory{}, fmt.Errorf("get issue #%d: %w", ticket, err)
	}
	h := ReviewHistory{Ticket: is}
	prs, err := s.T.ListPullRequests(ctx)
	if err != nil {
		return ReviewHistory{}, fmt.Errorf("list pull requests: %w", err)
	}
	var linked []forge.PullRequest
	for _, pr := range prs {
		if n, ok := LinkedIssue(pr); ok && n == ticket && !slices.ContainsFunc(linked, func(p forge.PullRequest) bool { return p.Number == pr.Number }) {
			linked = append(linked, pr)
		}
	}
	slices.SortFunc(linked, func(a, b forge.PullRequest) int { return int(a.Number - b.Number) })
	comments, err := s.T.ListComments(ctx, ticket)
	if err != nil {
		return ReviewHistory{}, fmt.Errorf("list comments of #%d: %w", ticket, err)
	}
	h.FailedRuns += failedReviewerRuns(comments)
	parts, err := s.closedFixParts(ctx, ticket, comments)
	if err != nil {
		return ReviewHistory{}, err
	}
	for _, pr := range linked {
		recs, err := s.pullReviews(ctx, ticket, pr)
		if err != nil {
			return ReviewHistory{}, err
		}
		for i := range recs {
			recs[i].FixParts = parts[recs[i].ID]
		}
		h.Reviews = append(h.Reviews, recs...)
		prComments, err := s.T.ListComments(ctx, pr.Number)
		if err != nil {
			return ReviewHistory{}, fmt.Errorf("list comments of #%d: %w", pr.Number, err)
		}
		h.FailedRuns += failedReviewerRuns(prComments)
	}
	return h, nil
}

// pullReviews reads the engine's reviews of one pull request, in order.
func (s *Service) pullReviews(ctx context.Context, ticket int64, pr forge.PullRequest) ([]ReviewRecord, error) {
	reviews, err := s.T.ListReviews(ctx, pr.Number)
	if err != nil {
		return nil, fmt.Errorf("list reviews of #%d: %w", pr.Number, err)
	}
	var out []ReviewRecord
	for _, rv := range reviews {
		body := strings.TrimSpace(rv.Body)
		if rv.Author != s.Bot || !strings.HasPrefix(body, aiReviewHeading) {
			continue
		}
		rec := ReviewRecord{Pull: pr, ID: rv.ID, URL: rv.URL, Submitted: rv.SubmittedAt, Body: rv.Body}
		rec.Runs, _ = usage.ReadAll(rv.Body) // a malformed record leaves the runs it could read
		if p, ok, _ := readPriorReview(rv, body, ticket); ok {
			rec.Round, rec.Head, rec.Blocking = p.Round, p.Head, p.Blocking
		} else {
			rec.Approve, rec.Round = true, 1
			if n := len(out); n > 0 {
				rec.Round = out[n-1].Round + 1
			}
			_, flat := unfoldReport(body) // #602
			for _, f := range parseFindings(flat) {
				if f.Blocking {
					rec.Blocking = append(rec.Blocking, f)
				}
			}
		}
		if n := len(out); n > 0 {
			out[n-1].Followed = true
			out[n-1].Previous, out[n-1].Unparsed = ParsePreviousFindings(body)
		}
		out = append(out, rec)
	}
	return out, nil
}

// closedFixParts reads the findings of each closed fix part of the ticket, by the id of the review it
// was opened from: the ticket's fix-round claim ties the review to an entry, and the part's fix-part
// marker to the same entry.
func (s *Service) closedFixParts(ctx context.Context, ticket int64, comments []forge.Comment) (map[int64][][]FixPartFinding, error) {
	entries := map[int64]int64{} // entry → review id
	for _, c := range comments {
		if c.Author != s.Bot {
			continue
		}
		for _, m := range fixRoundSource.FindAllStringSubmatch(c.Body, -1) {
			if m[1] != strconv.FormatInt(ticket, 10) {
				continue
			}
			entry, _ := strconv.ParseInt(m[2], 10, 64)
			review, _ := strconv.ParseInt(m[3], 10, 64)
			if _, seen := entries[entry]; !seen { // the oldest claim wins, as fixRoundClaim reads it
				entries[entry] = review
			}
		}
	}
	out := map[int64][][]FixPartFinding{}
	if len(entries) == 0 {
		return out, nil
	}
	parts, err := s.partsOf(ctx, ticket)
	if err != nil {
		return nil, err
	}
	for _, p := range parts {
		if p.Open {
			continue
		}
		for entry, review := range entries {
			if strings.Contains(p.Body, fmt.Sprintf(fixPartFmt, ticket, entry)) {
				out[review] = append(out[review], ParseFixPartFindings(p.Body))
			}
		}
	}
	return out, nil
}

// WorkHistory is what `harness eval` scores a replayed implementer run against (#402): the agent's
// first run on the ticket and the pull request that was merged for it.
type WorkHistory struct {
	Ticket forge.Issue
	// Run is the comment of the agent's first run (round 1 of the ticket's first stay in its state),
	// nil when the agent never ran; Runs are the runs it reports (usage.ReadAll): the run's record, and
	// one per resumed segment.
	Run  *forge.Comment
	Runs []usage.Run
	// Pull is the merged pull request linked to the ticket, the lowest-numbered one when several were,
	// nil when none was merged.
	Pull *forge.PullRequest
}

// WorkHistory reads the first run of the named agent on the ticket and the ticket's merged pull
// request.
func (s *Service) WorkHistory(ctx context.Context, ticket int64, agentName string) (WorkHistory, error) {
	is, err := s.T.GetIssue(ctx, ticket)
	if err != nil {
		return WorkHistory{}, fmt.Errorf("get issue #%d: %w", ticket, err)
	}
	h := WorkHistory{Ticket: is}
	comments, err := s.T.ListComments(ctx, ticket)
	if err != nil {
		return WorkHistory{}, fmt.Errorf("list comments of #%d: %w", ticket, err)
	}
	next := false // the record before never started: this round takes its place
	for _, rec := range claimRecords(comments, s.Bot, agentName, -1) {
		if unstarted(rec.comment) {
			next = true
			continue
		}
		if rec.round == 1 || next {
			c := rec.comment
			h.Run = &c
			h.Runs, _ = usage.ReadAll(c.Body) // a malformed record leaves the runs it could read
			break
		}
	}
	merged, err := s.T.ListMergedPullRequests(ctx)
	if err != nil {
		return WorkHistory{}, fmt.Errorf("list merged pull requests: %w", err)
	}
	for _, pr := range merged {
		if n, ok := LinkedIssue(pr); ok && n == ticket && (h.Pull == nil || pr.Number < h.Pull.Number) {
			p := pr
			h.Pull = &p
		}
	}
	return h, nil
}

// failedReviewerRuns counts the reviewer runs whose record says they failed.
func failedReviewerRuns(comments []forge.Comment) int {
	n := 0
	for _, c := range comments {
		runs, _ := usage.ReadAll(c.Body)
		for _, r := range runs {
			if r.Record != nil && r.Record.Agent == "reviewer" && r.Record.Outcome != usage.OK && !r.Deferred {
				n++
			}
		}
	}
	return n
}
