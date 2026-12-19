package dispatch

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// at is a time on the day of the deferral tests, in UTC.
func at(hour, minute int) time.Time { return time.Date(2026, 12, 24, hour, minute, 0, 0, time.UTC) }

// limitStep is one call of limitRunner: what the agent returns.
type limitStep struct {
	res agent.Result
	err error
}

// limitRunner answers each call with the next step, the last one repeating; it records the tasks.
type limitRunner struct {
	steps []limitStep
	calls int
}

func (r *limitRunner) Run(context.Context, agent.Request) (agent.Result, error) {
	r.calls++
	s := r.steps[min(r.calls, len(r.steps))-1]
	return s.res, s.err
}

// stopsAt is a runner whose agent stops on the usage limit, which resets at until, after spending.
func stopsAt(until time.Time, spent agent.Result) *limitRunner {
	return &limitRunner{steps: []limitStep{{res: spent, err: &agent.UsageLimitError{Agent: "implementer", ResetAt: until}}}}
}

// clock is a settable clock for Service.Now.
type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

// deferEnv is a repository with the implementer's tickets #4 and #9 in In Progress on feature@2.
type deferEnv struct {
	t     *testing.T
	mem   *forge.Memory
	base  *Service
	clock *clock
	logs  *bytes.Buffer
}

func newDeferEnv(t *testing.T) *deferEnv {
	t.Helper()
	mem, svc := workSetup(t, nil, &fakeWork{changed: [][]string{{"Makefile"}}}, nil)
	mem.AddIssue(9, true, "workflow/feature@2", "status/in-progress")
	e := &deferEnv{t: t, mem: mem, base: svc, clock: &clock{now: at(16, 0)}, logs: &bytes.Buffer{}}
	svc.Now = e.clock.Now
	svc.Log = slog.New(slog.NewTextHandler(e.logs, nil))
	return e
}

// job is a new dispatch job on the repository, with runner: a Service whose gate has read nothing.
func (e *deferEnv) job(runner agent.Runner) *Service {
	svc := *e.base
	svc.Runner = runner
	svc.undeferred = nil
	return &svc
}

// run runs the state agent of ticket n in a new job with runner.
func (e *deferEnv) run(n int64, runner agent.Runner) bool {
	e.t.Helper()
	ran, err := e.job(runner).RunState(context.Background(), n)
	if err != nil {
		e.t.Fatalf("RunState(#%d) = %v", n, err)
	}
	return ran
}

// deferUntil defers the implementer's run on ticket n until the given time, in a job of its own.
func (e *deferEnv) deferUntil(n int64, until time.Time) {
	e.t.Helper()
	if !e.run(n, stopsAt(until, agent.Result{Turns: 3, CostUSD: 1.5})) || !e.has(n, labelDeferred) {
		e.t.Fatalf("#%d is not deferred: %v", n, e.labels(n))
	}
}

// wake runs WakeDeferred at the given time.
func (e *deferEnv) wake(now time.Time) (int, error) {
	return WakeDeferred(context.Background(), e.mem, e.base.Bot, now, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func (e *deferEnv) labels(n int64) []string {
	is, _ := e.mem.GetIssue(context.Background(), n)
	return is.Labels
}

func (e *deferEnv) has(n int64, label string) bool {
	is, _ := e.mem.GetIssue(context.Background(), n)
	return is.HasLabel(label)
}

// AC-8, AC-9, AC-13, AC-14, AC-35, AC-47: a state run stopped by the usage limit is deferred, not
// failed, and its comment says until when, with the run tag, a deferral marker and the run's record.
func TestAStateRunStoppedByTheUsageLimitIsDeferred(t *testing.T) {
	tests := map[string]struct {
		lim       agent.UsageLimitError
		want      []string
		wantUntil time.Time
		wantLog   []string
	}{
		"a known reset time": {
			lim: agent.UsageLimitError{Agent: "implementer", ResetAt: at(16, 50)},
			want: []string{"`implementer` agent was paused by the usage limit until 2026-12-24 16:50 UTC", "start again by itself",
				"`/ai retry` to run it now", "`/ai stop` to cancel it",
				"<!-- ai-harness:deferred until=2026-12-24T16:50:00Z agent=implementer kind=state -->"},
			wantUntil: at(16, 50),
			wantLog:   []string{"issue=4", "agent=implementer", "until=2026-12-24T16:50:00Z"},
		},
		"an unknown reset time": {
			lim: agent.UsageLimitError{Agent: "implementer", ResetAt: at(17, 0), Unknown: true, Raw: "limit hit (Mars/Olympus)"},
			want: []string{"the reset time is unknown", "start again by itself after 2026-12-24 17:00 UTC",
				"<!-- ai-harness:deferred until=2026-12-24T17:00:00Z agent=implementer kind=state unknown -->"},
			wantUntil: at(17, 0),
			wantLog:   []string{"issue=4", "agent=implementer", "until=2026-12-24T17:00:00Z", `raw="limit hit (Mars/Olympus)"`},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			e := newDeferEnv(t)
			lim := tc.lim
			e.run(4, &limitRunner{steps: []limitStep{{res: agent.Result{Turns: 3, CostUSD: 1.5}, err: &lim}}})

			if !e.has(4, labelDeferred) || e.has(4, labelFailed) || e.has(4, labelWorking) {
				t.Fatalf("labels = %v", e.labels(4))
			}
			body := lastComment(e.mem, 4)
			for _, want := range append(tc.want, "<!-- ai-harness:run agent=implementer entry=") {
				if !strings.Contains(body, want) {
					t.Errorf("the comment misses %q:\n%s", want, body)
				}
			}
			if usage.Failure(body) {
				t.Errorf("the deferral comment reads as a failure:\n%s", body)
			}
			run, ok, err := usage.Read(body)
			if err != nil || !ok || !run.Deferred || run.Failed || run.CostUSD != 1.5 || !run.Record.DeferredUntil.Equal(tc.wantUntil) {
				t.Errorf("record = %+v, %t, %v", run, ok, err)
			}
			for _, want := range tc.wantLog {
				if !strings.Contains(e.logs.String(), want) {
					t.Errorf("the log misses %q:\n%s", want, e.logs.String())
				}
			}
		})
	}
}

// AC-42, EC-16: a check-fix loop whose second attempt stops on the limit records what both spent.
func TestADeferredRunRecordsTheSpendOfEveryAttempt(t *testing.T) {
	e := newDeferEnv(t)
	failed := false
	e.base.States.Checks = func(context.Context, string, string) (string, error) {
		if failed {
			return "ok", nil
		}
		failed = true
		return "FAIL", errors.New("exit 1")
	}
	runner := &limitRunner{steps: []limitStep{
		{res: agent.Result{Text: "COMMIT: build: add a Makefile (#4)\n\nDone.", Turns: 4, CostUSD: 1.25}},
		{res: agent.Result{Turns: 2, CostUSD: 0.5}, err: &agent.UsageLimitError{Agent: "implementer", ResetAt: at(16, 50)}},
	}}

	e.run(4, runner)

	run, ok, err := usage.Read(lastComment(e.mem, 4))
	if err != nil || !ok || !run.Deferred || run.CostUSD != 1.75 || run.Record.Turns != 6 || runner.calls != 2 {
		t.Fatalf("record = %+v, %t, %v; calls %d", run.Record, ok, err, runner.calls)
	}
}

// countingForge counts the gate's reads: the listings filtered on a label, and the comment reads of
// each issue. It can trail (return no deferred ticket) or fail the filtered listing.
type countingForge struct {
	*forge.Memory
	filtered int
	reads    map[int64]int
	trail    bool
	listErr  error
}

func (f *countingForge) ListIssues(ctx context.Context, lf forge.ListFilter) ([]forge.Issue, error) {
	if lf.Label != "" {
		f.filtered++
		if f.listErr != nil {
			return nil, f.listErr
		}
		if f.trail {
			return nil, nil
		}
	}
	return f.Memory.ListIssues(ctx, lf)
}

func (f *countingForge) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	f.reads[n]++
	return f.Memory.ListComments(ctx, n)
}

// AC-15, AC-16, AC-48, AC-64: while another ticket is deferred, no CLI starts: the run is deferred
// until the same reset, with no usage record, for one filtered listing and one comment read. A listing
// that trails or fails lets the run start.
func TestTheGateHoldsRunsWhileAnotherTicketIsDeferred(t *testing.T) {
	tests := map[string]struct {
		trail   bool
		listErr error
		held    bool
	}{
		"held":                  {held: true},
		"a listing that trails": {trail: true},
		"a listing that fails":  {listErr: errors.New("HTTP 500")},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			e := newDeferEnv(t)
			e.deferUntil(9, at(16, 50))
			counting := &countingForge{Memory: e.mem, reads: map[int64]int{}, trail: tc.trail, listErr: tc.listErr}
			runner := &limitRunner{steps: []limitStep{{res: agent.Result{Text: "NEEDS_INPUT: which target?"}}}}
			svc := e.job(runner)
			svc.T = counting

			if ran, err := svc.RunState(context.Background(), 4); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}

			if !tc.held {
				if runner.calls != 1 || e.has(4, labelDeferred) {
					t.Fatalf("the CLI did not start: calls %d, labels %v", runner.calls, e.labels(4))
				}
				return
			}
			body := lastComment(e.mem, 4)
			if runner.calls != 0 || !e.has(4, labelDeferred) || e.has(4, labelFailed) {
				t.Fatalf("calls %d, labels %v", runner.calls, e.labels(4))
			}
			if !strings.Contains(body, "until=2026-12-24T16:50:00Z agent=implementer kind=state") || usage.HasRecord(body) {
				t.Errorf("the held run's comment:\n%s", body)
			}
			svc.gate(context.Background()) // a later run of the job reads nothing again
			if counting.filtered != 1 || counting.reads[9] != 1 {
				t.Errorf("the gate made %d filtered listings and %d comment reads of #9, want 1 and 1", counting.filtered, counting.reads[9])
			}
		})
	}
}

// AC-48, NFR-2: across a state run with a two-attempt check-fix loop, the gate makes one filtered
// listing and reads no comments when no ticket is deferred. Only a ticket the job took ai/deferred off
// is read, once. The reads are compared with those of the same run on a retried ticket, which the gate
// skips.
func TestTheGateReadsNothingMoreWithoutADeferredTicket(t *testing.T) {
	tests := map[string]struct {
		deferred bool // #4 has a deferral whose reset has passed, and still carries ai/deferred
		extra    int  // the gate's comment reads of #4
	}{
		"no deferred ticket":                {},
		"the ticket's own expired deferral": {deferred: true, extra: 1},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			run := func(retried bool) (*countingForge, int) {
				e := newDeferEnv(t)
				if tc.deferred {
					e.deferUntil(4, at(16, 50))
					e.clock.now = at(16, 51)
				}
				failed := false
				e.base.States.Checks = func(context.Context, string, string) (string, error) {
					if failed {
						return "ok", nil
					}
					failed = true
					return "FAIL", errors.New("exit 1")
				}
				runner := &limitRunner{steps: []limitStep{{res: agent.Result{Text: "COMMIT: build: add a Makefile (#4)\n\nDone."}}}}
				counting := &countingForge{Memory: e.mem, reads: map[int64]int{}}
				svc := e.job(runner)
				svc.T = counting
				if retried {
					svc.retried = map[int64]bool{4: true}
				}
				if ran, err := svc.RunState(context.Background(), 4); err != nil || !ran {
					t.Fatalf("RunState = %t, %v", ran, err)
				}
				return counting, runner.calls
			}
			base, baseCalls := run(true)
			got, calls := run(false)

			if calls != 2 || baseCalls != 2 {
				t.Fatalf("the CLI started %d and %d times, want 2 attempts", calls, baseCalls)
			}
			if got.filtered != 1 || base.filtered != 0 {
				t.Errorf("%d filtered listings, want 1", got.filtered)
			}
			issues := map[int64]bool{4: true}
			for n := range got.reads {
				issues[n] = true
			}
			for n := range base.reads {
				issues[n] = true
			}
			for n := range issues {
				want := base.reads[n]
				if n == 4 {
					want += tc.extra
				}
				if got.reads[n] != want {
					t.Errorf("#%d: %d comment reads, want %d", n, got.reads[n], want)
				}
			}
		})
	}
}

// FR-10, EC-8: the agent of a ticket that moved during its deferral starts no earlier than the reset,
// though the run took the ticket's ai/deferred off before the gate listed the deferred tickets; the
// held run is deferred again, so the ticket keeps its label.
func TestAStateRunAfterAMoveDuringTheDeferralWaitsForTheReset(t *testing.T) {
	ctx := context.Background()
	e := newDeferEnv(t)
	e.deferUntil(4, at(16, 50))
	// The ticket goes back to Todo, then into In Progress again: a new stay, whose agent is due.
	for _, move := range [][2]string{{"status/in-progress", "status/todo"}, {"status/todo", "status/in-progress"}} {
		if err := e.mem.RemoveIssueLabel(ctx, 4, move[0]); err != nil {
			t.Fatal(err)
		}
		if err := e.mem.AddIssueLabels(ctx, 4, []string{move[1]}); err != nil {
			t.Fatal(err)
		}
	}
	runner := &limitRunner{steps: []limitStep{{res: agent.Result{Text: "NEEDS_INPUT: which target?"}}}}

	if !e.run(4, runner) {
		t.Fatal("the new stay's agent was not due")
	}

	body := lastComment(e.mem, 4)
	if runner.calls != 0 || !e.has(4, labelDeferred) || e.has(4, labelWorking) {
		t.Fatalf("calls %d, labels %v", runner.calls, e.labels(4))
	}
	if !strings.Contains(body, "until=2026-12-24T16:50:00Z agent=implementer kind=state") || usage.HasRecord(body) {
		t.Errorf("the held run's comment:\n%s", body)
	}
}

// failComments fails the comment reads of one issue.
type failComments struct {
	*forge.Memory
	issue int64
}

func (f *failComments) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	if n == f.issue {
		return nil, errors.New("HTTP 500")
	}
	return f.Memory.ListComments(ctx, n)
}

// FR-10, EC-21: runAgent holds the run of a ticket on the ticket's own pending deferral, which the
// gate's listing misses once ai/working replaced ai/deferred; `/ai retry` and an expired deferral let
// it start, and so does a ticket whose comments cannot be read (the gate fails open).
func TestRunAgentCountsTheTicketsOwnDeferral(t *testing.T) {
	tests := map[string]struct {
		now     time.Time
		retried bool
		failOn  int64
		calls   int
	}{
		"before the reset":          {now: at(16, 0)},
		"after the reset":           {now: at(16, 51), calls: 1},
		"retried":                   {now: at(16, 0), retried: true, calls: 1},
		"comments that cannot load": {now: at(16, 0), failOn: 4, calls: 1},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			e := newDeferEnv(t)
			e.deferUntil(4, at(16, 50))
			e.clock.now = tc.now
			runner := &limitRunner{steps: []limitStep{{res: agent.Result{Text: "Done."}}}}
			svc := e.job(runner)
			svc.T = &failComments{Memory: e.mem, issue: tc.failOn}
			svc.setAgentLabel(ctx, 4, labelWorking) // as every path does before it runs the agent
			if tc.retried {
				svc.retried = map[int64]bool{4: true}
			}

			_, err := svc.runAgent(ctx, 4, agent.Agent{Name: "implementer"}, fixedTask("t", "t"), &resumeGate{}, "")

			if runner.calls != tc.calls {
				t.Fatalf("the CLI started %d times, want %d", runner.calls, tc.calls)
			}
			lim, held := agent.UsageLimit(err)
			if held != (tc.calls == 0) || (held && (!lim.Gated || !lim.ResetAt.Equal(at(16, 50)))) {
				t.Fatalf("runAgent = %v", err)
			}
			if held {
				// The job's later runs, on any ticket, wait as well.
				if _, err := svc.runAgent(ctx, 9, agent.Agent{Name: "implementer"}, fixedTask("t", "t"), &resumeGate{}, ""); runner.calls != 0 || err == nil {
					t.Errorf("a later run of the job started: %v", err)
				}
			}
		})
	}
}

// AC-6, AC-19, AC-31, AC-24, AC-57, EC-3, EC-12: the reconcile wakes a deferral once its reset time has
// passed, and a label with no pending deferral; it leaves a paused ticket alone.
func TestWakeDeferredRemovesTheLabelOnceTheResetHasPassed(t *testing.T) {
	tests := map[string]struct {
		prepare func(e *deferEnv)
		now     time.Time
		woke    int
		labeled bool
	}{
		"before the reset":                 {prepare: func(e *deferEnv) { e.deferUntil(4, at(16, 50)) }, now: at(16, 49), labeled: true},
		"after the reset":                  {prepare: func(e *deferEnv) { e.deferUntil(4, at(16, 50)) }, now: at(16, 51), woke: 1},
		"a dated reset before the run end": {prepare: func(e *deferEnv) { e.deferUntil(4, at(15, 0)) }, now: at(16, 1), woke: 1},
		"a label set by hand": {prepare: func(e *deferEnv) {
			if err := e.mem.AddLabelsByHand(4, "dev", labelDeferred); err != nil {
				e.t.Fatal(err)
			}
		}, now: at(16, 0), woke: 1},
		"a paused ticket": {prepare: func(e *deferEnv) {
			e.deferUntil(4, at(16, 50))
			e.base.setAgentLabel(context.Background(), 4, labelPaused)
		}, now: at(17, 0)},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			e := newDeferEnv(t)
			tc.prepare(e)

			woke, err := e.wake(tc.now)

			if err != nil || woke != tc.woke || e.has(4, labelDeferred) != tc.labeled {
				t.Fatalf("woke %d, %v; labels %v", woke, err, e.labels(4))
			}
		})
	}
}

// failRemove fails the removal of a label from one issue.
type failRemove struct {
	*forge.Memory
	issue int64
}

func (f *failRemove) RemoveIssueLabel(ctx context.Context, n int64, label string) error {
	if n == f.issue {
		return errors.New("HTTP 500")
	}
	return f.Memory.RemoveIssueLabel(ctx, n, label)
}

// AC-20, AC-32, EC-13: the reconcile counts what it woke; a ticket it cannot unlabel does not keep the
// others from waking, and makes it return an error.
func TestWakeDeferredCountsAndGoesOnAfterAFailure(t *testing.T) {
	for name, tc := range map[string]struct {
		failOn  int64
		woke    int
		wantErr bool
	}{
		"both woken":          {woke: 2},
		"one cannot be woken": {failOn: 9, woke: 1, wantErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newDeferEnv(t)
			e.deferUntil(4, at(16, 50))
			e.deferUntil(9, at(16, 50))

			woke, err := WakeDeferred(context.Background(), &failRemove{Memory: e.mem, issue: tc.failOn}, e.base.Bot, at(17, 0),
				slog.New(slog.NewTextHandler(io.Discard, nil)))

			if woke != tc.woke || (err != nil) != tc.wantErr || e.has(4, labelDeferred) {
				t.Fatalf("woke %d, %v; labels of #4 %v", woke, err, e.labels(4))
			}
		})
	}
}

// AC-21, AC-22: once woken, the ticket's job runs the deferred agent once, however many jobs run.
func TestAWokenRunRunsOnce(t *testing.T) {
	e := newDeferEnv(t)
	e.deferUntil(4, at(16, 50))
	e.clock.now = at(16, 51)
	if woke, err := e.wake(e.clock.now); err != nil || woke != 1 {
		t.Fatalf("wake = %d, %v", woke, err)
	}
	// The agent asks a question, so the ticket stays in its state for the second job.
	runner := &limitRunner{steps: []limitStep{{res: agent.Result{Text: "NEEDS_INPUT: which target?"}}}}

	first, second := e.run(4, runner), e.run(4, runner)

	if !first || second || runner.calls != 1 {
		t.Fatalf("ran %t then %t, %d agent runs; want one", first, second, runner.calls)
	}
	if body := lastComment(e.mem, 4); !strings.Contains(body, "which target?") || !strings.Contains(body, "round=2") {
		t.Errorf("the resumed run's report:\n%s", body)
	}
}

// AC-23, EC-5: a woken run that finds a later pending deferral is deferred again until that time.
func TestAWokenRunWaitsForALaterDeferral(t *testing.T) {
	e := newDeferEnv(t)
	e.deferUntil(4, at(16, 50))
	// #9 stops on the limit after #4's reset, before the reconcile wakes #4: the gate does not hold it.
	e.clock.now = at(16, 51)
	e.deferUntil(9, at(17, 40))
	e.clock.now = at(17, 0)
	if woke, err := e.wake(e.clock.now); err != nil || woke != 1 || !e.has(9, labelDeferred) {
		t.Fatalf("wake = %d, %v; labels of #9 %v", woke, err, e.labels(9))
	}
	runner := &limitRunner{steps: []limitStep{{res: agent.Result{Text: "NEEDS_INPUT: which target?"}}}}

	e.run(4, runner)

	body := lastComment(e.mem, 4)
	if runner.calls != 0 || !e.has(4, labelDeferred) || !strings.Contains(body, "until=2026-12-24T17:40:00Z") || !strings.Contains(body, "round=2") {
		t.Fatalf("calls %d, labels %v, comment:\n%s", runner.calls, e.labels(4), body)
	}
}

// AC-24 to AC-26, AC-28, AC-30, FR-14, FR-15, EC-10, EC-11: after the reset, the deferred run does not
// start on a paused ticket, a moved ticket, or while the harness is paused; `/ai resume` starts it; a
// spent budget gets the budget-reached comment.
func TestADeferredRunAfterTheReset(t *testing.T) {
	budget := 1.0
	tests := map[string]struct {
		prepare func(e *deferEnv)
		ran     bool
		calls   int
		want    string
	}{
		"a paused ticket": {prepare: func(e *deferEnv) {
			e.base.setAgentLabel(context.Background(), 4, labelPaused)
		}},
		"a paused ticket resumed": {prepare: func(e *deferEnv) {
			e.base.setAgentLabel(context.Background(), 4, labelPaused)
			e.mem.AddComment(4, "dev", "/ai resume")
			if _, err := e.base.HandleIssue(context.Background(), 4); err != nil {
				e.t.Fatal(err)
			}
		}, ran: true, calls: 1, want: "which target?"},
		"a moved ticket": {prepare: func(e *deferEnv) {
			if err := e.mem.AddIssueLabels(context.Background(), 4, []string{"status/in-review"}); err != nil {
				e.t.Fatal(err)
			}
		}},
		"the harness paused": {prepare: func(e *deferEnv) { e.base.Paused = true }},
		"a spent budget": {prepare: func(e *deferEnv) { e.base.States.Project.TicketBudgetUSD = &budget },
			ran: true, want: "Ticket budget reached"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			e := newDeferEnv(t)
			e.deferUntil(4, at(16, 50))
			tc.prepare(e)
			e.clock.now = at(17, 0)
			if _, err := e.wake(e.clock.now); err != nil {
				t.Fatal(err)
			}
			runner := &limitRunner{steps: []limitStep{{res: agent.Result{Text: "NEEDS_INPUT: which target?"}}}}

			ran := e.run(4, runner)

			if ran != tc.ran || runner.calls != tc.calls {
				t.Fatalf("ran %t with %d agent runs, want %t and %d", ran, runner.calls, tc.ran, tc.calls)
			}
			if tc.want != "" && !strings.Contains(lastComment(e.mem, 4), tc.want) {
				t.Errorf("the last comment misses %q:\n%s", tc.want, lastComment(e.mem, 4))
			}
		})
	}
}

// AC-41, NFR-3: a deferral marker in an agent's reply no longer parses once the engine has it.
func TestAnAgentsDeferralMarkerIsNeutralised(t *testing.T) {
	e := newDeferEnv(t)
	marker := "<!-- ai-harness:deferred until=2026-12-24T16:50:00Z agent=implementer kind=state -->"
	runner := &limitRunner{steps: []limitStep{{res: agent.Result{Text: "Done.\n\n" + marker}}}}

	res, err := e.job(runner).runAgent(context.Background(), 4, agent.Agent{Name: "implementer"}, fixedTask("t", "t"), &resumeGate{}, "")

	if err != nil {
		t.Fatal(err)
	}
	if _, ok := parseDeferral(forge.Comment{Body: res.Text}); ok || strings.Contains(res.Text, "ai-harness:deferred") {
		t.Fatalf("the marker still parses: %q", res.Text)
	}
}

// limitBlock fails the block of a ticket by its fix part with err, while err is set: a step of a fix
// round that the usage limit stops.
type limitBlock struct {
	*forge.Memory
	err error
}

func (f *limitBlock) AddBlockedBy(ctx context.Context, number, blocker int64) error {
	if f.err != nil {
		return f.err
	}
	return f.Memory.AddBlockedBy(ctx, number, blocker)
}

// AC-10, AC-59: a fix round stopped by the usage limit is deferred, not failed; once woken, the
// ticket's job finishes it once, with no `/ai retry`, and a resume stopped again is deferred again.
func TestAFixRoundStoppedByTheUsageLimitIsDeferredAndResumed(t *testing.T) {
	ctx := context.Background()
	mem, svc, _ := humanSetup(t)
	now := &clock{now: at(16, 0)}
	svc.Now = now.Now
	flaky := &limitBlock{Memory: mem, err: &agent.UsageLimitError{Agent: "reviewer", ResetAt: at(16, 50)}}
	svc.T = flaky
	wake := func(at time.Time) int {
		t.Helper()
		woke, err := WakeDeferred(ctx, mem, svc.Bot, at, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			t.Fatal(err)
		}
		return woke
	}

	command(t, mem, svc, "/ai fix handle closed cards")

	is, _ := mem.GetIssue(ctx, 5)
	if !is.HasLabel(labelDeferred) || is.HasLabel(labelFailed) || !someComment(mem, 5, "kind=fix entry=") || !someComment(mem, 5, "until 2026-12-24 16:50 UTC") {
		t.Fatalf("labels %v, comments:\n%v", is.Labels, mem.Comments[5])
	}
	if ran, err := svc.RunState(ctx, 5); err != nil || ran || someComment(mem, 5, "Finishing the fix round") {
		t.Fatalf("RunState before the reset = %t, %v", ran, err)
	}

	// Woken, the resume stops on the limit again: deferred again, until the new reset.
	flaky.err = &agent.UsageLimitError{Agent: "reviewer", ResetAt: at(17, 30)}
	now.now = at(16, 51)
	if woke := wake(now.now); woke != 1 {
		t.Fatalf("woke %d", woke)
	}
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState after the first reset = %t, %v", ran, err)
	}
	if is, _ := mem.GetIssue(ctx, 5); !is.HasLabel(labelDeferred) || !strings.Contains(lastComment(mem, 5), "until=2026-12-24T17:30:00Z") {
		t.Fatalf("labels %v, last comment:\n%s", is.Labels, lastComment(mem, 5))
	}
	if woke := wake(at(17, 0)); woke != 0 {
		t.Fatalf("woke %d before the new reset", woke)
	}

	flaky.err = nil
	now.now = at(17, 31)
	if woke := wake(now.now); woke != 1 {
		t.Fatalf("woke %d", woke)
	}
	for i, want := range []bool{true, false} {
		if ran, err := svc.RunState(ctx, 5); err != nil || ran != want {
			t.Fatalf("RunState %d after the reset = %t, %v; want %t", i+1, ran, err, want)
		}
	}
	onlyPart(t, mem)
	if is, _ := mem.GetIssue(ctx, 5); status(mem, 5) != "status/split" || is.HasLabel(labelDeferred) || is.HasLabel(labelFailed) {
		t.Errorf("status %s, labels %v", status(mem, 5), is.Labels)
	}
}
