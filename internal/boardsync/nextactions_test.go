package boardsync

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/optin"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// bodyOf returns the description of an issue.
func bodyOf(t *testing.T, mem *forge.Memory, n int64) string {
	t.Helper()
	is, err := mem.GetIssue(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	return is.Body
}

func setLabel(t *testing.T, mem *forge.Memory, n int64, name string) {
	t.Helper()
	ctx := context.Background()
	labels, _ := mem.ListLabels(ctx)
	for _, l := range labels {
		if l.Name == name {
			if err := mem.AddIssueLabels(ctx, n, []string{l.Name}); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("no label %s", name)
}

func syncOnce(t *testing.T, svc *Service, n int64) {
	t.Helper()
	if _, err := svc.SyncIssue(context.Background(), n, "", true); err != nil {
		t.Fatal(err)
	}
}

func TestSyncWritesOneBlockAtTheEndOfTheDescription(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(1, true)
	if err := mem.EditIssueBody(ctx, 1, "A request.\n\n<!-- ai-harness:original -->\nkept\n<!-- /ai-harness:original -->\n"); err != nil {
		t.Fatal(err)
	}
	svc := newService(t, mem)
	if err := svc.SyncLabels(ctx); err != nil {
		t.Fatal(err)
	}
	syncOnce(t, svc, 1)

	got := bodyOf(t, mem, 1)
	if !strings.HasPrefix(got, "A request.\n\n<!-- ai-harness:original -->\nkept\n<!-- /ai-harness:original -->\n") {
		t.Errorf("every byte outside the block is unchanged:\n%s", got)
	}
	if strings.Count(got, nextactions.Begin) != 1 || !strings.HasSuffix(got, nextactions.End+"\n") {
		t.Errorf("one block at the end:\n%s", got)
	}
	if !strings.Contains(got, "---\n<details><summary>Next possible actions</summary>") || !strings.Contains(got, "**Todo** (`status/todo`)") {
		t.Errorf("the block names the state:\n%s", got)
	}

	// A human moves the ticket: the block follows.
	setLabel(t, mem, 1, "status/in-progress")
	syncOnce(t, svc, 1)
	if got := bodyOf(t, mem, 1); !strings.Contains(got, "**In Progress** (`status/in-progress`)") || strings.Count(got, nextactions.Begin) != 1 {
		t.Errorf("the block describes the new state:\n%s", got)
	}
	if len(mem.Comments[1]) != 0 {
		t.Errorf("no comment is posted for the block: %v", mem.Comments[1])
	}
}

func TestSyncWritesNothingWhenTheBlockIsCurrent(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(1, true)
	writes := &countingWrites{Memory: mem}
	cat, proj := fixture(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := New(writes, cat, proj, log)
	if err := svc.SyncLabels(ctx); err != nil {
		t.Fatal(err)
	}
	syncOnce(t, svc, 1)
	if writes.n != 1 {
		t.Fatalf("first sync writes the block once, wrote %d times", writes.n)
	}
	if _, _, err := New(writes, cat, proj, log).Reconcile(ctx, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if writes.n != 1 {
		t.Errorf("a reconcile of a current block writes no description, wrote %d times", writes.n)
	}
}

func TestSyncPutsADeletedBlockBack(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(1, true)
	svc := newService(t, mem)
	if err := svc.SyncLabels(ctx); err != nil {
		t.Fatal(err)
	}
	syncOnce(t, svc, 1)
	if err := mem.EditIssueBody(ctx, 1, "A human removed it."); err != nil {
		t.Fatal(err)
	}
	syncOnce(t, svc, 1)
	got := bodyOf(t, mem, 1)
	if !strings.HasPrefix(got, "A human removed it.\n\n"+nextactions.Begin) || !strings.HasSuffix(got, nextactions.End+"\n") {
		t.Errorf("the block is back at the end:\n%s", got)
	}
}

func TestSyncLeavesTheDescriptionWithUnbalancedMarkers(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(1, true)
	broken := "text\n" + nextactions.Begin + "\nhalf a block"
	if err := mem.EditIssueBody(ctx, 1, broken); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	cat, proj := fixture(t)
	svc := New(mem, cat, proj, slog.New(slog.NewTextHandler(&logs, nil)))
	if err := svc.SyncLabels(ctx); err != nil {
		t.Fatal(err)
	}
	syncOnce(t, svc, 1)
	if got := bodyOf(t, mem, 1); got != broken {
		t.Errorf("the description is unchanged: %q", got)
	}
	if out := logs.String(); !strings.Contains(out, "level=WARN") || !strings.Contains(out, "issue=1") {
		t.Errorf("a warning names the issue:\n%s", out)
	}
	// Once a human fixes the markers, the next sync writes the block.
	if err := mem.EditIssueBody(ctx, 1, "text"); err != nil {
		t.Fatal(err)
	}
	syncOnce(t, svc, 1)
	if !strings.Contains(bodyOf(t, mem, 1), nextactions.Begin) {
		t.Error("the block is written once the markers are fixed")
	}
}

func TestSyncSkipsTicketsItDoesNotManage(t *testing.T) {
	ctx := context.Background()
	for name, labels := range map[string][]string{
		"harness/ignore":               {"harness/ignore"},
		"a workflow not enabled":       {"workflow/research"},
		"a version not in the catalog": {"workflow/feature@9"},
	} {
		t.Run(name, func(t *testing.T) {
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			mem.AddIssue(1, true, labels...)
			if err := mem.EditIssueBody(ctx, 1, "untouched"); err != nil {
				t.Fatal(err)
			}
			syncOnce(t, newService(t, mem), 1)
			if got := bodyOf(t, mem, 1); got != "untouched" {
				t.Errorf("description = %q", got)
			}
		})
	}
}

func TestAWriteFailureDoesNotFailTheSync(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(1, true)
	var logs bytes.Buffer
	cat, proj := fixture(t)
	svc := New(failingWrites{mem}, cat, proj, slog.New(slog.NewTextHandler(&logs, nil)))
	if err := svc.SyncLabels(ctx); err != nil {
		t.Fatal(err)
	}
	res, err := svc.SyncIssue(ctx, 1, "", true)
	if err != nil {
		t.Fatalf("the sync succeeds: %v", err)
	}
	if len(res.Changes) == 0 {
		t.Error("the sync still did its work")
	}
	if out := logs.String(); !strings.Contains(out, "level=ERROR") || !strings.Contains(out, "issue=1") || !strings.Contains(out, "error=") {
		t.Errorf("the failure is logged with the issue and the error:\n%s", out)
	}
}

func TestTwoSyncsAtOnceLeaveOneBlock(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(1, true)
	if err := newService(t, mem).SyncLabels(ctx); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := newService(t, mem).SyncIssue(ctx, 1, "", true); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	syncOnce(t, newService(t, mem), 1)
	if got := bodyOf(t, mem, 1); strings.Count(got, nextactions.Begin) != 1 || strings.Count(got, nextactions.End) != 1 {
		t.Errorf("exactly one block:\n%s", got)
	}
}

func TestTheBlockListsApproveAndFixOnlyWhenAnAgentPlans(t *testing.T) {
	ctx := context.Background()
	cat, err := workflow.NewCatalog(workflow.Workflow{
		Name: "feature", Version: 5, Board: "Feature", ClosedState: "done",
		States: []workflow.State{
			{ID: "refinement", Label: "status/refinement", Column: "Refinement", OnEnter: &workflow.Hook{Agent: "refiner"}},
			{ID: "todo", Label: "status/todo", Column: "Todo"},
			{ID: "done", Label: "status/done", Column: "Done"},
		},
		Transitions: []workflow.Transition{{From: "refinement", To: "todo", By: []string{"human"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(1, true, "workflow/feature@5", "status/refinement")
	svc := New(mem, cat, project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 5}}, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
	if err := svc.SyncLabels(ctx); err != nil {
		t.Fatal(err)
	}
	syncOnce(t, svc, 1)
	if got := bodyOf(t, mem, 1); strings.Contains(got, "`/ai approve`") {
		t.Errorf("no planner known: no approve\n%s", got)
	}
	svc.Plans = func(string) bool { return true }
	syncOnce(t, svc, 1)
	if got := bodyOf(t, mem, 1); !strings.Contains(got, "`/ai approve`") {
		t.Errorf("a planner is known: approve is listed\n%s", got)
	}
}

// failingWrites is a tracker that cannot write a description.
type failingWrites struct{ *forge.Memory }

func (failingWrites) EditIssueBody(context.Context, int64, string) error { return errors.New("boom") }

// countingWrites counts the description writes.
type countingWrites struct {
	*forge.Memory
	n int
}

func (c *countingWrites) EditIssueBody(ctx context.Context, number int64, body string) error {
	c.n++
	return c.Memory.EditIssueBody(ctx, number, body)
}

// pullBody is the description of a pull request, read through the issue the platform keeps for it.
func pullBody(t *testing.T, mem *forge.Memory, pr forge.PullRequest) string {
	t.Helper()
	return bodyOf(t, mem, pr.Number)
}

func TestSyncKeepsTheBlockOfThePullRequestsInStep(t *testing.T) {
	ctx := context.Background()
	newTicket := func(t *testing.T, labels ...string) (*forge.Memory, *Service, forge.PullRequest) {
		t.Helper()
		mem := forge.NewMemory(workflow.ExclusiveScopes)
		mem.AddIssue(1, true, labels...)
		svc := newService(t, mem)
		svc.Bot = mem.Bot
		if err := svc.SyncLabels(ctx); err != nil {
			t.Fatal(err)
		}
		pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/1-x", Base: "main", Body: "Closes #1\n\nSummary."})
		if err != nil {
			t.Fatal(err)
		}
		return mem, svc, pr
	}

	t.Run("it follows the status of the ticket", func(t *testing.T) {
		mem, svc, pr := newTicket(t)
		syncOnce(t, svc, 1)
		if got := pullBody(t, mem, pr); !strings.HasPrefix(got, "Closes #1\n\nSummary.\n\n"+nextactions.Begin) || !strings.Contains(got, "Ticket #1 is in **Todo**") {
			t.Fatalf("the pull request ends with the block:\n%s", got)
		}
		setLabel(t, mem, 1, "status/in-progress")
		syncOnce(t, svc, 1)
		if got := pullBody(t, mem, pr); !strings.Contains(got, "Ticket #1 is in **In Progress**") || strings.Count(got, nextactions.Begin) != 1 {
			t.Errorf("the block follows the status:\n%s", got)
		}
	})
	t.Run("a harness/ignore ticket's pull request is left alone", func(t *testing.T) {
		mem, svc, pr := newTicket(t, "harness/ignore")
		syncOnce(t, svc, 1)
		if got := pullBody(t, mem, pr); got != "Closes #1\n\nSummary." {
			t.Errorf("description = %q", got)
		}
	})
	t.Run("a pull request of a person is left alone", func(t *testing.T) {
		mem, svc, _ := newTicket(t)
		person, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "mine", Base: "main", Body: "Closes #1", Author: "dev"})
		if err != nil {
			t.Fatal(err)
		}
		syncOnce(t, svc, 1)
		if got := pullBody(t, mem, person); got != "Closes #1" {
			t.Errorf("description = %q", got)
		}
	})
	t.Run("the opt-in suites are listed on the open pull request only (AC-22)", func(t *testing.T) {
		mem, svc, pr := newTicket(t, "status/in-progress")
		svc.proj.OptInTests = []optin.Suite{{Name: "claude-it", Command: "make test-claude-it", Paths: []string{"harness/agents/**"}}}
		mem.PullFiles = map[int64]forge.ChangedFiles{pr.Number: {Files: []forge.ChangedFile{{Path: "harness/agents/implementer.yaml"}}, Complete: true}}
		syncOnce(t, svc, 1)
		if got := pullBody(t, mem, pr); !strings.Contains(got, "- `claude-it`: run `make test-claude-it` (for `harness/agents/implementer.yaml`)") {
			t.Fatalf("the open pull request lists claude-it:\n%s", got)
		}
		if got := bodyOf(t, mem, 1); strings.Contains(got, "Opt-in tests") || strings.Contains(got, "claude-it") {
			t.Errorf("the ticket's block lists a suite:\n%s", got)
		}
		mem.Pulls[0].Open, mem.Pulls[0].Merged = false, true
		mem.SetOpen(1, false)
		syncOnce(t, svc, 1)
		for n, got := range map[string]string{"merged pull request": pullBody(t, mem, pr), "ticket": bodyOf(t, mem, 1)} {
			if strings.Contains(got, "Opt-in tests") || strings.Contains(got, "claude-it") {
				t.Errorf("the %s lists a suite:\n%s", n, got)
			}
		}
	})
	t.Run("closing the ticket rewrites the block of its merged pull request", func(t *testing.T) {
		mem, svc, pr := newTicket(t, "status/in-progress")
		syncOnce(t, svc, 1)
		mem.Pulls[0].Open, mem.Pulls[0].Merged = false, true
		mem.SetOpen(1, false)
		syncOnce(t, svc, 1)
		if got := pullBody(t, mem, pr); !strings.Contains(got, "Ticket #1 is done") {
			t.Errorf("the block is the closed form:\n%s", got)
		}
	})
	t.Run("a reconcile of current blocks writes no pull request", func(t *testing.T) {
		mem, svc, pr := newTicket(t)
		syncOnce(t, svc, 1)
		before := pullBody(t, mem, pr)
		if _, _, err := svc.Reconcile(ctx, time.Now().Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
		if got := pullBody(t, mem, pr); got != before {
			t.Errorf("description changed:\n%s", got)
		}
	})
	t.Run("a failure to read the pull requests does not fail the sync", func(t *testing.T) {
		mem := forge.NewMemory(workflow.ExclusiveScopes)
		mem.AddIssue(1, true)
		var logs bytes.Buffer
		cat, proj := fixture(t)
		svc := New(noPulls{mem}, cat, proj, slog.New(slog.NewTextHandler(&logs, nil)))
		svc.Bot = mem.Bot
		if err := svc.SyncLabels(ctx); err != nil {
			t.Fatal(err)
		}
		syncOnce(t, svc, 1)
		if !strings.Contains(bodyOf(t, mem, 1), nextactions.Begin) {
			t.Error("the ticket's own block is written")
		}
		if out := logs.String(); !strings.Contains(out, "level=ERROR") || !strings.Contains(out, "issue=1") || !strings.Contains(out, "error=") {
			t.Errorf("the failure is logged:\n%s", out)
		}
	})
}

// noFiles is a forge whose default branch cannot be read.
type noFiles struct{ *forge.Memory }

func (noFiles) FileContent(context.Context, string, string) (string, string, error) {
	return "", "", errors.New("boom")
}

// A closed ticket whose pull request merged without its CI change keeps a line for it, in its block
// and in the pull request's, until the change is dismissed (AC-31, AC-32, AC-33, AC-37 of #499).
func TestAClosedTicketKeepsALineForAWaitingHandoff(t *testing.T) {
	ctx := context.Background()
	const path = ".gitea/workflows/ci.yaml"
	patch := "diff --git a/" + path + " b/" + path + "\n--- a/" + path + "\n+++ b/" + path + "\n@@ -1 +1 @@\n+a\n"
	digest := cihandoff.Digest(patch)
	handoff := "<!-- ai-harness:ci-handoff [{\"path\":\"" + path + "\"}] -->\n\nRead it, then apply it yourself.\n\n" +
		cihandoff.DetailsOpen + "```diff\n" + patch + "```\n\n</details>\n"
	setup := func(t *testing.T) (*forge.Memory, forge.PullRequest) {
		t.Helper()
		mem := forge.NewMemory(workflow.ExclusiveScopes)
		mem.AddIssue(1, true, "status/in-review")
		if err := newService(t, mem).SyncLabels(ctx); err != nil {
			t.Fatal(err)
		}
		pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/1-x", Base: "main", Body: "Closes #1\n\n" + handoff})
		if err != nil {
			t.Fatal(err)
		}
		mem.Pulls[0].Open, mem.Pulls[0].Merged = false, true
		mem.SetOpen(1, false)
		return mem, pr
	}
	sync := func(t *testing.T, f Forge, mem *forge.Memory, logs io.Writer) {
		t.Helper()
		cat, proj := fixture(t)
		svc := New(f, cat, proj, slog.New(slog.NewTextHandler(logs, nil)))
		svc.Bot = mem.Bot
		syncOnce(t, svc, 1)
	}
	line := func(where string) string {
		return "- `" + path + "`, in " + where + " (digest `" + digest + "`): apply the change in a pull request of your own, or comment `/ai dismiss-ci " + digest + "`.\n"
	}

	mem, pr := setup(t)
	sync(t, mem, mem, io.Discard)
	ticket, pull := bodyOf(t, mem, 1), pullBody(t, mem, pr)
	if !strings.Contains(ticket, "is done") || !strings.Contains(ticket, line("the description of #"+strconv.FormatInt(pr.Number, 10))) {
		t.Errorf("ticket block (AC-32):\n%s", ticket)
	}
	if !strings.Contains(pull, "Ticket #1 is done") || !strings.Contains(pull, line("the description")) {
		t.Errorf("pull request block (AC-31):\n%s", pull)
	}

	t.Run("an unreadable default branch leaves both blocks as they were (AC-37)", func(t *testing.T) {
		mem.SetFile("main", path, "a\n")
		var logs bytes.Buffer
		sync(t, noFiles{mem}, mem, &logs)
		if bodyOf(t, mem, 1) != ticket || pullBody(t, mem, pr) != pull {
			t.Errorf("a block changed:\n%s\n%s", bodyOf(t, mem, 1), pullBody(t, mem, pr))
		}
		if out := logs.String(); !strings.Contains(out, "level=ERROR") || !strings.Contains(out, "cannot read the CI handoffs") {
			t.Errorf("log:\n%s", out)
		}
		mem.SetFile("main", path, "")
	})
	t.Run("a dismissal drops the line from both blocks (AC-33)", func(t *testing.T) {
		body := pullBody(t, mem, pr)
		if err := mem.EditPullRequestBody(ctx, pr.Number, cihandoff.DismissedText(body, strings.Index(body, cihandoff.DetailsOpen), digest, "dev")); err != nil {
			t.Fatal(err)
		}
		sync(t, mem, mem, io.Discard)
		for name, got := range map[string]string{"ticket": bodyOf(t, mem, 1), "pull request": pullBody(t, mem, pr)} {
			if strings.Contains(got, "never applied") || !strings.Contains(got, "is done") {
				t.Errorf("%s block:\n%s", name, got)
			}
		}
	})
}

// noBlockers is a forge whose dependencies cannot be listed.
type noBlockers struct{ *forge.Memory }

func (noBlockers) ListBlockedBy(context.Context, int64) (forge.Blockers, error) {
	return nil, errors.New("boom")
}

func TestTheBlockOfABlockedTicketSaysWhatItWaitsFor(t *testing.T) {
	ctx := context.Background()
	sts := states("todo", "in-progress", "done")
	sts[1].OnEnter = &workflow.Hook{Agent: nextactions.Implementer}
	cat, err := workflow.NewCatalog(workflow.Workflow{
		Name: "feature", Version: 1, Board: "Feature", ClosedState: "done", States: sts,
		Transitions: []workflow.Transition{{From: "todo", To: "in-progress", By: []string{"human"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	proj := project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 1}}
	waits := "⏳ It waits for #20, the open issues that block it"
	tests := []struct {
		name    string
		part    bool
		failing bool
		want    bool
		log     string
	}{
		{name: "a part (AC-21)", part: true, want: true},
		{name: "a ticket that is no part (AC-14 of #490)", part: false, want: true},
		{name: "a ticket that is no part whose blockers cannot be read", part: false, failing: true, log: "cannot read the blockers"},
		{name: "a part whose blockers cannot be read", part: true, failing: true, log: "cannot read the blockers"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			mem.AddIssue(5, true)
			mem.AddIssue(8, true, "workflow/feature@1", "status/todo")
			mem.AddIssue(20, true)
			if tt.part {
				mem.LinkPart(8, 5)
			}
			if err := mem.AddBlockedBy(ctx, 8, 20); err != nil {
				t.Fatal(err)
			}
			var logs bytes.Buffer
			var f Forge = mem
			if tt.failing {
				f = noBlockers{mem}
			}
			svc := New(f, cat, proj, slog.New(slog.NewTextHandler(&logs, nil)))
			if err := svc.SyncLabels(ctx); err != nil {
				t.Fatal(err)
			}

			syncOnce(t, svc, 8)

			body := bodyOf(t, mem, 8)
			if got := strings.Contains(body, waits); got != tt.want {
				t.Errorf("the block says it waits: %t, want %t:\n%s", got, tt.want, body)
			}
			if !strings.Contains(body, "**Todo** (`status/todo`)") {
				t.Errorf("the block is written:\n%s", body)
			}
			if tt.log != "" && (!strings.Contains(logs.String(), tt.log) || !strings.Contains(logs.String(), "issue=8")) {
				t.Errorf("log lacks %q:\n%s", tt.log, logs.String())
			}
		})
	}
}

// noPulls is a forge whose pull requests cannot be listed.
type noPulls struct{ *forge.Memory }

func (noPulls) ListPullRequests(context.Context) ([]forge.PullRequest, error) {
	return nil, errors.New("boom")
}

// noComments is a forge whose comments cannot be listed.
type noComments struct{ *forge.Memory }

func (noComments) ListComments(context.Context, int64) ([]forge.Comment, error) {
	return nil, errors.New("boom")
}

// FR-25, FR-26, NFR-4: a label sync of a ticket stopped at the review round cap keeps the command the
// reviewer's run comment records in the blocks of the ticket and of its pull request.
func TestSyncListsTheCommandOfAStopAtTheCap(t *testing.T) {
	const command = "`/ai retry --rounds 2 --budget 13`"
	tests := []struct {
		name     string
		labels   []string
		failRead bool
		want     bool
		log      string
	}{
		{"stopped at the cap", []string{"ai/needs-input"}, false, true, ""},
		{"no longer waiting for a person", nil, false, false, ""},
		{"the comments cannot be read", []string{"ai/needs-input"}, true, false, "cannot read the review stop"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			cat, err := workflow.NewCatalog(workflow.Workflow{Name: "feature", Version: 2, Board: "Feature", ClosedState: "done", States: []workflow.State{
				{ID: "todo", Label: "status/todo", Column: "Todo"},
				{ID: "in-review", Label: "status/in-review", Column: "In Review", OnEnter: &workflow.Hook{Agent: "reviewer"}},
				{ID: "done", Label: "status/done", Column: "Done"},
			}})
			if err != nil {
				t.Fatal(err)
			}
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			mem.AddIssue(1, true, append([]string{"workflow/feature@2", "status/in-review"}, tt.labels...)...)
			var f Forge = mem
			if tt.failRead {
				f = noComments{mem}
			}
			var logs bytes.Buffer
			svc := New(f, cat, project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 2}}, slog.New(slog.NewTextHandler(&logs, nil)))
			svc.Bot = mem.Bot
			if err := svc.SyncLabels(ctx); err != nil {
				t.Fatal(err)
			}
			pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/1-x", Base: "main", Body: "Closes #1"})
			if err != nil {
				t.Fatal(err)
			}
			mem.AddComment(1, mem.Bot, "🔎 Changes requested, but this was review round 3 of 3.\n\n<!-- ai-harness:run agent=reviewer entry=3 round=3 -->\n"+
				nextactions.ReviewStop{Rounds: 2, BudgetUSD: 13}.Marker(1, 3))
			syncOnce(t, svc, 1)

			for where, body := range map[string]string{"ticket": bodyOf(t, mem, 1), "pull request": pullBody(t, mem, pr)} {
				if got := strings.Contains(body, command) && strings.Contains(body, "the review round cap was reached"); got != tt.want {
					t.Errorf("the block of the %s lists the command: %t, want %t:\n%s", where, got, tt.want, body)
				}
			}
			if tt.log != "" && (!strings.Contains(logs.String(), tt.log) || !strings.Contains(logs.String(), "issue=1")) {
				t.Errorf("log lacks %q:\n%s", tt.log, logs.String())
			}
		})
	}
}
