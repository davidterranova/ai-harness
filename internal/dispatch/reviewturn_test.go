package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// ciWorkflow would start a run for a push to a pull request.
const ciWorkflow = "on: pull_request\n"

// restsInReview says that the reviewer ran for the ticket's stay in In Review, so that it is not due.
func restsInReview(t *testing.T, mem *forge.Memory, n int64) {
	t.Helper()
	events, err := mem.LabelEvents(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	mem.AddComment(n, "ai-bot", "done\n\n"+runTag("reviewer", entryID(events, "status/in-review"), 1))
}

// lastSteps is the last step of a reconcile on the repository of svc, with a working copy.
func lastSteps(t *testing.T, svc *Service, open OpenCopy) {
	t.Helper()
	n, ok := svc.next()
	if !ok {
		t.Fatal("no workflow")
	}
	n.Facts = svc.ReconcileFacts(open)
	n.SettleAllNeedsYou(context.Background(), svc.T)
}

// reviewers loads the two agents of a ticket in review.
func reviewers(t *testing.T) agent.Config {
	t.Helper()
	cfg, err := agent.Load(fsys(map[string]string{
		"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
		"agents/reviewer.yaml":    "name: reviewer\nprompt: p.md\ntools: { allow: [Read] }\ncan: { review: true }\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// restEnv is ticket #4 at rest in review, with an open pull request of the harness into the trunk.
type restEnv struct {
	*rowEnv
	pr forge.PullRequest
}

func newRestEnv(t *testing.T, level project.Autonomy) *restEnv {
	t.Helper()
	e := &restEnv{rowEnv: newRowEnv(t)}
	e.svc.Agents = reviewers(t)
	e.svc.States.Project.Autonomy = level
	e.pr = e.mem.Pulls[0]
	e.mem.SetFile("main", "a.go", "package a")
	e.mem.SetFile(e.pr.Head, ".gitea/workflows/ci.yaml", ciWorkflow)
	e.mem.SetMergeState(e.pr.Number, forge.MergeClean)
	e.f.heads[e.pr.Head] = shaA
	restsInReview(t, e.mem, 4)
	return e
}

// want syncs the ticket as a job other than the reconcile, then runs the last step of a reconcile, each from
// both values of the label, and checks the label after each.
func (e *restEnv) want(want bool) {
	e.t.Helper()
	for _, had := range []bool{false, true} {
		for _, reconcile := range []bool{false, true} {
			e.label(had)
			if reconcile {
				lastSteps(e.t, e.svc, e.copy.open)
			} else {
				settleReconcile(e.t, e.svc)
			}
			wantNeedsYou(e.t, e.mem, 4, want, fmt.Sprintf("reconcile %t, label before %t\n%s", reconcile, had, e.logs))
		}
	}
}

func (e *restEnv) label(on bool) {
	e.t.Helper()
	switch {
	case on:
		setNeedsYou(e.t, e.mem, 4)
	case hasNeedsYou(e.t, e.mem, 4):
		if err := e.mem.RemoveIssueLabel(context.Background(), 4, "needs/you"); err != nil {
			e.t.Fatal(err)
		}
	}
}

// AC-9, AC-10, AC-11, EC-8: under `standard`, the label waits for the end of CI, whatever its result, unless
// a CI patch or an opt-in suite needs a person already.
func TestNeedsYouFollowsCIInReview(t *testing.T) {
	ci := func(conclusion string) func(*restEnv) { return func(e *restEnv) { e.ci(shaA, conclusion) } }
	tests := map[string]struct {
		arrange func(*restEnv)
		want    bool
	}{
		"AC-10: CI runs":            {ci(""), false},
		"CI has not started":        {func(*restEnv) {}, false},
		"AC-11: CI passed":          {ci(forge.RunSuccess), true},
		"AC-11: CI failed":          {ci(forge.RunFailure), true},
		"AC-11: CI was cancelled":   {ci(forge.RunCancelled), true},
		"one of two workflows runs": {func(e *restEnv) { ci(forge.RunSuccess)(e); e.otherRun() }, false},
		"no CI applies":             {func(e *restEnv) { e.mem.SetFile(e.pr.Head, ".gitea/workflows/ci.yaml", "on: workflow_dispatch\n") }, true},
		"AC-9: a CI patch, CI runs": {func(e *restEnv) {
			ci("")(e)
			e.mem.AddComment(e.pr.Number, "ai-bot", ciSectionAt(ciChanges{ciFile: patchFor(ciFile, ciBefore, ciAfter)}, ""))
		}, true},
		"AC-9: an opt-in suite, CI runs": {func(e *restEnv) {
			ci("")(e)
			e.optIn("harness/agents/x.yaml")
		}, true},
		"an opt-in suite whose paths did not change": {func(e *restEnv) {
			ci("")(e)
			e.optIn("README.md")
		}, false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newRestEnv(t, project.AutonomyStandard)
			tt.arrange(e)
			e.want(tt.want)
		})
	}
}

// otherRun is a run of a second workflow, still going.
func (e *restEnv) otherRun() {
	e.runs++
	e.mem.SetRun(forge.Run{ID: e.runs, Status: forge.RunInProgress, Commit: shaA, Workflow: "e2e.yaml"})
}

// optIn has the pull request change path, in a repository with opt-in suites.
func (e *restEnv) optIn(path string) {
	e.svc.States.Project.OptInTests = optInRules
	e.mem.PullFiles = map[int64]forge.ChangedFiles{e.pr.Number: {Complete: true, Files: []forge.ChangedFile{{Path: path}}}}
}

// AC-13 of #794: the reconcile that the end of the first of two CI workflows starts leaves the label off, and
// the one that the end of the last starts sets it.
func TestNeedsYouComesWithTheEndOfTheLastCIWorkflow(t *testing.T) {
	e := newRestEnv(t, project.AutonomyStandard)
	e.ci(shaA, forge.RunSuccess)
	lint := forge.Run{ID: 900, Status: forge.RunInProgress, Commit: shaA, Workflow: "lint.yaml"}
	e.mem.SetRun(lint)
	lastSteps(t, e.svc, e.copy.open)
	wantNeedsYou(t, e.mem, 4, false, "one workflow still runs")
	lint.Status, lint.Conclusion = forge.RunCompleted, forge.RunSuccess
	e.mem.SetRun(lint)
	lastSteps(t, e.svc, e.copy.open)
	wantNeedsYou(t, e.mem, 4, true, "both workflows ended")
}

// AC-15, AC-16, EC-5, TD-3: under `auto`, on a head whose CI failed, the label is off exactly when the
// reconcile would start a fix round.
func TestNeedsYouWhereACIFixRoundIsDue(t *testing.T) {
	own := func(e *restEnv) { e.pushed(shaA, headByImplementer); e.approved(shaA); e.head(shaA) }
	tests := map[string]struct {
		arrange func(*restEnv)
		rounds  int
	}{
		"AC-15: a round is due":     {own, 1},
		"a person merged the base":  {func(e *restEnv) { own(e); e.copy.onlyMerges = true; e.head(shaB) }, 1},
		"EC-5: a person's commits":  {func(e *restEnv) { own(e); e.head(shaB) }, 0},
		"EC-5: no head of ours":     {func(e *restEnv) { e.head(shaA) }, 0},
		"EC-5: the budget is spent": {func(e *restEnv) { own(e); e.spend() }, 0},
		"EC-5: two rounds in a row": {func(e *restEnv) {
			e.pushed(shaA, headByImplementer)
			e.round(shaA)
			e.pushed(shaB, headByCIFix)
			e.round(shaB)
			e.pushed(shaC, headByCIFix)
			e.approved(shaC)
			e.head(shaC)
		}, 0},
		"the head had its round": {func(e *restEnv) { own(e); e.round(shaA) }, 0},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newRestEnv(t, project.AutonomyAuto)
			tt.arrange(e)
			lastSteps(t, e.svc, e.copy.open)
			wantNeedsYou(t, e.mem, 4, tt.rounds == 0, "before the step\n"+e.logs.String())
			e.reconcile(tt.rounds)
		})
	}
	// TD-6: only the reconcile has the working copy that tells what a person's head holds.
	t.Run("a person's head, outside the reconcile", func(t *testing.T) {
		for _, had := range []bool{false, true} {
			e := newRestEnv(t, project.AutonomyAuto)
			own(e)
			e.head(shaB)
			e.label(had)
			settleReconcile(t, e.svc)
			wantNeedsYou(t, e.mem, 4, had, "an unknown answer")
		}
	})
}

// spend has the ticket's runs reach its budget.
func (e *restEnv) spend() {
	e.t.Helper()
	e.svc.Agents.Claude.TicketBudgetUSD = 1
	e.comment(spentReport(4))
}

// AC-21, EC-4, NFR-3: what cannot be read, or is not computed yet, leaves the label as it is, with the cause
// in the log.
func TestNeedsYouStaysWhenReviewCannotBeRead(t *testing.T) {
	tests := map[string]struct {
		level project.Autonomy
		spoil func(*restEnv)
		cause string
	}{
		"CI, under standard": {project.AutonomyStandard, func(e *restEnv) { e.f.commitRunsErr = errors.New("runs: 403") }, "runs: 403"},
		"CI, under auto":     {project.AutonomyAuto, func(e *restEnv) { e.f.commitRunsErr = errors.New("runs: 403") }, "runs: 403"},
		"the changed files": {project.AutonomyStandard, func(e *restEnv) {
			e.optIn("a.go")
			e.mem.PullFilesErr = errors.New("files: 502")
		}, "files: 502"},
		"a fork": {project.AutonomyStandard, func(e *restEnv) { e.mem.Pulls[0].Fork = true }, "comes from a fork"},
		"no merge state yet, no CI run": {project.AutonomyStandard, func(e *restEnv) {
			e.mem.SetMergeState(e.pr.Number, forge.MergeUnknown)
		}, "gives no merge state"},
		"no merge state yet, under auto": {project.AutonomyAuto, func(e *restEnv) {
			e.ci(shaA, forge.RunSuccess)
			e.mem.SetMergeState(e.pr.Number, forge.MergeUnknown)
		}, condStateUnknown},
	}
	for name, tt := range tests {
		for _, had := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/label %t", name, had), func(t *testing.T) {
				e := newRestEnv(t, tt.level)
				tt.spoil(e)
				e.label(had)
				e.logs.Reset()
				lastSteps(t, e.svc, e.copy.open)
				wantNeedsYou(t, e.mem, 4, had, "after the reconcile")
				if log := e.logs.String(); !strings.Contains(log, "level=WARN") || !strings.Contains(log, tt.cause) || !strings.Contains(log, "issue=4") {
					t.Errorf("the log misses the cause %q:\n%s", tt.cause, log)
				}
			})
		}
	}
}

// NFR-6: a CI patch needs no read of CI outside `auto`.
func TestAPatchNeedsNoReadOfCI(t *testing.T) {
	e := newRestEnv(t, project.AutonomyStandard)
	e.f.commitRunsErr = errors.New("runs: 403")
	e.mem.AddComment(e.pr.Number, "ai-bot", ciSectionAt(ciChanges{ciFile: patchFor(ciFile, ciBefore, ciAfter)}, ""))
	e.want(true)
}

// AC-30, EC-6, TD-6: a conflict on a head without a CI run needs a person, once a trial merge confirms it,
// which only the reconcile makes. A conflict the trial merge does not find is a check that still runs.
func TestNeedsYouOnAConflictWithNoCIRun(t *testing.T) {
	for name, confirmed := range map[string]bool{"AC-30: confirmed": true, "a clean trial merge": false} {
		t.Run(name, func(t *testing.T) {
			for _, had := range []bool{false, true} {
				e := newRestEnv(t, project.AutonomyStandard)
				e.mem.SetMergeState(e.pr.Number, forge.MergeConflict)
				if confirmed {
					e.copy.conflicts[e.pr.Head] = []string{"a.go"}
				}
				e.label(had)
				settleReconcile(t, e.svc)
				wantNeedsYou(t, e.mem, 4, had, "outside the reconcile")
				lastSteps(t, e.svc, e.copy.open)
				wantNeedsYou(t, e.mem, 4, confirmed, "after the reconcile")
			}
		})
	}
	t.Run("CI runs", func(t *testing.T) {
		e := newRestEnv(t, project.AutonomyStandard)
		e.mem.SetMergeState(e.pr.Number, forge.MergeConflict)
		e.ci(shaA, "")
		e.want(false)
		if e.copy.opened != 0 || e.mem.MergeStateReads[e.pr.Number] != 0 {
			t.Errorf("%d copies opened, merge state read %d times, want none", e.copy.opened, e.mem.MergeStateReads[e.pr.Number])
		}
	})
}

// AC-15, AC-16, EC-6, FR-11: under `auto`, a conflict with the trunk is the engine's while its resolution is
// due, on a ticket's pull request and on a split ticket's parent pull request, and a person's otherwise.
func TestNeedsYouOnAConflictWithTheTrunk(t *testing.T) {
	envs := map[string]struct {
		build func(*testing.T) *resolveEnv
		head  string
	}{
		"a ticket": {func(t *testing.T) *resolveEnv { return newTrunkEnv(t) }, "ai/5-x"},
		"a parent": {func(t *testing.T) *resolveEnv { return newParentEnv(t, "status/in-review") }, parentBranchOf5},
	}
	heldNotice := func(t *testing.T, e *resolveEnv) {
		e.mem.AddComment(5, "ai-bot", heldMarker(autoTrigger{pull: e.pr.Number, base: "main", tip: e.mainTip(t)}))
	}
	tests := map[string]struct {
		labelJobs bool
		arrange   func(*testing.T, *resolveEnv)
		clean     bool // the trial merge finds no conflict
		want      bool
	}{
		"AC-15: a resolution is due": {labelJobs: true, arrange: func(*testing.T, *resolveEnv) {}},
		"EC-6: the tip had its run": {labelJobs: true, arrange: func(t *testing.T, e *resolveEnv) {
			e.mem.AddComment(5, "ai-bot", autoTrigger{pull: e.pr.Number, base: "main", tip: e.mainTip(t)}.record())
		}, want: true},
		"EC-6: the budget is spent": {labelJobs: true, arrange: func(_ *testing.T, e *resolveEnv) {
			e.svc.Agents.Claude.TicketBudgetUSD = 1
			e.mem.AddComment(5, "ai-bot", spentReport(5))
		}, want: true},
		"EC-6: the reconcile cannot hand it over": {arrange: func(*testing.T, *resolveEnv) {}, want: true},
		// The notice of a hold that is over: the trial merge of this reconcile decides, not the notice.
		"told as held, and still conflicts":            {labelJobs: true, arrange: heldNotice},
		"told as held, but the trial merge is clean":   {labelJobs: true, arrange: heldNotice, clean: true, want: true},
		"reported by the platform, but merges cleanly": {labelJobs: true, arrange: func(*testing.T, *resolveEnv) {}, clean: true, want: true},
	}
	for kind, env := range envs {
		for name, tt := range tests {
			t.Run(kind+"/"+name, func(t *testing.T) {
				e := env.build(t)
				restsInReview(t, e.mem, 5)
				e.svc.LabelJobs = tt.labelJobs
				sha, err := e.mem.BranchHead(context.Background(), env.head)
				if err != nil {
					t.Fatal(err)
				}
				setCI(e.mem, 77, sha, forge.RunSuccess)
				tt.arrange(t, e)
				fake := newFakeCopy(e.mem)
				if !tt.clean {
					fake.conflicts[env.head] = []string{"a.go"}
				}
				if err := e.svc.TrunkConflicts(context.Background(), fake.open); err != nil {
					t.Fatal(err)
				}
				discards := fake.discards
				lastSteps(t, e.svc, fake.open)
				wantNeedsYou(t, e.mem, 5, tt.want, "after the reconcile")
				switch {
				case tt.want && kind == "a ticket": // a part of #4, which records no parent branch: the row above the conflict
					wantStep(t, e.mem, 5, false, condNoParent, "(#4)")
				case tt.clean:
					wantStep(t, e.mem, 5, false, "Merge the pull request.")
				default:
					wantStep(t, e.mem, 5, !tt.want, "he pull request conflicts with its base")
				}
				if fake.discards != discards {
					t.Error("the last step made a trial merge of its own: want the result of the step before it")
				}
			})
		}
	}
	// NFR-4: outside the reconcile, the conflict is not confirmed, so the label stays.
	t.Run("outside the reconcile", func(t *testing.T) {
		e := newTrunkEnv(t)
		restsInReview(t, e.mem, 5)
		e.svc.LabelJobs = true
		setNeedsYou(t, e.mem, 5)
		settleReconcile(t, e.svc)
		wantNeedsYou(t, e.mem, 5, true, "after a sync")
	})
}

// AC-15, AC-16, EC-7, TD-3: under `auto`, the label is off a part exactly when the engine would merge it. A
// step that waits for CI is nobody's turn.
func TestNeedsYouWhereTheMergeOfAPartIsDue(t *testing.T) {
	unlabelled := func(*mergeEnv) {}
	tests := map[string]struct {
		arrange      func(*mergeEnv)
		merged, want bool
	}{
		"AC-15: ready": {arrange: unlabelled, merged: true},
		"EC-7: a person requests changes": {arrange: func(e *mergeEnv) {
			e.mem.AddReview(e.pr.Number, "dev", forge.ReviewRequestChanges, "no")
		}, want: true},
		"EC-7: the platform refused this head": {arrange: func(e *mergeEnv) {
			e.f.beforeMerge = func() {}
			e.mem.AddComment(6, "ai-bot", fmt.Sprintf(mergeRefusedFmt, 6, e.head(e.pr.Head)))
		}, merged: true, want: true}, // the step asks again, and may be allowed by now
		"no approval": {arrange: func(e *mergeEnv) { e.approve(6, "") }, want: true},
		"a CI patch waits": {arrange: func(e *mergeEnv) {
			e.mem.AddComment(e.pr.Number, "ai-bot", ciSectionAt(ciChanges{ciFile: patchFor(ciFile, ciBefore, ciAfter)}, ""))
		}, want: true},
		"CI runs":                      {arrange: func(e *mergeEnv) { e.ci(e.head(e.pr.Head), "") }},
		"standard":                     {arrange: func(e *mergeEnv) { e.svc.States.Project.Autonomy = project.AutonomyStandard }, want: true},
		"the kill switch is no reason": {arrange: func(e *mergeEnv) { e.svc.Paused = true }},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newMergeEnv(t)
			restsInReview(t, e.mem, 6)
			tt.arrange(e)
			lastSteps(t, e.svc, e.copy.open)
			wantNeedsYou(t, e.mem, 6, tt.want, "before the step\n"+e.logs.String())
			// FR-9 of #821: the block never says to merge what the engine merges; it names what holds it.
			if body := mustIssue(t, e.mem, 6).Body; strings.Contains(body, "- Merge the pull request.") != (name == "standard") {
				t.Errorf("block:\n%s", body)
			}
			e.check(6)
			if got := e.isMerged(e.pr.Number); got != tt.merged {
				t.Errorf("merged %t, want %t\n%s", got, tt.merged, e.logs)
			}
		})
	}
	// TD-6: a part that lacks only a clean merge state is unknown until the conflict is confirmed.
	for name, tt := range map[string]struct {
		state       forge.MergeState
		conflicting bool
		approved    bool
		had, want   bool
	}{
		"not computed":                      {state: forge.MergeUnknown, approved: true},
		"not computed, with the label":      {state: forge.MergeUnknown, approved: true, had: true, want: true},
		"not computed, but not approved":    {state: forge.MergeUnknown, want: true},
		"a conflict that is not one":        {state: forge.MergeConflict, approved: true},
		"a conflict the trial merge proves": {state: forge.MergeConflict, conflicting: true, approved: true, want: true},
	} {
		t.Run("merge state/"+name, func(t *testing.T) {
			e := newMergeEnv(t)
			restsInReview(t, e.mem, 6)
			if !tt.approved {
				e.approve(6, "")
			}
			e.mem.SetMergeState(e.pr.Number, tt.state)
			if tt.conflicting {
				e.copy.conflicts[e.pr.Head] = []string{"a.go"}
			}
			if tt.had {
				setNeedsYou(t, e.mem, 6)
			}
			lastSteps(t, e.svc, e.copy.open)
			wantNeedsYou(t, e.mem, 6, tt.want, "after the reconcile\n"+e.logs.String())
		})
	}
}

// TD-7: a part behind its parent branch is the engine's to bring up to date, until its note says that the
// merge conflicts, or was refused, and no agent is to resolve it.
func TestNeedsYouOnAPartBehindItsParentBranch(t *testing.T) {
	note := func(why string) func(*mergeEnv) {
		return func(e *mergeEnv) {
			e.mem.AddComment(6, "ai-bot", why+"\n\n"+fmt.Sprintf(parentMergeMarker, 6, parentBranchOf5, e.head(parentBranchOf5)))
		}
	}
	conflict := note("merging it into `x` " + parentConflictsIn + " `a.go`")
	tests := map[string]struct {
		arrange  func(*mergeEnv)
		noJobs   bool
		standard bool
		want     bool
	}{
		"the catch-up is due":                 {arrange: func(*mergeEnv) {}},
		"standard":                            {arrange: func(*mergeEnv) {}, standard: true, want: true},
		"AC-15: a resolution is due":          {arrange: conflict},
		"EC-6: no job would resolve it":       {arrange: conflict, noJobs: true, want: true},
		"the platform refused the push":       {arrange: note("the platform refused its push"), want: true},
		"the split ticket's tree is left out": {arrange: func(e *mergeEnv) { addLabel(e.t, e.mem, 5, labelIgnore) }, want: true},
		"EC-6: the tip had its run": {arrange: func(e *mergeEnv) {
			conflict(e)
			e.mem.AddComment(6, "ai-bot", autoTrigger{pull: e.pr.Number, base: parentBranchOf5, tip: e.head(parentBranchOf5)}.record())
		}, want: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newMergeEnv(t)
			restsInReview(t, e.mem, 6)
			e.approve(6, "") // so that the merge is not due
			e.commit(parentBranchOf5, "other.go")
			e.svc.LabelJobs = !tt.noJobs
			if tt.standard {
				e.svc.States.Project.Autonomy = project.AutonomyStandard
			}
			tt.arrange(e)
			lastSteps(t, e.svc, e.copy.open)
			wantNeedsYou(t, e.mem, 6, tt.want, "after the reconcile\n"+e.logs.String())
		})
	}
}

// NFR-2 of #715: reading the facts writes nothing, also where a step of the engine would comment.
func TestTheFactsWriteNothing(t *testing.T) {
	e := newRestEnv(t, project.AutonomyAuto)
	e.pushed(shaA, headByImplementer)
	e.approved(shaA)
	e.head(shaB) // a person's commits: the CI fix step posts a comment
	logs := &bytes.Buffer{}
	e.svc.Log = slog.New(slog.NewTextHandler(logs, nil))
	before := len(e.mem.Comments[4])
	is := mustIssue(t, e.mem, 4)
	step, err := e.svc.ReconcileFacts(e.copy.open).EngineStep(context.Background(), is, e.pr)
	if err != nil || step != "" || len(e.mem.Comments[4]) != before || logs.Len() != 0 {
		t.Errorf("EngineStep = %q, %v; %d new comments; log:\n%s", step, err, len(e.mem.Comments[4])-before, logs)
	}
}

// spentReport is the report of a run of a ticket that cost $2.
func spentReport(ticket int64) string {
	return "a run\n" + usage.Format(usage.Record{Version: usage.Version, RunID: "1-c1", Agent: "implementer", Model: "m", Usage: usage.Usage{CostUSD: 2}, Outcome: usage.OK, Ticket: ticket})
}
