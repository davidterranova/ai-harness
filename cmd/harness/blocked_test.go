package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/boardsync"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// needs/you and the block of a ticket that open issues block before the work starts (#744), through
// sync-issue and the reconcile.

const designedBody = "A refined ticket.\n\n<!-- ai-harness:design -->\n## Technical design\n\nOne decision.\n<!-- /ai-harness:design -->\n\n" +
	"<!-- ai-harness:original -->\n<details><summary>Original request</summary>\n\nDo it.\n\n</details>\n<!-- /ai-harness:original -->\n"

// depsForge is a platform of the given kind where the dependency lists of some issues cannot be read.
type depsForge struct {
	*forge.Memory
	kind string
	fail map[int64]error
}

func (f *depsForge) Kind() string { return f.kind }

func (f *depsForge) ListBlockedBy(ctx context.Context, n int64) (forge.Blockers, error) {
	if err := f.fail[n]; err != nil {
		return nil, err
	}
	return f.Memory.ListBlockedBy(ctx, n)
}

type blockedEnv struct {
	t     *testing.T
	mem   *forge.Memory
	forge *depsForge
	eng   engines
	logs  *bytes.Buffer
}

// newBlockedEnv is a repository on Gitea, where the bot's label changes start jobs.
func newBlockedEnv(t *testing.T) *blockedEnv {
	t.Helper()
	mem, eng, logs := enginesFixture(t)
	f := &depsForge{Memory: mem, kind: forge.KindGitea, fail: map[int64]error{}}
	eng.client = f
	eng.proj.Enabled["bug"] = 2
	e := &blockedEnv{t: t, mem: mem, forge: f, eng: eng, logs: logs}
	e.must(boardsync.New(mem, eng.cat, eng.proj, eng.log).SyncLabels(t.Context()))
	return e
}

func (e *blockedEnv) must(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

// ticket adds a ticket of feature@11 that rests in its state: the state's agent, if any, has run.
func (e *blockedEnv) ticket(n int64, state, agent string, labels ...string) {
	e.t.Helper()
	e.mem.AddIssue(n, true, append([]string{"workflow/feature@11", "status/" + state}, labels...)...)
	e.must(e.mem.EditIssueBody(e.t.Context(), n, designedBody))
	if agent != "" {
		e.mem.AddComment(n, e.mem.Bot, fmt.Sprintf("done\n\n%sagent=%s entry=%d round=1 -->", nextactions.RunTagPrefix, agent, e.mem.Events[n][1].ID))
	}
}

// blockers adds open issues, which are no tickets, that block ticket n.
func (e *blockedEnv) blockers(n int64, by ...int64) {
	e.t.Helper()
	for _, b := range by {
		e.mem.AddIssue(b, true)
		e.must(e.mem.AddBlockedBy(e.t.Context(), n, b))
	}
}

// builders are the two writers of the block, wired as in run.
func (e *blockedEnv) builders() (*boardsync.Service, *dispatch.NextActions) {
	svc := boardsync.New(e.eng.client, e.eng.cat, e.eng.proj, e.eng.log)
	svc.Plans, svc.Bot = e.eng.agents.Plans, e.mem.Bot
	svc.Autonomy = levelReader(e.eng.client, e.eng.cat, e.eng.proj, e.mem.Bot, e.eng.getenv, e.eng.log)
	svc.Approval = approvalReader(e.eng.client, e.eng.cat, e.eng.proj, e.eng.agents, e.mem.Bot, e.eng.getenv, e.eng.log)
	svc.Facts = turnFacts(e.eng.client, e.eng.cat, e.eng.proj, e.eng.agents, e.mem.Bot, true, e.eng.getenv, e.eng.log)
	next := newNextActions(e.eng.cat, e.eng.proj, svc.Plans, e.eng.log)
	next.Bot, next.Autonomy, next.Approval, next.Facts = e.mem.Bot, svc.Autonomy, svc.Approval, svc.Facts
	return svc, next
}

// sync runs the step of sync-issue that syncs issue n and refreshes the tickets it blocks.
func (e *blockedEnv) sync(n int64) {
	e.t.Helper()
	svc, next := e.builders()
	_, err := e.eng.syncIssue(e.t.Context(), svc, *next, e.mem.Bot, n, "")
	e.must(err)
}

func (e *blockedEnv) reconcile() {
	e.t.Helper()
	svc, next := e.builders()
	err := reconciler{
		engines: e.eng, svc: svc, next: next,
		partsDone: dispatch.PartsDone{T: e.eng.client, Catalog: e.eng.cat, Next: next, Log: e.eng.log},
		copy: func(context.Context) (dispatch.MergeCopy, func(), error) {
			return nil, nil, errors.New("no pass needs a working copy")
		},
		closedSince: 24 * time.Hour, staleAfter: time.Hour, stdout: &bytes.Buffer{},
	}.run(e.t.Context())
	if err != nil {
		e.t.Fatalf("%v\n%s", err, e.logs)
	}
}

// want checks the label of ticket n, and what its expected step holds and leaves out.
func (e *blockedEnv) want(n int64, label bool, holds, leavesOut string) {
	e.t.Helper()
	if got := needsYou(e.t, e.mem, n); got != label {
		e.t.Errorf("needs/you on #%d = %t, want %t (labels %v)\n%s", n, got, label, labelsOf(e.t, e.mem, n), e.logs)
	}
	step := e.step(n)
	if !strings.Contains(step, holds) || (leavesOut != "" && strings.Contains(step, leavesOut)) {
		e.t.Errorf("the expected step of #%d must hold %q and not %q:\n%s", n, holds, leavesOut, step)
	}
}

func (e *blockedEnv) step(n int64) string {
	e.t.Helper()
	is, err := e.mem.GetIssue(e.t.Context(), n)
	e.must(err)
	_, rest, _ := strings.Cut(is.Body, "**Expected next step:**")
	step, _, _ := strings.Cut(rest, "**Other commands**")
	return step
}

const (
	nothingUntil = "Nothing is required until "
	approveStep  = "- `/ai approve`"
)

// AC-1, AC-3, AC-4, AC-17, AC-22: the sync of a blocked ticket decides its label.
func TestSyncOfABlockedTicket(t *testing.T) {
	tests := map[string]struct {
		state, agent, ai string
		want             bool
	}{
		"AC-1: Architecture":               {"architecture", "architect", "", false},
		"AC-3: Todo":                       {"todo", "", "", false},
		"AC-4: Architecture, needs input":  {"architecture", "architect", nextactions.LabelNeedsInput, true},
		"AC-4: Architecture, failed":       {"architecture", "architect", nextactions.LabelFailed, true},
		"AC-4: Architecture, paused":       {"architecture", "architect", nextactions.LabelPaused, true},
		"AC-4: Todo, needs input":          {"todo", "", nextactions.LabelNeedsInput, true},
		"AC-4: Todo, failed":               {"todo", "", nextactions.LabelFailed, true},
		"AC-4: Todo, paused":               {"todo", "", nextactions.LabelPaused, true},
		"AC-17: In Progress, none due":     {"in-progress", "implementer", "", true},
		"FR-5: in review, no pull request": {"in-review", "reviewer", "", true},
	}
	for name, tt := range tests {
		for _, had := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, with the label %t", name, had), func(t *testing.T) {
				e := newBlockedEnv(t)
				var labels []string
				if tt.ai != "" {
					labels = append(labels, tt.ai)
				}
				if had {
					labels = append(labels, nextactions.LabelNeedsYou)
				}
				e.ticket(4, tt.state, tt.agent, labels...)
				e.blockers(4, 7)
				e.sync(4)
				if got := needsYou(t, e.mem, 4); got != tt.want {
					t.Errorf("needs/you = %t, want %t\n%s", got, tt.want, e.logs)
				}
				if had && tt.state == "architecture" && tt.ai == "" && // AC-22
					!strings.Contains(e.logs.String(), `msg="label updated" issue=4 label=needs/you change=removed reason="open issues block it: #7"`) {
					t.Errorf("the log does not name the blocker:\n%s", e.logs)
				}
			})
		}
	}
}

// AC-16: in review with an open pull request whose CI has ended, a blocker changes nothing.
func TestSyncOfABlockedTicketInReview(t *testing.T) {
	e := newBlockedEnv(t)
	e.ticket(4, "in-review", "reviewer")
	e.blockers(4, 7)
	const branch = "ai/4-x"
	e.mem.SetFile(branch, "a.go", "package a")
	_, err := e.mem.CreatePullRequest(t.Context(), forge.PullRequest{Head: branch, Base: "main", Body: "Closes #4"})
	e.must(err)
	head, err := e.mem.BranchHead(t.Context(), branch)
	e.must(err)
	e.mem.SetRun(forge.Run{ID: 1, Status: forge.RunCompleted, Conclusion: forge.RunSuccess, Commit: head, Workflow: "ci.yaml"})
	e.sync(4)
	e.want(4, true, "Merge the pull request.", nothingUntil)
}

// AC-5, EC-8: the label goes with the ai/* label that kept it.
func TestABlockedTicketThatNoLongerFailsLosesNeedsYou(t *testing.T) {
	e := newBlockedEnv(t)
	e.ticket(4, "architecture", "architect", nextactions.LabelFailed, nextactions.LabelNeedsYou)
	e.blockers(4, 7)
	e.sync(4)
	e.want(4, true, "`ai/failed`", nothingUntil)
	e.must(e.mem.RemoveIssueLabel(t.Context(), 4, nextactions.LabelFailed))
	e.sync(4)
	e.want(4, false, nothingUntil+"#7 is closed", "")
}

// AC-6, AC-7, AC-8: the label comes back in the job of the last close, and goes at the reconcile that
// follows a reopening.
func TestTheLastCloseBringsNeedsYouBack(t *testing.T) {
	e := newBlockedEnv(t)
	e.ticket(4, "architecture", "architect")
	e.blockers(4, 7, 9)
	e.sync(4)
	e.want(4, false, nothingUntil+"#7, #9 are closed", approveStep)

	e.mem.SetOpen(7, false)
	e.sync(7)
	e.want(4, false, nothingUntil+"#9 is closed", "#7")

	e.mem.SetOpen(9, false)
	e.sync(9)
	e.want(4, true, approveStep, nothingUntil)

	e.mem.SetOpen(7, true)
	e.sync(7) // the job of a reopening cannot be told from another, and changes nothing (A-4)
	e.want(4, true, approveStep, nothingUntil)
	e.reconcile()
	e.want(4, false, nothingUntil+"#7 is closed", approveStep)
}

// AC-9, AC-10, AC-11, AC-12, AC-19: the reconcile covers the changes that no job applied.
func TestTheReconcileFollowsTheBlockers(t *testing.T) {
	t.Run("AC-9, AC-10: a dependency added, then removed", func(t *testing.T) {
		e := newBlockedEnv(t)
		e.ticket(4, "architecture", "architect")
		e.sync(4)
		e.want(4, true, approveStep, nothingUntil)
		e.blockers(4, 7)
		e.reconcile()
		e.want(4, false, nothingUntil+"#7 is closed", approveStep)
		e.mem.RemoveBlockedBy(4, 7)
		e.reconcile()
		e.want(4, true, approveStep, nothingUntil)
	})
	t.Run("AC-11: two closes that both jobs missed", func(t *testing.T) {
		e := newBlockedEnv(t)
		e.ticket(4, "architecture", "architect")
		e.blockers(4, 7, 9)
		e.sync(4)
		e.mem.SetOpen(7, false)
		e.mem.SetOpen(9, false)
		e.reconcile()
		e.want(4, true, approveStep, nothingUntil)
	})
	t.Run("AC-12: Todo, not recorded as waiting", func(t *testing.T) {
		e := newBlockedEnv(t)
		e.ticket(4, "todo", "")
		e.blockers(4, 7)
		e.sync(4)
		e.want(4, false, nothingUntil+"#7 is closed", "- `/ai start`")
		e.mem.SetOpen(7, false)
		e.reconcile()
		e.want(4, false, "- `/ai start`", nothingUntil)
	})
	t.Run("#801: a close in another repository, which starts no job here", func(t *testing.T) {
		e := newBlockedEnv(t)
		e.ticket(4, "architecture", "architect")
		e.mem.SetBlockedElsewhere(4, forge.Blocker{Repo: "o/other", Number: 7, Open: true})
		e.sync(4)
		e.want(4, false, nothingUntil+"o/other#7 is closed", approveStep)
		e.mem.SetBlockedElsewhere(4, forge.Blocker{Repo: "o/other", Number: 7})
		e.reconcile()
		e.want(4, true, approveStep, nothingUntil)
	})
	t.Run("AC-19: two tickets block each other", func(t *testing.T) {
		e := newBlockedEnv(t)
		e.ticket(4, "architecture", "architect", nextactions.LabelNeedsYou)
		e.ticket(5, "architecture", "architect", nextactions.LabelNeedsYou)
		e.must(e.mem.AddBlockedBy(t.Context(), 4, 5))
		e.must(e.mem.AddBlockedBy(t.Context(), 5, 4))
		e.reconcile()
		e.want(4, false, "#5 and this ticket block each other: remove one of the two dependencies.", "")
		e.want(5, false, "#4 and this ticket block each other: remove one of the two dependencies.", "")
	})
}

// FR-7: a blocker that the reconcile itself closes, a part merged into its parent branch, on a platform
// where that close starts no job.
func TestTheReconcileFollowsABlockerItCloses(t *testing.T) {
	e := newBlockedEnv(t)
	e.forge.kind = forge.KindGitHub
	e.ticket(5, "split", "")
	e.ticket(6, "in-review", "reviewer")
	e.ticket(7, "todo", "") // another part, so the split goes on
	e.mem.LinkPart(6, 5)
	e.mem.LinkPart(7, 5)
	e.ticket(4, "architecture", "architect")
	e.must(e.mem.AddBlockedBy(t.Context(), 4, 6))
	e.sync(4)
	e.want(4, false, nothingUntil+"#6 is closed", approveStep)
	e.mem.Pulls = append(e.mem.Pulls, forge.PullRequest{Number: 901, Head: "ai/6-x", Base: "feature/5-x", Body: "Refs #6", Merged: true})
	e.reconcile()
	if is, err := e.mem.GetIssue(t.Context(), 6); err != nil || is.Open {
		t.Fatalf("the reconcile did not close the merged part: %+v, %v\n%s", is, err, e.logs)
	}
	e.want(4, true, approveStep, nothingUntil)
}

// AC-13, AC-14, AC-15: a list that cannot be read leaves the label, one the platform does not have and a
// deleted blocker count as no blocker.
func TestSyncWithUnreadableBlockers(t *testing.T) {
	for _, had := range []bool{false, true} {
		for name, tt := range map[string]struct {
			fail    error
			deleted bool
			want    bool
			warns   bool
		}{
			"AC-13: unreadable": {fail: errors.New("boom"), want: had, warns: true},
			"AC-14: not found":  {fail: fmt.Errorf("dependencies: %w", forge.ErrNotFound), want: true},
			"AC-15: deleted":    {deleted: true, want: true},
		} {
			t.Run(fmt.Sprintf("%s, with the label %t", name, had), func(t *testing.T) {
				e := newBlockedEnv(t)
				var labels []string
				if had {
					labels = append(labels, nextactions.LabelNeedsYou)
				}
				e.ticket(4, "architecture", "architect", labels...)
				e.blockers(4, 7)
				if tt.deleted {
					e.mem.DeleteIssue(7)
				}
				e.forge.fail[4] = tt.fail
				e.sync(4)
				if got := needsYou(t, e.mem, 4); got != tt.want {
					t.Errorf("needs/you = %t, want %t\n%s", got, tt.want, e.logs)
				}
				const warning = `level=WARN msg="cannot tell whether the ticket needs a person: the label stays as it is" issue=4`
				if warned := strings.Contains(e.logs.String(), warning); warned != tt.warns {
					t.Errorf("warned %t, want %t:\n%s", warned, tt.warns, e.logs)
				}
			})
		}
	}
}

// AC-20, EC-10: the job of the blocker's close starts no agent on the ticket it blocked, so an agent that is
// due keeps the label off only where a label change starts a job.
func TestTheCloseOfABlockerStartsNoAgent(t *testing.T) {
	for kind, want := range map[string]bool{forge.KindGitHub: true, forge.KindGitea: false} {
		t.Run(kind, func(t *testing.T) {
			e := newBlockedEnv(t)
			e.forge.kind = kind
			e.ticket(4, "architecture", "") // the architect is due
			e.blockers(4, 7)
			e.mem.SetOpen(7, false)
			e.sync(7)
			if got := needsYou(t, e.mem, 4); got != want {
				t.Errorf("needs/you = %t, want %t\n%s", got, want, e.logs)
			}
		})
	}
}

// AC-26, EC-9: the block follows the close although the label does not change.
func TestTheCloseOfABlockerRefreshesTheBlockInTodo(t *testing.T) {
	e := newBlockedEnv(t)
	e.ticket(4, "todo", "")
	e.blockers(4, 7)
	e.sync(4)
	e.want(4, false, nothingUntil+"#7 is closed", "- `/ai start`")
	e.mem.SetOpen(7, false)
	e.sync(7)
	e.want(4, false, "- `/ai start`", nothingUntil)
}

// AC-21, NFR-2, TD-5: the refresh after a close leaves ignored tickets, Backlog and tickets it does not block
// alone, and a ticket whose blockers cannot be read keeps no other from it.
func TestTheRefreshAfterACloseIsConfined(t *testing.T) {
	e := newBlockedEnv(t)
	e.blockersOf7(4, 5, 6, 8)
	e.ticket(9, "architecture", "architect") // blocked by nothing
	e.forge.fail[4] = errors.New("boom")
	before := map[int64][]string{}
	for _, n := range []int64{4, 5, 8, 9} {
		before[n] = labelsOf(t, e.mem, n)
	}
	e.mem.SetOpen(7, false)
	e.sync(7)
	for n, labels := range before {
		is, err := e.mem.GetIssue(t.Context(), n)
		e.must(err)
		if !slices.Equal(is.Labels, labels) || is.Body != designedBody {
			t.Errorf("#%d changed: %v, was %v\n%s", n, is.Labels, labels, is.Body)
		}
	}
	e.want(6, true, approveStep, nothingUntil)
	if !strings.Contains(e.logs.String(), `level=WARN msg="cannot tell whether the closed issue blocks the ticket" issue=4 blocker=7 error=boom`) {
		t.Errorf("log:\n%s", e.logs)
	}

	e.mem.SetOpen(7, true)
	e.reconcile()
	if got := labelsOf(t, e.mem, 5); !slices.Equal(got, before[5]) {
		t.Errorf("AC-21: the reconcile changed an ignored ticket: %v, was %v", got, before[5])
	}
}

// blockersOf7 adds #7 and the tickets it blocks: failing and good in Architecture, ignored with
// harness/ignore and needs/you, and backlog in Backlog.
func (e *blockedEnv) blockersOf7(failing, ignored, good, backlog int64) {
	e.t.Helper()
	e.mem.AddIssue(7, true)
	e.ticket(failing, "architecture", "architect")
	e.ticket(ignored, "architecture", "architect", boardsync.IgnoreLabel, nextactions.LabelNeedsYou)
	e.ticket(good, "architecture", "architect")
	e.ticket(backlog, "backlog", "")
	for _, n := range []int64{failing, ignored, good, backlog} {
		e.must(e.mem.AddBlockedBy(e.t.Context(), n, 7))
	}
}

// NFR-5, TD-3: board sync and dispatch write the same block for a blocked ticket, so neither rewrites the
// other's.
func TestBothBuildersWriteTheSameBlockedBlock(t *testing.T) {
	for _, state := range []string{"refinement", "architecture", "todo"} {
		for _, part := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, a part %t", state, part), func(t *testing.T) {
				e := newBlockedEnv(t)
				agent := map[string]string{"refinement": "refiner", "architecture": "architect"}[state]
				e.ticket(4, state, agent)
				e.blockers(4, 7, 9)
				e.must(e.mem.AddBlockedBy(t.Context(), 7, 4))
				if part {
					e.ticket(5, "split", "")
					e.mem.LinkPart(4, 5)
				}
				svc, next := e.builders()
				next.Sync(t.Context(), e.eng.client, 4)
				byDispatch, err := e.mem.GetIssue(t.Context(), 4)
				e.must(err)
				if !strings.Contains(byDispatch.Body, "#7 and this ticket block each other") {
					t.Fatalf("dispatch's block:\n%s", byDispatch.Body)
				}
				syncTicket(t, svc, 4, "")
				bySync, err := e.mem.GetIssue(t.Context(), 4)
				e.must(err)
				if bySync.Body != byDispatch.Body {
					t.Errorf("board sync wrote:\n%s\ndispatch wrote:\n%s", bySync.Body, byDispatch.Body)
				}
			})
		}
	}
}
