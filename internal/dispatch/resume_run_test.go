package dispatch

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

// AC-4 to AC-9: the second attempt of resolveAndCheck resumes the first call's session after each kind
// of failure, with only the follow-up (and the kept-CI note) as its task; without a session, or when the
// resume fails, it runs cold with the same task.
func TestTheSecondAttemptResumesTheSession(t *testing.T) {
	ciNote := "Note: the engine took your changes to `.github/workflows/ci.yaml` out of the working tree"
	tests := []struct {
		name    string
		steps   []runStep
		work    *fakeWork
		merge   gitops.MergeResult
		checks  CheckRunner
		resumes []string // the Resume of each request
		task    string   // what the second request's task starts with
		ci      bool     // the second task holds the kept-CI note
		log     string
	}{
		{
			name:  "AC-4, AC-5: a failed check, with a kept CI change",
			steps: []runStep{finished(implementerReport, sess1, 5, 1), finished(implementerReport, sess1, 3, 1)},
			work:  &fakeWork{changed: [][]string{{".github/workflows/ci.yaml", "x.go"}, {"x.go"}}}, checks: checksFailing(1),
			resumes: []string{"", sess1}, task: "The project check `go test ./...` failed on your change", ci: true,
			log: `msg="agent session resumed" issue=4 agent=implementer session=` + sess1 + ` reason=check_retry`,
		},
		{
			name:  "AC-6: conflict markers left",
			steps: []runStep{finished(implementerReport, sess1, 5, 1), finished(implementerReport, sess1, 3, 1)},
			work:  &fakeWork{changed: [][]string{{"a.go"}}, markers: []string{"a.go"}}, merge: gitops.MergeResult{Conflicts: []string{"a.go"}},
			resumes: []string{"", sess1}, task: "These files still hold conflict markers",
		},
		{
			name:    "AC-7: no COMMIT: line",
			steps:   []runStep{finished("Done, no report.", sess1, 5, 1), finished(implementerReport, sess1, 3, 1)},
			work:    &fakeWork{changed: [][]string{{"x.go"}}},
			resumes: []string{"", sess1}, task: "Your last message has no `COMMIT:` line",
		},
		{
			name:  "AC-8, AC-10, EC-9: no session id",
			steps: []runStep{finished(implementerReport, "", 5, 1), finished(implementerReport, "", 3, 1)},
			work:  &fakeWork{changed: [][]string{{"x.go"}}}, checks: checksFailing(1),
			resumes: []string{"", ""}, task: "The project check `go test ./...` failed on your change",
			log: `msg="agent session not resumed" issue=4 agent=implementer reason="the stream gave no session id"`,
		},
		{
			name:  "AC-9, AC-10, EC-10: the resume fails",
			steps: []runStep{finished(implementerReport, sess1, 5, 1), resumeFails("implementer", 0.02), finished(implementerReport, sess2, 3, 1)},
			work:  &fakeWork{changed: [][]string{{"x.go"}}}, checks: checksFailing(1),
			resumes: []string{"", sess1, ""}, task: "The project check `go test ./...` failed on your change",
			log: `msg="agent session not resumed" issue=4 agent=implementer reason="the resume failed"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &stepRunner{steps: tt.steps}
			mem, svc := workSetup(t, runner, tt.work, tt.checks)
			var logs bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
			is, _ := mem.GetIssue(context.Background(), 4)
			a, err := svc.Agents.Agent("implementer")
			if err != nil {
				t.Fatal(err)
			}
			r := &stateRun{s: svc, is: is, agent: a}
			out, err := r.resolveAndCheck(context.Background(), fixedTask("task", "Implement issue #4."), tt.merge, true)
			if err != nil || out.text != implementerReport {
				t.Fatalf("resolveAndCheck = %+v, %v", out, err)
			}
			if len(runner.reqs) != len(tt.resumes) {
				t.Fatalf("%d calls, want %d", len(runner.reqs), len(tt.resumes))
			}
			for i, req := range runner.reqs {
				if req.Resume != tt.resumes[i] || req.MaxTurns != 0 || req.Dir != "/w" {
					t.Errorf("request %d: resume %q, max turns %d, dir %q; want resume %q", i, req.Resume, req.MaxTurns, req.Dir, tt.resumes[i])
				}
			}
			second := runner.reqs[1].Task
			if !strings.HasPrefix(second, tt.task) || strings.Contains(second, "Implement issue") || strings.Contains(second, ciNote) != tt.ci {
				t.Errorf("second task:\n%s", second)
			}
			if last := runner.reqs[len(runner.reqs)-1].Task; last != second {
				t.Errorf("the cold run's task differs from the resume's:\n%s", last)
			}
			if !strings.Contains(logs.String(), tt.log) {
				t.Errorf("the log misses %s:\n%s", tt.log, logs.String())
			}
		})
	}
}

// AC-12, AC-21 to AC-26, AC-37, FR-11: the turn-limit resume in an implementer's state run.
func TestAnImplementerRunResumesAfterItsTurnLimit(t *testing.T) {
	tests := []struct {
		name    string
		steps   []runStep
		checks  CheckRunner
		work    *fakeWork
		resumes []string // the Resume of each request
		turns   []int    // the MaxTurns of each request
		pushed  bool
		report  []string
		records []string // the resume kind of each record of the report
	}{
		{
			name:    "AC-12, AC-37: the resumed segment finishes, and its CI change is handed over",
			steps:   []runStep{atTurnLimit("implementer", sess1, 5, 1), finished(implementerReport, sess1, 3, 0.5)},
			work:    &fakeWork{changed: [][]string{{".github/workflows/ci.yaml", "x.go"}}},
			resumes: []string{"", sess1}, turns: []int{0, 3}, pushed: true,
			report: []string{"✅", "resumed ×1"}, records: []string{"", "turn_limit"},
		},
		{
			name:    "AC-21, AC-22: the resumed segment stops at its limit too",
			steps:   []runStep{atTurnLimit("implementer", sess1, 5, 1), atTurnLimit("implementer", sess1, 3, 0.5)},
			resumes: []string{"", sess1}, turns: []int{0, 3},
			report:  []string{"agent stopped: agent implementer stopped: error_max_turns again after one resume (segment 1: 5 turns, $1.00; segment 2: 3 turns, $0.50)"},
			records: []string{"", "turn_limit"},
		},
		{
			name:    "AC-23, EC-4: the resumed segment asks a question",
			steps:   []runStep{atTurnLimit("implementer", sess1, 5, 1), finished("I found two ways.\n\nNEEDS_INPUT: which one?", sess1, 3, 0.5)},
			resumes: []string{"", sess1}, turns: []int{0, 3},
			report: []string{"needs an answer", "which one?"}, records: []string{"", "turn_limit"},
		},
		{
			name: "AC-24, EC-12: the check retry reaches the limit and is resumed once",
			steps: []runStep{finished(implementerReport, sess1, 5, 1), atTurnLimit("implementer", sess1, 5, 1),
				finished(implementerReport, sess1, 3, 0.5)},
			checks: checksFailing(1), resumes: []string{"", sess1, sess1}, turns: []int{0, 0, 3}, pushed: true,
			report: []string{"✅", "resumed ×2"}, records: []string{"", "check_retry", "turn_limit"},
		},
		{
			name: "AC-25: a run that used its resume fails at the next limit",
			steps: []runStep{atTurnLimit("implementer", sess1, 5, 1), finished(implementerReport, sess1, 3, 0.5),
				atTurnLimit("implementer", sess1, 5, 1)},
			checks: checksFailing(1), resumes: []string{"", sess1, sess1}, turns: []int{0, 3, 0},
			report:  []string{"error_max_turns again after one resume (segment 1: 5 turns, $1.00; segment 2: 3 turns, $0.50; segment 3: 5 turns, $1.00)"},
			records: []string{"", "turn_limit", "check_retry"},
		},
		{
			name: "AC-26, EC-13: after a resumed segment, a failed check resumes its session as the second attempt",
			steps: []runStep{atTurnLimit("implementer", sess1, 5, 1), finished(implementerReport, sess2, 3, 0.5),
				finished(implementerReport, sess2, 2, 0.5)},
			checks: checksFailing(2), resumes: []string{"", sess1, sess2}, turns: []int{0, 3, 0},
			report:  []string{"still fails after 2 attempts"},
			records: []string{"", "turn_limit", "check_retry"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &stepRunner{steps: tt.steps}
			work := tt.work
			if work == nil {
				work = &fakeWork{changed: [][]string{{"x.go"}}}
			}
			mem, svc := workSetup(t, runner, work, tt.checks)
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if len(runner.reqs) != len(tt.resumes) {
				t.Fatalf("%d calls, want %d", len(runner.reqs), len(tt.resumes))
			}
			for i, req := range runner.reqs {
				if req.Resume != tt.resumes[i] || req.MaxTurns != tt.turns[i] {
					t.Errorf("request %d: resume %q, max turns %d; want %q, %d", i, req.Resume, req.MaxTurns, tt.resumes[i], tt.turns[i])
				}
				// #423 AC-4, AC-18, FR-4: every call, each resume included, carries the Stop hook with the
				// engine's checks; the runner here ignores it, as a CLI with disableAllHooks does, and the
				// engine checks, retries and reports as before.
				if h := req.StopHook; h == nil || h.Mode != agent.HookChecks || !slices.Equal(h.Checks, []string{"go test ./..."}) {
					t.Errorf("request %d: stop hook %+v, want checks mode with go test ./...", i, h)
				}
			}
			if pushed := len(work.pushed) > 0; pushed != tt.pushed {
				t.Errorf("pushed %v, want pushed %t", work.pushed, tt.pushed)
			}
			report := lastComment(mem, 4)
			for _, want := range tt.report {
				if !strings.Contains(report, want) {
					t.Errorf("report misses %q:\n%s", want, report)
				}
			}
			recs := usageRecordsOf(t, report)
			if len(recs) != len(tt.records) {
				t.Fatalf("%d records, want %d:\n%s", len(recs), len(tt.records), report)
			}
			for i, rec := range recs {
				if rec.Resume != tt.records[i] {
					t.Errorf("record %d resume %q, want %q", i, rec.Resume, tt.records[i])
				}
			}
			if tt.work != nil && (len(work.restored) == 0 || len(mem.Pulls) != 1 || !strings.Contains(mem.Pulls[0].Body, "diff --git a/.github/workflows/ci.yaml")) {
				t.Errorf("the CI change is not handed over: restored %v, pulls %+v", work.restored, mem.Pulls)
			}
		})
	}
}

// AC-17, AC-18, EC-3: a ticket paused during the first segment gets no resume, and the run ends as a
// paused run does.
func TestAPausedStateRunIsNotResumed(t *testing.T) {
	ctx := context.Background()
	runner := &stepRunner{}
	mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"x.go"}}}, nil)
	stop := atTurnLimit("implementer", sess1, 5, 1)
	stop.do = func() {
		if err := mem.AddIssueLabels(ctx, 4, []string{labelPaused}); err != nil {
			t.Fatal(err)
		}
	}
	runner.steps = []runStep{stop}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if len(runner.reqs) != 1 {
		t.Errorf("%d calls, want no resume", len(runner.reqs))
	}
	if c := lastComment(mem, 4); !strings.Contains(c, "was stopped (`ai/paused`)") {
		t.Errorf("report:\n%s", c)
	}
}

// AC-15, AC-16: a state run whose spend reaches the budget at its turn limit gets no resume.
func TestAStateRunOverBudgetIsNotResumed(t *testing.T) {
	ctx := context.Background()
	runner := &stepRunner{steps: []runStep{atTurnLimit("implementer", sess1, 5, 3)}}
	mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"x.go"}}}, nil)
	budget := 2.5
	svc.States.Project.TicketBudgetUSD = &budget
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if len(runner.reqs) != 1 {
		t.Errorf("%d calls, want no resume", len(runner.reqs))
	}
	want := "error_max_turns (not resumed: the agents have spent about $3.00 on this ticket, and its budget is $2.50)"
	if c := lastComment(mem, 4); !strings.Contains(c, want) {
		t.Errorf("report misses %q:\n%s", want, c)
	}
}

// AC-41, AC-42, EC-2: a resumed segment stopped by the usage limit defers the run with a record per
// segment; after the reset, the run starts cold.
func TestADeferredResumedRunStartsColdAfterTheReset(t *testing.T) {
	ctx := context.Background()
	clock := &jobClock{t: jobStart}
	reset := jobStart.Add(time.Hour)
	runner := &stepRunner{steps: []runStep{
		atTurnLimit("implementer", sess1, 5, 1),
		{res: agent.Result{Turns: 2, CostUSD: 0.5}, err: &agent.UsageLimitError{Agent: "implementer", ResetAt: reset}},
		finished(implementerReport, sess2, 4, 1),
	}}
	mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"x.go"}}}, nil)
	svc.Now = clock.now
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	deferral := lastComment(mem, 4)
	recs := usageRecordsOf(t, deferral)
	if !strings.Contains(deferral, "ai-harness:deferred") || len(recs) != 2 || recs[1].Resume != "turn_limit" || !recs[1].DeferredUntil.Equal(reset) {
		t.Fatalf("deferral records %+v:\n%s", recs, deferral)
	}
	clock.t = reset.Add(time.Minute)
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState after the reset = %t, %v", ran, err)
	}
	if len(runner.reqs) != 3 || runner.reqs[2].Resume != "" || runner.reqs[2].MaxTurns != 0 {
		t.Errorf("requests %+v; want a cold run after the reset", runner.reqs)
	}
}

// AC-44, AC-51, EC-7, TD-3: a refiner is resumed at its turn limit, and its report retry resumes the
// first call's session, or runs cold without one.
func TestARefinerResumesItsSession(t *testing.T) {
	report := "SUMMARY: Settled the format.\n\nTICKET:\n" + ticket("v1")
	tests := []struct {
		name    string
		steps   []runStep
		resumes []string
		turns   []int
		retry   bool // the second task is the report retry
	}{
		{"AC-44: at its turn limit", []runStep{atTurnLimit("refiner", sess1, 5, 1), finished(report, sess1, 2, 1)},
			[]string{"", sess1}, []int{0, 3}, false},
		{"AC-51: an unusable report", []runStep{finished("I read the code.", sess1, 5, 1), finished(report, sess1, 2, 1)},
			[]string{"", sess1}, []int{0, 0}, true},
		{"AC-51: an unusable report without a session id", []runStep{finished("I read the code.", "", 5, 1), finished(report, "", 2, 1)},
			[]string{"", ""}, []int{0, 0}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &stepRunner{steps: tt.steps}
			mem, svc := refineSetup(t, runner, &fakeWork{})
			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if len(runner.reqs) != len(tt.resumes) {
				t.Fatalf("%d calls, want %d", len(runner.reqs), len(tt.resumes))
			}
			for i, req := range runner.reqs {
				if req.Resume != tt.resumes[i] || req.MaxTurns != tt.turns[i] {
					t.Errorf("request %d: resume %q, max turns %d; want %q, %d", i, req.Resume, req.MaxTurns, tt.resumes[i], tt.turns[i])
				}
			}
			second := runner.reqs[1].Task
			if isRetry := strings.HasPrefix(second, "Your last message has no `TICKET:` section"); isRetry != tt.retry {
				t.Errorf("second task:\n%s", second)
			}
			if !strings.Contains(body(t, mem, 5), "(v1)") {
				t.Errorf("the ticket is not refined:\n%s", body(t, mem, 5))
			}
		})
	}
}

// AC-47, EC-17, EC-3: `/ai ask` is resumed at its turn limit; on a pull request linked to no ticket
// with no budget check, on a ticket under the ticket's budget and pause.
func TestAnAskIsResumedAtItsTurnLimit(t *testing.T) {
	tests := []struct {
		name   string
		pull   bool
		pause  bool
		calls  int
		answer string
	}{
		{"AC-47: a pull request linked to no ticket", true, false, 2, "Because."},
		{"AC-16: a ticket over its budget", false, false, 1, "(not resumed: the agents have spent about $1.00 on this ticket, and its budget is $0.01)"},
		{"EC-3: a ticket paused during the run", false, true, 1, "could not answer: agent assistant stopped: error_max_turns (not resumed: the ticket is paused)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &stepRunner{}
			mem, svc := setup(t, runner)
			svc.Work = &fakeWork{resumed: true}
			svc.Agents.Claude.TicketBudgetUSD = 0.01
			if tt.pause {
				svc.Agents.Claude.TicketBudgetUSD = 0
			}
			number := int64(7)
			if tt.pull {
				pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "feature/thing", Base: "main", Title: "Add the thing"})
				if err != nil {
					t.Fatal(err)
				}
				number = pr.Number
			}
			stop := atTurnLimit("assistant", sess1, 5, 1)
			if tt.pause {
				stop.do = func() { _ = mem.AddIssueLabels(ctx, 7, []string{labelPaused}) }
			}
			runner.steps = []runStep{stop, finished("Because.", sess1, 2, 0.5)}
			mem.AddComment(number, "dev", "/ai ask why?")
			handle(t, svc, number)
			if len(runner.reqs) != tt.calls {
				t.Fatalf("%d calls, want %d", len(runner.reqs), tt.calls)
			}
			if tt.calls == 2 && (runner.reqs[1].Resume != sess1 || runner.reqs[1].MaxTurns != 3) {
				t.Errorf("resume request = %+v", runner.reqs[1])
			}
			if c := lastComment(mem, number); !strings.Contains(c, tt.answer) {
				t.Errorf("answer misses %q:\n%s", tt.answer, c)
			}
		})
	}
}
