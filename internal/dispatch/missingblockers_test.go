package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// lateWork is a fakeWork whose pushes to the parent branch of #5 reach the in-memory forge, as a merge
// of the trunk.
type lateWork struct {
	*fakeWork
	mem *forge.Memory
}

func (w lateWork) Push(ctx context.Context, b string) error {
	err := w.fakeWork.Push(ctx, b)
	if err == nil && b == parentBranchOf5 {
		w.mem.MergeBranch(b, "main")
	}
	return err
}

// lateSetup is part #6 of the split ticket #5, in In Progress on the workflow version, with the shipped
// agents and workflows, and the parent branch cut from the trunk.
func lateSetup(t *testing.T, runner agent.Runner, work *fakeWork, ref string) (*forge.Memory, *Service) {
	t.Helper()
	ctx := context.Background()
	mem, svc := v7Setup(t, runner, "status/split", work)
	cat, err := workflow.LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	if svc.Agents, err = agent.Load(os.DirFS("../../harness")); err != nil {
		t.Fatal(err)
	}
	svc.States.Catalog = cat
	svc.States.Work = lateWork{work, mem}
	for _, l := range []string{ref, labelIgnore} {
		if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: l}); err != nil {
			t.Fatal(err)
		}
	}
	if err := mem.AddIssueLabels(ctx, 5, []string{ref}); err != nil {
		t.Fatal(err)
	}
	splitParent(t, mem, parentBranchOf5)
	latePart(t, mem, 6, ref)
	return mem, svc
}

// latePart adds a part of #5 in In Progress.
func latePart(t *testing.T, mem *forge.Memory, number int64, ref string) {
	t.Helper()
	mem.AddIssue(number, true, ref, "status/in-progress")
	mem.LinkPart(number, 5)
}

// mergeTicket merges a pull request of the ticket into base and closes the ticket.
func mergeTicket(t *testing.T, mem *forge.Memory, ticket int64, base string) forge.PullRequest {
	t.Helper()
	return mergeHead(t, mem, fmt.Sprintf("ai/%d-x", ticket), base, "")
}

// mergeHead merges a pull request from a branch, made from base when it does not exist, into base.
func mergeHead(t *testing.T, mem *forge.Memory, head, base, body string) forge.PullRequest {
	t.Helper()
	ctx := context.Background()
	if _, err := mem.BranchHead(ctx, head); errors.Is(err, forge.ErrNotFound) {
		if err := mem.CreateBranch(ctx, base, head, "work", map[string]string{head + ".go": "work"}); err != nil {
			t.Fatal(err)
		}
	}
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: head, Base: base, Title: head, Body: body})
	if err != nil {
		t.Fatal(err)
	}
	tip, err := mem.BranchHead(ctx, head)
	if err != nil {
		t.Fatal(err)
	}
	if err := mem.MergeWithCommit(ctx, pr.Number, tip); err != nil {
		t.Fatal(err)
	}
	return pr
}

// blockBy adds closed tickets that block the part.
func blockBy(t *testing.T, mem *forge.Memory, part int64, blockers ...int64) {
	t.Helper()
	for _, b := range blockers {
		mem.AddIssue(b, false)
		if err := mem.AddBlockedBy(context.Background(), part, b); err != nil {
			t.Fatal(err)
		}
	}
}

func headOfBranch(t *testing.T, mem *forge.Memory, branch string) string {
	t.Helper()
	sha, err := mem.BranchHead(context.Background(), branch)
	if err != nil {
		t.Fatal(err)
	}
	return sha
}

// captureLog sends the job log of the service to a buffer.
func captureLog(svc *Service) *bytes.Buffer {
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	return &logs
}

// wantLog holds that the job log has the text, on one line.
func wantLog(t *testing.T, logs *bytes.Buffer, want string) {
	t.Helper()
	if !strings.Contains(logs.String(), want) {
		t.Errorf("the log lacks %q:\n%s", want, logs.String())
	}
}

// watchedRunner calls before ahead of each agent call.
type watchedRunner struct {
	agent.Runner
	before func()
}

func (r watchedRunner) Run(ctx context.Context, req agent.Request) (agent.Result, error) {
	r.before()
	return r.Runner.Run(ctx, req)
}

// AC-1, AC-15: the parent branch gets one merge of the trunk for both blockers, before the agent
// starts, on every workflow version that keeps a parent branch.
func TestAPartStartsAfterTheTrunkBringsItsMissingBlockers(t *testing.T) {
	for _, ref := range []string{"workflow/feature@7", "workflow/feature@13"} {
		t.Run(ref, func(t *testing.T) {
			ctx := context.Background()
			work := &fakeWork{merges: []gitops.MergeResult{{Merged: true}}, changed: [][]string{{"a.go"}}}
			var atStart []string
			runner := &scriptRunner{replies: []agent.Result{{Text: implementerReport}}}
			mem, svc := lateSetup(t, watchedRunner{runner, func() { atStart = slices.Clone(work.pushed) }}, work, ref)
			logs := captureLog(svc)
			blockBy(t, mem, 6, 8, 9)
			mergeTicket(t, mem, 8, "main")
			mergeTicket(t, mem, 9, "main")

			if ran, err := svc.RunState(ctx, 6); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}

			if want := []string{parentBranchOf5}; !reflect.DeepEqual(atStart, want) {
				t.Errorf("pushed before the agent: %v, want %v", atStart, want)
			}
			if want := []string{parentBranchOf5, "ai/6-issue-6"}; !reflect.DeepEqual(work.pushed, want) || !reflect.DeepEqual(work.merged, []string{"main"}) {
				t.Errorf("pushed %v, merged %v; want %v and the trunk once", work.pushed, work.merged, want)
			}
			if len(work.messages) != 1 || !strings.Contains(work.messages[0], "#8, #9") || !strings.Contains(work.messages[0], "Refs #6") {
				t.Errorf("merge messages %q: want the blockers and the part", work.messages)
			}
			if len(runner.tasks) != 1 || status(mem, 6) != "status/in-review" {
				t.Errorf("%d agent calls, status %s", len(runner.tasks), status(mem, 6))
			}
			wantLog(t, logs, `msg="trunk merged into the parent branch" issue=5 branch=`+parentBranchOf5+` trunk=main part=6 blockers="[8 9]"`)
			if someComment(mem, 6, "trunk-conflict") {
				t.Error("a clean merge posts no comment")
			}
		})
	}
}

// AC-6, AC-7, AC-17, EC-2 to EC-4: which merges of a blocker the parent branch must hold.
func TestWhichBlockersAreMissing(t *testing.T) {
	const other = "feature/20-other"
	split := func(t *testing.T, mem *forge.Memory, ticket int64, parts ...int64) {
		t.Helper()
		if mem.Files[other] == nil {
			if err := mem.CreateBranch(context.Background(), "main", other, "plan", map[string]string{"plan": "p"}); err != nil {
				t.Fatal(err)
			}
		}
		for _, p := range parts {
			if _, err := mem.GetIssue(context.Background(), p); err != nil {
				mem.AddIssue(p, false)
			}
			mem.LinkPart(p, ticket)
		}
	}
	tests := []struct {
		name  string
		setup func(t *testing.T, mem *forge.Memory) // blocker #8 is closed already
		want  []int64
		err   string
	}{
		{name: "merged into the trunk", setup: func(t *testing.T, mem *forge.Memory) { mergeTicket(t, mem, 8, "main") }, want: []int64{8}},
		{name: "merged into the trunk, and held by the parent branch", setup: func(t *testing.T, mem *forge.Memory) {
			mergeTicket(t, mem, 8, "main")
			mem.MergeBranch(parentBranchOf5, "main")
			if _, err := mem.CommitToBranch(context.Background(), "main", "later", map[string]string{"later": "x"}, nil); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "only the missing one of two", setup: func(t *testing.T, mem *forge.Memory) {
			mergeTicket(t, mem, 8, "main")
			mem.MergeBranch(parentBranchOf5, "main")
			blockBy(t, mem, 6, 9)
			mergeTicket(t, mem, 9, "main")
		}, want: []int64{9}},
		{name: "closed without a merge", setup: func(*testing.T, *forge.Memory) {}},
		{name: "deleted", setup: func(t *testing.T, mem *forge.Memory) {
			mergeTicket(t, mem, 8, "main")
			mem.DeleteIssue(8)
		}},
		{name: "#801: elsewhere, with the number of an issue here that is merged into the trunk", setup: func(t *testing.T, mem *forge.Memory) {
			mem.AddIssue(20, false)
			mergeTicket(t, mem, 20, "main")
			mem.SetBlockedElsewhere(6, closedElsewhere)
		}},
		{name: "a sibling merged into the same parent branch", setup: func(t *testing.T, mem *forge.Memory) {
			mem.LinkPart(8, 5)
			mergeTicket(t, mem, 8, parentBranchOf5)
		}},
		{name: "a part of another split that has not reached the trunk", setup: func(t *testing.T, mem *forge.Memory) {
			mem.AddIssue(20, true)
			split(t, mem, 20, 8)
			mergeTicket(t, mem, 8, other)
		}},
		{name: "a part of another split that has reached the trunk", setup: func(t *testing.T, mem *forge.Memory) {
			mem.AddIssue(20, true)
			split(t, mem, 20, 8)
			mergeTicket(t, mem, 8, other)
			mergeHead(t, mem, other, "main", "Closes #20")
		}, want: []int64{8}},
		{name: "a part of a part, through both parent branches", setup: func(t *testing.T, mem *forge.Memory) {
			mem.AddIssue(20, true)
			split(t, mem, 20, 21)
			split(t, mem, 21, 8)
			if err := mem.CreateBranch(context.Background(), other, "feature/21-inner", "plan", map[string]string{"inner": "p"}); err != nil {
				t.Fatal(err)
			}
			mergeTicket(t, mem, 8, "feature/21-inner")
			mergeHead(t, mem, "feature/21-inner", other, "Closes #21")
			mergeHead(t, mem, other, "main", "Closes #20")
		}, want: []int64{8}},
		{name: "a fork's branch of the same name is not followed", setup: func(t *testing.T, mem *forge.Memory) {
			mem.AddIssue(20, true)
			split(t, mem, 20, 8)
			mergeTicket(t, mem, 8, other)
			mem.Pulls = append(mem.Pulls, forge.PullRequest{Number: 990, Head: other, Base: "main", Fork: true, Merged: true, MergeCommit: headOfBranch(t, mem, "main")})
		}},
		{name: "split, with a parent pull request", setup: func(t *testing.T, mem *forge.Memory) {
			split(t, mem, 8, 21)
			mergeTicket(t, mem, 21, other)
			mergeHead(t, mem, other, "main", "Closes #8")
		}, want: []int64{8}},
		{name: "split, its parent pull request not merged yet", setup: func(t *testing.T, mem *forge.Memory) {
			split(t, mem, 8, 21)
			mergeTicket(t, mem, 21, other)
		}},
		{name: "split, its parts merged into the trunk", setup: func(t *testing.T, mem *forge.Memory) {
			split(t, mem, 8, 21, 22)
			mergeTicket(t, mem, 21, "main")
			mem.MergeBranch(parentBranchOf5, "main")
			mergeTicket(t, mem, 22, "main")
		}, want: []int64{8}},
		{name: "no merge commit", setup: func(t *testing.T, mem *forge.Memory) {
			mem.Pulls = append(mem.Pulls, forge.PullRequest{Number: 990, Head: "ai/8-x", Base: "main", Merged: true})
		}, err: "no merge commit for pull request #990"},
		{name: "a merge commit the platform does not know", setup: func(t *testing.T, mem *forge.Memory) {
			mem.Pulls = append(mem.Pulls, forge.PullRequest{Number: 990, Head: "ai/8-x", Base: "main", Merged: true, MergeCommit: defaultHead})
		}, err: "the merge of pull request #990"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc := lateSetup(t, &scriptRunner{}, &fakeWork{}, "workflow/feature@13")
			blockBy(t, mem, 6, 8)
			tt.setup(t, mem)

			got, err := svc.missingBlockers(context.Background(), 6, parentBranchOf5, "main")

			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("error %v, want %q", err, tt.err)
				}
				return
			}
			if err != nil || !slices.Equal(got, tt.want) {
				t.Errorf("missing %v, %v; want %v", got, err, tt.want)
			}
		})
	}
}

// noDeps is a repository whose issue dependencies are disabled.
type noDeps struct{ *forge.Memory }

func (noDeps) ListBlockedBy(context.Context, int64) (forge.Blockers, error) {
	return nil, fmt.Errorf("list dependencies: %w", forge.ErrNotFound)
}

// AC-5, AC-6, AC-12, AC-16: the part starts, or does not, with no merge of the trunk. The job log says
// when the part has no dependency list (EC-13).
func TestAPartGetsNoTrunkMerge(t *testing.T) {
	missing := func(t *testing.T, mem *forge.Memory) { mergeTicket(t, mem, 8, "main") }
	tests := []struct {
		name   string
		setup  func(t *testing.T, mem *forge.Memory)
		wrap   func(svc *Service, mem *forge.Memory)
		starts bool
		log    string
	}{
		{name: "the trunk moved on, but the blocker is there (AC-5)", starts: true, setup: func(t *testing.T, mem *forge.Memory) {
			missing(t, mem)
			mem.MergeBranch(parentBranchOf5, "main")
			mergeTicket(t, mem, 30, "main")
		}},
		{name: "the blocker closed without a merge (AC-6)", starts: true, setup: func(*testing.T, *forge.Memory) {}},
		{name: "no dependency list (AC-16)", starts: true, setup: missing, wrap: func(svc *Service, mem *forge.Memory) { svc.T = noDeps{mem} },
			log: `msg="the part has no dependency list: it counts as having no blocker" part=6 branch=` + parentBranchOf5},
		{name: "the split ticket is ignored (AC-12)", starts: true, setup: func(t *testing.T, mem *forge.Memory) {
			missing(t, mem)
			addLabel(t, mem, 5, labelIgnore)
		}},
		{name: "a ticket above the split is ignored (EC-10)", starts: true, setup: func(t *testing.T, mem *forge.Memory) {
			missing(t, mem)
			mem.AddIssue(40, true, labelIgnore)
			mem.LinkPart(5, 40)
		}},
		{name: "the part has a branch (A-2)", starts: true, setup: func(t *testing.T, mem *forge.Memory) {
			missing(t, mem)
			mem.SetFile("ai/6-issue-6", "work.go", "work")
		}},
		{name: "paused (AC-12)", setup: func(t *testing.T, mem *forge.Memory) {
			missing(t, mem)
			addLabel(t, mem, 6, labelPaused)
		}},
		{name: "at its budget (AC-12)", setup: func(t *testing.T, mem *forge.Memory) {
			missing(t, mem)
			mem.AddComment(6, "ai-bot", "report\n\n"+footer(agent.Agent{Name: "refiner", Model: "m"}, agent.Result{CostUSD: 3}, "https://git/run/1"))
		}, wrap: func(svc *Service, _ *forge.Memory) {
			budget := 1.0
			svc.States.Project.TicketBudgetUSD = &budget
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			work := &fakeWork{merge: gitops.MergeResult{Merged: true}, changed: [][]string{{"a.go"}}}
			runner := &scriptRunner{replies: []agent.Result{{Text: implementerReport}}}
			mem, svc := lateSetup(t, runner, work, "workflow/feature@13")
			logs := captureLog(svc)
			blockBy(t, mem, 6, 8)
			tt.setup(t, mem)
			if tt.wrap != nil {
				tt.wrap(svc, mem)
			}
			before := headOfBranch(t, mem, parentBranchOf5)

			if _, err := svc.RunState(context.Background(), 6); err != nil {
				t.Fatal(err)
			}

			if got := headOfBranch(t, mem, parentBranchOf5); got != before || slices.Contains(work.pushed, parentBranchOf5) || len(work.merged) != 0 {
				t.Errorf("the parent branch changed or the trunk was merged: pushed %v, merged %v", work.pushed, work.merged)
			}
			if started := len(runner.tasks) == 1; started != tt.starts {
				t.Errorf("the agent started: %t, want %t; comments %v", started, tt.starts, mem.Comments[6])
			}
			if is, _ := mem.GetIssue(context.Background(), 6); tt.starts && is.HasLabel(labelFailed) {
				t.Errorf("labels %v: the part failed", is.Labels)
			}
			wantLog(t, logs, tt.log)
		})
	}
}

// AC-9, AC-10: the run fails before the agent starts, with the cause and the next step. The job log
// records a push that did not go through (NFR-6).
func TestAPartFailsBeforeTheAgentWhenItsBlockersCannotBeBroughtIn(t *testing.T) {
	const (
		fields  = ` issue=5 branch=` + parentBranchOf5 + ` trunk=main part=6 blockers=[8] `
		refused = `level=WARN msg="trunk not merged into the parent branch: the platform refused the push"` + fields + `error=`
	)
	clean := []gitops.MergeResult{{Merged: true}, {Merged: true}, {Merged: true}, {Merged: true}}
	tests := []struct {
		name   string
		work   *fakeWork
		wrap   func(svc *Service, mem *forge.Memory)
		merges int
		want   []string
		log    string
	}{
		{name: "the parent branch keeps moving (AC-9)", work: &fakeWork{merges: clean, pushErr: errMoved}, merges: 3,
			want: []string{"kept moving", "rejected 3 times", "`/ai retry`"},
			log:  `level=WARN msg="push rejected: the parent branch moved"` + fields + `attempt=3 error=`},
		{name: "a protected parent branch (AC-10)", work: &fakeWork{merges: clean, pushErr: errRefused}, merges: 1,
			want: []string{"protected branch hook declined", "Fix the cause or merge `main` into `" + parentBranchOf5 + "` by hand", "`/ai retry`"}, log: refused},
		{name: "a workflow file the App may not change (AC-10)", work: &fakeWork{merges: clean, pushErr: errNoWfPerm}, merges: 1,
			want: []string{"**Workflows** permission", "docs/onboarding.md", "by hand", "`/ai retry`"}, log: refused},
		{name: "the push fails for another reason", work: &fakeWork{merges: clean, pushErr: errors.New("git push: could not resolve host")}, merges: 1,
			want: []string{"could not resolve host", "`/ai retry`"}},
		{name: "the blockers cannot be read (AC-10)", work: &fakeWork{}, wrap: func(svc *Service, mem *forge.Memory) { svc.T = unreadableDeps{mem} },
			want: []string{"list the issues blocking #6", "platform unavailable", "`/ai retry`"}},
		{name: "the comparison cannot be read (AC-10)", work: &fakeWork{}, wrap: func(_ *Service, mem *forge.Memory) {
			for i := range mem.Pulls {
				if mem.Pulls[i].Merged {
					mem.Pulls[i].MergeCommit = defaultHead
				}
			}
		}, want: []string{"compare `" + parentBranchOf5 + "`", "#8", "`/ai retry`"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{}
			mem, svc := lateSetup(t, runner, tt.work, "workflow/feature@13")
			logs := captureLog(svc)
			blockBy(t, mem, 6, 8)
			mergeTicket(t, mem, 8, "main")
			if tt.wrap != nil {
				tt.wrap(svc, mem)
			}
			before := headOfBranch(t, mem, parentBranchOf5)

			if _, err := svc.RunState(ctx, 6); err != nil {
				t.Fatal(err)
			}

			if len(runner.tasks) != 0 || len(tt.work.pushed) != 0 || len(tt.work.merged) != tt.merges || headOfBranch(t, mem, parentBranchOf5) != before {
				t.Errorf("%d agent calls, pushed %v, %d merges; want no call, no push and %d merges", len(runner.tasks), tt.work.pushed, len(tt.work.merged), tt.merges)
			}
			if is, _ := mem.GetIssue(ctx, 6); !is.HasLabel(labelFailed) {
				t.Errorf("labels %v, want ai/failed", is.Labels)
			}
			for _, want := range tt.want {
				if !strings.Contains(lastComment(mem, 6), want) {
					t.Errorf("the comment lacks %q:\n%s", want, lastComment(mem, 6))
				}
			}
			wantLog(t, logs, tt.log)
		})
	}
}

// A parent branch that cannot be fetched is not taken for one that holds the trunk.
type unfetchable struct{ *fakeWork }

func (unfetchable) PrepareBranch(context.Context, string, string) (bool, error) { return false, nil }

func TestAParentBranchThatCannotBeFetchedFailsThePart(t *testing.T) {
	runner := &scriptRunner{}
	work := &fakeWork{}
	mem, svc := lateSetup(t, runner, work, "workflow/feature@13")
	svc.States.Work = unfetchable{work}
	blockBy(t, mem, 6, 8)
	mergeTicket(t, mem, 8, "main")

	if _, err := svc.RunState(context.Background(), 6); err != nil {
		t.Fatal(err)
	}
	if len(runner.tasks) != 0 || !strings.Contains(lastComment(mem, 6), "could not be fetched") {
		t.Errorf("%d agent calls, comment:\n%s", len(runner.tasks), lastComment(mem, 6))
	}
}

// AC-3, AC-4: a conflicting trunk goes to the implementer on the part's branch, again after a question,
// with one comment for the trunk's tip. The job log records the conflict (NFR-6).
func TestAPartResolvesATrunkThatConflictsWithItsParentBranch(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{merge: gitops.MergeResult{Conflicts: []string{"a.go", "b.go"}}, changed: [][]string{{"a.go"}}}
	runner := &scriptRunner{replies: []agent.Result{{Text: "NEEDS_INPUT: Which side wins?"}, {Text: implementerReport}}}
	mem, svc := lateSetup(t, runner, work, "workflow/feature@13")
	logs := captureLog(svc)
	blockBy(t, mem, 6, 8, 9)
	mergeTicket(t, mem, 8, "main")
	mergeTicket(t, mem, 9, "main")
	before := headOfBranch(t, mem, parentBranchOf5)
	conflictComments := func() (out []string) {
		for _, c := range mem.Comments[6] {
			if strings.Contains(c, "<!-- ai-harness:trunk-conflict #6 "+parentBranchOf5+"@"+headOfBranch(t, mem, "main")+" -->") {
				out = append(out, c)
			}
		}
		return out
	}

	if _, err := svc.RunState(ctx, 6); err != nil {
		t.Fatal(err)
	}
	if got := conflictComments(); len(got) != 1 {
		t.Fatalf("%d conflict comments after the first run, want 1: %v", len(got), mem.Comments[6])
	}
	wantLog(t, logs, `level=WARN msg="the trunk conflicts with the parent branch; it is not merged" issue=5 branch=`+parentBranchOf5+` trunk=main part=6 blockers="[8 9]" files=2`)
	if is, _ := mem.GetIssue(ctx, 6); !is.HasLabel(labelNeedsInput) || len(work.pushed) != 0 {
		t.Fatalf("labels %v, pushed %v: want the question, and nothing pushed", is.Labels, work.pushed)
	}
	mem.AddComment(6, "dev", "Keep both.")
	if _, err := svc.RunState(ctx, 6); err != nil {
		t.Fatal(err)
	}

	if len(runner.tasks) != 2 {
		t.Fatalf("%d agent calls, want 2", len(runner.tasks))
	}
	for i, task := range runner.tasks {
		for _, want := range []string{"## Merge conflicts", "merged `main`", "`a.go`, `b.go`", "The merge is in progress"} {
			if !strings.Contains(task, want) {
				t.Errorf("the task of run %d lacks %q", i+1, want)
			}
		}
	}
	if headOfBranch(t, mem, parentBranchOf5) != before || !reflect.DeepEqual(work.pushed, []string{"ai/6-issue-6"}) {
		t.Errorf("pushed %v: the parent branch must keep its tip", work.pushed)
	}
	if want := []string{"main", "main", "main", "main"}; !reflect.DeepEqual(work.merged, want) {
		t.Errorf("merged %v, want the trunk twice in each run (the parent branch, then the part's)", work.merged)
	}
	got := conflictComments()
	if len(got) != 1 {
		t.Fatalf("%d conflict comments, want 1", len(got))
	}
	for _, want := range []string{"#8, #9", "`" + parentBranchOf5 + "`", "`a.go`, `b.go`", "pull request will also hold the changes of `main`"} {
		if !strings.Contains(got[0], want) {
			t.Errorf("the comment lacks %q:\n%s", want, got[0])
		}
	}
}

// The parent branch moved after its conflict, and the merge into the part's branch is clean: nothing is
// left to tell.
func TestNoConflictCommentWhenThePartsOwnMergeIsClean(t *testing.T) {
	work := &onceConflicting{fakeWork: &fakeWork{changed: [][]string{{"a.go"}}, merge: gitops.MergeResult{Merged: true}}}
	runner := &scriptRunner{replies: []agent.Result{{Text: implementerReport}}}
	mem, svc := lateSetup(t, runner, work.fakeWork, "workflow/feature@13")
	svc.States.Work = work
	blockBy(t, mem, 6, 8)
	mergeTicket(t, mem, 8, "main")

	if _, err := svc.RunState(context.Background(), 6); err != nil {
		t.Fatal(err)
	}
	if len(runner.tasks) != 1 || someComment(mem, 6, "trunk-conflict") {
		t.Errorf("%d agent calls, comments %v", len(runner.tasks), mem.Comments[6])
	}
}

// onceConflicting conflicts in the merge into the parent branch, not in the one into the part's branch.
type onceConflicting struct{ *fakeWork }

func (onceConflicting) MergeBaseAs(context.Context, string, string, string) (gitops.MergeResult, error) {
	return gitops.MergeResult{Conflicts: []string{"a.go"}}, nil
}

// TD-4: a fix round merges the trunk again when the parent branch moved.
func TestAFixRoundMergesTheTrunkAgainWhenTheParentBranchMoves(t *testing.T) {
	work := &fakeWork{merge: gitops.MergeResult{Merged: true}, pushErrs: []error{errMoved, nil}}
	mem, svc := v8Setup(t, &scriptRunner{replies: []agent.Result{{Text: fixReview}}}, work)
	splitParent(t, mem, parentBranchOf5)

	if _, err := svc.RunState(context.Background(), 5); err != nil {
		t.Fatal(err)
	}
	onlyPart(t, mem)
	if !reflect.DeepEqual(work.pushed, []string{parentBranchOf5}) || !reflect.DeepEqual(work.merged, []string{"main", "main"}) {
		t.Errorf("pushed %v, merged %v; want one push after two merges", work.pushed, work.merged)
	}
}

// --- on real git -------------------------------------------------------------------------------

// originForge is the in-memory forge whose branches are those of a bare git repository.
type originForge struct {
	*forge.Memory
	t      *testing.T
	origin string
}

func (f originForge) BranchHead(_ context.Context, branch string) (string, error) {
	out := strings.TrimSpace(gitIn(f.t, f.origin, "for-each-ref", "--format=%(objectname)", "refs/heads/"+branch))
	if out == "" {
		return "", fmt.Errorf("branch %s: %w", branch, forge.ErrNotFound)
	}
	return out, nil
}

func (f originForge) BranchContains(_ context.Context, branch, other string) (bool, error) {
	return strings.TrimSpace(gitIn(f.t, f.origin, "rev-list", "--count", other, "^"+branch)) == "0", nil
}

// lateGit is the parts #6 and #10 of #5 on real git: the parent branch is cut from the trunk, which then
// gets the work of the blockers #8 and #9 of both parts, and a change of its CI workflow.
type lateGit struct {
	t      *testing.T
	mem    *forge.Memory
	svc    *Service
	repo   gitops.Repo
	origin string
	person string // another clone of the origin
}

func newLateGit(t *testing.T, runner agent.Runner) lateGit {
	t.Helper()
	const ref = "workflow/feature@13"
	repo, origin := realCheckout(t)
	mem, svc := lateSetup(t, runner, &fakeWork{}, ref)
	latePart(t, mem, 10, ref)
	blockBy(t, mem, 6, 8, 9)
	blockBy(t, mem, 10, 8, 9)
	svc.T, svc.Dir, svc.Work, svc.States.Work = originForge{mem, t, origin}, repo.Dir, repo, repo

	person := filepath.Join(filepath.Dir(origin), "person")
	gitIn(t, filepath.Dir(origin), "clone", "--quiet", origin, person)
	g := lateGit{t: t, mem: mem, svc: svc, repo: repo, origin: origin, person: person}
	g.commit("main", parentBranchOf5, "plan.md", "plan\n")
	for _, b := range []int64{8, 9} {
		head := fmt.Sprintf("ai/%d-x", b)
		g.commit("main", head, fmt.Sprintf("b%d.go", b), "package a\n")
		gitIn(t, person, "checkout", "--quiet", "-B", "main", "origin/main")
		gitIn(t, person, "merge", "--quiet", "--no-ff", "--no-edit", head)
		gitIn(t, person, "push", "--quiet", "origin", "main")
		mem.Pulls = append(mem.Pulls, forge.PullRequest{Number: 900 + b, Head: head, Base: "main", Merged: true,
			MergeCommit: strings.TrimSpace(gitIn(t, person, "rev-parse", "HEAD"))})
	}
	g.commit("main", "main", ".gitea/workflows/ci.yaml", "on: [push, pull_request]\n")
	return g
}

// commit pushes one commit that writes a file to branch, made from origin's base.
func (g lateGit) commit(base, branch, path, content string) {
	g.t.Helper()
	gitIn(g.t, g.person, "fetch", "--quiet", "origin")
	gitIn(g.t, g.person, "checkout", "--quiet", "-B", branch, "origin/"+base)
	writeFile(g.t, filepath.Join(g.person, path), content)
	gitIn(g.t, g.person, "add", ".")
	gitIn(g.t, g.person, "commit", "--quiet", "-m", "write "+path)
	gitIn(g.t, g.person, "push", "--quiet", "origin", branch)
}

func (g lateGit) run(part int64) {
	g.t.Helper()
	if ran, err := g.svc.RunState(context.Background(), part); err != nil || !ran {
		g.t.Fatalf("RunState(%d) = %t, %v", part, ran, err)
	}
	if status(g.mem, part) != "status/in-review" {
		g.t.Fatalf("#%d did not reach review: %v", part, g.mem.Comments[part])
	}
}

// wantFiles holds that a branch of the origin has the files.
func (g lateGit) wantFiles(branch string, want ...string) {
	g.t.Helper()
	files := remoteFiles(g.t, g.origin, branch)
	for _, f := range want {
		if !slices.Contains(files, f) {
			g.t.Errorf("%s lacks %s: %v", branch, f, files)
		}
	}
}

// trunkMergesOf counts the merge commits the parent branch holds and the trunk does not.
func (g lateGit) trunkMergesOf(branch string) string {
	return strings.TrimSpace(gitIn(g.t, g.origin, "rev-list", "--count", "--merges", branch, "^main"))
}

// addsFile is an implementer that adds a file.
func addsFile(path string) checkoutStep {
	return checkoutStep{
		do:  func(t *testing.T, dir string) { writeFile(t, filepath.Join(dir, path), "package a // the part\n") },
		res: agent.Result{Text: "COMMIT: feat: the part\n\nAdds it."},
	}
}

// AC-2, AC-11, AC-13: both parts start with the blockers' work, from one merge of the trunk, whose
// workflow change is pushed as it is and handed over to nobody.
func TestTwoPartsStartFromOneMergeOfTheTrunk(t *testing.T) {
	g := newLateGit(t, &checkoutRunner{t: t, steps: []checkoutStep{addsFile("p6.go"), addsFile("p10.go")}})

	g.run(6)
	tip := gitIn(t, g.origin, "rev-parse", parentBranchOf5)
	g.run(10)

	if got := gitIn(t, g.origin, "rev-parse", parentBranchOf5); got != tip {
		t.Error("the second part moved the parent branch")
	}
	if n := g.trunkMergesOf(parentBranchOf5); n != "1" {
		t.Errorf("%s merges on the parent branch, want 1", n)
	}
	g.wantFiles(parentBranchOf5, "plan.md", "b8.go", "b9.go")
	g.wantFiles("ai/6-issue-6", "plan.md", "b8.go", "b9.go", "p6.go")
	g.wantFiles("ai/10-issue-10", "plan.md", "b8.go", "b9.go", "p10.go")
	const ci = ".gitea/workflows/ci.yaml"
	if got, want := remoteFile(t, g.origin, parentBranchOf5, ci), remoteFile(t, g.origin, "main", ci); got != want {
		t.Errorf("the workflow file on the parent branch = %q, want the trunk's %q", got, want)
	}
	for _, pr := range g.mem.Pulls {
		if strings.Contains(pr.Body, ci) {
			t.Errorf("the trunk's workflow change was handed over in #%d:\n%s", pr.Number, pr.Body)
		}
	}
}

// racedRepo runs race just before its first push to the parent branch.
type racedRepo struct {
	gitops.Repo
	race *func()
}

func (r racedRepo) Push(ctx context.Context, branch string) error {
	if race := *r.race; race != nil && branch == parentBranchOf5 {
		*r.race = nil
		race()
	}
	return r.Repo.Push(ctx, branch)
}

// AC-8, AC-11: the parent branch moves between the fetch and the push. After a person's commit the
// trunk is merged again on the new tip; after another job's merge of the same trunk, nothing is.
func TestTheTrunkIsMergedAgainWhenTheParentBranchMoves(t *testing.T) {
	tests := []struct {
		name string
		race func(g lateGit)
		want []string
	}{
		{"a person pushes (AC-8)", func(g lateGit) { g.commit(parentBranchOf5, parentBranchOf5, "raced.go", "package a\n") }, []string{"raced.go"}},
		{"the other part's job merges the trunk (AC-11)", func(g lateGit) {
			gitIn(g.t, g.person, "fetch", "--quiet", "origin")
			gitIn(g.t, g.person, "checkout", "--quiet", "-B", parentBranchOf5, "origin/"+parentBranchOf5)
			gitIn(g.t, g.person, "merge", "--quiet", "--no-edit", "origin/main")
			gitIn(g.t, g.person, "push", "--quiet", "origin", parentBranchOf5)
		}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := newLateGit(t, &checkoutRunner{t: t, steps: []checkoutStep{addsFile("p6.go")}})
			race := func() { tt.race(g) }
			g.svc.States.Work = racedRepo{g.repo, &race}

			g.run(6)

			if race != nil {
				t.Fatal("the engine did not push to the parent branch")
			}
			if n := g.trunkMergesOf(parentBranchOf5); n != "1" {
				t.Errorf("%s merges on the parent branch, want 1", n)
			}
			g.wantFiles(parentBranchOf5, append(tt.want, "b8.go", "b9.go")...)
			g.wantFiles("ai/6-issue-6", append(tt.want, "b8.go", "b9.go", "p6.go")...)
		})
	}
}

// AC-14: the shipped implementer is told, whatever prompt a workflow adds and under either question
// setting, that only the engine merges, and it gets no new tool.
func TestTheImplementerLeavesMergesToTheEngine(t *testing.T) {
	const rule = "Only the engine merges, rebases or updates branches: do not do it, and do not offer to"
	agents, err := agent.Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workflow.LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	prompts := map[string]bool{"": true}
	for _, w := range cat.All() {
		for _, st := range w.States {
			if implements(st) {
				prompts[st.OnEnter.Prompt] = true
			}
		}
	}
	if !prompts[askFirstPrompt] || !prompts["prompts/fix.md"] {
		t.Fatalf("prompts %v: want the ask-first and the fix ones among them", prompts)
	}
	for prompt := range prompts {
		for _, decides := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s decides=%t", prompt, decides), func(t *testing.T) {
				a, err := questionRules(agents, &workflow.Hook{Agent: implementerAgent, Prompt: prompt}, project.Policy{Decides: decides})
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(a.SystemPrompt(), rule) {
					t.Errorf("the system prompt lacks %q", rule)
				}
				if want := []string{"Read", "Edit", "Write", "Glob", "Grep", "Bash"}; !slices.Equal(a.Allow, want) {
					t.Errorf("tools %v, want %v", a.Allow, want)
				}
				if want := []string{"Read(//proc/**)"}; !slices.Equal(a.Deny, want) {
					t.Errorf("denied %v, want %v", a.Deny, want)
				}
			})
		}
	}
}
