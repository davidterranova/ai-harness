package dispatch

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

// approves is a reviewer's run that approves.
var approves = agent.Result{Text: "Fine.\n\nVERDICT: approve"}

// nextJob is a new dispatch job on the repository of svc: a Service that remembers nothing of another job.
func nextJob(svc *Service) *Service {
	j := *svc
	j.gateRead, j.gateUntil, j.undeferred, j.retried = false, time.Time{}, nil, nil
	j.opened, j.ran, j.changedTickets, j.trials = nil, nil, nil, nil
	j.holds, j.released, j.heldCommands, j.heldLogged, j.handedOver = nil, nil, nil, nil, nil
	return &j
}

// logged is nextJob with a log to read.
func logged(svc *Service) (*Service, *bytes.Buffer) {
	j, logs := nextJob(svc), &bytes.Buffer{}
	j.Log = slog.New(slog.NewTextHandler(logs, nil))
	return j, logs
}

func hasLabel(t *testing.T, mem *forge.Memory, n int64, label string) bool {
	t.Helper()
	is, err := mem.GetIssue(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	return is.HasLabel(label)
}

func dropLabel(t *testing.T, mem *forge.Memory, n int64, label string) {
	t.Helper()
	if err := mem.RemoveIssueLabel(context.Background(), n, label); err != nil {
		t.Fatal(err)
	}
}

func steps(t *testing.T, svc *Service, n int64) {
	t.Helper()
	if err := dispatchSteps(context.Background(), svc, n); err != nil {
		t.Fatalf("dispatch of #%d: %v", n, err)
	}
}

func agentNames(r *scriptRunner) []string {
	var out []string
	for _, a := range r.agents {
		out = append(out, a.Name)
	}
	return out
}

func wantAgents(t *testing.T, r *scriptRunner, want ...string) {
	t.Helper()
	if got := agentNames(r); !slices.Equal(got, want) {
		t.Errorf("agents %v, want %v", got, want)
	}
}

// wantHeld runs the state's agent of ticket n twice in a new job, and checks that it is held: no agent, nothing
// written, and one line in the log.
func wantHeld(t *testing.T, mem *forge.Memory, svc *Service, n int64, agentName string) {
	t.Helper()
	job, logs := logged(svc)
	before := snapshot(t, mem)
	for range 2 {
		if ran, err := job.RunState(context.Background(), n); err != nil || ran {
			t.Errorf("RunState beside a working agent = %t, %v", ran, err)
		}
	}
	if after := snapshot(t, mem); after != before {
		t.Errorf("the held run changed the ticket\nbefore: %s\nafter:  %s", before, after)
	}
	if !hasLabel(t, mem, n, labelWorking) {
		t.Error("ai/working is gone")
	}
	wantHeldLine(t, logs.String(), "agent="+agentName)
}

func wantHeldLine(t *testing.T, logs, run string) {
	t.Helper()
	if strings.Count(logs, "run held") != 1 || !strings.Contains(logs, "level=INFO") || !strings.Contains(logs, run+" condition=ai/working") {
		t.Errorf("the log does not name the held run %q once:\n%s", run, logs)
	}
}

const pushedHead = "beef00beef00beef00beef00beef00beef00beef"

// resolvingEnv is newAutoEnv, whose resolution pushes the commit pushedHead, with during run while the
// implementer resolves.
func resolvingEnv(t *testing.T, during func(e *resolveEnv), replies ...agent.Result) *resolveEnv {
	t.Helper()
	e := newAutoEnv(t)
	e.work.merges = conflictIn("a.go")
	e.svc.States.Work = pushHook{e.work, func(string) { e.work.head = pushedHead }}
	e.hooked(func() {
		if len(e.runner.tasks) == 0 {
			during(e)
		}
	}, replies...)
	return e
}

// AC-1, AC-2, AC-3 of #743: the reviewer that is due while the engine resolves the conflict is held, leaves the
// label on, and reviews the pushed head once.
func TestADueReviewerWaitsForTheResolution(t *testing.T) {
	e := resolvingEnv(t, func(e *resolveEnv) {
		wantHeld(t, e.mem, e.svc, 5, "reviewer")
	}, agent.Result{Text: resolution}, approves)
	e.svc.LabelJobs = true

	steps(t, nextJob(e.svc), 5) // the job goes on to the state's agent
	steps(t, nextJob(e.svc), 5) // the job of the label's removal

	wantAgents(t, e.runner, "implementer", "reviewer")
	if len(e.work.pushed) != 1 {
		t.Errorf("pushed %v", e.work.pushed)
	}
	reviews, err := e.mem.ListReviews(context.Background(), e.pr.Number)
	if err != nil || len(reviews) != 1 || countComments(e.mem, 5, " head="+pushedHead) != 1 {
		t.Errorf("%d reviews, %v: want one, of the pushed head", len(reviews), err)
	}
	if hasLabel(t, e.mem, 5, labelWorking) {
		t.Error("ai/working is left on")
	}
}

// AC-12 of #743: after a resolution that pushes nothing, the reviewer runs on the head as it is, unless the
// ticket was closed or stopped meanwhile.
func TestADueReviewerAfterAFailedResolution(t *testing.T) {
	tests := map[string]struct {
		during func(e *resolveEnv)
		want   []string
		resume bool // `/ai resume` then starts the reviewer
	}{
		"failed": {func(*resolveEnv) {}, []string{"implementer", "reviewer"}, false},
		"closed": {func(e *resolveEnv) { e.mem.SetOpen(5, false) }, []string{"implementer"}, false},
		"stopped": {func(e *resolveEnv) {
			e.mem.AddComment(5, "dev", "/ai stop")
			if _, err := nextJob(e.svc).HandleIssue(context.Background(), 5); err != nil {
				t.Error(err)
			}
		}, []string{"implementer"}, true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := resolvingEnv(t, tt.during, agent.Result{Text: "NEEDS_INPUT: which side?"}, approves)
			steps(t, nextJob(e.svc), 5)
			steps(t, nextJob(e.svc), 5)
			wantAgents(t, e.runner, tt.want...)
			if len(e.work.pushed) != 0 {
				t.Errorf("pushed %v", e.work.pushed)
			}
			if tt.resume {
				e.mem.AddComment(5, "dev", "/ai resume")
				steps(t, nextJob(e.svc), 5)
				wantAgents(t, e.runner, "implementer", "reviewer")
			}
		})
	}
}

// AC-10, AC-11 of #743: where the platform starts no job for the engine's label changes, the job of a merged
// pull request, which resolved the conflict of another ticket, runs that ticket's reviewer too, or says why not.
func TestTheHoldingJobStartsTheHeldRun(t *testing.T) {
	ctx := context.Background()
	for name, tt := range map[string]struct {
		takes time.Duration // what the resolution takes of the job's 40 minutes
		want  []string
	}{
		"with the agent's time left": {10 * time.Minute, []string{"implementer", "reviewer"}},
		"with too little time left":  {39*time.Minute + 30*time.Second, []string{"implementer"}},
	} {
		t.Run(name, func(t *testing.T) {
			c := &clock{now: at(16, 0)}
			e := resolvingEnv(t, func(e *resolveEnv) {
				c.now = c.now.Add(tt.takes)
				wantHeld(t, e.mem, e.svc, 5, "reviewer")
			}, agent.Result{Text: resolution}, approves)
			e.svc.Now, e.svc.Deadline = c.Now, c.now.Add(40*time.Minute)
			sib, err := e.mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/6-y", Base: autoParent, Title: "feat: y", Body: "Closes #6"})
			if err != nil {
				t.Fatal(err)
			}
			endPull(e.mem, sib.Number, true)

			steps(t, nextJob(e.svc), sib.Number)

			wantAgents(t, e.runner, tt.want...)
			said := 0
			for _, body := range e.mem.Comments[5] {
				if strings.Contains(body, "did not start in this job") && strings.Contains(body, "/ai retry") {
					said++
				}
			}
			if want := 2 - len(tt.want); said != want {
				t.Errorf("the ticket is told %d times that the reviewer did not start, want %d", said, want)
			}
			if hasLabel(t, e.mem, 5, labelWorking) {
				t.Error("ai/working is left on")
			}
		})
	}
}

// FR-7 of #743: the job whose run held a deferred command past its reset runs it too, then the reviewer that the
// command held in turn.
func TestTheHoldingJobRunsTheHeldCommand(t *testing.T) {
	ctx := context.Background()
	e, runner, c := resolveDeferEnv(t, "", resolved, limitStep{res: approves})
	e.command(t, 5, "")
	c.now = at(17, 0)
	if _, err := WakeDeferred(ctx, e.mem, "ai-bot", c.now, slog.New(slog.NewTextHandler(new(bytes.Buffer), nil))); err != nil {
		t.Fatal(err)
	}
	job := e.job()
	is, err := e.mem.GetIssue(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	comments, err := e.mem.ListComments(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	job.setAgentLabel(ctx, 5, labelWorking) // a run of this job on the ticket
	job.hold(is, comments, 0, true)
	if _, err := e.job().HandleIssue(ctx, 5); err != nil || runner.calls != 1 {
		t.Fatalf("calls %d, %v: want the command held", runner.calls, err)
	}
	job.setAgentLabel(ctx, 5, "")
	if err := job.RunOpened(ctx); err != nil {
		t.Fatal(err)
	}
	reviews, err := e.mem.ListReviews(ctx, e.pr.Number)
	if err != nil || runner.calls != 3 || len(e.work.pushed) != 1 || len(reviews) != 1 || pendingCount(t, e.mem, 5) != 0 || hasLabel(t, e.mem, 5, labelWorking) {
		t.Errorf("calls %d, pushed %v, %d reviews, %d pending, labels %v, %v", runner.calls, e.work.pushed, len(reviews), pendingCount(t, e.mem, 5), e.labels(t).Labels, err)
	}
}

// AC-4 of #743: the rest of a fix round waits for the working agent, then is done once.
func TestADueFixRoundWaitsForTheWorkingAgent(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: fixReview}}}
	mem, svc := v8Setup(t, runner, &fakeWork{})
	splitParent(t, mem, parentBranchOf5)
	flaky := &blockFails{Memory: mem, fail: true}
	svc.T = flaky
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	flaky.fail = false
	command(t, mem, svc, "/ai retry")
	addLabel(t, mem, 5, labelWorking)

	wantHeld(t, mem, svc, 5, "reviewer")

	dropLabel(t, mem, 5, labelWorking)
	for i, want := range []bool{true, false} {
		if ran, err := nextJob(svc).RunState(ctx, 5); err != nil || ran != want {
			t.Fatalf("RunState %d after the label went = %t, %v; want %t", i+1, ran, err, want)
		}
	}
	onlyPart(t, mem)
	if n := countComments(mem, 5, "ai-harness:fix-resume #5 "); n != 1 || len(runner.tasks) != 1 || status(mem, 5) != "status/split" {
		t.Errorf("%d resumes, %d reviewer runs, status %s", n, len(runner.tasks), status(mem, 5))
	}
}

// AC-5 of #743: a deferred command past its reset stays pending while another agent works, `/ai retry`
// included, then runs once.
func TestADeferredCommandWaitsForTheWorkingAgent(t *testing.T) {
	ctx := context.Background()
	type env struct {
		mem    *forge.Memory
		svc    *Service
		runner *limitRunner
		number int64
	}
	tests := map[string]func(t *testing.T) env{
		"ask": func(t *testing.T) env {
			runner := &limitRunner{steps: []limitStep{{err: limitAt("assistant")}, {res: agent.Result{Text: "Two things."}}}}
			mem, svc, c := askEnv(t, runner, "")
			mem.AddComment(7, "dev", "/ai ask what is left?")
			if _, err := svc.HandleIssue(ctx, 7); err != nil {
				t.Fatal(err)
			}
			c.now = at(17, 0)
			return env{mem, svc, runner, 7}
		},
		"resolve-conflicts": func(t *testing.T) env {
			e, runner, c := resolveDeferEnv(t, "", resolved)
			e.command(t, 5, "")
			c.now = at(17, 0)
			return env{e.mem, e.svc, runner, 5}
		},
	}
	for verb, setup := range tests {
		t.Run(verb, func(t *testing.T) {
			e := setup(t)
			addLabel(t, e.mem, e.number, labelWorking) // replaces ai/deferred
			before := snapshot(t, e.mem)
			job, logs := logged(e.svc)
			for range 2 {
				if _, err := job.HandleIssue(ctx, e.number); err != nil {
					t.Fatal(err)
				}
			}
			if after := snapshot(t, e.mem); after != before || e.runner.calls != 1 || pendingCount(t, e.mem, e.number) != 1 {
				t.Errorf("calls %d, %d pending: want the command held\nbefore: %s\nafter:  %s", e.runner.calls, pendingCount(t, e.mem, e.number), before, after)
			}
			wantHeldLine(t, logs.String(), "verb="+verb)

			e.mem.AddComment(e.number, "dev", "/ai retry")
			if _, err := nextJob(e.svc).HandleIssue(ctx, e.number); err != nil {
				t.Fatal(err)
			}
			if e.runner.calls != 1 || !hasLabel(t, e.mem, e.number, labelWorking) || !strings.Contains(lastComment(e.mem, e.number), "already working") {
				t.Errorf("`/ai retry` beside the agent: calls %d, reply %q", e.runner.calls, lastComment(e.mem, e.number))
			}

			dropLabel(t, e.mem, e.number, labelWorking)
			for range 2 {
				if _, err := nextJob(e.svc).HandleIssue(ctx, e.number); err != nil {
					t.Fatal(err)
				}
			}
			if e.runner.calls != 2 || pendingCount(t, e.mem, e.number) != 0 {
				t.Errorf("calls %d, %d pending: want the command run once", e.runner.calls, pendingCount(t, e.mem, e.number))
			}
		})
	}
}

// claimRace is a forge on which then happens right after the first comment that holds sub.
type claimRace struct {
	*forge.Memory
	sub     string
	then    func()
	failGet bool // the read of the ticket after the claim fails
	claimed bool
}

func (f *claimRace) Comment(ctx context.Context, n int64, body string) (forge.Comment, error) {
	c, err := f.Memory.Comment(ctx, n, body)
	if err == nil && !f.claimed && strings.Contains(body, f.sub) {
		f.claimed = true
		f.then()
	}
	return c, err
}

func (f *claimRace) GetIssue(ctx context.Context, n int64) (forge.Issue, error) {
	if f.claimed && f.failGet {
		return forge.Issue{}, errors.New("HTTP 500")
	}
	return f.Memory.GetIssue(ctx, n)
}

// AC-6 of #743: a run that finds ai/working right after its claim withdraws the claim, and a later job runs the
// same round.
func TestAClaimIsWithdrawnWhenAnotherRunTookTheTicket(t *testing.T) {
	ctx := context.Background()
	type env struct {
		mem  *forge.Memory
		svc  *Service
		n    int64
		runs func() int
		done string // in one comment once the run is done
	}
	tests := map[string]func(t *testing.T) env{
		"a state's agent": func(t *testing.T) env {
			r := &scriptRunner{replies: []agent.Result{{Text: "NEEDS_INPUT: which target?"}}}
			mem, svc := workSetup(t, r, &fakeWork{}, nil)
			return env{mem, svc, 4, func() int { return len(r.tasks) }, "round=1"}
		},
		"a deferred command": func(t *testing.T) env {
			e, r, c := resolveDeferEnv(t, "", resolved)
			e.command(t, 5, "")
			c.now = at(17, 0)
			dropLabel(t, e.mem, 5, labelDeferred)
			return env{e.mem, e.svc, 5, func() int { return r.calls - 1 }, "✅ **Merged"}
		},
	}
	run := func(t *testing.T, svc *Service, n int64) error {
		t.Helper()
		j := nextJob(svc)
		if _, err := j.HandleIssue(ctx, n); err != nil {
			return err
		}
		if n != 4 {
			return nil
		}
		_, err := j.RunState(ctx, n)
		return err
	}
	for name, setup := range tests {
		for _, failGet := range []bool{false, true} {
			t.Run(name+map[bool]string{false: "", true: ", the read fails"}[failGet], func(t *testing.T) {
				e := setup(t)
				before := liveComments(e.mem, e.n)
				racing := *e.svc
				race := &claimRace{Memory: e.mem, sub: claimPrefix, failGet: failGet, then: func() {
					if !failGet {
						addLabel(t, e.mem, e.n, labelWorking)
					}
				}}
				racing.T = race
				if err := run(t, &racing, e.n); (err != nil) != failGet {
					t.Fatalf("error %v, want one: %t", err, failGet)
				}
				if !race.claimed || liveComments(e.mem, e.n) != before || e.runs() != 0 {
					t.Fatalf("claimed %t, %d comments (%d before), %d runs: want the claim withdrawn", race.claimed, liveComments(e.mem, e.n), before, e.runs())
				}
				if !failGet {
					if !hasLabel(t, e.mem, e.n, labelWorking) {
						t.Error("the other run's ai/working is gone")
					}
					dropLabel(t, e.mem, e.n, labelWorking)
				}
				for range 2 {
					if err := run(t, e.svc, e.n); err != nil {
						t.Fatal(err)
					}
				}
				if e.runs() != 1 || countComments(e.mem, e.n, e.done) != 1 {
					t.Errorf("%d runs, %q in %d comments: want the round once\n%s", e.runs(), e.done, countComments(e.mem, e.n, e.done), strings.Join(e.mem.Comments[e.n], "\n---\n"))
				}
			})
		}
	}
}

// FR-5 of #743: the resume of a fix round withdraws its claim as well.
func TestAFixRoundClaimIsWithdrawnWhenAnotherRunTookTheTicket(t *testing.T) {
	ctx := context.Background()
	mem, svc := v8Setup(t, &scriptRunner{replies: []agent.Result{{Text: fixReview}}}, &fakeWork{})
	splitParent(t, mem, parentBranchOf5)
	flaky := &blockFails{Memory: mem, fail: true}
	svc.T = flaky
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	command(t, mem, svc, "/ai retry")
	before := liveComments(mem, 5)

	racing := nextJob(svc)
	race := &claimRace{Memory: mem, sub: "ai-harness:fix-resume #5 ", then: func() { addLabel(t, mem, 5, labelWorking) }}
	racing.T = race
	if ran, err := racing.RunState(ctx, 5); err != nil || ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if !race.claimed || liveComments(mem, 5) != before || !hasLabel(t, mem, 5, labelWorking) || status(mem, 5) != "status/in-review" {
		t.Fatalf("raced %t, %d comments (%d before), status %s", race.claimed, liveComments(mem, 5), before, status(mem, 5))
	}

	dropLabel(t, mem, 5, labelWorking)
	flaky.fail = false
	if ran, err := nextJob(svc).RunState(ctx, 5); err != nil || !ran || status(mem, 5) != "status/split" {
		t.Errorf("RunState after the label went = %t, %v, status %s", ran, err, status(mem, 5))
	}
}

// liveComments counts the comments of a ticket that are not deleted.
func liveComments(mem *forge.Memory, n int64) int {
	return len(slices.DeleteFunc(slices.Clone(mem.Comments[n]), func(c string) bool { return c == "" }))
}

// The queue pass that finds this job's claim replaces ai/queued by ai/working for it: the run goes on, and takes
// the label off at its end. When another job's run claimed the ticket too, the label is that run's.
func TestTheLabelTheQueuePassSetAfterAClaim(t *testing.T) {
	quoted := "> @dev: /ai ask what is left?\n\n" + askClaim("12")
	tests := map[string]struct {
		early, late string // another claim, older than ai/queued or made since
		runs        int
	}{
		"for this claim":                   {runs: 1},
		"with a lost claim of an old job":  {early: quoted, runs: 1},
		"with the claim of another run":    {late: claimBody("12", runTag("reviewer", 1, 1))},
		"with the claim of another answer": {late: quoted},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			r := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: x (#4)\n\nx"}}}
			mem, svc := workSetup(t, r, &fakeWork{changed: [][]string{{"Makefile"}}}, nil)
			if tt.early != "" {
				mem.AddComment(4, "ai-bot", tt.early)
				mem.SetCreated(4, 0, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))
			}
			queueLabel(t, mem, 4)
			if tt.late != "" {
				mem.AddComment(4, "ai-bot", tt.late)
			}
			svc.T = &claimRace{Memory: mem, sub: claimPrefix, then: func() { addLabel(t, mem, 4, labelWorking) }}
			if ran, err := svc.RunState(context.Background(), 4); err != nil || ran != (tt.runs == 1) {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if len(r.tasks) != tt.runs || hasLabel(t, mem, 4, labelWorking) != (tt.runs == 0) {
				t.Errorf("%d runs, ai/working %t", len(r.tasks), hasLabel(t, mem, 4, labelWorking))
			}
		})
	}
}

// AC-7 of #743: a question beside a working agent is answered at once and changes no label, even when that agent
// ends before the answer.
func TestAnAskBesideAWorkingAgentLeavesItsLabel(t *testing.T) {
	for name, tt := range map[string]struct {
		err       error
		endsFirst bool
		line      bool // asked on a line of the pull request
		reply     string
	}{
		"answered":                      {reply: "Two things."},
		"failed":                        {err: errors.New("boom"), reply: "could not answer"},
		"the agent ends first":          {endsFirst: true, reply: "Two things."},
		"failed after the agent's end":  {err: errors.New("boom"), endsFirst: true, reply: "could not answer"},
		"on a line, answered":           {line: true, reply: "Two things."},
		"on a line, agent ends first":   {line: true, endsFirst: true, reply: "Two things."},
		"on a line, failed":             {line: true, err: errors.New("boom"), reply: "could not answer"},
		"on a line, failed after agent": {line: true, err: errors.New("boom"), endsFirst: true, reply: "could not answer"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			number := int64(7)
			var mem *forge.Memory
			var svc *Service
			runner := &askRunner{res: agent.Result{Text: "Two things."}, err: tt.err}
			if tt.line {
				mem, svc, number = linePull(t, runner, true)
				addLine(mem, number, "dev", "/ai ask why b?")
			} else {
				mem, svc = setup(t, runner)
				mem.AddComment(number, "dev", "/ai ask what is left?")
			}
			addLabel(t, mem, number, labelWorking)
			runner.during = func() {
				if tt.endsFirst {
					dropLabel(t, mem, number, labelWorking)
				}
			}
			if _, err := svc.HandleIssue(ctx, number); err != nil {
				t.Fatal(err)
			}
			replied := someComment(mem, number, tt.reply)
			if tt.line {
				lines, err := mem.ListLineComments(ctx, number)
				if err != nil {
					t.Fatal(err)
				}
				replied = slices.ContainsFunc(lines, func(c forge.LineComment) bool { return strings.Contains(c.Body, tt.reply) })
			}
			if !replied || runner.calls != 1 {
				t.Errorf("replied %t after %d runs", replied, runner.calls)
			}
			is, _ := mem.GetIssue(ctx, number)
			if is.HasLabel(labelWorking) == tt.endsFirst || is.HasLabel(labelFailed) {
				t.Errorf("labels %v, agent ended first: %t", is.Labels, tt.endsFirst)
			}
		})
	}
}

// askRunner answers each run with the same result, after during.
type askRunner struct {
	res    agent.Result
	err    error
	during func()
	calls  int
}

func (r *askRunner) Run(context.Context, agent.Request) (agent.Result, error) {
	r.calls++
	r.during()
	return r.res, r.err
}

// AC-8 of #743: `/ai fix <text>` opens its fix part beside a working agent, whose label stays.
func TestAFixPartOpenedBesideAWorkingAgentLeavesItsLabel(t *testing.T) {
	mem, svc, _ := humanSetup(t)
	addLabel(t, mem, 5, labelWorking)
	command(t, mem, svc, "/ai fix export closed cards too")
	onlyPart(t, mem)
	if !hasLabel(t, mem, 5, labelWorking) {
		t.Error("ai/working is gone")
	}
}

// FR-8 of #743: a job that opens the fix part first leaves the reviewer's ai/working on, so the reviewer's run
// takes it off itself.
func TestAReviewerWhoseFixPartAnotherJobOpensTakesItsLabelOff(t *testing.T) {
	ctx := context.Background()
	runner := &hookRunner{scriptRunner: scriptRunner{replies: []agent.Result{{Text: fixReview}}}}
	mem, svc := v8Setup(t, runner, &fakeWork{})
	splitParent(t, mem, parentBranchOf5)
	runner.before = func() {
		mem.AddComment(5, "dev", "/ai fix export closed cards too")
		if _, err := nextJob(svc).HandleIssue(ctx, 5); err != nil {
			t.Error(err)
		}
		if !hasLabel(t, mem, 5, labelWorking) {
			t.Error("the other job took ai/working off")
		}
	}
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	onlyPart(t, mem)
	if hasLabel(t, mem, 5, labelWorking) {
		t.Errorf("ai/working is left on:\n%s", strings.Join(mem.Comments[5], "\n---\n"))
	}
}

// FR-8 of #743: `/ai stop` then `/ai resume` take the resolution's ai/working off, and another job's run then sets
// its own: the resolution leaves that one on.
func TestAStoppedAndResumedRunLeavesTheNextRunsLabel(t *testing.T) {
	ctx := context.Background()
	e := resolvingEnv(t, func(e *resolveEnv) {
		for _, c := range []string{"/ai stop", "/ai resume"} {
			e.mem.AddComment(5, "dev", c)
			if _, err := nextJob(e.svc).HandleIssue(ctx, 5); err != nil {
				t.Error(err)
			}
		}
		if hasLabel(t, e.mem, 5, labelWorking) || hasLabel(t, e.mem, 5, labelPaused) {
			t.Error("the ticket still has ai/working or ai/paused")
		}
		addLabel(t, e.mem, 5, labelWorking)
	}, agent.Result{Text: resolution})
	job := nextJob(e.svc)
	if err := job.AutoResolve(ctx, 5); err != nil {
		t.Fatal(err)
	}
	wantAgents(t, e.runner, "implementer")
	if !hasLabel(t, e.mem, 5, labelWorking) {
		t.Error("the resolution took the other run's ai/working off")
	}
	if ran, err := job.RunState(ctx, 5); err != nil || ran {
		t.Errorf("RunState beside the other run = %t, %v", ran, err)
	}
}

// The queue pass that replaced a run's ai/working by ai/queued puts it back (giveBack): the label is still the
// run's, unless another run claimed the ticket meanwhile.
func TestTheLabelTheQueuePassPutBack(t *testing.T) {
	for name, other := range map[string]bool{"for this run": false, "with the claim of another run": true} {
		t.Run(name, func(t *testing.T) {
			runner := &hookRunner{scriptRunner: scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: x (#4)\n\nx"}}}}
			mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"Makefile"}}}, nil)
			runner.before = func() {
				queueLabel(t, mem, 4)
				if other {
					mem.AddComment(4, "ai-bot", claimBody("12", runTag("reviewer", 1, 1)))
				}
				addLabel(t, mem, 4, labelWorking)
			}
			if ran, err := svc.RunState(context.Background(), 4); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if hasLabel(t, mem, 4, labelWorking) != other {
				t.Errorf("ai/working on: %t, want %t", !other, other)
			}
		})
	}
}

// labelFault is a forge on which the first call of one method fails.
type labelFault struct {
	*forge.Memory
	call   string
	failed bool
}

func (f *labelFault) fault(call string) error {
	if f.failed || f.call != call {
		return nil
	}
	f.failed = true
	return errors.New("HTTP 500")
}

func (f *labelFault) ListLabels(ctx context.Context) ([]forge.Label, error) {
	if err := f.fault("ListLabels"); err != nil {
		return nil, err
	}
	return f.Memory.ListLabels(ctx)
}

func (f *labelFault) GetIssue(ctx context.Context, n int64) (forge.Issue, error) {
	if err := f.fault("GetIssue"); err != nil {
		return forge.Issue{}, err
	}
	return f.Memory.GetIssue(ctx, n)
}

func (f *labelFault) LabelEvents(ctx context.Context, n int64) ([]forge.LabelEvent, error) {
	if err := f.fault("LabelEvents"); err != nil {
		return nil, err
	}
	return f.Memory.LabelEvents(ctx, n)
}

func (f *labelFault) AddIssueLabels(ctx context.Context, n int64, labels []string) error {
	if err := f.fault("AddIssueLabels"); err != nil {
		return err
	}
	return f.Memory.AddIssueLabels(ctx, n, labels)
}

// FR-8 of #743: a run that could not set ai/working does not hold it, so it leaves on the one another run sets.
func TestARunThatCouldNotSetItsLabelHoldsNone(t *testing.T) {
	ctx := context.Background()
	for name, tt := range map[string]struct {
		call   string // the call that fails
		paused bool
		mine   bool
	}{
		"set":                       {mine: true},
		"the labels are not listed": {call: "ListLabels"},
		"the ticket is not read":    {call: "GetIssue"},
		"the history is not read":   {call: "LabelEvents"},
		"the label is not added":    {call: "AddIssueLabels"},
		"the ticket is paused":      {paused: true},
	} {
		t.Run(name, func(t *testing.T) {
			mem, svc := setup(t, &askRunner{})
			if tt.paused {
				addLabel(t, mem, 7, labelPaused)
			}
			fault := &labelFault{Memory: mem, call: tt.call}
			svc.T = fault
			if mine := svc.setAgentLabel(ctx, 7, labelWorking); mine != tt.mine || hasLabel(t, mem, 7, labelWorking) != tt.mine {
				t.Errorf("mine = %t, ai/working on: %t, want %t", mine, hasLabel(t, mem, 7, labelWorking), tt.mine)
			}
			if fault.failed != (tt.call != "") {
				t.Fatalf("the call failed: %t", fault.failed)
			}
			addLabel(t, mem, 7, labelWorking) // another run's, unless this one's is on
			svc.setAgentLabel(ctx, 7, "")
			if hasLabel(t, mem, 7, labelWorking) == tt.mine {
				t.Errorf("ai/working on at the end: %t", tt.mine)
			}
		})
	}
}

// The same through a whole `/ai ask`, whose label call fails when it starts.
func TestAnAskThatCouldNotSetItsLabelLeavesAnotherRuns(t *testing.T) {
	runner := &askRunner{res: agent.Result{Text: "Two things."}}
	mem, svc := setup(t, runner)
	fault := &labelFault{Memory: mem, call: "ListLabels"}
	svc.T = fault
	runner.during = func() { addLabel(t, mem, 7, labelWorking) }
	mem.AddComment(7, "dev", "/ai ask what is left?")
	if _, err := svc.HandleIssue(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	if !fault.failed || runner.calls != 1 || !someComment(mem, 7, "Two things.") || !hasLabel(t, mem, 7, labelWorking) {
		t.Errorf("failed %t, %d runs, ai/working on: %t", fault.failed, runner.calls, hasLabel(t, mem, 7, labelWorking))
	}
}

// FR-8 of #743: a run that cannot tell at its end whose ai/working is on leaves it to the sweep.
func TestAnUnreadableHistoryLeavesTheLabel(t *testing.T) {
	ctx := context.Background()
	mem, svc := setup(t, &askRunner{})
	svc.setAgentLabel(ctx, 7, labelWorking)
	svc.T = &labelFault{Memory: mem, call: "LabelEvents"}
	svc.setAgentLabel(ctx, 7, "")
	if !hasLabel(t, mem, 7, labelWorking) {
		t.Error("ai/working is gone")
	}
}

// AC-9, EC-10 of #743: a person's review that requests changes moves the ticket at once, and the implementer
// starts only after the reviewer at work has ended: in its job where the platform starts none for the label.
func TestChangesRequestedDuringAReviewWaitForTheReviewer(t *testing.T) {
	for name, labelJobs := range map[string]bool{"label changes start jobs": true, "label changes start none": false} {
		t.Run(name, func(t *testing.T) {
			runner := &hookRunner{scriptRunner: scriptRunner{replies: []agent.Result{
				{Text: "COMMIT: x (#4)\n\nx"}, approves, {Text: "NEEDS_INPUT: which name?"},
			}}}
			mem, svc, _ := reviewSetup(t, runner)
			svc.LabelJobs = labelJobs
			runner.before = func() {
				if len(runner.tasks) != 1 {
					return
				}
				mem.AddReview(mem.Pulls[0].Number, "dev", forge.ReviewRequestChanges, "Rename it.")
				job, logs := logged(svc)
				steps(t, job, mem.Pulls[0].Number)
				if len(runner.tasks) != 1 || status(mem, 4) != "status/in-progress" || !hasLabel(t, mem, 4, labelWorking) {
					t.Errorf("%d runs, status %s, ai/working %t", len(runner.tasks), status(mem, 4), hasLabel(t, mem, 4, labelWorking))
				}
				wantHeldLine(t, logs.String(), "agent=implementer")
			}
			if ran, err := nextJob(svc).RunState(context.Background(), 4); err != nil || !ran { // the implementer
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			steps(t, nextJob(svc), 4) // the reviewer
			if labelJobs {
				wantAgents(t, &runner.scriptRunner, "implementer", "reviewer")
				steps(t, nextJob(svc), 4) // the job of the label's removal
			}
			wantAgents(t, &runner.scriptRunner, "implementer", "reviewer", "implementer")
			steps(t, nextJob(svc), 4)
			if len(runner.tasks) != 3 {
				t.Errorf("%d runs, want the implementer once", len(runner.tasks))
			}
		})
	}
}

// AC-13 of #743: the label a lost job left holds the reviewer until the sweep takes it off.
func TestAHeldReviewerRunsAfterTheSweepOfALostJob(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{approves}}
	e := newResolveEnv(t, "status/in-review", &fakeWork{merge: gitops.MergeResult{}})
	e.svc.Runner = runner
	e.mem.AddComment(5, "ai-bot", askClaim("12")) // a command's run, lost
	e.mem.SetRun(failed(12))
	addLabel(t, e.mem, 5, labelWorking)
	wantHeld(t, e.mem, e.svc, 5, "reviewer")

	sweep := Sweep{T: e.mem, Bot: "ai-bot", Catalog: e.svc.States.Catalog, Log: slog.New(slog.NewTextHandler(new(bytes.Buffer), nil))}
	if _, err := sweep.Run(ctx, time.Now().Add(20*time.Minute), 70*time.Minute); err != nil {
		t.Fatal(err)
	}
	if hasLabel(t, e.mem, 5, labelWorking) {
		t.Fatal("the sweep left ai/working on")
	}
	for range 2 {
		if _, err := nextJob(e.svc).RunState(ctx, 5); err != nil {
			t.Fatal(err)
		}
	}
	wantAgents(t, runner, "reviewer")
}

// NFR-1 of #743: with nothing held, a run costs at most one more read of the ticket than its claim did.
func TestAClaimReadsTheTicketOnce(t *testing.T) {
	ctx := context.Background()
	mem, svc := workSetup(t, nil, &fakeWork{}, nil)
	counting := &countingGets{Memory: mem}
	svc.T = counting
	claim, err := mem.Comment(ctx, 4, claimPrefix+" working")
	if err != nil {
		t.Fatal(err)
	}
	if stands, err := svc.claimStands(ctx, 4, claim.ID, "agent", "implementer"); err != nil || !stands {
		t.Fatalf("claimStands = %t, %v", stands, err)
	}
	if counting.gets != 1 || counting.others != 0 {
		t.Errorf("%d reads of the ticket and %d of its comments, want 1 and 0", counting.gets, counting.others)
	}
}

type countingGets struct {
	*forge.Memory
	gets, others int
}

func (f *countingGets) GetIssue(ctx context.Context, n int64) (forge.Issue, error) {
	f.gets++
	return f.Memory.GetIssue(ctx, n)
}

func (f *countingGets) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	f.others++
	return f.Memory.ListComments(ctx, n)
}
