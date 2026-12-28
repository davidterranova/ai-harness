package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

// asks is an implementer's reply that ends its round with a question, before any pull request.
var asks = agent.Result{Text: "NEEDS_INPUT: Which test?"}

const parentCIHeading = "## CI failed on the parent pull request #900"

// fixEnv is split ticket #5 in In Review with its parent pull request #900. The engine's push of the
// trunk merge moves the parent branch, as a real one does.
type fixEnv struct {
	mem    *forge.Memory
	svc    *Service
	runner *scriptRunner
	pr     forge.PullRequest
	logs   *bytes.Buffer
}

func newFixEnv(t *testing.T, replies ...agent.Result) *fixEnv {
	t.Helper()
	e := &fixEnv{runner: &scriptRunner{replies: replies}, logs: &bytes.Buffer{}}
	e.mem, e.svc = v8Setup(t, e.runner, &fakeWork{})
	e.pr = splitParent(t, e.mem, parentBranchOf5)
	e.instrument()
	return e
}

// instrument makes the trunk merge move the parent branch, and keeps the log.
func (e *fixEnv) instrument() {
	e.svc.States.Work = pushHook{&fakeWork{merge: gitops.MergeResult{Merged: true}}, func(string) { e.move() }}
	e.svc.Log = slog.New(slog.NewTextHandler(e.logs, nil))
}

// move pushes a commit to the parent branch.
func (e *fixEnv) move() { e.mem.MergeBranch(parentBranchOf5, "main") }

// head is the parent branch's commit.
func (e *fixEnv) head(t *testing.T) string {
	t.Helper()
	sha, err := e.mem.BranchHead(context.Background(), parentBranchOf5)
	if err != nil {
		t.Fatal(err)
	}
	return sha
}

// implement runs the implementer of the part the job opened and returns its task.
func (e *fixEnv) implement(t *testing.T) string {
	t.Helper()
	before := len(e.runner.tasks)
	if err := e.svc.RunOpened(context.Background()); err != nil {
		t.Fatalf("RunOpened: %v", err)
	}
	if len(e.runner.tasks) != before+1 {
		t.Fatalf("%d runs, want the implementer's one after %d", len(e.runner.tasks), before)
	}
	return e.runner.tasks[before]
}

// retry finishes a stopped fix round.
func (e *fixEnv) retry(t *testing.T) {
	t.Helper()
	command(t, e.mem, e.svc, "/ai retry")
	if ran, err := e.svc.RunState(context.Background(), 5); err != nil || !ran {
		t.Fatalf("RunState after the retry = %t, %v", ran, err)
	}
}

// claim is the claim of #5's fix round, and its index among the ticket's comments.
func (e *fixEnv) claim(t *testing.T) (string, int) {
	t.Helper()
	for i, c := range e.mem.Comments[5] {
		if strings.Contains(c, "ai-harness:fix-round") {
			return c, i
		}
	}
	t.Fatal("no claim")
	return "", 0
}

// forget takes the record of the commit out of the claim, as an engine before it left the claim.
func (e *fixEnv) forget(t *testing.T) {
	t.Helper()
	body, i := e.claim(t)
	old, _, ok := strings.Cut(body, "\n<!-- ai-harness:fix-commit ")
	if !ok {
		t.Fatalf("the claim holds no record:\n%s", body)
	}
	e.mem.Comments[5][i] = old
}

// humanReview submits a person's request for changes on the parent pull request.
func (e *fixEnv) humanReview(body string) {
	e.mem.AddReview(e.pr.Number, "dev", forge.ReviewRequestChanges, body)
}

func (e *fixEnv) rework(t *testing.T) {
	t.Helper()
	if moved, err := e.svc.Rework(context.Background(), 5); err != nil || !moved {
		t.Fatalf("Rework = %t, %v", moved, err)
	}
}

func (e *fixEnv) warned() bool { return strings.Contains(e.logs.String(), "level=WARN") }

// wantParentCI fails unless the task's one CI section is about commit sha of the parent pull request.
func wantParentCI(t *testing.T, task, sha string) {
	t.Helper()
	if strings.Count(task, "## CI failed on") != 1 || !strings.Contains(task, parentCIHeading) ||
		!strings.Contains(task, "CI failed on commit `"+sha+"`") || !strings.Contains(task, "FAIL\tgit/x") {
		t.Errorf("the task has no CI section about %s:\n%s", sha, task)
	}
}

func wantNoCI(t *testing.T, task string) {
	t.Helper()
	if strings.Contains(task, "CI failed on") {
		t.Errorf("the task has a CI section:\n%s", task)
	}
}

// AC-1 to AC-4, AC-13: each request that opens a fix part gives its implementer the CI failure of the
// request's commit, though the parent branch moves by the engine's merge and by a push after it.
func TestAFixPartGetsTheCIFailureOfTheRequestsCommit(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		// open makes the request and handles it, and returns the environment and the request's commit.
		open func(t *testing.T) (*fixEnv, string)
	}{
		{"/ai fix", func(t *testing.T) (*fixEnv, string) {
			e := newFixEnv(t, asks)
			sha := e.head(t)
			command(t, e.mem, e.svc, "/ai fix the failing test")
			return e, sha
		}},
		{"/ai fix, a push before its job", func(t *testing.T) (*fixEnv, string) {
			e := newFixEnv(t, asks)
			e.mem.AddComment(5, "dev", "/ai fix the failing test")
			e.move()
			sha := e.head(t)
			if n, err := e.svc.HandleIssue(ctx, 5); err != nil || n != 1 {
				t.Fatalf("HandleIssue = %d, %v", n, err)
			}
			return e, sha
		}},
		{"a person's review, a push before its job", func(t *testing.T) (*fixEnv, string) {
			e := newFixEnv(t, asks)
			sha := e.head(t)
			e.humanReview("The export is wrong.")
			e.move()
			e.rework(t)
			return e, sha
		}},
		{"the reviewer's review below the cap", func(t *testing.T) (*fixEnv, string) {
			e := newFixEnv(t, agent.Result{Text: fixReview}, asks)
			if ran, err := e.svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("reviewer: %t, %v", ran, err)
			}
			return e, defaultHead
		}},
		{"the reviewer's review at the cap", func(t *testing.T) (*fixEnv, string) {
			mem, svc, runner, pr := stoppedWithFixParts(t)
			runner.replies = append(runner.replies, asks)
			e := &fixEnv{mem: mem, svc: svc, runner: runner, pr: pr, logs: &bytes.Buffer{}}
			e.instrument()
			command(t, mem, svc, "/ai retry --rounds 2")
			return e, defaultHead
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, sha := tt.open(t)
			if e.head(t) == sha {
				t.Fatal("the parent branch did not move")
			}
			body, _ := e.claim(t)
			comments, _ := e.mem.ListComments(ctx, 5)
			_, _, source, _ := fixRoundClaim(comments, e.svc.Bot, 5, entryOf(t, e.mem))
			kind := sourceReview
			if strings.Contains(tt.name, "/ai fix") {
				kind = sourceComment
			}
			if want := fmt.Sprintf("**ai-harness**: opening the fix part for this request.\n\n<!-- ai-harness:fix-round #5 entry=%d source=%s:%d -->\n<!-- ai-harness:fix-commit #5 entry=%d pull=900 commit=%s -->",
				entryOf(t, e.mem), kind, source, entryOf(t, e.mem), sha); body != want {
				t.Errorf("claim:\n%s\nwant:\n%s", body, want)
			}
			if part := onlyPart(t, e.mem); strings.Contains(part.Body, "fix-commit") || strings.Contains(part.Body, sha) {
				t.Errorf("the part's description holds the record:\n%s", part.Body)
			}
			e.move()
			seedFailure(e.mem, sha) // AC-10: the run fails after the request, before the round
			wantParentCI(t, e.implement(t), sha)
			if e.warned() {
				t.Errorf("logs:\n%s", e.logs)
			}
		})
	}
}

// entryOf is #5's latest stay in In Review.
func entryOf(t *testing.T, mem *forge.Memory) int64 {
	t.Helper()
	events, err := mem.LabelEvents(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	return entryID(events, "status/in-review")
}

// AC-5, AC-6, NFR-1, NFR-2, NFR-6: the section's text, its limits with four failed jobs, and its log.
func TestTheParentCISection(t *testing.T) {
	e := newFixEnv(t, asks)
	sha := e.head(t)
	command(t, e.mem, e.svc, "/ai fix the failing test")
	seedFailure(e.mem, sha)
	var jobs []forge.Job
	for id := int64(1); id <= 4; id++ {
		j := testJob(id, 10)
		j.Name = fmt.Sprintf("job%d", id)
		jobs = append(jobs, j)
		e.mem.SetJobLog(id, strings.Repeat(stamp(3, 0)+strings.Repeat("x", 80)+"\n", 500))
	}
	e.mem.SetJobs(10, jobs)

	task := e.implement(t)

	_, section, _ := strings.Cut(task, parentCIHeading+"\n\n")
	intro, _, _ := strings.Cut(section, "\n")
	want := "CI failed on commit `" + sha + "` of the parent pull request #900, the commit this fix was asked on: 4 failed jobs." +
		" This part has no pull request yet. Its branch may hold later commits of the parent branch, so the failure may already be fixed there." +
		" Below is the end of each failed step's output, as the platform masks it."
	if intro != want {
		t.Errorf("intro:\n%s\nwant:\n%s", intro, want)
	}
	if strings.Contains(task, "the pull request's head") {
		t.Error("the failure reads as one of the part's own pull request")
	}
	blocks := codeBlocks(section)
	total := 0
	for _, b := range blocks[:min(3, len(blocks))] {
		total += len(b)
	}
	if strings.Count(section, "xxxx\n```") != 3 || total > ciLogLimit {
		t.Errorf("%d bytes of log output in the first blocks of %d", total, len(blocks))
	}
	for _, j := range jobs {
		if !strings.Contains(section, "job `"+j.Name+"`") {
			t.Errorf("the section does not name %s", j.Name)
		}
	}
	part := onlyPart(t, e.mem)
	var line string
	for _, l := range strings.Split(e.logs.String(), "\n") {
		if strings.Contains(l, "CI failure added to the task") {
			line = l
		}
	}
	for _, w := range []string{fmt.Sprintf("issue=%d", part.Number), "commit=" + sha, "failed_jobs=4", "parent_pull=900"} {
		if !strings.Contains(line, w) {
			t.Errorf("the log line misses %q: %s", w, line)
		}
	}
	if strings.Contains(e.logs.String(), "xxxx") {
		t.Error("the log holds CI output")
	}
}

// AC-9: a failed job whose log cannot be read is named, with a note.
func TestTheParentCISectionWithAnUnreadableLog(t *testing.T) {
	e := newFixEnv(t, asks)
	sha := e.head(t)
	command(t, e.mem, e.svc, "/ai fix the failing test")
	seedFailure(e.mem, sha)
	e.svc.T = ciReadForge{Memory: e.mem, jobLogErr: forge.ErrForbidden}
	if task := e.implement(t); !strings.Contains(task, parentCIHeading) || !strings.Contains(task, "job `test`") || !strings.Contains(task, "Its log could not be read.") {
		t.Errorf("task:\n%s", task)
	}
}

// headFails refuses the first read of a branch's head, the one for the request's commit.
type headFails struct {
	*forge.Memory
	reads int
}

func (f *headFails) BranchHead(ctx context.Context, branch string) (string, error) {
	if f.reads++; f.reads == 1 {
		return "", errors.New("HTTP 500")
	}
	return f.Memory.BranchHead(ctx, branch)
}

// partsFail refuses to list the parts of a ticket, once the part exists.
type partsFail struct{ *forge.Memory }

func (partsFail) ListParts(context.Context, int64) ([]forge.Issue, error) {
	return nil, errors.New("HTTP 500")
}

// AC-7, AC-8, AC-11, AC-15, AC-18: the part opens and its task is the same as with no CI at all.
func TestTheTaskOfAFixPartWithoutAParentCISection(t *testing.T) {
	fix := func(t *testing.T, e *fixEnv) { command(t, e.mem, e.svc, "/ai fix the failing test") }
	review := func(t *testing.T, e *fixEnv) { e.humanReview("The export is wrong."); e.rework(t) }
	reviewOn := func(commit string) func(*testing.T, *fixEnv) {
		return func(t *testing.T, e *fixEnv) {
			e.humanReview("The export is wrong.")
			e.mem.Reviews[e.pr.Number][0].Commit = commit
			e.rework(t)
		}
	}
	task := func(t *testing.T, open func(*testing.T, *fixEnv), seed func(*testing.T, *fixEnv, string)) (string, *fixEnv) {
		e := newFixEnv(t, asks)
		sha := e.head(t)
		open(t, e)
		if seed != nil {
			seed(t, e, sha)
		}
		return e.implement(t), e
	}
	fails := func(_ *testing.T, e *fixEnv, sha string) { seedFailure(e.mem, sha) }
	tests := []struct {
		name string
		base func(*testing.T, *fixEnv) // the request of the baseline
		open func(*testing.T, *fixEnv) // the request, base when nil
		seed func(*testing.T, *fixEnv, string)
		warn string
	}{
		{name: "every run passed (AC-7)", base: fix, seed: func(_ *testing.T, e *fixEnv, sha string) {
			e.mem.SetRun(forge.Run{ID: 1, Status: forge.RunCompleted, Conclusion: forge.RunSuccess, Commit: sha, Workflow: "ci.yaml"})
		}},
		{name: "the rerun passed (AC-7, EC-5)", base: fix, seed: func(_ *testing.T, e *fixEnv, sha string) {
			seedFailure(e.mem, sha)
			e.mem.SetRun(forge.Run{ID: 11, Status: forge.RunCompleted, Conclusion: forge.RunSuccess, Commit: sha, Workflow: "ci.yaml"})
		}},
		{name: "the runs are refused (AC-8)", base: fix, seed: func(_ *testing.T, e *fixEnv, sha string) {
			seedFailure(e.mem, sha)
			e.svc.T = ciReadForge{Memory: e.mem, commitRunsErr: forge.ErrForbidden}
		}, warn: "cannot list the CI runs"},
		{name: "the parts cannot be listed (NFR-4)", base: fix, seed: func(_ *testing.T, e *fixEnv, sha string) {
			seedFailure(e.mem, sha)
			e.svc.T = partsFail{e.mem}
		}, warn: "commit of the fix request is unknown"},
		{name: "a fork, /ai fix (AC-11)", base: fix, open: func(t *testing.T, e *fixEnv) {
			e.mem.Pulls[0].Fork = true
			fix(t, e)
		}, seed: fails, warn: "comes from a fork"},
		{name: "a fork, a review (AC-11)", base: review, open: func(t *testing.T, e *fixEnv) {
			e.mem.Pulls[0].Fork = true
			review(t, e)
		}, seed: fails, warn: "comes from a fork"},
		{name: "a review with no commit (AC-15)", base: review, open: reviewOn(""), seed: fails, warn: "records no commit"},
		{name: "a review with a short hash (AC-15)", base: review, open: reviewOn(hashA[:12]), seed: fails, warn: "not a full commit hash"},
		{name: "the head cannot be read (NFR-4)", base: fix, open: func(t *testing.T, e *fixEnv) {
			e.svc.T = &headFails{Memory: e.mem}
			fix(t, e)
			e.svc.T = e.mem
		}, seed: fails, warn: "HTTP 500"},
		{name: "a part opened before the record, /ai fix (AC-18)", base: fix, seed: func(t *testing.T, e *fixEnv, sha string) {
			seedFailure(e.mem, sha)
			e.forget(t)
		}, warn: "records no commit"},
		{name: "a part opened before the record, a review (AC-18)", base: review, seed: func(t *testing.T, e *fixEnv, sha string) {
			seedFailure(e.mem, sha)
			e.forget(t)
		}, warn: "records no commit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			baseline, _ := task(t, tt.base, nil)
			wantNoCI(t, baseline)
			open := tt.open
			if open == nil {
				open = tt.base
			}
			got, e := task(t, open, tt.seed)
			if got != baseline {
				t.Errorf("the task differs from the one with no CI:\n%s\nwant:\n%s", got, baseline)
			}
			if logs := e.logs.String(); tt.warn != "" && (!e.warned() || !strings.Contains(logs, tt.warn)) || tt.warn == "" && e.warned() {
				t.Errorf("want a warning with %q; logs:\n%s", tt.warn, logs)
			}
		})
	}
}

// editFails refuses to edit a claim of a fix round.
type editFails struct{ *forge.Memory }

func (f editFails) EditComment(ctx context.Context, id int64, body string) error {
	if strings.Contains(body, "ai-harness:fix-commit") {
		return errors.New("HTTP 500")
	}
	return f.Memory.EditComment(ctx, id, body)
}

// AC-14, AC-21, EC-2, EC-10, TD-6: a round that stopped after its claim and the pushed trunk merge is
// finished by `/ai retry` with the commit of the original request, or with none; never the head then.
func TestARetriedFixRoundKeepsTheRequestsCommit(t *testing.T) {
	fix := func(t *testing.T, e *fixEnv) { command(t, e.mem, e.svc, "/ai fix the failing test") }
	review := func(t *testing.T, e *fixEnv) { e.humanReview("The export is wrong."); e.rework(t) }
	tests := []struct {
		name     string
		open     func(*testing.T, *fixEnv)
		forget   bool
		editFail bool
		want     bool
	}{
		{name: "/ai fix (AC-14)", open: fix, want: true},
		{name: "a review (AC-14)", open: review, want: true},
		{name: "/ai fix without a record (AC-21)", open: fix, forget: true},
		{name: "a review without a record is completed", open: review, forget: true, want: true},
		{name: "a review whose claim cannot be edited", open: review, forget: true, editFail: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newFixEnv(t, asks)
			flaky := &partFails{Memory: e.mem, fail: true}
			e.svc.T = flaky
			sha := e.head(t)
			tt.open(t, e)
			if ps, _ := e.mem.ListParts(context.Background(), 5); len(ps) != 0 {
				t.Fatalf("parts %v: the round did not stop", ps)
			}
			if tt.forget {
				e.forget(t)
			}
			e.move()
			late := e.head(t)
			e.svc.T = e.mem
			if tt.editFail {
				e.svc.T = editFails{e.mem}
			}
			e.logs.Reset()
			e.retry(t)
			onlyPart(t, e.mem)
			seedFailure(e.mem, sha)
			e.mem.SetRun(forge.Run{ID: 20, Status: forge.RunCompleted, Conclusion: forge.RunFailure, Commit: late, Workflow: "late.yaml"})
			e.mem.SetJobs(20, []forge.Job{testJob(2, 20)})
			task := e.implement(t)
			if tt.want {
				wantParentCI(t, task, sha)
			} else {
				wantNoCI(t, task)
			}
			if e.warned() == tt.want {
				t.Errorf("warned = %t; logs:\n%s", e.warned(), e.logs)
			}
		})
	}
}

// AC-12, AC-16, EC-7: a round after a question has the section too, until the part has its own pull
// request; then only that pull request's head counts.
func TestLaterRoundsOfAFixPart(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		name             string
		ownPull, ownFail bool
	}{
		{name: "no pull request yet (AC-16)"},
		{name: "its own pull request, CI passed (AC-12)", ownPull: true},
		{name: "its own pull request, CI failed (AC-12)", ownPull: true, ownFail: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newFixEnv(t, asks, asks)
			sha := e.head(t)
			command(t, e.mem, e.svc, "/ai fix the failing test")
			seedFailure(e.mem, sha)
			wantParentCI(t, e.implement(t), sha)
			part := onlyPart(t, e.mem)
			own := ""
			if tt.ownPull {
				branch := BranchName(part.Number, part.Title)
				if err := e.mem.CreateBranch(ctx, parentBranchOf5, branch, "fix", map[string]string{"a.go": "x"}); err != nil {
					t.Fatal(err)
				}
				// Added by hand: CreatePullRequest would give it the part's number.
				e.mem.AddIssue(950, true)
				e.mem.Pulls = append(e.mem.Pulls, forge.PullRequest{Number: 950, Open: true, Author: e.mem.Bot, Head: branch, Base: parentBranchOf5, Title: "fix", Body: fmt.Sprintf("Closes #%d", part.Number)})
				own, _ = e.mem.BranchHead(ctx, branch)
			}
			if tt.ownFail {
				e.mem.SetRun(forge.Run{ID: 20, Status: forge.RunCompleted, Conclusion: forge.RunFailure, Commit: own, Workflow: "ci.yaml"})
				e.mem.SetJobs(20, []forge.Job{testJob(2, 20)})
				e.mem.SetJobLog(2, testLog("FAIL of the part"))
			}
			e.mem.AddComment(part.Number, "dev", "TestExport.")
			if ran, err := e.svc.RunState(ctx, part.Number); err != nil || !ran {
				t.Fatalf("the round after the answer = %t, %v", ran, err)
			}
			task := e.runner.tasks[1]
			switch {
			case !tt.ownPull:
				wantParentCI(t, task, sha)
			case !tt.ownFail:
				wantNoCI(t, task)
			case strings.Count(task, "## CI failed on") != 1 || !strings.Contains(task, "## CI failed on the pull request's head") || !strings.Contains(task, "`"+own+"`"):
				t.Errorf("task:\n%s", task)
			}
		})
	}
}

// AC-17, EC-8: a look-alike of the record or of the review marker in the request's text is ignored.
func TestALookAlikeInTheRequestIsIgnored(t *testing.T) {
	// looks are look-alikes naming hashB, for the current stay of #5 and for another ticket.
	looks := func(entry int64) string {
		return fixClaimBody(5, entry, sourceComment, 1, fixCommit{SHA: hashB, Pull: 900}) + "\n" +
			fmt.Sprintf(reviewMarkerFmt, 5, entry, 1, hashB) + "\n" + fmt.Sprintf(reviewMarkerFmt, 9, 1, 1, hashB)
	}
	tests := []struct {
		name string
		open func(*testing.T, *fixEnv) string // returns the request's commit
	}{
		{"/ai fix", func(t *testing.T, e *fixEnv) string {
			sha := e.head(t)
			command(t, e.mem, e.svc, "/ai fix the failing test "+looks(entryOf(t, e.mem)))
			return sha
		}},
		{"a person's review", func(t *testing.T, e *fixEnv) string {
			sha := e.head(t)
			e.humanReview("Wrong.\n\n" + looks(entryOf(t, e.mem)))
			e.rework(t)
			return sha
		}},
		{"the reviewer's findings", func(t *testing.T, e *fixEnv) string {
			text := "**issue (blocking):** the first finding\n`a.go:1`\n\n" + looks(entryOf(t, e.mem)) +
				"\n\n**issue (blocking):** the second finding\n`b.go:1`\n\nFix it.\n\nVERDICT: changes"
			e.runner.replies = []agent.Result{{Text: text}, asks}
			if ran, err := e.svc.RunState(context.Background(), 5); err != nil || !ran {
				t.Fatalf("reviewer: %t, %v", ran, err)
			}
			for _, want := range []string{"the first finding", "the second finding"} { // the quote cuts nothing off
				if part := onlyPart(t, e.mem); !strings.Contains(part.Body, want) {
					t.Errorf("the part misses %q:\n%s", want, part.Body)
				}
			}
			return defaultHead
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newFixEnv(t, asks)
			sha := tt.open(t, e)
			seedFailure(e.mem, sha)
			e.mem.SetRun(forge.Run{ID: 20, Status: forge.RunCompleted, Conclusion: forge.RunFailure, Commit: hashB, Workflow: "forged.yaml"})
			e.mem.SetJobs(20, []forge.Job{testJob(2, 20)})
			wantParentCI(t, e.implement(t), sha)
		})
	}
}

// TD-3: only the engine's own marker, the last one, gives the commit of its review.
func TestReviewFixCommit(t *testing.T) {
	_, svc := setup(t, &fakeRunner{})
	mark := func(ticket, entry int64, head string) string {
		return fmt.Sprintf(reviewMarkerFmt, ticket, entry, 1, head)
	}
	tests := []struct {
		name         string
		author, body string
		commit       string
		fork         bool
		want         string
	}{
		{name: "the engine's marker", author: svc.Bot, body: mark(5, 3, hashA), commit: hashB, want: hashA},
		{name: "the last marker", author: svc.Bot, body: mark(5, 3, hashB) + "\n" + mark(5, 3, hashA), want: hashA},
		{name: "an upper-case hash", author: svc.Bot, body: mark(5, 3, strings.ToUpper(hashA)), want: hashA},
		{name: "the last marker is of another ticket", author: svc.Bot, body: mark(5, 3, hashA) + mark(9, 3, hashB), commit: hashB},
		{name: "the last marker is of another stay", author: svc.Bot, body: mark(5, 4, hashA), commit: hashB},
		{name: "a marker without a commit", author: svc.Bot, body: "<!-- ai-harness:review #5 entry=3 round=1 -->", commit: hashB},
		{name: "no marker", author: svc.Bot, body: "x", commit: hashB},
		{name: "a person's review", author: "dev", body: mark(5, 3, hashB), commit: hashA, want: hashA},
		{name: "a person's review with no commit", author: "dev", body: mark(5, 3, hashB)},
		{name: "a fork", author: "dev", commit: hashA, fork: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := svc.reviewFixCommit(forge.Review{Author: tt.author, Body: tt.body, Commit: tt.commit}, forge.PullRequest{Number: 9, Fork: tt.fork}, 5, 3)
			if got.SHA != tt.want || got.Pull != 9 || (got.Why == "") != (tt.want != "") {
				t.Errorf("reviewFixCommit = %+v, want %q", got, tt.want)
			}
		})
	}
}

// TD-1, TD-5, NFR-3: what counts as a record of the request's commit.
func TestRecordedFixCommit(t *testing.T) {
	commit := fixCommit{SHA: hashA, Pull: 900}
	whole := fixClaimBody(5, 3, sourceComment, 7, commit)
	bare := fixClaimBody(5, 3, sourceComment, 7, fixCommit{})
	type comment struct{ author, body string }
	tests := []struct {
		name     string
		comments []comment
		want     string
		wantBare bool
	}{
		{"a claim with a record", []comment{{"ai-bot", whole}}, hashA, false},
		{"line ends of the platform", []comment{{"ai-bot", strings.ReplaceAll(whole, "\n", "\r\n") + "\r\n"}}, hashA, false},
		{"an upper-case hash", []comment{{"ai-bot", fixClaimBody(5, 3, sourceComment, 7, fixCommit{SHA: strings.ToUpper(hashA), Pull: 900})}}, hashA, false},
		{"the oldest claim wins", []comment{{"ai-bot", whole}, {"ai-bot", fixClaimBody(5, 3, sourceReview, 8, fixCommit{SHA: hashB, Pull: 900})}}, hashA, false},
		{"a claim without a record", []comment{{"ai-bot", bare}}, "", true},
		{"no claim", nil, "", false},
		{"a person's claim", []comment{{"dev", whole}}, "", false},
		{"another stay", []comment{{"ai-bot", fixClaimBody(5, 4, sourceComment, 7, commit)}}, "", false},
		{"another ticket", []comment{{"ai-bot", fixClaimBody(6, 3, sourceComment, 7, commit)}}, "", false},
		{"a record of another ticket", []comment{{"ai-bot", bare + "\n" + fmt.Sprintf(fixCommitFmt, 6, 3, 900, hashA)}}, "", false},
		{"a record of another stay", []comment{{"ai-bot", bare + "\n" + fmt.Sprintf(fixCommitFmt, 5, 4, 900, hashA)}}, "", false},
		{"a short hash", []comment{{"ai-bot", bare + "\n" + fmt.Sprintf(fixCommitFmt, 5, 3, 900, hashA[:12])}}, "", false},
		{"text before the claim", []comment{{"ai-bot", "A report.\n\n" + whole}}, "", false},
		{"text after the claim", []comment{{"ai-bot", whole + "\n\nMore."}}, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cs []forge.Comment
			for i, c := range tt.comments {
				cs = append(cs, forge.Comment{ID: int64(i + 1), Author: c.author, Body: c.body})
			}
			got, isBare := recordedFixCommit(cs, "ai-bot", 5, 3)
			if got.SHA != tt.want || isBare != tt.wantBare || (got.Why == "") != (tt.want != "") || tt.want != "" && got.Pull != 900 {
				t.Errorf("recordedFixCommit = %+v, bare %t; want %q, %t", got, isBare, tt.want, tt.wantBare)
			}
		})
	}
}

// TD-5: an issue whose body copies a fix part's marker is not that part, and gets no section.
func TestAnIssueThatCopiesAFixPartsMarkerGetsNoCI(t *testing.T) {
	e := newFixEnv(t, asks)
	sha := e.head(t)
	command(t, e.mem, e.svc, "/ai fix the failing test")
	seedFailure(e.mem, sha)
	part := onlyPart(t, e.mem)
	if got := e.svc.fixPartCIFailureTask(context.Background(), part); len(got) != 1 {
		t.Fatalf("the part itself: %q", got.String())
	}
	if got := e.svc.fixPartCIFailureTask(context.Background(), forge.Issue{Number: 77, Body: part.Body}); got != nil {
		t.Errorf("the copy: %q", got.String())
	}
	if !e.warned() {
		t.Error("no warning for the copy")
	}
}

// beforePart shows a forge as it was before the part's first run: the part has no comment yet.
type beforePart struct {
	*forge.Memory
	part int64
}

func (f beforePart) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	if n == f.part {
		return nil, nil
	}
	return f.Memory.ListComments(ctx, n)
}

// AC-19, NFR-7: a replay of a fix part's first run builds the real task, also once the parent pull
// request is merged, and reads the CI as the platform gives it then.
func TestReplayRequestMatchesTheRealFirstRunOfAFixPart(t *testing.T) {
	ctx := context.Background()
	e := newFixEnv(t, asks)
	sha := e.head(t)
	command(t, e.mem, e.svc, "/ai fix the failing test")
	seedFailure(e.mem, sha)
	real := e.implement(t)
	wantParentCI(t, real, sha)
	if len(savedLogs(real)) != 1 { // AC-6 of #658
		t.Errorf("the fix part's task names no saved log:\n%s", real)
	}
	part := onlyPart(t, e.mem)
	e.mem.Pulls[0].Open, e.mem.Pulls[0].Merged = false, true

	replay := *e.svc
	replay.T = beforePart{e.mem, part.Number}
	spec := ReplaySpec{Ticket: part.Number, Agent: "implementer", Round: 1}
	ctx, closeTexts := replay.OpenTexts(ctx) // as the eval does
	defer closeTexts()
	got, err := replay.ReplayRequest(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	// Each run has a directory of its own for the saved logs.
	dirs := regexp.MustCompile("`[^`]*/" + agent.TextDirPrefix + `\d+/`)
	if dirs.ReplaceAllString(got.Request.Task, "`DIR/") != dirs.ReplaceAllString(real, "`DIR/") {
		t.Errorf("replayed task differs from the real one\n--- real\n%s\n--- replay\n%s", real, got.Request.Task)
	}

	e.mem.SetRun(forge.Run{ID: 11, Status: forge.RunCompleted, Conclusion: forge.RunSuccess, Commit: sha, Workflow: "ci.yaml"})
	if got, err = replay.ReplayRequest(ctx, spec); err != nil {
		t.Fatal(err)
	}
	wantNoCI(t, got.Request.Task)
}
