package stats

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// deferredAndFailed reads a ticket with one deferred run of $5.81 and one failed run of $0.40, and a
// ticket whose deferred run is read from its footer, its record being malformed.
func deferredAndFailed(t *testing.T) Report {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true)
	deferred := rec("r1", 4, now, 5.81)
	deferred.Outcome, deferred.DeferredUntil = usage.Failed, now.Add(3*time.Hour)
	mem.AddComment(4, "ai-bot", "⏳ waits for the usage limit\n\n"+usage.Format(deferred)+"\n"+usage.DeferredMarker+"until=x agent=implementer kind=state -->")
	failed := rec("r2", 4, now, 0.4)
	failed.Outcome = usage.Failed
	mem.AddComment(4, "ai-bot", "agent stopped: x\n\n"+usage.Format(failed))
	mem.AddIssue(5, true)
	mem.AddComment(5, "ai-bot", "⏳ waits\n\n<sub>implementer · m · 1 turns · 1s · 1 in / 1 out tokens · ~$1.25 · v1.0.0 · [run](https://git/run/1)</sub>\n"+
		"<!-- ai-harness:usage {nope} -->\n"+usage.DeferredMarker+"until=x agent=implementer kind=state -->")

	tickets, err := Collect(ctx, mem, "ai-bot", budgets{}, now.Add(-time.Hour), discard)
	if err != nil {
		t.Fatal(err)
	}
	return Aggregate(tickets, now.Add(-time.Hour), now.Add(time.Hour))
}

// A deferred run counts apart from the failed runs, and its spend counts against the ticket's budget
// (AC-29, FR-19, FR-20).
func TestADeferredRunCountsApartAndSpends(t *testing.T) {
	r := deferredAndFailed(t)
	want := []TicketRow{
		{Number: 4, Title: "issue 4", Open: true, SpendUSD: 5.81 + 0.4, BudgetUSD: 5, BudgetToday: true, Runs: 2, Failed: 1, Deferred: 1},
		{Number: 5, Title: "issue 5", Open: true, SpendUSD: 1.25, BudgetUSD: 5, BudgetToday: true, Runs: 1, Deferred: 1},
	}
	if len(r.Tickets) != len(want) {
		t.Fatalf("rows %+v", r.Tickets)
	}
	for i, w := range want {
		got := r.Tickets[i]
		if !near(got.SpendUSD, w.SpendUSD) {
			t.Errorf("#%d spend %v, want %v", w.Number, got.SpendUSD, w.SpendUSD)
		}
		got.SpendUSD = w.SpendUSD
		if got = spendRow(got); !reflect.DeepEqual(got, w) {
			t.Errorf("row %+v, want %+v", got, w)
		}
	}
	for name, totals := range map[string][]Total{"agent": r.ByAgent, "model": r.ByModel, "workflow": r.ByWorkflow, "week": r.ByWeek} {
		runs, failed, deferred := 0, 0, 0
		for _, tt := range totals {
			runs, failed, deferred = runs+tt.Runs, failed+tt.Failed, deferred+tt.Deferred
		}
		if runs != 3 || failed != 1 || deferred != 2 {
			t.Errorf("by %s: %d runs, %d failed, %d deferred; want 3, 1, 2: %+v", name, runs, failed, deferred, totals)
		}
	}
}

// Each output of `harness stats` reports the deferred runs next to the failed ones (AC-37).
func TestEveryOutputReportsTheDeferredRuns(t *testing.T) {
	r := deferredAndFailed(t)
	md := write(t, r, "", "md")
	for _, want := range []string{
		"| Ticket | Title | State | Spend | Budget | Used | Runs | Failed | Deferred |",
		"| #4 | issue 4 | open | ~$6.21 | $5.00 (today's) | 124% | 2 | 1 | 1 |",
		"| Agent | Runs | Failed | Deferred | Input tokens |",
		"| implementer | 3 | 1 | 2 | 0 |",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("md misses %q:\n%s", want, md)
		}
	}
	js, _ := decodeJSON(t, write(t, r, "", "json"))
	if got := js["tickets"][0]; got["failed"] != 1.0 || got["deferred"] != 1.0 {
		t.Errorf("json ticket %v, want 1 failed and 1 deferred", got)
	}
	if got := js["by_agent"][0]; got["failed"] != 1.0 || got["deferred"] != 2.0 {
		t.Errorf("json by_agent %v, want 1 failed and 2 deferred", got)
	}
	cs := csvTables(t, write(t, r, "", "csv"))
	if got := cs["tickets"][0]; got[9] != "1" || got[10] != "1" {
		t.Errorf("csv ticket %v, want 1 failed and 1 deferred", got)
	}
	if got := cs["by_agent"][0]; got[3] != "1" || got[9] != "2" {
		t.Errorf("csv by_agent %v, want 1 failed and 2 deferred", got)
	}
}

// The JSON fields and CSV columns of the base of #344 keep their names and positions; deferred comes
// after them (AC-38, NFR-7), and the newer ones after it, each where it was released (#798 AC-13). Do not
// update the base lists, and only append to the others.
func TestTheExistingFieldsAndColumnsKeepTheirPlace(t *testing.T) {
	baseTicket := []string{"number", "kind", "title", "state", "spend_usd", "budget_usd", "share", "runs", "failed"}
	baseTotal := []string{"key", "runs", "failed", "input_tokens", "output_tokens", "cache_read_tokens", "cache_write_tokens", "cost_usd"}
	baseTicketCSV := append([]string{"table"}, baseTicket...)
	baseTotalCSV := append([]string{"table"}, baseTotal...)
	// The fields added after #344, in their order: budget_today (#512), then those of #798, which the
	// totals by model do not have.
	durations := []string{"duration_s", "runs_without_duration"}
	ticket := slices.Concat([]string{"budget_today"}, durations, []string{"opened_at", "closed_at", "time_to_close_s"})
	causes := []string{"failed_turn_limit", "failed_timeout", "failed_job_deadline", "failed_checks", "failed_report", "failed_cannot_start", "failed_other",
		"failed_not_recorded", "failed_older_engine", "failed_never_reported", "failed_memory", "failed_stalled"}
	// The fields of #816, which the totals by model do not have either.
	memory := []string{"memory_peak_bytes", "memory_limit_bytes", "memory_scope", "memory_pressure_s"}
	durations = append(durations, memory...)
	tests := map[string]struct {
		got, base, after []string
	}{
		"json ticket":      {jsonRowKeys(t, "tickets"), baseTicket, slices.Concat(ticket, []string{"failed_by_cause"}, memory)},
		"json over budget": {jsonRowKeys(t, "over_budget"), baseTicket, slices.Concat(ticket, []string{"failed_by_cause"}, memory)},
		"json agent":       {jsonRowKeys(t, "by_agent"), baseTotal, durations},
		"json workflow":    {jsonRowKeys(t, "by_workflow"), baseTotal, durations},
		"json week":        {jsonRowKeys(t, "by_week"), baseTotal, durations},
		"json model":       {jsonRowKeys(t, "by_model"), baseTotal, nil},
		"csv ticket":       {csvHeader(t, "ticket"), baseTicketCSV, slices.Concat(ticket, causes, memory)},
		"csv agent":        {csvHeader(t, "agent"), baseTotalCSV, durations},
		"csv workflow":     {csvHeader(t, "workflow"), baseTotalCSV, durations},
		"csv week":         {csvHeader(t, "week"), baseTotalCSV, durations},
		"csv model":        {csvHeader(t, "model"), baseTotalCSV, nil},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if want := append(append(slices.Clone(tc.base), "deferred"), tc.after...); !slices.Equal(tc.got, want) {
				t.Errorf("got %v, want %v", tc.got, want)
			}
		})
	}
}

// jsonRowKeys is the keys of the first row of a table in the JSON of sample, in order.
func jsonRowKeys(t *testing.T, table string) []string {
	t.Helper()
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(write(t, sample(), "", "json")), &doc); err != nil {
		t.Fatal(err)
	}
	var rows []json.RawMessage
	if err := json.Unmarshal(doc[table], &rows); err != nil || len(rows) == 0 {
		t.Fatalf("%s: %d rows, %v", table, len(rows), err)
	}
	dec := json.NewDecoder(bytes.NewReader(rows[0]))
	if _, err := dec.Token(); err != nil { // {
		t.Fatal(err)
	}
	var keys []string
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, k.(string))
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			t.Fatal(err)
		}
	}
	return keys
}

// csvHeader is the header row of the first CSV table that by selects.
func csvHeader(t *testing.T, by string) []string {
	t.Helper()
	rec, err := csv.NewReader(strings.NewReader(write(t, sample(), by, "csv"))).Read()
	if err != nil {
		t.Fatal(err)
	}
	return rec
}
