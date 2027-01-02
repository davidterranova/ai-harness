package dispatch

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// play is what one run of a project check does.
type play struct {
	takes time.Duration
	out   string
	err   error
}

// plays scripts the runs of the project checks in their order, every later one passing at once, and returns
// the commands that ran.
func (e *reserveEnv) plays(runs ...play) *[]string {
	ran := &[]string{}
	e.svc.States.Checks = func(_ context.Context, _, command string) (string, error) {
		*ran = append(*ran, command)
		if len(*ran) > len(runs) {
			return "ok", nil
		}
		p := runs[len(*ran)-1]
		e.clock.t = e.clock.t.Add(p.takes)
		return p.out, p.err
	}
	return ran
}

// theFilesChange makes every look at the files of the change see other files.
func (e *reserveEnv) theFilesChange() {
	n := 0
	e.work.workTree = func() (string, error) { n++; return strings.Repeat("x", n), nil }
}

// #845 TD-1, TD-2, NFR-1, NFR-4: the rule, with its limits of time, the orders of the runs and its log.
func TestTheRuleOfAFailedCheck(t *testing.T) {
	const m = time.Minute
	cut := &jobDeadlineError{}
	fails := func(takes time.Duration, out string) play { return play{takes, out, errCheck} }
	passes := func(takes time.Duration) play { return play{takes, "ok", nil} }
	same := []string{"t"}
	tests := []struct {
		name      string
		checks    string // one letter each
		left      time.Duration
		none      bool // no job deadline
		margin    time.Duration
		all, late bool
		trees     []string // the files at each look; the last one repeats, "!" cannot be read
		runs      []play
		ran       string
		want      []string // each check's result in words, then "|" and the output it keeps
		step      time.Duration
		longest   time.Duration
		cut       bool
		log       []string
	}{
		{name: "a check that passes runs once", checks: "a", left: 10 * m, runs: []play{passes(m)}, ran: "a", want: []string{"passed|"}, step: m, longest: m},
		{name: "EC-4: a second failure keeps the second output", checks: "ab", left: 10 * m, runs: []play{fails(m, "first"), fails(2*m, "second")}, ran: "aa",
			want: []string{"failed|second", "not completed|"}, step: m, longest: 2 * m,
			log: []string{"level=WARN", `msg="project check settled"`, "check=a", "first_run=1m0s", "second_run=2m0s", "result=failed_again", `error="exit status 1"`}},
		{name: "FR-4: a second run that passes lets the pass go on", checks: "ab", left: 10 * m, runs: []play{fails(m, "first"), passes(3 * m), passes(m)}, ran: "aab",
			want: []string{"passed, unstable|first", "passed|"}, step: 2 * m, longest: 3 * m,
			log: []string{"check=a", "first_run=1m0s", "second_run=3m0s", "result=unstable"}},
		{name: "FR-2: exactly the time of the first run is left", checks: "a", left: 6 * m, runs: []play{fails(3*m, "first"), passes(m)}, ran: "aa",
			want: []string{"passed, unstable|first"}, step: 3 * m, longest: 3 * m},
		{name: "FR-2: a second less than that", checks: "a", left: 6*m - time.Second, runs: []play{fails(3*m, "first")}, ran: "a",
			want: []string{"failed, not confirmed (" + nextactions.UnconfirmedReason(nextactions.UnconfirmedNoTime) + ")|first"}, step: 3 * m, longest: 3 * m,
			log: []string{"check=a", "first_run=3m0s", "result=not_confirmed", "reason=no_time"}},
		{name: "FR-13: exactly the margin is left after it", checks: "a", left: 11 * m, margin: 5 * m, runs: []play{fails(3*m, "first"), passes(m)}, ran: "aa",
			want: []string{"passed, unstable|first"}, step: 3 * m, longest: 3 * m},
		{name: "FR-13: a second less than the margin", checks: "a", left: 11*m - time.Second, margin: 5 * m, runs: []play{fails(3*m, "first")}, ran: "a",
			want: []string{"failed, not confirmed (" + nextactions.UnconfirmedReason(nextactions.UnconfirmedNoTime) + ")|first"}, step: 3 * m, longest: 3 * m},
		{name: "no time left at all, after a run of no time", checks: "a", left: 0, runs: []play{fails(0, "first")}, ran: "a",
			want: []string{"failed, not confirmed (" + nextactions.UnconfirmedReason(nextactions.UnconfirmedNoTime) + ")|first"}},
		{name: "FR-2: without a job deadline", checks: "a", none: true, margin: 5 * m, runs: []play{fails(9*time.Hour, "first"), passes(m)}, ran: "aa",
			want: []string{"passed, unstable|first"}, step: 9 * time.Hour, longest: 9 * time.Hour},
		{name: "EC-1: the deadline cuts the second run", checks: "ab", left: 4 * m, runs: []play{fails(m, "first"), {3 * m, "half", cut}}, ran: "aa",
			want: []string{"failed, not confirmed (" + nextactions.UnconfirmedReason(nextactions.UnconfirmedCut) + ")|first", "not completed|"}, step: m, longest: 3 * m,
			log: []string{"second_run=3m0s", "result=not_confirmed", "reason=cut"}},
		{name: "the deadline cuts the first run", checks: "abc", left: 4 * m, runs: []play{passes(m), {3 * m, "half", cut}}, ran: "ab", cut: true,
			want: []string{"passed|", "not completed|", "not completed|"}, step: 4 * m, longest: m},
		{name: "EC-3: the files changed", checks: "a", left: 10 * m, trees: []string{"t", "u"}, runs: []play{fails(m, "first")}, ran: "a",
			want: []string{"failed, not confirmed (" + nextactions.UnconfirmedReason(nextactions.UnconfirmedChanged) + ")|first"}, step: m, longest: m,
			log: []string{"first_run=1m0s", "result=not_confirmed", "reason=files_changed"}},
		{name: "TD-2: the files cannot be read before the first run", checks: "a", left: 10 * m, trees: []string{"!", "t"}, runs: []play{fails(m, "first")}, ran: "a",
			want: []string{"failed, not confirmed (" + nextactions.UnconfirmedReason(nextactions.UnconfirmedUnread) + ")|first"}, step: m, longest: m,
			log: []string{"reason=files_unreadable", `error="no index"`}},
		{name: "TD-2: the files cannot be read before the second", checks: "a", left: 10 * m, trees: []string{"t", "!"}, runs: []play{fails(m, "first")}, ran: "a",
			want: []string{"failed, not confirmed (" + nextactions.UnconfirmedReason(nextactions.UnconfirmedUnread) + ")|first"}, step: m, longest: m},
		{name: "a failure on files that cannot be read does not stop a check that passes", checks: "a", left: 10 * m, trees: []string{"!"}, runs: []play{passes(m)}, ran: "a",
			want: []string{"passed|"}, step: m, longest: m},
		{name: "all goes on past a failed check, each second run at once", checks: "abc", left: 30 * m, all: true, runs: []play{fails(m, "a1"), fails(m, "a2"), fails(m, "b1"), passes(m)}, ran: "aabbc",
			want: []string{"failed|a2", "passed, unstable|b1", "passed|"}, step: 2 * m, longest: m},
		{name: "FR-16: late runs every check before any second run", checks: "abc", left: 30 * m, all: true, late: true,
			runs: []play{fails(m, "a1"), fails(m, "b1"), passes(m), passes(m), fails(m, "b2")}, ran: "abcab",
			want: []string{"passed, unstable|a1", "failed|b2", "passed|"}, step: 3 * m, longest: m},
		{name: "FR-16: the deadline cuts a first run after a failed check", checks: "ab", left: 2 * m, all: true, late: true, cut: true,
			runs: []play{fails(m, "a1"), {m, "", cut}}, ran: "ab",
			want: []string{"failed, not confirmed (" + nextactions.UnconfirmedReason(nextactions.UnconfirmedNoTime) + ")|a1", "not completed|"}, step: 2 * m, longest: m},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var (
				clock = &jobClock{t: jobStart}
				logs  bytes.Buffer
				ran   string
				looks int
			)
			trees := tt.trees
			if trees == nil {
				trees = same
			}
			rule := checkRule{
				run: func(_ context.Context, command string) (string, error) {
					ran += command
					if len(ran) > len(tt.runs) {
						return "ok", nil
					}
					p := tt.runs[len(ran)-1]
					clock.t = clock.t.Add(p.takes)
					return p.out, p.err
				},
				tree: func(context.Context) (string, error) {
					looks++
					tree := trees[min(looks, len(trees))-1]
					if tree == "!" {
						return "", errors.New("no index")
					}
					return tree, nil
				},
				left: func() (time.Duration, bool) { return jobStart.Add(tt.left).Sub(clock.t), !tt.none },
				now:  clock.now, margin: tt.margin, all: tt.all, late: tt.late, log: slog.New(slog.NewTextHandler(&logs, nil)),
			}
			outcomes, times, err := rule.settle(context.Background(), strings.Split(tt.checks, ""))
			if ran != tt.ran {
				t.Errorf("the checks ran as %q, want %q", ran, tt.ran)
			}
			var got []string
			settled := 0
			for _, o := range outcomes {
				got = append(got, o.Text()+"|"+o.out)
				if o.err != nil {
					settled++
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("outcomes\n%q, want\n%q", got, tt.want)
			}
			if times.step != tt.step || times.longest != tt.longest {
				t.Errorf("step %s, longest %s; want %s and %s", times.step, times.longest, tt.step, tt.longest)
			}
			if (err != nil) != tt.cut {
				t.Errorf("error %v, want one %t", err, tt.cut)
			}
			if n := strings.Count(logs.String(), "project check settled"); n != settled {
				t.Errorf("%d log entries, want one for each of the %d failed checks:\n%s", n, settled, &logs)
			}
			mustContain(t, "log", logs.String(), tt.log...)
		})
	}
}

// #845 AC-1, FR-1, FR-4, FR-5, FR-8, NFR-4, #846 AC-2, FR-6: a check that fails once then passes costs no
// attempt, and the closing comment and the new pull request's description name it, with its output.
func TestACheckThatPassesTheSecondTimeIsDelivered(t *testing.T) {
	e := newReserveEnv(t, []string{"a"})
	ran := e.plays(play{time.Minute, "--- FAIL: TestFlaky", errCheck}, play{2 * time.Minute, "ok", nil})
	report := e.run(t, finished(implementerReport, sess1, 3, 1))
	if len(e.runner.reqs) != 1 || len(e.mem.Pulls) != 1 || !slices.Equal(*ran, []string{"a", "a"}) {
		t.Fatalf("%d calls, %d pull requests, ran %v; want the change delivered after one call:\n%s", len(e.runner.reqs), len(e.mem.Pulls), *ran, report)
	}
	mustContain(t, "report", report, "⚠️ **Unstable checks.**", "- `a`\n\n```\n--- FAIL: TestFlaky\nexit status 1\n```")
	pr := e.mem.Pulls[0]
	mustContain(t, "pull request", pr.Body, "⚠️ **Unstable checks.**", "- `a`\n\n```\n--- FAIL: TestFlaky\nexit status 1\n```\n\n---\nOpened by")
	lacks(t, "pull request", pr.Body, "required a fix", "shortened")
	if n := len(e.mem.Comments[pr.Number]); n != 0 {
		t.Errorf("%d comments on the new pull request, want none", n)
	}
	lacks(t, "commit message", e.work.commits[0], "TestFlaky", "Unstable checks", "required a fix")
	mustContain(t, "log", e.logs.String(), `msg="project check settled" issue=4 agent=implementer check=a first_run=1m0s second_run=2m0s result=unstable`)
}

// #845 AC-5, FR-3, FR-8: a check that fails twice costs one attempt, and the agent gets the second output.
func TestACheckThatFailsTwiceIsSentBackWithTheSecondOutput(t *testing.T) {
	e := newReserveEnv(t, []string{"a"})
	e.plays(play{0, "the first output", errCheck}, play{0, "the second output", errCheck}, play{0, "attempt 2, first", errCheck}, play{0, "attempt 2, second", errCheck})
	report := e.run(t, finished(implementerReport, sess1, 3, 1), finished(implementerReport, sess1, 3, 1))
	if len(e.runner.reqs) != 2 {
		t.Fatalf("%d calls, want one follow-up:\n%s", len(e.runner.reqs), report)
	}
	mustContain(t, "follow-up", e.runner.reqs[1].Task, "The project check `a` failed", "the second output")
	lacks(t, "follow-up", e.runner.reqs[1].Task, "the first output", "not confirmed")
	mustContain(t, "report", report, "the check `a` still fails after 2 attempts", "attempt 2, second")
	lacks(t, "report", report, "attempt 2, first", "not confirmed")
}

// #845 AC-6, AC-7, FR-7, EC-1: a failure that no second run settles ends a run with no time left for a further
// call, and the closing comment says that it is not confirmed and why.
func TestAFailureNotConfirmedForLackOfTime(t *testing.T) {
	for name, tt := range map[string]struct {
		left time.Duration // when the checks start
		runs []play
		ran  int
		why  string
	}{
		"AC-6: 4 minutes, with 3 left":               {7 * time.Minute, []play{{4 * time.Minute, "FAIL", errCheck}}, 1, nextactions.UnconfirmedNoTime},
		"AC-7: the deadline cuts the second attempt": {5 * time.Minute, []play{{time.Minute, "FAIL", errCheck}, {10 * time.Minute, "", errors.New("signal: killed")}}, 2, nextactions.UnconfirmedCut},
	} {
		t.Run(name, func(t *testing.T) {
			e := newReserveEnv(t, []string{"a"})
			ran := e.plays(tt.runs...)
			report := e.run(t, ending(finished(implementerReport, sess1, 3, 1), e.left(tt.left)))
			if len(*ran) != tt.ran || len(e.runner.reqs) != 1 {
				t.Errorf("%d runs of the check and %d calls, want %d and 1", len(*ran), len(e.runner.reqs), tt.ran)
			}
			reason := nextactions.UnconfirmedReason(tt.why)
			mustContain(t, "report", report, "**Failures that were not confirmed.**", "- `a`: "+reason)
			mustContain(t, "statement", e.mem.Pulls[0].Body, "❌ `a`: failed, not confirmed ("+reason+")")
			failedInProgress(t, e.mem)
		})
	}
}

// #845 AC-8, AC-9, FR-7, EC-3, EC-8: a failure that is not confirmed goes to the agent as one, which is told
// so, and ends the run at the last attempt.
func TestAFailureNotConfirmedIsHandledAsAFailure(t *testing.T) {
	e := newReserveEnv(t, []string{"a"})
	e.theFilesChange()
	ran := e.plays(play{0, "one", errCheck}, play{0, "two", errCheck})
	report := e.run(t, finished(implementerReport, sess1, 3, 1), finished(implementerReport, sess1, 3, 1))
	if len(*ran) != 2 || len(e.runner.reqs) != 2 {
		t.Fatalf("%d runs of the check and %d calls, want 2 and 2:\n%s", len(*ran), len(e.runner.reqs), report)
	}
	reason := nextactions.UnconfirmedReason(nextactions.UnconfirmedChanged)
	mustContain(t, "follow-up", e.runner.reqs[1].Task, "one", "This failure was not confirmed by a second run: "+reason+".")
	mustContain(t, "report", report, "the check `a` still fails after 2 attempts (this failure was not confirmed: "+reason+")", "- `a`: "+reason)
	failedInProgress(t, e.mem)
}

// #845 AC-10, EC-3: with a real repository, a check that rewrites a tracked file has no second run; one that
// writes an ignored file has.
func TestTheFilesOfACheckAreComparedInARealRepository(t *testing.T) {
	for file, want := range map[string]string{
		"a.go":      "failed, not confirmed (" + nextactions.UnconfirmedReason(nextactions.UnconfirmedChanged) + ")",
		"new.go":    "failed, not confirmed (" + nextactions.UnconfirmedReason(nextactions.UnconfirmedChanged) + ")",
		"cache.log": "passed, unstable",
	} {
		t.Run(file, func(t *testing.T) {
			e := newReserveEnv(t, []string{"a"})
			repo, _ := realCheckout(t)
			e.svc.States.Work = repo
			ran := 0
			e.svc.States.Checks = func(context.Context, string, string) (string, error) {
				if ran++; ran > 1 {
					return "ok", nil
				}
				writeFile(t, filepath.Join(repo.Dir, file), "package rewritten\n")
				return "FAIL", errCheck
			}
			outcomes, _, err := e.svc.runPass(context.Background(), checkPass{issue: 4, agent: "implementer"})
			if err != nil || len(outcomes) != 1 || outcomes[0].Text() != want {
				t.Errorf("outcomes %+v, %v; want %q", outcomes, err, want)
			}
		})
	}
}

// #845 AC-11, EC-7: a check stopped at its own time limit has failed, and runs again when the time allows.
func TestACheckAtItsTimeLimitRunsAgain(t *testing.T) {
	e := newReserveEnv(t, []string{"a"})
	ran := e.plays(play{15 * time.Minute, "", errors.New("timed out after 15m0s")})
	report := e.run(t, ending(finished(implementerReport, sess1, 3, 1), e.left(35*time.Minute)))
	if len(*ran) != 2 || len(e.runner.reqs) != 1 || len(e.mem.Pulls) != 1 {
		t.Errorf("%d runs of the check, %d calls; want a second run that passes:\n%s", len(*ran), len(e.runner.reqs), report)
	}
	mustContain(t, "report", report, "Unstable checks", "timed out after 15m0s")
}

// #845 AC-12, FR-9: the time kept is the longest step without its second runs, and the longest single check.
func TestTheReserveKeepsTimeForASecondRun(t *testing.T) {
	e := newReserveEnv(t, []string{"a", "b"})
	e.plays(play{2 * time.Minute, "", nil}, play{4 * time.Minute, "FAIL", errCheck}, play{4 * time.Minute, "", nil})
	e.run(t, ending(finished("Done.", sess1, 3, 1), e.left(40*time.Minute)), finished(implementerReport, sess1, 3, 1))
	if got := e.before(t, 1); got != 10*time.Minute {
		t.Errorf("the next call ends %s before the job deadline, want 10m", got)
	}
}

// #845 AC-19, AC-27, FR-13: the reviewer gets what the second runs showed, and a second run that would not
// leave the reviewer its time does not start. The posted review says nothing of it; the run's comment does.
func TestTheReviewerIsToldOfUnstableAndUnconfirmedChecks(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: x (#4)\n\nx"}, {Text: "Fine.\nVERDICT: approve"}}}
	mem, svc, _ := reviewSetup(t, runner)
	_, _ = svc.RunState(ctx, 4) // implementer → In Review, checks not configured yet
	svc.States.Project.Checks = []string{"a", "b"}
	e := &reserveEnv{mem: mem, svc: svc, clock: withJobDeadline(svc)}
	e.left(24 * time.Minute)()
	// b fails after 10 minutes with 12 left.
	ran := e.plays(play{time.Minute, "flaky ``` output", errCheck}, play{time.Minute, "ok", nil}, play{10 * time.Minute, "slow output", errCheck})
	if ok, err := svc.RunState(ctx, 4); err != nil || !ok || len(runner.tasks) != 2 {
		t.Fatalf("reviewer: %t %v, %d calls", ok, err, len(runner.tasks))
	}
	if !slices.Equal(*ran, []string{"a", "a", "b"}) {
		t.Errorf("ran %v, want no second run of b", *ran)
	}
	reason := nextactions.UnconfirmedReason(nextactions.UnconfirmedNoTime)
	mustContain(t, "task", runner.tasks[1],
		"- `a`: **passed, unstable**.", "this is no blocking finding by itself", "````\nflaky ``` output\n````",
		"- `b`: **failed, not confirmed**: "+reason, "slow output")
	mustContain(t, "report", lastReport(mem, 4), "Unstable checks", "- `b`: "+reason)
	reviews, err := mem.ListReviews(ctx, mem.Pulls[0].Number)
	if err != nil || len(reviews) != 1 {
		t.Fatalf("%d reviews, %v", len(reviews), err)
	}
	lacks(t, "review", reviews[0].Body, "flaky", "Unstable checks", "not confirmed")
	if got := recordOf(t, reviews[0].Body).UnstableChecks; !slices.Equal(got, []string{"a"}) { // #846 FR-14
		t.Errorf("the record has the unstable checks %q, want a", got)
	}
	if n := len(mem.Comments[mem.Pulls[0].Number]); n != 0 { // #846 TD-8: a review delivers nothing
		t.Errorf("%d comments on the pull request, want none", n)
	}
}

// #845 AC-20, FR-16, TD-12: the work of a stopped run has every check run once before any second run, and its
// statement, its record and the next run's task tell the results apart.
func TestTheChecksOfUnfinishedWorkRunOnceBeforeAnySecondRun(t *testing.T) {
	e := newReserveEnv(t, []string{"a", "b"})
	// 6 minutes: a fails (1), b fails (3), a passes (1), and the minute left is too little for b.
	ran := e.plays(play{time.Minute, "FAIL a", errCheck}, play{3 * time.Minute, "FAIL b", errCheck}, play{time.Minute, "", nil})
	report := e.run(t, timedOut(e.left(6*time.Minute)))
	if !slices.Equal(*ran, []string{"a", "b", "a"}) {
		t.Errorf("ran %v, want both first runs before the second run of a", *ran)
	}
	failed := "failed, not confirmed (" + nextactions.UnconfirmedReason(nextactions.UnconfirmedNoTime) + ")"
	mustContain(t, "statement", e.mem.Pulls[0].Body, "✅ `a`: passed, unstable\n", "❌ `b`: "+failed)
	mustContain(t, "report", report, "Unstable checks", "FAIL a", "Failures that were not confirmed")
	lacks(t, "commit message", e.work.commits[0], "FAIL a", "nstable")
	want := []nextactions.CheckResult{{Command: "a", Result: "passed", Unstable: true}, {Command: "b", Result: "failed", Unconfirmed: "no_time"}}
	if u := keptRecord(t, e.svc, e.mem, 4); u.V != 1 || !slices.Equal(u.Checks, want) {
		t.Errorf("record = %+v, want version 1 with %+v", u, want)
	}
	e.retry(t, nil, finished(wholeReport, sess1, 3, 1))
	mustContain(t, "next task", e.runner.reqs[1].Task, "- `a`: passed, unstable", "- `b`: "+failed)
}
