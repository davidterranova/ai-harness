package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

var savedLogRe = regexp.MustCompile("- Full log: `([^`]+)`")

// savedLogs are the files a task names as the full logs of the failed jobs, in its order.
func savedLogs(task string) []string {
	var paths []string
	for _, m := range savedLogRe.FindAllStringSubmatch(task, -1) {
		paths = append(paths, m[1])
	}
	return paths
}

// logReader is an agent that reads the saved logs its task names while it runs.
type logReader struct {
	res   agent.Result
	err   error
	reqs  []agent.Request
	texts map[string]string
	modes map[string]os.FileMode
}

func (r *logReader) Run(_ context.Context, req agent.Request) (agent.Result, error) {
	r.reqs = append(r.reqs, req)
	r.texts, r.modes = map[string]string{}, map[string]os.FileMode{}
	for _, p := range savedLogs(req.Task) {
		b, err := os.ReadFile(p)
		if err != nil {
			return agent.Result{}, err
		}
		info, err := os.Stat(p)
		if err != nil {
			return agent.Result{}, err
		}
		r.texts[p], r.modes[p] = string(b), info.Mode().Perm()
	}
	return r.res, r.err
}

// logRound runs an implementer round whose pull request's head has the failed jobs given, with a log for
// each but those missing from logs. It returns the agent, the service and the engine's log.
func logRound(t *testing.T, jobs []forge.Job, logs map[int64]string, arrange func(*logReader, *Service)) (*logReader, string) {
	t.Helper()
	runner := &logReader{res: agent.Result{Text: "COMMIT: fix: x (#4)\n\nFixed."}}
	work := &fakeWork{resumed: true, changed: [][]string{{"x.go"}}, merge: gitops.MergeResult{Merged: true}}
	mem, svc, sha := ciPullSetup(t, runner, work)
	svc.TempDir = t.TempDir()
	mem.SetRun(forge.Run{ID: 10, Status: forge.RunCompleted, Conclusion: forge.RunFailure, Commit: sha, Workflow: "ci.yaml"})
	mem.SetJobs(10, jobs)
	for id, l := range logs {
		mem.SetJobLog(id, l)
	}
	var out bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&out, nil))
	if arrange != nil {
		arrange(runner, svc)
	}
	if ran, err := svc.RunState(context.Background(), 4); err != nil || !ran { // a failed run is told on the ticket
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if len(runner.reqs) == 0 {
		t.Fatalf("the agent did not run:\n%s", out.String())
	}
	return runner, out.String()
}

func namedJob(id int64, name string) forge.Job {
	j := testJob(id, 10)
	j.Name = name
	return j
}

// #658 AC-1, AC-10: each of four failed jobs has a file of its own that holds its log as the platform
// gave it, readable by the owner only; three show an excerpt. The request holds no token, and the engine's
// log no line of the job logs.
func TestEveryFailedJobsLogIsSaved(t *testing.T) {
	logs := map[int64]string{}
	var jobs []forge.Job
	for id := int64(1); id <= 4; id++ {
		jobs = append(jobs, namedJob(id, fmt.Sprintf("job%d", id)))
		logs[id] = testLog(fmt.Sprintf("SECRET LINE %d %s", id, strings.Repeat("x", 9000)))
	}
	runner, engineLog := logRound(t, jobs, logs, nil)
	req := runner.reqs[0]
	paths := savedLogs(req.Task)
	if len(paths) != 4 || len(slices.Compact(slices.Sorted(slices.Values(paths)))) != 4 {
		t.Fatalf("saved logs = %v, want 4 distinct files:\n%s", paths, req.Task)
	}
	for i, p := range paths {
		if runner.texts[p] != logs[int64(i+1)] {
			t.Errorf("%s does not hold the log of job %d", p, i+1)
		}
		if runner.modes[p] != 0o600 || filepath.Dir(p) != req.Texts {
			t.Errorf("%s has mode %o in %s; want 0600 in the run's directory %s", p, runner.modes[p], filepath.Dir(p), req.Texts)
		}
	}
	_, section, _ := strings.Cut(req.Task, "\n## CI failed")
	section, _, _ = strings.Cut(section, "\n## ")
	blocks := codeBlocks(section)
	total := 0
	for _, b := range blocks {
		total += len(b)
	}
	if len(blocks) != 3 || total > ciLogLimit {
		t.Errorf("%d excerpts of %d bytes, want 3 within %d", len(blocks), total, ciLogLimit)
	}
	if strings.Contains(fmt.Sprintf("%+v", req), "memory-token") {
		t.Error("the agent's call holds the engine's token")
	}
	if strings.Contains(engineLog, "SECRET LINE") {
		t.Error("the engine's log holds a line of a job log")
	}
}

// #658 AC-2: a line far from the end of a large log is in the file.
func TestSavedLogHoldsALineFarFromTheEnd(t *testing.T) {
	head := strings.Repeat("x", 53847) + "\n"
	log := head + "--- FAIL: TestSignedUpPersonGetsAToken\n" + strings.Repeat(strings.Repeat("y", 99)+"\n", 30000)
	runner, _ := logRound(t, []forge.Job{namedJob(1, "test")}, map[int64]string{1: log}, nil)
	paths := savedLogs(runner.reqs[0].Task)
	if len(paths) != 1 || strings.Index(runner.texts[paths[0]], "--- FAIL: TestSignedUp") != 53848 {
		t.Errorf("the line is not at its place in %v", paths)
	}
	if strings.Contains(runner.reqs[0].Task, "--- FAIL: TestSignedUp") {
		t.Error("the excerpt already holds the line, so the test shows nothing")
	}
}

// #658 AC-5: the files go when the run ends, by success or by failure, and lie outside the checkout.
func TestSavedLogsGoWithTheRun(t *testing.T) {
	for name, fail := range map[string]error{"success": nil, "failure": errors.New("the agent failed")} {
		t.Run(name, func(t *testing.T) {
			var tmp string
			runner, _ := logRound(t, []forge.Job{namedJob(1, "test")}, map[int64]string{1: testLog("FAIL")}, func(r *logReader, svc *Service) {
				r.err, svc.Dir, tmp = fail, t.TempDir(), svc.TempDir
			})
			req := runner.reqs[0]
			paths := savedLogs(req.Task)
			if len(paths) != 1 || strings.HasPrefix(paths[0], req.Dir+"/") {
				t.Fatalf("saved logs = %v, want one outside %s", paths, req.Dir)
			}
			if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
				t.Errorf("left behind: %v, %v", left, err)
			}
		})
	}
}

// #658 AC-7, AC-8, EC-1 to EC-4: what became of each log is said next to its job, also for a job without
// an excerpt, and the agent runs whatever it is.
func TestSectionSaysWhatBecameOfEachLog(t *testing.T) {
	unwritable := func(_ *logReader, svc *Service) { svc.TempDir = filepath.Join(svc.TempDir, "missing") }
	tail := "the end\n"
	big := strings.Repeat("x", forge.JobLogLimit) + tail
	tests := map[string]struct {
		logs    map[int64]string
		arrange func(*logReader, *Service)
		// want and not are texts of the job's own part of the section, by job name.
		want, not map[string]string
		warnings  []string
	}{
		"not read, not saved, empty": {map[int64]string{2: testLog("FAIL two"), 3: "\ufeff\n", 5: testLog("FAIL five")}, unwritable,
			map[string]string{"job1": "Its log could not be read.", "job2": "- Full log: it could not be saved", "job3": "Its log is empty.",
				"job4": "Its log could not be read.", "job5": "- Full log: it could not be saved"},
			map[string]string{"job1": "Full log", "job3": "Full log"},
			[]string{`msg="cannot read the log of a failed CI job" issue=4 job=1`, `msg="cannot save the log of a failed CI job" issue=4 job=2`}},
		"the others keep their files": {map[int64]string{2: testLog("FAIL two"), 3: "", 4: "", 5: testLog("FAIL five")}, nil,
			map[string]string{"job1": "Its log could not be read.", "job2": "ci-log-2-job2.log`\n", "job4": "Its log is empty.", "job5": "ci-log-5-job5.log`\n"},
			map[string]string{"job2": "may be missing"}, nil},
		"at the limit": {map[int64]string{1: big, 2: strings.Repeat("y", forge.JobLogLimit-4), 3: "x", 4: "x", 5: "x"}, nil,
			map[string]string{"job1": "its start may be missing"}, map[string]string{"job2": "may be missing"}, nil},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var jobs []forge.Job
			for id := int64(1); id <= 5; id++ {
				jobs = append(jobs, namedJob(id, fmt.Sprintf("job%d", id)))
			}
			runner, engineLog := logRound(t, jobs, tt.logs, tt.arrange)
			task := runner.reqs[0].Task
			part := func(job string) string {
				_, after, ok := strings.Cut(task, "job `"+job+"`\n")
				if !ok {
					t.Fatalf("the section does not name %s", job)
				}
				own, _, _ := strings.Cut(after, "\n### ")
				own, _, _ = strings.Cut(own, "\n_Only the first")
				return own
			}
			for job, want := range tt.want {
				if !strings.Contains(part(job), want) {
					t.Errorf("%s misses %q:\n%s", job, want, tailLines(part(job), 500))
				}
			}
			for job, not := range tt.not {
				if strings.Contains(part(job), not) {
					t.Errorf("%s holds %q", job, not)
				}
			}
			for _, w := range tt.warnings {
				if !strings.Contains(engineLog, w) {
					t.Errorf("the engine's log misses %q:\n%s", w, engineLog)
				}
			}
			for p, text := range runner.texts {
				if strings.Contains(p, "ci-log-1-") && !strings.HasSuffix(text, tail) {
					t.Error("the file does not hold the end of the log")
				}
			}
			if name == "not read, not saved, empty" && !strings.Contains(part("job2"), "FAIL two") {
				t.Error("the job whose log was not saved lost its excerpt")
			}
		})
	}
}

// #658 AC-9, EC-5: two jobs of one name, unsafe in a path, get two files inside the run's directory.
func TestSavedLogsOfUnsafeJobNames(t *testing.T) {
	jobs := []forge.Job{namedJob(1, "../../etc/passwd"), namedJob(2, "../../etc/passwd"), namedJob(3, "日本")}
	runner, _ := logRound(t, jobs, map[int64]string{1: testLog("one"), 2: testLog("two"), 3: testLog("three")}, nil)
	req := runner.reqs[0]
	var names []string
	for _, p := range savedLogs(req.Task) {
		if filepath.Dir(p) != req.Texts {
			t.Errorf("%s is not in %s", p, req.Texts)
		}
		names = append(names, filepath.Base(p))
	}
	if want := []string{"ci-log-1-etc-passwd.log", "ci-log-2-etc-passwd.log", "ci-log-3.log"}; !slices.Equal(names, want) {
		t.Errorf("files = %v, want %v", names, want)
	}
}

// runsForge counts the reads of the runs of each commit, and fails those of some.
type runsForge struct {
	*forge.Memory
	errs map[string]error
	read []string
}

func (f *runsForge) CommitRuns(ctx context.Context, sha string) ([]forge.Run, error) {
	f.read = append(f.read, sha)
	if err := f.errs[sha]; err != nil {
		return nil, err
	}
	return f.Memory.CommitRuns(ctx, sha)
}

// Three commits below a pull request's head, nearest first.
var ciEarlier = []string{strings.Repeat("a1", 20), strings.Repeat("b2", 20), strings.Repeat("c3", 20)}

// setCI gives a commit a run of ci.yaml that ended with conclusion, or still runs when it is "".
func setCI(mem *forge.Memory, id int64, sha, conclusion string) {
	r := forge.Run{ID: id, Status: forge.RunCompleted, Conclusion: conclusion, Commit: sha, Workflow: "ci.yaml"}
	if conclusion == "" {
		r.Status = forge.RunInProgress
	}
	mem.SetRun(r)
	mem.SetJobs(id, []forge.Job{testJob(id*10, id)})
	mem.SetJobLog(id*10, testLog("FAIL at "+sha[:7]))
}

// #658 AC-11, AC-13 to AC-18, EC-6 to EC-10: which commit an implementer's CI section is about, when the
// head has a result and when it has none.
func TestEarlierCIFailureOfAnImplementerRound(t *testing.T) {
	const failure, success = forge.RunFailure, forge.RunSuccess
	tests := map[string]struct {
		head    func(mem *forge.Memory, sha string)
		earlier []string // the conclusions of ciEarlier: "-" for no run
		// listErr fails the list of commits, runsErr the runs of the commit at that index.
		listErr error
		runsErr map[int]error
		// about is the index in ciEarlier of the section's commit, -1 for the head, -2 for no section.
		about int
		reads int // how many earlier commits' runs are read
		log   string
	}{
		"AC-11 running":   {func(m *forge.Memory, sha string) { setCI(m, 90, sha, "") }, []string{failure}, nil, nil, 0, 1, "earlier=true"},
		"AC-13 no run":    {nil, []string{failure}, nil, nil, 0, 1, ""},
		"AC-13 cancelled": {func(m *forge.Memory, sha string) { setCI(m, 90, sha, forge.RunCancelled) }, []string{failure}, nil, nil, 0, 1, ""},
		"AC-13 the engine's own": {func(m *forge.Memory, sha string) {
			m.SetRun(forge.Run{ID: 90, Status: forge.RunCompleted, Conclusion: success, Commit: sha, Workflow: "agents.yaml"})
		}, []string{failure}, nil, nil, 0, 1, ""},
		"AC-14 passed":           {func(m *forge.Memory, sha string) { setCI(m, 90, sha, success) }, []string{failure}, nil, nil, -2, 0, ""},
		"AC-15 an earlier pass":  {nil, []string{success, failure}, nil, nil, -2, 1, ""},
		"AC-15 no result at all": {nil, []string{"-", "", forge.RunCancelled}, nil, nil, -2, 3, ""},
		"AC-16 the head failed, another runs": {func(m *forge.Memory, sha string) {
			setCI(m, 90, sha, failure)
			m.SetRun(forge.Run{ID: 91, Status: forge.RunInProgress, Commit: sha, Workflow: "lint.yaml"})
		}, []string{failure}, nil, nil, -1, 0, "earlier=false"},
		"AC-17 commits not listed": {nil, []string{failure}, errors.New("git: refused"), nil, -2, 0, "cannot list the earlier commits"},
		"AC-17 runs not read":      {nil, []string{"-", failure}, nil, map[int]error{0: errors.New("runs: refused")}, -2, 1, "cannot list the CI runs of an earlier commit"},
		"AC-18 the first result":   {nil, []string{"-", failure, failure}, nil, nil, 1, 2, ""},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			work := &fakeWork{resumed: true, changed: [][]string{{"x.go"}}, merge: gitops.MergeResult{Merged: true}, earlierErr: tt.listErr}
			f := &runsForge{errs: map[string]error{}}
			for i, err := range tt.runsErr {
				f.errs[ciEarlier[i]] = err
			}
			task, sha, logs := implementerTask(t, work, func(mem *forge.Memory, sha string) {
				work.earlier = map[string][]string{sha: ciEarlier}
				if tt.head != nil {
					tt.head(mem, sha)
				}
				for i, c := range tt.earlier {
					if c != "-" {
						setCI(mem, int64(20+i), ciEarlier[i], c)
					}
				}
			}, func(mem *forge.Memory) Forge { f.Memory = mem; return f })
			switch tt.about {
			case -2:
				if strings.Contains(task, "CI failed") {
					t.Errorf("the task holds a CI section:\n%s", task)
				}
			case -1:
				if !strings.Contains(task, "## CI failed on the pull request's head") || !strings.Contains(task, "FAIL at "+sha[:7]) || strings.Contains(task, "earlier commit") {
					t.Errorf("the section is not about the head:\n%s", task)
				}
			default:
				failed := ciEarlier[tt.about]
				for _, want := range []string{"## CI failed on an earlier commit of the pull request", "CI failed on commit `" + failed + "`", "FAIL at " + failed[:7],
					"the CI of the pull request's head, `" + sha + "`, has no result yet", "later commits may already fix"} {
					if !strings.Contains(task, want) {
						t.Errorf("task misses %q:\n%s", want, task)
					}
				}
				if strings.Contains(task, ciEarlierReviewAsk) {
					t.Error("the implementer got the reviewer's request")
				}
			}
			reads := 0
			for _, r := range f.read {
				if slices.Contains(ciEarlier, r) {
					reads++
				}
			}
			if reads != tt.reads {
				t.Errorf("read the runs of %d earlier commits, want %d: %v", reads, tt.reads, f.read)
			}
			if !strings.Contains(logs.String(), tt.log) {
				t.Errorf("log misses %q:\n%s", tt.log, logs.String())
			}
		})
	}
}

// #658 AC-6, AC-12: a reviewer round names the saved log of the reviewed commit's failure; when that commit
// has no result, it gets the earlier failure, with the request to check whether it is fixed and without
// the sentence that asks not to approve.
func TestReviewerTaskOnAFailure(t *testing.T) {
	for name, earlier := range map[string]bool{"the reviewed commit failed": false, "an earlier commit failed": true} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: x (#4)\n\nx"}, {Text: "Fine.\nVERDICT: approve"}}}
			mem, svc, work := reviewSetup(t, runner)
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("implementer: %t %v", ran, err)
			}
			failed, want, not := defaultHead, ciReviewAsk, ciEarlierReviewAsk
			if earlier {
				failed, want, not = ciEarlier[0], ciEarlierReviewAsk, ciReviewAsk
				work.earlier = map[string][]string{defaultHead: ciEarlier}
				setCI(mem, 90, defaultHead, "")
			}
			setCI(mem, 20, failed, forge.RunFailure)
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("reviewer: %t %v", ran, err)
			}
			task := runner.tasks[1]
			if !strings.Contains(task, "CI failed on commit `"+failed+"`") || !strings.Contains(task, want) || strings.Contains(task, not) {
				t.Errorf("review task:\n%s", task)
			}
			if len(savedLogs(task)) != 1 {
				t.Errorf("saved logs = %v, want 1", savedLogs(task))
			}
			if earlier && !strings.Contains(task, "the CI of the reviewed commit, `"+defaultHead+"`, has no result yet") {
				t.Errorf("the section does not name the reviewed commit:\n%s", task)
			}
		})
	}
}
