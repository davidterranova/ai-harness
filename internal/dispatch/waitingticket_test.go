package dispatch

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// waitingTicket is #5 in Todo, no part, blocked by the open #20, after a `/ai start` refused for it
// (cmd). The service is that of a later job: it has queued nothing and left no ticket to recheck, and
// logs to the returned builder.
func waitingTicket(t *testing.T, cmd string) (mem *forge.Memory, svc *Service, runner *scriptRunner, logs *strings.Builder) {
	t.Helper()
	mem, svc, runner = moveSetup(t, "feature@6", "todo")
	mem.AddIssue(20, true)
	markBlockedBy(t, mem, 5, 20)
	command(t, mem, svc, cmd)
	svc.opened, svc.waited = nil, nil
	logs = &strings.Builder{}
	svc.Log = slog.New(slog.NewTextHandler(logs, nil))
	runner.replies = []agent.Result{{Text: "COMMIT: feat: x (#5)\n\nDid it."}}
	return mem, svc, runner, logs
}

func TestStartOnABlockedTicketWaits(t *testing.T) {
	ctx := context.Background()
	mem, svc, _ := moveSetup(t, "feature@6", "todo")
	var logs strings.Builder
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	mem.AddIssue(20, true)
	markBlockedBy(t, mem, 5, 20)

	reply := command(t, mem, svc, "/ai start --effort max")

	if got := statusOf(t, mem); got != "status/todo" { // AC-1
		t.Errorf("ticket is in %s", got)
	}
	for _, w := range []string{"⏳ This ticket waits for #20, the open issues that block it, so it stays in **Todo**", "starts on its own once they are all closed with a merge",
		"remove the dependency on the platform, then comment `/ai start` again", "will not apply when it starts on its own", waitingMarker(5)} {
		if !strings.Contains(reply, w) {
			t.Errorf("reply misses %q:\n%s", w, reply)
		}
	}
	comments, _ := mem.ListComments(ctx, 5)
	if got := waitingRecords(comments, mem.Bot); got[5] == 0 { // FR-5
		t.Errorf("no waiting record of #5: %v", got)
	}
	if want := `msg="start refused: open issues block the ticket" issue=5 blockers=[20]`; !strings.Contains(logs.String(), want) { // NFR-3
		t.Errorf("log lacks %q:\n%s", want, logs.String())
	}
	if len(svc.waited) != 1 || svc.waited[0] != 5 {
		t.Errorf("tickets to recheck = %v, want [5]", svc.waited)
	}
}

func TestStartOnATicketThatIsNoPartMoves(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, mem *forge.Memory, svc *Service)
		log   string
	}{
		{name: "its dependency was removed (AC-21)", setup: func(t *testing.T, mem *forge.Memory, svc *Service) {
			command(t, mem, svc, "/ai start")
			mem.RemoveBlockedBy(5, 20)
		}},
		{name: "its only blocker was deleted (AC-23)", setup: func(_ *testing.T, mem *forge.Memory, _ *Service) { mem.DeleteIssue(20) }},
		{name: "its blocker is closed", setup: func(_ *testing.T, mem *forge.Memory, _ *Service) { mem.SetOpen(20, false) }},
		{name: "its blockers cannot be read (AC-17)", setup: func(_ *testing.T, mem *forge.Memory, svc *Service) { svc.T = blockersFail{Memory: mem, of: 5} },
			log: `level=WARN msg="start not held: the blockers cannot be read" issue=5`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc, _ := moveSetup(t, "feature@6", "todo")
			var logs strings.Builder
			svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
			mem.AddIssue(20, true)
			markBlockedBy(t, mem, 5, 20)
			tt.setup(t, mem, svc)

			reply := command(t, mem, svc, "/ai start")

			if got := statusOf(t, mem); got != "status/in-progress" {
				t.Errorf("ticket is in %s:\n%s", got, reply)
			}
			if tt.log != "" && (!strings.Contains(logs.String(), tt.log) || !strings.Contains(logs.String(), "error=")) {
				t.Errorf("log lacks %q with an error:\n%s", tt.log, logs.String())
			}
		})
	}
}

func TestAWaitingTicketStartsWhenItsLastBlockerMerges(t *testing.T) {
	tests := []struct {
		name string
		// run closes #20 and returns the issues or pull requests the agents jobs run on, each with
		// a service of its own when fresh is set.
		run   func(t *testing.T, mem *forge.Memory) []int64
		fresh bool
	}{
		{name: "the issue's close (AC-2)", run: func(t *testing.T, mem *forge.Memory) []int64 {
			closeMergedPull(t, mem, 20, "main")
			mem.SetOpen(20, false)
			return []int64{20}
		}},
		{name: "the jobs of the closed issue and of the merged pull request (AC-3)", run: func(t *testing.T, mem *forge.Memory) []int64 {
			pr := closeMergedPull(t, mem, 20, "main")
			mem.SetOpen(20, false)
			return []int64{20, pr}
		}},
		{name: "the same, in two jobs (AC-3)", fresh: true, run: func(t *testing.T, mem *forge.Memory) []int64 {
			pr := closeMergedPull(t, mem, 20, "main")
			mem.SetOpen(20, false)
			return []int64{pr, 20}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc, runner, logs := waitingTicket(t, "/ai start")
			command(t, mem, svc, "/ai start") // refused twice (EC-5)
			svc.opened, svc.waited = nil, nil

			for i, n := range tt.run(t, mem) {
				job := svc
				if tt.fresh && i > 0 {
					job = &Service{}
					*job = *svc
					job.opened, job.waited = nil, nil
				}
				agentsJob(t, job, n)
			}

			if got := statusOf(t, mem); got != "status/in-review" && got != "status/in-progress" {
				t.Errorf("ticket is in %s, want moved out of Todo", got)
			}
			if len(runner.tasks) != 1 {
				t.Errorf("%d agent runs, want the implementer once", len(runner.tasks))
			}
			if got := countMarked(t, mem, 5, "<!-- ai-harness:auto-started #5 record="); got != 1 {
				t.Fatalf("%d start comments, want 1:\n%s", got, joinBodies(mustComments(t, mem, 5)))
			}
			if !someComment(mem, 5, "#20 closed with a merge, and it was the last issue blocking this ticket, so it started on its own") {
				t.Errorf("no comment names #20:\n%s", joinBodies(mustComments(t, mem, 5)))
			}
			if want := `msg="waiting ticket started on its own" issue=5 part=5 blockers=[20] unblocked_by=20`; !strings.Contains(logs.String(), want) {
				t.Errorf("log lacks %q:\n%s", want, logs.String())
			}
		})
	}
}

func TestAWaitingTicketStartsWithoutTheFlagsOfTheRefusedCommand(t *testing.T) {
	mem, svc, runner, _ := waitingTicket(t, "/ai start --effort max")
	closeMergedPull(t, mem, 20, "main")
	mem.SetOpen(20, false)

	agentsJob(t, svc, 20)

	if len(runner.tasks) != 1 { // AC-28
		t.Fatalf("%d agent runs, want 1", len(runner.tasks))
	}
	if someComment(mem, 5, "<!-- ai-harness:override") {
		t.Error("the refused command recorded its flags")
	}
	if got := runner.agents[0].Effort; got == "max" {
		t.Errorf("the run took the refused command's effort: %q", got)
	}
}

func TestAWaitingTicketThatDoesNotStartStaysInPlace(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(t *testing.T, mem *forge.Memory, svc *Service)
		merged  bool
		want    string
		comment string // on #5
	}{
		{name: "the blocker closed without a merge (AC-8)", want: "status/todo",
			comment: "this ticket waited for #20, which closed without a merged pull request, so it did not start on its own. Comment `/ai start` to start it."},
		{name: "moved back to Refinement (AC-18)", merged: true, want: "status/refinement",
			setup: func(t *testing.T, _ *forge.Memory, svc *Service) {
				if err := svc.setStatus(context.Background(), 5, "status/refinement"); err != nil {
					t.Fatal(err)
				}
			}},
		{name: "the harness is paused (AC-20)", merged: true, want: "status/todo",
			setup: func(_ *testing.T, _ *forge.Memory, svc *Service) { svc.Paused = true }},
		{name: "the job deadline has passed (EC-4)", merged: true, want: "status/todo",
			setup: func(_ *testing.T, _ *forge.Memory, svc *Service) { svc.Deadline = time.Now().Add(-time.Minute) }},
		{name: "ignored (EC-2)", merged: true, want: "status/todo",
			setup: func(t *testing.T, mem *forge.Memory, _ *Service) { addLabel(t, mem, 5, labelIgnore) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc, runner, _ := waitingTicket(t, "/ai start")
			if tt.setup != nil {
				tt.setup(t, mem, svc)
			}
			if tt.merged {
				closeMergedPull(t, mem, 20, "main")
			}
			mem.SetOpen(20, false)

			agentsJob(t, svc, 20)
			agentsJob(t, svc, 20) // seen twice: one comment at most

			if got := statusOf(t, mem); got != tt.want {
				t.Errorf("ticket is in %s, want %s", got, tt.want)
			}
			if len(runner.tasks) != 0 {
				t.Errorf("%d agent runs", len(runner.tasks))
			}
			got := countMarked(t, mem, 5, "<!-- ai-harness:unmerged-blocker #5 record=")
			if want := map[bool]int{true: 1}[tt.comment != ""]; got != want {
				t.Errorf("%d unmerged-blocker comments, want %d", got, want)
			}
			if tt.comment != "" && !someComment(mem, 5, tt.comment) {
				t.Errorf("no comment says %q:\n%s", tt.comment, joinBodies(mustComments(t, mem, 5)))
			}
		})
	}
}

func TestAPausedWaitingTicketMovesWithoutItsAgent(t *testing.T) {
	mem, svc, runner, _ := waitingTicket(t, "/ai start")
	addLabel(t, mem, 5, "ai/paused")
	closeMergedPull(t, mem, 20, "main")
	mem.SetOpen(20, false)

	agentsJob(t, svc, 20)

	if got := statusOf(t, mem); got != "status/in-progress" { // AC-19
		t.Errorf("ticket is in %s", got)
	}
	if len(runner.tasks) != 0 {
		t.Errorf("%d agent runs on a paused ticket", len(runner.tasks))
	}
}

func TestAWaitingTicketStartsWhenABlockerSplitOrAPartCloses(t *testing.T) {
	tests := []struct {
		name  string
		close func(t *testing.T, mem *forge.Memory) int64 // closes the blocker #20, returns what the job runs on
	}{
		{name: "the blocker was split and closed after its parts (AC-22)", close: func(t *testing.T, mem *forge.Memory) int64 {
			mem.AddIssue(21, false)
			mem.LinkPart(21, 20)
			mem.SetOpen(20, false)
			return 20
		}},
		{name: "the blocker is a part merged into its parent branch (AC-27)", close: func(t *testing.T, mem *forge.Memory) int64 {
			mem.AddIssue(30, true, "workflow/feature@6", "status/split")
			mem.LinkPart(20, 30)
			return closeMergedPull(t, mem, 20, "ai/30-parent")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc, runner, _ := waitingTicket(t, "/ai start")

			agentsJob(t, svc, tt.close(t, mem))

			if got := statusOf(t, mem); got == "status/todo" {
				t.Errorf("ticket stayed in Todo:\n%s", joinBodies(mustComments(t, mem, 5)))
			}
			if len(runner.tasks) != 1 {
				t.Errorf("%d agent runs, want 1", len(runner.tasks))
			}
		})
	}
}

// closeOnRead is a forge whose blocker #20 closes with a merge once the blockers of #5 have been
// read and before the reply that records the ticket as waiting is posted: the close of AC-31.
type closeOnRead struct {
	*forge.Memory
	t    *testing.T
	done bool
}

func (f *closeOnRead) Comment(ctx context.Context, n int64, body string) (forge.Comment, error) {
	if n == 5 && !f.done && strings.Contains(body, waitingMarker(5)) {
		f.done = true
		closeMergedPull(f.t, f.Memory, 20, "main")
		f.SetOpen(20, false)
	}
	return f.Memory.Comment(ctx, n, body)
}

func TestARefusedStartRechecksItsBlockers(t *testing.T) {
	mem, svc, runner := moveSetup(t, "feature@6", "todo")
	mem.AddIssue(20, true)
	markBlockedBy(t, mem, 5, 20)
	svc.T = &closeOnRead{Memory: mem, t: t}
	runner.replies = []agent.Result{{Text: "COMMIT: feat: x (#5)\n\nDid it."}}

	reply := command(t, mem, svc, "/ai start")
	if !strings.Contains(reply, "waits for #20") {
		t.Fatalf("the start was not refused:\n%s", reply)
	}
	if err := svc.RunOpened(context.Background()); err != nil {
		t.Fatal(err)
	}
	agentsJob(t, svc, 20) // the job of the close, later

	if got := statusOf(t, mem); got == "status/todo" { // AC-31
		t.Errorf("ticket stayed in Todo")
	}
	if len(runner.tasks) != 1 {
		t.Errorf("%d agent runs, want 1", len(runner.tasks))
	}
	if got := countMarked(t, mem, 5, "<!-- ai-harness:auto-started #5 record="); got != 1 {
		t.Errorf("%d start comments, want 1:\n%s", got, joinBodies(mustComments(t, mem, 5)))
	}
	if !someComment(mem, 5, "#20, the issues blocking this ticket, are closed with a merge, so it started on its own") {
		t.Errorf("no comment names #20:\n%s", joinBodies(mustComments(t, mem, 5)))
	}
}

func TestABlockedTicketMovedByHandRunsItsAgent(t *testing.T) {
	mem, svc, runner := moveSetup(t, "feature@6", "todo")
	mem.AddIssue(20, true)
	markBlockedBy(t, mem, 5, 20)
	runner.replies = []agent.Result{{Text: "COMMIT: feat: x (#5)\n\nDid it."}}
	if err := svc.setStatus(context.Background(), 5, "status/in-progress"); err != nil { // the card moved by hand
		t.Fatal(err)
	}

	if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran || len(runner.tasks) != 1 { // AC-24
		t.Fatalf("RunState = %t, %v; agent runs %d", ran, err, len(runner.tasks))
	}
}

func TestTheBlocksOfTwoTicketsBlockingEachOtherNameEachOther(t *testing.T) {
	ctx := context.Background()
	mem, svc, _ := moveSetup(t, "feature@6", "todo")
	mem.AddIssue(6, true, "workflow/feature@6", "status/todo")
	markBlockedBy(t, mem, 5, 6)
	markBlockedBy(t, mem, 6, 5)
	n := NextActions{Catalog: svc.States.Catalog, Log: svc.Log}

	n.Sync(ctx, mem, 5)
	n.Sync(ctx, mem, 6)

	if blk := descriptionBlock(t, mem, 5); !strings.Contains(blk, "⏳ It waits for #6") { // AC-26, AC-14
		t.Errorf("block of #5:\n%s", blk)
	}
	if blk := descriptionBlock(t, mem, 6); !strings.Contains(blk, "⏳ It waits for #5") {
		t.Errorf("block of #6:\n%s", blk)
	}
}
