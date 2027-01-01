package dispatch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

const heldMark = "ai-harness:held #"

// heldFrom is when the holds of these tests begin.
var heldFrom = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

// at runs the two last steps of a reconcile, minutes after heldFrom, and checks how many alerts #4 then has.
func (e *rerunEnv) at(minutes, alerts int) {
	e.t.Helper()
	if err := e.alertAt(minutes); err != nil {
		e.t.Fatalf("at %d minutes: %v\n%s", minutes, err, e.logs)
	}
	if got := countWith(e.mem, 4, heldMark); got != alerts {
		e.t.Fatalf("at %d minutes: %d alerts, want %d:\n%s\n%s", minutes, got, alerts, joinBodies(mustComments(e.t, e.mem, 4)), e.logs)
	}
}

func (e *rerunEnv) alertAt(minutes int) error {
	e.t.Helper()
	e.svc.Now = func() time.Time { return heldFrom.Add(time.Duration(minutes) * time.Minute) }
	return e.alert()
}

// alert runs the two last steps of a reconcile.
func (e *rerunEnv) alert() error {
	e.t.Helper()
	n, ok := e.svc.next()
	if !ok {
		e.t.Fatal("no workflow")
	}
	n.Facts = e.svc.ReconcileFacts(e.copy.open)
	return e.svc.AlertHeld(context.Background(), n.SettleAllNeedsYou(context.Background(), e.svc.T))
}

// requested has dev request changes at heldFrom on the head sha, whose CI passed.
func (e *rerunEnv) requested(sha string) {
	e.ci(shaA, forge.RunSuccess)
	e.mem.AddReview(e.pr.Number, "dev", forge.ReviewRequestChanges, "no")
	rv := &e.mem.Reviews[e.pr.Number][0]
	rv.SubmittedAt, rv.Commit = heldFrom, sha
}

func (e *rerunEnv) draft(on bool) { e.mem.Pulls[0].Draft = on }

// AC-1, AC-2, FR-1 to FR-3, NFR-2: one alert, after the hour, with the blocker, its time, its link and its action.
func TestAHeldTicketIsAlertedOnce(t *testing.T) {
	e := newRerunEnv(t)
	e.requested(shaA)
	e.at(59, 0)
	e.at(60, 0) // not more than one hour
	e.at(61, 1)
	e.at(76, 1)
	e.wantComment(heldMark, "`dev` requests changes, since 2026-12-20 12:00 UTC", "[the review](https://git/pulls/", "**To do:** comment `/ai fix`, or have `dev` approve",
		fmt.Sprintf("head=%s kind=changes -->", shaA), fmt.Sprintf("of #%d", e.pr.Number))
	for _, want := range []string{"alert posted", "issue=4", fmt.Sprintf("pull=%d", e.pr.Number), "head=" + shaA, "blocker=changes"} {
		if !strings.Contains(e.logs.String(), want) {
			t.Errorf("the log lacks %q:\n%s", want, e.logs)
		}
	}
}

// FR-1: a request for changes on an earlier commit has held the new head only since that head.
func TestANewHeadStartsTheHourOfARequestForChanges(t *testing.T) {
	e := newRerunEnv(t)
	e.requested(shaB)
	e.at(120, 0)
	e.at(179, 0)
	e.at(181, 1)
	e.wantComment(heldMark, "requests changes, since 2026-12-20 14:00 UTC")
}

// AC-5, FR-6: a CI that is queued, or has not started, for more than one hour.
func TestACIThatDoesNotEndIsAlerted(t *testing.T) {
	for name, tt := range map[string]struct {
		queued bool
		holds  string
	}{"queued": {true, "CI runs: workflow `ci.yaml`, since 2026-12-20 12:00 UTC ([the run](https://git/runs/900))"}, "not started": {false, "CI has not started on the pull request, since 2026-12-20 12:00 UTC"}} {
		t.Run(name, func(t *testing.T) {
			e := newRerunEnv(t)
			if tt.queued {
				e.mem.SetRun(forge.Run{ID: 900, Status: forge.RunQueued, Commit: shaA, Workflow: "ci.yaml", URL: "https://git/runs/900"})
			}
			e.at(0, 0)
			e.at(59, 0)
			e.at(61, 1)
			e.wantComment(heldMark, tt.holds, "**To do:** check the run", "that a runner is online")
		})
	}
}

// AC-3, AC-4, AC-6, AC-10, FR-4, FR-5, EC-1, EC-5: a ticket held for two hours that gets no alert.
func TestNoAlertIsPosted(t *testing.T) {
	label := func(l string) func(*rerunEnv) {
		return func(e *rerunEnv) {
			e.requested(shaA)
			if _, err := e.mem.EnsureLabel(context.Background(), forge.LabelSpec{Name: l}); err != nil {
				e.t.Fatal(err)
			}
			addLabel(e.t, e.mem, 4, l)
		}
	}
	tests := map[string]func(*rerunEnv){
		"AC-4: ready for a person to merge": func(e *rerunEnv) { e.ci(shaA, forge.RunSuccess) },
		"AC-6: standard":                    func(e *rerunEnv) { e.requested(shaA); e.svc.States.Project.Autonomy = project.AutonomyStandard },
		"AC-6: ai/paused":                   label(labelPaused),
		"AC-6: harness/ignore":              label(labelIgnore),
		"EC-1: ai/failed":                   label(labelFailed),
		"AC-10: HARNESS_PAUSED":             func(e *rerunEnv) { e.requested(shaA); e.svc.KillSwitch = KillSwitchOn },
		"EC-5: no value of HARNESS_PAUSED":  func(e *rerunEnv) { e.requested(shaA); e.svc.KillSwitch = KillSwitchUnknown },
		"AC-3: the rerun did not help": func(e *rerunEnv) {
			cancelRun(e.mem, 900, shaA, "ci.yaml", true, heldFrom)
			e.restEnv.comment(fmt.Sprintf(ciRerunRecordFmt, 4, shaA, "900:1:cancelled:asked"))
			e.restEnv.comment(fmt.Sprintf(ciRerunToldFmt, 4, shaA))
		},
	}
	for name, arrange := range tests {
		t.Run(name, func(t *testing.T) {
			e := newRerunEnv(t)
			arrange(e)
			e.at(0, 0)
			e.at(120, 0)
			e.at(135, 0)
		})
	}
}

// FR-4, TD-10: what the engine told for the head is not told again; what it told of another head, or what a person
// wrote, does not count.
func TestABlockerToldBeforeGetsNoAlert(t *testing.T) {
	rerun := func(entries string) string { return fmt.Sprintf(ciRerunRecordFmt, 4, shaA, entries) }
	tests := map[string]struct {
		kind   nextactions.HoldKind
		told   string
		author string
		alerts int
	}{
		"a refused merge":                      {kind: nextactions.HoldMergeRefused, told: fmt.Sprintf(mergeRefusedFmt, 4, shaA)},
		"a refused merge of another head":      {kind: nextactions.HoldMergeRefused, told: fmt.Sprintf(mergeRefusedFmt, 4, shaB), alerts: 1},
		"the right to read runs, any head":     {kind: nextactions.HoldRunsRefused, told: fmt.Sprintf(runsRefusedFmt, 4)},
		"a refused rerun":                      {kind: nextactions.HoldCICancelled, told: rerun("900:1:cancelled:refused")},
		"one rerun of two refused":             {kind: nextactions.HoldCICancelled, told: rerun("900:1:cancelled:asked,901:1:cancelled:refused")},
		"a run that never started":             {kind: nextactions.HoldCICancelled, told: rerun("900:1:cancelled:unstarted")},
		"a rerun that was only asked":          {kind: nextactions.HoldCICancelled, told: rerun("900:1:cancelled:asked"), alerts: 1},
		"a refused rerun of a lost CI":         {kind: nextactions.HoldCILost, told: rerun("900:1:lost:refused")},
		"a rerun of a lost CI did not help":    {kind: nextactions.HoldCILost, told: fmt.Sprintf(ciRerunToldFmt, 4, shaA)},
		"a rerun of a lost CI was only asked":  {kind: nextactions.HoldCILost, told: rerun("900:1:lost:asked"), alerts: 1},
		"a fix round held by a patch":          {kind: nextactions.HoldPatch, told: fmt.Sprintf(ciFixRecordFmt, 4, shaA, ciFixHandoff)},
		"a failed CI held by a patch":          {kind: nextactions.HoldCIFailed, told: fmt.Sprintf(ciFixRecordFmt, 4, shaA, ciFixHandoff)},
		"a fix round held by commits":          {kind: nextactions.HoldCIFailed, told: fmt.Sprintf(ciFixRecordFmt, 4, shaA, ciFixOwnCommits)},
		"a fix round that started":             {kind: nextactions.HoldCIFailed, told: fmt.Sprintf(ciFixRecordFmt, 4, shaA, ciFixRound), alerts: 1},
		"another blocker":                      {kind: nextactions.HoldDraft, told: fmt.Sprintf(mergeRefusedFmt, 4, shaA), alerts: 1},
		"a marker in the comment of a person":  {kind: nextactions.HoldMergeRefused, told: fmt.Sprintf(mergeRefusedFmt, 4, shaA), author: "dev", alerts: 1},
		"an alert in the comment of a person":  {kind: nextactions.HoldDraft, told: fmt.Sprintf(heldFmt, 4, shaA, nextactions.HoldDraft), author: "dev", alerts: 2},
		"the alert of another blocker":         {kind: nextactions.HoldDraft, told: fmt.Sprintf(heldFmt, 4, shaA, nextactions.HoldCIRunning), alerts: 2},
		"the alert of the blocker on one head": {kind: nextactions.HoldDraft, told: fmt.Sprintf(heldFmt, 4, shaB, nextactions.HoldDraft), alerts: 2},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newRerunEnv(t)
			if tt.author == "" {
				tt.author = "ai-bot"
			}
			e.mem.AddComment(4, tt.author, tt.told)
			e.svc.Now = func() time.Time { return heldFrom.Add(2 * time.Hour) }
			if err := e.svc.AlertHeld(context.Background(), map[int64]nextactions.Hold{4: {Kind: tt.kind, Pull: e.pr.Number, Head: shaA, Since: heldFrom}}); err != nil {
				t.Fatal(err)
			}
			if got := countWith(e.mem, 4, heldMark); got != tt.alerts {
				t.Errorf("%d comments hold an alert, want %d:\n%s", got, tt.alerts, joinBodies(mustComments(t, e.mem, 4)))
			}
		})
	}
}

// FR-2, FR-4, EC-6: the wait for the result of a rerun begins with the request, however old the cancellation is. A
// rerun that could not be asked is still held since the cancellation.
func TestARerunOfAnOldCancellationGetsNoAlert(t *testing.T) {
	arrange := func(t *testing.T) *rerunEnv {
		e := newRerunEnv(t)
		e.later(0)
		cancelRun(e.mem, 900, shaA, "ci.yaml", true, time.Now().Add(-2*time.Hour))
		return e
	}
	reconcile := func(e *rerunEnv, alerts int) {
		e.t.Helper()
		if _, err := e.svc.StartCIReruns(context.Background()); err != nil {
			e.t.Fatal(err)
		}
		if err := e.alert(); err != nil {
			e.t.Fatal(err)
		}
		if got := countWith(e.mem, 4, heldMark); got != alerts {
			e.t.Fatalf("%d alerts, want %d:\n%s", got, alerts, joinBodies(mustComments(e.t, e.mem, 4)))
		}
	}
	t.Run("asked", func(t *testing.T) {
		e := arrange(t)
		e.svc.Reruns = &staleRuns{} // the platform still shows the old result
		reconcile(e, 0)
		e.wantTold(1, 0)
		asked := mustComments(t, e.mem, 4)[len(e.mem.Comments[4])-1].CreatedAt
		e.turn(false, true, "CI was cancelled", "since "+asked.UTC().Format("2006-01-02 15:04 UTC"))
		e.later(29 * time.Minute)
		reconcile(e, 0)
		e.later(2 * time.Hour)
		reconcile(e, 0)
		e.wantTold(1, 1)
	})
	t.Run("not asked", func(t *testing.T) {
		e := arrange(t)
		e.mem.RerunErrs = map[int64]error{900: errors.New("HTTP 502")}
		reconcile(e, 1)
		e.wantTold(0, 0)
		e.wantComment(heldMark, "CI was cancelled", "why it was not rerun")
	})
}

// FR-9, TD-10: a CI that lost its Docker daemon holds the ticket for two hours after the comment on its rerun told
// so: no alert repeats it.
func TestALostCIToldByItsRerunGetsNoAlert(t *testing.T) {
	for name, tt := range map[string]struct {
		refusal error
		again   bool // the daemon is lost again after the rerun
		told    int
		comment string
	}{
		"lost again after the rerun": {again: true, told: 1, comment: "The CI rerun did not help"},
		"the rerun is refused":       {refusal: &forge.RerunRefusedError{Reason: "too old"}, comment: "the platform refused: `too old`"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newCILossEnv(t)
			lostAt := time.Now()
			failedRun(e.mem, 900, shaA, "ci.yaml", lostAt.Add(-time.Hour), dockerLog)
			if tt.refusal != nil {
				e.mem.RerunErrs = map[int64]error{900: tt.refusal}
			}
			e.reconcile()
			if tt.again {
				failedRun(e.mem, 900, shaA, "ci.yaml", lostAt, dockerLog)
			}
			e.later(2 * time.Hour)
			e.reconcile()
			if err := e.alert(); err != nil {
				t.Fatal(err)
			}
			e.wantAsked(900)
			e.wantTold(1, tt.told)
			e.wantComment(tt.comment)
			e.turn(true, false, "lost its runner or its Docker daemon") // the hold is there, and is not alerted on
			if got := countWith(e.mem, 4, heldMark); got != 0 {
				t.Errorf("%d alerts, want none:\n%s", got, joinBodies(mustComments(t, e.mem, 4)))
			}
		})
	}
}

// D-3: without a value of HARNESS_PAUSED, one line of the log says why there is no alert, only when one is due.
func TestAnUnknownKillSwitchIsLoggedForADueAlert(t *testing.T) {
	for name, tt := range map[string]struct {
		arrange func(*rerunEnv)
		lines   int
	}{
		"due":      {func(*rerunEnv) {}, 1},
		"standard": {func(e *rerunEnv) { e.svc.States.Project.Autonomy = project.AutonomyStandard }, 0},
		"told before": {func(e *rerunEnv) {
			e.restEnv.comment(fmt.Sprintf(heldFmt, 4, shaA, nextactions.HoldChanges))
		}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			e := newRerunEnv(t)
			e.requested(shaA)
			tt.arrange(e)
			e.svc.KillSwitch = KillSwitchUnknown
			if err := e.alertAt(61); err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(e.logs.String(), "HARNESS_PAUSED is not passed"); got != tt.lines {
				t.Errorf("%d lines, want %d:\n%s", got, tt.lines, e.logs)
			}
		})
	}
}

// AC-7, AC-8, EC-2, EC-3: a blocker that comes back starts its hour again and is told once; another one has its own
// hour and its own alert.
func TestEachBlockerHasItsHourAndItsAlert(t *testing.T) {
	e := newRerunEnv(t)
	e.ci(shaA, forge.RunSuccess)
	e.draft(true)
	e.at(0, 0)
	e.at(30, 0)
	e.draft(false)
	e.at(45, 0)
	e.draft(true)
	e.at(50, 0)
	e.at(70, 0) // held again for 20 minutes only
	e.at(111, 1)
	e.draft(false)
	e.at(120, 1)
	e.draft(true)
	e.at(130, 1)
	e.at(191, 1) // told before
	e.draft(false)
	e.mem.SetRun(forge.Run{ID: 900, Status: forge.RunInProgress, Commit: shaA, Workflow: "e2e.yaml", URL: "https://git/runs/900"})
	e.at(200, 1)
	e.at(259, 1)
	e.at(261, 2)
	e.wantComment("kind=ci-running", "CI runs: workflow `e2e.yaml`, since 2026-12-20 15:20 UTC")
}

// AC-9, EC-4: a blocker that cannot be read is not told; the next reconcile that reads it tells it.
func TestABlockerThatCannotBeReadIsToldLater(t *testing.T) {
	e := newRerunEnv(t)
	e.ci(shaA, forge.RunSuccess)
	e.draft(true)
	e.at(0, 0)
	e.f.commitRunsErr = errors.New("runs: 502")
	e.at(61, 0)
	e.f.commitRunsErr = nil
	e.at(76, 1)
	e.wantComment(heldMark, "is a draft, since 2026-12-20 12:00 UTC")
}

// AC-11, NFR-1: of two reconciles that overlap, one alert remains, and only the one that posted it says so.
func TestOverlappingReconcilesAlertOnce(t *testing.T) {
	e := newRerunEnv(t)
	e.requested(shaA)
	f := &overlapping{ciFixForge: e.f, before: func() {
		e.mem.AddComment(4, "ai-bot", fmt.Sprintf(heldFmt, 4, shaA, nextactions.HoldChanges))
	}}
	e.svc.T = f
	e.at(61, 1)
	if f.before != nil || strings.Contains(e.logs.String(), "alert posted") {
		t.Errorf("the second alert was not posted, or is logged:\n%s", e.logs)
	}
}

// AC-12, EC-6: a ticket held for three hours when the release arrives, with no line in its description.
func TestATicketHeldBeforeTheUpgradeGetsOneAlert(t *testing.T) {
	e := newRerunEnv(t)
	e.requested(shaA)
	for _, minutes := range []int{180, 195, 210, 300} {
		e.at(minutes, 1)
	}
}

// EC-1: the ticket is read again before the alert. A failure is returned, and keeps no other ticket from its own.
func TestTheTicketIsReadAgainBeforeAnAlert(t *testing.T) {
	e := newRerunEnv(t)
	e.requested(shaA)
	e.svc.Now = func() time.Time { return heldFrom.Add(2 * time.Hour) }
	hold := nextactions.Hold{Kind: nextactions.HoldDraft, Head: shaA, Since: heldFrom}
	if err := e.svc.AlertHeld(context.Background(), map[int64]nextactions.Hold{3: hold, 4: hold}); err == nil || !strings.Contains(err.Error(), "#3") {
		t.Errorf("err = %v, want the one of #3", err)
	}
	if got := countWith(e.mem, 4, heldMark); got != 1 {
		t.Errorf("%d alerts on #4, want 1", got)
	}
	addLabel(t, e.mem, 4, labelPaused)
	hold.Kind = nextactions.HoldChanges
	if err := e.svc.AlertHeld(context.Background(), map[int64]nextactions.Hold{4: hold}); err != nil {
		t.Fatal(err)
	}
	if got := countWith(e.mem, 4, heldMark); got != 1 {
		t.Errorf("%d alerts on #4 once it is paused, want 1", got)
	}
}

// TD-11: neutralise breaks the mark of an alert in agent and person text.
func TestNeutraliseBreaksTheMarkOfAnAlert(t *testing.T) {
	if got := neutralise(fmt.Sprintf(heldFmt, 4, shaA, nextactions.HoldDraft)); strings.Contains(got, heldMark) {
		t.Errorf("neutralise = %q", got)
	}
}
