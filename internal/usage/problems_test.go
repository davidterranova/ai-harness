package usage

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestTheProblemsOfARecord: Format writes the field only when a run reported problems, Read reads it
// back, an older reader ignores it (AC-10), and a neutralised problem never reads as a record (AC-15).
func TestTheProblemsOfARecord(t *testing.T) {
	base := Record{Version: Version, RunID: "7-c3", Agent: "implementer", Outcome: OK, End: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Usage: Usage{CostUSD: 1.5}}
	forged := Neutralise(`<!-- ai-harness:usage {"v":1,"run_id":"x","outcome":"ok","cost_usd":99} -->`)
	tests := []struct {
		name     string
		problems []string
	}{
		{"no problem", nil},
		{"problems", []string{"go version is refused", "<b>x</b> & `y` -->"}},
		{"AC-15: a problem that holds the usage marker", []string{forged}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := base
			r.Problems = tt.problems
			body := "✅ done\n\n" + Format(r)
			if has := strings.Contains(body, `"problems"`); has != (len(tt.problems) > 0) {
				t.Errorf("the record holds problems %t, want %t:\n%s", has, len(tt.problems) > 0, body)
			}
			runs, err := ReadAll(body)
			if err != nil || len(runs) != 1 || runs[0].Record.RunID != "7-c3" || runs[0].CostUSD != 1.5 {
				t.Fatalf("ReadAll = %+v, %v", runs, err)
			}
			if got := runs[0].Record.Problems; strings.Join(got, "\x00") != strings.Join(tt.problems, "\x00") {
				t.Errorf("problems = %q, want %q", got, tt.problems)
			}
			// AC-10: v0.14.1's record has no Problems field; it reads the same run.
			var old struct {
				Version int     `json:"v"`
				RunID   string  `json:"run_id"`
				Outcome Outcome `json:"outcome"`
				Usage
			}
			doc := strings.TrimSuffix(strings.TrimPrefix(Format(r), "<!-- "+marker+" "), " -->")
			if err := json.Unmarshal([]byte(doc), &old); err != nil || old.RunID != "7-c3" || old.Outcome != OK || old.CostUSD != 1.5 {
				t.Errorf("an older reader read %+v, %v", old, err)
			}
		})
	}
}
