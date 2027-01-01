package dispatch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

const (
	// logSecret is a text of a log that must get out nowhere (NFR-2).
	logSecret = "s3cr3t-marked-text"
	dockerLog = "2026-12-20T10:42:05.1Z + docker build . # " + logSecret + "\n" +
		"2026-12-20T10:42:06.2Z ERROR: Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running? " + logSecret + "\n" +
		"2026-12-20T10:42:06.3Z " + logSecret + "\n"
	codeLog = "2026-12-20T10:42:05.1Z --- FAIL: TestX (0.00s)\n2026-12-20T10:42:06.2Z FAIL\n"
)

// NFR-4, FR-2: each recognised message has the excerpt of a log that proves it, and gives its cause.
func TestEveryLostMessageHasAnExcerpt(t *testing.T) {
	excerpts := map[string]string{"Cannot connect to the Docker daemon": dockerLog}
	for _, m := range lostMessages {
		if excerpt, ok := excerpts[m.text]; !ok || m.cause == "" || lostCause(excerpt) != m.cause {
			t.Errorf("%q has no excerpt that gives its cause %q", m.text, m.cause)
		}
	}
	for name, log := range map[string]string{"a test failure": codeLog, "an empty log": ""} {
		if cause := lostCause(log); cause != "" {
			t.Errorf("%s: cause %q, want none", name, cause)
		}
	}
}

// logForge counts the logs that are read.
type logForge struct {
	*ciFixForge
	read   []int64
	jobErr error
}

func (f *logForge) JobLog(ctx context.Context, id int64) (string, error) {
	f.read = append(f.read, id)
	return f.ciFixForge.JobLog(ctx, id)
}

func (f *logForge) RunJobs(ctx context.Context, id int64) ([]forge.Job, error) {
	if f.jobErr != nil {
		return nil, f.jobErr
	}
	return f.ciFixForge.RunJobs(ctx, id)
}

// ciLossEnv is rerunEnv on a head that the engine pushed and the reviewer approved, so that a failure on the code
// starts a fix round.
type ciLossEnv struct {
	*rerunEnv
	jobLogs *logForge
}

func newCILossEnv(t *testing.T) *ciLossEnv {
	t.Helper()
	e := &ciLossEnv{rerunEnv: newRerunEnv(t)}
	e.fixable()
	e.jobLogs = &logForge{ciFixForge: e.f}
	e.svc.T = e.jobLogs
	lastSteps(t, e.svc, e.copy.open) // the description has its block, as in a repository at work
	return e
}

// failedRun gives the head sha a run of workflow that failed at end, with one failed job for each log: job i is
// named job<i>, and a log "-" cannot be read.
func failedRun(mem *forge.Memory, id int64, sha, workflow string, end time.Time, logs ...string) {
	mem.SetRun(forge.Run{ID: id, Status: forge.RunCompleted, Conclusion: forge.RunFailure, Commit: sha, Workflow: workflow, URL: fmt.Sprintf("https://git/runs/%d", id)})
	jobs := []forge.Job{{ID: id*10 + 9, RunID: id, Name: "lint", Status: forge.RunCompleted, Conclusion: forge.RunSuccess, Completed: end.Add(-time.Minute)}}
	for i, log := range logs {
		job := id*10 + int64(i)
		jobs = append(jobs, forge.Job{ID: job, RunID: id, Name: fmt.Sprintf("job%d", i), Status: forge.RunCompleted, Conclusion: forge.RunFailure, URL: fmt.Sprintf("https://git/jobs/%d", job), Completed: end})
		if log != "-" {
			mem.SetJobLog(job, log)
		}
	}
	mem.SetJobs(id, jobs)
}

func (e *ciLossEnv) failed(id int64, workflow string, logs ...string) {
	failedRun(e.mem, id, shaA, workflow, cancelledAt, logs...)
}

// reconcile is the reconcile of a new job: it knows only what the ticket keeps.
func (e *ciLossEnv) reconcile() {
	e.t.Helper()
	e.svc.ciJudged, e.svc.ciUnread = nil, nil
	e.rerunEnv.reconcile()
}

func (e *ciLossEnv) wantRounds(want int) {
	e.t.Helper()
	if got := countWith(e.mem, 4, "outcome="+ciFixRound); got != want {
		e.t.Errorf("%d fix rounds, want %d\n%s", got, want, e.logs)
	}
}

func (e *ciLossEnv) wantRead(want ...int64) {
	e.t.Helper()
	if !slices.Equal(e.jobLogs.read, want) {
		e.t.Errorf("logs read = %v, want %v", e.jobLogs.read, want)
	}
}

// AC-1, AC-2, AC-9, EC-4, NFR-1 to NFR-3: a run that lost its Docker daemon is rerun once, and the second loss is
// the person's.
func TestACIThatLostItsDockerDaemonIsRerunOnce(t *testing.T) {
	e := newCILossEnv(t)
	e.failed(900, "ci.yaml", dockerLog)
	e.reconcile()
	e.wantAsked(900)
	e.wantRounds(0)
	e.wantTold(1, 0)
	e.wantComment(rerunMark, "🤖", "CI lost its runner or its Docker daemon on the head", "[workflow `ci.yaml`](https://git/runs/900), failed jobs: [`job0`](https://git/jobs/9000) (its Docker daemon was lost)",
		fmt.Sprintf("runs=900:%d:lost:asked -->", cancelledAt.Unix()))
	e.turn(false, true, "CI runs")
	for _, want := range []string{"issue=4 head=" + shaA + " run=900 job=9000 cause=\"its Docker daemon was lost\"", "cause=lost"} {
		if !strings.Contains(e.logs.String(), want) {
			t.Errorf("NFR-3: the log lacks %q:\n%s", want, e.logs)
		}
	}

	failedRun(e.mem, 900, shaA, "ci.yaml", cancelledAt.Add(time.Hour), dockerLog)
	e.reconcile()
	e.reconcile()
	e.wantAsked(900)
	e.wantRounds(0)
	e.wantTold(1, 1)
	e.wantComment(rerunToldMark, "its runner or its Docker daemon was lost again after the rerun", "`job0`", "**To do:** check the runner and its Docker daemon", "`/ai fix`")
	e.turn(true, false, "A CI job lost its runner or its Docker daemon: workflow `ci.yaml`, job `job0`", "https://git/jobs/9000", "rerun the job")
	e.wantRead(9000, 9000) // once for each result
	if all := e.logs.String() + joinBodies(mustComments(t, e.mem, 4)) + mustIssue(t, e.mem, 4).Body; strings.Contains(all, logSecret) {
		t.Error("NFR-2: a text of the log got out")
	}
}

// AC-3, AC-4, AC-5, EC-1, EC-2, FR-4: one failed job that is not recognised starts the round, as without the check.
func TestAFailureThatIsNotRecognisedStartsTheRound(t *testing.T) {
	tests := map[string]struct {
		arrange func(*ciLossEnv)
		names   []string
	}{
		"AC-3: a test failure":                  {func(e *ciLossEnv) { e.failed(900, "ci.yaml", codeLog) }, []string{"`job0`"}},
		"AC-4: two jobs of a run":               {func(e *ciLossEnv) { e.failed(900, "ci.yaml", dockerLog, codeLog) }, []string{"`job0`", "`job1`"}},
		"AC-4: two runs":                        {func(e *ciLossEnv) { e.failed(900, "ci.yaml", dockerLog); e.failed(901, "e2e.yaml", codeLog) }, []string{"`ci.yaml`", "`e2e.yaml`"}},
		"AC-5: a log that cannot be read":       {func(e *ciLossEnv) { e.failed(900, "ci.yaml", "-") }, []string{"`job0`"}},
		"AC-5: an empty log":                    {func(e *ciLossEnv) { e.failed(900, "ci.yaml", "") }, []string{"`job0`"}},
		"a run with no failed job":              {func(e *ciLossEnv) { e.failed(900, "ci.yaml") }, []string{"`ci.yaml`"}},
		"a cancelled run beside a test failure": {func(e *ciLossEnv) { e.cancelled(901, "e2e.yaml"); e.failed(900, "ci.yaml", codeLog) }, []string{"`job0`"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newCILossEnv(t)
			tt.arrange(e)
			e.reconcile()
			e.wantAsked()
			e.wantTold(0, 0)
			e.wantRounds(1)
			e.wantComment("outcome="+ciFixRound, append(tt.names, "CI fix round started by the engine", "automatic round 1 of at most 2", fmt.Sprintf(ciFixRecordFmt, 4, shaA, ciFixRound))...)
		})
	}
}

// NFR-1, TD-9: a failure on the code that starts no round and posts no comment is read once.
func TestALogIsNotReadAgainForASettledResult(t *testing.T) {
	e := newCILossEnv(t)
	e.spend() // the round is held
	e.failed(900, "ci.yaml", codeLog)
	e.reconcile()
	body := mustIssue(t, e.mem, 4).Body
	if want := fmt.Sprintf("<!-- ai-harness:ci-judged head=%s runs=900:%d:code -->", shaA, cancelledAt.Unix()); !strings.Contains(body, want) {
		t.Errorf("the description lacks %q:\n%s", want, body)
	}
	e.reconcile()
	e.wantRead(9000)
	if got := mustIssue(t, e.mem, 4).Body; got != body {
		t.Errorf("the second reconcile wrote the description:\n%s", got)
	}
	e.failed(901, "e2e.yaml", dockerLog) // another workflow: only its log is new
	e.reconcile()
	e.wantRead(9000, 9010)
	e.wantRounds(0)
	e.turn(true, false, "CI failed")
}

// AC-6, EC-3, FR-6: a cancelled run and one that lost its runner share the rerun and the comment.
func TestACancelledRunAndALostOneAreRerunTogether(t *testing.T) {
	e := newCILossEnv(t)
	e.cancelled(900, "ci.yaml")
	e.failed(901, "e2e.yaml", dockerLog)
	e.reconcile()
	e.wantAsked(900, 901)
	e.wantRounds(0)
	e.wantTold(1, 0)
	e.wantComment(rerunMark, "CI was cancelled, or lost its runner or its Docker daemon,", "`ci.yaml`", "cancelled jobs: [`e2e`]", "`e2e.yaml`", "failed jobs: [`job0`]", ":cancelled:asked,901:")
	// FR-6: the head had its rerun, for whichever cause comes next.
	failedRun(e.mem, 900, shaA, "ci.yaml", cancelledAt.Add(time.Hour), dockerLog)
	cancelRun(e.mem, 901, shaA, "e2e.yaml", true, cancelledAt.Add(time.Hour))
	e.reconcile()
	e.wantAsked(900, 901)
	e.wantRounds(0)
	e.wantTold(1, 1)
	e.wantComment(rerunToldMark, "cancelled after the rerun", "its runner or its Docker daemon was lost after the rerun")
}

// AC-7, EC-5, EC-6: the message came from a test: after the one rerun, `/ai fix` starts the round.
func TestAFixCommandStartsARoundAfterALostRunner(t *testing.T) {
	e := newCILossEnv(t)
	e.failed(900, "ci.yaml", dockerLog)
	e.reconcile()
	failedRun(e.mem, 900, shaA, "ci.yaml", cancelledAt.Add(time.Hour), dockerLog)
	e.reconcile()
	e.wantRounds(0)
	commandOn(t, e.mem, e.svc, 4, "/ai fix")
	if got := status(e.mem, 4); got != "status/in-progress" {
		t.Errorf("status = %s, want the implementer's\n%s", got, joinBodies(mustComments(t, e.mem, 4)))
	}
}

// AC-8: without `auto`, no log is read.
func TestNoLogIsReadWithoutAuto(t *testing.T) {
	for _, level := range []project.Autonomy{project.AutonomyStandard, project.AutonomyGuided} {
		e := newCILossEnv(t)
		e.svc.States.Project.Autonomy = level
		e.failed(900, "ci.yaml", dockerLog)
		e.reconcile()
		e.wantRead()
		e.wantAsked()
		e.wantRounds(0)
		e.turn(true, false, "CI failed", "`/ai fix`")
	}
}

// AC-11, FR-1: a loss is recognised also where neither a round nor a comment would follow.
func TestALostRunnerWhereNoRoundWouldStart(t *testing.T) {
	t.Run("after two rounds in a row", func(t *testing.T) {
		e := newCILossEnv(t)
		e.round(shaA)
		e.pushed(shaB, headByCIFix)
		e.round(shaB)
		e.pushed(shaC, headByCIFix)
		e.approved(shaC)
		e.f.heads[e.pr.Head] = shaC
		failedRun(e.mem, 900, shaC, "ci.yaml", cancelledAt, dockerLog)
		e.reconcile()
		e.wantAsked(900)
		e.wantRounds(2)
	})
	t.Run("no head of the engine", func(t *testing.T) {
		e := newCILossEnv(t)
		e.f.heads[e.pr.Head] = shaB
		e.mem.Comments[4], e.mem.Authors[4] = nil, nil
		failedRun(e.mem, 900, shaB, "ci.yaml", cancelledAt, dockerLog)
		e.reconcile()
		e.wantAsked(900)
		e.wantRounds(0)
	})
	t.Run("a split ticket's parent", func(t *testing.T) {
		e := newParentEnv(t, "status/in-review")
		e.svc.Reruns, e.svc.KillSwitch = e.mem, KillSwitchOff
		ctx := context.Background()
		sha, err := e.mem.BranchHead(ctx, parentBranchOf5)
		if err != nil {
			t.Fatal(err)
		}
		failedRun(e.mem, 900, sha, "ci.yaml", cancelledAt, dockerLog)
		if n, err := e.svc.StartCIReruns(ctx); err != nil || n != 1 || countWith(e.mem, 5, rerunMark) != 1 {
			t.Errorf("reran %d, %v; comments:\n%s", n, err, joinBodies(mustComments(t, e.mem, 5)))
		}
		if n, err := e.svc.StartCIFixes(ctx, nil); err != nil || n != 0 {
			t.Errorf("started %d rounds, %v", n, err)
		}
	})
}

// TD-8, TD-9, FR-3, FR-5: without a rerun, no round starts either, and the step names the loss.
func TestALostRunnerThatIsNotRerun(t *testing.T) {
	lost := "lost its runner or its Docker daemon: workflow `ci.yaml`, job `job0`"
	tests := map[string]struct {
		arrange      func(*ciLossEnv)
		label, waits bool
		asked        []int64
		holds        []string
	}{
		"HARNESS_PAUSED": {arrange: func(e *ciLossEnv) { e.svc.KillSwitch = KillSwitchOn }, holds: []string{"`HARNESS_PAUSED`", lost, "or rerun the job by hand"}},
		"not known":      {arrange: func(e *ciLossEnv) { e.svc.KillSwitch = KillSwitchUnknown }, label: true, holds: []string{lost, "**To do:**"}},
		"refused": {arrange: func(e *ciLossEnv) {
			e.mem.RerunErrs = map[int64]error{900: fmt.Errorf("HTTP 403: %w", forge.ErrForbidden)}
		}, label: true,
			asked: []int64{900}, holds: []string{lost}},
		"a passing error": {arrange: func(e *ciLossEnv) { e.mem.RerunErrs = map[int64]error{900: errors.New("HTTP 502")} }, waits: true,
			asked: []int64{900, 900}, holds: []string{lost, "the engine reruns it"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newCILossEnv(t)
			e.failed(900, "ci.yaml", dockerLog)
			tt.arrange(e)
			e.reconcile()
			e.reconcile()
			e.wantAsked(tt.asked...)
			e.wantRounds(0)
			e.turn(tt.label, tt.waits, tt.holds...)
			e.wantRead(9000)
		})
	}
	// An earlier reconcile read the log, so only the result is known.
	t.Run("the cause after a passing error", func(t *testing.T) {
		e := newCILossEnv(t)
		e.failed(900, "ci.yaml", dockerLog)
		e.mem.RerunErrs = map[int64]error{900: errors.New("HTTP 502")}
		e.reconcile()
		e.mem.RerunErrs = nil
		e.reconcile()
		e.wantComment(rerunMark, "[`job0`](https://git/jobs/9000) ("+lostUnknown+")")
	})
}

// TD-7: after the rerun, the old result, or jobs that show before their run, start no round.
func TestTheOldResultOfALostRunStartsNoRound(t *testing.T) {
	e := newCILossEnv(t)
	e.svc.Reruns = &staleRuns{}
	e.failed(900, "ci.yaml", dockerLog)
	e.reconcile()
	e.reconcile()
	e.mem.SetJobs(900, []forge.Job{{ID: 9000, RunID: 900, Name: "job0", Status: forge.RunQueued}})
	e.reconcile()
	e.wantRounds(0)
	e.wantTold(1, 0)
	e.turn(false, true, "lost its runner or its Docker daemon", "the engine reruns it")
	e.wantRead(9000)

	// The rerun failed on the code: the round starts (FR-4).
	failedRun(e.mem, 900, shaA, "ci.yaml", cancelledAt.Add(time.Hour), codeLog)
	e.reconcile()
	e.wantRounds(1)
	e.wantTold(1, 0)
}

// FR-1: while the jobs cannot be read, no round starts: the next reconcile tells why the CI failed.
func TestNoRoundStartsBeforeTheLogsAreJudged(t *testing.T) {
	e := newCILossEnv(t)
	e.failed(900, "ci.yaml", dockerLog)
	e.jobLogs.jobErr = errors.New("jobs: 502")
	if _, err := e.svc.StartCIReruns(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.jobLogs.jobErr = nil
	if n, err := e.svc.StartCIFixes(context.Background(), e.copy.open); err != nil || n != 0 {
		t.Errorf("started %d rounds, %v, want none", n, err)
	}
	e.reconcile()
	e.wantAsked(900)
	e.wantRounds(0)
}

// FR-1, FR-3, EC-4: a run that ends after StartCIReruns checked the ticket starts no round in that pass. The next
// reconcile reads its logs and settles it.
func TestARunThatEndsBetweenTheStepsStartsNoRound(t *testing.T) {
	again := cancelledAt.Add(time.Hour)
	running := func(e *ciLossEnv) {
		e.mem.SetRun(forge.Run{ID: 900, Status: forge.RunInProgress, Commit: shaA, Workflow: "ci.yaml"})
		e.mem.SetJobs(900, []forge.Job{{ID: 9000, RunID: 900, Name: "job0", Status: forge.RunInProgress}})
	}
	lost := func(e *ciLossEnv) { e.failed(900, "ci.yaml", dockerLog) }
	tests := map[string]struct {
		before                       func(*ciLossEnv)
		log                          string
		readBefore                   []int64
		asked                        []int64
		rounds, records, told, reads int
	}{
		"a first loss":                       {before: running, log: dockerLog, asked: []int64{900}, records: 1, reads: 1},
		"a first failure on the code":        {before: running, log: codeLog, rounds: 1, reads: 1},
		"a loss after the rerun":             {before: lost, log: dockerLog, readBefore: []int64{9000}, asked: []int64{900}, records: 1, told: 1, reads: 2},
		"a failure on the code after a loss": {before: lost, log: codeLog, readBefore: []int64{9000}, asked: []int64{900}, rounds: 1, records: 1, reads: 2},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newCILossEnv(t)
			ctx := context.Background()
			tt.before(e)
			if _, err := e.svc.StartCIReruns(ctx); err != nil {
				t.Fatal(err)
			}
			failedRun(e.mem, 900, shaA, "ci.yaml", again, tt.log)
			if n, err := e.svc.StartCIFixes(ctx, e.copy.open); err != nil || n != 0 {
				t.Errorf("started %d rounds, %v, want none before the log is read", n, err)
			}
			e.wantRounds(0)
			e.wantRead(tt.readBefore...)
			if want := "the CI changed since its logs were read"; !strings.Contains(e.logs.String(), want) {
				t.Errorf("the log lacks %q:\n%s", want, e.logs)
			}

			e.reconcile()
			e.wantAsked(tt.asked...)
			e.wantRounds(tt.rounds)
			e.wantTold(tt.records, tt.told)
			e.wantRead(slices.Repeat([]int64{9000}, tt.reads)...)
		})
	}
}

// A failure on the code starts its round in the same pass, also when the description cannot keep the result, and
// in a job where StartCIReruns judges nothing.
func TestAJudgedFailureStartsItsRoundAtOnce(t *testing.T) {
	tests := map[string]struct {
		arrange func(*testing.T, *ciLossEnv)
		read    []int64
	}{
		"the description cannot keep the result": {func(t *testing.T, e *ciLossEnv) {
			if err := e.mem.EditIssueBody(context.Background(), 4, "text "+nextactions.Begin); err != nil {
				t.Fatal(err)
			}
		}, []int64{9000}},
		"no rerun in this job": {func(_ *testing.T, e *ciLossEnv) { e.svc.Reruns = nil }, nil},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newCILossEnv(t)
			tt.arrange(t, e)
			e.failed(900, "ci.yaml", codeLog)
			e.reconcile()
			e.wantRounds(1)
			e.wantRead(tt.read...)
		})
	}
}

// TD-9: a description that cannot keep the result starts no round in this pass, and costs one more read.
func TestALossThatTheDescriptionCannotKeep(t *testing.T) {
	e := newCILossEnv(t)
	if err := e.mem.EditIssueBody(context.Background(), 4, "text "+nextactions.Begin); err != nil {
		t.Fatal(err)
	}
	e.svc.KillSwitch = KillSwitchOn
	e.failed(900, "ci.yaml", dockerLog)
	e.reconcile()
	e.reconcile()
	e.wantRounds(0)
	e.wantRead(9000, 9000)
	if !strings.Contains(e.logs.String(), "cannot keep what the logs of the failed CI said") {
		t.Errorf("the failure is not logged:\n%s", e.logs)
	}
}

// TD-11: no text of an agent or a person holds the marker of the result.
func TestNeutraliseBreaksTheJudgedMarker(t *testing.T) {
	if got := neutralise("<!-- ai-harness:ci-judged head=x runs= -->"); strings.Contains(got, "ai-harness:ci-judged") {
		t.Errorf("neutralise kept the marker: %s", got)
	}
}
