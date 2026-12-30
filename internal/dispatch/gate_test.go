package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// logTo makes svc log into a buffer the test reads.
func logTo(svc *Service) *bytes.Buffer {
	var buf bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&buf, nil))
	return &buf
}

// gateOf is the "Before merging" block a description starts with, or "" when it does not start with one.
func gateOf(body string) string {
	if !strings.HasPrefix(body, nextactions.GateBegin) {
		return ""
	}
	g, _ := nextactions.CurrentGate(body)
	return g
}

// pull reads pull request n of the in-memory forge.
func pull(t *testing.T, mem *forge.Memory, n int64) forge.PullRequest {
	t.Helper()
	for _, pr := range mem.Pulls {
		if pr.Number == n {
			return pr
		}
	}
	t.Fatalf("no pull request #%d", n)
	return forge.PullRequest{}
}

// readyFailingForge fails MarkPullRequestReady.
type readyFailingForge struct{ *forge.Memory }

func (f readyFailingForge) MarkPullRequestReady(context.Context, int64) error {
	return errors.New("the platform said no")
}

// AC-1, AC-2, FR-1, FR-6, FR-8: a first round with a handoff opens a draft whose description starts
// with the block, the patch staying in its section and the next-actions block at the end.
func TestAFirstRoundWithAHandoffOpensADraft(t *testing.T) {
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: x (#4)\n\ny"}}}
	work := &fakeWork{changed: [][]string{{".gitea/workflows/ci.yaml", "Makefile"}, {"Makefile"}}}
	mem, svc := workSetup(t, runner, work, nil)
	log := logTo(svc)
	runState(t, svc)
	pr := mem.Pulls[0]
	if !pr.Draft {
		t.Error("the pull request is not a draft")
	}
	blocks := cihandoff.Blocks(pr.Body)
	if len(blocks) != 1 {
		t.Fatalf("patches in the description: %d", len(blocks))
	}
	digest := cihandoff.Digest(blocks[0].Patch)
	gate := gateOf(pr.Body)
	mustContain(t, "the block", gate, "⚠️ **Before merging**", "`.gitea/workflows/ci.yaml`", "`/ai apply-ci "+digest+"`", "`/ai dismiss-ci "+digest+"`", "the description")
	stripped := nextactions.Strip(pr.Body)
	if !strings.HasPrefix(stripped, "Closes #4\n\ny") || !strings.HasSuffix(pr.Body, nextactions.End+"\n") {
		t.Errorf("description:\n%s", pr.Body)
	}
	// AC-3, FR-8: the patch stays in the CI section, below the summary.
	if section := strings.Index(stripped, "ai-harness:ci-handoff"); section < 0 || strings.Index(stripped, "\ny") > section || !strings.Contains(stripped[section:], blocks[0].Patch) {
		t.Errorf("the CI section is not below the summary:\n%s", stripped)
	}
	mustContain(t, "log", log.String(), "opened the pull request as a draft", "issue=4", "pull=900")
}

// AC-11, EC-6: a first round whose handoff is too large to show opens a draft whose block gives the
// files and the by-hand step, with no digest.
func TestAFirstRoundWithAHandoffTooLargeToShowOpensADraft(t *testing.T) {
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: x (#4)\n\ny"}}}
	work := &fakeWork{changed: [][]string{{ciFile, "Makefile"}, {"Makefile"}},
		patches: map[string]string{ciFile: patchFor(ciFile, ciBefore, strings.Repeat("line\n", ciPatchLimit/5+1))}}
	mem, svc := workSetup(t, runner, work, nil)
	runState(t, svc)
	pr := mem.Pulls[0]
	if !pr.Draft {
		t.Error("the pull request is not a draft")
	}
	gate := gateOf(pr.Body)
	mustContain(t, "the block", gate, "`"+ciFile+"`", "make the change by hand, then mark this pull request ready, or comment `/ai fix`")
	if strings.Contains(gate, "/ai apply-ci") || strings.Contains(gate, "/ai dismiss-ci") {
		t.Errorf("the block offers a command for a patch it cannot show:\n%s", gate)
	}
}

// AC-12, TD-7: a platform without drafts gets the pull request ready, with the block, and the report
// says it could not be made a draft; the run does not fail.
func TestAFirstRoundOnAPlatformWithoutDrafts(t *testing.T) {
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: x (#4)\n\ny"}}}
	work := &fakeWork{changed: [][]string{{".gitea/workflows/ci.yaml", "Makefile"}, {"Makefile"}}}
	mem, svc := workSetup(t, runner, work, nil)
	mem.NoDrafts = true
	log := logTo(svc)
	runState(t, svc)
	if len(mem.Pulls) != 1 {
		t.Fatalf("pull requests = %d, want 1", len(mem.Pulls))
	}
	pr := mem.Pulls[0]
	if pr.Draft || gateOf(pr.Body) == "" {
		t.Errorf("draft %t, description:\n%s", pr.Draft, pr.Body)
	}
	mustContain(t, "report", lastComment(mem, 4), "could not be made a draft", "✅ **The `implementer` agent opened")
	if is := ticket4(t, mem); is.HasLabel("ai/failed") {
		t.Errorf("labels = %v", is.Labels)
	}
	mustContain(t, "log", log.String(), "level=WARN", "the platform has no drafts", "error=")
}

// AC-1: a first round with no handoff opens a ready pull request without the block.
func TestAFirstRoundWithoutAHandoffOpensReady(t *testing.T) {
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: x (#4)\n\ny"}}}
	mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"Makefile"}}}, nil)
	runState(t, svc)
	if pr := mem.Pulls[0]; pr.Draft || strings.Contains(pr.Body, nextactions.GateBegin) {
		t.Errorf("draft %t, description:\n%s", pr.Draft, pr.Body)
	}
}

// AC-4, FR-2, EC-12: a later round that hands CI changes over, whether it changed other files too
// (deliver) or only CI files (handOver), turns the ready pull request into a draft, and its
// description then starts with the block, which points at the comment.
func TestALaterRoundWithAHandoffMakesADraft(t *testing.T) {
	for _, tt := range []struct {
		name, reply string
		changed     [][]string
	}{
		{name: "a CI-only round", reply: "COMMIT: ci: x (#4)\n\nDone."},
		{name: "a CI-only round with a new description", reply: "COMMIT: ci: x (#4)\n\nDone.\n\nPR_DESCRIPTION:\n## Summary\n\nNew."},
		{name: "a round that changed other files too", reply: "COMMIT: ci: x (#4)\n\nDone.", changed: [][]string{{ciOnlyPath, "Makefile"}, {"Makefile"}}},
		{name: "a round that changed other files too, with a new description", reply: "COMMIT: ci: x (#4)\n\nDone.\n\nPR_DESCRIPTION:\n## Summary\n\nNew.", changed: [][]string{{ciOnlyPath, "Makefile"}, {"Makefile"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mem, work, svc, pr := ciRoundSetup(t, tt.reply)
			if tt.changed != nil {
				work.changed = tt.changed
			}
			log := logTo(svc)
			runState(t, svc)
			got := pull(t, mem, pr.Number)
			if !got.Draft {
				t.Error("the pull request is not a draft")
			}
			mustContain(t, "the block", gateOf(got.Body), "`"+ciOnlyPath+"`", "/ai apply-ci ", "[a comment](")
			mustContain(t, "log", log.String(), "made the pull request a draft while CI changes wait", "issue=4", "pull=900")
		})
	}
}

// AC-12, NFR-2: a refused draft does not fail the later round; its report says so.
func TestALaterRoundWhoseDraftIsRefused(t *testing.T) {
	mem, _, svc, pr := ciRoundSetup(t, "COMMIT: ci: x (#4)\n\nDone.")
	mem.NoDrafts = true
	log := logTo(svc)
	runState(t, svc)
	if got := pull(t, mem, pr.Number); got.Draft || gateOf(got.Body) == "" {
		t.Errorf("draft %t, description:\n%s", got.Draft, got.Body)
	}
	mustContain(t, "report", lastComment(mem, 4), "could not be made a draft", "handed CI changes over")
	if is := ticket4(t, mem); is.HasLabel("ai/failed") || !is.HasLabel("status/in-review") {
		t.Errorf("labels = %v", is.Labels)
	}
	mustContain(t, "log", log.String(), "level=WARN", "cannot make the pull request a draft", "error=")
}

// AC-9, FR-7: a description the engine rewrites keeps the block first.
func TestARewrittenDescriptionKeepsTheBlockFirst(t *testing.T) {
	mem, _, _, svc := reworkSetup(t, "COMMIT: docs: x (#4)\n\nDone.\n\nPR_DESCRIPTION:\n## Summary\n\nNew.", nil)
	ci := ciChanges{ciFile: patchFor(ciFile, ciBefore, ciAfter)}
	gate := nextactions.BuildGate([]nextactions.Patch{{Digest: patchDigest(ci.patch()), Files: []string{ciFile}, Where: "the description"}})
	if err := mem.EditPullRequestBody(context.Background(), mem.Pulls[0].Number, gate+"\n\n"+mem.Pulls[0].Body+"\n\n"+ciSectionAt(ci, ciNotInDiff)); err != nil {
		t.Fatal(err)
	}
	runState(t, svc)
	got := mem.Pulls[0].Body
	if !strings.HasPrefix(got, gate+"\n\nCloses #4\n\n## Summary\n\nNew.") {
		t.Errorf("description:\n%s", got)
	}
}

// FR-12: the parent pull request of a split ticket keeps its draft status and gets no block.
func TestTheParentPullRequestIsNeverGated(t *testing.T) {
	mem, _, svc, pr := ciRoundSetup(t, "COMMIT: ci: x (#4)\n\nDone.")
	mem.AddComment(4, "ai-bot", "<!-- ai-harness:parent-branch #4 "+pr.Head+" -->")
	runState(t, svc)
	if got := pull(t, mem, pr.Number); got.Draft || strings.Contains(got.Body, nextactions.GateBegin) {
		t.Errorf("draft %t, description:\n%s", got.Draft, got.Body)
	}
}

// AC-24, AC-25, FR-12: a part's pull request into its parent branch is gated: a handoff makes it a
// draft and `/ai apply-ci` of its last handoff marks it ready, while the parent pull request stays the
// draft it was.
func TestAPartsPullRequestIsGatedAndItsParentLeftAlone(t *testing.T) {
	ctx := context.Background()
	ci := ciChanges{ciFile: patchFor(ciFile, ciBefore, ciAfter)}
	digest := patchDigest(ci.patch())
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: feat: export (#6)\n\nExports."}}}
	work := &fakeWork{changed: [][]string{{ciFile, "x.go"}, {"x.go"}}, patches: map[string]string{ciFile: ci[ciFile]}}
	mem, svc := v7Setup(t, runner, "status/split", work)
	parent := splitParent(t, mem, parentBranchOf5)
	mem.AddIssue(6, true, "workflow/feature@7", "status/in-progress")
	mem.LinkPart(6, 5)

	if ran, err := svc.RunState(ctx, 6); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	part, err := mem.FindPullRequest(ctx, "ai/6-issue-6")
	if err != nil || part.Base != parentBranchOf5 {
		t.Fatalf("part's pull request = %+v, %v", part, err)
	}
	if !part.Draft {
		t.Error("AC-24: the part's pull request is not a draft")
	}
	mustContain(t, "the part's block", gateOf(part.Body), "/ai apply-ci "+digest)
	if got := pull(t, mem, parent.Number); !got.Draft || strings.Contains(got.Body, nextactions.GateBegin) {
		t.Errorf("AC-24: the parent pull request: draft %t, description:\n%s", got.Draft, got.Body)
	}

	mem.SetFile(part.Head, ciFile, ciBefore)
	mem.AddComment(part.Number, "dev", "/ai apply-ci "+digest)
	if _, err := svc.HandleIssue(ctx, part.Number); err != nil {
		t.Fatalf("HandleIssue: %v", err)
	}
	mustContain(t, "reply", lastComment(mem, part.Number), "✅ Applied the CI changes")
	if got := pull(t, mem, part.Number); got.Draft || strings.Contains(got.Body, nextactions.GateBegin) {
		t.Errorf("AC-25: the part's pull request: draft %t, description:\n%s", got.Draft, got.Body)
	}
	if got := pull(t, mem, parent.Number); !got.Draft {
		t.Error("AC-25: the parent pull request is no longer a draft")
	}
}

// AC-26, EC-14: `/ai resolve-conflicts` that hands CI changes over on a split ticket's parent pull
// request leaves its draft status as it is and adds no block.
func TestAResolutionOnTheParentPullRequestLeavesItsDraftStatus(t *testing.T) {
	for _, draft := range []bool{false, true} {
		t.Run(fmt.Sprintf("draft %t", draft), func(t *testing.T) {
			e := newResolveEnv(t, "status/in-review", &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{".github/workflows/x.yaml", "a.go"}, {"a.go"}}},
				agent.Result{Text: "a.go: kept both"})
			e.mem.AddComment(5, "ai-bot", fmt.Sprintf(parentBranchMarker, 5, e.pr.Head))
			if draft {
				if err := e.mem.MarkPullRequestDraft(context.Background(), e.pr.Number); err != nil {
					t.Fatal(err)
				}
			}
			e.command(t, e.pr.Number, "")
			got := pull(t, e.mem, e.pr.Number)
			if got.Draft != draft || strings.Contains(got.Body, nextactions.GateBegin) {
				t.Errorf("draft %t, description:\n%s", got.Draft, got.Body)
			}
			if !strings.Contains(strings.Join(e.mem.Comments[e.pr.Number], "\n"), ".github/workflows/x.yaml") {
				t.Error("the handoff was not posted")
			}
		})
	}
}

// AC-4, FR-2: `/ai resolve-conflicts` that hands CI changes over makes the pull request a draft.
func TestAResolutionWithAHandoffMakesADraft(t *testing.T) {
	e := newResolveEnv(t, "status/in-review", &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{".github/workflows/x.yaml", "a.go"}, {"a.go"}}},
		agent.Result{Text: "a.go: kept both"})
	e.command(t, e.pr.Number, "")
	got := pull(t, e.mem, e.pr.Number)
	if !got.Draft {
		t.Error("the pull request is not a draft")
	}
	mustContain(t, "the block", gateOf(got.Body), "`.github/workflows/x.yaml`", "/ai apply-ci ")
}

// FR-4, EC-13, TD-4: hold counts a handoff too large to show, and leaves alone a pull request that is
// not open or that a person opened.
func TestHoldPull(t *testing.T) {
	ctx := context.Background()
	big := ciChanges{ciFile: patchFor(ciFile, ciBefore, strings.Repeat("line\n", ciPatchLimit/5+1))}
	for _, tt := range []struct {
		name      string
		author    string
		closed    bool
		wantDraft bool
	}{
		{name: "a handoff too large to show is pending", author: "ai-bot", wantDraft: true},
		{name: "a person's pull request is left alone", author: "dev"},
		{name: "a closed pull request is left alone", author: "ai-bot", closed: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newApplyEnv(t)
			pr, err := e.mem.CreatePullRequest(ctx, forge.PullRequest{Head: ciHead, Base: "main", Body: "Closes #4", Author: tt.author})
			if err != nil {
				t.Fatal(err)
			}
			e.mem.AddComment(pr.Number, "ai-bot", ciSection(big, ciNotInDiff, "on the branch"))
			if tt.closed {
				e.mem.Pulls[0].Open = false
			}
			if note := e.svc.holdPull(ctx, 4, pr); note != "" {
				t.Errorf("note = %q", note)
			}
			got := e.mem.Pulls[0]
			if got.Draft != tt.wantDraft || (gateOf(got.Body) != "") != tt.wantDraft {
				t.Fatalf("draft %t, description:\n%s", got.Draft, got.Body)
			}
			if tt.wantDraft {
				mustContain(t, "the block", gateOf(got.Body), "too large to show; make the change by hand, then mark this pull request ready, or comment `/ai fix`")
			}
		})
	}
}

// AC-5, AC-6, AC-7, FR-3: `/ai apply-ci` of the last pending handoff marks the draft ready and removes
// the block; while one remains, it stays a draft and the block lists what remains.
func TestApplyCIReleasesTheGate(t *testing.T) {
	ctx := context.Background()
	other := ciChanges{".github/workflows/other.yaml": patchFor(".github/workflows/other.yaml", "a\n", "b\n")}
	for _, tt := range []struct {
		name      string
		another   bool
		ready     bool // the pull request was marked ready by hand before the command
		byHand    bool // a person made the pull request a draft, the engine did not hold it
		wantDraft bool
	}{
		{name: "the last pending handoff marks it ready", wantDraft: false},
		{name: "another pending handoff keeps it a draft", another: true, wantDraft: true},
		{name: "a ready pull request is never made a draft", another: true, ready: true, wantDraft: false},
		{name: "a draft a person made is marked ready", byHand: true, wantDraft: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newApplyEnv(t)
			log := logTo(e.svc)
			pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
			if tt.another {
				e.mem.AddComment(pr.Number, "ai-bot", ciSection(other, ciNotInDiff, "on the branch"))
			}
			if tt.byHand {
				if err := e.mem.MarkPullRequestDraft(ctx, pr.Number); err != nil {
					t.Fatal(err)
				}
			} else if note := e.svc.holdPull(ctx, 4, pr); note != "" {
				t.Fatalf("hold: %s", note)
			}
			if tt.ready {
				if err := e.mem.MarkPullRequestReady(ctx, pr.Number); err != nil {
					t.Fatal(err)
				}
			}
			e.command(t, pr.Number, e.digest)
			got := pull(t, e.mem, pr.Number)
			if got.Draft != tt.wantDraft {
				t.Errorf("draft = %t, want %t", got.Draft, tt.wantDraft)
			}
			gate := gateOf(got.Body)
			if tt.another {
				mustContain(t, "the block", gate, ".github/workflows/other.yaml")
				if strings.Contains(gate, e.digest) {
					t.Errorf("the block still lists the applied handoff:\n%s", gate)
				}
			} else {
				if strings.Contains(got.Body, nextactions.GateBegin) {
					t.Errorf("the block is left:\n%s", got.Body)
				}
				mustContain(t, "log", log.String(), "marked the pull request ready", "issue=4", "pull=900")
			}
			mustContain(t, "reply", lastComment(e.mem, pr.Number), "✅ Applied the CI changes")
		})
	}
}

// AC-17, EC-8: `/ai apply-ci` with a wrong digest is refused before release, so the draft status and
// the block stay as they were.
func TestARefusedApplyCILeavesTheGateAlone(t *testing.T) {
	ctx := context.Background()
	e := newApplyEnv(t)
	pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
	if note := e.svc.holdPull(ctx, 4, pr); note != "" {
		t.Fatalf("hold: %s", note)
	}
	before := pull(t, e.mem, pr.Number)
	if !before.Draft || gateOf(before.Body) == "" {
		t.Fatalf("draft %t, description:\n%s", before.Draft, before.Body)
	}
	e.command(t, pr.Number, "000000000000")
	got := pull(t, e.mem, pr.Number)
	if !got.Draft || got.Body != before.Body {
		t.Errorf("draft %t, description:\n%s\nwant:\n%s", got.Draft, got.Body, before.Body)
	}
	if len(e.work.applies) != 0 {
		t.Errorf("applied: %s", e.written())
	}
}

// AC-10, EC-5: a later handoff that names every file of the earlier one wholly replaces it: the block
// lists only the later one, and the pull request stays a draft.
func TestAWhollyReplacedHandoffLeavesTheBlock(t *testing.T) {
	ctx := context.Background()
	e := newApplyEnv(t)
	pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
	if note := e.svc.holdPull(ctx, 4, pr); note != "" {
		t.Fatalf("hold: %s", note)
	}
	later := ciChanges{ciFile: patchFor(ciFile, ciBefore, "on: [push]\n")}
	laterDigest := patchDigest(later.patch())
	e.mem.AddComment(pr.Number, "ai-bot", ciSection(later, ciNotInDiff, "on the branch"))
	if note := e.svc.holdPull(ctx, 4, pr); note != "" {
		t.Fatalf("hold: %s", note)
	}
	got := pull(t, e.mem, pr.Number)
	if !got.Draft {
		t.Error("the pull request is not a draft")
	}
	gate := gateOf(got.Body)
	mustContain(t, "the block", gate, "/ai apply-ci "+laterDigest)
	if strings.Contains(gate, e.digest) {
		t.Errorf("the block still lists the replaced handoff:\n%s", gate)
	}
}

// AC-13, NFR-2: a pull request that cannot be marked ready leaves the command's reply saying so.
func TestApplyCIWhenTheReadyMarkFails(t *testing.T) {
	ctx := context.Background()
	e := newApplyEnv(t)
	log := logTo(e.svc)
	pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
	if note := e.svc.holdPull(ctx, 4, pr); note != "" {
		t.Fatalf("hold: %s", note)
	}
	e.svc.T = readyFailingForge{e.mem}
	e.command(t, pr.Number, e.digest)
	got := pull(t, e.mem, pr.Number)
	if !got.Draft || strings.Contains(got.Body, nextactions.GateBegin) {
		t.Errorf("draft %t, description:\n%s", got.Draft, got.Body)
	}
	mustContain(t, "reply", lastComment(e.mem, pr.Number), "✅ Applied the CI changes", "could not be marked ready", "mark it ready by hand")
	mustContain(t, "log", log.String(), "level=WARN", "cannot mark the pull request ready", "error=")
}

// AC-14, AC-28, TD-1: the next-actions sync never changes the draft status of a pull request, nor adds
// or removes the block: a pull request a person marked ready stays ready with its block, and one
// opened before this release stays ready without one.
func TestTheSyncLeavesTheDraftStatusAlone(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		name     string
		held     bool // the engine held it, then a person marked it ready
		wantGate bool
	}{
		{name: "marked ready by hand while a handoff is pending", held: true, wantGate: true},
		{name: "opened before this release"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newApplyEnv(t)
			pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
			if tt.held {
				if note := e.svc.holdPull(ctx, 4, pr); note != "" {
					t.Fatalf("hold: %s", note)
				}
				if err := e.mem.MarkPullRequestReady(ctx, pr.Number); err != nil {
					t.Fatal(err)
				}
			}
			before := pull(t, e.mem, pr.Number)
			e.svc.syncNext(ctx, 4)
			got := pull(t, e.mem, pr.Number)
			if got.Draft || gateOf(got.Body) != gateOf(before.Body) || (gateOf(got.Body) != "") != tt.wantGate {
				t.Errorf("draft %t, description:\n%s", got.Draft, got.Body)
			}
			// The sync adds its own next-actions block at the end; the rest stays as it was.
			if strings.TrimSpace(nextactions.Strip(got.Body)) != strings.TrimSpace(nextactions.Strip(before.Body)) {
				t.Errorf("the description changed:\n%s\nwant:\n%s", got.Body, before.Body)
			}
		})
	}
}
