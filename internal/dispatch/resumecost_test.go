package dispatch

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// cliCall is one call of the claude CLI as its result event reports it: the turns and own of the call,
// and session, what its session has used so far.
type cliCall struct {
	id, subtype  string
	turns        int
	own, session usage.Usage
}

// tokens is a usage of in uncached, out output and read cache-read tokens that cost cost.
func tokens(in, out, read int, cost float64) usage.Usage {
	return usage.Usage{InputTokens: in, OutputTokens: out, CacheReadTokens: read, CostUSD: cost}
}

func (c cliCall) event() string {
	return fmt.Sprintf(`{"type":"result","subtype":%q,"is_error":%t,"result":"COMMIT: feat: add b (#4)\n\nAdds b.","session_id":%q,"num_turns":%d,"total_cost_usd":%g,`+
		`"usage":{"input_tokens":%d,"output_tokens":%d,"cache_read_input_tokens":%d},`+
		`"modelUsage":{"claude-sonnet-5-5":{"inputTokens":%d,"outputTokens":%d,"cacheReadInputTokens":%d,"costUSD":%g}}}`,
		c.subtype, c.subtype != "success", c.id, c.turns, c.session.CostUSD,
		c.own.InputTokens, c.own.OutputTokens, c.own.CacheReadTokens,
		c.session.InputTokens, c.session.OutputTokens, c.session.CacheReadTokens, c.session.CostUSD)
}

// cliSetup is workSetup with a real ClaudeCLI over a fake claude that prints the event of each call in
// turn, the ticket's budget, and a change to deliver. made returns the number of calls made.
func cliSetup(t *testing.T, budget float64, checks CheckRunner, calls []cliCall) (mem *forge.Memory, svc *Service, made func() int) {
	t.Helper()
	dir := t.TempDir()
	for i, c := range calls {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("event.%d", i+1)), []byte(c.event()+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bin := fakeClaude(t, fmt.Sprintf("cd '%s'\necho call >> calls\ncat \"event.$(grep -c call calls)\"\n", dir))
	cli := &agent.ClaudeCLI{Bin: bin, HookExe: "/usr/bin/harness"}
	mem, svc = workSetup(t, cli, &fakeWork{changed: [][]string{{"b.go"}}}, checks)
	svc.Dir = t.TempDir()
	svc.States.Project.TicketBudgetUSD = &budget
	return mem, svc, func() int {
		b, err := os.ReadFile(filepath.Join(dir, "calls"))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(b), "call")
	}
}

// priorSpend is the comment of an earlier run that cost usd.
func priorSpend(id string, usd float64) string {
	return usage.Format(usage.Record{Version: usage.Version, RunID: id, Agent: "refiner", Model: "m", Outcome: usage.OK, Usage: usage.Usage{CostUSD: usd}})
}

// The records of a run whose session is resumed hold what each call added, whatever the resume kind
// (#717, FR-1 to FR-6).
func TestTheRecordsOfAResumedRunHoldWhatEachCallAdded(t *testing.T) {
	const fails, limit, ok = "error_during_execution", "error_max_turns", "success"
	type rec struct {
		resume string
		turns  int
		used   usage.Usage
	}
	first := cliCall{sess1, ok, 5, tokens(100, 10, 1000, 0), tokens(100, 10, 1000, 1)}
	fresh := cliCall{sess2, ok, 3, tokens(50, 5, 500, 0), tokens(50, 5, 500, 0.40)}
	tests := []struct {
		name   string
		budget float64
		checks CheckRunner
		calls  []cliCall
		want   []rec
		report []string
	}{
		{
			name: "AC-1, AC-2, AC-3: a check retry", budget: 100, checks: checksFailing(1),
			calls: []cliCall{
				{sess1, ok, 177, tokens(3789, 136989, 6258926, 0), tokens(3789, 136989, 6258926, 8.23)},
				{sess1, ok, 2, tokens(4, 5412, 427157, 0), tokens(3793, 142401, 6686083, 8.49)},
			},
			want:   []rec{{"", 177, tokens(3789, 136989, 6258926, 8.23)}, {"check_retry", 2, tokens(4, 5412, 427157, 0.26)}},
			report: []string{" · resumed ×1 · 179 turns · ", " · 3793 in / 142401 out tokens · ~$8.49 · "},
		},
		{
			name: "AC-5: a check retry at its turn limit resumes under the budget", budget: 10, checks: checksFailing(1),
			calls: []cliCall{
				{sess1, ok, 5, tokens(100, 10, 1000, 0), tokens(100, 10, 1000, 6)},
				{sess1, limit, 5, tokens(10, 2, 1100, 0), tokens(110, 12, 2100, 6.50)},
				{sess1, ok, 2, tokens(5, 1, 1200, 0), tokens(115, 13, 3300, 6.75)},
			},
			want:   []rec{{"", 5, tokens(100, 10, 1000, 6)}, {"check_retry", 5, tokens(10, 2, 1100, 0.50)}, {"turn_limit", 2, tokens(5, 1, 1200, 0.25)}},
			report: []string{"~$6.75"},
		},
		{
			name: "AC-6: the turn limit twice", budget: 100,
			calls: []cliCall{
				{sess1, limit, 5, tokens(100, 10, 1000, 0), tokens(100, 10, 1000, 8.55)},
				{sess1, limit, 3, tokens(10, 2, 1100, 0), tokens(110, 12, 2100, 10.65)},
			},
			want:   []rec{{"", 5, tokens(100, 10, 1000, 8.55)}, {"turn_limit", 3, tokens(10, 2, 1100, 2.10)}},
			report: []string{"again after one resume (segment 1: 5 turns, $8.55; segment 2: 3 turns, $2.10)"},
		},
		{
			name: "AC-7: three calls of one session", budget: 100, checks: checksFailing(1),
			calls: []cliCall{
				{sess1, limit, 5, tokens(100, 10, 1000, 0), tokens(100, 10, 1000, 1)},
				{sess1, ok, 3, tokens(10, 2, 1100, 0), tokens(110, 12, 2100, 1.30)},
				{sess1, ok, 2, tokens(5, 1, 1200, 0), tokens(115, 13, 3300, 1.45)},
			},
			want:   []rec{{"", 5, tokens(100, 10, 1000, 1)}, {"turn_limit", 3, tokens(10, 2, 1100, 0.30)}, {"check_retry", 2, tokens(5, 1, 1200, 0.15)}},
			report: []string{"~$1.45"},
		},
		{
			name: "AC-8: a failed resume that reports the session's cost", budget: 100, checks: checksFailing(1),
			calls:  []cliCall{first, {sess1, fails, 0, usage.Usage{}, tokens(100, 10, 1000, 1)}, fresh},
			want:   []rec{{"", 8, tokens(150, 15, 1500, 1.40)}},
			report: []string{"~$1.40"},
		},
		{
			name: "AC-8: a failed resume that reports no cost", budget: 100, checks: checksFailing(1),
			calls:  []cliCall{first, {sess1, fails, 0, usage.Usage{}, usage.Usage{}}, fresh},
			want:   []rec{{"", 8, tokens(150, 15, 1500, 1.40)}},
			report: []string{"~$1.40"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc, made := cliSetup(t, tt.budget, tt.checks, tt.calls)
			if ran, err := svc.RunState(context.Background(), 4); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			report := lastComment(mem, 4)
			if n := made(); n != len(tt.calls) {
				t.Fatalf("%d calls, want %d:\n%s", n, len(tt.calls), report)
			}
			for _, want := range tt.report {
				if !strings.Contains(report, want) {
					t.Errorf("report misses %q:\n%s", want, report)
				}
			}
			recs := usageRecordsOf(t, report)
			if len(recs) != len(tt.want) {
				t.Fatalf("%d records, want %d:\n%s", len(recs), len(tt.want), report)
			}
			for i, w := range tt.want {
				r := recs[i]
				cost := near(r.CostUSD, w.used.CostUSD)
				r.CostUSD, w.used.CostUSD = 0, 0
				if r.Version != 1 || r.Resume != w.resume || r.Turns != w.turns || !cost || r.Usage != w.used {
					t.Errorf("record %d = %+v, want %+v", i, recs[i], tt.want[i])
				}
				if i > 0 && r.RunID != fmt.Sprintf("%s-r%d", recs[0].RunID, i) {
					t.Errorf("record %d has the run id %q", i, r.RunID)
				}
			}
		})
	}
}

// AC-4: the spend of a ticket counts a resumed run once, so the next run is not refused.
func TestAResumedRunLeavesRoomInTheTicketsBudget(t *testing.T) {
	ctx := context.Background()
	mem, svc, made := cliSetup(t, 15, checksFailing(1), []cliCall{
		{sess1, "success", 177, tokens(3789, 136989, 6258926, 0), tokens(3789, 136989, 6258926, 8.23)},
		{sess1, "success", 2, tokens(4, 5412, 427157, 0), tokens(3793, 142401, 6686083, 8.49)},
		{sess2, "success", 1, tokens(1, 1, 1, 0), tokens(1, 1, 1, 0.10)},
	})
	mem.AddComment(4, "ai-bot", priorSpend("1-c1", 5.71))
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	comments, err := mem.ListComments(ctx, 4)
	if err != nil {
		t.Fatal(err)
	}
	if spent, err := svc.ticketSpend(ctx, 4, comments); err != nil || !near(spent, 14.20) {
		t.Fatalf("spend = $%v, %v; want $14.20", spent, err)
	}
	// The ticket goes back to the implementer.
	if err := mem.AddIssueLabels(ctx, 4, []string{"status/in-progress"}); err != nil {
		t.Fatal(err)
	}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran || made() != 3 {
		t.Errorf("next run: RunState = %t, %v after %d calls; want it to run:\n%s", ran, err, made(), lastComment(mem, 4))
	}
}

// AC-11, FR-7: the records written before the correction count as they read, and stay as they are.
func TestOlderRecordsOfAResumedRunCountAsTheyRead(t *testing.T) {
	ctx := context.Background()
	mem, svc := workSetup(t, &stepRunner{}, &fakeWork{}, nil)
	mem.AddComment(4, "ai-bot", "Done.\n\n"+priorSpend("1-c1", 8.23)+"\n"+priorSpend("1-c1-r1", 8.49))
	before := slices.Clone(mem.Comments[4])
	comments, err := mem.ListComments(ctx, 4)
	if err != nil {
		t.Fatal(err)
	}
	if spent, err := svc.ticketSpend(ctx, 4, comments); err != nil || !near(spent, 16.72) {
		t.Errorf("spend = $%v, %v; want $16.72", spent, err)
	}
	if !slices.Equal(mem.Comments[4], before) {
		t.Errorf("the comments changed: %q", mem.Comments[4])
	}
}
