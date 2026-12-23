package dispatch

import (
	"context"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// earlierHandoff is a handoff of path whose patch no round of these tests posts again.
func earlierHandoff(path string) (string, string) {
	patch := "diff --git a/" + path + " b/" + path + "\n+an earlier round\n"
	return ciSection(ciChanges{path: patch}, ciNotInDiff, "on the branch"), patchDigest(patch)
}

// newestHandoff is the last handoff the bot wrote in a comment on pull request n.
func newestHandoff(t *testing.T, mem *forge.Memory, n int64) cihandoff.Handoff {
	t.Helper()
	comments, err := mem.ListComments(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	var texts []cihandoff.Text
	for _, c := range comments {
		if c.Author == "ai-bot" {
			texts = append(texts, cihandoff.Text{Body: c.Body, CommentID: c.ID})
		}
	}
	hs := cihandoff.Read(texts)
	if len(hs) == 0 {
		t.Fatalf("no handoff in the comments of #%d: %q", n, mem.Comments[n])
	}
	return hs[len(hs)-1]
}

// namesItsReplacement checks that text names d1 as replaced by the handoff d2 and no longer offers d1.
func namesItsReplacement(t *testing.T, what, text, d1, d2 string) {
	t.Helper()
	if !strings.Contains(text, cihandoff.ReplacedLead) || !strings.Contains(text, "`"+d2+"`") {
		t.Errorf("%s does not name %s as the replacement:\n%s", what, d2, text)
	}
	if strings.Contains(text, "`/ai apply-ci "+d1+"`") {
		t.Errorf("%s still offers %s:\n%s", what, d1, text)
	}
}

// An ordinary later round, with code and CI changes, goes through deliver: its handoff comment marks
// the description's round-1 handoff as replaced (AC-5, FR-5).
func TestALaterRoundMarksTheDescriptionsHandoff(t *testing.T) {
	ctx := context.Background()
	mem, work, _, svc := reworkSetup(t, "COMMIT: ci: x (#4)\n\nDone.", nil)
	work.changed = [][]string{{ciOnlyPath, "x.go"}, {"x.go"}}
	pr := mem.Pulls[0]
	earlier, d1 := earlierHandoff(ciOnlyPath)
	if err := mem.EditPullRequestBody(ctx, pr.Number, "Closes #4\n\n"+earlier); err != nil {
		t.Fatal(err)
	}
	runState(t, svc)
	if len(work.pushed) == 0 {
		t.Fatalf("the round pushed nothing: it did not go through deliver")
	}
	d2 := newestHandoff(t, mem, pr.Number)
	if d2.Digest == "" || d2.Digest == d1 {
		t.Fatalf("the round's handoff = %+v, want a new digest", d2)
	}
	namesItsReplacement(t, "the description", mem.Pulls[0].Body, d1, d2.Digest)
	if hs := cihandoff.Read([]cihandoff.Text{{Body: mem.Pulls[0].Body}}); len(hs) != 1 || hs[0].Digest != d1 {
		t.Errorf("the description's patch changed (AC-6): %+v", hs)
	}
}

// A conflict resolution posts its handoff in a comment, and marks the harness's earlier handoff
// comment as replaced; a person's description is never edited (AC-8, AC-9, FR-5, EC-9).
func TestAResolutionMarksTheHandoffsItReplaces(t *testing.T) {
	const path = ".github/workflows/x.yaml"
	earlier, d2 := earlierHandoff(path)
	tests := []struct {
		name   string
		person bool
	}{
		{"the harness's pull request (AC-8)", false},
		{"a person's pull request (AC-9)", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			work := &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{path, "a.go"}, {"a.go"}}}
			e := newResolveEnv(t, "status/in-review", work, agent.Result{Text: resolution, Turns: 3})
			on, pull := int64(5), e.pr.Number
			description := "Closes #5"
			if tt.person {
				pull = e.ownPull(t)
				on = pull
				description = "A docs change.\n\n" + earlier
			}
			if err := e.mem.EditPullRequestBody(ctx, pull, description); err != nil {
				t.Fatal(err)
			}
			e.mem.AddComment(pull, "ai-bot", "An earlier resolution.\n\n"+earlier)
			e.command(t, on, "")
			got, err := e.mem.GetIssue(ctx, pull)
			if err != nil {
				t.Fatal(err)
			}
			d3 := newestHandoff(t, e.mem, pull)
			if d3.Digest == "" || d3.Digest == d2 {
				t.Fatalf("the resolution's handoff = %+v, want a new digest", d3)
			}
			var marked string
			for _, c := range e.mem.Comments[pull] {
				if strings.HasPrefix(c, "An earlier resolution.") {
					marked = c
				}
			}
			if tt.person {
				// A person's pull request offers no /ai apply-ci: the comment only names its replacement.
				if !strings.Contains(marked, cihandoff.ReplacedLead) || !strings.Contains(marked, "`"+d3.Digest+"`") {
					t.Errorf("the earlier comment does not name %s:\n%s", d3.Digest, marked)
				}
				if got.Body != description {
					t.Errorf("a person's description was edited:\n%s", got.Body)
				}
				return
			}
			namesItsReplacement(t, "the earlier comment", marked, d2, d3.Digest)
		})
	}
}
