package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// planState is the state of a repository and the issue or pull request whose event starts the job.
type planState struct {
	mem    *forge.Memory
	svc    *Service
	number int64
}

// dispatchSteps runs what `harness dispatch` runs on an issue, in its order (runSteps in cmd/harness).
func dispatchSteps(ctx context.Context, s *Service, number int64) error {
	if _, err := s.HandleIssue(ctx, number); err != nil {
		return err
	}
	errs := []error{s.AfterClose(ctx, number), s.AutoResolveAfterMerge(ctx, number)}
	ticket, err := s.Ticket(ctx, number)
	if err != nil {
		if !errors.Is(err, forge.ErrNotFound) {
			errs = append(errs, err)
		}
		return errors.Join(append(errs, s.RunOpened(ctx))...)
	}
	if _, err = s.Rework(ctx, ticket); err == nil {
		errs = append(errs, s.AutoResolve(ctx, ticket))
		_, err = s.RunState(ctx, ticket)
	}
	return errors.Join(append(errs, err, s.MergeReady(ctx, ticket), s.RunOpened(ctx))...)
}

// snapshot is all that a write through the port can change.
func snapshot(t *testing.T, mem *forge.Memory) string {
	t.Helper()
	ctx := context.Background()
	state := []any{mem.Comments, mem.Authors, mem.Events, mem.Pulls, mem.Reviews, mem.Lines, mem.Files, mem.Commits}
	labels, err := mem.ListLabels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	state = append(state, labels)
	for _, open := range []bool{true, false} {
		issues, err := mem.ListIssues(ctx, forge.ListFilter{Open: open})
		if err != nil {
			t.Fatal(err)
		}
		state = append(state, issues)
		for _, is := range issues {
			blockers, err := mem.ListBlockedBy(ctx, is.Number)
			if err != nil {
				t.Fatal(err)
			}
			state = append(state, blockers)
		}
	}
	b, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// spyRunner counts the agent runs.
type spyRunner struct {
	agent.Runner
	runs int
}

func (r *spyRunner) Run(ctx context.Context, req agent.Request) (agent.Result, error) {
	r.runs++
	return r.Runner.Run(ctx, req)
}

// used tells what of the checkout, the clone and the agents a run used.
type used struct {
	svc    *Service
	runner *spyRunner
	copies int
}

func spyOn(s *Service) *used {
	u := &used{svc: s, runner: &spyRunner{Runner: s.Runner}}
	s.Runner = u.runner
	if open := s.Copy; open != nil {
		s.Copy = func(ctx context.Context) (MergeCopy, func(), error) { u.copies++; return open(ctx) }
	}
	return u
}

func (u *used) String() string {
	work := ""
	if u.svc.States != nil {
		work = fmt.Sprintf("%+v", u.svc.States.Work)
	}
	return fmt.Sprintf("%d agent runs, %d clones, checkout %s", u.runner.runs, u.copies, work)
}

// endPull closes a pull request, merged or not.
func endPull(mem *forge.Memory, number int64, merged bool) {
	for i := range mem.Pulls {
		if mem.Pulls[i].Number == number {
			mem.Pulls[i].Merged, mem.Pulls[i].Open = merged, false
		}
	}
	mem.SetOpen(number, false)
}

// ticketOn is #4 in In Progress, whose implementer is due.
func ticketOn(t *testing.T, reply string) planState {
	t.Helper()
	mem, svc := workSetup(t, &scriptRunner{replies: []agent.Result{{Text: reply}}}, &fakeWork{changed: [][]string{{"Makefile"}}}, nil)
	return planState{mem, svc, 4}
}

// askedConflictOn is #5 in In Review, whose reviewer waits for the answer to a question of
// `/ai resolve-conflicts` (#786); moved adds a commit by hand, which still conflicts.
func askedConflictOn(t *testing.T, moved bool) planState {
	t.Helper()
	e := newResolveEnv(t, "status/in-review", &fakeWork{merge: conflictIn("a.go")[0]})
	e.moveHead(t, "start")
	e.mem.SetMergeState(e.pr.Number, forge.MergeConflict)
	e.mem.AddComment(5, "ai-bot", e.questionMark(t))
	if moved {
		e.moveHead(t, "by hand")
	}
	return planState{e.mem, e.svc, 5}
}

// idleTicket is #4 in In Progress, whose implementer ran for this stay and asked a question.
func idleTicket(t *testing.T) planState {
	t.Helper()
	st := ticketOn(t, "NEEDS_INPUT: which target?")
	if ran, err := st.svc.RunState(context.Background(), 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	return st
}

// NFR-7, TD-7: on each state, the decision runs, then the steps of the dispatch run on the same state.
// The decision changes nothing, and never says "not due" where the dispatch then acts.
func TestThePlanAgreesWithTheDispatch(t *testing.T) {
	ctx := context.Background()
	tests := map[string]struct {
		state func(t *testing.T) planState
		step  string // the step that is due, "" when nothing is
	}{
		// One for each step (AC-2).
		"a pending command": {step: stepCommands, state: func(t *testing.T) planState {
			st := idleTicket(t)
			st.mem.AddComment(4, "dev", "/ai stop")
			return st
		}},
		"#838: the approval of an interface that returns to Architecture": {step: stepCommands, state: func(t *testing.T) planState {
			e, runner := returnEnv(t, 14, project.AutonomyStandard, returnBody(notNeededLine, "", true))
			runner.replies["architect"] = []agent.Result{{Text: "NEEDS_INPUT: which port?"}}
			e.to("status/ux")
			e.say("dev", "/ai approve")
			return planState{e.mem, e.svc, 5}
		}},
		"a deferred command past its reset": {step: stepCommands, state: func(t *testing.T) planState {
			runner := &limitRunner{steps: []limitStep{{err: limitAt("assistant")}, {res: agent.Result{Text: "Two things."}}}}
			mem, svc, c := askEnv(t, runner, "")
			mem.AddComment(7, "dev", "/ai ask what is left?")
			if _, err := svc.HandleIssue(ctx, 7); err != nil {
				t.Fatal(err)
			}
			c.now = at(17, 0)
			job := *svc
			job.gateRead, job.gateUntil, job.undeferred = false, time.Time{}, nil
			return planState{mem, &job, 7}
		}},
		"a merged part that another part waits for": {step: stepClose, state: func(t *testing.T) planState {
			mem, svc, _, _, a, _ := waitingSplit(t)
			return planState{mem, svc, closeMergedPull(t, mem, a, "ai/5-parent")}
		}},
		"a merge that makes another part conflict": {step: stepClose, state: func(t *testing.T) planState {
			e := newAutoEnv(t, agent.Result{Text: resolution})
			e.work.merges = conflictIn("a.go")
			sib, err := e.mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/6-y", Base: autoParent, Title: "feat: y", Body: "Closes #6"})
			if err != nil {
				t.Fatal(err)
			}
			endPull(e.mem, sib.Number, true)
			return planState{e.mem, e.svc, sib.Number}
		}},
		"a review that requests changes": {step: stepRework, state: func(t *testing.T) planState {
			mem, svc, _ := reviewSetup(t, &scriptRunner{replies: []agent.Result{{Text: "COMMIT: x (#4)\n\nx"}, {Text: "Fine.\nVERDICT: approve"}, {Text: "COMMIT: y (#4)\n\ny"}, {Text: "Fine.\nVERDICT: approve"}}})
			for range 2 { // the implementer, then the reviewer
				if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
					t.Fatalf("RunState = %t, %v", ran, err)
				}
			}
			mem.AddReview(mem.Pulls[0].Number, "dev", forge.ReviewRequestChanges, "Rename it.")
			return planState{mem, svc, mem.Pulls[0].Number}
		}},
		"a part that conflicts with its parent branch": {step: stepConflict, state: func(t *testing.T) planState {
			e := newAutoEnv(t, agent.Result{Text: resolution})
			e.work.merges = conflictIn("a.go")
			return planState{e.mem, e.svc, 5}
		}},
		"a new issue to place": {step: stepState, state: func(t *testing.T) planState {
			runner := &scriptRunner{replies: []agent.Result{{Text: cleanRefinement + ticket("v1")}, {Text: implementerReply}}}
			mem, svc := autoSetup(t, runner, "feature@10", "status/refinement", originalRequest, project.AutonomyAuto)
			svc.States.Project.Enabled = map[string]int{"feature": 10}
			svc.States.Project.DefaultWorkflow = "feature"
			mem.AddIssue(6, true)
			return planState{mem, svc, 6}
		}},
		"a state whose agent is due": {step: stepState, state: func(t *testing.T) planState {
			return ticketOn(t, "COMMIT: build: x (#4)\n\nx")
		}},
		"a part ready to merge": {step: stepMerge, state: func(t *testing.T) planState {
			e := newMergeEnv(t)
			mem := e.mem
			// The reviewer already ran for this stay.
			events, err := mem.LabelEvents(ctx, 6)
			if err != nil {
				t.Fatal(err)
			}
			mem.AddComment(6, "ai-bot", "done\n\n"+runTag("reviewer", entryID(events, "status/in-review"), 1))
			return planState{mem, e.svc, 6}
		}},
		"#787: a ready part to tell that the runs are refused": {step: stepMerge, state: func(t *testing.T) planState {
			e := newMergeEnv(t)
			restsInReview(t, e.mem, 6)
			e.f.runsErr = forge.ErrForbidden
			return planState{e.mem, e.svc, 6}
		}},

		"AC-1: the state's agent already ran": {state: func(t *testing.T) planState {
			st := idleTicket(t)
			addLabel(t, st.mem, 4, labelNeedsInput)
			return st
		}},
		// The label is the reconcile's to take off: it is not worth an agent runner (#711).
		"ai/queued left with nothing due": {state: func(t *testing.T) planState {
			st := idleTicket(t)
			queueLabel(t, st.mem, 4)
			return st
		}},
		"ai/queued with the state's agent due": {step: stepState, state: func(t *testing.T) planState {
			st := ticketOn(t, "COMMIT: build: x (#4)\n\nx")
			queueLabel(t, st.mem, 4)
			return st
		}},
		"a run reported as never started": {state: func(t *testing.T) planState {
			st := ticketOn(t, "")
			queueLabel(t, st.mem, 4)
			if n := st.svc.QueueTickets(ctx, []int64{4}); n != 1 {
				t.Fatalf("failed %d tickets", n)
			}
			return st
		}},
		"AC-14 of #743: a state's agent due while another agent works": {state: func(t *testing.T) planState {
			st := ticketOn(t, "")
			addLabel(t, st.mem, 4, labelWorking)
			return st
		}},
		"AC-14 of #743: a deferred command past its reset while another agent works": {state: func(t *testing.T) planState {
			e, _, c := resolveDeferEnv(t, "", resolved)
			e.command(t, 5, "")
			c.now = at(17, 0)
			addLabel(t, e.mem, 5, labelWorking)
			return planState{e.mem, e.job(), 5}
		}},
		"a state with no agent": {state: func(t *testing.T) planState {
			st := ticketOn(t, "")
			addLabel(t, st.mem, 4, "status/todo")
			return st
		}},
		"a review held by a resolve-conflicts question": {state: func(t *testing.T) planState {
			return askedConflictOn(t, false)
		}},
		// Only the trial merge of the job tells whether the new head conflicts.
		"a review held by a question, on a head that moved": {step: stepState, state: func(t *testing.T) planState {
			return askedConflictOn(t, true)
		}},
		"AC-25 of #727: a wrong needs/you on a ticket with nothing due": {state: func(t *testing.T) planState {
			st := ticketOn(t, "")
			addLabel(t, st.mem, 4, "status/todo")
			setNeedsYou(t, st.mem, 4)
			return st
		}},
		"AC-25 of #727: a missing needs/you on a ticket with nothing due": {state: func(t *testing.T) planState {
			st := idleTicket(t)
			if err := st.mem.RemoveIssueLabel(ctx, 4, labelNeedsInput); err != nil {
				t.Fatal(err)
			}
			if err := st.mem.RemoveIssueLabel(ctx, 4, nextactions.LabelNeedsYou); err != nil {
				t.Fatal(err)
			}
			return st
		}},
		"a closed issue that nothing waits for": {state: func(t *testing.T) planState {
			st := idleTicket(t)
			st.mem.SetOpen(4, false)
			return st
		}},
		"AC-3: a conflicting part handed over through ai/deferred": {step: stepConflict, state: func(t *testing.T) planState {
			e := newAutoEnv(t, agent.Result{Text: resolution})
			e.work.merges = conflictIn("a.go")
			if err := e.svc.flipDeferred(ctx, 5); err != nil {
				t.Fatal(err)
			}
			return planState{e.mem, e.svc, 5}
		}},
		"AC-4: a run lost for the first time": {step: stepState, state: func(t *testing.T) planState {
			e := newLostEnv(t)
			e.mem.AddComment(4, "ai-bot", claimBody("12", runTag("implementer", e.entry, 1)))
			e.mem.SetRun(failed(12))
			addLabel(t, e.mem, 4, labelWorking)
			if got, err := e.sweep().Run(ctx, e.start.Add(20*time.Minute), 70*time.Minute); err != nil || got.LostRerun != 1 {
				t.Fatalf("sweep = %+v, %v", got, err)
			}
			return planState{e.mem, e.svc, 4}
		}},
		"AC-27 of #841: a run to continue": {step: stepState, state: func(t *testing.T) planState {
			e := newContEnv(t)
			e.stop(t)
			e.left(50 * time.Minute)()
			e.runner.reqs, e.runner.steps, e.work.calls = nil, []runStep{finished("NEEDS_INPUT: which target?", sess1, 1, 1)}, 0
			return planState{e.mem, nextJob(e.svc), 4}
		}},
		"AC-4: a deferral past its reset": {step: stepState, state: func(t *testing.T) planState {
			e := newDeferEnv(t)
			e.deferUntil(4, at(16, 50))
			e.clock.now = at(16, 51)
			if woke, err := e.wake(e.clock.now); err != nil || woke != 1 {
				t.Fatalf("wake = %d, %v", woke, err)
			}
			return planState{e.mem, e.job(&scriptRunner{replies: []agent.Result{{Text: "NEEDS_INPUT: which target?"}}}), 4}
		}},
		"a deferral before its reset": {state: func(t *testing.T) planState {
			e := newDeferEnv(t)
			e.deferUntil(4, at(16, 50))
			return planState{e.mem, e.job(&scriptRunner{}), 4}
		}},
		"AC-5: a command of a user who may not command": {state: func(t *testing.T) planState {
			st := idleTicket(t)
			st.mem.AddComment(4, "visitor", "/ai retry")
			return st
		}},
		"AC-6: paused, with an agent due": {state: func(t *testing.T) planState {
			st := ticketOn(t, "")
			st.svc.Paused = true
			return st
		}},
		"AC-6: paused, with a pending command": {step: stepCommands, state: func(t *testing.T) planState {
			st := ticketOn(t, "")
			st.svc.Paused = true
			st.mem.AddComment(4, "dev", "/ai retry")
			return st
		}},
		"paused by a label, with an agent due": {state: func(t *testing.T) planState {
			st := ticketOn(t, "")
			addLabel(t, st.mem, 4, labelPaused)
			return st
		}},
		"AC-7: a closed pull request linked to no ticket": {state: func(t *testing.T) planState {
			st := idleTicket(t)
			pr, err := st.mem.CreatePullRequest(ctx, forge.PullRequest{Head: "docs", Base: "main", Title: "docs"})
			if err != nil {
				t.Fatal(err)
			}
			endPull(st.mem, pr.Number, true)
			st.number = pr.Number
			return st
		}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			st := tt.state(t)
			spy := spyOn(st.svc)
			before, unused := snapshot(t, st.mem), spy.String()

			plan, guarded := NewPlan(st.svc)
			planErr := dispatchSteps(ctx, guarded, st.number)
			due, step, operation := plan.Due()
			if after := snapshot(t, st.mem); after != before || spy.String() != unused {
				t.Fatalf("the decision changed something\nbefore: %s\nafter:  %s\n%s", before, after, spy)
			}

			if err := dispatchSteps(ctx, st.svc, st.number); err != nil {
				t.Fatalf("dispatch: %v", err)
			}
			acted := snapshot(t, st.mem) != before || spy.String() != unused
			if acted && !due {
				t.Fatalf("nothing due, but the dispatch acted: %s", spy)
			}
			if tt.step == "" {
				if due || planErr != nil || step != stepNone || acted {
					t.Errorf("due %t (%s, %s), error %v, acted %t: want nothing due", due, step, operation, planErr, acted)
				}
				return
			}
			if !due || step != tt.step || operation == "" || !acted {
				t.Errorf("due %t, step %q, operation %q, acted %t; want the step %q", due, step, operation, acted, tt.step)
			}
		})
	}
}

// planWrites are the operations of the port that change something, or hand out what does.
var planWrites = []string{
	"CreateIssue", "EditIssueBody", "CloseIssue", "AddBlockedBy", "CreatePart",
	"Comment", "EditComment", "DeleteComment", "ReplyInThread", "EditLineComment", "DeleteLineComment",
	"EnsureLabel", "AddIssueLabels", "RemoveIssueLabel",
	"CreatePullRequest", "MarkPullRequestReady", "MarkPullRequestDraft", "EditPullRequestBody", "ClosePullRequest", "CreateReview",
	"CreateBranch", "CommitToBranch", "GitCredentials",
}

// callZero calls a method of v with a context and zero values, and returns its error, if it has one.
func callZero(v any, method string) error {
	m := reflect.ValueOf(v).MethodByName(method)
	args := make([]reflect.Value, m.Type().NumIn())
	for i := range args {
		args[i] = reflect.Zero(m.Type().In(i))
		if m.Type().In(i) == reflect.TypeFor[context.Context]() {
			args[i] = reflect.ValueOf(context.Background())
		}
	}
	out := m.Call(args)
	err, _ := out[len(out)-1].Interface().(error)
	return err
}

func methodsOf[T any]() []string {
	var out []string
	for i := range reflect.TypeFor[T]().NumMethod() {
		out = append(out, reflect.TypeFor[T]().Method(i).Name)
	}
	return out
}

// FR-3: the guard refuses each write and each use of a working copy, an agent, a check or a merge, and
// records it; a read records nothing, and is refused once an operation was.
func TestTheGuardRefusesEveryWrite(t *testing.T) {
	ctx := context.Background()
	for _, name := range planWrites {
		if !slices.Contains(methodsOf[Forge](), name) {
			t.Errorf("%s is no method of the port", name)
		}
	}
	guard := func(t *testing.T) (*forge.Memory, *Plan, *Service) {
		mem, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
		svc.Merges, svc.EnsureVersionLabels = mem, func(context.Context, workflow.Ref) error { t.Error("labels created"); return nil }
		plan, guarded := NewPlan(svc)
		return mem, plan, guarded
	}
	refused := func(t *testing.T, plan *Plan, err error, operation string) {
		t.Helper()
		due, _, got := plan.Due()
		if !errors.Is(err, errPlanned) || !due || !strings.Contains(got, operation) {
			t.Errorf("%s: error %v, due %t, operation %q", operation, err, due, got)
		}
	}
	for _, name := range methodsOf[Forge]() {
		t.Run("Forge."+name, func(t *testing.T) {
			mem, plan, s := guard(t)
			before := snapshot(t, mem)
			err := callZero(s.T, name)
			if after := snapshot(t, mem); after != before {
				t.Errorf("the platform changed:\n%s\n%s", before, after)
			}
			if slices.Contains(planWrites, name) {
				refused(t, plan, err, name)
				return
			}
			if due, _, operation := plan.Due(); due || errors.Is(err, errPlanned) {
				t.Fatalf("a read is refused: %v, operation %q", err, operation)
			}
			if name == "CanReplyInThread" || name == "FindAttachments" {
				return // they return no error, and ask the platform nothing
			}
			_ = plan.refuse("Comment")
			if err := callZero(s.T, name); !errors.Is(err, errPlanned) {
				t.Errorf("a read after a refused write: %v", err)
			}
		})
	}
	for _, name := range methodsOf[Workspace]() {
		t.Run("Workspace."+name, func(t *testing.T) {
			_, plan, s := guard(t)
			err := callZero(s.States.Work, name)
			if name == "WithMarkers" { // it returns no error
				err = errPlanned
			}
			refused(t, plan, err, name)
		})
	}
	for name, call := range map[string]func(s *Service) error{
		"MergeWithCommit":     func(s *Service) error { return s.Merges.MergeWithCommit(ctx, 1, "x") },
		"EnsureVersionLabels": func(s *Service) error { return s.EnsureVersionLabels(ctx, workflow.Ref{}) },
		"agent run":           func(s *Service) error { _, err := s.Runner.Run(ctx, agent.Request{}); return err },
		"project check":       func(s *Service) error { _, err := s.States.Checks(ctx, "", "true"); return err },
		"working copy: clone": func(s *Service) error { _, _, err := s.Copy(ctx); return err },
		"working copy: Discard": func(s *Service) error {
			return s.Work.Discard(ctx)
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, plan, s := guard(t)
			refused(t, plan, call(s), name)
		})
	}
}

// AC-17, EC-8: a run that was cancelled while it waited posted no claim, so the sweep counts no lost
// run, and the ticket's labels do not change.
func TestTheSweepLeavesACancelledRunWithNoClaim(t *testing.T) {
	e := newLostEnv(t)
	e.mem.SetRun(forge.Run{ID: 12, Status: forge.RunCompleted, Conclusion: forge.RunCancelled})
	before := snapshot(t, e.mem)
	got, err := e.sweep().Run(context.Background(), e.start.Add(2*time.Hour), 70*time.Minute)
	if err != nil || got != (SweepResult{}) {
		t.Fatalf("sweep = %+v, %v", got, err)
	}
	if after := snapshot(t, e.mem); after != before {
		t.Errorf("the sweep changed the ticket:\n%s\n%s", before, after)
	}
}

// queueLabel sets ai/queued on a ticket, on a repository that may lack the label.
func queueLabel(t *testing.T, mem *forge.Memory, n int64) {
	t.Helper()
	if _, err := mem.EnsureLabel(context.Background(), forge.LabelSpec{Name: labelQueued}); err != nil {
		t.Fatal(err)
	}
	addLabel(t, mem, n, labelQueued)
}
