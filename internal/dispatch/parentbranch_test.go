package dispatch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// featureV7 is feature@7 as far as the engine needs it: a split ticket moves from Split to In Review.
func featureV7(t *testing.T) workflow.Catalog {
	t.Helper()
	cat, err := workflow.NewCatalog(workflow.Workflow{
		Name: "feature", Version: 7, Board: "Feature", ClosedState: "done", SplitState: "split",
		States: []workflow.State{
			{ID: "refinement", Label: "status/refinement", Column: "Refinement", OnEnter: &workflow.Hook{Agent: "refiner"}},
			{ID: "todo", Label: "status/todo", Column: "Todo"},
			{ID: "in-progress", Label: "status/in-progress", Column: "In Progress", OnEnter: &workflow.Hook{Agent: "implementer"}},
			{ID: "in-review", Label: "status/in-review", Column: "In Review", OnEnter: &workflow.Hook{Agent: "reviewer"}},
			{ID: "split", Label: "status/split", Column: "Split"},
			{ID: "done", Label: "status/done", Column: "Done"},
		},
		Transitions: []workflow.Transition{
			{From: "refinement", To: "todo", By: []string{"human"}},
			{From: "todo", To: "in-progress", By: []string{"human"}},
			{From: "in-progress", To: "in-review", By: []string{"agent:implementer", "human"}},
			{From: "in-review", To: "in-progress", By: []string{"agent:reviewer", "human"}},
			{From: "in-review", To: "done", By: []string{"human", "event:pr_merged"}},
			{From: "refinement", To: "split", By: []string{"event:split_approved"}},
			{From: "split", To: "in-review", By: []string{"event:parts_done"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

const parentBranchOf5 = "feature/5-issue-5"

// v7Setup is ticket #5 on feature@7 in the given state, with a refiner, an implementer and a reviewer.
func v7Setup(t *testing.T, runner agent.Runner, status string, work *fakeWork) (*forge.Memory, *Service) {
	t.Helper()
	mem, svc := setup(t, runner)
	cfg, err := agent.Load(fsys(map[string]string{
		"agents/refiner.yaml":     "name: refiner\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, refine: true }\n",
		"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
		"agents/reviewer.yaml":    "name: reviewer\nprompt: p.md\ntools: { allow: [Read] }\ncan: { review: true }\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents = cfg
	svc.AllowedUsers = []string{"dev"}
	svc.States = &StateRunner{Catalog: featureV7(t), Project: project.Config{}, Work: work,
		Checks: func(context.Context, string, string) (string, error) { return "ok", nil }}
	ctx := context.Background()
	for _, name := range []string{"status/refinement", "status/todo", "status/in-progress", "status/in-review", "status/split", "status/done", "workflow/feature@7"} {
		if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	mem.AddIssue(5, true, "workflow/feature@7", status)
	if err := mem.EditIssueBody(ctx, 5, splitBody2()); err != nil {
		t.Fatal(err)
	}
	return mem, svc
}

// splitParent makes #5 a split parent: its branch is recorded and holds a plan, with a draft pull request.
func splitParent(t *testing.T, mem *forge.Memory, branch string) forge.PullRequest {
	t.Helper()
	ctx := context.Background()
	if _, err := mem.Comment(ctx, 5, "recorded\n\n"+strings.Replace(strings.Replace(parentBranchMarker, "%d", "5", 1), "%s", branch, 1)); err != nil {
		t.Fatal(err)
	}
	if err := mem.CreateBranch(ctx, "main", branch, "chore: plan the split of #5", map[string]string{PlanPath(5): "plan", "README.md": "readme"}); err != nil {
		t.Fatal(err)
	}
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: branch, Base: "main", Title: "feature", Body: "Closes #5", Draft: true})
	if err != nil {
		t.Fatal(err)
	}
	return pr
}

func TestApproveMakesTheParentBranchAndItsDraftPullRequest(t *testing.T) {
	ctx := context.Background()
	mem, svc := v7Setup(t, &scriptRunner{}, "status/refinement", &fakeWork{})
	withDesign := insertDesign(splitBody2(), renderDesign(designDoc("v1", noOptions, oneDecision, allCovered)))
	if err := mem.EditIssueBody(ctx, 5, withDesign); err != nil {
		t.Fatal(err)
	}

	reply := command(t, mem, svc, "/ai approve")

	plan, ok := mem.Files[parentBranchOf5][PlanPath(5)]
	if !ok {
		t.Fatalf("the parent branch holds no plan: %v", mem.Files[parentBranchOf5])
	}
	for _, want := range []string{"# Plan of #5: issue 5", "(parent)", "## Technical design", "**TD-1**", "- Export <open> cards", "- Schedule the export"} {
		if !strings.Contains(plan, want) {
			t.Errorf("the plan misses %q:\n%s", want, plan)
		}
	}
	if len(mem.Commits[parentBranchOf5]) != 1 {
		t.Errorf("commits = %q, want the plan's only", mem.Commits[parentBranchOf5])
	}
	pr, err := mem.FindPullRequest(ctx, parentBranchOf5)
	if err != nil || !pr.Draft || pr.Base != "main" || !strings.HasPrefix(pr.Body, "Closes #5") || !strings.Contains(pr.Body, "- Schedule the export") {
		t.Fatalf("pull request = %+v, %v", pr, err)
	}
	for _, want := range []string{"`" + parentBranchOf5 + "`", pr.URL, "split into 2 tickets", "or here to start at once every part still in **Todo** that no open issue blocks"} {
		if !strings.Contains(reply, want) {
			t.Errorf("the reply misses %q:\n%s", want, reply)
		}
	}
	if len(parts(t, mem)) != 2 || status(mem, 5) != "status/split" {
		t.Errorf("parts %v, status %s", parts(t, mem), status(mem, 5))
	}
}

func TestApproveParentBranchName(t *testing.T) {
	tests := []struct {
		title, want string
	}{
		{"issue 5", "feature/5-issue-5"},
		{"Export the board: CSV & JSON!", "feature/5-export-the-board-csv-json"},
		{"!!! ???", "feature/5"},
	}
	for _, tt := range tests {
		t.Run(tt.title, func(t *testing.T) {
			mem, svc := v7Setup(t, &scriptRunner{}, "status/refinement", &fakeWork{})
			mem.SetTitle(5, tt.title)

			command(t, mem, svc, "/ai approve")

			if _, ok := mem.Files[tt.want]; !ok {
				t.Fatalf("no branch %s; branches %v", tt.want, mem.Files)
			}
		})
	}
}

func TestApproveStopsBeforeAnyPart(t *testing.T) {
	tests := []struct {
		name  string
		setup func(mem *forge.Memory)
		want  string
	}{
		{"a refused push", func(mem *forge.Memory) { mem.BranchErr = errors.New("protected branch: push refused") }, "push refused"},
		{"a branch that is not ours", func(mem *forge.Memory) { mem.SetFile(parentBranchOf5, "other.txt", "x") }, "holds no plan for #5"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc := v7Setup(t, &scriptRunner{}, "status/refinement", &fakeWork{})
			tt.setup(mem)

			reply := command(t, mem, svc, "/ai approve")

			if !strings.Contains(reply, "Not approved") || !strings.Contains(reply, tt.want) || !strings.Contains(reply, "**Refinement**") {
				t.Errorf("reply = %s", reply)
			}
			if len(parts(t, mem)) != 0 || status(mem, 5) != "status/refinement" || len(mem.Pulls) != 0 {
				t.Errorf("parts %v, status %s, pulls %v: nothing may be created", parts(t, mem), status(mem, 5), mem.Pulls)
			}
		})
	}
}

func TestApproveGoesOnWhereAnEarlierApprovalStopped(t *testing.T) {
	ctx := context.Background()
	mem, svc := v7Setup(t, &scriptRunner{}, "status/refinement", &fakeWork{})
	// An earlier approval recorded the branch under the old title and made it with its plan, then
	// failed before the pull request and the parts.
	old := "feature/5-old-title"
	if _, err := mem.Comment(ctx, 5, "recorded\n\n"+strings.Replace(strings.Replace(parentBranchMarker, "%d", "5", 1), "%s", old, 1)); err != nil {
		t.Fatal(err)
	}
	if err := mem.CreateBranch(ctx, "main", old, "plan", map[string]string{PlanPath(5): "old plan"}); err != nil {
		t.Fatal(err)
	}

	command(t, mem, svc, "/ai approve")

	if _, ok := mem.Files[parentBranchOf5]; ok {
		t.Error("a second branch was made under the new title")
	}
	if len(mem.Commits[old]) != 1 || mem.Files[old][PlanPath(5)] != "old plan" {
		t.Errorf("the branch and its plan are reused: commits %q, plan %q", mem.Commits[old], mem.Files[old][PlanPath(5)])
	}
	if pr, err := mem.FindPullRequest(ctx, old); err != nil || !pr.Draft {
		t.Errorf("the pull request is opened on the old branch: %+v, %v", pr, err)
	}
	if len(parts(t, mem)) != 2 || len(mem.Pulls) != 1 {
		t.Errorf("parts %v, pulls %d", parts(t, mem), len(mem.Pulls))
	}
}

func TestApproveOnFeature6MakesNoBranch(t *testing.T) {
	mem, svc := designSetup(t, &scriptRunner{}, "status/architecture")
	withDesignBlock(t, mem, twoParts, designDoc("agreed", twoOptions, oneDecision, uncovered))

	command(t, mem, svc, "/ai approve")

	if len(mem.Commits) != 0 || len(mem.Pulls) != 0 || len(parts(t, mem)) != 2 {
		t.Errorf("commits %v, pulls %v, parts %d", mem.Commits, mem.Pulls, len(parts(t, mem)))
	}
}

func TestApproveAPartThatIsSplitAgainBranchesFromItsParentBranch(t *testing.T) {
	ctx := context.Background()
	mem, svc := v7Setup(t, &scriptRunner{}, "status/refinement", &fakeWork{})
	splitParent(t, mem, parentBranchOf5) // #5 is the grandparent
	mem.AddIssue(6, true, "workflow/feature@7", "status/refinement")
	mem.LinkPart(6, 5)
	if err := mem.EditIssueBody(ctx, 6, splitBody2()); err != nil {
		t.Fatal(err)
	}
	mem.AddComment(6, "dev", "/ai approve")

	if _, err := svc.HandleIssue(ctx, 6); err != nil {
		t.Fatal(err)
	}

	own := "feature/6-issue-6"
	pr, err := mem.FindPullRequest(ctx, own)
	if err != nil || pr.Base != parentBranchOf5 || !pr.Draft || !strings.HasPrefix(pr.Body, "Closes #6") {
		t.Fatalf("pull request = %+v, %v", pr, err)
	}
	if _, ok := mem.Files[own]["README.md"]; !ok {
		t.Errorf("the branch starts from its parent's branch: %v", mem.Files[own])
	}
}

func TestAPartWorksOnTheParentBranch(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: feat: export (#6)\n\nExports."}}}
	work := &fakeWork{changed: [][]string{{"x.go"}}, resumed: true}
	mem, svc := v7Setup(t, runner, "status/split", work)
	splitParent(t, mem, parentBranchOf5)
	mem.SetTitle(5, "A new title") // does not rename the branch
	mem.AddIssue(6, true, "workflow/feature@7", "status/in-progress")
	mem.LinkPart(6, 5)

	if ran, err := svc.RunState(ctx, 6); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}

	if work.branch != "ai/6-issue-6" || work.base != parentBranchOf5 {
		t.Errorf("branch %q from %q, want it from %q", work.branch, work.base, parentBranchOf5)
	}
	if len(work.merged) != 1 || work.merged[0] != parentBranchOf5 {
		t.Errorf("merged %v: the parent branch is merged in, not the trunk", work.merged)
	}
	pr, err := mem.FindPullRequest(ctx, "ai/6-issue-6")
	if err != nil || pr.Base != parentBranchOf5 {
		t.Fatalf("pull request = %+v, %v", pr, err)
	}
}

func TestAPartFailsWhenItsParentBranchIsGone(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{changed: [][]string{{"x.go"}}}
	mem, svc := v7Setup(t, &scriptRunner{}, "status/split", work)
	splitParent(t, mem, parentBranchOf5)
	mem.RemoveBranch(parentBranchOf5)
	mem.AddIssue(6, true, "workflow/feature@7", "status/in-progress")
	mem.LinkPart(6, 5)

	if _, err := svc.RunState(ctx, 6); err != nil {
		t.Fatal(err)
	}

	report := lastComment(mem, 6)
	if !strings.Contains(report, "`"+parentBranchOf5+"` of #5 is missing") || !strings.Contains(report, "/ai retry") {
		t.Errorf("report = %s", report)
	}
	if is, _ := mem.GetIssue(ctx, 6); !is.HasLabel("ai/failed") || work.branch != "" || len(mem.Pulls) != 1 {
		t.Errorf("labels %v, branch %q, pulls %d", is.Labels, work.branch, len(mem.Pulls))
	}
}

func TestAPartOfAFeature6SplitTargetsTheTrunk(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: feat: export (#4)\n\nExports." + coverageOfRefined}}}
	work := &fakeWork{changed: [][]string{{"x.go"}}}
	mem, svc := workSetup(t, runner, work, nil)
	mem.LinkPart(4, 7)

	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}

	if work.base != "main" || len(mem.Pulls) != 1 || mem.Pulls[0].Base != "main" {
		t.Errorf("base %q, pulls %+v", work.base, mem.Pulls)
	}
}

func TestTheParentReworkPushesToTheParentBranch(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: fix: address the review (#5)\n\nFixed." + coverageOfRefined}}}
	work := &fakeWork{changed: [][]string{{"x.go"}}, resumed: true}
	mem, svc := v7Setup(t, runner, "status/in-progress", work)
	pr := splitParent(t, mem, parentBranchOf5)
	if err := mem.MarkPullRequestReady(ctx, pr.Number); err != nil {
		t.Fatal(err)
	}

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}

	if work.branch != parentBranchOf5 || work.base != "main" || len(work.pushed) != 1 || work.pushed[0] != parentBranchOf5 {
		t.Errorf("branch %q from %q, pushed %v", work.branch, work.base, work.pushed)
	}
	if len(mem.Pulls) != 1 || status(mem, 5) != "status/in-review" {
		t.Errorf("pulls %d, status %s: the work goes to the same pull request", len(mem.Pulls), status(mem, 5))
	}
}

func TestTheReviewerChecksTheWholeFeature(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "Fine.\n\nVERDICT: approve"}}}
	work := &fakeWork{}
	mem, svc := v7Setup(t, runner, "status/in-review", work)
	splitParent(t, mem, parentBranchOf5)
	if err := mem.EditIssueBody(ctx, 5, insertDesign(splitBody2(), renderDesign(designDoc("v1", noOptions, oneDecision, allCovered)))); err != nil {
		t.Fatal(err)
	}

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}

	task := runner.tasks[0]
	for _, want := range []string{"branch `" + parentBranchOf5 + "` into `main`", "git diff origin/main...HEAD", "**TD-1**", "The whole feature", "every functional and non-functional requirement"} {
		if !strings.Contains(task, want) {
			t.Errorf("the review task misses %q:\n%s", want, task)
		}
	}
	if work.branch != parentBranchOf5 || work.base != "main" {
		t.Errorf("checked out %q against %q", work.branch, work.base)
	}
}

// v7PartsDone is #5 on feature@7 in Split, with its parent branch, plan and draft pull request.
func v7PartsDone(t *testing.T) (*forge.Memory, PartsDone, forge.PullRequest) {
	t.Helper()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	for _, name := range []string{"status/refinement", "status/split", "status/in-review", "status/done", "workflow/feature@7"} {
		if _, err := mem.EnsureLabel(context.Background(), forge.LabelSpec{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	mem.AddIssue(5, true, "workflow/feature@7", "status/split")
	pr := splitParent(t, mem, parentBranchOf5)
	addPart(t, mem, 6, 5, true)
	addPart(t, mem, 7, 5, true)
	pd := PartsDone{T: mem, Catalog: featureV7(t), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	return mem, pd, pr
}

func prOf(t *testing.T, mem *forge.Memory, number int64) forge.PullRequest {
	t.Helper()
	for _, pr := range mem.Pulls {
		if pr.Number == number {
			return pr
		}
	}
	t.Fatalf("no pull request #%d", number)
	return forge.PullRequest{}
}

func TestTheLastPartMovesTheParentToReview(t *testing.T) {
	mem, pd, pr := v7PartsDone(t)
	mergePull(mem, 901, 6)
	mergePull(mem, 902, 7)

	if err := closePart(t, mem, pd, 6); err != nil {
		t.Fatal(err)
	}
	if open, label := state(t, mem, 5); !open || label != "status/split" || !prOf(t, mem, pr.Number).Draft {
		t.Fatalf("one part is open: parent open %t in %s", open, label)
	}
	if err := closePart(t, mem, pd, 7); err != nil {
		t.Fatal(err)
	}

	if _, ok := mem.Files[parentBranchOf5][PlanPath(5)]; ok {
		t.Error("the plan is still on the parent branch")
	}
	if mem.Files[parentBranchOf5]["README.md"] != "readme" {
		t.Error("the rest of the parent branch changed")
	}
	if got := prOf(t, mem, pr.Number); got.Draft || !got.Open {
		t.Errorf("pull request = %+v, want open and ready", got)
	}
	if open, label := state(t, mem, 5); !open || label != "status/in-review" {
		t.Errorf("parent open %t in %s, want open in In Review", open, label)
	}
	// The one comment of the engine besides the recorded branch lists the parts and links the pull request.
	if n := countWith(mem, 5, partsDoneMarker[:len("<!-- ai-harness:parts-done")]); n != 1 {
		t.Fatalf("%d parts-done comments in %q", n, mem.Comments[5])
	}
	last := mem.Comments[5][len(mem.Comments[5])-1]
	for _, want := range []string{"#6 part 6: merged #901", "#7 part 7: merged #902", pr.URL} {
		if !strings.Contains(last, want) {
			t.Errorf("comment lacks %q:\n%s", want, last)
		}
	}
	// Only the plan was committed to the branch: the trunk is never merged into it.
	want := []string{"chore: plan the split of #5", "chore: drop the plan of #5\n\nRefs #5"}
	if got := mem.Commits[parentBranchOf5]; len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("commits = %q, want %q", got, want)
	}

	// Checking again, or from the other part, changes nothing.
	if err := pd.CheckOpen(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := pd.AfterClose(context.Background(), 6); err != nil {
		t.Fatal(err)
	}
	if n := countWith(mem, 5, "parts-done"); n != 1 || len(mem.Commits[parentBranchOf5]) != 2 {
		t.Errorf("%d comments, commits %q", n, mem.Commits[parentBranchOf5])
	}
}

func TestPartsDoneWhenThePlanIsAlreadyGone(t *testing.T) {
	ctx := context.Background()
	mem, pd, pr := v7PartsDone(t)
	mergePull(mem, 901, 6)
	if _, err := mem.CommitToBranch(ctx, parentBranchOf5, "by hand", nil, []string{PlanPath(5)}); err != nil {
		t.Fatal(err)
	}
	mem.SetOpen(6, false)

	if err := closePart(t, mem, pd, 7); err != nil {
		t.Fatal(err)
	}

	if got := mem.Commits[parentBranchOf5]; len(got) != 2 {
		t.Errorf("commits = %q: no removal commit when the plan is gone", got)
	}
	if prOf(t, mem, pr.Number).Draft || status(mem, 5) != "status/in-review" {
		t.Errorf("the other steps go on: draft %t, status %s", prOf(t, mem, pr.Number).Draft, status(mem, 5))
	}
}

// commentRaceForge runs before once, right before the first comment is posted: between the read of the
// thread and the post.
type commentRaceForge struct {
	*forge.Memory
	before func()
}

func (f *commentRaceForge) Comment(ctx context.Context, n int64, body string) (forge.Comment, error) {
	if hook := f.before; hook != nil {
		f.before = nil
		hook()
	}
	return f.Memory.Comment(ctx, n, body)
}

// Two jobs finish the same split ticket at once (#782): the other one does every step while this one is
// about to comment. The ticket keeps the first comment only, and this job succeeds.
func TestTwoJobsFinishTheParentAtOnce(t *testing.T) {
	mem, pd, pr := v7PartsDone(t)
	mergePull(mem, 901, 6)
	mergePull(mem, 902, 7)
	mem.SetOpen(6, false)
	first := 0 // the comments on the ticket once the other job is done
	other := pd
	pd.T = &commentRaceForge{Memory: mem, before: func() {
		if err := other.AfterClose(context.Background(), 7); err != nil {
			t.Errorf("the other job: %v", err)
		}
		first = len(mem.Comments[5])
	}}

	if err := closePart(t, mem, pd, 7); err != nil {
		t.Fatal(err)
	}

	if first == 0 {
		t.Fatal("the other job did not run")
	}
	if n := countWith(mem, 5, "parts-done"); n != 1 || !strings.Contains(mem.Comments[5][first-1], "parts-done") {
		t.Errorf("%d parts-done comments, want the other job's only: %q", n, mem.Comments[5])
	}
	if prOf(t, mem, pr.Number).Draft || status(mem, 5) != "status/in-review" {
		t.Errorf("draft %t, status %s, want ready and in review", prOf(t, mem, pr.Number).Draft, status(mem, 5))
	}
}

func TestPartsDoneWhenTheParentBranchIsGone(t *testing.T) {
	ctx := context.Background()
	mem, pd, _ := v7PartsDone(t)
	mergePull(mem, 901, 6)
	mem.RemoveBranch(parentBranchOf5)
	mem.SetOpen(6, false)

	for range 2 {
		if err := closePart(t, mem, pd, 7); err != nil {
			t.Fatal(err)
		}
	}

	if open, label := state(t, mem, 5); !open || label != "status/split" {
		t.Errorf("parent open %t in %s, want it to stay in Split", open, label)
	}
	if n := countWith(mem, 5, "`"+parentBranchOf5+"` is missing"); n != 1 {
		t.Errorf("%d comments name the branch, want one: %q", n, mem.Comments[5])
	}

	// Once the branch is back, the next check goes on.
	if err := mem.CreateBranch(ctx, "main", parentBranchOf5, "plan", map[string]string{PlanPath(5): "plan"}); err != nil {
		t.Fatal(err)
	}
	if err := pd.CheckOpen(ctx); err != nil {
		t.Fatal(err)
	}
	if status(mem, 5) != "status/in-review" {
		t.Errorf("status = %s", status(mem, 5))
	}
}

func TestPartsDoneWithNothingMergedClosesTheParentAndItsPullRequest(t *testing.T) {
	mem, pd, pr := v7PartsDone(t)
	mem.SetOpen(6, false)

	if err := closePart(t, mem, pd, 7); err != nil {
		t.Fatal(err)
	}

	if prOf(t, mem, pr.Number).Open {
		t.Error("the parent pull request is still open")
	}
	if open, label := state(t, mem, 5); open || label != "status/done" {
		t.Errorf("parent open %t in %s, want closed in Done", open, label)
	}
	if _, ok := mem.Files[parentBranchOf5][PlanPath(5)]; !ok || len(mem.Commits[parentBranchOf5]) != 1 {
		t.Error("the parent branch is left as it is")
	}
}

func TestPartsDoneLeavesAClosedParentPullRequestClosed(t *testing.T) {
	ctx := context.Background()
	mem, pd, pr := v7PartsDone(t)
	mergePull(mem, 901, 6)
	if err := mem.ClosePullRequest(ctx, pr.Number); err != nil {
		t.Fatal(err)
	}
	mem.SetOpen(6, false)

	if err := closePart(t, mem, pd, 7); err != nil {
		t.Fatal(err)
	}

	if prOf(t, mem, pr.Number).Open || len(mem.Pulls) != 2 {
		t.Errorf("pull requests = %+v: the closed one is not reopened or replaced", mem.Pulls)
	}
	if status(mem, 5) != "status/in-review" {
		t.Errorf("status = %s", status(mem, 5))
	}
	if last := mem.Comments[5][len(mem.Comments[5])-1]; !strings.Contains(last, "no open pull request") {
		t.Errorf("comment = %s", last)
	}
}

func TestPartsDoneReportsAFailureToMarkReady(t *testing.T) {
	mem, pd, _ := v7PartsDone(t)
	mergePull(mem, 901, 6)
	mem.SetOpen(6, false)
	pd.T = failingReady{mem}

	err := closePart(t, mem, pd, 7)

	if err == nil || !strings.Contains(err.Error(), "mark pull request") {
		t.Fatalf("err = %v", err)
	}
	if status(mem, 5) != "status/split" || countWith(mem, 5, "parts-done") != 0 {
		t.Errorf("the ticket stays in Split with no comment: %s", status(mem, 5))
	}
}

// fixRoundPartsDone is #5 after a first round: parts 6 and 7 were merged and reported, and the fix
// part #8 of the next round is open, so the ticket is in Split again.
func fixRoundPartsDone(t *testing.T) (*forge.Memory, PartsDone, forge.PullRequest) {
	t.Helper()
	mem, pd, pr := v7PartsDone(t)
	mergePull(mem, 901, 6)
	mergePull(mem, 902, 7)
	mem.SetOpen(6, false)
	mem.SetOpen(7, false)
	if _, err := mem.Comment(context.Background(), 5, "first round\n\n"+fmt.Sprintf(partsDoneMarker, 5)); err != nil {
		t.Fatal(err)
	}
	addPart(t, mem, 8, 5, true)
	if err := mem.EditIssueBody(context.Background(), 8, "Split from #5.\n\n"+fmt.Sprintf(fixPartFmt, 5, 3)); err != nil {
		t.Fatal(err)
	}
	return mem, pd, pr
}

func TestTheLastFixPartMovesTheParentBackToReviewWithItsOwnComment(t *testing.T) {
	mem, pd, pr := fixRoundPartsDone(t)
	mergePull(mem, 903, 8)

	if err := closePart(t, mem, pd, 8); err != nil {
		t.Fatal(err)
	}

	if status(mem, 5) != "status/in-review" {
		t.Errorf("status = %s, want In Review", status(mem, 5))
	}
	if n := countWith(mem, 5, "parts-done #5 fix=8 -->"); n != 1 {
		t.Fatalf("%d comments of the round in %q", n, mem.Comments[5])
	}
	if n := countWith(mem, 5, fmt.Sprintf(partsDoneMarker, 5)); n != 1 {
		t.Errorf("the first round's comment changed: %d", n)
	}
	last := mem.Comments[5][len(mem.Comments[5])-1]
	if !strings.Contains(last, "#8 part 8: merged #903") || strings.Contains(last, "#6 ") {
		t.Errorf("the comment lists more or less than the round's part:\n%s", last)
	}
	if got := prOf(t, mem, pr.Number); got.Draft || !got.Open {
		t.Errorf("pull request = %+v", got)
	}
	// Checking again posts nothing new.
	if err := pd.CheckOpen(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := countWith(mem, 5, "parts-done"); n != 2 {
		t.Errorf("%d parts-done comments, want 2", n)
	}
}

func TestAFixPartClosedUnmergedMovesTheParentToReviewAndKeepsItsPullRequest(t *testing.T) {
	mem, pd, pr := fixRoundPartsDone(t)

	if err := closePart(t, mem, pd, 8); err != nil {
		t.Fatal(err)
	}

	if status(mem, 5) != "status/in-review" {
		t.Errorf("status = %s, want In Review", status(mem, 5))
	}
	if got := prOf(t, mem, pr.Number); !got.Open {
		t.Error("the parent pull request was closed")
	}
	last := mem.Comments[5][len(mem.Comments[5])-1]
	if !strings.Contains(last, "closed without a merged pull request") || !strings.Contains(last, "fix=8") {
		t.Errorf("comment = %s", last)
	}
}

func TestAFixPartSplitAgainKeepsTheParentInSplitUntilItCloses(t *testing.T) {
	mem, pd, _ := fixRoundPartsDone(t)
	addPart(t, mem, 9, 8, true)

	if err := closePart(t, mem, pd, 9); err != nil {
		t.Fatal(err)
	}
	if status(mem, 5) != "status/split" || countWith(mem, 5, "fix=8") != 0 {
		t.Fatalf("status = %s after one of its parts closed", status(mem, 5))
	}

	mergePull(mem, 904, 9)
	if err := closePart(t, mem, pd, 8); err != nil {
		t.Fatal(err)
	}
	if status(mem, 5) != "status/in-review" || countWith(mem, 5, "fix=8") != 1 {
		t.Errorf("status = %s, comments %q", status(mem, 5), mem.Comments[5])
	}
	if last := mem.Comments[5][len(mem.Comments[5])-1]; !strings.Contains(last, "split into #9") {
		t.Errorf("comment = %s", last)
	}
}

// failingReady is a tracker that cannot mark a pull request ready.
type failingReady struct{ *forge.Memory }

func (failingReady) MarkPullRequestReady(context.Context, int64) error {
	return errors.New("forbidden")
}
