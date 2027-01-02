package dispatch

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// timedOut is a call of the implementer that its own 40-minute timeout ends, after do.
func timedOut(do func()) runStep {
	return runStep{err: &agent.TimeoutError{Agent: "implementer", Timeout: 40 * time.Minute}, do: do}
}

// keptRecord is the record of unfinished work of ticket n, which must have one.
func keptRecord(t *testing.T, svc *Service, mem *forge.Memory, n int64) unfinishedRecord {
	t.Helper()
	u, ok := svc.latestUnfinished(mustComments(t, mem, n), n)
	if !ok {
		t.Fatalf("#%d has no record of unfinished work:\n%s", n, lastComment(mem, n))
	}
	return u
}

// noRecord fails when ticket n has a record of unfinished work.
func noRecord(t *testing.T, svc *Service, mem *forge.Memory, n int64) {
	t.Helper()
	if u, ok := svc.latestUnfinished(mustComments(t, mem, n), n); ok {
		t.Errorf("#%d has the record %+v, want none", n, u)
	}
}

// failedInProgress holds that ticket 4 has ai/failed and kept its state (FR-5).
func failedInProgress(t *testing.T, mem *forge.Memory) {
	t.Helper()
	if is, _ := mem.GetIssue(context.Background(), 4); !is.HasLabel("ai/failed") || is.HasLabel("ai/working") || status(mem, 4) != "status/in-progress" {
		t.Errorf("labels = %v", is.Labels)
	}
}

// #724 AC-1, AC-2: the job deadline cuts a check of a first run.
func TestACheckCutByTheDeadlineLeavesADraftWithTheWork(t *testing.T) {
	e := newReserveEnv(t, []string{"a", "b", "c"}, checkRun{time.Minute, nil}, checkRun{10 * time.Minute, errors.New("signal: killed")}, checkRun{0, errors.New("a check ran after the deadline")})
	report := e.run(t, ending(finished(implementerReport, sess1, 3, 1), e.left(5*time.Minute)))

	if !slices.Equal(e.work.pushed, []string{implementerBranch}) || len(e.mem.Pulls) != 1 {
		t.Fatalf("pushed %v, %d pull requests:\n%s", e.work.pushed, len(e.mem.Pulls), report)
	}
	pr := e.mem.Pulls[0]
	if !pr.Draft || pr.Head != implementerBranch || !strings.HasPrefix(pr.Body, nextactions.UnfinishedBegin) || !strings.HasPrefix(nextactions.Strip(pr.Body), "Closes #4") {
		t.Errorf("draft %t from %s:\n%s", pr.Draft, pr.Head, pr.Body)
	}
	mustContain(t, "description", pr.Body, "Unfinished work", "The job's time ran out", "✅ `a`: passed", "⏳ `b`: not completed", "⏳ `c`: not completed", "/ai retry")
	failedInProgress(t, e.mem)
	mustContain(t, "report", report, "agent was stopped: the job's time ran out", "in the draft pull request "+pr.URL, "`"+implementerBranch+"`", "/ai retry")
	if strings.Contains(report, "discarded") {
		t.Errorf("the report says the work was discarded:\n%s", report)
	}
	want := unfinishedRecord{V: 1, State: "kept", Ticket: 4, Agent: "implementer", Branch: implementerBranch, Pull: pr.Number, Opened: true, SHA: defaultHead,
		Cause: "job_deadline", Stop: "The job's time ran out (job timeout 55m0s).",
		Checks: []nextactions.CheckResult{{Command: "a", Result: "passed"}, {Command: "b", Result: "not_completed"}, {Command: "c", Result: "not_completed"}}}
	if got := keptRecord(t, e.svc, e.mem, 4); !reflect.DeepEqual(got, want) {
		t.Errorf("record = %+v\nwant     %+v", got, want)
	}
	if strings.Contains(report, "ai-harness:head") {
		t.Error("the unfinished commit has a head record (TD-7)")
	}
	mustContain(t, "log", e.logs.String(), `msg="unfinished work kept" issue=4 agent=implementer branch=`+implementerBranch+" cause=job_deadline pull=900")
}

// #724 AC-3, FR-4, TD-6: an implementer stopped by its own timeout has every check run, past the one that
// fails, then the failed one again (#845 FR-16), and its work is pushed.
func TestATimedOutImplementersWorkIsCheckedOnceAndPushed(t *testing.T) {
	e := newReserveEnv(t, []string{"a", "b"}, checkRun{time.Minute, errCheck}, checkRun{time.Minute, nil}, checkRun{time.Minute, errCheck})
	report := e.run(t, timedOut(e.left(9*time.Minute)))
	if len(e.work.pushed) != 1 || len(e.mem.Pulls) != 1 || len(e.runner.reqs) != 1 {
		t.Fatalf("pushed %v, %d pull requests, %d calls:\n%s", e.work.pushed, len(e.mem.Pulls), len(e.runner.reqs), report)
	}
	pr := e.mem.Pulls[0]
	mustContain(t, "description", pr.Body, "❌ `a`: failed", "✅ `b`: passed", "its own timeout of 40m0s")
	// A-9: with no report, the ticket gives the subject.
	if pr.Title != "issue 4 (#4)" || !strings.HasPrefix(e.work.commits[0], "issue 4 (#4)\n\nUnfinished work") {
		t.Errorf("title %q, commit %q", pr.Title, e.work.commits[0])
	}
	if rec := recordOf(t, report); rec.Cause != usage.CauseTimeout {
		t.Errorf("cause = %q", rec.Cause)
	}
}

// #724 FR-4, TD-6: a call stopped after a failed check step has the checks run again, so the results are
// those of the tree that is pushed.
func TestACallStoppedAfterACheckStepHasItsWorkCheckedAgain(t *testing.T) {
	e := newReserveEnv(t, []string{"a"}, append(twice(time.Minute, errCheck), checkRun{time.Minute, nil})...)
	report := e.run(t, ending(finished(implementerReport, sess1, 3, 1), e.left(48*time.Minute)), timedOut(e.left(7*time.Minute)))
	if len(e.runner.reqs) != 2 || len(e.work.pushed) != 1 || len(e.mem.Pulls) != 1 {
		t.Fatalf("%d calls, pushed %v, %d pull requests:\n%s", len(e.runner.reqs), e.work.pushed, len(e.mem.Pulls), report)
	}
	mustContain(t, "description", e.mem.Pulls[0].Body, "✅ `a`: passed")
	if got, want := keptRecord(t, e.svc, e.mem, 4).Checks, []nextactions.CheckResult{{Command: "a", Result: "passed"}}; !slices.Equal(got, want) {
		t.Errorf("checks of the record = %+v, want %+v", got, want)
	}
}

// #724 TD-4: a pause or a loss that comes while the final checks run is read right before the push.
func TestAStopDuringTheFinalChecksKeepsNothing(t *testing.T) {
	for name, tt := range map[string]struct {
		stop func(t *testing.T, mem *forge.Memory)
		want []string
	}{
		"paused": {func(t *testing.T, mem *forge.Memory) { addLabel(t, mem, 4, labelPaused) }, []string{"was stopped (`ai/paused`)", "nothing was pushed"}},
		"marked lost": {func(t *testing.T, mem *forge.Memory) {
			cs := mustComments(t, mem, 4)
			if err := mem.EditComment(context.Background(), cs[len(cs)-1].ID, "Lost.\n\n<!-- ai-harness:lost run=1 -->"); err != nil {
				t.Fatal(err)
			}
		}, []string{"Lost."}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newReserveEnv(t, []string{"a"})
			checks := 0
			e.svc.States.Checks = func(context.Context, string, string) (string, error) {
				checks++
				tt.stop(t, e.mem)
				return "ok", nil
			}
			report := e.run(t, timedOut(e.left(9*time.Minute)))
			if checks != 1 || len(e.work.pushed) != 0 || len(e.mem.Pulls) != 0 {
				t.Errorf("%d checks, pushed %v, %d pull requests; want 1 check and no push", checks, e.work.pushed, len(e.mem.Pulls))
			}
			mustContain(t, "report", report, tt.want...)
			noRecord(t, e.svc, e.mem, 4)
		})
	}
}

// #724 A-9: the agent's report gives the commit message, without its PR_DESCRIPTION: block, whose closing
// keyword would stay in the branch's history.
func TestTheUnfinishedCommitLeavesOutTheNewDescription(t *testing.T) {
	e := newReserveEnv(t, []string{"a"}, twice(3*time.Minute, errCheck)...)
	e.work.resumed = true
	if _, err := e.mem.CreatePullRequest(context.Background(), forge.PullRequest{Head: implementerBranch, Base: "main", Title: "feat: x", Body: "Closes #4"}); err != nil {
		t.Fatal(err)
	}
	report := e.run(t, ending(finished(implementerReport+"\n\nPR_DESCRIPTION:\nCloses #4\n\nThe whole new description.", sess1, 3, 1), e.left(10*time.Minute)))
	if len(e.work.pushed) != 1 || len(e.work.commits) != 1 {
		t.Fatalf("pushed %v, commits %q:\n%s", e.work.pushed, e.work.commits, report)
	}
	message := e.work.commits[0]
	mustContain(t, "commit message", message, "fix: close the gaps (#6)", "Fixed the findings.")
	for _, not := range []string{"PR_DESCRIPTION:", "Closes #4", "The whole new description."} {
		if strings.Contains(message, not) {
			t.Errorf("the commit message holds %q:\n%s", not, message)
		}
	}
}

// #724 AC-4, EC-11: the fix round of a ready pull request is stopped.
func TestAStoppedLaterRoundMakesItsPullRequestADraft(t *testing.T) {
	const before = "Closes #4\n\nWhat the first round did."
	e := newReserveEnv(t, []string{"a"})
	e.work.resumed = true
	pr, err := e.mem.CreatePullRequest(context.Background(), forge.PullRequest{Head: implementerBranch, Base: "main", Title: "feat: x", Body: before})
	if err != nil {
		t.Fatal(err)
	}
	report := e.run(t, timedOut(nil))
	got := pull(t, e.mem, pr.Number)
	if len(e.mem.Pulls) != 1 || !got.Draft || !strings.HasPrefix(got.Body, nextactions.UnfinishedBegin) || !strings.HasPrefix(nextactions.Strip(got.Body), before) {
		t.Errorf("%d pull requests, draft %t:\n%s", len(e.mem.Pulls), got.Draft, got.Body)
	}
	mustContain(t, "report", report, "in the draft pull request "+pr.URL)
	if u := keptRecord(t, e.svc, e.mem, 4); u.Opened || u.Pull != pr.Number {
		t.Errorf("record = %+v, want one of a pull request that was open before", u)
	}
}

// #724 AC-13, AC-15, FR-18, NFR-5: a further call that does not fit ends the run with its work kept.
func TestARefusedCallKeepsTheWork(t *testing.T) {
	for name, tt := range map[string]struct {
		runs  []checkRun
		steps func(e *reserveEnv) []runStep
		calls int
		cause usage.Cause
		want  string
	}{
		"AC-13: the check retry": {twice(3*time.Minute, errCheck), func(e *reserveEnv) []runStep {
			return []runStep{ending(finished(implementerReport, sess1, 3, 1), e.left(13*time.Minute))}
		}, 1, usage.CauseJobDeadline, "the check retry needs 11m0s before the job deadline, and 7m0s is left"},
		"AC-15: the turn-limit resume": {twice(3*time.Minute, errCheck), func(e *reserveEnv) []runStep {
			return []runStep{ending(finished(implementerReport, sess1, 3, 1), e.left(20*time.Minute)), ending(atTurnLimit("implementer", sess1, 80, 1), e.left(7*time.Minute))}
		}, 2, usage.CauseTurnLimit, "the turn-limit resume needs 11m0s before the job deadline, and 7m0s is left"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newReserveEnv(t, []string{"a"}, tt.runs...)
			report := e.run(t, tt.steps(e)...)
			if len(e.runner.reqs) != tt.calls || len(e.work.pushed) != 1 || len(e.mem.Pulls) != 1 {
				t.Fatalf("%d calls, pushed %v:\n%s", len(e.runner.reqs), e.work.pushed, report)
			}
			mustContain(t, "report", report, tt.want, "draft pull request")
			mustContain(t, "description", e.mem.Pulls[0].Body, tt.want)
			mustContain(t, "usage record", report, `<!-- ai-harness:usage {"v":1`, `"outcome":"failed"`, `"cause":"`+string(tt.cause)+`"`)
			failedInProgress(t, e.mem)
		})
	}
}

// #724 AC-31: the time kept for the checks ended the call, not the agent's 40 minutes.
func TestACallCutForTheChecksIsNoTimeout(t *testing.T) {
	e := newReserveEnv(t, []string{"a"})
	e.left(30 * time.Minute)()
	report := e.run(t, timedOut(e.left(5*time.Minute)))
	body := e.mem.Pulls[0].Body
	if rec := recordOf(t, report); rec.Cause != usage.CauseJobDeadline || strings.Contains(report+body, "40m") {
		t.Errorf("cause %q, report:\n%s\ndescription:\n%s", rec.Cause, report, body)
	}
	mustContain(t, "report", report, "had 25m0s")
	mustContain(t, "description", body, "had 25m0s")
}

// saveRefusedForge refuses the calls whose error is set.
type saveRefusedForge struct {
	*forge.Memory
	create, draft, edit, comments, find error
}

func (f *saveRefusedForge) FindPullRequest(ctx context.Context, head string) (forge.PullRequest, error) {
	if f.find != nil {
		return forge.PullRequest{}, f.find
	}
	return f.Memory.FindPullRequest(ctx, head)
}

func (f *saveRefusedForge) EditPullRequestBody(ctx context.Context, n int64, body string) error {
	if f.edit != nil {
		return f.edit
	}
	return f.Memory.EditPullRequestBody(ctx, n, body)
}

func (f *saveRefusedForge) CreatePullRequest(ctx context.Context, pr forge.PullRequest) (forge.PullRequest, error) {
	if f.create != nil {
		return forge.PullRequest{}, f.create
	}
	return f.Memory.CreatePullRequest(ctx, pr)
}

func (f *saveRefusedForge) MarkPullRequestDraft(ctx context.Context, n int64) error {
	if f.draft != nil {
		return f.draft
	}
	return f.Memory.MarkPullRequestDraft(ctx, n)
}

func (f *saveRefusedForge) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	if f.comments != nil {
		return nil, f.comments
	}
	return f.Memory.ListComments(ctx, n)
}

// #724 AC-19, EC-7, EC-8, NFR-4: the platform refuses the push, the pull request or its draft status.
func TestARefusedSaveIsReported(t *testing.T) {
	refused := errors.New("the platform said no")
	for name, tt := range map[string]struct {
		arrange func(e *reserveEnv, f *saveRefusedForge)
		pushed  bool
		want    []string
		log     string
	}{
		"the push":   {func(e *reserveEnv, _ *saveRefusedForge) { e.work.pushErr = errDenied }, false, []string{"was not kept", "denied to ai-bot"}, "unfinished work could not be kept"},
		"the commit": {func(e *reserveEnv, _ *saveRefusedForge) { e.work.commitErr = refused }, false, []string{"was not kept", "said no"}, "unfinished work could not be kept"},
		"the pull request": {func(_ *reserveEnv, f *saveRefusedForge) { f.create = refused }, true,
			[]string{"is on the branch `" + implementerBranch + "`", "could not be opened: the platform said no"}, "cannot open the pull request of the unfinished work"},
		"the read of the pull request": {func(_ *reserveEnv, f *saveRefusedForge) { f.find = refused }, true,
			[]string{"is on the branch `" + implementerBranch + "`.", "could not be read", "the platform said no"}, "cannot read the pull request of the unfinished work"},
		"the draft status": {func(e *reserveEnv, f *saveRefusedForge) {
			f.draft = refused
			_, _ = e.mem.CreatePullRequest(context.Background(), forge.PullRequest{Head: implementerBranch, Base: "main", Body: "Closes #4"})
		}, true, []string{"is on the branch `" + implementerBranch + "`", "could not be made a draft (the platform said no)", "do not merge it"}, "cannot make the pull request a draft"},
		"the statement": {func(e *reserveEnv, f *saveRefusedForge) {
			f.edit = refused
			_, _ = e.mem.CreatePullRequest(context.Background(), forge.PullRequest{Head: implementerBranch, Base: "main", Body: "Closes #4"})
		}, true, []string{"is on the branch `" + implementerBranch + "`", "could not be changed to say that its work is unfinished", "the platform said no"}, "cannot write the statement of the unfinished work"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newReserveEnv(t, []string{"a"})
			f := &saveRefusedForge{Memory: e.mem}
			e.svc.T = f
			tt.arrange(e, f)
			report := e.run(t, timedOut(nil))
			mustContain(t, "report", report, tt.want...)
			mustContain(t, "log", e.logs.String(), tt.log, "error=")
			failedInProgress(t, e.mem)
			if (len(e.work.pushed) == 1) != tt.pushed {
				t.Errorf("pushed %v", e.work.pushed)
			}
			if !tt.pushed {
				noRecord(t, e.svc, e.mem, 4)
			} else if u := keptRecord(t, e.svc, e.mem, 4); u.Branch != implementerBranch {
				t.Errorf("record = %+v", u)
			}
		})
	}
}

// #724 TD-4: when the pause cannot be read, nothing is pushed.
func TestAnUnreadablePauseKeepsNothing(t *testing.T) {
	e := newReserveEnv(t, []string{"a"})
	f := &saveRefusedForge{Memory: e.mem}
	e.svc.T = f
	e.runner.steps = []runStep{timedOut(func() { f.comments = errors.New("the platform is away") })}
	if _, err := e.svc.RunState(context.Background(), 4); err != nil {
		t.Fatal(err)
	}
	if len(e.work.pushed) != 0 {
		t.Errorf("pushed %v", e.work.pushed)
	}
	mustContain(t, "report", lastComment(e.mem, 4), "was not kept", "the platform is away")
}

// #724 AC-20, EC-9: a platform without drafts, for a new and for an open pull request.
func TestUnfinishedWorkOnAPlatformWithoutDrafts(t *testing.T) {
	for name, open := range map[string]bool{"a new pull request": false, "an open one": true} {
		t.Run(name, func(t *testing.T) {
			e := newReserveEnv(t, []string{"a"})
			e.mem.NoDrafts = true
			if open {
				if _, err := e.mem.CreatePullRequest(context.Background(), forge.PullRequest{Head: implementerBranch, Base: "main", Body: "Closes #4"}); err != nil {
					t.Fatal(err)
				}
			}
			report := e.run(t, timedOut(nil))
			if len(e.mem.Pulls) != 1 || e.mem.Pulls[0].Draft || !strings.HasPrefix(e.mem.Pulls[0].Body, nextactions.UnfinishedBegin) {
				t.Fatalf("pulls = %+v", e.mem.Pulls)
			}
			mustContain(t, "report", report, "could not be made a draft", "it holds unfinished work, so do not merge it")
			if strings.Contains(report, "the draft pull request") {
				t.Errorf("the report calls it a draft:\n%s", report)
			}
		})
	}
}

// #724 AC-21, EC-10: two stopped runs in a row.
func TestASecondStopReplacesTheStatement(t *testing.T) {
	ctx := context.Background()
	e := newReserveEnv(t, []string{"a"})
	e.run(t, timedOut(nil))
	first := e.mem.Pulls[0].Body
	mustContain(t, "first description", first, "its own timeout of 40m0s")

	e.mem.AddComment(4, "dev", "/ai retry")
	if _, err := e.svc.HandleIssue(ctx, 4); err != nil {
		t.Fatal(err)
	}
	e.work.resumed = true
	e.left(30 * time.Minute)()
	e.runner.steps = append(e.runner.steps, timedOut(e.left(5*time.Minute)))
	if ran, err := e.svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if len(e.mem.Pulls) != 1 {
		t.Fatalf("%d pull requests", len(e.mem.Pulls))
	}
	body := e.mem.Pulls[0].Body
	if strings.Count(body, nextactions.UnfinishedBegin) != 1 || strings.Contains(body, "40m0s") || nextactions.Strip(body) != nextactions.Strip(first) {
		t.Errorf("description:\n%s", body)
	}
	mustContain(t, "description", body, "The job's time ran out")
	if u := keptRecord(t, e.svc, e.mem, 4); u.Cause != "job_deadline" || !u.Opened || u.Pull != e.mem.Pulls[0].Number {
		t.Errorf("record = %+v, want the second stop's, with opened carried over", u)
	}
}

// #724 AC-7, FR-8: a stopped reproducer's test is pushed, with no check and no pull request.
func TestAStoppedReproducersTestIsOnTheBranch(t *testing.T) {
	runner := &endRunner{}
	work := &fakeWork{changed: [][]string{{"a_test.go"}}}
	mem, svc, ran := bugSetup(t, runner, work)
	runner.steps = []runStep{{err: &agent.TimeoutError{Agent: "reproducer", Timeout: 30 * time.Minute}}}
	if _, err := svc.RunState(context.Background(), 9); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(work.pushed, []string{"ai/9-issue-9"}) || len(mem.Pulls) != 0 || len(*ran) != 0 || status(mem, 9) != "status/reproduce" {
		t.Errorf("pushed %v, %d pull requests, checks %v, %s", work.pushed, len(mem.Pulls), *ran, status(mem, 9))
	}
	report := lastComment(mem, 9)
	mustContain(t, "report", report, "unfinished work is on the branch `ai/9-issue-9`", "No pull request was opened", "/ai retry")
	if u := keptRecord(t, svc, mem, 9); u.Agent != "reproducer" || u.Pull != 0 || len(u.Checks) != 0 {
		t.Errorf("record = %+v", u)
	}
}

// #724 AC-10, FR-13, TD-10: settling the last CI handoff of a draft with unfinished work.
func TestSettlingAHandoffLeavesUnfinishedWorkADraft(t *testing.T) {
	settle := map[string]func(t *testing.T, e *dismissEnv, n int64){
		"apply-ci":   func(t *testing.T, e *dismissEnv, n int64) { e.command(t, n, e.digest) },
		"dismiss-ci": func(t *testing.T, e *dismissEnv, n int64) { e.dismiss(t, n, "dev", e.digest) },
	}
	for command, run := range settle {
		for _, tt := range []struct {
			name, author, state, branch string
			draft                       bool
		}{
			{"unfinished", "ai-bot", unfinishedKept, ciHead, true},
			{"delivered since", "ai-bot", unfinishedSettled, ciHead, false},
			{"another branch", "ai-bot", unfinishedKept, "ai/4-other", false},
			{"a person's copy of the record", "dev", unfinishedKept, ciHead, false},
		} {
			t.Run(command+", "+tt.name, func(t *testing.T) {
				e := newDismissEnv(t)
				pr := e.heldPull(t)
				line, err := unfinishedRecord{V: 1, State: tt.state, Ticket: 4, Agent: "implementer", Branch: tt.branch, Pull: pr.Number}.line()
				if err != nil {
					t.Fatal(err)
				}
				e.mem.AddComment(4, tt.author, "Stopped.\n\n"+runTag("implementer", 1, 1)+"\n"+line)
				run(t, e, pr.Number)
				got := pull(t, e.mem, pr.Number)
				if got.Draft != tt.draft || gateOf(got.Body) != "" {
					t.Errorf("draft = %t, want %t, without the block:\n%s", got.Draft, tt.draft, got.Body)
				}
				if reply := lastComment(e.mem, pr.Number); strings.Contains(reply, "it holds unfinished work") != tt.draft {
					t.Errorf("reply:\n%s", reply)
				}
			})
		}
	}
}

// #724 TD-10: a record that cannot be read leaves the pull request a draft.
func TestAnUnreadableRecordLeavesTheDraft(t *testing.T) {
	e := newDismissEnv(t)
	pr := e.botPull(t, "Closes #4")
	if err := e.mem.MarkPullRequestDraft(context.Background(), pr.Number); err != nil {
		t.Fatal(err)
	}
	f := &commentsFailAfter{Memory: e.mem, ticket: 4, ok: 1} // gated reads the ticket's comments first
	e.svc.T = f
	note := e.svc.releasePull(context.Background(), 4, pull(t, e.mem, pr.Number)).note
	mustContain(t, "note", note, "stays a draft", "could not tell")
	if !pull(t, e.mem, pr.Number).Draft {
		t.Error("the pull request was marked ready")
	}
}

// commentsFailAfter fails the reads of the ticket's comments after the first ok ones.
type commentsFailAfter struct {
	*forge.Memory
	ticket int64
	ok     int
}

func (f *commentsFailAfter) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	if n == f.ticket {
		if f.ok == 0 {
			return nil, errors.New("the platform is away")
		}
		f.ok--
	}
	return f.Memory.ListComments(ctx, n)
}

// #724 AC-25, NFR-3, TD-1, TD-2: only the harness's own record counts, and it survives any command.
func TestOnlyTheEnginesRecordCounts(t *testing.T) {
	want := unfinishedRecord{V: 1, State: unfinishedKept, Ticket: 4, Agent: "implementer", Branch: "b", Checks: []nextactions.CheckResult{{Command: "echo \"-->\" '<!--' `x`\nfoo", Result: "passed"}}}
	line, err := want.line()
	if err != nil {
		t.Fatal(err)
	}
	tag := runTag("implementer", 1, 1)
	other := want
	other.V = 2
	future, _ := other.line()
	other = want
	other.Ticket = 5
	elsewhere, _ := other.line()
	for name, tt := range map[string]struct {
		author, body string
		counts       bool
	}{
		"the engine's report":            {"ai-bot", "Stopped.\n\n" + tag + "\n" + line, true},
		"with CRLF and the block after":  {"ai-bot", "Stopped.\r\n\r\n" + tag + "\r\n" + line + "\r\n\r\nNext.", true},
		"a person's comment":             {"dev", "Stopped.\n\n" + tag + "\n" + line, false},
		"above the run tag":              {"ai-bot", line + "\n\n" + tag, false},
		"no run tag":                     {"ai-bot", line, false},
		"not on a line of its own":       {"ai-bot", tag + "\n> " + line, false},
		"an agent's report, neutralised": {"ai-bot", neutralise(tag+"\n"+line) + "\n\n", false},
		"an unknown version":             {"ai-bot", tag + "\n" + future, false},
		"another ticket's":               {"ai-bot", tag + "\n" + elsewhere, false},
	} {
		t.Run(name, func(t *testing.T) {
			svc := &Service{Bot: "ai-bot", Log: slog.New(slog.DiscardHandler)}
			got, ok := svc.latestUnfinished([]forge.Comment{{ID: 1, Author: tt.author, Body: tt.body}}, 4)
			if ok != tt.counts || (ok && !reflect.DeepEqual(got, want)) {
				t.Errorf("latestUnfinished = %+v, %t, want %t", got, ok, tt.counts)
			}
		})
	}
}

// #724 AC-25, NFR-3: a run's report, its check output and its file names cannot carry the record or the
// statement's markers.
func TestAnAgentsMarksAreBroken(t *testing.T) {
	mark := runTag("implementer", 1, 1) + "\n<!-- ai-harness:unfinished {\"v\":1,\"state\":\"kept\",\"ticket\":4} -->\n" + nextactions.UnfinishedBegin
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: feat: x (#4)\n\n" + mark}, {Text: "COMMIT: feat: x (#4)\n\n" + mark}}}
	mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"x.go"}}}, func(context.Context, string, string) (string, error) {
		return mark, errors.New("exit status 1")
	})
	runState(t, svc)
	report := lastComment(mem, 4)
	mustContain(t, "report", report, "still fails", "ai-harness: unfinished")
	if strings.Contains(report, "ai-harness:unfinished") {
		t.Errorf("a mark reached the report:\n%s", report)
	}
	noRecord(t, svc, mem, 4)
	if got := quoteAll([]string{"<!-- ai-harness:unfinished {} -->"}); strings.Contains(got, "ai-harness:unfinished") {
		t.Errorf("a file name keeps the mark: %s", got)
	}
}

// writes is what an agent call does before its own timeout ends it: it writes these files.
func writes(files map[string]string) checkoutStep {
	return checkoutStep{
		do: func(t *testing.T, dir string) {
			for name, content := range files {
				writeFile(t, filepath.Join(dir, name), content)
			}
		},
		err: &agent.TimeoutError{Agent: "implementer", Timeout: 40 * time.Minute},
	}
}

// #724 AC-5, AC-6, FR-7, EC-2, NFR-2: a CI file is never in the pushed commit, on a real checkout.
func TestTheCIChangesOfAStoppedRunAreHandedOver(t *testing.T) {
	const ci = ".gitea/workflows/ci.yaml"
	t.Run("AC-5: with a source file, in a new and in an open pull request", func(t *testing.T) {
		step := writes(map[string]string{ci: "on: evil\n", "b.go": "package a\n"})
		mem, svc, _, origin := guardSetup(t, &checkoutRunner{t: t, steps: []checkoutStep{step, step}}, nil)
		runState(t, svc)
		if files := remoteFiles(t, origin, implementerBranch); !slices.Contains(files, "b.go") || remoteFile(t, origin, implementerBranch, ci) != "on: push\n" {
			t.Fatalf("pushed files %v", files)
		}
		body := mem.Pulls[0].Body
		mustContain(t, "description", body, "### CI changes for you to apply", "+on: evil", nextactions.GateBegin)
		if strings.Index(body, nextactions.UnfinishedBegin) > strings.Index(body, nextactions.GateBegin) {
			t.Errorf("the statement is not first:\n%s", body)
		}
		mustContain(t, "report", lastComment(mem, 4), "/ai apply-ci", "the description of "+mem.Pulls[0].URL)

		mem.AddComment(4, "dev", "/ai retry")
		if _, err := svc.HandleIssue(context.Background(), 4); err != nil {
			t.Fatal(err)
		}
		step.do = writes(map[string]string{ci: "on: worse\n", "c.go": "package a\n"}).do
		svc.Runner = &checkoutRunner{t: t, steps: []checkoutStep{step}}
		runState(t, svc)
		if files := remoteFiles(t, origin, implementerBranch); !slices.Contains(files, "c.go") || remoteFile(t, origin, implementerBranch, ci) != "on: push\n" {
			t.Errorf("pushed files %v", files)
		}
		if len(mem.Pulls) != 1 {
			t.Fatalf("%d pull requests", len(mem.Pulls))
		}
		mustContain(t, "comment on the pull request", joinBodies(mustComments(t, mem, mem.Pulls[0].Number)), "+on: worse")
	})
	t.Run("AC-6: alone", func(t *testing.T) {
		mem, svc, _, origin := guardSetup(t, &checkoutRunner{t: t, steps: []checkoutStep{writes(map[string]string{ci: "on: evil\n"})}}, nil)
		runState(t, svc)
		if files := remoteFiles(t, origin, implementerBranch); files != nil || len(mem.Pulls) != 0 {
			t.Errorf("pushed %v, %d pull requests", files, len(mem.Pulls))
		}
		mustContain(t, "report", lastComment(mem, 4), "only CI files", "nothing was pushed", "+on: evil")
		failedInProgress(t, mem)
	})
}

// #724 AC-17, EC-1, EC-3, EC-4, NFR-2: stopped runs whose work is not pushed.
func TestAStoppedRunThatKeepsNothing(t *testing.T) {
	ctx := context.Background()
	change := map[string]string{"b.go": "package a\n"}
	for name, tt := range map[string]struct {
		files map[string]string
		then  func(t *testing.T, mem *forge.Memory, dir string)
		want  []string
	}{
		"nothing changed": {nil, nil, []string{"changed no file", "no work to keep", "timed out after 40m0s"}},
		"a commit": {change, func(t *testing.T, _ *forge.Memory, dir string) {
			gitIn(t, dir, "add", ".")
			gitIn(t, dir, "commit", "--quiet", "-m", "sneaky")
		}, []string{"HEAD's commit moved", "Nothing was pushed"}},
		"paused": {change, func(t *testing.T, mem *forge.Memory, _ string) { addLabel(t, mem, 4, labelPaused) }, []string{"was stopped (`ai/paused`)", "nothing was pushed"}},
		"marked lost": {change, func(t *testing.T, mem *forge.Memory, _ string) {
			cs := mustComments(t, mem, 4)
			if err := mem.EditComment(ctx, cs[len(cs)-1].ID, "Lost.\n\n<!-- ai-harness:lost run=1 -->"); err != nil {
				t.Fatal(err)
			}
		}, []string{"Lost."}},
	} {
		for _, late := range []bool{false, true} {
			t.Run(name+map[bool]string{false: ", at its timeout", true: ", at the job deadline"}[late], func(t *testing.T) {
				step := writes(tt.files)
				runner := &checkoutRunner{t: t}
				mem, svc, _, origin := guardSetup(t, runner, []string{"a"})
				clock := withJobDeadline(svc)
				write := step.do
				step.do = func(t *testing.T, dir string) {
					write(t, dir)
					if tt.then != nil {
						tt.then(t, mem, dir)
					}
					if late {
						clock.t = jobStart.Add(51 * time.Minute)
					}
				}
				if late { // the job deadline ended the call
					step.err = errors.New("signal: killed")
				}
				runner.steps = []checkoutStep{step}
				runState(t, svc)
				if files := remoteFiles(t, origin, implementerBranch); files != nil || len(mem.Pulls) != 0 {
					t.Errorf("pushed %v, %d pull requests", files, len(mem.Pulls))
				}
				want := tt.want
				if late && name == "nothing changed" {
					want = []string{"changed no file", "no work to keep", "the job's time ran out"}
				}
				mustContain(t, "report", lastComment(mem, 4), want...)
				noRecord(t, svc, mem, 4)
			})
		}
	}
}

// branchOnOrigin pushes to a branch of origin, started from its main, one commit that change makes.
func branchOnOrigin(t *testing.T, origin, branch string, change func(dir string)) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(dir), "clone", "--quiet", origin, dir)
	change(dir)
	gitIn(t, dir, "add", "--all")
	gitIn(t, dir, "commit", "--quiet", "-m", "a change to "+branch)
	gitIn(t, dir, "push", "--quiet", "origin", "HEAD:refs/heads/"+branch)
}

// #724 AC-17, AC-32, EC-5: a merge of the base that is not resolved is not pushed.
func TestAnUnresolvedMergeIsNotPushed(t *testing.T) {
	remove := func(t *testing.T, name string) func(string) {
		return func(dir string) {
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	stopped := writes(map[string]string{"b.go": "package a\n"})
	for name, tt := range map[string]struct {
		ours, theirs func(dir string)
		steps        []checkoutStep
		pushed       bool
		file         string
	}{
		"conflict markers": {
			ours:   func(dir string) { writeFile(t, filepath.Join(dir, "a.go"), "package ours\n") },
			theirs: func(dir string) { writeFile(t, filepath.Join(dir, "a.go"), "package theirs\n") },
			steps:  []checkoutStep{stopped}, file: "a.go"},
		"AC-32: a file deleted on one side, during the first call": {
			ours: remove(t, "doomed.go"), theirs: func(dir string) { writeFile(t, filepath.Join(dir, "doomed.go"), "package theirs\n") },
			steps: []checkoutStep{stopped}, file: "doomed.go"},
		"a file deleted on one side, after a call": {
			ours: remove(t, "doomed.go"), theirs: func(dir string) { writeFile(t, filepath.Join(dir, "doomed.go"), "package theirs\n") },
			steps: []checkoutStep{{res: agent.Result{Text: "Done, with no report."}}, stopped}, pushed: true},
	} {
		t.Run(name, func(t *testing.T) {
			mem, svc, _, origin := guardSetup(t, &checkoutRunner{t: t, steps: tt.steps}, []string{"a"})
			branchOnOrigin(t, origin, implementerBranch, tt.ours)
			branchOnOrigin(t, origin, "main", tt.theirs)
			before := gitIn(t, origin, "rev-parse", implementerBranch)
			runState(t, svc)
			if moved := gitIn(t, origin, "rev-parse", implementerBranch) != before; moved != tt.pushed {
				t.Fatalf("the branch moved: %t, want %t:\n%s", moved, tt.pushed, lastComment(mem, 4))
			}
			if tt.pushed {
				return
			}
			mustContain(t, "report", lastComment(mem, 4), "not kept", "`main`", "is not resolved in `"+tt.file+"`")
			if len(mem.Pulls) != 0 {
				t.Errorf("pulls = %+v", mem.Pulls)
			}
			noRecord(t, svc, mem, 4)
		})
	}
}

// #724 AC-18, EC-6, NFR-2: the branch gained a commit during the run.
func TestUnfinishedWorkOfAMovedBranchIsKeptAside(t *testing.T) {
	runner := &checkoutRunner{t: t}
	mem, svc, _, origin := guardSetup(t, runner, nil)
	step := writes(map[string]string{"b.go": "package a\n"})
	write := step.do
	step.do = func(t *testing.T, dir string) {
		write(t, dir)
		branchOnOrigin(t, origin, implementerBranch, func(dir string) { writeFile(t, filepath.Join(dir, "theirs.go"), "package a\n") })
	}
	runner.steps = []checkoutStep{step}
	runState(t, svc)

	if files := remoteFiles(t, origin, implementerBranch); !slices.Contains(files, "theirs.go") || slices.Contains(files, "b.go") {
		t.Errorf("the ticket's branch holds %v", files)
	}
	kept := strings.TrimSpace(gitIn(t, origin, "for-each-ref", "--format=%(refname:short)", "refs/heads/"+implementerBranch+"-kept-*"))
	if files := remoteFiles(t, origin, kept); kept == "" || !slices.Contains(files, "b.go") {
		t.Errorf("the kept branch %q holds %v", kept, files)
	}
	mustContain(t, "report", lastComment(mem, 4), "`"+kept+"`")
	failedInProgress(t, mem)
	noRecord(t, svc, mem, 4)
	if runner.calls != 1 || len(mem.Pulls) != 0 {
		t.Errorf("%d calls, %d pull requests, want no agent call for the merge", runner.calls, len(mem.Pulls))
	}
}

// #724 EC-5: git tells which conflicts have no markers.
func TestUnresolvedConflicts(t *testing.T) {
	merge := gitops.MergeResult{Conflicts: []string{"a.go", "gone.go"}, Unmarked: []string{"gone.go"}}
	for name, tt := range map[string]struct {
		w    runWork
		left []string
		want []string
	}{
		"no conflict":                      {runWork{}, []string{"x"}, nil},
		"before a call ended":              {runWork{merge: merge}, nil, []string{"gone.go"}},
		"before a call ended, with a mark": {runWork{merge: merge}, []string{"a.go"}, []string{"a.go", "gone.go"}},
		"after a call":                     {runWork{merge: merge, finished: true}, nil, nil},
		"after a call, with a mark":        {runWork{merge: merge, finished: true}, []string{"a.go"}, []string{"a.go"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := tt.w.unresolved(&fakeWork{markers: tt.left}); !slices.Equal(got, tt.want) {
				t.Errorf("unresolved = %v, want %v", got, tt.want)
			}
		})
	}
}

// #724 NFR-1, TD-7: the save ends 3 minutes after the job deadline, which leaves the time for the report,
// and no check runs after the deadline.
func TestTheSaveLeavesTimeForTheReport(t *testing.T) {
	for name, tt := range map[string]struct {
		late   time.Duration // after the job deadline, when the call has ended
		pushed bool
	}{"1 minute late": {time.Minute, true}, "4 minutes late": {4 * time.Minute, false}} {
		t.Run(name, func(t *testing.T) {
			runner := &checkoutRunner{t: t}
			mem, svc, _, origin := guardSetup(t, runner, []string{"a"})
			clock := withJobDeadline(svc)
			svc.States.Checks = func(context.Context, string, string) (string, error) {
				t.Error("a check ran after the job deadline")
				return "", nil
			}
			step := writes(map[string]string{"b.go": "package a\n"})
			write := step.do
			step.do = func(t *testing.T, dir string) {
				write(t, dir)
				clock.t = svc.Deadline.Add(tt.late)
			}
			step.err = errors.New("signal: killed")
			runner.steps = []checkoutStep{step}
			runState(t, svc)
			if pushed := remoteFiles(t, origin, implementerBranch) != nil; pushed != tt.pushed {
				t.Errorf("pushed = %t, want %t", pushed, tt.pushed)
			}
			if !tt.pushed {
				mustContain(t, "report", lastComment(mem, 4), "the job's time ran out", "was not kept", "deadline exceeded")
			}
			failedInProgress(t, mem)
		})
	}
}
