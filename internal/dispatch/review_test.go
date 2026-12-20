package dispatch

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// firstRound is the round of a ticket's first review under the default cap: no previous review.
var firstRound = reviewRound{Round: 1, Cap: DefaultReviewRounds, Mode: modeFull, Reason: reasonNoPrevious, Head: defaultHead}

func featureV3(t *testing.T) workflow.Catalog {
	t.Helper()
	cat, err := workflow.NewCatalog(workflow.Workflow{
		Name: "feature", Version: 3, Board: "Feature", ClosedState: "done",
		States: []workflow.State{
			{ID: "todo", Label: "status/todo", Column: "Todo"},
			{ID: "in-progress", Label: "status/in-progress", Column: "In Progress", OnEnter: &workflow.Hook{Agent: "implementer"}},
			{ID: "in-review", Label: "status/in-review", Column: "In Review", OnEnter: &workflow.Hook{Agent: "reviewer"}},
			{ID: "done", Label: "status/done", Column: "Done"},
		},
		Transitions: []workflow.Transition{
			{From: "todo", To: "in-progress", By: []string{"human"}},
			{From: "in-progress", To: "in-review", By: []string{"agent:implementer", "human"}},
			{From: "in-review", To: "in-progress", By: []string{"agent:reviewer", "human"}},
			{From: "in-review", To: "done", By: []string{"human", "event:pr_merged"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// reviewSetup is ticket #4 on feature@3, starting in In Progress, with an implementer and a reviewer.
func reviewSetup(t *testing.T, runner agent.Runner) (*forge.Memory, *Service, *fakeWork) {
	t.Helper()
	work := &fakeWork{changed: [][]string{{"Makefile"}}}
	mem, svc := workSetup(t, runner, work, nil)
	cfg, err := agent.Load(fsys(map[string]string{
		"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
		"agents/reviewer.yaml":    "name: reviewer\nprompt: p.md\ntools: { allow: [Read] }\ncan: { review: true }\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents = cfg
	svc.States = &StateRunner{Catalog: featureV3(t), Project: project.Config{}, Work: work, Checks: svc.States.Checks}
	ctx := context.Background()
	if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: "workflow/feature@3"}); err != nil {
		t.Fatal(err)
	}
	mem.AddIssue(4, true, "workflow/feature@3", "status/in-progress")
	return mem, svc, work
}

func status(mem *forge.Memory, n int64) string {
	is, _ := mem.GetIssue(context.Background(), n)
	for _, l := range is.Labels {
		if strings.HasPrefix(l, "status/") {
			return l
		}
	}
	return ""
}

func TestReviewSendsBackThenApproves(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "COMMIT: build: add a Makefile (#4)\n\nAdds the targets."},
		{Text: "The `lint` target ignores BASE.\n\nVERDICT: changes"},
		{Text: "COMMIT: build: pass BASE to lint (#4)\n\nAddressed the review."},
		{Text: "Looks right now.\n\nVERDICT: approve"},
	}}
	mem, svc, work := reviewSetup(t, runner)

	if ran, err := svc.RunState(ctx, 4); err != nil || !ran || status(mem, 4) != "status/in-review" {
		t.Fatalf("implementer: %t %v, status %s", ran, err, status(mem, 4))
	}
	pr := mem.Pulls[0]

	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("reviewer: %t %v", ran, err)
	}
	reviews, _ := mem.ListReviews(ctx, pr.Number)
	// Gitea refuses "request changes" on one's own pull request, and the bot opened this one.
	if len(reviews) != 1 || reviews[0].State != forge.ReviewComment || !strings.Contains(reviews[0].Body, "changes requested") ||
		!strings.Contains(reviews[0].Body, "ignores BASE") || !strings.Contains(reviews[0].Body, "round 1 of 3") {
		t.Fatalf("reviews = %+v", reviews)
	}
	if strings.Contains(reviews[0].Body, "VERDICT") {
		t.Error("the verdict line belongs to the engine, not the review text")
	}
	if status(mem, 4) != "status/in-progress" {
		t.Fatalf("after changes requested, status = %s", status(mem, 4))
	}
	if work.branch != pr.Head {
		t.Fatalf("the reviewer must check out the PR branch, got %q", work.branch)
	}

	// The implementer's second round sees the review and pushes to the same pull request.
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("rework: %t %v", ran, err)
	}
	if !strings.Contains(runner.tasks[2], "Feedback on pull request") || !strings.Contains(runner.tasks[2], "ignores BASE") {
		t.Fatalf("rework task misses the review:\n%s", runner.tasks[2])
	}
	if len(mem.Pulls) != 1 || len(work.pushed) != 2 || status(mem, 4) != "status/in-review" {
		t.Fatalf("pulls %d, pushes %v, status %s", len(mem.Pulls), work.pushed, status(mem, 4))
	}

	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("second review: %t %v", ran, err)
	}
	reviews, _ = mem.ListReviews(ctx, pr.Number)
	if last := reviews[len(reviews)-1]; last.State != forge.ReviewComment || !strings.Contains(last.Body, "no blocking issue") {
		t.Fatalf("approval review = %+v", last)
	}
	is, _ := mem.GetIssue(ctx, 4)
	if status(mem, 4) != "status/in-review" || is.HasLabel("ai/working") || is.HasLabel("ai/needs-input") {
		t.Fatalf("after approval: labels %v", is.Labels)
	}
	if ran, _ := svc.RunState(ctx, 4); ran {
		t.Fatal("an approved ticket must not be reviewed again until it re-enters review")
	}
}

func TestReviewFeedbackCutsEachReviewBody(t *testing.T) {
	tests := []struct {
		name    string
		size    int
		wantCut bool
	}{
		{"under the limit is whole", 11000, false},
		{"at the limit is whole", reviewBodyLimit, false},
		{"over the limit is cut", 15000, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: add a Makefile (#4)\n\nAdds the targets."}}}
			mem, svc, _ := reviewSetup(t, runner)
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("implementer: %t %v", ran, err)
			}
			body := strings.Repeat("a", tc.size)
			if err := mem.CreateReview(ctx, mem.Pulls[0].Number, forge.ReviewComment, body); err != nil {
				t.Fatal(err)
			}
			feedback, err := svc.reviewFeedback(ctx, mem.Pulls[0])
			if err != nil {
				t.Fatal(err)
			}
			got := task{feedback}.String()
			if whole := strings.Contains(got, body); whole == tc.wantCut {
				t.Fatalf("whole body present = %t, want %t", whole, !tc.wantCut)
			}
			if tc.wantCut && !strings.Contains(got, strings.Repeat("a", reviewBodyLimit)+" …") {
				t.Error("the body is not cut to the limit")
			}
			if tc.wantCut && strings.Contains(got, strings.Repeat("a", reviewBodyLimit+1)) {
				t.Error("more than the limit was kept")
			}
		})
	}
}

// The review feedback is one thread in time order, reviews and pull request comments mixed, so a cut
// drops the oldest entries, not the latest review (FR-3, AC-7).
func TestReviewFeedbackIsInTimeOrder(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: add a Makefile (#4)\n\nAdds the targets."}}}
	mem, svc, _ := reviewSetup(t, runner)
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("implementer: %t %v", ran, err)
	}
	pr := mem.Pulls[0]
	r1, c1, r2 := strings.Repeat("1", 1000), strings.Repeat("2", 1000), strings.Repeat("3", 1000)
	// The memory forge stamps reviews from its own clock and comments with the real time, so the
	// reviews are given times on either side of the comment.
	comment, err := mem.Comment(ctx, pr.Number, "older comment "+c1)
	if err != nil {
		t.Fatal(err)
	}
	mem.Reviews[pr.Number] = append(mem.Reviews[pr.Number],
		forge.Review{ID: 1, Author: "dev", State: forge.ReviewComment, Body: "older review " + r1, SubmittedAt: comment.CreatedAt.Add(-time.Minute)},
		forge.Review{ID: 2, Author: "dev", State: forge.ReviewComment, Body: "latest review " + r2, SubmittedAt: comment.CreatedAt.Add(time.Minute)},
	)
	feedback, err := svc.reviewFeedback(ctx, pr)
	if err != nil {
		t.Fatal(err)
	}

	uncut := task{feedback}.String()
	i1, i2, i3 := strings.Index(uncut, r1), strings.Index(uncut, c1), strings.Index(uncut, r2)
	if i1 < 0 || i2 < 0 || i3 < 0 || i1 > i2 || i2 > i3 {
		t.Fatalf("want the older review, the older comment, then the latest review, got them at %d, %d, %d:\n%s", i1, i2, i3, uncut)
	}

	limit := len(uncut) - 1500 // room for the newest entry only
	got, cut, err := task{feedback}.fit(limit)
	if err != nil || !cut {
		t.Fatalf("fit: cut %t, %v", cut, err)
	}
	if len(got) > limit {
		t.Errorf("the cut feedback is %d bytes, over %d", len(got), limit)
	}
	if !strings.Contains(got, "latest review "+r2) {
		t.Errorf("the latest review must survive the cut:\n%s", got)
	}
	if strings.Contains(got, c1) || strings.Contains(got, r1) {
		t.Errorf("the older entries must go first:\n%s", got)
	}
}

func TestReviewerGetsTheCheckResults(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "COMMIT: x (#4)\n\nx"},
		{Text: "Fine.\nVERDICT: approve"},
	}}
	mem, svc, _ := reviewSetup(t, runner)
	_, _ = svc.RunState(ctx, 4) // implementer → In Review, checks not configured yet
	svc.States.Project.Checks = []string{"go vet ./...", "go test ./..."}
	svc.States.Checks = func(_ context.Context, _ string, c string) (string, error) {
		if c == "go test ./..." {
			return "--- FAIL: TestX", errors.New("exit status 1")
		}
		return "", nil
	}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran || status(mem, 4) != "status/in-review" {
		t.Fatalf("reviewer: %t %v", ran, err)
	}
	task := runner.tasks[1]
	if !strings.Contains(task, "- `go vet ./...`: passed") || !strings.Contains(task, "- `go test ./...`: **failed**") || !strings.Contains(task, "--- FAIL: TestX") {
		t.Fatalf("review task:\n%s", task)
	}
}

func TestReviewOfAHumansPullRequestRequestsChanges(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "COMMIT: x (#4)\n\nx"},
		{Text: "Missing a test.\nVERDICT: changes"},
	}}
	mem, svc, _ := reviewSetup(t, runner)
	_, _ = svc.RunState(ctx, 4) // implementer → In Review
	mem.Pulls[0].Author = "dev"
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("reviewer: %t %v", ran, err)
	}
	reviews, _ := mem.ListReviews(ctx, mem.Pulls[0].Number)
	if len(reviews) != 1 || reviews[0].State != forge.ReviewRequestChanges || status(mem, 4) != "status/in-progress" {
		t.Fatalf("reviews %+v, status %s", reviews, status(mem, 4))
	}
}

func TestReviewRoundsAreCapped(t *testing.T) {
	ctx := context.Background()
	var replies []agent.Result
	for i := 0; i < DefaultReviewRounds; i++ {
		replies = append(replies, agent.Result{Text: "COMMIT: x (#4)\n\nx"}, agent.Result{Text: "Still wrong.\nVERDICT: changes"})
	}
	runner := &scriptRunner{replies: replies}
	mem, svc, _ := reviewSetup(t, runner)
	for i := 0; i < 2*DefaultReviewRounds; i++ {
		if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
			t.Fatalf("run %d: %t %v", i, ran, err)
		}
	}
	is, _ := mem.GetIssue(ctx, 4)
	if status(mem, 4) != "status/in-review" || !is.HasLabel("ai/needs-input") {
		t.Fatalf("after %d rounds: labels %v", DefaultReviewRounds, is.Labels)
	}
	if c := lastReport(mem, 4); !strings.Contains(c, "review round 3 of 3") || !strings.Contains(c, "/ai fix") {
		t.Fatalf("cap message = %q", c)
	}
	if ran, _ := svc.RunState(ctx, 4); ran {
		t.Fatal("no agent may run once the cap is reached")
	}
}

func TestHumanReviewRequestingChangesSendsTheTicketBack(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "COMMIT: x (#4)\n\nx"},
		{Text: "Fine.\nVERDICT: approve"},
	}}
	mem, svc, _ := reviewSetup(t, runner)
	_, _ = svc.RunState(ctx, 4) // implementer → In Review
	_, _ = svc.RunState(ctx, 4) // reviewer approves
	pr := mem.Pulls[0]

	if moved, err := svc.Rework(ctx, 4); err != nil || moved {
		t.Fatalf("no human review yet: %t %v", moved, err)
	}
	mem.AddReview(pr.Number, "visitor", forge.ReviewRequestChanges, "nope") // not allowed
	mem.AddReview(pr.Number, "ai-bot", forge.ReviewRequestChanges, "bot")   // the harness itself
	if moved, _ := svc.Rework(ctx, 4); moved {
		t.Fatal("only allowed humans can send a ticket back")
	}
	mem.AddReview(pr.Number, "dev", forge.ReviewRequestChanges, "Rename the target to lint-all.")
	if moved, err := svc.Rework(ctx, 4); err != nil || !moved || status(mem, 4) != "status/in-progress" {
		t.Fatalf("Rework = %t, %v, status %s", moved, err, status(mem, 4))
	}
	if c := lastComment(mem, 4); !strings.Contains(c, "@dev requested changes") {
		t.Fatalf("comment = %q", c)
	}
}

func TestFixFromThePullRequest(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "COMMIT: x (#4)\n\nx"},
		{Text: "Fine.\nVERDICT: approve"},
		{Text: "COMMIT: y (#4)\n\ny"},
	}}
	mem, svc, _ := reviewSetup(t, runner)
	_, _ = svc.RunState(ctx, 4)
	_, _ = svc.RunState(ctx, 4)
	pr := mem.Pulls[0]

	mem.AddComment(pr.Number, "dev", "/ai fix also add a help target")
	if n, err := svc.HandleIssue(ctx, pr.Number); err != nil || n != 1 {
		t.Fatalf("HandleIssue on the PR = %d, %v", n, err)
	}
	if status(mem, 4) != "status/in-progress" {
		t.Fatalf("status = %s", status(mem, 4))
	}
	if c := lastComment(mem, pr.Number); !strings.Contains(c, "Sent ticket #4 back to **In Progress**") {
		t.Fatalf("reply = %q", c)
	}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("implementer after fix: %t %v", ran, err)
	}
	if !strings.Contains(runner.tasks[2], "also add a help target") {
		t.Fatalf("the fix instructions must reach the implementer:\n%s", runner.tasks[2])
	}
}

func TestFixOutsideReviewIsExplained(t *testing.T) {
	ctx := context.Background()
	mem, svc, _ := reviewSetup(t, &scriptRunner{})
	labels, _ := mem.ListLabels(ctx)
	for _, l := range labels {
		if l.Name == "status/todo" {
			_ = mem.AddIssueLabels(ctx, 4, []string{l.Name})
		}
	}
	mem.AddComment(4, "dev", "/ai fix now")
	if _, err := svc.HandleIssue(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if c := lastComment(mem, 4); !strings.Contains(c, "is in **Todo**") || status(mem, 4) != "status/todo" {
		t.Fatalf("reply %q, status %s", c, status(mem, 4))
	}
}

func TestReviewWithoutAVerdictFails(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: x (#4)\n\nx"}, {Text: "I have thoughts."}}}
	mem, svc, _ := reviewSetup(t, runner)
	_, _ = svc.RunState(ctx, 4)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	is, _ := mem.GetIssue(ctx, 4)
	if c := lastComment(mem, 4); !strings.Contains(c, "did not end with a VERDICT") || !is.HasLabel("ai/failed") {
		t.Fatalf("comment %q, labels %v", c, is.Labels)
	}
}

// FR-9, AC-6 of #422: under `autonomy: auto`, on a version that publishes the engine's `auto_*`
// moves, a reviewer's approval merges nothing: the pull request stays open and the ticket in review.
func TestReviewApprovalUnderAutoMergesNothing(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "COMMIT: build: add a Makefile (#4)\n\nAdds the targets."},
		{Text: "Fine.\n\nVERDICT: approve"},
	}}
	mem, svc, _ := reviewSetup(t, runner)
	w, _ := featureV3(t).Get(workflow.Ref{Name: "feature", Version: 3})
	w.Transitions = append(w.Transitions, workflow.Transition{From: "todo", To: "in-progress", By: []string{workflow.EventActor(workflow.EventAutoStarted)}})
	cat, err := workflow.NewCatalog(w)
	if err != nil {
		t.Fatal(err)
	}
	svc.States.Catalog = cat
	svc.States.Project = project.Config{Autonomy: project.AutonomyAuto}

	if ran, err := svc.RunState(ctx, 4); err != nil || !ran || status(mem, 4) != "status/in-review" {
		t.Fatalf("implementer: %t %v, status %s", ran, err, status(mem, 4))
	}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("reviewer: %t %v", ran, err)
	}
	if len(mem.Pulls) != 1 {
		t.Fatalf("pulls = %+v", mem.Pulls)
	}
	if pr := mem.Pulls[0]; !pr.Open || pr.Merged {
		t.Errorf("after the approval, the pull request is open %t, merged %t; want open and not merged", pr.Open, pr.Merged)
	}
	is, _ := mem.GetIssue(ctx, 4)
	if status(mem, 4) != "status/in-review" || !is.Open {
		t.Errorf("after the approval, status %s, open %t; want status/in-review, open", status(mem, 4), is.Open)
	}
	for _, n := range []int64{4, mem.Pulls[0].Number} {
		for _, c := range mem.Comments[n] {
			if strings.Contains(c, "ai-harness:auto-move") {
				t.Errorf("an engine move was announced on #%d:\n%s", n, c)
			}
		}
	}
	if len(svc.opened) != 0 {
		t.Errorf("the approval queued %v", svc.opened)
	}
}

func TestReviewWithoutAPullRequestIsNotAFailure(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "Fine.\nVERDICT: approve"}}}
	mem, svc, _ := reviewSetup(t, runner)
	// A human moves the ticket to In Review by hand: no pull request exists.
	mem.AddIssue(4, true, "workflow/feature@3", "status/in-review")

	if ran, err := svc.RunState(ctx, 4); err != nil || ran {
		t.Fatalf("no pull request: ran %t, err %v", ran, err)
	}
	is, _ := mem.GetIssue(ctx, 4)
	if c := lastComment(mem, 4); !strings.Contains(c, "nothing to review") || !strings.Contains(c, "Closes #4") || is.HasLabel("ai/failed") || is.HasLabel("ai/working") {
		t.Fatalf("comment %q, labels %v", c, is.Labels)
	}
	before, _ := mem.ListComments(ctx, 4)
	if ran, _ := svc.RunState(ctx, 4); ran {
		t.Fatal("the reviewer must not start without a pull request")
	}
	if after, _ := mem.ListComments(ctx, 4); len(after) != len(before) {
		t.Fatal("the notice must be posted once")
	}

	// The pull request appears; nothing starts by itself, `/ai retry` does.
	if _, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "x", Head: "ai/4-x", Base: "main", Body: "Closes #4"}); err != nil {
		t.Fatal(err)
	}
	if ran, _ := svc.RunState(ctx, 4); ran {
		t.Fatal("only /ai retry starts the reviewer")
	}
	mem.AddComment(4, "dev", "/ai retry")
	if _, err := svc.HandleIssue(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("retry: ran %t, err %v", ran, err)
	}
	if reviews, _ := mem.ListReviews(ctx, mem.Pulls[0].Number); len(reviews) != 1 {
		t.Fatalf("reviews = %+v", reviews)
	}
}

func TestLinkedIssue(t *testing.T) {
	for _, tc := range []struct {
		pr   forge.PullRequest
		want int64
		ok   bool
	}{
		{forge.PullRequest{Head: "ai/4-create-a-makefile"}, 4, true},
		{forge.PullRequest{Head: "ai/12"}, 12, true},
		{forge.PullRequest{Head: "feat/x", Body: "Some text.\n\nCloses #7"}, 7, true},
		{forge.PullRequest{Head: "feat/x", Body: "fixes #8"}, 8, true},
		{forge.PullRequest{Head: "ai/x-4", Body: "no link"}, 0, false},
	} {
		got, ok := LinkedIssue(tc.pr)
		if got != tc.want || ok != tc.ok {
			t.Errorf("LinkedIssue(%+v) = %d, %t", tc.pr, got, ok)
		}
	}
}
