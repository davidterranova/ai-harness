package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// resumeCostTolerance absorbs the rounding of the CLI's cost figures, in dollars.
const resumeCostTolerance = 1e-6

// promptTokens are all the prompt tokens of u: uncached, read from the cache and written to it. Caching
// moves tokens between the three and does not change their sum.
func promptTokens(u usage.Usage) int { return u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens }

// resumeProblems lists what is wrong with the Result of a resumed call of one turn, given the Result of
// its session's first call and the resumed call's raw result event ev: each figure must be the call's
// own, not the session's (#612, TD-8). The event's usage covers the call alone; its cost and per-model
// figures may cover the session, which their prompt tokens tell. No check compares the costs of the two
// calls: prompt caching can make the resumed one cost more.
func resumeProblems(first, resumed Result, ev cliResult) []string {
	total := func(r Result) usage.Usage {
		return usage.Usage{InputTokens: r.InputTokens, OutputTokens: r.OutputTokens, CacheReadTokens: r.CacheReadTokens, CacheWriteTokens: r.CacheWriteTokens}
	}
	f, r := total(first), total(resumed)
	own := usage.Usage{InputTokens: ev.Usage.InputTokens, OutputTokens: ev.Usage.OutputTokens,
		CacheReadTokens: ev.Usage.CacheReadTokens, CacheWriteTokens: ev.Usage.CacheWriteTokens}
	var byModel, perModel usage.Usage
	for _, u := range resumed.ByModel {
		byModel = byModel.Add(u)
	}
	for _, u := range ev.ModelUsage {
		perModel = perModel.Add(usage.Usage{InputTokens: u.InputTokens, CacheReadTokens: u.CacheReadTokens, CacheWriteTokens: u.CacheWriteTokens})
	}

	var problems []string
	bad := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	if resumed.Turns != 1 {
		bad("turns = %d, want 1, the call's own (first call: %d)", resumed.Turns, first.Turns)
	}
	if p := promptTokens(r); p <= 0 || p >= promptTokens(f) {
		bad("prompt tokens = %d, want above 0 and below the first call's %d, which made more requests", p, promptTokens(f))
	}
	for _, c := range []struct {
		figure       string
		got, session int
	}{
		{"prompt tokens", promptTokens(r), promptTokens(f) + promptTokens(own)},
		{"output tokens", r.OutputTokens, f.OutputTokens + own.OutputTokens},
		{"prompt tokens by model", promptTokens(byModel), promptTokens(f) + promptTokens(own)},
		{"output tokens by model", byModel.OutputTokens, f.OutputTokens + own.OutputTokens},
	} {
		if c.got >= c.session {
			bad("%s = %d cover the session: the first call's and the call's own make %d", c.figure, c.got, c.session)
		}
	}
	most, what := ev.CostUSD, "the CLI's cost of the call"
	if promptTokens(perModel) >= promptTokens(f)+promptTokens(own) {
		most, what = ev.CostUSD-first.CostUSD, "the CLI's cost, which covers the session, less the first call's"
	}
	switch {
	case resumed.CostUSD <= 0:
		bad("cost = $%v, want it above 0", resumed.CostUSD)
	case resumed.CostUSD > most+resumeCostTolerance:
		bad("cost = $%v, want at most $%v, %s", resumed.CostUSD, most, what)
	}
	return problems
}

// AC-9, AC-22, FR-8: the check of a resumed call passes on the call's own figures, whatever they cost, and
// names each figure that covers the session. The first call made two requests of 1,000 prompt tokens, the
// resumed one a third.
func TestResumeProblems(t *testing.T) {
	const model = "claude-haiku-5-5"
	first := Result{Turns: 2, InputTokens: 2000, OutputTokens: 20, CostUSD: 0.00030}
	// event is the CLI's result event of the resumed call: its own usage, and the given per-model figures
	// and cost.
	event := func(modelPrompt, modelOutput int, cost float64) cliResult {
		t.Helper()
		var ev cliResult
		raw := fmt.Sprintf(`{"type":"result","num_turns":1,"total_cost_usd":%g,"usage":{"input_tokens":100,"cache_read_input_tokens":900,"output_tokens":10},`+
			`"modelUsage":{%q:{"inputTokens":%d,"outputTokens":%d,"costUSD":%g}}}`, cost, model, modelPrompt, modelOutput, cost)
		if err := json.Unmarshal([]byte(raw), &ev); err != nil {
			t.Fatal(err)
		}
		return ev
	}
	// result is a Result of the resumed call, 900 of its prompt tokens read from the cache.
	result := func(turns, prompt, output, modelPrompt, modelOutput int, cost float64) Result {
		return Result{Turns: turns, InputTokens: prompt - 900, CacheReadTokens: 900, OutputTokens: output, CostUSD: cost,
			ByModel: map[string]usage.Usage{model: {InputTokens: modelPrompt, OutputTokens: modelOutput}}}
	}
	session := event(3000, 30, 0.00045)
	tests := map[string]struct {
		resumed Result
		ev      cliResult
		want    []string // a part of each problem, in order
	}{
		"own figures, an event of the session":        {result(1, 1000, 10, 1000, 10, 0.00015), session, nil},
		"own figures, an event of the call":           {result(1, 1000, 10, 1000, 10, 0.00015), event(1000, 10, 0.00015), nil},
		"dearer than the first, event of the call":    {result(1, 1000, 10, 1000, 10, 0.00090), event(1000, 10, 0.00090), nil},
		"dearer than the first, event of the session": {result(1, 1000, 10, 1000, 10, 0.00090), event(3000, 30, 0.00120), nil},
		"a background request in the model usage":     {result(1, 1000, 10, 1050, 12, 0.00016), event(1050, 12, 0.00016), nil},
		"the session's turns":                         {result(3, 1000, 10, 1000, 10, 0.00015), session, []string{"turns = 3"}},
		"the session's tokens": {result(1, 3000, 30, 1000, 10, 0.00015), session,
			[]string{"prompt tokens = 3000, want", "prompt tokens = 3000 cover the session", "output tokens = 30 cover the session"}},
		"the session's tokens by model": {result(1, 1000, 10, 3000, 30, 0.00015), session,
			[]string{"prompt tokens by model = 3000", "output tokens by model = 30"}},
		"the session's cost": {result(1, 1000, 10, 1000, 10, 0.00045), session, []string{"cost = $0.00045"}},
		"no cost":            {result(1, 1000, 10, 1000, 10, 0), session, []string{"cost = $0, want it above 0"}},
		"no tokens":          {Result{Turns: 1, CostUSD: 0.00015}, session, []string{"prompt tokens = 0"}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) { wantProblems(t, resumeProblems(first, tc.resumed, tc.ev), tc.want) })
	}
}

// The figures measured with CLI 2.1.358, uncached, read by ParseResult: every total of the resumed call
// but its turns covers the session, and the check says so. This stays true of the check once ParseResult
// or Run corrects the figures, so the Result is written out here.
func TestResumeProblemsOnTheMeasuredFigures(t *testing.T) {
	const model = "claude-haiku-5-5"
	var ev cliResult
	raw := `{"type":"result","num_turns":1,"total_cost_usd":0.00045,"usage":{"input_tokens":1000,"output_tokens":10},"modelUsage":{"` + model + `":{"inputTokens":3000,"outputTokens":30,"costUSD":0.00045}}}`
	if err := json.Unmarshal([]byte(raw), &ev); err != nil {
		t.Fatal(err)
	}
	first := Result{Turns: 2, InputTokens: 2000, OutputTokens: 20, CostUSD: 0.00030}
	resumed := Result{Turns: 1, InputTokens: 3000, OutputTokens: 30, CostUSD: 0.00045,
		ByModel: map[string]usage.Usage{model: {InputTokens: 3000, OutputTokens: 30, CostUSD: 0.00045}}}
	wantProblems(t, resumeProblems(first, resumed, ev), []string{"prompt tokens = 3000, want", "prompt tokens = 3000 cover", "output tokens = 30 cover",
		"prompt tokens by model = 3000", "output tokens by model = 30", "cost = $0.00045"})
}

// wantProblems checks that got holds one problem per entry of want, in order, each with that text.
func wantProblems(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("problems = %q, want %d matching %q", got, len(want), want)
	}
	for i, w := range want {
		if !strings.Contains(got[i], w) {
			t.Errorf("problem %d = %q, want it to hold %q", i, got[i], w)
		}
	}
}
