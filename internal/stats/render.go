package stats

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Tables are the tables `--by` selects: the tickets (with those at or over budget), the totals by
// agent, model, workflow and week, the challenger's counts, the outcomes, the problems the agents
// reported, the unstable checks, and the blocking findings, the one table an empty `--by` leaves out
// (withFindings).
var Tables = []string{"ticket", "agent", "model", "workflow", "week", "challenge", "outcome", "problem", checkTable, findingTable}

// findingTable is the listing of the blocking findings.
const findingTable = "finding"

// withChallenges tells whether the selection by shows the challenger's counts.
func withChallenges(by string) bool { return by == "" || by == "challenge" }

// withOutcomes tells whether the selection by shows the outcome table.
func withOutcomes(by string) bool { return by == "" || by == "outcome" }

// Formats are the output formats: Markdown rounds costs to cents, JSON and CSV keep them unrounded.
var Formats = []string{"md", "json", "csv"}

// CheckBy refuses a table that is not one of Tables; "" selects them all, except the findings.
func CheckBy(by string) error {
	if by != "" && !slices.Contains(Tables, by) {
		return fmt.Errorf("--by: unknown table %q; use one of %s", by, strings.Join(Tables, ", "))
	}
	return nil
}

// CheckFormat refuses a format that is not one of Formats.
func CheckFormat(format string) error {
	if !slices.Contains(Formats, format) {
		return fmt.Errorf("--format: unknown format %q; use one of %s", format, strings.Join(Formats, ", "))
	}
	return nil
}

// totalTable is a table of totals, by key.
type totalTable struct {
	by, name, title, column string
	rows                    []Total
	// durations is set when the rows have durations and a memory, which the JSON and CSV then hold: every table but
	// the models'.
	durations bool
}

func (r Report) totalTables(by string) []totalTable {
	all := []totalTable{
		{"agent", "by_agent", "By agent", "Agent", r.ByAgent, true},
		{"model", "by_model", "By model", "Model", r.ByModel, false},
		{"workflow", "by_workflow", "By workflow", "Workflow", r.ByWorkflow, true},
		{"week", "by_week", "By week", "Week", r.ByWeek, true},
	}
	var out []totalTable
	for _, t := range all {
		if by == "" || by == t.by {
			out = append(out, t)
		}
	}
	return out
}

// Write prints the report on repo in a format (Formats), with every table but the findings, or the
// one by selects (Tables). The three formats carry the same rows and numbers. server is the forge's
// base URL, which the links to the runs of a problem or an unstable check and to the reviews start with.
func Write(w io.Writer, server, repo string, r Report, by, format string) error {
	if err := CheckBy(by); err != nil {
		return err
	}
	switch format {
	case "md":
		return writeMarkdown(w, server, repo, r, by)
	case "json":
		return writeJSON(w, server, repo, r, by)
	case "csv":
		return writeCSV(w, server, repo, r, by)
	}
	return CheckFormat(format)
}

const stamp = "2006-01-02 15:04"

func writeMarkdown(w io.Writer, server, repo string, r Report, by string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# Agent runs in %s from %s to %s (UTC)\n\n", repo, r.From.UTC().Format(stamp), r.To.UTC().Format(stamp))
	if !r.Ran() {
		b.WriteString("No agent ran in this period.\n\n")
	}
	b.WriteString("Costs are Claude Code's estimates, rounded to cents. A ticket's spend, runs, failed and deferred runs are over its whole life; the totals count the runs of the period, and a run with several models counts under each. A deferred run is one the usage limit stopped and that runs again after it resets. A run refused at the budget is not a run: it counts only under \"Refused at budget\" in the outcomes.\n")
	if by == "" || by == "ticket" {
		b.WriteString("\n## Tickets\n\n")
		b.WriteString("| Ticket | Title | State | Spend | Budget | Used | Runs | Failed | Deferred |\n|---|---|---|---|---|---|---|---|---|\n")
		for _, t := range r.Tickets {
			fmt.Fprintf(&b, "| %s | %s | %s | ~$%.2f | %s | %s | %d | %d | %d |\n", t.Ref(), cell(t.Title), t.State(), t.SpendUSD, t.BudgetText(), t.ShareText(), t.Runs, t.Failed, t.Deferred)
		}
		b.WriteString("\n## Open tickets at or over budget\n\n")
		b.WriteString("| Ticket | Title | Spend | Budget | Used |\n|---|---|---|---|---|\n")
		for _, t := range r.OverBudget {
			fmt.Fprintf(&b, "| %s | %s | ~$%.2f | %s | %s |\n", t.Ref(), cell(t.Title), t.SpendUSD, t.BudgetText(), t.ShareText())
		}
	}
	for _, tt := range r.totalTables(by) {
		fmt.Fprintf(&b, "\n## %s\n\n", tt.title)
		fmt.Fprintf(&b, "| %s | Runs | Failed | Deferred | Input tokens | Output tokens | Cache read tokens | Cache write tokens | Cost |\n|---|---|---|---|---|---|---|---|---|\n", tt.column)
		for _, t := range tt.rows {
			fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %d | %d | %d | ~$%.2f |\n", cell(t.Key), t.Runs, t.Failed, t.Deferred, t.InputTokens, t.OutputTokens, t.CacheReadTokens, t.CacheWriteTokens, t.CostUSD)
		}
	}
	if withChallenges(by) {
		b.WriteString("\n## Challenges\n\nThe refinements of the period that the challenger read (`refinement.challenge: on` or `risky`), their findings, and the `/ai fix` comments that followed a challenged refinement: what the challenger missed.\n\n")
		fmt.Fprintf(&b, "| %s |\n|---|---|---|---|---|---|\n| %s |\n", ChallengeColumns, r.Challenges.Cells())
	}
	if withOutcomes(by) {
		r.Outcomes.markdown(&b)
	}
	if withProblems(by) {
		problemsMarkdown(&b, server, repo, r.Problems)
	}
	if withFindings(by) {
		findingsMarkdown(&b, server, repo, r.Findings)
	}
	if withChecks(by) {
		checksMarkdown(&b, server, repo, r.UnstableChecks)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// cell makes text fit in a Markdown table cell.
func cell(s string) string {
	return strings.ReplaceAll(strings.Join(strings.Fields(s), " "), "|", `\|`)
}

type ticketJSON struct {
	Number int64  `json:"number"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	State  string `json:"state"`
	// SpendUSD and BudgetUSD are unrounded; a budget of 0 is no limit, and a pull request has none.
	SpendUSD  float64  `json:"spend_usd"`
	BudgetUSD *float64 `json:"budget_usd"`
	// Share is the part of the budget spent; null without a limit.
	Share  *float64 `json:"share"`
	Runs   int      `json:"runs"`
	Failed int      `json:"failed"`
	// A new field goes after every existing one, here and in totalJSON: scripts read the JSON and
	// CSV outputs, whose columns follow these fields.
	Deferred int `json:"deferred"`
	// BudgetToday is set when the budget is today's, because the one in force at the ticket's last run
	// is unknown; false for a pull request.
	BudgetToday bool `json:"budget_today"`
	// DurationS is unrounded, in seconds.
	DurationS           float64 `json:"duration_s"`
	RunsWithoutDuration int     `json:"runs_without_duration"`
	// OpenedAt and ClosedAt are RFC 3339 in UTC, and TimeToCloseS the whole seconds between them; null
	// when missing.
	OpenedAt     *string `json:"opened_at"`
	ClosedAt     *string `json:"closed_at"`
	TimeToCloseS *int64  `json:"time_to_close_s"`
	// FailedByCause holds every cause, as the outcomes' does; in CSV, each has its column.
	FailedByCause map[string]int `json:"failed_by_cause"`
	memoryJSON
}

type totalJSON struct {
	Key              string  `json:"key"`
	Runs             int     `json:"runs"`
	Failed           int     `json:"failed"`
	InputTokens      int     `json:"input_tokens"`
	OutputTokens     int     `json:"output_tokens"`
	CacheReadTokens  int     `json:"cache_read_tokens"`
	CacheWriteTokens int     `json:"cache_write_tokens"`
	CostUSD          float64 `json:"cost_usd"`
	Deferred         int     `json:"deferred"`
	// DurationS and RunsWithoutDuration are nil, and left out, in the models' rows only.
	DurationS           *float64 `json:"duration_s,omitempty"`
	RunsWithoutDuration *int     `json:"runs_without_duration,omitempty"`
	// Nil, and its fields left out, in the models' rows only too.
	*memoryJSON
}

func ticketsJSON(rows []TicketRow) *[]ticketJSON {
	out := make([]ticketJSON, 0, len(rows))
	for _, t := range rows {
		j := ticketJSON{Number: t.Number, Kind: "ticket", Title: t.Title, State: t.State(), SpendUSD: t.SpendUSD, Runs: t.Runs, Failed: t.Failed, Deferred: t.Deferred,
			BudgetToday: t.BudgetToday && !t.Pull, DurationS: t.DurationS, RunsWithoutDuration: t.RunsWithoutDuration,
			OpenedAt: dateJSON(t.OpenedAt), ClosedAt: dateJSON(t.ClosedAt), FailedByCause: causesJSON(t.FailedByCause), memoryJSON: t.Memory.json()}
		if t.Pull {
			j.Kind = "pull"
		} else {
			budget := t.BudgetUSD
			j.BudgetUSD = &budget
		}
		if share, ok := t.Share(); ok {
			j.Share = &share
		}
		if d, ok := t.TimeToClose(); ok {
			s := int64(d / time.Second)
			j.TimeToCloseS = &s
		}
		out = append(out, j)
	}
	return &out
}

// dateJSON is a date in RFC 3339 and UTC, or nil for the zero time.
func dateJSON(at time.Time) *string {
	if at.IsZero() {
		return nil
	}
	s := at.UTC().Format(time.RFC3339)
	return &s
}

func totalsJSON(tt totalTable) *[]totalJSON {
	out := make([]totalJSON, 0, len(tt.rows))
	for _, t := range tt.rows {
		j := totalJSON{Key: t.Key, Runs: t.Runs, Failed: t.Failed, InputTokens: t.InputTokens, OutputTokens: t.OutputTokens,
			CacheReadTokens: t.CacheReadTokens, CacheWriteTokens: t.CacheWriteTokens, CostUSD: t.CostUSD, Deferred: t.Deferred}
		if tt.durations {
			seconds, without := t.DurationS, t.RunsWithoutDuration
			j.DurationS, j.RunsWithoutDuration = &seconds, &without
			memory := t.Memory.json()
			j.memoryJSON = &memory
		}
		out = append(out, j)
	}
	return &out
}

func writeJSON(w io.Writer, server, repo string, r Report, by string) error {
	doc := struct {
		Repo       string          `json:"repo"`
		From       string          `json:"from"`
		To         string          `json:"to"`
		Tickets    *[]ticketJSON   `json:"tickets,omitempty"`
		OverBudget *[]ticketJSON   `json:"over_budget,omitempty"`
		ByAgent    *[]totalJSON    `json:"by_agent,omitempty"`
		ByModel    *[]totalJSON    `json:"by_model,omitempty"`
		ByWorkflow *[]totalJSON    `json:"by_workflow,omitempty"`
		ByWeek     *[]totalJSON    `json:"by_week,omitempty"`
		Challenges *challengesJSON `json:"challenges,omitempty"`
		Outcomes   *outcomesJSON   `json:"outcomes,omitempty"`
		Problems   *[]problemJSON  `json:"problems,omitempty"`
		Findings   *[]findingJSON  `json:"findings,omitempty"`
		Checks     *[]checkJSON    `json:"unstable_checks,omitempty"`
	}{Repo: repo, From: r.From.UTC().Format(time.RFC3339), To: r.To.UTC().Format(time.RFC3339)}
	if withProblems(by) {
		doc.Problems = problemsJSON(server, repo, r.Problems)
	}
	if withFindings(by) {
		doc.Findings = findingsJSON(server, repo, r.Findings)
	}
	if withChecks(by) {
		doc.Checks = checksJSON(server, repo, r.UnstableChecks)
	}
	if withChallenges(by) {
		doc.Challenges = r.Challenges.json()
	}
	if withOutcomes(by) {
		doc.Outcomes = r.Outcomes.json()
	}
	if by == "" || by == "ticket" {
		doc.Tickets, doc.OverBudget = ticketsJSON(r.Tickets), ticketsJSON(r.OverBudget)
	}
	for _, tt := range r.totalTables(by) {
		rows := totalsJSON(tt)
		switch tt.by {
		case "agent":
			doc.ByAgent = rows
		case "model":
			doc.ByModel = rows
		case "workflow":
			doc.ByWorkflow = rows
		case "week":
			doc.ByWeek = rows
		}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(doc)
}

// writeCSV writes each table as a block of rows that start with the table's name, under a header
// row, with an empty line between blocks.
func writeCSV(w io.Writer, server, repo string, r Report, by string) error {
	cw := csv.NewWriter(w)
	var blocks [][][]string
	if by == "" || by == "ticket" {
		blocks = append(blocks, ticketsCSV("tickets", r.Tickets), ticketsCSV("over_budget", r.OverBudget))
	}
	for _, tt := range r.totalTables(by) {
		blocks = append(blocks, totalsCSV(tt))
	}
	if withChallenges(by) {
		blocks = append(blocks, r.Challenges.csv())
	}
	if withOutcomes(by) {
		blocks = append(blocks, r.Outcomes.csv())
	}
	if withProblems(by) {
		blocks = append(blocks, problemsCSV(server, repo, r.Problems))
	}
	if withFindings(by) {
		blocks = append(blocks, findingsCSV(server, repo, r.Findings))
	}
	if withChecks(by) {
		blocks = append(blocks, checksCSV(server, repo, r.UnstableChecks))
	}
	for i, block := range blocks {
		if i > 0 {
			if err := cw.Write(nil); err != nil {
				return err
			}
		}
		if err := cw.WriteAll(block); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// totalsCSV is a table of totals as CSV rows, under its header. A new column goes after every existing
// one: scripts read them by position.
func totalsCSV(tt totalTable) [][]string {
	header := []string{"table", "key", "runs", "failed", "input_tokens", "output_tokens", "cache_read_tokens", "cache_write_tokens", "cost_usd", "deferred"}
	if tt.durations {
		header = append(header, "duration_s", "runs_without_duration")
		header = append(header, memoryColumns...)
	}
	out := [][]string{header}
	for _, t := range tt.rows {
		cells := []string{tt.name, t.Key, strconv.Itoa(t.Runs), strconv.Itoa(t.Failed), strconv.Itoa(t.InputTokens), strconv.Itoa(t.OutputTokens),
			strconv.Itoa(t.CacheReadTokens), strconv.Itoa(t.CacheWriteTokens), number(t.CostUSD), strconv.Itoa(t.Deferred)}
		if tt.durations {
			cells = append(cells, number(t.DurationS), strconv.Itoa(t.RunsWithoutDuration))
			cells = append(cells, t.Memory.cells()...)
		}
		out = append(out, cells)
	}
	return out
}

func ticketsCSV(name string, rows []TicketRow) [][]string {
	header := []string{"table", "number", "kind", "title", "state", "spend_usd", "budget_usd", "share", "runs", "failed", "deferred", "budget_today",
		"duration_s", "runs_without_duration", "opened_at", "closed_at", "time_to_close_s"}
	header = append(header, causeColumns(causeKeys())...)
	out := [][]string{append(header, memoryColumns...)}
	for i, j := range *ticketsJSON(rows) {
		budget, share, toClose := "", "", ""
		if j.BudgetUSD != nil {
			budget = number(*j.BudgetUSD)
		}
		if j.Share != nil {
			share = number(*j.Share)
		}
		if j.TimeToCloseS != nil {
			toClose = strconv.FormatInt(*j.TimeToCloseS, 10)
		}
		cells := []string{name, strconv.FormatInt(j.Number, 10), j.Kind, j.Title, j.State, number(j.SpendUSD), budget, share, strconv.Itoa(j.Runs), strconv.Itoa(j.Failed), strconv.Itoa(j.Deferred), strconv.FormatBool(j.BudgetToday),
			number(j.DurationS), strconv.Itoa(j.RunsWithoutDuration), dateCell(j.OpenedAt), dateCell(j.ClosedAt), toClose}
		cells = append(cells, causeCounts(j.FailedByCause, causeKeys())...)
		out = append(out, append(cells, rows[i].Memory.cells()...))
	}
	return out
}

// dateCell is a date of the JSON as a CSV cell, empty when missing.
func dateCell(date *string) string {
	if date == nil {
		return ""
	}
	return *date
}

// number writes a float unrounded, with a "." decimal separator.
func number(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
