package dispatch

import (
	"context"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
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
