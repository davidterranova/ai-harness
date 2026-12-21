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
			{Kind: EventBudgetRaise, Agent: NoAgent, At: w51, USD: 5},
			{Kind: EventBudgetRaise, Agent: NoAgent, At: w51, USD: 2.5},
			{Kind: EventQuestion, Agent: "architect", At: w50.AddDate(0, 0, -30), Count: 9}, // before the period
			{Kind: EventFinding, Agent: "reviewer", At: w51, Class: "test"},
			{Kind: EventFinding, Agent: "reviewer", At: w51, Class: "test"},
			{Kind: EventFinding, Agent: "reviewer", At: w51},                                  // no readable class
			{Kind: EventFinding, Agent: "reviewer", At: w50.AddDate(0, 0, -30), Class: "bug"}, // before the period
		}, Runs: []Run{
			{Agent: "implementer", At: w51, Failed: true, Cause: usage.CauseBudget},
			{Agent: "implementer", At: w51, Failed: true}, // another failure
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
	if w := byKey["2026-W51"]; w.Findings != 3 || !reflect.DeepEqual(w.ByClass, map[string]int{"test": 2, NotRecorded: 1}) {
		t.Errorf("W51 findings %+v", w)
	}
	if r := byKey["reviewer"]; r.Findings != 3 || r.ByClass["test"] != 2 || r.ByClass[NotRecorded] != 1 {
		t.Errorf("reviewer findings %+v", r)
	}
	want := Outcome{Key: "Total", QuestionRounds: 1, Questions: 3, OKRounds: 1, BudgetRaises: 2, BudgetAddedUSD: 7.5, BudgetRefused: 1,
		ReviewRounds: 3, Approvals: 1, ReviewStops: 1, Grants: 1, GrantedRounds: 2, Restarts: 1, ReviewedTickets: 2,
		Findings: 3, ByClass: map[string]int{"test": 2, NotRecorded: 1},
		FailedRuns: 2, FailedByCause: map[string]int{"budget": 1, NotRecorded: 1}}
	if !reflect.DeepEqual(o.Total, want) {
		t.Errorf("total %+v, want %+v", o.Total, want)
	}
}

// TestTheFormatsCarryTheSameOutcomes: md, json and csv of `--by outcome` hold the same counts (AC-1, AC-2).
func TestTheFormatsCarryTheSameOutcomes(t *testing.T) {
	r := Aggregate(outcomeTickets(), from, to)
	md := write(t, r, "outcome", "md")
	for _, want := range []string{"## Outcomes", "| agent architect | 1 | 3 | 1 | 0 | ~$0.00 | 0 | 0 |", "| week 2026-W51 |",
		"| **Total** | 1 | 3 | 1 | 2 | ~$7.50 | 1 | 3 | 1 | 1 | 1 | 2 | 1 | 2 | 3 | 1 (not recorded) · 2 test | 2 | 1 budget · 1 (not recorded) |",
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
	if byClass["test"] != 2.0 || byClass[NotRecorded] != 1.0 || len(byClass) != 2 {
		t.Errorf("json findings_by_class %v", total["findings_by_class"])
	}
	if got := row[16]; got != NotRecorded+"=1;test=2" {
		t.Errorf("csv findings_by_class %q", got)
	}
	if row[17] != strconv.FormatFloat(total["failed_runs"].(float64), 'f', -1, 64) {
		t.Errorf("failed_runs: csv %s, json %v", row[17], total["failed_runs"])
	}
	byCause := total["failed_by_cause"].(map[string]any)
	for i, k := range []string{"turn_limit", "timeout", "job_deadline", "checks", "report", "cannot_start", "other", "budget", NotRecorded} {
		if got := row[18+i]; got != strconv.FormatFloat(byCause[k].(float64), 'f', -1, 64) {
			t.Errorf("cause %s: csv %s, json %v", k, got, byCause[k])
		}
	}
	if byCause["budget"].(float64) != 1 || byCause[NotRecorded].(float64) != 1 {
		t.Errorf("json causes %v", byCause)
	}
}

// TestFailedRunsCountByCause: Collect reads each failed run's cause, and the outcome table counts each
// run once under it, a budget refusal and a pre-start job-deadline refusal from their text, a record
// without a cause or with an unknown one under "(not recorded)", and a deferred or paused run under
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
	want := map[string]int{"turn_limit": 1, "budget": 1, "job_deadline": 1, NotRecorded: 2}
	if o := r.Outcomes.Total; o.FailedRuns != 5 || !reflect.DeepEqual(o.FailedByCause, want) {
		t.Errorf("failed %d by cause %v; want 5, %v", o.FailedRuns, o.FailedByCause, want)
	}
	if len(r.ByAgent) != 1 || r.ByAgent[0].Failed != 5 || r.ByAgent[0].Deferred != 1 || !near(r.ByAgent[0].CostUSD, 6.5) {
		t.Errorf("agent rows %+v; want 5 failed, 1 deferred, $6.50 spent", r.ByAgent)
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
	if tail := total[len(total)-5:]; !reflect.DeepEqual(tail, []string{"5", "(unknown)=1;approve=1;retry=3", "2", "(unknown)=1;approve=1", "3"}) {
		t.Errorf("csv total ends with %v", tail)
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

// TestARunRefusedAtTheBudgetKeepsItsCause: Collect keeps the cause usage reads from a refusal's text.
func TestARunRefusedAtTheBudgetKeepsItsCause(t *testing.T) {
	now := time.Now().UTC()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true)
	mem.AddComment(4, "ai-bot", "💸 **Ticket budget reached**: so the `implementer` agent did not start.\n\n<!-- ai-harness:run agent=implementer entry=1 round=1 -->")
	tickets, err := Collect(context.Background(), mem, "ai-bot", budgets{}, now.Add(-time.Hour), discard)
	if err != nil || len(tickets) != 1 || len(tickets[0].Runs) != 1 || tickets[0].Runs[0].Cause != usage.CauseBudget {
		t.Fatalf("Collect = %+v, %v", tickets, err)
	}
	r := Aggregate(tickets, now.Add(-time.Hour), now.Add(time.Hour))
	if r.Outcomes.Total.BudgetRefused != 1 || r.ByAgent[0].Failed != 1 {
		t.Errorf("refused %d, failed %+v; want 1 and 1", r.Outcomes.Total.BudgetRefused, r.ByAgent)
	}
}
