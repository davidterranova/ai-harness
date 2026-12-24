package dispatch

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/optin"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// nextLine is a line the old reports ended with by hand; the block replaced it.
var nextLine = regexp.MustCompile(`(?m)^Next:`)

// nextSetup is refineSetup with the assistant too, so `/ai ask` works.
func nextSetup(t *testing.T, runner agent.Runner) (*forge.Memory, *Service) {
	t.Helper()
	mem, svc := refineSetup(t, runner, &fakeWork{})
	cfg, err := agent.Load(fsys(map[string]string{
		"agents/refiner.yaml":   "name: refiner\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, refine: true }\n",
		"agents/assistant.yaml": "name: assistant\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true }\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents = cfg
	return mem, svc
}

// migrationCatalog holds feature@2 and bug@1.
func migrationCatalog(t *testing.T) workflow.Catalog {
	t.Helper()
	cat, err := workflow.NewCatalog(append(featureV2(t).All(), bugV1(t).All()...)...)
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

func refined(t *testing.T, mem *forge.Memory) {
	t.Helper()
	if err := mem.EditIssueBody(context.Background(), 5, refinedBody(refinement{Ticket: ticket("v1")}, originalRequest)); err != nil {
		t.Fatal(err)
	}
}

// endsWithBlock checks that a comment ends with exactly one block, which holds every want.
func endsWithBlock(t *testing.T, comment string, want ...string) {
	t.Helper()
	if strings.Count(comment, nextactions.Begin) != 1 || !strings.HasSuffix(comment, nextactions.End) {
		t.Errorf("the comment ends with one block:\n%s", comment)
		return
	}
	blk := comment[strings.Index(comment, nextactions.Begin):]
	for _, w := range want {
		if !strings.Contains(blk, w) {
			t.Errorf("the block misses %q:\n%s", w, blk)
		}
	}
}

func noBlock(t *testing.T, comment string) {
	t.Helper()
	if strings.Contains(comment, nextactions.Begin) {
		t.Errorf("the comment has no block:\n%s", comment)
	}
}

func descriptionBlock(t *testing.T, mem *forge.Memory, n int64) string {
	t.Helper()
	raw := rawBody(t, mem, n)
	if strings.Count(raw, nextactions.Begin) != 1 || !strings.HasSuffix(raw, nextactions.End+"\n") {
		t.Fatalf("the description ends with exactly one block:\n%s", raw)
	}
	return raw[strings.Index(raw, nextactions.Begin):]
}

func TestARefinementReportEndsWithTheBlockAndKeepsOneInTheDescription(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "SUMMARY: Done.\n\nTICKET:\n" + ticket("v1")}}}
	mem, svc := nextSetup(t, runner)
	// The description holds the block from an earlier sync, and the author's request before it.
	withBlock, err := nextactions.Apply(originalRequest, nextactions.Build(nextactions.Ticket{}))
	if err != nil {
		t.Fatal(err)
	}
	if err := mem.EditIssueBody(ctx, 5, withBlock); err != nil {
		t.Fatal(err)
	}

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("refiner: %t %v", ran, err)
	}

	c := lastComment(mem, 5)
	endsWithBlock(t, c, "**Refinement** (`status/refinement`)", "`/ai approve`")
	if nextLine.MatchString(c) {
		t.Errorf("the hand-written Next line is gone:\n%s", c)
	}
	blk := descriptionBlock(t, mem, 5)
	if strings.Contains(blk, "ai/working") || !strings.Contains(blk, "**Refinement**") {
		t.Errorf("the description block is for the state after the run:\n%s", blk)
	}
	// The original request kept at the first refinement is the author's, without the block.
	_, original := splitBody(rawBody(t, mem, 5))
	if original != originalRequest {
		t.Errorf("original request = %q", original)
	}
	if strings.Contains(strings.Split(rawBody(t, mem, 5), nextactions.Begin)[0], "Next possible actions") {
		t.Error("the block is not copied into the original request")
	}
}

func TestAQuestionAndAFailureEndWithTheBlock(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		replies []agent.Result
		want    []string
		label   string
	}{
		{name: "a question", replies: []agent.Result{{Text: "NEEDS_INPUT: Which format?"}},
			want: []string{"Answer in a plain comment (no `/ai`)"}, label: "ai/needs-input"},
		{name: "a failure", replies: []agent.Result{{Text: "nothing useful"}, {Text: "still nothing"}},
			want: []string{"`ai/failed`: the last run failed. Read the failure comment"}, label: "ai/failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc := nextSetup(t, &scriptRunner{replies: tt.replies})
			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("RunState: %t %v", ran, err)
			}
			endsWithBlock(t, lastComment(mem, 5), tt.want...)
			if blk := descriptionBlock(t, mem, 5); !strings.Contains(blk, "`"+tt.label+"`") {
				t.Errorf("the description block follows the ai label:\n%s", blk)
			}
			if got := len(mem.Comments[5]); got != 1 {
				t.Errorf("no comment is posted for the block: %d comments", got)
			}
		})
	}
}

func TestAnArchitectReportHasNoNextLineAndKeepsOneBlock(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "SUMMARY: Designed.\n\nDESIGN:\n" + designDoc("v1", noOptions, oneDecision, allCovered)}}}
	mem, svc := designSetup(t, runner, "status/architecture")
	withBlock, err := nextactions.Apply(rawBody(t, mem, 5), nextactions.Build(nextactions.Ticket{}))
	if err != nil {
		t.Fatal(err)
	}
	if err := mem.EditIssueBody(ctx, 5, withBlock); err != nil {
		t.Fatal(err)
	}
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("architect: %t %v", ran, err)
	}
	if c := lastComment(mem, 5); nextLine.MatchString(c) || !strings.Contains(c, nextactions.Begin) {
		t.Errorf("the report has the block and no Next line:\n%s", c)
	}
	descriptionBlock(t, mem, 5)
	if raw := rawBody(t, mem, 5); strings.Index(raw, designBegin) > strings.Index(raw, nextactions.Begin) {
		t.Errorf("the design stays before the block:\n%s", raw)
	}
}

func TestCommandsThatChangeTheTicketAppendTheBlock(t *testing.T) {
	ctx := context.Background()

	t.Run("approve", func(t *testing.T) {
		mem, svc := nextSetup(t, &scriptRunner{})
		refined(t, mem)
		reply := command(t, mem, svc, "/ai approve")
		endsWithBlock(t, reply, "**Todo** (`status/todo`)")
		if blk := descriptionBlock(t, mem, 5); !strings.Contains(blk, "**Todo** (`status/todo`)") {
			t.Errorf("the description follows:\n%s", blk)
		}
	})
	t.Run("approve with a split that closes the ticket", func(t *testing.T) {
		mem, svc := nextSetup(t, &scriptRunner{})
		with, err := nextactions.Apply(splitBody2(), nextactions.Build(nextactions.Ticket{}))
		if err != nil {
			t.Fatal(err)
		}
		if err := mem.EditIssueBody(ctx, 5, with); err != nil {
			t.Fatal(err)
		}
		reply := command(t, mem, svc, "/ai approve")
		endsWithBlock(t, reply, "is done", "- `/ai ask")
		if blk := descriptionBlock(t, mem, 5); !strings.Contains(blk, "is done") {
			t.Errorf("the description follows the close:\n%s", blk)
		}
		for title, part := range parts(t, mem) {
			if strings.Contains(part.Body, nextactions.Begin) || strings.Contains(part.Body, "Next possible actions") {
				t.Errorf("part %q holds the parent's block:\n%s", title, part.Body)
			}
		}
	})
	t.Run("stop", func(t *testing.T) {
		mem, svc := nextSetup(t, &scriptRunner{})
		endsWithBlock(t, command(t, mem, svc, "/ai stop"), "/ai resume")
		if blk := descriptionBlock(t, mem, 5); !strings.Contains(blk, "`ai/paused`") {
			t.Errorf("the description follows:\n%s", blk)
		}
	})
	t.Run("fix in a planning state", func(t *testing.T) {
		mem, svc := nextSetup(t, &scriptRunner{})
		refined(t, mem)
		endsWithBlock(t, command(t, mem, svc, "/ai fix be shorter"), "`/ai approve`")
	})
}

func TestRetryFixAndMigrateAppendTheBlock(t *testing.T) {
	ctx := context.Background()

	t.Run("retry", func(t *testing.T) {
		mem, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
		addLabel(t, mem, 4, "ai/failed")
		mem.AddComment(4, "dev", "/ai retry")
		if _, err := svc.HandleIssue(ctx, 4); err != nil {
			t.Fatal(err)
		}
		endsWithBlock(t, lastComment(mem, 4), "`ai/failed`", "- `/ai retry`")
	})
	t.Run("fix sends a ticket in review back", func(t *testing.T) {
		mem, svc, _ := reviewSetup(t, &scriptRunner{})
		addLabel(t, mem, 4, "status/in-review")
		mem.AddComment(4, "dev", "/ai fix the lint target")
		if _, err := svc.HandleIssue(ctx, 4); err != nil {
			t.Fatal(err)
		}
		endsWithBlock(t, lastComment(mem, 4), "**In Progress** (`status/in-progress`)")
	})
	t.Run("migrate builds the block from the target version", func(t *testing.T) {
		mem, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
		svc.States.Catalog = migrationCatalog(t)
		svc.States.Project.Enabled = map[string]int{"feature": 2, "bug": 1}
		for _, name := range []string{"workflow/bug@1", "status/triage"} {
			if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: name}); err != nil {
				t.Fatal(err)
			}
		}
		mem.AddComment(4, "dev", "/ai migrate bug@1")
		if _, err := svc.HandleIssue(ctx, 4); err != nil {
			t.Fatal(err)
		}
		endsWithBlock(t, lastComment(mem, 4), "workflow `bug@1`", "**Fix** (`status/in-progress`)")
	})
}

func TestRepliesThatChangeNothingHaveNoBlock(t *testing.T) {
	t.Run("an ask answer", func(t *testing.T) {
		mem, svc := nextSetup(t, &fakeRunner{res: agent.Result{Text: "It is a CSV export."}})
		before := rawBody(t, mem, 5)
		reply := command(t, mem, svc, "/ai ask what is this?")
		noBlock(t, reply)
		// The answer reports a run, so the description gains its cost section, and nothing else.
		after := rawBody(t, mem, 5)
		if !strings.Contains(reply, "It is a CSV export.") || nextactions.Strip(after) != nextactions.Strip(before) || strings.Contains(after, nextactions.Begin) {
			t.Errorf("the answer is plain and the description untouched but for its cost section:\n%s\n---\n%s", reply, after)
		}
		if !strings.Contains(after, nextactions.CostBegin) {
			t.Errorf("the answer's run is counted in the cost section:\n%s", after)
		}
	})
	t.Run("an approve declined while the agent works", func(t *testing.T) {
		mem, svc := nextSetup(t, &scriptRunner{})
		refined(t, mem)
		addLabel(t, mem, 5, "ai/working")
		before := rawBody(t, mem, 5)
		reply := command(t, mem, svc, "/ai approve")
		noBlock(t, reply)
		if !strings.Contains(reply, "still working") || rawBody(t, mem, 5) != before {
			t.Errorf("declined, description unchanged:\n%s", reply)
		}
	})
	t.Run("a command while the harness is paused", func(t *testing.T) {
		mem, svc := nextSetup(t, &scriptRunner{})
		svc.Paused = true
		reply := command(t, mem, svc, "/ai approve")
		noBlock(t, reply)
		if strings.Contains(rawBody(t, mem, 5), nextactions.Begin) {
			t.Error("a declined command leaves the description alone")
		}
	})
}

func TestAReplyOnAPullRequestNamesTheTicket(t *testing.T) {
	ctx := context.Background()
	mem, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "feat", Head: "ai/4-x", Base: "main"})
	if err != nil {
		t.Fatal(err)
	}
	addLabel(t, mem, 4, "ai/failed")
	mem.AddComment(pr.Number, "dev", "/ai retry")
	if _, err := svc.HandleIssue(ctx, pr.Number); err != nil {
		t.Fatal(err)
	}
	endsWithBlock(t, lastComment(mem, pr.Number), "Ticket #4 is in **In Progress**", "`ai/failed`")
	// The pull request's own description ends with the ticket's block, naming the ticket (FR-1).
	endsWithBlock(t, strings.TrimSpace(mem.Pulls[0].Body), "Ticket #4 is in **In Progress**", "`ai/failed`")
}

// The opt-in suites of the project config reach the block of the pull request, not the ticket's.
func TestThePullRequestBlockListsTheOptInSuites(t *testing.T) {
	ctx := context.Background()
	mem, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
	svc.States.Project.OptInTests = []optin.Suite{{Name: "claude-it", Command: "make test-claude-it", Paths: []string{"harness/agents/**"}}}
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "feat", Head: "ai/4-x", Base: "main"})
	if err != nil {
		t.Fatal(err)
	}
	mem.PullFiles = map[int64]forge.ChangedFiles{pr.Number: {Files: []forge.ChangedFile{{Path: "harness/agents/implementer.yaml"}}, Complete: true}}
	svc.syncNext(ctx, 4)
	if got := mem.Pulls[0].Body; !strings.Contains(got, "- `claude-it`: run `make test-claude-it` (for `harness/agents/implementer.yaml`)") {
		t.Errorf("the pull request's block lacks claude-it:\n%s", got)
	}
	if got := rawBody(t, mem, 4); strings.Contains(got, "claude-it") {
		t.Errorf("the ticket's block lists a suite:\n%s", got)
	}
}

func TestTheSweepAddsTheBlockToTheFailure(t *testing.T) {
	ctx := context.Background()
	mem, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	mem.AddComment(4, "ai-bot", "⏳ The `implementer` agent is working on this ticket. [Run log](https://git/run/9)\n\n"+runTag("implementer", 1, 1))
	addLabel(t, mem, 4, "ai/working")

	next := &NextActions{Catalog: svc.States.Catalog, Plans: svc.Agents.Plans}
	if n, err := sweepStale(ctx, mem, "ai-bot", start.Add(2*time.Hour), time.Hour, next); err != nil || n != 1 {
		t.Fatalf("SweepStale = %d, %v", n, err)
	}
	c := lastComment(mem, 4)
	endsWithBlock(t, c, "`ai/failed`", "- `/ai retry`")
	if !strings.Contains(c, "This run never reported") {
		t.Errorf("the failure text stays:\n%s", c)
	}
	if blk := descriptionBlock(t, mem, 4); !strings.Contains(blk, "`ai/failed`") {
		t.Errorf("the description block follows ai/failed:\n%s", blk)
	}
}

func TestAgentTasksNeverHoldTheBlock(t *testing.T) {
	blk := nextactions.Build(nextactions.Ticket{})
	// The cost section sits above the block, and is left out too (AC-17).
	body := "Do the thing.\n\n" + costSection(costFigures{own: &spend{total: 2, count: 1}}) + "\n\n" + blk + "\n"
	is := forge.Issue{Number: 4, Title: "t", Body: body}
	comments := []forge.Comment{{ID: 1, Author: "ai-bot", Body: "✅ done\n\n" + blk}}
	pr := forge.PullRequest{Number: 9, Head: "ai/4-t", Base: "main"}
	tasks := map[string]string{
		"implementer": WorkTask("o/r", is, comments, "ai/4-t", false, nil).String(),
		"reproducer":  ReproduceTask("o/r", is, comments, "ai/4-t", false, nil).String(),
		"reviewer":    ReviewTask("o/r", is, pr, "checks", firstRound).String(),
		"assistant":   AskTask("o/r", is, comments, Command{CommentID: 2, Author: "dev", Args: "why?"}).String(),
	}
	for name, task := range tasks {
		if strings.Contains(task, nextactions.Begin) || strings.Contains(task, "Next possible actions") {
			t.Errorf("%s task holds the block:\n%s", name, task)
		}
		if strings.Contains(task, nextactions.CostBegin) || strings.Contains(task, "Cost so far") {
			t.Errorf("%s task holds the cost section:\n%s", name, task)
		}
		if !strings.Contains(task, "Do the thing.") {
			t.Errorf("%s task lost the ticket:\n%s", name, task)
		}
	}
	refinedPart, original := splitBody(body)
	if refinedPart != "" || original != "Do the thing." {
		t.Errorf("an unrefined body is all original, without the block: %q, %q", refinedPart, original)
	}
}
