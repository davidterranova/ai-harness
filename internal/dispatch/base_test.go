package dispatch

import (
	"context"
	"errors"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// baseRunner is a scriptRunner that records the base of each agent call (agent.Request.Base).
type baseRunner struct {
	scriptRunner
	bases []string
}

func (b *baseRunner) Run(ctx context.Context, req agent.Request) (agent.Result, error) {
	b.bases = append(b.bases, req.Base)
	return b.scriptRunner.Run(ctx, req)
}

// #461 FR-1, FR-4, FR-5, EC-1 to EC-3 (AC-6, AC-7, AC-9, AC-10, AC-4, AC-5): each run settles one base,
// the part's parent branch or the pull request's base, prepares its checkout from it, and hands it to
// its agent calls; a planner's task names the branch it checked out.
func TestARunSettlesItsBase(t *testing.T) {
	tests := []struct {
		name     string
		status   string
		parent   bool   // #5 is a split parent with a recorded branch
		gone     bool   // and its branch was deleted
		pull     string // the base of #6's open pull request, if any
		wantBase string // the base the checkout and the agent calls get; "" when no run starts
	}{
		{"a part's refiner", "status/refinement", true, false, "", parentBranchOf5},
		{"a part's refiner, no recorded parent branch", "status/refinement", false, false, "", "main"},
		{"a part's refiner, parent branch gone", "status/refinement", true, true, "", ""},
		{"a part's implementer", "status/in-progress", true, false, "", parentBranchOf5},
		{"a reviewer of a pull request into a feature branch", "status/in-review", true, false, parentBranchOf5, parentBranchOf5},
		{"a reviewer of a pull request into main", "status/in-review", false, false, "main", "main"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &baseRunner{scriptRunner: scriptRunner{replies: []agent.Result{{Text: "no report"}, {Text: "no report"}}}}
			work := &fakeWork{changed: [][]string{{"x.go"}}}
			mem, svc := v7Setup(t, runner, "status/split", work)
			if tt.parent {
				splitParent(t, mem, parentBranchOf5)
			}
			if tt.gone {
				mem.RemoveBranch(parentBranchOf5)
			}
			mem.AddIssue(6, true, "workflow/feature@7", tt.status)
			mem.LinkPart(6, 5)
			if tt.pull != "" {
				if _, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/6-issue-6", Base: tt.pull, Title: "export", Body: "Closes #6"}); err != nil {
					t.Fatal(err)
				}
			}

			_, _ = svc.RunState(ctx, 6) // the outcome of the report does not matter here

			if tt.wantBase == "" {
				report := lastComment(mem, 6)
				if !strings.Contains(report, "`"+parentBranchOf5+"` of #5 is missing") || !strings.Contains(report, "/ai retry") {
					t.Errorf("report = %s", report)
				}
				if work.base != "" || len(runner.bases) != 0 {
					t.Errorf("prepared %q and ran %d agents, want nothing", work.base, len(runner.bases))
				}
				return
			}
			if work.base != tt.wantBase {
				t.Errorf("checkout prepared from %q, want %q", work.base, tt.wantBase)
			}
			if len(runner.bases) == 0 {
				t.Fatal("no agent ran")
			}
			for _, b := range runner.bases {
				if b != tt.wantBase {
					t.Errorf("agent call base %q, want %q", b, tt.wantBase)
				}
			}
			if tt.status == "status/refinement" && !strings.Contains(runner.tasks[0], "on the branch `"+tt.wantBase+"`, which its pull request targets") {
				t.Errorf("the refiner's task does not name the branch %s:\n%s", tt.wantBase, runner.tasks[0])
			}
		})
	}
}

// partPlannersCatalog is feature@7 with an Architecture state, and bug@2, a bug workflow that keeps a
// parent branch, so that a part's architect and reproducer run on workflows whose parts start from it.
func partPlannersCatalog(t *testing.T) workflow.Catalog {
	t.Helper()
	feature := featureV7(t).All()[0]
	feature.States = append(feature.States, workflow.State{ID: "architecture", Label: "status/architecture", Column: "Architecture", OnEnter: &workflow.Hook{Agent: "architect"}})
	feature.Transitions = append(feature.Transitions, workflow.Transition{From: "refinement", To: "architecture", By: []string{"human"}})
	cat, err := workflow.NewCatalog(feature, workflow.Workflow{
		Name: "bug", Version: 2, Board: "Bugs", ClosedState: "done", SplitState: "split",
		States: []workflow.State{
			{ID: "reproduce", Label: "status/reproduce", Column: "Reproduce", OnEnter: &workflow.Hook{Agent: "reproducer"}},
			{ID: "confirm", Label: "status/confirm", Column: "Confirm"},
			{ID: "in-review", Label: "status/in-review", Column: "In Review"},
			{ID: "split", Label: "status/split", Column: "Split"},
			{ID: "done", Label: "status/done", Column: "Done"},
		},
		Transitions: []workflow.Transition{
			{From: "reproduce", To: "confirm", By: []string{"agent:reproducer", "human"}},
			{From: "confirm", To: "in-review", By: []string{"human"}},
			{From: "in-review", To: "done", By: []string{"human", "event:pr_merged"}},
			{From: "reproduce", To: "split", By: []string{"event:split_approved"}},
			{From: "split", To: "in-review", By: []string{"event:parts_done"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// #461 FR-1, FR-5, FR-6 (AC-6, AC-8): a part's architect checks out its parent branch, and a bug
// part's reproducer starts its branch from it, hands it to its agent calls and to the check of its test.
func TestAPartsArchitectAndReproducerStartFromTheParentBranch(t *testing.T) {
	tests := []struct {
		name     string
		labels   []string
		reply    string
		wantTask string // a line of the agent's task naming the base
		check    bool   // the run checks the agent's test
	}{
		{"an architect", []string{"workflow/feature@7", "status/architecture"}, "no report", "on the branch `" + parentBranchOf5 + "`, which its pull request targets", false},
		{"a bug part's reproducer", []string{"workflow/bug@2", "status/reproduce"}, "COMMIT: test: reproduce (#6)\n\nAdds TestBug.\nTEST: go test ./x -run TestBug", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &baseRunner{scriptRunner: scriptRunner{replies: []agent.Result{{Text: tt.reply}, {Text: tt.reply}}}}
			work := &fakeWork{changed: [][]string{{"x_test.go"}}}
			mem, svc := v7Setup(t, runner, "status/split", work)
			cfg, err := agent.Load(fsys(map[string]string{
				"agents/architect.yaml":  "name: architect\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, design: true }\n",
				"agents/reproducer.yaml": "name: reproducer\nprompt: p.md\ntools: { allow: [Read, Edit] }\ncan: { reproduce: true }\n",
			}))
			if err != nil {
				t.Fatal(err)
			}
			svc.Agents = cfg
			svc.States.Catalog = partPlannersCatalog(t)
			var checked []string
			svc.States.Checks = func(ctx context.Context, _, _ string) (string, error) {
				checked = append(checked, RunBase(ctx))
				return "--- FAIL: TestBug", errors.New("exit status 1")
			}
			for _, name := range []string{"status/architecture", "status/reproduce", "status/confirm", "workflow/bug@2"} {
				if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: name}); err != nil {
					t.Fatal(err)
				}
			}
			splitParent(t, mem, parentBranchOf5)
			mem.AddIssue(6, true, tt.labels...)
			if err := mem.EditIssueBody(ctx, 6, refinedBody(refinement{Ticket: ticket("v1")}, originalRequest)); err != nil {
				t.Fatal(err)
			}
			mem.LinkPart(6, 5)

			_, _ = svc.RunState(ctx, 6) // the outcome of the report does not matter here

			if work.base != parentBranchOf5 {
				t.Errorf("checkout prepared from %q, want %q", work.base, parentBranchOf5)
			}
			if len(runner.bases) == 0 {
				t.Fatalf("no agent ran; report: %s", lastComment(mem, 6))
			}
			for _, b := range runner.bases {
				if b != parentBranchOf5 {
					t.Errorf("agent call base %q, want %q", b, parentBranchOf5)
				}
			}
			if tt.wantTask != "" && !strings.Contains(runner.tasks[0], tt.wantTask) {
				t.Errorf("task misses %q:\n%s", tt.wantTask, runner.tasks[0])
			}
			if tt.check && (len(checked) == 0 || checked[0] != parentBranchOf5) {
				t.Errorf("the test's check ran with bases %q, want %q", checked, parentBranchOf5)
			}
		})
	}
}

// #461 FR-1, FR-4: a run on an existing pull request (`/ai resolve-conflicts`, a question in its
// conversation or on a line) takes the pull request's base, for its agent calls and its checks.
func TestARunOnAPullRequestTakesItsBase(t *testing.T) {
	t.Run("resolve-conflicts", func(t *testing.T) {
		work := &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}}
		e := newResolveEnv(t, "status/in-review", work)
		runner := &baseRunner{scriptRunner: scriptRunner{replies: []agent.Result{{Text: resolution}}}}
		e.svc.Runner = runner
		e.mem.Pulls[0].Base = parentBranchOf5
		var checked []string
		e.svc.States.Checks = func(ctx context.Context, _, _ string) (string, error) {
			checked = append(checked, RunBase(ctx))
			return "ok", nil
		}

		e.command(t, 5, "")

		if len(work.merged) == 0 || work.merged[0] != parentBranchOf5 {
			t.Errorf("merged %q, want %q", work.merged, parentBranchOf5)
		}
		if len(runner.bases) != 1 || runner.bases[0] != parentBranchOf5 {
			t.Errorf("agent call bases %q, want [%s]", runner.bases, parentBranchOf5)
		}
		if len(checked) == 0 || checked[0] != parentBranchOf5 {
			t.Errorf("check bases %q, want %q", checked, parentBranchOf5)
		}
	})
	pr := forge.PullRequest{Head: "ai/7-thing", Base: parentBranchOf5, Title: "Add the thing", Body: "Closes #7"}
	t.Run("a question in the conversation", func(t *testing.T) {
		runner := &fakeRunner{res: agent.Result{Text: "Because."}}
		askOnPull(t, runner, &fakeWork{resumed: true}, pr)
		if len(runner.calls) != 1 || runner.calls[0].Base != parentBranchOf5 {
			t.Fatalf("%d agent calls, want one with the base %q: %q", len(runner.calls), parentBranchOf5, callBases(runner.calls))
		}
	})
	t.Run("a question on a line", func(t *testing.T) {
		runner := &fakeRunner{res: agent.Result{Text: "Because."}}
		mem, svc := setup(t, runner)
		svc.Work = &fakeWork{resumed: true}
		made, err := mem.CreatePullRequest(context.Background(), pr)
		if err != nil {
			t.Fatal(err)
		}
		addLine(mem, made.Number, "dev", "/ai ask why b?")
		handle(t, svc, made.Number)
		if len(runner.calls) != 1 || runner.calls[0].Base != parentBranchOf5 {
			t.Fatalf("%d agent calls, want one with the base %q: %q", len(runner.calls), parentBranchOf5, callBases(runner.calls))
		}
	})
}

// callBases are the bases of the agent calls.
func callBases(calls []agent.Request) []string {
	var out []string
	for _, c := range calls {
		out = append(out, c.Base)
	}
	return out
}

// #461 FR-3, EC-6 (AC-1, AC-15): the engine's checks after an agent run take the run's base from the
// run, whatever the agent or the engine's environment says.
func TestTheChecksGetTheRunsBase(t *testing.T) {
	t.Setenv("HARNESS_BASE", "HEAD") // as if a command had exported it; the run never reads it
	tests := []struct {
		name   string
		parent bool
		want   string
	}{
		{"a part", true, parentBranchOf5},
		{"a ticket into main", false, "main"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: feat: export (#6)\n\nExports."}}}
			work := &fakeWork{changed: [][]string{{"x.go"}}}
			mem, svc := v7Setup(t, runner, "status/split", work)
			if tt.parent {
				splitParent(t, mem, parentBranchOf5)
			}
			mem.AddIssue(6, true, "workflow/feature@7", "status/in-progress")
			mem.LinkPart(6, 5)
			svc.States.Project.Checks = []string{"make check"}
			var bases []string
			svc.States.Checks = func(ctx context.Context, _, _ string) (string, error) {
				bases = append(bases, RunBase(ctx))
				return "ok", nil
			}

			if _, err := svc.RunState(ctx, 6); err != nil {
				t.Fatal(err)
			}

			if len(bases) == 0 {
				t.Fatal("no check ran")
			}
			for _, b := range bases {
				if b != tt.want {
					t.Errorf("check base %q, want %q", b, tt.want)
				}
			}
		})
	}
}

// Outside a run, no base is set (EC-5).
func TestRunBaseOutsideARun(t *testing.T) {
	if b := RunBase(context.Background()); b != "" {
		t.Errorf("RunBase = %q, want none", b)
	}
	if b := RunBase(WithBase(context.Background(), "feature/x")); b != "feature/x" {
		t.Errorf("RunBase = %q, want feature/x", b)
	}
}
