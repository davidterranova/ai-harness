package dispatch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

const (
	wholeReport = "COMMIT: feat: the whole change (#4)\n\nWhat both runs did."
	suiteRecord = "<!-- ai-harness:tests-recorded suite=live outcome=run by=dev cmd=12 --> Ran."
)

// retry posts `/ai retry` on ticket 4 and has its agent run these calls on the branch, which exists now;
// changed are the files each later look at the checkout finds. It returns the run's report.
func (e *reserveEnv) retry(t *testing.T, changed [][]string, steps ...runStep) string {
	t.Helper()
	e.mem.AddComment(4, "dev", "/ai retry")
	if _, err := e.svc.HandleIssue(context.Background(), 4); err != nil {
		t.Fatal(err)
	}
	e.left(50 * time.Minute)()
	e.work.resumed, e.work.changed, e.work.calls = true, changed, 0
	return e.run(t, append(e.runner.steps, steps...)...)
}

// delivered holds that ticket 4 moved on and that its unfinished work is settled.
func (e *reserveEnv) delivered(t *testing.T, report string) {
	t.Helper()
	if is, _ := e.mem.GetIssue(context.Background(), 4); status(e.mem, 4) != "status/in-review" || is.HasLabel("ai/failed") {
		t.Fatalf("labels = %v, report:\n%s", is.Labels, report)
	}
	if u := keptRecord(t, e.svc, e.mem, 4); u.State != unfinishedSettled {
		t.Errorf("record = %+v, want a settled one", u)
	}
}

// #725 AC-8, AC-9, FR-9 to FR-12: the next run delivers a draft opened for unfinished work, with and
// without a file change, and with either source of its new description.
func TestARetryDeliversUnfinishedWork(t *testing.T) {
	for name, tt := range map[string]struct {
		changed [][]string
		reply   string
		want    string
	}{
		"nothing left to change":       {nil, wholeReport, "Closes #4\n\nWhat both runs did.\n\n---\nDelivered by the `implementer` agent"},
		"a further change":             {[][]string{{"y.go"}}, wholeReport, "Closes #4\n\nWhat both runs did.\n\n---\nDelivered by"},
		"with the agent's description": {nil, wholeReport + "\n\nPR_DESCRIPTION:\n## Summary\n\nThe whole change.", "Closes #4\n\n## Summary\n\nThe whole change."},
		"a description that links #4":  {nil, wholeReport + "\n\nPR_DESCRIPTION:\nCloses #4\n\nThe whole change.", "Closes #4\n\nThe whole change."},
	} {
		t.Run(name, func(t *testing.T) {
			e := newReserveEnv(t, []string{"a"})
			e.run(t, timedOut(nil))
			pr := e.mem.Pulls[0]
			if err := e.mem.EditPullRequestBody(context.Background(), pr.Number, nextactions.InsertAbove(pr.Body, suiteRecord)); err != nil {
				t.Fatal(err)
			}
			checks := 0
			e.svc.States.Checks = func(context.Context, string, string) (string, error) { checks++; return "ok", nil }
			report := e.retry(t, tt.changed, finished(tt.reply, sess1, 3, 1))

			e.delivered(t, report)
			got := pull(t, e.mem, pr.Number)
			if len(e.mem.Pulls) != 1 || got.Draft || checks != 1 {
				t.Errorf("%d pull requests, draft %t, %d checks", len(e.mem.Pulls), got.Draft, checks)
			}
			text := nextactions.Strip(got.Body)
			if !strings.HasPrefix(text, tt.want) || strings.Contains(got.Body, "nfinished work") || strings.Contains(got.Body, "ai-harness:unfinished") {
				t.Errorf("description:\n%s\nwant it to start with:\n%s", got.Body, tt.want)
			}
			if strings.Count(got.Body, suiteRecord) != 1 || strings.Count(text, "Closes #4") != 1 {
				t.Errorf("the record of the opt-in suite or the link is not there once:\n%s", got.Body)
			}
			mustContain(t, "report", report, "moves to **In Review**", "rewrote the description", "ai-harness:head")
		})
	}
}

// #725 FR-10: the checks decide: a complete branch whose checks fail is sent back, then not delivered.
func TestAnUnchangedBranchIsNotDeliveredWhileACheckFails(t *testing.T) {
	pass := checkRun{0, nil}
	e := newReserveEnv(t, []string{"a"}, slices.Concat([]checkRun{pass}, twice(0, errCheck), twice(0, errCheck))...)
	e.run(t, timedOut(nil))
	report := e.retry(t, nil, finished(wholeReport, sess1, 3, 1), finished(wholeReport, sess1, 3, 1))
	failedInProgress(t, e.mem)
	mustContain(t, "report", report, "the check `a` still fails after 2 attempts")
	if got := e.mem.Pulls[0]; !got.Draft || !strings.HasPrefix(got.Body, nextactions.UnfinishedBegin) || len(e.runner.reqs) != 3 {
		t.Errorf("%d calls, draft %t:\n%s", len(e.runner.reqs), got.Draft, got.Body)
	}
	if u := keptRecord(t, e.svc, e.mem, 4); u.State != unfinishedKept {
		t.Errorf("record = %+v, want the kept one", u)
	}
}

// #725 FR-10, NFR-3, TD-9: with no file change, only the engine's own newest record, kept, for this
// branch and this agent, makes a run a continuation.
func TestARunWithNoChangeStillFailsWithoutUnfinishedWork(t *testing.T) {
	record := func(change func(*unfinishedRecord)) string {
		u := unfinishedRecord{V: 1, State: unfinishedKept, Ticket: 4, Agent: "implementer", Branch: implementerBranch}
		change(&u)
		line, err := u.line()
		if err != nil {
			t.Fatal(err)
		}
		return "Stopped.\n\n" + runTag("implementer", 0, 1) + "\n" + line
	}
	for name, tt := range map[string]struct {
		author, body string
		gone         bool
		delivers     bool
	}{
		"kept":                {"ai-bot", record(func(*unfinishedRecord) {}), false, true},
		"a person's copy":     {"dev", record(func(*unfinishedRecord) {}), false, false},
		"settled":             {"ai-bot", record(func(u *unfinishedRecord) { u.State = unfinishedSettled }), false, false},
		"another branch":      {"ai-bot", record(func(u *unfinishedRecord) { u.Branch = "ai/4-other" }), false, false},
		"another agent":       {"ai-bot", record(func(u *unfinishedRecord) { u.Agent = "reproducer" }), false, false},
		"the branch is gone":  {"ai-bot", record(func(*unfinishedRecord) {}), true, false},
		"no record of a stop": {"ai-bot", "Stopped.", false, false},
	} {
		t.Run(name, func(t *testing.T) {
			e := newReserveEnv(t, []string{"a"})
			e.mem.AddComment(4, tt.author, tt.body)
			e.work.resumed, e.work.changed = !tt.gone, nil
			report := e.run(t, finished(wholeReport, sess1, 3, 1))
			if tt.delivers {
				e.delivered(t, report)
				return
			}
			failedInProgress(t, e.mem)
			mustContain(t, "report", report, "without changing any file")
		})
	}
}

// #725 EC-11: the stopped run was a later round of a delivered pull request: its description stays.
func TestADeliveryAfterAStoppedLaterRoundOnlyRemovesTheStatement(t *testing.T) {
	const before = "Closes #4\n\nWhat the first round did."
	for name, tt := range map[string]struct{ reply, want string }{
		"no new description":  {wholeReport, before},
		"with one, as always": {wholeReport + "\n\nPR_DESCRIPTION:\nNew.", "Closes #4\n\nNew."},
	} {
		t.Run(name, func(t *testing.T) {
			e := newReserveEnv(t, []string{"a"})
			e.work.resumed = true
			pr, err := e.mem.CreatePullRequest(context.Background(), forge.PullRequest{Head: implementerBranch, Base: "main", Title: "feat: x", Body: before})
			if err != nil {
				t.Fatal(err)
			}
			e.run(t, timedOut(nil))
			report := e.retry(t, nil, finished(tt.reply, sess1, 3, 1))
			e.delivered(t, report)
			got := pull(t, e.mem, pr.Number)
			if got.Draft || strings.TrimSpace(nextactions.Strip(got.Body)) != tt.want || strings.Contains(got.Body, nextactions.UnfinishedBegin) {
				t.Errorf("draft %t, description:\n%s\nwant %s", got.Draft, got.Body, tt.want)
			}
			// The task keeps the instruction of a later round.
			mustContain(t, "task", e.runner.reqs[1].Task, "Without that line, the description stays as it is.")
		})
	}
}

// ciStop is ticket 4 stopped with a source file and a change to ciFile: a draft with the handoff in its
// description. digest names the handoff.
func ciStop(t *testing.T) (e *reserveEnv, digest string) {
	t.Helper()
	e = newReserveEnv(t, []string{"a"})
	e.work.changed = [][]string{{ciFile, "x.go"}, {"x.go"}}
	e.work.patches = map[string]string{ciFile: patchFor(ciFile, ciBefore, ciAfter)}
	return e, patchDigest(e.work.patches[ciFile])
}

// #725 AC-11, AC-28, EC-15: a pending CI handoff of the replaced description is kept byte for byte, the
// pull request stays a draft, and `/ai apply-ci` still applies the patch and marks it ready.
func TestAPendingHandoffSurvivesTheNewDescription(t *testing.T) {
	for name, copied := range map[string]bool{"the agent leaves it out": false, "the agent copies it": true} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			e, digest := ciStop(t)
			e.run(t, timedOut(nil))
			pr := e.mem.Pulls[0]
			before := cihandoff.Read([]cihandoff.Text{{Body: nextactions.Strip(pr.Body)}})
			if len(before) != 1 || before[0].Digest != digest || !pr.Draft {
				t.Fatalf("handoffs %+v, draft %t", before, pr.Draft)
			}
			section := cihandoff.Section(before[0])
			reply := wholeReport + "\n\nPR_DESCRIPTION:\nThe whole change."
			if copied {
				reply += "\n\n" + section
			}
			report := e.retry(t, [][]string{{"y.go"}}, finished(reply, sess1, 3, 1))
			e.delivered(t, report)
			got := pull(t, e.mem, pr.Number)
			text := nextactions.Strip(got.Body)
			if !got.Draft || !strings.HasPrefix(got.Body, nextactions.GateBegin) || strings.Contains(got.Body, "nfinished work") {
				t.Errorf("draft %t, description:\n%s", got.Draft, got.Body)
			}
			if !strings.HasPrefix(text, "Closes #4\n\nThe whole change.\n\n"+section) || strings.Count(text, cihandoff.SectionTitle) != 1 {
				t.Errorf("the handoff is not there once, as it was:\n%s", text)
			}

			e.mem.SetFile(implementerBranch, ciFile, ciBefore)
			e.mem.AddComment(pr.Number, "dev", "/ai apply-ci "+digest)
			if _, err := e.svc.HandleIssue(ctx, pr.Number); err != nil {
				t.Fatal(err)
			}
			if len(e.work.applies) != 1 || e.work.applies[0].patch != e.work.patches[ciFile] {
				t.Fatalf("applies = %+v, reply:\n%s", e.work.applies, lastComment(e.mem, pr.Number))
			}
			if got := pull(t, e.mem, pr.Number); got.Draft || gateOf(got.Body) != "" {
				t.Errorf("draft %t after the last handoff is applied:\n%s", got.Draft, got.Body)
			}
		})
	}
}

// #725 FR-11, EC-15, TD-9: what becomes of the earlier handoff when the delivering run changes CI files
// too, or a person settled it.
func TestOnlyPendingHandoffsAreCopied(t *testing.T) {
	t.Run("replaced by the handoff of a run with only CI changes", func(t *testing.T) {
		e, digest := ciStop(t)
		e.run(t, timedOut(nil))
		e.work.patches[ciFile] = patchFor(ciFile, ciBefore, "on: pull_request\n")
		report := e.retry(t, [][]string{{ciFile}, {}}, finished(wholeReport, sess1, 3, 1))
		e.delivered(t, report)
		got := e.mem.Pulls[0]
		if !got.Draft || strings.Contains(nextactions.Strip(got.Body), digest) || strings.Contains(got.Body, nextactions.UnfinishedBegin) {
			t.Errorf("draft %t, description:\n%s", got.Draft, got.Body)
		}
		later := patchDigest(e.work.patches[ciFile])
		mustContain(t, "comment", joinBodies(mustComments(t, e.mem, got.Number)), later)
		mustContain(t, "block", gateOf(got.Body), later)
	})
	t.Run("dismissed", func(t *testing.T) {
		e, digest := ciStop(t)
		e.run(t, timedOut(nil))
		e.mem.AddComment(e.mem.Pulls[0].Number, "dev", "/ai dismiss-ci "+digest)
		if _, err := e.svc.HandleIssue(context.Background(), e.mem.Pulls[0].Number); err != nil {
			t.Fatal(err)
		}
		report := e.retry(t, nil, finished(wholeReport, sess1, 3, 1))
		e.delivered(t, report)
		if got := e.mem.Pulls[0]; got.Draft || strings.Contains(got.Body, digest) {
			t.Errorf("draft %t, description:\n%s", got.Draft, got.Body)
		}
	})
}

// #725 TD-10: settling a handoff never marks a split ticket's parent pull request ready, so the report
// says to do it.
func TestAParentPullRequestLeftADraftIsNamedInTheReport(t *testing.T) {
	e, _ := ciStop(t)
	e.mem.AddComment(4, "ai-bot", fmt.Sprintf(parentBranchMarker, 4, implementerBranch))
	e.run(t, timedOut(nil))
	report := e.retry(t, nil, finished(wholeReport, sess1, 3, 1))
	e.delivered(t, report)
	if !e.mem.Pulls[0].Draft {
		t.Error("the parent pull request is ready while its handoff is pending")
	}
	mustContain(t, "report", report, "stays a draft while its CI changes wait", "parent pull request", "do it by hand")
}

// readyRefusedForge refuses to mark a pull request ready, and to edit its description, when set.
type readyRefusedForge struct {
	*forge.Memory
	err error
}

func (f *readyRefusedForge) MarkPullRequestReady(context.Context, int64) error { return f.err }

func (f *readyRefusedForge) EditPullRequestBody(context.Context, int64, string) error { return f.err }

// #725 TD-9: a failure of the last steps is a line of the report, and the delivery stands.
func TestARefusedSettlementDoesNotFailTheDelivery(t *testing.T) {
	e := newReserveEnv(t, []string{"a"})
	e.run(t, timedOut(nil))
	e.svc.T = &readyRefusedForge{Memory: e.mem, err: errors.New("the platform said no")}
	report := e.retry(t, nil, finished(wholeReport, sess1, 3, 1))
	e.delivered(t, report)
	mustContain(t, "report", report, "could not be brought up to date (", "the platform said no): it may still say that its work is unfinished", "could not be marked ready (the platform said no): mark it ready by hand")
	if strings.Contains(report, "rewrote the description") {
		t.Errorf("the report says the description was rewritten:\n%s", report)
	}
}

// #725 AC-30, FR-21: the task of the run that continues.
func TestTheTaskNamesTheUnfinishedWork(t *testing.T) {
	e := newReserveEnv(t, []string{"a", "b"}, checkRun{0, errCheck}, checkRun{}, checkRun{0, errCheck})
	e.run(t, timedOut(nil))
	e.retry(t, nil, finished(wholeReport, sess1, 3, 1))
	task := e.runner.reqs[1].Task
	mustContain(t, "task", task, "## Unfinished work on this branch", "its own timeout of 40m0s", "- `a`: failed", "- `b`: passed", "against its base `main`",
		"change no file and give your report", "`PR_DESCRIPTION:`", "whole new description of that whole change", "Closes #4")
	for _, not := range []string{"the description stays as it is", "your report goes into the commit message and the ticket", nextactions.UnfinishedBegin} {
		if strings.Contains(task, not) {
			t.Errorf("the task holds %q:\n%s", not, task)
		}
	}
}

// #732, FR-12, FR-21, TD-1: a second stop that cannot read the pull request keeps what the first record
// says of it, so the delivery still replaces the description of the unfinished work.
func TestASecondStopThatCannotReadThePullRequestKeepsItsRecord(t *testing.T) {
	e := newReserveEnv(t, []string{"a"})
	f := &saveRefusedForge{Memory: e.mem}
	e.svc.T = f
	e.run(t, timedOut(nil))
	pr := e.mem.Pulls[0]
	if u := keptRecord(t, e.svc, e.mem, 4); u.Pull != pr.Number || !u.Opened {
		t.Fatalf("first record = %+v", u)
	}

	report := e.retry(t, [][]string{{"y.go"}}, timedOut(func() { f.find = errors.New("the platform is away") }))
	mustContain(t, "second report", report, "is on the branch `"+implementerBranch+"`.", "could not be read", "the platform is away")
	if u := keptRecord(t, e.svc, e.mem, 4); u.State != unfinishedKept || u.Pull != pr.Number || !u.Opened {
		t.Errorf("second record = %+v, want the pull request of the first, opened for unfinished work", u)
	}

	f.find = nil
	report = e.retry(t, nil, finished(wholeReport, sess1, 3, 1))
	e.delivered(t, report)
	mustContain(t, "third task", e.runner.reqs[2].Task, "## Unfinished work on this branch")
	got := pull(t, e.mem, pr.Number)
	if got.Draft || !strings.HasPrefix(nextactions.Strip(got.Body), "Closes #4\n\nWhat both runs did.") || strings.Contains(got.Body, "nfinished work") {
		t.Errorf("draft %t, description:\n%s", got.Draft, got.Body)
	}
}

// #725 AC-29, FR-20: a stopped reproducer's complete test is run on the branch and delivered as it is.
func TestARetryDeliversAStoppedReproducersTest(t *testing.T) {
	for name, tt := range map[string]struct {
		test  string
		calls int
		want  string
	}{
		"the test fails":  {"fails go test -run TestBug", 1, "status/confirm"},
		"the test passes": {"go test -run TestBug", MaxAttempts, "status/reproduce"},
	} {
		t.Run(name, func(t *testing.T) {
			runner := &endRunner{}
			work := &fakeWork{changed: [][]string{{"a_test.go"}}}
			mem, svc, ran := bugSetup(t, runner, work)
			runner.steps = []runStep{{err: &agent.TimeoutError{Agent: "reproducer", Timeout: 30 * time.Minute}}}
			ctx := context.Background()
			if _, err := svc.RunState(ctx, 9); err != nil {
				t.Fatal(err)
			}
			mem.AddComment(9, "dev", "/ai retry")
			if _, err := svc.HandleIssue(ctx, 9); err != nil {
				t.Fatal(err)
			}
			work.resumed, work.changed = true, nil
			for range tt.calls {
				runner.steps = append(runner.steps, finished("COMMIT: test: reproduce it (#9)\n\nTestBug counts twice.\n\nTEST: "+tt.test, sess1, 3, 1))
			}
			if _, err := svc.RunState(ctx, 9); err != nil {
				t.Fatal(err)
			}
			delivered := tt.want == "status/confirm"
			if status(mem, 9) != tt.want || len(*ran) != tt.calls || (*ran)[0] != tt.test {
				t.Fatalf("%s after %v:\n%s", status(mem, 9), *ran, lastComment(mem, 9))
			}
			if u := keptRecord(t, svc, mem, 9); (u.State == unfinishedSettled) != delivered {
				t.Errorf("record = %+v", u)
			}
		})
	}
}

// #734, FR-11, FR-12, TD-1: a reproducer stopped on the branch of an implementer's unfinished work keeps
// what the record says of its pull request, so the next delivery, whichever agent makes it, settles it.
func TestAReproducersStopKeepsTheImplementersPullRequest(t *testing.T) {
	for name, tt := range map[string]struct {
		state, reply, status, want string
	}{
		"the reproducer delivers": {"status/reproduce", "COMMIT: test: reproduce it (#9)\n\nTestBug counts twice.\n\nTEST: fails go test -run TestBug",
			"status/confirm", "Closes #9\n\nTestBug counts twice.\n\n---\nDelivered by the `reproducer` agent"},
		"the implementer delivers": {"status/in-progress", "COMMIT: fix: count once (#9)\n\nTestBug passes now.",
			"status/in-review", "Closes #9\n\nTestBug passes now.\n\n---\nDelivered by the `implementer` agent"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			runner := &endRunner{}
			work := &fakeWork{changed: [][]string{{"a_test.go"}}}
			mem, svc, _ := bugSetup(t, runner, work)
			// run moves the ticket to state, as a person does, and has its agent make the call step.
			run := func(state string, step runStep) {
				t.Helper()
				if err := svc.setStatus(ctx, 9, state); err != nil {
					t.Fatal(err)
				}
				mem.AddComment(9, "dev", "/ai retry")
				if _, err := svc.HandleIssue(ctx, 9); err != nil {
					t.Fatal(err)
				}
				runner.steps = append(runner.steps, step)
				if ran, err := svc.RunState(ctx, 9); err != nil || !ran {
					t.Fatalf("RunState = %t, %v", ran, err)
				}
				work.resumed = true
			}

			run("status/in-progress", timedOut(nil))
			if len(mem.Pulls) != 1 || !mem.Pulls[0].Draft {
				t.Fatalf("pull requests = %+v, want a draft:\n%s", mem.Pulls, lastComment(mem, 9))
			}
			n := mem.Pulls[0].Number

			run("status/reproduce", runStep{err: &agent.TimeoutError{Agent: "reproducer", Timeout: 30 * time.Minute}})
			if u := keptRecord(t, svc, mem, 9); u.State != unfinishedKept || u.Agent != "reproducer" || u.Pull != n || !u.Opened {
				t.Errorf("second record = %+v, want the reproducer's, with the implementer's pull request", u)
			}

			run(tt.state, finished(tt.reply, sess1, 3, 1))
			if status(mem, 9) != tt.status {
				t.Fatalf("%s:\n%s", status(mem, 9), lastComment(mem, 9))
			}
			if u := keptRecord(t, svc, mem, 9); u.State != unfinishedSettled || u.Pull != n {
				t.Errorf("last record = %+v, want a settled one", u)
			}
			got := pull(t, mem, n)
			if got.Draft || !strings.HasPrefix(nextactions.Strip(got.Body), tt.want) || strings.Contains(got.Body, "nfinished work") || strings.Contains(got.Body, nextactions.UnfinishedBegin) {
				t.Errorf("draft %t, description:\n%s", got.Draft, got.Body)
			}
		})
	}
}

// #725 AC-8, FR-9: on a real checkout, the run starts from the branch with the unfinished work, and a
// complete branch is delivered with no commit of its own.
func TestACompleteBranchIsDeliveredAsItIs(t *testing.T) {
	runner := &checkoutRunner{t: t, steps: []checkoutStep{writes(map[string]string{"b.go": "package a\n"})}}
	mem, svc, _, origin := guardSetup(t, runner, []string{"a"})
	runState(t, svc)
	head := gitIn(t, origin, "rev-parse", implementerBranch)

	mem.AddComment(4, "dev", "/ai retry")
	if _, err := svc.HandleIssue(context.Background(), 4); err != nil {
		t.Fatal(err)
	}
	runner.steps = append(runner.steps, checkoutStep{
		do: func(t *testing.T, dir string) {
			if gitIn(t, dir, "rev-parse", "HEAD") != head {
				t.Error("the run does not start from the unfinished work")
			}
		},
		res: agent.Result{Text: wholeReport},
	})
	runState(t, svc)
	report := lastComment(mem, 4)
	if status(mem, 4) != "status/in-review" || mem.Pulls[0].Draft {
		t.Fatalf("%s, draft %t:\n%s", status(mem, 4), mem.Pulls[0].Draft, report)
	}
	if got := gitIn(t, origin, "rev-parse", implementerBranch); got != head {
		t.Errorf("the branch moved from %s to %s", head, got)
	}
	if u := keptRecord(t, svc, mem, 4); u.State != unfinishedSettled || u.SHA != strings.TrimSpace(head) {
		t.Errorf("record = %+v", u)
	}
}
