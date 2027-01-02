package stats

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

var (
	from = time.Date(2026, 12, 11, 7, 0, 0, 0, time.UTC)
	to   = time.Date(2026, 12, 18, 7, 0, 0, 0, time.UTC)
)

func sample() Report {
	return Report{
		From: from, To: to,
		Tickets: []TicketRow{
			{Number: 4, Title: "Lint, then | format", Open: true, SpendUSD: 5.004, BudgetUSD: 5, Runs: 3, Failed: 1, Deferred: 1},
			{Number: 7, Title: "Docs", SpendUSD: 3.25, Runs: 1},
			{Number: 902, Title: "Bump", Open: true, Pull: true, SpendUSD: 0.126, Runs: 1},
		},
		OverBudget: []TicketRow{{Number: 4, Title: "Lint, then | format", Open: true, SpendUSD: 5.004, BudgetUSD: 5, Runs: 3, Failed: 1, Deferred: 1}},
		ByAgent: []Total{
			{Key: "implementer", Runs: 3, Failed: 1, Deferred: 1, Usage: usage.Usage{InputTokens: 11, OutputTokens: 20, CacheReadTokens: 5, CacheWriteTokens: 2, CostUSD: 1.23456}},
			{Key: "reviewer", Runs: 1, Usage: usage.Usage{CostUSD: 0.5}},
		},
		ByModel:    []Total{{Key: "opus", Runs: 4, Failed: 1, Usage: usage.Usage{CostUSD: 1.73456}}},
		ByWorkflow: []Total{{Key: "feature@6", Runs: 4, Failed: 1, Usage: usage.Usage{CostUSD: 1.73456}}},
		ByWeek:     []Total{{Key: "2026-W51", Runs: 4, Failed: 1, Usage: usage.Usage{CostUSD: 1.73456}}},
		Problems: []Problem{
			{Text: "go version is refused", Runs: 2, Agents: []string{"implementer", "reviewer"},
				Places: []Place{{Number: 4, Comment: 31}, {Number: 902, URL: "https://git/pulls/902#pullrequestreview-7"}}},
			{Text: "docker is missing", Runs: 1, Agents: []string{"implementer"}, Places: []Place{{Number: 7, Comment: 40}}},
		},
		UnstableChecks: []Problem{
			{Text: "go test ./... | tee log", Runs: 3, Agents: []string{"implementer", "reviewer"},
				Places: []Place{{Number: 4, Comment: 31}, {Number: 902, URL: "https://git/pulls/902#pullrequestreview-7"}, {Number: 7, Comment: 40}}},
			{Text: "make lint", Runs: 1, Agents: []string{"implementer"}, Places: []Place{{Number: 7, Comment: 41}}},
		},
		Findings: []Finding{{At: from, Ticket: 4, Title: "Lint, then | format", Class: "test", FindingDetail: FindingDetail{Subject: "no test covers FR-1", IDs: []string{"FR-1"}}, Place: Place{Number: 902}}},
	}
}

const server = "https://git.example/"

func write(t *testing.T, r Report, by, format string) string {
	t.Helper()
	var b bytes.Buffer
	if err := Write(&b, server, "homelab/cqrs", r, by, format); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

type jsonDoc map[string][]map[string]any

func decodeJSON(t *testing.T, out string) (jsonDoc, map[string]any) {
	t.Helper()
	var all map[string]any
	if err := json.Unmarshal([]byte(out), &all); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	tables := jsonDoc{}
	for k, v := range all {
		rows, ok := v.([]any)
		if !ok {
			continue
		}
		tables[k] = []map[string]any{}
		for _, row := range rows {
			tables[k] = append(tables[k], row.(map[string]any))
		}
	}
	return tables, all
}

// csvTables reads the CSV blocks by table, without their header rows.
func csvTables(t *testing.T, out string) map[string][][]string {
	t.Helper()
	rd := csv.NewReader(strings.NewReader(out))
	rd.FieldsPerRecord = -1
	records, err := rd.ReadAll()
	if err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	tables := map[string][][]string{}
	for _, rec := range records {
		if rec[0] == "table" {
			continue
		}
		tables[rec[0]] = append(tables[rec[0]], rec)
	}
	return tables
}

// TestTheFormatsCarryTheSameRowsAndNumbers: md, json and csv hold the same rows, md rounding costs
// to cents (AC-7).
func TestTheFormatsCarryTheSameRowsAndNumbers(t *testing.T) {
	r := sample()
	md := write(t, r, "", "md")
	js, _ := decodeJSON(t, write(t, r, "", "json"))
	cs := csvTables(t, write(t, r, "", "csv"))

	for _, table := range []struct {
		name string
		rows []TicketRow
	}{{"tickets", r.Tickets}, {"over_budget", r.OverBudget}} {
		if len(js[table.name]) != len(table.rows) || len(cs[table.name]) != len(table.rows) {
			t.Fatalf("%s: %d json rows, %d csv rows, want %d", table.name, len(js[table.name]), len(cs[table.name]), len(table.rows))
		}
		for i, row := range table.rows {
			j, c := js[table.name][i], cs[table.name][i]
			if j["number"].(float64) != float64(row.Number) || c[1] != strconv.FormatInt(row.Number, 10) || j["title"] != row.Title || c[3] != row.Title {
				t.Errorf("%s row %d: json %v, csv %v", table.name, i, j, c)
			}
			if j["spend_usd"].(float64) != row.SpendUSD || c[5] != strconv.FormatFloat(row.SpendUSD, 'f', -1, 64) {
				t.Errorf("%s row %d spend: json %v, csv %v, want %v unrounded", table.name, i, j["spend_usd"], c[5], row.SpendUSD)
			}
			if j["runs"].(float64) != float64(row.Runs) || c[8] != strconv.Itoa(row.Runs) || j["failed"].(float64) != float64(row.Failed) || c[9] != strconv.Itoa(row.Failed) ||
				j["deferred"].(float64) != float64(row.Deferred) || c[10] != strconv.Itoa(row.Deferred) {
				t.Errorf("%s row %d runs: json %v, csv %v", table.name, i, j, c)
			}
			if !strings.Contains(md, fmt.Sprintf("| %s | %s | ", row.Ref(), cell(row.Title))) || !strings.Contains(md, fmt.Sprintf("~$%.2f | %s | %s |", row.SpendUSD, row.BudgetText(), row.ShareText())) {
				t.Errorf("md misses the %s row of %s:\n%s", table.name, row.Ref(), md)
			}
		}
	}
	// A pull request has no budget; a budget of 0 is no limit, with no share.
	if pull := js["tickets"][2]; pull["kind"] != "pull" || pull["budget_usd"] != nil || pull["share"] != nil || cs["tickets"][2][6] != "" {
		t.Errorf("pull request row: json %v, csv %v", pull, cs["tickets"][2])
	}
	if free := js["tickets"][1]; free["budget_usd"].(float64) != 0 || free["share"] != nil || cs["tickets"][1][7] != "" {
		t.Errorf("no-limit row: json %v, csv %v", free, cs["tickets"][1])
	}

	for name, rows := range map[string][]Total{"by_agent": r.ByAgent, "by_model": r.ByModel, "by_workflow": r.ByWorkflow, "by_week": r.ByWeek} {
		if len(js[name]) != len(rows) || len(cs[name]) != len(rows) {
			t.Fatalf("%s: %d json rows, %d csv rows, want %d", name, len(js[name]), len(cs[name]), len(rows))
		}
		for i, row := range rows {
			j, c := js[name][i], cs[name][i]
			want := []string{name, row.Key, strconv.Itoa(row.Runs), strconv.Itoa(row.Failed), strconv.Itoa(row.InputTokens), strconv.Itoa(row.OutputTokens),
				strconv.Itoa(row.CacheReadTokens), strconv.Itoa(row.CacheWriteTokens), strconv.FormatFloat(row.CostUSD, 'f', -1, 64), strconv.Itoa(row.Deferred)}
			if name != "by_model" {
				want = append(want, strconv.FormatFloat(row.DurationS, 'f', -1, 64), strconv.Itoa(row.RunsWithoutDuration), "", "", "", "")
				if j["duration_s"] != row.DurationS || j["runs_without_duration"] != float64(row.RunsWithoutDuration) {
					t.Errorf("%s json row %v, want the durations of %+v", name, j, row)
				}
			}
			if strings.Join(c, ",") != strings.Join(want, ",") {
				t.Errorf("%s csv row %v, want %v", name, c, want)
			}
			if j["key"] != row.Key || j["runs"].(float64) != float64(row.Runs) || j["cache_write_tokens"].(float64) != float64(row.CacheWriteTokens) || j["cost_usd"].(float64) != row.CostUSD ||
				j["deferred"].(float64) != float64(row.Deferred) {
				t.Errorf("%s json row %v, want %+v", name, j, row)
			}
			if mdRow := fmt.Sprintf("| %s | %d | %d | %d | %d | %d | %d | %d | ~$%.2f |", row.Key, row.Runs, row.Failed, row.Deferred, row.InputTokens, row.OutputTokens, row.CacheReadTokens, row.CacheWriteTokens, row.CostUSD); !strings.Contains(md, mdRow) {
				t.Errorf("md misses %q:\n%s", mdRow, md)
			}
		}
	}
	for _, want := range []string{"# Agent runs in homelab/cqrs from 2026-12-11 07:00 to 2026-12-18 07:00 (UTC)", `| #4 | Lint, then \| format | open | ~$5.00 | $5.00 | 100% | 3 | 1 | 1 |`, "| PR #902 | Bump | open | ~$0.13 | none | — | 1 | 0 | 0 |", "| #7 | Docs | closed | ~$3.25 | no limit | no limit | 1 | 0 | 0 |"} {
		if !strings.Contains(md, want) {
			t.Errorf("md misses %q:\n%s", want, md)
		}
	}
}

// TestByPrintsOneTable: `--by` prints the table it names only (AC-2).
func TestByPrintsOneTable(t *testing.T) {
	headings := map[string]string{"ticket": "## Tickets", "agent": "## By agent", "model": "## By model", "workflow": "## By workflow", "week": "## By week", "challenge": "## Challenges", "outcome": "## Outcomes", "problem": "## Problems", "check": "## Unstable checks", "finding": "## Blocking findings"}
	keys := map[string][]string{"ticket": {"tickets", "over_budget"}, "agent": {"by_agent"}, "model": {"by_model"}, "workflow": {"by_workflow"}, "week": {"by_week"}, "challenge": {"challenges"}, "outcome": {"outcomes"}, "problem": {"problems"}, "check": {"unstable_checks"}, "finding": {"findings"}}
	// The CSV tables are named as the JSON keys, except the outcome table's: its total is always one
	// row, so its presence tells whether the table was written.
	csvKeys := map[string][]string{"outcome": {"outcome_total"}}
	for _, by := range Tables {
		t.Run(by, func(t *testing.T) {
			md := write(t, sample(), by, "md")
			_, all := decodeJSON(t, write(t, sample(), by, "json"))
			cs := csvTables(t, write(t, sample(), by, "csv"))
			for other, h := range headings {
				if strings.Contains(md, h) != (other == by) {
					t.Errorf("md with --by %s, heading %q:\n%s", by, h, md)
				}
				for _, k := range keys[other] {
					if _, ok := all[k]; ok != (other == by) {
						t.Errorf("json with --by %s, key %q present %t", by, k, ok)
					}
				}
				tables, ok := csvKeys[other]
				if !ok {
					tables = keys[other]
				}
				for _, k := range tables {
					if _, ok := cs[k]; ok != (other == by) {
						t.Errorf("csv with --by %s, table %q present %t", by, k, ok)
					}
				}
			}
		})
	}
}

// TestWithoutRunsTheTablesAreEmpty: no run in the period prints empty tables, and md says no agent
// ran (AC-13).
func TestWithoutRunsTheTablesAreEmpty(t *testing.T) {
	r := Aggregate(nil, from, to)
	md := write(t, r, "", "md")
	for _, want := range []string{"No agent ran in this period.", "## Tickets\n\n| Ticket | Title | State | Spend | Budget | Used | Runs | Failed | Deferred |\n|---|---|---|---|---|---|---|---|---|\n\n", "## By week\n\n| Week |"} {
		if !strings.Contains(md, want) {
			t.Errorf("md misses %q:\n%s", want, md)
		}
	}
	out := write(t, r, "", "json")
	for _, key := range []string{"tickets", "over_budget", "by_agent", "by_model", "by_workflow", "by_week", "problems", "unstable_checks"} {
		if !strings.Contains(out, `"`+key+`": []`) {
			t.Errorf("json misses an empty %s:\n%s", key, out)
		}
	}
	// AC-9: the Problems section says no run reported one.
	if !strings.Contains(md, "## Problems") || !strings.Contains(md, NoProblems) {
		t.Errorf("md misses the empty Problems section:\n%s", md)
	}
	// The challenger's counts and the outcome total are one row of zeros, never an empty table.
	if cs := write(t, r, "", "csv"); strings.Count(cs, "table,") != 10 || len(csvTables(t, cs)) != 2 || len(csvTables(t, cs)["challenges"]) != 1 || len(csvTables(t, cs)["outcome_total"]) != 1 {
		t.Errorf("csv:\n%s", cs)
	}
}

// TestTheFormatsCarryTheChallengeCounts: md, json and csv hold the challenger's counts (#268 AC-43).
func TestTheFormatsCarryTheChallengeCounts(t *testing.T) {
	r := sample()
	r.Challenges = Challenges{Challenged: 1, Amend: 2, Cut: 1, Escalate: 0, Declined: 1, FixesAfter: 1}
	md := write(t, r, "", "md")
	if want := "| 1 | 2 | 1 | 0 | 1 | 1 |"; !strings.Contains(md, "## Challenges") || !strings.Contains(md, want) {
		t.Errorf("md misses %q:\n%s", want, md)
	}
	if want := "(`refinement.challenge: on` or `risky`)"; !strings.Contains(md, want) {
		t.Errorf("#334 AC-32: md misses %q:\n%s", want, md)
	}
	_, all := decodeJSON(t, write(t, r, "challenge", "json"))
	want := map[string]any{"challenged": 1.0, "amend": 2.0, "cut": 1.0, "escalate": 0.0, "declined": 1.0, "fixes_after_challenge": 1.0}
	if got := fmt.Sprint(all["challenges"]); got != fmt.Sprint(want) {
		t.Errorf("json challenges = %s, want %s", got, fmt.Sprint(want))
	}
	if got := csvTables(t, write(t, r, "challenge", "csv"))["challenges"]; len(got) != 1 || strings.Join(got[0], ",") != "challenges,1,2,1,0,1,1" {
		t.Errorf("csv challenges = %v", got)
	}
}

func TestWriteRefusesAnUnknownTableOrFormat(t *testing.T) {
	tests := []struct{ by, format, flag string }{{"day", "md", "--by"}, {"", "xml", "--format"}}
	for _, tt := range tests {
		err := Write(&bytes.Buffer{}, server, "homelab/cqrs", sample(), tt.by, tt.format)
		if err == nil || !strings.HasPrefix(err.Error(), tt.flag+":") {
			t.Errorf("Write(%q, %q) = %v, want an error naming %s", tt.by, tt.format, err, tt.flag)
		}
	}
}
