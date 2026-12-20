package eval

import (
	"context"
	"slices"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
)

// Scorer is the one place where an agent's eval differs (NFR-7): what its original runs were, and how
// a candidate run scores against them. The flags, the selection, the cost guard and the report's
// shared columns take any Scorer.
type Scorer interface {
	Agent() string
	// Originals reads the original runs of the ticket the set lists for the agent, one per listed run
	// and in its order, and the counts that go into the report's notes (such as failed original runs).
	// An error is a forge error: the ticket's runs are skipped with it (EC-13).
	Originals(ctx context.Context, src Source, t Ticket) ([]Original, map[string]int, error)
	// Score scores a candidate run of o: its result, and the error the run ended with.
	Score(o Original, res agent.Result, runErr error) Score
}

// Source is what a scorer reads the history from: the engine's own readers, on a read-only view.
type Source interface {
	ReviewHistory(ctx context.Context, ticket int64) (dispatch.ReviewHistory, error)
	FirstRefinement(ctx context.Context, ticket int64, agentName string) (dispatch.FirstRefinement, error)
}

// Original is an original run to replay, with the fields every agent shares.
type Original struct {
	Ticket   int64
	Round    int
	Designed bool // as the set says: only compared with HasDesign, for the mismatch flag
	// HasDesign says whether the description holds a design block now (FR-14): the report groups the
	// run by it.
	HasDesign bool
	// Skip is the reason the run cannot be replayed, "" when it can.
	Skip string

	Model, Effort string // "" when unknown (a run with only a footer, A-12)
	CostUSD       float64
	CostKnown     bool
	Turns         int
	Resumed       int // resumed segments summed into the cost and the turns (EC-15)
	// Substituted is set when the cost was unknown and the estimate is the highest known one (EC-12).
	Substituted bool
	// Flags are the scorer's own flags for the report line, such as an ambiguous round.
	Flags []string

	Spec dispatch.ReplaySpec
	// Checkout is the commit to check out (without the URL and the credentials), and Cutoff the start
	// of the run: the replay sees the history before it.
	Checkout CheckoutSpec
	Cutoff   time.Time
	// Truth is the agent's own ground truth, read only by its Scorer.
	Truth any
}

// Estimate is what a replay of o is expected to cost: the original's cost (A-6).
func (o Original) Estimate() float64 { return o.CostUSD }

// Score is a candidate run's score. Den 0 means n/a: the run is left out of the totals (EC-7).
type Score struct {
	Num, Den int
	// New are the candidate's findings that match no original one, unscored (FR-11).
	New []string
	// Counts are named counts the report sums, such as "unparsed_lines".
	Counts map[string]int
	// Questions is the refiner's question score, nil for the other agents.
	Questions *QuestionScore
}

// Scorers are the agents `harness eval --agent` takes.
var Scorers = map[string]Scorer{AgentReviewer: Reviewer{}, AgentRefiner: Refiner{}}

// ScorerFor returns the scorer of an agent, false when the eval does not support it.
func ScorerFor(name string) (Scorer, bool) {
	s, ok := Scorers[name]
	return s, ok
}

// SupportedAgents are the agents `--agent` takes, sorted.
func SupportedAgents() []string {
	var out []string
	for name := range Scorers {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}
