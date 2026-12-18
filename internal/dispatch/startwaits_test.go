package dispatch

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// markBlockedBy marks issue n blocked by each of blockers.
func markBlockedBy(t *testing.T, mem *forge.Memory, n int64, blockers ...int64) {
	t.Helper()
	for _, b := range blockers {
		if err := mem.AddBlockedBy(context.Background(), n, b); err != nil {
			t.Fatal(err)
		}
	}
}

// commandOn posts a command on issue n, handles it, and returns the reply.
func commandOn(t *testing.T, mem *forge.Memory, svc *Service, n int64, text string) string {
	t.Helper()
	mem.AddComment(n, "dev", text)
	if got, err := svc.HandleIssue(context.Background(), n); err != nil || got != 1 {
		t.Fatalf("HandleIssue(#%d, %q) = %d, %v", n, text, got, err)
	}
	return lastComment(mem, n)
}

func TestStartOnASplitTicketLeavesBlockedPartsWaiting(t *testing.T) {
	// Each case has the parts a ("First") and b ("Second") of #5, and the open issues #20 and #21
	// outside the split. In the wants, {a} and {b} stand for their numbers.
	tests := []struct {
		name         string
		aStatus      string
		setup        func(t *testing.T, mem *forge.Memory, a, b int64)
		wantA, wantB string
		reply        []string
	}{
		{
			name: "b blocked by a (AC-14, AC-15, AC-16)", aStatus: "todo",
			setup: func(t *testing.T, mem *forge.Memory, a, b int64) { markBlockedBy(t, mem, b, a) },
			wantA: "status/in-progress", wantB: "status/todo",
			reply: []string{"✅ Started the parts", "- #{a} First: moved from **Todo** to **In Progress**", "Not started:", "- #{b} Second: waits for #{a}.\n"},
		},
		{
			name: "every part blocked (AC-41)", aStatus: "todo",
			setup: func(t *testing.T, mem *forge.Memory, a, b int64) {
				markBlockedBy(t, mem, a, 20)
				markBlockedBy(t, mem, b, a)
			},
			wantA: "status/todo", wantB: "status/todo",
			reply: []string{"No part was started", "only once no open issue blocks it", "- #{a} First: waits for #20.\n", "- #{b} Second: waits for #{a}.\n"},
		},
		{
			name: "blocker outside the split (AC-42)", aStatus: "todo",
			setup: func(t *testing.T, mem *forge.Memory, _, b int64) { markBlockedBy(t, mem, b, 21, 20) },
			wantA: "status/in-progress", wantB: "status/todo",
			reply: []string{"- #{b} Second: waits for #20, #21.\n"},
		},
		{
			name: "deleted blocker (AC-43)", aStatus: "todo",
			setup: func(t *testing.T, mem *forge.Memory, _, b int64) { markBlockedBy(t, mem, b, 20); mem.DeleteIssue(20) },
			wantA: "status/in-progress", wantB: "status/in-progress",
			reply: []string{"- #{b} Second: moved from **Todo** to **In Progress**"},
		},
		{
			name: "one of two blockers closed (EC-19)", aStatus: "todo",
			setup: func(t *testing.T, mem *forge.Memory, _, b int64) {
				markBlockedBy(t, mem, b, 20, 21)
				mem.SetOpen(20, false)
			},
			wantA: "status/in-progress", wantB: "status/todo",
			reply: []string{"- #{b} Second: waits for #21.\n"},
		},
		{
			name: "blocker split again (AC-53)", aStatus: "split",
			setup: func(t *testing.T, mem *forge.Memory, a, b int64) { markBlockedBy(t, mem, b, a) },
			wantA: "status/split", wantB: "status/todo",
			reply: []string{"No part was started", "- #{b} Second: waits for #{a}.\n"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc, _ := moveSetup(t, "feature@6", "split")
			a := newPart(t, mem, "First", tt.aStatus)
			b := newPart(t, mem, "Second", "todo")
			mem.AddIssue(20, true)
			mem.AddIssue(21, true)
			tt.setup(t, mem, a, b)

			reply := command(t, mem, svc, "/ai start")

			if got := statusOfIssue(t, mem, a); got != tt.wantA {
				t.Errorf("part a is in %s, want %s", got, tt.wantA)
			}
			if got := statusOfIssue(t, mem, b); got != tt.wantB {
				t.Errorf("part b is in %s, want %s", got, tt.wantB)
			}
			nums := strings.NewReplacer("{a}", fmt.Sprint(a), "{b}", fmt.Sprint(b))
			for _, w := range tt.reply {
				if w := nums.Replace(w); !strings.Contains(reply, w) {
					t.Errorf("reply misses %q:\n%s", w, reply)
				}
			}
			if got := statusOf(t, mem); got != "status/split" {
				t.Errorf("the parent moved to %s", got)
			}
		})
	}
}

func TestAPartLeftWaitingIsLogged(t *testing.T) {
	mem, svc, _ := moveSetup(t, "feature@6", "split")
	var logs strings.Builder
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	a := newPart(t, mem, "First", "todo")
	b := newPart(t, mem, "Second", "todo")
	markBlockedBy(t, mem, b, a)

	command(t, mem, svc, "/ai start")

	want := fmt.Sprintf(`msg="part waits for its blockers" issue=5 part=%d blockers=[%d]`, b, a) // AC-54
	if !strings.Contains(logs.String(), want) {
		t.Errorf("log lacks %q:\n%s", want, logs.String())
	}
}

func TestStartOnASplitTicketSkipsAPartWhoseBlockersCannotBeRead(t *testing.T) {
	mem, svc, _ := moveSetup(t, "feature@6", "split")
	a := newPart(t, mem, "First", "todo")
	b := newPart(t, mem, "Second", "todo")
	svc.T = blockersFail{Memory: mem, of: a}

	reply := command(t, mem, svc, "/ai start")

	if got := statusOfIssue(t, mem, a); got != "status/todo" { // AC-44
		t.Errorf("part a moved to %s", got)
	}
	if got := statusOfIssue(t, mem, b); got != "status/in-progress" {
		t.Errorf("part b is in %s; the other parts are still tried", got)
	}
	if w := fmt.Sprintf("- #%d First: not moved: its blockers could not be read (", a); !strings.Contains(reply, w) {
		t.Errorf("reply misses %q:\n%s", w, reply)
	}
}

func TestStartOnASplitTicketAgainStartsThePartsNowUnblocked(t *testing.T) {
	mem, svc, _ := moveSetup(t, "feature@6", "split")
	a := newPart(t, mem, "First", "todo")
	b := newPart(t, mem, "Second", "todo")
	markBlockedBy(t, mem, b, a)
	command(t, mem, svc, "/ai start")
	mem.SetOpen(a, false) // a is done

	reply := command(t, mem, svc, "/ai start")

	if got := statusOfIssue(t, mem, b); got != "status/in-progress" { // AC-52
		t.Errorf("part b is in %s", got)
	}
	for _, w := range []string{fmt.Sprintf("- #%d Second: moved from **Todo**", b), fmt.Sprintf("- #%d First: closed.", a)} {
		if !strings.Contains(reply, w) {
			t.Errorf("reply misses %q:\n%s", w, reply)
		}
	}
	if want := []openedPart{{ticket: 5, part: a}, {ticket: 5, part: b}}; !slices.Equal(svc.opened, want) {
		t.Errorf("parts queued for their agents = %v, want %v: no part starts twice", svc.opened, want)
	}
}

func TestStartOnABlockedPartRefuses(t *testing.T) {
	mem, svc, _ := moveSetup(t, "feature@6", "split")
	var logs strings.Builder
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	b := newPart(t, mem, "Second", "todo")
	mem.AddIssue(20, true)
	mem.AddIssue(21, true)
	markBlockedBy(t, mem, b, 20, 21)

	reply := commandOn(t, mem, svc, b, "/ai start --effort high")

	if got := statusOfIssue(t, mem, b); got != "status/todo" { // AC-17
		t.Errorf("part is in %s", got)
	}
	for _, w := range []string{ // AC-18
		"This part of #5 waits for #20, #21", "it stays in **Todo**",
		"remove the dependency on the platform, then comment `/ai start` again",
		"its flags (`--model`, `--effort`, `--budget`) change nothing",
	} {
		if !strings.Contains(reply, w) {
			t.Errorf("reply misses %q:\n%s", w, reply)
		}
	}
	if someComment(mem, b, "<!-- ai-harness:override") {
		t.Error("a refused start recorded its flags")
	}
	if len(svc.opened) != 0 {
		t.Errorf("parts queued: %v", svc.opened)
	}
	want := fmt.Sprintf(`msg="start refused: open issues block the part" issue=5 part=%d blockers="[20 21]"`, b) // AC-54
	if !strings.Contains(logs.String(), want) {
		t.Errorf("log lacks %q:\n%s", want, logs.String())
	}
}

func TestStartOnAPartWhoseDependencyWasRemovedMovesIt(t *testing.T) {
	mem, svc, _ := moveSetup(t, "feature@6", "split")
	b := newPart(t, mem, "Second", "todo")
	mem.AddIssue(20, true)
	markBlockedBy(t, mem, b, 20)
	commandOn(t, mem, svc, b, "/ai start")
	mem.RemoveBlockedBy(b, 20)

	reply := commandOn(t, mem, svc, b, "/ai start")

	if got := statusOfIssue(t, mem, b); got != "status/in-progress" { // AC-45
		t.Errorf("part is in %s:\n%s", got, reply)
	}
}

func TestStartOnAPartWhoseBlockersCannotBeReadMovesNothing(t *testing.T) {
	mem, svc, _ := moveSetup(t, "feature@6", "split")
	var logs strings.Builder
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	b := newPart(t, mem, "Second", "todo")
	svc.T = blockersFail{Memory: mem, of: b}

	reply := commandOn(t, mem, svc, b, "/ai start")

	if got := statusOfIssue(t, mem, b); got != "status/todo" { // EC-11
		t.Errorf("part is in %s", got)
	}
	if !strings.Contains(reply, "Nothing moved: the blockers of this ticket could not be read") || !strings.Contains(reply, "boom") {
		t.Errorf("reply:\n%s", reply)
	}
	want := fmt.Sprintf(`msg="start refused: the blockers cannot be read" issue=5 part=%d`, b)
	if !strings.Contains(logs.String(), want) {
		t.Errorf("log lacks %q:\n%s", want, logs.String())
	}
}

func TestStartOnATicketThatIsNoPartIgnoresItsBlockers(t *testing.T) {
	mem, svc, _ := moveSetup(t, "feature@6", "todo")
	mem.AddIssue(20, true)
	markBlockedBy(t, mem, 5, 20)

	command(t, mem, svc, "/ai start")

	if got := statusOf(t, mem); got != "status/in-progress" {
		t.Errorf("ticket is in %s; only the parts of a split are guarded", got)
	}
}

func TestStartOnATicketThatIsNoPartMovesWhenItsBlockersCannotBeRead(t *testing.T) {
	mem, svc, _ := moveSetup(t, "feature@6", "todo")
	svc.T = blockersFail{Memory: mem, of: 5}

	reply := command(t, mem, svc, "/ai start")

	if got := statusOf(t, mem); got != "status/in-progress" { // NFR-5: as before the guard
		t.Errorf("ticket is in %s:\n%s", got, reply)
	}
}

func TestABlockedPartMovedByHandRunsItsAgent(t *testing.T) {
	ctx := context.Background()
	mem, svc, runner := moveSetup(t, "feature@6", "split")
	b := newPart(t, mem, "Second", "todo")
	mem.AddIssue(20, true)
	markBlockedBy(t, mem, b, 20)
	runner.replies = []agent.Result{{Text: "COMMIT: feat: x (#" + fmt.Sprint(b) + ")\n\nDid it."}}

	// A card moved by hand reaches the ticket as the status label that board sync sets, as the bot.
	addLabel(t, mem, b, "status/in-progress")

	if ran, err := svc.RunState(ctx, b); err != nil || !ran || len(runner.tasks) != 1 { // AC-19
		t.Fatalf("RunState = %t, %v; agent runs %d", ran, err, len(runner.tasks))
	}
}

func TestAWaitingPartStaysInTodoWhenItsDependencyIsRemovedWithoutACommand(t *testing.T) {
	ctx := context.Background()
	mem, svc, _ := moveSetup(t, "feature@6", "split")
	b := newPart(t, mem, "Second", "todo")
	mem.AddIssue(20, true)
	markBlockedBy(t, mem, b, 20)
	command(t, mem, svc, "/ai start")
	mem.RemoveBlockedBy(b, 20)

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	SplitBadges{T: mem, Catalog: svc.States.Catalog, Bot: mem.Bot, Log: log}.Reconcile(ctx, time.Now().Add(-time.Hour))
	if err := (PartsDone{T: mem, Catalog: svc.States.Catalog, Log: log}).CheckOpen(ctx); err != nil {
		t.Fatal(err)
	}

	if got := statusOfIssue(t, mem, b); got != "status/todo" { // AC-46
		t.Errorf("part is in %s", got)
	}
}

func TestTheBlockOfABlockedPartSaysWhatItWaitsFor(t *testing.T) {
	ctx := context.Background()
	mem, svc, _ := moveSetup(t, "feature@6", "split")
	b := newPart(t, mem, "Second", "todo")
	started := newPart(t, mem, "Started", "in-progress")
	mem.AddIssue(20, true)
	markBlockedBy(t, mem, b, 20)
	markBlockedBy(t, mem, started, 20)
	n := NextActions{Catalog: svc.States.Catalog, Log: svc.Log}

	for _, num := range []int64{5, b, started} {
		n.Sync(ctx, mem, num)
	}

	waits := "⏳ It waits for #20, the open issues that block it: `/ai start` moves it only once they are closed or the dependency is removed."
	if blk := descriptionBlock(t, mem, b); !strings.Contains(blk, waits) { // AC-21
		t.Errorf("block of the blocked part:\n%s", blk)
	}
	if blk := descriptionBlock(t, mem, started); strings.Contains(blk, "waits for") {
		t.Errorf("a part `/ai start` does not move waits for nothing:\n%s", blk)
	}
	if blk := descriptionBlock(t, mem, 5); !strings.Contains(blk, "start every part still in **Todo** that no open issue blocks") { // AC-22
		t.Errorf("block of the split ticket:\n%s", blk)
	}
}
