package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/boardsync"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// planEnv is an onboarded repository on the in-memory forge, with the real catalog and agents.
type planEnv struct {
	t      *testing.T
	mem    *forge.Memory
	client forge.Forge // what the jobs talk to: mem, unless a test wraps it
	conf   dispatchConfig
	env    map[string]string
	log    *bytes.Buffer
}

func newPlanEnv(t *testing.T) *planEnv {
	t.Helper()
	file := filepath.Join(t.TempDir(), "project.yaml")
	put(t, file, "workflows:\n  default: feature\n  enabled:\n    feature: 8\n")
	conf, err := loadDispatch(options{harnessDir: "../../harness", projectFile: file})
	if err != nil {
		t.Fatal(err)
	}
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	e := &planEnv{t: t, mem: mem, client: mem, conf: conf, env: map[string]string{"HARNESS_ALLOWED_USERS": "dev"}, log: &bytes.Buffer{}}
	if err := boardsync.New(mem, conf.cat, conf.proj, e.logger()).SyncLabels(t.Context()); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *planEnv) logger() *slog.Logger { return slog.New(slog.NewTextHandler(e.log, nil)) }

func (e *planEnv) ticket(number int64, status string) {
	e.mem.AddIssue(number, true, "workflow/feature@8", "status/"+status)
}

func (e *planEnv) service() *dispatch.Service {
	e.t.Helper()
	d, err := newDispatcher(e.t.Context(), e.client, e.conf, e.logger(), func(name string) string { return e.env[name] })
	if err != nil {
		e.t.Fatal(err)
	}
	return d
}

// plan runs a decision job, and returns what it printed.
func (e *planEnv) plan(issue int64) (string, error) {
	e.t.Helper()
	var out strings.Builder
	err := planDispatch(e.t.Context(), e.service(), issue, &out)
	return out.String(), err
}

func (e *planEnv) wantPlan(issue int64, want string) {
	e.t.Helper()
	if got, err := e.plan(issue); err != nil || got != want {
		e.t.Fatalf("plan of #%d = %q, %v; want %q\n%s", issue, got, err, want, e.log)
	}
}

// dispatch runs an agent job, whose agents answer through runner.
func (e *planEnv) dispatch(issue int64, runner agent.Runner) error {
	e.t.Helper()
	d := e.service()
	d.Runner, d.Work = runner, emptyWork{}
	d.States.Work, d.States.Checks = emptyWork{}, func(context.Context, string, string) (string, error) { return "", nil }
	_, _, _, err := runSteps(e.t.Context(), d, issue)
	return err
}

func (e *planEnv) status(number int64) (label string, open bool) {
	e.t.Helper()
	is, err := e.mem.GetIssue(e.t.Context(), number)
	if err != nil {
		e.t.Fatal(err)
	}
	i := slices.IndexFunc(is.Labels, func(l string) bool { return strings.HasPrefix(l, "status/") })
	if i < 0 {
		return "", is.Open
	}
	return is.Labels[i], is.Open
}

// emptyWork is a checkout where nothing changes; any other use of it is a panic.
type emptyWork struct{ dispatch.Workspace }

func (emptyWork) PrepareBranch(context.Context, string, string) (bool, error) { return false, nil }
func (emptyWork) Discard(context.Context) error                               { return nil }
func (emptyWork) Changed(context.Context) ([]string, error)                   { return nil, nil }
func (emptyWork) HeadCommit(context.Context) (string, error)                  { return "", nil }
func (emptyWork) MergeBase(context.Context, string, string) (gitops.MergeResult, error) {
	return gitops.MergeResult{}, nil
}

// asks is an agent that asks a question, and counts its runs; during runs within the first one.
type asks struct {
	runs   int
	during func()
}

func (a *asks) Run(context.Context, agent.Request) (agent.Result, error) {
	a.runs++
	if a.during != nil && a.runs == 1 {
		a.during()
	}
	return agent.Result{Text: "NEEDS_INPUT: which target?"}, nil
}

// AC-18, NFR-6: the decision needs no bwrap, no Claude CLI and no credential; it prints one line, and
// its log says what is due.
func TestPlanPrintsOneLineWithoutASandboxOrClaude(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	e := newPlanEnv(t)
	e.ticket(4, "in-progress")
	e.wantPlan(4, "due=true\n")
	for _, want := range []string{"issue=4", "due=true", `step="state agent"`, "operation=Comment"} {
		if !strings.Contains(e.log.String(), want) {
			t.Errorf("the log lacks %s:\n%s", want, e.log)
		}
	}

	e.ticket(5, "todo")
	e.log.Reset()
	e.wantPlan(5, "due=false\n")
	for _, want := range []string{"issue=5", "due=false", "step=none"} {
		if !strings.Contains(e.log.String(), want) {
			t.Errorf("the log lacks %s:\n%s", want, e.log)
		}
	}
}

// failing is a forge whose reads of an issue, or of its comments, fail.
type failing struct {
	*forge.Memory
	failAt, reads int // the GetIssue call that fails, and those made
	comments      bool
}

var errRead = errors.New("the platform is unavailable")

func (f *failing) GetIssue(ctx context.Context, n int64) (forge.Issue, error) {
	if f.reads++; f.reads == f.failAt {
		return forge.Issue{}, errRead
	}
	return f.Memory.GetIssue(ctx, n)
}

func (f *failing) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	if f.comments {
		return nil, errRead
	}
	return f.Memory.ListComments(ctx, n)
}

// TD-2: a read that fails leaves the question open, so nothing is printed, unless a step is due anyway.
func TestPlanWhenAReadFails(t *testing.T) {
	tests := map[string]struct {
		status string
		forge  failing
		want   string
	}{
		"the commands cannot be read":          {status: "in-progress", forge: failing{comments: true}},
		"a step fails, and nothing is due":     {status: "todo", forge: failing{failAt: 2}},
		"a step fails, and a later one is due": {status: "in-progress", forge: failing{failAt: 2}, want: "due=true\n"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newPlanEnv(t)
			e.ticket(4, tt.status)
			tt.forge.Memory = e.mem
			e.client = &tt.forge
			got, err := e.plan(4)
			if got != tt.want || (err != nil) != (tt.want == "") {
				t.Fatalf("plan = %q, %v; want %q", got, err, tt.want)
			}
			if err != nil && !errors.Is(err, errRead) {
				t.Errorf("the error hides its cause: %v", err)
			}
		})
	}
}

// EC-1: the command prints nothing on standard output when the platform does not answer, and every log
// entry carries the mode.
func TestThePlanCommandPrintsNothingWhenItFails(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "project.yaml")
	put(t, file, "workflows:\n  default: feature\n  enabled:\n    feature: 8\n")
	env := map[string]string{"FORGE_KIND": "gitea", "FORGE_URL": srv.URL, "FORGE_REPO": "o/r", "FORGE_TOKEN": "x"}
	var out, logs strings.Builder
	err := run(t.Context(), []string{"dispatch", "--plan", "--issue", "4", "--harness", "../../harness", "--project", file}, &out, &logs, func(name string) string { return env[name] })
	if err == nil || out.String() != "" {
		t.Errorf("error %v, output %q", err, out.String())
	}
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		if !strings.Contains(line, "mode=plan") {
			t.Errorf("a log entry without the mode: %q", line)
		}
	}
}

// AC-8: the merged pull request of a part that another part waits for is due, and the dispatch then
// closes the part and starts the waiting one.
func TestPlanThenDispatchAfterAMergedPart(t *testing.T) {
	ctx := t.Context()
	e := newPlanEnv(t)
	e.ticket(5, "split")
	for _, n := range []int64{6, 7} {
		e.ticket(n, "todo")
		e.mem.LinkPart(n, 5)
	}
	if err := e.mem.AddBlockedBy(ctx, 7, 6); err != nil {
		t.Fatal(err)
	}
	e.mem.AddComment(5, "dev", "/ai start")
	if err := e.dispatch(5, &asks{}); err != nil {
		t.Fatal(err)
	}
	if s, _ := e.status(7); s != "status/todo" {
		t.Fatalf("the blocked part is in %s\n%s", s, e.log)
	}
	pr, err := e.mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/6-x", Base: "ai/5-parent", Body: "Refs #6"})
	if err != nil {
		t.Fatal(err)
	}
	for i := range e.mem.Pulls {
		e.mem.Pulls[i].Merged, e.mem.Pulls[i].Open = true, false
	}
	e.mem.SetOpen(pr.Number, false)

	e.wantPlan(pr.Number, "due=true\n")
	runner := &asks{}
	if err := e.dispatch(pr.Number, runner); err != nil {
		t.Fatal(err)
	}
	if _, open := e.status(6); open {
		t.Error("the merged part is still open")
	}
	if s, _ := e.status(7); s != "status/in-progress" || runner.runs != 1 {
		t.Errorf("the waiting part is in %s, after %d agent runs\n%s", s, runner.runs, e.log)
	}
}

// AC-9: a ticket paused after a positive decision starts no agent, and the dispatch succeeds.
func TestDispatchReadsTheStateAgainAfterThePlan(t *testing.T) {
	e := newPlanEnv(t)
	e.ticket(4, "in-progress")
	e.wantPlan(4, "due=true\n")
	if err := e.mem.AddIssueLabels(t.Context(), 4, []string{"ai/paused"}); err != nil {
		t.Fatal(err)
	}
	runner := &asks{}
	if err := e.dispatch(4, runner); err != nil || runner.runs != 0 {
		t.Errorf("dispatch: %d agent runs, %v", runner.runs, err)
	}
}

// AC-10: two jobs that both found the command pending answer it once, though the second runs while the
// first is still at work.
func TestTwoPlannedJobsAnswerACommandOnce(t *testing.T) {
	e := newPlanEnv(t)
	e.ticket(4, "todo")
	e.mem.AddComment(4, "dev", "/ai ask what is left?")
	e.wantPlan(4, "due=true\n")
	e.wantPlan(4, "due=true\n")
	second := &asks{}
	first := &asks{during: func() {
		if err := e.dispatch(4, second); err != nil {
			t.Errorf("the second job: %v", err)
		}
	}}
	if err := e.dispatch(4, first); err != nil {
		t.Fatal(err)
	}
	if first.runs != 1 || second.runs != 0 || len(e.mem.Comments[4]) != 2 {
		t.Errorf("agent runs %d and %d, comments %q; want one answer", first.runs, second.runs, e.mem.Comments[4])
	}
}
