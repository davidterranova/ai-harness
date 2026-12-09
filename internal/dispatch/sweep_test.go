package dispatch

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestSweepFailsRunsThatNeverReported(t *testing.T) {
	ctx := context.Background()
	mem, _ := setup(t, &fakeRunner{})
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	mem.AddComment(7, "ai-bot", "✅ an earlier report\n\n"+runTag("implementer", 1, 1))
	mem.AddComment(7, "ai-bot", "⏳ The `implementer` agent is working on this ticket. [Run log](https://git/run/9)\n\n"+runTag("implementer", 1, 2))
	addLabel(t, mem, 7, "ai/working")

	if n, err := SweepStale(ctx, mem, "ai-bot", start.Add(30*time.Minute), time.Hour); err != nil || n != 0 {
		t.Fatalf("a run within its time is left alone: %d, %v", n, err)
	}
	if n, err := SweepStale(ctx, mem, "ai-bot", start.Add(2*time.Hour), time.Hour); err != nil || n != 1 {
		t.Fatalf("SweepStale = %d, %v", n, err)
	}
	is, _ := mem.GetIssue(ctx, 7)
	if !is.HasLabel("ai/failed") || is.HasLabel("ai/working") {
		t.Fatalf("labels %v", is.Labels)
	}
	c := lastComment(mem, 7)
	for _, want := range []string{"This run never reported", "[Run log](https://git/run/9)", "/ai retry", runTag("implementer", 1, 2)} {
		if !strings.Contains(c, want) {
			t.Errorf("comment misses %q:\n%s", want, c)
		}
	}
	if !strings.HasPrefix(mem.Comments[7][0], "✅") {
		t.Error("only the placeholder is rewritten")
	}
}
