package usage

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"
)

func fullRecord() Record {
	return Record{
		Version: Version, RunID: "4711-c900", Agent: "implementer", Model: "claude-sonnet-5-5", Effort: "high",
		Turns: 12, DurationS: 93.25,
		Usage:   Usage{InputTokens: 120, OutputTokens: 900, CacheReadTokens: 40000, CacheWriteTokens: 3000, CostUSD: 0.123456789},
		Outcome: Failed, End: time.Date(2026, 12, 17, 21, 27, 18, 0, time.UTC),
		Ticket: 242, Workflow: "feature", WorkflowVersion: 9,
		Models: []Model{
			{Model: "claude-haiku-5-5", Usage: Usage{InputTokens: 20, OutputTokens: 100, CacheReadTokens: 1000, CacheWriteTokens: 500, CostUSD: 0.003456789}},
			{Model: "claude-sonnet-5-5", Usage: Usage{InputTokens: 100, OutputTokens: 800, CacheReadTokens: 39000, CacheWriteTokens: 2500, CostUSD: 0.12}},
		},
	}
}

func TestARecordReadsBackAsWritten(t *testing.T) {
	want := fullRecord()
	body := "✅ done\n\n<sub>implementer · … · ~$0.12 · v1.0.0 · [run](https://git/run/1)</sub>\n" + Format(want) + "\n\n<!-- ai-harness:run agent=implementer entry=1 round=1 -->"
	run, ok, err := Read(body)
	if !ok || err != nil || run.Record == nil {
		t.Fatalf("Read = %+v, %t, %v", run, ok, err)
	}
	if !reflect.DeepEqual(*run.Record, want) {
		t.Errorf("record = %+v\nwant     %+v", *run.Record, want)
	}
	if run.Key != "run 4711-c900" || run.Agent != "implementer" || run.CostUSD != 0.123456789 || !run.Failed {
		t.Errorf("run = %+v", run)
	}
}

func TestFormat(t *testing.T) {
	r := fullRecord()
	r.Agent = "a --> <b>"
	r.End = time.Date(2026, 12, 17, 22, 27, 18, 500, time.FixedZone("CET", 3600))
	got := Format(r)
	if !strings.HasPrefix(got, "<!-- ai-harness:usage {") || !strings.HasSuffix(got, "} -->") || strings.Count(got, "-->") != 1 || strings.Contains(got, "\n") {
		t.Errorf("Format = %s", got)
	}
	if !strings.Contains(got, `"end":"2026-12-17T21:27:18Z"`) {
		t.Errorf("the end time is not RFC 3339 in UTC to the second: %s", got)
	}
	run, ok, err := Read(got)
	if !ok || err != nil || run.Agent != r.Agent {
		t.Errorf("Read = %+v, %t, %v", run, ok, err)
	}
}

func TestSplit(t *testing.T) {
	tests := map[string]struct {
		total   Usage
		byModel map[string]Usage
		want    []Model
	}{
		"no per-model figures: all to the agent's model": {
			Usage{InputTokens: 10, CostUSD: 0.5}, nil,
			[]Model{{Model: "opus", Usage: Usage{InputTokens: 10, CostUSD: 0.5}}},
		},
		"a run that used nothing": {Usage{}, nil, []Model{{Model: "opus"}}},
		"figures that add up to the totals": {
			Usage{InputTokens: 30, CostUSD: 0.5},
			map[string]Usage{"opus": {InputTokens: 10, CostUSD: 0.25}, "haiku": {InputTokens: 20, CostUSD: 0.25}},
			[]Model{{Model: "haiku", Usage: Usage{InputTokens: 20, CostUSD: 0.25}}, {Model: "opus", Usage: Usage{InputTokens: 10, CostUSD: 0.25}}},
		},
		"the remainder goes to the agent's model": {
			Usage{InputTokens: 30, CacheReadTokens: 9, CostUSD: 0.5},
			map[string]Usage{"opus": {InputTokens: 10, CostUSD: 0.25}, "haiku": {InputTokens: 10, CacheReadTokens: 4, CostUSD: 0.125}},
			[]Model{{Model: "haiku", Usage: Usage{InputTokens: 10, CacheReadTokens: 4, CostUSD: 0.125}}, {Model: "opus", Usage: Usage{InputTokens: 20, CacheReadTokens: 5, CostUSD: 0.375}}},
		},
		"the remainder to the agent's model when only a subagent reported": {
			Usage{CostUSD: 0.5},
			map[string]Usage{"haiku": {CostUSD: 0.25}},
			[]Model{{Model: "haiku", Usage: Usage{CostUSD: 0.25}}, {Model: "opus", Usage: Usage{CostUSD: 0.25}}},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := Split("opus", tc.total, tc.byModel); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Split = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestNeutralise(t *testing.T) {
	rec := Format(fullRecord())
	for _, text := range []string{rec, strings.ToUpper(rec), "<!--ai-harness:usage {}-->", "see " + rec + " and " + rec} {
		got := Neutralise(text)
		if strings.Contains(strings.ToLower(got), "ai-harness:usage") {
			t.Errorf("Neutralise(%q) = %q", text, got)
		}
		if run, _, err := Read(got); run.Record != nil || err != nil {
			t.Errorf("Read(Neutralise(%q)) = %+v, %v", text, run, err)
		}
	}
	if got := Neutralise("plain text"); got != "plain text" {
		t.Errorf("Neutralise changed plain text: %q", got)
	}
}

func TestRead(t *testing.T) {
	foot := func(agent, cost string) string {
		return "<sub>" + agent + " · m · 1 turns · 1s · 1 in / 1 out tokens · ~$" + cost + " · v1.0.0 · [run](https://git/run/1)</sub>"
	}
	tests := map[string]struct {
		body      string
		ok        bool
		want      Run
		malformed bool
	}{
		"a footer of today": {"✅\n" + foot("reviewer", "0.71"), true, Run{Key: "footer " + foot("reviewer", "0.71"), Agent: "reviewer", CostUSD: 0.71, Engine: "v1.0.0"}, false},
		"a footer that mentions repository guidelines": {
			"<sub>reviewer · m · effort high · delegation off (catalog) · repository guidelines · 1 turns · 1s · 1 in / 1 out tokens · ~$0.71 · v1.0.0 · [run](https://git/run/1)</sub>", true,
			Run{Key: "footer <sub>reviewer · m · effort high · delegation off (catalog) · repository guidelines · 1 turns · 1s · 1 in / 1 out tokens · ~$0.71 · v1.0.0 · [run](https://git/run/1)</sub>", Agent: "reviewer", CostUSD: 0.71, Engine: "v1.0.0"}, false,
		},
		"a footer before the version": {
			"<sub>implementer · claude-sonnet-5-5 · 4 turns · 1m0s · 1 in / 2 out tokens · ~$1.50 · [run](https://git/run/8)</sub>", true,
			Run{Key: "footer <sub>implementer · claude-sonnet-5-5 · 4 turns · 1m0s · 1 in / 2 out tokens · ~$1.50 · [run](https://git/run/8)</sub>", Agent: "implementer", CostUSD: 1.5}, false,
		},
		"two footers: the last":   {"quoted " + foot("other", "9.00") + "\n\n" + foot("reviewer", "0.10"), true, Run{Key: "footer " + foot("reviewer", "0.10"), Agent: "reviewer", CostUSD: 0.1, Engine: "v1.0.0"}, false},
		"a failure with a footer": {"the `reviewer` agent stopped: boom\n\n" + foot("reviewer", "0.30"), true, Run{Key: "footer " + foot("reviewer", "0.30"), Agent: "reviewer", CostUSD: 0.3, Failed: true, Engine: "v1.0.0"}, false},
		"a budget stop":           {"💸 **Ticket budget reached**: …\n\n<!-- ai-harness:run agent=implementer entry=3 round=1 -->", true, Run{Agent: "implementer", Refused: true}, false},
		"a budget stop written before the change (EC-11)": {
			"💸 **Ticket budget reached**: agents have spent about $21.30 on this ticket and its pull requests, and its budget is $20.00, so the `implementer` agent did not start.\n\nTo go on: `/ai retry --budget 30`.\n\n<!-- ai-harness:run agent=implementer entry=3 round=1 -->", true,
			Run{Agent: "implementer", Refused: true, Budget: usd(20)}, false,
		},
		"a resolve-conflicts budget stop": {"💸 **Ticket budget reached**: agents have spent about $21.30 on this ticket and its pull requests, and its budget is $20.00, so the `conflict-resolver` agent did not start. …\n\n<!-- ai-harness:run agent=conflict-resolver entry=12 round=1 -->", true, Run{Agent: "conflict-resolver", Refused: true, Budget: usd(20)}, false},
		"a deferred budget stop":          {"💸 **Ticket budget reached**: …\n\n" + DeferredMarker + "until=x -->\n\n<!-- ai-harness:run agent=implementer entry=3 round=1 -->", true, Run{Agent: "implementer", Deferred: true}, false},
		"a pre-start job deadline":        {"⏱️ **The job ran out of time**: the `implementer` agent did not start.\n\n<!-- ai-harness:run agent=implementer entry=3 round=1 -->", true, Run{Agent: "implementer", Failed: true, Cause: CauseJobDeadline}, false},
		"the sweep's never-reported notice (TD-10, EC-10)": {
			"⚠️ **This run never reported.** Its job ended without a report: its runner was most likely lost. Comment `/ai retry` to run it again.\n\n<!-- ai-harness:run agent=implementer entry=3 round=1 -->", true,
			Run{Agent: "implementer", Failed: true, NeverReported: true}, false,
		},
		"the sweep's stale notice (TD-10)": {
			"⚠️ **This run never reported.** It has been working since 2026-12-20 10:00 UTC: its job most likely hit the runner's time limit or lost its runner. Post the command again to retry.\n\n", true,
			Run{Failed: true, NeverReported: true}, false,
		},
		"a deferred never-reported notice": {"⚠️ **This run never reported.**\n\n" + DeferredMarker + "until=x -->", true, Run{Deferred: true}, false},
		"another failure has no cause":     {"❌ **The `implementer` agent stopped:** boom\n\n<!-- ai-harness:run agent=implementer entry=3 round=1 -->", true, Run{Agent: "implementer", Failed: true}, false},
		"a placeholder":                    {"⏳ The `implementer` agent is working\n\n<sub>implementer · m · delegation off</sub>\n\n<!-- ai-harness:run agent=implementer entry=3 round=1 -->", false, Run{Agent: "implementer"}, false},
		"a malformed record":               {foot("reviewer", "0.10") + "\n<!-- ai-harness:usage {\"v\":1, -->", true, Run{Key: "footer " + foot("reviewer", "0.10"), Agent: "reviewer", CostUSD: 0.1, Engine: "v1.0.0"}, true},
		"a record that is not JSON":        {foot("reviewer", "0.10") + "\n<!-- ai-harness:usage v=1 cost=3 -->", true, Run{Key: "footer " + foot("reviewer", "0.10"), Agent: "reviewer", CostUSD: 0.1, Engine: "v1.0.0"}, true},
		"a record without a run id":        {foot("reviewer", "0.10") + "\n<!-- ai-harness:usage {\"v\":1,\"outcome\":\"ok\"} -->", true, Run{Key: "footer " + foot("reviewer", "0.10"), Agent: "reviewer", CostUSD: 0.1, Engine: "v1.0.0"}, true},
		"a record of an unknown version":   {foot("reviewer", "0.10") + "\n<!-- ai-harness:usage {\"v\":2,\"run_id\":\"1\",\"outcome\":\"ok\"} -->", true, Run{Key: "footer " + foot("reviewer", "0.10"), Agent: "reviewer", CostUSD: 0.1, Engine: "v1.0.0"}, true},
		"a record inside a line":           {foot("reviewer", "0.10") + "\nsee <!-- ai-harness:usage {\"v\":1,\"run_id\":\"x\",\"outcome\":\"ok\",\"cost_usd\":9} -->", true, Run{Key: "footer " + foot("reviewer", "0.10"), Agent: "reviewer", CostUSD: 0.1, Engine: "v1.0.0"}, false},
		"a record on a line of a diff": {
			"```diff\n+<!-- ai-harness:usage {\"v\":1,\"run_id\":\"x\",\"outcome\":\"ok\",\"cost_usd\":9} -->\n <!-- ai-harness:usage {nope} -->\n```\n\n" + foot("reviewer", "0.10"), true,
			Run{Key: "footer " + foot("reviewer", "0.10"), Agent: "reviewer", CostUSD: 0.1, Engine: "v1.0.0"}, false,
		},
		"nothing": {"**ai-harness**\n\n- moved back", false, Run{}, false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, ok, err := Read(tc.body)
			if ok != tc.ok || (ok && !reflect.DeepEqual(got, tc.want)) {
				t.Errorf("Read = %+v, %t; want %+v, %t", got, ok, tc.want, tc.ok)
			}
			if malformed := errors.Is(err, ErrMalformed); malformed != tc.malformed {
				t.Errorf("err = %v, want malformed %t", err, tc.malformed)
			}
		})
	}
}

// TestEngine: the engine version of a comment is its last run footer's, as written, and "" without a
// footer or a version (TD-9, EC-9); a run read with or without a record carries it.
func TestEngine(t *testing.T) {
	foot := func(version string) string {
		return "<sub>reviewer · m · 1 turns · 1s · 1 in / 1 out tokens · ~$0.10 · " + version + "[run](https://git/run/1)</sub>"
	}
	tests := map[string]struct{ body, want string }{
		"a later version":       {foot("v0.15.0 · "), "v0.15.0"},
		"the last release":      {foot("v0.14.1 · "), "v0.14.1"},
		"no version (pre-0.14)": {foot(""), ""},
		"a malformed version":   {foot("vnext · "), "vnext"},
		"two footers: the last": {foot("v0.14.1 · ") + "\n\n" + foot("v0.15.0 · "), "v0.15.0"},
		"no footer":             {"⚠️ **This run never reported.**", ""},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := Engine(tc.body); got != tc.want {
				t.Errorf("Engine = %q, want %q", got, tc.want)
			}
			if run, ok, _ := Read(tc.body); ok && run.Engine != tc.want {
				t.Errorf("Read gives engine %q, want %q", run.Engine, tc.want)
			}
		})
	}
	rec := Record{Version: Version, RunID: "1", Agent: "implementer", Outcome: Failed}
	body := "agent stopped: boom\n\n" + foot("v0.15.0 · ") + "\n" + Format(rec)
	runs, err := ReadAll(body)
	if err != nil || len(runs) != 1 || runs[0].Engine != "v0.15.0" || runs[0].NeverReported {
		t.Errorf("ReadAll = %+v, %v; want one run of engine v0.15.0", runs, err)
	}
	if run, ok, err := Read(body); !ok || err != nil || run.Engine != "v0.15.0" || run.Record == nil {
		t.Errorf("Read = %+v, %t, %v; want the record's run of engine v0.15.0", run, ok, err)
	}
}

// TestBeforeFooter: a comment's text ends before its last run footer, else before its first usage
// record that starts a line (#754 EC-9).
func TestBeforeFooter(t *testing.T) {
	const foot = "<sub>reviewer · m · 1 turns · 1s · 1 in / 1 out tokens · ~$0.10 · v0.15.0 · [run](https://git/run/1)</sub>"
	record := Format(Record{Version: Version, RunID: "1", Agent: "reviewer", Outcome: OK})
	tests := map[string]struct{ body, want string }{
		"a footer and its record":               {"text\n\n" + foot + "\n" + record, "text\n\n"},
		"a footer without a version":            {"text\n\n" + strings.Replace(foot, "v0.15.0 · ", "", 1), "text\n\n"},
		"a quoted footer before the real one":   {"see " + foot + " there\n\n" + foot + "\n" + record, "see " + foot + " there\n\n"},
		"a record only":                         {"text\n\n" + record + "\n" + record, "text\n\n"},
		"a record that does not start a line":   {"text " + record, "text " + record},
		"neither":                               {"text <sub>note</sub>", "text <sub>note</sub>"},
		"the footer of a placeholder is no run": {"⏳\n\n<sub>reviewer · m · delegation off</sub>", "⏳\n\n<sub>reviewer · m · delegation off</sub>"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := BeforeFooter(tc.body); got != tc.want {
				t.Errorf("BeforeFooter = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestTheCauseOfAFailedRun: a record's cause round-trips and is read on a failed run only; a record
// without one, or with a cause outside the set, still counts its cost, with no cause (FR-1, FR-4,
// NFR-1, NFR-2, EC-1, EC-3, EC-4, EC-5).
func TestTheCauseOfAFailedRun(t *testing.T) {
	end := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	tests := map[string]struct {
		outcome  Outcome
		cause    Cause
		deferred bool
		want     Cause
	}{
		"a turn limit":           {Failed, CauseTurnLimit, false, CauseTurnLimit},
		"checks":                 {Failed, CauseChecks, false, CauseChecks},
		"a record before causes": {Failed, "", false, ""},
		"an unknown cause":       {Failed, "gremlins", false, ""},
		"a deferred run":         {Failed, CauseOther, true, ""},
		"a run that did its job": {OK, CauseOther, false, ""},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			rec := Record{Version: Version, RunID: "7-c1", Agent: "implementer", Outcome: tc.outcome, End: end, Cause: tc.cause, Usage: Usage{CostUSD: 1.5}}
			if tc.deferred {
				rec.DeferredUntil = end.Add(time.Hour)
			}
			body := Format(rec)
			if has := strings.Contains(body, `"cause"`); has != (tc.cause != "") {
				t.Errorf("record %s: cause written %t, want %t", body, has, tc.cause != "")
			}
			run, ok, err := Read(body)
			if !ok || err != nil || run.Cause != tc.want || run.CostUSD != 1.5 || run.Record.Cause != tc.cause {
				t.Errorf("Read = %+v, %t, %v; want cause %q and $1.50", run, ok, err, tc.want)
			}
		})
	}
}

// TestAReaderWithoutTheCauseParsesARecordWithIt: a reader of version 1 that does not know the field
// reads a record that has it as before (NFR-1, AC-9).
func TestAReaderWithoutTheCauseParsesARecordWithIt(t *testing.T) {
	body := Format(Record{Version: Version, RunID: "7-c1", Agent: "implementer", Outcome: Failed, Cause: CauseTurnLimit, Usage: Usage{CostUSD: 2}})
	m := recordLine.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no record in %q", body)
	}
	var old struct {
		Version int     `json:"v"`
		RunID   string  `json:"run_id"`
		Outcome Outcome `json:"outcome"`
		CostUSD float64 `json:"cost_usd"`
	}
	dec := json.NewDecoder(strings.NewReader(m[1]))
	if err := dec.Decode(&old); err != nil || old.Version != 1 || old.RunID != "7-c1" || old.Outcome != Failed || old.CostUSD != 2 {
		t.Errorf("old reader = %+v, %v", old, err)
	}
}

// TestRecordsWrittenBeforeRefusalsParseAsBefore: records written before refusals were read apart (a
// failed run with its cause, a deferred run) parse and read as before, and are never refused (NFR-3,
// AC-24).
func TestRecordsWrittenBeforeRefusalsParseAsBefore(t *testing.T) {
	tests := map[string]struct {
		body string
		want Run
	}{
		"failed at the turn limit": {
			"❌ stopped\n<!-- ai-harness:usage {\"v\":1,\"run_id\":\"7-c1\",\"agent\":\"implementer\",\"model\":\"m\",\"turns\":3,\"duration_s\":1,\"input_tokens\":1,\"output_tokens\":1,\"cache_read_tokens\":0,\"cache_write_tokens\":0,\"cost_usd\":2.5,\"outcome\":\"failed\",\"end\":\"2026-12-14T09:00:00Z\",\"models\":[],\"cause\":\"turn_limit\"} -->",
			Run{Key: "run 7-c1", Group: "run 7-c1", Agent: "implementer", CostUSD: 2.5, Failed: true, Cause: CauseTurnLimit},
		},
		"deferred": {
			"⏸️ waits\n<!-- ai-harness:usage {\"v\":1,\"run_id\":\"7-c2\",\"agent\":\"reviewer\",\"model\":\"m\",\"turns\":3,\"duration_s\":1,\"input_tokens\":1,\"output_tokens\":1,\"cache_read_tokens\":0,\"cache_write_tokens\":0,\"cost_usd\":0.5,\"outcome\":\"failed\",\"end\":\"2026-12-14T09:00:00Z\",\"models\":[],\"deferred_until\":\"2026-12-14T12:00:00Z\"} -->",
			Run{Key: "run 7-c2", Group: "run 7-c2", Agent: "reviewer", CostUSD: 0.5, Deferred: true},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, ok, err := Read(tc.body)
			if !ok || err != nil || got.Record == nil {
				t.Fatalf("Read = %+v, %t, %v", got, ok, err)
			}
			got.Record = nil
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Read = %+v\nwant   %+v", got, tc.want)
			}
		})
	}
}

func TestCounter(t *testing.T) {
	rec := func(id string, cost float64) string {
		return Format(Record{Version: Version, RunID: id, Agent: "implementer", Outcome: OK, Usage: Usage{CostUSD: cost}})
	}
	foot := "<sub>implementer · m · 1 turns · 1s · 1 in / 1 out tokens · ~$0.12 · v1.0.0 · [run](https://git/run/1)</sub>"
	var logs bytes.Buffer
	c := Counter{Bot: "ai-bot", Log: slog.New(slog.NewTextHandler(&logs, nil))}
	comments := []struct {
		id           int64
		author, body string
		counts       bool
	}{
		{1, "ai-bot", "✅\n" + foot + "\n" + rec("1-c1", 0.123), true},
		{2, "ai-bot", "CI changes\n" + foot + "\n" + rec("1-c1", 0.123), false}, // the same run, on its pull request
		{1, "ai-bot", "✅\n" + foot + "\n" + rec("1-c1", 0.123), false},          // read twice
		{3, "ai-bot", "✅\n" + foot, true},                                       // an older comment
		{4, "ai-bot", "CI changes\n" + foot, false},                             // repeats its footer
		{5, "dev", "✅\n" + foot + "\n" + rec("2-c5", 1), false},                 // a person's
		{6, "ai-bot", "💸 Ticket budget reached", true},
		{7, "ai-bot", "💸 Ticket budget reached", true}, // another refusal
		{8, "ai-bot", "board sync moved it", false},
		{9, "ai-bot", "agent stopped: x\n<sub>implementer · m · ~$0.40 · [run](https://git/run/2)</sub>\n<!-- ai-harness:usage {nope} -->", true},
	}
	for _, cm := range comments {
		if ok := len(c.Add(7, cm.id, cm.author, cm.body)) > 0; ok != cm.counts {
			t.Errorf("comment %d (%s): counted %t, want %t", cm.id, cm.author, ok, cm.counts)
		}
	}
	if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), "issue=7") || !strings.Contains(logs.String(), "comment=9") {
		t.Errorf("logs = %s, want a warning naming issue 7 and comment 9", logs.String())
	}
}

// TestCounterWarnsOfAnUnknownCause: a failed run whose cause is outside the set still counts, without a
// cause, and is logged once as a warning naming the issue, the comment and the cause (NFR-3, EC-8); a
// known cause, an absent one and a successful run are not logged.
func TestCounterWarnsOfAnUnknownCause(t *testing.T) {
	rec := func(id string, out Outcome, cause Cause) string {
		return Format(Record{Version: Version, RunID: id, Agent: "implementer", Outcome: out, Cause: cause, Usage: Usage{CostUSD: 1}})
	}
	tests := []struct {
		name string
		body string
		warn bool
	}{
		{"an unknown cause", rec("1-c1", Failed, "turn_limt"), true},
		{"a known cause", rec("1-c2", Failed, CauseTurnLimit), false},
		{"no cause", rec("1-c3", Failed, ""), false},
		{"a successful run", rec("1-c4", OK, "turn_limt"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			c := Counter{Bot: "ai-bot", Log: slog.New(slog.NewTextHandler(&logs, nil))}
			runs := c.Add(7, 9, "ai-bot", tt.body)
			c.Add(7, 9, "ai-bot", tt.body) // read twice: logged once
			if len(runs) != 1 || runs[0].Cause != "" && tt.warn {
				t.Fatalf("runs = %+v, want one run without a cause", runs)
			}
			want := `cause of a failed run is not one this engine knows: counting it under (not recorded)" issue=7 comment=9 cause=turn_limt`
			if n := strings.Count(logs.String(), want); tt.warn && n != 1 || !tt.warn && logs.Len() != 0 {
				t.Errorf("logs = %q, want the warning %t", logs.String(), tt.warn)
			}
		})
	}
}

// A challenged refinement report holds the refiner's footer and record, then the challenger's: both
// runs count, each with its cost and outcome, and once each (FR-27, FR-28).
func TestReadAllReadsEveryRunOfAComment(t *testing.T) {
	rec := func(id, agent string, cost float64, out Outcome) string {
		return Format(Record{Version: Version, RunID: id, Agent: agent, Outcome: out, Usage: Usage{CostUSD: cost}})
	}
	foot := func(agent, cost string) string {
		return "<sub>" + agent + " · m · 1 turns · 1s · 1 in / 1 out tokens · ~$" + cost + " · v1.0.0 · [run](https://git/run/1)</sub>"
	}
	type run struct {
		agent  string
		cost   float64
		failed bool
	}
	tests := map[string]struct {
		body      string
		want      []run
		malformed bool
	}{
		"two records": {
			body: "📝 refined\n" + foot("refiner", "1.50") + "\n" + rec("9-c1", "refiner", 1.5, OK) + "\n" + foot("challenger", "0.70") + "\n" + rec("9-c1-challenger", "challenger", 0.7, Failed),
			want: []run{{"refiner", 1.5, false}, {"challenger", 0.7, true}},
		},
		"two footers, no record: the last, as Read": {
			body: "📝 refined\n" + foot("refiner", "1.50") + "\n" + foot("challenger", "0.70"),
			want: []run{{"challenger", 0.7, false}},
		},
		"one footer, as Read": {
			body: "agent stopped: x\n" + foot("implementer", "0.40"),
			want: []run{{"implementer", 0.4, true}},
		},
		"a malformed record next to a good one": {
			body:      foot("refiner", "1.50") + "\n" + rec("9-c1", "refiner", 1.5, OK) + "\n<!-- ai-harness:usage {nope} -->",
			want:      []run{{"refiner", 1.5, false}},
			malformed: true,
		},
		"no run": {body: "board sync moved it"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			runs, err := ReadAll(tc.body)
			var got []run
			for _, r := range runs {
				got = append(got, run{r.Agent, r.CostUSD, r.Failed})
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ReadAll = %+v, want %+v", got, tc.want)
			}
			if errors.Is(err, ErrMalformed) != tc.malformed {
				t.Errorf("err = %v, want malformed %t", err, tc.malformed)
			}
			c := Counter{Bot: "ai-bot"}
			if n := len(c.Add(1, 1, "ai-bot", tc.body)); n != len(tc.want) {
				t.Errorf("Counter.Add counted %d runs, want %d", n, len(tc.want))
			}
			if n := len(c.Add(1, 1, "ai-bot", tc.body)); n != 0 {
				t.Errorf("Counter.Add counted %d runs again", n)
			}
		})
	}
}

func usd(v float64) *float64 { return &v }

// TestTheRecordsBudget: budget_usd is written as given, 0 included, absent when not settled, and a
// record written before the field existed reads without a budget (#512 TD-2, NFR-1).
func TestTheRecordsBudget(t *testing.T) {
	tests := map[string]struct {
		budget  *float64
		written string // what the record holds, "" for no field
	}{
		"a budget":         {usd(8), `"budget_usd":8`},
		"no limit":         {usd(0), `"budget_usd":0`},
		"no budget check":  {nil, ""},
		"a cent-wise one ": {usd(12.5), `"budget_usd":12.5`},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			body := Format(Record{Version: Version, RunID: "7-c1", Agent: "implementer", Outcome: OK, BudgetUSD: tc.budget})
			if has := strings.Contains(body, "budget_usd"); has != (tc.written != "") || !strings.Contains(body, tc.written) {
				t.Errorf("record %s, want %q", body, tc.written)
			}
			run, ok, err := Read(body)
			if !ok || err != nil || !reflect.DeepEqual(run.Budget, tc.budget) || !reflect.DeepEqual(run.Record.BudgetUSD, tc.budget) {
				t.Errorf("Read = %+v, %t, %v; want the budget %v", run, ok, err, tc.budget)
			}
		})
	}
	old := `<!-- ai-harness:usage {"v":1,"run_id":"7-c1","agent":"implementer","outcome":"ok","cost_usd":1.5} -->`
	run, ok, err := Read(old)
	if !ok || err != nil || run.Budget != nil || run.CostUSD != 1.5 {
		t.Errorf("a record from before the field: %+v, %t, %v; want it read as before, without a budget", run, ok, err)
	}
}

// TestARefusalsBudgetComesOnlyFromARefusal: the "its budget is $X" of a refusal is its budget; a
// comment with a readable record that quotes it gives the record's budget, never the quote's (#512
// EC-2, NFR-4).
func TestARefusalsBudgetComesOnlyFromARefusal(t *testing.T) {
	refusal := "💸 **Ticket budget reached**: agents have spent about $5.30 on this ticket and its pull requests, and its budget is $5.00, so the `implementer` agent did not start."
	tests := map[string]struct {
		body string
		want *float64
	}{
		"a refusal":                  {refusal, usd(5)},
		"a refusal without a budget": {"💸 **Ticket budget reached**: …", nil},
		"a report quoting a refusal": {"the agent wrote: Ticket budget reached, its budget is $2.00\n\n" +
			Format(Record{Version: Version, RunID: "7-c1", Agent: "implementer", Outcome: OK, BudgetUSD: usd(5)}), usd(5)},
		"a report quoting it, with a record without budget": {"Ticket budget reached, its budget is $2.00\n\n" +
			Format(Record{Version: Version, RunID: "7-c1", Agent: "implementer", Outcome: OK}), nil},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			run, ok, _ := Read(tc.body)
			if !ok || !reflect.DeepEqual(run.Budget, tc.want) {
				t.Errorf("Read = %+v, %t; want the budget %v", run, ok, tc.want)
			}
		})
	}
}
