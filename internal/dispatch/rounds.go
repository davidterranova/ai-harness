package dispatch

import (
	"math"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// The review round limits. The cap is how many reviews that request changes the reviewer may post
// before the ticket stops for a human; the ceiling bounds the review rounds one command may grant. A
// repository sets them with limits.review_rounds and limits.max_review_rounds in project.yaml.
const (
	// DefaultReviewRounds is the review round cap of a repository that sets no limits.review_rounds.
	DefaultReviewRounds = 3
	// DefaultMaxGrantedRounds is the most review rounds one command may grant in a repository that
	// sets no limits.max_review_rounds. It is the ceiling of a grant, not the cap.
	DefaultMaxGrantedRounds = 5
)

// reviewRounds is the review round cap: the repository's, or DefaultReviewRounds.
func (s *Service) reviewRounds() int {
	if s.States != nil && s.States.Project.ReviewRounds != nil {
		return *s.States.Project.ReviewRounds
	}
	return DefaultReviewRounds
}

// grantCeiling is the most review rounds one command may grant: the repository's, or
// DefaultMaxGrantedRounds.
func (s *Service) grantCeiling() int {
	if s.States != nil && s.States.Project.MaxReviewRounds != nil {
		return *s.States.Project.MaxReviewRounds
	}
	return DefaultMaxGrantedRounds
}

// suggestedRounds is the n the stop at the cap suggests for `/ai retry --rounds <n>`: 2, or the grant
// ceiling when that is lower.
func (s *Service) suggestedRounds() int { return min(2, s.grantCeiling()) }

// roundsHint is what the stop at the cap suggests to a ticket with the given budget (0 for no limit)
// whose runs sp counts, for k more rounds. It names a budget only when the ticket is close to its
// budget: when no estimate of a round's cost exists, or when the budget left is less than k rounds.
// The budget is the spend plus k rounds, else the one "Ticket budget reached" suggests, in whole
// dollars and at most the ceiling. Once the spend reached the ceiling, it says to raise the ceiling.
// It only chooses what a message suggests: no command reads it.
func (s *Service) roundsHint(budget float64, sp *spend, k int) nextactions.ReviewStop {
	hint := nextactions.ReviewStop{Rounds: k}
	if budget <= 0 {
		return hint
	}
	spent, ceiling := sp.total, s.budgetCeiling()
	if ceiling > 0 && spent >= ceiling {
		hint.RaiseCeiling = true
		return hint
	}
	est, ok := s.roundCost(sp)
	if ok && budget-spent >= est*float64(k) {
		return hint
	}
	usd := s.suggestedBudget(spent, budget)
	if ok {
		// To the cent first, so a float error never adds a dollar.
		usd = math.Ceil(math.Round((spent+est*float64(k))*100) / 100)
		if ceiling > 0 {
			usd = math.Min(usd, math.Floor(ceiling))
		}
	}
	hint.BudgetUSD = int(usd)
	return hint
}
