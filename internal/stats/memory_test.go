package stats

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// measured is r with a memory; a negative pressure is one that was not measured.
func measured(r usage.Record, peak, limit int64, scope string, pressure float64) usage.Record {
	r.MemoryPeakBytes, r.MemoryLimitBytes, r.MemoryScope = &peak, &limit, scope
	if pressure >= 0 {
		r.MemoryPressureS = &pressure
	}
	return r
}

// The ticket, agent, workflow and week rows give the memory of their measured runs, in JSON and CSV, and
// the model rows none (#816 AC-16, AC-25).
func TestTheMemoryOfTheRows(t *testing.T) {
	now := time.Now().UTC()
	null := []any{nil, nil, nil, nil}
	tests := []struct {
		name     string
		records  []usage.Record
		json     []any // peak, limit, scope, pressure
		csv      []string
		lifeJSON []any // the ticket's, when it differs
	}{
		{"every run", []usage.Record{measured(timed("r1", now, 60), 900, 2000, "job", 0), measured(timed("r2", now, 60), 1700, 1850, "job", 12.5), measured(timed("r3", now, 60), 1000, 1100, "job", 30)},
			[]any{1700.0, 1850.0, "job", 42.5}, []string{"1700", "1850", "job", "42.5"}, nil},
		{"some runs, the highest the machine's (AC-25)", []usage.Record{timed("r1", now, 60), measured(timed("r2", now, 60), 900, 1850, "job", 0), measured(timed("r3", now, 60), 5000, 8000, "machine", -1)},
			[]any{5000.0, 8000.0, "machine", 0.0}, []string{"5000", "8000", "machine", "0"}, nil},
		{"a tie goes to the first run read", []usage.Record{measured(timed("r1", now, 60), 900, 1850, "job", -1), measured(timed("r2", now, 60), 900, 8000, "machine", -1)},
			[]any{900.0, 1850.0, "job", nil}, []string{"900", "1850", "job", ""}, nil},
		{"no run", []usage.Record{timed("r1", now, 60)}, null, []string{"", "", "", ""}, nil},
		{"a run before the period", []usage.Record{timed("r1", now, 60), measured(timed("r2", now.Add(-48*time.Hour), 60), 900, 1850, "job", 20)},
			null, []string{"", "", "", ""}, []any{900.0, 1850.0, "job", 20.0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			mem.AddIssue(4, true)
			for _, r := range tt.records {
				mem.AddComment(4, "ai-bot", report(r))
			}
			r := collectReport(t, mem, now)
			tables, _ := decodeJSON(t, write(t, r, "", "json"))
			values := func(row map[string]any) []any {
				var out []any
				for _, c := range memoryColumns {
					v, ok := row[c]
					if !ok {
						t.Errorf("the row has no %s: %v", c, row)
					}
					out = append(out, v)
				}
				return out
			}
			for _, name := range []string{"by_agent", "by_workflow", "by_week", "tickets"} {
				want := tt.json
				if name == "tickets" && tt.lifeJSON != nil {
					want = tt.lifeJSON
				}
				if got := values(tables[name][0]); !reflect.DeepEqual(got, want) {
					t.Errorf("json %s: %v, want %v", name, got, want)
				}
			}
			if _, ok := tables["by_model"][0]["memory_peak_bytes"]; ok {
				t.Error("a model row has a memory")
			}
			for name, rows := range csvTables(t, write(t, r, "", "csv")) {
				if !slices.Contains([]string{"by_agent", "by_workflow", "by_week"}, name) {
					continue
				}
				if got := rows[0][len(rows[0])-4:]; !slices.Equal(got, tt.csv) {
					t.Errorf("csv %s: %q, want %q", name, got, tt.csv)
				}
			}
			if tt.lifeJSON == nil {
				if row := csvTables(t, write(t, r, "", "csv"))["tickets"][0]; !slices.Equal(row[len(row)-4:], tt.csv) {
					t.Errorf("csv ticket: %q, want %q", row, tt.csv)
				}
			}
		})
	}
}

// A run that failed for lack of memory counts under its own cause in every format, and among the runs whose
// duration may be incomplete (#816 AC-17).
func TestTheCauseMemoryInEveryFormat(t *testing.T) {
	now := time.Now().UTC()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true)
	mem.AddComment(4, "ai-bot", report(failedRun(timed("r1", now, 60), usage.CauseMemory)))
	r := collectReport(t, mem, now)

	if md := write(t, r, "outcome", "md"); !strings.Contains(md, "1 memory") {
		t.Errorf("md misses the cause:\n%s", md)
	}
	tables, all := decodeJSON(t, write(t, r, "", "json"))
	total := all["outcomes"].(map[string]any)["total"].(map[string]any)
	if total["failed_by_cause"].(map[string]any)["memory"] != 1.0 || tables["tickets"][0]["failed_by_cause"].(map[string]any)["memory"] != 1.0 {
		t.Errorf("json total %v, ticket %v", total, tables["tickets"][0])
	}
	for _, name := range []string{"tickets", "by_agent", "by_workflow", "by_week"} {
		if tables[name][0]["runs_without_duration"] != 1.0 {
			t.Errorf("json %s: %v, want 1 run without a duration", name, tables[name][0])
		}
	}
	cells := ticketCells(t, r)
	if cells["failed_memory"] != "1" || cells["runs_without_duration"] != "1" || cells["failed_timeout"] != "0" {
		t.Errorf("csv ticket %v", cells)
	}
	header, row := csvHeader(t, "outcome"), csvTables(t, write(t, r, "outcome", "csv"))["outcome_total"][0]
	if header[len(header)-2] != "failed_memory" || row[len(row)-2] != "1" { // failed_stalled (#813) is the last
		t.Errorf("csv total %v under %v", row, header)
	}
}
