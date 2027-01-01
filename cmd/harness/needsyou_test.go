package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/boardsync"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// syncSetup is the board sync of sync-issue with the harness's own workflows and agents, and its log.
// The label needs/you does not exist yet.
func syncSetup(t *testing.T) (*forge.Memory, *boardsync.Service, *bytes.Buffer) {
	t.Helper()
	ctx := context.Background()
	cat, proj, agents := blockFixture(t)
	proj.Enabled["bug"] = 2
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.Bot = "ai-bot"
	logs := &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(logs, nil))
	for _, spec := range append(boardsync.LabelSpecs(cat, proj), forge.LabelSpec{Name: nextactions.LabelQueued}) {
		if spec.Name == nextactions.LabelNeedsYou {
			continue
		}
		if _, err := mem.EnsureLabel(ctx, spec); err != nil {
			t.Fatal(err)
		}
	}
	svc := boardsync.New(mem, cat, proj, log)
	svc.Bot, svc.Plans = mem.Bot, agents.Plans
	svc.Facts = turnFacts(mem, cat, proj, agents, mem.Bot, true, func(string) string { return "" }, log)
	return mem, svc, logs
}

func syncTicket(t *testing.T, svc *boardsync.Service, n int64, actor string) {
	t.Helper()
	if _, err := svc.SyncIssue(context.Background(), n, actor, true); err != nil {
		t.Fatal(err)
	}
}

func labelsOf(t *testing.T, mem *forge.Memory, n int64) []string {
	t.Helper()
	is, err := mem.GetIssue(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	return is.Labels
}

func needsYou(t *testing.T, mem *forge.Memory, n int64) bool {
	t.Helper()
	return slices.Contains(labelsOf(t, mem, n), nextactions.LabelNeedsYou)
}

// AC-1, AC-2, AC-7, AC-12, AC-13, AC-14, AC-28 of #727: a sync decides the label from the ai/* label and
// the state. A ticket that just entered a state with an agent has that agent due (EC-3).
func TestSyncIssueSetsNeedsYou(t *testing.T) {
	tests := []struct {
		name, ref, state, ai string
		want                 bool
	}{
		{"needs input in In Progress", "feature@11", "in-progress", nextactions.LabelNeedsInput, true},
		{"failed in Todo", "feature@11", "todo", nextactions.LabelFailed, true},
		{"paused in Split", "feature@11", "split", nextactions.LabelPaused, true},
		{"failed in review", "feature@11", "in-review", nextactions.LabelFailed, true},
		{"a bug in Confirm", "bug@2", "confirm", "", true},
		{"Todo", "feature@11", "todo", "", false},
		{"Backlog", "feature@11", "backlog", "", false},
		{"Triage", "bug@2", "triage", "", false},
		{"Split", "feature@11", "split", "", false},
		{"AC-14: just moved to In Progress", "feature@11", "in-progress", "", false},
		{"queued", "feature@11", "in-progress", nextactions.LabelQueued, false},
		{"working", "feature@11", "refinement", nextactions.LabelWorking, false},
		{"deferred", "feature@11", "refinement", nextactions.LabelDeferred, false},
	}
	for _, tt := range tests {
		for _, had := range []bool{false, true} {
			name := tt.name
			if had {
				name += ", with the label"
			}
			t.Run(name, func(t *testing.T) {
				mem, svc, logs := syncSetup(t)
				labels := []string{"workflow/" + tt.ref, "status/" + tt.state}
				if tt.ai != "" {
					labels = append(labels, tt.ai)
				}
				if had {
					if _, err := mem.EnsureLabel(context.Background(), nextactions.NeedsYouSpec); err != nil {
						t.Fatal(err)
					}
					labels = append(labels, nextactions.LabelNeedsYou)
				}
				mem.AddIssue(4, true, labels...)
				syncTicket(t, svc, 4, "")
				if got := needsYou(t, mem, 4); got != tt.want {
					t.Errorf("needs/you = %t, want %t (labels %v)", got, tt.want, labelsOf(t, mem, 4))
				}
				if tt.ai != "" && !slices.Contains(labelsOf(t, mem, 4), tt.ai) {
					t.Errorf("%s is gone: %v", tt.ai, labelsOf(t, mem, 4))
				}
				changes := strings.Count(logs.String(), "msg=\"label updated\"")
				if want := map[bool]int{true: 0, false: 1}[had == tt.want]; changes != want {
					t.Errorf("%d log entries on the label, want %d:\n%s", changes, want, logs)
				}
			})
		}
	}
}

// noActions is a platform where the bot may not read the CI, such as a GitHub App without the Actions
// permission.
type noActions struct{ *forge.Memory }

func (noActions) CommitRuns(context.Context, string) ([]forge.Run, error) {
	return nil, errors.New("runs: 403 Resource not accessible by integration")
}

// AC-21 of #728, EC-4, NFR-3: in review, the sync decides the label from the CI; when that cannot be read, the
// labels stay, the cause is logged and the sync succeeds.
func TestSyncIssueInReview(t *testing.T) {
	const branch = "ai/4-x"
	ctx := context.Background()
	for _, readable := range []bool{true, false} {
		for _, had := range []bool{false, true} {
			t.Run(fmt.Sprintf("CI readable %t, with the label %t", readable, had), func(t *testing.T) {
				mem, svc, logs := syncSetup(t)
				cat, proj, agents := blockFixture(t)
				proj.Autonomy = project.AutonomyStandard
				var client forge.Forge = mem
				if !readable {
					client = noActions{mem}
				}
				svc.Facts = turnFacts(client, cat, proj, agents, mem.Bot, true, func(string) string { return "" }, slog.New(slog.NewTextHandler(logs, nil)))
				labels := []string{"workflow/feature@11", "status/in-review"}
				if had {
					if _, err := mem.EnsureLabel(ctx, nextactions.NeedsYouSpec); err != nil {
						t.Fatal(err)
					}
					labels = append(labels, nextactions.LabelNeedsYou)
				}
				mem.AddIssue(4, true, labels...)
				mem.AddComment(4, "ai-bot", fmt.Sprintf("done\n\n%sagent=reviewer entry=%d round=1 -->", nextactions.RunTagPrefix, mem.Events[4][1].ID))
				mem.SetFile(branch, "a.go", "package a")
				if _, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: branch, Base: "main", Body: "Closes #4"}); err != nil {
					t.Fatal(err)
				}
				syncTicket(t, svc, 4, "")
				if want := readable || had; needsYou(t, mem, 4) != want {
					t.Errorf("needs/you = %t, want %t\n%s", !want, want, logs)
				}
				if warned := strings.Contains(logs.String(), "level=WARN") && strings.Contains(logs.String(), "runs: 403"); warned == readable {
					t.Errorf("cause logged: %t\n%s", warned, logs)
				}
			})
		}
	}
}

// conflictingCopy is a working copy where every trial merge conflicts. A trial merge calls nothing else.
type conflictingCopy struct{ dispatch.MergeCopy }

func (conflictingCopy) Discard(context.Context) error { return nil }

func (conflictingCopy) PrepareBranch(context.Context, string, string) (bool, error) { return true, nil }

func (conflictingCopy) MergeBase(context.Context, string, string) (gitops.MergeResult, error) {
	return gitops.MergeResult{Conflicts: []string{"a.go"}}, nil
}

// AC-30 of #728, TD-6: the last step of the reconcile has the working copy that confirms a conflict on a
// head with no CI run. Without the engine it has none, so the label stays as it is.
func TestTheReconcileConfirmsAConflictForNeedsYou(t *testing.T) {
	const branch = "ai/4-x"
	ctx := context.Background()
	for name, loaded := range map[string]bool{"the agents are loaded": true, "the agents do not load": false} {
		t.Run(name, func(t *testing.T) {
			mem, svc, logs := syncSetup(t)
			cat, proj, agents := blockFixture(t)
			proj.Autonomy = project.AutonomyStandard
			log := slog.New(slog.NewTextHandler(logs, nil))
			mem.AddIssue(4, true, "workflow/feature@11", "status/in-review")
			mem.AddComment(4, "ai-bot", fmt.Sprintf("done\n\n%sagent=reviewer entry=%d round=1 -->", nextactions.RunTagPrefix, mem.Events[4][1].ID))
			mem.SetFile("main", "a.go", "package a")
			mem.SetFile(branch, ".gitea/workflows/ci.yaml", "on: pull_request\n")
			pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: branch, Base: "main", Body: "Closes #4"})
			if err != nil {
				t.Fatal(err)
			}
			mem.SetMergeState(pr.Number, forge.MergeConflict)

			next := newNextActions(cat, proj, svc.Plans, log)
			next.Bot, next.Facts = mem.Bot, svc.Facts
			var engine *dispatch.Service
			if loaded {
				engine = &dispatch.Service{
					T: mem, Agents: agents, Bot: mem.Bot, Log: log, Repo: mem.Repo(), LabelJobs: true,
					States: &dispatch.StateRunner{Catalog: cat, Project: proj},
				}
			}
			reconcileNeedsYou(ctx, mem, *next, engine, func(context.Context) (dispatch.MergeCopy, func(), error) {
				return conflictingCopy{}, func() {}, nil
			})
			if got := needsYou(t, mem, 4); got != loaded {
				t.Errorf("needs/you = %t, want %t\n%s", got, loaded, logs)
			}
		})
	}
}

// AC-17: a failed part needs a person, its split ticket does not.
func TestOnlyTheFailedPartNeedsYou(t *testing.T) {
	mem, svc, _ := syncSetup(t)
	mem.AddIssue(4, true, "workflow/feature@11", "status/split")
	mem.AddIssue(5, true, "workflow/feature@11", "status/in-progress", nextactions.LabelFailed)
	mem.LinkPart(5, 4)
	syncTicket(t, svc, 4, "")
	syncTicket(t, svc, 5, "")
	if needsYou(t, mem, 4) || !needsYou(t, mem, 5) {
		t.Errorf("split ticket %v, part %v", labelsOf(t, mem, 4), labelsOf(t, mem, 5))
	}
}

// AC-18, AC-19, EC-9: a change by hand is put back with no comment, and closing the ticket takes the
// label off.
func TestSyncIssuePutsNeedsYouBack(t *testing.T) {
	ctx := context.Background()
	mem, svc, _ := syncSetup(t)
	mem.AddIssue(4, true, "workflow/feature@11", "status/in-progress", nextactions.LabelFailed)
	mem.AddIssue(5, true, "workflow/feature@11", "status/todo")
	syncTicket(t, svc, 4, "")
	if err := mem.RemoveIssueLabel(ctx, 4, nextactions.LabelNeedsYou); err != nil {
		t.Fatal(err)
	}
	if err := mem.AddIssueLabels(ctx, 5, []string{nextactions.LabelNeedsYou}); err != nil {
		t.Fatal(err)
	}
	syncTicket(t, svc, 4, workflow.ActorHuman)
	syncTicket(t, svc, 5, workflow.ActorHuman)
	if !needsYou(t, mem, 4) || needsYou(t, mem, 5) {
		t.Errorf("#4 %v, #5 %v", labelsOf(t, mem, 4), labelsOf(t, mem, 5))
	}
	if n := len(mem.Comments[4]) + len(mem.Comments[5]); n != 0 {
		t.Errorf("%d comments posted: %q %q", n, mem.Comments[4], mem.Comments[5])
	}
	mem.SetOpen(4, false)
	syncTicket(t, svc, 4, "")
	if needsYou(t, mem, 4) {
		t.Errorf("a closed ticket keeps the label: %v", labelsOf(t, mem, 4))
	}
}

// AC-23: a ticket with harness/ignore keeps its labels.
func TestSyncIssueLeavesIgnoredTickets(t *testing.T) {
	mem, svc, _ := syncSetup(t)
	mem.AddIssue(4, true, "workflow/feature@11", "status/todo", nextactions.LabelFailed, boardsync.IgnoreLabel)
	before := labelsOf(t, mem, 4)
	syncTicket(t, svc, 4, "")
	if after := labelsOf(t, mem, 4); !slices.Equal(before, after) {
		t.Errorf("labels = %v, want %v", after, before)
	}
}

// FR-13, TD-5: an agents job ends by bringing the label up to date, also when a step failed. Todo has no
// agent, so no step touches the ticket.
func TestADispatchEndsWithNeedsYou(t *testing.T) {
	for name, failAt := range map[string]int{"the steps pass": 0, "a step fails": 2} {
		t.Run(name, func(t *testing.T) {
			e := newPlanEnv(t)
			e.ticket(5, "todo")
			if err := e.mem.AddIssueLabels(t.Context(), 5, []string{nextactions.LabelNeedsYou}); err != nil {
				t.Fatal(err)
			}
			e.client = &failing{Memory: e.mem, failAt: failAt}
			if err := e.dispatch(5, nil); (err != nil) != (failAt > 0) {
				t.Fatalf("dispatch = %v, want an error: %t", err, failAt > 0)
			}
			if needsYou(t, e.mem, 5) {
				t.Errorf("labels after the job: %v", labelsOf(t, e.mem, 5))
			}
		})
	}
}

// AC-1, TD-5: the reconcile creates the label with the others, and its sync of each ticket leaves the
// label to the last step.
func TestTheTicketSyncsOfTheReconcileLeaveNeedsYou(t *testing.T) {
	ctx := context.Background()
	mem, svc, _ := syncSetup(t)
	mem.AddIssue(4, true, "workflow/feature@11", "status/in-progress", nextactions.LabelFailed)
	if _, _, err := svc.Reconcile(ctx, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if needsYou(t, mem, 4) {
		t.Error("the sync of one ticket set the label")
	}
	labels, err := mem.ListLabels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(labels, func(l forge.Label) bool { return l.Name == nextactions.LabelNeedsYou }); i < 0 || labels[i].Exclusive || labels[i].Description == "" {
		t.Errorf("the label is not managed: %+v", labels)
	}
}

// bodyWrites counts the writes of descriptions.
type bodyWrites struct {
	*forge.Memory
	writes int
}

func (f *bodyWrites) EditIssueBody(ctx context.Context, number int64, body string) error {
	f.writes++
	return f.Memory.EditIssueBody(ctx, number, body)
}

// FR-7, FR-10, AC-8 of #821, TD-1 of #810: the two writers of the block give a ticket in review the same block,
// and a reconcile writes the description once when what holds the ticket changed, and not at all when it did not.
func TestBothWritersNameTheSameHold(t *testing.T) {
	const branch = "ai/4-x"
	ctx := context.Background()
	mem, _, logs := syncSetup(t)
	log := slog.New(slog.NewTextHandler(logs, nil))
	cat, proj, agents := blockFixture(t)
	proj.Autonomy = project.AutonomyStandard
	client := &bodyWrites{Memory: mem}
	mem.AddIssue(4, true, "workflow/feature@11", "status/in-review")
	mem.AddComment(4, "ai-bot", fmt.Sprintf("done\n\n%sagent=reviewer entry=%d round=1 -->", nextactions.RunTagPrefix, mem.Events[4][1].ID))
	mem.SetFile(branch, "a.go", "package a")
	if _, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: branch, Base: "main", Body: "Closes #4"}); err != nil {
		t.Fatal(err)
	}
	head, err := mem.BranchHead(ctx, branch)
	if err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC) }
	facts := turnFacts(client, cat, proj, agents, mem.Bot, true, func(string) string { return "" }, log)
	boards := func() *boardsync.Service {
		svc := boardsync.New(client, cat, proj, log)
		svc.Bot, svc.Plans, svc.Facts, svc.Now = mem.Bot, agents.Plans, facts, now
		return svc
	}
	next := newNextActions(cat, proj, agents.Plans, log)
	next.Bot, next.Facts, next.Now = mem.Bot, facts, now
	body := func() string {
		is, err := mem.GetIssue(ctx, 4)
		if err != nil {
			t.Fatal(err)
		}
		return is.Body
	}

	mem.Pulls[0].Draft = true
	syncTicket(t, boards(), 4, "")
	bySync := body()
	if !strings.Contains(bySync, "The pull request is a draft, since 2026-12-20 09:00 UTC") {
		t.Fatalf("block of the sync:\n%s", bySync)
	}
	if err := mem.EditIssueBody(ctx, 4, ""); err != nil {
		t.Fatal(err)
	}
	next.Sync(ctx, client, 4)
	if got := body(); got != bySync {
		t.Errorf("the dispatcher writes:\n%s\nand the sync:\n%s", got, bySync)
	}

	mem.Pulls[0].Draft = false
	mem.SetRun(forge.Run{ID: 1, Status: forge.RunCompleted, Conclusion: forge.RunCancelled, Commit: head, Workflow: "ci.yaml"})
	for i, want := range []int{1, 0} {
		client.writes = 0
		if _, _, err := boards().Reconcile(ctx, time.Time{}); err != nil {
			t.Fatal(err)
		}
		reconcileNeedsYou(ctx, client, *next, nil, nil)
		if client.writes != want || !strings.Contains(body(), "CI was cancelled") {
			t.Errorf("reconcile %d: %d writes, want %d:\n%s", i+1, client.writes, want, body())
		}
	}
}

// secondGetFails is a platform that fails the second read of an issue: in a sync, the one for the label.
type secondGetFails struct {
	*forge.Memory
	reads int
}

func (f *secondGetFails) GetIssue(ctx context.Context, number int64) (forge.Issue, error) {
	if f.reads++; f.reads == 2 {
		return forge.Issue{}, errors.New("issue: 502")
	}
	return f.Memory.GetIssue(ctx, number)
}

// EC-1 of #821: a sync that cannot read the ticket for the label leaves the label, and the step says so.
func TestSyncIssueSaysThatTheTicketCouldNotBeRead(t *testing.T) {
	ctx := context.Background()
	mem, svc, logs := syncSetup(t)
	if _, err := mem.EnsureLabel(ctx, nextactions.NeedsYouSpec); err != nil {
		t.Fatal(err)
	}
	mem.AddIssue(4, true, "workflow/feature@11", "status/in-review", nextactions.LabelNeedsYou)
	cat, proj, agents := blockFixture(t)
	failing := boardsync.New(&secondGetFails{Memory: mem}, cat, proj, slog.New(slog.NewTextHandler(logs, nil)))
	failing.Bot, failing.Plans, failing.Facts = mem.Bot, agents.Plans, svc.Facts
	syncTicket(t, failing, 4, "")
	is, err := mem.GetIssue(ctx, 4)
	if err != nil {
		t.Fatal(err)
	}
	if !needsYou(t, mem, 4) || !strings.Contains(is.Body, "could not be read") || !strings.Contains(logs.String(), "issue: 502") {
		t.Errorf("labels %v\n%s\n%s", is.Labels, is.Body, logs)
	}
}

// TD-8 of #810: an empty HARNESS_PAUSED is not known, in every job that writes the block.
func TestKillSwitch(t *testing.T) {
	for value, want := range map[string]dispatch.KillSwitch{
		"": dispatch.KillSwitchUnknown, " ": dispatch.KillSwitchUnknown, "true": dispatch.KillSwitchOn, "false": dispatch.KillSwitchOff,
	} {
		if got := killSwitch(func(string) string { return value }); got != want {
			t.Errorf("killSwitch(%q) = %d, want %d", value, got, want)
		}
	}
}
