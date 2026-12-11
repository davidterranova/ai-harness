package dispatch

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/tracker"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func bugV1(t *testing.T) workflow.Catalog {
	t.Helper()
	cat, err := workflow.NewCatalog(workflow.Workflow{
		Name: "bug", Version: 1, Board: "Bugs", ClosedState: "done",
		States: []workflow.State{
			{ID: "triage", Label: "status/triage", Column: "Triage"},
			{ID: "reproduce", Label: "status/reproduce", Column: "Reproduce", OnEnter: &workflow.Hook{Agent: "reproducer"}},
			{ID: "confirm", Label: "status/confirm", Column: "Confirm"},
			{ID: "in-progress", Label: "status/in-progress", Column: "Fix", OnEnter: &workflow.Hook{Agent: "implementer"}},
			{ID: "in-review", Label: "status/in-review", Column: "In Review"},
			{ID: "done", Label: "status/done", Column: "Done"},
		},
		Transitions: []workflow.Transition{
			{From: "triage", To: "reproduce", By: []string{"human"}},
			{From: "reproduce", To: "confirm", By: []string{"agent:reproducer", "human"}},
			{From: "confirm", To: "in-progress", By: []string{"human"}},
			{From: "in-progress", To: "in-review", By: []string{"agent:implementer", "human"}},
			{From: "in-review", To: "done", By: []string{"human", "event:pr_merged"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// bugSetup is ticket #9 on bug@1, in Reproduce; the checks fail for the command `fails`.
func bugSetup(t *testing.T, runner agent.Runner, work *fakeWork) (*tracker.Memory, *Service, *[]string) {
	t.Helper()
	var ran []string
	checks := func(_ context.Context, _ string, c string) (string, error) {
		ran = append(ran, c)
		if strings.HasPrefix(c, "fails") {
			return "--- FAIL: TestBug: got 2, want 1", errors.New("exit status 1")
		}
		return "ok", nil
	}
	mem, svc := workSetup(t, runner, work, checks)
	cfg, err := agent.Load(fsys(map[string]string{
		"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
		"agents/reproducer.yaml":  "name: reproducer\nprompt: p.md\ntools: { allow: [Read, Edit] }\ncan: { reproduce: true }\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents = cfg
	svc.States = &StateRunner{Catalog: bugV1(t), Project: project.Config{Checks: []string{"go test ./..."}}, Work: work, Checks: checks}
	ctx := context.Background()
	for _, name := range []string{"status/triage", "status/reproduce", "status/confirm", "workflow/bug@1"} {
		if _, err := mem.CreateLabel(ctx, tracker.Label{Name: name, Exclusive: true}); err != nil {
			t.Fatal(err)
		}
	}
	mem.AddIssue(9, true, "workflow/bug@1", "status/reproduce")
	return mem, svc, &ran
}

func TestReproduceThenFixOnTheSameBranch(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "COMMIT: test: reproduce the double count (#9)\n\nAdds TestBug, which counts one event twice.\nTEST: fails go test ./counter -run TestBug"},
		{Text: "COMMIT: fix: count each event once (#9)\n\nTestBug passes now."},
	}}
	work := &fakeWork{changed: [][]string{{"counter/counter_test.go"}}}
	mem, svc, ran := bugSetup(t, runner, work)

	if ran, err := svc.RunState(ctx, 9); err != nil || !ran {
		t.Fatalf("reproducer: %t %v", ran, err)
	}
	if len(work.pushed) != 1 || len(mem.Pulls) != 0 || status(mem, 9) != "status/confirm" {
		t.Fatalf("pushed %v, pulls %d, status %s", work.pushed, len(mem.Pulls), status(mem, 9))
	}
	if (*ran)[0] != "fails go test ./counter -run TestBug" || len(*ran) != 1 {
		t.Fatalf("the engine runs the agent's test only, got %v", *ran)
	}
	if !strings.HasPrefix(work.commits[0], "test: reproduce the double count (#9)") || strings.Contains(work.commits[0], "TEST:") {
		t.Fatalf("commit = %q", work.commits[0])
	}
	c := lastComment(mem, 9)
	for _, want := range []string{"reproduced the bug", "`fails go test ./counter -run TestBug` fails", "got 2, want 1", "moves to **Confirm**"} {
		if !strings.Contains(c, want) {
			t.Errorf("report misses %q:\n%s", want, c)
		}
	}

	// A human confirms; the implementer fixes it on the same branch and opens the pull request.
	addLabel(t, mem, 9, "status/in-progress")
	if ran, err := svc.RunState(ctx, 9); err != nil || !ran {
		t.Fatalf("implementer: %t %v", ran, err)
	}
	if len(mem.Pulls) != 1 || mem.Pulls[0].Head != work.pushed[0] || status(mem, 9) != "status/in-review" {
		t.Fatalf("pulls %+v, pushed %v, status %s", mem.Pulls, work.pushed, status(mem, 9))
	}
}

func TestATestThatPassesDoesNotReproduce(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "COMMIT: test: x (#9)\n\nx\nTEST: go test ./counter -run TestBug"},
		{Text: "COMMIT: test: x (#9)\n\nNow it checks the count.\nTEST: fails go test ./counter -run TestBug"},
	}}
	work := &fakeWork{changed: [][]string{{"counter/counter_test.go"}}}
	mem, svc, _ := bugSetup(t, runner, work)
	if ran, err := svc.RunState(ctx, 9); err != nil || !ran {
		t.Fatalf("RunState: %t %v", ran, err)
	}
	if !strings.Contains(runner.tasks[1], "passes") || len(work.pushed) != 1 || status(mem, 9) != "status/confirm" {
		t.Fatalf("second task %q, pushed %v, status %s", runner.tasks[1], work.pushed, status(mem, 9))
	}
}

func TestAReproductionThatNeverFailsIsAFailure(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "TEST: go test ./counter"}, {Text: "TEST: go test ./counter"},
	}}
	work := &fakeWork{changed: [][]string{{"counter/counter_test.go"}}}
	mem, svc, _ := bugSetup(t, runner, work)
	if ran, err := svc.RunState(ctx, 9); err != nil || !ran {
		t.Fatalf("RunState: %t %v", ran, err)
	}
	is, _ := mem.GetIssue(ctx, 9)
	if len(work.pushed) != 0 || !is.HasLabel("ai/failed") || !strings.Contains(lastComment(mem, 9), "does not reproduce the bug") {
		t.Fatalf("pushed %v, labels %v, comment %q", work.pushed, is.Labels, lastComment(mem, 9))
	}
}

func TestAReproductionResolvesConflictMarkersFirst(t *testing.T) {
	ctx := context.Background()
	reply := agent.Result{Text: "COMMIT: test: x (#9)\n\nx\nTEST: fails go test ./counter"}
	runner := &scriptRunner{replies: []agent.Result{reply, reply}}
	work := &fakeWork{resumed: true, changed: [][]string{{"a.go"}}, merge: gitops.MergeResult{Conflicts: []string{"a.go"}}, markers: []string{"a.go"}}
	mem, svc, _ := bugSetup(t, runner, work)
	if _, err := svc.RunState(ctx, 9); err != nil {
		t.Fatal(err)
	}
	// The markers are reported once: the agent is sent back before anything is committed.
	if len(work.pushed) != 1 || len(work.commits) != 1 || status(mem, 9) != "status/confirm" {
		t.Fatalf("pushed %v, commits %d, status %s", work.pushed, len(work.commits), status(mem, 9))
	}
	if len(runner.tasks) != 2 || !strings.Contains(runner.tasks[1], "still hold conflict markers") || !strings.Contains(runner.tasks[0], "## Merge conflicts") {
		t.Errorf("tasks: %q", runner.tasks)
	}
}

func TestTheTestCommandIsRunBareAndMustRun(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		// As agents write it: Markdown code. The shell would run the backticks as a substitution.
		{Text: "COMMIT: test: x (#9)\n\nx\nTEST: ``missing-tool ./counter``"},
		{Text: "COMMIT: test: x (#9)\n\nx\nTEST: `fails go test ./counter -run TestBug`"},
	}}
	work := &fakeWork{changed: [][]string{{"counter/counter_test.go"}}}
	mem, svc, ran := bugSetup(t, runner, work)
	inner := svc.States.Checks
	svc.States.Checks = func(ctx context.Context, dir, c string) (string, error) {
		if strings.HasPrefix(c, "missing-tool") {
			*ran = append(*ran, c)
			return "sh: 1: missing-tool: not found", errors.New("exit status 127")
		}
		return inner(ctx, dir, c)
	}
	if done, err := svc.RunState(ctx, 9); err != nil || !done {
		t.Fatalf("RunState: %t %v", done, err)
	}
	if len(*ran) != 2 || (*ran)[0] != "missing-tool ./counter" || (*ran)[1] != "fails go test ./counter -run TestBug" {
		t.Fatalf("commands run: %q", *ran)
	}
	if !strings.Contains(runner.tasks[1], "did not run") || len(work.pushed) != 1 || status(mem, 9) != "status/confirm" {
		t.Fatalf("a command that cannot run is no reproduction: task %q, pushed %v, status %s", runner.tasks[1], work.pushed, status(mem, 9))
	}
}

func TestDidNotRunWithARealShell(t *testing.T) {
	for cmd, want := range map[string]bool{
		"exit 1":                      false, // a failing test
		"no-such-command-for-harness": true,  // 127
		"`echo --- FAIL`":             true,  // what #31's backticks ran: "---: not found"
	} {
		err := exec.Command("sh", "-c", cmd).Run()
		if err == nil || didNotRun(err) != want {
			t.Errorf("sh -c %q: err %v, didNotRun %t, want %t", cmd, err, err != nil && didNotRun(err), want)
		}
	}
	if testCommand(" ``go test ./x -run TestBug`` ") != "go test ./x -run TestBug" {
		t.Error("testCommand must strip the Markdown backticks")
	}
}

func TestAHumanStatusChangeStartsNoAgentEvenWhenTheWorkflowAllowsIt(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: fix: x (#9)\n\nx"}}}
	work := &fakeWork{changed: [][]string{{"counter/counter.go"}}}
	mem, svc, _ := bugSetup(t, runner, work)
	addLabel(t, mem, 9, "status/triage")
	mem.Actor = "dev"
	addLabel(t, mem, 9, "status/reproduce")
	mem.Actor = ""

	ran, err := svc.RunState(ctx, 9)
	if err != nil {
		t.Fatal(err)
	}
	if ran || len(runner.tasks) != 0 {
		t.Fatalf("an agent started on a person's status change: ran %t, tasks %d", ran, len(runner.tasks))
	}
}

func TestAHumanMoveTheWorkflowDoesNotAllowStartsNoAgent(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: fix: x (#9)\n\nx"}}}
	work := &fakeWork{changed: [][]string{{"counter/counter.go"}}}
	mem, svc, _ := bugSetup(t, runner, work)
	addLabel(t, mem, 9, "status/triage")
	// A human moves Triage to Fix, which bug@1 does not allow for a human.
	addLabel(t, mem, 9, "status/in-progress")
	mem.Events[9][len(mem.Events[9])-1].Actor = "dev"

	ran, err := svc.RunState(ctx, 9)
	if err != nil {
		t.Fatal(err)
	}
	if ran || len(runner.tasks) != 0 || len(mem.Pulls) != 0 {
		t.Fatalf("the implementer ran on a move the workflow forbids: ran %t, tasks %d, pulls %d", ran, len(runner.tasks), len(mem.Pulls))
	}
}
