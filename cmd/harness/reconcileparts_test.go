package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/boardsync"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// readyPart is ticket #5, split under `auto`, whose part #6 is ready to merge and unblocks #7. It returns
// the pull request of #6 and the steps of one reconcile with a value of HARNESS_PAUSED.
func readyPart(t *testing.T) (mem *forge.Memory, pull int64, reconcile func(paused string, agents bool) error, logs *bytes.Buffer) {
	t.Helper()
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cat, proj, agents := blockFixture(t)
	mem, logs = forge.NewMemory(workflow.ExclusiveScopes), &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(logs, nil))
	must(boardsync.New(mem, cat, proj, log).SyncLabels(ctx))

	const parent, branch = "feature/5-x", "ai/6-part"
	mem.AddIssue(5, true, "workflow/feature@11", "status/split")
	mem.AddIssue(6, true, "workflow/feature@11", "status/in-review")
	mem.AddIssue(7, true, "workflow/feature@11", "status/todo")
	mem.LinkPart(6, 5)
	mem.LinkPart(7, 5)
	must(mem.AddBlockedBy(ctx, 7, 6))
	mem.SetFile("main", "README.md", "x")
	must(mem.CreateBranch(ctx, "main", parent, "plan", map[string]string{"plan.md": "plan"}))
	must(mem.CreateBranch(ctx, parent, branch, "feat: x", map[string]string{"x.go": "package x"}))
	mem.AddComment(5, "ai-bot", "<!-- ai-harness:parent-branch #5 "+parent+" -->\n<!-- ai-harness:waiting #7 -->")
	// As after the engine's split, the comment that holds the record is older than #7. The memory forge dates
	// label events with a clock of its own.
	mem.SetCreated(5, 0, mem.Events[7][0].CreatedAt.Add(-time.Minute))
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: branch, Base: parent, Body: "Refs #6"})
	must(err)
	head, err := mem.BranchHead(ctx, branch)
	must(err)
	mem.AddComment(6, "ai-bot", "**ai-harness**: the reviewer approved; the review count starts again.\n\n<!-- ai-harness:review-count #6 event=approve head="+head+" -->")
	mem.SetRun(forge.Run{ID: 1, Status: forge.RunCompleted, Conclusion: forge.RunSuccess, Commit: head, Workflow: "ci.yaml"})

	return mem, pr.Number, func(paused string, loaded bool) error {
		var engine *dispatch.Service
		if loaded {
			engine = &dispatch.Service{
				T: mem, Merges: mem, Agents: agents, Bot: mem.Bot, Log: log, Repo: mem.Repo(), LabelJobs: true,
				States: &dispatch.StateRunner{Catalog: cat, Project: proj},
			}
		}
		noCopy := func(context.Context) (dispatch.MergeCopy, func(), error) {
			return nil, nil, errors.New("no working copy is due")
		}
		return reconcileParts(ctx, dispatch.PartsDone{T: mem, Catalog: cat, Copy: noCopy, Log: log}, engine, paused, log)
	}, logs
}

// AC-20, FR-9, EC-14: the reconcile merges and starts parts only with a HARNESS_PAUSED that does not pause.
func TestReconcilePartsNeedsAnExplicitHarnessPaused(t *testing.T) {
	// An absent variable reads as the empty string.
	tests := map[string]struct {
		paused   string
		noAgents bool
		cause    string // "" when the part is merged
	}{
		"true":                   {paused: "true", cause: "HARNESS_PAUSED is set"},
		"absent or empty":        {paused: "", cause: "HARNESS_PAUSED is not passed"},
		"blank":                  {paused: "  ", cause: "HARNESS_PAUSED is not passed"},
		"false":                  {paused: "false"},
		"the agents do not load": {paused: "false", noAgents: true, cause: "the agents are not loaded"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			mem, pull, reconcile, logs := readyPart(t)
			if err := reconcile(tt.paused, !tt.noAgents); err != nil {
				t.Fatalf("%v\n%s", err, logs)
			}
			merged, err := mem.ListMergedPullRequests(ctx)
			if err != nil {
				t.Fatal(err)
			}
			want := tt.cause == ""
			if got := len(merged) == 1 && merged[0].Number == pull; got != want {
				t.Errorf("merged %t, want %t\n%s", got, want, logs)
			}
			waiting, err := mem.GetIssue(ctx, 7)
			if err != nil {
				t.Fatal(err)
			}
			if got := waiting.HasLabel("status/in-progress"); got != want {
				t.Errorf("the waiting part started %t, want %t\n%s", got, want, logs)
			}
			if !want && strings.Count(logs.String(), tt.cause) != 1 {
				t.Errorf("the log does not name the cause %q once:\n%s", tt.cause, logs)
			}
		})
	}
}

// TD-9: a paused reconcile keeps its other steps: it still closes a part that a person merged, and holds the
// start of the part it blocked.
func TestReconcilePartsPausedStillClosesMergedParts(t *testing.T) {
	ctx := context.Background()
	mem, pull, reconcile, logs := readyPart(t)
	head, err := mem.BranchHead(ctx, "ai/6-part")
	if err != nil {
		t.Fatal(err)
	}
	if err := mem.MergePullRequest(ctx, pull, head); err != nil {
		t.Fatal(err)
	}
	if err := reconcile("true", true); err != nil {
		t.Fatalf("%v\n%s", err, logs)
	}
	part, err := mem.GetIssue(ctx, 6)
	if err != nil {
		t.Fatal(err)
	}
	waiting, err := mem.GetIssue(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if part.Open || !waiting.HasLabel("status/todo") {
		t.Errorf("part open %t, waiting part %v\n%s", part.Open, waiting.Labels, logs)
	}
}
