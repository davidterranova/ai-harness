package digest

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// failingIssues is a repository whose issues cannot be listed.
type failingIssues struct{ *forge.Memory }

func (failingIssues) ListIssues(context.Context, forge.ListFilter) ([]forge.Issue, error) {
	return nil, errors.New("404 not found")
}

// budgets gives each ticket its budget, $5 when not set.
type budgets map[int64]float64

func (b budgets) TicketBudget(_ context.Context, is forge.Issue, _ []forge.Comment) (float64, error) {
	if usd, ok := b[is.Number]; ok {
		return usd, nil
	}
	return 5, nil
}

func foot(agent, cost string) string {
	return "<sub>" + agent + " · claude-sonnet-5-5 · 9 turns · 2m · 1 in / 2 out tokens · ~$" + cost + " · v0.7.0 · [run](https://git/run/1)</sub>"
}

// period is a period around now: the in-memory forge stamps comments with the real clock.
func period() (time.Time, time.Time) { return time.Now().Add(-time.Hour), time.Now().Add(time.Hour) }

// collect is Collect over a cache of its own, without known causes, with the period before as long as
// the period.
func collect(ctx context.Context, name string, src dispatch.Forge, bot string, budgets stats.Budgets, signals stats.Signals, from, to time.Time, log *slog.Logger) Repo {
	return Collect(ctx, name, NewCache(src), bot, budgets, signals, KnownCauses{}, from.Add(-to.Sub(from)), from, to, log)
}

// renderAll is Render without a previous digest.
func renderAll(repos []Repo, from, to time.Time, serverURL string) string {
	return Render(repos, nil, from, to, serverURL)
}

func TestCollectAndRender(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(2, true, "status/in-review", "workflow/feature@3")
	mem.AddIssue(6, true, "status/in-progress", "ai/failed")
	mem.AddIssue(7, true, "status/in-progress")
	mem.SetTitle(2, "Lint")
	mem.SetTitle(6, "Backup")
	mem.AddComment(2, "ai-bot", "✅ opened #8\n\n"+foot("implementer", "0.12"))
	mem.AddComment(6, "ai-bot", "**ai-harness**: the `reviewer` agent stopped: 422\n\n"+foot("reviewer", "0.10"))
	mem.AddComment(7, "ai-bot", "⏳ The `implementer` agent is working")
	mem.AddComment(7, "dev", foot("implementer", "9.00"))
	from, to := period()
	cqrs := collect(ctx, "homelab/cqrs", mem, "ai-bot", budgets{6: 0}, nil, from, to, discard)
	broken := collect(ctx, "homelab/gone", failingIssues{mem}, "ai-bot", budgets{}, nil, from, to, discard)
	if cqrs.Err != nil || cqrs.Runs["implementer"].Runs != 1 || cqrs.Runs["reviewer"].Failed != 1 || cqrs.ByStatus["in-progress"] != 2 {
		t.Fatalf("collected %+v", cqrs)
	}
	out := renderAll([]Repo{cqrs, broken}, from, to, "https://git/")
	for _, want := range []string{
		"| homelab/cqrs | 2 in-progress · 1 in-review | 2 | 1 | 0 | 0 | ~$0.22 |",
		"| homelab/gone | could not be read: 404 not found | | | | | |\n",
		"| **All** | | **2** | **1** | **0** | **0** | **~$0.22** |",
		"- [homelab/cqrs#6](https://git/homelab/cqrs/issues/6) Backup: `ai/failed`",
		"| implementer | 1 | 0 | 0 | 0 | ~$0.12 |",
		"| reviewer | 1 | 1 | 0 | 0 | ~$0.10 |",
		// Spend against budget, for each ticket with a run (AC-9).
		"## Spend against budget",
		"| [homelab/cqrs #2](https://git/homelab/cqrs/issues/2) Lint | open | ~$0.12 | $5.00 (today's) | 2% |",
		"| [homelab/cqrs #6](https://git/homelab/cqrs/issues/6) Backup | open | ~$0.10 | no limit (today's) | no limit |",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("digest misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "homelab/cqrs #7") {
		t.Errorf("a ticket without a run has no spend row:\n%s", out)
	}
	if end := time.Date(2026, 12, 9, 7, 0, 0, 0, time.UTC); Title(end) != "Harness digest: week of 2026-12-02" {
		t.Errorf("Title = %q", Title(end))
	}
}

// TestDeferredRunsCountApartFromFailedOnes: a deferred run and a failed run on a ticket are 1
// deferred and 1 failed, and the deferred run's cost counts in the spend (#344 AC-36, AC-29).
func TestDeferredRunsCountApartFromFailedOnes(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true, "status/in-progress")
	mem.SetTitle(4, "Lint")
	rec := func(id string, cost float64, deferredUntil time.Time) string {
		return usage.Format(usage.Record{Version: usage.Version, RunID: id, Agent: "implementer", Model: "m", Outcome: usage.Failed,
			End: time.Now(), Ticket: 4, Usage: usage.Usage{CostUSD: cost}, DeferredUntil: deferredUntil})
	}
	mem.AddComment(4, "ai-bot", "⏳ waits for the usage limit\n\n"+foot("implementer", "5.81")+"\n"+rec("1-c1", 5.81, time.Now().Add(3*time.Hour)))
	mem.AddComment(4, "ai-bot", "the `implementer` agent stopped: 422\n\n"+foot("implementer", "0.40")+"\n"+rec("2-c2", 0.4, time.Time{}))
	from, to := period()
	r := collect(ctx, "homelab/cqrs", mem, "ai-bot", budgets{}, nil, from, to, discard)
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if got := r.Runs["implementer"]; got.Runs != 2 || got.Failed != 1 || got.Deferred != 1 || math.Abs(got.CostUSD-6.21) > 1e-9 {
		t.Errorf("implementer runs = %+v, want 2 runs, 1 failed, 1 deferred, $6.21", got)
	}
	out := renderAll([]Repo{r}, from, to, "https://git")
	for _, want := range []string{
		"| Repository | Open tickets | Runs | Failed | Refused | Deferred | Cost |",
		"| homelab/cqrs | 1 in-progress | 2 | 1 | 0 | 1 | ~$6.21 |",
		"| **All** | | **2** | **1** | **0** | **1** | **~$6.21** |",
		"| Agent | Runs | Failed | Refused | Deferred | Cost |",
		"| implementer | 2 | 1 | 0 | 1 | ~$6.21 |",
		"| [homelab/cqrs #4](https://git/homelab/cqrs/issues/4) Lint | open | ~$6.21 | $5.00 (today's) | 124% |",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("digest misses %q:\n%s", want, out)
		}
	}
}

// refusal is the reply of a run refused at the ticket's budget, as the engine writes it.
func refusal(agent string, entry int) string {
	return "💸 **Ticket budget reached**: agents have spent about $21.30 on this ticket and its pull requests, and its budget is $20.00, so the `" +
		agent + "` agent did not start.\n\n<!-- ai-harness:run agent=" + agent + " entry=" + strconv.Itoa(entry) + " round=1 -->"
}

// TestARefusalCountsApartFromRuns: an implementer refusal and an implementer run that failed at the
// turn limit show as 1 run, 1 failed and 1 refused, in the repository's row and the implementer's;
// an agent with only refusals has a row; the refiner's refusal is not one of its runs (FR-14, AC-21,
// TD-6).
func TestARefusalCountsApartFromRuns(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true, "status/in-progress")
	mem.AddIssue(5, true, "status/refinement")
	failed := usage.Format(usage.Record{Version: usage.Version, RunID: "1-c1", Agent: "implementer", Model: "m", Outcome: usage.Failed,
		Cause: usage.CauseTurnLimit, End: time.Now(), Ticket: 4, Usage: usage.Usage{CostUSD: 2}})
	mem.AddComment(4, "ai-bot", refusal("implementer", 1))
	mem.AddComment(4, "ai-bot", "the `implementer` agent stopped at its turn limit\n\n"+foot("implementer", "2.00")+"\n"+failed)
	mem.AddComment(5, "ai-bot", refusal(RefinerAgent, 2))
	from, to := period()
	r := collect(ctx, "homelab/cqrs", mem, "ai-bot", budgets{}, nil, from, to, discard)
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if got := r.Runs["implementer"]; got.Runs != 1 || got.Failed != 1 || got.Refused != 1 {
		t.Errorf("implementer = %+v, want 1 run, 1 failed, 1 refused", got)
	}
	if got := r.Runs[RefinerAgent]; got.Runs != 0 || got.Refused != 1 {
		t.Errorf("refiner = %+v, want 0 runs, 1 refused", got)
	}
	if r.Refining.Runs != 0 {
		t.Errorf("refinement runs = %d, want 0: a refusal is no run", r.Refining.Runs)
	}
	if o := r.Outcomes; o.FailedRuns != 1 || o.BudgetRefused != 2 || o.FailedByCause["budget"] != 0 {
		t.Errorf("outcomes %+v, want 1 failed, 2 refused, no budget cause", o)
	}
	out := renderAll([]Repo{r}, from, to, "https://git")
	for _, want := range []string{
		"| homelab/cqrs | 1 in-progress · 1 refinement | 1 | 1 | 2 | 0 | ~$2.00 |",
		"| implementer | 1 | 1 | 1 | 0 | ~$2.00 |",
		"| " + RefinerAgent + " | 0 | 0 | 1 | 0 | ~$0.00 |",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("digest misses %q:\n%s", want, out)
		}
	}
}

// TestAWeekWithOnlyRefusalsIsQuiet: refusals are not failures the retro reads, so a week whose only
// unsuccessful runs are refusals is quiet (FR-15, AC-23, EC-12).
func TestAWeekWithOnlyRefusalsIsQuiet(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true, "status/in-progress")
	mem.AddComment(4, "ai-bot", "✅ opened #8\n\n"+foot("implementer", "0.12"))
	mem.AddComment(4, "ai-bot", refusal("implementer", 1))
	mem.AddComment(4, "ai-bot", refusal("reviewer", 2))
	from, to := period()
	r := collect(ctx, "homelab/cqrs", mem, "ai-bot", budgets{}, nil, from, to, discard)
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if len(r.Failures) != 0 {
		t.Errorf("failures %+v, want none", r.Failures)
	}
	if !RetroInput(r, "digest", nil, "", "", "https://git").Quiet() {
		t.Error("a week with only refusals is not quiet")
	}
	if total := sum(r.Runs); total.Failed != 0 || total.Refused != 2 {
		t.Errorf("sum %+v, want 0 failed, 2 refused", total)
	}
}

func TestRenderWithoutRuns(t *testing.T) {
	from, to := period()
	out := renderAll([]Repo{{Name: "homelab/cqrs", ByStatus: map[string]int{}, Runs: map[string]AgentRuns{}}}, from, to, "https://git")
	for _, want := range []string{"## Waiting for a human", "## Runs by agent\n\nNo agent ran.", "## Spend against budget\n\nNo ticket had a run."} {
		if !strings.Contains(out, want) {
			t.Errorf("digest misses %q:\n%s", want, out)
		}
	}
}

// TestRenderOutcomes: the Outcomes table has a row per measure, and a column per repository and in
// total (FR-3, AC-4; #756 FR-12).
func TestRenderOutcomes(t *testing.T) {
	from, to := period()
	repo := func(name string, o stats.Outcome) Repo {
		return Repo{Name: name, ByStatus: map[string]int{}, Runs: map[string]AgentRuns{}, Outcomes: o}
	}
	out := renderAll([]Repo{
		repo("homelab/cqrs", stats.Outcome{QuestionRounds: 2, Questions: 5, OKRounds: 1, ReviewRounds: 3, ReviewedTickets: 2, BudgetAddedUSD: 5,
			FailedRuns: 3, FailedByCause: map[string]int{"turn_limit": 2, stats.NotRecorded: 1}}),
		repo("homelab/board", stats.Outcome{QuestionRounds: 1, Questions: 1, BudgetRefused: 1, ReviewRounds: 1, ReviewedTickets: 1,
			FailedRuns: 1, FailedByCause: map[string]int{"checks": 1}}),
		repo("homelab/quiet", stats.Outcome{}),
	}, from, to, "https://git")
	for _, want := range []string{
		"## Outcomes",
		"| Measure | homelab/cqrs | homelab/board | homelab/quiet | All |\n|---|---|---|---|---|\n| Question rounds | 2 | 1 | 0 | 3 |\n| Questions | 5 | 1 | 0 | 6 |\n| `ok` rounds | 1 | 0 | 0 | 1 |\n",
		"| Added | ~$5.00 | ~$0.00 | ~$0.00 | ~$5.00 |\n| Refused at budget | 0 | 1 | 0 | 1 |\n| Review rounds | 3 | 1 | 0 | 4 |\n",
		"| Reviewed tickets | 2 | 1 | 0 | 3 |\n",
		"| Failed runs | 3 | 1 | 0 | 4 |\n| Failed by cause | 2 turn_limit · 1 (not recorded) | 1 checks | – | 2 turn_limit · 1 checks · 1 (not recorded) |\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("digest misses %q:\n%s", want, out)
		}
	}
}

// approvals is a stats.Signals that reports one approval for each ticket it reads, at the time of the
// ticket's newest comment, and names an outcome in a comment that says "record".
type approvals struct{}

func (approvals) HasEvent(body string) bool { return strings.Contains(body, "record") }

func (approvals) Events(_ context.Context, _ forge.Issue, items stats.Items) ([]stats.Event, error) {
	comments := items.Comments
	if len(comments) == 0 {
		return nil, nil
	}
	return []stats.Event{{Kind: stats.EventReviewApprove, Agent: "reviewer", At: comments[len(comments)-1].CreatedAt}}, nil
}

func (approvals) Findings(int64, forge.Review) ([]stats.Event, error) { return nil, nil }

func (approvals) Reviewer() string { return "reviewer" }

// TestCollectReadsTheOutcomesOfSignals: Collect and CollectStats pass their signals to the
// collection, for a ticket with a run and for one a bot comment names with an outcome, and the digest
// renders the counts in its Outcomes table (FR-3, AC-4, O-4).
func TestCollectReadsTheOutcomesOfSignals(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(2, true, "status/in-review")
	mem.AddComment(2, "ai-bot", "✅ opened #8\n\n"+foot("implementer", "0.12"))
	mem.AddIssue(3, true, "status/in-review")
	mem.AddComment(3, "ai-bot", "record")
	from, to := period()
	tests := []struct {
		name    string
		signals stats.Signals
		want    int
	}{
		{"with signals", approvals{}, 2},
		{"without signals", nil, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := collect(ctx, "homelab/cqrs", mem, "ai-bot", budgets{}, tt.signals, from, to, discard)
			if r.Err != nil {
				t.Fatal(r.Err)
			}
			if r.Outcomes.Approvals != tt.want {
				t.Errorf("digest approvals = %d, want %d", r.Outcomes.Approvals, tt.want)
			}
			row := "| Approvals | " + strconv.Itoa(tt.want) + " |\n"
			if out := renderAll([]Repo{r}, from, to, "https://git"); !strings.Contains(out, "## Outcomes") || !strings.Contains(out, row) {
				t.Errorf("digest misses %q:\n%s", row, out)
			}

			tickets, _, err := CollectStats(ctx, mem, "ai-bot", budgets{}, tt.signals, from, discard)
			if err != nil {
				t.Fatal(err)
			}
			events := 0
			for _, tk := range tickets {
				events += len(tk.Events)
			}
			if events != tt.want {
				t.Errorf("CollectStats tickets %+v carry %d events, want %d", tickets, events, tt.want)
			}
		})
	}
}

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

// challengedReport is a refinement report of a challenged round, as the round writes it (#268): the
// refiner's footer and record, the challenger's when it ran, then the challenge marker.
func challengedReport(run, marker string, challenger bool, challengerOutcome usage.Outcome) string {
	rec := func(id, agent string, cost float64, out usage.Outcome) string {
		return usage.Format(usage.Record{Version: usage.Version, RunID: id, Agent: agent, Model: "m", Outcome: out,
			Usage: usage.Usage{CostUSD: cost}, Models: []usage.Model{{Model: "m", Usage: usage.Usage{CostUSD: cost}}}})
	}
	body := "📝 **The `refiner` agent refined this ticket.**\n\n**For you to decide**:\n\n- F-2 cut: quoted text with agent stopped: in it\n\n" +
		foot("refiner", "1.50") + "\n" + rec(run, "refiner", 1.5, usage.OK)
	if challenger {
		body += "\n" + foot("challenger", "0.70") + "\n" + rec(run+"-challenger", "challenger", 0.7, challengerOutcome)
	}
	return body + "\n" + marker + "\n<!-- ai-harness:run agent=refiner -->"
}

// resumedChallengedReport is a challenged refinement report whose refiner run and challenger run were
// each resumed after the turn limit: each has its record and one segment's.
func resumedChallengedReport() string {
	rec := func(id, agent, resume string, cost float64) string {
		return usage.Format(usage.Record{Version: usage.Version, RunID: id, Agent: agent, Model: "m", Outcome: usage.OK,
			Usage: usage.Usage{CostUSD: cost}, Resume: resume})
	}
	return "📝 **The `refiner` agent refined this ticket.**\n\n" +
		"<sub>refiner · m · resumed ×1 · 1 turns · 1s · 1 in / 1 out tokens · ~$2.00 · v1.0.0 · [run](https://git/run/1)</sub>\n" +
		rec("9-c1", "refiner", "", 1.5) + "\n" + rec("9-c1-r1", "refiner", "turn_limit", 0.5) + "\n" +
		foot("challenger", "0.70") + "\n" + rec("9-c1-challenger", "challenger", "", 0.5) + "\n" + rec("9-c1-challenger-r1", "challenger", "turn_limit", 0.2) +
		"\n<!-- ai-harness:challenge outcome=done amend=0 cut=0 escalate=0 applied=0 declined=0 -->\n<!-- ai-harness:run agent=refiner -->"
}

// TestChallengedRefinementsAreCounted: a challenged report counts one refiner run and one challenger
// run with their own costs; a failed challenge fails the challenger's run only; the markers give the
// findings and the `/ai fix` after a challenged refinement, in the digest and in `harness stats`
// (#268 AC-39 to AC-43).
func TestChallengedRefinementsAreCounted(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true, "status/refinement")
	mem.AddIssue(5, true, "status/refinement")
	mem.AddComment(4, "ai-bot", challengedReport("9-c1", "<!-- ai-harness:challenge outcome=done amend=2 cut=1 escalate=0 applied=1 declined=1 -->", true, usage.OK))
	mem.AddComment(4, "ai-bot", "> @dev: /ai fix more\n\n🔁 The refiner refines this ticket again with your instructions.\n\n<!-- ai-harness:retry -->\n<!-- ai-harness:fix challenged=yes -->")
	mem.AddComment(5, "ai-bot", challengedReport("10-c2", "<!-- ai-harness:challenge outcome=failed amend=0 cut=0 escalate=0 applied=0 declined=0 -->", true, usage.Failed))
	// A skipped challenge is not a run, and an acknowledgement after an unchallenged one is not counted.
	mem.AddComment(5, "ai-bot", challengedReport("11-c3", "<!-- ai-harness:challenge outcome=skipped amend=0 cut=0 escalate=0 applied=0 declined=0 -->", false, ""))
	mem.AddComment(5, "ai-bot", "🔁 The refiner refines this ticket again with your instructions.\n\n<!-- ai-harness:retry -->\n<!-- ai-harness:fix challenged=no -->")
	// A person's comment that quotes a marker counts for nothing.
	mem.AddComment(5, "dev", "<!-- ai-harness:challenge outcome=done amend=5 cut=0 escalate=0 applied=0 declined=0 -->")
	from, to := period()

	r := collect(ctx, "homelab/cqrs", mem, "ai-bot", budgets{}, nil, from, to, discard)
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if got := r.Runs["refiner"]; got.Runs != 3 || got.Failed != 0 || math.Abs(got.CostUSD-4.5) > 1e-9 {
		t.Errorf("refiner runs = %+v, want 3 runs, none failed, $4.50 (AC-39, AC-40)", got)
	}
	if got := r.Runs["challenger"]; got.Runs != 2 || got.Failed != 1 || math.Abs(got.CostUSD-1.4) > 1e-9 {
		t.Errorf("challenger runs = %+v, want 2 runs, 1 failed, $1.40 (AC-39, AC-40)", got)
	}
	if r.Refining.Runs != 3 {
		t.Errorf("refinement baseline counts %d refiner runs, want 3", r.Refining.Runs)
	}
	want := Challenges{Challenged: 1, Amend: 2, Cut: 1, Declined: 1, FixesAfter: 1}
	if r.Challenges != want {
		t.Errorf("challenges = %+v, want %+v (AC-41, AC-42)", r.Challenges, want)
	}
	out := renderAll([]Repo{r, {Name: "homelab/gone", Err: errors.New("404 not found")}}, from, to, "https://git")
	for _, line := range []string{"(`refinement.challenge: on` or `risky`)", "| homelab/cqrs | 1 | 2 | 1 | 0 | 1 | 1 |", "| **All** | 1 | 2 | 1 | 0 | 1 | 1 |", "| homelab/gone | could not be read: 404 not found | | | | | |"} {
		if !strings.Contains(out, line) {
			t.Errorf("digest misses %q:\n%s", line, out)
		}
	}

	// `harness stats` counts the same, from the same comments (AC-43).
	tickets, got, err := CollectStats(ctx, mem, "ai-bot", budgets{}, nil, from, discard)
	if err != nil || got != want || len(tickets) != 2 {
		t.Errorf("CollectStats = %d tickets, %+v, %v; want 2, %+v", len(tickets), got, err, want)
	}
}

func TestCollectCountsEachRunOnce(t *testing.T) {
	rec := func(id string, cost float64) string {
		return usage.Format(usage.Record{Version: usage.Version, RunID: id, Agent: "implementer", Model: "m", Outcome: usage.OK,
			Usage: usage.Usage{CostUSD: cost}, Models: []usage.Model{{Model: "m", Usage: usage.Usage{CostUSD: cost}}}})
	}
	tests := map[string]struct {
		// prepare adds comments to ticket #4 and, as the handoff comment, to its pull request.
		prepare func(mem *forge.Memory, pull int64)
		runs    int
		cost    float64
	}{
		"a run reported on the ticket and in its CI handoff comment (AC-8)": {func(mem *forge.Memory, pull int64) {
			mem.AddComment(4, "ai-bot", "✅ opened #8\n\n"+foot("implementer", "0.12")+"\n"+rec("9-c1", 0.123))
			mem.AddComment(pull, "ai-bot", "CI changes\n"+foot("implementer", "0.12")+"\n"+rec("9-c1", 0.123))
		}, 1, 0.123},
		"two runs": {func(mem *forge.Memory, _ int64) {
			mem.AddComment(4, "ai-bot", "✅ opened #8\n\n"+foot("implementer", "0.12")+"\n"+rec("9-c1", 0.123))
			mem.AddComment(4, "ai-bot", "✅ updated #8\n\n"+foot("implementer", "0.12")+"\n"+rec("10-c3", 0.123))
		}, 2, 0.246},
		"older comments that repeat a footer": {func(mem *forge.Memory, pull int64) {
			mem.AddComment(4, "ai-bot", "✅ opened #8\n\n"+foot("implementer", "0.12"))
			mem.AddComment(pull, "ai-bot", "CI changes\n"+foot("implementer", "0.12"))
		}, 1, 0.12},
		"a person's comment with a record": {func(mem *forge.Memory, _ int64) {
			mem.AddComment(4, "dev", foot("implementer", "9.00")+"\n"+rec("9-c1", 9))
		}, 0, 0},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			mem.AddIssue(4, true)
			pr, err := mem.CreatePullRequest(context.Background(), forge.PullRequest{Title: "x", Head: "ai/4-x", Base: "main"})
			if err != nil {
				t.Fatal(err)
			}
			tc.prepare(mem, pr.Number)
			from, to := period()
			got := collect(context.Background(), "homelab/cqrs", mem, "ai-bot", budgets{}, nil, from, to, discard)
			a := got.Runs["implementer"]
			if got.Err != nil || a.Runs != tc.runs || math.Abs(a.CostUSD-tc.cost) > 1e-9 {
				t.Errorf("runs = %+v (%v), want %d runs costing %v", a, got.Err, tc.runs, tc.cost)
			}
		})
	}
}

func TestCollectWarnsOfAMalformedRecordWithItsIssueAndComment(t *testing.T) {
	var logs strings.Builder
	log := slog.New(slog.NewTextHandler(&logs, nil))
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(7, true)
	mem.AddComment(7, "ai-bot", "✅ opened #8\n\n"+foot("implementer", "0.12")+"\n<!-- ai-harness:usage {not json} -->")
	from, to := period()
	got := collect(context.Background(), "homelab/cqrs", mem, "ai-bot", budgets{}, nil, from, to, log)
	if a := got.Runs["implementer"]; a.Runs != 1 || math.Abs(a.CostUSD-0.12) > 1e-9 {
		t.Errorf("runs = %+v, want the footer's run costing 0.12", a)
	}
	out := logs.String()
	for _, want := range []string{"level=WARN", "issue=7", "comment=7001"} {
		if !strings.Contains(out, want) {
			t.Errorf("log misses %q:\n%s", want, out)
		}
	}
}

// failingComments is a repository whose comments cannot be read.
type failingComments struct{ *forge.Memory }

func (failingComments) CommentsSince(context.Context, time.Time) ([]forge.Comment, error) {
	return nil, errors.New("HTTP 500")
}

func TestARunsReadFailureRendersCouldNotBeRead(t *testing.T) {
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	from, to := period()
	got := collect(context.Background(), "homelab/cqrs", failingComments{mem}, "ai-bot", budgets{}, nil, from, to, discard)
	if out := renderAll([]Repo{got}, from, to, "https://git"); !strings.Contains(out, "| homelab/cqrs | could not be read: list comments since") {
		t.Errorf("digest:\n%s", out)
	}
}

// question is a question round as the engine posts it (dispatch.ask).
func question(agent, text, found string) string {
	if found != "" {
		text += "\n\n**What the agent found:**\n\n" + found
	}
	return "❓ **The `" + agent + "` agent needs an answer before it can continue.**\n\n" + text +
		"\n\nReply in a comment; the agent resumes with your answer.\n\n" + foot(agent, "0.05") +
		"\n\n<!-- ai-harness:run agent=" + agent + " entry=1 round=1 -->\n<!-- ai-harness:question -->"
}

// refineAgain is the engine's answer to `/ai fix` in Refinement (dispatch.planAgain).
func refineAgain(agent, what string) string {
	return "> @dev: /ai fix closed cards too\n\n🔁 The " + agent + " " + what + " this ticket again with your instructions.\n\n<!-- ai-harness:retry -->"
}

const (
	fourQuestions  = "1. **Export closed cards?**\n\n   - (a) Yes\n   - (b) No\n\n   Suggestion: (b).\n\n2. **Size?**\n\n   Suggestion: 10.\n\n3. **Format?**\n\n4. **Where?**"
	threeQuestions = "1. **A?**\n\n2. **B?**\n\n3. **C?**\n\n```\n4. not a question\n```"
)

func TestCountRefinement(t *testing.T) {
	bot := func(body string) forge.Comment { return forge.Comment{Author: "ai-bot", Body: body} }
	tests := []struct {
		name     string
		comments []forge.Comment
		want     Refinement
	}{
		{"no activity", nil, Refinement{}},
		{"runs are counted from their records, not here", []forge.Comment{
			bot("✅ refined\n\n" + foot("refiner", "0.10")),
			bot("**ai-harness**: the `refiner` agent stopped: 422\n\n" + foot("refiner", "0.10")),
			bot("✅ refined again\n\n" + foot("refiner", "0.10")),
			bot("✅ opened #8\n\n" + foot("implementer", "0.12")),
		}, Refinement{}},
		{"two rounds of 4 and 3 questions", []forge.Comment{
			bot(question("refiner", fourQuestions, "")),
			bot(question("refiner", threeQuestions, "1. the code\n2. the docs")),
		}, Refinement{Rounds: 2, Questions: 7}},
		{"a question without a numbered item counts one", []forge.Comment{
			bot(question("refiner", "**Should closed cards be exported?**", "")),
		}, Refinement{Rounds: 1, Questions: 1}},
		{"other agents' questions are left out", []forge.Comment{
			bot(question("implementer", fourQuestions, "")),
		}, Refinement{}},
		{"two refinement fixes", []forge.Comment{
			bot(refineAgain("refiner", "refines")),
			bot(refineAgain("refiner", "refines")),
			bot(refineAgain("architect", "designs")),
			bot("> @dev: /ai retry\n\n🔁 Running the `refiner` agent again in **Refinement**.\n\n<!-- ai-harness:retry -->"),
		}, Refinement{Fixes: 2}},
		{"other authors are left out", []forge.Comment{
			{Author: "dev", Body: question("refiner", fourQuestions, "")},
			{Author: "dev", Body: refineAgain("refiner", "refines")},
		}, Refinement{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CountRefinement(tt.comments, "ai-bot"); got != tt.want {
				t.Errorf("CountRefinement = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// TestAResumedRefinerRunCountsOnce: the refiner resumed after its turn limit, then challenged, and a
// report with no segment suffix (AC-50, EC-8).
func TestAResumedRefinerRunCountsOnce(t *testing.T) {
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(3, true, "status/refinement")
	mem.AddComment(3, "ai-bot", resumedChallengedReport())
	mem.AddComment(3, "ai-bot", "✅ refined\n\n"+foot("refiner", "0.10")+"\n"+usage.Format(usage.Record{Version: usage.Version, RunID: "9-c2", Agent: "refiner", Outcome: usage.OK}))
	if r := collectRepo(t, mem); r.Refining.Runs != 2 {
		t.Errorf("refiner runs = %d, want 2", r.Refining.Runs)
	}
}

// countingComments counts the times Collect lists the comments of the period.
type countingComments struct {
	*forge.Memory
	calls int
}

func (c *countingComments) CommentsSince(ctx context.Context, since time.Time) ([]forge.Comment, error) {
	c.calls++
	return c.Memory.CommentsSince(ctx, since)
}

func TestRenderRefinement(t *testing.T) {
	ctx := context.Background()
	repo := func(comments ...string) *forge.Memory {
		mem := forge.NewMemory(workflow.ExclusiveScopes)
		mem.AddIssue(3, true, "status/refinement")
		for _, c := range comments {
			mem.AddComment(3, "ai-bot", c)
		}
		return mem
	}
	cqrs := &countingComments{Memory: repo(
		"✅ refined\n\n"+foot("refiner", "0.10"),
		question("refiner", fourQuestions, ""),
		strings.Replace(question("refiner", threeQuestions, ""), "~$0.05", "~$0.06", 1), // another run
		refineAgain("refiner", "refines"),
		refineAgain("refiner", "refines"),
	)}
	board := repo(question("refiner", "**Why?**", ""))
	from, to := period()

	repos := []Repo{
		collect(ctx, "homelab/cqrs", cqrs, "ai-bot", budgets{}, nil, from, to, discard),
		collect(ctx, "homelab/board", board, "ai-bot", budgets{}, nil, from, to, discard),
		collect(ctx, "homelab/quiet", repo(), "ai-bot", budgets{}, nil, from, to, discard),
		collect(ctx, "homelab/gone", failingIssues{repo()}, "ai-bot", budgets{}, nil, from, to, discard),
	}
	if cqrs.calls != 2 {
		t.Errorf("Collect listed the comments %d times, want 2, once per period: the counts read the comments already read", cqrs.calls)
	}
	out := renderAll(repos, from, to, "https://git/")
	for _, want := range []string{
		"## Refinement\n\n| Repository | Refiner runs | Question rounds | Questions | Refinement fixes |",
		"| homelab/cqrs | 3 | 2 | 7 | 2 |",
		"| homelab/board | 1 | 1 | 1 | 0 |",
		"| homelab/quiet | 0 | 0 | 0 | 0 |",
		"| **All** | **4** | **3** | **8** | **2** |",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("digest misses %q:\n%s", want, out)
		}
	}
	if got := strings.Count(out, "| homelab/gone | could not be read: 404 not found |"); got != 4 {
		t.Errorf("the unreadable repository shows its error in %d rows, want 4 (activity, refinement, challenges, problems):\n%s", got, out)
	}
}

type fakeSink struct {
	*forge.Memory
	created []string
	closed  []int64
}

func (f *fakeSink) CreateIssue(_ context.Context, title, _ string, labels []string) (forge.Issue, error) {
	f.created = append(f.created, title)
	return forge.Issue{Number: 99, Title: title}, nil
}
func (f *fakeSink) CloseIssue(_ context.Context, n int64) error {
	f.closed = append(f.closed, n)
	return nil
}

func TestPublishClosesTheEarlierDigest(t *testing.T) {
	ctx := context.Background()
	sink := &fakeSink{Memory: forge.NewMemory(workflow.ExclusiveScopes)}
	if _, err := sink.EnsureLabel(ctx, forge.LabelSpec{Name: "harness/ignore"}); err != nil {
		t.Fatal(err)
	}
	sink.AddIssue(5, true, "harness/ignore") // last week's digest
	sink.AddIssue(6, true)                   // a ticket
	sink.AddIssue(7, true, "harness/ignore") // ignored, but not a digest
	sink.SetTitle(5, "Harness digest: week of 2026-11-25")
	sink.SetTitle(7, "Notes")
	if _, err := Publish(ctx, sink, "Harness digest: week of 2026-12-02", "body"); err != nil {
		t.Fatal(err)
	}
	if len(sink.created) != 1 || len(sink.closed) != 1 || sink.closed[0] != 5 {
		t.Fatalf("created %v, closed %v", sink.created, sink.closed)
	}
}

// TestSpendAgainstTheBudgetOfTheTime: "Spend against budget" gives a ticket the budget its last run's
// record holds, unmarked, whatever today's; a ticket with no known budget gets today's, marked (#512
// AC-12, AC-14).
func TestSpendAgainstTheBudgetOfTheTime(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(2, true, "status/in-progress")
	mem.AddIssue(3, true, "status/in-progress")
	mem.SetTitle(2, "Lint")
	mem.SetTitle(3, "Docs")
	five := 5.0
	rec := usage.Record{Version: usage.Version, RunID: "1-c1", Agent: "implementer", Outcome: usage.OK, End: time.Now(), Ticket: 2,
		Usage: usage.Usage{CostUSD: 1}, BudgetUSD: &five}
	mem.AddComment(2, "ai-bot", "✅ done\n\n"+foot("implementer", "1.00")+"\n"+usage.Format(rec))
	mem.AddComment(3, "ai-bot", "✅ done\n\n"+foot("implementer", "2.00"))
	from, to := period()
	out := renderAll([]Repo{collect(ctx, "homelab/cqrs", mem, "ai-bot", budgets{2: 20, 3: 20}, nil, from, to, discard)}, from, to, "https://git/")
	for _, want := range []string{
		"| [homelab/cqrs #2](https://git/homelab/cqrs/issues/2) Lint | open | ~$1.00 | $5.00 | 20% |",
		"| [homelab/cqrs #3](https://git/homelab/cqrs/issues/3) Docs | open | ~$2.00 | $20.00 (today's) | 10% |",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("digest misses %q:\n%s", want, out)
		}
	}
}

// TestEachRepositoryHasItsReviewerBreakdown: the digest gives each repository the breakdown of its
// reviewer's runs, under the Outcomes table, with full links to the tickets it lists; an idle one read
// with signals says it had no reviewer run (AC-19, EC-11, EC-12).
func TestEachRepositoryHasItsReviewerBreakdown(t *testing.T) {
	ctx := context.Background()
	cqrs := forge.NewMemory(workflow.ExclusiveScopes)
	cqrs.AddIssue(2, true, "status/in-review")
	cqrs.AddComment(2, "ai-bot", "🔍 reviewed\n\n"+foot("reviewer", "0.10"))
	cqrs.AddComment(2, "ai-bot", "🔍 reviewed\n\n"+foot("reviewer", "0.20"))
	board := forge.NewMemory(workflow.ExclusiveScopes)
	board.AddIssue(5, true, "status/in-review")
	board.AddComment(5, "ai-bot", "🔍 reviewed\n\n"+foot("reviewer", "0.30"))
	from, to := period()
	repos := []Repo{
		collect(ctx, "homelab/cqrs", cqrs, "ai-bot", budgets{}, approvals{}, from, to, discard),
		collect(ctx, "homelab/board", board, "ai-bot", budgets{}, approvals{}, from, to, discard),
		collect(ctx, "homelab/quiet", forge.NewMemory(workflow.ExclusiveScopes), "ai-bot", budgets{}, nil, from, to, discard),
		collect(ctx, "homelab/gone", failingIssues{cqrs}, "ai-bot", budgets{}, approvals{}, from, to, discard),
		collect(ctx, "homelab/idle", forge.NewMemory(workflow.ExclusiveScopes), "ai-bot", budgets{}, approvals{}, from, to, discard),
	}
	for _, r := range append(repos[:3:3], repos[4]) {
		if r.Err != nil {
			t.Fatal(r.Err)
		}
	}
	out := renderAll(repos, from, to, "https://git/")
	outcomes, _, _ := strings.Cut(out[strings.Index(out, "## Outcomes"):], "## Problems")
	for _, want := range []string{
		"| Tickets with a command |",
		"- homelab/cqrs: **Reviewer runs** (`reviewer`): 2 did their job, 0 failed, 0 deferred; 1 review recorded (review rounds plus approvals). More runs that did their job than reviews on: [homelab/cqrs #2](https://git/homelab/cqrs/issues/2) (+1).",
		"- homelab/board: **Reviewer runs** (`reviewer`): 1 did their job, 0 failed, 0 deferred; 1 review recorded (review rounds plus approvals). No ticket has more runs that did their job than reviews.",
		"- homelab/idle: **Reviewer runs** (`reviewer`): none in this period; 0 reviews recorded (review rounds plus approvals).",
	} {
		if !strings.Contains(outcomes, want) {
			t.Errorf("Outcomes miss %q:\n%s", want, outcomes)
		}
	}
	if strings.Index(outcomes, "- homelab/cqrs:") < strings.Index(outcomes, "| Tickets with a command |") {
		t.Errorf("the breakdown is not under the table:\n%s", outcomes)
	}
	for _, absent := range []string{"- homelab/quiet:", "- homelab/gone:"} {
		if strings.Contains(outcomes, absent) {
			t.Errorf("Outcomes hold %q: a repository without signals or not read has no breakdown:\n%s", absent, outcomes)
		}
	}
}
