package dispatch

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// newParentEnv is #594's env: split ticket #5 on feature@7 in In Review under `auto`, whose parent pull
// request goes from its recorded parent branch into the trunk, ready for review, and which the platform
// reports conflicting. The trial merge conflicts in a.go, and so does the run's.
func newParentEnv(t *testing.T, status string, replies ...agent.Result) *resolveEnv {
	t.Helper()
	ctx := context.Background()
	work := &fakeWork{merge: gitops.MergeResult{Conflicts: []string{"a.go"}}, changed: [][]string{{"a.go"}}, edited: []string{"a.go"}, resumed: true}
	runner := &scriptRunner{replies: replies}
	mem, svc := v7Setup(t, runner, status, work)
	svc.States.Project.Checks = []string{"go test ./..."}
	svc.States.Project.Autonomy = project.AutonomyAuto
	if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: labelIgnore}); err != nil {
		t.Fatal(err)
	}
	pr := splitParent(t, mem, parentBranchOf5)
	if status != "status/split" {
		if err := mem.MarkPullRequestReady(ctx, pr.Number); err != nil {
			t.Fatal(err)
		}
	}
	mem.SetMergeState(pr.Number, forge.MergeConflict)
	open, err := mem.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		t.Fatal(err)
	}
	return &resolveEnv{mem: mem, svc: svc, work: work, runner: runner, pr: pr, issues: len(open)}
}

// parentHeld are the comments on #5 that tell a held run on the parent pull request.
func (e *resolveEnv) parentHeld() []string {
	var out []string
	for _, c := range e.mem.Comments[5] {
		if strings.Contains(c, fmt.Sprintf("ai-harness:auto-resolve-held pull=%d base=main tip=", e.pr.Number)) {
			out = append(out, c)
		}
	}
	return out
}

// mainTip is the trunk's current tip, as records hold it.
func (e *resolveEnv) mainTip(t *testing.T) string {
	t.Helper()
	tip, err := e.mem.BranchHead(context.Background(), "main")
	if err != nil {
		t.Fatal(err)
	}
	return strings.ToLower(tip)
}

// reconcile runs the reconcile's pass over the pull requests into the trunk, with a working copy whose
// trial merge of the parent branch conflicts in a.go.
func (e *resolveEnv) reconcile(t *testing.T, labelJobs bool) *fakeCopy {
	t.Helper()
	e.svc.LabelJobs = labelJobs
	fake := newFakeCopy(e.mem)
	fake.conflicts[parentBranchOf5] = []string{"a.go"}
	if err := e.svc.TrunkConflicts(context.Background(), fake.open); err != nil {
		t.Fatal(err)
	}
	return fake
}

// AC-1, AC-2, AC-3, AC-4, AC-20, FR-1, FR-2, FR-3: the agents job of the split ticket resolves its parent
// pull request's conflict with the trunk with no command, pushes to the parent branch, reports on the
// ticket with the 🤖 line, moves nothing, and runs once for the tip, whichever trigger comes next.
func TestAutoResolveOnASplitTicketsParentPull(t *testing.T) {
	e := newParentEnv(t, "status/in-review", agent.Result{Text: resolution})
	e.work.merges = conflictIn("a.go")
	var logs bytes.Buffer
	e.svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	e.auto(t)
	if len(e.runner.tasks) != 1 || len(e.work.pushed) != 1 || e.work.pushed[0] != parentBranchOf5 {
		t.Fatalf("runs %d, pushed %v: want one run and one push to %s", len(e.runner.tasks), e.work.pushed, parentBranchOf5)
	}
	if strings.Contains(e.runner.tasks[0], "## Guidance") {
		t.Errorf("the task holds guidance:\n%s", e.runner.tasks[0])
	}
	recs := e.records()
	if len(recs) != 1 {
		t.Fatalf("%d records, want 1", len(recs))
	}
	for _, want := range []string{autoResolveLead, "`main` moved to", "conflicts with `" + parentBranchOf5 + "`",
		fmt.Sprintf("<!-- ai-harness:auto-resolve pull=%d base=main tip=%s -->", e.pr.Number, e.mainTip(t)), "stays in **In Review**, and no review round is counted"} {
		if !strings.Contains(recs[0], want) {
			t.Errorf("the report misses %q:\n%s", want, recs[0])
		}
	}
	e.unchangedTicket(t, "status/in-review", "")
	for _, want := range []string{"automatic resolve-conflicts started", "issue=5", fmt.Sprintf("pull=%d", e.pr.Number), "base=main", "tip=" + e.mainTip(t), "agent=implementer"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the log misses %q:\n%s", want, logs.String())
		}
	}

	// The tip is recorded: another agents job, a reconcile and a merge into the trunk start nothing.
	e.auto(t)
	fake := e.reconcile(t, true)
	if len(e.runner.tasks) != 1 || len(e.records()) != 1 || len(deferredFlips(t, e.mem)) != 0 || fake.opened != 0 {
		t.Errorf("runs %d, records %d, ai/deferred events %v, copies opened %d: want 1, 1, none, 0",
			len(e.runner.tasks), len(e.records()), deferredFlips(t, e.mem), fake.opened)
	}
}

// AC-9, EC-8: a conflict the implementer cannot resolve pushes nothing; the report names the files and
// `/ai resolve-conflicts`, and the tip gets no second run.
func TestAFailedAutoResolveOnAParentPull(t *testing.T) {
	e := newParentEnv(t, "status/in-review", agent.Result{Text: "tried"}, agent.Result{Text: "tried again"})
	e.work.merges = conflictIn("a.go")
	e.work.stuck = []string{"a.go"}
	e.auto(t)
	e.auto(t)
	if len(e.work.pushed) != 0 {
		t.Errorf("pushed %v: the parent branch must be unchanged", e.work.pushed)
	}
	recs := e.records()
	if len(recs) != 1 {
		t.Fatalf("%d records, want 1", len(recs))
	}
	for _, want := range []string{"conflicts in `a.go` are not resolved", "Nothing was pushed", "`/ai resolve-conflicts <guidance>`"} {
		if !strings.Contains(recs[0], want) {
			t.Errorf("the report misses %q:\n%s", want, recs[0])
		}
	}
	if len(e.runner.tasks) != 2 {
		t.Errorf("agent calls %d, want 2 (one run of two attempts)", len(e.runner.tasks))
	}
}

// AC-19, NFR-3: the agent's change under .gitea/ is restored before the push and handed over as a patch.
func TestAutoResolveOnAParentPullHandsCIChangesOver(t *testing.T) {
	e := newParentEnv(t, "status/in-review", agent.Result{Text: resolution})
	e.work.merges = conflictIn("a.go")
	e.work.changed = [][]string{{".gitea/workflows/x.yaml", "a.go"}, {"a.go"}}
	e.auto(t)
	if len(e.work.pushed) != 1 || e.work.pushed[0] != parentBranchOf5 {
		t.Fatalf("pushed %v", e.work.pushed)
	}
	if len(e.work.restored) != 1 || e.work.restored[0] != ".gitea/workflows/x.yaml" {
		t.Errorf("restored %v: the CI change must stay out of the push", e.work.restored)
	}
	var handoff bool
	for _, c := range e.mem.Comments[e.pr.Number] {
		handoff = handoff || strings.Contains(c, "diff --git a/.gitea/workflows/x.yaml")
	}
	if !handoff {
		t.Errorf("no handoff on the parent pull request: %q", e.mem.Comments[e.pr.Number])
	}
	if len(e.work.applies) != 0 {
		t.Errorf("CI changes applied: %+v", e.work.applies)
	}
}

// AC-5, FR-6: when the last part closes, Parts done moves the ticket to In Review; the agents job of the
// move runs the automatic run first, then the reviewer of the whole feature, on the merged branch.
func TestPartsDoneThenAutoResolveBeforeTheReviewer(t *testing.T) {
	ctx := context.Background()
	e := newParentEnv(t, "status/split", agent.Result{Text: resolution}, agent.Result{Text: "Fine.\n\nVERDICT: approve"})
	e.work.merges = conflictIn("a.go")
	addPart(t, e.mem, 6, 5, true)
	mergePull(e.mem, 950, 6)
	pd := PartsDone{T: e.mem, Catalog: featureV7(t), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if err := closePart(t, e.mem, pd, 6); err != nil {
		t.Fatal(err)
	}
	if status(e.mem, 5) != "status/in-review" || prOf(t, e.mem, e.pr.Number).Draft {
		t.Fatalf("Parts done did not move #5 to In Review: %s, draft %t", status(e.mem, 5), prOf(t, e.mem, e.pr.Number).Draft)
	}
	// The agents job of the move: AutoResolve, then the state agent (runTicket).
	e.auto(t)
	if ran, err := e.svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if len(e.runner.agents) != 2 || e.runner.agents[0].Name != "implementer" || e.runner.agents[1].Name != "reviewer" {
		names := make([]string, len(e.runner.agents))
		for i, a := range e.runner.agents {
			names[i] = a.Name
		}
		t.Fatalf("agents %v: want the implementer, then the reviewer", names)
	}
	if len(e.work.pushed) != 1 || e.work.pushed[0] != parentBranchOf5 || len(e.records()) != 1 {
		t.Errorf("pushed %v, records %d: the merge is pushed before the review", e.work.pushed, len(e.records()))
	}
	if e.work.branch != parentBranchOf5 {
		t.Errorf("the reviewer checked out %q, want %s", e.work.branch, parentBranchOf5)
	}
}

// AC-11, AC-13, AC-14, AC-15, AC-16, FR-1, FR-7, FR-8, EC-1 to EC-5, EC-10: a parent pull request out of
// scope, or not reported conflicting, gets no run from the agents job or the reconcile, nothing is
// recorded and nothing is posted.
func TestAutoResolveLeavesAParentPullOut(t *testing.T) {
	tests := map[string]func(t *testing.T, e *resolveEnv){
		"in Split": func(t *testing.T, e *resolveEnv) {
			moveTo(t, e.mem, 5, "status/in-review", "status/split")
			e.mem.Pulls[0].Draft = true
		},
		"lost Closes #5":             func(_ *testing.T, e *resolveEnv) { e.mem.Pulls[0].Body = "The parts merge here." },
		"another head than recorded": func(_ *testing.T, e *resolveEnv) { e.mem.Pulls[0].Head = "feature/other" },
		"a person's pull request":    func(_ *testing.T, e *resolveEnv) { e.mem.Pulls[0].Author = "dev" },
		"closed by a human":          func(_ *testing.T, e *resolveEnv) { e.mem.Pulls[0].Open = false },
		"a fork": func(_ *testing.T, e *resolveEnv) {
			e.mem.Pulls[0].Fork, e.mem.Pulls[0].HeadRepo = true, "someone/fork"
		},
		"a part split again": func(_ *testing.T, e *resolveEnv) {
			e.mem.LinkPart(5, 4)
			e.mem.Pulls[0].Base = autoParent
		},
		"merge state not computed": func(_ *testing.T, e *resolveEnv) { e.mem.SetMergeState(e.pr.Number, forge.MergeUnknown) },
		"standard": func(t *testing.T, e *resolveEnv) {
			e.svc.States.Project.Autonomy = project.AutonomyStandard
			addLabel(t, e.mem, 5, labelFailed) // a hold, which is told only under auto
		},
		"guided": func(t *testing.T, e *resolveEnv) {
			e.svc.States.Project.Autonomy = project.AutonomyGuided
			addLabel(t, e.mem, 5, labelFailed)
		},
	}
	for name, arrange := range tests {
		t.Run(name, func(t *testing.T) {
			e := newParentEnv(t, "status/in-review", agent.Result{Text: resolution})
			e.work.merges = conflictIn("a.go")
			arrange(t, e)
			before := len(e.mem.Comments[5])
			e.auto(t)
			e.reconcile(t, true)
			e.reconcile(t, false)
			if len(e.runner.tasks) != 0 || len(e.records()) != 0 || len(e.work.pushed) != 0 {
				t.Errorf("runs %d, records %q, pushed %v: want none", len(e.runner.tasks), e.records(), e.work.pushed)
			}
			if flips := deferredFlips(t, e.mem); len(flips) != 0 {
				t.Errorf("ai/deferred events %v: want none", flips)
			}
			if got := e.mem.Comments[5][before:]; len(got) != 0 {
				t.Errorf("comments posted on #5: %q", got)
			}
		})
	}
}

// AC-10, AC-12, AC-20, EC-6, EC-7: a held run on the parent pull request gets exactly one comment per
// tip, from the agents job or the reconcile, with the condition; the log names every field.
func TestAHeldRunOnAParentPullIsToldOnce(t *testing.T) {
	tests := map[string]struct {
		labelJobs bool
		label     string
		condition string
		logged    string
	}{
		"ai/working, on Gitea": {true, labelWorking, "`ai/working`", "condition=ai/working"},
		"clear, on GitHub":     {false, "", "this platform starts no agents job for a label change the engine makes", `condition="no label jobs"`},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			e := newParentEnv(t, "status/in-review", agent.Result{Text: resolution})
			if tc.label != "" {
				addLabel(t, e.mem, 5, tc.label)
			}
			var logs bytes.Buffer
			e.svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
			if tc.label != "" {
				e.auto(t)
			}
			e.reconcile(t, tc.labelJobs)
			e.reconcile(t, tc.labelJobs)
			notes := e.parentHeld()
			if len(notes) != 1 {
				t.Fatalf("%d held notes, want 1: %q", len(notes), e.mem.Comments[5])
			}
			for _, want := range []string{fmt.Sprintf("pull request #%d conflicts with `main`", e.pr.Number), tc.condition, "`/ai resolve-conflicts`"} {
				if !strings.Contains(notes[0], want) {
					t.Errorf("the held note misses %q:\n%s", want, notes[0])
				}
			}
			if len(e.runner.tasks) != 0 || len(e.records()) != 0 || len(deferredFlips(t, e.mem)) != 0 {
				t.Errorf("runs %d, records %d, ai/deferred events %v: want none", len(e.runner.tasks), len(e.records()), deferredFlips(t, e.mem))
			}
			line := ""
			for _, l := range strings.Split(logs.String(), "\n") {
				if strings.Contains(l, "automatic resolve-conflicts held") {
					line = l
					break
				}
			}
			for _, want := range []string{"issue=5", fmt.Sprintf("pull=%d", e.pr.Number), "base=main", "tip=" + e.mainTip(t), "agent=implementer", tc.logged} {
				if !strings.Contains(line, want) {
					t.Errorf("the held log line misses %q:\n%s", want, logs.String())
				}
			}
		})
	}
}

// AC-6, AC-8, AC-18, FR-4, NFR-1, NFR-4: the reconcile hands a confirmed conflict of a parent pull
// request over on Gitea, with no comment, and the agents job it starts runs; with no conflict it clones
// nothing and starts nothing.
func TestTheReconcileHandsAParentPullsConflictOver(t *testing.T) {
	t.Run("a conflict", func(t *testing.T) {
		e := newParentEnv(t, "status/in-review", agent.Result{Text: resolution})
		e.work.merges = conflictIn("a.go")
		before := len(e.mem.Comments[5])
		fake := e.reconcile(t, true)
		if flips := deferredFlips(t, e.mem); len(flips) != 2 || !flips[0] || flips[1] {
			t.Fatalf("ai/deferred events %v, want added then removed", flips)
		}
		if len(e.mem.Comments[5]) != before || fake.opened != 1 || fake.closed != 1 {
			t.Errorf("comments %d (before %d), copies opened %d, closed %d", len(e.mem.Comments[5]), before, fake.opened, fake.closed)
		}
		e.auto(t) // the agents job the hand-off starts
		if len(e.runner.tasks) != 1 || len(e.work.pushed) != 1 || e.work.pushed[0] != parentBranchOf5 {
			t.Errorf("runs %d, pushed %v: want one run on %s", len(e.runner.tasks), e.work.pushed, parentBranchOf5)
		}
		e.reconcile(t, true)
		if flips := deferredFlips(t, e.mem); len(flips) != 2 {
			t.Errorf("ai/deferred events %v after the run: want no second hand-off", flips)
		}
	})
	t.Run("no conflict", func(t *testing.T) {
		e := newParentEnv(t, "status/in-review")
		e.mem.SetMergeState(e.pr.Number, forge.MergeClean)
		if fake := e.reconcile(t, true); fake.opened != 0 || len(deferredFlips(t, e.mem)) != 0 {
			t.Errorf("copies opened %d, ai/deferred events %v: want none", fake.opened, deferredFlips(t, e.mem))
		}
	})
}

// AC-7, FR-5: a parent pull request that a merge into the trunk makes conflict gets the run in the agents
// job of that merge.
func TestAutoResolveOnAParentPullAfterAMergeIntoTheTrunk(t *testing.T) {
	ctx := context.Background()
	e := newParentEnv(t, "status/in-review", agent.Result{Text: resolution})
	e.work.merges = conflictIn("a.go")
	sib, err := e.mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/6-y", Base: "main", Title: "feat: y", Body: "Closes #6"})
	if err != nil {
		t.Fatal(err)
	}
	for i := range e.mem.Pulls {
		if e.mem.Pulls[i].Number == sib.Number {
			e.mem.Pulls[i].Merged, e.mem.Pulls[i].Open = true, false
		}
	}
	e.mem.SetOpen(sib.Number, false)
	if err := e.svc.AutoResolveAfterMerge(ctx, sib.Number); err != nil {
		t.Fatal(err)
	}
	if len(e.runner.tasks) != 1 || len(e.records()) != 1 || len(e.work.pushed) != 1 || e.work.pushed[0] != parentBranchOf5 {
		t.Errorf("runs %d, records %d, pushed %v: want one run on %s", len(e.runner.tasks), len(e.records()), e.work.pushed, parentBranchOf5)
	}
}

// AC-17, NFR-2, EC-11: another job claims the same parent pull request and tip first; this job's claim
// is deleted and no second run happens.
func TestTwoJobsClaimAParentPullsTipOnce(t *testing.T) {
	e := newParentEnv(t, "status/in-review", agent.Result{Text: resolution})
	e.work.merges = conflictIn("a.go")
	other := "the other job's claim\n\n" + autoTrigger{pull: e.pr.Number, base: "main", tip: e.mainTip(t)}.record()
	e.svc.T = &racingComment{Memory: e.mem, number: 5, author: "ai-bot", body: other}
	e.auto(t)
	if recs := e.records(); len(recs) != 1 || recs[0] != other {
		t.Errorf("records %q, want the other job's only", recs)
	}
	if len(e.runner.tasks) != 0 || len(e.work.pushed) != 0 {
		t.Errorf("runs %d, pushed %v: the other job runs it", len(e.runner.tasks), e.work.pushed)
	}
}
