package dispatch

import (
	"context"
	"errors"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// The two-round pull request of #541: round 1 handed over D1 for F in the description, round 2 D2 for
// F in a comment.
const (
	reviewCIFile = ".gitea/workflows/ci.yaml"
	reviewCIOld  = "diff --git a/.gitea/workflows/ci.yaml b/.gitea/workflows/ci.yaml\nindex 1111111111111111111111111111111111111111..2222222222222222222222222222222222222222 100644\n--- a/.gitea/workflows/ci.yaml\n+++ b/.gitea/workflows/ci.yaml\n@@ -1 +1,2 @@\n on: push\n+round1\n"
	reviewCINew  = "diff --git a/.gitea/workflows/ci.yaml b/.gitea/workflows/ci.yaml\nindex 1111111111111111111111111111111111111111..3333333333333333333333333333333333333333 100644\n--- a/.gitea/workflows/ci.yaml\n+++ b/.gitea/workflows/ci.yaml\n@@ -1 +1,2 @@\n on: push\n+round2\n"
)

func reviewCIHandoff(patch string) string {
	return ciSection(ciChanges{reviewCIFile: patch}, "The agent changed", "in this pull request")
}

// TestReviewTaskCIHandoffs checks the reviewer's CI-handoff section (#541): the current handoffs with
// their patches and branch status, and the replaced ones, read from the handoffs alone.
func TestReviewTaskCIHandoffs(t *testing.T) {
	const heading = "## CI handoffs"
	d1, d2 := cihandoff.Digest(reviewCIOld), cihandoff.Digest(reviewCINew)
	notInDiff := "The patches listed here are not in the diff you review, except those given as \"already on the branch\""
	replacedNote := "A patch shown elsewhere, the description included, and named below as replaced is not the current change"
	tests := []struct {
		name        string
		description string // handoff appended to the description
		comment     string // handoff posted by the harness on the pull request
		headFiles   map[string]string
		headErr     error
		want        []string
		notWant     []string
	}{
		{name: "AC-1, AC-2, AC-18: round 2's handoff is current, round 1's is replaced",
			description: reviewCIHandoff(reviewCIOld), comment: reviewCIHandoff(reviewCINew),
			want: []string{heading, notInDiff, replacedNote,
				"- `" + d2 + "`, in [a comment](", ": current for `" + reviewCIFile + "`; its patch is under \"Current CI patches\".",
				"## Current CI patches", "### `" + d2 + "`, in [a comment](", "+round2\n",
				"- `" + d1 + "`, in the description: replaced for `" + reviewCIFile + "` by `" + d2 + "`, in [a comment]("},
			notWant: []string{"### `" + d1 + "`"}},
		{name: "AC-4: no handoff, no section", notWant: []string{heading, "## Current CI patches"}},
		{name: "AC-4: an applied handoff only, no section",
			description: cihandoff.AppliedText(reviewCIHandoff(reviewCIOld), strings.Index(reviewCIHandoff(reviewCIOld), cihandoff.DetailsOpen), d1, "abc123", "dev"),
			notWant:     []string{heading}},
		{name: "AC-21: a description without its handoff names nothing from it",
			comment: reviewCIHandoff(reviewCINew),
			want:    []string{heading, "- `" + d2 + "`, in [a comment]("},
			notWant: []string{"in the description:", "Replaced handoffs"}},
		{name: "AC-23: the branch holds round 2's change",
			description: reviewCIHandoff(reviewCIOld), comment: reviewCIHandoff(reviewCINew),
			headFiles: map[string]string{reviewCIFile: "on: push\nround2\n"},
			want:      []string{"current for `" + reviewCIFile + "`; already on the branch: the checked-out commit holds its change, so it is in the diff."},
			notWant:   []string{"## Current CI patches"}},
		{name: "AC-24: the branch cannot be read",
			description: reviewCIHandoff(reviewCIOld), comment: reviewCIHandoff(reviewCINew),
			headErr: errors.New("boom"),
			want:    []string{"the engine could not check whether the branch holds it", "### `" + d2 + "`", "+round2\n"},
			notWant: []string{"already on the branch:"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{replies: []agent.Result{
				{Text: "COMMIT: feat: x (#4)\n\nDone."},
				{Text: "Fine.\n\nVERDICT: approve"},
			}}
			mem, svc, work := reviewSetup(t, runner)
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("implementer: %t %v", ran, err)
			}
			pr := &mem.Pulls[0]
			if err := mem.EditPullRequestBody(ctx, pr.Number, pr.Body+"\n\n"+tt.description); err != nil {
				t.Fatal(err)
			}
			if tt.comment != "" {
				if _, err := mem.Comment(ctx, pr.Number, tt.comment); err != nil {
					t.Fatal(err)
				}
			}
			work.headFiles, work.headFileErr = tt.headFiles, tt.headErr
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("the review must run: %t %v", ran, err)
			}
			task := runner.tasks[1]
			for _, w := range tt.want {
				if !strings.Contains(task, w) {
					t.Errorf("the review task lacks %q:\n%s", w, task)
				}
			}
			for _, w := range tt.notWant {
				if strings.Contains(task, w) {
					t.Errorf("the review task holds %q:\n%s", w, task)
				}
			}
			if is, _ := mem.GetIssue(ctx, pr.Number); !strings.Contains(is.Body, tt.description) {
				t.Errorf("a review round edited the description (AC-18):\n%s", is.Body)
			}
		})
	}
}

// ticketAsOf is asOf for the ticket's comments only: the pull request's comments, whose ids the memory
// forge counts apart, are read as they are.
type ticketAsOf struct {
	asOf
	ticket int64
}

func (f ticketAsOf) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	if n != f.ticket {
		return f.Memory.ListComments(ctx, n)
	}
	return f.asOf.ListComments(ctx, n)
}

// AC-3: a replay of the review round builds the same CI-handoff section as the round.
func TestReplayKeepsTheCIHandoffSection(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "COMMIT: feat: x (#4)\n\nDone."},
		{Text: "Fine.\n\nVERDICT: changes"},
	}}
	mem, svc, _ := reviewSetup(t, runner)
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("implementer: %t %v", ran, err)
	}
	pr := &mem.Pulls[0]
	if err := mem.EditPullRequestBody(ctx, pr.Number, nextactions.Strip(pr.Body)+"\n\n"+strings.TrimSpace(reviewCIHandoff(reviewCIOld))); err != nil {
		t.Fatal(err)
	}
	if _, err := mem.Comment(ctx, pr.Number, reviewCIHandoff(reviewCINew)); err != nil {
		t.Fatal(err)
	}
	before := ticketAsOf{asOf: asOf{Memory: mem, lastComment: lastCommentID(t, mem, 4)}, ticket: 4}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("reviewer: %t %v", ran, err)
	}
	real := runner.tasks[1]
	if !strings.Contains(real, "## CI handoffs") {
		t.Fatalf("the round's task has no CI-handoff section:\n%s", real)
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
}

// The patches are a clipped part, cut after the description and before the design, so many large
// patches cannot keep a review from starting; the index is fixed.
func TestCIHandoffPartsRanks(t *testing.T) {
	if rankDescription >= rankHandoffPatches || rankHandoffPatches >= rankDesign {
		t.Errorf("rankHandoffPatches = %d, want between %d and %d", rankHandoffPatches, rankDescription, rankDesign)
	}
}
