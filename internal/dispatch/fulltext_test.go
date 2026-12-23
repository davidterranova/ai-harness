package dispatch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// textService is a Service on runner whose full texts go to a temporary directory of the test.
func textService(t *testing.T, runner agent.Runner) *Service {
	t.Helper()
	_, svc := setup(t, runner)
	svc.Dir, svc.TempDir = t.TempDir(), t.TempDir()
	return svc
}

// notedFiles are the paths the notes of a task name.
var notedFile = regexp.MustCompile("is in `([^`]+)`: read it with `Read`, in pieces with `offset` and `limit`")

func notedFiles(task string) []string {
	var paths []string
	for _, m := range notedFile.FindAllStringSubmatch(task, -1) {
		paths = append(paths, m[1])
	}
	return paths
}

// entriesOf lists what dir holds; nothing for a directory that is gone.
func entriesOf(t *testing.T, dir string) []string {
	t.Helper()
	var names []string
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && p != dir {
			names = append(names, p)
		}
		return nil
	})
	return names
}

// bigComments are n comments of size bytes each, every one ending with its own marker.
func bigComments(n, size int) []forge.Comment {
	var cs []forge.Comment
	for i := range n {
		marker := "END-" + string(rune('A'+i))
		cs = append(cs, forge.Comment{Author: "dev", Body: strings.Repeat("c", size-len(marker)) + marker})
	}
	return cs
}

// AC-5, EC-9, FR-5: fit cuts one part and leaves another out; each note names a file holding that
// part's whole text, with its size and the advice to read it in pieces.
func TestFitNamesTheFullTextOfEachCutPart(t *testing.T) {
	svc := textService(t, &stepRunner{})
	ctx, done := svc.openTexts(context.Background())
	defer done()
	design := strings.Repeat("D", 3000)
	discussionText := strings.Repeat("x", 3000)
	tk := task{
		fixed(instructionsPart, "", "Implement it.\n"),
		clipped(designPart, rankDesign, "\n## Design\n\n", design, noLimit, "\n"),
		clipped(discussionPart, rankDiscussion, "\n## Discussion\n\n", discussionText, noLimit, "\n"),
	}
	rt := textsOf(ctx)
	f, err := tk.fitWith(2500, rt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.write(f.texts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.text, "_(Left out to fit the task: the discussion. Its whole text, 3000 bytes, is in `") ||
		!strings.Contains(f.text, "_(Cut here to fit: the text is 3000 bytes long") {
		t.Fatalf("task = %q; want a left-out note and a cut note, each naming a file", f.text)
	}
	paths := notedFiles(f.text)
	if len(paths) != 2 {
		t.Fatalf("notes name %v; want two files", paths)
	}
	for _, p := range paths {
		got, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if want := map[bool]string{true: discussionText, false: design}[strings.Contains(p, "the-discussion-")]; string(got) != want {
			t.Errorf("%s holds %d bytes; want the part's whole text", p, len(got))
		}
		if info, err := os.Stat(p); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s mode %v, %v; want 0600", p, info.Mode().Perm(), err)
		}
		if strings.HasPrefix(p, svc.Dir) {
			t.Errorf("%s lies in the checkout %s", p, svc.Dir)
		}
	}
	if len(f.text) > 2500 {
		t.Errorf("task of %d bytes; want the notes counted in the limit", len(f.text))
	}
}

// AC-6, AC-11: a discussion cut at discussionLimit in a task that fits names a file holding every
// comment whole, which the call can read; the file is gone once the run returns.
func TestTheDiscussionCutAtItsLimitHasAFile(t *testing.T) {
	comments := bigComments(5, 11000) // 55 000 bytes, over discussionLimit
	var during []string
	runner := &stepRunner{}
	svc := textService(t, runner)
	runner.steps = []runStep{{res: agent.Result{Text: "Done."}, do: func() {
		req := runner.reqs[0]
		for _, p := range notedFiles(req.Task) {
			b, err := os.ReadFile(p)
			if err != nil {
				t.Errorf("during the call: %v", err)
			}
			during = append(during, string(b))
		}
	}}}
	tk := task{fixed(instructionsPart, "", "Implement it.\n"), discussionSection(comments)}
	if _, err := svc.runAgent(context.Background(), 4, agent.Agent{Name: "implementer"}, tk, nil, ""); err != nil {
		t.Fatal(err)
	}
	req := runner.reqs[0]
	if !strings.Contains(req.Task, "oldest comment is left out") || len(during) != 1 {
		t.Fatalf("task notes %v; want the thread's note to name one file", notedFiles(req.Task))
	}
	for i, c := range comments {
		if !strings.Contains(during[0], "**dev**: "+c.Body) {
			t.Errorf("the file lacks comment %d whole", i)
		}
	}
	if req.Texts == "" || filepath.Dir(notedFiles(req.Task)[0]) != req.Texts {
		t.Errorf("request texts %q; want the directory of %v", req.Texts, notedFiles(req.Task))
	}
	if left := entriesOf(t, svc.TempDir); len(left) != 0 {
		t.Errorf("after the run: %v; want nothing left", left)
	}
}

// A-2: a review over reviewBodyLimit in the review feedback is cut with a note that names its file.
func TestTheReviewFeedbackCutNamesAFile(t *testing.T) {
	review := strings.Repeat("r", reviewBodyLimit+500) + "LAST"
	sec := threadOf(reviewFeedbackPart, rankReviewFeedback, "## Feedback\n\n", []string{"**Review by x (REQUEST_CHANGES)**:\n" + review, "**y** on the pull request: ok"}, noLimit, noLimit, "\n")
	sec.caps = []int{len("**Review by x (REQUEST_CHANGES)**:\n") + reviewBodyLimit, 100}
	svc := textService(t, &stepRunner{})
	ctx, done := svc.openTexts(context.Background())
	defer done()
	f, err := fitIn(ctx, task{sec})
	if err != nil {
		t.Fatal(err)
	}
	paths := notedFiles(f.text)
	if !strings.Contains(f.text, "1 comment is cut where it ends with") || len(paths) != 1 {
		t.Fatalf("task = %q; want the cut noted with a file", f.text[:200])
	}
	if b, _ := os.ReadFile(paths[0]); !strings.Contains(string(b), "LAST") || !strings.Contains(string(b), "ok") {
		t.Error("the file lacks the whole review")
	}
}

// AC-16, FR-8: the refiner's and the architect's parts they rewrite ask to read the file first and
// keep what was not shown; no other part does.
func TestTheRewrittenPartsAskToReadTheFileFirst(t *testing.T) {
	const keep = "Read this file before you rewrite the part, and keep the sections you were not shown as they are, unless the discussion asks to change them."
	is := forge.Issue{Number: 4, Title: "T"}
	huge := strings.Repeat("R", taskLimit+1000)
	tests := []struct {
		name string
		tk   task
		part string
	}{
		{"the refiner's refined version", RefineTask("o/r", is, nil, "main", huge, "orig", nil, verdictTask{}), refinedPart},
		{"the architect's refined ticket", DesignTask("o/r", is, nil, "main", huge, "", "orig", nil, nil), refinedPart},
		{"the architect's design", DesignTask("o/r", is, nil, "main", "refined", huge, "orig", nil, nil), designPart},
		{"the architect's split", DesignTask("o/r", is, nil, "main", "refined", "", "orig", []subticket{{Title: "P", Body: huge}}, nil), splitPart},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := textService(t, &stepRunner{})
			ctx, done := svc.openTexts(context.Background())
			defer done()
			f, err := fitIn(ctx, tt.tk)
			if err != nil {
				t.Fatal(err)
			}
			// The refined ticket is left out before the split, so both may carry it.
			if n := strings.Count(f.text, keep); n == 0 || n != len(notedFiles(f.text)) || !strings.Contains(f.text, tt.part) {
				t.Errorf("task holds the advice %d times, files %v; want it in every note of a part rewritten", n, notedFiles(f.text))
			}
		})
	}
	t.Run("a part the agent does not rewrite", func(t *testing.T) {
		svc := textService(t, &stepRunner{})
		ctx, done := svc.openTexts(context.Background())
		defer done()
		f, err := fitIn(ctx, task{discussionSection(bigComments(5, 11000))})
		if err != nil || strings.Contains(f.text, keep) || len(notedFiles(f.text)) != 1 {
			t.Errorf("err %v, advice %t; want a file and no advice", err, strings.Contains(f.text, keep))
		}
	})
}

// EC-1, AC-19: a task that fits with every part whole makes no directory and no file.
// EC-2, AC-17: a task still over the limit leaves no file behind and starts no agent.
func TestNoFullTextUnlessAPartIsCut(t *testing.T) {
	t.Run("fits whole", func(t *testing.T) {
		runner := &stepRunner{steps: []runStep{finished("Done.", sess1, 1, 0)}}
		svc := textService(t, runner)
		if _, err := svc.runAgent(context.Background(), 4, agent.Agent{Name: "implementer"}, task{discussionSection(bigComments(2, 100))}, nil, ""); err != nil {
			t.Fatal(err)
		}
		if runner.reqs[0].Texts != "" || strings.Contains(runner.reqs[0].Task, "Its whole text") {
			t.Errorf("texts %q; want none", runner.reqs[0].Texts)
		}
		if left := entriesOf(t, svc.TempDir); len(left) != 0 {
			t.Errorf("made %v; want nothing", left)
		}
	})
	t.Run("too large", func(t *testing.T) {
		runner := &stepRunner{}
		svc := textService(t, runner)
		tk := task{fixed(instructionsPart, "", strings.Repeat("i", taskLimit+1)), discussionSection(bigComments(5, 11000))}
		_, err := svc.runAgent(context.Background(), 4, agent.Agent{Name: "implementer"}, tk, nil, "")
		var big *taskTooLargeError
		if !errors.As(err, &big) || len(runner.reqs) != 0 {
			t.Fatalf("err %v, %d calls; want a *taskTooLargeError and no call", err, len(runner.reqs))
		}
		if left := entriesOf(t, svc.TempDir); len(left) != 0 {
			t.Errorf("left %v; want nothing", left)
		}
	})
}

// AC-11, EC-7: the files are gone once the run returns, after a failure as after a success.
// AC-12, EC-5: the turn-limit resume sees the first call's file, with the same content.
func TestTheFullTextsLiveAsLongAsTheRun(t *testing.T) {
	tk := task{fixed(instructionsPart, "", "Implement it.\n"), discussionSection(bigComments(5, 11000))}
	var first string
	var firstContent []byte
	runner := &stepRunner{}
	svc := textService(t, runner)
	stop := atTurnLimit("implementer", sess1, 5, 1)
	stop.do = func() {
		first = notedFiles(runner.reqs[0].Task)[0]
		firstContent, _ = os.ReadFile(first)
	}
	resumed := runStep{err: errors.New("the CLI failed"), do: func() {
		if runner.reqs[1].Texts != runner.reqs[0].Texts {
			t.Errorf("resume texts %q; want the first call's %q", runner.reqs[1].Texts, runner.reqs[0].Texts)
		}
		if b, err := os.ReadFile(first); err != nil || string(b) != string(firstContent) {
			t.Errorf("at the resume, the first call's file: %v; want it with the same content", err)
		}
	}}
	runner.steps = []runStep{stop, resumed}
	_, err := svc.runAgent(context.Background(), 4, agent.Agent{Name: "implementer", MaxTurns: 5}, tk, &resumeGate{}, "")
	if err == nil || len(runner.reqs) != 2 || first == "" {
		t.Fatalf("err %v, %d calls; want the resume to fail", err, len(runner.reqs))
	}
	if left := entriesOf(t, svc.TempDir); len(left) != 0 {
		t.Errorf("after the failed run: %v; want nothing left", left)
	}
}

// FR-7, A-6: a run scope opened by the entry keeps the files across its runAgent calls (a check
// retry), and removes them once, when the entry returns.
func TestTheRunScopeOutlivesOneCall(t *testing.T) {
	runner := &stepRunner{steps: []runStep{finished("Done.", sess1, 1, 0), finished("Again.", sess1, 1, 0)}}
	svc := textService(t, runner)
	ctx, done := svc.openTexts(context.Background())
	tk := task{discussionSection(bigComments(5, 11000))}
	a := agent.Agent{Name: "implementer"}
	if _, err := svc.runAgent(ctx, 4, a, tk, nil, ""); err != nil {
		t.Fatal(err)
	}
	path := notedFiles(runner.reqs[0].Task)[0]
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("between the calls: %v; want the file kept", err)
	}
	if _, err := svc.runAgent(ctx, 4, a, tk, nil, sess1); err != nil {
		t.Fatal(err)
	}
	if got := notedFiles(runner.reqs[1].Task); len(got) != 1 || got[0] != path {
		t.Errorf("the retry names %v; want the same file %s", got, path)
	}
	done()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("after the run: %v; want the file gone", err)
	}
}

// AC-14, EC-6: two runs at once write their own files; the first that ends leaves the other's.
func TestConcurrentRunsKeepTheirOwnFiles(t *testing.T) {
	svc := textService(t, &stepRunner{})
	tk := task{discussionSection(bigComments(5, 11000))}
	ctx1, done1 := svc.openTexts(context.Background())
	ctx2, done2 := svc.openTexts(context.Background())
	defer done2()
	f1, err1 := fitIn(ctx1, tk)
	f2, err2 := fitIn(ctx2, tk)
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	p1, p2 := notedFiles(f1.text)[0], notedFiles(f2.text)[0]
	if p1 == p2 {
		t.Fatalf("both runs name %s", p1)
	}
	done1()
	if _, err := os.Stat(p2); err != nil {
		t.Errorf("the second run's file after the first ended: %v", err)
	}
	if _, err := os.Stat(p1); !os.IsNotExist(err) {
		t.Errorf("the first run's file: %v; want it gone", err)
	}
}

// AC-9, EC-3, AC-10: with the temporary directory inside the checkout, the files lie outside it.
func TestTheFullTextsLieOutsideTheCheckout(t *testing.T) {
	svc := textService(t, &stepRunner{})
	svc.TempDir = filepath.Join(svc.Dir, ".tmp")
	if err := os.Mkdir(svc.TempDir, 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, done := svc.openTexts(context.Background())
	defer done()
	f, err := fitIn(ctx, task{discussionSection(bigComments(5, 11000))})
	if err != nil {
		t.Fatal(err)
	}
	if p := notedFiles(f.text)[0]; strings.HasPrefix(p, svc.Dir) || filepath.Dir(filepath.Dir(p)) != "/tmp" {
		t.Errorf("file %s; want it in /tmp, outside the checkout %s", p, svc.Dir)
	}
}

// AC-13, EC-4: a directory where the file cannot be written starts no agent; the failure is a
// cannot-start one whose advice names the cause.
func TestAFullTextThatCannotBeWrittenStartsNoAgent(t *testing.T) {
	runner := &stepRunner{}
	svc := textService(t, runner)
	svc.TempDir = filepath.Join(svc.TempDir, "missing")
	_, err := svc.runAgent(context.Background(), 4, agent.Agent{Name: "implementer"}, task{discussionSection(bigComments(5, 11000))}, nil, "")
	var tw *textWriteError
	if !errors.As(err, &tw) || !agent.CannotStart(err) || len(runner.reqs) != 0 {
		t.Fatalf("err %v, %d calls; want a cannot-start *textWriteError and no call", err, len(runner.reqs))
	}
	advice := cannotStartAdvice(err, "comment `/ai retry`")
	if !strings.Contains(advice, "could not write the full text of the discussion") || !strings.Contains(advice, "no such file or directory") {
		t.Errorf("advice = %q; want it to name the part and the cause", advice)
	}
}

// NFR-3: a run sweeps the full-text directories that lost jobs left behind, and keeps recent ones.
func TestARunSweepsStaleFullTexts(t *testing.T) {
	svc := textService(t, &stepRunner{})
	stale, err := agent.NewTextDir(svc.TempDir, svc.Dir)
	if err != nil {
		t.Fatal(err)
	}
	recent, err := agent.NewTextDir(svc.TempDir, svc.Dir)
	if err != nil {
		t.Fatal(err)
	}
	long := time.Now().Add(-2 * staleTextAge)
	if err := os.Chtimes(stale.Path(), long, long); err != nil {
		t.Fatal(err)
	}
	ctx, done := svc.openTexts(context.Background())
	defer done()
	if _, err := fitIn(ctx, task{discussionSection(bigComments(5, 11000))}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale.Path()); !os.IsNotExist(err) {
		t.Errorf("stale dir: %v; want it removed", err)
	}
	if _, err := os.Stat(recent.Path()); err != nil {
		t.Errorf("recent dir: %v; want it kept", err)
	}
}

// EC-6: the sweep never takes a directory a live job may still use, even when the job's limit is
// longer than staleTextAge.
func TestStaleAgeOutlastsTheJob(t *testing.T) {
	for _, tc := range []struct {
		name string
		job  time.Duration
		want time.Duration
	}{
		{"no job limit", 0, staleTextAge},
		{"the agents job", 55 * time.Minute, staleTextAge},
		{"a job longer than the cutoff", 48 * time.Hour, 48 * time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &Service{JobTimeout: tc.job}
			if got := s.staleAge(); got != tc.want {
				t.Errorf("staleAge() = %s; want %s", got, tc.want)
			}
		})
	}
}
