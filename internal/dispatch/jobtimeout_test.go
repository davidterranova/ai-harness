package dispatch

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// AC-9 of #719.
func TestStaleAfter(t *testing.T) {
	for name, tc := range map[string]struct{ set, want time.Duration }{
		"not set":            {0, 70 * time.Minute},
		"shorter":            {30 * time.Minute, 70 * time.Minute},
		"the default, set":   {55 * time.Minute, 70 * time.Minute},
		"just longer":        {56 * time.Minute, 71 * time.Minute},
		"an hour and a half": {90 * time.Minute, 105 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := project.Config{Runners: project.Runners{Agent: project.Runner{Timeout: tc.set}}}
			if got := StaleAfter(cfg.AgentJobTimeout()); got != tc.want {
				t.Errorf("StaleAfter = %s, want %s", got, tc.want)
			}
		})
	}
}

// AC-7, AC-8 of #719: a live run of a 90-minute job is left alone until 15 minutes past the job's limit.
func TestTheSweepLeavesALongJobItsTime(t *testing.T) {
	for name, tc := range map[string]struct {
		age   time.Duration
		stale int
		label string
	}{
		"after 80 minutes":  {80 * time.Minute, 0, labelWorking},
		"after 105 minutes": {105 * time.Minute, 1, labelFailed},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			e := newLostEnv(t)
			e.mem.AddComment(4, "ai-bot", claimBody("12", runTag("implementer", e.entry, 1)))
			e.mem.SetRun(forge.Run{ID: 12, Status: forge.RunInProgress})
			addLabel(t, e.mem, 4, labelWorking)
			events, err := e.mem.LabelEvents(ctx, 4)
			if err != nil {
				t.Fatal(err)
			}
			started := events[len(events)-1].CreatedAt // of ai/working, which the age counts from

			res, err := e.sweep().Run(ctx, started.Add(tc.age), StaleAfter(90*time.Minute))
			if err != nil || res != (SweepResult{Stale: tc.stale}) {
				t.Fatalf("sweep = %+v, %v; want %d stale", res, err, tc.stale)
			}
			if is, _ := e.mem.GetIssue(ctx, 4); !is.HasLabel(tc.label) {
				t.Errorf("labels = %v, want %s", is.Labels, tc.label)
			}
		})
	}
}

// AC-12 of #719: in a job shorter than the agent's own timeout, the job deadline, less the time kept for
// the engine's checks (#723), stops the agent, and the report names the job's limit.
func TestAShortJobStopsAnAgentWithALongerTimeout(t *testing.T) {
	ctx := context.Background()
	const jobTimeout = 30 * time.Minute
	deadline := jobStart.Add(jobTimeout - JobReserve)
	callEnd := deadline.Add(-minCheckReserve)
	clock := &jobClock{t: jobStart}
	runner := reqRunner(func(rctx context.Context, req agent.Request) error {
		if req.Agent.Timeout != 40*time.Minute {
			t.Errorf("the agent's timeout = %s, want 40m", req.Agent.Timeout)
		}
		if dl, ok := rctx.Deadline(); !ok || !dl.Equal(callEnd) {
			t.Errorf("the call's deadline = %v, %t; want %v", dl, ok, callEnd)
		}
		clock.t = callEnd
		return errors.New("signal: killed")
	})
	mem, svc := workSetup(t, runner, &fakeWork{}, nil)
	cfg, err := svc.Agents.ForRepo(agent.RepoSettings{Agents: map[string]agent.RepoAgent{"implementer": {Settings: agent.Settings{Timeout: 40 * time.Minute}}}})
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents = cfg
	svc.Now, svc.JobTimeout, svc.Deadline = clock.now, jobTimeout, deadline

	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if report := lastComment(mem, 4); !strings.Contains(report, "the job's time ran out (job timeout 30m0s)") {
		t.Errorf("the report does not name the job's limit:\n%s", report)
	}
}

// reqRunner answers each run with a function of its request.
type reqRunner func(ctx context.Context, req agent.Request) error

func (f reqRunner) Run(ctx context.Context, req agent.Request) (agent.Result, error) {
	return agent.Result{}, f(ctx, req)
}
