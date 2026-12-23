package dispatch

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/optin"
)

// optInRules are the rules of A-10 of #510.
var optInRules = []optin.Suite{
	{Name: "claude-it", Command: "make test-claude-it", Paths: []string{"harness/agents/**", "harness/prompts/**", "harness/claude.yaml"}},
	{Name: "sandbox-it", Command: "make test-sandbox-it", Paths: []string{"internal/sandbox/**", "cmd/harness/sandboxexec.go"}},
	{Name: "forge-it", Command: "make test-forge-it", Paths: []string{"internal/forge/**"}},
}

// testsEnv is ticket #4 with the harness's open pull request, which changes files, under optInRules.
type testsEnv struct {
	mem    *forge.Memory
	svc    *Service
	runner *scriptRunner
	work   *fakeWork
	pr     forge.PullRequest
	log    *bytes.Buffer
}

func newTestsEnv(t *testing.T, files ...string) *testsEnv {
	t.Helper()
	runner, work := &scriptRunner{}, &fakeWork{}
	mem, svc := workSetup(t, runner, work, nil)
	e := &testsEnv{mem: mem, svc: svc, runner: runner, work: work, log: &bytes.Buffer{}}
	svc.Log = slog.New(slog.NewTextHandler(e.log, nil))
	svc.AllowedUsers = []string{"dev", "owner"}
	svc.States.Project.OptInTests = optInRules
	pr, err := mem.CreatePullRequest(context.Background(), forge.PullRequest{Head: "ai/4-x", Base: "main", Title: "feat: x (#4)", Body: "Closes #4\n\nSummary."})
	if err != nil {
		t.Fatal(err)
	}
	e.pr = pr
	e.setFiles(pr.Number, files...)
	return e
}

func (e *testsEnv) setFiles(number int64, paths ...string) {
	c := forge.ChangedFiles{Complete: true}
	for _, p := range paths {
		c.Files = append(c.Files, forge.ChangedFile{Path: p})
	}
	if e.mem.PullFiles == nil {
		e.mem.PullFiles = map[int64]forge.ChangedFiles{}
	}
	e.mem.PullFiles[number] = c
}

// command posts `/ai <line>` by author on an issue and handles it.
func (e *testsEnv) command(t *testing.T, number int64, author, line string) {
	t.Helper()
	e.mem.AddComment(number, author, "/ai "+line)
	if _, err := e.svc.HandleIssue(context.Background(), number); err != nil {
		t.Fatalf("HandleIssue: %v", err)
	}
}

// body is the pull request's description now.
func (e *testsEnv) body() string {
	for _, p := range e.mem.Pulls {
		if p.Number == e.pr.Number {
			return p.Body
		}
	}
	return ""
}

// listed tells whether the block of the pull request lists the suite.
func (e *testsEnv) listed(suite string) bool {
	block, _ := nextactions.Current(e.body())
	return strings.Contains(block, "- `"+suite+"`: run ")
}

// sync brings the blocks of the ticket up to date.
func (e *testsEnv) sync() { e.svc.syncNext(context.Background(), 4) }

// noAgentNoBranch fails when a command ran an agent or wrote to a branch (FR-7).
func (e *testsEnv) noAgentNoBranch(t *testing.T) {
	t.Helper()
	if len(e.runner.tasks) != 0 || len(e.work.pushed) != 0 || len(e.work.commits) != 0 {
		t.Errorf("%d agent runs, pushes %v, commits %q", len(e.runner.tasks), e.work.pushed, e.work.commits)
	}
}

func TestTestsRunRecordsTheSuite(t *testing.T) {
	tests := []struct {
		name, line string
		suite      string
		files      []string
		reply      []string
		outcome    string
	}{
		{
			name: "AC-6 and AC-7 tests-run", line: "tests-run claude-it", suite: "claude-it", files: []string{"harness/claude.yaml"},
			reply: []string{"✅ Recorded `claude-it` (`make test-claude-it`) as run by @dev."}, outcome: optin.OutcomeRun,
		},
		{
			name: "AC-8 dismiss-tests with a reason", line: "dismiss-tests sandbox-it covered by #474", suite: "sandbox-it", files: []string{"internal/sandbox/a.go"},
			reply: []string{"Recorded `sandbox-it` as dismissed by @dev: covered by #474."}, outcome: optin.OutcomeDismissed,
		},
		{
			name: "dismiss-tests without a reason", line: "dismiss-tests sandbox-it", suite: "sandbox-it", files: []string{"internal/sandbox/a.go"},
			reply: []string{"Recorded `sandbox-it` as dismissed by @dev, with no reason given."}, outcome: optin.OutcomeDismissed,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newTestsEnv(t, tt.files...)
			e.sync()
			if !e.listed(tt.suite) {
				t.Fatalf("not listed before:\n%s", e.body())
			}
			e.command(t, e.pr.Number, "dev", tt.line)
			reply := lastComment(e.mem, e.pr.Number)
			for _, want := range tt.reply {
				if !strings.Contains(reply, want) || strings.Contains(reply, "ai-harness:refused") {
					t.Errorf("reply = %q, want %q", reply, want)
				}
			}
			recs := nextactions.Records(e.body())
			if len(recs) != 1 || recs[0].Suite != tt.suite || recs[0].By != "dev" || recs[0].Outcome != tt.outcome {
				t.Errorf("records = %+v in:\n%s", recs, e.body())
			}
			if e.listed(tt.suite) {
				t.Errorf("still listed:\n%s", e.body())
			}
			e.noAgentNoBranch(t)
			for _, want := range []string{"recorded an opt-in test suite", "issue=", "pull=", "suite=" + tt.suite, "author=dev"} {
				if !strings.Contains(e.log.String(), want) {
					t.Errorf("log misses %q:\n%s", want, e.log)
				}
			}
			// AC-17: a later push changes a matching path again; the suite stays recorded.
			e.setFiles(e.pr.Number, append(tt.files, "harness/prompts/x.md", "internal/sandbox/b.go")...)
			e.sync()
			if e.listed(tt.suite) {
				t.Errorf("listed after a later push:\n%s", e.body())
			}
		})
	}
}

func TestTestsRunRefuses(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		// arrange returns the number the command goes on.
		arrange func(t *testing.T, e *testsEnv) int64
		line    string
		reply   []string
	}{
		{
			name: "AC-9 an unknown suite lists the suites that apply", line: "tests-run nosuch",
			arrange: func(t *testing.T, e *testsEnv) int64 { return e.pr.Number },
			reply:   []string{"`nosuch` is not an opt-in test suite", "The suites that apply: `claude-it`."},
		},
		{
			name: "no suite named", line: "tests-run",
			arrange: func(t *testing.T, e *testsEnv) int64 { return e.pr.Number },
			reply:   []string{"Name the suite", "`claude-it`"},
		},
		{
			name: "a suite that does not apply", line: "dismiss-tests forge-it nope",
			arrange: func(t *testing.T, e *testsEnv) int64 { return e.pr.Number },
			reply:   []string{"`forge-it` does not apply", "The suites that apply: `claude-it`."},
		},
		{
			name: "no suite applies", line: "tests-run claude-it",
			arrange: func(t *testing.T, e *testsEnv) int64 { e.setFiles(e.pr.Number, "docs/usage.md"); return e.pr.Number },
			reply:   []string{"does not apply", "No suite applies"},
		},
		{
			name: "no rules", line: "tests-run claude-it",
			arrange: func(t *testing.T, e *testsEnv) int64 { e.svc.States.Project.OptInTests = nil; return e.pr.Number },
			reply:   []string{"declares no opt-in test suite"},
		},
		{
			name: "AC-12 on a ticket", line: "tests-run claude-it",
			arrange: func(t *testing.T, e *testsEnv) int64 { return 4 },
			reply:   []string{"works only on an open pull request the harness opened"},
		},
		{
			name: "AC-12 on a person's pull request", line: "tests-run claude-it",
			arrange: func(t *testing.T, e *testsEnv) int64 {
				pr, err := e.mem.CreatePullRequest(ctx, forge.PullRequest{Head: "carol/x", Base: "main", Author: "carol", Body: "Closes #4\n\nMine."})
				if err != nil {
					t.Fatal(err)
				}
				e.setFiles(pr.Number, "harness/claude.yaml")
				return pr.Number
			},
			reply: []string{"works only on an open pull request the harness opened"},
		},
		{
			name: "AC-12 on a merged pull request", line: "tests-run claude-it",
			arrange: func(t *testing.T, e *testsEnv) int64 {
				if err := e.mem.ClosePullRequest(ctx, e.pr.Number); err != nil {
					t.Fatal(err)
				}
				e.mem.Pulls[0].Merged = true
				return e.pr.Number
			},
			reply: []string{"works only on an open pull request the harness opened"},
		},
		{
			name: "AC-10 already recorded by another user", line: "dismiss-tests claude-it not needed",
			arrange: func(t *testing.T, e *testsEnv) int64 {
				e.command(t, e.pr.Number, "owner", "tests-run claude-it")
				return e.pr.Number
			},
			reply: []string{"`claude-it` is already recorded: run by @owner."},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newTestsEnv(t, "harness/claude.yaml")
			on := tt.arrange(t, e)
			before := e.body()
			e.command(t, on, "dev", tt.line)
			reply := lastComment(e.mem, on)
			for _, want := range append(tt.reply, "Nothing was written.", "ai-harness:refused") {
				if !strings.Contains(reply, want) {
					t.Errorf("reply misses %q:\n%s", want, reply)
				}
			}
			if e.body() != before {
				t.Errorf("description changed:\n%s\nwas:\n%s", e.body(), before)
			}
			e.noAgentNoBranch(t)
			for _, want := range []string{"refused to record an opt-in test suite", "author=dev", "suite=", "pull=", "reason="} {
				if !strings.Contains(e.log.String(), want) {
					t.Errorf("log misses %q:\n%s", want, e.log)
				}
			}
		})
	}
}

// AC-13: a user who may not command agents is ignored, and the suite stays listed.
func TestTestsRunIgnoresAUserWhoMayNotCommand(t *testing.T) {
	e := newTestsEnv(t, "harness/claude.yaml")
	e.sync()
	before := e.body()
	e.mem.AddComment(e.pr.Number, "stranger", "/ai tests-run claude-it")
	if n, err := e.svc.HandleIssue(context.Background(), e.pr.Number); err != nil || n != 0 {
		t.Fatalf("HandleIssue = %d, %v", n, err)
	}
	if e.body() != before || !e.listed("claude-it") || len(e.mem.Comments[e.pr.Number]) != 1 {
		t.Errorf("description:\n%s\ncomments %q", e.body(), e.mem.Comments[e.pr.Number])
	}
}

// AC-11: two commands for the same suite handled at once leave one record; the other is answered as
// already recorded. The package's recording mutex serialises them, so this holds under every interleaving of the
// two goroutines: whichever goes first records, the other reads its record.
func TestTestsRunTwoCommandsAtOnceWriteOneRecord(t *testing.T) {
	e := newTestsEnv(t, "harness/claude.yaml")
	e.mem.AddComment(e.pr.Number, "dev", "/ai tests-run claude-it")
	e.mem.AddComment(e.pr.Number, "owner", "/ai tests-run claude-it")
	cmds := Pending(listComments(t, e.mem, e.pr.Number), "ai-bot")
	if len(cmds) != 2 {
		t.Fatalf("pending = %+v", cmds)
	}
	var wg sync.WaitGroup
	errs := make([]error, len(cmds))
	for i, cmd := range cmds {
		cmd.Number = e.pr.Number
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = e.svc.recordTests(context.Background(), e.pr.Number, cmd)
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := strings.Count(e.body(), "<!-- ai-harness:tests-recorded "); n != 1 {
		t.Errorf("%d record lines:\n%s", n, e.body())
	}
	recorded, refused := 0, 0
	for _, c := range e.mem.Comments[e.pr.Number] {
		switch {
		case strings.Contains(c, "Recorded `claude-it`"):
			recorded++
		case strings.Contains(c, "is already recorded: run by @"):
			refused++
		}
	}
	if recorded != 1 || refused != 1 {
		t.Errorf("%d recorded, %d refused: %q", recorded, refused, e.mem.Comments[e.pr.Number])
	}
}

func TestTestsRunVerifiesItsWrite(t *testing.T) {
	ctx := context.Background()
	t.Run("another record lands in between: already recorded (EC-10)", func(t *testing.T) {
		e := newTestsEnv(t, "harness/claude.yaml")
		stale := e.body()
		e.svc.T = &dismissRaceForge{Memory: e.mem, after: func(n int64, _ string) {
			other := optin.RecordLine(optin.Record{Suite: "claude-it", Outcome: optin.OutcomeDismissed, By: "owner", Command: 1}, "")
			_ = e.mem.EditPullRequestBody(ctx, n, nextactions.InsertAbove(stale, other))
		}}
		e.command(t, e.pr.Number, "dev", "tests-run claude-it")
		if reply := lastComment(e.mem, e.pr.Number); !strings.Contains(reply, "already recorded: dismissed by @owner") {
			t.Errorf("reply = %q", reply)
		}
		if n := strings.Count(e.body(), "<!-- ai-harness:tests-recorded "); n != 1 {
			t.Errorf("%d records:\n%s", n, e.body())
		}
	})
	t.Run("AC-21 a concurrent write drops the record once: it is written again", func(t *testing.T) {
		e := newTestsEnv(t, "harness/claude.yaml")
		stale := e.body() + "\n\nedited"
		drops := 1
		e.svc.T = &dismissRaceForge{Memory: e.mem, after: func(n int64, _ string) {
			if drops > 0 {
				drops--
				_ = e.mem.EditPullRequestBody(ctx, n, stale)
			}
		}}
		e.command(t, e.pr.Number, "dev", "tests-run claude-it")
		if r, ok := optin.Find(nextactions.Records(e.body()), "claude-it"); !ok || r.By != "dev" || !strings.Contains(e.body(), "edited") {
			t.Errorf("description:\n%s", e.body())
		}
		if !strings.Contains(lastComment(e.mem, e.pr.Number), "✅ Recorded") {
			t.Errorf("reply = %q", lastComment(e.mem, e.pr.Number))
		}
	})
	t.Run("EC-11 a record always dropped fails the command and leaves it pending", func(t *testing.T) {
		e := newTestsEnv(t, "harness/claude.yaml")
		stale := e.body()
		e.svc.T = &dismissRaceForge{Memory: e.mem, after: func(n int64, _ string) { _ = e.mem.EditPullRequestBody(ctx, n, stale) }}
		e.mem.AddComment(e.pr.Number, "dev", "/ai tests-run claude-it")
		if _, err := e.svc.HandleIssue(ctx, e.pr.Number); err == nil || !strings.Contains(err.Error(), "overwritten") {
			t.Fatalf("HandleIssue = %v", err)
		}
		if got := Pending(listComments(t, e.mem, e.pr.Number), "ai-bot"); len(got) != 1 {
			t.Errorf("pending after the failure = %+v", got)
		}
	})
	t.Run("a failed listing fails the command and leaves it pending", func(t *testing.T) {
		e := newTestsEnv(t, "harness/claude.yaml")
		e.mem.PullFilesErr = forge.ErrNotFound
		e.mem.AddComment(e.pr.Number, "dev", "/ai tests-run claude-it")
		if _, err := e.svc.HandleIssue(ctx, e.pr.Number); err == nil {
			t.Fatal("HandleIssue succeeded")
		}
		if got := Pending(listComments(t, e.mem, e.pr.Number), "ai-bot"); len(got) != 1 {
			t.Errorf("pending after the failure = %+v", got)
		}
	})
}

// The help of an unknown command lists both commands, and their verbs are counted.
func TestTestsCommandsInTheHelp(t *testing.T) {
	e := newTestsEnv(t)
	e.command(t, 4, "dev", "nonsense")
	for _, want := range []string{"`/ai tests-run <suite>`", "`/ai dismiss-tests <suite> [reason]`"} {
		if !strings.Contains(lastComment(e.mem, 4), want) {
			t.Errorf("help misses %q: %q", want, lastComment(e.mem, 4))
		}
	}
	for _, verb := range []string{verbTestsRun, verbDismissTests} {
		known := false
		for _, v := range commandVerbs {
			known = known || v == verb
		}
		if !known {
			t.Errorf("commandVerbs = %q lacks %q", commandVerbs, verb)
		}
	}
}

// AC-14: a record marker in an agent's text is broken before it is posted, so it does not count.
// AC-28: an implementer round that rewrites the description keeps the record the description held,
// and the agent never sees it.
func TestARewrittenDescriptionKeepsTheRecords(t *testing.T) {
	ctx := context.Background()
	forged := optin.RecordLine(optin.Record{Suite: "sandbox-it", Outcome: optin.OutcomeRun, By: "eve", Command: 5}, "make test-sandbox-it")
	mem, _, runner, svc := reworkSetup(t, "COMMIT: docs: x (#4)\n\nDone.\n\nPR_DESCRIPTION:\n## Summary\n\nNew.\n\n"+forged, nil)
	svc.States.Project.OptInTests = optInRules
	pr := mem.Pulls[0]
	mem.PullFiles = map[int64]forge.ChangedFiles{pr.Number: {Complete: true, Files: []forge.ChangedFile{{Path: "harness/claude.yaml"}, {Path: "internal/sandbox/a.go"}}}}
	record := optin.RecordLine(optin.Record{Suite: "claude-it", Outcome: optin.OutcomeRun, By: "dev", Command: 3}, "make test-claude-it")
	if err := mem.EditPullRequestBody(ctx, pr.Number, nextactions.InsertAbove(pr.Body, record)); err != nil {
		t.Fatal(err)
	}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if strings.Contains(runner.tasks[0], "tests-recorded") {
		t.Errorf("the task shows a record:\n%s", runner.tasks[0])
	}
	body := mem.Pulls[0].Body
	recs := nextactions.Records(body)
	if len(recs) != 1 || recs[0].Suite != "claude-it" || !strings.Contains(body, "New.") {
		t.Errorf("records %+v in:\n%s", recs, body)
	}
	block, _ := nextactions.Current(body)
	if strings.Contains(block, "- `claude-it`") || !strings.Contains(block, "- `sandbox-it`") {
		t.Errorf("block:\n%s", block)
	}
	if !strings.Contains(body, "ai-harness: tests-recorded suite=sandbox-it") {
		t.Errorf("the agent's marker is not broken:\n%s", body)
	}
}

// The task of a later round strips nothing but the records from the description it shows.
func TestDescriptionTaskLeavesOutTheRecords(t *testing.T) {
	record := optin.RecordLine(optin.Record{Suite: "claude-it", Outcome: optin.OutcomeRun, By: "dev", Command: 3}, "make test-claude-it")
	s := descriptionTask(forge.PullRequest{Number: 900, Body: "Closes #4\n\nSummary.\n\n" + record + "\n"})
	if text := s.whole(); strings.Contains(text, "tests-recorded") || !strings.Contains(text, "Summary.") {
		t.Errorf("task:\n%s", text)
	}
}
