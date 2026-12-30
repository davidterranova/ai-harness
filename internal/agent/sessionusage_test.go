package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// resultEvent is a result event of the session id: the call's turns and own usage, and the reported cost
// and per-model figures.
func resultEvent(id, subtype string, turns int, own usage.Usage, cost float64, models map[string]usage.Usage) string {
	per := map[string]map[string]any{}
	for m, u := range models {
		per[m] = map[string]any{"inputTokens": u.InputTokens, "outputTokens": u.OutputTokens,
			"cacheReadInputTokens": u.CacheReadTokens, "cacheCreationInputTokens": u.CacheWriteTokens, "costUSD": u.CostUSD}
	}
	b, err := json.Marshal(map[string]any{"type": "result", "subtype": subtype, "is_error": subtype != "success", "result": "ok",
		"session_id": id, "num_turns": turns, "duration_ms": turns * 1000, "total_cost_usd": cost, "modelUsage": per,
		"usage": map[string]any{"input_tokens": own.InputTokens, "output_tokens": own.OutputTokens,
			"cache_read_input_tokens": own.CacheReadTokens, "cache_creation_input_tokens": own.CacheWriteTokens}})
	if err != nil {
		panic(err)
	}
	return string(b)
}

// tok is a usage of in uncached, out output and read cache-read tokens that cost cost.
func tok(in, out, read int, cost float64) usage.Usage {
	return usage.Usage{InputTokens: in, OutputTokens: out, CacheReadTokens: read, CostUSD: cost}
}

func sameUsage(a, b usage.Usage) bool {
	near := math.Abs(a.CostUSD-b.CostUSD) < 1e-9
	a.CostUSD, b.CostUSD = 0, 0
	return near && a == b
}

// Each call of a session counts only what it added to it (FR-1 to FR-5, NFR-2). The first call of a test
// is fresh, and each next one resumes the session.
func TestAResumedCallCountsOnlyWhatItAdded(t *testing.T) {
	const a, b, c = "model-a", "model-b", "model-c"
	type models = map[string]usage.Usage
	type want struct {
		total usage.Usage
		by    models
	}
	first := resultEvent(session, "success", 2, tok(100, 10, 1000, 0), 1, models{a: tok(100, 10, 1000, 1)})
	firstWant := want{tok(100, 10, 1000, 1), models{a: tok(100, 10, 1000, 1)}}
	tests := map[string]struct {
		events []string
		want   []want
	}{
		"AC-1: a check retry of the reported run": {
			[]string{
				resultEvent(session, "success", 177, tok(3789, 136989, 6258926, 0), 8.23, models{a: tok(3789, 136989, 6258926, 8.23)}),
				resultEvent(session, "success", 2, tok(4, 5412, 427157, 0), 8.49, models{a: tok(3793, 142401, 6686083, 8.49)}),
			},
			[]want{
				{tok(3789, 136989, 6258926, 8.23), models{a: tok(3789, 136989, 6258926, 8.23)}},
				{tok(4, 5412, 427157, 0.26), models{a: tok(4, 5412, 427157, 0.26)}},
			},
		},
		"AC-7, EC-1: a session resumed twice": {
			[]string{first,
				resultEvent(session, "success", 1, tok(10, 2, 1100, 0), 1.30, models{a: tok(110, 12, 2100, 1.30)}),
				resultEvent(session, "success", 1, tok(5, 1, 1200, 0), 1.45, models{a: tok(115, 13, 3300, 1.45)})},
			[]want{firstWant,
				{tok(10, 2, 1100, 0.30), models{a: tok(10, 2, 1100, 0.30)}},
				{tok(5, 1, 1200, 0.15), models{a: tok(5, 1, 1200, 0.15)}}},
		},
		"EC-2: a resumed call at its turn limit, then resumed": {
			[]string{first,
				resultEvent(session, "error_max_turns", 1, tok(10, 2, 1100, 0), 1.30, models{a: tok(110, 12, 2100, 1.30)}),
				resultEvent(session, "error_during_execution", 1, tok(5, 1, 1200, 0), 1.45, models{a: tok(115, 13, 3300, 1.45)})},
			[]want{firstWant,
				{tok(10, 2, 1100, 0.30), models{a: tok(10, 2, 1100, 0.30)}},
				{tok(5, 1, 1200, 0.15), models{a: tok(5, 1, 1200, 0.15)}}},
		},
		"AC-8, EC-3: a failed resume that reports the session": {
			[]string{first, resultEvent(session, "error_during_execution", 0, usage.Usage{}, 1, models{a: tok(100, 10, 1000, 1)})},
			[]want{firstWant, {}},
		},
		"AC-8, EC-3: a failed resume that reports the session's cost alone": {
			[]string{first, resultEvent(session, "error_during_execution", 0, usage.Usage{}, 1, nil)},
			[]want{firstWant, {}},
		},
		"AC-8, EC-3: a failed resume that reports nothing": {
			[]string{first, resultEvent(otherSession, "error_during_execution", 0, usage.Usage{}, 0, nil)},
			[]want{firstWant, {}},
		},
		"AC-9, EC-4: an event of the call alone, then one of the session": {
			[]string{first,
				resultEvent(session, "success", 1, tok(10, 2, 900, 0), 0.15, models{a: tok(10, 2, 900, 0.15)}),
				resultEvent(session, "success", 1, tok(5, 1, 1200, 0), 1.25, models{a: tok(115, 13, 3100, 1.25)})},
			[]want{firstWant,
				{tok(10, 2, 900, 0.15), models{a: tok(10, 2, 900, 0.15)}},
				{tok(5, 1, 1200, 0.10), models{a: tok(5, 1, 1200, 0.10)}}},
		},
		"AC-10, EC-5, EC-6: an idle model and a new one": {
			[]string{
				resultEvent(session, "success", 2, tok(100, 10, 1000, 0), 1.5, models{a: tok(100, 10, 1000, 1), b: tok(40, 4, 0, 0.5)}),
				resultEvent(session, "success", 1, tok(10, 2, 1100, 0), 2, models{a: tok(110, 12, 2100, 1.3), b: tok(40, 4, 0, 0.5), c: tok(7, 3, 0, 0.2)}),
			},
			[]want{
				{tok(140, 14, 1000, 1.5), models{a: tok(100, 10, 1000, 1), b: tok(40, 4, 0, 0.5)}},
				{tok(17, 5, 1100, 0.5), models{a: tok(10, 2, 1100, 0.3), c: tok(7, 3, 0, 0.2)}},
			},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			stream := filepath.Join(dir, "stream.jsonl")
			cli := &ClaudeCLI{Bin: fakeClaude(t, t.TempDir(), "cat '"+stream+"'")}
			resume := ""
			for i, ev := range tc.events {
				if err := os.WriteFile(stream, []byte(ev), 0o644); err != nil {
					t.Fatal(err)
				}
				res, err := cli.Run(context.Background(), Request{Agent: Agent{Name: "x", Timeout: time.Minute}, Task: "t", Dir: dir, Resume: resume})
				resume = session
				var raw cliResult
				if jerr := json.Unmarshal([]byte(ev), &raw); jerr != nil {
					t.Fatal(jerr)
				}
				if (err != nil) != raw.IsError {
					t.Fatalf("call %d: %v", i+1, err)
				}
				w := tc.want[i]
				got := usage.Usage{InputTokens: res.InputTokens, OutputTokens: res.OutputTokens, CacheReadTokens: res.CacheReadTokens, CacheWriteTokens: res.CacheWriteTokens, CostUSD: res.CostUSD}
				if !sameUsage(got, w.total) || !maps.EqualFunc(res.ByModel, w.by, sameUsage) || !slices.Equal(res.Models, slices.Sorted(maps.Keys(w.by))) {
					t.Errorf("call %d = %+v, by model %+v (%v); want %+v, %+v", i+1, got, res.ByModel, res.Models, w.total, w.by)
				}
				// FR-5: the turns and the duration as the CLI reports them.
				if res.Turns != raw.NumTurns || res.Duration != time.Duration(raw.DurationMS)*time.Millisecond {
					t.Errorf("call %d = %d turns, %s; want the event's %d, %dms", i+1, res.Turns, res.Duration, raw.NumTurns, raw.DurationMS)
				}
				var tl *TurnLimitError
				if errors.As(err, &tl) && tl.Result.CostUSD != res.CostUSD {
					t.Errorf("call %d: the TurnLimitError holds $%v, want the call's $%v", i+1, tl.Result.CostUSD, res.CostUSD)
				}
			}
		})
	}
}

// The cache-write tokens are corrected like the others (FR-2), and a session the runner did not see counts
// as reported.
func TestCallUsageOfCacheWritesAndOfAnUnknownSession(t *testing.T) {
	var ev cliResult
	raw := fmt.Sprintf(`{"num_turns":1,"total_cost_usd":0.5,"usage":{"cache_creation_input_tokens":20},"modelUsage":{%q:{"cacheCreationInputTokens":120,"costUSD":0.5}}}`, "m")
	if err := json.Unmarshal([]byte(raw), &ev); err != nil {
		t.Fatal(err)
	}
	before := &sessionUsage{costUSD: 0.4, byModel: map[string]usage.Usage{"m": {CacheWriteTokens: 100, CostUSD: 0.4}}}
	if call, _ := callUsage(ev, before); !sameUsage(call.byModel["m"], usage.Usage{CacheWriteTokens: 20, CostUSD: 0.1}) {
		t.Errorf("call = %+v, want 20 cache-write tokens and $0.10", call)
	}
	if call, _ := callUsage(ev, nil); !sameUsage(call.byModel["m"], usage.Usage{CacheWriteTokens: 120, CostUSD: 0.5}) {
		t.Errorf("call of an unknown session = %+v, want the event's figures", call)
	}
}
