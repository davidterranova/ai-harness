package dispatch

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// queueForge counts the lists of the active runs, and fails them with err.
type queueForge struct {
	*forge.Memory
	lists int
	err   error
}

func (f *queueForge) ActiveRuns(ctx context.Context, workflow string) ([]forge.Run, error) {
	f.lists++
	if f.err != nil {
		return nil, f.err
	}
	return f.Memory.ActiveRuns(ctx, workflow)
}

// queueEnv is ticket #4 in In Progress on feature@2, whose implementer is due, on a platform that starts a
// job for a label (Gitea).
type queueEnv struct {
	t    *testing.T
	mem  *forge.Memory
	f    *queueForge
	svc  *Service
	logs *bytes.Buffer
}

func newQueueEnv(t *testing.T) *queueEnv {
	t.Helper()
	mem, svc := workSetup(t, nil, &fakeWork{changed: [][]string{{"Makefile"}}}, nil)
	cfg, err := agent.Load(fsys(map[string]string{
		"agents/assistant.yaml":   "name: assistant\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true }\n",
		"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents = cfg
	return queueEnvOf(t, mem, svc)
}

func queueEnvOf(t *testing.T, mem *forge.Memory, svc *Service) *queueEnv {
	t.Helper()
	e := &queueEnv{t: t, mem: mem, f: &queueForge{Memory: mem}, svc: svc, logs: &bytes.Buffer{}}
	svc.T, svc.LabelJobs = e.f, true
	svc.Log = slog.New(slog.NewTextHandler(e.logs, nil))
	svc.EnsureAgentLabel = func(ctx context.Context, name string) error {
		_, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: name})
		return err
	}
	return e
}

// label sets the ticket's ai/* label, "" for none, with the block of its description.
func (e *queueEnv) label(n int64, label string) {
	e.t.Helper()
	ctx := context.Background()
	if label == labelQueued {
		if err := e.svc.EnsureAgentLabel(ctx, label); err != nil {
			e.t.Fatal(err)
		}
	}
	e.svc.setAgentLabel(ctx, n, label)
	e.svc.syncNext(ctx, n)
}

// want checks the ticket's ai/* labels.
func (e *queueEnv) want(n int64, step string, labels ...string) {
	e.t.Helper()
	is, err := e.mem.GetIssue(context.Background(), n)
	if err != nil {
		e.t.Fatal(err)
	}
	if got := agentLabelsOf(is); !slices.Equal(got, labels) {
		e.t.Fatalf("%s: labels = %v, want %v\n%s", step, got, labels, e.logs)
	}
}

// reconcile is the queue pass of one reconcile, with no board sync in between.
func (e *queueEnv) reconcile() int {
	ctx := context.Background()
	svc := *e.svc
	return svc.QueueTickets(ctx, svc.QueuedBefore(ctx))
}

// job is an agents job on the ticket: its commands, its state agent, then the settle step. It returns the
// agent runs it made.
func (e *queueEnv) job(n int64, replies ...agent.Result) int {
	e.t.Helper()
	ctx := context.Background()
	runner := &scriptRunner{replies: replies}
	svc := *e.svc
	svc.Runner, svc.queueHook = runner, nil
	if _, err := svc.HandleIssue(ctx, n); err != nil {
		e.t.Fatal(err)
	}
	if _, err := svc.RunState(ctx, n); err != nil {
		e.t.Fatal(err)
	}
	svc.SettleQueue(ctx, n)
	return len(runner.tasks)
}

// notices are the comments that say a run never started.
func (e *queueEnv) notices(n int64) []string {
	comments, _ := e.mem.ListComments(context.Background(), n)
	var out []string
	for _, c := range comments {
		if unstarted(c) {
			out = append(out, c.Body)
		}
	}
	return out
}

// report ends the implementer's round 1 with the ticket still in its state, so that no agent is due.
func (e *queueEnv) report(n int64, extra string) {
	e.t.Helper()
	events, err := e.mem.LabelEvents(context.Background(), n)
	if err != nil {
		e.t.Fatal(err)
	}
	e.mem.AddComment(n, "ai-bot", "a report\n\n"+extra+runTag("implementer", entryID(events, "status/in-progress"), 1))
}

var implemented = agent.Result{Text: "COMMIT: build: add a Makefile (#4)\n\nDone.", Turns: 3}

// AC-1 (the label is created and added), AC-2, AC-3, AC-4, AC-8, AC-17, AC-20, FR-2: what one sync of a
// ticket leaves of its labels.
func TestSyncKeepsTheQueuedLabel(t *testing.T) {
	const question = "<!-- ai-harness:question -->"
	type env = queueEnv
	tests := map[string]struct {
		before  string // the ticket's ai/* label
		prepare func(e *env)
		want    []string
		log     string // what the log says of the change (NFR-5)
	}{
		"the state's agent is due": {want: []string{labelQueued}, log: `msg="ai/queued added: a run waits for a runner" issue=4 agent=implementer`},
		"nothing is due":           {prepare: func(e *env) { e.report(4, "") }},
		"hand-added, nothing due": {before: labelQueued, prepare: func(e *env) { e.report(4, "") },
			log: `msg="ai/queued removed: no run is due" issue=4 agent=implementer`},
		"an answer over needs-input": {before: labelNeedsInput, prepare: func(e *env) {
			e.report(4, question)
			e.mem.AddComment(4, "dev", "the second option")
		}, want: []string{labelQueued}},
		"/ai fix over needs-input": {before: labelNeedsInput, prepare: func(e *env) {
			e.report(4, question)
			e.mem.AddComment(4, "dev", "/ai fix use tabs")
		}, want: []string{labelQueued}},
		"/ai retry over failed": {before: labelFailed, prepare: func(e *env) {
			e.report(4, "")
			e.mem.AddComment(4, "dev", "/ai retry")
		}, want: []string{labelQueued}},
		"/ai ask over failed": {before: labelFailed, prepare: func(e *env) {
			e.report(4, "")
			e.mem.AddComment(4, "dev", "/ai ask why?")
		}, want: []string{labelFailed}},
		"/ai ask alone": {prepare: func(e *env) {
			e.report(4, "")
			e.mem.AddComment(4, "dev", "/ai ask why?")
		}, want: []string{labelQueued}},
		"an unknown command": {prepare: func(e *env) {
			e.report(4, "")
			e.mem.AddComment(4, "dev", "/ai dance")
		}},
		"a command by a stranger": {prepare: func(e *env) {
			e.report(4, "")
			e.mem.AddComment(4, "stranger", "/ai retry")
		}},
		"working stays":  {before: labelWorking, want: []string{labelWorking}},
		"paused stays":   {before: labelPaused, want: []string{labelPaused}},
		"deferred stays": {before: labelDeferred, want: []string{labelDeferred}},
		"the harness is paused": {before: labelQueued, prepare: func(e *env) {
			e.svc.Paused = true
		}},
		"an ignored ticket": {before: labelQueued, prepare: func(e *env) {
			if _, err := e.mem.EnsureLabel(context.Background(), forge.LabelSpec{Name: labelIgnore}); err != nil {
				e.t.Fatal(err)
			}
			if err := e.mem.AddIssueLabels(context.Background(), 4, []string{labelIgnore}); err != nil {
				e.t.Fatal(err)
			}
		}},
		"a closed ticket gets no label": {prepare: func(e *env) {
			if err := e.mem.CloseIssue(context.Background(), 4); err != nil {
				e.t.Fatal(err)
			}
		}},
		// Rule 4: another job claimed the run and labels the ticket next.
		"a claimed run": {before: labelQueued, prepare: func(e *env) {
			e.mem.AddComment(4, "ai-bot", "⏳ on it. [Run log](https://git/run/9)\n\n"+runTag("implementer", queueEntry(e, 4), 1))
		}, want: []string{labelWorking}, log: `msg="ai/queued replaced: a job runs the agent" issue=4 agent=implementer`},
		"a claimed command": {before: labelQueued, prepare: func(e *env) {
			e.report(4, "")
			e.mem.AddComment(4, "dev", "/ai ask why?")
			e.mem.AddComment(4, "ai-bot", "⏳ on it. [Run log](https://git/run/9)\n\n"+Marker(lastID(e.mem, 4, "dev")))
		}, want: []string{labelWorking}, log: `msg="ai/queued replaced: a job runs the agent" issue=4 agent="/ai ask"`},
	}
	// FR-2: the commands that start no agent are no due run.
	for _, verb := range []string{"stop", "migrate", "apply-ci", "dismiss-ci", "tests-run", "dismiss-tests"} {
		tests["/ai "+verb+" waits for no agent"] = struct {
			before  string
			prepare func(e *env)
			want    []string
			log     string
		}{prepare: func(e *env) {
			e.report(4, "")
			e.mem.AddComment(4, "dev", "/ai "+verb)
		}}
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newQueueEnv(t)
			e.label(4, tt.before)
			if tt.prepare != nil {
				tt.prepare(e)
			}
			e.svc.QueueTicket(context.Background(), 4)
			e.want(4, "after the sync", tt.want...)
			if !strings.Contains(e.logs.String(), tt.log) {
				t.Errorf("the log lacks %s:\n%s", tt.log, e.logs)
			}
			if e.f.lists != 0 {
				t.Errorf("the sync listed the active runs %d times", e.f.lists)
			}
		})
	}
}

func queueEntry(e *queueEnv, n int64) int64 {
	events, err := e.mem.LabelEvents(context.Background(), n)
	if err != nil {
		e.t.Fatal(err)
	}
	return entryID(events, "status/in-progress")
}

// FR-2: a new issue the engine places by itself is a due run of the entry state's agent, before any board
// sync placed it.
func TestAnIssueToPlaceIsADueRun(t *testing.T) {
	for level, want := range map[project.Autonomy][]string{project.AutonomyAuto: {"refiner"}, project.AutonomyGuided: nil} {
		t.Run(string(level), func(t *testing.T) {
			mem, svc := autoSetup(t, nil, "feature@10", "status/refinement", originalRequest, level)
			svc.States.Project.Enabled = map[string]int{"feature": 10}
			svc.States.Project.DefaultWorkflow = "feature"
			mem.AddIssue(6, true)
			is, err := mem.GetIssue(context.Background(), 6)
			if err != nil {
				t.Fatal(err)
			}
			v, err := svc.viewTicket(context.Background(), is)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, d := range v.due {
				if d.kind != duePlace || d.person {
					t.Errorf("due run = %+v, want a placement by the engine", d)
				}
				got = append(got, d.agent)
			}
			if !slices.Equal(got, want) {
				t.Errorf("due agents = %v, want %v", got, want)
			}
		})
	}
}

// AC-6: the job that runs the agent replaces ai/queued by ai/working, and leaves neither.
func TestTheJobReplacesQueuedByWorking(t *testing.T) {
	e := newQueueEnv(t)
	e.svc.QueueTicket(context.Background(), 4)
	e.want(4, "queued", labelQueued)
	runner := runnerFunc(func(context.Context, agent.Request) (agent.Result, error) {
		e.want(4, "while the agent runs", labelWorking)
		return implemented, nil
	})
	svc := *e.svc
	svc.Runner = runner
	if ran, err := svc.RunState(context.Background(), 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	svc.SettleQueue(context.Background(), 4)
	e.want(4, "after the job")
}

// runnerFunc is an agent runner made of a function.
type runnerFunc func(context.Context, agent.Request) (agent.Result, error)

func (f runnerFunc) Run(ctx context.Context, req agent.Request) (agent.Result, error) {
	return f(ctx, req)
}

// AC-7: a reviewer with no pull request to review is not due: the job takes the label off, and no later
// sync adds it.
func TestAReviewerWithNoPullRequestIsNotQueued(t *testing.T) {
	mem, svc := v7Setup(t, nil, "status/in-review", &fakeWork{})
	e := queueEnvOf(t, mem, svc)
	e.label(5, labelQueued)
	if n := e.job(5); n != 0 {
		t.Fatalf("%d agents ran", n)
	}
	e.want(5, "after the job")
	if got := withBot(mem, 5, "nothing to review yet"); got == "" {
		t.Error("the job did not say there is nothing to review")
	}
	svc.QueueTicket(context.Background(), 5)
	e.reconcile()
	e.want(5, "after a sync and a reconcile")
}

// AC-34, EC-16: on a platform that starts no job for a label, what a person's act made due is queued with no
// active run, and the next reconcile reports it, without saying that a job was lost.
func TestAPersonsActIsQueuedWithoutLabelJobs(t *testing.T) {
	for name, tt := range map[string]struct{ comment, next string }{
		"/ai fix":   {"/ai fix use tabs", "@dev's command, `/ai fix use tabs`: post it again"},
		"an answer": {"the second option", "The `implementer` agent: comment `/ai retry`"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newQueueEnv(t)
			e.svc.LabelJobs = false
			e.report(4, questionMarker)
			e.label(4, labelNeedsInput)
			e.mem.AddComment(4, "dev", tt.comment)
			if n := e.reconcile(); n != 0 {
				t.Fatalf("the first reconcile failed %d tickets", n)
			}
			e.want(4, "after the first reconcile", labelQueued)
			if n := e.reconcile(); n != 1 {
				t.Fatalf("the second reconcile failed %d tickets, want 1\n%s", n, e.logs)
			}
			e.want(4, "after the second reconcile", labelFailed)
			got := e.notices(4)
			if len(got) != 1 {
				t.Fatalf("%d comments, want 1", len(got))
			}
			if !strings.Contains(got[0], "no job took it") || !strings.Contains(got[0], tt.next) || strings.Contains(got[0], "lost") {
				t.Errorf("the comment is wrong:\n%s", got[0])
			}
			if n := e.job(4); n != 0 {
				t.Errorf("a late job ran %d agents", n)
			}
		})
	}
}

// AC-9, AC-10, AC-11, AC-14, FR-10, FR-11, NFR-5: the first reconcile queues a ticket, the second
// fails it with one comment; a late job then runs nothing, and `/ai retry` runs the agent once.
func TestARunThatNeverStartsFails(t *testing.T) {
	for name, tt := range map[string]struct {
		labelJobs   bool
		says, never string
	}{
		"gitea":  {true, "its job ended or was lost before it took the ticket", "no job took it"},
		"github": {false, "no job took it", "lost"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newQueueEnv(t)
			e.svc.LabelJobs = tt.labelJobs
			if !tt.labelJobs { // the sync adds it there: the reconcile needs an active run (EC-16)
				e.svc.QueueTicket(context.Background(), 4)
			} else if n := e.reconcile(); n != 0 {
				t.Fatalf("the first reconcile failed %d tickets", n)
			}
			e.want(4, "queued", labelQueued)
			if n := e.reconcile(); n != 1 {
				t.Fatalf("the next reconcile failed %d tickets, want 1\n%s", n, e.logs)
			}
			e.want(4, "failed", labelFailed)
			notices := e.notices(4)
			if len(notices) != 1 {
				t.Fatalf("%d comments, want 1", len(notices))
			}
			for _, want := range []string{tt.says, "`implementer` agent: comment `/ai retry`", "`agents` runs in the **Actions** tab"} {
				if !strings.Contains(notices[0], want) {
					t.Errorf("the comment lacks %q:\n%s", want, notices[0])
				}
			}
			if strings.Contains(notices[0], tt.never) {
				t.Errorf("the comment says %q:\n%s", tt.never, notices[0])
			}
			if runs, _ := usage.ReadAll(notices[0]); len(runs) != 0 || sweptClaim(notices[0]) {
				t.Errorf("the comment reads as a run: %+v", runs)
			}
			for _, want := range []string{"a due run never started", "issue=4", "agent=implementer"} {
				if !strings.Contains(e.logs.String(), want) {
					t.Errorf("the log lacks %q:\n%s", want, e.logs)
				}
			}

			if n := e.job(4); n != 0 {
				t.Errorf("a late job ran %d agents", n)
			}
			e.want(4, "after the late job", labelFailed)
			e.mem.AddComment(4, "dev", "/ai retry")
			if n := e.job(4, implemented); n != 1 {
				t.Errorf("/ai retry ran %d agents, want 1", n)
			}
			e.want(4, "after the retry")
			h, err := e.svc.WorkHistory(context.Background(), 4, "implementer")
			if err != nil || h.Run == nil || unstarted(*h.Run) {
				t.Errorf("the first run of the history = %+v, %v", h.Run, err)
			}
		})
	}
}

// AC-12: a lost `/ai ask` is reported with its text, and not answered later.
func TestALostCommandIsNotAnsweredLater(t *testing.T) {
	e := newQueueEnv(t)
	e.report(4, "")
	e.label(4, "")
	e.mem.AddComment(4, "dev", "/ai ask why `tabs`?")
	e.svc.QueueTicket(context.Background(), 4)
	e.want(4, "queued", labelQueued)
	e.reconcile()
	e.want(4, "failed", labelFailed)
	if got := e.notices(4); len(got) != 1 || !strings.Contains(got[0], "@dev's command, `/ai ask why 'tabs'?`: post it again") {
		t.Fatalf("notices = %q", got)
	}
	if n := e.job(4); n != 0 {
		t.Errorf("the old question ran %d agents", n)
	}
}

// AC-13, AC-15, AC-24, EC-6, EC-9, NFR-1: what keeps a queued ticket from failing, and how often the runs
// are listed.
func TestAReconcileListsTheRunsOnceAndOnlyWhenNeeded(t *testing.T) {
	tests := map[string]struct {
		queued []int64 // the tickets queued before the reconcile
		run    *forge.Run
		err    error
		lists  int
		failed int
		log    string
	}{
		"nothing queued":            {},
		"three queued":              {queued: []int64{4, 14, 15}, lists: 1, failed: 3},
		"a run of any ticket":       {queued: []int64{4, 14}, run: &forge.Run{ID: 1, Status: forge.RunQueued, Workflow: agentsWorkflow}, lists: 1},
		"a run of another workflow": {queued: []int64{4}, run: &forge.Run{ID: 1, Status: forge.RunInProgress, Workflow: "ci.yaml"}, lists: 1, failed: 1},
		"the list is refused":       {queued: []int64{4, 14}, err: fmt.Errorf("runs: %w", forge.ErrForbidden), lists: 1, log: "cannot list the active agents runs"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newQueueEnv(t)
			e.mem.AddIssue(14, true, "workflow/feature@2", "status/in-progress")
			e.mem.AddIssue(15, true, "workflow/feature@2", "status/in-progress")
			for _, n := range tt.queued {
				e.svc.QueueTicket(context.Background(), n)
			}
			if tt.run != nil {
				e.mem.SetRun(*tt.run)
			}
			e.f.err = tt.err
			if n := e.reconcile(); n != tt.failed || e.f.lists != tt.lists {
				t.Errorf("failed %d tickets with %d lists, want %d with %d", n, e.f.lists, tt.failed, tt.lists)
			}
			for _, n := range []int64{4, 14, 15} {
				want := labelQueued // the others are due too, and queued by this very reconcile
				if tt.failed > 0 && slices.Contains(tt.queued, n) {
					want = labelFailed
				}
				e.want(n, fmt.Sprintf("#%d after the reconcile", n), want)
			}
			if got := strings.Count(e.logs.String(), "cannot list the active agents runs"); (tt.log != "") != (got == 1) {
				t.Errorf("the warning is logged %d times\n%s", got, e.logs)
			}
		})
	}
}

// AC-16, AC-31, EC-1, EC-17: a job that claims the run while a pass works on the ticket wins: the ticket is
// ai/working, has no failure comment, and the agent runs once.
func TestAJobThatClaimsDuringThePassWins(t *testing.T) {
	for _, step := range []string{queueStepAdd, queueStepLabel, queueStepComment} {
		t.Run(step, func(t *testing.T) {
			ctx := context.Background()
			e := newQueueEnv(t)
			if step == queueStepComment {
				e.svc.QueueTicket(ctx, 4)
			}
			other := *e.svc
			claims := 0
			e.svc.queueHook = func(at string) {
				if at != step {
					return
				}
				claims++
				a, err := other.agentNamed("implementer", "", "")
				if err != nil {
					t.Fatal(err)
				}
				if _, won, err := other.claimRun(ctx, 4, a, queueEntry(e, 4), 1); err != nil || !won {
					t.Fatalf("claimRun = %t, %v", won, err)
				}
				other.setAgentLabel(ctx, 4, labelWorking)
			}
			if n := e.reconcile(); n != 0 || claims != 1 {
				t.Errorf("failed %d tickets, %d claims", n, claims)
			}
			e.want(4, "after the pass", labelWorking)
			if want := `labelled the ticket first" issue=4 agent=implementer`; step == queueStepLabel && !strings.Contains(e.logs.String(), want) {
				t.Errorf("the log lacks %s:\n%s", want, e.logs)
			}
			if got := e.notices(4); len(got) != 0 {
				t.Errorf("a failure is reported: %q", got)
			}
			if n := e.job(4); n != 0 {
				t.Errorf("a second job ran %d agents", n)
			}
		})
	}
}

// TD-1: a label another job set and took off again before the add was not replaced by ai/queued, so it does
// not come back.
func TestALabelTakenOffDuringThePassStaysOff(t *testing.T) {
	ctx := context.Background()
	e := newQueueEnv(t)
	e.svc.queueHook = func(at string) {
		if at == queueStepAdd {
			e.svc.setAgentLabel(ctx, 4, labelWorking)
			e.svc.setAgentLabel(ctx, 4, "")
		}
	}
	e.svc.QueueTicket(ctx, 4)
	e.want(4, "after the pass", labelQueued)
}

// AC-17, EC-2: the kill switch takes the label off, puts back the one it replaced, and fails nothing.
func TestThePausedHarnessQueuesNothing(t *testing.T) {
	e := newQueueEnv(t)
	e.report(4, "")
	e.label(4, labelFailed)
	e.mem.AddComment(4, "dev", "/ai retry")
	e.svc.QueueTicket(context.Background(), 4)
	e.want(4, "queued", labelQueued)
	e.svc.Paused = true
	if n := e.reconcile(); n != 0 {
		t.Errorf("failed %d tickets", n)
	}
	e.want(4, "after the reconcile", labelFailed)
}

// AC-19, EC-10: `/ai stop` pauses a queued ticket before its agent starts.
func TestStopOnAQueuedTicket(t *testing.T) {
	e := newQueueEnv(t)
	e.svc.QueueTicket(context.Background(), 4)
	e.mem.AddComment(4, "dev", "/ai stop")
	if n := e.job(4); n != 0 {
		t.Errorf("%d agents ran", n)
	}
	e.want(4, "after the stop", labelPaused)
}

// AC-21, EC-13: the job that lost the claim leaves the labels to the one that won.
func TestTheLosingJobLeavesTheLabels(t *testing.T) {
	e := newQueueEnv(t)
	e.svc.QueueTicket(context.Background(), 4)
	e.mem.AddComment(4, "ai-bot", "⏳ on it. [Run log](https://git/run/9)\n\n"+runTag("implementer", queueEntry(e, 4), 1))
	if n := e.job(4); n != 0 {
		t.Errorf("the losing job ran %d agents", n)
	}
	e.want(4, "after the losing job", labelQueued)
}

// AC-22, EC-15, NFR-5: a reconcile that died after its comment leaves one comment, and the next pass of any
// kind sets ai/failed. A reconcile counts that ticket.
func TestAnUnfinishedFailureIsFinished(t *testing.T) {
	for name, finish := range map[string]func(e *queueEnv){
		"reconcile": func(e *queueEnv) {
			if n := e.reconcile(); n != 1 {
				e.t.Errorf("the reconcile counts %d failed tickets, want 1", n)
			}
		},
		"sync": func(e *queueEnv) { e.svc.QueueTicket(context.Background(), 4) },
		"job":  func(e *queueEnv) { e.job(4) },
	} {
		t.Run(name, func(t *testing.T) {
			e := newQueueEnv(t)
			e.svc.QueueTicket(context.Background(), 4)
			func() {
				defer func() { _ = recover() }()
				e.svc.queueHook = func(step string) {
					if step == queueStepFailed {
						panic("the job died")
					}
				}
				e.reconcile()
			}()
			e.svc.queueHook = nil
			e.want(4, "after the crash", labelQueued)
			finish(e)
			e.want(4, "after the next pass", labelFailed)
			if got := e.notices(4); len(got) != 1 {
				t.Errorf("%d comments, want 1", len(got))
			}
		})
	}
}

// AC-28, AC-33, FR-6, FR-7: when the waiting command starts no agent, the label ai/queued replaced comes
// back, unless the ticket moved to another state.
func TestTheReplacedLabelComesBack(t *testing.T) {
	remove := func(e *queueEnv) {
		if err := e.mem.DeleteComment(context.Background(), lastID(e.mem, 4, "dev")); err != nil {
			e.t.Fatal(err)
		}
	}
	tests := map[string]struct {
		command string
		act     func(e *queueEnv)
		want    []string
	}{
		"a refused command": {"/ai retry --budget 100000", func(e *queueEnv) { e.job(4) }, []string{labelNeedsInput}},
		"a deleted command, sync": {"/ai fix it", func(e *queueEnv) {
			remove(e)
			e.svc.QueueTicket(context.Background(), 4)
		}, []string{labelNeedsInput}},
		"a deleted command, reconcile": {"/ai fix it", func(e *queueEnv) {
			remove(e)
			e.reconcile()
		}, []string{labelNeedsInput}},
		"the ticket moved": {"/ai fix it", func(e *queueEnv) {
			remove(e)
			if err := e.svc.setStatus(context.Background(), 4, "status/in-review"); err != nil {
				e.t.Fatal(err)
			}
			e.svc.QueueTicket(context.Background(), 4)
		}, nil},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newQueueEnv(t)
			e.svc.Agents.Claude.TicketBudgetUSD, e.svc.Agents.Claude.MaxTicketBudgetUSD = 5, 10
			e.report(4, questionMarker)
			e.label(4, labelNeedsInput)
			e.mem.AddComment(4, "dev", tt.command)
			e.svc.QueueTicket(context.Background(), 4)
			e.want(4, "queued", labelQueued)
			tt.act(e)
			e.want(4, "after", tt.want...)
			if got := len(e.notices(4)); got != 0 {
				t.Errorf("%d failure comments", got)
			}
		})
	}
}

// AC-29, EC-16: on a platform that starts no job for the engine's own moves, a fix round it starts is
// neither shown as waiting nor failed, and an active run shows it.
func TestAnEngineStartedRunNeedsAnActiveRunWithoutLabelJobs(t *testing.T) {
	mem, _, svc := ciFixSetup(t, project.AutonomyAuto)
	addCIFixTicket(t, mem, 4, headByImplementer, true)
	loaded, err := agent.Load(fsys(map[string]string{
		"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents, svc.AllowedUsers = loaded, []string{"dev"}
	e := queueEnvOf(t, mem, svc)
	svc.LabelJobs = false
	if started, err := svc.StartCIFixes(context.Background(), nil); err != nil || started != 1 {
		t.Fatalf("StartCIFixes = %d, %v", started, err)
	}
	for range 2 {
		if n := e.reconcile(); n != 0 {
			t.Errorf("failed %d tickets", n)
		}
		e.want(4, "with no active run")
	}
	e.f.err = forge.ErrForbidden
	e.reconcile()
	e.want(4, "with an unreadable list")
	e.f.err = nil
	mem.SetRun(forge.Run{ID: 1, Status: forge.RunQueued, Workflow: agentsWorkflow})
	e.reconcile()
	e.want(4, "with an active run", labelQueued)
}

// AC-30, AC-35: a deferred command is queued by the reconcile after the one that woke it; reported as never
// started, it does not run later, though its deferral still names it.
func TestADeferredCommandIsQueued(t *testing.T) {
	ctx := context.Background()
	e := newQueueEnv(t)
	e.report(4, "")
	e.label(4, "")
	clock := &clock{now: at(16, 0)}
	e.svc.Now = clock.Now
	e.mem.AddComment(4, "dev", "/ai ask what is left?")
	svc := *e.svc
	svc.Runner = &fakeRunner{err: limitAt("assistant")}
	if _, err := svc.HandleIssue(ctx, 4); err != nil {
		t.Fatal(err)
	}
	svc.SettleQueue(ctx, 4)
	e.want(4, "deferred", labelDeferred)
	clock.now = at(17, 0)
	e.reconcile()
	e.want(4, "before the wake", labelDeferred)
	if n, err := WakeDeferred(ctx, e.mem, "ai-bot", clock.now, e.svc.Log); err != nil || n != 1 {
		t.Fatalf("WakeDeferred = %d, %v", n, err)
	}
	e.reconcile()
	e.want(4, "after the wake", labelQueued)
	if n := e.reconcile(); n != 1 {
		t.Fatalf("failed %d tickets\n%s", n, e.logs)
	}
	e.want(4, "failed", labelFailed)
	if n := e.job(4); n != 0 {
		t.Errorf("the old question ran %d agents", n)
	}
	e.want(4, "after a later job", labelFailed)
}

// FR-2, TD-2: a fix round that `/ai retry` asked to finish is due once, and once reported as never started
// no job finishes it before the next retry.
func TestAFixRoundIsQueued(t *testing.T) {
	ctx := context.Background()
	mem, svc := v8Setup(t, nil, &fakeWork{})
	e := queueEnvOf(t, mem, svc)
	events, err := mem.LabelEvents(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	entry := entryID(events, "status/in-review")
	mem.AddComment(5, "ai-bot", "a round\n"+fmt.Sprintf(fixRoundFmt, 5, entry, "review", 3))
	svc.QueueTicket(ctx, 5)
	e.want(5, "a round nobody asked to finish")
	mem.AddComment(5, "ai-bot", "again\n"+retryMarker)
	svc.QueueTicket(ctx, 5)
	e.want(5, "after the retry", labelQueued)
	if n := e.reconcile(); n != 1 {
		t.Fatalf("failed %d tickets\n%s", n, e.logs)
	}
	if got := e.notices(5); len(got) != 1 || !strings.Contains(got[0], "fix round: comment `/ai retry`") {
		t.Errorf("notices = %q", got)
	}
	if n := e.job(5); n != 0 {
		t.Errorf("a late job ran %d agents", n)
	}
	e.want(5, "after the late job", labelFailed)
}

// A command that acts with no claim of its own does nothing once it is reported as never started after the
// job listed it (TD-5).
func TestACommandReportedMeanwhileDoesNotAct(t *testing.T) {
	ctx := context.Background()
	e := newQueueEnv(t)
	if err := e.svc.setStatus(ctx, 4, "status/todo"); err != nil {
		t.Fatal(err)
	}
	e.mem.AddComment(4, "dev", "/ai start")
	cmd := lastID(e.mem, 4, "dev")
	// The first read of the thread lists the command; the report comes before the second one.
	svc := *e.svc
	svc.T = &reportedMeanwhile{Memory: e.mem, report: func() {
		e.mem.AddComment(4, "ai-bot", "never started\n"+Marker(cmd)+"\n"+unstartedMarker)
	}}
	if n, err := svc.HandleIssue(ctx, 4); err != nil || n != 0 {
		t.Fatalf("HandleIssue = %d, %v", n, err)
	}
	if got := status(e.mem, 4); got != "status/todo" {
		t.Errorf("the command moved the ticket to %s", got)
	}
}

// reportedMeanwhile calls report once, after the first read of a thread.
type reportedMeanwhile struct {
	*forge.Memory
	report func()
}

func (f *reportedMeanwhile) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	comments, err := f.Memory.ListComments(ctx, n)
	if f.report != nil {
		f.report()
		f.report = nil
	}
	return comments, err
}

// AC-32, FR-12, TD-4: each decision on ai/failed or ai/needs-input reads the label ai/queued replaced.
func TestDecisionsReadTheReplacedLabel(t *testing.T) {
	ctx := context.Background()
	e := newMergeEnv(t)
	if _, err := e.mem.EnsureLabel(ctx, forge.LabelSpec{Name: labelQueued}); err != nil {
		t.Fatal(err)
	}
	events, err := e.mem.LabelEvents(ctx, 6)
	if err != nil {
		t.Fatal(err)
	}
	e.mem.AddComment(6, "ai-bot", "approved\n\n"+runTag("reviewer", entryID(events, "status/in-review"), 1)) // no agent is due
	e.svc.Agents.Claude.TicketBudgetUSD, e.svc.Agents.Claude.MaxTicketBudgetUSD = 5, 10
	e.svc.setAgentLabel(ctx, 6, labelFailed)
	e.svc.syncNext(ctx, 6)
	e.mem.AddComment(6, "dev", "/ai retry --budget 100000")
	e.svc.QueueTicket(ctx, 6)
	is, err := e.mem.GetIssue(ctx, 6)
	if err != nil {
		t.Fatal(err)
	}
	if !is.HasLabel(labelQueued) || is.HasLabel(labelFailed) {
		t.Fatalf("labels = %v\n%s", is.Labels, e.logs)
	}
	comments, err := e.mem.ListComments(ctx, 6)
	if err != nil {
		t.Fatal(err)
	}
	for name, decide := range map[string]func() (string, error){
		"part merge":        func() (string, error) { return e.svc.mergeHeld(ctx, is, comments) },
		"automatic resolve": func() (string, error) { return e.svc.autoResolveHeld(ctx, is, comments) },
		"CI fix round":      func() (string, error) { return heldByLabel(is), nil },
	} {
		if got, err := decide(); err != nil || got != labelFailed {
			t.Errorf("%s: held by %q, %v; want %s", name, got, err, labelFailed)
		}
	}

	// In one job: the command is refused, the part is not merged, and ai/failed comes back.
	if _, err := e.svc.HandleIssue(ctx, 6); err != nil {
		t.Fatal(err)
	}
	e.check(6)
	if e.isMerged(e.pr.Number) {
		t.Error("the part was merged in the job of the refused command")
	}
	e.svc.SettleQueue(ctx, 6)
	if is, _ = e.mem.GetIssue(ctx, 6); !is.HasLabel(labelFailed) || is.HasLabel(labelQueued) {
		t.Errorf("labels after the job = %v", is.Labels)
	}
}

// FR-12: the replies and the label put back by an `/ai ask` also read the replaced label.
func TestRepliesReadTheReplacedLabel(t *testing.T) {
	e := newQueueEnv(t)
	e.report(4, questionMarker)
	e.label(4, labelNeedsInput)
	e.mem.AddComment(4, "dev", "/ai fix it")
	e.svc.QueueTicket(context.Background(), 4)
	is, err := e.mem.GetIssue(context.Background(), 4)
	if err != nil {
		t.Fatal(err)
	}
	if got := wrongStateReply(is, "In Progress", true, false, false); !strings.Contains(got, "waits for an answer") {
		t.Errorf("reply = %s", got)
	}
	w, st, _ := e.svc.currentState(is)
	if got := resolveCommand(w, st, is); !strings.Contains(got, "answer the implementer's question") {
		t.Errorf("command = %s", got)
	}

	// The question is answered while the `/ai fix` still waits.
	ask := Command{CommentID: 1, Author: "dev", Verb: "ask", Args: "why?", Number: 4}
	svc := *e.svc
	svc.Runner = &fakeRunner{res: agent.Result{Text: "because"}}
	if err := svc.handle(context.Background(), 4, ask); err != nil {
		t.Fatal(err)
	}
	e.want(4, "after the answer", labelNeedsInput)
}

// A second failure of a ticket is reported on its own: an older report does not count as unfinished.
func TestAnOldReportIsNotAnUnfinishedOne(t *testing.T) {
	e := newQueueEnv(t)
	e.report(4, "")
	e.label(4, "")
	e.mem.AddComment(4, "ai-bot", "never started\n"+Marker(1)+"\n"+unstartedMarker)
	e.mem.SetCreated(4, len(e.mem.Comments[4])-1, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))
	e.label(4, labelQueued)
	e.svc.QueueTicket(context.Background(), 4)
	e.want(4, "after the sync")
}

// FR-13, AC-25: the block of a queued ticket, and the marker that stays through its rewrites.
func TestTheBlockOfAQueuedTicket(t *testing.T) {
	ctx := context.Background()
	e := newQueueEnv(t)
	e.report(4, "")
	e.label(4, labelFailed)
	e.mem.AddComment(4, "dev", "/ai retry")
	e.svc.QueueTicket(ctx, 4)
	for range 2 {
		is, err := e.mem.GetIssue(ctx, 4)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"an agent run waits for a free runner and starts by itself", "once a runner is free, before the state's agent starts", "delete its comment"} {
			if !strings.Contains(is.Body, want) {
				t.Errorf("the block lacks %q:\n%s", want, is.Body)
			}
		}
		if got := nextactions.QueuedOver(is); got != labelFailed {
			t.Errorf("the replaced label = %q", got)
		}
		e.svc.syncNext(ctx, 4)
	}
}
