package dispatch

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// ciFixCatalog is a feature workflow whose In Review sends a ticket back to In Progress.
func ciFixCatalog(t *testing.T) workflow.Catalog {
	t.Helper()
	cat, err := workflow.NewCatalog(workflow.Workflow{Name: "feature", Version: 1, Board: "Feature", ClosedState: "done",
		States: []workflow.State{
			{ID: "in-progress", Label: "status/in-progress", Column: "In Progress", OnEnter: &workflow.Hook{Agent: "implementer"}},
			{ID: "in-review", Label: "status/in-review", Column: "In Review", OnEnter: &workflow.Hook{Agent: "reviewer"}},
			{ID: "done", Label: "status/done", Column: "Done"},
		},
		Transitions: []workflow.Transition{
			{From: "in-progress", To: "in-review", By: []string{"agent:implementer"}},
			{From: "in-review", To: "in-progress", By: []string{"agent:reviewer", "human"}},
			{From: "in-review", To: "done", By: []string{"human"}},
		}})
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// ciFixForge fails some writes and reads of a memory forge, and may change the ticket when it is read.
type ciFixForge struct {
	*forge.Memory
	failLabels    map[int64]bool
	failDelete    bool
	commitRunsErr error
	onGetIssue    func(number int64)
}

func (f *ciFixForge) AddIssueLabels(ctx context.Context, number int64, labels []string) error {
	if f.failLabels[number] {
		return errors.New("labels: refused")
	}
	return f.Memory.AddIssueLabels(ctx, number, labels)
}

func (f *ciFixForge) DeleteComment(ctx context.Context, id int64) error {
	if f.failDelete {
		return errors.New("delete: refused")
	}
	return f.Memory.DeleteComment(ctx, id)
}

func (f *ciFixForge) CommitRuns(ctx context.Context, sha string) ([]forge.Run, error) {
	if f.commitRunsErr != nil {
		return nil, f.commitRunsErr
	}
	return f.Memory.CommitRuns(ctx, sha)
}

func (f *ciFixForge) GetIssue(ctx context.Context, number int64) (forge.Issue, error) {
	if f.onGetIssue != nil {
		f.onGetIssue(number)
	}
	return f.Memory.GetIssue(ctx, number)
}

// ciFixSetup is a repository under level whose tickets are added by addCIFixTicket.
func ciFixSetup(t *testing.T, level project.Autonomy) (*forge.Memory, *ciFixForge, *Service) {
	t.Helper()
	mem, svc := setup(t, &fakeRunner{})
	for _, name := range []string{"status/in-progress", "status/in-review", "status/done", "workflow/feature@1"} {
		if _, err := mem.EnsureLabel(context.Background(), forge.LabelSpec{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	f := &ciFixForge{Memory: mem, failLabels: map[int64]bool{}}
	svc.T = f
	svc.LabelJobs = true
	svc.States = &StateRunner{Catalog: ciFixCatalog(t), Project: project.Config{Autonomy: level}}
	return mem, f, svc
}

// addCIFixTicket is ticket n in In Review with an open pull request, whose head carries the engine's
// record of kind (none when ""), an approval of the head when approved, and a failed ci.yaml run.
func addCIFixTicket(t *testing.T, mem *forge.Memory, n int64, kind string, approved bool) string {
	t.Helper()
	ctx := context.Background()
	mem.AddIssue(n, true, "workflow/feature@1", "status/in-review")
	branch := BranchName(n, "x")
	if _, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "x", Head: branch, Base: "main", Body: "Closes #" + itoa(n)}); err != nil {
		t.Fatal(err)
	}
	mem.Files[branch] = map[string]string{"x.go": "package x"}
	sha, err := mem.BranchHead(ctx, branch)
	if err != nil {
		t.Fatal(err)
	}
	if kind != "" {
		mem.AddComment(n, "ai-bot", "✅ report\n"+headRecordLine(n, sha, kind))
	}
	if approved {
		mem.AddComment(n, "ai-bot", reviewCountBody(n, reviewEvent{Kind: reviewEventApprove, Head: sha}))
	}
	runID := 1000 + n*10
	mem.SetRun(forge.Run{ID: runID, Status: forge.RunCompleted, Conclusion: forge.RunFailure, Commit: sha, Workflow: "ci.yaml"})
	mem.SetJobs(runID, []forge.Job{{ID: runID + 1, Name: "test", Status: forge.RunCompleted, Conclusion: forge.RunFailure}})
	return sha
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func ciFixComments(mem *forge.Memory, n int64) []string {
	var out []string
	for _, c := range mem.Comments[n] {
		if strings.Contains(c, "ai-harness:ci-fix") {
			out = append(out, c)
		}
	}
	return out
}

// AC-1, AC-2, AC-4 (no review-count record), AC-5, AC-12, AC-25, AC-26: the round starts once per head.
func TestStartCIFixesStartsOneRound(t *testing.T) {
	for name, kind := range map[string]string{"approved implementer head": headByImplementer, "parent merge": headByParentMerge, "resolve": headByResolve} {
		t.Run(name, func(t *testing.T) {
			mem, _, svc := ciFixSetup(t, project.AutonomyAuto)
			sha := addCIFixTicket(t, mem, 4, kind, kind == headByImplementer)
			before := strings.Count(strings.Join(mem.Comments[4], "\n"), "review-count")
			started, err := svc.StartCIFixes(context.Background())
			if err != nil || started != 1 {
				t.Fatalf("StartCIFixes = %d, %v; want 1 round", started, err)
			}
			if got := status(mem, 4); got != "status/in-progress" {
				t.Errorf("status = %s, want status/in-progress", got)
			}
			recs := ciFixComments(mem, 4)
			if len(recs) != 1 {
				t.Fatalf("%d CI fix comments, want 1", len(recs))
			}
			for _, want := range []string{shortSHA(sha), "`ci.yaml`", "`test`", "`/ai stop`", "`--autonomy guided`", "outcome=round"} {
				if !strings.Contains(recs[0], want) {
					t.Errorf("comment lacks %q:\n%s", want, recs[0])
				}
			}
			if strings.Contains(recs[0], "/ai retry") {
				t.Error("on a platform that starts the job, the comment names no /ai retry")
			}
			if after := strings.Count(strings.Join(mem.Comments[4], "\n"), "review-count"); after != before {
				t.Errorf("review-count records %d → %d, want none added (FR-10)", before, after)
			}
			// The round ran and the ticket is back in review on the same head: no second round (AC-5).
			if err := mem.AddIssueLabels(context.Background(), 4, []string{"status/in-review"}); err != nil {
				t.Fatal(err)
			}
			if started, err := svc.StartCIFixes(context.Background()); err != nil || started != 0 {
				t.Fatalf("second StartCIFixes = %d, %v; want nothing", started, err)
			}
			if got := status(mem, 4); got != "status/in-review" || len(ciFixComments(mem, 4)) != 1 {
				t.Errorf("second reconcile moved the ticket (%s) or posted again", got)
			}
		})
	}
}

// AC-6, AC-7, AC-10, AC-13, AC-14, AC-15, AC-16: nothing moves and nothing is written.
func TestStartCIFixesLeavesTicketsAlone(t *testing.T) {
	tests := map[string]struct {
		level    project.Autonomy
		kind     string
		approved bool
		label    string
		runs     func(mem *forge.Memory, sha string)
	}{
		"AC-6 head of an automatic round": {kind: headByCIFix, approved: true},
		"AC-7 ai/working":                 {kind: headByImplementer, approved: true, label: labelWorking},
		"AC-7 ai/paused":                  {kind: headByImplementer, approved: true, label: labelPaused},
		"AC-7 ai/needs-input":             {kind: headByImplementer, approved: true, label: labelNeedsInput},
		"AC-7 ai/failed":                  {kind: headByImplementer, approved: true, label: labelFailed},
		"AC-7 ai/deferred":                {kind: headByImplementer, approved: true, label: labelDeferred},
		"AC-10 review of the head due":    {kind: headByImplementer},
		"AC-13 standard":                  {level: project.AutonomyStandard, kind: headByImplementer, approved: true},
		"AC-13 guided":                    {level: project.AutonomyGuided, kind: headByImplementer, approved: true},
		"AC-16 a person's head":           {kind: ""},
		"AC-14 another run in progress": {kind: headByImplementer, approved: true, runs: func(mem *forge.Memory, sha string) {
			mem.SetRun(forge.Run{ID: 5000, Status: "in_progress", Commit: sha, Workflow: "lint.yaml"})
		}},
		"AC-15 rerun passed": {kind: headByImplementer, approved: true, runs: func(mem *forge.Memory, sha string) {
			mem.SetRun(forge.Run{ID: 5000, Status: forge.RunCompleted, Conclusion: forge.RunSuccess, Commit: sha, Workflow: "ci.yaml"})
		}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			level := tt.level
			if level == "" {
				level = project.AutonomyAuto
			}
			mem, _, svc := ciFixSetup(t, level)
			sha := addCIFixTicket(t, mem, 4, tt.kind, tt.approved)
			if tt.label != "" {
				if err := mem.AddIssueLabels(context.Background(), 4, []string{tt.label}); err != nil {
					t.Fatal(err)
				}
			}
			if tt.runs != nil {
				tt.runs(mem, sha)
			}
			started, err := svc.StartCIFixes(context.Background())
			if err != nil || started != 0 {
				t.Fatalf("StartCIFixes = %d, %v; want nothing", started, err)
			}
			if got := status(mem, 4); got != "status/in-review" {
				t.Errorf("status = %s, want status/in-review", got)
			}
			if c := ciFixComments(mem, 4); len(c) != 0 {
				t.Errorf("record written: %v", c)
			}
			if tt.label == "" {
				return
			}
			// AC-8: the hold lifts on the same failed head, and the next reconcile starts the round.
			if err := mem.RemoveIssueLabel(context.Background(), 4, tt.label); err != nil {
				t.Fatal(err)
			}
			if started, err := svc.StartCIFixes(context.Background()); err != nil || started != 1 {
				t.Errorf("after the hold lifted: StartCIFixes = %d, %v; want 1", started, err)
			}
		})
	}
}

// AC-15, EC-3: only the engine's own workflow failed.
func TestStartCIFixesIgnoresTheEngineWorkflow(t *testing.T) {
	mem, _, svc := ciFixSetup(t, project.AutonomyAuto)
	mem.AddIssue(4, true, "workflow/feature@1", "status/in-review")
	branch := BranchName(4, "x")
	if _, err := mem.CreatePullRequest(context.Background(), forge.PullRequest{Title: "x", Head: branch, Base: "main", Body: "Closes #4"}); err != nil {
		t.Fatal(err)
	}
	mem.Files[branch] = map[string]string{"x.go": "package x"}
	sha, _ := mem.BranchHead(context.Background(), branch)
	mem.AddComment(4, "ai-bot", headRecordLine(4, sha, headByParentMerge))
	mem.SetRun(forge.Run{ID: 9, Status: forge.RunCompleted, Conclusion: forge.RunFailure, Commit: sha, Workflow: "agents.yaml"})
	if started, err := svc.StartCIFixes(context.Background()); err != nil || started != 0 {
		t.Fatalf("StartCIFixes = %d, %v; want nothing", started, err)
	}
}

// AC-17: a failed read of the runs writes nothing and warns; the next reconcile starts the round.
func TestStartCIFixesRetriesAfterAFailedRead(t *testing.T) {
	mem, f, svc := ciFixSetup(t, project.AutonomyAuto)
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	addCIFixTicket(t, mem, 4, headByImplementer, true)
	f.commitRunsErr = errors.New("runs: unreachable")
	if started, err := svc.StartCIFixes(context.Background()); err != nil || started != 0 {
		t.Fatalf("StartCIFixes = %d, %v; want nothing", started, err)
	}
	if len(ciFixComments(mem, 4)) != 0 || !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), "issue=4") {
		t.Fatalf("want no record and a warning naming the issue:\n%s", logs.String())
	}
	f.commitRunsErr = nil
	if started, err := svc.StartCIFixes(context.Background()); err != nil || started != 1 {
		t.Fatalf("StartCIFixes = %d, %v; want 1", started, err)
	}
}

// AC-18, EC-8: a failed move withdraws the record and is returned; the other ticket gets its round.
// A failed withdrawal keeps the record.
func TestStartCIFixesFailedMove(t *testing.T) {
	for _, failDelete := range []bool{false, true} {
		mem, f, svc := ciFixSetup(t, project.AutonomyAuto)
		addCIFixTicket(t, mem, 4, headByImplementer, true)
		addCIFixTicket(t, mem, 8, headByImplementer, true)
		f.failLabels[4], f.failDelete = true, failDelete
		started, err := svc.StartCIFixes(context.Background())
		if err == nil || !strings.Contains(err.Error(), "#4") {
			t.Fatalf("err = %v, want one naming #4", err)
		}
		if started != 1 || status(mem, 8) != "status/in-progress" {
			t.Errorf("started %d, #8 in %s; want #8 moved", started, status(mem, 8))
		}
		if got, want := len(ciFixComments(mem, 4)), map[bool]int{false: 0, true: 1}[failDelete]; got != want {
			t.Errorf("failDelete=%t: #4 has %d record(s), want %d", failDelete, got, want)
		}
	}
}

// AC-19, EC-7: the ticket left its state between the read and the move.
func TestStartCIFixesTicketMovedMeanwhile(t *testing.T) {
	mem, f, svc := ciFixSetup(t, project.AutonomyAuto)
	addCIFixTicket(t, mem, 4, headByImplementer, true)
	f.onGetIssue = func(n int64) {
		f.onGetIssue = nil
		mem.Actor = "dev"
		_ = mem.AddIssueLabels(context.Background(), n, []string{"status/in-progress"})
		mem.Actor = ""
	}
	if started, err := svc.StartCIFixes(context.Background()); err != nil || started != 0 {
		t.Fatalf("StartCIFixes = %d, %v; want nothing", started, err)
	}
	if len(ciFixComments(mem, 4)) != 0 {
		t.Error("a record was written")
	}
}

// AC-20: on a platform that starts no job on the bot's label change, the comment names /ai retry.
func TestStartCIFixesOnGitHubNamesRetry(t *testing.T) {
	mem, _, svc := ciFixSetup(t, project.AutonomyAuto)
	svc.LabelJobs = false
	addCIFixTicket(t, mem, 4, headByImplementer, true)
	if started, err := svc.StartCIFixes(context.Background()); err != nil || started != 1 {
		t.Fatalf("StartCIFixes = %d, %v", started, err)
	}
	if c := ciFixComments(mem, 4); len(c) != 1 || !strings.Contains(c[0], "`/ai retry`") {
		t.Errorf("comment = %v, want one naming /ai retry", c)
	}
}

// AC-21, NFR-2: copies of the records in text the engine neutralised, or a person's, do not count.
func TestStartCIFixesIgnoresCopiedRecords(t *testing.T) {
	mem, _, svc := ciFixSetup(t, project.AutonomyAuto)
	sha := addCIFixTicket(t, mem, 4, headByImplementer, true)
	copied := "<!-- ai-harness:ci-fix #4 head=" + sha + " outcome=round -->"
	mem.AddComment(4, "ai-bot", "✅ report\n"+neutralise(copied))
	mem.AddComment(4, "dev", copied)
	if started, err := svc.StartCIFixes(context.Background()); err != nil || started != 1 {
		t.Fatalf("StartCIFixes = %d, %v; want 1", started, err)
	}
	if neutralise(headRecordLine(4, sha, headByImplementer)) == headRecordLine(4, sha, headByImplementer) {
		t.Error("neutralise must break the head record")
	}
}

// AC-24: each start and hold is logged with issue, head and reason, and never with log text.
func TestStartCIFixesLogs(t *testing.T) {
	mem, _, svc := ciFixSetup(t, project.AutonomyAuto)
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	addCIFixTicket(t, mem, 4, headByImplementer, true)
	addCIFixTicket(t, mem, 8, headByImplementer, false) // its review is due
	mem.SetJobLog(1041, "SECRET LOG LINE")
	if _, err := svc.StartCIFixes(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"CI fix round started by the engine", "CI fix round held"} {
		line := ""
		for _, l := range strings.Split(logs.String(), "\n") {
			if strings.Contains(l, want) {
				line = l
			}
		}
		if line == "" || !strings.Contains(line, "issue=") || !strings.Contains(line, "head=") || !strings.Contains(line, "reason=") {
			t.Errorf("log line %q: %q, want issue, head and reason", want, line)
		}
	}
	if strings.Contains(logs.String(), "SECRET") {
		t.Error("a job log was read or logged")
	}
}

// AC-11, AC-27, TD-6: the D13 rule.
func TestD13Held(t *testing.T) {
	ci := []forge.Run{{Workflow: "ci.yaml"}}
	pending := func(files ...string) []cihandoff.Pending {
		return []cihandoff.Pending{{Handoff: cihandoff.Handoff{Latest: files, Digest: "abc"}}}
	}
	tests := map[string]struct {
		pending []cihandoff.Pending
		failed  []forge.Run
		want    bool
	}{
		"AC-11 the failed workflow's file":     {pending(".gitea/workflows/ci.yaml"), ci, true},
		"github workflow":                      {pending(".github/workflows/ci.yaml"), ci, true},
		"AC-27 a script":                       {pending(".gitea/scripts/pull-base.sh"), ci, true},
		"another workflow":                     {pending(".gitea/workflows/lint.yaml"), ci, false},
		"one of two failed workflows":          {pending(".gitea/workflows/ci.yaml"), append(ci, forge.Run{Workflow: "lint.yaml"}), false},
		"no handoff":                           {nil, ci, false},
		"too large, its marker names the file": {[]cihandoff.Pending{{Handoff: cihandoff.Handoff{Latest: []string{".gitea/workflows/ci.yaml"}}}}, ci, true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got := d13Held(tt.pending, tt.failed); got != tt.want {
				t.Errorf("d13Held = %t, want %t", got, tt.want)
			}
		})
	}
	c := ciFixCandidate{is: forge.Issue{Number: 4}, sha: "abcdef0123456789", pr: forge.PullRequest{URL: "https://git/pulls/9"}}
	body := handoffHoldBody(c, []ciJob{{"ci.yaml", "test"}}, pending(".gitea/workflows/ci.yaml"))
	for _, want := range []string{"`test`", "`/ai apply-ci abc`", "outcome=handoff"} {
		if !strings.Contains(body, want) {
			t.Errorf("D13 comment lacks %q:\n%s", want, body)
		}
	}
}

// TD-4, NFR-6: ciVerdict waits for every latest run, and failedCIRuns keeps its rule.
func TestCIVerdict(t *testing.T) {
	tests := map[string]struct {
		runs   []forge.Run
		failed int
		ended  bool
	}{
		"failed":       {[]forge.Run{{ID: 1, Workflow: "ci.yaml", Status: forge.RunCompleted, Conclusion: forge.RunFailure}}, 1, true},
		"timed out":    {[]forge.Run{{ID: 1, Workflow: "ci.yaml", Status: forge.RunCompleted, Conclusion: forge.RunTimedOut}}, 1, true},
		"in progress":  {[]forge.Run{{ID: 1, Workflow: "ci.yaml", Status: forge.RunCompleted, Conclusion: forge.RunFailure}, {ID: 2, Workflow: "lint.yaml", Status: "in_progress"}}, 1, false},
		"rerun passed": {[]forge.Run{{ID: 1, Workflow: "ci.yaml", Status: forge.RunCompleted, Conclusion: forge.RunFailure}, {ID: 2, Workflow: "ci.yaml", Status: forge.RunCompleted, Conclusion: forge.RunSuccess}}, 0, true},
		"engine only":  {[]forge.Run{{ID: 1, Workflow: "agents.yaml", Status: forge.RunCompleted, Conclusion: forge.RunFailure}}, 0, true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			failed, ended := ciVerdict(tt.runs)
			if len(failed) != tt.failed || ended != tt.ended || len(failedCIRuns(tt.runs)) != tt.failed {
				t.Errorf("ciVerdict = %d failed, ended %t; want %d, %t", len(failed), ended, tt.failed, tt.ended)
			}
		})
	}
}

// TD-5, A-12: an approval record with and without its head.
func TestApproveRecordHead(t *testing.T) {
	for _, head := range []string{"", "abc123"} {
		body := reviewCountBody(4, reviewEvent{Kind: reviewEventApprove, Head: head})
		e, ok := reviewRecord(forge.Comment{Author: "ai-bot", Body: body}, "ai-bot", 4)
		if !ok || e.Kind != reviewEventApprove || e.Head != head {
			t.Errorf("head %q: reviewRecord = %+v, %t", head, e, ok)
		}
	}
}

// TD-7: the first entry into the state after a round record is the automatic round, its retries too.
func TestIsCIFixEntry(t *testing.T) {
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true)
	mem.AddComment(4, "ai-bot", "x\n<!-- ai-harness:ci-fix #4 head=abc outcome=round -->")
	comments, _ := mem.ListComments(context.Background(), 4)
	at := comments[0].CreatedAt
	events := []forge.LabelEvent{
		{ID: 1, Label: "status/in-progress", Added: true, CreatedAt: at.Add(-10)},
		{ID: 2, Label: "status/in-progress", Added: false, CreatedAt: at.Add(-5)},
		{ID: 3, Label: "status/in-progress", Added: true, CreatedAt: at.Add(1)},
	}
	if !isCIFixEntry(comments, "ai-bot", 4, events, "status/in-progress", 3) {
		t.Error("the entry after the record is the automatic round")
	}
	if isCIFixEntry(comments, "ai-bot", 4, events, "status/in-progress", 1) {
		t.Error("an entry before the record is not")
	}
	if isCIFixEntry(comments, "dev", 4, events, "status/in-progress", 3) {
		t.Error("only the bot's record counts")
	}
}
