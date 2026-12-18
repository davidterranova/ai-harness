package dispatch

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// waitingSplit is #5 in Split with the parts a ("First") and b ("Second") in Todo, b blocked by a,
// after a `/ai start` on #5 that moved a and left b waiting. The service is that of a later job: it
// has queued no part, and logs to the returned builder.
func waitingSplit(t *testing.T) (mem *forge.Memory, svc *Service, runner *scriptRunner, logs *strings.Builder, a, b int64) {
	t.Helper()
	mem, svc, runner = moveSetup(t, "feature@6", "split")
	a = newPart(t, mem, "First", "todo")
	b = newPart(t, mem, "Second", "todo")
	markBlockedBy(t, mem, b, a)
	command(t, mem, svc, "/ai start")
	svc.opened = nil
	logs = &strings.Builder{}
	svc.Log = slog.New(slog.NewTextHandler(logs, nil))
	runner.replies = []agent.Result{{Text: fmt.Sprintf("COMMIT: feat: x (#%d)\n\nDid it.", b)}}
	return mem, svc, runner, logs, a, b
}

// closeMergedPull adds the pull request of a ticket, merged into base and closed, and returns its number.
func closeMergedPull(t *testing.T, mem *forge.Memory, ticket int64, base string) int64 {
	t.Helper()
	pr, err := mem.CreatePullRequest(context.Background(), forge.PullRequest{Head: fmt.Sprintf("ai/%d-x", ticket), Base: base})
	if err != nil {
		t.Fatal(err)
	}
	for i := range mem.Pulls {
		if mem.Pulls[i].Number == pr.Number {
			mem.Pulls[i].Merged, mem.Pulls[i].Open = true, false
		}
	}
	mem.SetOpen(pr.Number, false)
	return pr.Number
}

// agentsJob runs what the agents job runs on a closed issue or pull request: AfterClose, then the
// agents of the parts it moved.
func agentsJob(t *testing.T, svc *Service, number int64) {
	t.Helper()
	ctx := context.Background()
	if err := svc.AfterClose(ctx, number); err != nil {
		t.Fatalf("AfterClose(#%d): %v", number, err)
	}
	if err := svc.RunOpened(ctx); err != nil {
		t.Fatalf("RunOpened: %v", err)
	}
}

// countMarked counts the comments of issue n that hold the text.
func countMarked(t *testing.T, mem *forge.Memory, n int64, text string) int {
	t.Helper()
	comments, err := mem.ListComments(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, c := range comments {
		if strings.Contains(c.Body, text) {
			count++
		}
	}
	return count
}

func TestStartOnASplitTicketRecordsTheWaitingParts(t *testing.T) {
	ctx := context.Background()
	mem, svc, _ := moveSetup(t, "feature@6", "split")
	a := newPart(t, mem, "First", "todo")
	b := newPart(t, mem, "Second", "todo")
	markBlockedBy(t, mem, b, a)
	before, _ := mem.GetIssue(ctx, 5)

	for i := 0; i < 2; i++ { // the second `/ai start` finds b still blocked (AC-52)
		command(t, mem, svc, "/ai start")

		comments, err := mem.ListComments(ctx, 5)
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.Collect(maps.Keys(waitingRecords(comments, mem.Bot))); !slices.Equal(got, []int64{b}) { // AC-23
			t.Errorf("run %d: recorded waiting parts %v, want [%d]", i+1, got, b)
		}
		after, _ := mem.GetIssue(ctx, 5)
		if !slices.Equal(after.Labels, before.Labels) {
			t.Errorf("run %d: labels of the split ticket went from %v to %v", i+1, before.Labels, after.Labels)
		}
		if got := statusOfIssue(t, mem, b); got != "status/todo" {
			t.Errorf("run %d: part b is in %s", i+1, got)
		}
	}
}

func TestARecordByAnotherAuthorIsNoRecord(t *testing.T) {
	comments := []forge.Comment{
		{ID: 1, Author: "dev", Body: waitingMarker(7)},
		{ID: 2, Author: "ai-bot", Body: "x\n" + waitingMarker(8) + "\n" + waitingMarker(9)},
		{ID: 3, Author: "ai-bot", Body: waitingMarker(8)},
	}
	if got, want := waitingRecords(comments, "ai-bot"), map[int64]int64{8: 3, 9: 2}; !maps.Equal(got, want) {
		t.Errorf("records %v, want %v", got, want)
	}
}

func TestAWaitingPartStartsWhenItsLastBlockerMerges(t *testing.T) {
	tests := []struct {
		name string
		// run closes a and returns the issues or pull requests the agents job runs on, in order.
		run func(t *testing.T, mem *forge.Memory, pd PartsDone, a int64) []int64
	}{
		{
			name: "the agents job sees the merge first (AC-26)",
			run: func(t *testing.T, mem *forge.Memory, _ PartsDone, a int64) []int64 {
				return []int64{closeMergedPull(t, mem, a, "ai/5-parent")}
			},
		},
		{
			name: "the board-sync job closed the part first (AC-34, AC-35)",
			run: func(t *testing.T, mem *forge.Memory, pd PartsDone, a int64) []int64 {
				pr := closeMergedPull(t, mem, a, "ai/5-parent")
				if err := pd.AfterMerge(context.Background(), pr); err != nil {
					t.Fatal(err)
				}
				return []int64{pr, a} // the pull request's event and the part's closed event
			},
		},
		{
			name: "the same merge seen twice by the agents job (AC-34)",
			run: func(t *testing.T, mem *forge.Memory, _ PartsDone, a int64) []int64 {
				pr := closeMergedPull(t, mem, a, "ai/5-parent")
				return []int64{pr, pr}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc, runner, logs, a, b := waitingSplit(t)
			addLabel(t, mem, a, "status/in-progress")
			pd := PartsDone{T: mem, Catalog: svc.States.Catalog, Log: svc.Log}

			for _, n := range tt.run(t, mem, pd, a) {
				agentsJob(t, svc, n)
			}

			if is, _ := mem.GetIssue(ctx, a); is.Open { // AC-26
				t.Errorf("part a is open: %v", is.Labels)
			}
			if got := statusOfIssue(t, mem, b); got != "status/in-review" && got != "status/in-progress" { // AC-27
				t.Errorf("part b is in %s, want moved out of Todo", got)
			}
			if len(runner.tasks) != 1 { // AC-28, AC-34
				t.Errorf("%d agent runs, want b's implementer once", len(runner.tasks))
			}
			marker := fmt.Sprintf("<!-- ai-harness:auto-started #%d record=", b)
			if got := countMarked(t, mem, 5, marker); got != 1 { // AC-29, AC-34
				t.Fatalf("%d start comments on the split ticket, want 1:\n%s", got, joinBodies(mustComments(t, mem, 5)))
			}
			for _, w := range []string{fmt.Sprintf("#%d closed with a merge", a), fmt.Sprintf("part #%d Second", b), "started on its own", "the `implementer` agent starts"} {
				if !someComment(mem, 5, w) {
					t.Errorf("no comment on the split ticket says %q:\n%s", w, joinBodies(mustComments(t, mem, 5)))
				}
			}
			want := fmt.Sprintf(`msg="waiting part started on its own" issue=5 part=%d blockers=[%d] unblocked_by=%d`, b, a, a) // AC-54
			if !strings.Contains(logs.String(), want) {
				t.Errorf("log lacks %q:\n%s", want, logs.String())
			}
		})
	}
}

func TestAWaitingPartStartsWhenABlockerOutsideTheSplitMerges(t *testing.T) {
	mem, svc, runner := moveSetup(t, "feature@6", "split")
	b := newPart(t, mem, "Second", "todo")
	mem.AddIssue(20, true)
	markBlockedBy(t, mem, b, 20)
	command(t, mem, svc, "/ai start")
	svc.opened = nil
	runner.replies = []agent.Result{{Text: fmt.Sprintf("COMMIT: feat: x (#%d)\n\nDid it.", b)}}
	closeMergedPull(t, mem, 20, "main")
	mem.SetOpen(20, false) // the platform closes the ticket of a pull request merged into the trunk

	agentsJob(t, svc, 20) // the issue's closed event: #20 is no part, so the open split tickets are read

	if got := statusOfIssue(t, mem, b); got == "status/todo" {
		t.Errorf("part b stayed in Todo")
	}
	if len(runner.tasks) != 1 {
		t.Errorf("%d agent runs, want 1", len(runner.tasks))
	}
}

func TestAPausedWaitingPartMovesWithoutItsAgent(t *testing.T) {
	mem, svc, runner, _, a, b := waitingSplit(t)
	addLabel(t, mem, b, "ai/paused")

	agentsJob(t, svc, closeMergedPull(t, mem, a, "ai/5-parent"))

	if got := statusOfIssue(t, mem, b); got != "status/in-progress" { // AC-47
		t.Errorf("part b is in %s", got)
	}
	if len(runner.tasks) != 0 {
		t.Errorf("%d agent runs on a paused part", len(runner.tasks))
	}
	if !someComment(mem, 5, "no agent starts until `/ai resume` on it") {
		t.Errorf("the start comment does not say the part is paused:\n%s", joinBodies(mustComments(t, mem, 5)))
	}
}

func TestAWaitingPartThatDoesNotStartStaysInPlace(t *testing.T) {
	tests := []struct {
		name string
		// close closes an issue (a, or another) and returns what the agents job runs on.
		close       func(t *testing.T, mem *forge.Memory, svc *Service, a, b int64) int64
		wantB       string
		wantComment string // on b, with the unmerged-blocker marker; empty for none
		wantLog     string
	}{
		{
			name: "the blocker closed without a merge (AC-30, AC-31)",
			close: func(t *testing.T, mem *forge.Memory, _ *Service, a, _ int64) int64 {
				mem.SetOpen(a, false)
				return a
			},
			wantB:       "status/todo",
			wantComment: "waited for #{a}, which closed without a merged pull request",
			wantLog:     `msg="waiting part left in place: a blocker closed without a merge" issue=5 part={b} blockers=[{a}]`,
		},
		{
			name: "another blocker is still open (EC-19)",
			close: func(t *testing.T, mem *forge.Memory, _ *Service, a, b int64) int64 {
				mem.AddIssue(20, true)
				markBlockedBy(t, mem, b, 20)
				return closeMergedPull(t, mem, a, "ai/5-parent")
			},
			wantB: "status/todo",
		},
		{
			name: "a person moved the part out of Todo (AC-48)",
			close: func(t *testing.T, mem *forge.Memory, _ *Service, a, b int64) int64 {
				addLabel(t, mem, b, "status/in-review")
				return closeMergedPull(t, mem, a, "ai/5-parent")
			},
			wantB:   "status/in-review",
			wantLog: `msg="recorded waiting part not moved" issue=5 part={b} blockers=[{a}]`,
		},
		{
			name: "an agent works on the part (EC-16)",
			close: func(t *testing.T, mem *forge.Memory, _ *Service, a, b int64) int64 {
				addLabel(t, mem, b, "ai/working")
				return closeMergedPull(t, mem, a, "ai/5-parent")
			},
			wantB: "status/todo",
		},
		{
			name: "an issue that blocks no recorded part closes (AC-33)",
			close: func(t *testing.T, mem *forge.Memory, _ *Service, _, _ int64) int64 {
				mem.AddIssue(20, false)
				return 20
			},
			wantB: "status/todo",
		},
		{
			name: "a pull request closed without a merge",
			close: func(t *testing.T, mem *forge.Memory, _ *Service, a, _ int64) int64 {
				pr := closeMergedPull(t, mem, a, "ai/5-parent")
				for i := range mem.Pulls {
					if mem.Pulls[i].Number == pr {
						mem.Pulls[i].Merged = false
					}
				}
				return pr
			},
			wantB: "status/todo",
		},
		{
			name: "the harness is paused (HARNESS_PAUSED)",
			close: func(t *testing.T, mem *forge.Memory, svc *Service, a, _ int64) int64 {
				svc.Paused = true
				return closeMergedPull(t, mem, a, "ai/5-parent")
			},
			wantB:   "status/todo",
			wantLog: `msg="waiting part left in place: the harness is paused" issue=5 part={b} blockers=[{a}]`,
		},
		{
			name: "the job deadline has passed (AC-50)",
			close: func(t *testing.T, mem *forge.Memory, svc *Service, a, _ int64) int64 {
				withJobDeadline(svc).t = jobStart.Add(51 * time.Minute)
				return closeMergedPull(t, mem, a, "ai/5-parent")
			},
			wantB:   "status/todo",
			wantLog: `msg="waiting part not started: the job deadline has passed" issue=5 part={b} blockers=[{a}]`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc, runner, logs, a, b := waitingSplit(t)
			n := tt.close(t, mem, svc, a, b)
			nums := strings.NewReplacer("{a}", fmt.Sprint(a), "{b}", fmt.Sprint(b))

			for i := 0; i < 2; i++ { // a second run posts nothing more (AC-31)
				agentsJob(t, svc, n)
			}

			if got := statusOfIssue(t, mem, b); got != tt.wantB {
				t.Errorf("part b is in %s, want %s", got, tt.wantB)
			}
			if len(runner.tasks) != 0 { // AC-33: no agent runs, so the Claude CLI is not installed
				t.Errorf("%d agent runs", len(runner.tasks))
			}
			if got := countMarked(t, mem, 5, "<!-- ai-harness:auto-started"); got != 0 {
				t.Errorf("%d start comments on the split ticket", got)
			}
			wantComments := 0
			if tt.wantComment != "" {
				wantComments = 1
				for _, w := range []string{nums.Replace(tt.wantComment), "Comment `/ai start` on it to start it."} {
					if !someComment(mem, b, w) {
						t.Errorf("no comment on b says %q:\n%s", w, joinBodies(mustComments(t, mem, b)))
					}
				}
			}
			if got := countMarked(t, mem, b, "<!-- ai-harness:unmerged-blocker"); got != wantComments {
				t.Errorf("%d unmerged-blocker comments on b, want %d", got, wantComments)
			}
			if w := nums.Replace(tt.wantLog); w != "" && !strings.Contains(logs.String(), w) { // AC-54
				t.Errorf("log lacks %q:\n%s", w, logs.String())
			}
		})
	}
}

func TestAPartLeftAtTheDeadlineStartsOnTheNextStartCommand(t *testing.T) {
	mem, svc, _, _, a, b := waitingSplit(t)
	clock := withJobDeadline(svc)
	clock.t = jobStart.Add(51 * time.Minute)
	agentsJob(t, svc, closeMergedPull(t, mem, a, "ai/5-parent"))
	clock.t = jobStart // the next job

	command(t, mem, svc, "/ai start")

	if got := statusOfIssue(t, mem, b); got != "status/in-progress" { // AC-50
		t.Errorf("part b is in %s", got)
	}
}

func TestAPartNeverLeftWaitingDoesNotStartOnItsOwn(t *testing.T) {
	mem, svc, runner := moveSetup(t, "feature@6", "split")
	a := newPart(t, mem, "First", "in-progress")
	b := newPart(t, mem, "Second", "todo")
	markBlockedBy(t, mem, b, a)

	agentsJob(t, svc, closeMergedPull(t, mem, a, "ai/5-parent"))

	if is, _ := mem.GetIssue(context.Background(), a); is.Open {
		t.Errorf("part a is open")
	}
	if got := statusOfIssue(t, mem, b); got != "status/todo" { // AC-32
		t.Errorf("part b is in %s", got)
	}
	if len(runner.tasks) != 0 {
		t.Errorf("%d agent runs", len(runner.tasks))
	}
}

func TestAfterCloseLeavesAnOpenIssueAlone(t *testing.T) {
	mem, svc, _, _, _, b := waitingSplit(t)
	before := len(mustComments(t, mem, 5))

	agentsJob(t, svc, b)

	if got := len(mustComments(t, mem, 5)); got != before {
		t.Errorf("%d comments on the split ticket, want %d", got, before)
	}
}

func TestAfterCloseNeedsAnOnboardedRepository(t *testing.T) {
	mem, svc := setup(t, &scriptRunner{})
	mem.AddIssue(20, false)
	if err := svc.AfterClose(context.Background(), 20); err != nil {
		t.Fatal(err)
	}
}
