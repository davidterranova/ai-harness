package dispatch

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// blockOf is the block a description holds, markers included.
func blockOf(t *testing.T, body string) string {
	t.Helper()
	blk, ok := nextactions.Current(body)
	if !ok {
		t.Fatalf("no block in:\n%s", body)
	}
	return blk
}

func TestAPullRequestTheEngineWritesEndsWithTheBlock(t *testing.T) {
	ctx := context.Background()
	t.Run("a description the engine is about to write", func(t *testing.T) {
		_, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
		got := svc.withNext(ctx, 4, "Closes #4\n\nA summary.")
		if !strings.HasPrefix(got, "Closes #4\n\nA summary.\n\n") {
			t.Errorf("the text before the block is kept:\n%s", got)
		}
		endsWithBlock(t, strings.TrimSpace(got), "Ticket #4 is in **In Progress**")
	})
	t.Run("a description that holds a block gets it replaced", func(t *testing.T) {
		_, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
		stale := "Closes #4\n\nA summary.\n\n" + nextactions.Begin + "\nold\n" + nextactions.End + "\n"
		got := svc.withNext(ctx, 4, stale)
		if strings.Contains(got, "old") || strings.Count(got, nextactions.Begin) != 1 {
			t.Errorf("description:\n%s", got)
		}
	})
	t.Run("unbalanced markers leave the text as it is", func(t *testing.T) {
		_, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
		broken := "Closes #4\n" + nextactions.Begin + "\nhalf"
		if got := svc.withNext(ctx, 4, broken); got != broken {
			t.Errorf("description:\n%s", got)
		}
	})
	t.Run("a harness/ignore ticket gets none", func(t *testing.T) {
		mem, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
		if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: labelIgnore}); err != nil {
			t.Fatal(err)
		}
		addLabel(t, mem, 4, labelIgnore)
		if got := svc.withNext(ctx, 4, "Closes #4"); got != "Closes #4" {
			t.Errorf("description:\n%s", got)
		}
	})
}

func TestTheImplementersPullRequestListsTheCIPatch(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: x (#4)\n\ny"}}}
	work := &fakeWork{changed: [][]string{{".gitea/workflows/ci.yaml", "Makefile"}, {"Makefile"}}}
	mem, svc := workSetup(t, runner, work, nil)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	pr := mem.Pulls[0]
	blocks := cihandoff.Blocks(pr.Body)
	if len(blocks) != 1 {
		t.Fatalf("patches in the description: %d\n%s", len(blocks), pr.Body)
	}
	digest := cihandoff.Digest(blocks[0].Patch)
	blk := blockOf(t, pr.Body)
	for _, want := range []string{"Ticket #4 is in **In Review**", "`/ai apply-ci " + digest + "`", "`.gitea/workflows/ci.yaml`", "in the description"} {
		if !strings.Contains(blk, want) {
			t.Errorf("the block misses %q:\n%s", want, blk)
		}
	}
	// FR-8: the report on the ticket gives the same command.
	if report := lastComment(mem, 4); !strings.Contains(report, "To apply it as is, comment `/ai apply-ci "+digest+"`") {
		t.Errorf("the report lacks the command:\n%s", report)
	}
}

func TestCINoteGivesTheCommandOrSaysTheyAreTooLarge(t *testing.T) {
	small := ciChanges{ciFile: patchFor(ciFile, ciBefore, ciAfter)}
	big := ciChanges{ciFile: strings.Repeat("+line\n", ciPatchLimit/6+1)}
	tests := []struct {
		name      string
		ci        ciChanges
		want      string
		unwanted  string
		wantExtra string
	}{
		{"a shown patch", small, "`/ai apply-ci " + patchDigest(small.patch()) + "`", "too large", "the patch is in somewhere"},
		{"a patch too large to show", big, "too large to apply by command", "/ai apply-ci", "the patch is in somewhere"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ciNote(tt.ci, "somewhere")
			if !strings.Contains(got, tt.want) || !strings.Contains(got, tt.wantExtra) || strings.Contains(got, tt.unwanted) {
				t.Errorf("ciNote = %q", got)
			}
		})
	}
}

func TestApplyCIUpdatesTheBlockOfThePullRequest(t *testing.T) {
	ctx := context.Background()
	t.Run("an applied patch leaves the block", func(t *testing.T) {
		e := newApplyEnv(t)
		pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
		e.svc.syncNext(ctx, 4)
		if blk := blockOf(t, e.mem.Pulls[0].Body); !strings.Contains(blk, "`/ai apply-ci "+e.digest+"`") {
			t.Fatalf("the patch is listed before:\n%s", blk)
		}
		e.command(t, pr.Number, e.digest)
		body := e.mem.Pulls[0].Body
		if blk := blockOf(t, body); strings.Contains(blk, "/ai apply-ci") || strings.Contains(blk, "CI changes to apply") {
			t.Errorf("the applied patch is still listed:\n%s", blk)
		}
		if !strings.Contains(body, "digest="+e.digest) {
			t.Errorf("the handoff is marked applied:\n%s", body)
		}
	})
	t.Run("a declined command leaves the description as it is", func(t *testing.T) {
		e := newApplyEnv(t)
		pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
		e.svc.syncNext(ctx, 4)
		before := e.mem.Pulls[0].Body
		e.command(t, pr.Number, "0123456789ab")
		if got := e.mem.Pulls[0].Body; got != before {
			t.Errorf("description changed:\n%s", got)
		}
	})
}

// listFails is a forge whose open pull requests cannot be listed.
type listFails struct{ *forge.Memory }

func (listFails) ListPullRequests(context.Context) ([]forge.PullRequest, error) {
	return nil, errors.New("boom")
}

func TestAFailureToReadThePullRequestsDoesNotFailTheReport(t *testing.T) {
	ctx := context.Background()
	mem, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
	var logs bytes.Buffer
	svc.T = listFails{mem}
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	claim, err := mem.Comment(ctx, 4, "⏳ working")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.finishRun(ctx, 4, claim.ID, "✅ done"); err != nil {
		t.Fatalf("finishRun: %v", err)
	}
	endsWithBlock(t, lastComment(mem, 4), "This ticket is in **In Progress**")
	if !strings.Contains(lastComment(mem, 4), "✅ done") {
		t.Errorf("the report is written:\n%s", lastComment(mem, 4))
	}
	if !strings.Contains(rawBody(t, mem, 4), nextactions.Begin) {
		t.Error("the ticket's block is written")
	}
	if out := logs.String(); !strings.Contains(out, "level=ERROR") || !strings.Contains(out, "issue=4") || !strings.Contains(out, "error=") {
		t.Errorf("the failure is logged with the ticket and the error:\n%s", out)
	}
}

func TestAgentsNeverReadTheBlockOfAPullRequest(t *testing.T) {
	blk := nextactions.Build(nextactions.Ticket{Number: 4, Open: true})
	pr := forge.PullRequest{Number: 9, Head: "ai/4-t", Base: "main", Body: "Closes #4\n\nA summary.\n\n" + blk + "\n"}
	is := forge.Issue{Number: 4, Title: "t", Body: "Do the thing."}
	tasks := map[string]string{
		"implementer": task{descriptionTask(pr)}.String(),
		"reviewer":    ReviewTask("o/r", is, pr, "checks", firstRound).String(),
		"assistant":   AskPullTask("o/r", pullAsk{PR: pr}, nil, Command{CommentID: 2, Author: "dev", Args: "why?"}).String(),
	}
	for name, task := range tasks {
		if strings.Contains(task, nextactions.Begin) || strings.Contains(task, "Next possible actions") {
			t.Errorf("%s task holds the block:\n%s", name, task)
		}
		if !strings.Contains(task, "A summary.") {
			t.Errorf("%s task lost the description:\n%s", name, task)
		}
	}
}
