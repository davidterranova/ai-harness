package dispatch

import (
	"context"
	"errors"
	"fmt"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"strings"
	"testing"
	"testing/fstest"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

type fakeWork struct {
	changed  [][]string // returned by successive Changed calls; the last one repeats
	calls    int
	branch   string
	base     string // the base PrepareBranch was called with
	resumed  bool
	commits  []string
	pushed   []string
	restored []string
	discards int
	merge    gitops.MergeResult // returned by MergeBase
	merged   []string           // bases MergeBase was called with
	markers  []string           // returned by WithMarkers
	patches  map[string]string  // returned by Patch for a path, instead of a stand-in
	applies  []applyCall        // the calls of ApplyCI
	applyErr error              // returned by ApplyCI
	pushErr  error              // returned by Push
	// pushErrs are returned by successive Push calls, before pushErr; a nil one is a push that goes
	// through.
	pushErrs []error
	remote   []gitops.MergeResult // returned by successive MergeRemote calls; the last one repeats
	remotes  int                  // the calls of MergeRemote
	stuck    []string             // returned by every WithMarkers call: conflicts the agent never resolves
	// merges are returned by successive MergeBaseAs calls, before merge; messages are their messages.
	merges     []gitops.MergeResult
	messages   []string
	edited     []string // returned by Edited
	prepareErr error    // returned by PrepareBranch
	commitErr  error    // returned by Commit
	// head is returned by HeadCommit (defaultHead when empty), headErr with it.
	head    string
	headErr error
	// ancestry and ancestryErr are returned by Ancestry (gitops.Ancestor when zero); ancestors are
	// the commits it was asked about.
	ancestry    gitops.Ancestry
	ancestryErr error
	ancestors   []string
	// headFiles are returned by FileAtHead (a missing path is not found), headFileErr with them.
	headFiles   map[string]string
	headFileErr error
	// earlier are returned by EarlierCommits for the commit it is asked about, earlierErr with them.
	earlier    map[string][]string
	earlierErr error
	workTree   func() (string, error) // what WorkTree returns, when set
	fakeBase
}

func (f *fakeWork) EarlierCommits(_ context.Context, _, _, commit string) ([]string, error) {
	return f.earlier[commit], f.earlierErr
}

func (f *fakeWork) FileAtHead(_ context.Context, p string) (gitops.HeadFile, error) {
	if f.headFileErr != nil {
		return gitops.HeadFile{}, f.headFileErr
	}
	c, ok := f.headFiles[p]
	if !ok {
		return gitops.HeadFile{}, nil
	}
	return gitops.HeadFile{Content: c, SHA: "blob-" + p, Found: true}, nil
}

// defaultHead is the commit fakeWork's HEAD is at unless the test sets another.
const defaultHead = "0123456789abcdef0123456789abcdef01234567"

func (f *fakeWork) HeadCommit(context.Context) (string, error) {
	if f.head == "" {
		return defaultHead, f.headErr
	}
	return f.head, f.headErr
}

func (f *fakeWork) Ancestry(_ context.Context, _, _, commit string) (gitops.Ancestry, error) {
	f.ancestors = append(f.ancestors, commit)
	if f.ancestry == 0 && f.ancestryErr == nil {
		return gitops.Ancestor, nil
	}
	return f.ancestry, f.ancestryErr
}

func (f *fakeWork) MergeBaseAs(_ context.Context, branch, base, message string) (gitops.MergeResult, error) {
	f.merged = append(f.merged, base)
	f.messages = append(f.messages, message)
	if len(f.merges) > 0 {
		m := f.merges[0]
		f.merges = f.merges[1:]
		return m, nil
	}
	return f.merge, nil
}

// ContinueMerge finds no kept merge it can use; real repositories test the continuation.
func (f *fakeWork) ContinueMerge(_ context.Context, _ string, _ gitops.KeptMerge, fresh gitops.MergeResult) (gitops.MergeResult, string, error) {
	return fresh, "the fake holds none", nil
}

// WorkTree is another hash once the engine has listed what an agent call changed, as if it changed something.
func (f *fakeWork) WorkTree(context.Context) (string, error) {
	if f.workTree != nil {
		return f.workTree()
	}
	return fmt.Sprintf("tree%d", f.calls), nil
}

func (f *fakeWork) Edited(context.Context) ([]string, error) { return f.edited, nil }

// applyCall is one call of fakeWork.ApplyCI.
type applyCall struct {
	patch, message, branch string
	want                   []gitops.PathBlob
	include                []string
}

func (f *fakeWork) PrepareBranch(_ context.Context, branch, base string) (bool, error) {
	f.branch, f.base = branch, base
	if f.prepareErr != nil {
		return false, f.prepareErr
	}
	// A parent branch is on the remote from the approval of its split; resumed is about a ticket's branch.
	return f.resumed || strings.HasPrefix(branch, "feature/"), nil
}

func (f *fakeWork) MergeBase(_ context.Context, branch, base string) (gitops.MergeResult, error) {
	f.merged = append(f.merged, base)
	return f.merge, nil
}

// WithMarkers reports the markers once: the agent's next attempt resolves them.
func (f *fakeWork) MergeRemote(context.Context, string) (gitops.MergeResult, error) {
	f.remotes++
	if len(f.remote) == 0 {
		return gitops.MergeResult{Merged: true}, nil
	}
	return f.remote[min(f.remotes, len(f.remote))-1], nil
}

func (f *fakeWork) WithMarkers(paths []string) []string {
	if len(paths) > 0 && f.unresolved != nil {
		return f.unresolved
	}
	if f.stuck != nil {
		return f.stuck
	}
	m := f.markers
	f.markers = nil
	return m
}

func (f *fakeWork) Changed(context.Context) ([]string, error) {
	i := f.calls
	if i >= len(f.changed) {
		i = len(f.changed) - 1
	}
	f.calls++
	if i < 0 {
		return nil, nil
	}
	return f.changed[i], nil
}

// Patch is a stand-in patch per path; patches, when set, replaces it.
func (f *fakeWork) Patch(_ context.Context, p []string) (string, error) {
	var b strings.Builder
	for _, path := range p {
		if patch, ok := f.patches[path]; ok {
			b.WriteString(patch)
			continue
		}
		fmt.Fprintf(&b, "diff --git a/%s b/%s\n+agent's change\n", path, path)
	}
	return b.String(), nil
}
func (f *fakeWork) Restore(_ context.Context, p []string) error {
	f.restored = append(f.restored, p...)
	return nil
}
func (f *fakeWork) Discard(context.Context) error { f.discards++; return nil }
func (f *fakeWork) Commit(_ context.Context, m string) (string, error) {
	if f.commitErr != nil {
		return "", f.commitErr
	}
	f.commits = append(f.commits, m)
	return "abc123", nil
}
func (f *fakeWork) Push(_ context.Context, b string) error {
	if len(f.pushErrs) > 0 {
		err := f.pushErrs[0]
		f.pushErrs = f.pushErrs[1:]
		if err != nil {
			return err
		}
		f.pushed = append(f.pushed, b)
		return nil
	}
	if f.pushErr != nil {
		return f.pushErr
	}
	f.pushed = append(f.pushed, b)
	return nil
}

// ApplyCI records the apply of a handed-over patch (D13): agent runs must leave applies empty.
func (f *fakeWork) ApplyCI(_ context.Context, patch, m string, want []gitops.PathBlob, include []string) (string, error) {
	f.applies = append(f.applies, applyCall{patch: patch, message: m, want: want, include: include, branch: f.branch})
	return "c0ffee123456", f.applyErr
}
func (f *fakeWork) Diffstat(context.Context) (string, error) { return " Makefile | 3 +++", nil }

type scriptRunner struct {
	replies []agent.Result
	tasks   []string
	agents  []agent.Agent // the agent of each run, as the engine resolved it
}

func (s *scriptRunner) Run(_ context.Context, req agent.Request) (agent.Result, error) {
	s.tasks = append(s.tasks, req.Task)
	s.agents = append(s.agents, req.Agent)
	if len(s.tasks) > len(s.replies) {
		return agent.Result{}, errors.New("unexpected run")
	}
	return s.replies[len(s.tasks)-1], nil
}

func featureV2(t *testing.T) workflow.Catalog {
	t.Helper()
	cat, err := workflow.NewCatalog(workflow.Workflow{
		Name: "feature", Version: 2, Board: "Feature", ClosedState: "done",
		States: []workflow.State{
			{ID: "todo", Label: "status/todo", Column: "Todo"},
			{ID: "in-progress", Label: "status/in-progress", Column: "In Progress", OnEnter: &workflow.Hook{Agent: "implementer"}},
			{ID: "in-review", Label: "status/in-review", Column: "In Review"},
			{ID: "done", Label: "status/done", Column: "Done"},
		},
		Transitions: []workflow.Transition{
			{From: "todo", To: "in-progress", By: []string{"human"}},
			{From: "in-progress", To: "in-review", By: []string{"agent:implementer", "human"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// workSetup is a ticket in In Progress on feature@2, ready for the implementer.
func workSetup(t *testing.T, runner agent.Runner, work *fakeWork, checks CheckRunner) (*forge.Memory, *Service) {
	t.Helper()
	mem, svc := setup(t, runner)
	ctx := context.Background()
	for _, name := range []string{"status/todo", "status/in-progress", "status/in-review", "status/done", "workflow/feature@2"} {
		if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	mem.AddIssue(4, true, "workflow/feature@2", "status/in-progress")
	mem.Permissions = map[string]string{}
	svc.Repo = "homelab/ai-harness"
	svc.AllowedUsers = []string{"dev"}
	cfg, err := agent.Load(fsys(map[string]string{
		"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents = cfg
	if checks == nil {
		checks = func(context.Context, string, string) (string, error) { return "ok", nil }
	}
	svc.States = &StateRunner{Catalog: featureV2(t), Project: project.Config{Checks: []string{"go test ./..."}}, Work: work, Checks: checks}
	return mem, svc
}

func lastComment(mem *forge.Memory, n int64) string {
	c := mem.Comments[n]
	return c[len(c)-1]
}

func TestImplementerOpensAPullRequestAndMovesTheTicket(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: add a Makefile (#4)\n\nAdds fmt, vet, test and validate targets.", Turns: 12}}}
	work := &fakeWork{changed: [][]string{{"Makefile"}}}
	mem, svc := workSetup(t, runner, work, nil)

	ran, err := svc.RunState(ctx, 4)
	if err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if work.branch != "ai/4-issue-4" || len(work.pushed) != 1 || work.pushed[0] != "ai/4-issue-4" {
		t.Fatalf("branch %q, pushed %v", work.branch, work.pushed)
	}
	if len(work.commits) != 1 || !strings.HasPrefix(work.commits[0], "build: add a Makefile (#4)\n\nAdds fmt") || !strings.Contains(work.commits[0], "Refs #4") {
		t.Fatalf("commit = %q", work.commits)
	}
	if len(mem.Pulls) != 1 || mem.Pulls[0].Base != "main" || !strings.HasPrefix(mem.Pulls[0].Body, "Closes #4") {
		t.Fatalf("pulls = %+v", mem.Pulls)
	}
	is, _ := mem.GetIssue(ctx, 4)
	if !is.HasLabel("status/in-review") || is.HasLabel("ai/working") {
		t.Fatalf("labels = %v", is.Labels)
	}
	report := lastComment(mem, 4)
	for _, want := range []string{"✅", mem.Pulls[0].URL, "Adds fmt, vet", "moves to **In Review**", "<!-- ai-harness:run agent=implementer"} {
		if !strings.Contains(report, want) {
			t.Errorf("report misses %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, "COMMIT:") {
		t.Error("the COMMIT line belongs to the commit, not the report")
	}

	// Another event on the ticket does not run the agent again.
	if ran, err := svc.RunState(ctx, 4); err != nil || ran {
		t.Fatalf("second RunState = %t, %v", ran, err)
	}
}

func TestAReplyWithoutACommitLineIsAskedAgainForItsReport(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "Done. The tests pass."},
		{Text: "COMMIT: fix: handle the empty case (#4)\n\nHandles the empty case."},
	}}
	work := &fakeWork{changed: [][]string{{"x.go"}}}
	_, svc := workSetup(t, runner, work, nil)

	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if len(runner.tasks) != 2 || !strings.Contains(runner.tasks[1], "COMMIT:") {
		t.Fatalf("the agent must be asked once more for its report, tasks = %q", runner.tasks)
	}
	if len(work.commits) != 1 || !strings.HasPrefix(work.commits[0], "fix: handle the empty case (#4)") {
		t.Fatalf("commits = %q", work.commits)
	}
}

func TestTwoRepliesWithoutACommitLineFailTheRun(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "Done. The tests pass."}, {Text: "Really done."}}}
	work := &fakeWork{changed: [][]string{{"x.go"}}}
	mem, svc := workSetup(t, runner, work, nil)

	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if len(work.commits) != 0 || len(work.pushed) != 0 || len(mem.Pulls) != 0 {
		t.Fatalf("nothing may be committed: commits %q, pushed %v, pulls %d", work.commits, work.pushed, len(mem.Pulls))
	}
	if c := lastComment(mem, 4); !strings.Contains(c, "gave no report") {
		t.Fatalf("failure report = %q", c)
	}
	if is, _ := mem.GetIssue(ctx, 4); !is.HasLabel("ai/failed") {
		t.Fatalf("labels = %v", is.Labels)
	}
}

func TestQuestionWaitsForAnAllowedAnswer(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "I looked at the CI.\n\nNEEDS_INPUT: Should `make lint` install golangci-lint, or expect it on the PATH?"},
		{Text: "COMMIT: build: add a Makefile (#4)\n\nDone."},
	}}
	work := &fakeWork{changed: [][]string{{"Makefile"}}}
	mem, svc := workSetup(t, runner, work, nil)

	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	q := lastComment(mem, 4)
	if !strings.Contains(q, "Should `make lint` install golangci-lint") || !strings.Contains(q, questionMarker) {
		t.Fatalf("question comment = %q", q)
	}
	// What the agent wrote before the question is kept, after it: the question may refer to it.
	if i, j := strings.Index(q, "Should `make lint`"), strings.Index(q, "**What the agent found:**\n\nI looked at the CI."); j < 0 || j < i {
		t.Fatalf("the question comment lost the agent's context, or put it first:\n%s", q)
	}
	if is, _ := mem.GetIssue(ctx, 4); !is.HasLabel("ai/needs-input") || !is.HasLabel("status/in-progress") {
		t.Fatalf("labels = %v", is.Labels)
	}
	if len(work.pushed) != 0 || work.discards != 1 {
		t.Fatalf("a question must push nothing and drop partial changes: pushed %v, discards %d", work.pushed, work.discards)
	}

	// Nothing runs until someone allowed answers; a reader's reply does not count.
	mem.AddComment(4, "visitor", "install it!")
	if ran, _ := svc.RunState(ctx, 4); ran {
		t.Fatal("a reader's reply must not resume the agent")
	}
	mem.AddComment(4, "dev", "Expect it on the PATH.")
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("resume = %t, %v", ran, err)
	}
	if !strings.Contains(runner.tasks[1], "Answer to your question, from @dev") || !strings.Contains(runner.tasks[1], "Expect it on the PATH.") {
		t.Fatalf("round 2 task misses the answer:\n%s", runner.tasks[1])
	}
	if is, _ := mem.GetIssue(ctx, 4); !is.HasLabel("status/in-review") || is.HasLabel("ai/needs-input") {
		t.Fatalf("labels after round 2 = %v", is.Labels)
	}
}

func TestFailingCheckGetsOneRetry(t *testing.T) {
	ctx := context.Background()
	calls := 0
	checks := func(context.Context, string, string) (string, error) {
		calls++
		if calls <= 2 {
			return "--- FAIL: TestX", errors.New("exit status 1")
		}
		return "ok", nil
	}
	runner := &scriptRunner{replies: []agent.Result{{Text: "first try"}, {Text: "COMMIT: fix: x (#4)\n\nfixed"}}}
	work := &fakeWork{changed: [][]string{{"x.go"}}}
	mem, svc := workSetup(t, runner, work, checks)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if len(runner.tasks) != 2 || !strings.Contains(runner.tasks[1], "--- FAIL: TestX") || !strings.Contains(runner.tasks[1], "do not weaken or skip the check") {
		t.Fatalf("tasks = %q", runner.tasks)
	}
	if len(mem.Pulls) != 1 {
		t.Fatal("the change must be delivered once the checks pass")
	}
}

func TestCommitAndPullRequestAfterAFailedCheckDescribeTheWholeChange(t *testing.T) {
	ctx := context.Background()
	calls := 0
	checks := func(context.Context, string, string) (string, error) {
		calls++
		if calls <= 2 {
			return "QF1001", errors.New("exit status 1")
		}
		return "ok", nil
	}
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "COMMIT: feat: add the hint (#4)\n\nAdds the hint to the error."},
		{Text: "COMMIT: fix: satisfy the linter (#4)\n\nApplies De Morgan's law."},
	}}
	work := &fakeWork{changed: [][]string{{"x.go"}}}
	mem, svc := workSetup(t, runner, work, checks)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if len(work.commits) != 1 || !strings.Contains(work.commits[0], "add the hint") {
		t.Fatalf("the commit must describe the hint: %q", work.commits)
	}
	if len(mem.Pulls) != 1 || !strings.Contains(mem.Pulls[0].Title+mem.Pulls[0].Body, "add the hint") {
		t.Fatalf("the pull request must describe the hint: %+v", mem.Pulls)
	}
}

func TestChecksThatKeepFailingStopTheRun(t *testing.T) {
	ctx := context.Background()
	checks := func(context.Context, string, string) (string, error) { return "boom", errors.New("exit status 1") }
	runner := &scriptRunner{replies: []agent.Result{{Text: "a"}, {Text: "b"}}}
	work := &fakeWork{changed: [][]string{{"x.go"}}}
	mem, svc := workSetup(t, runner, work, checks)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if len(work.pushed) != 0 || len(mem.Pulls) != 0 || work.discards != 1 {
		t.Fatalf("nothing may be pushed: pushed %v, pulls %d, discards %d", work.pushed, len(mem.Pulls), work.discards)
	}
	if c := lastComment(mem, 4); !strings.Contains(c, "still fails after 2 attempts") || !strings.Contains(c, "[Run log]") {
		t.Fatalf("failure report = %q", c)
	}
	if is, _ := mem.GetIssue(ctx, 4); !is.HasLabel("ai/failed") || !is.HasLabel("status/in-progress") {
		t.Fatalf("labels = %v", is.Labels)
	}
}

func TestCIChangesAreHandedOverInANewPullRequest(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: x (#4)\n\ny"}}}
	work := &fakeWork{changed: [][]string{{".github/workflows/release.yaml", "Makefile"}, {"Makefile"}}}
	mem, svc := workSetup(t, runner, work, nil)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if len(work.restored) != 1 || work.restored[0] != ".github/workflows/release.yaml" {
		t.Fatalf("restored = %v", work.restored)
	}
	pr, err := mem.FindPullRequest(ctx, work.branch)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"### CI changes for you to apply", "`.github/workflows/release.yaml`", "diff --git a/.github/workflows/release.yaml", "git apply ci.patch", "on the branch `" + work.branch + "`"} {
		if !strings.Contains(pr.Body, want) {
			t.Errorf("pull request body lacks %q:\n%s", want, pr.Body)
		}
	}
	if c := lastComment(mem, 4); !strings.Contains(c, "A human must apply them: the patch is in the description of "+pr.URL) {
		t.Fatalf("report = %q", c)
	}
}

func TestCIChangesOnAnOpenPullRequestGoInAComment(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: x (#4)\n\ny"}}}
	work := &fakeWork{resumed: true, changed: [][]string{{".github/workflows/release.yaml", "Makefile"}, {"Makefile"}}}
	mem, svc := workSetup(t, runner, work, nil)
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: BranchName(4, "issue 4"), Base: "main", Title: "build: x", Body: "first run"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if work.branch != pr.Head {
		t.Fatalf("the test's pull request is on %s, the agent worked on %s", pr.Head, work.branch)
	}
	if c := lastComment(mem, pr.Number); !strings.Contains(c, "### CI changes for you to apply") || !strings.Contains(c, "diff --git a/.github/workflows/release.yaml") {
		t.Fatalf("pull request comment = %q", c)
	}
	if c := lastComment(mem, 4); !strings.Contains(c, "the patch is in a comment on "+pr.URL) {
		t.Fatalf("report = %q", c)
	}
}

// A run with only CI changes on a branch without a pull request ends with the patch, and waits for a
// person instead of failing (TD-8 of #576).
func TestOnlyCIChangesEndTheRunWithThePatch(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: ci: release (#4)\n\ny"}}}
	work := &fakeWork{changed: [][]string{{".github/workflows/release.yaml"}, {}}}
	mem, svc := workSetup(t, runner, work, nil)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if len(work.pushed) != 0 {
		t.Fatalf("pushed %v with nothing to push", work.pushed)
	}
	c := lastComment(mem, 4)
	for _, want := range []string{"changed only CI files", "diff --git a/.github/workflows/release.yaml", "in a pull request of your own", "/ai retry"} {
		if !strings.Contains(c, want) {
			t.Errorf("report lacks %q:\n%s", want, c)
		}
	}
	if is, _ := mem.GetIssue(ctx, 4); is.HasLabel("ai/failed") || !is.HasLabel("status/in-progress") {
		t.Fatalf("labels = %v", is.Labels)
	}
}

func TestCIChangeOfALaterAttemptReplacesTheEarlierOne(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: x (#4)\n\ny"}, {Text: "COMMIT: fix: lint (#4)\n\nz"}}}
	work := &fakeWork{changed: [][]string{{".github/workflows/release.yaml", "Makefile"}, {"Makefile"}}}
	first := true
	checks := func(context.Context, string, string) (string, error) {
		if first { // the first attempt fails its checks, so the agent tries again
			first = false
			work.changed = [][]string{{".github/workflows/release.yaml", "Makefile"}, {"Makefile"}}
			work.calls = 0
			work.patches = map[string]string{".github/workflows/release.yaml": "diff --git second attempt\n"}
			return "lint failed", errors.New("exit status 1")
		}
		return "", nil
	}
	mem, svc := workSetup(t, runner, work, checks)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	pr, err := mem.FindPullRequest(ctx, work.branch)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pr.Body, "diff --git second attempt") || strings.Contains(pr.Body, "+agent's change") {
		t.Fatalf("pull request body:\n%s", pr.Body)
	}
}

// ai-harness-scratch#48: the agent wrote a workflow, a check failed, and on its next attempt the
// agent saw the workflow gone and asked a question. Asking discarded the kept patch with the rest.
func TestCIChangesSurviveARunThatEndsWithAQuestion(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: ci: release (#4)\n\ny"}, {Text: "NEEDS_INPUT: should I write release.yaml again?"}}}
	work := &fakeWork{changed: [][]string{{".github/workflows/release.yaml", "README.md"}, {"README.md"}}}
	checks := func(context.Context, string, string) (string, error) {
		return "make: not found", errors.New("exit status 127")
	}
	mem, svc := workSetup(t, runner, work, checks)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if len(runner.tasks) != 2 || !strings.Contains(runner.tasks[1], "`.github/workflows/release.yaml` out of the working tree") || !strings.Contains(runner.tasks[1], "they are not lost") {
		t.Fatalf("the second attempt is not told about its CI change: %q", runner.tasks)
	}
	if strings.Contains(runner.tasks[0], "not lost") {
		t.Errorf("the first attempt has no CI change to be told about: %s", runner.tasks[0])
	}
	c := lastComment(mem, 4)
	for _, want := range []string{"needs an answer", "### CI changes for you to apply", "The run stopped before it opened a pull request", "diff --git a/.github/workflows/release.yaml"} {
		if !strings.Contains(c, want) {
			t.Errorf("question lacks %q:\n%s", want, c)
		}
	}
}

func TestCIChangesSurviveAFailedRun(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: ci: release (#4)\n\ny"}, {Text: "COMMIT: ci: release (#4)\n\ny"}}}
	work := &fakeWork{changed: [][]string{{".github/workflows/release.yaml", "README.md"}, {"README.md"}}}
	checks := func(context.Context, string, string) (string, error) { return "FAIL", errors.New("exit status 1") }
	mem, svc := workSetup(t, runner, work, checks)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	c := lastComment(mem, 4)
	for _, want := range []string{"still fails after", "/ai retry", "### CI changes for you to apply", "diff --git a/.github/workflows/release.yaml"} {
		if !strings.Contains(c, want) {
			t.Errorf("failure report lacks %q:\n%s", want, c)
		}
	}
}

func TestCISectionOmitsAPatchTooLargeToShow(t *testing.T) {
	big := ciChanges{".github/workflows/x.yaml": strings.Repeat("+line\n", ciPatchLimit/6+1)}
	got := ciSection(big, ciNotInDiff, "on the branch `ai/4-x`")
	if strings.Contains(got, "+line") || !strings.Contains(got, "too large to show here") {
		t.Fatalf("ciSection = %q", got[:min(len(got), 400)])
	}
}

func TestCodeFenceIsLongerThanAnyBacktickRun(t *testing.T) {
	tests := []struct{ in, want string }{
		{"plain", "```"},
		{"a ``` fence", "````"},
		{"`````", "``````"},
	}
	for _, tt := range tests {
		if got := codeFence(tt.in); got != tt.want {
			t.Errorf("codeFence(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestNoChangeIsAFailure(t *testing.T) {
	runner := &scriptRunner{replies: []agent.Result{{Text: "Nothing to do."}}}
	work := &fakeWork{changed: [][]string{{}}}
	mem, svc := workSetup(t, runner, work, nil)
	if _, err := svc.RunState(context.Background(), 4); err != nil {
		t.Fatal(err)
	}
	if c := lastComment(mem, 4); !strings.Contains(c, "without changing any file") {
		t.Fatalf("report = %q", c)
	}
}

func TestResumedBranchMergesTheDefaultBranch(t *testing.T) {
	ctx := context.Background()

	// Clean merge: the agent has nothing to change and the run still delivers.
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: chore: update the branch (#4)\n\nUp to date."}}}
	work := &fakeWork{resumed: true, changed: [][]string{{}}, merge: gitops.MergeResult{Merged: true}}
	mem, svc := workSetup(t, runner, work, nil)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if len(work.merged) != 1 || work.merged[0] != "main" || len(work.pushed) != 1 {
		t.Fatalf("merged %v, pushed %v; last comment: %s", work.merged, work.pushed, lastComment(mem, 4))
	}
	if !strings.Contains(runner.tasks[0], "merged `main` into this branch without conflicts") {
		t.Errorf("task: %s", runner.tasks[0])
	}

	// Conflict: the task names the files, and markers left behind send the agent back.
	runner = &scriptRunner{replies: []agent.Result{{Text: "first"}, {Text: "COMMIT: fix: resolve (#4)\n\nResolved."}}}
	work = &fakeWork{resumed: true, changed: [][]string{{"a.go"}}, merge: gitops.MergeResult{Conflicts: []string{"a.go"}}, markers: []string{"a.go"}}
	_, svc = workSetup(t, runner, work, nil)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(runner.tasks[0], "## Merge conflicts") || !strings.Contains(runner.tasks[0], "`a.go`") {
		t.Errorf("task: %s", runner.tasks[0])
	}
	if len(runner.tasks) != 2 || !strings.Contains(runner.tasks[1], "still hold conflict markers") {
		t.Errorf("tasks: %q", runner.tasks)
	}
}

func TestNewBranchIsNotMerged(t *testing.T) {
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: feat: x (#4)\n\nDone."}}}
	work := &fakeWork{changed: [][]string{{"x.go"}}}
	_, svc := workSetup(t, runner, work, nil)
	if _, err := svc.RunState(context.Background(), 4); err != nil {
		t.Fatal(err)
	}
	if len(work.merged) != 0 {
		t.Fatalf("a new branch has nothing to merge, got %v", work.merged)
	}
}

func TestStatesWithoutAnAgentDoNothing(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{}
	mem, svc := workSetup(t, runner, &fakeWork{}, nil)
	labels, _ := mem.ListLabels(ctx)
	for _, l := range labels {
		if l.Name == "status/todo" {
			_ = mem.AddIssueLabels(ctx, 4, []string{l.Name})
		}
	}
	if ran, err := svc.RunState(ctx, 4); err != nil || ran || len(runner.tasks) != 0 {
		t.Fatalf("RunState in Todo = %t, %v", ran, err)
	}
}

func TestReenteringTheStateStartsANewRun(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: a (#4)\n\nfirst"}, {Text: "COMMIT: b (#4)\n\nsecond"}}}
	work := &fakeWork{changed: [][]string{{"Makefile"}}}
	mem, svc := workSetup(t, runner, work, nil)
	if _, err := svc.RunState(ctx, 4); err != nil { // → In Review
		t.Fatal(err)
	}
	labels, _ := mem.ListLabels(ctx)
	for _, l := range labels {
		if l.Name == "status/in-progress" { // a human sends it back
			_ = mem.AddIssueLabels(ctx, 4, []string{l.Name})
		}
	}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran || len(runner.tasks) != 2 {
		t.Fatalf("re-entry run = %t, %v, tasks %d", ran, err, len(runner.tasks))
	}
}

func TestBranchName(t *testing.T) {
	for title, want := range map[string]string{
		"Create a Makefile to track common target":             "ai/4-create-a-makefile-to-track-common-target",
		"Fix: the `board-sync` job fails on PRs!!":             "ai/4-fix-the-board-sync-job-fails-on-prs",
		"A very long title that keeps going on and on and on.": "ai/4-a-very-long-title-that-keeps-going-on",
		"   ": "ai/4",
	} {
		if got := BranchName(4, title); got != want {
			t.Errorf("BranchName(%q) = %q, want %q", title, got, want)
		}
	}
}

func fsys(extra map[string]string) fstest.MapFS {
	m := fstest.MapFS{
		"claude.yaml": {Data: []byte("auth: { mode: oauth_token }\nmodels: { default: claude-sonnet-5-5 }\ndefaults: { model: default, max_turns: 5, timeout: 1m }\n")},
		"p.md":        {Data: []byte("prompt")},
		// The question rules the engine appends by role (questions.go).
		questionsPrompt:         {Data: []byte(questionsRules)},
		architectDecidePrompt:   {Data: []byte(architectDecideRules)},
		implementerDecidePrompt: {Data: []byte(implementerDecideRules)},
		askFirstPrompt:          {Data: []byte(askFirstRules)},
	}
	for k, v := range extra {
		m[k] = &fstest.MapFile{Data: []byte(v)}
	}
	return m
}

type captureRunner struct{ req agent.Request }

func (c *captureRunner) Run(_ context.Context, req agent.Request) (agent.Result, error) {
	c.req = req
	return agent.Result{Text: "COMMIT: x (#4)\n\nx"}, nil
}

func TestRepositoryAgentSettingsApply(t *testing.T) {
	ctx := context.Background()
	runner := &captureRunner{}
	_, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"x"}}}, nil)
	cfg, err := agent.Load(fsys(map[string]string{
		"claude.yaml":             "auth: { mode: oauth_token }\nmodels: { default: claude-sonnet-5-5, strong: claude-opus-5-5 }\ndefaults: { model: default, max_turns: 5, timeout: 1m }\n",
		"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	svc.States.Project.Agents = map[string]project.AgentSettings{"implementer": {Settings: agent.Settings{Model: "strong"}, Allow: []string{"Bash(make:*)"}, Deny: []string{"Bash(rm:*)"}}}
	svc.Agents = forRepo(t, cfg, svc.States.Project)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	a := runner.req.Agent
	if a.Model != "claude-opus-5-5" || a.Allow[len(a.Allow)-1] != "Bash(make:*)" || a.Deny[len(a.Deny)-1] != "Bash(rm:*)" {
		t.Fatalf("agent = %+v", a)
	}

	// A workflow state's own model override wins over the repository's.
	got, err := svc.agentFor(&workflow.Hook{Agent: "implementer", Model: "default"}, svc.repoPolicy())
	if err != nil || got.Model != "claude-sonnet-5-5" {
		t.Fatalf("agentFor = %+v, %v", got, err)
	}
}

func TestTicketAgentsGetTheWholeSpecification(t *testing.T) {
	// A refined ticket longer than the old 6000-byte cut, with its acceptance criteria at the end.
	body := "## Summary\n" + strings.Repeat("→ requirement text. ", 700) + "\n## Acceptance criteria\n- **AC-63** the last one"
	is := forge.Issue{Number: 76, Title: "Long ticket", Body: body}
	pr := forge.PullRequest{Number: 9, Head: "ai/76", Base: "main"}
	tests := []struct {
		name string
		task string
	}{
		{"implementer", WorkTask("o/r", is, nil, "ai/76", false, nil).String()},
		{"reproducer", ReproduceTask("o/r", is, nil, "ai/76", false, nil).String()},
		{"reviewer", ReviewTask("o/r", is, pr, "", firstRound).String()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(tt.task, body) {
				t.Errorf("the task does not hold the whole ticket body (%d bytes)", len(body))
			}
		})
	}
}

func TestNeedsInput(t *testing.T) {
	long := strings.Repeat("x", questionContextLimit+10)
	tests := []struct {
		name, reply string
		ok          bool
		want        agentQuestion
	}{
		{name: "no question", reply: "COMMIT: feat: x (#1)\n\nDone."},
		{name: "a question alone", reply: "NEEDS_INPUT: Which format?", ok: true, want: agentQuestion{Text: "Which format?"}},
		{
			name:  "context before the question",
			reply: "I found two routes.\n\n1. Keep the job.\n2. Yes.\n3. No.\n\nNEEDS_INPUT: Which route? Please also confirm my answers to 2 and 3.",
			ok:    true,
			want:  agentQuestion{Text: "Which route? Please also confirm my answers to 2 and 3.", Context: "I found two routes.\n\n1. Keep the job.\n2. Yes.\n3. No."},
		},
		{
			name:  "a question over several lines",
			reply: "Context.\nNEEDS_INPUT:\n1. **First?**\n2. **Second?**\n",
			ok:    true,
			want:  agentQuestion{Text: "1. **First?**\n2. **Second?**", Context: "Context."},
		},
		{name: "the marker only at a line start", reply: "I would write NEEDS_INPUT: here, but no."},
		{name: "a long context is kept whole here", reply: long + "\nNEEDS_INPUT: ok?", ok: true, want: agentQuestion{Text: "ok?", Context: long}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := needsInput(tt.reply)
			if ok != tt.ok || got != tt.want {
				t.Fatalf("needsInput = %+v, %t; want %+v, %t", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestQuestionClipsALongContext(t *testing.T) {
	ctx := context.Background()
	long := strings.Repeat("found ", questionContextLimit)
	runner := &scriptRunner{replies: []agent.Result{{Text: long + "\nNEEDS_INPUT: Which route?"}}}
	mem, svc := workSetup(t, runner, &fakeWork{}, nil)

	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	q := lastComment(mem, 4)
	if !strings.Contains(q, "Which route?") || !strings.Contains(q, "_(Cut here to fit") || len(nextactions.Strip(q)) > questionContextLimit+2000 {
		t.Fatalf("question comment (%d bytes) is not clipped after the question:\n%.300s…", len(q), q)
	}
}
