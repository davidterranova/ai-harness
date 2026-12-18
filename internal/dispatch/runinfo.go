package dispatch

import "git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"

// RunInfo is what one of the bot's comments says about an agent run, for reports.
type RunInfo struct {
	Agent   string
	CostUSD float64
	Failed  bool
}

// ParseRun reads a bot comment: a run report or failure, or nothing (ok false) for other comments
// and placeholders of runs still going. It reads the comment's usage record, else its last footer
// (usage.Read).
//
// It reads one comment and does not check its author or whether another comment reports the
// same run: to count runs, use usage.Counter, which does both.
//
// Only tests still use it: the budget check and the digest read runs with usage.Counter.
func ParseRun(body string) (RunInfo, bool) {
	run, ok, _ := usage.Read(body)
	if !ok {
		return RunInfo{}, false
	}
	return RunInfo{Agent: run.Agent, CostUSD: run.CostUSD, Failed: run.Failed}, true
}
