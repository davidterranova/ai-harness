package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// lostEnv is a ticket (#4) in In Progress with a claim of the implementer, for the status rule.
type lostEnv struct {
	mem   *forge.Memory
	svc   *Service
	work  *fakeWork
	run   *scriptRunner
	entry int64
	start time.Time
}

func newLostEnv(t *testing.T) *lostEnv {
	t.Helper()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: add a Makefile (#4)\n\nAdds targets.", Turns: 3}}}
	work := &fakeWork{changed: [][]string{{"Makefile"}}}
	mem, svc := workSetup(t, runner, work, nil)
	events, err := mem.LabelEvents(context.Background(), 4)
	if err != nil {
		t.Fatal(err)
	}
	return &lostEnv{mem: mem, svc: svc, work: work, run: runner, entry: entryID(events, "status/in-progress"), start: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
}

func (e *lostEnv) sweep() Sweep {
	return Sweep{T: e.mem, Bot: "ai-bot", Catalog: e.svc.States.Catalog, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func claimBody(run string, tag string) string {
	return fmt.Sprintf("⏳ The `implementer` agent is working on this ticket. This comment will be replaced by its report. [Run log](https://git/homelab/ai-harness/actions/runs/%s)\n\n%s", run, tag)
}

func askClaim(run string) string {
	return fmt.Sprintf("⏳ On it. [Run log](https://git/homelab/ai-harness/actions/runs/%s)\n\n<!-- ai-harness:reply-to=77 -->", run)
}

func failed(id int64) forge.Run {
	return forge.Run{ID: id, Status: forge.RunCompleted, Conclusion: forge.RunFailure}
}

func TestSweepHandlesLostRuns(t *testing.T) {
	tests := []struct {
		name     string
		comments []func(e *lostEnv) string
		runs     []forge.Run
		age      time.Duration
		want     SweepResult
		labels   []string // the ai/* labels after the sweep
		last     []string // what the claim it rewrote says
		first    []string // what the first comment says
		same     bool     // the comments are unchanged
		logs     []string // what the log holds
	}{
		{
			name:     "a first loss is run again (AC-1, AC-3)",
			comments: []func(e *lostEnv) string{func(e *lostEnv) string { return claimBody("12", runTag("implementer", e.entry, 1)) }},
			runs:     []forge.Run{failed(12)},
			age:      20 * time.Minute,
			want:     SweepResult{LostRerun: 1},
			last:     []string{"This run's job ended without a report: its runner was lost. Running it again once.", "cost was not recorded", "<!-- ai-harness:lost run=12 -->", "round=1 -->", "[Run log]("},
			logs:     []string{`msg="lost run: its job ended without a report" issue=4 agent=implementer run=12 conclusion=failure`, `msg="lost run handled" issue=4 agent=implementer run=12 outcome=re-run`},
		},
		{
			name: "a first loss beside a lost run of an earlier stay is run again",
			comments: []func(e *lostEnv) string{
				func(e *lostEnv) string { return claimBody("11", runTag("implementer", e.entry+999, 1)) },
				func(e *lostEnv) string { return claimBody("12", runTag("implementer", e.entry, 1)) },
			},
			runs:  []forge.Run{failed(11), failed(12)},
			age:   20 * time.Minute,
			want:  SweepResult{LostRerun: 1, LostFailed: 1},
			last:  []string{"Running it again once.", "<!-- ai-harness:lost run=12 -->"},
			first: []string{"This run never reported", "Comment `/ai retry` to run it again."},
			logs:  []string{"run=11 outcome=failed", "run=12 outcome=re-run"},
		},
		{
			name: "a superseded claim of the stay fails beside a running one",
			comments: []func(e *lostEnv) string{
				func(e *lostEnv) string { return claimBody("11", runTag("implementer", e.entry, 1)) },
				func(e *lostEnv) string { return claimBody("12", runTag("implementer", e.entry, 2)) },
			},
			runs:   []forge.Run{failed(11), {ID: 12, Status: forge.RunInProgress}},
			age:    20 * time.Minute,
			want:   SweepResult{LostFailed: 1},
			labels: []string{labelWorking},
			first:  []string{"This run never reported", "round=1 -->"},
		},
		{
			name: "a first loss beside an aged claim with no run id fails (FR-13)",
			comments: []func(e *lostEnv) string{
				func(e *lostEnv) string { return claimBody("12", runTag("implementer", e.entry, 1)) },
				func(*lostEnv) string { return askClaim("") },
			},
			runs:   []forge.Run{failed(12)},
			age:    71 * time.Minute,
			want:   SweepResult{Stale: 1, LostFailed: 1},
			labels: []string{labelFailed},
			last:   []string{"It has been working since", "Post the command again to retry."},
			first:  []string{"This run never reported", "Comment `/ai retry` to run it again."},
		},
		{
			name:     "a cancelled run is lost too (AC-18)",
			comments: []func(e *lostEnv) string{func(e *lostEnv) string { return claimBody("12", runTag("implementer", e.entry, 1)) }},
			runs:     []forge.Run{{ID: 12, Status: forge.RunCompleted, Conclusion: forge.RunCancelled}},
			age:      20 * time.Minute,
			want:     SweepResult{LostRerun: 1},
			last:     []string{"Running it again once.", "cancelled", "<!-- ai-harness:lost run=12 -->"},
		},
		{
			name: "a lost re-run fails (AC-4)",
			comments: []func(e *lostEnv) string{
				func(e *lostEnv) string {
					return "⚠️ **This run's job ended without a report: its runner was lost. Running it again once.**\n\n" + runTag("implementer", e.entry, 1) + "\n<!-- ai-harness:lost run=11 -->"
				},
				func(e *lostEnv) string { return claimBody("12", runTag("implementer", e.entry, 2)) },
			},
			runs:   []forge.Run{failed(12)},
			age:    20 * time.Minute,
			want:   SweepResult{LostFailed: 1},
			labels: []string{labelFailed},
			last:   []string{"This run never reported", "ended without a report", "cost was not recorded", "Comment `/ai retry` to run it again.", "round=2 -->"},
			logs:   []string{`msg="lost run handled" issue=4 agent=implementer run=12 outcome=failed`},
		},
		{
			name: "a loss after a person's retry is a first loss (AC-5)",
			comments: []func(e *lostEnv) string{
				func(e *lostEnv) string {
					return "⚠️ **This run's job ended without a report.**\n\n" + runTag("implementer", e.entry, 1) + "\n<!-- ai-harness:lost run=11 -->"
				},
				func(*lostEnv) string { return "🔁 Retrying.\n\n" + retryMarker },
				func(e *lostEnv) string { return claimBody("12", runTag("implementer", e.entry, 2)) },
			},
			runs: []forge.Run{failed(12)},
			age:  20 * time.Minute,
			want: SweepResult{LostRerun: 1},
			last: []string{"Running it again once.", "<!-- ai-harness:lost run=12 -->"},
		},
		{
			name: "a loss after a deferral is a first loss (A-14)",
			comments: []func(e *lostEnv) string{
				func(e *lostEnv) string {
					return "⚠️ **This run's job ended without a report.**\n\n" + runTag("implementer", e.entry, 1) + "\n<!-- ai-harness:lost run=11 -->"
				},
				func(e *lostEnv) string { return "⏸️ Deferred.\n\n" + runTag("implementer", e.entry, 2) },
				func(e *lostEnv) string { return claimBody("12", runTag("implementer", e.entry, 3)) },
			},
			runs: []forge.Run{failed(12)},
			age:  20 * time.Minute,
			want: SweepResult{LostRerun: 1},
			last: []string{"Running it again once."},
		},
		{
			name:     "a lost command fails (AC-6)",
			comments: []func(e *lostEnv) string{func(*lostEnv) string { return askClaim("12") }},
			runs:     []forge.Run{failed(12)},
			age:      20 * time.Minute,
			want:     SweepResult{LostFailed: 1},
			labels:   []string{labelFailed},
			last:     []string{"This run never reported", "cost was not recorded", "Post the command again to retry.", "<!-- ai-harness:reply-to=77 -->"},
		},
		{
			name:     "a run of an earlier stay fails (AC-11)",
			comments: []func(e *lostEnv) string{func(e *lostEnv) string { return claimBody("12", runTag("implementer", e.entry+999, 1)) }},
			runs:     []forge.Run{failed(12)},
			age:      20 * time.Minute,
			want:     SweepResult{LostFailed: 1},
			labels:   []string{labelFailed},
			last:     []string{"This run never reported", "Comment `/ai retry` to run it again."},
		},
		{
			name:     "a running run is left alone (AC-7)",
			comments: []func(e *lostEnv) string{func(e *lostEnv) string { return claimBody("12", runTag("implementer", e.entry, 1)) }},
			runs:     []forge.Run{{ID: 12, Status: forge.RunInProgress}},
			age:      20 * time.Minute,
			labels:   []string{labelWorking},
			same:     true,
		},
		{
			name:     "a running run falls to the age rule (AC-8)",
			comments: []func(e *lostEnv) string{func(e *lostEnv) string { return claimBody("12", runTag("implementer", e.entry, 1)) }},
			runs:     []forge.Run{{ID: 12, Status: forge.RunQueued}},
			age:      71 * time.Minute,
			want:     SweepResult{Stale: 1},
			labels:   []string{labelFailed},
			last:     []string{"This run never reported.** It has been working since", "/ai retry"},
		},
		{
			name:     "no run id in the link (AC-9)",
			comments: []func(e *lostEnv) string{func(e *lostEnv) string { return claimBody("", runTag("implementer", e.entry, 1)) }},
			age:      20 * time.Minute,
			labels:   []string{labelWorking},
			same:     true,
		},
		{
			name:     "an unknown run (AC-9)",
			comments: []func(e *lostEnv) string{func(e *lostEnv) string { return claimBody("404", runTag("implementer", e.entry, 1)) }},
			age:      20 * time.Minute,
			labels:   []string{labelWorking},
			same:     true,
			logs:     []string{`level=WARN msg="cannot read the run's status: the age rule applies" issue=4 run=404 error=`},
		},
		{
			name: "a lost ask beside a running state run keeps ai/working (AC-24)",
			comments: []func(e *lostEnv) string{
				func(e *lostEnv) string { return claimBody("12", runTag("implementer", e.entry, 1)) },
				func(*lostEnv) string { return askClaim("13") },
			},
			runs:   []forge.Run{{ID: 12, Status: forge.RunInProgress}, failed(13)},
			age:    20 * time.Minute,
			want:   SweepResult{LostFailed: 1},
			labels: []string{labelWorking},
			last:   []string{"This run never reported", "Post the command again to retry."},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			e := newLostEnv(t)
			for _, c := range tt.comments {
				e.mem.AddComment(4, "ai-bot", c(e))
			}
			for _, r := range tt.runs {
				e.mem.SetRun(r)
			}
			addLabel(t, e.mem, 4, labelWorking)
			before := append([]string(nil), e.mem.Comments[4]...)
			var logs bytes.Buffer
			w := e.sweep()
			w.Log = slog.New(slog.NewTextHandler(&logs, nil))

			got, err := w.Run(ctx, e.start.Add(tt.age), 70*time.Minute)

			if err != nil || got != tt.want {
				t.Fatalf("Run = %+v, %v; want %+v", got, err, tt.want)
			}
			for _, want := range tt.logs { // FR-14
				if !strings.Contains(logs.String(), want) {
					t.Errorf("log misses %s:\n%s", want, logs.String())
				}
			}
			for _, want := range tt.first {
				if c := e.mem.Comments[4][0]; !strings.Contains(c, want) {
					t.Errorf("first comment misses %q:\n%s", want, c)
				}
			}
			is, _ := e.mem.GetIssue(ctx, 4)
			var ai []string
			for _, l := range is.Labels {
				if strings.HasPrefix(l, agentPrefix) {
					ai = append(ai, l)
				}
			}
			if strings.Join(ai, ",") != strings.Join(tt.labels, ",") {
				t.Errorf("ai labels %v, want %v", ai, tt.labels)
			}
			if tt.same {
				if strings.Join(e.mem.Comments[4], "\n---\n") != strings.Join(before, "\n---\n") {
					t.Errorf("comments changed:\n%s", strings.Join(e.mem.Comments[4], "\n---\n"))
				}
				return
			}
			c := lastComment(e.mem, 4)
			for _, want := range tt.last {
				if !strings.Contains(c, want) {
					t.Errorf("comment misses %q:\n%s", want, c)
				}
			}
		})
	}
}

func TestSweepLeavesARunThatReportedMeanwhile(t *testing.T) {
	ctx := context.Background()
	e := newLostEnv(t)
	e.mem.AddComment(4, "ai-bot", claimBody("12", runTag("implementer", e.entry, 1)))
	e.mem.SetRun(failed(12))
	addLabel(t, e.mem, 4, labelWorking)
	report := "✅ The report.\n\n" + runTag("implementer", e.entry, 1)
	w := e.sweep()
	w.beforeAct = func() { e.mem.Comments[4][0] = report } // AC-10

	if got, err := w.Run(ctx, e.start.Add(20*time.Minute), 70*time.Minute); err != nil || got != (SweepResult{}) {
		t.Fatalf("Run = %+v, %v", got, err)
	}
	if lastComment(e.mem, 4) != report {
		t.Errorf("report rewritten:\n%s", lastComment(e.mem, 4))
	}
	if is, _ := e.mem.GetIssue(ctx, 4); !is.HasLabel(labelWorking) {
		t.Errorf("labels %v", is.Labels)
	}
}

// countingRuns counts the run reads, and can fail the label removal.
type countingRuns struct {
	*forge.Memory
	reads     int
	removeErr error
}

func (c *countingRuns) Run(ctx context.Context, id int64) (forge.Run, error) {
	c.reads++
	return c.Memory.Run(ctx, id)
}

func (c *countingRuns) RemoveIssueLabel(ctx context.Context, number int64, label string) error {
	if c.removeErr != nil {
		return c.removeErr
	}
	return c.Memory.RemoveIssueLabel(ctx, number, label)
}

func TestSweepReadsOneRunPerClaimOfTicketsWithAIWorking(t *testing.T) {
	ctx := context.Background()
	e := newLostEnv(t)
	e.mem.AddComment(4, "ai-bot", claimBody("12", runTag("implementer", e.entry, 1)))
	e.mem.AddComment(4, "ai-bot", askClaim("13"))
	addLabel(t, e.mem, 4, labelWorking)
	e.mem.AddIssue(6, true)
	e.mem.AddComment(6, "ai-bot", askClaim("14")) // no ai/working: not read
	for _, id := range []int64{12, 13, 14} {
		e.mem.SetRun(forge.Run{ID: id, Status: forge.RunInProgress})
	}
	c := &countingRuns{Memory: e.mem}
	w := e.sweep()
	w.T = c

	if _, err := w.Run(ctx, e.start.Add(20*time.Minute), 70*time.Minute); err != nil {
		t.Fatal(err)
	}
	if c.reads != 2 { // AC-21
		t.Errorf("run reads = %d, want 2", c.reads)
	}
}

func TestALostRunRunsAgainOnce(t *testing.T) {
	ctx := context.Background()
	e := newLostEnv(t)
	e.mem.AddComment(4, "ai-bot", claimBody("12", runTag("implementer", e.entry, 1)))
	e.mem.SetRun(failed(12))
	addLabel(t, e.mem, 4, labelWorking)

	// AC-15: two sweeps, then two jobs.
	for i := 0; i < 2; i++ {
		got, err := e.sweep().Run(ctx, e.start.Add(20*time.Minute), 70*time.Minute)
		if want := (SweepResult{LostRerun: 1 - i}); err != nil || got != want {
			t.Fatalf("sweep %d = %+v, %v; want %+v", i+1, got, err, want)
		}
	}
	if n := strings.Count(e.mem.Comments[4][0], "ai-harness:lost run="); n != 1 {
		t.Fatalf("loss markers = %d:\n%s", n, e.mem.Comments[4][0])
	}
	// AC-14: the kill switch holds the run, which starts once it is off.
	e.svc.Paused = true
	if ran, err := e.svc.RunState(ctx, 4); err != nil || ran {
		t.Fatalf("paused RunState = %t, %v", ran, err)
	}
	e.svc.Paused = false
	for i := 0; i < 2; i++ {
		ran, err := e.svc.RunState(ctx, 4)
		if err != nil || ran != (i == 0) {
			t.Fatalf("job %d: RunState = %t, %v", i+1, ran, err)
		}
	}
	if len(e.run.tasks) != 1 { // AC-2
		t.Fatalf("agent runs = %d, want 1", len(e.run.tasks))
	}
	found := false
	for _, c := range e.mem.Comments[4] {
		found = found || strings.Contains(c, runTag("implementer", e.entry, 2))
	}
	if !found {
		t.Errorf("no run in round 2:\n%s", strings.Join(e.mem.Comments[4], "\n---\n"))
	}
}

func TestALostRunWhoseLabelStaysRunsOnTheNextSweep(t *testing.T) {
	ctx := context.Background()
	e := newLostEnv(t)
	e.mem.AddComment(4, "ai-bot", claimBody("12", runTag("implementer", e.entry, 1)))
	e.mem.SetRun(failed(12))
	addLabel(t, e.mem, 4, labelWorking)
	e.mem.AddIssue(6, true)
	e.mem.AddComment(6, "ai-bot", askClaim("14"))
	e.mem.SetRun(failed(14))
	addLabel(t, e.mem, 6, labelWorking)
	c := &countingRuns{Memory: e.mem, removeErr: errors.New("boom")}
	w := e.sweep()
	w.T = c

	got, err := w.Run(ctx, e.start.Add(20*time.Minute), 70*time.Minute)
	if err == nil || !strings.Contains(err.Error(), "boom") { // AC-16
		t.Fatalf("err = %v, want the removal's", err)
	}
	if got.LostFailed != 1 {
		t.Errorf("the other ticket was not swept: %+v", got)
	}
	if is, _ := e.mem.GetIssue(ctx, 4); !is.HasLabel(labelWorking) {
		t.Fatalf("labels %v", is.Labels)
	}

	got, err = e.sweep().Run(ctx, e.start.Add(40*time.Minute), 70*time.Minute) // AC-17
	if err != nil || got != (SweepResult{LostRerun: 1}) {
		t.Fatalf("second sweep = %+v, %v", got, err)
	}
	if ran, err := e.svc.RunState(ctx, 4); err != nil || !ran || len(e.run.tasks) != 1 {
		t.Fatalf("RunState = %t, %v, runs %d", ran, err, len(e.run.tasks))
	}
}

// sweepingRunner marks the run's own claim lost while the agent works, as a sweep would once the job's
// runner went away (AC-23).
type sweepingRunner struct {
	mem   *forge.Memory
	text  string
	tasks int
}

func (s *sweepingRunner) Run(_ context.Context, _ agent.Request) (agent.Result, error) {
	s.tasks++
	c := s.mem.Comments[4]
	c[len(c)-1] = s.text + "\n" + c[len(c)-1][strings.Index(c[len(c)-1], "<!-- ai-harness:run "):] + "\n<!-- ai-harness:lost run=12 -->"
	return agent.Result{Text: "COMMIT: build: x (#4)\n\nDone."}, nil
}

func TestARunMarkedLostStopsWithoutAReport(t *testing.T) {
	ctx := context.Background()
	runner := &sweepingRunner{text: "⚠️ **This run's job ended without a report: its runner was lost. Running it again once.**"}
	work := &fakeWork{changed: [][]string{{"Makefile"}}}
	mem, svc := workSetup(t, runner, work, nil)
	runner.mem = mem

	ran, err := svc.RunState(ctx, 4)

	if err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if len(work.pushed) != 0 {
		t.Errorf("pushed %v", work.pushed)
	}
	if c := lastComment(mem, 4); !strings.HasPrefix(c, runner.text) {
		t.Errorf("claim rewritten:\n%s", c)
	}
	if is, _ := mem.GetIssue(ctx, 4); !is.HasLabel(labelWorking) || is.HasLabel(labelFailed) || !is.HasLabel("status/in-progress") {
		t.Errorf("labels %v", is.Labels)
	}
}

// AC-15, at once: two sweeps of the same lost run write one loss marker, and one job runs the agent
// again. Their counts may both say re-run; the harness-reconcile concurrency group keeps two
// reconciles apart in practice.
func TestTwoSweepsAtOnceRunALostRunAgainOnce(t *testing.T) {
	ctx := context.Background()
	e := newLostEnv(t)
	e.mem.AddComment(4, "ai-bot", claimBody("12", runTag("implementer", e.entry, 1)))
	e.mem.SetRun(failed(12))
	addLabel(t, e.mem, 4, labelWorking)

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = e.sweep().Run(ctx, e.start.Add(20*time.Minute), 70*time.Minute)
		}(i)
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(e.mem.Comments[4][0], "ai-harness:lost run="); n != 1 {
		t.Fatalf("loss markers = %d:\n%s", n, e.mem.Comments[4][0])
	}
	for i := 0; i < 2; i++ {
		if ran, err := e.svc.RunState(ctx, 4); err != nil || ran != (i == 0) {
			t.Fatalf("job %d: RunState = %t, %v", i+1, ran, err)
		}
	}
	if len(e.run.tasks) != 1 {
		t.Errorf("agent runs = %d, want 1", len(e.run.tasks))
	}
}

// AC-12: the reviewer's run is lost during its fix round. The job after the sweep finishes the round
// once, and the reviewer does not run again.
func TestALostReviewerRunFinishesItsFixRound(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: fixReview}}}
	mem, svc := v8Setup(t, runner, &fakeWork{})
	pr := splitParent(t, mem, parentBranchOf5)
	flaky := &blockFails{Memory: mem, fail: true}
	svc.T = flaky
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	onlyPart(t, mem)

	// Make the reviewer's run record what a lost job leaves: its "⏳" claim, linking an ended run.
	claim := -1
	for i, c := range mem.Comments[5] {
		if m := runMarker.FindStringSubmatch(c); m != nil && m[1] == "reviewer" {
			claim = i
		}
	}
	if claim < 0 {
		t.Fatalf("no reviewer run record:\n%s", strings.Join(mem.Comments[5], "\n---\n"))
	}
	mem.Comments[5][claim] = "⏳ The `reviewer` agent is working on this ticket. [Run log](https://git/homelab/ai-harness/actions/runs/12)\n\n" + runMarker.FindString(mem.Comments[5][claim])
	mem.SetRun(failed(12))
	addLabel(t, mem, 5, labelWorking)

	got, err := Sweep{T: mem, Bot: "ai-bot", Catalog: svc.States.Catalog, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}.Run(ctx, time.Now(), 70*time.Minute)
	if err != nil || got != (SweepResult{LostRerun: 1}) {
		t.Fatalf("sweep = %+v, %v", got, err)
	}
	if is, _ := mem.GetIssue(ctx, 5); is.HasLabel(labelWorking) || is.HasLabel(labelFailed) {
		t.Fatalf("labels after the sweep %v", is.Labels)
	}

	flaky.fail = false
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState after the sweep = %t, %v", ran, err)
	}
	part := onlyPart(t, mem)
	if blockers, _ := mem.ListBlockedBy(ctx, 5); len(blockers) != 1 || !blockers.HasLocal(part.Number) {
		t.Errorf("blocked by %v", blockers)
	}
	if reviews, _ := mem.ListReviews(ctx, pr.Number); len(reviews) != 1 || len(runner.tasks) != 1 {
		t.Errorf("reviews %d, reviewer runs %d: the re-run spends no review round", len(reviews), len(runner.tasks))
	}
	if n := countComments(mem, 5, "ai-harness:fix-resume #5 "); n != 1 {
		t.Errorf("fix round resumed %d times", n)
	}
	// The next job resumes nothing (the resume's tag).
	if ran, err := svc.RunState(ctx, 5); err != nil || ran {
		t.Errorf("the lost run resumed twice: %t, %v", ran, err)
	}
	if n := countComments(mem, 5, "ai-harness:fix-resume #5 "); n != 1 || len(runner.tasks) != 1 {
		t.Errorf("resumes %d, reviewer runs %d", n, len(runner.tasks))
	}
}

func countComments(mem *forge.Memory, n int64, sub string) int {
	count := 0
	for _, c := range mem.Comments[n] {
		if strings.Contains(c, sub) {
			count++
		}
	}
	return count
}
