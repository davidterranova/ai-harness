package dispatch

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func badgeCatalog(t *testing.T) workflow.Catalog {
	t.Helper()
	cat, err := workflow.NewCatalog(workflow.Workflow{
		Name: "feature", Version: 6, Board: "Feature", ClosedState: "done", SplitState: "split",
		States: []workflow.State{
			{ID: "todo", Label: "status/todo", Column: "Todo"},
			{ID: "in-progress", Label: "status/in-progress", Column: "In Progress"},
			{ID: "split", Label: "status/split", Column: "Split"},
			{ID: "done", Label: "status/done", Column: "Done"},
		},
		Transitions: []workflow.Transition{{From: "todo", To: "in-progress", By: []string{"human"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

func TestPartBadge(t *testing.T) {
	cat := badgeCatalog(t)
	tests := []struct {
		name   string
		open   bool
		labels []string
		waits  forge.Blockers
		want   string
	}{
		{"todo", true, []string{"workflow/feature@6", "status/todo"}, nil, "🟡 **Todo**"},
		{"todo, waits", true, []string{"workflow/feature@6", "status/todo"}, local(3, 4), "🟡 **Todo** ⏳ waits for #3, #4"},
		{"paused, waits", true, []string{"workflow/feature@6", "status/todo", "ai/paused"}, local(3), "🟡 **Todo** ⏸️ paused ⏳ waits for #3"},
		{"split", true, []string{"workflow/feature@6", "status/split"}, nil, "🟡 **Split**"},
		{"failed", true, []string{"workflow/feature@6", "status/in-progress", "ai/failed"}, nil, "🟡 **In Progress** ❌ run failed"},
		{"needs input", true, []string{"workflow/feature@6", "status/in-progress", "ai/needs-input"}, nil, "🟡 **In Progress** ❓ waiting for input"},
		{"working", true, []string{"workflow/feature@6", "status/in-progress", "ai/working"}, nil, "🟡 **In Progress** ⚙️ agent working"},
		{"paused", true, []string{"workflow/feature@6", "status/in-progress", "ai/paused"}, nil, "🟡 **In Progress** ⏸️ paused"},
		{"deferred", true, []string{"workflow/feature@6", "status/in-progress", "ai/deferred"}, nil, "🟡 **In Progress** ⏳ deferred"},
		{"queued", true, []string{"workflow/feature@6", "status/in-progress", "ai/queued"}, nil, "🟡 **In Progress** 🕐 waiting for a runner"},
		{"closed in done", false, []string{"workflow/feature@6", "status/done"}, nil, "✅ **Done**"},
		{"closed in todo", false, []string{"workflow/feature@6", "status/todo"}, local(3), "⚫ **Closed**"},
		{"closed without state", false, nil, nil, "⚫ **Closed**"},
		{"no status label", true, []string{"workflow/feature@6"}, nil, "🟡 **Open**"},
		{"unknown workflow version", true, []string{"workflow/feature@9", "status/todo"}, nil, "🟡 **Open**"},
		{"no status, failed", true, nil, nil, "🟡 **Open**"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := partBadge(cat, forge.Issue{Open: tt.open, Labels: tt.labels}, tt.waits); got != tt.want {
				t.Errorf("badge = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWithBadges(t *testing.T) {
	badges := map[int64]string{8: "🟡 **In Progress** ❌ run failed", 9: "✅ **Done**"}
	tail := "\nThis ticket stays open.\n\n<!-- ai-harness:reply-to=7 -->\n- `/ai fix`: x"
	tests := []struct {
		name, in, want string
	}{
		{"adds a badge", "- #8 Export cards\n", "- #8 Export cards 🟡 **In Progress** ❌ run failed\n"},
		{"replaces a badge", "- #8 Export cards 🟡 **Todo**\n", "- #8 Export cards 🟡 **In Progress** ❌ run failed\n"},
		{"replaces a badge with a state", "- #9 Pay ❌ x 🟡 **Todo** ⚙️ agent working\n", "- #9 Pay ❌ x ✅ **Done**\n"},
		{"replaces a badge with a wait", "- #9 Pay 🟡 **Todo** ⏸️ paused ⏳ waits for #3, #12\n", "- #9 Pay ✅ **Done**\n"},
		{"replaces a badge with waits elsewhere", "- #9 Pay 🟡 **Todo** ⏳ waits for #3, my-org/a.b_c#12, " + forge.UnreadBlocker + "\n", "- #9 Pay ✅ **Done**\n"},
		{"replaces a deferred badge", "- #9 Pay 🟡 **In Progress** ⏳ deferred\n", "- #9 Pay ✅ **Done**\n"},
		{"unknown part untouched", "- #99 note\n", "- #99 note\n"},
		{"other text untouched", "- not a part\n#8 text\n- #80 x\n", "- not a part\n#8 text\n- #80 x\n"},
		{"crlf", "- #8 A\r\n", "- #8 A 🟡 **In Progress** ❌ run failed\r\n"},
		{"tail kept", "- #8 A\n" + tail, "- #8 A 🟡 **In Progress** ❌ run failed\n" + tail},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := withBadges(tt.in, badges)
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
			if again := withBadges(got, badges); again != got {
				t.Errorf("not idempotent: %q", again)
			}
		})
	}
}

// badgeFixture is parent #5 split into the open parts #8 and #9, with a split message by the bot.
func badgeFixture(t *testing.T, message string) (*forge.Memory, SplitBadges) {
	t.Helper()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(5, true, "workflow/feature@6", "status/split")
	for _, n := range []int64{8, 9} {
		mem.AddIssue(n, true, "workflow/feature@6", "status/todo")
		mem.LinkPart(n, 5)
	}
	mem.AddComment(5, mem.Bot, message)
	b := SplitBadges{T: mem, Catalog: badgeCatalog(t), Bot: mem.Bot, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	return mem, b
}

const oldSplit = "✅ Approved and split into 2 tickets, each in **Todo**:\n\n- #8 Export cards\n- #9 Import cards\n- #99 note\n\nThis ticket stays open.\n\n<!-- ai-harness:reply-to=3 -->"

func TestRefreshOnPartChange(t *testing.T) {
	ctx := context.Background()
	mem, b := badgeFixture(t, oldSplit)
	b.AfterChange(ctx, 8)
	want := strings.NewReplacer("- #8 Export cards", "- #8 Export cards 🟡 **Todo**", "- #9 Import cards", "- #9 Import cards 🟡 **Todo**").Replace(oldSplit)
	if got := mem.Comments[5][0]; got != want {
		t.Fatalf("comment = %q, want %q", got, want)
	}
	// Idempotent: a second refresh changes nothing.
	b.AfterChange(ctx, 8)
	if got := mem.Comments[5][0]; got != want {
		t.Errorf("second refresh changed the comment: %q", got)
	}
	mem.SetOpen(8, false)
	b.AfterChange(ctx, 8)
	if got := mem.Comments[5][0]; !strings.Contains(got, "- #8 Export cards ⚫ **Closed**\n") || strings.Count(got, "Todo") != 2 {
		t.Errorf("comment = %q", got)
	}
}

// blockedFixture is badgeFixture with #9 blocked by the open issues #3 and #4.
func blockedFixture(t *testing.T) (*forge.Memory, SplitBadges) {
	t.Helper()
	mem, b := badgeFixture(t, oldSplit)
	mem.AddIssue(3, true)
	mem.AddIssue(4, true)
	for _, n := range []int64{3, 4} {
		if err := mem.AddBlockedBy(context.Background(), 9, n); err != nil {
			t.Fatal(err)
		}
	}
	return mem, b
}

func TestTheBadgeOfABlockedPartSaysWhatItWaitsFor(t *testing.T) {
	ctx := context.Background()
	mem, b := blockedFixture(t)

	b.AfterChange(ctx, 8)
	if got := mem.Comments[5][0]; !strings.Contains(got, "- #9 Import cards 🟡 **Todo** ⏳ waits for #3, #4\n") || !strings.Contains(got, "- #8 Export cards 🟡 **Todo**\n") { // AC-20
		t.Fatalf("comment = %q", got)
	}

	mem.SetOpen(3, false)
	b.Reconcile(ctx, time.Now().Add(-time.Hour))
	if got := mem.Comments[5][0]; !strings.Contains(got, "- #9 Import cards 🟡 **Todo** ⏳ waits for #4\n") { // AC-49
		t.Errorf("after #3 closed, comment = %q", got)
	}
	if got := statusOfIssue(t, mem, 9); got != "status/todo" {
		t.Errorf("part #9 moved to %s", got)
	}

	mem.AddIssue(9, true, "workflow/feature@6", "status/in-progress") // moved by hand: `/ai start` no longer moves it
	b.AfterChange(ctx, 9)
	if got := mem.Comments[5][0]; !strings.Contains(got, "- #9 Import cards 🟡 **In Progress**\n") { // A-11
		t.Errorf("a part out of Todo still waits: %q", got)
	}
}

// blockersFail is a forge that cannot list the blockers of issue of, or of any issue when of is 0.
type blockersFail struct {
	*forge.Memory
	of int64
}

func (f blockersFail) ListBlockedBy(ctx context.Context, number int64) (forge.Blockers, error) {
	if f.of == 0 || f.of == number {
		return nil, errors.New("boom")
	}
	return f.Memory.ListBlockedBy(ctx, number)
}

func TestABadgeWhoseBlockersCannotBeReadShowsNoWait(t *testing.T) {
	mem, b := blockedFixture(t)
	var logs strings.Builder
	b.Log = slog.New(slog.NewTextHandler(&logs, nil))
	b.T = blockersFail{Memory: mem}

	b.AfterChange(context.Background(), 9)

	if got := mem.Comments[5][0]; !strings.Contains(got, "- #9 Import cards 🟡 **Todo**\n") {
		t.Errorf("comment = %q", got)
	}
	for _, want := range []string{"level=WARN", "issue=5", "part=9", "boom"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("log lacks %q: %s", want, logs.String())
		}
	}
}

func TestRefreshLeavesOtherCommentsAlone(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name  string
		setup func(mem *forge.Memory)
		issue int64
	}{
		{"by a person", func(mem *forge.Memory) { mem.Authors[5][0] = "someone" }, 8},
		{"parent ignored", func(mem *forge.Memory) { mem.AddIssue(5, true, "harness/ignore") }, 8},
		{"not a part", func(mem *forge.Memory) { mem.AddIssue(20, true) }, 20},
		{"parent without a split message", func(mem *forge.Memory) { mem.Comments[5][0] = "hello" }, 8},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, b := badgeFixture(t, oldSplit)
			tt.setup(mem)
			before := mem.Comments[5][0]
			b.AfterChange(ctx, tt.issue)
			if got := mem.Comments[5][0]; got != before {
				t.Errorf("comment edited: %q", got)
			}
		})
	}
}

func TestRefreshEditsEverySplitMessageOfAClosedParent(t *testing.T) {
	ctx := context.Background()
	mem, b := badgeFixture(t, oldSplit)
	mem.AddComment(5, mem.Bot, oldSplit)
	mem.SetOpen(5, false)
	b.AfterChange(ctx, 9)
	for i, c := range mem.Comments[5] {
		if !strings.Contains(c, "- #9 Import cards 🟡 **Todo**") {
			t.Errorf("comment %d not refreshed: %q", i, c)
		}
	}
}

func TestRefreshOfANestedSplitStopsAtTheParent(t *testing.T) {
	ctx := context.Background()
	mem, b := badgeFixture(t, oldSplit)
	mem.AddComment(8, mem.Bot, "✅ Approved and split into 1 tickets, each in **Todo**:\n\n- #12 child\n")
	mem.AddIssue(12, true, "workflow/feature@6", "status/in-progress")
	mem.LinkPart(12, 8)
	b.AfterChange(ctx, 12)
	if got := mem.Comments[8][0]; !strings.Contains(got, "- #12 child 🟡 **In Progress**") {
		t.Errorf("parent message = %q", got)
	}
	if got := mem.Comments[5][0]; got != oldSplit {
		t.Errorf("grandparent message edited: %q", got)
	}
}

// editCounter counts the edits of comments.
type editCounter struct {
	*forge.Memory
	edits int
	fail  error
}

func (e *editCounter) EditComment(ctx context.Context, id int64, body string) error {
	e.edits++
	if e.fail != nil {
		return e.fail
	}
	return e.Memory.EditComment(ctx, id, body)
}

func TestReconcileEditsEachParentOnce(t *testing.T) {
	mem, b := badgeFixture(t, oldSplit)
	mem.AddIssue(10, true, "workflow/feature@6", "status/todo")
	mem.LinkPart(10, 5)
	ec := &editCounter{Memory: mem}
	b.T = ec
	b.Reconcile(context.Background(), time.Now().Add(-time.Hour))
	if ec.edits != 1 {
		t.Errorf("edits = %d, want 1", ec.edits)
	}
	b.Reconcile(context.Background(), time.Now().Add(-time.Hour))
	if ec.edits != 1 {
		t.Errorf("an unchanged message was edited again: %d edits", ec.edits)
	}
}

func TestRefreshFailureIsLoggedAndNotReturned(t *testing.T) {
	mem, b := badgeFixture(t, oldSplit)
	var logs strings.Builder
	b.Log = slog.New(slog.NewTextHandler(&logs, nil))
	b.T = &editCounter{Memory: mem, fail: errors.New("refused")}
	b.AfterChange(context.Background(), 8)
	for _, want := range []string{"level=WARN", "issue=5", "error=", "refused"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("log lacks %q: %s", want, logs.String())
		}
	}
	// A later refresh on a working forge completes it.
	b.T = mem
	b.AfterChange(context.Background(), 8)
	if !strings.Contains(mem.Comments[5][0], "🟡 **Todo**") {
		t.Errorf("comment = %q", mem.Comments[5][0])
	}
	if !strings.Contains(logs.String(), "split message badges updated") || !strings.Contains(logs.String(), "comment=") {
		t.Errorf("no info log of the edit: %s", logs.String())
	}
}

// local are open blockers of the ticket's own repository.
func local(numbers ...int64) forge.Blockers {
	var out forge.Blockers
	for _, n := range numbers {
		out = append(out, forge.Blocker{Number: n, Open: true})
	}
	return out
}
