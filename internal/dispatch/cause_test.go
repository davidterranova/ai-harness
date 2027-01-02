package dispatch

import (
	"context"
	"fmt"
	"syscall"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// TestCauseOf: each error the engine tells apart maps to its cause, wrapped or not, and the job
// deadline wins (FR-1).
func TestCauseOf(t *testing.T) {
	turns := &agent.TurnLimitError{Agent: "implementer"}
	tests := map[string]struct {
		err  error
		want usage.Cause
	}{
		"the job deadline":           {&jobDeadlineError{timeout: time.Hour}, usage.CauseJobDeadline},
		"a wrapped job deadline":     {fmt.Errorf("check: %w", &jobDeadlineError{}), usage.CauseJobDeadline},
		"the turn limit":             {turns, usage.CauseTurnLimit},
		"the turn limit not resumed": {notResumed(turns, "no session"), usage.CauseTurnLimit},
		"the turn limit again":       {&turnLimitAgainError{agent: "implementer", err: turns}, usage.CauseTurnLimit},
		"the agent's timeout":        {&agent.TimeoutError{Agent: "implementer", Timeout: time.Minute}, usage.CauseTimeout},
		"a stall":                    {&agent.StalledError{Agent: "implementer"}, usage.CauseStalled},
		"an agent that cannot start": {&agent.StartError{Reason: "too large"}, usage.CauseCannotStart},
		"an E2BIG":                   {fmt.Errorf("exec: %w", syscall.E2BIG), usage.CauseCannotStart},
		"a check that still fails":   {&checksError{msg: "the check `make test` still fails"}, usage.CauseChecks},
		"no report":                  {&reportError{"no COMMIT"}, usage.CauseReport},
		"an unusable report":         {&unusableError{problems: []string{"no findings"}}, usage.CauseReport},
		"a usage limit":              {&agent.UsageLimitError{}, usage.CauseOther},
		"anything else":              {errorString("boom"), usage.CauseOther},
		"no error":                   {nil, usage.CauseOther},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := causeOf(tc.err); got != tc.want {
				t.Errorf("causeOf(%v) = %q, want %q", tc.err, got, tc.want)
			}
		})
	}
}

// TestAFailedStateRunRecordsItsCause: the record of a state run that failed carries the cause of its
// error, and a paused run's has none (FR-1, AC-1, AC-8).
func TestAFailedStateRunRecordsItsCause(t *testing.T) {
	failing := func(context.Context, string, string) (string, error) { return "FAIL", errorString("exit status 1") }
	report := agent.Result{Text: implementerReport, CostUSD: 0.1}
	tests := map[string]struct {
		runner agent.Runner
		work   *fakeWork
		checks CheckRunner
		want   usage.Cause
	}{
		"the turn limit":      {&fakeRunner{err: &agent.TurnLimitError{Agent: "implementer"}}, &fakeWork{}, nil, usage.CauseTurnLimit},
		"the agent's timeout": {&fakeRunner{err: &agent.TimeoutError{Agent: "implementer", Timeout: time.Minute}}, &fakeWork{}, nil, usage.CauseTimeout},
		"cannot start":        {&fakeRunner{err: &agent.StartError{Reason: "too large"}}, &fakeWork{}, nil, usage.CauseCannotStart},
		"a failing check": {&scriptRunner{replies: []agent.Result{report, report, report, report}},
			&fakeWork{changed: [][]string{{"x.go"}, {"x.go"}, {"x.go"}, {"x.go"}}}, failing, usage.CauseChecks},
		"no change and no question": {&scriptRunner{replies: []agent.Result{{Text: "nothing to do"}}}, &fakeWork{changed: [][]string{{}}}, nil, usage.CauseReport},
		"another error":             {&fakeRunner{err: errorString("boom")}, &fakeWork{}, nil, usage.CauseOther},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			mem, svc := workSetup(t, tc.runner, tc.work, tc.checks)
			if _, err := svc.RunState(context.Background(), 4); err != nil {
				t.Fatal(err)
			}
			if rec := recordOf(t, lastComment(mem, 4)); rec.Outcome != usage.Failed || rec.Cause != tc.want {
				t.Errorf("record %s %q, want failed %q:\n%s", rec.Outcome, rec.Cause, tc.want, lastComment(mem, 4))
			}
		})
	}
	t.Run("a paused run", func(t *testing.T) {
		runner := &hookRunner{scriptRunner: scriptRunner{replies: []agent.Result{report}}}
		mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"x.go"}}}, nil)
		runner.before = func() { addLabel(t, mem, 4, "ai/paused") }
		if _, err := svc.RunState(context.Background(), 4); err != nil {
			t.Fatal(err)
		}
		if rec := recordOf(t, lastComment(mem, 4)); rec.Outcome != usage.OK || rec.Cause != "" {
			t.Errorf("record %s %q, want ok without a cause", rec.Outcome, rec.Cause)
		}
	})
}

// TestAFailedAskRecordsItsCause: the record of an `/ai ask` that failed, in the conversation and on a
// diff line, carries the cause of its error (FR-1, AC-1).
func TestAFailedAskRecordsItsCause(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want usage.Cause
	}{
		"the agent's timeout": {&agent.TimeoutError{Agent: "assistant", Timeout: time.Minute}, usage.CauseTimeout},
		"a stall":             {&agent.StalledError{Agent: "assistant"}, usage.CauseStalled},
		"the turn limit":      {&agent.TurnLimitError{Agent: "assistant"}, usage.CauseTurnLimit},
		"cannot start":        {&agent.StartError{Reason: "too large"}, usage.CauseCannotStart},
		"the job deadline":    {&jobDeadlineError{}, usage.CauseJobDeadline},
		"another error":       {errorString("boom"), usage.CauseOther},
	} {
		t.Run(name+" in the conversation", func(t *testing.T) {
			mem, svc := setup(t, &fakeRunner{err: tc.err})
			mem.AddComment(7, "dev", "/ai ask what?")
			if _, err := svc.HandleIssue(context.Background(), 7); err != nil {
				t.Fatal(err)
			}
			if rec := recordOf(t, lastComment(mem, 7)); rec.Outcome != usage.Failed || rec.Cause != tc.want {
				t.Errorf("record %s %q, want failed %q", rec.Outcome, rec.Cause, tc.want)
			}
		})
		t.Run(name+" on a line", func(t *testing.T) {
			mem, svc, pr := linePull(t, &fakeRunner{err: tc.err}, true)
			addLine(mem, pr, "dev", "/ai ask why?")
			handle(t, svc, pr)
			lines, _ := mem.ListLineComments(context.Background(), pr)
			if len(lines) != 2 {
				t.Fatalf("line comments = %+v", lines)
			}
			if rec := recordOf(t, lines[1].Body); rec.Outcome != usage.Failed || rec.Cause != tc.want {
				t.Errorf("record %s %q, want failed %q", rec.Outcome, rec.Cause, tc.want)
			}
		})
	}
}

// TestEveryRecordOfAResumedRunCarriesItsCause: the run's own record and each resumed segment's carry
// the same cause, and a deferred run's records none (FR-2, EC-2, EC-3).
func TestEveryRecordOfAResumedRunCarriesItsCause(t *testing.T) {
	a := agent.Agent{Name: "implementer", Model: "m"}
	u := runUsage{id: "7-c3"}.failedWith(nil, &turnLimitAgainError{agent: "implementer", err: &agent.TurnLimitError{}})
	body := botService().closing(u, a, twoSegments(), usage.Failed)
	runs, err := usage.ReadAll(body)
	if err != nil || len(runs) < 2 {
		t.Fatalf("ReadAll = %+v, %v; want the run's record and its segments'", runs, err)
	}
	for _, run := range runs {
		if run.Record.Cause != usage.CauseTurnLimit || run.Cause != usage.CauseTurnLimit {
			t.Errorf("record %s has the cause %q, want turn_limit", run.Record.RunID, run.Record.Cause)
		}
	}
	deferred := botService().closingUntil(u, a, twoSegments(), usage.Failed, time.Now())
	runs, _ = usage.ReadAll(deferred)
	for _, run := range runs {
		if run.Record.Cause != "" {
			t.Errorf("deferred record %s has the cause %q", run.Record.RunID, run.Record.Cause)
		}
	}
}
