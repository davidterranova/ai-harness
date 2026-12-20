package dispatch

import (
	"context"
	"errors"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// asOf shows a forge as it was before a run: the comments up to an id and the first reviews of each
// pull request. The eval's view does this by time; this one is enough for the task equality.
type asOf struct {
	*forge.Memory
	lastComment int64
	reviews     int
}

func (f asOf) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	all, err := f.Memory.ListComments(ctx, n)
	var out []forge.Comment
	for _, c := range all {
		if c.ID <= f.lastComment {
			out = append(out, c)
		}
	}
	return out, err
}

func (f asOf) ListReviews(ctx context.Context, n int64) ([]forge.Review, error) {
	all, err := f.Memory.ListReviews(ctx, n)
	return all[:min(f.reviews, len(all))], err
}

func lastCommentID(t *testing.T, mem *forge.Memory, n int64) int64 {
	t.Helper()
	cs, err := mem.ListComments(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	for _, c := range cs {
		id = max(id, c.ID)
	}
	return id
}

// AC-8: a replay of a review round, on the history before the run, builds the task the real run built,
// whatever was posted after it, and says it used the current description (EC-2).
func TestReplayRequestMatchesTheRealReview(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "COMMIT: build: add a Makefile (#4)\n\nAdds the targets."},
		{Text: "The `lint` target ignores BASE.\n\nVERDICT: changes"},
	}}
	mem, svc, _ := reviewSetup(t, runner)
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("implementer: %t %v", ran, err)
	}
	pr := mem.Pulls[0]
	before := asOf{Memory: mem, lastComment: lastCommentID(t, mem, 4)}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("reviewer: %t %v", ran, err)
	}
	real := runner.tasks[1]
	if _, err := mem.Comment(ctx, 4, "A comment posted after the review."); err != nil {
		t.Fatal(err)
	}
	if rv, _ := mem.ListReviews(ctx, pr.Number); len(rv) != 1 {
		t.Fatalf("reviews = %d, want the run's one", len(rv))
	}

	replay := *svc
	replay.T = before
	got, err := replay.ReplayRequest(ctx, ReplaySpec{Ticket: 4, Agent: "reviewer", Round: 1})
	if err != nil {
		t.Fatal(err)
	}
	if got.Request.Task != real {
		t.Errorf("replayed task differs from the real one\n--- real\n%s\n--- replay\n%s", real, got.Request.Task)
	}
	if !got.CurrentText {
		t.Error("the replay must say it used the current description")
	}
	if got.Request.Agent.Name != "reviewer" || got.Request.Dir != svc.Dir {
		t.Errorf("request = %+v", got.Request)
	}
	if len(runner.tasks) != 2 {
		t.Errorf("a replay runs no agent; runner got %d tasks", len(runner.tasks))
	}

	// Without the as-of view the run's own review is the previous one, and the round is 2.
	if _, err := svc.ReplayRequest(ctx, ReplaySpec{Ticket: 4, Agent: "reviewer", Round: 1}); err == nil || !strings.Contains(err.Error(), "round 2") {
		t.Errorf("replay on the history after the run: %v, want a round mismatch", err)
	}
}

// #402 FR-2, A-2: a replay of the implementer's first run, on the history before it, builds the task the
// real run built, though the pull request that run opened exists by now.
func TestReplayRequestMatchesTheRealWork(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: add a Makefile (#4)\n\nAdds the targets."}}}
	mem, svc, _ := reviewSetup(t, runner)
	svc.States.Project.Checks = []string{"go vet ./..."}
	before := asOf{Memory: mem, lastComment: lastCommentID(t, mem, 4)}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("implementer: %t %v", ran, err)
	}
	if len(mem.Pulls) != 1 {
		t.Fatalf("pull requests = %d, want the run's one", len(mem.Pulls))
	}
	replay := *svc
	replay.T = before
	got, err := replay.ReplayRequest(ctx, ReplaySpec{Ticket: 4, Agent: "implementer", Round: 1})
	if err != nil {
		t.Fatal(err)
	}
	if got.Request.Task != runner.tasks[0] {
		t.Errorf("replayed task differs from the real one\n--- real\n%s\n--- replay\n%s", runner.tasks[0], got.Request.Task)
	}
	if got.Request.Agent.Name != "implementer" || got.Request.Dir != svc.Dir || !got.CurrentText {
		t.Errorf("replay = %+v", got)
	}
	// #423 FR-1, AC-19: the replay carries the Stop hook a real run has, and its limits line.
	if h := got.Request.StopHook; h == nil || h.Mode != agent.HookChecks || len(h.Checks) != 1 || h.Checks[0] != "go vet ./..." {
		t.Errorf("replay stop hook = %+v, want checks mode with go vet ./...", h)
	}
	if !strings.Contains(got.Request.Task, "- At stop: the project's checks run") {
		t.Errorf("the replayed task has no stop line:\n%s", got.Request.Task)
	}
	// On the history after the run, the run's own comment makes the next run due later, if at all.
	if _, err := svc.ReplayRequest(ctx, ReplaySpec{Ticket: 4, Agent: "implementer", Round: 1}); err == nil || !strings.Contains(err.Error(), "round 0") {
		t.Errorf("replay on the history after the run: %v, want a round mismatch", err)
	}
}

// threeQuestions is a refiner's reply that asks three questions in the question layout.
const threeQuestions = "I read the board code.\n\nNEEDS_INPUT:\n1. **Which separator does the CSV use (A-1)?**\n\n   - (a) Comma.\n   - (b) Semicolon.\n\n   Recommendation: (a).\n\n" +
	"2. **Are closed cards exported?**\n\n   Recommendation: no.\n\n3. **Does the file start with a header row?**\n\n   Recommendation: yes.\n"

// #403, FR-2: a replay of a first refinement, on the history before the run and after the ticket was
// refined, builds the task the real run built: the original request, as its description then was,
// and the discussion before the run.
func TestReplayRequestMatchesTheRealFirstRefinement(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: threeQuestions},
		{Text: "SUMMARY: Settled.\n\nTICKET:\n" + ticket("v1")},
	}}
	mem, svc := refineSetup(t, runner, &fakeWork{})
	mem.AddComment(5, "dev", "The finance team reads it in a spreadsheet.")
	before := asOf{Memory: mem, lastComment: lastCommentID(t, mem, 5)}
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("refiner asks: %t %v", ran, err)
	}
	real := runner.tasks[0]
	mem.AddComment(5, "dev", "ok")
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("refiner refines: %t %v", ran, err)
	}
	if !strings.Contains(rawBody(t, mem, 5), originalBegin) {
		t.Fatalf("the ticket was not refined:\n%s", rawBody(t, mem, 5))
	}

	replay := *svc
	replay.T = before
	got, err := replay.ReplayRequest(ctx, ReplaySpec{Ticket: 5, Agent: "refiner", Round: 1})
	if err != nil {
		t.Fatal(err)
	}
	if got.Request.Task != real {
		t.Errorf("replayed task differs from the real one\n--- real\n%s\n--- replay\n%s", real, got.Request.Task)
	}
	if !got.CurrentText || got.Request.Agent.Name != "refiner" || got.Request.Dir != svc.Dir {
		t.Errorf("replay = %+v", got)
	}
	if len(runner.tasks) != 2 {
		t.Errorf("a replay runs no agent; runner got %d tasks", len(runner.tasks))
	}

	// EC-1: a later refinement cannot be rebuilt.
	if _, err := replay.ReplayRequest(ctx, ReplaySpec{Ticket: 5, Agent: "refiner", Round: 2}); !errors.Is(err, ErrReplayUnsupported) || !strings.Contains(err.Error(), "only the first refinement") {
		t.Errorf("replay of refinement 2: %v", err)
	}
}

func TestReplayRequestRefuses(t *testing.T) {
	ctx := context.Background()
	_, svc, _ := reviewSetup(t, &scriptRunner{})
	cases := []struct {
		name string
		spec ReplaySpec
		want string
		is   error
	}{
		{"implementer after its first run", ReplaySpec{Ticket: 4, Agent: "implementer", Round: 2}, "only the first implementer run", nil},
		{"agent of no state", ReplaySpec{Ticket: 4, Agent: "refiner", Round: 1}, "no state", nil},
		{"no pull request", ReplaySpec{Ticket: 4, Agent: "reviewer", Round: 1}, "nothing to review", nil},
		{"unknown ticket", ReplaySpec{Ticket: 99, Agent: "reviewer"}, "#99", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := svc.ReplayRequest(ctx, c.spec)
			if err == nil || (c.is != nil && !errors.Is(err, c.is)) || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v", err)
			}
		})
	}
}
