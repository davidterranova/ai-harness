package stats

import (
	"context"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// outcomeTickets has events in two weeks of the period (2026-W50 and W51), one before it, and a run
// refused at the budget; the reviewer's rounds are on two tickets.
func outcomeTickets() []Ticket {
	w50 := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	w51 := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	return []Ticket{
		{Number: 4, Events: []Event{
			{Kind: EventQuestion, Agent: "architect", At: w50, Count: 3, OK: true},
			{Kind: EventReviewChanges, Agent: "reviewer", At: w51},
			{Kind: EventReviewChanges, Agent: "reviewer", At: w51},
			{Kind: EventReviewApprove, Agent: "reviewer", At: w51},
			{Kind: EventReviewStop, Agent: "reviewer", At: w51},
			{Kind: EventReviewGrant, Agent: "reviewer", At: w51, Count: 2},
			{Kind: EventReviewRestart, Agent: "reviewer", At: w51},
			{Kind: EventBudgetRaise, Agent: NoAgent, At: w51, USD: 10},                      // adds $5 to the run's $5
			{Kind: EventBudgetRaise, Agent: NoAgent, At: w51, USD: 12.5},                    // adds $2.50
			{Kind: EventQuestion, Agent: "architect", At: w50.AddDate(0, 0, -30), Count: 9}, // before the period
			{Kind: EventFinding, Agent: "reviewer", At: w51, Class: "test"},
			{Kind: EventFinding, Agent: "reviewer", At: w51, Class: "test"},
			{Kind: EventFinding, Agent: "reviewer", At: w51},                                  // no readable class
			{Kind: EventFinding, Agent: "reviewer", At: w50.AddDate(0, 0, -30), Class: "bug"}, // before the period
		}, Runs: []Run{
			{Agent: "implementer", At: w51, Refused: true},
			{Agent: "implementer", At: w51, Failed: true},   // another failure
			{Agent: "implementer", At: w50, Budget: ptr(5)}, // the budget in force before the raises
		}},
		{Number: 6, Events: []Event{{Kind: EventReviewChanges, Agent: "reviewer", At: w50}}},
	}
}

// TestOutcomesByAgentWeekAndTotal: a row per agent and per week with an event, and a total (FR-2,
// AC-3, AC-5, AC-7, AC-8, AC-9, AC-11, EC-4).
func TestOutcomesByAgentWeekAndTotal(t *testing.T) {
	o := Aggregate(outcomeTickets(), from, to).Outcomes
	keys := func(rows []Outcome) string {
		var ks []string
		for _, r := range rows {
			ks = append(ks, r.Key)
		}
		return strings.Join(ks, ",")
	}
	if got := keys(o.ByAgent); got != NoAgent+",architect,implementer,reviewer" {
		t.Errorf("agent rows %s", got)
	}
	if got := keys(o.ByWeek); got != "2026-W50,2026-W51" {
		t.Errorf("week rows %s", got)
	}
	byKey := map[string]Outcome{}
	for _, r := range append(o.ByAgent, o.ByWeek...) {
		byKey[r.Key] = r
	}
	if a := byKey["architect"]; a.QuestionRounds != 1 || a.Questions != 3 || a.OKRounds != 1 {
		t.Errorf("architect %+v, want 1 round, 3 questions, 1 ok", a)
	}
	if i := byKey["implementer"]; i.BudgetRefused != 1 {
		t.Errorf("implementer %+v, want 1 refused run", i)
	}
	if r := byKey["reviewer"]; r.ReviewRounds != 3 || r.Approvals != 1 || r.ReviewStops != 1 || r.Grants != 1 || r.GrantedRounds != 2 || r.Restarts != 1 || r.ReviewedTickets != 2 {
		t.Errorf("reviewer %+v", r)
	}
	if n := byKey[NoAgent]; n.BudgetRaises != 2 || !near(n.BudgetAddedUSD, 7.5) {
		t.Errorf("raises %+v, want 2 adding $7.50", n)
	}
	if w := byKey["2026-W50"]; w.QuestionRounds != 1 || w.ReviewRounds != 1 || w.ReviewedTickets != 1 || w.Findings != 0 {
		t.Errorf("W50 %+v", w)
	}
	if w := byKey["2026-W51"]; w.Findings != 3 || !reflect.DeepEqual(w.ByClass, map[string]int{"test": 2, OlderEngine: 1}) {
		t.Errorf("W51 findings %+v", w)
	}
	if r := byKey["reviewer"]; r.Findings != 3 || r.ByClass["test"] != 2 || r.ByClass[OlderEngine] != 1 {
		t.Errorf("reviewer findings %+v", r)
	}
	want := Outcome{Key: "Total", QuestionRounds: 1, Questions: 3, OKRounds: 1, BudgetRaises: 2, BudgetAddedUSD: 7.5, BudgetRefused: 1,
		ReviewRounds: 3, Approvals: 1, ReviewStops: 1, Grants: 1, GrantedRounds: 2, Restarts: 1, ReviewedTickets: 2,
		Findings: 3, ByClass: map[string]int{"test": 2, OlderEngine: 1},
		FailedRuns: 1, FailedByCause: map[string]int{OlderEngine: 1}}
	if !reflect.DeepEqual(o.Total, want) {
		t.Errorf("total %+v, want %+v", o.Total, want)
	}
}

// TestTheFormatsCarryTheSameOutcomes: md, json and csv of `--by outcome` hold the same counts (AC-1, AC-2).
func TestTheFormatsCarryTheSameOutcomes(t *testing.T) {
	r := Aggregate(outcomeTickets(), from, to)
	md := write(t, r, "outcome", "md")
	for _, want := range []string{"## Outcomes", "| agent architect | 1 | 3 | 1 | 0 | ~$0.00 | 0 | 0 |", "| week 2026-W51 |",
		"| **Total** | 1 | 3 | 1 | 2 | ~$7.50 | 1 | 3 | 1 | 1 | 1 | 2 | 1 | 2 | 3 | 1 (older engine) · 2 test | 1 | 1 (older engine) |",
		"| agent architect | 1 | 3 | 1 | 0 | ~$0.00 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |  | 0 | – |"} {
		if !strings.Contains(md, want) {
			t.Errorf("md misses %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "## Tickets") || strings.Contains(md, "## Challenges") {
		t.Errorf("--by outcome prints another table:\n%s", md)
	}
	_, all := decodeJSON(t, write(t, r, "outcome", "json"))
	doc, ok := all["outcomes"].(map[string]any)
	if !ok {
		t.Fatalf("json has no outcomes: %v", all)
	}
	total := doc["total"].(map[string]any)
	cs := csvTables(t, write(t, r, "outcome", "csv"))
	if len(cs) != 3 || len(cs["outcome_by_agent"]) != 4 || len(cs["outcome_by_week"]) != 2 || len(doc["by_agent"].([]any)) != 4 || len(doc["by_week"].([]any)) != 2 {
		t.Errorf("rows: csv %v, json %v", cs, doc)
	}
	row := cs["outcome_total"][0]
	for i, k := range []string{"question_rounds", "questions", "ok_rounds", "budget_raises", "budget_added_usd", "budget_refused", "review_rounds", "approvals",
		"review_stops", "grants", "granted_rounds", "fix_rounds", "reviewed_tickets", "blocking_findings"} {
		if row[i+2] != strconv.FormatFloat(total[k].(float64), 'f', -1, 64) {
			t.Errorf("%s: csv %s, json %v", k, row[i+2], total[k])
		}
	}
	byClass, _ := total["findings_by_class"].(map[string]any)
	if byClass["test"] != 2.0 || byClass[OlderEngine] != 1.0 || len(byClass) != 2 {
		t.Errorf("json findings_by_class %v", total["findings_by_class"])
	}
	if got := row[16]; got != OlderEngine+"=1;test=2" {
		t.Errorf("csv findings_by_class %q", got)
	}
	if row[17] != strconv.FormatFloat(total["failed_runs"].(float64), 'f', -1, 64) {
		t.Errorf("failed_runs: csv %s, json %v", row[17], total["failed_runs"])
	}
	byCause := total["failed_by_cause"].(map[string]any)
	for i, k := range []string{"turn_limit", "timeout", "job_deadline", "checks", "report", "cannot_start", "other", NotRecorded} {
		if got := row[18+i]; got != strconv.FormatFloat(byCause[k].(float64), 'f', -1, 64) {
			t.Errorf("cause %s: csv %s, json %v", k, got, byCause[k])
		}
	}
	if _, has := byCause["budget"]; has || byCause[OlderEngine].(float64) != 1 || len(byCause) != 12 {
		t.Errorf("json causes %v, want no budget key", byCause)
	}
	if out := write(t, r, "outcome", "csv"); strings.Contains(out, "failed_budget") {
		t.Errorf("csv has a failed_budget column:\n%s", out)
	}
	if got := row[18+8]; got != strconv.FormatFloat(total["commands"].(float64), 'f', -1, 64) {
		t.Errorf("csv commands %s after the causes, json %v", got, total["commands"])
	}
}

// TestFailedRunsCountByCause: Collect reads each failed run's cause, and the outcome table counts each
// run once under it, a budget refusal and a pre-start job-deadline refusal from their text, a record
// without a cause or with an unknown one, and no footer, under "(older engine)", and a deferred or paused run under
// none (FR-3, FR-4, AC-2 to AC-7, EC-1 to EC-5).
func TestFailedRunsCountByCause(t *testing.T) {
	now := time.Now().UTC()
	failed := func(id string, cost float64, cause usage.Cause) usage.Record {
		r := rec(id, 4, now, cost)
		r.Agent, r.Outcome, r.Cause = "implementer", usage.Failed, cause
		return r
	}
	resumed, segment := failed("r1", 1, usage.CauseTurnLimit), failed("r1-r1", 0.5, usage.CauseTurnLimit)
	segment.Resume = "turn_limit"
	old := failed("r2", 1, "")
	unknown := failed("r3", 2, "gremlins")
	deferred := failed("r4", 1, "")
	deferred.DeferredUntil = now.Add(time.Hour)
	paused := rec("r5", 4, now, 1)
	paused.Agent = "implementer"
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true)
	for _, body := range []string{
		"agent stopped\n\n" + usage.Format(resumed) + "\n" + usage.Format(segment),
		"agent stopped\n\n" + usage.Format(old),
		"agent stopped\n\n" + usage.Format(unknown),
		"deferred\n\n" + usage.Format(deferred),
		"⏹️ paused\n\n" + usage.Format(paused),
		"💸 **Ticket budget reached**: so the `implementer` agent did not start.\n\n<!-- ai-harness:run agent=implementer entry=1 round=1 -->",
		"⏱️ **The job ran out of time**: the `implementer` agent did not start.\n\n<!-- ai-harness:run agent=implementer entry=1 round=2 -->",
	} {
		mem.AddComment(4, "ai-bot", body)
	}
	tickets, err := Collect(context.Background(), mem, "ai-bot", budgets{}, now.Add(-time.Hour), discard)
	if err != nil {
		t.Fatal(err)
	}
	r := Aggregate(tickets, now.Add(-time.Hour), now.Add(time.Hour))
	// The records carry no footer, so nothing names an engine that records causes (#514).
	want := map[string]int{"turn_limit": 1, "job_deadline": 1, OlderEngine: 2}
	if o := r.Outcomes.Total; o.FailedRuns != 4 || o.BudgetRefused != 1 || !reflect.DeepEqual(o.FailedByCause, want) {
		t.Errorf("failed %d by cause %v, refused %d; want 4, %v, 1", o.FailedRuns, o.FailedByCause, o.BudgetRefused, want)
	}
	if len(r.ByAgent) != 1 || r.ByAgent[0].Runs != 6 || r.ByAgent[0].Failed != 4 || r.ByAgent[0].Deferred != 1 || !near(r.ByAgent[0].CostUSD, 6.5) {
		t.Errorf("agent rows %+v; want 6 runs, 4 failed, 1 deferred, $6.50 spent", r.ByAgent)
	}
}

// TestARefusalIsNotARun: an implementer refusal and an implementer run that failed at the turn limit
// give one failed run with its cause and one refusal, in every output of `--by outcome`, and a
// Tickets row of 1 run and 1 failed run (FR-11, FR-12, FR-13, AC-19, AC-20); a refusal of `/ai
// resolve-conflicts` and a reply written before the change count as refusals too (AC-22, EC-11).
func TestARefusalIsNotARun(t *testing.T) {
	now := time.Now().UTC()
	failed := rec("r1", 4, now, 2)
	failed.Agent, failed.Outcome, failed.Cause = "implementer", usage.Failed, usage.CauseTurnLimit
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true)
	mem.AddIssue(5, true)
	mem.AddComment(4, "ai-bot", "💸 **Ticket budget reached**: agents have spent about $21.30 on this ticket and its pull requests, and its budget is $20.00, so the `implementer` agent did not start.\n\n<!-- ai-harness:run agent=implementer entry=1 round=1 -->")
	mem.AddComment(4, "ai-bot", "agent stopped\n\n"+usage.Format(failed))
	// Ticket 5: a refusal of /ai resolve-conflicts, and an older refusal reply, and no run.
	mem.AddComment(5, "ai-bot", "💸 **Ticket budget reached**: agents have spent about $21.30 on this ticket and its pull requests, and its budget is $20.00, so the `conflict-resolver` agent did not start. To go on, raise it.\n\n<!-- ai-harness:run agent=conflict-resolver entry=2 round=1 -->")
	mem.AddComment(5, "ai-bot", "💸 **Ticket budget reached**: …\n\n<!-- ai-harness:run agent=implementer entry=3 round=1 -->")
	tickets, err := Collect(context.Background(), mem, "ai-bot", budgets{}, now.Add(-time.Hour), discard)
	if err != nil {
		t.Fatal(err)
	}
	r := Aggregate(tickets, now.Add(-time.Hour), now.Add(time.Hour))

	byAgent := map[string]Outcome{}
	for _, o := range r.Outcomes.ByAgent {
		byAgent[o.Key] = o
	}
	if i := byAgent["implementer"]; i.FailedRuns != 1 || !reflect.DeepEqual(i.FailedByCause, map[string]int{"turn_limit": 1}) || i.BudgetRefused != 2 {
		t.Errorf("implementer %+v; want 1 failed (1 turn_limit), 2 refused", i)
	}
	if c := byAgent["conflict-resolver"]; c.FailedRuns != 0 || c.BudgetRefused != 1 {
		t.Errorf("conflict-resolver %+v; want 0 failed, 1 refused", c)
	}
	if o := r.Outcomes.Total; o.FailedRuns != 1 || o.BudgetRefused != 3 {
		t.Errorf("total %+v; want 1 failed, 3 refused", o)
	}
	md := write(t, r, "outcome", "md")
	if !strings.Contains(md, "| 1 | 1 turn_limit |") || strings.Contains(md, "1 budget") || strings.Contains(md, "2 budget") {
		t.Errorf("md:\n%s", md)
	}
	if js := write(t, r, "outcome", "json"); strings.Contains(js, `"budget"`) {
		t.Errorf("json has a budget cause:\n%s", js)
	}
	if out := write(t, r, "outcome", "csv"); strings.Contains(out, "failed_budget") {
		t.Errorf("csv has a failed_budget column:\n%s", out)
	}

	if len(r.Tickets) != 2 {
		t.Fatalf("tickets %+v, want 2 rows: a ticket with only refusals keeps its row", r.Tickets)
	}
	if t4 := r.Tickets[0]; t4.Number != 4 || t4.Runs != 1 || t4.Failed != 1 || !near(t4.SpendUSD, 2) {
		t.Errorf("ticket 4 %+v; want 1 run, 1 failed, $2", t4)
	}
	if t5 := r.Tickets[1]; t5.Number != 5 || t5.Runs != 0 || t5.Failed != 0 {
		t.Errorf("ticket 5 %+v; want 0 runs", t5)
	}
	if len(r.ByAgent) != 1 || r.ByAgent[0].Key != "implementer" || r.ByAgent[0].Runs != 1 || r.ByAgent[0].Failed != 1 {
		t.Errorf("agent rows %+v; want the implementer's 1 run, 1 failed", r.ByAgent)
	}
	for _, rows := range [][]Total{r.ByModel, r.ByWorkflow, r.ByWeek} {
		for _, row := range rows {
			if row.Runs != 1 || row.Failed != 1 {
				t.Errorf("row %+v; want 1 run, 1 failed", row)
			}
		}
	}
	if want := map[string]int{"implementer": 2, "conflict-resolver": 1}; !reflect.DeepEqual(r.Refused, want) {
		t.Errorf("refused %v, want %v", r.Refused, want)
	}
}

// TestAddKeepsTheClassesOfBoth: the digest's sum of repositories adds the findings by class, and
// leaves the rows it adds unchanged.
func TestAddKeepsTheClassesOfBoth(t *testing.T) {
	a := Outcome{Findings: 2, ByClass: map[string]int{"bug": 2}}
	b := Outcome{Findings: 2, ByClass: map[string]int{"bug": 1, "test": 1}}
	sum := a.Add(b)
	if sum.Findings != 4 || !reflect.DeepEqual(sum.ByClass, map[string]int{"bug": 3, "test": 1}) {
		t.Errorf("sum %+v", sum)
	}
	if a.ByClass["bug"] != 2 || b.ByClass["bug"] != 1 {
		t.Errorf("Add changed its operands: %v, %v", a.ByClass, b.ByClass)
	}
	if got := sum.ClassCell(); got != "3 bug · 1 test" {
		t.Errorf("cell %q", got)
	}
	if zero := (Outcome{}).Add(Outcome{}); zero.ByClass != nil || zero.ClassCell() != "" {
		t.Errorf("empty sum %+v", zero)
	}
}

// TestCollectWithCountsTheFindingsOfTheReviewsItReads: the reviews of a ticket's pull request reach
// Signals.Findings, the reviewer's in each round (EC-3), and a person's give nothing (EC-5).
func TestCollectWithCountsTheFindingsOfTheReviewsItReads(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true)
	mem.AddComment(4, "ai-bot", "✅ done\n\n"+usage.Format(rec("r1", 4, now, 1)))
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "x", Head: "ai/4-x", Base: "main"})
	if err != nil {
		t.Fatal(err)
	}
	mem.AddReview(pr.Number, "ai-bot", forge.ReviewComment, "round 1 class=test")
	mem.AddReview(pr.Number, "ai-bot", forge.ReviewComment, "round 2 class=test")
	mem.AddReview(pr.Number, "dev", forge.ReviewRequestChanges, "class=bug")
	tickets, err := CollectWith(ctx, mem, "ai-bot", budgets{}, &fakeSignals{}, now.Add(-time.Hour), discard)
	if err != nil {
		t.Fatal(err)
	}
	// The in-memory forge dates its reviews from its own clock: the period covers both.
	r := Aggregate(tickets, time.Time{}, now.Add(time.Hour))
	if got := r.Outcomes.Total; got.Findings != 2 || !reflect.DeepEqual(got.ByClass, map[string]int{"test": 2}) {
		t.Errorf("findings %+v, want 2 test", got)
	}
}

// TestNoOutcomeSaysSo: a period without an event prints an empty table that says so (AC-12, EC-5).
func TestNoOutcomeSaysSo(t *testing.T) {
	r := Aggregate(nil, from, to)
	if md := write(t, r, "outcome", "md"); !strings.Contains(md, "No outcome in this period.") || strings.Contains(md, "| **Total** |") {
		t.Errorf("md:\n%s", md)
	}
	if cs := csvTables(t, write(t, r, "outcome", "csv")); len(cs["outcome_total"]) != 1 || len(cs["outcome_by_agent"]) != 0 {
		t.Errorf("csv %v", cs)
	}
}

// TestCommandsCountByVerb: the commands count by verb, the refused ones apart, and each ticket with a
// command once, in md, json and csv after the existing columns; Add sums them (FR-8, FR-9, AC-10).
func TestCommandsCountByVerb(t *testing.T) {
	at := from.Add(time.Hour)
	command := func(verb string, refused bool) Event {
		return Event{Kind: EventCommand, Agent: NoAgent, At: at, Verb: verb, Refused: refused}
	}
	tickets := []Ticket{
		{Number: 4, Events: []Event{command("retry", false), command("retry", false), command("approve", true)}},
		{Number: 5, Events: []Event{command("(unknown)", true)}},
		{Number: 6, Events: []Event{command("retry", false)}, Runs: nil},
		{Number: 7, Events: []Event{{Kind: EventCommand, Verb: "retry", At: to.Add(time.Hour)}}}, // after the period
	}
	r := Aggregate(tickets, from, to)
	got := r.Outcomes.Total
	if !reflect.DeepEqual(got.CommandsByVerb, map[string]int{"retry": 3, "approve": 1, "(unknown)": 1}) ||
		!reflect.DeepEqual(got.RefusedByVerb, map[string]int{"approve": 1, "(unknown)": 1}) || got.CommandTickets != 3 {
		t.Fatalf("total %+v", got)
	}
	if got.Commands() != 5 || got.RefusedCommands() != 2 {
		t.Errorf("commands %d, refused %d; want 5 and 2", got.Commands(), got.RefusedCommands())
	}
	if sum := got.Add(got); sum.CommandsByVerb["retry"] != 6 || sum.RefusedByVerb["approve"] != 2 || sum.CommandTickets != 6 {
		t.Errorf("Add = %+v", sum)
	}
	if md := write(t, r, "outcome", "md"); !strings.Contains(md, "| Commands | Commands by verb | Refused commands | Refused by verb | Tickets with a command |") ||
		!strings.Contains(md, "| 5 | 1 (unknown) · 1 approve · 3 retry | 2 | 1 (unknown) · 1 approve | 3 |") {
		t.Errorf("md:\n%s", md)
	}
	var doc struct {
		Outcomes struct {
			Total outcomeJSON `json:"total"`
		} `json:"outcomes"`
	}
	if err := json.Unmarshal([]byte(write(t, r, "outcome", "json")), &doc); err != nil {
		t.Fatal(err)
	}
	if j := doc.Outcomes.Total; j.Commands != 5 || j.Refused != 2 || j.CommandTickets != 3 || j.CommandsByVerb["retry"] != 3 || j.RefusedByVerb["approve"] != 1 {
		t.Errorf("json total %+v", j)
	}
	total := csvTables(t, write(t, r, "outcome", "csv"))["outcome_total"][0]
	// The command columns come before failed_older_engine and failed_never_reported (#514), then
	// budget_raises_without_amount (#512), failed_memory (#816) and failed_stalled (#813).
	if tail := total[len(total)-10 : len(total)-5]; !reflect.DeepEqual(tail, []string{"5", "(unknown)=1;approve=1;retry=3", "2", "(unknown)=1;approve=1", "3"}) {
		t.Errorf("csv total command columns %v", tail)
	}
	if last := total[len(total)-3]; last != "0" {
		t.Errorf("csv total budget_raises_without_amount %q", last)
	}
}

// fakeSignals reports one approval for each ticket it reads, at the time of the ticket's newest
// comment, and names an outcome in a comment that says "record".
type fakeSignals struct{ read []int64 }

func (f *fakeSignals) HasEvent(body string) bool { return strings.Contains(body, "record") }

func (f *fakeSignals) Events(_ context.Context, is forge.Issue, items Items) ([]Event, error) {
	comments := items.Comments
	f.read = append(f.read, is.Number)
	if len(comments) == 0 {
		return nil, nil
	}
	return []Event{{Kind: EventReviewApprove, Agent: "reviewer", At: comments[len(comments)-1].CreatedAt}}, nil
}

func (f *fakeSignals) Reviewer() string { return "reviewer" }

// Findings reports one finding of the class the review's body names after "class=", for a review by
// the bot; none for another author's.
func (f *fakeSignals) Findings(_ int64, r forge.Review) ([]Event, error) {
	if r.Author != "ai-bot" {
		return nil, nil
	}
	_, class, _ := strings.Cut(r.Body, "class=")
	return []Event{{Kind: EventFinding, Agent: "reviewer", At: r.SubmittedAt, Class: class}}, nil
}

// TestCollectWithReadsTicketsWithAnOutcome: Collect reads the tickets a bot comment of the period names
// with an outcome, besides those with a run; such a ticket has no row in the tables of runs, and a
// record in a person's comment names no ticket (O-4, NFR-4, AC-13).
func TestCollectWithReadsTicketsWithAnOutcome(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true)
	mem.AddComment(4, "ai-bot", "✅ done\n\n"+usage.Format(rec("r1", 4, now, 1)))
	mem.AddIssue(5, true)
	mem.AddComment(5, "ai-bot", "record")
	mem.AddIssue(6, true)
	mem.AddComment(6, "dev", "record")
	signals := &fakeSignals{}
	tickets, err := CollectWith(ctx, mem, "ai-bot", budgets{}, signals, now.Add(-time.Hour), discard)
	if err != nil {
		t.Fatal(err)
	}
	if len(tickets) != 2 || tickets[0].Number != 4 || tickets[1].Number != 5 || len(signals.read) != 2 {
		t.Fatalf("tickets %+v, signals read %v", tickets, signals.read)
	}
	r := Aggregate(tickets, now.Add(-time.Hour), now.Add(time.Hour))
	if len(r.Tickets) != 1 || r.Tickets[0].Number != 4 {
		t.Errorf("ticket rows %+v, want #4 only", r.Tickets)
	}
	if r.Outcomes.Total.Approvals != 2 {
		t.Errorf("approvals %d, want 2", r.Outcomes.Total.Approvals)
	}
}

// TestACollectWithoutSignalsReadsNoEvent: a nil Signals reads no events and no more tickets.
func TestACollectWithoutSignalsReadsNoEvent(t *testing.T) {
	now := time.Now().UTC()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(5, true)
	mem.AddComment(5, "ai-bot", "record")
	tickets, err := Collect(context.Background(), mem, "ai-bot", budgets{}, now.Add(-time.Hour), discard)
	if err != nil || len(tickets) != 0 {
		t.Errorf("Collect = %+v, %v; want nothing", tickets, err)
	}
}

// TestARunRefusedAtTheBudgetIsRefused: Collect keeps the refusal usage reads from a refusal's text,
// with no cause; the ticket keeps its row, and no agent ran (FR-11, TD-6).
func TestARunRefusedAtTheBudgetIsRefused(t *testing.T) {
	now := time.Now().UTC()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true)
	mem.AddComment(4, "ai-bot", "💸 **Ticket budget reached**: so the `implementer` agent did not start.\n\n<!-- ai-harness:run agent=implementer entry=1 round=1 -->")
	tickets, err := Collect(context.Background(), mem, "ai-bot", budgets{}, now.Add(-time.Hour), discard)
	if err != nil || len(tickets) != 1 || len(tickets[0].Runs) != 1 || !tickets[0].Runs[0].Refused || tickets[0].Runs[0].Failed || tickets[0].Runs[0].Cause != "" {
		t.Fatalf("Collect = %+v, %v", tickets, err)
	}
	r := Aggregate(tickets, now.Add(-time.Hour), now.Add(time.Hour))
	if r.Outcomes.Total.BudgetRefused != 1 || r.Outcomes.Total.FailedRuns != 0 || len(r.ByAgent) != 0 || r.Ran() {
		t.Errorf("refused %d, failed %d, agents %+v; want 1, 0 and none", r.Outcomes.Total.BudgetRefused, r.Outcomes.Total.FailedRuns, r.ByAgent)
	}
	if len(r.Tickets) != 1 || r.Tickets[0].Runs != 0 {
		t.Errorf("tickets %+v; want the ticket's row with 0 runs", r.Tickets)
	}
}

// TestTheMeasuresAreTheColumnsAndCells: the list of measures the digest shows as rows, and the columns
// and cells of `harness stats`, hold the same names and values in the same order, with the text the
// table had before (#756 AC-16, AC-21).
func TestTheMeasuresAreTheColumnsAndCells(t *testing.T) {
	const columns = "Question rounds | Questions | `ok` rounds | Budget raises | Added | Refused at budget | Review rounds | Approvals | Stops at cap | Grants | Granted rounds | Fix rounds | Reviewed tickets | Blocking findings | By class | Failed runs | Failed by cause | Commands | Commands by verb | Refused commands | Refused by verb | Tickets with a command"
	if OutcomeColumns != columns {
		t.Errorf("OutcomeColumns = %q, want %q", OutcomeColumns, columns)
	}
	o := Outcome{QuestionRounds: 1, Questions: 2, OKRounds: 3, BudgetRaises: 4, BudgetAddedUSD: 5, BudgetRaisesWithoutAmount: 6, BudgetRefused: 7,
		ReviewRounds: 8, Approvals: 9, ReviewStops: 10, Grants: 11, GrantedRounds: 12, Restarts: 13, ReviewedTickets: 14,
		Findings: 15, ByClass: map[string]int{"bug": 15}, FailedRuns: 16, FailedByCause: map[string]int{"checks": 16},
		CommandsByVerb: map[string]int{"fix": 10, "retry": 7}, RefusedByVerb: map[string]int{"fix": 18}, CommandTickets: 19}
	const cells = "1 | 2 | 3 | 4 | ~$5.00 (6 without amount) | 7 | 8 | 9 | 10 | 11 | 12 | 13 | 14 | 15 | 15 bug | 16 | 16 checks | 17 | 10 fix · 7 retry | 18 | 18 fix | 19"
	if got := o.Cells(); got != cells {
		t.Errorf("Cells = %q, want %q", got, cells)
	}
	names, values := strings.Split(columns, " | "), strings.Split(cells, " | ")
	measures := o.Measures()
	if len(measures) != 22 || len(names) != 22 || len(values) != 22 {
		t.Fatalf("%d measures, %d columns, %d cells, want 22 of each", len(measures), len(names), len(values))
	}
	for i, m := range measures {
		if m.Name != names[i] || m.Value != values[i] {
			t.Errorf("measure %d = %+v, want %s: %s", i, m, names[i], values[i])
		}
	}
}
