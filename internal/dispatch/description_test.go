package dispatch

import (
	"context"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

func TestSplitDescription(t *testing.T) {
	tests := []struct {
		name, in, rest, description string
	}{
		{"no block", "COMMIT: x (#4)\n\nDone.", "COMMIT: x (#4)\n\nDone.", ""},
		{"block at the end", "COMMIT: x (#4)\n\nDone.\n\nPR_DESCRIPTION:\n## Summary\n\nNew.", "COMMIT: x (#4)\n\nDone.", "## Summary\n\nNew."},
		{"text on the marker line", "Done.\nPR_DESCRIPTION: Closes #4\n\nNew.", "Done.", "Closes #4\n\nNew."},
		{"fenced block", "Done.\nPR_DESCRIPTION:\n```\nNew.\n```", "Done.", "New."},
		{"empty block", "Done.\nPR_DESCRIPTION:\n", "Done.", ""},
		{"marker inside a line is not a block", "Done. See PR_DESCRIPTION: later.", "Done. See PR_DESCRIPTION: later.", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rest, description := splitDescription(tt.in)
			if rest != tt.rest || description != tt.description {
				t.Errorf("splitDescription(%q) = %q, %q; want %q, %q", tt.in, rest, description, tt.rest, tt.description)
			}
		})
	}
}

func TestWithCloses(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"kept", "Closes #4\n\nNew.", "Closes #4\n\nNew."},
		{"other keyword", "Fixes #4: new.", "Fixes #4: new."},
		{"missing", "New.", "Closes #4\n\nNew."},
		{"another ticket first", "Closes #40\n\nNew.", "Closes #4\n\nCloses #40\n\nNew."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := withCloses(tt.in, 4); got != tt.want {
				t.Errorf("withCloses(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// reworkSetup is a ticket in In Progress whose pull request an earlier round opened and a review
// sent back.
func reworkSetup(t *testing.T, reply string, changed []string) (*forge.Memory, *fakeWork, *scriptRunner, *Service) {
	t.Helper()
	runner := &scriptRunner{replies: []agent.Result{{Text: reply}}}
	work := &fakeWork{resumed: true, changed: [][]string{changed}}
	mem, svc := workSetup(t, runner, work, nil)
	ctx := context.Background()
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/4-issue-4", Base: "main", Title: "feat: x (#4)", Body: "Closes #4\n\nThe old summary."})
	if err != nil {
		t.Fatal(err)
	}
	if err := mem.CreateReview(ctx, pr.Number, forge.ReviewComment, "issue (blocking): the description lists no breaking change."); err != nil {
		t.Fatal(err)
	}
	return mem, work, runner, svc
}

func TestReworkThatOnlyRewritesTheDescription(t *testing.T) {
	ctx := context.Background()
	mem, work, runner, svc := reworkSetup(t, "COMMIT: docs: list the breaking changes (#4)\n\nAdded the list the review asked for.\n\nPR_DESCRIPTION:\n## Summary\n\nNew.\n\n## Breaking changes\n\n- `New` takes a schema.", nil)
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	for _, want := range []string{"## Description of pull request #", "The old summary.", "PR_DESCRIPTION:", "the description lists no breaking change"} {
		if !strings.Contains(runner.tasks[0], want) {
			t.Errorf("task misses %q:\n%s", want, runner.tasks[0])
		}
	}
	want := "Closes #4\n\n## Summary\n\nNew.\n\n## Breaking changes\n\n- `New` takes a schema."
	got := mem.Pulls[0].Body
	if nextactions.Strip(got) != want {
		t.Errorf("description = %q, want %q followed by the block", got, want)
	}
	endsWithBlock(t, strings.TrimSpace(got), "Ticket #4 is in **In Review**") // AC-5
	if len(work.commits) != 0 || len(work.pushed) != 0 {
		t.Errorf("committed %q, pushed %v: nothing changed to commit", work.commits, work.pushed)
	}
	is, _ := mem.GetIssue(ctx, 4)
	if !is.HasLabel("status/in-review") || is.HasLabel("ai/failed") || is.HasLabel("ai/working") {
		t.Errorf("labels = %v", is.Labels)
	}
	report := lastComment(mem, 4)
	for _, want := range []string{"rewrote the description of " + mem.Pulls[0].URL, "no file changed", "Added the list", "moves to **In Review**"} {
		if !strings.Contains(report, want) {
			t.Errorf("report misses %q:\n%s", want, report)
		}
	}
	for _, unwanted := range []string{"COMMIT:", "PR_DESCRIPTION:", "Breaking changes"} {
		if strings.Contains(report, unwanted) {
			t.Errorf("report holds %q:\n%s", unwanted, report)
		}
	}
}

func TestReworkWithFilesAndADescription(t *testing.T) {
	ctx := context.Background()
	mem, work, _, svc := reworkSetup(t, "COMMIT: fix: handle the empty schema (#4)\n\nHandled it.\n\nPR_DESCRIPTION:\nCloses #4\n\nNew.", []string{"pg/setup.go"})
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if len(work.commits) != 1 || strings.Contains(work.commits[0], "PR_DESCRIPTION") || strings.Contains(work.commits[0], "New.") {
		t.Errorf("commits = %q: the description block belongs to the pull request", work.commits)
	}
	if len(work.pushed) != 1 {
		t.Errorf("pushed %v", work.pushed)
	}
	if got := mem.Pulls[0].Body; nextactions.Strip(got) != "Closes #4\n\nNew." {
		t.Errorf("description = %q", got)
	}
	if report := lastComment(mem, 4); !strings.Contains(report, "rewrote the description") {
		t.Errorf("report:\n%s", report)
	}
}

func TestReworkWithoutADescriptionLeavesItAlone(t *testing.T) {
	ctx := context.Background()
	mem, _, _, svc := reworkSetup(t, "COMMIT: fix: x (#4)\n\nFixed.", []string{"a.go"})
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if got := mem.Pulls[0].Body; nextactions.Strip(got) != "Closes #4\n\nThe old summary." {
		t.Errorf("description = %q", got)
	}
	if report := lastComment(mem, 4); strings.Contains(report, "rewrote the description") {
		t.Errorf("report:\n%s", report)
	}
}

func TestFirstRoundIgnoresADescriptionBlock(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: feat: x (#4)\n\nAdded x.\n\nPR_DESCRIPTION:\nSomething else."}}}
	work := &fakeWork{changed: [][]string{{"x.go"}}}
	mem, svc := workSetup(t, runner, work, nil)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(runner.tasks[0], "## Description of pull request") {
		t.Errorf("a first round has no pull request to describe:\n%s", runner.tasks[0])
	}
	body := mem.Pulls[0].Body
	if !strings.Contains(body, "Added x.") || strings.Contains(body, "Something else") || strings.Contains(body, "PR_DESCRIPTION") {
		t.Errorf("description = %q", body)
	}
}
