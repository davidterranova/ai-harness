package dispatch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

const limitsHeading = "\n\n## Limits of this run\n\n"

// withoutLimits is task without the "Limits of this run" section runAgent adds at its end.
func withoutLimits(task string) string {
	if i := strings.LastIndex(task, limitsHeading); i >= 0 {
		return task[:i]
	}
	return task
}

// limitsOf is the "Limits of this run" section of task, "" when it has none.
func limitsOf(task string) string {
	if i := strings.LastIndex(task, limitsHeading); i >= 0 {
		return task[i:]
	}
	return ""
}

// AC-1: each of the seven shipped agents, with its own max_turns and timeout, is told them.
func TestEveryShippedAgentIsToldItsLimits(t *testing.T) {
	cfg, err := agent.Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		agent string
		want  string
	}{
		{"refiner", "- Turns: 40.\n- Time: 20 min, the call's timeout.\n"},
		{"challenger", "- Turns: 40.\n- Time: 20 min, the call's timeout.\n"},
		{"architect", "- Turns: 40.\n- Time: 20 min, the call's timeout.\n"},
		{"implementer", "- Turns: 80.\n- Time: 40 min, the call's timeout.\n"},
		{"reviewer", "- Turns: 40.\n- Time: 20 min, the call's timeout.\n"},
		// #423 FR-15: the reproducer always has a Stop hook; the implementer has none here, as the
		// project of setup has no check (EC-1).
		{"reproducer", "- Turns: 60.\n- Time: 30 min, the call's timeout.\n" + stopLine(&agent.StopHook{Mode: agent.HookTest}) + "\n"},
		{"assistant", "- Turns: 25.\n- Time: 10 min, the call's timeout.\n"},
	}
	for _, tt := range tests {
		t.Run(tt.agent, func(t *testing.T) {
			runner := &stepRunner{steps: []runStep{finished("Done.", sess1, 3, 1)}}
			_, svc := setup(t, runner)
			svc.Agents = cfg
			a, err := cfg.Agent(tt.agent)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.runAgent(context.Background(), 4, a, fixedTask(followUpPart, "the task"), nil, ""); err != nil {
				t.Fatal(err)
			}
			if got := runner.reqs[0].Task; got != "the task"+limitsHeading+tt.want {
				t.Errorf("task = %q, want the section with %q", got, tt.want)
			}
		})
	}
}

// AC-2 to AC-8, AC-12, EC-1 to EC-3: the section's values, how they read, and what is left out.
func TestTheLimitsSection(t *testing.T) {
	tests := []struct {
		name     string
		maxTurns int
		timeout  time.Duration
		left     time.Duration // the time to the job deadline when the call starts; 0: no deadline
		want     string        // the section, "" for none
	}{
		{name: "AC-2, AC-12, EC-1: no job deadline", maxTurns: 80, timeout: 40 * time.Minute,
			want: limitsHeading + "- Turns: 80.\n- Time: 40 min, the call's timeout.\n"},
		{name: "AC-3: the job deadline comes first", maxTurns: 80, timeout: 40 * time.Minute, left: 25 * time.Minute,
			want: limitsHeading + "- Turns: 80.\n- Time: about 25 min, until the job deadline.\n"},
		{name: "AC-4: the timeout comes first", maxTurns: 80, timeout: 40 * time.Minute, left: 90 * time.Minute,
			want: limitsHeading + "- Turns: 80.\n- Time: 40 min, the call's timeout.\n"},
		{name: "both at once: the fixed timeout", maxTurns: 80, timeout: 40 * time.Minute, left: 40 * time.Minute,
			want: limitsHeading + "- Turns: 80.\n- Time: 40 min, the call's timeout.\n"},
		{name: "AC-5: hours and minutes", maxTurns: 80, timeout: 90 * time.Minute,
			want: limitsHeading + "- Turns: 80.\n- Time: 1 h 30 min, the call's timeout.\n"},
		{name: "whole hours", maxTurns: 80, timeout: 2 * time.Hour,
			want: limitsHeading + "- Turns: 80.\n- Time: 2 h, the call's timeout.\n"},
		{name: "rounded down, about, with hours", maxTurns: 80, timeout: 3 * time.Hour, left: 80*time.Minute + 59*time.Second,
			want: limitsHeading + "- Turns: 80.\n- Time: about 1 h 20 min, until the job deadline.\n"},
		{name: "AC-6, EC-2: less than a minute to the job deadline", maxTurns: 80, timeout: 40 * time.Minute, left: 30 * time.Second,
			want: limitsHeading + "- Turns: 80.\n- Time: less than 1 min, until the job deadline.\n"},
		{name: "AC-7, EC-3: no turn limit", timeout: 40 * time.Minute,
			want: limitsHeading + "- Time: 40 min, the call's timeout.\n"},
		{name: "EC-3: no timeout and no job deadline", maxTurns: 80,
			want: limitsHeading + "- Turns: 80.\n"},
		{name: "EC-3: no timeout, the job deadline", maxTurns: 80, left: 25 * time.Minute,
			want: limitsHeading + "- Turns: 80.\n- Time: about 25 min, until the job deadline.\n"},
		{name: "AC-8, EC-3: nothing known", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &stepRunner{steps: []runStep{finished("Done.", sess1, 3, 1)}}
			_, svc := setup(t, runner)
			if tt.left > 0 {
				clock := withJobDeadline(svc)
				svc.Deadline = clock.t.Add(tt.left)
			}
			a := agent.Agent{Name: "implementer", MaxTurns: tt.maxTurns, Timeout: tt.timeout}
			if _, err := svc.runAgent(context.Background(), 4, a, fixedTask(followUpPart, "the task"), nil, ""); err != nil {
				t.Fatal(err)
			}
			if got := runner.reqs[0].Task; got != "the task"+tt.want {
				t.Errorf("task = %q, want %q", got, "the task"+tt.want)
			}
		})
	}
}

// #815 AC-7, AC-8, EC-1, FR-5: the job's memory limit comes after the time, and is left out when the job has
// none or it is not known.
func TestTheLimitsSectionGivesTheJobsMemory(t *testing.T) {
	const memory = "- Memory: 1850 MiB, the job's limit, which the whole job shares: your commands, your own process and the engine.\n"
	implementer := agent.Agent{Name: "implementer", MaxTurns: 80, Timeout: 40 * time.Minute}
	for name, tc := range map[string]struct {
		limit int64
		agent agent.Agent
		want  string
	}{
		"a limit":             {1850 << 20, implementer, limitsHeading + "- Turns: 80.\n- Time: 40 min, the call's timeout.\n" + memory},
		"a limit, a hook":     {1850 << 20, agent.Agent{Name: "reproducer", MaxTurns: 60, CanReproduce: true}, limitsHeading + "- Turns: 60.\n" + memory + stopLine(&agent.StopHook{Mode: agent.HookTest}) + "\n"},
		"nothing else known":  {1850 << 20, agent.Agent{Name: "implementer"}, limitsHeading + memory},
		"no limit, or unread": {0, implementer, limitsHeading + "- Turns: 80.\n- Time: 40 min, the call's timeout.\n"},
	} {
		t.Run(name, func(t *testing.T) {
			runner := &stepRunner{steps: []runStep{finished("Done.", sess1, 3, 1)}}
			_, svc := setup(t, runner)
			svc.MemoryLimit = tc.limit
			if _, err := svc.runAgent(context.Background(), 4, tc.agent, fixedTask(followUpPart, "the task"), nil, ""); err != nil {
				t.Fatal(err)
			}
			if got := limitsOf(runner.reqs[0].Task); got != tc.want {
				t.Errorf("section = %q, want %q", got, tc.want)
			}
		})
	}
}

// AC-9, AC-10, EC-4, EC-5: fit never cuts the section, and its bytes count toward the limit.
func TestTheLimitsSectionIsNeverCut(t *testing.T) {
	a := agent.Agent{Name: "implementer", MaxTurns: 80, Timeout: 40 * time.Minute}
	section := limitsHeading + "- Turns: 80.\n- Time: 40 min, the call's timeout.\n"
	t.Run("AC-9, EC-4: ranked sections are cut, the section stays whole", func(t *testing.T) {
		runner := &stepRunner{steps: []runStep{finished("Done.", sess1, 3, 1)}}
		_, svc := setup(t, runner)
		tk := task{
			fixed(instructionsPart, "", "Implement issue #4."),
			clipped(discussionPart, rankDiscussion, "\n\n## Discussion\n\n", strings.Repeat("x", taskLimit), noLimit, ""),
		}
		if _, err := svc.runAgent(context.Background(), 4, a, tk, nil, ""); err != nil {
			t.Fatal(err)
		}
		got := runner.reqs[0].Task
		if len(got) > taskLimit || !strings.HasSuffix(got, section) {
			t.Errorf("task of %d bytes ends %q; want at most %d bytes, ending with the whole section", len(got), got[max(0, len(got)-200):], taskLimit)
		}
		if note, _, _ := strings.Cut(got, "\n\n"); !strings.Contains(note, discussionPart) || strings.Contains(note, limitsPart) {
			t.Errorf("cut note = %q; want the discussion and not the limits", note)
		}
	})
	t.Run("AC-10, EC-5: fixed sections over the limit with the section", func(t *testing.T) {
		runner := &stepRunner{}
		_, svc := setup(t, runner)
		instructions := strings.Repeat("x", taskLimit-len(section)+1) // fits alone, not with the section
		_, err := svc.runAgent(context.Background(), 4, a, fixedTask(instructionsPart, instructions), nil, "")
		var tooLarge *taskTooLargeError
		if !errors.As(err, &tooLarge) || tooLarge.part != instructionsPart || len(runner.reqs) != 0 {
			t.Errorf("err %v, %d calls; want a *taskTooLargeError naming the instructions, and no call", err, len(runner.reqs))
		}
	})
}

// AC-13, AC-14, EC-6, EC-7 of #378, AC-7 and EC-6 of #384: a check retry's follow-up holds the
// section, measured at its call; the turn-limit resume of that check retry holds the section of its
// own segment, measured when the resume starts.
func TestFollowUpCallsAndTheLimitsSection(t *testing.T) {
	runner := &stepRunner{}
	_, svc := setup(t, runner)
	clock := withJobDeadline(svc) // 50 minutes to the deadline
	stop := atTurnLimit("implementer", sess1, 80, 1)
	stop.do = func() { clock.t = jobStart.Add(30 * time.Minute) } // the check retry ran 7 min 30 s
	runner.steps = []runStep{finished("Done.", sess1, 3, 1), stop, finished("Fixed.", sess1, 3, 1)}
	a := agent.Agent{Name: "implementer", MaxTurns: 80, Timeout: 40 * time.Minute}
	ctx := context.Background()
	gate := &resumeGate{}
	if _, err := svc.runAgent(ctx, 4, a, fixedTask(instructionsPart, "Implement."), gate, ""); err != nil {
		t.Fatal(err)
	}
	clock.t = jobStart.Add(22*time.Minute + 30*time.Second) // the checks ran
	if _, err := svc.runAgent(ctx, 4, a, fixedTask(followUpPart, "A check failed."), gate, sess1); err != nil {
		t.Fatal(err)
	}
	if len(runner.reqs) != 3 {
		t.Fatalf("%d calls, want 3", len(runner.reqs))
	}
	for i, want := range []string{
		"Implement." + limitsHeading + "- Turns: 80.\n- Time: 40 min, the call's timeout.\n",
		"A check failed." + limitsHeading + "- Turns: 80.\n- Time: about 27 min, until the job deadline.\n",
		turnLimitMessage(40) + limitsHeading + "- Turns: 40.\n- Time: about 20 min, until the job deadline.\n",
	} {
		if got := runner.reqs[i].Task; got != want {
			t.Errorf("call %d: task = %q, want %q", i+1, got, want)
		}
	}
	if runner.reqs[1].Resume != sess1 || runner.reqs[2].Resume != sess1 {
		t.Errorf("resumes = %q, %q; want the check retry and the turn-limit resume of %s", runner.reqs[1].Resume, runner.reqs[2].Resume, sess1)
	}
}

// AC-11, FR-8: a state run on a ticket with a budget is told no dollar amount.
func TestTheLimitsSectionGivesNoBudget(t *testing.T) {
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: x (#4)\n\nx"}}}
	_, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"Makefile"}}}, nil)
	budget := 5.0
	svc.States.Project.TicketBudgetUSD = &budget
	if _, err := svc.RunState(context.Background(), 4); err != nil {
		t.Fatal(err)
	}
	if len(runner.tasks) != 1 {
		t.Fatalf("%d calls, want 1", len(runner.tasks))
	}
	limits := limitsOf(runner.tasks[0])
	if !strings.Contains(limits, "- Turns: 5.") || strings.Contains(limits, "$") || strings.Contains(limits, "budget") {
		t.Errorf("section = %q; want the turns and no budget", limits)
	}
}

// AC-15, EC-8: the challenger, which has its own resume gate, is told its limits too.
func TestTheChallengerIsToldItsLimits(t *testing.T) {
	runner := &roleRunner{replies: map[string][]agent.Result{"refiner": {firstReport}, "challenger": {noFindings}}}
	_, svc := challengeSetup(t, runner, true)
	if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	want := limitsHeading + "- Turns: 5.\n- Time: 1 min, the call's timeout.\n"
	for _, name := range []string{"refiner", "challenger"} {
		tasks := runner.tasks(name)
		if len(tasks) != 1 || !strings.HasSuffix(tasks[0], want) {
			t.Errorf("%s tasks = %q; want one, ending with %q", name, tasks, want)
		}
	}
}

// AC-1 to AC-4, AC-6 of #384: the task of a turn-limit resume is TD-6's message, unchanged, followed by
// the section of the resumed segment: half the turns, and the time measured when the resume starts.
func TestTheTurnLimitResumeIsToldItsLimits(t *testing.T) {
	tests := []struct {
		name    string
		timeout time.Duration
		left    time.Duration // the time to the job deadline when the resume starts; 0: no deadline
		gate    *resumeGate
		want    string // the resume's task, "" for no resume
	}{
		{name: "AC-1, EC-1: no job deadline", timeout: 40 * time.Minute,
			want: turnLimitMessage(40) + limitsHeading + "- Turns: 40.\n- Time: 40 min, the call's timeout.\n"},
		{name: "AC-2, EC-2: the job deadline comes first", timeout: 40 * time.Minute, left: 25 * time.Minute,
			want: turnLimitMessage(40) + limitsHeading + "- Turns: 40.\n- Time: about 25 min, until the job deadline.\n"},
		{name: "the timeout comes first", timeout: 40 * time.Minute, left: 45 * time.Minute,
			want: turnLimitMessage(40) + limitsHeading + "- Turns: 40.\n- Time: 40 min, the call's timeout.\n"},
		{name: "AC-6, EC-5: no timeout and no job deadline",
			want: turnLimitMessage(40) + limitsHeading + "- Turns: 40.\n"},
		{name: "AC-4, EC-3: a refused resume makes no call", timeout: 40 * time.Minute,
			gate: &resumeGate{budget: func(context.Context) (float64, float64, error) { return 1, 2, nil }}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &stepRunner{}
			_, svc := setup(t, runner)
			stop := atTurnLimit("implementer", sess1, 80, 1)
			if tt.left > 0 {
				clock := withJobDeadline(svc)
				stop.do = func() { clock.t = svc.Deadline.Add(-tt.left) } // the first call took the rest
			}
			runner.steps = []runStep{stop, finished("Done.", sess1, 3, 1)}
			a := agent.Agent{Name: "implementer", MaxTurns: 80, Timeout: tt.timeout}
			_, err := svc.runAgent(context.Background(), 4, a, fixedTask(instructionsPart, "Implement."), tt.gate, "")
			if tt.want == "" {
				if err == nil || len(runner.reqs) != 1 {
					t.Errorf("err %v, %d calls; want the stop and no resume", err, len(runner.reqs))
				}
				return
			}
			if err != nil || len(runner.reqs) != 2 {
				t.Fatalf("err %v, %d calls; want a resume", err, len(runner.reqs))
			}
			if got := runner.reqs[1].Task; got != tt.want {
				t.Errorf("resume task = %q, want %q", got, tt.want)
			}
		})
	}
}

// AC-3, FR-5 of #384: the resume of a state run on a ticket with a budget is told no dollar amount.
func TestTheTurnLimitResumeGivesNoBudget(t *testing.T) {
	runner := &stepRunner{steps: []runStep{atTurnLimit("implementer", sess1, 5, 1), finished(implementerReport, sess1, 3, 0.5)}}
	_, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"x.go"}}}, nil)
	budget := 5.0
	svc.States.Project.TicketBudgetUSD = &budget
	if ran, err := svc.RunState(context.Background(), 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if len(runner.reqs) != 2 {
		t.Fatalf("%d calls, want 2", len(runner.reqs))
	}
	task := runner.reqs[1].Task
	limits := limitsOf(task)
	if !strings.HasPrefix(task, turnLimitMessage(3)) || !strings.Contains(limits, "- Turns: 3.") ||
		strings.Contains(limits, "$") || strings.Contains(limits, "budget") {
		t.Errorf("resume task = %q; want TD-6's message, then the turns and no budget", task)
	}
}

// AC-5, EC-4 of #384: the resume's section is a fixed part: fit never cuts it, and its bytes count, so
// a resume task over the limit fails to fit (afterTurnLimit then fails the run as not resumed).
func TestTheTurnLimitResumeSectionIsNeverCut(t *testing.T) {
	_, svc := setup(t, &stepRunner{})
	r := &agentCalls{s: svc, req: agent.Request{Agent: agent.Agent{Name: "implementer", MaxTurns: 80, Timeout: 40 * time.Minute}}}
	want := turnLimitMessage(40) + limitsHeading + "- Turns: 40.\n- Time: 40 min, the call's timeout.\n"
	if got, cut, err := r.resumeTask(40).fit(len(want)); err != nil || cut || got != want {
		t.Errorf("fit at its size = %q, %t, %v; want %q whole", got, cut, err, want)
	}
	var tooLarge *taskTooLargeError
	if _, _, err := r.resumeTask(40).fit(len(want) - 1); !errors.As(err, &tooLarge) {
		t.Errorf("fit one byte short: err %v; want a *taskTooLargeError", err)
	}
}

// stopOnce stops the first call of agent name at its turn limit, and passes every other call on.
type stopOnce struct {
	inner   agent.Runner
	name    string
	stopped bool
	reqs    []agent.Request
}

func (r *stopOnce) Run(ctx context.Context, req agent.Request) (agent.Result, error) {
	r.reqs = append(r.reqs, req)
	if req.Agent.Name == r.name && !r.stopped {
		r.stopped = true
		s := atTurnLimit(r.name, sess1, req.Agent.MaxTurns, 0.1)
		return s.res, s.err
	}
	return r.inner.Run(ctx, req)
}

// AC-8, EC-7 of #384: the challenger, under its own resume gate, is resumed with the same section.
func TestTheChallengerResumeIsToldItsLimits(t *testing.T) {
	runner := &stopOnce{name: "challenger", inner: &roleRunner{replies: map[string][]agent.Result{"refiner": {firstReport}, "challenger": {noFindings}}}}
	_, svc := challengeSetup(t, runner, true)
	if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	var tasks []string
	for _, req := range runner.reqs {
		if req.Agent.Name == "challenger" {
			tasks = append(tasks, req.Task)
		}
	}
	want := turnLimitMessage(3) + limitsHeading + "- Turns: 3.\n- Time: 1 min, the call's timeout.\n"
	if len(tasks) != 2 || tasks[1] != want {
		t.Errorf("challenger tasks = %q; want two, the second %q", tasks, want)
	}
}

// AC-9, AC-10 of #384: `/ai ask`, run through the command handler, ends its task with the assistant's
// section, with the shipped settings.
func TestAnAskIsToldItsLimits(t *testing.T) {
	cfg, err := agent.Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	want := limitsHeading + "- Turns: 25.\n- Time: 10 min, the call's timeout.\n"
	tests := []struct {
		name string
		pull bool // the ticket has an open pull request
		onPR bool // the question is asked on that pull request
	}{
		{name: "AC-9: a ticket with no open pull request"},
		{name: "AC-10: a ticket with an open pull request", pull: true},
		{name: "AC-10: the open pull request", pull: true, onPR: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &fakeRunner{res: agent.Result{Text: "Because."}}
			mem, svc := setup(t, runner)
			svc.Agents = cfg
			svc.Work = &fakeWork{resumed: true}
			number := int64(7)
			if tt.pull {
				pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/7-thing", Base: "main", Title: "Add the thing"})
				if err != nil {
					t.Fatal(err)
				}
				if tt.onPR {
					number = pr.Number
				}
			}
			mem.AddComment(number, "dev", "/ai ask why?")
			handle(t, svc, number)
			if len(runner.calls) != 1 || !strings.HasSuffix(runner.calls[0].Task, want) {
				t.Fatalf("%d calls; want one whose task ends with %q", len(runner.calls), want)
			}
			if !strings.Contains(lastComment(mem, number), "Because.") {
				t.Errorf("answer:\n%s", lastComment(mem, number))
			}
		})
	}
}

// AC-18, NFR-1 of #378, AC-11 of #384: building the section, of a call or of a resumed segment, reads
// nothing from the forge: it works without one.
func TestTheLimitsSectionMakesNoForgeCall(t *testing.T) {
	svc := &Service{Deadline: jobStart.Add(time.Hour), Now: func() time.Time { return jobStart }}
	a := agent.Agent{Name: "assistant", MaxTurns: 25, Timeout: 10 * time.Minute}
	got := svc.limitsSection(a, nil)
	if want := limitsHeading + "- Turns: 25.\n- Time: 10 min, the call's timeout.\n"; got != want {
		t.Errorf("section = %q, want %q", got, want)
	}
	r := &agentCalls{s: svc, req: agent.Request{Agent: a}}
	if got, want := r.resumeTask(13).String(), turnLimitMessage(13)+limitsHeading+"- Turns: 13.\n- Time: 10 min, the call's timeout.\n"; got != want {
		t.Errorf("resume task = %q, want %q", got, want)
	}
}

// The durations of A-4, as the section writes them.
func TestMinutes(t *testing.T) {
	tests := []struct {
		d          time.Duration
		fixed, est string
	}{
		{0, "less than 1 min", "less than 1 min"},
		{59 * time.Second, "less than 1 min", "less than 1 min"},
		{time.Minute, "1 min", "about 1 min"},
		{39*time.Minute + 42*time.Second, "39 min", "about 39 min"},
		{59*time.Minute + 59*time.Second, "59 min", "about 59 min"},
		{time.Hour, "1 h", "about 1 h"},
		{80 * time.Minute, "1 h 20 min", "about 1 h 20 min"},
		{2*time.Hour + time.Minute, "2 h 1 min", "about 2 h 1 min"},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprint(tt.d), func(t *testing.T) {
			if got := minutes(tt.d); got != tt.fixed {
				t.Errorf("minutes = %q, want %q", got, tt.fixed)
			}
			if got := approxMinutes(tt.d); got != tt.est {
				t.Errorf("approxMinutes = %q, want %q", got, tt.est)
			}
		})
	}
}
