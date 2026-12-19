package stats

import (
	"context"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// segment is the record of the n-th resumed segment of run r, costing cost.
func segment(r usage.Record, n string, resume string, cost float64) usage.Record {
	s := r
	s.RunID, s.Resume = r.RunID+"-r"+n, resume
	s.Usage = usage.Usage{InputTokens: 1, CostUSD: cost}
	s.Models = []usage.Model{{Model: "opus", Usage: s.Usage}}
	return s
}

// A resumed run counts once, and each of its segments' costs once, wherever its records are reported
// and in whichever order (AC-29, AC-49, EC-8).
func TestAResumedRunCountsOnce(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	base := rec("9-c1", 4, now, 1)
	base.InputTokens = 2
	base.Models = []usage.Model{{Model: "opus", Usage: base.Usage}}
	seg := segment(base, "1", "turn_limit", 2)
	records := usage.Format(base) + "\n" + usage.Format(seg)
	review := rec("9-c2", 4, now, 0.5)
	review.Agent = "reviewer"
	reviewSeg := segment(review, "1", "check_retry", 0.25)
	reviewRecords := usage.Format(review) + "\n" + usage.Format(reviewSeg)

	tests := map[string]struct {
		setup func(t *testing.T, mem *forge.Memory)
		runs  int
		spend float64
	}{
		"a run without a suffix": {
			setup: func(t *testing.T, mem *forge.Memory) { mem.AddComment(4, "ai-bot", report(base)) },
			runs:  1, spend: 1,
		},
		"a ticket report and its CI handoff": {
			setup: func(t *testing.T, mem *forge.Memory) {
				mem.AddComment(4, "ai-bot", "✅ done\n\n"+records)
				pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "x", Head: "ai/4-x", Base: "main"})
				if err != nil {
					t.Fatal(err)
				}
				mem.AddComment(pr.Number, "ai-bot", "CI changes\n"+records)
			},
			runs: 1, spend: 3,
		},
		"the segment's record met first": {
			setup: func(t *testing.T, mem *forge.Memory) {
				mem.AddComment(4, "ai-bot", "✅ done\n\n"+usage.Format(seg))
				mem.AddComment(4, "ai-bot", "✅ done\n\n"+records)
			},
			runs: 1, spend: 3,
		},
		"a review and its summary": {
			setup: func(t *testing.T, mem *forge.Memory) {
				pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "x", Head: "ai/4-x", Base: "main"})
				if err != nil {
					t.Fatal(err)
				}
				mem.AddReview(pr.Number, "ai-bot", forge.ReviewComment, "VERDICT: changes\n\n"+reviewRecords)
				mem.AddComment(4, "ai-bot", "🔎 reviewed\n\n"+reviewRecords)
			},
			runs: 1, spend: 0.75,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			mem.AddIssue(4, true)
			tc.setup(t, mem)
			tickets, err := Collect(ctx, mem, "ai-bot", budgets{}, now.Add(-time.Hour), discard)
			if err != nil {
				t.Fatal(err)
			}
			r := Aggregate(tickets, now.Add(-time.Hour), now.Add(time.Hour))
			if len(r.Tickets) != 1 || r.Tickets[0].Runs != tc.runs || !near(r.Tickets[0].SpendUSD, tc.spend) {
				t.Fatalf("rows %+v, want #4 with %d run costing %v", r.Tickets, tc.runs, tc.spend)
			}
			for name, totals := range map[string][]Total{"agent": r.ByAgent, "model": r.ByModel, "workflow": r.ByWorkflow, "week": r.ByWeek} {
				runs, cost := 0, 0.0
				for _, tt := range totals {
					runs, cost = runs+tt.Runs, cost+tt.CostUSD
				}
				if runs != tc.runs || !near(cost, tc.spend) {
					t.Errorf("by %s: %d runs costing %v; want %d, %v: %+v", name, runs, cost, tc.runs, tc.spend, totals)
				}
			}
		})
	}
}

// A record that continues a run adds its usage but neither a run nor a failure.
func TestAggregateCountsAContinuingRecordsUsageOnly(t *testing.T) {
	now := time.Now().UTC()
	run := func(cost float64, continues bool) Run {
		return Run{Agent: "implementer", Workflow: NotRecorded, At: now, Failed: true, Deferred: false, Continues: continues,
			Usage: usage.Usage{CostUSD: cost}, Models: []usage.Model{{Model: "opus", Usage: usage.Usage{CostUSD: cost}}}}
	}
	r := Aggregate([]Ticket{{Number: 4, Open: true, Budget: 5, Runs: []Run{run(1, false), run(2, true)}}}, now.Add(-time.Hour), now.Add(time.Hour))
	if got := r.Tickets[0]; got.Runs != 1 || got.Failed != 1 || !near(got.SpendUSD, 3) {
		t.Errorf("row %+v, want 1 failed run costing 3", got)
	}
	if got := r.ByModel[0]; got.Runs != 1 || got.Failed != 1 || !near(got.CostUSD, 3) {
		t.Errorf("by model %+v, want 1 failed run costing 3", got)
	}
}
