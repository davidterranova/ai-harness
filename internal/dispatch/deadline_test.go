package dispatch

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

// jobClock is a clock the tests move, so no test waits for the deadline.
type jobClock struct{ t time.Time }

func (c *jobClock) now() time.Time { return c.t }

var jobStart = time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)

// withJobDeadline gives the service a 55-minute job that started at jobStart, and returns its clock.
func withJobDeadline(svc *Service) *jobClock {
	c := &jobClock{t: jobStart}
	svc.Now = c.now
	svc.JobTimeout = 55 * time.Minute
	svc.Deadline = jobStart.Add(50 * time.Minute)
	return c
}

// funcRunner answers each run with a function.
type funcRunner func(ctx context.Context) error

func (f funcRunner) Run(ctx context.Context, _ agent.Request) (agent.Result, error) {
	return agent.Result{}, f(ctx)
}

func TestTheJobDeadlineStopsAnImplementerRun(t *testing.T) {
	tests := []struct {
		name string
		// agentErr is what the agent call returns once the clock is moved by moveTo.
		moveTo   time.Duration
		agentErr error
		pushes   int
		want     []string
		notWant  []string
	}{
		{"the deadline passes during the agent call", 51 * time.Minute, errors.New("agent implementer timed out after 40m0s"), 1,
			[]string{"job's time ran out", "job timeout 55m0s", "/ai retry", "unfinished work is on the branch"}, []string{"timed out after", "discarded"}},
		{"another failure before the deadline", 10 * time.Minute, errors.New("agent implementer crashed"), 0,
			[]string{"implementer crashed", "/ai retry"}, []string{"job's time ran out", "unfinished work"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			work := &fakeWork{changed: [][]string{{"x.go"}}}
			var clock *jobClock
			runner := funcRunner(func(rctx context.Context) error {
				if dl, ok := rctx.Deadline(); !ok || !dl.Equal(jobStart.Add(45*time.Minute)) {
					t.Errorf("the agent's deadline = %v, %t; want the job deadline less the check reserve", dl, ok)
				}
				clock.t = jobStart.Add(tt.moveTo)
				return tt.agentErr
			})
			mem, svc := workSetup(t, runner, work, nil)
			clock = withJobDeadline(svc)

			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if len(work.pushed) != tt.pushes || len(work.commits) != tt.pushes || len(mem.Pulls) != tt.pushes {
				t.Errorf("pushed %v, commits %q, %d pull requests; want %d of each", work.pushed, work.commits, len(mem.Pulls), tt.pushes)
			}
			is, _ := mem.GetIssue(ctx, 4)
			if !is.HasLabel("ai/failed") || is.HasLabel("ai/working") {
				t.Errorf("labels = %v", is.Labels)
			}
			report := lastComment(mem, 4)
			for _, w := range tt.want {
				if !strings.Contains(report, w) {
					t.Errorf("report misses %q:\n%s", w, report)
				}
			}
			for _, w := range tt.notWant {
				if strings.Contains(report, w) {
					t.Errorf("report holds %q:\n%s", w, report)
				}
			}
		})
	}
}

func TestACheckStoppedByTheJobDeadlineIsNoFailingCheckAndMakesNoNewAttempt(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{changed: [][]string{{"x.go"}}}
	runner := &scriptRunner{replies: []agent.Result{{Text: implementerReport}, {Text: implementerReport}}}
	var clock *jobClock
	checks := func(context.Context, string, string) (string, error) {
		clock.t = jobStart.Add(51 * time.Minute)
		return "", errors.New("signal: killed")
	}
	mem, svc := workSetup(t, runner, work, checks)
	clock = withJobDeadline(svc)

	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if len(runner.tasks) != 1 {
		t.Errorf("%d attempts, want 1: a stopped check is not a failing check", len(runner.tasks))
	}
	if c := lastComment(mem, 4); !strings.Contains(c, "job's time ran out") || strings.Contains(c, "still fails") {
		t.Errorf("report:\n%s", c)
	}
	if is, _ := mem.GetIssue(ctx, 4); !is.HasLabel("ai/failed") {
		t.Errorf("labels = %v", is.Labels)
	}
}

// The unfinished work could not be pushed, so its CI patch has no pull request to go to.
func TestARunStoppedByTheJobDeadlineKeepsTheCIPatchInItsReport(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{changed: [][]string{{".gitea/workflows/release.yaml", "x.go"}, {"x.go"}}, pushErr: errDenied}
	runner := &scriptRunner{replies: []agent.Result{{Text: implementerReport}}}
	var clock *jobClock
	checks := func(context.Context, string, string) (string, error) {
		clock.t = jobStart.Add(51 * time.Minute)
		return "", errors.New("signal: killed")
	}
	mem, svc := workSetup(t, runner, work, checks)
	clock = withJobDeadline(svc)

	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	c := lastComment(mem, 4)
	for _, want := range []string{"job's time ran out", "### CI changes for you to apply", "diff --git a/.gitea/workflows/release.yaml"} {
		if !strings.Contains(c, want) {
			t.Errorf("deadline report lacks %q:\n%s", want, c)
		}
	}
}

func TestAStateAgentDueAfterTheDeadlineDoesNotStartAndRetryStartsIt(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{changed: [][]string{{"x.go"}}}
	runner := &scriptRunner{replies: []agent.Result{{Text: implementerReport}}}
	mem, svc := workSetup(t, runner, work, nil)
	clock := withJobDeadline(svc)
	clock.t = jobStart.Add(51 * time.Minute)

	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if len(runner.tasks) != 0 {
		t.Fatalf("the agent started after the deadline")
	}
	if is, _ := mem.GetIssue(ctx, 4); !is.HasLabel("ai/failed") {
		t.Errorf("labels = %v", is.Labels)
	}
	if c := lastComment(mem, 4); !strings.Contains(c, "ran out of time") || !strings.Contains(c, "/ai retry") || strings.Contains(c, "Still active after") {
		t.Errorf("comment:\n%s", c)
	}

	// The next job has a full job timeout.
	mem.AddComment(4, "dev", "/ai retry")
	if _, err := svc.HandleIssue(ctx, 4); err != nil {
		t.Fatal(err)
	}
	svc.Deadline = clock.t.Add(50 * time.Minute)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if len(runner.tasks) != 1 {
		t.Errorf("%d runs after /ai retry, want 1", len(runner.tasks))
	}
}

// EC-4, EC-6, AC-15, #789: the reviewer finishes after the deadline; its review and the fix part are
// written, and the part is not started, nor marked as failed.
func TestAFixPartOpenedAfterTheDeadlineIsNotStarted(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{merge: gitops.MergeResult{Merged: true}, changed: [][]string{{"a.go"}}}
	var clock *jobClock
	script := &scriptRunner{replies: []agent.Result{{Text: fixReview}, {Text: implementerReport}}}
	runner := &afterRunner{Runner: script, after: func() { clock.t = jobStart.Add(51 * time.Minute) }}
	mem, svc := v8Setup(t, runner, work)
	clock = withJobDeadline(svc)
	splitParent(t, mem, parentBranchOf5)

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	part := onlyPart(t, mem)
	if reviews, _ := mem.ListReviews(ctx, mem.Pulls[0].Number); len(reviews) != 1 {
		t.Errorf("%d reviews, want the parent's review delivered after the deadline", len(reviews))
	}
	if err := svc.RunOpened(ctx); err != nil {
		t.Fatalf("RunOpened: %v", err)
	}
	if len(script.tasks) != 1 {
		t.Errorf("%d runs, want the reviewer's only", len(script.tasks))
	}
	wantNotStarted(t, mem, part.Number)
}

// wantNotStarted checks that a part is told that its agent did not start in this job, and that it is
// neither failed nor claimed. The job starts no other one for a label change (LabelJobs is off).
func wantNotStarted(t *testing.T, mem *forge.Memory, part int64) {
	t.Helper()
	is, _ := mem.GetIssue(context.Background(), part)
	if is.HasLabel("ai/failed") || is.HasLabel("ai/working") || claims(mem, part, "implementer") != 0 ||
		!someComment(mem, part, "did not start in this job") || !someComment(mem, part, "/ai retry") {
		t.Errorf("part #%d: labels %v, comments:\n%s", part, is.Labels, joinBodies(mustComments(t, mem, part)))
	}
}

// lateReview runs the reviewer of #5 so that it opens a fix part and ends after the job deadline.
func lateReview(t *testing.T) (*forge.Memory, *Service, forge.Issue) {
	t.Helper()
	work := &fakeWork{merge: gitops.MergeResult{Merged: true}, changed: [][]string{{"a.go"}}}
	var clock *jobClock
	script := &scriptRunner{replies: []agent.Result{{Text: fixReview}, {Text: implementerReport}}}
	runner := &afterRunner{Runner: script, after: func() { clock.t = jobStart.Add(51 * time.Minute) }}
	mem, svc := v8Setup(t, runner, work)
	clock = withJobDeadline(svc)
	splitParent(t, mem, parentBranchOf5)
	if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	return mem, svc, onlyPart(t, mem)
}

// EC-5, AC-16, NFR-3: a part another job has claimed gets no comment and no label change from this job.
func TestAFixPartClaimedByAnotherJobIsLeftAloneAfterTheDeadline(t *testing.T) {
	ctx := context.Background()
	mem, svc, part := lateReview(t)
	events, err := mem.LabelEvents(ctx, part.Number)
	if err != nil {
		t.Fatal(err)
	}
	entry := entryID(events, "status/in-progress")
	mem.AddComment(part.Number, "ai-bot", "⏳ The `implementer` agent is working on this ticket. [Run log](https://git/run/9)\n\n"+runTag("implementer", entry, 1))
	before, _ := mem.GetIssue(ctx, part.Number)
	commentsBefore := len(mustComments(t, mem, part.Number))

	if err := svc.RunOpened(ctx); err != nil {
		t.Fatalf("RunOpened: %v", err)
	}
	after, _ := mem.GetIssue(ctx, part.Number)
	if !reflect.DeepEqual(before.Labels, after.Labels) {
		t.Errorf("labels changed from %v to %v", before.Labels, after.Labels)
	}
	if got := len(mustComments(t, mem, part.Number)); got != commentsBefore {
		t.Errorf("%d comments, want the %d from before:\n%s", got, commentsBefore, joinBodies(mustComments(t, mem, part.Number)))
	}
	if someComment(mem, part.Number, "did not start") {
		t.Error("this job reported on a part another job claimed")
	}
}

// EC-6, AC-17, #789: no fix part reached after the deadline starts, and each is told so.
func TestNoFixPartReachedAfterTheDeadlineStarts(t *testing.T) {
	ctx := context.Background()
	mem, svc, first := lateReview(t)
	second, err := mem.CreatePart(ctx, 5, "second part", "body", []string{"workflow/feature@8", "status/in-progress"})
	if err != nil {
		t.Fatal(err)
	}
	svc.opened = append(svc.opened, openedPart{ticket: 5, part: second.Number, fix: true})

	if err := svc.RunOpened(ctx); err != nil {
		t.Fatalf("RunOpened: %v", err)
	}
	for _, p := range []forge.Issue{first, second} {
		wantNotStarted(t, mem, p.Number)
	}
}

// #789: a fix part whose implementer did not start says what starts it: the job of its label change on
// Gitea, `/ai retry` on GitHub, where needs/you then asks for a person, and the command starts it.
func TestAFixPartNotStartedSaysWhatStartsIt(t *testing.T) {
	const byItself, byRetry = "The job that this label change starts runs it.", "Comment `/ai retry` to start it."
	for name, tt := range map[string]struct {
		labelJobs bool
		want, not string
	}{
		"Gitea":  {labelJobs: true, want: byItself, not: byRetry},
		"GitHub": {labelJobs: false, want: byRetry, not: byItself},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc, part := lateReview(t)
			svc.LabelJobs = tt.labelJobs
			if err := svc.RunOpened(ctx); err != nil {
				t.Fatalf("RunOpened: %v", err)
			}
			if !someComment(mem, part.Number, tt.want) || someComment(mem, part.Number, tt.not) {
				t.Errorf("comments:\n%s", joinBodies(mustComments(t, mem, part.Number)))
			}
			svc.SettleTickets(ctx, 5)
			wantNeedsYou(t, mem, part.Number, !tt.labelJobs, "at the end of the job")
			if tt.labelJobs {
				return
			}

			// The job of the command has its full time.
			svc.Deadline = svc.now().Add(50 * time.Minute)
			mem.AddComment(part.Number, "dev", "/ai retry")
			if _, err := svc.HandleIssue(ctx, part.Number); err != nil {
				t.Fatal(err)
			}
			if ran, err := svc.RunState(ctx, part.Number); err != nil || !ran || claims(mem, part.Number, "implementer") != 1 {
				t.Errorf("RunState after /ai retry = %t, %v; comments:\n%s", ran, err, joinBodies(mustComments(t, mem, part.Number)))
			}
		})
	}
}

// #789: where no job starts for a label change, a fix part left for `/ai retry` waits for a person: the
// reconcile neither queues it while another agents run is active nor fails it later, and the command is
// queued as any other.
func TestAFixPartLeftForRetryIsNeitherQueuedNorFailed(t *testing.T) {
	for name, queuedEarly := range map[string]bool{
		"not queued yet": false,
		"queued by a reconcile before the job reached it": true,
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc, part := lateReview(t)
			e := queueEnvOf(t, mem, svc)
			svc.LabelJobs = false
			run := forge.Run{ID: 1, Status: forge.RunQueued, Workflow: agentsWorkflow}
			mem.SetRun(run)
			if queuedEarly {
				e.reconcile()
				e.want(part.Number, "before the note", labelQueued)
			}
			if err := svc.RunOpened(ctx); err != nil {
				t.Fatalf("RunOpened: %v", err)
			}
			svc.SettleTickets(ctx, 5)

			e.reconcile()
			e.want(part.Number, "with an active run")
			settleReconcile(t, svc)
			wantNeedsYou(t, mem, part.Number, true, "with an active run")

			run.Status = forge.RunCompleted
			mem.SetRun(run)
			for range 2 {
				if n := e.reconcile(); n != 0 {
					t.Errorf("the reconcile failed %d tickets", n)
				}
				e.want(part.Number, "with no active run")
			}
			settleReconcile(t, svc)
			wantNeedsYou(t, mem, part.Number, true, "with no active run")

			mem.AddComment(part.Number, "dev", "/ai retry")
			e.reconcile()
			e.want(part.Number, "with a pending /ai retry", labelQueued)

			// Once acknowledged, the run waits for a runner again, not for a person.
			if _, err := svc.HandleIssue(ctx, part.Number); err != nil {
				t.Fatal(err)
			}
			is, err := mem.GetIssue(ctx, part.Number)
			if err != nil {
				t.Fatal(err)
			}
			if v, err := svc.viewTicket(ctx, is); err != nil || len(v.due) != 1 || v.due[0].kind != dueState {
				t.Errorf("due after /ai retry = %+v, %v; want the implementer's run", v.due, err)
			}
		})
	}
}

// #789: a fix part starts in the job that opened it when the job has the implementer's timeout left.
func TestAFixPartWithTimeLeftStartsInTheJobThatOpenedIt(t *testing.T) {
	ctx := context.Background()
	mem, svc, part := lateReview(t)
	a, err := svc.Agents.Agent("implementer")
	if err != nil {
		t.Fatal(err)
	}
	// Room for the check reserve too, which the fixture's short timeout does not cover.
	svc.Deadline = svc.now().Add(a.Timeout + 10*time.Minute)
	if err := svc.RunOpened(ctx); err != nil {
		t.Fatalf("RunOpened: %v", err)
	}
	if n := claims(mem, part.Number, "implementer"); n != 1 || someComment(mem, part.Number, "did not start") {
		t.Errorf("%d implementer runs, want 1:\n%s", n, joinBodies(mustComments(t, mem, part.Number)))
	}
}

// #789: a fix part's implementer starts in the reviewer's job only with its timeout left; else a job of
// its own runs it, and the part is not marked as failed.
func TestAFixPartWithoutTimeLeftIsLeftForAJobOfItsOwn(t *testing.T) {
	// The jobs of a label change: Gitea starts them for the part, GitHub does not.
	for name, labelJobs := range map[string]bool{"Gitea": true, "GitHub": false} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			work := &fakeWork{merge: gitops.MergeResult{Merged: true}, changed: [][]string{{"a.go"}}}
			var clock *jobClock
			script := &scriptRunner{replies: []agent.Result{{Text: fixReview}, {Text: implementerReport}}}
			// The review ends 7 minutes before the job deadline.
			runner := &afterRunner{Runner: script, after: func() { clock.t = jobStart.Add(43 * time.Minute) }}
			mem, svc := v8Setup(t, runner, work)
			// The agents of v8Setup, with the implementer's timeout at 40m.
			cfg, err := agent.Load(fsys(map[string]string{
				"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntimeout: 40m\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
				"agents/reviewer.yaml":    "name: reviewer\nprompt: p.md\ntools: { allow: [Read] }\ncan: { review: true }\n",
			}))
			if err != nil {
				t.Fatal(err)
			}
			svc.Agents = cfg
			clock = withJobDeadline(svc)
			svc.LabelJobs = labelJobs
			splitParent(t, mem, parentBranchOf5)

			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			part := onlyPart(t, mem)
			if err := svc.RunOpened(ctx); err != nil {
				t.Fatalf("RunOpened: %v", err)
			}
			if len(script.tasks) != 1 {
				t.Fatalf("%d runs with 7m left of the job, want the reviewer's only: the implementer's timeout is 40m", len(script.tasks))
			}
			is, _ := mem.GetIssue(ctx, part.Number)
			if is.HasLabel("ai/failed") || is.HasLabel("ai/working") {
				t.Errorf("part labels = %v, comments:\n%s", is.Labels, joinBodies(mustComments(t, mem, part.Number)))
			}

			// A job of its own has the time.
			clock.t = jobStart.Add(time.Hour)
			svc.Deadline = clock.t.Add(50 * time.Minute)
			if ran, err := svc.RunState(ctx, part.Number); err != nil || !ran || len(script.tasks) != 2 {
				t.Errorf("the part's own job: RunState = %t, %v, %d runs; want the implementer's", ran, err, len(script.tasks))
			}
		})
	}
}

// afterRunner runs a function once an agent call ended.
type afterRunner struct {
	agent.Runner
	after func()
}

func (a *afterRunner) Run(ctx context.Context, req agent.Request) (agent.Result, error) {
	res, err := a.Runner.Run(ctx, req)
	a.after()
	return res, err
}

func TestACommandAfterTheDeadlineIsAnsweredWithoutTheAgent(t *testing.T) {
	ctx := context.Background()
	fake := &fakeRunner{res: agent.Result{Text: "an answer"}}
	var clock *jobClock
	runner := &afterRunner{Runner: fake, after: func() { clock.t = jobStart.Add(51 * time.Minute) }}
	mem, svc := setup(t, runner)
	clock = withJobDeadline(svc)
	mem.AddComment(7, "dev", "/ai ask first?")
	mem.AddComment(7, "dev", "/ai ask second?")

	if _, err := svc.HandleIssue(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if len(fake.calls) != 1 {
		t.Fatalf("%d agent runs, want the first command's only", len(fake.calls))
	}
	comments := joinBodies(mustComments(t, mem, 7))
	if !strings.Contains(comments, "an answer") {
		t.Errorf("the answered command is gone:\n%s", comments)
	}
	if !strings.Contains(comments, "time ran out") || !strings.Contains(comments, "Post the command again") {
		t.Errorf("the later command has no out-of-time reply:\n%s", comments)
	}
}
