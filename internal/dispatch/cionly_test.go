package dispatch

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

const ciOnlyPath = ".github/workflows/release.yaml"

// ciRoundSetup is a later round whose pull request a review sent back, where the agent changes only
// a CI file and replies with reply.
func ciRoundSetup(t *testing.T, reply string) (*forge.Memory, *fakeWork, *Service, forge.PullRequest) {
	t.Helper()
	mem, work, _, svc := reworkSetup(t, reply, nil)
	work.changed = [][]string{{ciOnlyPath}, {}}
	return mem, work, svc, mem.Pulls[0]
}

// pullFailingForge fails the comments on a pull request, or the edits of its description.
type pullFailingForge struct {
	*forge.Memory
	pull                int64
	commentErr, editErr error
}

func (f *pullFailingForge) Comment(ctx context.Context, n int64, body string) (forge.Comment, error) {
	if n == f.pull && f.commentErr != nil {
		return forge.Comment{}, f.commentErr
	}
	return f.Memory.Comment(ctx, n, body)
}

func (f *pullFailingForge) EditPullRequestBody(ctx context.Context, n int64, body string) error {
	if n == f.pull && f.editErr != nil {
		return f.editErr
	}
	return f.Memory.EditPullRequestBody(ctx, n, body)
}

func runState(t *testing.T, svc *Service) {
	t.Helper()
	if ran, err := svc.RunState(context.Background(), 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
}

func ticket4(t *testing.T, mem *forge.Memory) forge.Issue {
	t.Helper()
	is, err := mem.GetIssue(context.Background(), 4)
	if err != nil {
		t.Fatal(err)
	}
	return is
}

func mustContain(t *testing.T, what, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%s lacks %q:\n%s", what, want, text)
		}
	}
}

// AC-1, AC-2, AC-3, AC-4: a CI-only fix round hands the patch over on the open pull request, pushes
// nothing, and moves the ticket on as a successful run.
func TestCIOnlyFixRoundHandsOverOnTheOpenPullRequest(t *testing.T) {
	mem, work, svc, pr := ciRoundSetup(t, "COMMIT: ci: pin the release action (#4)\n\nPinned the action the review asked for.")
	before := len(mem.Comments[pr.Number])
	runState(t, svc)

	if got := len(mem.Comments[pr.Number]); got != before+1 {
		t.Fatalf("pull request comments = %d, want %d", got, before+1)
	}
	mustContain(t, "pull request comment", lastComment(mem, pr.Number),
		"### CI changes for you to apply", "`"+ciOnlyPath+"`", "diff --git a/"+ciOnlyPath, "on the branch `"+pr.Head+"`", "/ai apply-ci ")
	if len(work.commits) != 0 || len(work.pushed) != 0 { // AC-2
		t.Errorf("committed %q, pushed %v", work.commits, work.pushed)
	}
	if got := mem.Pulls[0].Body; nextactions.Strip(got) != "Closes #4\n\nThe old summary." { // EC-6
		t.Errorf("description = %q", got)
	}
	is := ticket4(t, mem) // AC-3
	if !is.HasLabel("status/in-review") || is.HasLabel("ai/failed") || is.HasLabel("ai/working") {
		t.Errorf("labels = %v", is.Labels)
	}
	report := lastComment(mem, 4) // AC-4
	mustContain(t, "report", report,
		"handed CI changes over on "+pr.URL, "no file was pushed", "Pinned the action",
		"the patch is in a comment on "+pr.URL, "/ai apply-ci ", "moves to **In Review**")
	for _, unwanted := range []string{"rewrote the description", "changed only CI files", "COMMIT:"} {
		if strings.Contains(report, unwanted) {
			t.Errorf("report holds %q:\n%s", unwanted, report)
		}
	}
	recs := usageRecordsOf(t, report)
	if len(recs) != 1 || recs[0].Outcome != usage.OK {
		t.Errorf("usage records = %+v, want one successful", recs)
	}
}

// AC-5, AC-6: a description block rewrites the description, which keeps its link to the ticket.
func TestCIOnlyFixRoundRewritesTheDescription(t *testing.T) {
	mem, _, svc, pr := ciRoundSetup(t, "COMMIT: ci: x (#4)\n\nDone.\n\nPR_DESCRIPTION:\n## Summary\n\nNew.")
	runState(t, svc)
	if got := nextactions.Strip(mem.Pulls[0].Body); got != "Closes #4\n\n## Summary\n\nNew." {
		t.Errorf("description = %q", got)
	}
	mustContain(t, "pull request comment", lastComment(mem, pr.Number), "### CI changes for you to apply")
	mustContain(t, "report", lastComment(mem, 4), "rewrote the description of the pull request", "moves to **In Review**")
}

// assertWaiting checks a CI-only run on a branch without an open pull request: no pull request and no
// push, the ticket in its state with no ai/* label (AC-20), a report whose first line is the step
// to take, with the patch section after it, and a usage record with the outcome ok and no cause that
// `harness stats` does not count as failed (AC-22). It returns the report.
func assertWaiting(t *testing.T, mem *forge.Memory, svc *Service, work *fakeWork, step string) string {
	t.Helper()
	if len(work.pushed) != 0 || len(work.commits) != 0 {
		t.Errorf("committed %q, pushed %v", work.commits, work.pushed)
	}
	is := ticket4(t, mem)
	if !is.HasLabel("status/in-progress") {
		t.Errorf("labels = %v, want status/in-progress kept", is.Labels)
	}
	for _, l := range is.Labels {
		if strings.HasPrefix(l, "ai/") {
			t.Errorf("label %s left on the ticket", l)
		}
	}
	wantNeedsYou(t, mem, 4, true, "after a CI-only run with no pull request") // AC-8 of #727
	report := lastComment(mem, 4)
	first, _, _ := strings.Cut(report, "\n")
	if !strings.HasPrefix(first, "⏸️ **Waiting for a person**: ") || !strings.Contains(first, step) {
		t.Errorf("first line = %q, want the step %q", first, step)
	}
	mustContain(t, "report", report, "changed only CI files", "### CI changes for you to apply", "`"+ciOnlyPath+"`")
	if strings.Index(report, "### CI changes for you to apply") < len(first) {
		t.Errorf("the CI section comes before the step:\n%s", report)
	}
	for _, unwanted := range []string{"stopped", "nothing to open a pull request with", "Run log"} {
		if strings.Contains(report, unwanted) {
			t.Errorf("report holds %q:\n%s", unwanted, report)
		}
	}
	recs := usageRecordsOf(t, report)
	if len(recs) != 1 || recs[0].Outcome != usage.OK || recs[0].Cause != "" {
		t.Errorf("usage records = %+v, want one ok without a cause", recs)
	}
	ctx := context.Background()
	tickets, err := stats.Collect(ctx, mem, svc.Bot, statsBudgets{}, time.Now().Add(-time.Hour), svc.Log)
	if err != nil {
		t.Fatal(err)
	}
	r := stats.Aggregate(tickets, time.Now().Add(-24*time.Hour), time.Now().Add(24*time.Hour))
	found := false
	for _, row := range r.Tickets {
		if row.Number == 4 {
			found = true
			if row.Runs != 1 || row.Failed != 0 {
				t.Errorf("stats row = %+v, want one run, none failed", row)
			}
		}
	}
	if !found {
		t.Errorf("stats has no row for #4: %+v", r.Tickets)
	}
	return report
}

// AC-20, AC-21, AC-22: a first round with only CI changes waits for a person: the report starts with
// `/ai apply-ci <digest>`, and the run did its job.
func TestCIOnlyFirstRoundWaitsForAPerson(t *testing.T) {
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: ci: release (#4)\n\nPinned the release action."}}}
	work := &fakeWork{changed: [][]string{{ciOnlyPath}, {}}}
	mem, svc := workSetup(t, runner, work, nil)
	runState(t, svc)
	if len(mem.Pulls) != 0 {
		t.Errorf("pulls = %d", len(mem.Pulls))
	}
	patch, err := work.Patch(context.Background(), []string{ciOnlyPath})
	if err != nil {
		t.Fatal(err)
	}
	report := assertWaiting(t, mem, svc, work, "comment `/ai apply-ci "+patchDigest(patch)+"`")
	mustContain(t, "report", report, "Pinned the release action.", "diff --git a/"+ciOnlyPath, "stays in **In Progress**")
}

// AC-23 (EC-11): with a patch too large to show, the report starts with the by-hand step.
func TestCIOnlyFirstRoundWithALargePatchWaitsForAPerson(t *testing.T) {
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: ci: release (#4)\n\ny"}}}
	work := &fakeWork{changed: [][]string{{ciOnlyPath}, {}}}
	work.patches = map[string]string{ciOnlyPath: "diff --git a/" + ciOnlyPath + "\n" + strings.Repeat("+x\n", ciPatchLimit)}
	mem, svc := workSetup(t, runner, work, nil)
	runState(t, svc)
	report := assertWaiting(t, mem, svc, work, "make these CI changes by hand")
	mustContain(t, "report", report, "too large to show here")
	if strings.Contains(report, "/ai apply-ci ") {
		t.Errorf("report offers a command:\n%s", report)
	}
}

// AC-8: a pull request linked to the ticket from another branch does not count.
func TestCIOnlyRoundIgnoresAPullRequestOfAnotherBranch(t *testing.T) {
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: ci: release (#4)\n\ny"}}}
	work := &fakeWork{changed: [][]string{{ciOnlyPath}, {}}}
	mem, svc := workSetup(t, runner, work, nil)
	other, err := mem.CreatePullRequest(context.Background(), forge.PullRequest{Head: "feature/other", Base: "main", Title: "x", Body: "Closes #4\n\nBy hand."})
	if err != nil {
		t.Fatal(err)
	}
	runState(t, svc)
	if n := len(mem.Comments[other.Number]); n != 0 {
		t.Errorf("the other pull request got %d comments", n)
	}
	assertWaiting(t, mem, svc, work, "/ai apply-ci ")
}

// AC-9: a patch too large to show is listed, to apply by hand; a reply without a report still hands over.
func TestCIOnlyFixRoundWithALargePatchAndNoReport(t *testing.T) {
	mem, work, svc, pr := ciRoundSetup(t, "I changed the release workflow.")
	work.patches = map[string]string{ciOnlyPath: "diff --git a/" + ciOnlyPath + "\n" + strings.Repeat("+x\n", ciPatchLimit)}
	runState(t, svc)
	comment := lastComment(mem, pr.Number)
	mustContain(t, "pull request comment", comment, "`"+ciOnlyPath+"`", "too large to show here")
	if strings.Contains(comment, "/ai apply-ci ") {
		t.Errorf("pull request comment offers a command:\n%s", comment)
	}
	report := lastComment(mem, 4)
	mustContain(t, "report", report, "handed CI changes over on "+pr.URL, "apply it by hand")
	if strings.Contains(report, "I changed the release workflow") {
		t.Errorf("report holds a summary without a report line:\n%s", report)
	}
	if is := ticket4(t, mem); !is.HasLabel("status/in-review") || is.HasLabel("ai/failed") {
		t.Errorf("labels = %v", is.Labels)
	}
}

// AC-10, AC-11: when the handoff cannot be written, the run fails and the ticket keeps the patch. A
// refused description does not fail such a round (#749, TestARefusedDescription), unless the handoff
// cannot be written either.
func TestCIOnlyFixRoundFailureKeepsThePatch(t *testing.T) {
	boom := errors.New("forge down")
	tests := []struct {
		name, reply string
		editErr     error
	}{
		{"the comment fails", "COMMIT: ci: x (#4)\n\nDone.", nil},
		{"the description and the comment fail", "COMMIT: ci: x (#4)\n\nDone.\n\nPR_DESCRIPTION:\nNew.", boom},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, work, svc, pr := ciRoundSetup(t, tt.reply)
			svc.T = &pullFailingForge{Memory: mem, pull: pr.Number, commentErr: boom, editErr: tt.editErr}
			runState(t, svc)
			if len(work.pushed) != 0 {
				t.Errorf("pushed %v", work.pushed)
			}
			mustContain(t, "report", lastComment(mem, 4), "forge down", "/ai retry", "diff --git a/"+ciOnlyPath)
			if is := ticket4(t, mem); !is.HasLabel("ai/failed") {
				t.Errorf("labels = %v", is.Labels)
			}
		})
	}
}

// AC-12: with no single next state, the ticket stays where it is, without an ai/* label.
func TestCIOnlyFixRoundWithNoSingleNextState(t *testing.T) {
	mem, _, svc, pr := ciRoundSetup(t, "COMMIT: ci: x (#4)\n\nDone.")
	cat, err := workflow.NewCatalog(workflow.Workflow{
		Name: "feature", Version: 2, Board: "Feature", ClosedState: "done",
		States: []workflow.State{
			{ID: "todo", Label: "status/todo", Column: "Todo"},
			{ID: "in-progress", Label: "status/in-progress", Column: "In Progress", OnEnter: &workflow.Hook{Agent: "implementer"}},
			{ID: "in-review", Label: "status/in-review", Column: "In Review"},
			{ID: "done", Label: "status/done", Column: "Done"},
		},
		Transitions: []workflow.Transition{
			{From: "todo", To: "in-progress", By: []string{"human"}},
			{From: "in-progress", To: "in-review", By: []string{"agent:implementer", "human"}},
			{From: "in-progress", To: "todo", By: []string{"agent:implementer", "human"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.States.Catalog = cat
	runState(t, svc)
	mustContain(t, "pull request comment", lastComment(mem, pr.Number), "### CI changes for you to apply")
	is := ticket4(t, mem)
	if !is.HasLabel("status/in-progress") || is.HasLabel("status/in-review") {
		t.Errorf("labels = %v", is.Labels)
	}
	for _, l := range is.Labels {
		if strings.HasPrefix(l, "ai/") {
			t.Errorf("label %s left on the ticket", l)
		}
	}
	if report := lastComment(mem, 4); strings.Contains(report, "The ticket moves to") {
		t.Errorf("report names a column:\n%s", report)
	}
}
