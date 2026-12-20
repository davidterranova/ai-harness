package main

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// TestSignalsMapTheEnginesOutcomes: the adapter gives stats the events the dispatch readers read.
func TestSignalsMapTheEnginesOutcomes(t *testing.T) {
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	svc := &dispatch.Service{T: mem, Bot: "ai-bot", Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Repo: "homelab/cqrs", States: &dispatch.StateRunner{}}
	g := signals{svc}
	approve := "**ai-harness**: the reviewer approved; the review count starts again.\n\n<!-- ai-harness:review-count #4 event=approve -->"
	comments := []forge.Comment{
		{ID: 1, Author: "ai-bot", Body: "❓ 1. **Which?**\n\nReply `ok` to take every recommendation.\n\n<!-- ai-harness:question -->\n<!-- ai-harness:run agent=architect entry=1 round=1 -->"},
		{ID: 2, Author: "homelab", Body: "ok"},
		{ID: 3, Author: "ai-bot", Body: approve},
		{ID: 4, Author: "ai-bot", Body: "stopped\n\n" + nextactions.ReviewStop{Rounds: 2}.Marker(4, 1) + "\n<!-- ai-harness:run agent=reviewer entry=1 round=3 -->"},
	}
	events, err := g.Events(context.Background(), 4, comments)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[stats.EventKind]int{}
	for _, e := range events {
		kinds[e.Kind]++
	}
	want := map[stats.EventKind]int{stats.EventQuestion: 1, stats.EventReviewApprove: 1, stats.EventReviewStop: 1}
	if len(kinds) != len(want) || kinds[stats.EventQuestion] != 1 || kinds[stats.EventReviewApprove] != 1 || kinds[stats.EventReviewStop] != 1 {
		t.Errorf("events %+v, want %v", events, want)
	}
	if !events[0].OK || events[0].Agent != "architect" {
		t.Errorf("question %+v, want the architect's, answered ok", events[0])
	}
	if !g.HasEvent(approve) || g.HasEvent("✅ done") {
		t.Error("HasEvent does not tell a record from another comment")
	}
}
