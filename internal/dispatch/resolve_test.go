package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

var (
	errRefused  = fmt.Errorf("%w: ! [remote rejected] ai/5-x (protected branch hook declined)", gitops.ErrPushRefused)
	errNoWfPerm = fmt.Errorf("%w: ! [remote rejected] refusing to allow an App to create or update workflow `.github/workflows/ci.yaml` without `workflows` permission", gitops.ErrPushRefused)
)

// hooked runs before ahead of each of the env's agent calls: a person's `/ai stop`, or the sweep of
// a lost job.
func (e *resolveEnv) hooked(before func(), replies ...agent.Result) {
	h := &hookRunner{scriptRunner: scriptRunner{replies: replies}, before: before}
	e.svc.Runner, e.runner = h, &h.scriptRunner
}

// resolveEnv is ticket #5 on feature@7 with the bot's pull request #900 from ai/5-x into main.
type resolveEnv struct {
	mem    *forge.Memory
	svc    *Service
	work   *fakeWork
	runner *scriptRunner
	pr     forge.PullRequest
	issues int // open issues before the command
}

func newResolveEnv(t *testing.T, status string, work *fakeWork, replies ...agent.Result) *resolveEnv {
	t.Helper()
	ctx := context.Background()
	runner := &scriptRunner{replies: replies}
	mem, svc := v7Setup(t, runner, status, work)
	svc.States.Project.Checks = []string{"go test ./..."}
	work.resumed = true
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/5-x", Base: "main", Title: "feat: x", Body: "Closes #5"})
	if err != nil {
		t.Fatal(err)
	}
	open, err := mem.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		t.Fatal(err)
	}
	return &resolveEnv{mem: mem, svc: svc, work: work, runner: runner, pr: pr, issues: len(open)}
}

// command posts `/ai resolve-conflicts <args>` by dev on an issue, handles it and returns its id.
func (e *resolveEnv) command(t *testing.T, on int64, args string) int64 {
	t.Helper()
	return e.commandAs(t, "dev", on, args)
}

// commandAs is command, posted by author.
func (e *resolveEnv) commandAs(t *testing.T, author string, on int64, args string) int64 {
	t.Helper()
	ctx := context.Background()
	e.mem.AddComment(on, author, strings.TrimSpace("/ai resolve-conflicts "+args))
	comments, _ := e.mem.ListComments(ctx, on)
	id := comments[len(comments)-1].ID
	if _, err := e.svc.HandleIssue(ctx, on); err != nil {
		t.Fatalf("HandleIssue: %v", err)
	}
	return id
}

// replies are the bot's comments on an issue that answer the command.
func (e *resolveEnv) replies(on, cmd int64) []string {
	comments, _ := e.mem.ListComments(context.Background(), on)
	var out []string
	for _, c := range comments {
		if c.Author == "ai-bot" && strings.Contains(c.Body, Marker(cmd)) {
			out = append(out, c.Body)
		}
	}
	return out
}

// report is the one report of the command on the ticket.
func (e *resolveEnv) report(t *testing.T, cmd int64) string {
	t.Helper()
	got := e.replies(5, cmd)
	if len(got) != 1 {
		t.Fatalf("the ticket holds %d replies to the command, want 1: %q", len(got), got)
	}
	return got[0]
}

func (e *resolveEnv) labels(t *testing.T) forge.Issue {
	t.Helper()
	is, err := e.mem.GetIssue(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	return is
}

// unchangedTicket checks what holds whatever the outcome (FR-15, FR-16): the status and the ai/*
// label are the ones before, nothing was created, no review count was recorded and only the
// implementer ran.
func (e *resolveEnv) unchangedTicket(t *testing.T, status, label string) {
	t.Helper()
	ctx := context.Background()
	is := e.labels(t)
	if !is.HasLabel(status) {
		t.Errorf("the status moved: labels %v", is.Labels)
	}
	for _, l := range []string{labelWorking, labelFailed, labelNeedsInput, labelPaused} {
		if is.HasLabel(l) != (l == label) {
			t.Errorf("ai/* label: labels %v, want %q", is.Labels, label)
		}
	}
	if len(e.mem.Pulls) != 1 {
		t.Errorf("a pull request was opened: %+v", e.mem.Pulls)
	}
	if open, _ := e.mem.ListIssues(ctx, forge.ListFilter{Open: true}); len(open) != e.issues {
		t.Errorf("an issue was created: %d open, %d before", len(open), e.issues)
	}
	for _, n := range []int64{5, e.pr.Number} {
		for _, c := range e.mem.Comments[n] {
			if anyReviewCount.MatchString(c) {
				t.Errorf("a review count was recorded on #%d: %q", n, c)
			}
		}
	}
	for _, a := range e.runner.agents {
		if a.Name != "implementer" {
			t.Errorf("the %s agent ran", a.Name)
		}
	}
	if len(e.work.applies) != 0 {
		t.Errorf("CI changes were applied: %+v", e.work.applies) // D13
	}
}

// checksFailing is a check runner that fails its first check that many times, each confirmed by the second
// run (#845), then passes.
func checksFailing(times int) CheckRunner {
	calls := 0
	return func(context.Context, string, string) (string, error) {
		calls++
		if calls <= 2*times {
			return "--- FAIL: TestExport", errors.New("exit status 1")
		}
		return "ok", nil
	}
}

func conflictIn(paths ...string) []gitops.MergeResult {
	return []gitops.MergeResult{{Conflicts: paths}}
}

const resolution = "a.go: kept both the new flag and the renamed field\n\nNo other file changed."

// The job of a `/ai resolve-conflicts` that ends with a question leaves the pull request conflicting, so
// it must not go on to the due review (#786).
func TestNoReviewAfterAResolveConflictsQuestion(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{merge: gitops.MergeResult{Conflicts: []string{"a.go"}}, changed: [][]string{{"a.go"}}}
	e := newResolveEnv(t, "status/in-review", work,
		agent.Result{Text: "NEEDS_INPUT: Which name wins, `Total` or `Sum`?"},
		agent.Result{Text: "Fine.\nVERDICT: approve"}) // the reviewer's, if it starts
	e.mem.SetMergeState(e.pr.Number, forge.MergeConflict)

	id := e.command(t, 5, "")
	if report := e.report(t, id); !strings.Contains(report, "asked a question") {
		t.Fatalf("the resolution did not end with a question:\n%s", report)
	}
	if _, err := e.svc.RunState(ctx, 5); err != nil { // the next step of the same job
		t.Fatalf("RunState: %v", err)
	}

	var ran []string
	for _, a := range e.runner.agents {
		ran = append(ran, a.Name)
	}
	if got := strings.Join(ran, ", "); got != "implementer" {
		t.Errorf("agents run = %q, want only the implementer: the pull request still conflicts", got)
	}
}

// moveHead commits to the pull request's branch, as a person does, and has the checkout follow it.
func (e *resolveEnv) moveHead(t *testing.T, content string) {
	t.Helper()
	ctx := context.Background()
	if len(e.mem.Files[e.pr.Head]) == 0 {
		e.mem.SetFile(e.pr.Head, "start.txt", "x")
	}
	if _, err := e.mem.CommitToBranch(ctx, e.pr.Head, "by hand", map[string]string{"a.go": content}, nil); err != nil {
		t.Fatal(err)
	}
	head, err := e.mem.BranchHead(ctx, e.pr.Head)
	if err != nil {
		t.Fatal(err)
	}
	e.work.head = head
}

// moveBase commits to the pull request's base, whose head stays.
func (e *resolveEnv) moveBase(t *testing.T, content string) {
	t.Helper()
	if _, err := e.mem.CommitToBranch(context.Background(), e.pr.Base, "on the base", map[string]string{"a.go": content}, nil); err != nil {
		t.Fatal(err)
	}
}

// questionMark is the mark of a question about the pull request as it is now.
func (e *resolveEnv) questionMark(t *testing.T) string {
	t.Helper()
	tip, err := e.mem.BranchHead(context.Background(), e.pr.Base)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf(resolveQuestionFmt, e.pr.Number, e.work.head, tip)
}

// The review that waits for the answer starts once the conflict is resolved, or on request (#786).
func TestTheReviewAfterAResolveConflictsQuestion(t *testing.T) {
	ctx := context.Background()
	const question = "NEEDS_INPUT: Which name wins, `Total` or `Sum`?"
	approve := agent.Result{Text: "Fine.\nVERDICT: approve"}
	comment := func(e *resolveEnv, body string) {
		e.mem.AddComment(5, "dev", body)
		if _, err := e.svc.HandleIssue(ctx, 5); err != nil {
			t.Fatal(err)
		}
	}
	tests := map[string]struct {
		replies []agent.Result // after the question
		then    func(e *resolveEnv)
		waits   int
		want    string // the agents that run after the question
	}{
		"still conflicting": {},
		"a plain comment is no answer": {then: func(e *resolveEnv) {
			comment(e, "`Total`, I think.")
		}},
		// The merge state still says conflict: Gitea says so while it checks the new head.
		"answered, and the resolution is pushed": {replies: []agent.Result{{Text: resolution}, approve}, want: "implementer, reviewer",
			then: func(e *resolveEnv) { comment(e, "/ai resolve-conflicts `Total`") }},
		"answered, and a second question": {replies: []agent.Result{{Text: question}}, want: "implementer",
			then: func(e *resolveEnv) { comment(e, "/ai resolve-conflicts `Total`") }},
		"answered, and the resolution fails": {replies: []agent.Result{{Text: "tried"}, {Text: "tried again"}}, want: "implementer, implementer",
			then: func(e *resolveEnv) {
				e.work.stuck = []string{"a.go"}
				comment(e, "/ai resolve-conflicts `Total`")
			}},
		"merged by hand": {replies: []agent.Result{approve}, want: "reviewer",
			then: func(e *resolveEnv) { e.mem.SetMergeState(e.pr.Number, forge.MergeClean) }},
		// Gitea's conflict check runs or failed on the new head: the platform still says conflict.
		"merged by hand, and the platform still reports a conflict": {replies: []agent.Result{approve}, want: "reviewer",
			then: func(e *resolveEnv) {
				e.moveHead(t, "merged")
				e.work.merge = gitops.MergeResult{}
			}},
		"a push by hand that resolves nothing": {then: func(e *resolveEnv) { e.moveHead(t, "other") }},
		"resolved on the base, and the platform still reports a conflict": {replies: []agent.Result{approve}, want: "reviewer",
			then: func(e *resolveEnv) {
				e.moveBase(t, "reverted")
				e.work.merge = gitops.MergeResult{Merged: true}
			}},
		"a commit on the base that resolves nothing": {then: func(e *resolveEnv) { e.moveBase(t, "other") }},
		"up to date on the same head, and the platform still reports a conflict": {replies: []agent.Result{approve}, want: "reviewer",
			then: func(e *resolveEnv) {
				e.work.merge = gitops.MergeResult{}
				comment(e, "/ai resolve-conflicts")
			}},
		"/ai retry": {replies: []agent.Result{approve}, want: "reviewer",
			then: func(e *resolveEnv) { comment(e, "/ai retry") }},
		"a merge state never computed": {replies: []agent.Result{approve}, waits: 3, want: "reviewer",
			then: func(e *resolveEnv) { e.mem.SetMergeState(e.pr.Number, forge.MergeUnknown) }},
		"a conflict computed on a later read": {waits: 1,
			then: func(e *resolveEnv) {
				e.mem.SetMergeState(e.pr.Number, forge.MergeUnknown)
				count := e.svc.Wait
				e.svc.Wait = func(ctx context.Context, d time.Duration) error {
					e.mem.SetMergeState(e.pr.Number, forge.MergeConflict)
					return count(ctx, d)
				}
			}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			work := &fakeWork{merge: gitops.MergeResult{Conflicts: []string{"a.go"}}, changed: [][]string{{"a.go"}}}
			e := newResolveEnv(t, "status/in-review", work, append([]agent.Result{{Text: question}}, tt.replies...)...)
			e.moveHead(t, "start")
			e.mem.SetMergeState(e.pr.Number, forge.MergeConflict)
			waits := 0
			e.svc.Wait = func(context.Context, time.Duration) error { waits++; return nil }
			e.command(t, 5, "")
			if tt.then != nil {
				tt.then(e)
			}
			if _, err := e.svc.RunState(ctx, 5); err != nil {
				t.Fatalf("RunState: %v", err)
			}
			var ran []string
			for _, a := range e.runner.agents[1:] {
				ran = append(ran, a.Name)
			}
			if got := strings.Join(ran, ", "); got != tt.want {
				t.Errorf("agents run after the question = %q, want %q", got, tt.want)
			}
			if waits != tt.waits {
				t.Errorf("waited %d times for the merge state, want %d", waits, tt.waits)
			}
		})
	}
}

// While the reviewer waits for the answer, nothing is due for the queue pass, and the ticket and the
// report's block say that a person acts next (#786).
func TestNoReviewIsDueAfterAResolveConflictsQuestion(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}}
	e := newResolveEnv(t, "status/in-review", work, agent.Result{Text: "NEEDS_INPUT: Which name wins?"})
	e.mem.SetFile("main", "a.go", "package a")
	e.mem.SetFile(e.pr.Head, ".gitea/workflows/ci.yaml", ciWorkflow) // no run starts on a conflicting head
	e.moveHead(t, "start")
	e.mem.SetMergeState(e.pr.Number, forge.MergeConflict)
	id := e.command(t, 5, "")
	is := e.labels(t)
	v, err := e.svc.viewTicket(ctx, is)
	if err != nil || len(v.due) != 0 {
		t.Errorf("due runs = %q, %v; want none", v.names(), err)
	}
	w, st, _ := e.svc.currentState(is)
	if due, _, err := e.svc.TurnFacts(true).AgentDue(ctx, is, w, st); err != nil || due {
		t.Errorf("AgentDue = %t, %v; want false", due, err)
	}
	if !is.HasLabel(nextactions.LabelNeedsYou) {
		t.Errorf("labels %v, want %s: a person answers", is.Labels, nextactions.LabelNeedsYou)
	}
	if report := e.report(t, id); strings.Contains(report, "there is nothing for you to do for now") {
		t.Errorf("the report says that nobody waits for the reader:\n%s", report)
	}
}

// A head or a base that moved needs one job, whose trial merge tells whether they still conflict. When they
// do, the question's mark takes the new head and tip, so that nothing is due any more (#786).
func TestAMoveThatStillConflictsStartsOneJob(t *testing.T) {
	ctx := context.Background()
	question := agent.Result{Text: "NEEDS_INPUT: Which name wins?"}
	tests := map[string]struct {
		during func(e *resolveEnv) // while the agent that asks the question works
		after  func(e *resolveEnv) // after the question
	}{
		"the head": {after: func(e *resolveEnv) { e.moveHead(t, "by hand") }},
		"the base": {after: func(e *resolveEnv) { e.moveBase(t, "other") }},
		// The merge that conflicted did not hold this commit.
		"the base, before the question is posted": {during: func(e *resolveEnv) { e.moveBase(t, "other") }},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			work := &fakeWork{merge: gitops.MergeResult{Conflicts: []string{"a.go"}}, changed: [][]string{{"a.go"}}}
			e := newResolveEnv(t, "status/in-review", work, question)
			if tt.during != nil {
				e.hooked(func() { tt.during(e) }, question)
			}
			e.moveHead(t, "start")
			e.mem.SetMergeState(e.pr.Number, forge.MergeConflict)
			id := e.command(t, 5, "")
			due := func(want string) {
				t.Helper()
				if v, err := e.svc.viewTicket(ctx, e.labels(t)); err != nil || v.names() != want {
					t.Errorf("due runs = %q, %v; want %q", v.names(), err, want)
				}
			}
			if tt.after != nil {
				due("")
				tt.after(e)
			}
			due("reviewer")
			merges := len(work.merged)
			for range 2 {
				if ran, err := e.svc.RunState(ctx, 5); err != nil || ran {
					t.Fatalf("RunState = %t, %v; want the review held", ran, err)
				}
				due("")
			}
			if got := len(work.merged) - merges; got != 1 {
				t.Errorf("%d trial merges, want one for the move", got)
			}
			if report, mark := e.report(t, id), e.questionMark(t); !strings.Contains(report, "asked a question") || !strings.Contains(report, mark) {
				t.Errorf("the report does not hold %s:\n%s", mark, report)
			}
		})
	}
}

// A question confirms a conflict for needs/you only on the head and the tip of the base it names: on Gitea,
// the state the platform reports may be a check that failed (#786).
func TestAQuestionConfirmsTheConflictOfItsMergeOnly(t *testing.T) {
	ctx := context.Background()
	tests := map[string]struct {
		moved, baseMoved bool // since the question
		conflicts        bool // the trial merge conflicts
		want             bool
		copies           int
	}{
		"the same head and base":                   {want: true},
		"a moved head, clean":                      {moved: true, copies: 1},
		"a moved head, still conflicting":          {moved: true, conflicts: true, want: true, copies: 1},
		"same head, moved base, clean":             {baseMoved: true, copies: 1},
		"same head, moved base, still conflicting": {baseMoved: true, conflicts: true, want: true, copies: 1},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newResolveEnv(t, "status/in-review", &fakeWork{})
			e.moveHead(t, "start")
			e.mem.SetMergeState(e.pr.Number, forge.MergeConflict)
			e.mem.AddComment(5, "ai-bot", e.questionMark(t))
			if tt.moved {
				e.moveHead(t, "by hand")
			}
			if tt.baseMoved {
				e.moveBase(t, "other")
			}
			fake := newFakeCopy(e.mem)
			if tt.conflicts {
				fake.conflicts[e.pr.Head] = []string{"a.go"}
			}
			got, err := e.svc.turnFacts(true, fake.open).PullConflicts(ctx, 5, e.pr)
			if err != nil || got != tt.want {
				t.Errorf("PullConflicts = %t, %v; want %t", got, err, tt.want)
			}
			if fake.opened != tt.copies {
				t.Errorf("%d copies opened, want %d", fake.opened, tt.copies)
			}
		})
	}
}

func TestNeutraliseBreaksTheResolveQuestionMark(t *testing.T) {
	for _, mark := range []string{fmt.Sprintf(resolveQuestionFmt, 900, shaA, shaA), fmt.Sprintf(resolveOverFmt, 900)} {
		if got := neutralise(mark); !resolveQuestionRe.MatchString(mark) || resolveQuestionRe.MatchString(got) {
			t.Errorf("neutralise(%q) = %q", mark, got)
		}
	}
}

func TestResolveConflictsOutcomes(t *testing.T) {
	tests := []struct {
		name    string
		work    *fakeWork
		replies []string
		label   string // the ticket's ai/* label before the command
		args    string
		arrange func(e *resolveEnv)
		pushed  []string
		agents  int
		want    []string
		notWant []string
		check   func(t *testing.T, e *resolveEnv)
	}{
		{name: "up to date", work: &fakeWork{merges: []gitops.MergeResult{{}}},
			want: []string{"`ai/5-x` already holds `main`", "nothing was pushed"}, notWant: []string{"~$"}},
		{name: "clean merge", work: &fakeWork{merges: []gitops.MergeResult{{Merged: true}}},
			pushed: []string{"ai/5-x"},
			want:   []string{"Merged `main` into `ai/5-x` in `abc123`, without conflicts and with no agent run", "stays in **In Review**"}, notWant: []string{"~$", "usage"},
			check: func(t *testing.T, e *resolveEnv) {
				if m := e.work.messages[0]; !strings.HasPrefix(m, "Merge main into ai/5-x\n\nRequested by @dev\nRefs #5") {
					t.Errorf("merge message = %q", m)
				}
			}},
		{name: "clean, then the branch moves, then clean again", work: &fakeWork{merges: []gitops.MergeResult{{Merged: true}, {Merged: true}}, pushErrs: []error{errMoved, nil}},
			pushed: []string{"ai/5-x"}, want: []string{"without conflicts"},
			check: func(t *testing.T, e *resolveEnv) {
				if len(e.work.merged) != 2 {
					t.Errorf("the base is merged into the new tip: merged %v", e.work.merged)
				}
			}},
		{name: "clean, then the branch moves to a tip that holds the base", work: &fakeWork{merges: []gitops.MergeResult{{Merged: true}, {}}, pushErrs: []error{errMoved}},
			want: []string{"already holds `main`"}},
		{name: "clean, then the branch moves to a tip that conflicts", work: &fakeWork{merges: []gitops.MergeResult{{Merged: true}, {Conflicts: []string{"a.go"}}}, pushErrs: []error{errMoved, nil}, changed: [][]string{{"a.go"}}},
			replies: []string{resolution}, pushed: []string{"ai/5-x"}, agents: 1, want: []string{"`a.go`: kept both"}},
		{name: "the branch keeps moving under a clean merge", work: &fakeWork{merges: []gitops.MergeResult{{Merged: true}, {Merged: true}, {Merged: true}}, pushErr: errMoved},
			want: []string{"kept moving", "Post `/ai resolve-conflicts` again"}},
		{name: "a conflict resolved", label: labelNeedsInput, args: "keep the new flag",
			work:    &fakeWork{merges: conflictIn("a.go", "docs/releases.md"), changed: [][]string{{"a.go", "docs/releases.md", "b_test.go"}}, edited: []string{"a.go", "b_test.go", "docs/releases.md"}},
			replies: []string{"- `a.go`: kept both the new flag and the renamed field\n- docs/releases.md: kept both entries\n\nb_test.go: the test used the old name."},
			pushed:  []string{"ai/5-x"}, agents: 1,
			want: []string{"✅ **Merged `main` into `ai/5-x`** (pull request #900) in `abc123`", "- `a.go`: kept both the new flag and the renamed field", "- `docs/releases.md`: kept both entries",
				"**Other files the agent changed:** `b_test.go`.", "`go test ./...` passed", "b_test.go: the test used the old name", "implementer · claude-sonnet-5-5", "ai-harness:usage"},
			notWant: []string{"/ai retry", "failed on the first attempt"},
			check: func(t *testing.T, e *resolveEnv) {
				task := e.runner.tasks[0]
				for _, w := range []string{"merged `main`, the base of the pull request, into `ai/5-x`", "`a.go`, `docs/releases.md`", "## Guidance from @dev\n\nkeep the new flag", "write no `COMMIT:` line", "each line starting with one mark of the legend and following the rule of your instructions"} {
					if !strings.Contains(task, w) {
						t.Errorf("task misses %q:\n%s", w, task)
					}
				}
				if strings.Contains(task, "## Issue #5") || strings.Contains(task, "Discussion") {
					t.Errorf("the task holds more than the merge:\n%s", task)
				}
				if len(e.work.commits) != 1 || !strings.HasPrefix(e.work.commits[0], "Merge main into ai/5-x") {
					t.Errorf("commits = %q", e.work.commits)
				}
			}},
		{name: "a report without a COMMIT line costs no attempt", work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}},
			replies: []string{"Done."}, pushed: []string{"ai/5-x"}, agents: 1, want: []string{"- `a.go`: not described by the agent"}},
		{name: "markers left, then resolved", work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}, markers: []string{"a.go"}},
			replies: []string{"a.go: half done", resolution}, pushed: []string{"ai/5-x"}, agents: 2,
			check: func(t *testing.T, e *resolveEnv) {
				if !strings.Contains(e.runner.tasks[1], "still hold conflict markers") || !strings.Contains(e.runner.tasks[1], "`a.go`") {
					t.Errorf("second task = %q", e.runner.tasks[1])
				}
			}},
		{name: "a check fails, then passes", work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}},
			arrange: func(e *resolveEnv) { e.svc.States.Checks = checksFailing(1) },
			replies: []string{resolution, "Fixed the test the merge broke in b_test.go."}, pushed: []string{"ai/5-x"}, agents: 2,
			want: []string{"`go test ./...` failed on the first attempt, and the agent fixed it", "- `a.go`: kept both", "Fixed the test the merge broke"},
			check: func(t *testing.T, e *resolveEnv) {
				if !strings.Contains(e.runner.tasks[1], "--- FAIL: TestExport") {
					t.Errorf("second task = %q", e.runner.tasks[1])
				}
			}},
		{name: "markers left after two attempts", label: labelFailed, work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}, stuck: []string{"a.go"}},
			replies: []string{"tried", "tried again"}, agents: 2,
			want: []string{"conflicts in `a.go` are not resolved after 2 attempts", "Nothing was pushed", "`/ai resolve-conflicts <guidance>`", "merge `main` into `ai/5-x` by hand", "outcome\":\"failed"}},
		{name: "a check still fails after two attempts", work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}},
			arrange: func(e *resolveEnv) { e.svc.States.Checks = checksFailing(2) },
			replies: []string{resolution, "fixed?"}, agents: 2,
			want: []string{"the check `go test ./...` still fails after 2 attempts", "Nothing was pushed"}},
		{name: "a question", label: labelNeedsInput, work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}},
			replies: []string{"Both sides rename the field.\n\nNEEDS_INPUT: Which name wins, `Total` or `Sum`?"}, agents: 1,
			want: []string{"asked a question", "Which name wins", "Both sides rename the field", "post `/ai resolve-conflicts <your answer>`"}, notWant: []string{"/ai retry"}},
		{name: "the budget is reached", work: &fakeWork{merges: conflictIn("a.go")},
			arrange: func(e *resolveEnv) {
				e.svc.Agents.Claude.TicketBudgetUSD = 1
				e.mem.AddComment(5, "ai-bot", "an earlier run\n"+usage.Format(usage.Record{Version: usage.Version, RunID: "1-c1", Agent: "implementer", Model: "m", Usage: usage.Usage{CostUSD: 2}, Outcome: usage.OK, Ticket: 5}))
			},
			want: []string{"Ticket budget reached", "/ai resolve-conflicts --budget", "was abandoned"}, notWant: []string{"/ai retry"}},
		{name: "the job's time is out", work: &fakeWork{merges: conflictIn("a.go")},
			arrange: func(e *resolveEnv) { e.svc.Deadline = time.Now().Add(-time.Minute) },
			want:    []string{"The job ran out of time", "did not start", "Post `/ai resolve-conflicts` again"}, notWant: []string{"/ai retry"}},
		{name: "the job's time runs out during the run", label: labelNeedsInput, work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}},
			arrange: func(e *resolveEnv) { // the deadline passes while the agent works: the checks are refused
				e.hooked(func() { e.svc.Deadline = time.Now().Add(-time.Minute) }, agent.Result{Text: resolution, Turns: 3, CostUSD: 0.4})
			},
			agents: 1, pushed: []string{"ai/5-x-kept-abc123"}, // #814
			want: []string{"The job ran out of time", "the `implementer` agent was stopped", "`ai/5-x` is as it was: nothing was pushed to it", "kept on the branch `ai/5-x-kept-abc123`", "**untested**", "Post `/ai resolve-conflicts` again", "outcome\":\"failed", "\"cause\":\"job_deadline\""}, notWant: []string{"/ai retry"}},
		{name: "an engine error after the agent's run", work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}, commitErr: errors.New("git commit: index.lock exists")},
			replies: []string{resolution}, agents: 1,
			want: []string{"`/ai resolve-conflicts` failed:** git commit: index.lock exists", "`ai/5-x` is as it was", "Post `/ai resolve-conflicts` again", "\"cause\":\"other\""}, notWant: []string{"/ai retry"}},
		{name: "the push of a clean merge fails for another reason", work: &fakeWork{merges: []gitops.MergeResult{{Merged: true}}, pushErr: errors.New("git push: could not resolve host")},
			want: []string{"`/ai resolve-conflicts` failed:** push ai/5-x: git push: could not resolve host", "Post `/ai resolve-conflicts` again"}, notWant: []string{"refused", "/ai retry"}},
		{name: "the branch moves during the agent's run", work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}, pushErrs: []error{errMoved, nil}},
			replies: []string{resolution}, pushed: []string{"ai/5-x"}, agents: 1, want: []string{"✅ **Merged"},
			check: func(t *testing.T, e *resolveEnv) {
				if e.work.remotes != 1 {
					t.Errorf("what the branch gained is merged once: %d", e.work.remotes)
				}
			}},
		{name: "the branch keeps moving: the commit is kept", label: labelFailed,
			work:    &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}, pushErrs: []error{errMoved, errMoved, errMoved, nil}},
			replies: []string{resolution}, pushed: []string{"ai/5-x-kept-abc123"}, agents: 1,
			want: []string{"kept on the branch `ai/5-x-kept-abc123`", "Merge `ai/5-x-kept-abc123` into `ai/5-x` by hand, or post `/ai resolve-conflicts` again", "`a.go`", "\"cause\":\"other\""}, notWant: []string{"/ai retry"}},
		{name: "the platform refuses the push of a resolution", work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}, pushErr: errRefused},
			replies: []string{resolution}, agents: 1,
			want: []string{"the platform refused the push to `ai/5-x`", "protected branch hook declined", "Merge `main` into `ai/5-x` by hand"}},
		{name: "the platform refuses a workflow file", work: &fakeWork{merges: []gitops.MergeResult{{Merged: true}}, pushErr: errNoWfPerm},
			want: []string{"**Workflows** permission", "`docs/onboarding.md`", "`main` changes a workflow file", "Nothing was pushed"}},
		{name: "the base branch is gone", work: &fakeWork{prepareErr: errors.New("git fetch: couldn't find remote ref")},
			arrange: func(e *resolveEnv) { e.mem.Pulls[0].Base = "feature/1-gone" },
			want:    []string{"The base branch `feature/1-gone` of pull request #900 no longer exists", "Restore `feature/1-gone`", "`ai/5-x` is as it was"}},
		{name: "the agent changes a CI file", work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{".github/workflows/x.yaml", "a.go"}, {"a.go"}}},
			replies: []string{resolution}, pushed: []string{"ai/5-x"}, agents: 1,
			want: []string{"The agent changed CI files (`.github/workflows/x.yaml`)", "a comment on https://git/pulls/900", "/ai apply-ci "},
			check: func(t *testing.T, e *resolveEnv) {
				if len(e.work.restored) != 1 || e.work.restored[0] != ".github/workflows/x.yaml" {
					t.Errorf("restored %v", e.work.restored)
				}
				var handoff bool
				for _, c := range e.mem.Comments[e.pr.Number] {
					handoff = handoff || strings.Contains(c, "diff --git a/.github/workflows/x.yaml")
				}
				if !handoff {
					t.Errorf("no handoff on the pull request: %q", e.mem.Comments[e.pr.Number])
				}
			}},
		{name: "a conflict in a CI file keeps the base's version", work: &fakeWork{merges: conflictIn(".gitea/workflows/ci.yaml"), changed: [][]string{{".gitea/workflows/ci.yaml"}}},
			replies: []string{".gitea/workflows/ci.yaml: kept both jobs"}, pushed: []string{"ai/5-x"}, agents: 1,
			want: []string{"- `.gitea/workflows/ci.yaml`: the base's version is kept", "handed over as a patch", "/ai apply-ci "},
			check: func(t *testing.T, e *resolveEnv) {
				if len(e.work.restored) != 1 || e.work.restored[0] != ".gitea/workflows/ci.yaml" {
					t.Errorf("the pushed file must be the base's: restored %v", e.work.restored)
				}
			}},
		{name: "model and effort apply to the run", args: "--model claude-opus-5-5 --effort high", work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}},
			replies: []string{resolution}, pushed: []string{"ai/5-x"}, agents: 1,
			want: []string{"implementer · claude-opus-5-5 · effort high"}, notWant: []string{"\"cause\""},
			check: func(t *testing.T, e *resolveEnv) {
				for _, c := range e.mem.Comments[5] {
					if strings.Contains(c, "ai-harness:override") {
						t.Errorf("the model and effort are recorded for a later run: %q", c)
					}
				}
			}},
		{name: "a budget is recorded and counts", args: "--budget 30", work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}},
			arrange: func(e *resolveEnv) {
				e.svc.Agents.Claude.TicketBudgetUSD = 1
				e.mem.AddComment(5, "ai-bot", "an earlier run\n"+usage.Format(usage.Record{Version: usage.Version, RunID: "1-c1", Agent: "implementer", Model: "m", Usage: usage.Usage{CostUSD: 2}, Outcome: usage.OK, Ticket: 5}))
			},
			replies: []string{resolution}, pushed: []string{"ai/5-x"}, agents: 1, want: []string{"✅ **Merged"},
			check: func(t *testing.T, e *resolveEnv) {
				if !someComment(e.mem, 5, "<!-- ai-harness:budget usd=30.00") {
					t.Error("the budget is not recorded")
				}
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var replies []agent.Result
			for _, r := range tt.replies {
				replies = append(replies, agent.Result{Text: r, Turns: 3, CostUSD: 0.4})
			}
			e := newResolveEnv(t, "status/in-review", tt.work, replies...)
			if tt.label != "" {
				addLabel(t, e.mem, 5, tt.label)
			}
			if tt.arrange != nil {
				tt.arrange(e)
			}
			id := e.command(t, 5, tt.args)
			report := e.report(t, id)
			for _, w := range tt.want {
				if !strings.Contains(report, w) {
					t.Errorf("report misses %q:\n%s", w, report)
				}
			}
			for _, w := range tt.notWant { // the next-actions block names every command of the state
				if strings.Contains(nextactions.Strip(report), w) {
					t.Errorf("report holds %q:\n%s", w, report)
				}
			}
			if strings.HasPrefix(strings.TrimSpace(report), claimPrefix) {
				t.Errorf("the placeholder was never replaced:\n%s", report)
			}
			if fmt.Sprint(e.work.pushed) != fmt.Sprint(tt.pushed) {
				t.Errorf("pushed %v, want %v", e.work.pushed, tt.pushed)
			}
			if len(e.runner.tasks) != tt.agents {
				t.Errorf("%d agent runs, want %d", len(e.runner.tasks), tt.agents)
			}
			e.unchangedTicket(t, "status/in-review", tt.label)
			// FR-2, TD-1 of #557: a push to the ticket's branch records its head by=resolve (the merge
			// commit of a clean merge, the branch's head after the agent's push); no push, no record.
			if fmt.Sprint(e.work.pushed) == "[ai/5-x]" {
				head := defaultHead
				if tt.agents == 0 {
					head = "abc123"
				}
				if want := headRecordLine(5, head, headByResolve); !strings.Contains(report, want) {
					t.Errorf("report misses the head record %q:\n%s", want, report)
				}
			} else if strings.Contains(report, "ai-harness:head") {
				t.Errorf("nothing was pushed, yet the report records a head:\n%s", report)
			}
			if tt.check != nil {
				tt.check(t, e)
			}
		})
	}
}

// A usage record counts the run as the implementer's, toward the ticket's spend (AC-14).
func TestResolveConflictsCountsTowardTheSpend(t *testing.T) {
	ctx := context.Background()
	e := newResolveEnv(t, "status/in-review", &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}}, agent.Result{Text: resolution, CostUSD: 0.48})
	e.command(t, 5, "")
	comments, _ := e.mem.ListComments(ctx, 5)
	spent, err := e.svc.ticketSpend(ctx, 5, comments)
	if err != nil || spent < 0.47 || spent > 0.49 {
		t.Fatalf("spend = %v, %v; want 0.48", spent, err)
	}
}

// `/ai stop` during the run: the work is discarded, nothing is pushed, the ticket stays paused (EC-14).
func TestResolveConflictsStopsWhenPaused(t *testing.T) {
	work := &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}}
	e := newResolveEnv(t, "status/in-review", work)
	e.hooked(func() { addLabel(t, e.mem, 5, labelPaused) }, agent.Result{Text: resolution})
	id := e.command(t, 5, "")
	if r := nextactions.Strip(e.report(t, id)); !strings.Contains(r, "was stopped (`ai/paused`)") || !strings.Contains(r, "nothing was pushed") || strings.Contains(r, "/ai retry") {
		t.Errorf("report:\n%s", r)
	}
	if len(work.pushed) != 0 || len(work.commits) != 0 {
		t.Errorf("pushed %v, commits %q", work.pushed, work.commits)
	}
	e.unchangedTicket(t, "status/in-review", labelPaused)
}

// On the pull request: the merge goes to its branch, the report to the ticket, and the pull request
// gets one line that links it (AC-2, AC-3).
func TestResolveConflictsOnThePullRequest(t *testing.T) {
	work := &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}}
	e := newResolveEnv(t, "status/in-review", work, agent.Result{Text: resolution})
	id := e.command(t, e.pr.Number, "")
	if len(work.pushed) != 1 || work.pushed[0] != "ai/5-x" || work.branch != "ai/5-x" {
		t.Fatalf("branch %q, pushed %v", work.branch, work.pushed)
	}
	report := e.report(t, id)
	if !strings.Contains(report, "✅ **Merged") {
		t.Errorf("report:\n%s", report)
	}
	onPull := e.replies(e.pr.Number, id)
	if len(onPull) != 1 || !strings.Contains(onPull[0], "https://git/issues/5#issuecomment-") || strings.Contains(onPull[0], claimPrefix) {
		t.Fatalf("replies on the pull request: %q", onPull)
	}
	e.unchangedTicket(t, "status/in-review", "")
}

// The base and head are the pull request's: a parent pull request and a part's (AC-4, AC-6).
func TestResolveConflictsMergesThePullRequestsBase(t *testing.T) {
	ctx := context.Background()
	t.Run("a parent pull request", func(t *testing.T) {
		work := &fakeWork{merges: []gitops.MergeResult{{Merged: true}}}
		e := newResolveEnv(t, "status/in-review", work)
		e.mem.Pulls[0].Head = "feature/5-x"
		e.command(t, 5, "")
		if work.branch != "feature/5-x" || fmt.Sprint(work.merged) != "[main]" || fmt.Sprint(work.pushed) != "[feature/5-x]" {
			t.Errorf("branch %q, merged %v, pushed %v", work.branch, work.merged, work.pushed)
		}
		e.unchangedTicket(t, "status/in-review", "")
	})
	t.Run("a part's pull request", func(t *testing.T) {
		work := &fakeWork{merges: []gitops.MergeResult{{Merged: true}}}
		e := newResolveEnv(t, "status/in-review", work)
		e.mem.AddIssue(6, true, "workflow/feature@7", "status/in-review")
		part, err := e.mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/6-part", Base: "feature/5-x", Title: "part", Body: "Closes #6"})
		if err != nil {
			t.Fatal(err)
		}
		id := e.command(t, part.Number, "")
		if work.branch != "ai/6-part" || fmt.Sprint(work.merged) != "[feature/5-x]" || fmt.Sprint(work.pushed) != "[ai/6-part]" {
			t.Errorf("branch %q, merged %v, pushed %v", work.branch, work.merged, work.pushed)
		}
		if got := e.replies(6, id); len(got) != 1 || !strings.Contains(got[0], "Merged `feature/5-x` into `ai/6-part`") {
			t.Errorf("report on the part: %q", got)
		}
	})
}

func TestResolveConflictsRefusals(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		status  string
		labels  []string
		allowed string                                  // who posts the command, from HARNESS_ALLOWED_USERS; "" for dev
		arrange func(t *testing.T, e *resolveEnv) int64 // the issue the command goes on; 0 for the ticket
		want    string
	}{
		{name: "in progress", status: "status/in-progress", want: "comment `/ai retry`"},
		{name: "in progress with a question", status: "status/in-progress", labels: []string{labelNeedsInput}, want: "reply to its question in a plain comment"},
		{name: "todo", status: "status/todo", want: "comment `/ai start`"},
		{name: "split", status: "status/split", want: "merges the trunk into its parent branch only when it opens a fix part (from `feature@8`) or starts a part whose blocker's work"},
		{name: "refinement", status: "status/refinement", want: "works on a ticket in review"},
		{name: "an agent works", status: "status/in-review", labels: []string{labelWorking}, want: "Post `/ai resolve-conflicts` again once its report is in"},
		{name: "paused", status: "status/in-review", labels: []string{labelPaused}, want: "`/ai resume` it first"},
		{name: "the pull request is closed", status: "status/in-review", want: "has no open pull request: there is nothing to bring up to date",
			arrange: func(t *testing.T, e *resolveEnv) int64 { e.mem.Pulls[0].Open = false; return 0 }},
		{name: "a person's pull request, from an allowed user without write access", status: "status/in-review", allowed: "teammate",
			want:    "Pull request #900 was opened by @alice: on a pull request the harness did not open, `/ai resolve-conflicts` takes the command from its author or from a user with write access",
			arrange: func(t *testing.T, e *resolveEnv) int64 { e.mem.Pulls[0].Author = "alice"; return e.pr.Number }},
		{name: "a person's pull request linked to a closed ticket", status: "status/in-review", want: "Ticket #5 is closed",
			arrange: func(t *testing.T, e *resolveEnv) int64 {
				e.mem.Pulls[0].Author = "alice"
				if err := e.mem.CloseIssue(ctx, 5); err != nil {
					t.Fatal(err)
				}
				return e.pr.Number
			}},
		{name: "a fork's pull request", status: "status/in-review", want: "is in the fork `someone/r`, and the harness pushes only to branches of this repository. Merge `main` into `ai/5-x` by hand",
			arrange: func(t *testing.T, e *resolveEnv) int64 {
				return e.mem.AddForkPullRequest(forge.PullRequest{Head: "ai/5-x", Base: "main", Title: "x", Author: "someone"}, "someone/r").Number
			}},
		{name: "a deleted fork's pull request", status: "status/in-review", want: "is in a fork that no longer exists",
			arrange: func(t *testing.T, e *resolveEnv) int64 {
				return e.mem.AddForkPullRequest(forge.PullRequest{Head: "docs/x", Base: "main", Title: "x", Author: "someone"}, "").Number
			}},
		{name: "a pull request from the default branch", status: "status/in-review", want: "is `main`, the repository's default branch",
			arrange: func(t *testing.T, e *resolveEnv) int64 {
				pr, err := e.mem.CreatePullRequest(ctx, forge.PullRequest{Head: "main", Base: "release", Title: "x", Author: "dev"})
				if err != nil {
					t.Fatal(err)
				}
				return pr.Number
			}},
		{name: "a ticket with two people's pull requests", status: "status/in-review", want: "Ticket #5 has 2 open pull requests (#900, #901) and none is the harness's `ai/5-…` one. Post `/ai resolve-conflicts` on the pull request",
			arrange: func(t *testing.T, e *resolveEnv) int64 {
				e.mem.Pulls[0].Author, e.mem.Pulls[0].Head = "alice", "docs/x"
				if _, err := e.mem.CreatePullRequest(ctx, forge.PullRequest{Head: "docs/y", Base: "main", Title: "y", Body: "Closes #5", Author: "bob"}); err != nil {
					t.Fatal(err)
				}
				return 0
			}},
		{name: "a fork's pull request found for the ticket", status: "status/in-review", want: "is in the fork `someone/r`",
			arrange: func(t *testing.T, e *resolveEnv) int64 {
				e.mem.Pulls[0].Open = false
				e.mem.AddForkPullRequest(forge.PullRequest{Head: "docs/x", Base: "main", Title: "x", Body: "Closes #5", Author: "someone"}, "someone/r")
				return 0
			}},
		{name: "a closed ticket", status: "status/in-review", want: "is closed",
			arrange: func(t *testing.T, e *resolveEnv) int64 {
				if err := e.mem.CloseIssue(ctx, 5); err != nil {
					t.Fatal(err)
				}
				return e.pr.Number
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			work := &fakeWork{merges: []gitops.MergeResult{{Merged: true}}}
			e := newResolveEnv(t, tt.status, work)
			for _, l := range tt.labels {
				addLabel(t, e.mem, 5, l)
			}
			on := int64(5)
			if tt.arrange != nil {
				if n := tt.arrange(t, e); n != 0 {
					on = n
				}
			}
			before := e.labels(t).Labels
			var id int64
			if tt.allowed != "" {
				e.svc.AllowedUsers = []string{tt.allowed}
				id = e.commandAs(t, tt.allowed, on, "")
			} else {
				id = e.command(t, on, "")
			}
			got := e.replies(on, id)
			if len(got) != 1 || !strings.Contains(got[0], tt.want) {
				t.Fatalf("replies %q, want one with %q", got, tt.want)
			}
			if len(work.merged) != 0 || len(work.pushed) != 0 || len(e.runner.tasks) != 0 {
				t.Errorf("merged %v, pushed %v, %d agent runs", work.merged, work.pushed, len(e.runner.tasks))
			}
			if after := e.labels(t).Labels; fmt.Sprint(after) != fmt.Sprint(before) {
				t.Errorf("labels %v, were %v", after, before)
			}
		})
	}
}

func TestResolveConflictsIgnoresWhoMayNotCommand(t *testing.T) {
	work := &fakeWork{merges: []gitops.MergeResult{{Merged: true}}}
	e := newResolveEnv(t, "status/in-review", work)
	e.mem.AddComment(5, "stranger", "/ai resolve-conflicts")
	if _, err := e.svc.HandleIssue(context.Background(), 5); err != nil {
		t.Fatal(err)
	}
	if len(e.mem.Comments[5]) != 1 || len(work.merged) != 0 {
		t.Errorf("comments %q, merged %v", e.mem.Comments[5], work.merged)
	}
}

func TestResolveConflictsInALineCommentSaysOnlyAskWorks(t *testing.T) {
	work := &fakeWork{merges: []gitops.MergeResult{{Merged: true}}}
	e := newResolveEnv(t, "status/in-review", work)
	e.mem.AddLineComment(e.pr.Number, forge.LineComment{Author: "dev", Body: "/ai resolve-conflicts", Path: "main.go", Line: 1})
	if _, err := e.svc.HandleIssue(context.Background(), e.pr.Number); err != nil {
		t.Fatal(err)
	}
	var said bool
	for _, l := range e.mem.Lines[e.pr.Number] {
		said = said || strings.Contains(l.Body, "Only `/ai ask <question>` works in a line comment")
	}
	for _, c := range e.mem.Comments[e.pr.Number] {
		said = said || strings.Contains(c, "Only `/ai ask <question>` works in a line comment")
	}
	if !said || len(work.merged) != 0 {
		t.Errorf("said %t, merged %v", said, work.merged)
	}
}

// A second job that handles the same command deletes its claim and does nothing (FR-26, AC-55).
func TestResolveConflictsRunsOnceForTwoJobs(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{merges: []gitops.MergeResult{{Merged: true}}}
	e := newResolveEnv(t, "status/in-review", work)
	e.mem.AddComment(e.pr.Number, "dev", "/ai resolve-conflicts")
	comments, _ := e.mem.ListComments(ctx, e.pr.Number)
	cmd := Command{CommentID: comments[0].ID, Author: "dev", Verb: resolveVerb, Number: e.pr.Number}
	if _, err := e.mem.Comment(ctx, e.pr.Number, "⏳ the first job's claim\n\n"+Marker(cmd.CommentID)); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.resolveConflicts(ctx, e.pr.Number, cmd); err != nil {
		t.Fatal(err)
	}
	if got := e.replies(e.pr.Number, cmd.CommentID); len(got) != 1 || !strings.Contains(got[0], "the first job's claim") {
		t.Errorf("replies %q", got)
	}
	if len(work.merged) != 0 || len(e.mem.Comments[5]) != 0 || e.labels(t).HasLabel(labelWorking) {
		t.Errorf("the second job worked: merged %v, ticket comments %q", work.merged, e.mem.Comments[5])
	}
}

// Two commands on one ticket each get one reply (AC-51).
func TestTwoResolveConflictsCommandsGetOneReplyEach(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{merges: []gitops.MergeResult{{Merged: true}, {}}}
	e := newResolveEnv(t, "status/in-review", work)
	e.mem.AddComment(5, "dev", "/ai resolve-conflicts")
	e.mem.AddComment(5, "owner", "/ai resolve-conflicts")
	comments, _ := e.mem.ListComments(ctx, 5)
	if _, err := e.svc.HandleIssue(ctx, 5); err != nil {
		t.Fatal(err)
	}
	for _, c := range comments {
		if got := e.replies(5, c.ID); len(got) != 1 {
			t.Errorf("command %d has %d replies: %q", c.ID, len(got), got)
		}
	}
	e.unchangedTicket(t, "status/in-review", "")
}

// The outcome is logged with the ticket, the branches and the conflicts (NFR-7, AC-54).
func TestResolveConflictsLogsItsOutcome(t *testing.T) {
	var buf bytes.Buffer
	e := newResolveEnv(t, "status/in-review", &fakeWork{merges: []gitops.MergeResult{{}}})
	e.svc.Log = slog.New(slog.NewTextHandler(&buf, nil))
	e.command(t, 5, "")
	if !strings.Contains(buf.String(), `msg=resolve-conflicts issue=5 branch=ai/5-x base=main conflicts=[] outcome="up to date"`) {
		t.Errorf("log:\n%s", buf.String())
	}
}

// A lost job is swept like any run: its placeholder on the ticket says to post the command again, not
// `/ai retry` (NFR-4, AC-53).
func TestASweptResolveConflictsSaysToPostItAgain(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}}
	e := newResolveEnv(t, "status/in-review", work)
	var swept string
	e.hooked(func() {
		if n, err := sweepStale(ctx, e.mem, "ai-bot", time.Now().Add(1000*time.Hour), 70*time.Minute, nil); err != nil || n != 1 {
			t.Fatalf("SweepStale = %d, %v", n, err)
		}
		for _, c := range e.mem.Comments[5] {
			if strings.Contains(c, "never reported") {
				swept = c
			}
		}
	}, agent.Result{Text: resolution})
	e.command(t, e.pr.Number, "")
	if !strings.Contains(swept, "Post the command again to retry.") || strings.Contains(swept, "/ai retry") {
		t.Errorf("swept placeholder:\n%s", swept)
	}
}

func TestUnknownCommandHelpListsResolveConflicts(t *testing.T) {
	mem, svc := setup(t, &fakeRunner{})
	svc.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	mem.AddComment(7, "dev", "/ai nonsense")
	if _, err := svc.HandleIssue(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	if c := lastComment(mem, 7); !strings.Contains(c, "`/ai resolve-conflicts [guidance]`") {
		t.Errorf("help = %q", c)
	}
}

func TestResolutionsReadsOneLinePerFile(t *testing.T) {
	how, rest := resolutions("```\n- `a.go`: kept both\n* **b.go**: took main's\nc.go is fine\nOther: none\n```", []string{"a.go", "b.go"})
	if how["a.go"] != "kept both" || how["b.go"] != "took main's" || rest != "c.go is fine\nOther: none" {
		t.Errorf("how %q, rest %q", how, rest)
	}
}
