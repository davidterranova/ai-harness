package main

import (
	"context"
	"fmt"
	"slices"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
)

// signals fills stats.Signals with the readers of the dispatch package, which run the engine's trust
// checks, so that stats never imports dispatch.
type signals struct{ s *dispatch.Service }

// reviewKinds maps the review outcomes of dispatch to the events of stats.
var reviewKinds = map[string]stats.EventKind{
	dispatch.ReviewChanges: stats.EventReviewChanges,
	dispatch.ReviewApprove: stats.EventReviewApprove,
	dispatch.ReviewRestart: stats.EventReviewRestart,
	dispatch.ReviewGrant:   stats.EventReviewGrant,
	dispatch.ReviewStop:    stats.EventReviewStop,
}

func (g signals) HasEvent(body string) bool { return dispatch.HasOutcome(body) }

func (g signals) Events(ctx context.Context, is forge.Issue, items stats.Items) ([]stats.Event, error) {
	comments := items.Comments
	var out []stats.Event
	for _, q := range dispatch.QuestionRounds(comments, g.s.Bot) {
		out = append(out, stats.Event{Kind: stats.EventQuestion, Agent: q.Agent, At: q.At, Count: q.Questions, OK: q.OK})
	}
	raises, err := g.s.BudgetRaises(ctx, is, comments)
	if err != nil {
		return nil, fmt.Errorf("budget raises: %w", err)
	}
	for _, r := range raises {
		out = append(out, stats.Event{Kind: stats.EventBudgetRaise, Agent: stats.NoAgent, At: r.At, USD: r.USD})
	}
	reviews, err := g.s.ReviewOutcomes(ctx, is.Number, comments)
	if err != nil {
		return nil, fmt.Errorf("review count: %w", err)
	}
	for _, r := range reviews {
		out = append(out, stats.Event{Kind: reviewKinds[r.Kind], Agent: r.Agent, At: r.At, Count: r.Rounds})
	}
	for _, c := range dispatch.CommandReplies(replyItems(items), g.s.Bot) {
		out = append(out, stats.Event{Kind: stats.EventCommand, Agent: stats.NoAgent, At: c.At, Verb: c.Verb, Refused: c.Refused})
	}
	return out, nil
}

// replyItems are the comments of a ticket and of its pull requests, and the line comments of these,
// where the engine replies to commands.
func replyItems(items stats.Items) []dispatch.ReplyItem {
	var out []dispatch.ReplyItem
	for _, c := range append(slices.Clone(items.Comments), items.PullComments...) {
		out = append(out, dispatch.ReplyItem{ID: c.ID, Author: c.Author, Body: c.Body, At: c.CreatedAt})
	}
	for _, l := range items.Lines {
		out = append(out, dispatch.ReplyItem{ID: l.ID, Author: l.Author, Body: l.Body, At: l.CreatedAt})
	}
	return out
}

// Reviewer is the agent of the review count, whose runs the reviewer breakdown counts.
func (g signals) Reviewer() string { return dispatch.ReviewerAgent }

func (g signals) Findings(ticket int64, review forge.Review) ([]stats.Event, error) {
	findings, ok, err := g.s.BlockingFindings(ticket, review)
	if err != nil || !ok {
		return nil, err
	}
	event := stats.Event{Kind: stats.EventFinding, Agent: dispatch.ReviewerAgent, At: review.SubmittedAt}
	if len(findings) == 0 { // changes requested, and no blocking finding the engine can read
		return []stats.Event{event}, nil
	}
	out := make([]stats.Event, 0, len(findings))
	for _, f := range findings {
		e := event
		e.Class = f.Class
		e.Finding = &stats.FindingDetail{Subject: f.Subject, Anchor: f.TaggedAnchor(), Discussion: f.Discussion, IDs: f.IDs}
		out = append(out, e)
	}
	return out, nil
}
