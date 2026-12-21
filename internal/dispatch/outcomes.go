package dispatch

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// The readers of this file give `harness stats` and the digest the outcomes the engine recorded on a
// ticket, read with the engine's own parsers and trust checks, over the ticket's whole life. Each
// event carries the time of the comment that records it; the caller places it in a period.

// ReviewerAgent is the agent the review count belongs to.
const ReviewerAgent = "reviewer"

// QuestionRound is one question round of an agent, and how a person answered it.
type QuestionRound struct {
	Agent     string // the agent that asked; "" when its comment has no run tag
	Questions int
	At        time.Time
	// OK is set when the answer took every recommendation (a plain `ok` after a question that offers
	// it), as the engine read it when it acted on the answer.
	OK bool
}

// QuestionRounds reads the question rounds in a ticket's comments, the bot's only. The answer to a
// round is the first comment of a person after it, before the bot's next question; whether it took
// every recommendation is read as tookEveryRecommendation reads it, over the comments up to the bot's
// next comment after the answer: the run the answer started. A later comment does not change it.
func QuestionRounds(comments []forge.Comment, bot string) []QuestionRound {
	sorted := slices.Clone(comments)
	slices.SortFunc(sorted, func(a, b forge.Comment) int { return cmp.Compare(a.ID, b.ID) })
	var out []QuestionRound
	for i, c := range sorted {
		if c.Author != bot {
			continue
		}
		info, ok := ParseQuestion(c.Body)
		if !ok {
			continue
		}
		out = append(out, QuestionRound{Agent: info.Agent, Questions: info.Questions, At: c.CreatedAt, OK: answeredOK(sorted[i:], bot)})
	}
	return out
}

// answeredOK tells whether the answer to the question that starts comments took every recommendation.
func answeredOK(comments []forge.Comment, bot string) bool {
	for i, c := range comments[1:] {
		if c.Author != bot {
			end := len(comments)
			for j := i + 2; j < len(comments); j++ {
				if comments[j].Author == bot {
					end = j + 1
					break
				}
			}
			return tookEveryRecommendation(comments[:end], bot, &comments[i+1])
		}
		if strings.Contains(c.Body, questionMarker) {
			return false // the bot asked again before anyone answered
		}
	}
	return false
}

// The kinds of ReviewOutcome.
const (
	ReviewChanges = reviewEventChanges
	ReviewApprove = reviewEventApprove
	ReviewRestart = reviewEventRestart
	ReviewGrant   = reviewEventGrant
	// ReviewStop is a stop at the review round cap, from the marker of the reviewer's run comment.
	ReviewStop = "stop"
)

// ReviewOutcome is one event of a ticket's review count that counts.
type ReviewOutcome struct {
	Kind  string // ReviewChanges, ReviewApprove, ReviewRestart, ReviewGrant or ReviewStop
	Agent string // the reviewer, or the agent of the run comment of a stop
	At    time.Time
	// Rounds is the review rounds a grant added: what it asked for, at most the grant ceiling.
	Rounds int
}

// ReviewOutcomes reads a ticket's review count as the engine reads it (reviewCount): its records of
// review rounds, approvals and fix rounds, and the grants that count, logging the ones it ignores;
// and the stops at the cap that the bot's run comments record.
func (s *Service) ReviewOutcomes(ctx context.Context, ticket int64, comments []forge.Comment) ([]ReviewOutcome, error) {
	var out []ReviewOutcome
	_, err := s.walkReviewCount(ctx, ticket, comments, math.MaxInt64, func(c forge.Comment, e reviewEvent) {
		o := ReviewOutcome{Kind: e.Kind, Agent: ReviewerAgent, At: c.CreatedAt}
		if e.Kind == reviewEventGrant {
			o.Rounds = min(e.Rounds, s.grantCeiling())
		}
		out = append(out, o)
	})
	if err != nil {
		return nil, err
	}
	for _, c := range comments {
		if c.Author != s.Bot {
			continue
		}
		if _, ok := nextactions.ParseReviewStop(c.Body, ticket); ok {
			agent := nextactions.RunAgent(c.Body)
			if agent == "" {
				agent = ReviewerAgent
			}
			out = append(out, ReviewOutcome{Kind: ReviewStop, Agent: agent, At: c.CreatedAt})
		}
	}
	return out, nil
}

// BudgetRaise is a budget a person gave a ticket with `--budget`, that the budget check accepts.
type BudgetRaise struct {
	At time.Time
	// USD is the ticket's new budget, at most the ceiling; AddedUSD is what it adds to the budget in
	// force before it, 0 when that one was no limit.
	USD, AddedUSD float64
}

// BudgetRaises reads the budget records of a ticket that the budget check accepts (raisedBudget),
// oldest first. The budget before the first one is the ticket's base budget: that of its size, else
// the repository's or the harness default (A-7).
//
// It logs the records it ignores that are older than the newest accepted one only: the budget check
// (TicketBudget), which `harness stats` and the digest run on the same comments, reads from the newest
// record back to the first it accepts and logs the ones it ignores on the way, so each ignored record
// is logged once.
func (s *Service) BudgetRaises(ctx context.Context, is forge.Issue, comments []forge.Comment) ([]BudgetRaise, error) {
	ticket := is.Number
	records := s.budgetRecords(comments)
	if len(records) == 0 {
		return nil, nil // no size to read, nor a parent to fetch
	}
	size, err := s.issueSize(ctx, is)
	if err != nil {
		return nil, fmt.Errorf("size of #%d: %w", ticket, err)
	}
	var out []BudgetRaise
	var ignored []budgetRecord
	before := s.sizedBudget(ticket, size).USD
	for _, r := range records {
		usd, ok, err := s.acceptedBudget(ctx, ticket, comments, nil, r)
		if err != nil {
			return nil, err
		}
		if !ok {
			ignored = append(ignored, r)
			continue
		}
		for _, i := range ignored {
			s.ignoredBudget(ticket, i)
		}
		ignored = nil
		raise := BudgetRaise{At: r.comment.CreatedAt, USD: usd}
		if before > 0 {
			raise.AddedUSD = usd - before
		}
		out = append(out, raise)
		before = usd
	}
	return out, nil
}

// BlockingClasses reads the classes of the blocking findings of a review the reviewer posted for
// ticket that requested changes, with the parser the fix part uses (parseFindings): one entry per
// finding, "" for one without a readable class. A review with no readable blocking finding gives one
// "". ok is false for an approval, and for a review the engine did not write.
func (s *Service) BlockingClasses(ticket int64, rv forge.Review) (classes []string, ok bool, err error) {
	body := strings.TrimSpace(rv.Body)
	if rv.Author != s.Bot || !strings.HasPrefix(body, aiReviewHeading) {
		return nil, false, nil
	}
	p, ok, err := readPriorReview(rv, body, ticket)
	if err != nil {
		return nil, false, fmt.Errorf("read review %d: %w", rv.ID, err)
	}
	if !ok {
		return nil, false, nil
	}
	for _, f := range p.Blocking {
		classes = append(classes, f.Class)
	}
	if len(classes) == 0 {
		classes = []string{""}
	}
	return classes, true, nil
}

// HasOutcome tells whether a comment of the bot holds a record an outcome counts: a review count
// record, a budget record or a reply to a command, which the engine writes on tickets where no agent
// may have run.
func HasOutcome(body string) bool {
	return reviewCountTag.MatchString(strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))) || budgetMarker.MatchString(body) ||
		replyMarker.MatchString(body) || lineReplyMarker.MatchString(body)
}

// UnknownVerb is the verb of a command that is not one (`/ai foo`).
const UnknownVerb = "(unknown)"

// ReplyItem is a comment that may be the engine's reply to a command: in a conversation, or in a
// line thread.
type ReplyItem struct {
	ID     int64
	Author string
	Body   string
	At     time.Time
}

// CommandReply is a command the engine answered, read from its replies.
type CommandReply struct {
	// Key is the command's reply marker: "<id>" for a command in a conversation, "line:<id>" for one in
	// a line comment.
	Key string
	// Verb is the command's verb, from the quote that opens the engine's reply (replyBody), or
	// UnknownVerb when it is not a command.
	Verb string
	// Refused is set when the latest reply to the command carries the refusal marker (refuse).
	Refused bool
	// At is the time of the first reply: when the engine answered the command.
	At time.Time
}

// replyQuote is the quote of the command that opens the engine's reply (replyBody).
var replyQuote = regexp.MustCompile(`(?m)^> @[^:\n]*: /ai ([a-z][a-z-]*)`)

// CommandReplies reads the commands the engine answered in items, the bot's comments only: one entry
// per command, keyed by its reply marker, oldest first. A command with several replies (a deferred
// one, a claim edited into the answer) counts once; the latest reply tells whether it was refused. A
// command from a person who may not command agents gets no reply, so it is not read.
func CommandReplies(items []ReplyItem, bot string) []CommandReply {
	sorted := slices.Clone(items)
	slices.SortStableFunc(sorted, func(a, b ReplyItem) int { return a.At.Compare(b.At) })
	byKey := map[string]int{}
	var out []CommandReply
	for _, it := range sorted {
		if it.Author != bot {
			continue
		}
		for _, key := range replyKeys(it.Body) {
			i, ok := byKey[key]
			if !ok {
				i = len(out)
				byKey[key] = i
				out = append(out, CommandReply{Key: key, Verb: quotedVerb(it.Body), At: it.At})
			}
			out[i].Refused = strings.Contains(it.Body, refusedTag)
		}
	}
	return out
}

// replyKeys are the keys of the reply markers in a comment.
func replyKeys(body string) []string {
	var out []string
	for _, m := range replyMarker.FindAllStringSubmatch(body, -1) {
		out = append(out, m[1])
	}
	for _, m := range lineReplyMarker.FindAllStringSubmatch(body, -1) {
		out = append(out, "line:"+m[1])
	}
	return out
}

// quotedVerb is the verb of the command a reply quotes, or UnknownVerb.
func quotedVerb(body string) string {
	m := replyQuote.FindStringSubmatch(body)
	if m == nil || !slices.Contains(commandVerbs, m[1]) {
		return UnknownVerb
	}
	return m[1]
}
