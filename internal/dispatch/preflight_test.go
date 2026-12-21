package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/preflight"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// failedReport is a preflight report whose check failed with reason and output.
func failedReport(check, reason, output string) preflight.Report {
	var rs []preflight.Result
	failed := false
	for _, c := range preflight.Checks {
		switch {
		case failed:
			rs = append(rs, preflight.Result{Check: c, Status: preflight.Skipped, Reason: "the check " + check + " failed"})
		case c == check:
			failed = true
			rs = append(rs, preflight.Result{Check: c, Status: preflight.Failed, Reason: reason, Output: output})
		default:
			rs = append(rs, preflight.Result{Check: c, Status: preflight.Passed})
		}
	}
	return preflight.Report{Results: rs, Duration: time.Second}
}

// passedReport is a preflight report whose checks all passed.
func passedReport() preflight.Report {
	var rs []preflight.Result
	for _, c := range preflight.Checks {
		rs = append(rs, preflight.Result{Check: c, Status: preflight.Passed})
	}
	return preflight.Report{Results: rs}
}

// countingPreflight answers every call with rep, and records the requests.
type countingPreflight struct {
	rep   func(req agent.Request) preflight.Report
	calls []agent.Request
}

func (p *countingPreflight) run(_ context.Context, req agent.Request) preflight.Report {
	p.calls = append(p.calls, req)
	return p.rep(req)
}

const testCredential = "sk-ant-oat01-preflight-secret"

// #474 AC-1 to AC-5, AC-11, AC-12, AC-19, AC-20, FR-13, FR-15, NFR-4: a state run whose preflight
// fails starts no agent; the ticket gets ai/failed and a comment that names the check, quotes the end of
// its output and says who can fix it; the record is cannot_start at no cost; the log has the check, and
// neither holds a credential.
func TestAStateRunWhosePreflightFailsStartsNoAgent(t *testing.T) {
	var long []string
	for i := range 40 {
		long = append(long, fmt.Sprintf("output line %d", i))
	}
	tests := []struct {
		name, check, reason, output string
		want                        []string
		notWant                     []string
	}{
		{"shell prefix", preflight.CheckShellPrefix, "the shell prefix cannot run `true`", "sh: 1: /tmp/h/shell-prefix --x: not found",
			[]string{"`shell-prefix`", "not found", "harness maintainers"}, nil},
		{"subagents", preflight.CheckSubagents, "the subagent harness-scout resolves to no tool", "",
			[]string{"`subagents`", "harness-scout"}, nil},
		{"base", preflight.CheckBase, "the run's base origin/gone does not resolve in the checkout", "fatal: Needed a single revision",
			[]string{"`base`", "origin/gone", "Needed a single revision", "base branch"}, nil},
		{"checks", preflight.CheckChecks, "`npm test`: `npm` is not found in the sandbox", "not found: npm",
			[]string{"`checks`", "`npm test`", "`npm`", "project.yaml"}, nil},
		{"git", preflight.CheckGit, "git does not work in the checkout", "fatal: detected dubious ownership in repository at '/w'",
			[]string{"`git`", "dubious ownership"}, nil},
		{"long output", preflight.CheckGit, "git does not work in the checkout", strings.Join(long, "\n"),
			[]string{"output line 39", "output line 20"}, []string{"output line 19\n", "output line 0\n"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", testCredential)
			ctx := context.Background()
			runner := &fakeRunner{res: agent.Result{Text: implementerReport}}
			mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"x.go"}}}, nil)
			var logs bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
			pf := &countingPreflight{rep: func(agent.Request) preflight.Report { return failedReport(tt.check, tt.reason, tt.output) }}
			svc.Preflight = pf.run
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if len(runner.calls) != 0 {
				t.Errorf("the agent started %d times", len(runner.calls))
			}
			if len(pf.calls) != 1 {
				t.Errorf("the preflight ran %d times", len(pf.calls))
			}
			if is, _ := mem.GetIssue(ctx, 4); !is.HasLabel("ai/failed") || is.HasLabel("ai/working") {
				t.Errorf("labels = %v", is.Labels)
			}
			c := lastComment(mem, 4)
			for _, w := range append([]string{"the preflight check", "No agent process started", "comment `/ai retry`", "A retry fails the same way"}, tt.want...) {
				if !strings.Contains(c, w) {
					t.Errorf("comment misses %q:\n%s", w, c)
				}
			}
			wantNot(t, c, append(tt.notWant, testCredential, "command line is too large", "Comment `/ai retry` to run it again.")...)
			if rec := recordOf(t, c); rec.Outcome != usage.Failed || rec.Cause != usage.CauseCannotStart || rec.CostUSD != 0 {
				t.Errorf("record %s %q $%v, want failed cannot_start at no cost", rec.Outcome, rec.Cause, rec.CostUSD)
			}
			line := logs.String()
			for _, w := range []string{"msg=preflight", "issue=4", "agent=implementer", "check=" + tt.check, "error=", "outcome=failed", "level=ERROR"} {
				if !strings.Contains(line, w) {
					t.Errorf("log misses %q:\n%s", w, line)
				}
			}
			if strings.Contains(line, testCredential) {
				t.Error("the log holds the credential")
			}
		})
	}
}

// #474 FR-11, AC-6: in a healthy job the preflight runs before the agent's first call, which then
// starts as usual, and the preflight is logged.
func TestAHealthyPreflightLetsTheAgentStart(t *testing.T) {
	runner := &fakeRunner{res: agent.Result{Text: implementerReport}}
	mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"x.go"}}}, nil)
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	pf := &countingPreflight{rep: func(agent.Request) preflight.Report {
		if len(runner.calls) != 0 {
			t.Error("the agent was called before the preflight")
		}
		return passedReport()
	}}
	svc.Preflight = pf.run
	if ran, err := svc.RunState(context.Background(), 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if len(pf.calls) != 1 || len(runner.calls) != 1 {
		t.Fatalf("preflight %d, agent %d calls", len(pf.calls), len(runner.calls))
	}
	if pf.calls[0].Agent.Name != "implementer" || pf.calls[0].Dir != svc.Dir {
		t.Errorf("preflight request = %+v", pf.calls[0])
	}
	if is, _ := mem.GetIssue(context.Background(), 4); is.HasLabel("ai/failed") {
		t.Error("ai/failed after a healthy preflight")
	}
	if !strings.Contains(logs.String(), "msg=preflight issue=4 agent=implementer") || !strings.Contains(logs.String(), "outcome=passed") {
		t.Errorf("log:\n%s", logs.String())
	}
}

// #474 FR-12, FR-14, AC-9, AC-10, AC-18, EC-9, EC-10: the preflight runs once per job for each run base
// and set of subagent definitions; a failure is reused without running it again; another base, other
// subagent tools, or a new job run it again.
func TestThePreflightRunsOncePerBaseAndPlan(t *testing.T) {
	ctx := context.Background()
	runner := &fakeRunner{res: agent.Result{Text: "Done."}}
	_, svc := setup(t, runner)
	fail := true
	pf := &countingPreflight{rep: func(req agent.Request) preflight.Report {
		if fail && req.Base == "main" {
			return failedReport(preflight.CheckGit, "git does not work in the checkout", "fatal")
		}
		return passedReport()
	}}
	svc.Preflight = pf.run
	scout := agent.Agent{Name: "a", Model: "m", Allow: []string{"Read"}, Delegate: true}
	runOn := func(base string, a agent.Agent) error {
		_, err := svc.runAgent(WithBase(ctx, base), 4, a, fixedTask("t", "t"), &resumeGate{}, "")
		return err
	}

	for range 2 {
		var pe *preflight.Error
		if err := runOn("main", scout); !errors.As(err, &pe) || pe.Check != preflight.CheckGit || !agent.CannotStart(err) {
			t.Fatalf("err = %v, want the git check's failure", err)
		}
	}
	if len(pf.calls) != 1 || len(runner.calls) != 0 {
		t.Fatalf("preflight %d, agent %d calls; want 1 and 0", len(pf.calls), len(runner.calls))
	}
	if err := runOn("feature/x", scout); err != nil {
		t.Fatal(err)
	}
	if err := runOn("feature/x", scout); err != nil {
		t.Fatal(err)
	}
	if len(pf.calls) != 2 || len(runner.calls) != 2 {
		t.Fatalf("preflight %d, agent %d calls; want 2 and 2", len(pf.calls), len(runner.calls))
	}

	// The same plan with other tools gives the scout other tools: its own preflight.
	svc.Agents.Claude.Models = map[string]string{"fast": "f", "default": "d", "strong": "m"}
	delegating := scout
	if err := runOn("feature/x", delegating); err != nil {
		t.Fatal(err)
	}
	other := delegating
	other.Allow = []string{"Read", "Grep"}
	if err := runOn("feature/x", other); err != nil {
		t.Fatal(err)
	}
	if len(pf.calls) != 4 {
		t.Fatalf("preflight ran %d times, want 4", len(pf.calls))
	}

	// `/ai retry` runs in a new job: the preflight runs again, and the agent starts once it passes.
	fail = false
	_, next := setup(t, runner)
	next.Preflight = pf.run
	if _, err := next.runAgent(WithBase(ctx, "main"), 4, scout, fixedTask("t", "t"), &resumeGate{}, ""); err != nil {
		t.Fatal(err)
	}
	if len(pf.calls) != 5 {
		t.Errorf("the new job's preflight did not run: %d calls", len(pf.calls))
	}
}

// #474 FR-11, EC-7, AC-17: a run the job deadline, the task's size or a usage-limit hold refuses
// never runs the preflight.
func TestRefusedRunsDoNotRunThePreflight(t *testing.T) {
	ctx := context.Background()
	never := func(t *testing.T) Preflight {
		return func(context.Context, agent.Request) preflight.Report {
			t.Error("the preflight ran")
			return passedReport()
		}
	}
	t.Run("job deadline", func(t *testing.T) {
		_, svc := setup(t, &fakeRunner{})
		svc.Preflight = never(t)
		svc.Deadline = time.Now().Add(-time.Minute)
		var jd *jobDeadlineError
		if _, err := svc.runAgent(ctx, 4, agent.Agent{Name: "a"}, fixedTask("t", "t"), nil, ""); !errors.As(err, &jd) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("task too large", func(t *testing.T) {
		_, svc := setup(t, &fakeRunner{})
		svc.Preflight = never(t)
		var big *taskTooLargeError
		if _, err := svc.runAgent(ctx, 4, agent.Agent{Name: "a"}, fixedTask(instructionsPart, strings.Repeat("x", taskLimit+1)), nil, ""); !errors.As(err, &big) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("usage-limit hold", func(t *testing.T) {
		e := newDeferEnv(t)
		e.deferUntil(4, at(16, 50))
		e.clock.now = at(16, 0)
		svc := e.job(&limitRunner{})
		svc.Preflight = never(t)
		if _, err := svc.runAgent(ctx, 4, agent.Agent{Name: "implementer"}, fixedTask("t", "t"), &resumeGate{}, ""); err == nil {
			t.Error("a held run started")
		}
	})
}
