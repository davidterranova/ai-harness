package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/boardsync"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// countingForge counts the description writes and the reads the approval routing makes.
type countingForge struct {
	*forge.Memory
	edits, comments, labelEvents int
}

func (c *countingForge) EditIssueBody(ctx context.Context, n int64, body string) error {
	c.edits++
	return c.Memory.EditIssueBody(ctx, n, body)
}

func (c *countingForge) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	c.comments++
	return c.Memory.ListComments(ctx, n)
}

func (c *countingForge) LabelEvents(ctx context.Context, n int64) ([]forge.LabelEvent, error) {
	c.labelEvents++
	return c.Memory.LabelEvents(ctx, n)
}

// blockFixture is the catalog, the project (feature@11 under auto) and the agents of the harness.
func blockFixture(t *testing.T) (workflow.Catalog, project.Config, agent.Config) {
	t.Helper()
	cat, err := workflow.LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	harness, err := filepath.Abs("../../harness")
	if err != nil {
		t.Fatal(err)
	}
	agents, err := agent.Load(os.DirFS(harness))
	if err != nil {
		t.Fatal(err)
	}
	proj := project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 11}, Autonomy: project.AutonomyAuto}
	return cat, proj, agents
}

// builders are two writers of a description's block, wired as the sweep (newNextActions) and the board
// sync (levelReader and approvalReader) of cmd/harness wire them. approval wraps the routing
// function both get, so a test can see whether it is called.
func builders(t *testing.T, f *countingForge, approval func(func(context.Context, forge.Issue) (nextactions.Approval, error)) func(context.Context, forge.Issue) (nextactions.Approval, error)) (dispatch.NextActions, *boardsync.Service) {
	t.Helper()
	cat, proj, agents := blockFixture(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	getenv := func(string) string { return "" }
	job := &dispatch.Service{
		T: f, Agents: agents, Bot: f.Bot, Log: log, Repo: f.Repo(),
		States: &dispatch.StateRunner{Catalog: cat, Project: proj},
	}
	next := *newNextActions(cat, proj, agents.Plans, log)
	next.Bot, next.Autonomy, next.Approval = f.Bot, job.TicketAutonomy, approval(job.ApprovalRoute)
	svc := boardsync.New(f, cat, proj, log)
	svc.Plans, svc.Bot = agents.Plans, f.Bot
	svc.Autonomy = levelReader(f, cat, proj, f.Bot, getenv, log)
	svc.Approval = approval(approvalReader(f, cat, proj, agents, f.Bot, getenv, log))
	if err := svc.SyncLabels(context.Background()); err != nil {
		t.Fatal(err)
	}
	return next, svc
}

func approveLine(body string) string {
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, "- `/ai approve`") {
			return l
		}
	}
	return ""
}

// AC-27 and AC-28 of #603: dispatch and boardsync write the same `/ai approve` line, so the sync
// of boardsync after the one of dispatch leaves the description as it is.
func TestBothBuildersWriteTheSameApproveLine(t *testing.T) {
	tests := []struct {
		name, verdict, want string
	}{
		{name: "required", verdict: "required. It adds a workflow version.", want: "**Architecture**"},
		{name: "not needed", verdict: "not needed. A local change.", want: "**Todo**"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			f := &countingForge{Memory: forge.NewMemory(workflow.ExclusiveScopes)}
			next, svc := builders(t, f, func(r func(context.Context, forge.Issue) (nextactions.Approval, error)) func(context.Context, forge.Issue) (nextactions.Approval, error) {
				return r
			})
			f.AddIssue(7, true, "workflow/feature@11", "status/refinement")
			body := "A refined ticket.\n\n<!-- ai-harness:design-verdict -->\n**Design:** " + tt.verdict + "\n<!-- /ai-harness:design-verdict -->\n"
			if err := f.EditIssueBody(ctx, 7, body); err != nil {
				t.Fatal(err)
			}

			next.Sync(ctx, f, 7)
			is, err := f.GetIssue(ctx, 7)
			if err != nil {
				t.Fatal(err)
			}
			byDispatch := approveLine(is.Body)
			if !strings.Contains(byDispatch, tt.want) {
				t.Fatalf("dispatch's /ai approve line %q does not name %s:\n%s", byDispatch, tt.want, is.Body)
			}

			f.edits = 0
			if _, err := svc.SyncIssue(ctx, 7, "", true); err != nil {
				t.Fatal(err)
			}
			is, err = f.GetIssue(ctx, 7)
			if err != nil {
				t.Fatal(err)
			}
			if got := approveLine(is.Body); got != byDispatch {
				t.Errorf("boardsync wrote %q, dispatch wrote %q", got, byDispatch)
			}
			if f.edits != 0 {
				t.Errorf("boardsync edited the description %d times after dispatch's sync:\n%s", f.edits, is.Body)
			}
		})
	}
}

// AC-24 of #603: a sync of a ticket whose block does not list `/ai approve` never calls the approval
// routing, and reads what it reads without one, in both builders.
func TestASyncWithoutApproveMakesNoApprovalReads(t *testing.T) {
	for _, status := range []string{"status/todo", "status/in-review"} {
		t.Run(status, func(t *testing.T) {
			ctx := context.Background()
			reads := func(withRouting bool) (comments, labelEvents, calls int) {
				f := &countingForge{Memory: forge.NewMemory(workflow.ExclusiveScopes)}
				next, svc := builders(t, f, func(r func(context.Context, forge.Issue) (nextactions.Approval, error)) func(context.Context, forge.Issue) (nextactions.Approval, error) {
					if !withRouting {
						return nil
					}
					return func(ctx context.Context, is forge.Issue) (nextactions.Approval, error) {
						calls++
						return r(ctx, is)
					}
				})
				f.AddIssue(7, true, "workflow/feature@11", status)
				f.comments, f.labelEvents = 0, 0
				next.Sync(ctx, f, 7)
				if _, err := svc.SyncIssue(ctx, 7, "", true); err != nil {
					t.Fatal(err)
				}
				return f.comments, f.labelEvents, calls
			}
			c0, l0, _ := reads(false)
			c1, l1, calls := reads(true)
			if calls != 0 {
				t.Errorf("the approval routing was called %d times", calls)
			}
			if c1 != c0 || l1 != l0 {
				t.Errorf("reads with the routing: %d comments, %d label events; without: %d, %d", c1, l1, c0, l0)
			}
		})
	}
}

// The guard of AC-24 lets the routing through where the block lists `/ai approve`: both builders call it.
func TestASyncInRefinementCallsTheApprovalRouting(t *testing.T) {
	ctx := context.Background()
	calls := 0
	f := &countingForge{Memory: forge.NewMemory(workflow.ExclusiveScopes)}
	next, svc := builders(t, f, func(r func(context.Context, forge.Issue) (nextactions.Approval, error)) func(context.Context, forge.Issue) (nextactions.Approval, error) {
		return func(ctx context.Context, is forge.Issue) (nextactions.Approval, error) {
			calls++
			return r(ctx, is)
		}
	})
	f.AddIssue(7, true, "workflow/feature@11", "status/refinement")
	next.Sync(ctx, f, 7)
	if calls != 1 {
		t.Errorf("dispatch's sync called the routing %d times, want 1", calls)
	}
	if _, err := svc.SyncIssue(ctx, 7, "", true); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Errorf("boardsync's sync called the routing %d times in all, want 2", calls)
	}
}
