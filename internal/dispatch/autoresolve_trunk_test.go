package dispatch

import (
	"context"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

// newTrunkEnv is the auto env of #569 with ticket #5's bot pull request going into the trunk (#571),
// which the platform reports conflicting. The trial merge conflicts in a.go, and so does the run's.
func newTrunkEnv(t *testing.T, replies ...agent.Result) *resolveEnv {
	t.Helper()
	e := newAutoEnv(t, replies...)
	e.mem.Pulls[0].Base = "main"
	e.mem.SetMergeState(e.pr.Number, forge.MergeConflict)
	return e
}

// heldNotes are the comments on #5 that tell a held run (FR-9).
func (e *resolveEnv) heldNotes() []string {
	var out []string
	for _, c := range e.mem.Comments[5] {
		if strings.Contains(c, "ai-harness:auto-resolve-held pull=900 base=main tip=") {
			out = append(out, c)
		}
	}
	return out
}

// racingComment is a forge where another job comments on an issue first, once, just before this job's
// first comment on it: the race NFR-2 guards against.
type racingComment struct {
	*forge.Memory
	number       int64
	author, body string
	done         bool
}

func (r *racingComment) Comment(ctx context.Context, number int64, body string) (forge.Comment, error) {
	if number == r.number && !r.done {
		r.done = true
		r.AddComment(number, r.author, r.body)
	}
	return r.Memory.Comment(ctx, number, body)
}

// deferredFlips are the ai/deferred label events of #5: true for added.
func deferredFlips(t *testing.T, mem *forge.Memory) []bool {
	t.Helper()
	events, err := mem.LabelEvents(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	var flips []bool
	for _, ev := range events {
		if ev.Label == labelDeferred {
			flips = append(flips, ev.Added)
		}
	}
	return flips
}

// FR-1, AC-5: in the agents job of the ticket, a pull request into the trunk that conflicts runs the
// command's flow once for the trunk's tip, with the engine as requester.
func TestAutoResolveOnAPullRequestIntoTheTrunk(t *testing.T) {
	e := newTrunkEnv(t, agent.Result{Text: resolution})
	e.work.merges = conflictIn("a.go")
	e.auto(t)
	if len(e.runner.tasks) != 1 || len(e.work.pushed) != 1 || e.work.pushed[0] != "ai/5-x" {
		t.Fatalf("runs %d, pushed %v: want one run and one push", len(e.runner.tasks), e.work.pushed)
	}
	recs := e.records()
	if len(recs) != 1 || !strings.Contains(recs[0], "<!-- ai-harness:auto-resolve pull=900 base=main tip=") || !strings.Contains(recs[0], "`main` moved to") {
		t.Fatalf("records %q", recs)
	}
	if m := e.work.messages[0]; !strings.Contains(m, "Requested by the engine (autonomy: auto, main at ") {
		t.Errorf("merge message = %q", m)
	}
	e.auto(t)
	if len(e.runner.tasks) != 1 || len(e.records()) != 1 {
		t.Errorf("runs %d, records %d after a second pass: want 1 and 1", len(e.runner.tasks), len(e.records()))
	}
}

// FR-3, AC-20, EC-14: a state that is not computed, a clean one, or a reported conflict that the trial
// merge finds clean starts no run and records no tip; the next pass reads it again.
func TestAutoResolveOnTheTrunkNeedsAConfirmedConflict(t *testing.T) {
	tests := map[string]struct {
		state forge.MergeState
		trial gitops.MergeResult
	}{
		"being checked or not computed": {state: forge.MergeUnknown, trial: gitops.MergeResult{Conflicts: []string{"a.go"}}},
		"a draft with no state":         {state: forge.MergeDraft, trial: gitops.MergeResult{Conflicts: []string{"a.go"}}},
		"clean":                         {state: forge.MergeClean, trial: gitops.MergeResult{Conflicts: []string{"a.go"}}},
		"a clean trial merge":           {state: forge.MergeConflict, trial: gitops.MergeResult{Merged: true}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			e := newTrunkEnv(t, agent.Result{Text: resolution})
			e.mem.SetMergeState(900, tc.state)
			e.work.merge = tc.trial
			e.auto(t)
			if len(e.runner.tasks) != 0 || len(e.records()) != 0 || len(e.heldNotes()) != 0 {
				t.Errorf("runs %d, records %q, held notes %q: want none", len(e.runner.tasks), e.records(), e.heldNotes())
			}
			// The reconcile starts nothing either, and clones only to confirm a reported conflict.
			fake := newFakeCopy(e.mem)
			if tc.trial.Merged {
				fake.contains["ai/5-x"] = false
			} else {
				fake.conflicts["ai/5-x"] = []string{"a.go"}
			}
			e.svc.LabelJobs = true
			if err := e.svc.TrunkConflicts(context.Background(), fake.open); err != nil {
				t.Fatal(err)
			}
			if flips := deferredFlips(t, e.mem); len(flips) != 0 || len(e.records()) != 0 {
				t.Errorf("ai/deferred events %v, records %q: want none", flips, e.records())
			}
			if wantOpened := map[bool]int{true: 1, false: 0}[tc.state == forge.MergeConflict]; fake.opened != wantOpened {
				t.Errorf("working copies opened %d, want %d", fake.opened, wantOpened)
			}
		})
	}
}

// FR-9, EC-5, AC-9, NFR-2: a held run on a pull request into the trunk gets one comment per tip, which
// names the conflict, the condition and `/ai resolve-conflicts`, whichever job finds the hold.
func TestAHeldRunOnTheTrunkIsToldOncePerTip(t *testing.T) {
	tests := map[string]struct {
		labelJobs bool
		arrange   func(t *testing.T, e *resolveEnv)
		condition string
	}{
		"ai/failed, on Gitea":  {true, func(t *testing.T, e *resolveEnv) { addLabel(t, e.mem, 5, labelFailed) }, "`ai/failed`"},
		"ai/working, on Gitea": {true, func(t *testing.T, e *resolveEnv) { addLabel(t, e.mem, 5, labelWorking) }, "`ai/working`"},
		"clear, on GitHub":     {false, nil, "this platform starts no agents job for a label change the engine makes"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			e := newTrunkEnv(t)
			e.svc.LabelJobs = tc.labelJobs
			if tc.arrange != nil {
				tc.arrange(t, e)
			}
			fake := newFakeCopy(e.mem)
			fake.conflicts["ai/5-x"] = []string{"a.go"}
			for range 2 {
				if err := e.svc.TrunkConflicts(ctx, fake.open); err != nil {
					t.Fatal(err)
				}
			}
			notes := e.heldNotes()
			if len(notes) != 1 {
				t.Fatalf("%d held notes, want 1: %q", len(notes), e.mem.Comments[5])
			}
			for _, want := range []string{"pull request #900 conflicts with `main`", tc.condition, "`/ai resolve-conflicts`"} {
				if !strings.Contains(notes[0], want) {
					t.Errorf("the held note misses %q:\n%s", want, notes[0])
				}
			}
			if flips := deferredFlips(t, e.mem); len(flips) != 0 || len(e.records()) != 0 {
				t.Errorf("ai/deferred events %v, records %q: want none", flips, e.records())
			}
			if fake.opened != 1 {
				t.Errorf("working copies opened %d, want 1: the second reconcile finds the note first", fake.opened)
			}
			if n := e.mem.MergeStateReads[900]; n != 1 {
				t.Errorf("merge state read %d times, want 1: a hold already told is checked first", n)
			}
		})
	}
	t.Run("in the agents job", func(t *testing.T) {
		e := newTrunkEnv(t)
		addLabel(t, e.mem, 5, labelFailed)
		e.auto(t)
		e.auto(t)
		if n := len(e.heldNotes()); n != 1 || len(e.records()) != 0 || len(e.runner.tasks) != 0 {
			t.Errorf("held notes %d, records %d, runs %d: want 1, 0, 0", n, len(e.records()), len(e.runner.tasks))
		}
		if n := e.mem.MergeStateReads[900]; n != 1 {
			t.Errorf("merge state read %d times, want 1", n)
		}
	})
	// A hold that is over once told: the merge state is read again, and the run starts.
	t.Run("a hold over after it was told", func(t *testing.T) {
		e := newTrunkEnv(t, agent.Result{Text: resolution})
		addLabel(t, e.mem, 5, labelFailed)
		e.auto(t)
		if err := e.mem.RemoveIssueLabel(context.Background(), 5, labelFailed); err != nil {
			t.Fatal(err)
		}
		e.work.merges = conflictIn("a.go")
		e.auto(t)
		if len(e.heldNotes()) != 1 || len(e.records()) != 1 || len(e.runner.tasks) != 1 {
			t.Errorf("held notes %d, records %d, runs %d: want 1, 1, 1", len(e.heldNotes()), len(e.records()), len(e.runner.tasks))
		}
	})
	// NFR-2: another job posts the held comment between this job's check and its post; the later
	// comment is deleted, and the older one stays.
	t.Run("two jobs at once", func(t *testing.T) {
		e := newTrunkEnv(t)
		addLabel(t, e.mem, 5, labelFailed)
		tip, err := e.mem.BranchHead(context.Background(), "main")
		if err != nil {
			t.Fatal(err)
		}
		other := "the other job's note\n\n" + heldMarker(autoTrigger{pull: 900, base: "main", tip: strings.ToLower(tip)})
		e.svc.T = &racingComment{Memory: e.mem, number: 5, author: "ai-bot", body: other}
		fake := newFakeCopy(e.mem)
		fake.conflicts["ai/5-x"] = []string{"a.go"}
		if err := e.svc.TrunkConflicts(context.Background(), fake.open); err != nil {
			t.Fatal(err)
		}
		if notes := e.heldNotes(); len(notes) != 1 || notes[0] != other {
			t.Errorf("held notes %q, want the other job's only", notes)
		}
	})
	t.Run("held by job time: a log line only", func(t *testing.T) {
		e := newTrunkEnv(t)
		e.svc.Agents.Claude.Timeout = 30 * time.Minute
		e.svc.Deadline = time.Now().Add(time.Minute)
		e.auto(t)
		if len(e.heldNotes()) != 0 || len(e.records()) != 0 {
			t.Errorf("held notes %q, records %q: want none", e.heldNotes(), e.records())
		}
	})
}

// AC-5, AC-19, TD-1, NFR-1: the reconcile hands a confirmed conflict over on Gitea (ai/deferred added
// then removed, no comment), and clones nothing and changes no label when nothing conflicts.
func TestTheReconcileHandsATrunkConflictOver(t *testing.T) {
	tests := map[string]struct {
		arrange    func(t *testing.T, e *resolveEnv)
		wantFlip   bool
		wantOpened int
	}{
		"a conflict":           {nil, true, 1},
		"no conflict":          {func(_ *testing.T, e *resolveEnv) { e.mem.SetMergeState(900, forge.MergeClean) }, false, 0},
		"the tip is recorded":  {recordTrunkTip, false, 0},
		"under standard level": {func(_ *testing.T, e *resolveEnv) { e.svc.States.Project.Autonomy = "standard" }, false, 0},
		// AC-14, EC-4: a pull request linked to no ticket gets no run.
		"linked to no ticket": {func(_ *testing.T, e *resolveEnv) { e.mem.Pulls[0].Body, e.mem.Pulls[0].Head = "no link", "feature-x" }, false, 0},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			e := newTrunkEnv(t)
			e.svc.LabelJobs = true
			if tc.arrange != nil {
				tc.arrange(t, e)
			}
			fake := newFakeCopy(e.mem)
			fake.conflicts["ai/5-x"] = []string{"a.go"}
			before := len(e.mem.Comments[5])
			if err := e.svc.TrunkConflicts(context.Background(), fake.open); err != nil {
				t.Fatal(err)
			}
			flips := deferredFlips(t, e.mem)
			handed := len(flips) == 2 && flips[0] && !flips[1]
			if handed != tc.wantFlip || (!tc.wantFlip && len(flips) != 0) {
				t.Errorf("ai/deferred events %v, want a hand-off: %t", flips, tc.wantFlip)
			}
			if fake.opened != tc.wantOpened || fake.closed != fake.opened {
				t.Errorf("working copies opened %d, closed %d: want %d", fake.opened, fake.closed, tc.wantOpened)
			}
			if len(e.mem.Comments[5]) != before {
				t.Errorf("the reconcile wrote a comment: %q", e.mem.Comments[5][before:])
			}
		})
	}
}

// recordTrunkTip records an automatic run for the trunk's current tip.
func recordTrunkTip(t *testing.T, e *resolveEnv) {
	t.Helper()
	tip, err := e.mem.BranchHead(context.Background(), "main")
	if err != nil {
		t.Fatal(err)
	}
	e.mem.AddComment(5, "ai-bot", "earlier\n"+autoTrigger{pull: 900, base: "main", tip: strings.ToLower(tip)}.record())
}

// AC-5, TD-8: the agents job of a pull request merged into the trunk runs the pass for the pull requests
// into the trunk, reading an unknown merge state again up to 3 times.
func TestAutoResolveAfterAMergeIntoTheTrunk(t *testing.T) {
	tests := map[string]struct {
		knownAfter int // the reads after which the platform reports the conflict; 0: never
		want       int
	}{
		"computed at once":       {knownAfter: 1, want: 1},
		"computed on a retry":    {knownAfter: 3, want: 1},
		"never computed":         {knownAfter: 0, want: 0},
		"computed after retries": {knownAfter: 5, want: 0},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			e := newTrunkEnv(t, agent.Result{Text: resolution})
			e.work.merges = conflictIn("a.go")
			e.mem.SetMergeState(900, forge.MergeUnknown)
			if tc.knownAfter == 1 {
				e.mem.SetMergeState(900, forge.MergeConflict)
			}
			waits := 0
			e.svc.Wait = func(_ context.Context, d time.Duration) error {
				if d != mergeRetryEvery {
					t.Errorf("waited %s", d)
				}
				waits++
				if waits+1 == tc.knownAfter {
					e.mem.SetMergeState(900, forge.MergeConflict)
				}
				return nil
			}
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
			if len(e.runner.tasks) != tc.want || len(e.records()) != tc.want {
				t.Errorf("runs %d, records %d: want %d", len(e.runner.tasks), len(e.records()), tc.want)
			}
			if waits > 3 {
				t.Errorf("waited %d times, want at most 3", waits)
			}
		})
	}
	t.Run("no retry in another job", func(t *testing.T) {
		e := newTrunkEnv(t)
		e.mem.SetMergeState(900, forge.MergeUnknown)
		e.svc.Wait = func(context.Context, time.Duration) error { t.Error("waited"); return nil }
		e.auto(t)
		if n := e.mem.MergeStateReads[900]; n != 1 {
			t.Errorf("merge state read %d times, want 1", n)
		}
	})
}

// ShareCopy opens the working copy once for the passes that ask for it, and removes it once at the end;
// nothing is opened when no pass asks.
func TestShareCopy(t *testing.T) {
	ctx := context.Background()
	fake := newFakeCopy(forge.NewMemory(nil))
	shared, closeAll := ShareCopy(fake.open)
	for range 2 {
		c, closeOne, err := shared(ctx)
		if err != nil || c == nil {
			t.Fatalf("shared: %v", err)
		}
		closeOne()
	}
	if fake.opened != 1 || fake.closed != 0 {
		t.Errorf("opened %d, closed %d before the end: want 1, 0", fake.opened, fake.closed)
	}
	closeAll()
	if fake.closed != 1 {
		t.Errorf("closed %d, want 1", fake.closed)
	}
	_, closeNone := ShareCopy(fake.open)
	closeNone()
	if fake.opened != 1 {
		t.Errorf("opened %d, want 1", fake.opened)
	}
}
