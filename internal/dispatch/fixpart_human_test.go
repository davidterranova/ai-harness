package dispatch

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func humanSetup(t *testing.T) (*forge.Memory, *Service, forge.PullRequest) {
	t.Helper()
	mem, svc := v8Setup(t, &scriptRunner{replies: []agent.Result{{Text: "unused"}}}, &fakeWork{})
	return mem, svc, splitParent(t, mem, parentBranchOf5)
}

// AC-10: a permitted person's `/ai fix <what>` opens a fix part holding the instruction.
func TestFixCommandOnTheParentTicketOpensAFixPart(t *testing.T) {
	ctx := context.Background()
	mem, svc, _ := humanSetup(t)

	reply := command(t, mem, svc, "/ai fix export closed cards too")

	part := onlyPart(t, mem)
	for _, want := range []string{"export closed cards too", "asked by @dev", "## Acceptance criteria", "ai-harness:fix-part #5"} {
		if !strings.Contains(part.Body, want) {
			t.Errorf("the part body misses %q:\n%s", want, part.Body)
		}
	}
	if part.Title != "Changes requested on #5 by @dev" || !part.HasLabel("status/in-progress") || !part.HasLabel("workflow/feature@8") {
		t.Errorf("part %q labels %v", part.Title, part.Labels)
	}
	if status(mem, 5) != "status/split" {
		t.Errorf("status %s, want status/split", status(mem, 5))
	}
	if blockers, _ := mem.ListBlockedBy(ctx, 5); !reflect.DeepEqual(blockers.Local(), []int64{part.Number}) {
		t.Errorf("blocked by %v", blockers)
	}
	if !strings.Contains(reply, "fix part #") {
		t.Errorf("the reply does not link the part:\n%s", reply)
	}
	if len(svc.opened) != 1 {
		t.Errorf("opened %v: the part starts in this job", svc.opened)
	}
}

func TestFixCommandWithNoInstructionAsksForOne(t *testing.T) {
	mem, svc, _ := humanSetup(t)

	reply := command(t, mem, svc, "/ai fix")

	if ps, _ := mem.ListParts(context.Background(), 5); len(ps) != 0 || status(mem, 5) != "status/in-review" || !strings.Contains(reply, "Say what to change") {
		t.Errorf("parts %v, status %s, reply %q", ps, status(mem, 5), reply)
	}
}

// AC-23, EC-10: in Split with an open fix part, `/ai fix` lists the parts and creates nothing.
func TestFixCommandInSplitListsThePartsAndCreatesNothing(t *testing.T) {
	mem, svc, _ := humanSetup(t)
	command(t, mem, svc, "/ai fix first")
	part := onlyPart(t, mem)

	reply := command(t, mem, svc, "/ai fix second")

	onlyPart(t, mem)
	if !strings.Contains(reply, "Its parts") || !strings.Contains(reply, part.Title) {
		t.Errorf("the reply does not list the parts:\n%s", reply)
	}
}

// AC-11, TD-4: a permitted person's request-changes review opens a fix part from its body and the
// reviewer's line comments made since the ticket entered review.
func TestHumanReviewOpensAFixPartWithTheReviewersLineComments(t *testing.T) {
	ctx := context.Background()
	mem, svc, pr := humanSetup(t)
	long := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	mem.AddLineComment(pr.Number, forge.LineComment{Author: "dev", Body: "from an earlier stay", Path: "old.go", Line: 1, CreatedAt: long})
	mem.AddLineComment(pr.Number, forge.LineComment{Author: "dev", Body: "handle the nil case", Path: "a.go", Line: 7, URL: "https://git/c/1"})
	mem.AddLineComment(pr.Number, forge.LineComment{Author: "dev", Body: "stale now", Path: "b.go", Line: 2, Outdated: true})
	mem.AddLineComment(pr.Number, forge.LineComment{Author: "dev", Body: "/ai ask why", Path: "c.go", Line: 3})
	mem.AddLineComment(pr.Number, forge.LineComment{Author: "someone", Body: "not the reviewer", Path: "d.go", Line: 4})
	mem.AddReview(pr.Number, "dev", forge.ReviewRequestChanges, "The export is wrong.")

	moved, err := svc.Rework(ctx, 5)

	if err != nil || !moved {
		t.Fatalf("Rework = %t, %v", moved, err)
	}
	part := onlyPart(t, mem)
	for _, want := range []string{"The export is wrong.", "`a.go:7`: handle the nil case", "https://git/c/1", "`b.go:2` (outdated): stale now", "pullrequestreview-"} {
		if !strings.Contains(part.Body, want) {
			t.Errorf("the part body misses %q:\n%s", want, part.Body)
		}
	}
	for _, not := range []string{"earlier stay", "/ai ask", "not the reviewer"} {
		if strings.Contains(part.Body, not) {
			t.Errorf("the part body holds %q:\n%s", not, part.Body)
		}
	}
	if part.Title != "Changes requested on #5 by @dev" || status(mem, 5) != "status/split" {
		t.Errorf("part %q, status %s", part.Title, status(mem, 5))
	}
}

func TestHumanReviewWithoutAPermissionOpensNothing(t *testing.T) {
	ctx := context.Background()
	mem, svc, pr := humanSetup(t)
	svc.AllowedUsers = nil
	mem.AddReview(pr.Number, "stranger", forge.ReviewRequestChanges, "no")

	_, _ = svc.Rework(ctx, 5)

	if ps, _ := mem.ListParts(ctx, 5); len(ps) != 0 {
		t.Errorf("parts %v", ps)
	}
}

// A human review that loses the claim to an open round says so, once.
func TestHumanReviewThatLosesTheClaimSaysSoOnce(t *testing.T) {
	ctx := context.Background()
	mem, svc, pr := humanSetup(t)
	events, _ := mem.LabelEvents(ctx, 5)
	mem.AddComment(5, "ai-bot", "claim\n\n"+fmt.Sprintf(fixRoundFmt, 5, entryID(events, "status/in-review"), sourceReview, 999))
	mem.AddReview(pr.Number, "dev", forge.ReviewRequestChanges, "late")

	for i := 0; i < 2; i++ {
		if moved, err := svc.Rework(ctx, 5); err != nil || moved {
			t.Fatalf("Rework = %t, %v", moved, err)
		}
	}

	comments, _ := mem.ListComments(ctx, 5)
	if n := strings.Count(joinBodies(comments), "A fix round is already open"); n != 1 {
		t.Errorf("%d notes, want one", n)
	}
	if ps, _ := mem.ListParts(ctx, 5); len(ps) != 0 || status(mem, 5) != "status/in-review" {
		t.Errorf("parts %v, status %s", ps, status(mem, 5))
	}
}

// NFR-4: a failure of a human path reaches the ticket with ai/failed, and `/ai retry` finishes the
// round with one part.
func TestAFailedHumanFixRoundIsOnTheTicketAndRetryResumesIt(t *testing.T) {
	tests := map[string]struct {
		start func(t *testing.T, mem *forge.Memory, svc *Service, pr forge.PullRequest)
		want  string
	}{
		"review": {func(t *testing.T, mem *forge.Memory, svc *Service, pr forge.PullRequest) {
			mem.AddReview(pr.Number, "dev", forge.ReviewRequestChanges, "The export is wrong.")
			if _, err := svc.Rework(context.Background(), 5); err != nil {
				t.Fatalf("Rework: %v", err)
			}
		}, "The export is wrong."},
		"comment": {func(t *testing.T, mem *forge.Memory, svc *Service, pr forge.PullRequest) {
			command(t, mem, svc, "/ai fix handle closed cards")
		}, "handle closed cards"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc, pr := humanSetup(t)
			flaky := &blockFails{Memory: mem, fail: true}
			svc.T = flaky

			tt.start(t, mem, svc, pr)

			is, _ := mem.GetIssue(ctx, 5)
			if status(mem, 5) != "status/in-review" || !is.HasLabel("ai/failed") || !someComment(mem, 5, "the fix round stopped") {
				t.Fatalf("status %s, labels %v", status(mem, 5), is.Labels)
			}
			flaky.fail = false
			command(t, mem, svc, "/ai retry")
			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("RunState after the retry = %t, %v", ran, err)
			}
			part := onlyPart(t, mem)
			is, _ = mem.GetIssue(ctx, 5)
			if status(mem, 5) != "status/split" || is.HasLabel("ai/failed") {
				t.Errorf("status %s, labels %v", status(mem, 5), is.Labels)
			}
			if !strings.Contains(part.Body, tt.want) {
				t.Errorf("the resumed part lost %q:\n%s", tt.want, part.Body)
			}
		})
	}
}
