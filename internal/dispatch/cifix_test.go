package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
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
	// onAddLabels runs before each label write; heads, when it names a branch, is its head.
	onAddLabels func(number int64, labels []string)
	heads       map[string]string
}

func (f *ciFixForge) AddIssueLabels(ctx context.Context, number int64, labels []string) error {
	if f.onAddLabels != nil {
		f.onAddLabels(number, labels)
	}
	if f.failLabels[number] {
		return errors.New("labels: refused")
	}
	return f.Memory.AddIssueLabels(ctx, number, labels)
}

func (f *ciFixForge) BranchHead(ctx context.Context, branch string) (string, error) {
	if h, ok := f.heads[branch]; ok {
		return h, nil
	}
	return f.Memory.BranchHead(ctx, branch)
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
			started, err := svc.StartCIFixes(context.Background(), nil)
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
			if started, err := svc.StartCIFixes(context.Background(), nil); err != nil || started != 0 {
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
		// arrange sets the hold up; lift, when set, lifts it on the same head (AC-8).
		arrange func(mem *forge.Memory, svc *Service)
		lift    func(mem *forge.Memory, svc *Service)
	}{
		"review of an automatic round's head due": {kind: headByCIFix},
		"AC-7 ai/working":                         {kind: headByImplementer, approved: true, label: labelWorking},
		"AC-7 ai/paused":                          {kind: headByImplementer, approved: true, label: labelPaused},
		"AC-7 ai/needs-input":                     {kind: headByImplementer, approved: true, label: labelNeedsInput},
		"AC-7 ai/failed":                          {kind: headByImplementer, approved: true, label: labelFailed},
		"AC-7 ai/deferred":                        {kind: headByImplementer, approved: true, label: labelDeferred},
		"AC-10 review of the head due":            {kind: headByImplementer},
		"AC-13 standard":                          {level: project.AutonomyStandard, kind: headByImplementer, approved: true},
		"AC-13 guided":                            {level: project.AutonomyGuided, kind: headByImplementer, approved: true},
		"AC-16 a person's head":                   {kind: ""},
		"AC-7 budget reached": {kind: headByImplementer, approved: true,
			arrange: func(mem *forge.Memory, svc *Service) {
				svc.Agents.Claude.TicketBudgetUSD = 1
				mem.AddComment(4, "ai-bot", "an earlier run\n"+usage.Format(usage.Record{Version: usage.Version, RunID: "1-c1", Agent: "implementer", Model: "m", Usage: usage.Usage{CostUSD: 2}, Outcome: usage.OK, Ticket: 4}))
			},
			lift: func(_ *forge.Memory, svc *Service) { svc.Agents.Claude.TicketBudgetUSD = 10 }},
		"AC-16 a pull request from a fork": {kind: headByImplementer, approved: true,
			arrange: func(mem *forge.Memory, _ *Service) { mem.Pulls[0].Fork = true }},
		"AC-16 a closed pull request": {kind: headByImplementer, approved: true,
			arrange: func(mem *forge.Memory, _ *Service) {
				if err := mem.ClosePullRequest(context.Background(), mem.Pulls[0].Number); err != nil {
					panic(err)
				}
			}},
		"AC-16 a merged pull request": {kind: headByImplementer, approved: true,
			arrange: func(mem *forge.Memory, _ *Service) { mem.Pulls[0].Open, mem.Pulls[0].Merged = false, true }},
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
			if tt.arrange != nil {
				tt.arrange(mem, svc)
			}
			comments := len(mem.Comments[4])
			started, err := svc.StartCIFixes(context.Background(), nil)
			if err != nil || started != 0 {
				t.Fatalf("StartCIFixes = %d, %v; want nothing", started, err)
			}
			if got := status(mem, 4); got != "status/in-review" {
				t.Errorf("status = %s, want status/in-review", got)
			}
			if c := ciFixComments(mem, 4); len(c) != 0 {
				t.Errorf("record written: %v", c)
			}
			if got := len(mem.Comments[4]); got != comments {
				t.Errorf("%d comment(s) posted, want none", got-comments)
			}
			switch {
			case tt.label != "":
				// AC-8: the hold lifts on the same failed head, and the next reconcile starts the round.
				if err := mem.RemoveIssueLabel(context.Background(), 4, tt.label); err != nil {
					t.Fatal(err)
				}
			case tt.lift != nil:
				tt.lift(mem, svc)
			default:
				return
			}
			if started, err := svc.StartCIFixes(context.Background(), nil); err != nil || started != 1 {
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
	if started, err := svc.StartCIFixes(context.Background(), nil); err != nil || started != 0 {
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
	if started, err := svc.StartCIFixes(context.Background(), nil); err != nil || started != 0 {
		t.Fatalf("StartCIFixes = %d, %v; want nothing", started, err)
	}
	if len(ciFixComments(mem, 4)) != 0 || !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), "issue=4") {
		t.Fatalf("want no record and a warning naming the issue:\n%s", logs.String())
	}
	f.commitRunsErr = nil
	if started, err := svc.StartCIFixes(context.Background(), nil); err != nil || started != 1 {
		t.Fatalf("StartCIFixes = %d, %v; want 1", started, err)
	}
}

// AC-18, EC-8: a failed move withdraws the record and is returned; the other ticket gets its round.
// A failed withdrawal keeps the record.
func TestStartCIFixesFailedMove(t *testing.T) {
	for _, failDelete := range []bool{false, true} {
		mem, f, svc := ciFixSetup(t, project.AutonomyAuto)
		var logs bytes.Buffer
		svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
		sha := addCIFixTicket(t, mem, 4, headByImplementer, true)
		addCIFixTicket(t, mem, 8, headByImplementer, true)
		f.failLabels[4], f.failDelete = true, failDelete
		started, err := svc.StartCIFixes(context.Background(), nil)
		if err == nil || !strings.Contains(err.Error(), "#4") {
			t.Fatalf("err = %v, want one naming #4", err)
		}
		// TD-4: the ticket's error is logged with its issue and its head.
		line := ""
		for _, l := range strings.Split(logs.String(), "\n") {
			if strings.Contains(l, "level=ERROR") && strings.Contains(l, `msg="CI fix round not started"`) {
				line = l
			}
		}
		if !strings.Contains(line, "issue=4") || !strings.Contains(line, "head="+sha) {
			t.Errorf("error line = %q, want issue=4 and head=%s", line, sha)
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
	if started, err := svc.StartCIFixes(context.Background(), nil); err != nil || started != 0 {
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
	if started, err := svc.StartCIFixes(context.Background(), nil); err != nil || started != 1 {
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
	if started, err := svc.StartCIFixes(context.Background(), nil); err != nil || started != 1 {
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
	if _, err := svc.StartCIFixes(context.Background(), nil); err != nil {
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

// TD-4, NFR-6, FR-8 of #658: ciVerdict is the one rule of what the CI of a commit says.
func TestCIVerdict(t *testing.T) {
	run := func(id int64, wf, status, conclusion string) forge.Run {
		return forge.Run{ID: id, Workflow: wf, Status: status, Conclusion: conclusion}
	}
	const done = forge.RunCompleted
	tests := map[string]struct {
		runs   []forge.Run
		result ciResult
		failed int
		ended  bool
	}{
		"failed":                 {[]forge.Run{run(1, "ci.yaml", done, forge.RunFailure)}, ciFailed, 1, true},
		"timed out":              {[]forge.Run{run(1, "ci.yaml", done, forge.RunTimedOut)}, ciFailed, 1, true},
		"one failed, one going":  {[]forge.Run{run(1, "ci.yaml", done, forge.RunFailure), run(2, "lint.yaml", forge.RunInProgress, "")}, ciFailed, 1, false},
		"one passed, one going":  {[]forge.Run{run(1, "ci.yaml", done, forge.RunSuccess), run(2, "lint.yaml", forge.RunQueued, "")}, ciNone, 0, false},
		"rerun passed":           {[]forge.Run{run(1, "ci.yaml", done, forge.RunFailure), run(2, "ci.yaml", done, forge.RunSuccess)}, ciPassed, 0, true},
		"rerun going":            {[]forge.Run{run(1, "ci.yaml", done, forge.RunFailure), run(2, "ci.yaml", forge.RunInProgress, "")}, ciNone, 0, false},
		"cancelled":              {[]forge.Run{run(1, "ci.yaml", done, forge.RunSuccess), run(2, "lint.yaml", done, forge.RunCancelled)}, ciNone, 0, true},
		"cancelled and a failed": {[]forge.Run{run(1, "ci.yaml", done, forge.RunFailure), run(2, "lint.yaml", done, forge.RunCancelled)}, ciFailed, 1, true},
		"engine only":            {[]forge.Run{run(1, "agents.yaml", done, forge.RunFailure), run(2, "agents.yml", done, forge.RunSuccess)}, ciNone, 0, true},
		"no run":                 {nil, ciNone, 0, true},
		// AC-12 of #794: a newer run of harness.yaml, which the end of CI starts, is no CI.
		"passed, harness.yaml failed": {[]forge.Run{run(1, "ci.yaml", done, forge.RunSuccess), run(2, "harness.yaml", done, forge.RunFailure)}, ciPassed, 0, true},
		// AC-2 of #688: any conclusion but success, skipped and neutral is no pass.
		"skipped and neutral":             {[]forge.Run{run(1, "ci.yaml", done, forge.RunSkipped), run(2, "lint.yaml", done, forge.RunNeutral)}, ciPassed, 0, true},
		"startup failure":                 {[]forge.Run{run(1, "ci.yaml", done, "startup_failure")}, ciNone, 0, true},
		"action required":                 {[]forge.Run{run(1, "ci.yaml", done, "action_required")}, ciNone, 0, true},
		"unknown conclusion":              {[]forge.Run{run(1, "ci.yaml", done, forge.RunSuccess), run(2, "lint.yaml", done, "brand_new")}, ciNone, 0, true},
		"no conclusion":                   {[]forge.Run{run(1, "ci.yaml", done, "")}, ciNone, 0, true},
		"rerun of a startup failure":      {[]forge.Run{run(1, "ci.yaml", done, "startup_failure"), run(2, "ci.yaml", done, forge.RunSuccess)}, ciPassed, 0, true},
		"startup failure, another failed": {[]forge.Run{run(1, "ci.yaml", done, "startup_failure"), run(2, "lint.yaml", done, forge.RunFailure)}, ciFailed, 1, true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			v := ciVerdict(tt.runs)
			if v.result != tt.result || len(v.failed) != tt.failed || v.ended != tt.ended {
				t.Errorf("ciVerdict = %+v; want result %d, %d failed, ended %t", v, tt.result, tt.failed, tt.ended)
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

// reviewCounts is how many review-count records the ticket holds.
func reviewCounts(mem *forge.Memory, n int64) int {
	return strings.Count(strings.Join(mem.Comments[n], "\n"), "ai-harness:review-count")
}

// FR-2, FR-5, FR-10, FR-13, AC-3, AC-4, AC-10, AC-26, EC-11, EC-13, through the real rounds: the
// implementer's report records its head, the reconcile waits for the review, the approval names its
// head, the reconcile sends the ticket back with the record already on it, and the automatic round's
// task holds its aim and the CI section, its report records by=ci-fix, it writes no review-count
// record and the ticket is back in review. A later round, after a review, is not the automatic one.
func TestCIFixRoundEndToEnd(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "COMMIT: x (#4)\n\nx"},
		{Text: "Fine.\nVERDICT: approve"},
		{Text: "COMMIT: fix: make the tests pass (#4)\n\nFixed the test."},
		{Text: "Missing a test.\nVERDICT: changes"},
		{Text: "COMMIT: y (#4)\n\ny"},
	}}
	mem, svc, _ := reviewSetup(t, runner)
	svc.States.Project.Autonomy = project.AutonomyAuto
	svc.LabelJobs = true
	f := &ciFixForge{Memory: mem, failLabels: map[int64]bool{}, heads: map[string]string{}}
	svc.T = f

	if ran, err := svc.RunState(ctx, 4); err != nil || !ran { // implementer → In Review
		t.Fatalf("implementer: %t %v", ran, err)
	}
	f.heads[mem.Pulls[0].Head] = defaultHead
	if !someComment(mem, 4, headRecordLine(4, defaultHead, headByImplementer)) {
		t.Fatalf("the implementer's report has no head record (FR-2): %q", mem.Comments[4])
	}
	seedFailure(mem, defaultHead)

	// AC-10, EC-14: the review of the head is due, so the reconcile waits.
	if started, err := svc.StartCIFixes(ctx, nil); err != nil || started != 0 {
		t.Fatalf("StartCIFixes before the review = %d, %v; want nothing", started, err)
	}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran { // the reviewer approves
		t.Fatalf("reviewer: %t %v", ran, err)
	}
	if !someComment(mem, 4, "event=approve head="+defaultHead+" -->") { // FR-13
		t.Fatalf("the approval record names no head: %q", mem.Comments[4])
	}

	// AC-26: when the status label changes, the record is already on the ticket.
	f.onAddLabels = func(n int64, labels []string) {
		if n == 4 && slices.Contains(labels, "status/in-progress") && len(ciFixComments(mem, 4)) != 1 {
			t.Error("the status changed before the CI fix record was written")
		}
	}
	if started, err := svc.StartCIFixes(ctx, nil); err != nil || started != 1 { // EC-13
		t.Fatalf("StartCIFixes after the approval = %d, %v; want 1", started, err)
	}
	f.onAddLabels = nil
	if got := status(mem, 4); got != "status/in-progress" {
		t.Fatalf("status = %s, want status/in-progress", got)
	}
	// The memory forge stamps comments with the real clock and label events with its own: give the
	// record the second of the entry it causes, as a platform does when both fall in one second.
	sameSecondAsEntry(t, mem, 4, "status/in-progress", "outcome=round")

	before := reviewCounts(mem, 4)
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran { // the automatic round
		t.Fatalf("automatic round: %t %v", ran, err)
	}
	task := runner.tasks[2]
	for _, want := range []string{"## Why this round", ciFixAim, "## CI failed on the pull request's head", "job `test`"} { // AC-3
		if !strings.Contains(task, want) {
			t.Errorf("the automatic round's task misses %q:\n%s", want, task)
		}
	}
	report := lastComment(mem, 4)
	if !strings.Contains(report, "Fixed the test.") || !strings.Contains(report, headRecordLine(4, defaultHead, headByCIFix)) { // AC-4
		t.Errorf("the automatic round's report lacks its text or by=ci-fix:\n%s", report)
	}
	if after := reviewCounts(mem, 4); after != before {
		t.Errorf("review-count records %d → %d, want none added (FR-10)", before, after)
	}
	if got := status(mem, 4); got != "status/in-review" {
		t.Errorf("status after the automatic round = %s, want status/in-review", got)
	}
	// EC-15 of #658: the automatic round pushed no new head, so its head gets no other round.
	if started, err := svc.StartCIFixes(ctx, nil); err != nil || started != 0 {
		t.Fatalf("StartCIFixes after the automatic round = %d, %v; want nothing", started, err)
	}

	// A later entry, after a review that requests changes, is not the automatic round.
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("second review: %t %v", ran, err)
	}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("rework: %t %v", ran, err)
	}
	if strings.Contains(runner.tasks[4], "## Why this round") || strings.Contains(runner.tasks[4], ciFixAim) {
		t.Errorf("a later round got the automatic round's aim:\n%s", runner.tasks[4])
	}
	if !strings.Contains(lastComment(mem, 4), "by=implementer -->") {
		t.Errorf("a later round's report records no implementer head:\n%s", lastComment(mem, 4))
	}
}

// sameSecondAsEntry gives the comment of ticket n that holds marker the time of the ticket's last
// entry into label.
func sameSecondAsEntry(t *testing.T, mem *forge.Memory, n int64, label, marker string) {
	t.Helper()
	events, err := mem.LabelEvents(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	var at time.Time
	for _, e := range events {
		if e.Label == label && e.Added {
			at = e.CreatedAt
		}
	}
	for i, c := range mem.Comments[n] {
		if strings.Contains(c, marker) {
			mem.SetCreated(n, i, at)
			return
		}
	}
	t.Fatalf("no comment of #%d holds %q", n, marker)
}

// AC-11, AC-12, AC-24, AC-27, FR-8, TD-6: a waiting CI handoff of the pull request that changes the
// failed workflow, or a script any workflow may run, holds the round: one D13 comment names the job
// and the handoff's command, it is logged with issue, head and reason, and the head gets no other
// comment. A handoff of another workflow holds nothing.
func TestStartCIFixesD13Comment(t *testing.T) {
	tests := map[string]struct {
		file string
		held bool
	}{
		"AC-11 the failed workflow":   {".gitea/workflows/ci.yaml", true},
		"AC-27 a script":              {".gitea/scripts/pull-base.sh", true},
		"another workflow holds none": {".gitea/workflows/lint.yaml", false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			mem, _, svc := ciFixSetup(t, project.AutonomyAuto)
			var logs bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
			sha := addCIFixTicket(t, mem, 4, headByImplementer, true)
			mem.SetJobLog(1041, "SECRET LOG LINE")
			ci := ciChanges{tt.file: patchFor(tt.file, "old\n", "new\n")}
			digest := patchDigest(ci.patch())
			mem.SetFile("main", tt.file, "old\n") // the default branch does not hold it: it waits
			mem.AddComment(mem.Pulls[0].Number, "ai-bot", ciSectionAt(ci, ciNotInDiff))

			started, err := svc.StartCIFixes(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !tt.held {
				if started != 1 || status(mem, 4) != "status/in-progress" {
					t.Fatalf("started %d, status %s; want the round", started, status(mem, 4))
				}
				return
			}
			if started != 0 || status(mem, 4) != "status/in-review" {
				t.Fatalf("started %d, status %s; want no round", started, status(mem, 4))
			}
			recs := ciFixComments(mem, 4)
			if len(recs) != 1 {
				t.Fatalf("%d D13 comments, want 1", len(recs))
			}
			for _, want := range []string{shortSHA(sha), "`ci.yaml`", "`test`", "`" + tt.file + "`", "`/ai apply-ci " + digest + "`", "outcome=handoff"} {
				if !strings.Contains(recs[0], want) {
					t.Errorf("D13 comment lacks %q:\n%s", want, recs[0])
				}
			}
			line := ""
			for _, l := range strings.Split(logs.String(), "\n") {
				if strings.Contains(l, "held by a waiting CI handoff") {
					line = l
				}
			}
			if !strings.Contains(line, "issue=4") || !strings.Contains(line, "head="+sha) || !strings.Contains(line, "reason=") {
				t.Errorf("D13 log line = %q, want issue, head and reason", line)
			}
			if strings.Contains(logs.String(), "SECRET") {
				t.Error("a job log was read or logged")
			}
			// AC-12: the same head gets no second comment.
			if started, err := svc.StartCIFixes(ctx, nil); err != nil || started != 0 {
				t.Fatalf("second StartCIFixes = %d, %v; want nothing", started, err)
			}
			if n := len(ciFixComments(mem, 4)); n != 1 || status(mem, 4) != "status/in-review" {
				t.Errorf("after a second reconcile: %d D13 comments, status %s", n, status(mem, 4))
			}
		})
	}
}

// AC-22, EC-12: a split ticket's parent pull request, on a version that opens fix parts, gets no
// round and no comment; the same pull request with no parent branch recorded gets its round.
func TestStartCIFixesLeavesASplitParentAlone(t *testing.T) {
	for _, parent := range []bool{true, false} {
		ctx := context.Background()
		mem, _, svc := ciFixSetup(t, project.AutonomyAuto)
		svc.States.Catalog = featureV8(t)
		for _, name := range []string{"status/split", "workflow/feature@8"} {
			if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: name}); err != nil {
				t.Fatal(err)
			}
		}
		mem.AddIssue(5, true, "workflow/feature@8", "status/in-review")
		if parent {
			mem.AddComment(5, "ai-bot", "recorded\n\n"+fmt.Sprintf(parentBranchMarker, 5, parentBranchOf5))
		}
		if _, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: parentBranchOf5, Base: "main", Title: "t", Body: "Closes #5"}); err != nil {
			t.Fatal(err)
		}
		mem.Files[parentBranchOf5] = map[string]string{"x.go": "package x"}
		sha, _ := mem.BranchHead(ctx, parentBranchOf5)
		mem.AddComment(5, "ai-bot", "🔀 merged\n"+headRecordLine(5, sha, headByParentMerge))
		mem.SetRun(forge.Run{ID: 70, Status: forge.RunCompleted, Conclusion: forge.RunFailure, Commit: sha, Workflow: "ci.yaml"})
		mem.SetJobs(70, []forge.Job{{ID: 71, Name: "test", Status: forge.RunCompleted, Conclusion: forge.RunFailure}})
		comments := len(mem.Comments[5])

		started, err := svc.StartCIFixes(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !parent {
			if started != 1 {
				t.Errorf("no parent branch: started %d, want the round", started)
			}
			continue
		}
		if started != 0 || status(mem, 5) != "status/in-review" || len(mem.Comments[5]) != comments {
			t.Errorf("split parent: started %d, status %s, %d comment(s) posted; want nothing", started, status(mem, 5), len(mem.Comments[5])-comments)
		}
	}
}
