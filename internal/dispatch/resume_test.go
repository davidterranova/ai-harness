package dispatch

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// Session ids of the CLI, as UUIDs.
const (
	sess1 = "11111111-1111-4111-8111-111111111111"
	sess2 = "22222222-2222-4222-8222-222222222222"
)

// runStep is one scripted agent call: what it returns, and what happens during it.
type runStep struct {
	res agent.Result
	err error
	do  func()
}

// stepRunner answers each call with the next step, and records each request.
type stepRunner struct {
	steps []runStep
	reqs  []agent.Request
}

func (r *stepRunner) Run(_ context.Context, req agent.Request) (agent.Result, error) {
	r.reqs = append(r.reqs, req)
	if len(r.reqs) > len(r.steps) {
		return agent.Result{}, errors.New("unexpected run")
	}
	s := r.steps[len(r.reqs)-1]
	if s.do != nil {
		s.do()
	}
	return s.res, s.err
}

// finished is a call that ends with text.
func finished(text, session string, turns int, cost float64) runStep {
	return runStep{res: agent.Result{Text: text, SessionID: session, Turns: turns, CostUSD: cost}}
}

// atTurnLimit is a call that stops at its turn limit, as the CLI reports it.
func atTurnLimit(name, session string, turns int, cost float64) runStep {
	res := agent.Result{Text: "error_max_turns", SessionID: session, Turns: turns, CostUSD: cost, IsError: true}
	return runStep{res: res, err: &agent.TurnLimitError{Agent: name, Result: res}}
}

// resumeFails is a resume of an unknown session (TD-5), with what it cost.
func resumeFails(name string, cost float64) runStep {
	return runStep{res: agent.Result{IsError: true, CostUSD: cost}, err: &agent.ResumeError{Agent: name, Reason: "No conversation found with session ID: <session>"}}
}

func TestRunAgentResumesOnceAfterTheTurnLimit(t *testing.T) {
	type env struct {
		svc   *Service
		clock *jobClock
	}
	at := func(e *env, d time.Duration) func() { return func() { e.clock.t = jobStart.Add(d) } }
	tests := []struct {
		name     string
		maxTurns int
		gate     *resumeGate
		resume   string
		deadline bool          // the job has a deadline, 50 minutes after jobStart
		start    time.Duration // the clock when the run starts, after jobStart
		steps    func(e *env) []runStep
		check    func(t *testing.T, res agent.Result, err error, reqs []agent.Request)
	}{
		{
			name: "AC-11, AC-12: resumed at 80 turns with 40 and TD-6's message", maxTurns: 80,
			steps: func(*env) []runStep {
				return []runStep{atTurnLimit("implementer", sess1, 80, 8.55), finished("Finished.", sess1, 40, 2.10)}
			},
			check: func(t *testing.T, res agent.Result, err error, reqs []agent.Request) {
				if err != nil || len(reqs) != 2 {
					t.Fatalf("err %v, %d calls", err, len(reqs))
				}
				r := reqs[1]
				if r.Resume != sess1 || r.MaxTurns != 40 || r.Dir != "/w" || r.Task != turnLimitMessage(40)+limitsHeading+"- Turns: 40.\n" {
					t.Errorf("resume request = %+v", r)
				}
				if !strings.Contains(r.Task, "You have 40 more turns") || !strings.Contains(r.Task, "cannot finish in 40 turns") {
					t.Errorf("message = %q", r.Task)
				}
				if res.Text != "Finished." || res.Turns != 120 || !near(res.CostUSD, 10.65) || len(res.Segments) != 1 ||
					res.Segments[0].Resume != agent.ResumeTurnLimit || res.Segments[0].Turns != 40 {
					t.Errorf("result = %+v", res)
				}
			},
		},
		{
			name: "FR-6: 120 turns give 60", maxTurns: 120,
			steps: func(*env) []runStep {
				return []runStep{atTurnLimit("implementer", sess1, 120, 1), finished("Done.", sess1, 3, 1)}
			},
			check: func(t *testing.T, _ agent.Result, err error, reqs []agent.Request) {
				if err != nil || len(reqs) != 2 || reqs[1].MaxTurns != 60 {
					t.Errorf("err %v, requests %+v", err, reqs)
				}
			},
		},
		{
			name: "AC-46, EC-15: max_turns 1 gives 1", maxTurns: 1,
			steps: func(*env) []runStep {
				return []runStep{atTurnLimit("implementer", sess1, 1, 1), finished("Done.", sess1, 1, 1)}
			},
			check: func(t *testing.T, _ agent.Result, err error, reqs []agent.Request) {
				if err != nil || len(reqs) != 2 || reqs[1].MaxTurns != 1 || reqs[1].Task != turnLimitMessage(1)+limitsHeading+"- Turns: 1.\n" {
					t.Errorf("err %v, requests %+v", err, reqs)
				}
			},
		},
		{
			name: "AC-19, EC-9: no session id", maxTurns: 80,
			steps: func(*env) []runStep { return []runStep{atTurnLimit("implementer", "", 80, 1)} },
			check: func(t *testing.T, _ agent.Result, err error, reqs []agent.Request) {
				wantStop(t, err, reqs, 1, "agent implementer stopped: error_max_turns (not resumed: the stream gave no session id)")
			},
		},
		{
			name: "AC-13, AC-14: the deadline passed during the call", maxTurns: 80, deadline: true,
			steps: func(e *env) []runStep {
				s := atTurnLimit("implementer", sess1, 80, 1)
				s.do = at(e, 51*time.Minute)
				return []runStep{s}
			},
			check: func(t *testing.T, _ agent.Result, err error, reqs []agent.Request) {
				var jd *jobDeadlineError
				if !errors.As(err, &jd) || len(reqs) != 1 {
					t.Errorf("err %v, %d calls; want a job-deadline stop and no resume", err, len(reqs))
				}
			},
		},
		{
			name: "AC-13, AC-14, TD-2: 4 minutes left", maxTurns: 80, deadline: true,
			steps: func(e *env) []runStep {
				s := atTurnLimit("implementer", sess1, 80, 1)
				s.do = at(e, 46*time.Minute)
				return []runStep{s}
			},
			check: func(t *testing.T, _ agent.Result, err error, reqs []agent.Request) {
				wantStop(t, err, reqs, 1, "agent implementer stopped: error_max_turns (not resumed: the turn-limit resume needs 5m0s before the job deadline, and 4m0s is left)")
			},
		},
		{
			name: "TD-2: 5 minutes left is enough", maxTurns: 80, deadline: true,
			steps: func(e *env) []runStep {
				s := atTurnLimit("implementer", sess1, 80, 1)
				s.do = at(e, 45*time.Minute)
				return []runStep{s, finished("Done.", sess1, 3, 1)}
			},
			check: func(t *testing.T, _ agent.Result, err error, reqs []agent.Request) {
				if err != nil || len(reqs) != 2 {
					t.Errorf("err %v, %d calls; want a resume", err, len(reqs))
				}
			},
		},
		{
			name: "AC-15, AC-16: the spend reaches the budget", maxTurns: 80,
			gate:  &resumeGate{budget: func(context.Context) (float64, float64, error) { return 10, 2, nil }},
			steps: func(*env) []runStep { return []runStep{atTurnLimit("implementer", sess1, 80, 8.55)} },
			check: func(t *testing.T, _ agent.Result, err error, reqs []agent.Request) {
				wantStop(t, err, reqs, 1, "agent implementer stopped: error_max_turns (not resumed: the agents have spent about $10.55 on this ticket, and its budget is $10.00)")
			},
		},
		{
			name: "FR-7: below the budget", maxTurns: 80,
			gate: &resumeGate{budget: func(context.Context) (float64, float64, error) { return 20, 2, nil }},
			steps: func(*env) []runStep {
				return []runStep{atTurnLimit("implementer", sess1, 80, 8.55), finished("Done.", sess1, 3, 1)}
			},
			check: func(t *testing.T, _ agent.Result, err error, reqs []agent.Request) {
				if err != nil || len(reqs) != 2 {
					t.Errorf("err %v, %d calls; want a resume", err, len(reqs))
				}
			},
		},
		{
			name: "EC-3: a command's paused ticket", maxTurns: 80,
			gate:  &resumeGate{paused: func(context.Context) (bool, error) { return true, nil }},
			steps: func(*env) []runStep { return []runStep{atTurnLimit("assistant", sess1, 80, 1)} },
			check: func(t *testing.T, _ agent.Result, err error, reqs []agent.Request) {
				wantStop(t, err, reqs, 1, "agent assistant stopped: error_max_turns (not resumed: the ticket is paused)")
			},
		},
		{
			name: "AC-17: a state run's paused ticket stops the run", maxTurns: 80,
			gate:  &resumeGate{paused: func(context.Context) (bool, error) { return true, nil }, pauseStops: true},
			steps: func(*env) []runStep { return []runStep{atTurnLimit("implementer", sess1, 80, 1)} },
			check: func(t *testing.T, _ agent.Result, err error, reqs []agent.Request) {
				if !errors.Is(err, errStopped) || len(reqs) != 1 {
					t.Errorf("err %v, %d calls; want errStopped and no resume", err, len(reqs))
				}
			},
		},
		{
			name: "AC-20, AC-48, EC-10: the resume fails, and its cost counts", maxTurns: 80,
			steps: func(*env) []runStep {
				return []runStep{atTurnLimit("implementer", sess1, 80, 8.55), resumeFails("implementer", 0.02)}
			},
			check: func(t *testing.T, res agent.Result, err error, reqs []agent.Request) {
				wantStop(t, err, reqs, 2, "agent implementer stopped: error_max_turns (not resumed: the resume failed)")
				if !near(res.CostUSD, 8.57) || len(res.Segments) != 0 {
					t.Errorf("result = %+v; want both costs and no segment", res)
				}
			},
		},
		{
			name: "AC-21, EC-1: the resumed segment also stops", maxTurns: 80,
			steps: func(*env) []runStep {
				return []runStep{atTurnLimit("implementer", sess1, 80, 8.55), atTurnLimit("implementer", sess1, 40, 2.10)}
			},
			check: func(t *testing.T, res agent.Result, err error, reqs []agent.Request) {
				wantStop(t, err, reqs, 2, "agent implementer stopped: error_max_turns again after one resume (segment 1: 80 turns, $8.55; segment 2: 40 turns, $2.10)")
				if len(res.Segments) != 1 || res.Turns != 120 {
					t.Errorf("result = %+v", res)
				}
			},
		},
		{
			name: "AC-25, FR-11: a run that used its resume", maxTurns: 80, gate: &resumeGate{used: true},
			steps: func(*env) []runStep { return []runStep{atTurnLimit("implementer", sess1, 80, 1)} },
			check: func(t *testing.T, _ agent.Result, err error, reqs []agent.Request) {
				wantStop(t, err, reqs, 1, "agent implementer stopped: error_max_turns again after one resume (segment 1: 80 turns, $1.00)")
			},
		},
		{
			name: "AC-45, EC-14: the agent's own timeout", maxTurns: 80,
			steps: func(*env) []runStep {
				return []runStep{{res: agent.Result{SessionID: sess1}, err: errors.New("agent implementer timed out after 40m0s")}}
			},
			check: func(t *testing.T, _ agent.Result, err error, reqs []agent.Request) {
				if err == nil || err.Error() != "agent implementer timed out after 40m0s" || len(reqs) != 1 {
					t.Errorf("err %v, %d calls", err, len(reqs))
				}
			},
		},
		{
			name: "EC-2: the usage limit stops the resumed segment", maxTurns: 80,
			steps: func(*env) []runStep {
				return []runStep{atTurnLimit("implementer", sess1, 80, 8.55),
					{res: agent.Result{Turns: 3, CostUSD: 0.5}, err: &agent.UsageLimitError{Agent: "implementer", ResetAt: jobStart.Add(time.Hour)}}}
			},
			check: func(t *testing.T, res agent.Result, err error, reqs []agent.Request) {
				if _, ok := agent.UsageLimit(err); !ok || len(reqs) != 2 {
					t.Fatalf("err %v, %d calls", err, len(reqs))
				}
				if len(res.Segments) != 1 || res.Segments[0].Turns != 3 || !near(res.CostUSD, 9.05) {
					t.Errorf("result = %+v; want the segment", res)
				}
			},
		},
		{
			name: "AC-43, EC-6: the deadline passes during the resumed segment", maxTurns: 80, deadline: true,
			steps: func(e *env) []runStep {
				s := finished("", sess1, 40, 2)
				s.err, s.do = errors.New("agent implementer timed out"), at(e, 51*time.Minute)
				return []runStep{atTurnLimit("implementer", sess1, 80, 8.55), s}
			},
			check: func(t *testing.T, res agent.Result, err error, reqs []agent.Request) {
				var jd *jobDeadlineError
				if !errors.As(err, &jd) || len(reqs) != 2 || len(res.Segments) != 1 {
					t.Errorf("err %v, %d calls, result %+v", err, len(reqs), res)
				}
			},
		},
		{
			name: "AC-4: a check retry resumes the session", maxTurns: 80, resume: sess1,
			steps: func(*env) []runStep { return []runStep{finished("Fixed.", sess1, 5, 1)} },
			check: func(t *testing.T, res agent.Result, err error, reqs []agent.Request) {
				if err != nil || len(reqs) != 1 || reqs[0].Resume != sess1 || reqs[0].MaxTurns != 0 || withoutLimits(reqs[0].Task) != "the follow-up" {
					t.Fatalf("err %v, requests %+v", err, reqs)
				}
				if len(res.Segments) != 1 || res.Segments[0].Resume != agent.ResumeCheckRetry || res.SessionID != sess1 {
					t.Errorf("result = %+v", res)
				}
			},
		},
		{
			name: "AC-9, AC-48: a failed check-retry resume runs the same task fresh", maxTurns: 80, resume: sess1,
			steps: func(*env) []runStep {
				return []runStep{resumeFails("implementer", 0.02), finished("Fixed.", sess2, 5, 1)}
			},
			check: func(t *testing.T, res agent.Result, err error, reqs []agent.Request) {
				if err != nil || len(reqs) != 2 || reqs[1].Resume != "" || reqs[1].Task != reqs[0].Task {
					t.Fatalf("err %v, requests %+v", err, reqs)
				}
				if len(res.Segments) != 0 || !near(res.CostUSD, 1.02) || res.SessionID != sess2 || res.Text != "Fixed." {
					t.Errorf("result = %+v", res)
				}
			},
		},
		{
			name: "AC-24, EC-12: a check retry that reaches the turn limit is resumed once", maxTurns: 80, resume: sess1,
			steps: func(*env) []runStep {
				return []runStep{atTurnLimit("implementer", sess1, 80, 1), finished("Fixed.", sess1, 5, 1)}
			},
			check: func(t *testing.T, res agent.Result, err error, reqs []agent.Request) {
				if err != nil || len(reqs) != 2 || reqs[1].Resume != sess1 || reqs[1].MaxTurns != 40 {
					t.Fatalf("err %v, requests %+v", err, reqs)
				}
				if len(res.Segments) != 2 || res.Segments[0].Resume != agent.ResumeCheckRetry || res.Segments[1].Resume != agent.ResumeTurnLimit {
					t.Errorf("segments = %+v", res.Segments)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &stepRunner{}
			_, svc := setup(t, runner)
			e := &env{svc: svc}
			if tt.deadline {
				e.clock = withJobDeadline(svc)
				e.clock.t = jobStart.Add(tt.start)
			}
			runner.steps = tt.steps(e)
			gate := tt.gate
			if gate == nil {
				gate = &resumeGate{}
			}
			name := "implementer"
			if strings.HasPrefix(tt.name, "EC-3") {
				name = "assistant"
			}
			a := agent.Agent{Name: name, MaxTurns: tt.maxTurns}
			res, err := svc.runAgent(context.Background(), 4, a, fixedTask(followUpPart, "the follow-up"), gate, tt.resume)
			tt.check(t, res, err, runner.reqs)
		})
	}
}

// wantStop checks a turn-limit failure: its text, that it unwraps to the stop, and the calls made.
func wantStop(t *testing.T, err error, reqs []agent.Request, calls int, text string) {
	t.Helper()
	var tl *agent.TurnLimitError
	if err == nil || err.Error() != text || !errors.As(err, &tl) {
		t.Errorf("err = %v; want %q, unwrapping to the turn-limit stop", err, text)
	}
	if len(reqs) != calls {
		t.Errorf("%d calls, want %d", len(reqs), calls)
	}
}

// AC-32, AC-10, FR-15, NFR-6: each resume, and each refused or failed one, is logged with its fields.
func TestResumesAreLogged(t *testing.T) {
	runner := &stepRunner{steps: []runStep{
		atTurnLimit("implementer", sess1, 80, 1), finished("Done.", sess1, 3, 1), // a turn-limit resume
		resumeFails("implementer", 0), finished("Done.", sess2, 3, 1), // a failed check-retry resume
	}}
	_, svc := setup(t, runner)
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	ctx := context.Background()
	a := agent.Agent{Name: "implementer", MaxTurns: 80}
	if _, err := svc.runAgent(ctx, 4, a, fixedTask(followUpPart, "t"), &resumeGate{}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.runAgent(ctx, 4, a, fixedTask(followUpPart, "t"), &resumeGate{}, sess1); err != nil {
		t.Fatal(err)
	}
	svc.retrySession(4, "implementer", "")
	for _, want := range []string{
		`msg="agent session resumed" issue=4 agent=implementer session=` + sess1 + ` reason=turn_limit max_turns=40`,
		`msg="agent session resumed" issue=4 agent=implementer session=` + sess1 + ` reason=check_retry max_turns=80`,
		`msg="agent session not resumed" issue=4 agent=implementer reason="the resume failed" error=`,
		`msg="agent session not resumed" issue=4 agent=implementer reason="the stream gave no session id"`,
	} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the log misses %s:\n%s", want, logs.String())
		}
	}
}
