package dispatch

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// usageRecordsOf reads every usage record a posted body carries, in order.
func usageRecordsOf(t *testing.T, body string) []usage.Record {
	t.Helper()
	runs, err := usage.ReadAll(body)
	if err != nil {
		t.Fatalf("usage.ReadAll: %v:\n%s", err, body)
	}
	var out []usage.Record
	for _, r := range runs {
		if r.Record == nil {
			t.Fatalf("a run without a record: %+v:\n%s", r, body)
		}
		out = append(out, *r.Record)
	}
	return out
}

// twoSegments is a run of two calls: a first one of 80 turns, $8.55, and a segment resumed after the turn
// limit of 40 turns, $2.10. Its figures are the totals of both, as part 3's runAgent returns them.
func twoSegments() agent.Result {
	seg := agent.Result{Turns: 40, Duration: 60 * time.Second, InputTokens: 30, OutputTokens: 10, CacheReadTokens: 300, CacheWriteTokens: 20, CostUSD: 2.10,
		ByModel: map[string]usage.Usage{"claude-sonnet-5-5": {InputTokens: 30, OutputTokens: 10, CacheReadTokens: 300, CacheWriteTokens: 20, CostUSD: 2.10}},
		Resume:  agent.ResumeTurnLimit}
	return agent.Result{Text: "COMMIT: build: add a Makefile (#4)\n\nAdds targets.",
		Turns: 120, Duration: 200 * time.Second, InputTokens: 130, OutputTokens: 60, CacheReadTokens: 1300, CacheWriteTokens: 220, CostUSD: 10.65,
		ByModel: map[string]usage.Usage{
			"claude-sonnet-5-5": {InputTokens: 110, OutputTokens: 50, CacheReadTokens: 1200, CacheWriteTokens: 200, CostUSD: 10.25},
			"claude-haiku-5-5":  {InputTokens: 20, OutputTokens: 10, CacheReadTokens: 100, CacheWriteTokens: 20, CostUSD: 0.4},
		},
		Segments: []agent.Result{seg}}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// AC-27, AC-31: a run of two segments ends with the footer of its totals, marked resumed ×1, and two
// records: the run's, with the first call's figures, and the segment's, with its own and its kind.
func TestARunOfTwoSegmentsCarriesARecordPerSegment(t *testing.T) {
	svc := botService()
	svc.RunID = "77"
	a := agent.Agent{Name: "implementer", Model: "claude-sonnet-5-5"}
	u := runUsage{id: "77-c3", ticket: 4}
	body := svc.closing(u, a, twoSegments(), usage.OK)

	f := footer(a, twoSegments(), svc.RunURL)
	if !strings.Contains(f, " · resumed ×1 · 120 turns · 3m20s · 130 in / 60 out tokens · ~$10.65 · ") {
		t.Errorf("footer = %s, want the totals and resumed ×1 before the turns", f)
	}
	if !strings.HasPrefix(body, f+"\n") {
		t.Errorf("the closing does not start with the footer:\n%s", body)
	}
	// NFR-4: a reader without the records still reads the run from the resumed footer (usage.footerLine).
	if run, ok, err := usage.Read(f); err != nil || !ok || run.Record != nil || run.Agent != "implementer" || !near(run.CostUSD, 10.65) {
		t.Errorf("usage.Read(footer) = %+v, %v, %v, want the implementer's run of $10.65 from the footer alone", run, ok, err)
	}
	if run, ok, _ := usage.Read(body); !ok || run.Record == nil || run.Record.RunID != "77-c3" {
		t.Errorf("usage.Read = %+v, want the run's own record", run)
	}

	recs := usageRecordsOf(t, body)
	if len(recs) != 2 {
		t.Fatalf("%d records, want 2:\n%s", len(recs), body)
	}
	base, seg := recs[0], recs[1]
	if base.RunID != "77-c3" || base.Resume != "" || base.Turns != 80 || base.DurationS != 140 ||
		base.Usage != (usage.Usage{InputTokens: 100, OutputTokens: 50, CacheReadTokens: 1000, CacheWriteTokens: 200, CostUSD: base.CostUSD}) || !near(base.CostUSD, 8.55) {
		t.Errorf("base record = %+v", base)
	}
	if seg.RunID != "77-c3-r1" || seg.Resume != "turn_limit" || seg.Turns != 40 || seg.DurationS != 60 ||
		seg.Usage != (usage.Usage{InputTokens: 30, OutputTokens: 10, CacheReadTokens: 300, CacheWriteTokens: 20, CostUSD: 2.10}) {
		t.Errorf("segment record = %+v", seg)
	}
	// Per-model usage is subtracted per model.
	models := map[string]usage.Usage{}
	for _, m := range base.Models {
		models[m.Model] = m.Usage
	}
	if s := models["claude-sonnet-5-5"]; s.InputTokens != 80 || s.CacheReadTokens != 900 || !near(s.CostUSD, 8.15) {
		t.Errorf("base sonnet = %+v", s)
	}
	if h := models["claude-haiku-5-5"]; h.InputTokens != 20 || !near(h.CostUSD, 0.4) || len(models) != 2 {
		t.Errorf("base models = %+v", base.Models)
	}
	if len(seg.Models) != 1 || seg.Models[0].Model != "claude-sonnet-5-5" || !near(seg.Models[0].CostUSD, 2.10) {
		t.Errorf("segment models = %+v", seg.Models)
	}
	for _, rec := range recs {
		if rec.Outcome != usage.OK || rec.Ticket != 4 || rec.Agent != "implementer" {
			t.Errorf("record = %+v, want the run's outcome and ticket", rec)
		}
	}
}

func TestTheRecordsOfARun(t *testing.T) {
	seg := func(kind agent.ResumeKind, turns int, cost float64) agent.Result {
		return agent.Result{Turns: turns, CostUSD: cost, InputTokens: turns, Resume: kind}
	}
	tests := map[string]struct {
		id     string
		r      agent.Result
		ids    []string
		turns  []int
		resume []string
	}{
		"a run without segments": {"7-c3", agent.Result{Turns: 5, CostUSD: 1}, []string{"7-c3"}, []int{5}, []string{""}},
		"two segments, numbered in run order": {"7-c3",
			agent.Result{Turns: 100, CostUSD: 3, InputTokens: 100, Segments: []agent.Result{seg(agent.ResumeTurnLimit, 40, 1), seg(agent.ResumeCheckRetry, 10, 0.5)}},
			[]string{"7-c3", "7-c3-r1", "7-c3-r2"}, []int{50, 40, 10}, []string{"", "turn_limit", "check_retry"}},
		"a challenger's segment": {"7-c3-challenger",
			agent.Result{Turns: 30, CostUSD: 1, Segments: []agent.Result{seg(agent.ResumeTurnLimit, 10, 0.25)}},
			[]string{"7-c3-challenger", "7-c3-challenger-r1"}, []int{20, 10}, []string{"", "turn_limit"}},
		"a line thread's segment": {"7-l5",
			agent.Result{Turns: 30, CostUSD: 1, Segments: []agent.Result{seg(agent.ResumeTurnLimit, 10, 0.25)}},
			[]string{"7-l5", "7-l5-r1"}, []int{20, 10}, []string{"", "turn_limit"}},
		"figures beyond the totals clamp at 0": {"7-c3",
			agent.Result{Turns: 5, CostUSD: 1, Segments: []agent.Result{seg(agent.ResumeTurnLimit, 10, 1.0000000001)}},
			[]string{"7-c3", "7-c3-r1"}, []int{0, 10}, []string{"", "turn_limit"}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			svc := botService()
			recs := usageRecordsOf(t, svc.closing(runUsage{id: tc.id}, agent.Agent{Name: "a", Model: "m"}, tc.r, usage.OK))
			if len(recs) != len(tc.ids) {
				t.Fatalf("records %+v, want %v", recs, tc.ids)
			}
			var sum float64
			for i, rec := range recs {
				if rec.RunID != tc.ids[i] || rec.Turns != tc.turns[i] || rec.Resume != tc.resume[i] || rec.CostUSD < 0 || rec.InputTokens < 0 {
					t.Errorf("record %d = %+v, want %s, %d turns, resume %q", i, rec, tc.ids[i], tc.turns[i], tc.resume[i])
				}
				sum += rec.CostUSD
			}
			if sum < tc.r.CostUSD-1e-9 { // more only where a figure clamps at 0
				t.Errorf("records cost %v, want at least the run's %v", sum, tc.r.CostUSD)
			}
		})
	}
}

// Every record of a deferred run carries its outcome and reset time (A-7).
func TestEveryRecordOfADeferredRunCarriesItsResetTime(t *testing.T) {
	until := time.Date(2026, 12, 19, 15, 0, 0, 0, time.UTC)
	body := botService().closingUntil(runUsage{id: "7-c3"}, agent.Agent{Name: "a", Model: "m"}, twoSegments(), usage.Failed, until)
	recs := usageRecordsOf(t, body)
	if len(recs) != 2 {
		t.Fatalf("%d records, want 2", len(recs))
	}
	for _, rec := range recs {
		if rec.Outcome != usage.Failed || !rec.DeferredUntil.Equal(until) {
			t.Errorf("record = %+v, want failed and deferred until %s", rec, until)
		}
	}
}

// AC-27, AC-28: a state run of two segments reports the same records in its ticket report and its CI
// handoff; the budget check counts both segments' costs once, and one run.
func TestAResumedStateRunIsCountedOnce(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{twoSegments()}}
	work := &fakeWork{resumed: true, changed: [][]string{{".github/workflows/release.yaml", "Makefile"}, {"Makefile"}}}
	mem, svc := workSetup(t, runner, work, nil)
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: BranchName(4, "issue 4"), Base: "main", Title: "build: x", Body: "first run"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	report, handoff := usageRecordsOf(t, lastComment(mem, 4)), usageRecordsOf(t, lastComment(mem, pr.Number))
	if len(report) != 2 || len(handoff) != 2 || report[0].RunID != handoff[0].RunID || report[1].RunID != report[0].RunID+"-r1" || handoff[1].RunID != report[1].RunID {
		t.Fatalf("report records %+v, handoff records %+v: want the same two", report, handoff)
	}
	if !strings.Contains(lastComment(mem, 4), " · resumed ×1 · 120 turns · ") {
		t.Errorf("the report's footer misses the resume:\n%s", lastComment(mem, 4))
	}
	comments, _ := mem.ListComments(ctx, 4)
	sp, err := svc.spendOf(ctx, 4, comments)
	if err != nil {
		t.Fatal(err)
	}
	if !near(sp.total, 10.65) || sp.count != 1 || sp.byAgent["implementer"].runs != 1 || sp.byAgent["implementer"].costed != 1 {
		t.Errorf("spend = %+v, want $10.65 in one run", sp)
	}
}

// AC-30, AC-40: a resumed reviewer run is one reviewer run for roundCost, whichever record comes
// first; a record without a suffix is one run.
func TestRoundCostCountsAResumedReviewerRunOnce(t *testing.T) {
	rec := func(id, agentName string, cost float64) string {
		return usage.Format(usage.Record{Version: usage.Version, RunID: id, Agent: agentName, Model: "m", Outcome: usage.OK, Usage: usage.Usage{CostUSD: cost}})
	}
	tests := map[string]struct {
		bodies []string
		want   agentSpend
		round  float64
	}{
		"a reviewer run without a suffix": {[]string{rec("a", "reviewer", 1), rec("c", "implementer", 2)}, agentSpend{cost: 1, runs: 1, costed: 1}, 3},
		"a resumed reviewer run": {[]string{rec("a", "reviewer", 1) + "\n" + rec("a-r1", "reviewer", 0.5), rec("c", "implementer", 2)},
			agentSpend{cost: 1.5, runs: 1, costed: 1}, 3.5},
		"its segment first, in another comment": {[]string{rec("a-r1", "reviewer", 0.5), rec("a", "reviewer", 1) + "\n" + rec("a-r1", "reviewer", 0.5), rec("c", "implementer", 2)},
			agentSpend{cost: 1.5, runs: 1, costed: 1}, 3.5},
		"a resumed run whose base cost nothing": {[]string{rec("a", "reviewer", 0) + "\n" + rec("a-r1", "reviewer", 0.5), rec("c", "implementer", 2)},
			agentSpend{cost: 0.5, runs: 1, costed: 1}, 2.5},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, svc := v7Setup(t, &scriptRunner{}, "status/in-review", &fakeWork{})
			sp := svc.newSpend()
			for i, b := range tc.bodies {
				sp.add(5, int64(i+1), svc.Bot, b)
			}
			if got := sp.byAgent["reviewer"]; !near(got.cost, tc.want.cost) || got.runs != tc.want.runs || got.costed != tc.want.costed {
				t.Errorf("reviewer = %+v, want %+v", got, tc.want)
			}
			if got, ok := svc.roundCost(sp); !ok || !near(got, tc.round) {
				t.Errorf("roundCost = %v, %t; want %v", got, ok, tc.round)
			}
		})
	}
}

// statsBudgets gives every ticket no limit.
type statsBudgets struct{}

func (statsBudgets) TicketBudget(context.Context, forge.Issue, []forge.Comment) (float64, error) {
	return 0, nil
}

// AC-49: a resumed reviewer run's review and summary hold the same records, and the budget check
// (ticket comments first) and `harness stats` (creation order) count the same cost and one run.
func TestAResumedReviewIsCountedAlikeByTheBudgetAndTheStats(t *testing.T) {
	ctx := context.Background()
	review := agent.Result{Text: "The `lint` target ignores BASE.\n\nVERDICT: changes", Turns: 30, CostUSD: 0.75,
		Segments: []agent.Result{{Turns: 10, CostUSD: 0.25, Resume: agent.ResumeCheckRetry}}}
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: add a Makefile (#4)\n\nAdds the targets.", CostUSD: 1}, review}}
	mem, svc, _ := reviewSetup(t, runner)
	for _, who := range []string{"implementer", "reviewer"} {
		if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
			t.Fatalf("%s: %t %v", who, ran, err)
		}
	}
	reviews, _ := mem.ListReviews(ctx, mem.Pulls[0].Number)
	if len(reviews) != 1 {
		t.Fatalf("reviews = %+v", reviews)
	}
	inReview, inSummary := usageRecordsOf(t, reviews[0].Body), usageRecordsOf(t, lastReport(mem, 4))
	if len(inReview) != 2 || len(inSummary) != 2 {
		t.Fatalf("review records %+v, summary records %+v: want two each", inReview, inSummary)
	}
	for i := range inReview {
		a, b := inReview[i], inSummary[i]
		if a.RunID != b.RunID || a.CostUSD != b.CostUSD || a.Resume != b.Resume {
			t.Errorf("record %d: review %+v, summary %+v", i, a, b)
		}
	}
	if inReview[1].Resume != "check_retry" || !near(inReview[0].CostUSD+inReview[1].CostUSD, 0.75) {
		t.Errorf("review records %+v", inReview)
	}

	comments, _ := mem.ListComments(ctx, 4)
	sp, err := svc.spendOf(ctx, 4, comments)
	if err != nil {
		t.Fatal(err)
	}
	tickets, err := stats.Collect(ctx, mem, svc.Bot, statsBudgets{}, time.Now().Add(-time.Hour), svc.Log)
	if err != nil {
		t.Fatal(err)
	}
	r := stats.Aggregate(tickets, time.Now().Add(-24*time.Hour), time.Now().Add(24*time.Hour))
	var row stats.TicketRow
	for _, tr := range r.Tickets {
		if tr.Number == 4 {
			row = tr
		}
	}
	if !near(sp.total, 1.75) || !near(row.SpendUSD, sp.total) || sp.count != 2 || row.Runs != sp.count || sp.byAgent["reviewer"].runs != 1 {
		t.Errorf("budget check $%v in %d runs, stats $%v in %d runs: want $1.75 in 2 runs each", sp.total, sp.count, row.SpendUSD, row.Runs)
	}
}

func TestParseRunsMarksSegments(t *testing.T) {
	body := botService().closing(runUsage{id: "7-c3"}, agent.Agent{Name: "refiner", Model: "m"}, twoSegments(), usage.OK)
	runs := ParseRuns(body)
	if len(runs) != 2 || runs[0].Segment || !runs[1].Segment || !near(runs[0].CostUSD+runs[1].CostUSD, 10.65) {
		t.Errorf("ParseRuns = %+v, want the run, then its segment", runs)
	}
	if info, ok := ParseRun(body); !ok || info.Segment || !near(info.CostUSD, 8.55) {
		t.Errorf("ParseRun = %+v, %t: want the run's own record", info, ok)
	}
}
