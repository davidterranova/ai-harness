package dispatch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/sandbox"
)

const (
	designerPicture = "\x89PNG\r\n\x1a\ndesigner"
	enginePicture   = "\x89PNG\r\n\x1a\nengine"
	mockupPage      = "\n\nMOCKUP: list.html\n<!DOCTYPE html>\n<p>a</p>\n"
)

// contentMocks is a store that keeps what it is given.
type contentMocks map[string]string

func (m contentMocks) Publish(_ context.Context, _ int64, _ int, file string, data []byte) (string, error) {
	m[file] = string(data)
	return "https://mocks.example/k/" + file, nil
}

// pictureSetup is ticket #5 in UX, with a mock-up store and the render command render ("" for none). The
// designer's calls are the steps the caller appends to the returned runner.
func pictureSetup(t *testing.T, render string) (*forge.Memory, *Service, *stepRunner, contentMocks) {
	t.Helper()
	runner := &stepRunner{steps: []runStep{{res: uxReportOf("none — no screen")}}}
	mem, svc := uxSetup(t, runner, project.AutonomyStandard)
	// A task holds the time of earlier runs, and a test compares the tasks of two setups.
	svc.Now = func() time.Time { return time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC) }
	if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
		t.Fatalf("refinement: RunState = %t, %v", ran, err)
	}
	command(t, mem, svc, "/ai ux")
	runner.steps, runner.reqs = nil, nil
	store := contentMocks{}
	svc.Mocks = store
	svc.States.Project.MocksRender = render
	svc.States.Checks = func(_ context.Context, at, command string) (string, error) {
		return "", os.WriteFile(filepath.Join(at, strings.Fields(command)[2]), []byte(enginePicture), 0o644)
	}
	return mem, svc, runner, store
}

// draw writes a picture in the place of the designer's pictures, which must be there.
func draw(t *testing.T, svc *Service, name string) {
	t.Helper()
	dir := filepath.Join(svc.Dir, agent.PicturesDir)
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		t.Errorf("the call starts without its pictures directory: %v", err)
		return
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(designerPicture), 0o600); err != nil {
		t.Error(err)
	}
}

func wantNoPictures(t *testing.T, svc *Service, store contentMocks) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(svc.Dir, agent.PicturesDir)); !os.IsNotExist(err) {
		t.Errorf("the pictures directory after the run: %v, want it gone", err)
	}
	for file, data := range store {
		if data == designerPicture {
			t.Errorf("the designer's own picture was published as %s", file)
		}
	}
}

// #665 AC-6, AC-7, AC-8, AC-12, AC-15: the designer's task, by what the repository configures.
func TestTheDesignersTaskOnPictures(t *testing.T) {
	const accessKey, secretKey = "access-key-665", "secret-key-665"
	t.Setenv("HARNESS_MOCKS_ACCESS_KEY", accessKey)
	t.Setenv("HARNESS_MOCKS_SECRET_KEY", secretKey)
	task := func(t *testing.T, store bool, render string) string {
		_, svc, runner, _ := pictureSetup(t, render)
		if !store {
			svc.Mocks = nil
		}
		runner.steps = []runStep{{res: designerReply("first")}}
		if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran || len(runner.reqs) != 1 {
			t.Fatalf("RunState = %t, %v, %d calls", ran, err, len(runner.reqs))
		}
		text := runner.reqs[0].Task
		for _, key := range []string{accessKey, secretKey} {
			if strings.Contains(text, key) {
				t.Error("the task holds a key of the store")
			}
		}
		return text
	}
	neither := task(t, false, "make render")
	if low := strings.ToLower(neither); strings.Contains(low, "mock-up") || strings.Contains(low, "picture") {
		t.Errorf("without a store, the task names mock-ups or pictures:\n%s", neither)
	}
	storeOnly := task(t, true, "")
	if strings.Replace(storeOnly, mockupRules, "", 1) != neither || !strings.Contains(storeOnly, mockupRules) {
		t.Errorf("with a store only, the task must add mockupRules and nothing else:\n%s", storeOnly)
	}
	both := task(t, true, "make render")
	_, rules, ok := strings.Cut(both, mockupRules)
	if !ok {
		t.Fatalf("the task lacks the mock-up rules:\n%s", both)
	}
	for _, want := range []string{
		"make render .harness-pictures/<name>.html .harness-pictures/<name>-390.png 390\n",
		"make render .harness-pictures/<name>.html .harness-pictures/<name>-1280.png 1280\n",
		"390 and 1280 px", "from the root of the checkout, with paths relative to it",
		"Before you ask a question with mock-ups or report, check each mock-up", "with `Read`",
		"must be the one you last checked", "several pages in one Bash command", "several pictures in one message",
		"Keep enough turns and time", "Limits of this run", "stop checking and deliver", "or that still has a fault",
		"one `⚠️` line of the `TLDR:` block", "before the first `MOCKUP:` line", "`PROBLEM: <cause>`",
	} {
		if !strings.Contains(rules, want) {
			t.Errorf("the task lacks %q:\n%s", want, rules)
		}
	}
}

// #665 AC-15: the shipped prompt asks for the check only where the task does, and to stop in time.
func TestTheDesignersPromptOnPictures(t *testing.T) {
	cfg, err := agent.Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := cfg.Agent("designer")
	if err != nil {
		t.Fatal(err)
	}
	if want := "Where the task asks for a check of the pictures of your mock-ups, do it before you ask or report, and stop in time to deliver."; !strings.Contains(a.Prompt, want) {
		t.Errorf("the prompt lacks %q", want)
	}
}

// #665 AC-12: a sandboxed command does not get the store's keys from the engine's environment.
func TestSandboxedCommandsLackTheStoreKeys(t *testing.T) {
	spec := sandbox.Spec{Policy: sandbox.NewPolicy(nil), Dir: t.TempDir(), Args: []string{"true"},
		Env: []string{"PATH=/bin", "HARNESS_MOCKS_ACCESS_KEY=access-key-665", "HARNESS_MOCKS_SECRET_KEY=secret-key-665"}}
	args := strings.Join(spec.BwrapArgs(), "\n")
	if !strings.Contains(args, "PATH\n/bin") || strings.Contains(args, "HARNESS_MOCKS") || strings.Contains(args, "key-665") {
		t.Errorf("the environment of a sandboxed command:\n%s", args)
	}
}

// #665 AC-10, FR-6, EC-7: however the run ends, its pictures are gone and only the engine's are published.
func TestTheDesignersPicturesAreRemoved(t *testing.T) {
	report := designerReply("first")
	report.Text += mockupPage
	published := []string{"list-1280.png", "list-390.png", "list.html"}
	for name, tc := range map[string]struct {
		res       agent.Result
		err       error
		cancelled bool
		published []string
	}{
		"a report":            {res: report, published: published},
		"a question":          {res: reply("NEEDS_INPUT:\n1. Which one? `list.html`"+mockupPage, 0.5), published: published},
		"an error":            {err: errors.New("boom")},
		"a timeout":           {err: &agent.TimeoutError{Agent: "designer", Timeout: time.Minute}},
		"a cancelled context": {err: context.Canceled, cancelled: true},
	} {
		t.Run(name, func(t *testing.T) {
			_, svc, runner, store := pictureSetup(t, "render")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			runner.steps = []runStep{{res: tc.res, err: tc.err, do: func() {
				draw(t, svc, "list-390.png")
				if tc.cancelled {
					cancel()
				}
			}}}
			if ran, err := svc.RunState(ctx, 5); !tc.cancelled && (err != nil || !ran) {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if len(runner.reqs) != 1 {
				t.Fatalf("%d calls, want 1", len(runner.reqs))
			}
			wantNoPictures(t, svc, store)
			var got []string
			for file := range store {
				got = append(got, file)
			}
			slices.Sort(got)
			if !slices.Equal(got, tc.published) {
				t.Errorf("published %v, want %v", got, tc.published)
			}
		})
	}
}

// #665 AC-10, AC-11, EC-6: in a real checkout, the directory is there for each call of a run, a turn-limit
// resume and a second attempt after a Discard included, and nothing of it is left or committed.
func TestEachCallOfTheDesignerHasItsPicturesDirectory(t *testing.T) {
	report := designerReply("first").Text
	for name, steps := range map[string][]runStep{
		"a turn-limit resume":            {atTurnLimit("designer", sess1, 5, 1), finished(report, sess1, 3, 0.5)},
		"a corrected report":             {finished("no report", sess1, 5, 1), finished(report, sess1, 3, 0.5)},
		"a second attempt, run afresh":   {finished("no report", sess1, 5, 1), resumeFails("designer", 0.01), finished(report, sess2, 3, 0.5)},
		"a second attempt, not a report": {finished("no report", sess1, 5, 1), finished("no report", sess1, 3, 0.5)},
	} {
		t.Run(name, func(t *testing.T) {
			_, svc, runner, store := pictureSetup(t, "render")
			repo, _ := realCheckout(t)
			svc.Dir, svc.Work, svc.States.Work = repo.Dir, repo, repo
			head := gitIn(t, repo.Dir, "rev-parse", "HEAD")
			for i := range steps {
				steps[i].do = func() {
					if name == "a turn-limit resume" && i == 1 {
						if _, err := os.Stat(filepath.Join(svc.Dir, agent.PicturesDir, "list-390.png")); err != nil {
							t.Errorf("the resumed call lost the pictures of the first: %v", err)
						}
					}
					draw(t, svc, "list-390.png")
				}
			}
			runner.steps = steps
			if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if len(runner.reqs) != len(steps) {
				t.Fatalf("%d calls, want %d", len(runner.reqs), len(steps))
			}
			wantNoPictures(t, svc, store)
			if now := gitIn(t, repo.Dir, "rev-parse", "HEAD"); now != head {
				t.Errorf("HEAD moved from %s to %s", head, now)
			}
			if status := gitIn(t, repo.Dir, "status", "--porcelain"); status != "" {
				t.Errorf("left in the checkout:\n%s", status)
			}
		})
	}
}

// #665 TD-2, NFR-3: a run that checks no pictures gets no directory.
func TestNoPicturesDirectoryWithoutTheCheck(t *testing.T) {
	designer, other := agent.Agent{Name: "designer", CanUX: true}, agent.Agent{Name: "architect", CanDesign: true}
	for name, tc := range map[string]struct {
		mocks  Mocks
		render string
		a      agent.Agent
		want   bool
	}{
		"store and command": {contentMocks{}, "render", designer, true},
		"no command":        {contentMocks{}, "", designer, false},
		"no store":          {nil, "render", designer, false},
		"another agent":     {contentMocks{}, "render", other, false},
	} {
		t.Run(name, func(t *testing.T) {
			svc := &Service{Dir: t.TempDir(), Mocks: tc.mocks, States: &StateRunner{Project: project.Config{MocksRender: tc.render}}}
			svc.makePictures(5, tc.a)
			if _, err := os.Stat(filepath.Join(svc.Dir, agent.PicturesDir)); (err == nil) != tc.want {
				t.Errorf("the directory: %v, want it %t", err, tc.want)
			}
		})
	}
}

// #665 AC-9, FR-5, EC-1: a mock-up nobody checked is published, named to the person in the comment, and
// its cause recorded for the run and not posted, even when its directory could not be made.
func TestAnUncheckedMockupIsNamed(t *testing.T) {
	const problem, unchecked = "PROBLEM: the browser did not start\n", "was not checked: no browser"
	for name, text := range map[string]string{
		"a report":   "TLDR:\n✅ One button.\n- ⚠️ `list` " + unchecked + ".\n\n" + problem + designerReply("first").Text + mockupPage,
		"a question": problem + "NEEDS_INPUT:\n1. Which one? `list.html`\n\n⚠️ `list.html` " + unchecked + "." + mockupPage,
	} {
		t.Run(name, func(t *testing.T) {
			mem, svc, runner, store := pictureSetup(t, "render")
			runner.steps = []runStep{{res: reply(text, 0.5)}}
			if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			got := lastComment(mem, 5)
			if store["list.html"] == "" || !strings.Contains(got, "https://mocks.example/k/list.html") {
				t.Errorf("the mock-up is not published: %v\n%s", store, got)
			}
			if !strings.Contains(got, unchecked) || strings.Contains(got, "PROBLEM:") {
				t.Errorf("the comment must name the unchecked mock-up and hold no problem line:\n%s", got)
			}
			recs := usageRecordsOf(t, got)
			if len(recs) != 1 || !slices.Equal(recs[0].Problems, []string{"the browser did not start"}) {
				t.Errorf("records = %+v, want the problem", recs)
			}
		})
	}
}

func TestWarningLines(t *testing.T) {
	const tldr = "✅ done\n⚠️ `a` unchecked\n- ⚠ `b` unchecked\n👉 look at the ⚠️ lines"
	if got, want := warningLines(tldr), "⚠️ `a` unchecked\n- ⚠ `b` unchecked"; got != want {
		t.Errorf("warningLines = %q, want %q", got, want)
	}
	if got := warningLines(""); got != "" {
		t.Errorf("warningLines of nothing = %q", got)
	}
}
