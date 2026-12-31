package dispatch

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

func utc(day, hour, minute, second int) time.Time {
	return time.Date(2026, 12, day, hour, minute, second, 0, time.UTC)
}

// postedClaim is the claim a state run of an agent with that timeout posts on a new ticket.
func postedClaim(t *testing.T, svc *Service, mem *forge.Memory, name string, timeout time.Duration) string {
	t.Helper()
	_, won, err := svc.claimRun(context.Background(), 7, agent.Agent{Name: name, Model: "m", Timeout: timeout}, 1, 1)
	if err != nil || !won {
		t.Fatalf("claimRun = %t, %v", won, err)
	}
	return lastComment(mem, 7)
}

func TestAClaimSaysWhenItsRunStops(t *testing.T) {
	const limit = "Each call of the agent ends after"
	tests := map[string]struct {
		now, deadline time.Time
		timeout       time.Duration
		want, notWant []string
	}{
		"the call ends before the job (AC-1)": {
			now: utc(30, 14, 5, 0), deadline: utc(30, 14, 50, 0), timeout: 40 * time.Minute,
			want: []string{"Started 2026-12-30 14:05 UTC.", "stops it at 2026-12-30 14:50 UTC at the latest", limit + " 40 min at most.",
				"Still active after 2026-12-30 14:55 UTC? That is not normal"},
		},
		"less time left than the timeout (AC-4)": {
			now: utc(30, 14, 35, 0), deadline: utc(30, 14, 50, 0), timeout: 20 * time.Minute,
			want:    []string{"Started 2026-12-30 14:35 UTC.", "stops it at 2026-12-30 14:50 UTC"},
			notWant: []string{limit},
		},
		"as much time left as the timeout": {
			now: utc(30, 14, 10, 0), deadline: utc(30, 14, 50, 0), timeout: 40 * time.Minute,
			want: []string{"Started 2026-12-30 14:10 UTC."}, notWant: []string{limit},
		},
		"the deadline has passed": {
			now: utc(30, 14, 51, 0), deadline: utc(30, 14, 50, 0), timeout: 40 * time.Minute,
			want: []string{"Started 2026-12-30 14:51 UTC."}, notWant: []string{limit},
		},
		"seconds and midnight (AC-9)": {
			now: utc(30, 23, 40, 30), deadline: utc(31, 0, 20, 30), timeout: 90 * time.Second,
			want: []string{"Started 2026-12-30 23:40 UTC.", "stops it at 2026-12-31 00:21 UTC", limit + " 2 min at most.",
				"Still active after 2026-12-31 00:26 UTC?"},
		},
		"a clock in another zone": {
			now: utc(30, 14, 5, 0).In(time.FixedZone("CET", 3600)), deadline: utc(30, 14, 50, 0), timeout: 40 * time.Minute,
			want: []string{"Started 2026-12-30 14:05 UTC."},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			mem, svc := setup(t, nil)
			svc.Now, svc.Deadline = func() time.Time { return tc.now }, tc.deadline
			body := postedClaim(t, svc, mem, "implementer", tc.timeout)
			mustContain(t, "claim", body, tc.want...)
			mustNotContain(t, "claim", body, tc.notWant...)
		})
	}
}

// AC-4, FR-8: two agents of one job give their own start and call limit, and the same deadline.
func TestEachRunOfAJobGivesItsOwnTimes(t *testing.T) {
	mem, svc := setup(t, nil)
	now := utc(30, 14, 5, 0)
	svc.Now, svc.Deadline = func() time.Time { return now }, utc(30, 14, 50, 0)
	first := postedClaim(t, svc, mem, "implementer", 40*time.Minute)
	now = utc(30, 14, 35, 0)
	second := postedClaim(t, svc, mem, "reviewer", 20*time.Minute)

	mustContain(t, "first claim", first, "Started 2026-12-30 14:05 UTC.", "stops it at 2026-12-30 14:50 UTC", "after 40 min at most")
	mustContain(t, "second claim", second, "Started 2026-12-30 14:35 UTC.", "stops it at 2026-12-30 14:50 UTC")
	mustNotContain(t, "second claim", second, "Each call of the agent", "14:05")
}

// AC-5, FR-9: without a job deadline the claim is as it was.
func TestAClaimWithoutADeadlineHasNoTimes(t *testing.T) {
	mem, svc := setup(t, nil)
	got := postedClaim(t, svc, mem, "implementer", 40*time.Minute)
	want := "⏳ The `implementer` agent is working on this ticket. This comment will be replaced by its report. [Run log](https://git/run/1)\n\n" +
		svc.placeholderLine(agent.Agent{Name: "implementer", Model: "m"}) + "\n\n" + runTag("implementer", 1, 1)
	if got != want {
		t.Errorf("claim = %q, want %q", got, want)
	}
}

// runningClaims are the "⏳" claims that name an agent, in the conversation of an issue and on its lines.
func runningClaims(t *testing.T, mem *forge.Memory, number int64) []string {
	t.Helper()
	lines, err := mem.ListLineComments(context.Background(), number)
	if err != nil {
		t.Fatal(err)
	}
	bodies := append([]string(nil), mem.Comments[number]...)
	for _, l := range lines {
		bodies = append(bodies, l.Body)
	}
	var out []string
	for _, b := range bodies {
		if strings.Contains(b, claimPrefix+" ") && strings.Contains(b, "agent") && strings.Contains(b, "[Run log](") {
			out = append(out, b)
		}
	}
	return out
}

// mustHoldCommandTimes checks the one claim of a command's run at jobStart (FR-6).
func mustHoldCommandTimes(t *testing.T, claims []string, verb string) {
	t.Helper()
	if len(claims) != 1 {
		t.Fatalf("%d claims while the agent ran, want 1: %q", len(claims), claims)
	}
	mustContain(t, "claim", claims[0], "Started 2026-01-02 10:00 UTC.", "stops it at 2026-01-02 10:50 UTC at the latest",
		"Still active after 2026-01-02 10:55 UTC?", "cancel the run on its page",
		"Then post `/ai "+verb+"` again once the ticket no longer has `ai/working`.")
	mustNotContain(t, "claim", claims[0], "/ai retry", "starts it again")
}

// AC-3: the claims of an `/ai ask`, on an issue and on a line.
func TestTheClaimOfAnAskSaysWhenItStops(t *testing.T) {
	tests := map[string]struct{ line, threads bool }{
		"on a ticket":                 {},
		"on a line, in its thread":    {line: true, threads: true},
		"on a line, the conversation": {line: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			var (
				mem    *forge.Memory
				number int64
				claims []string
			)
			runner := &afterRunner{Runner: &fakeRunner{res: agent.Result{Text: "Because."}}, after: func() { claims = runningClaims(t, mem, number) }}
			var svc *Service
			if tc.line {
				mem, svc, number = linePull(t, runner, tc.threads)
				addLine(mem, number, "dev", "/ai ask why?")
			} else {
				mem, svc = setup(t, runner)
				number = 7
				mem.AddComment(number, "dev", "/ai ask why?")
			}
			withJobDeadline(svc)
			handle(t, svc, number)
			mustHoldCommandTimes(t, claims, "ask")
		})
	}
}

// AC-3: an `/ai ask` run again after the usage limit gives the times of the new run.
func TestTheClaimOfAResumedAskSaysWhenItStops(t *testing.T) {
	ctx := context.Background()
	var (
		mem    *forge.Memory
		claims []string
	)
	limited := &limitRunner{steps: []limitStep{
		{err: limitAt("assistant")},
		{res: agent.Result{Text: "Two things are left."}},
	}}
	runner := &afterRunner{Runner: limited, after: func() { claims = runningClaims(t, mem, 7) }}
	mem, svc, c := askEnv(t, runner, labelNeedsInput)
	mem.AddComment(7, "dev", "/ai ask what is left?")
	handle(t, svc, 7)
	c.now = at(17, 0)
	if woke, err := WakeDeferred(ctx, mem, "ai-bot", c.now, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil || woke != 1 {
		t.Fatalf("WakeDeferred = %d, %v", woke, err)
	}
	job := *svc
	job.gateRead, job.gateUntil, job.undeferred = false, time.Time{}, nil
	job.Deadline, job.JobTimeout = at(17, 50), 55*time.Minute
	claims = nil
	handle(t, &job, 7)

	if len(claims) != 1 {
		t.Fatalf("%d claims while the agent ran, want 1: %q", len(claims), claims)
	}
	mustContain(t, "claim", claims[0], "The usage limit has reset", "Started 2026-12-24 17:00 UTC.", "stops it at 2026-12-24 17:50 UTC",
		"Still active after 2026-12-24 17:55 UTC?", "Then post `/ai ask` again once the ticket no longer has `ai/working`.")
}

// AC-3: the claim of `/ai resolve-conflicts`.
func TestTheClaimOfResolveConflictsSaysWhenItStops(t *testing.T) {
	e := newResolveEnv(t, "status/in-review", &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}})
	var claims []string
	e.hooked(func() { claims = runningClaims(t, e.mem, 5) }, agent.Result{Text: resolution})
	withJobDeadline(e.svc)
	e.command(t, 5, "")
	mustHoldCommandTimes(t, claims, "resolve-conflicts")
}

// AC-2, AC-7, AC-8: the claim of a state's run is read as before, and the run started again after a
// loss gives its own times.
func TestAStateClaimWithTimesIsReadAsAClaim(t *testing.T) {
	ctx := context.Background()
	e := newLostEnv(t)
	now := utc(30, 14, 5, 0)
	e.svc.Now = func() time.Time { return now }
	e.svc.Deadline, e.svc.JobTimeout = utc(30, 14, 50, 0), 55*time.Minute
	e.svc.RunURL = "https://git/homelab/ai-harness/actions/runs/12"
	a, err := e.svc.Agents.Agent("implementer")
	if err != nil {
		t.Fatal(err)
	}
	if _, won, err := e.svc.claimRun(ctx, 4, a, e.entry, 1); err != nil || !won {
		t.Fatalf("claimRun = %t, %v", won, err)
	}
	claim := lastComment(e.mem, 4)
	mustContain(t, "claim", claim, "cancel the run on its page", "starts it again once, or marks it failed and names the next step")
	mustNotContain(t, "claim", claim, "/ai retry")

	if run, ok, err := usage.Read(claim); err != nil || ok || run.CostUSD != 0 || usage.Failure(claim) {
		t.Errorf("usage.Read = %+v, %t, %v; failure %t: want no run, no failure", run, ok, err, usage.Failure(claim))
	}

	addLabel(t, e.mem, 4, labelWorking)
	e.mem.SetRun(failed(12))
	got, err := e.sweep().Run(ctx, now, 70*time.Minute)
	if err != nil || got != (SweepResult{LostRerun: 1}) {
		t.Fatalf("sweep = %+v, %v", got, err)
	}

	now = utc(30, 15, 20, 0)
	e.svc.Deadline = utc(30, 16, 5, 0)
	var claims []string
	e.svc.Runner = &afterRunner{Runner: e.run, after: func() { claims = runningClaims(t, e.mem, 4) }}
	if ran, err := e.svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if len(claims) != 1 {
		t.Fatalf("%d claims while the agent ran, want 1: %q", len(claims), claims)
	}
	mustContain(t, "new claim", claims[0], "Started 2026-12-30 15:20 UTC.", "stops it at 2026-12-30 16:05 UTC")
}

// writeCounter counts the calls a state run makes on its ticket.
type writeCounter struct {
	*forge.Memory
	calls map[string]int
}

func (f writeCounter) Comment(ctx context.Context, n int64, body string) (forge.Comment, error) {
	f.calls["Comment"]++
	return f.Memory.Comment(ctx, n, body)
}

func (f writeCounter) EditComment(ctx context.Context, id int64, body string) error {
	f.calls["EditComment"]++
	return f.Memory.EditComment(ctx, id, body)
}

func (f writeCounter) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	f.calls["ListComments"]++
	return f.Memory.ListComments(ctx, n)
}

func (f writeCounter) GetIssue(ctx context.Context, n int64) (forge.Issue, error) {
	f.calls["GetIssue"]++
	return f.Memory.GetIssue(ctx, n)
}

// AC-10, NFR-1: from the claim to the report, the times add no call.
func TestTheTimesAddNoCallToThePlatform(t *testing.T) {
	calls := func(deadline bool) map[string]int {
		runner := &scriptRunner{replies: []agent.Result{{Text: implementerReport}}}
		mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"x.go"}}}, nil)
		if deadline {
			withJobDeadline(svc)
		}
		counter := writeCounter{Memory: mem, calls: map[string]int{}}
		svc.T = counter
		if ran, err := svc.RunState(context.Background(), 4); err != nil || !ran {
			t.Fatalf("RunState = %t, %v", ran, err)
		}
		return counter.calls
	}
	without, with := calls(false), calls(true)
	for _, name := range []string{"Comment", "EditComment", "ListComments", "GetIssue"} {
		if with[name] != without[name] {
			t.Errorf("%s: %d calls with a deadline, %d without", name, with[name], without[name])
		}
	}
}
