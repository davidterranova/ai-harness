package agent

import (
	"maps"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// sessionUsage is what a CLI session has used after a call, as result events report it: the cost, and the
// usage of each model. In the event of a resumed call, both cover the whole session, while its turns, its
// duration and its `usage` cover the call alone (#717).
type sessionUsage struct {
	costUSD float64
	byModel map[string]usage.Usage
}

// callUsage returns what the call that ended with the event r added to its session, whose earlier calls
// had used before (nil for a fresh session, or one the runner did not see), and what the session has used
// after it. An event that covers the call alone counts as reported.
func callUsage(r cliResult, before *sessionUsage) (call, after sessionUsage) {
	reported := sessionUsage{costUSD: r.CostUSD, byModel: r.perModel()}
	switch {
	case before == nil:
		return reported, reported
	case !coversSession(r, *before):
		return reported, before.plus(reported)
	}
	after = reported
	if after.byModel == nil {
		after.byModel = before.byModel
	}
	return reported.over(*before), after
}

// coversSession tells whether the cost and the per-model figures of the event r of a resumed call cover
// its session, whose earlier calls had used before: the prompt tokens per model then reach the earlier
// ones plus the call's own. A call that did no turn may name no model: its cost is then the session's when
// it reaches the earlier one.
func coversSession(r cliResult, before sessionUsage) bool {
	if len(r.ModelUsage) == 0 {
		return r.NumTurns == 0 && r.CostUSD >= before.costUSD
	}
	return promptTokens(sumOf(r.perModel())) >= promptTokens(sumOf(before.byModel))+promptTokens(r.tokens())
}

// over returns what s has beyond before, never below 0, without the models that did nothing more.
func (s sessionUsage) over(before sessionUsage) sessionUsage {
	out := sessionUsage{costUSD: usage.Usage{CostUSD: s.costUSD}.Over(usage.Usage{CostUSD: before.costUSD}).CostUSD}
	for model, u := range s.byModel {
		added := u.Over(before.byModel[model])
		if added == (usage.Usage{}) {
			continue
		}
		if out.byModel == nil {
			out.byModel = map[string]usage.Usage{}
		}
		out.byModel[model] = added
	}
	return out
}

// plus returns the sum of s and t.
func (s sessionUsage) plus(t sessionUsage) sessionUsage {
	out := sessionUsage{costUSD: s.costUSD + t.costUSD, byModel: maps.Clone(s.byModel)}
	if out.byModel == nil {
		out.byModel = map[string]usage.Usage{}
	}
	for model, u := range t.byModel {
		out.byModel[model] = out.byModel[model].Add(u)
	}
	return out
}

// sumOf is the usage of all the models of byModel together.
func sumOf(byModel map[string]usage.Usage) usage.Usage {
	var sum usage.Usage
	for _, u := range byModel {
		sum = sum.Add(u)
	}
	return sum
}

// promptTokens are all the prompt tokens of u: uncached, read from the cache and written to it. Caching
// moves tokens between the three and does not change their sum.
func promptTokens(u usage.Usage) int { return u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens }

// session returns what the session id had used after its latest call; nil when c ran none of its calls.
func (c *ClaudeCLI) session(id string) *sessionUsage {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s, ok := c.sessions[id]; ok {
		return &s
	}
	return nil
}

// setSession keeps what the session id has used after a call, for a call that resumes it.
func (c *ClaudeCLI) setSession(id string, s sessionUsage) {
	if id == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sessions == nil {
		c.sessions = map[string]sessionUsage{}
	}
	c.sessions[id] = s
}
