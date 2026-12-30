package dispatch

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

func hasNeedsYou(t *testing.T, mem *forge.Memory, n int64) bool {
	t.Helper()
	is, err := mem.GetIssue(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	return is.HasLabel(nextactions.LabelNeedsYou)
}

func wantNeedsYou(t *testing.T, mem *forge.Memory, n int64, want bool, when string) {
	t.Helper()
	if got := hasNeedsYou(t, mem, n); got != want {
		is, _ := mem.GetIssue(context.Background(), n)
		t.Errorf("%s: needs/you on #%d = %t, want %t (labels %v)", when, n, got, want, is.Labels)
	}
}

func setNeedsYou(t *testing.T, mem *forge.Memory, n int64) {
	t.Helper()
	if _, err := mem.EnsureLabel(context.Background(), nextactions.NeedsYouSpec); err != nil {
		t.Fatal(err)
	}
	addLabel(t, mem, n, nextactions.LabelNeedsYou)
}

// settleReconcile is the last step of a reconcile on the repository of svc.
func settleReconcile(t *testing.T, svc *Service) {
	t.Helper()
	n, ok := svc.next()
	if !ok {
		t.Fatal("no workflow")
	}
	n.Facts = svc.TurnFacts(svc.LabelJobs)
	n.SettleAllNeedsYou(context.Background(), svc.T)
}

// AC-3: the reviewer that stops at the round cap leaves ai/needs-input and needs/you.
func TestNeedsYouAtTheReviewRoundCap(t *testing.T) {
	for name, stop := range map[string]stopped{"with fix parts": stoppedWithFixParts, "without": stoppedWithoutFixParts} {
		t.Run(name, func(t *testing.T) {
			mem, _, _, _ := stop(t)
			wantNeedsYou(t, mem, 5, true, "at the cap")
			if is, _ := mem.GetIssue(context.Background(), 5); !is.HasLabel(labelNeedsInput) {
				t.Errorf("labels = %v", is.Labels)
			}
		})
	}
}

// AC-4, AC-5, AC-6: at the end of a refinement round, the label tells whether the engine moved the
// ticket on.
func TestNeedsYouAfterARefinementRound(t *testing.T) {
	required := strings.Replace(cleanRefinement, "DESIGN: not needed", "DESIGN: required", 1)
	tests := map[string]struct {
		level      project.Autonomy
		reply      string
		wantStatus string
		want       bool
	}{
		"AC-4: standard":                        {project.AutonomyStandard, cleanRefinement, "status/refinement", true},
		"AC-5, EC-1: auto, a clean round":       {project.AutonomyAuto, cleanRefinement, "status/in-progress", false},
		"AC-6, EC-2: auto, held on the verdict": {project.AutonomyAuto, required, "status/refinement", true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			mem, svc := autoSetup(t, &scriptRunner{replies: []agent.Result{{Text: tt.reply + ticket("v1")}}}, "feature@10", "status/refinement", originalRequest, tt.level)
			if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if got := statusOf(t, mem); got != tt.wantStatus {
				t.Fatalf("status = %s, want %s", got, tt.wantStatus)
			}
			wantNeedsYou(t, mem, 5, tt.want, "after the run")
			if !tt.want { // the engine never set the label only to take it off
				for _, e := range mem.Events[5] {
					if e.Label == nextactions.LabelNeedsYou {
						t.Errorf("the label was written: %+v", e)
					}
				}
			}
		})
	}
}

// labelRunner records whether the ticket has needs/you while the agent runs.
type labelRunner struct {
	agent.Runner
	seen func() bool
	had  []bool
}

func (r *labelRunner) Run(ctx context.Context, req agent.Request) (agent.Result, error) {
	r.had = append(r.had, r.seen())
	return r.Runner.Run(ctx, req)
}

// restingInArchitecture is #5 whose architect ran for this stay.
func restingInArchitecture(t *testing.T, runner agent.Runner) (*forge.Memory, *Service) {
	t.Helper()
	mem, svc := designSetup(t, runner, "status/architecture")
	events, err := mem.LabelEvents(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	mem.AddComment(5, "ai-bot", "done\n\n"+runTag("architect", entryID(events, "status/architecture"), 1))
	return mem, svc
}

// AC-20, EC-10, AC-13: `/ai ask` takes the label off while the assistant works, and the answer, or a
// failure to answer, puts it back.
func TestNeedsYouAroundAnAsk(t *testing.T) {
	for name, res := range map[string]error{"answered": nil, "failed": errors.New("boom")} {
		t.Run(name, func(t *testing.T) {
			runner := &labelRunner{Runner: &fakeRunner{res: agent.Result{Text: "Two things."}, err: res}}
			mem, svc := restingInArchitecture(t, runner)
			runner.seen = func() bool { return hasNeedsYou(t, mem, 5) }
			setNeedsYou(t, mem, 5)
			command(t, mem, svc, "/ai ask what is left?")
			if len(runner.had) != 1 || runner.had[0] {
				t.Errorf("needs/you during the run = %v, want one run without it", runner.had)
			}
			wantNeedsYou(t, mem, 5, true, "after the answer")
		})
	}
}

// AC-13: each ai/* label settles needs/you in the call that sets it; clearing it writes nothing yet.
func TestAnAgentLabelSettlesNeedsYou(t *testing.T) {
	ctx := context.Background()
	mem, svc := restingInArchitecture(t, nil)
	for _, step := range []struct {
		label string
		want  bool
	}{{labelFailed, true}, {labelWorking, false}, {labelNeedsInput, true}, {labelDeferred, false}, {"", false}, {labelPaused, true}} {
		svc.setAgentLabel(ctx, 5, step.label)
		wantNeedsYou(t, mem, 5, step.want, "after "+step.label)
	}
	// An issue that is no ticket gets none.
	svc.setAgentLabel(ctx, 7, labelFailed)
	wantNeedsYou(t, mem, 7, false, "an issue with no workflow")
}

// AC-31, EC-16: the agent the engine declined to start is not due, so the ticket waits for a person.
func TestNeedsYouAfterANotice(t *testing.T) {
	ctx := context.Background()
	t.Run("an unrefined ticket in Architecture", func(t *testing.T) {
		mem, svc := designSetup(t, &scriptRunner{}, "status/architecture")
		if err := mem.EditIssueBody(ctx, 5, originalRequest); err != nil {
			t.Fatal(err)
		}
		if ran, err := svc.RunState(ctx, 5); err != nil || ran {
			t.Fatalf("RunState = %t, %v", ran, err)
		}
		svc.SettleTickets(ctx, 5)
		wantNeedsYou(t, mem, 5, true, "after the notice")
		// Refined since: the engine can start the architect again.
		if err := mem.EditIssueBody(ctx, 5, refinedBody(refinement{Ticket: ticket("v1")}, originalRequest)); err != nil {
			t.Fatal(err)
		}
		svc.LabelJobs = true
		settleReconcile(t, svc)
		wantNeedsYou(t, mem, 5, false, "once refined")
	})
	t.Run("review with no pull request", func(t *testing.T) {
		mem, svc, _ := reviewSetup(t, &scriptRunner{})
		svc.LabelJobs = true
		addLabel(t, mem, 4, "status/in-review")
		if ran, err := svc.RunState(ctx, 4); err != nil || ran {
			t.Fatalf("RunState = %t, %v", ran, err)
		}
		if !strings.Contains(lastComment(mem, 4), "nothing to review yet") {
			t.Fatalf("no notice: %q", mem.Comments[4])
		}
		svc.SettleTickets(ctx, 4)
		wantNeedsYou(t, mem, 4, true, "after the notice")
		// A pull request alone does not make the reviewer due: `/ai retry` does.
		if _, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/4-x", Base: "main", Body: "Closes #4"}); err != nil {
			t.Fatal(err)
		}
		settleReconcile(t, svc)
		wantNeedsYou(t, mem, 4, true, "with a pull request and no retry")
		mem.AddComment(4, "ai-bot", retryMarker)
		settleReconcile(t, svc)
		wantNeedsYou(t, mem, 4, false, "after the retry")
	})
}

// AC-29, AC-32, EC-15: an agent the reconcile made due keeps the label off only where the platform starts
// a job for the engine's label changes.
func TestNeedsYouAfterTheReconcileMadeAnAgentDue(t *testing.T) {
	ctx := context.Background()
	for name, labelJobs := range map[string]bool{"AC-32: label changes start jobs": true, "AC-29: they do not": false} {
		t.Run("CI fix round/"+name, func(t *testing.T) {
			mem, _, svc := ciFixSetup(t, project.AutonomyAuto)
			svc.LabelJobs, svc.NoAgentsJob = labelJobs, true
			cfg, err := agent.Load(fsys(map[string]string{
				"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
			}))
			if err != nil {
				t.Fatal(err)
			}
			svc.Agents = cfg
			addCIFixTicket(t, mem, 4, headByImplementer, true)
			if started, err := svc.StartCIFixes(ctx, nil); err != nil || started != 1 {
				t.Fatalf("StartCIFixes = %d, %v", started, err)
			}
			for range 2 {
				settleReconcile(t, svc)
				wantNeedsYou(t, mem, 4, !labelJobs, "after the reconcile")
			}
			svc.setAgentLabel(ctx, 4, labelWorking)
			wantNeedsYou(t, mem, 4, false, "once a run started")
		})
		t.Run("deferred run/"+name, func(t *testing.T) {
			e := newDeferEnv(t)
			e.base.LabelJobs = labelJobs
			e.deferUntil(4, at(16, 50))
			settleReconcile(t, e.base)
			wantNeedsYou(t, e.mem, 4, false, "while deferred")
			e.clock.now = at(16, 51)
			if woke, err := e.wake(e.clock.now); err != nil || woke != 1 {
				t.Fatalf("wake = %d, %v", woke, err)
			}
			for range 2 {
				settleReconcile(t, e.base)
				wantNeedsYou(t, e.mem, 4, !labelJobs, "after the reconcile")
			}
		})
		t.Run("deferred reviewer with an open pull request/"+name, func(t *testing.T) {
			now := at(16, 0)
			mem, svc, _ := reviewSetup(t, stopsAt(at(16, 50), agent.Result{}))
			svc.Now, svc.LabelJobs = func() time.Time { return now }, labelJobs
			addLabel(t, mem, 4, "status/in-review")
			if _, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/4-x", Base: "main", Body: "Closes #4"}); err != nil {
				t.Fatal(err)
			}
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran || !mustIssue(t, mem, 4).HasLabel(labelDeferred) {
				t.Fatalf("RunState = %t, %v, labels %v", ran, err, mustIssue(t, mem, 4).Labels)
			}
			now = at(16, 51)
			if woke, err := WakeDeferred(ctx, mem, svc.Bot, now, svc.Log); err != nil || woke != 1 {
				t.Fatalf("wake = %d, %v", woke, err)
			}
			for range 2 {
				settleReconcile(t, svc)
				wantNeedsYou(t, mem, 4, !labelJobs, "after the reconcile")
			}
			svc.setAgentLabel(ctx, 4, labelWorking)
			wantNeedsYou(t, mem, 4, false, "once a run started")
		})
	}
}

// refusedClose is a platform that refuses each close, such as for a blocker added since the engine looked.
type refusedClose struct{ *forge.Memory }

func (refusedClose) CloseIssue(context.Context, int64) error { return forge.ErrBlocked }

// FR-13, TD-5: a ticket the engine moved to Done, whose close the platform refuses, loses the label in the
// same step, so also in sync-pull, which settles no ticket at its end.
func TestNeedsYouWhenTheCloseIsRefused(t *testing.T) {
	ctx := context.Background()
	for name, tt := range map[string]struct {
		number int64
		act    func(*forge.Memory, PartsDone) error
	}{
		"a merged part": {6, func(mem *forge.Memory, pd PartsDone) error {
			mem.Pulls = append(mem.Pulls, forge.PullRequest{Number: 901, Head: "ai/6-x", Base: "ai/5-parent", Merged: true})
			return pd.AfterMerge(ctx, 901)
		}},
		"a split ticket": {5, func(mem *forge.Memory, pd PartsDone) error {
			mem.SetOpen(6, false)
			return pd.AfterClose(ctx, 6)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			mem, pd := splitFixture(t)
			addPart(t, mem, 6, 5, true)
			pd.T = refusedClose{mem}
			pd.Next = &NextActions{Catalog: pd.Catalog, Bot: mem.Bot, Log: pd.Log}
			setNeedsYou(t, mem, tt.number)
			if err := tt.act(mem, pd); err != nil {
				t.Fatal(err)
			}
			if open, label := state(t, mem, tt.number); !open || label != "status/done" {
				t.Fatalf("ticket open %t in %s, want open in Done", open, label)
			}
			wantNeedsYou(t, mem, tt.number, false, "after the refused close")
		})
	}
}

// FR-15, TD-6: the block follows the label while the answer is unknown, and the last step of the reconcile
// writes it again when it changes the label.
func TestTheReconcileRefreshesTheBlockWithTheLabel(t *testing.T) {
	const wait = "- Wait: there is nothing for you to do for now."
	mem, svc := restingInArchitecture(t, nil)
	n, _ := svc.next()
	n.Facts = nil // as without the agents' config: the label stays as it is
	n.Sync(context.Background(), mem, 5)
	if blk := descriptionBlock(t, mem, 5); !strings.Contains(blk, wait) {
		t.Fatalf("block without the label:\n%s", blk)
	}
	settleReconcile(t, svc)
	wantNeedsYou(t, mem, 5, true, "after the reconcile")
	if blk := descriptionBlock(t, mem, 5); strings.Contains(blk, wait) {
		t.Errorf("block with the label:\n%s", blk)
	}
}

// EC-15, TD-4: an agent the job had too little time left to start is due. The end of the job sets the
// label only where no other job starts it.
func TestNeedsYouWhenTheJobHadNoTimeForTheAgent(t *testing.T) {
	ctx := context.Background()
	for name, labelJobs := range map[string]bool{"label changes start jobs": true, "they do not": false} {
		t.Run(name, func(t *testing.T) {
			now := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
			mem, svc := autoSetup(t, &scriptRunner{replies: []agent.Result{{Text: cleanRefinement + ticket("v1")}}}, "feature@10", "status/refinement", originalRequest, project.AutonomyAuto)
			svc.Now = func() time.Time { return now }
			svc.Deadline, svc.LabelJobs = now.Add(10*time.Minute), labelJobs
			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if err := svc.RunOpened(ctx); err != nil {
				t.Fatal(err)
			}
			wantNeedsYou(t, mem, 5, false, "during the job")
			svc.SettleTickets(ctx, 0) // the job changed the state of #5
			wantNeedsYou(t, mem, 5, !labelJobs, "at the end of the job")
		})
	}
}

// AC-18, AC-19, AC-23, AC-24, EC-9, EC-12: the reconcile puts each label right, also on closed tickets,
// without a comment, and writes nothing the second time.
func TestTheReconcilePutsNeedsYouRight(t *testing.T) {
	ctx := context.Background()
	mem, svc := restingInArchitecture(t, nil)
	if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: labelIgnore}); err != nil {
		t.Fatal(err)
	}
	ref := ""
	if is, _ := mem.GetIssue(ctx, 5); len(is.Labels) > 0 {
		for _, l := range is.Labels {
			if strings.HasPrefix(l, "workflow/") {
				ref = l
			}
		}
	}
	mem.AddIssue(11, true, ref, "status/todo")
	mem.AddIssue(12, true, ref, "status/done")
	mem.AddIssue(13, true, ref, "status/architecture", labelIgnore)
	mem.AddIssue(14, true, ref, "status/todo", labelIgnore)
	for _, n := range []int64{11, 12, 14} {
		setNeedsYou(t, mem, n)
	}
	mem.SetOpen(12, false)
	comments := len(mem.Comments[5]) + len(mem.Comments[11]) + len(mem.Comments[12])
	settleReconcile(t, svc)
	for n, want := range map[int64]bool{5: true, 11: false, 12: false, 13: false, 14: true} {
		wantNeedsYou(t, mem, n, want, "after the reconcile")
	}
	if got := len(mem.Comments[5]) + len(mem.Comments[11]) + len(mem.Comments[12]); got != comments {
		t.Errorf("%d comments posted", got-comments)
	}
	before := snapshot(t, mem)
	settleReconcile(t, svc)
	if after := snapshot(t, mem); after != before {
		t.Errorf("the second reconcile wrote something\nbefore: %s\nafter:  %s", before, after)
	}
}

// FR-9, FR-13, TD-5: needs/you follows ai/queued. It goes when the queue pass adds the label over a resting
// ticket, and comes back in the step that drops ai/queued with nothing due.
func TestNeedsYouFollowsTheQueue(t *testing.T) {
	ctx := context.Background()
	drops := map[string]func(e *queueEnv){
		"a sync":                   func(e *queueEnv) { e.svc.QueueTicket(ctx, 4) },
		"a reconcile":              func(e *queueEnv) { e.svc.NoAgentsJob = true; e.reconcile() },
		"the end of an agents job": func(e *queueEnv) { e.svc.SettleQueue(ctx, 4) },
	}
	for name, drop := range drops {
		for resting, back := range map[string][]string{"": nil, labelNeedsInput: {labelNeedsInput}} {
			t.Run(name+"/over "+resting, func(t *testing.T) {
				e := newQueueEnv(t)
				e.report(4, "")
				e.label(4, resting)
				wantNeedsYou(t, e.mem, 4, true, "at rest")

				e.mem.AddComment(4, "dev", "/ai fix use tabs")
				e.svc.QueueTicket(ctx, 4)
				e.want(4, "after the fix", labelQueued)
				wantNeedsYou(t, e.mem, 4, false, "queued")

				// The command is withdrawn before a job takes it.
				if err := e.mem.DeleteComment(ctx, lastID(e.mem, 4, "dev")); err != nil {
					t.Fatal(err)
				}
				drop(e)
				e.want(4, "nothing due", back...)
				wantNeedsYou(t, e.mem, 4, true, "no longer queued")
			})
		}
	}
}

// FR-3, TD-5: the reconcile that fails a run that never started sets needs/you with ai/failed, whether or
// not label changes start jobs.
func TestNeedsYouWhenARunNeverStarts(t *testing.T) {
	for name, labelJobs := range map[string]bool{"label changes start jobs": true, "they do not": false} {
		t.Run(name, func(t *testing.T) {
			e := newQueueEnv(t)
			e.svc.LabelJobs = labelJobs
			setNeedsYou(t, e.mem, 4)
			e.svc.QueueTicket(context.Background(), 4)
			e.want(4, "after the sync", labelQueued)
			wantNeedsYou(t, e.mem, 4, false, "queued")

			e.svc.NoAgentsJob = true
			if failed := e.reconcile(); failed != 1 {
				t.Fatalf("the reconcile failed %d ticket(s), want 1\n%s", failed, e.logs)
			}
			e.want(4, "after the reconcile", labelFailed)
			wantNeedsYou(t, e.mem, 4, true, "never started")
		})
	}
}

// A-9, TD-3: the kill switch does not change what the label says.
func TestNeedsYouIgnoresTheKillSwitch(t *testing.T) {
	mem, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
	svc.LabelJobs, svc.Paused = true, true
	setNeedsYou(t, mem, 4)
	settleReconcile(t, svc)
	wantNeedsYou(t, mem, 4, false, "paused, with the implementer due")
}
