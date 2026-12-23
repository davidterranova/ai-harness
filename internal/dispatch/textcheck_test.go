package dispatch

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// textFilesIn lists the full-text files under the temporary directory tmp.
func textFilesIn(t *testing.T, tmp string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(tmp, agent.TextDirPrefix+"*", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return paths
}

// spoilTexts is a clock that, each time it is read, does spoil to every full-text file under tmp: the
// engine reads it after fitting the task and before the call (the usage-limit gate), so a file is
// spoiled once written and before it is checked (EC-1, EC-2).
func spoilTexts(t *testing.T, tmp string, spoiled *[]string, spoil func(path string) error) func() time.Time {
	return func() time.Time {
		for _, p := range textFilesIn(t, tmp) {
			if info, err := os.Lstat(p); err != nil || !info.Mode().IsRegular() {
				continue
			}
			if err := spoil(p); err != nil {
				t.Fatal(err)
			}
			*spoiled = append(*spoiled, p)
		}
		return time.Now()
	}
}

// probeFake is a TextProbe that answers with unreadable and err, and records its calls.
type probeFake struct {
	unreadable func(paths []string) string
	err        error
	reqs       []agent.Request
	paths      [][]string
}

func (p *probeFake) run(_ context.Context, req agent.Request, paths []string) (string, error) {
	p.reqs, p.paths = append(p.reqs, req), append(p.paths, paths)
	if p.unreadable == nil {
		return "", p.err
	}
	return p.unreadable(paths), p.err
}

// cutTask is a task whose discussion is cut, so its call relies on one full text.
func cutTask() task {
	return task{fixed(instructionsPart, "", "Implement it.\n"), discussionSection(bigComments(5, 11000))}
}

// #548 AC-5, AC-6, AC-7, AC-12, FR-3, FR-5, FR-6, EC-1, EC-2, NFR-2: a state run whose task names a full
// text that is removed, or replaced by a directory, once written starts no agent; the ticket gets
// ai/failed and a comment that names the part and the path; the log line is at error level with the
// issue, the agent, the part, the path and the error.
func TestAStateRunWhoseFullTextCannotBeReadStartsNoAgent(t *testing.T) {
	for name, spoil := range map[string]func(string) error{
		"removed":   os.Remove,
		"directory": func(p string) error { return errors.Join(os.Remove(p), os.Mkdir(p, 0o700)) },
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			runner := &fakeRunner{res: agent.Result{Text: implementerReport}}
			mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"x.go"}}}, nil)
			svc.Dir, svc.TempDir = t.TempDir(), t.TempDir()
			if err := mem.EditIssueBody(ctx, 4, strings.Repeat("b", taskLimit+1000)); err != nil {
				t.Fatal(err)
			}
			var logs bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
			var spoiled []string
			svc.Now = spoilTexts(t, svc.TempDir, &spoiled, spoil)
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if len(spoiled) != 1 {
				t.Fatalf("spoiled %v; want the one full text of the run", spoiled)
			}
			if len(runner.calls) != 0 {
				t.Errorf("the agent started %d times", len(runner.calls))
			}
			if is, _ := mem.GetIssue(ctx, 4); !is.HasLabel("ai/failed") || is.HasLabel("ai/working") {
				t.Errorf("labels = %v", is.Labels)
			}
			c := lastComment(mem, 4)
			if want := "could not read the full text of " + ticketBodyPart + " at `" + spoiled[0] + "`"; !strings.Contains(c, want) {
				t.Errorf("comment misses %q:\n%s", want, c)
			}
			wantNot(t, c, "command line is too large")
			var line string
			for _, l := range strings.Split(logs.String(), "\n") {
				if strings.Contains(l, "full text cannot be read") {
					line = l
				}
			}
			for _, w := range []string{"level=ERROR", "issue=4", "agent=implementer", `part="` + ticketBodyPart + `"`, "path=" + spoiled[0], "error="} {
				if !strings.Contains(line, w) {
					t.Errorf("log line misses %q: %s", w, line)
				}
			}
		})
	}
}

// #548 AC-8, FR-4, FR-5: a full text the engine can read but the job's sandbox cannot starts no call;
// the probe gets the call's request, with the run's full-text directory, and the file's path.
func TestAFullTextTheSandboxCannotReadStartsNoCall(t *testing.T) {
	runner := &stepRunner{}
	svc := textService(t, runner)
	probe := &probeFake{unreadable: func(paths []string) string { return paths[0] }}
	svc.TextProbe = probe.run
	_, err := svc.runAgent(context.Background(), 4, agent.Agent{Name: "implementer"}, cutTask(), nil, "")
	var tr *textReadError
	if !errors.As(err, &tr) || !agent.CannotStart(err) || len(runner.reqs) != 0 {
		t.Fatalf("err %v, %d calls; want a cannot-start *textReadError and no call", err, len(runner.reqs))
	}
	if len(probe.paths) != 1 || len(probe.paths[0]) != 1 || tr.path != probe.paths[0][0] || tr.part != discussionPart {
		t.Fatalf("probe paths %v, error %v; want the discussion's file", probe.paths, err)
	}
	if probe.reqs[0].Texts == "" || filepath.Dir(tr.path) != probe.reqs[0].Texts {
		t.Errorf("probe request texts %q; want the directory of %s", probe.reqs[0].Texts, tr.path)
	}
	if !strings.Contains(err.Error(), "inside the job's sandbox") {
		t.Errorf("err = %v; want it to say the sandbox cannot read it", err)
	}

	t.Run("the probe cannot run", func(t *testing.T) {
		runner := &stepRunner{}
		svc := textService(t, runner)
		svc.TextProbe = (&probeFake{err: errors.New("bwrap: no permission")}).run
		_, err := svc.runAgent(context.Background(), 4, agent.Agent{Name: "implementer"}, cutTask(), nil, "")
		if !errors.As(err, &tr) || tr.part != discussionPart || tr.path == "" || !strings.Contains(err.Error(), "bwrap: no permission") || len(runner.reqs) != 0 {
			t.Errorf("err %v, %d calls; want the first file named, the cause, and no call", err, len(runner.reqs))
		}
	})

	t.Run("the probe names a path it was not asked about", func(t *testing.T) {
		runner := &stepRunner{}
		svc := textService(t, runner)
		svc.TextProbe = (&probeFake{unreadable: func([]string) string { return "/elsewhere/x.md" }}).run
		_, err := svc.runAgent(context.Background(), 4, agent.Agent{Name: "implementer"}, cutTask(), nil, "")
		if !errors.As(err, &tr) || tr.part != discussionPart || tr.path == "/elsewhere/x.md" || !strings.Contains(err.Error(), "not asked about") || len(runner.reqs) != 0 {
			t.Errorf("err %v, %d calls; want the first file named, the unknown answer, and no call", err, len(runner.reqs))
		}
	})
}

// #548 AC-9, FR-7, EC-3: a call stopped at its turn limit whose full text is removed afterwards is not
// resumed; the run ends with the turn-limit stop, not resumed, for a reason that names the part and the
// path.
func TestATurnLimitResumeWhoseFullTextIsGoneDoesNotResume(t *testing.T) {
	runner := &stepRunner{}
	svc := textService(t, runner)
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	var removed string
	stop := atTurnLimit("implementer", sess1, 5, 1)
	stop.do = func() {
		removed = notedFiles(runner.reqs[0].Task)[0]
		if err := os.Remove(removed); err != nil {
			t.Fatal(err)
		}
	}
	runner.steps = []runStep{stop, finished("Done.", sess1, 1, 0)}
	g := &resumeGate{}
	_, err := svc.runAgent(context.Background(), 4, agent.Agent{Name: "implementer", MaxTurns: 5}, cutTask(), g, "")
	if len(runner.reqs) != 1 {
		t.Fatalf("%d calls; want no resumed call", len(runner.reqs))
	}
	var tl *agent.TurnLimitError
	if !errors.As(err, &tl) || g.used {
		t.Fatalf("err %v, resume used %t; want the turn-limit stop and the resume unused", err, g.used)
	}
	for _, w := range []string{"not resumed:", "could not read the full text of " + discussionPart + " at " + removed} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("err = %v; want %q", err, w)
		}
	}
	if !strings.Contains(logs.String(), "level=ERROR") || strings.Contains(logs.String(), "agent session resumed") {
		t.Errorf("log:\n%s\nwant the failed check at error level, and no resume", logs.String())
	}
}

// #548 AC-10, AC-11, EC-4, EC-5, NFR-3: a task that cuts nothing runs no check and no probe, and its
// call starts; a call without the job's sandbox (no probe) whose full text is readable starts.
func TestReadableOrNoFullTextsStartTheCall(t *testing.T) {
	t.Run("nothing cut", func(t *testing.T) {
		runner := &stepRunner{steps: []runStep{finished("Done.", sess1, 1, 0)}}
		svc := textService(t, runner)
		probe := &probeFake{}
		svc.TextProbe = probe.run
		if _, err := svc.runAgent(context.Background(), 4, agent.Agent{Name: "implementer"}, fixedTask(instructionsPart, "Implement it."), nil, ""); err != nil {
			t.Fatal(err)
		}
		if len(probe.reqs) != 0 || len(runner.reqs) != 1 {
			t.Errorf("probe %d, calls %d; want no probe and the call", len(probe.reqs), len(runner.reqs))
		}
	})
	t.Run("no sandbox", func(t *testing.T) {
		runner := &stepRunner{steps: []runStep{finished("Done.", sess1, 1, 0)}}
		svc := textService(t, runner)
		if _, err := svc.runAgent(context.Background(), 4, agent.Agent{Name: "implementer"}, cutTask(), nil, ""); err != nil {
			t.Fatal(err)
		}
		if len(runner.reqs) != 1 || len(notedFiles(runner.reqs[0].Task)) != 1 {
			t.Errorf("%d calls; want the call, with its full text", len(runner.reqs))
		}
	})
	t.Run("a readable full text in the sandbox", func(t *testing.T) {
		runner := &stepRunner{steps: []runStep{finished("Done.", sess1, 1, 0)}}
		svc := textService(t, runner)
		probe := &probeFake{}
		svc.TextProbe = probe.run
		if _, err := svc.runAgent(context.Background(), 4, agent.Agent{Name: "implementer"}, cutTask(), nil, ""); err != nil {
			t.Fatal(err)
		}
		if len(probe.reqs) != 1 || len(runner.reqs) != 1 {
			t.Errorf("probe %d, calls %d; want one of each", len(probe.reqs), len(runner.reqs))
		}
	})
}

// #548 FR-3, TD-2, TD-3: a check-retry resume relies on the files of the session it resumes, though its
// own task cuts nothing: with one removed, no call starts, and the run does not fall back to a fresh
// call. A session the run does not know adds nothing.
func TestACheckRetryResumeChecksTheResumedSessionsTexts(t *testing.T) {
	runner := &stepRunner{steps: []runStep{finished("Done.", sess1, 1, 0), finished("Again.", sess2, 1, 0)}}
	svc := textService(t, runner)
	ctx, done := svc.openTexts(context.Background())
	defer done()
	a := agent.Agent{Name: "implementer"}
	if _, err := svc.runAgent(ctx, 4, a, cutTask(), nil, ""); err != nil {
		t.Fatal(err)
	}
	path := notedFiles(runner.reqs[0].Task)[0]
	if got := textsOf(ctx).of(sess1); len(got) != 1 || got[0].Path != path || got[0].Part != discussionPart {
		t.Fatalf("session record %v; want the discussion's file", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	followUp := fixedTask(followUpPart, "A check failed.")
	if _, err := svc.runAgent(ctx, 4, a, followUp, nil, sess2); err != nil {
		t.Fatalf("resume of an unknown session: %v; want it to start", err)
	}
	_, err := svc.runAgent(ctx, 4, a, followUp, nil, sess1)
	var tr *textReadError
	if !errors.As(err, &tr) || tr.path != path || len(runner.reqs) != 2 {
		t.Errorf("err %v, %d calls; want a *textReadError for %s and no third call", err, len(runner.reqs), path)
	}
}

// #548 FR-3, TD-3: when a check-retry resume fails, its fresh fallback checks the call's own full
// texts again; a text removed during the failed resume starts no fresh call.
func TestTheFreshFallbackOfAFailedResumeChecksItsTexts(t *testing.T) {
	runner := &stepRunner{steps: []runStep{finished("Done.", sess1, 1, 0)}}
	svc := textService(t, runner)
	ctx, done := svc.openTexts(context.Background())
	defer done()
	a := agent.Agent{Name: "implementer"}
	if _, err := svc.runAgent(ctx, 4, a, cutTask(), nil, ""); err != nil {
		t.Fatal(err)
	}
	var own string
	fails := resumeFails(a.Name, 0)
	fails.do = func() {
		own = notedFiles(runner.reqs[1].Task)[0]
		if err := os.Remove(own); err != nil {
			t.Fatal(err)
		}
	}
	runner.steps = append(runner.steps, fails, finished("Fresh.", sess2, 1, 0))
	other := task{fixed(instructionsPart, "", "Implement it.\n"), discussionSection(bigComments(6, 11000))}
	_, err := svc.runAgent(ctx, 4, a, other, nil, sess1)
	var tr *textReadError
	if !errors.As(err, &tr) || tr.path != own || tr.part != discussionPart {
		t.Errorf("err %v; want a *textReadError for the discussion at %s", err, own)
	}
	if len(runner.reqs) != 2 || runner.reqs[1].Resume != sess1 {
		t.Errorf("%d calls; want the first call and the failed resume only", len(runner.reqs))
	}
}

// #548 AC-13, EC-9: a challenger nested in a state run that cut a part writes its own full text in the
// outer run's directory, which its call binds and the probe checks; the directory and the outer file
// are still there when it returns.
func TestANestedRunChecksTheOuterDirectory(t *testing.T) {
	runner := &stepRunner{steps: []runStep{finished("Done.", sess2, 1, 0)}}
	svc := textService(t, runner)
	probe := &probeFake{}
	svc.TextProbe = probe.run
	ctx, done := svc.openTexts(context.Background())
	defer done()
	outer, err := fitIn(ctx, task{clipped(designPart, rankDesign, "## Design\n\n", strings.Repeat("D", taskLimit+10), noLimit, "\n")})
	if err != nil || len(outer.files) != 1 {
		t.Fatalf("outer fit: %v, files %v", err, outer.files)
	}
	dir := textsOf(ctx).path()
	if _, err := svc.runAgent(ctx, 4, agent.Agent{Name: "challenger"}, cutTask(), nil, ""); err != nil {
		t.Fatal(err)
	}
	if len(probe.reqs) != 1 || probe.reqs[0].Texts != dir || runner.reqs[0].Texts != dir {
		t.Fatalf("probe %d, texts %v; want the outer directory %s bound and checked", len(probe.reqs), runner.reqs[0].Texts, dir)
	}
	for _, p := range probe.paths[0] {
		if filepath.Dir(p) != dir {
			t.Errorf("probed %s; want a file of the outer directory", p)
		}
	}
	if _, err := os.Stat(outer.files[0].Path); err != nil {
		t.Errorf("the outer run's file after the challenger: %v", err)
	}
}

// #548 FR-6: the advice of a full text that cannot be read names the part, the path and the cause.
func TestTheAdviceOfAnUnreadableFullText(t *testing.T) {
	err := &textReadError{part: discussionPart, path: "/tmp/harness-text-1/the-discussion-abc.md", err: os.ErrNotExist}
	advice := cannotStartAdvice(err, "comment `/ai retry`")
	for _, w := range []string{"could not read the full text of the discussion at `/tmp/harness-text-1/the-discussion-abc.md`", "file does not exist", "comment `/ai retry`", "no agent process started"} {
		if !strings.Contains(advice, w) {
			t.Errorf("advice misses %q: %s", w, advice)
		}
	}
	if !agent.CannotStart(err) {
		t.Error("a *textReadError does not match agent.ErrCannotStart")
	}
}
