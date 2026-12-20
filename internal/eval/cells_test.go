package eval

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// cellRow is the Markdown totals row of a group, up to the score: name, runs, original cost.
func cellRow(name string, runs int) string {
	return fmt.Sprintf("| %s | %d | ", name, runs)
}

// NFR-7: the totals by cell, over sizes × design × outcome, in Markdown and in JSON.
func TestTotalsByCell(t *testing.T) {
	line := func(size string, designed, setDesigned bool, outcome string) RunLine {
		return RunLine{Ticket: 1, Round: 1, Size: size, Designed: designed, SetDesigned: setDesigned, Outcome: outcome,
			Original: Side{CostUSD: 1, CostKnown: true, Turns: 2}, Score: &Score{Num: 1, Den: 2}}
	}
	tests := []struct {
		name string
		runs []RunLine
		// cells are the runs of each cell; a cell not listed has none.
		cells map[string]int
		all   int
	}{
		{"no size counts in no cell (AC-26)", []RunLine{line("", false, false, OutcomeDryRun), line("", true, true, OutcomeOK)}, nil, 2},
		{"one of each (AC-27)", []RunLine{line("small", false, false, OutcomeOK), line("medium", true, true, OutcomeOK), line("", false, false, OutcomeOK)},
			map[string]int{"small": 1, "medium_designed": 1}, 3},
		{"design mismatch counts as undesigned (AC-29)", []RunLine{line("large", false, true, OutcomeOK)}, map[string]int{"large": 1}, 1},
		{"skipped and not run add nothing (AC-30)", []RunLine{line("small", false, false, OutcomeOK), line("small", false, false, OutcomeSkipped), line("small", false, false, OutcomeNotRun)},
			map[string]int{"small": 1}, 1},
		{"dry run counts", []RunLine{line("large", true, true, OutcomeDryRun), line("medium", false, false, OutcomeDryRun)},
			map[string]int{"large_designed": 1, "medium": 1}, 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for _, agentName := range []string{AgentReviewer, AgentImplementer} {
				rep := Report{Agent: agentName, Runs: tc.runs}
				tot := rep.Totals()
				if tot.All.Runs != tc.all {
					t.Errorf("All = %d runs, want %d", tot.All.Runs, tc.all)
				}
				md := rep.Markdown()
				var js bytes.Buffer
				if err := rep.Write(&js, FormatJSON); err != nil {
					t.Fatal(err)
				}
				var out struct {
					V      int `json:"v"`
					Totals struct {
						All   map[string]any            `json:"all"`
						Cells map[string]map[string]any `json:"cells"`
					} `json:"totals"`
				}
				if err := json.Unmarshal(js.Bytes(), &out); err != nil {
					t.Fatal(err)
				}
				if out.V != 1 || len(out.Totals.Cells) != 6 {
					t.Fatalf("v %d, %d cells: want v 1 and the six cells", out.V, len(out.Totals.Cells))
				}
				if !strings.Contains(md, cellRow("All", tc.all)) {
					t.Errorf("no All row with %d runs in\n%s", tc.all, md)
				}
				last := -1
				for _, c := range []string{"small", "small_designed", "medium", "medium_designed", "large", "large_designed"} {
					want := tc.cells[c]
					if got := tot.Cells[c].Runs; got != want {
						t.Errorf("cell %s = %d runs, want %d", c, got, want)
					}
					if got := out.Totals.Cells[c]["runs"]; got != float64(want) {
						t.Errorf("JSON cell %s = %v runs, want %d", c, got, want)
					}
					wantScore := "n/a"
					if want > 0 {
						wantScore = fmt.Sprintf("%d/%d", want, 2*want)
					}
					if got := tot.Cells[c].Display; got != wantScore {
						t.Errorf("cell %s score %q, want %q", c, got, wantScore)
					}
					i := strings.Index(md, cellRow(c, want))
					if i < 0 || i < last {
						t.Errorf("no %s row with %d runs, after the previous cell, in\n%s", c, want, md)
					}
					last = i
				}
			}
		})
	}
}
