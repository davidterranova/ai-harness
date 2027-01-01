package dispatch

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// The tests of this file run `/ai resolve-conflicts` on a real git checkout (#814), with the in-memory forge.

// mergeRunner runs one step per call in the checkout, and records the tasks.
type mergeRunner struct {
	checkoutRunner
	tasks []string
}

func (r *mergeRunner) Run(ctx context.Context, req agent.Request) (agent.Result, error) {
	r.tasks = append(r.tasks, req.Task)
	return r.checkoutRunner.Run(ctx, req)
}

// partialEnv is a resolve env whose pull request conflicts with its base in a.go, b.go and c.go.
type partialEnv struct {
	*resolveEnv
	t            *testing.T
	dir, origin  string
	seed         string
	runner       *mergeRunner
	headB, baseB string // the branches
	head, base   string // their first conflicting commits
	logs         *bytes.Buffer
}

func newPartialEnv(t *testing.T, auto bool) *partialEnv {
	t.Helper()
	e := &partialEnv{t: t, headB: "ai/5-x", baseB: "main", runner: &mergeRunner{checkoutRunner: checkoutRunner{t: t}}, logs: &bytes.Buffer{}}
	if auto {
		e.resolveEnv, e.baseB = newAutoEnv(t), autoParent
	} else {
		e.resolveEnv = newResolveEnv(t, "status/in-review", &fakeWork{})
	}
	repo, origin := realCheckout(t)
	e.dir, e.origin, e.seed = repo.Dir, origin, filepath.Join(filepath.Dir(origin), "seed")
	e.svc.Runner, e.svc.Dir, e.svc.Work, e.svc.States.Work = e.runner, repo.Dir, repo, repo
	e.svc.Log = slog.New(slog.NewTextHandler(e.logs, nil))
	e.commit("main", map[string]string{"b.go": "start\n", "c.go": "start\n"})
	gitIn(t, e.seed, "push", "--quiet", "origin", "main:"+e.headB)
	if e.baseB != "main" {
		gitIn(t, e.seed, "push", "--quiet", "origin", "main:"+e.baseB)
	}
	e.head = e.commit(e.headB, map[string]string{"a.go": "head\n", "b.go": "head\n", "c.go": "head\n", "doomed.go": "head\n"})
	e.base = e.commit(e.baseB, map[string]string{"a.go": "base\n", "b.go": "base\n", "c.go": "base\n"})
	return e
}

// commit writes the files ("" deletes one) on a branch of origin and returns the commit.
func (e *partialEnv) commit(branch string, files map[string]string) string {
	e.t.Helper()
	gitIn(e.t, e.seed, "fetch", "--quiet", "origin")
	gitIn(e.t, e.seed, "checkout", "--quiet", "-B", branch, "origin/"+branch)
	edits(files)(e.t, e.seed)
	gitIn(e.t, e.seed, "add", "--all")
	gitIn(e.t, e.seed, "commit", "--quiet", "-m", "change "+branch)
	gitIn(e.t, e.seed, "push", "--quiet", "origin", branch)
	return e.tip(branch)
}

// edits writes the files in a checkout; an empty content deletes the file.
func edits(files map[string]string) func(t *testing.T, dir string) {
	return func(t *testing.T, dir string) {
		t.Helper()
		for name, content := range files {
			if content != "" {
				writeFile(t, filepath.Join(dir, name), content)
			} else if err := os.Remove(filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func (e *partialEnv) tip(branch string) string {
	e.t.Helper()
	return strings.TrimSpace(gitIn(e.t, e.origin, "rev-parse", "refs/heads/"+branch))
}

// keptBranches are the kept branches on origin.
func (e *partialEnv) keptBranches() []string {
	e.t.Helper()
	return strings.Fields(gitIn(e.t, e.origin, "for-each-ref", "--format=%(refname:short)", "refs/heads/"+e.headB+"-kept-*"))
}

// then has the next call do step.
func (e *partialEnv) then(steps ...checkoutStep) { e.runner.steps = append(e.runner.steps, steps...) }

var lastBash = &agent.ToolCall{Summary: "Bash: go test ./internal/slow"}

// stalls is a call that writes files, then stalls in lastBash.
func stalls(files map[string]string) checkoutStep {
	return checkoutStep{do: edits(files), err: &agent.StalledError{Agent: "implementer", Silence: 12 * time.Minute, Last: lastBash}}
}

// resolves is a call that writes files and reports.
func resolves(files map[string]string) checkoutStep {
	return checkoutStep{do: edits(files), res: agent.Result{Text: "Done."}}
}

// run posts the command on the ticket and returns its report.
func (e *partialEnv) run() string {
	e.t.Helper()
	return e.report(e.t, e.command(e.t, 5, ""))
}

// record is the newest record of the pull request on the ticket.
func (e *partialEnv) record() partialRecord {
	e.t.Helper()
	p := e.svc.latestPartial(mustComments(e.t, e.mem, 5), e.pr)
	if p == nil {
		e.t.Fatal("no record of a partial merge")
	}
	return *p
}

// stopped runs the command once, stopped by a stall with a.go and b.go resolved, and returns the record.
func (e *partialEnv) stopped() partialRecord {
	e.t.Helper()
	e.then(stalls(map[string]string{"a.go": "both a\n", "b.go": "both b\n"}))
	e.run()
	p := e.record()
	if p.SHA == "" || e.tip(p.Branch) != p.SHA || e.tip(e.headB) != e.head {
		e.t.Fatalf("record %+v: want its commit on the branch, and %s as it was", p, e.headB)
	}
	return p
}

func lacks(t *testing.T, what, text string, unwanted ...string) {
	t.Helper()
	for _, u := range unwanted {
		if strings.Contains(text, u) {
			t.Errorf("%s holds %q:\n%s", what, u, text)
		}
	}
}

// AC-1, AC-2, AC-17: each time limit keeps the partial merge on a branch of its own.
func TestAStoppedResolveConflictsKeepsItsPartialMerge(t *testing.T) {
	files := map[string]string{"a.go": "both a\n", "b.go": "both b\n"}
	for name, tt := range map[string]struct {
		arrange func(e *partialEnv)
		cause   usage.Cause
		want    []string
	}{
		"the agent's timeout": {func(e *partialEnv) {
			e.then(checkoutStep{do: edits(files), res: agent.Result{LastTool: &agent.ToolCall{Summary: "Edit: b.go", Ended: true}}, err: &agent.TimeoutError{Agent: "implementer", Timeout: 40 * time.Minute}})
		}, usage.CauseTimeout, []string{"its own timeout of 40m0s", "The last tool call, `Edit: b.go`, had ended."}},
		"the agent's timeout, short of memory (#816)": {func(e *partialEnv) {
			e.then(checkoutStep{do: edits(files), err: &agent.TimeoutError{Agent: "implementer", Timeout: 40 * time.Minute}})
			withMemory(e.svc, []memPlay{stalledFor(60)}, nil)
		}, usage.CauseMemory, []string{"its own timeout of 40m0s", "⚠️ The job ran short of memory"}},
		"a stall": {func(e *partialEnv) { e.then(stalls(files)) }, usage.CauseStalled,
			[]string{"The agent's call stalled", "The last tool call, `Bash: go test ./internal/slow`, had not ended."}},
		"the job deadline": {func(e *partialEnv) {
			clock := withJobDeadline(e.svc)
			e.then(checkoutStep{do: func(t *testing.T, dir string) {
				edits(files)(t, dir)
				clock.t = e.svc.Deadline.Add(time.Minute)
			}, err: errors.New("signal: killed")})
		}, usage.CauseJobDeadline, []string{"The job ran out of time"}},
		"a refused call": {func(e *partialEnv) {
			clock := withJobDeadline(e.svc)
			e.then(checkoutStep{do: func(t *testing.T, dir string) {
				edits(files)(t, dir)
				clock.t = e.svc.Deadline.Add(-time.Minute)
			}, res: agent.Result{Text: "Half done."}})
		}, usage.CauseJobDeadline, []string{"The job ran out of time", callMarkers}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newPartialEnv(t, false)
			tt.arrange(e)
			report := e.run()
			kept := e.keptBranches()
			if len(kept) != 1 || e.tip(e.headB) != e.head {
				t.Fatalf("kept %v, the head moved from %s to %s:\n%s", kept, e.head, e.tip(e.headB), report)
			}
			mustContain(t, "report", report, append(tt.want, "kept on the branch `"+kept[0]+"`", "**untested**", "Still unresolved: `c.go`", "nothing was pushed to it")...)
			lacks(t, "report", report, "discarded")
			p := e.record()
			if p.Pull != e.pr.Number || p.Head != e.head || p.Base != e.base || p.Branch != kept[0] || p.SHA != e.tip(kept[0]) || p.Cause != string(tt.cause) || !slices.Equal(p.Unresolved, []string{"c.go"}) {
				t.Errorf("record = %+v", p)
			}
			if got := strings.Fields(gitIn(t, e.origin, "rev-list", "--parents", "-n1", kept[0]))[1:]; !slices.Equal(got, []string{e.head, e.base}) {
				t.Errorf("parents = %v", got)
			}
			if got := remoteFile(t, e.origin, kept[0], "a.go"); got != "both a\n" {
				t.Errorf("a.go = %q", got)
			}
			mustContain(t, "log", e.logs.String(), `msg="partial merge kept"`, "pull=900", "branch="+kept[0], "cause="+string(tt.cause))
			e.unchangedTicket(t, "status/in-review", "")
		})
	}
}

// AC-3, AC-7: the next command continues from the kept work, and a later one does not.
func TestResolveConflictsContinuesFromTheKeptWork(t *testing.T) {
	e := newPartialEnv(t, false)
	p := e.stopped()
	e.then(checkoutStep{do: func(t *testing.T, dir string) {
		for f, want := range map[string]string{"a.go": "both a\n", "b.go": "both b\n"} {
			if got, _ := os.ReadFile(filepath.Join(dir, f)); string(got) != want {
				t.Errorf("%s = %q, want %q", f, got, want)
			}
		}
		edits(map[string]string{"c.go": "both c\n"})(t, dir)
	}, res: agent.Result{Text: "c.go: kept both"}})
	report := e.run()
	task := e.runner.tasks[1]
	mustContain(t, "task", task, "the merge conflicts in: `c.go`.", "## The earlier attempt", "The agent's call stalled", "`Bash: go test ./internal/slow`, had not ended", "Already resolved, untested: `a.go`, `b.go`", "Still unresolved: `c.go`")
	mustContain(t, "report", report, "✅ **Merged", "- `a.go`: resolved in the partial merge", "- `c.go`: kept both", "continued from the partial merge", "`"+p.Branch+"`. That branch can be deleted.")
	if got := strings.Fields(gitIn(t, e.origin, "rev-list", "--parents", "-n1", e.headB))[1:]; !slices.Equal(got, []string{e.head, e.base}) {
		t.Errorf("parents = %v, want the head and the base only", got)
	}
	if got := remoteFile(t, e.origin, e.headB, "a.go") + remoteFile(t, e.origin, e.headB, "c.go"); got != "both a\nboth c\n" {
		t.Errorf("pushed %q", got)
	}

	e.commit(e.baseB, map[string]string{"a.go": "base again\n"})
	e.then(resolves(map[string]string{"a.go": "both again\n"}))
	report = e.run()
	mustContain(t, "later report", report, "✅ **Merged", "did not continue from", "already contains")
	lacks(t, "later task", e.runner.tasks[2], "The earlier attempt", "slow")
}

// AC-4: the automatic run for a new tip of the base continues from the kept work.
func TestTheAutomaticRunContinuesFromTheKeptWork(t *testing.T) {
	e := newPartialEnv(t, true)
	e.then(stalls(map[string]string{"a.go": "both a\n", "b.go": "both b\n"}))
	e.auto(t)
	p := e.record()
	e.auto(t) // the same tip: no second run
	if len(e.runner.tasks) != 1 || p.SHA == "" {
		t.Fatalf("%d runs, record %+v", len(e.runner.tasks), p)
	}
	base := e.commit(e.baseB, map[string]string{"new.go": "new\n"})
	if _, err := e.mem.CommitToBranch(context.Background(), autoParent, "moves", map[string]string{"new.go": "new\n"}, nil); err != nil {
		t.Fatal(err)
	}
	e.then(resolves(map[string]string{"c.go": "both c\n"}))
	e.auto(t)
	if len(e.runner.tasks) != 2 {
		t.Fatalf("%d runs, want 2", len(e.runner.tasks))
	}
	mustContain(t, "task", e.runner.tasks[1], "the merge conflicts in: `c.go`.", "The agent's call stalled")
	if got := remoteFile(t, e.origin, e.headB, "a.go") + remoteFile(t, e.origin, e.headB, "new.go"); got != "both a\nnew\n" {
		t.Errorf("pushed %q", got)
	}
	if got := strings.Fields(gitIn(t, e.origin, "rev-list", "--parents", "-n1", e.headB))[2]; got != base {
		t.Errorf("merged %s, want the new base %s", got, base)
	}
}

// AC-5: a new change of the base in a resolved file goes to the agent too.
func TestANewConflictInAResolvedFileGoesToTheAgent(t *testing.T) {
	e := newPartialEnv(t, false)
	e.stopped()
	e.commit(e.baseB, map[string]string{"a.go": "base again\n"})
	e.then(resolves(map[string]string{"a.go": "a\n", "c.go": "c\n"}))
	mustContain(t, "report", e.run(), "✅ **Merged")
	mustContain(t, "task", e.runner.tasks[1], "the merge conflicts in: `a.go`, `c.go`.", "Already resolved, untested: `b.go`")
}

// AC-6: a continued run that leaves a marker, or a failing check, pushes nothing to the branch.
func TestAContinuedRunThatFailsLeavesTheBranch(t *testing.T) {
	for name, tt := range map[string]struct {
		files map[string]string
		fails int
		want  string
	}{
		"a marker left":   {nil, 0, "are not resolved after 2 attempts"},
		"a failing check": {map[string]string{"c.go": "c\n"}, 2, "still fails after 2 attempts"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newPartialEnv(t, false)
			p := e.stopped()
			e.svc.States.Checks = checksFailing(tt.fails)
			e.then(resolves(tt.files), resolves(nil))
			report := e.run()
			mustContain(t, "report", report, tt.want, "continued from the partial merge")
			lacks(t, "report", report, "can be deleted")
			if e.tip(e.headB) != e.head || len(e.keptBranches()) != 1 || e.record().SHA != p.SHA {
				t.Errorf("head %s, kept %v", e.tip(e.headB), e.keptBranches())
			}
		})
	}
}

// AC-8, AC-16, AC-17: a run that kept nothing says why, and the next starts from the branch and is told.
func TestAStoppedRunThatKeepsNothingIsStillTold(t *testing.T) {
	some := map[string]string{"a.go": "both a\n"}
	for name, tt := range map[string]struct {
		arrange func(e *partialEnv)
		want    string
	}{
		"no change": {func(e *partialEnv) { e.then(stalls(nil)) }, "It had changed no file"},
		"the push fails": {func(e *partialEnv) {
			hook := filepath.Join(e.origin, "hooks", "pre-receive")
			writeFile(t, hook, "#!/bin/sh\necho no-room >&2\nexit 1\n")
			if err := os.Chmod(hook, 0o755); err != nil {
				t.Fatal(err)
			}
			e.then(stalls(some))
		}, "no-room"},
		"the save is too late": {func(e *partialEnv) {
			clock := withJobDeadline(e.svc)
			e.then(checkoutStep{do: func(t *testing.T, dir string) {
				edits(some)(t, dir)
				clock.t = e.svc.Deadline.Add(saveLimit)
			}, err: errors.New("signal: killed")})
		}, "deadline exceeded"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newPartialEnv(t, false)
			tt.arrange(e)
			report := e.run()
			mustContain(t, "report", report, tt.want, "Still unresolved: ", "`c.go`")
			if p := e.record(); p.Branch != "" || p.SHA != "" || p.Stop == "" || len(e.keptBranches()) != 0 {
				t.Errorf("record = %+v, kept %v", p, e.keptBranches())
			}
			mustContain(t, "log", e.logs.String(), `msg="partial merge not kept"`, "pull=900", "cause=")

			_ = os.Remove(filepath.Join(e.origin, "hooks", "pre-receive"))
			e.svc.Deadline = time.Time{}
			e.then(resolves(map[string]string{"a.go": "a\n", "b.go": "b\n", "c.go": "c\n"}))
			mustContain(t, "next report", e.run(), "✅ **Merged")
			mustContain(t, "task", e.runner.tasks[1], "`a.go`, `b.go`, `c.go`", "## The earlier attempt", e.recordStop(), "Its work is not in the working tree")
		})
	}
}

// recordStop is the sentence of the newest record on what stopped the run.
func (e *partialEnv) recordStop() string { return e.record().Stop }

// A continued run that adds nothing before it is stopped repeats the kept work (TD-9).
func TestAContinuedRunStoppedBeforeAnyChangeKeepsTheEarlierWork(t *testing.T) {
	e := newPartialEnv(t, false)
	p := e.stopped()
	e.then(checkoutStep{err: &agent.TimeoutError{Agent: "implementer", Timeout: 40 * time.Minute}})
	mustContain(t, "report", e.run(), "no new work to keep", "`"+p.Branch+"` stands", "Still unresolved: `c.go`")
	got := e.record()
	if got.SHA != p.SHA || got.Branch != p.Branch || got.Cause != string(usage.CauseTimeout) || len(e.keptBranches()) != 1 {
		t.Errorf("record = %+v, kept %v", got, e.keptBranches())
	}
}

// AC-9, AC-19: kept work that git's history rules out is not used, and the report says so.
func TestKeptWorkThatCannotBeUsed(t *testing.T) {
	all := map[string]string{"a.go": "a\n", "b.go": "b\n", "c.go": "c\n"}
	for name, tt := range map[string]struct {
		then func(e *partialEnv, p partialRecord)
		want string
		told bool
	}{
		"the kept branch is deleted": {func(e *partialEnv, p partialRecord) {
			gitIn(e.t, e.seed, "push", "--quiet", "origin", ":"+p.Branch)
		}, "no longer exists", true},
		"the base was merged by hand, then moved": {func(e *partialEnv, _ partialRecord) {
			e.mergeByHand()
			e.commit(e.baseB, map[string]string{"a.go": "a2\n", "b.go": "b2\n", "c.go": "c2\n"})
		}, "already contains", false},
		"the branch was rebased": {func(e *partialEnv, _ partialRecord) {
			gitIn(e.t, e.seed, "checkout", "--quiet", "-B", "again", e.head+"^")
			edits(map[string]string{"a.go": "r\n", "b.go": "r\n", "c.go": "r\n"})(e.t, e.seed)
			gitIn(e.t, e.seed, "commit", "--quiet", "-am", "rebased")
			gitIn(e.t, e.seed, "push", "--quiet", "--force", "origin", "again:"+e.headB)
		}, "no longer contains", true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newPartialEnv(t, false)
			p := e.stopped()
			tt.then(e, p)
			e.then(resolves(all))
			mustContain(t, "report", e.run(), "✅ **Merged", "did not continue from the partial merge that an earlier run kept on the branch `"+p.Branch+"`", tt.want)
			mustContain(t, "task", e.runner.tasks[1], "the merge conflicts in: `a.go`, `b.go`, `c.go`.")
			if got := strings.Contains(e.runner.tasks[1], "The agent's call stalled"); got != tt.told {
				t.Errorf("the task tells the earlier stop: %t, want %t", got, tt.told)
			}
		})
	}
}

// mergeByHand has a person merge the base into the pull request's branch.
func (e *partialEnv) mergeByHand() {
	e.t.Helper()
	gitIn(e.t, e.seed, "fetch", "--quiet", "origin")
	gitIn(e.t, e.seed, "checkout", "--quiet", "-B", e.headB, "origin/"+e.headB)
	gitIn(e.t, e.seed, "merge", "--quiet", "-s", "ours", "-m", "by hand", "origin/"+e.baseB)
	gitIn(e.t, e.seed, "push", "--quiet", "origin", e.headB)
}

// AC-10, EC-4: a branch brought up to date by hand, or a base that no longer conflicts, needs no agent.
func TestKeptWorkIsNotNeededWithoutAConflict(t *testing.T) {
	t.Run("up to date", func(t *testing.T) {
		e := newPartialEnv(t, false)
		e.stopped()
		e.mergeByHand()
		mustContain(t, "report", e.run(), "it is up to date, and nothing was pushed")
		if len(e.runner.tasks) != 1 {
			t.Errorf("%d agent runs, want none after the first", len(e.runner.tasks))
		}
	})
	t.Run("a clean merge", func(t *testing.T) {
		e := newPartialEnv(t, false)
		p := e.stopped()
		e.commit(e.baseB, map[string]string{"a.go": "head\n", "b.go": "head\n", "c.go": "head\n"})
		mustContain(t, "report", e.run(), "without conflicts and with no agent run", "`"+p.Branch+"` was not needed. That branch can be deleted.")
		if len(e.runner.tasks) != 1 {
			t.Errorf("%d agent runs, want none after the first", len(e.runner.tasks))
		}
	})
}

// AC-11: after two stops, the third run continues from the second one's branch.
func TestTheNewestKeptWorkCounts(t *testing.T) {
	e := newPartialEnv(t, false)
	e.then(stalls(map[string]string{"a.go": "both a\n"}))
	e.run()
	first := e.record()
	e.then(stalls(map[string]string{"b.go": "both b\n"}))
	e.run()
	second := e.record()
	if second.Branch == first.Branch || len(e.keptBranches()) != 2 || !slices.Equal(second.Unresolved, []string{"c.go"}) {
		t.Fatalf("first %+v\nsecond %+v\nkept %v", first, second, e.keptBranches())
	}
	e.then(resolves(map[string]string{"c.go": "both c\n"}))
	mustContain(t, "report", e.run(), "✅ **Merged", "`"+second.Branch+"`")
	if got := remoteFile(t, e.origin, e.headB, "a.go") + remoteFile(t, e.origin, e.headB, "b.go"); got != "both a\nboth b\n" {
		t.Errorf("pushed %q", got)
	}
}

// AC-12, EC-7: a paused or lost run, or an agent that committed, keeps nothing, whatever stopped it.
func TestNothingIsKeptOfAPausedOrLostRun(t *testing.T) {
	for name, stop := range map[string]func(t *testing.T, e *partialEnv, dir string){
		"paused": func(t *testing.T, e *partialEnv, _ string) { addLabel(t, e.mem, 5, labelPaused) },
		"marked lost": func(t *testing.T, e *partialEnv, _ string) {
			cs := mustComments(t, e.mem, 5)
			if err := e.mem.EditComment(context.Background(), cs[len(cs)-1].ID, "Lost.\n\n<!-- ai-harness:lost run=1 -->"); err != nil {
				t.Fatal(err)
			}
		},
		"the agent changed the git state": func(t *testing.T, _ *partialEnv, dir string) {
			gitIn(t, dir, "commit", "--quiet", "-am", "mine")
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newPartialEnv(t, false)
			step := stalls(map[string]string{"a.go": "both a\n"})
			write := step.do
			step.do = func(t *testing.T, dir string) { write(t, dir); stop(t, e, dir) }
			e.then(step)
			e.command(t, 5, "")
			if p := e.svc.latestPartial(mustComments(t, e.mem, 5), e.pr); p != nil || len(e.keptBranches()) != 0 || e.tip(e.headB) != e.head {
				t.Errorf("record %+v, kept %v", p, e.keptBranches())
			}
		})
	}
}

// AC-13: a pull request linked to no ticket holds the record, and its next run continues from it.
func TestAPullRequestOfItsOwnContinuesFromItsKeptWork(t *testing.T) {
	e := newPartialEnv(t, false)
	pull := e.ownPull(t)
	gitIn(t, e.seed, "push", "--quiet", "origin", e.head+":refs/heads/docs/x")
	e.then(stalls(map[string]string{"a.go": "both a\n", "b.go": "both b\n"}), resolves(map[string]string{"c.go": "both c\n"}))
	first := e.replies(pull, e.command(t, pull, ""))
	second := e.replies(pull, e.command(t, pull, ""))
	if len(first) != 1 || len(second) != 1 {
		t.Fatalf("replies %q, %q", first, second)
	}
	mustContain(t, "first report", first[0], "kept on the branch `docs/x-kept-", "ai-harness:partial-merge")
	mustContain(t, "second report", second[0], "✅ **Merged", "continued from the partial merge")
	mustContain(t, "task", e.runner.tasks[1], "the merge conflicts in: `c.go`.")
	if got := remoteFile(t, e.origin, "docs/x", "a.go"); got != "both a\n" {
		t.Errorf("a.go = %q", got)
	}
}

// AC-14: the agent's CI change is not on the kept branch, and the report hands it over.
func TestAKeptPartialMergeHoldsNoCIChange(t *testing.T) {
	const ci = ".gitea/workflows/ci.yaml"
	e := newPartialEnv(t, false)
	e.then(stalls(map[string]string{"a.go": "both a\n", ci: "on: agent\n"}))
	report := e.run()
	if got := remoteFile(t, e.origin, e.record().Branch, ci); got != "on: push\n" {
		t.Errorf("the kept branch holds %q", got)
	}
	mustContain(t, "report", report, "### CI changes for you to apply", "+on: agent", "/ai apply-ci ")

	only := newPartialEnv(t, false)
	only.then(stalls(map[string]string{ci: "on: agent\n"}))
	mustContain(t, "report of CI changes only", only.run(), "changed only CI files", "+on: agent")
	if kept := only.keptBranches(); len(kept) != 0 {
		t.Errorf("kept %v", kept)
	}
}

// AC-15, NFR-2: only the engine's own record counts, after the reply marker, for the pull request.
func TestOnlyTheEnginesPartialRecordCounts(t *testing.T) {
	_, svc := setup(t, nil)
	pr := forge.PullRequest{Number: 900, Head: "ai/5-x"}
	rec := func(change func(p *partialRecord)) string {
		p := partialRecord{V: 1, Pull: 900, Head: shaA, Base: shaA, Stop: "x", Branch: "ai/5-x-kept-abc", SHA: shaA}
		change(&p)
		line, err := p.line()
		if err != nil {
			t.Fatal(err)
		}
		return line
	}
	same := func(*partialRecord) {}
	mark := "text\n\n" + Marker(7) + "\n"
	for name, tt := range map[string]struct {
		author, body string
		want         bool
	}{
		"the engine's":                 {"ai-bot", mark + rec(same), true},
		"an automatic run's":           {"ai-bot", "text\n\n" + autoTrigger{pull: 900, base: "main", tip: shaA}.record() + "\n" + rec(same), true},
		"a person's copy":              {"dev", mark + rec(same), false},
		"before the marker":            {"ai-bot", rec(same) + "\n" + mark, false},
		"no marker":                    {"ai-bot", rec(same), false},
		"another pull request":         {"ai-bot", mark + rec(func(p *partialRecord) { p.Pull = 901 }), false},
		"another version":              {"ai-bot", mark + rec(func(p *partialRecord) { p.V = 2 }), false},
		"a branch that is not kept":    {"ai-bot", mark + rec(func(p *partialRecord) { p.Branch = "main" }), false},
		"a hash that is none":          {"ai-bot", mark + rec(func(p *partialRecord) { p.SHA = "HEAD" }), false},
		"nothing kept":                 {"ai-bot", mark + rec(func(p *partialRecord) { p.Branch, p.SHA = "", "" }), true},
		"JSON that cannot be read":     {"ai-bot", mark + "<!-- ai-harness:partial-merge {x} -->", false},
		"a text that closes a comment": {"ai-bot", mark + rec(func(p *partialRecord) { p.Tool = "Bash: echo '-->'" }), true},
	} {
		t.Run(name, func(t *testing.T) {
			if got := svc.latestPartial([]forge.Comment{{ID: 1, Author: tt.author, Body: tt.body}}, pr); (got != nil) != tt.want {
				t.Errorf("record = %+v, want one: %t", got, tt.want)
			}
		})
	}
	if got := neutralise(rec(same)); partialRe.MatchString(got) {
		t.Errorf("neutralise = %q", got)
	}
}

// AC-20, EC-10: with every conflict resolved, the checks run before the push even when nothing changes.
func TestAResolvedKeptMergeIsCheckedBeforeThePush(t *testing.T) {
	for name, fails := range map[string]int{"the checks pass": 0, "the checks fail": 2} {
		t.Run(name, func(t *testing.T) {
			e := newPartialEnv(t, false)
			e.then(stalls(map[string]string{"a.go": "a\n", "b.go": "b\n", "c.go": "c\n"}))
			mustContain(t, "first report", e.run(), "No conflict is left unresolved in it.")
			ran, inner := 0, checksFailing(fails)
			e.svc.States.Checks = func(ctx context.Context, dir, c string) (string, error) { ran++; return inner(ctx, dir, c) }
			e.then(resolves(nil), resolves(nil))
			report := e.run()
			mustContain(t, "task", e.runner.tasks[1], "the conflicts are resolved but untested", "Already resolved, untested: `a.go`, `b.go`, `c.go`")
			if pushed := e.tip(e.headB) != e.head; ran == 0 || pushed != (fails == 0) {
				t.Errorf("%d check runs, pushed %t:\n%s", ran, pushed, report)
			}
		})
	}
}

// AC-21, EC-11: a conflict git left without markers stays unresolved until a call has ended by itself,
// over a second stop too.
func TestAConflictWithoutMarkersStaysUnresolved(t *testing.T) {
	e := newPartialEnv(t, false)
	e.commit(e.baseB, map[string]string{"doomed.go": ""})
	e.then(stalls(map[string]string{"a.go": "a\n", "b.go": "b\n"}))
	mustContain(t, "report", e.run(), "Still unresolved: `c.go`, `doomed.go`.")
	e.then(stalls(map[string]string{"c.go": "c\n"}))
	mustContain(t, "second report", e.run(), "Still unresolved: `doomed.go`.")
	mustContain(t, "task", e.runner.tasks[1], "the merge conflicts in: `c.go`, `doomed.go`.", "Git left no marker in `doomed.go`")
	e.then(resolves(map[string]string{"doomed.go": ""}))
	mustContain(t, "last report", e.run(), "✅ **Merged")
	mustContain(t, "last task", e.runner.tasks[2], "the merge conflicts in: `doomed.go`.")
	if files := remoteFiles(t, e.origin, e.headB); slices.Contains(files, "doomed.go") {
		t.Errorf("pushed %v", files)
	}
}

// A time limit that stops the resolution of a moved branch leaves the record of the merge push kept.
func TestAMergeKeptBecauseTheBranchMovedIsContinued(t *testing.T) {
	e := newPartialEnv(t, false)
	all := map[string]string{"a.go": "a\n", "b.go": "b\n", "c.go": "c\n"}
	e.then(checkoutStep{do: func(t *testing.T, dir string) {
		edits(all)(t, dir)
		e.commit(e.headB, map[string]string{"c.go": "moved\n"})
	}, res: agent.Result{Text: "Done."}}, stalls(nil))
	report := e.run()
	p := e.record()
	mustContain(t, "report", report, "kept on the branch `"+p.Branch+"`", "again to continue from it", "**untested**", "`Bash: go test ./internal/slow`")
	mustContain(t, "log", e.logs.String(), `msg="partial merge kept"`, "cause=stalled pull=900 branch="+p.Branch)
	if p.SHA != e.tip(p.Branch) || p.Head != e.head || p.Base != e.base {
		t.Errorf("record = %+v", p)
	}
	e.then(resolves(map[string]string{"c.go": "moved and both\n"}))
	mustContain(t, "next report", e.run(), "✅ **Merged", "continued from")
	mustContain(t, "task", e.runner.tasks[2], "the merge conflicts in: `c.go`.")
	got := map[string]string{}
	for f := range maps.Keys(all) {
		got[f] = remoteFile(t, e.origin, e.headB, f)
	}
	if want := map[string]string{"a.go": "a\n", "b.go": "b\n", "c.go": "moved and both\n"}; !maps.Equal(got, want) {
		t.Errorf("pushed %v", got)
	}
}
