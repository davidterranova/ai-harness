package dispatch

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

// ciT0 is when the jobs of the CI tests start.
var ciT0 = time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)

func ciAt(sec int) time.Time { return ciT0.Add(time.Duration(sec) * time.Second) }

// stamp is a GitHub-shaped timestamp, with seven digits of fraction.
func stamp(sec int, frac int) string {
	return ciAt(sec).Add(time.Duration(frac)*100*time.Nanosecond).Format("2006-01-02T15:04:05.0000000Z07:00") + " "
}

// testJob is a failed job "test": checkout (0–1s), go test (2–4s, failed), cleanup (6s).
func testJob(id, runID int64) forge.Job {
	return forge.Job{ID: id, RunID: runID, Name: "test", Status: forge.RunCompleted, Conclusion: forge.RunFailure,
		URL: fmt.Sprintf("https://git/actions/jobs/%d", id), Started: ciAt(0), Completed: ciAt(6),
		Steps: []forge.Step{
			{Number: 1, Name: "checkout", Status: forge.RunCompleted, Conclusion: forge.RunSuccess, Started: ciAt(0), Completed: ciAt(1)},
			{Number: 2, Name: "go test", Status: forge.RunCompleted, Conclusion: forge.RunFailure, Started: ciAt(2), Completed: ciAt(4)},
			{Number: 3, Name: "cleanup", Status: forge.RunCompleted, Conclusion: forge.RunSuccess, Started: ciAt(6), Completed: ciAt(6)},
		}}
}

// testLog is the log of testJob, GitHub-shaped: a byte-order mark and group markers.
func testLog(failure string) string {
	return "\ufeff" + stamp(0, 1234567) + "##[group]Run actions/checkout\n" +
		stamp(1, 0) + "checked out\n" +
		stamp(2, 5000000) + "##[group]Run go test ./...\n" +
		stamp(3, 0) + "--- FAIL: TestX\n" +
		"no stamp on this line\n" +
		stamp(4, 9999999) + failure + "\n" +
		stamp(6, 0) + "Post job cleanup.\n"
}

func TestStripStampsRemovesEveryLeadingTimestamp(t *testing.T) {
	tests := []struct{ name, log, want string }{
		{"github", "\ufeff2026-05-01T10:00:00.1234567Z ##[group]Run x\n2026-05-01T10:00:01.0000000Z ok\n", "##[group]Run x\nok"},
		{"gitea", "2026-05-01T10:00:00.123456Z a\r\n2026-05-01T10:00:00Z b", "a\nb"},
		{"offset", "2026-05-01T12:00:00+02:00 a\n2026-05-01T12:00:00.5-07:00 b", "a\nb"},
		{"unstamped", "plain\n2026-05-01T10:00:00Z x\ncontinued", "plain\nx\ncontinued"},
		{"not a stamp", "2026-05-01 10:00:00 text", "2026-05-01 10:00:00 text"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, l := range stripStamps(tt.log) {
				got = append(got, l.text)
			}
			if s := strings.Join(got, "\n"); s != tt.want {
				t.Errorf("stripStamps = %q, want %q", s, tt.want)
			}
		})
	}
	// An unstamped line takes the stamp of the line before it.
	lines := stripStamps("2026-05-01T10:00:03Z a\nb")
	if !lines[1].at.Equal(ciAt(3)) {
		t.Errorf("unstamped line at %v", lines[1].at)
	}
}

func TestStepOutputKeepsTheFailedStepOnly(t *testing.T) {
	job := testJob(1, 1)
	step := firstFailedStep(job)
	gitea := stamp(0, 0) + "checkout\n" + stamp(2, 0) + "go test ./...\n" + stamp(4, 0) + "FAIL\n" + stamp(6, 0) + "cleanup\n"
	tests := []struct {
		name, log, want string
		step            *forge.Step
		found           bool
	}{
		{"github", testLog("FAIL ok"), "##[group]Run go test ./...\n--- FAIL: TestX\nno stamp on this line\nFAIL ok", step, true},
		{"gitea", gitea, "go test ./...\nFAIL", step, true},
		{"no failed step", gitea, "checkout\ngo test ./...\nFAIL\ncleanup", nil, false},
		{"no times", gitea, "checkout\ngo test ./...\nFAIL\ncleanup", &forge.Step{Name: "go test"}, false},
		{"no line in the window", gitea, "checkout\ngo test ./...\nFAIL\ncleanup", &forge.Step{Name: "x", Started: ciAt(30), Completed: ciAt(40)}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found := stepOutput(tt.log, tt.step)
			if got != tt.want || found != tt.found {
				t.Errorf("stepOutput = %q, %t; want %q, %t", got, found, tt.want, tt.found)
			}
		})
	}
}

func TestTailLines(t *testing.T) {
	tests := []struct {
		name, in string
		n        int
		want     string
	}{
		{"short", "a\nb", 10, "a\nb"},
		{"to the next line", "first line\nsecond\nthird", 12, "third"},
		{"one long line", "abcdefgh", 3, "fgh"},
		{"inside a rune", "ab€", 2, ""},
		{"rune boundary", "x€y", 3, "y"},
		{"zero", "abc", 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tailLines(tt.in, tt.n)
			if got != tt.want || !utf8.ValidString(got) || len(got) > tt.n && len(tt.in) > tt.n {
				t.Errorf("tailLines(%q, %d) = %q, want %q", tt.in, tt.n, got, tt.want)
			}
		})
	}
}

// ciMemory is a memory forge whose commit sha has one failed run of ci.yaml, with the jobs given and
// a log for each.
func ciMemory(t *testing.T, sha string, jobs []forge.Job, logs map[int64]string) (*forge.Memory, *Service) {
	t.Helper()
	mem, svc := setup(t, &fakeRunner{})
	mem.SetRun(forge.Run{ID: 10, Status: forge.RunCompleted, Conclusion: forge.RunFailure, Commit: sha, Workflow: "ci.yaml", URL: "https://git/actions/runs/10"})
	mem.SetJobs(10, jobs)
	for id, l := range logs {
		mem.SetJobLog(id, l)
	}
	return mem, svc
}

// ciSectionOf renders the CI section of commit sha for svc, "" when there is none.
func ciSectionOf(svc *Service, sha string, review bool) string {
	on := ciOfHead
	if review {
		on = ciOfReview
	}
	return svc.ciFailureTask(context.Background(), 4, sha, on, nil).String()
}

// codeBlocks are the contents of the fenced blocks of s, each fence matched with its own length.
func codeBlocks(s string) []string {
	var blocks []string
	lines := strings.Split(s, "\n")
	for i := 0; i < len(lines); i++ {
		if !strings.HasPrefix(lines[i], "```") || strings.Trim(lines[i], "`") != "" {
			continue
		}
		fence := lines[i]
		var body []string
		for i++; i < len(lines) && lines[i] != fence; i++ {
			body = append(body, lines[i])
		}
		blocks = append(blocks, strings.Join(body, "\n"))
	}
	return blocks
}

func TestCISectionOfOneFailedJob(t *testing.T) {
	_, svc := ciMemory(t, "c0ffee", []forge.Job{testJob(1, 10)}, map[int64]string{1: testLog("FAIL\tgit/x 0.1s")})
	got := ciSectionOf(svc, "c0ffee", false)
	for _, want := range []string{"## CI failed on the pull request's head", "`c0ffee`", "Workflow `ci.yaml`, job `test`", "Failed step: `go test`",
		"https://git/actions/jobs/1", "--- FAIL: TestX", "FAIL\tgit/x 0.1s"} {
		if !strings.Contains(got, want) {
			t.Errorf("section misses %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Post job cleanup") || strings.Contains(got, "checked out") || strings.Contains(got, ciReviewAsk) {
		t.Errorf("section holds another step's output or the reviewer's sentence:\n%s", got)
	}
	blocks := codeBlocks(got)
	if len(blocks) != 1 {
		t.Fatalf("blocks = %q", blocks)
	}
	for _, l := range strings.Split(blocks[0], "\n") { // AC-3
		if _, err := time.Parse(time.RFC3339Nano, strings.Fields(l + " x")[0]); err == nil {
			t.Errorf("line %q starts with a timestamp", l)
		}
	}
}

func TestCISectionCutsALongStepToTheBudget(t *testing.T) {
	var b strings.Builder
	for i := 0; b.Len() < 50000; i++ {
		fmt.Fprintf(&b, "%sline %05d of the failed step, with some text €\n", stamp(2+i%3, i), i)
	}
	b.WriteString(stamp(4, 9999999) + "LAST LINE OF THE STEP\n")
	b.WriteString(stamp(6, 0) + "LATER STEP\n" + stamp(7, 0) + "LATER STEP AGAIN\n")
	_, svc := ciMemory(t, "c0ffee", []forge.Job{testJob(1, 10)}, map[int64]string{1: b.String()})
	blocks := codeBlocks(ciSectionOf(svc, "c0ffee", false))
	if len(blocks) != 1 {
		t.Fatalf("blocks = %d", len(blocks))
	}
	out := blocks[0]
	if len(out) > ciLogLimit || len(out) < ciLogLimit-200 || !strings.HasSuffix(out, "LAST LINE OF THE STEP") ||
		strings.Contains(out, "LATER STEP") || !utf8.ValidString(out) {
		t.Errorf("output: %d bytes, ends %q", len(out), out[max(0, len(out)-80):])
	}
	if !strings.HasPrefix(out, "line ") {
		t.Errorf("the cut must start a line: %q", out[:40])
	}
}

func TestCISectionCutInsideARuneIsValidUTF8(t *testing.T) {
	line := strings.Repeat("€", ciLogLimit) // no line break: the cut falls inside a character
	_, svc := ciMemory(t, "c0ffee", []forge.Job{testJob(1, 10)}, map[int64]string{1: stamp(3, 0) + line + "\n"})
	out := codeBlocks(ciSectionOf(svc, "c0ffee", false))[0]
	if !utf8.ValidString(out) || len(out) > ciLogLimit || len(out) < ciLogLimit-3 {
		t.Errorf("output of %d bytes, valid %t", len(out), utf8.ValidString(out))
	}
}

func TestCISectionSharesTheBudget(t *testing.T) {
	big := func(tag string) string {
		var b strings.Builder
		for i := 0; b.Len() < 40000; i++ {
			fmt.Fprintf(&b, "%s%s %05d %s\n", stamp(3, i), tag, i, strings.Repeat("x", 60))
		}
		return b.String()
	}
	tests := []struct {
		name   string
		logs   []string
		logged int
		// sizes are the least bytes of output each logged job must show.
		least []int
	}{
		{"two long", []string{big("A"), big("B")}, 2, []int{5900, 5900}},
		{"short first passes bytes on", []string{stamp(3, 0) + "short\n", big("B")}, 2, []int{5, 11900}},
		{"four", []string{big("A"), big("B"), big("C"), big("D")}, 3, []int{3900, 3900, 3900}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var jobs []forge.Job
			logs := map[int64]string{}
			for i, l := range tt.logs {
				j := testJob(int64(i+1), 10)
				j.Name = fmt.Sprintf("job%d", i+1)
				jobs = append(jobs, j)
				logs[j.ID] = l
			}
			_, svc := ciMemory(t, "c0ffee", jobs, logs)
			got := ciSectionOf(svc, "c0ffee", false)
			blocks := codeBlocks(got)
			if len(blocks) != tt.logged {
				t.Fatalf("%d blocks, want %d:\n%s", len(blocks), tt.logged, got)
			}
			total := 0
			for i, b := range blocks {
				total += len(b)
				if len(b) < tt.least[i] {
					t.Errorf("job %d shows %d bytes, want at least %d", i+1, len(b), tt.least[i])
				}
			}
			if total > ciLogLimit {
				t.Errorf("outputs hold %d bytes, over %d", total, ciLogLimit)
			}
			for _, j := range jobs {
				if !strings.Contains(got, "job `"+j.Name+"`") || !strings.Contains(got, j.URL) {
					t.Errorf("section does not name %s with its link", j.Name)
				}
			}
			if len(jobs) > ciLoggedJobs && !strings.Contains(got, "Only the first 3 failed jobs show the end of their log") {
				t.Errorf("no note on the jobs without a log:\n%s", got)
			}
		})
	}
}

func TestCISectionNotes(t *testing.T) {
	noStep := testJob(1, 10)
	noStep.Steps = nil
	noStep.URL = "" // the run's link stands in
	tests := []struct {
		name string
		job  forge.Job
		log  *string
		want []string
	}{
		{"no failed step", noStep, ptr(stamp(0, 0) + "setup\n" + stamp(5, 0) + "exit 1\n"),
			[]string{"Failed step: unknown", "The failed step is unknown", "setup\nexit 1", "https://git/actions/runs/10"}},
		{"step lines not found", testJob(1, 10), ptr(stamp(30, 0) + "late\n"),
			[]string{"Failed step: `go test`", "lines were not found in the log", "late"}},
		{"empty log", testJob(1, 10), ptr("\ufeff\n"), []string{"Its log is empty."}},
		{"unseeded log", testJob(1, 10), nil, []string{"Its log could not be read."}},
		{"fence", testJob(1, 10), ptr(stamp(3, 0) + "```\n" + stamp(3, 0) + "inside\n" + stamp(4, 0) + "`````x\n"),
			[]string{"``````\n```\ninside\n`````x\n``````\n"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := map[int64]string{}
			if tt.log != nil {
				logs[1] = *tt.log
			}
			_, svc := ciMemory(t, "c0ffee", []forge.Job{tt.job}, logs)
			got := ciSectionOf(svc, "c0ffee", false)
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("section misses %q:\n%s", w, got)
				}
			}
		})
	}
}

func ptr(s string) *string { return &s }

func TestFailedCIRuns(t *testing.T) {
	run := func(id int64, wf, status, conclusion string) forge.Run {
		return forge.Run{ID: id, Workflow: wf, Status: status, Conclusion: conclusion}
	}
	tests := []struct {
		name string
		runs []forge.Run
		want []int64
	}{
		{"none", nil, nil},
		{"all passed", []forge.Run{run(1, "ci.yaml", forge.RunCompleted, forge.RunSuccess), run(2, "lint.yaml", forge.RunCompleted, forge.RunSuccess)}, nil},
		{"in progress", []forge.Run{run(1, "ci.yaml", forge.RunInProgress, "")}, nil},
		{"rerun passed", []forge.Run{run(2, "ci.yaml", forge.RunCompleted, forge.RunSuccess), run(1, "ci.yaml", forge.RunCompleted, forge.RunFailure)}, nil},
		{"rerun failed", []forge.Run{run(2, "ci.yaml", forge.RunCompleted, forge.RunFailure), run(1, "ci.yaml", forge.RunCompleted, forge.RunSuccess)}, []int64{2}},
		{"one failed, one running", []forge.Run{run(2, "lint.yaml", forge.RunInProgress, ""), run(1, "ci.yaml", forge.RunCompleted, forge.RunFailure)}, []int64{1}},
		{"timed out", []forge.Run{run(1, "ci.yaml", forge.RunCompleted, forge.RunTimedOut)}, []int64{1}},
		{"cancelled", []forge.Run{run(1, "ci.yaml", forge.RunCompleted, forge.RunCancelled)}, nil},
		{"engine's own", []forge.Run{run(3, "agents.yaml", forge.RunCompleted, forge.RunFailure), run(4, "agents.yml", forge.RunCompleted, forge.RunFailure)}, nil},
		{"newest first", []forge.Run{run(1, "a.yaml", forge.RunCompleted, forge.RunFailure), run(5, "b.yaml", forge.RunCompleted, forge.RunFailure)}, []int64{5, 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []int64
			for _, r := range ciVerdict(tt.runs).failed {
				got = append(got, r.ID)
			}
			if fmt.Sprint(got) != fmt.Sprint(tt.want) {
				t.Errorf("failed runs = %v, want %v", got, tt.want)
			}
		})
	}
}

// ciReadForge fails some of the CI reads of a memory forge.
type ciReadForge struct {
	*forge.Memory
	commitRunsErr, jobLogErr error
}

func (f ciReadForge) CommitRuns(ctx context.Context, sha string) ([]forge.Run, error) {
	if f.commitRunsErr != nil {
		return nil, f.commitRunsErr
	}
	return f.Memory.CommitRuns(ctx, sha)
}

func (f ciReadForge) JobLog(ctx context.Context, id int64) (string, error) {
	if f.jobLogErr != nil {
		return "", f.jobLogErr
	}
	return f.Memory.JobLog(ctx, id)
}

// ciPullSetup is ticket #4 in In Progress with an open pull request from its branch, whose head on the
// platform is returned; the implementer's round on it is a later round.
func ciPullSetup(t *testing.T, runner agent.Runner, work *fakeWork) (*forge.Memory, *Service, string) {
	t.Helper()
	mem, svc := workSetup(t, runner, work, nil)
	ctx := context.Background()
	is, _ := mem.GetIssue(ctx, 4)
	branch := BranchName(4, is.Title)
	if _, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "x", Head: branch, Base: "main", Body: "Closes #4"}); err != nil {
		t.Fatal(err)
	}
	mem.Files[branch] = map[string]string{"x.go": "package x"}
	sha, err := mem.BranchHead(ctx, branch)
	if err != nil {
		t.Fatal(err)
	}
	return mem, svc, sha
}

// seedFailure gives commit sha a failed run of ci.yaml whose job "test" failed at "go test".
func seedFailure(mem *forge.Memory, sha string) {
	mem.SetRun(forge.Run{ID: 10, Status: forge.RunCompleted, Conclusion: forge.RunFailure, Commit: sha, Workflow: "ci.yaml", URL: "https://git/actions/runs/10"})
	mem.SetJobs(10, []forge.Job{testJob(1, 10)})
	mem.SetJobLog(1, testLog("FAIL\tgit/x"))
}

// implementerTask runs the implementer's round on a ticket with a pull request and returns its task;
// seed sets up the CI of the pull request's head, and wrap, when set, wraps the forge.
func implementerTask(t *testing.T, work *fakeWork, seed func(*forge.Memory, string), wrap func(*forge.Memory) Forge) (string, string, *bytes.Buffer) {
	t.Helper()
	if work == nil {
		work = &fakeWork{resumed: true, changed: [][]string{{"x.go"}}, merge: gitops.MergeResult{Merged: true}}
	}
	runner := &fakeRunner{res: agent.Result{Text: "COMMIT: fix: x (#4)\n\nFixed."}}
	mem, svc, sha := ciPullSetup(t, runner, work)
	if seed != nil {
		seed(mem, sha)
	}
	if wrap != nil {
		svc.T = wrap(mem)
	}
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	if ran, err := svc.RunState(context.Background(), 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if len(runner.calls) == 0 {
		t.Fatal("the agent did not run")
	}
	if req := fmt.Sprintf("%+v", runner.calls[0]); strings.Contains(req, "memory-token") { // AC-19
		t.Error("the agent's call holds the engine's token")
	}
	return runner.calls[0].Task, sha, &logs
}

func TestImplementerTaskHoldsTheCIFailureOfThePullRequestsHead(t *testing.T) {
	task, sha, logs := implementerTask(t, nil, seedFailure, nil)
	for _, want := range []string{"## CI failed on the pull request's head", "`" + sha + "`", "job `test`", "Failed step: `go test`", "https://git/actions/jobs/1", "FAIL\tgit/x"} {
		if !strings.Contains(task, want) {
			t.Errorf("task misses %q:\n%s", want, task)
		}
	}
	if i, j := strings.Index(task, "## CI failed"), strings.Index(task, "## Description of the pull request"); j >= 0 && i < j {
		t.Errorf("the CI section must come after the description")
	}
	if !strings.Contains(logs.String(), "CI failure added to the task") || !strings.Contains(logs.String(), "failed_jobs=1") ||
		strings.Contains(logs.String(), "FAIL\tgit/x") {
		t.Errorf("logs:\n%s", logs.String())
	}
}

// AC-23: the engine's local merge of the base moves the checked-out head; the section is about the
// pushed head.
func TestCIFailureNamesThePushedHeadNotTheLocalMerge(t *testing.T) {
	work := &fakeWork{resumed: true, changed: [][]string{{"x.go"}}, merge: gitops.MergeResult{Merged: true}, head: "1111111111111111111111111111111111111111"}
	task, sha, _ := implementerTask(t, work, func(mem *forge.Memory, sha string) {
		seedFailure(mem, sha)
		mem.SetRun(forge.Run{ID: 11, Status: forge.RunCompleted, Conclusion: forge.RunFailure, Commit: work.head, Workflow: "other.yaml"})
	}, nil)
	if len(work.merged) == 0 {
		t.Fatal("the round did not merge the base")
	}
	if !strings.Contains(task, "`"+sha+"`") || !strings.Contains(task, "job `test`") || strings.Contains(task, work.head) {
		t.Errorf("task:\n%s", task)
	}
}

func TestImplementerTaskIsUnchangedWithoutAFailure(t *testing.T) {
	baseline, _, _ := implementerTask(t, nil, nil, nil)
	if strings.Contains(baseline, "CI failed") {
		t.Fatalf("baseline holds a CI section:\n%s", baseline)
	}
	run := func(id int64, wf, status, conclusion string) func(*forge.Memory, string) {
		return func(mem *forge.Memory, sha string) {
			mem.SetRun(forge.Run{ID: id, Status: status, Conclusion: conclusion, Commit: sha, Workflow: wf})
			mem.SetJobs(id, []forge.Job{testJob(id*10, id)})
			mem.SetJobLog(id*10, testLog("FAIL"))
		}
	}
	both := func(a, b func(*forge.Memory, string)) func(*forge.Memory, string) {
		return func(mem *forge.Memory, sha string) { a(mem, sha); b(mem, sha) }
	}
	tests := []struct {
		name string
		seed func(*forge.Memory, string)
		wrap func(*forge.Memory) Forge
	}{
		{"all passed", both(run(1, "ci.yaml", forge.RunCompleted, forge.RunSuccess), run(2, "lint.yaml", forge.RunCompleted, forge.RunSuccess)), nil},
		{"in progress", run(1, "ci.yaml", forge.RunInProgress, ""), nil},
		{"rerun passed", both(run(1, "ci.yaml", forge.RunCompleted, forge.RunFailure), run(2, "ci.yaml", forge.RunCompleted, forge.RunSuccess)), nil},
		{"only the engine's workflow failed", run(1, "agents.yaml", forge.RunCompleted, forge.RunFailure), nil},
		{"runs not found", seedFailure, func(m *forge.Memory) Forge {
			return ciReadForge{Memory: m, commitRunsErr: fmt.Errorf("HTTP 404: %w", forge.ErrNotFound)}
		}},
		{"jobs not listed", seedFailure, func(m *forge.Memory) Forge { return jobsFailForge{m} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _, _ := implementerTask(t, nil, tt.seed, tt.wrap)
			if got != baseline {
				t.Errorf("task differs from the one with no CI read:\n%s", got)
			}
		})
	}
}

// jobsFailForge refuses to list a run's jobs.
type jobsFailForge struct{ *forge.Memory }

func (jobsFailForge) RunJobs(context.Context, int64) ([]forge.Job, error) {
	return nil, fmt.Errorf("HTTP 403: %w", forge.ErrForbidden)
}

func TestOneWorkflowFailedWhileAnotherRuns(t *testing.T) {
	task, _, _ := implementerTask(t, nil, func(mem *forge.Memory, sha string) {
		seedFailure(mem, sha)
		mem.SetRun(forge.Run{ID: 12, Status: forge.RunInProgress, Commit: sha, Workflow: "lint.yaml"})
	}, nil)
	if !strings.Contains(task, "job `test`") || strings.Contains(task, "lint.yaml") {
		t.Errorf("task:\n%s", task)
	}
}

func TestUnreadableJobLogStillRunsTheRound(t *testing.T) {
	task, _, logs := implementerTask(t, nil, seedFailure, func(m *forge.Memory) Forge {
		return ciReadForge{Memory: m, jobLogErr: fmt.Errorf("HTTP 403: %w", forge.ErrForbidden)}
	})
	if !strings.Contains(task, "job `test`") || !strings.Contains(task, "its log could not be read") && !strings.Contains(task, "Its log could not be read") {
		t.Errorf("task:\n%s", task)
	}
	if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), "job=1") || !strings.Contains(logs.String(), "issue=4") {
		t.Errorf("logs:\n%s", logs.String())
	}
}

func TestRefusedRunListIsLoggedWithTheIssue(t *testing.T) {
	_, _, logs := implementerTask(t, nil, seedFailure, func(m *forge.Memory) Forge {
		return ciReadForge{Memory: m, commitRunsErr: fmt.Errorf("HTTP 403: %w", forge.ErrForbidden)}
	})
	var line string
	for _, l := range strings.Split(logs.String(), "\n") {
		if strings.Contains(l, "cannot list the CI runs") {
			line = l
		}
	}
	if !strings.Contains(line, "level=WARN") || !strings.Contains(line, "issue=4") || !strings.Contains(line, "error=") {
		t.Errorf("warning = %q in:\n%s", line, logs.String())
	}
}

func TestForkPullRequestGetsNoCISection(t *testing.T) {
	_, svc := setup(t, &fakeRunner{})
	svc.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	if got := svc.prCIFailureTask(context.Background(), 4, forge.PullRequest{Head: "main", Fork: true}); got != nil {
		t.Errorf("fork: %q", got.String())
	}
}

// AC-1, AC-2 and AC-12 go through the real flow: the reviewer requests changes, a person comments
// `/ai fix`, and the CI of the commits they work on reaches each task.
func TestCIFailureReachesTheReviewerAndTheImplementerAfterAReview(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "COMMIT: x (#4)\n\nx"},
		{Text: "Missing a test.\nVERDICT: changes"},
		{Text: "COMMIT: y (#4)\n\ny"},
		{Text: "Fine.\nVERDICT: approve"},
		{Text: "COMMIT: z (#4)\n\nz"},
	}}
	mem, svc, _ := reviewSetup(t, runner)
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran { // implementer → In Review
		t.Fatalf("implementer: %t %v", ran, err)
	}
	seedFailure(mem, defaultHead) // the reviewed commit
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("reviewer: %t %v", ran, err)
	}
	if review := runner.tasks[1]; !strings.Contains(review, "## CI failed on the reviewed commit") || !strings.Contains(review, "`"+defaultHead+"`") ||
		!strings.Contains(review, "job `test`") || !strings.HasSuffix(strings.TrimSpace(review[:strings.Index(review, ciReviewAsk)+len(ciReviewAsk)]), ciReviewAsk) {
		t.Fatalf("review task:\n%s", review)
	}

	pr := mem.Pulls[0]
	mem.Files[pr.Head] = map[string]string{"x.go": "package x"}
	head, _ := mem.BranchHead(ctx, pr.Head)
	mem.SetRun(forge.Run{ID: 20, Status: forge.RunCompleted, Conclusion: forge.RunFailure, Commit: head, Workflow: "ci.yaml"})
	mem.SetJobs(20, []forge.Job{testJob(2, 20)})
	mem.SetJobLog(2, testLog("FAIL after review"))
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran { // AC-2: after the changes review
		t.Fatalf("rework: %t %v", ran, err)
	}
	if !strings.Contains(runner.tasks[2], "## CI failed on the pull request's head") || !strings.Contains(runner.tasks[2], "FAIL after review") {
		t.Fatalf("rework task:\n%s", runner.tasks[2])
	}

	if ran, err := svc.RunState(ctx, 4); err != nil || !ran { // the reviewer approves
		t.Fatalf("second review: %t %v", ran, err)
	}
	mem.AddComment(pr.Number, "dev", "/ai fix the tests fail") // AC-1
	if n, err := svc.HandleIssue(ctx, pr.Number); err != nil || n != 1 {
		t.Fatalf("HandleIssue on the PR = %d, %v", n, err)
	}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("implementer after fix: %t %v", ran, err)
	}
	fix := runner.tasks[4]
	for _, want := range []string{"the tests fail", "`" + head + "`", "Workflow `ci.yaml`, job `test`", "Failed step: `go test`", "https://git/actions/jobs/2", "FAIL after review"} {
		if !strings.Contains(fix, want) {
			t.Errorf("fix task misses %q:\n%s", want, fix)
		}
	}
}

func TestReviewTaskIsUnchangedWithoutAFailure(t *testing.T) {
	reviewTask := func(seed func(*forge.Memory)) string {
		runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: x (#4)\n\nx"}, {Text: "Fine.\nVERDICT: approve"}}}
		mem, svc, _ := reviewSetup(t, runner)
		ctx := context.Background()
		if _, err := svc.RunState(ctx, 4); err != nil {
			t.Fatal(err)
		}
		if seed != nil {
			seed(mem)
		}
		if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
			t.Fatalf("reviewer: %t %v", ran, err)
		}
		return runner.tasks[1]
	}
	baseline := reviewTask(nil)
	passed := reviewTask(func(mem *forge.Memory) {
		mem.SetRun(forge.Run{ID: 1, Status: forge.RunCompleted, Conclusion: forge.RunSuccess, Commit: defaultHead, Workflow: "ci.yaml"})
	})
	if passed != baseline || strings.Contains(baseline, "CI failed") {
		t.Errorf("review task with passed CI differs:\n%s", passed)
	}
}
