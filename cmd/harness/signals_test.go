package main

import (
	"context"
	"io"
	"log/slog"
	"reflect"
	"testing"
	"time"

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
	events, err := g.Events(context.Background(), forge.Issue{Number: 4}, stats.Items{Comments: comments})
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

// TestSignalsCountCommandsEndToEnd: on the in-memory forge, a ticket whose only outcome is the engine's
// refusal of a command is read (O-4), the reply to a command in a line thread of its pull request
// counts, a refused command on a pull request linked to no ticket counts, and each command counts once,
// by the verb of the engine's quote (FR-8, FR-9, AC-10).
func TestSignalsCountCommandsEndToEnd(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.Permissions["dev"] = forge.PermissionWrite
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := &dispatch.Service{T: mem, Bot: "ai-bot", Log: log, Repo: "homelab/cqrs", States: &dispatch.StateRunner{}}
	start := time.Now().UTC().Add(-time.Hour)
	mem.AddIssue(5, true)
	mem.AddComment(5, "dev", "/ai foo")
	if _, err := svc.HandleIssue(ctx, 5); err != nil {
		t.Fatal(err)
	}
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/5-x", Base: "main", Title: "x", Body: "Closes #5"})
	if err != nil {
		t.Fatal(err)
	}
	cmd := mem.AddLineComment(pr.Number, forge.LineComment{Author: "dev", Body: "/ai fix this", Path: "a.go", Line: 3})
	mem.AddLineComment(pr.Number, forge.LineComment{Author: "ai-bot", Path: "a.go", Line: 3, CreatedAt: time.Now().UTC(),
		Body: "> @dev: /ai fix this\n\nOnly `/ai ask` works in a line comment.\n\n<!-- ai-harness:refused -->\n\n" + dispatch.LineMarker(cmd.ID)})
	mem.AddComment(pr.Number, "dev", "/ai retry text "+dispatch.Marker(99)) // a person's: no command counts

	// A pull request linked to no ticket is a ticket of its own: its refused command counts too.
	unlinked, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "dev/y", Base: "main", Title: "y", Body: "A change of my own."})
	if err != nil {
		t.Fatal(err)
	}
	mem.AddComment(unlinked.Number, "dev", "/ai retry")
	if _, err := svc.HandleIssue(ctx, unlinked.Number); err != nil {
		t.Fatal(err)
	}

	tickets, err := stats.CollectWith(ctx, mem, "ai-bot", svc, signals{svc}, start, log)
	if err != nil {
		t.Fatal(err)
	}
	var numbers []int64
	for _, tk := range tickets {
		numbers = append(numbers, tk.Number)
	}
	if !reflect.DeepEqual(numbers, []int64{5, unlinked.Number}) {
		t.Fatalf("tickets %v, want #5 and #%d", numbers, unlinked.Number)
	}
	got := stats.Aggregate(tickets, start, time.Now().UTC().Add(time.Hour)).Outcomes.Total
	want := map[string]int{dispatch.UnknownVerb: 1, "fix": 1, "retry": 1}
	if !reflect.DeepEqual(got.CommandsByVerb, want) || !reflect.DeepEqual(got.RefusedByVerb, want) || got.CommandTickets != 2 {
		t.Errorf("commands %v, refused %v, tickets %d; want %v refused, 2 tickets", got.CommandsByVerb, got.RefusedByVerb, got.CommandTickets, want)
	}
}

// TestSignalsNameTheReviewer: the reviewer breakdown counts the runs of the agent the review count
// belongs to, named once in dispatch (TD-8).
func TestSignalsNameTheReviewer(t *testing.T) {
	if got := (signals{}).Reviewer(); got != dispatch.ReviewerAgent {
		t.Errorf("Reviewer() = %q, want %q", got, dispatch.ReviewerAgent)
	}
}

// TestSignalsMapTheBlockingFindings: each blocking finding of the reviewer's review is one finding
// event of the reviewer, at the review's time, with what it says; a review with no readable finding
// gives one event without a class and a detail, and a person's review none.
func TestSignalsMapTheBlockingFindings(t *testing.T) {
	svc := &dispatch.Service{Bot: "ai-bot", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	g := signals{svc}
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	body := "🤖 **AI review: changes requested** (round 1 of 3).\n\n" +
		"**issue (blocking, test):** [test] no test covers FR-1\n`a.go:1`\n\nAdd one.\n\n" +
		"**issue (blocking):** the export drops closed cards\n`[pull-request] PR description`\n\nKeep them.\n\n" +
		"<!-- ai-harness:review #4 entry=3 round=1 -->"
	events, err := g.Findings(4, forge.Review{Author: "ai-bot", Body: body, SubmittedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	want := []stats.Event{
		{Kind: stats.EventFinding, Agent: dispatch.ReviewerAgent, At: at, Class: "test",
			Finding: &stats.FindingDetail{Subject: "no test covers FR-1", Anchor: "a.go:1", Discussion: "Add one.", IDs: []string{"FR-1"}}},
		{Kind: stats.EventFinding, Agent: dispatch.ReviewerAgent, At: at,
			Finding: &stats.FindingDetail{Subject: "the export drops closed cards", Anchor: "[pull-request] PR description", Discussion: "Keep them."}},
	}
	if !reflect.DeepEqual(events, want) {
		t.Errorf("events %+v, want %+v", events, want)
	}
	unreadable := "🤖 **AI review: changes requested** (round 1 of 3).\n\nSomething is off.\n\n<!-- ai-harness:review #4 entry=3 round=1 -->"
	events, err = g.Findings(4, forge.Review{Author: "ai-bot", Body: unreadable, SubmittedAt: at})
	if want := []stats.Event{{Kind: stats.EventFinding, Agent: dispatch.ReviewerAgent, At: at}}; err != nil || !reflect.DeepEqual(events, want) {
		t.Errorf("an unreadable review: %+v, %v; want %+v", events, err, want)
	}
	if events, err := g.Findings(4, forge.Review{Author: "dev", Body: body, SubmittedAt: at}); err != nil || len(events) != 0 {
		t.Errorf("a person's review: %+v, %v", events, err)
	}
}
