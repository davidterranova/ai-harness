package dispatch

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// callHookRunner is a scriptRunner that runs a hook after the agent call of that number (from 1):
// the hook stands for what the agent does to the checkout, and its error is the call's.
type callHookRunner struct {
	scriptRunner
	on map[int]func() error
}

func (h *callHookRunner) Run(ctx context.Context, req agent.Request) (agent.Result, error) {
	res, err := h.scriptRunner.Run(ctx, req)
	if f := h.on[len(h.tasks)]; f != nil && err == nil {
		err = f()
	}
	return res, err
}

var (
	errMoved  = errors.New("git push: exit status 1: ! [rejected]        HEAD -> ai/4-issue-4 (fetch first)")
	errDenied = errors.New("git push: exit status 1: remote: Permission to homelab/ai-harness.git denied to ai-bot")
)

const (
	movedBranch = "ai/4-issue-4"
	keptAt      = "ai/4-issue-4-kept-abc123" // fakeWork.Commit's sha
)

func TestARunWhoseBranchMovedPushesAgain(t *testing.T) {
	report := agent.Result{Text: "COMMIT: feat: x (#4)\n\nDoes x."}
	resolved := agent.Result{Text: "Kept both sides."}
	conflict := []gitops.MergeResult{{Conflicts: []string{"x.go"}}}
	tests := []struct {
		name     string
		pushErrs []error
		remote   []gitops.MergeResult
		replies  []agent.Result
		on       func(w *fakeWork) map[int]func() error
		pushed   []string
		remotes  int
		merged   bool     // a second commit completes the merge of the moved branch
		pr       bool     // the run opens its pull request
		want     []string // in the report on the ticket
		tasks    map[int][]string
	}{
		{
			name:     "the remote gained a commit that merges cleanly (AC-1, EC-1)",
			pushErrs: []error{errMoved, nil},
			replies:  []agent.Result{report},
			pushed:   []string{movedBranch}, remotes: 1, pr: true,
			want: []string{"✅"},
		},
		{
			name:     "a conflict is resolved by the implementer in the same run (AC-2)",
			pushErrs: []error{errMoved, nil},
			remote:   conflict,
			replies:  []agent.Result{report, resolved, resolved},
			// The first attempt leaves markers, the second resolves them.
			on: func(w *fakeWork) map[int]func() error {
				return map[int]func() error{2: func() error { w.markers = []string{"x.go"}; return nil }}
			},
			pushed: []string{movedBranch}, remotes: 1, merged: true, pr: true,
			want: []string{"✅"},
			tasks: map[int][]string{
				1: {"gained commits on the remote during this run", "`x.go`", "do not run git commands"},
				2: {"still hold conflict markers", "`x.go`"},
			},
		},
		{
			name:     "an unresolved conflict keeps the run's commit on its own branch (AC-3, AC-4)",
			pushErrs: []error{errMoved, nil},
			remote:   conflict,
			replies:  []agent.Result{report, resolved, resolved},
			on: func(w *fakeWork) map[int]func() error {
				return map[int]func() error{2: func() error { w.stuck = []string{"x.go"}; return nil }}
			},
			pushed: []string{keptAt}, remotes: 1,
			want: []string{"`" + keptAt + "`", "conflicts in `x.go`", "not resolved after 2 attempts", "/ai retry"},
		},
		{
			name:     "a branch that keeps moving is pushed a bounded number of times (AC-5)",
			pushErrs: []error{errMoved, errMoved, errMoved, nil},
			replies:  []agent.Result{report},
			pushed:   []string{keptAt}, remotes: maxPushes - 1,
			want: []string{"`" + keptAt + "`", "rejected 3 times", "moved during the run"},
		},
		{
			name:     "a push refused for a permission fails the run as before (AC-8, EC-5)",
			pushErrs: []error{errDenied},
			replies:  []agent.Result{report},
			want:     []string{"Permission to homelab/ai-harness.git denied", "/ai retry"},
		},
		{
			name:     "a kept branch that cannot be pushed is reported too",
			pushErrs: []error{errMoved, errMoved, errMoved, errDenied},
			replies:  []agent.Result{report},
			remotes:  maxPushes - 1,
			want:     []string{"rejected 3 times", "failed too", "denied"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			work := &fakeWork{changed: [][]string{{"x.go"}}, pushErrs: tt.pushErrs, remote: tt.remote}
			runner := &callHookRunner{scriptRunner: scriptRunner{replies: tt.replies}}
			if tt.on != nil {
				runner.on = tt.on(work)
			}
			mem, svc := workSetup(t, runner, work, nil)

			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if !slices.Equal(work.pushed, tt.pushed) {
				t.Errorf("pushed %v, want %v", work.pushed, tt.pushed)
			}
			if work.remotes != tt.remotes {
				t.Errorf("MergeRemote called %d times, want %d", work.remotes, tt.remotes)
			}
			if got := len(work.commits) == 2 && strings.HasPrefix(work.commits[1], "Merge the commits "+movedBranch); got != tt.merged {
				t.Errorf("commits %q: merge committed = %t, want %t", work.commits, got, tt.merged)
			}
			if (len(mem.Pulls) == 1) != tt.pr {
				t.Errorf("pulls = %d, want a pull request: %t", len(mem.Pulls), tt.pr)
			}
			is, _ := mem.GetIssue(ctx, 4)
			if failed := is.HasLabel("ai/failed"); failed == tt.pr {
				t.Errorf("labels = %v", is.Labels)
			}
			c := lastComment(mem, 4)
			for _, w := range tt.want {
				if !strings.Contains(c, w) {
					t.Errorf("report misses %q:\n%s", w, c)
				}
			}
			for i, wants := range tt.tasks {
				for _, w := range wants {
					if i >= len(runner.tasks) || !strings.Contains(runner.tasks[i], w) {
						t.Errorf("task %d misses %q: %q", i, w, runner.tasks)
					}
				}
			}
		})
	}
}

// A run that ends with its commit on a kept branch is a failed run: its comment carries one usage
// record, with the failed outcome and what the run cost, so the budget check and the digest count it.
func TestAKeptBranchFailureCarriesAFailedRecord(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{changed: [][]string{{"x.go"}}, pushErrs: []error{errMoved, errMoved, errMoved, nil}}
	runner := &callHookRunner{scriptRunner: scriptRunner{replies: []agent.Result{{Text: "COMMIT: feat: x (#4)\n\nDoes x.", CostUSD: 0.4}}}}
	mem, svc := workSetup(t, runner, work, nil)

	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if !slices.Equal(work.pushed, []string{keptAt}) {
		t.Fatalf("pushed %v, want the kept branch", work.pushed)
	}
	c := lastComment(mem, 4)
	rec := recordOf(t, c)
	if rec.Outcome != usage.Failed || rec.CostUSD != 0.4 || rec.Ticket != 4 || rec.Cause != usage.CauseOther {
		t.Errorf("record = %+v, want a failed run of ticket 4 costing 0.4, cause other", rec)
	}
	if !usage.Failure(c) {
		t.Errorf("the comment does not read as a failure:\n%s", c)
	}
}

// The job's deadline may come while the agent resolves the conflict: the run stops, after it has
// kept its commit (EC-4, AC-7).
func TestTheDeadlineDuringAMovedBranchsConflictKeepsTheRunsCommit(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{changed: [][]string{{"x.go"}}, pushErrs: []error{errMoved, nil}, remote: []gitops.MergeResult{{Conflicts: []string{"x.go"}}}}
	runner := &callHookRunner{scriptRunner: scriptRunner{replies: []agent.Result{{Text: "COMMIT: feat: x (#4)\n\nDoes x."}, {}}}}
	mem, svc := workSetup(t, runner, work, nil)
	clock := withJobDeadline(svc)
	runner.on = map[int]func() error{2: func() error {
		clock.t = jobStart.Add(51 * time.Minute)
		return errors.New("signal: killed")
	}}

	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if !slices.Equal(work.pushed, []string{keptAt}) {
		t.Fatalf("pushed %v, want the kept branch", work.pushed)
	}
	c := lastComment(mem, 4)
	for _, w := range []string{"job's time ran out", "`" + keptAt + "`", "conflicts in `x.go`"} {
		if !strings.Contains(c, w) {
			t.Errorf("report misses %q:\n%s", w, c)
		}
	}
	if strings.Contains(c, "nothing was pushed") {
		t.Errorf("the report must not say nothing was pushed:\n%s", c)
	}
}

// An agent's change to a CI file while it resolves the conflict is handed over, not pushed (D13); a
// CI file only the moved branch changed is not the agent's, so it is not handed over.
func TestCIChangesWhileResolvingAMovedBranchAreHandedOver(t *testing.T) {
	const ci = ".github/workflows/ci.yaml"
	tests := []struct {
		name    string
		patches map[string]string
		handoff bool
	}{
		{"the agent changed the file", nil, true},
		{"only the moved branch changed it", map[string]string{ci: ""}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			work := &fakeWork{
				changed:  [][]string{{"x.go"}, {ci, "x.go"}, {"x.go"}},
				patches:  tt.patches,
				pushErrs: []error{errMoved, nil},
				remote:   []gitops.MergeResult{{Conflicts: []string{"x.go"}}},
			}
			runner := &callHookRunner{scriptRunner: scriptRunner{replies: []agent.Result{{Text: "COMMIT: feat: x (#4)\n\nDoes x."}, {Text: "Resolved."}}}}
			mem, svc := workSetup(t, runner, work, nil)

			if _, err := svc.RunState(ctx, 4); err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(work.restored, ci) || len(work.applies) != 0 {
				t.Fatalf("the CI file must be reverted and never applied: restored %v, applies %d", work.restored, len(work.applies))
			}
			if len(mem.Pulls) != 1 {
				t.Fatalf("pulls = %d", len(mem.Pulls))
			}
			if got := strings.Contains(mem.Pulls[0].Body, "### CI changes for you to apply"); got != tt.handoff {
				t.Fatalf("handoff in the pull request = %t, want %t:\n%s", got, tt.handoff, mem.Pulls[0].Body)
			}
		})
	}
}
