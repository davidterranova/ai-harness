package main

import (
	"context"
	"fmt"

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

func (g signals) Events(ctx context.Context, ticket int64, comments []forge.Comment) ([]stats.Event, error) {
	var out []stats.Event
	for _, q := range dispatch.QuestionRounds(comments, g.s.Bot) {
		out = append(out, stats.Event{Kind: stats.EventQuestion, Agent: q.Agent, At: q.At, Count: q.Questions, OK: q.OK})
	}
	raises, err := g.s.BudgetRaises(ctx, ticket, comments)
	if err != nil {
		return nil, fmt.Errorf("budget raises: %w", err)
	}
	for _, r := range raises {
		out = append(out, stats.Event{Kind: stats.EventBudgetRaise, Agent: stats.NoAgent, At: r.At, USD: r.AddedUSD})
	}
	reviews, err := g.s.ReviewOutcomes(ctx, ticket, comments)
	if err != nil {
		return nil, fmt.Errorf("review count: %w", err)
	}
	for _, r := range reviews {
		out = append(out, stats.Event{Kind: reviewKinds[r.Kind], Agent: r.Agent, At: r.At, Count: r.Rounds})
	}
	return out, nil
}

func (g signals) Findings(ticket int64, review forge.Review) ([]stats.Event, error) {
	classes, ok, err := g.s.BlockingClasses(ticket, review)
	if err != nil || !ok {
		return nil, err
	}
	out := make([]stats.Event, 0, len(classes))
	for _, c := range classes {
		out = append(out, stats.Event{Kind: stats.EventFinding, Agent: dispatch.ReviewerAgent, At: review.SubmittedAt, Class: c})
	}
	return out, nil
}
