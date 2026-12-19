package dispatch

import (
	"context"
	"errors"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// askOnPull sets up ticket 7 and a pull request on it, posts `/ai ask` there and handles it.
func askOnPull(t *testing.T, runner agent.Runner, work *fakeWork, pr forge.PullRequest) (*forge.Memory, *Service, int64) {
	t.Helper()
	mem, svc := setup(t, runner)
	svc.Work = work
	made, err := mem.CreatePullRequest(context.Background(), pr)
	if err != nil {
		t.Fatal(err)
	}
	mem.AddComment(7, "dev", "The implementer's report: used a map because the order does not matter.")
	mem.AddComment(made.Number, "dev", "/ai ask why a map?")
	if _, err := svc.HandleIssue(context.Background(), made.Number); err != nil {
		t.Fatal(err)
	}
	return mem, svc, made.Number
}

func TestAskOnPullRequest(t *testing.T) {
	linked := forge.PullRequest{Head: "ai/7-thing", Base: "main", Title: "Add the thing", Body: "Adds the thing."}
	tests := []struct {
		name      string
		pr        forge.PullRequest
		resumed   bool
		want      []string
		notWant   []string
		wantReady bool
	}{
		{
			name: "linked ticket and branch", pr: linked, resumed: true, wantReady: true,
			want: []string{
				"pull request #900", "Add the thing", "`ai/7-thing` into `main`", "Adds the thing.",
				"git diff origin/main...HEAD", "git log origin/main..HEAD",
				"Linked ticket #7: issue 7", "Discussion of ticket #7", "used a map because the order does not matter",
				"why a map?",
			},
			notWant: []string{"not available", "No ticket is linked", "could not be read"},
		},
		{
			name: "closes line links the ticket", resumed: true, wantReady: true,
			pr:   forge.PullRequest{Head: "feature", Base: "main", Title: "T", Body: "Closes #7"},
			want: []string{"Linked ticket #7", "used a map"},
		},
		{
			name: "no linked ticket", resumed: true, wantReady: true,
			pr:      forge.PullRequest{Head: "feature", Base: "main", Title: "T", Body: "no link"},
			want:    []string{"No ticket is linked to this pull request", "git diff origin/main...HEAD"},
			notWant: []string{"Linked ticket #"},
		},
		{
			name: "ticket cannot be read", resumed: true, wantReady: true,
			pr:      forge.PullRequest{Head: "ai/99-gone", Base: "main", Title: "T"},
			want:    []string{"The linked ticket #99 could not be read"},
			notWant: []string{"Discussion of ticket"},
		},
		{
			name: "branch cannot be fetched", pr: linked, resumed: false,
			want:    []string{"The code of the change is not available", "`ai/7-thing` could not be fetched", "used a map"},
			notWant: []string{"git diff origin/main...HEAD"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeRunner{res: agent.Result{Text: "Because of the report.", Turns: 3}}
			work := &fakeWork{resumed: tc.resumed}
			mem, _, number := askOnPull(t, runner, work, tc.pr)

			if len(runner.calls) != 1 {
				t.Fatalf("runner calls = %d", len(runner.calls))
			}
			task := runner.calls[0].Task
			for _, w := range tc.want {
				if !strings.Contains(task, w) {
					t.Errorf("task misses %q:\n%s", w, task)
				}
			}
			for _, w := range tc.notWant {
				if strings.Contains(task, w) {
					t.Errorf("task holds %q:\n%s", w, task)
				}
			}
			if work.branch != tc.pr.Head || work.base != "main" {
				t.Errorf("checked out %q from %q", work.branch, work.base)
			}
			if work.discards != 1 {
				t.Errorf("discards = %d, want 1", work.discards)
			}
			reply := mem.Comments[number][1]
			for _, w := range []string{"Because of the report.", "assistant · ", "3 turns", Marker(number*1000 + 1)} {
				if !strings.Contains(reply, w) {
					t.Errorf("reply %q misses %q", reply, w)
				}
			}
		})
	}
}

func TestAskOnPullRequestFailedRunDiscards(t *testing.T) {
	runner := &fakeRunner{err: errors.New("boom")}
	work := &fakeWork{resumed: true}
	mem, _, number := askOnPull(t, runner, work, forge.PullRequest{Head: "ai/7-x", Base: "main", Title: "T"})
	if work.discards != 1 {
		t.Errorf("discards = %d, want 1", work.discards)
	}
	if reply := mem.Comments[number][1]; !strings.Contains(reply, "could not answer: boom") {
		t.Errorf("reply = %q", reply)
	}
}

func TestAskOnPullRequestFollowUp(t *testing.T) {
	ctx := context.Background()
	runner := &fakeRunner{res: agent.Result{Text: "A map, as recorded."}}
	work := &fakeWork{resumed: true}
	mem, svc, number := askOnPull(t, runner, work, forge.PullRequest{Head: "ai/7-x", Base: "main", Title: "T"})
	mem.AddComment(number, "dev", "/ai ask and the order?")
	if _, err := svc.HandleIssue(ctx, number); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 2 {
		t.Fatalf("runner calls = %d", len(runner.calls))
	}
	task := runner.calls[1].Task
	for _, w := range []string{"Earlier comments of the pull request conversation", "why a map?", "A map, as recorded.", "and the order?"} {
		if !strings.Contains(task, w) {
			t.Errorf("task misses %q:\n%s", w, task)
		}
	}
	if strings.Count(task, "and the order?") != 1 {
		t.Errorf("the command is also listed as an earlier comment:\n%s", task)
	}
}

func TestAskOnMergedPullRequestIsAnsweredAsAnIssue(t *testing.T) {
	ctx := context.Background()
	runner := &fakeRunner{res: agent.Result{Text: "ok"}}
	mem, svc := setup(t, runner)
	work := &fakeWork{resumed: true}
	svc.Work = work
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/7-x", Base: "main", Title: "T"})
	if err != nil {
		t.Fatal(err)
	}
	mem.Pulls[0].Open, mem.Pulls[0].Merged = false, true
	mem.AddComment(pr.Number, "dev", "/ai ask what happened?")
	if _, err := svc.HandleIssue(ctx, pr.Number); err != nil {
		t.Fatal(err)
	}
	is, _ := mem.GetIssue(ctx, pr.Number)
	cmd := Command{CommentID: pr.Number*1000 + 1, Author: "dev", Args: "what happened?"}
	if want := AskTask("o/r", is, []forge.Comment{{ID: cmd.CommentID}}, cmd).String(); withoutLimits(runner.calls[0].Task) != want {
		t.Errorf("task = %q, want the issue task %q", runner.calls[0].Task, want)
	}
	if work.branch != "" || work.discards != 0 {
		t.Errorf("workspace touched: branch %q, discards %d", work.branch, work.discards)
	}
}

func TestAskOnIssueTouchesNoBranch(t *testing.T) {
	ctx := context.Background()
	runner := &fakeRunner{res: agent.Result{Text: "ok"}}
	mem, svc := setup(t, runner)
	work := &fakeWork{}
	svc.Work = work
	mem.AddComment(7, "dev", "/ai ask anything?")
	if _, err := svc.HandleIssue(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if work.branch != "" || work.discards != 0 || strings.Contains(runner.calls[0].Task, "pull request") {
		t.Errorf("issue ask used the pull request path: branch %q, discards %d, task %q", work.branch, work.discards, runner.calls[0].Task)
	}
}

func TestAskPullTaskLimitsTheTicketDiscussion(t *testing.T) {
	big := strings.Repeat("x", commentLimit)
	var comments []forge.Comment
	for i := 1; i <= 6; i++ {
		comments = append(comments, forge.Comment{ID: int64(i), Author: "dev", Body: big})
	}
	pa := pullAsk{PR: forge.PullRequest{Number: 9, Head: "h", Base: "main"}, Ticket: forge.Issue{Number: 7, Title: "t"}, Discussion: comments, CodeReady: true}
	task := AskPullTask("o/r", pa, nil, Command{CommentID: 99, Author: "dev", Args: "q?"}).String()
	if !strings.Contains(task, "oldest comments are left out") {
		t.Errorf("task does not say comments were left out")
	}
}
