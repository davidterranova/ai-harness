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
		{"reproducer", "- Turns: 60.\n- Time: 30 min, the call's timeout.\n"},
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

// AC-13, AC-14, EC-6, EC-7: a check retry's follow-up holds the section, measured at its call; a
// turn-limit resume's task is TD-6's message alone.
func TestFollowUpCallsAndTheLimitsSection(t *testing.T) {
	runner := &stepRunner{steps: []runStep{
		finished("Done.", sess1, 3, 1),
		atTurnLimit("implementer", sess1, 80, 1), finished("Fixed.", sess1, 3, 1),
	}}
	_, svc := setup(t, runner)
	clock := withJobDeadline(svc) // 50 minutes to the deadline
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
		turnLimitMessage(40),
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

// AC-18, NFR-1: building the section reads nothing from the forge: it works without one.
func TestTheLimitsSectionMakesNoForgeCall(t *testing.T) {
	svc := &Service{Deadline: jobStart.Add(time.Hour), Now: func() time.Time { return jobStart }}
	got := svc.limitsSection(agent.Agent{Name: "assistant", MaxTurns: 25, Timeout: 10 * time.Minute})
	if want := limitsHeading + "- Turns: 25.\n- Time: 10 min, the call's timeout.\n"; got != want {
		t.Errorf("section = %q, want %q", got, want)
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
