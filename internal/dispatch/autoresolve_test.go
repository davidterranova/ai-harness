package dispatch

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// autoParent is the parent branch of part #5 in the tests of #569.
const autoParent = "ai/4-parent"

// newAutoEnv is the resolve env made a part (#569): ticket #5 in In Review, a part of #4, under `auto`,
// whose bot pull request goes from ai/5-x into the parent branch, which the part's branch is behind. The
// trial merge conflicts in a.go, and so does the run's merge.
func newAutoEnv(t *testing.T, replies ...agent.Result) *resolveEnv {
	t.Helper()
	ctx := context.Background()
	work := &fakeWork{merge: gitops.MergeResult{Conflicts: []string{"a.go"}}, changed: [][]string{{"a.go"}}, edited: []string{"a.go"}}
	runner := &scriptRunner{replies: replies}
	mem, svc := v7Setup(t, runner, "status/in-review", work)
	svc.States.Project.Checks = []string{"go test ./..."}
	svc.States.Project.Autonomy = project.AutonomyAuto
	work.resumed = true
	mem.AddIssue(4, true, "workflow/feature@7", "status/split")
	mem.LinkPart(5, 4)
	if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: labelIgnore}); err != nil {
		t.Fatal(err)
	}
	for _, b := range []string{autoParent, "ai/5-x"} {
		if err := mem.CreateBranch(ctx, "main", b, "start "+b, map[string]string{b + ".txt": "x"}); err != nil {
			t.Fatal(err)
		}
	}
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/5-x", Base: autoParent, Title: "feat: x", Body: "Closes #5"})
	if err != nil {
		t.Fatal(err)
	}
	open, err := mem.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		t.Fatal(err)
	}
	return &resolveEnv{mem: mem, svc: svc, work: work, runner: runner, pr: pr, issues: len(open)}
}

// records are the bot's comments on #5 that carry an automatic run's record.
func (e *resolveEnv) records() []string {
	var out []string
	for _, c := range e.mem.Comments[5] {
		if autoResolveRe.MatchString(c) {
			out = append(out, c)
		}
	}
	return out
}

// parentTip is the commit the parent branch points at.
func (e *resolveEnv) parentTip(t *testing.T) string {
	t.Helper()
	tip, err := e.mem.BranchHead(context.Background(), autoParent)
	if err != nil {
		t.Fatal(err)
	}
	return tip
}

func (e *resolveEnv) auto(t *testing.T) {
	t.Helper()
	if err := e.svc.AutoResolve(context.Background(), 5); err != nil {
		t.Fatalf("AutoResolve: %v", err)
	}
}

// AC-1, AC-2, AC-3, AC-4, AC-6, FR-4, FR-10, FR-11, FR-12: the engine resolves the part's conflict with
// no command, reports it with the 🤖 line, moves nothing, and runs once for the tip.
func TestAutoResolveRunsOncePerTip(t *testing.T) {
	e := newAutoEnv(t, agent.Result{Text: resolution})
	e.work.merges = conflictIn("a.go")
	var logs bytes.Buffer
	e.svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	e.auto(t)
	outcomeLogged(t, logs.String(), e.parentTip(t))
	if len(e.runner.tasks) != 1 || len(e.work.pushed) != 1 || e.work.pushed[0] != "ai/5-x" {
		t.Fatalf("runs %d, pushed %v: want one run and one push", len(e.runner.tasks), e.work.pushed)
	}
	if strings.Contains(e.runner.tasks[0], "## Guidance") {
		t.Errorf("the task holds guidance:\n%s", e.runner.tasks[0])
	}
	recs := e.records()
	if len(recs) != 1 {
		t.Fatalf("%d records, want 1", len(recs))
	}
	report := recs[0]
	tip := e.parentTip(t)
	for _, want := range []string{"✅ **Merged `ai/4-parent` into `ai/5-x`**", autoResolveLead, "`autonomy: auto`", "`ai/4-parent` moved to", "`/ai resolve-conflicts <guidance>`", "`/ai stop`", "--autonomy guided",
		"<!-- ai-harness:auto-resolve pull=900 base=ai/4-parent tip=" + tip, "stays in **In Review**, and no review round is counted"} {
		if !strings.Contains(report, want) {
			t.Errorf("the report misses %q:\n%s", want, report)
		}
	}
	if m := e.work.messages[0]; !strings.Contains(m, "Requested by the engine (autonomy: auto, ai/4-parent at ") || strings.Contains(m, "Requested by @") {
		t.Errorf("merge message = %q", m)
	}
	e.unchangedTicket(t, "status/in-review", "")

	// The tip is recorded: later passes start nothing (AC-6, AC-21).
	for range 3 {
		e.auto(t)
	}
	if len(e.runner.tasks) != 1 || len(e.records()) != 1 {
		t.Errorf("runs %d, records %d after three more passes: want 1 and 1", len(e.runner.tasks), len(e.records()))
	}
}

// AC-6, EC-8: a failed automatic run keeps its record, so the tip gets no second run.
func TestAFailedAutoResolveIsNotRunAgainForTheTip(t *testing.T) {
	e := newAutoEnv(t, agent.Result{Text: "NEEDS_INPUT: Which name wins?"})
	e.work.merges = conflictIn("a.go")
	var logs bytes.Buffer
	e.svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	e.auto(t)
	outcomeLogged(t, logs.String(), e.parentTip(t))
	e.auto(t)
	if len(e.runner.tasks) != 1 {
		t.Fatalf("runs %d, want 1", len(e.runner.tasks))
	}
	recs := e.records()
	if len(recs) != 1 || !strings.Contains(recs[0], "asked a question") || !strings.Contains(recs[0], autoResolveLead) {
		t.Errorf("records: %q", recs)
	}
	if len(e.work.pushed) != 0 {
		t.Errorf("pushed %v", e.work.pushed)
	}
}

// The question of an automatic run holds the due review, as that of a person's command does (#786).
func TestNoReviewAfterTheQuestionOfAnAutoResolve(t *testing.T) {
	e := newAutoEnv(t, agent.Result{Text: "NEEDS_INPUT: Which name wins?"}, agent.Result{Text: "Fine.\nVERDICT: approve"})
	e.moveHead(t, "start")
	e.mem.SetMergeState(e.pr.Number, forge.MergeConflict)
	e.auto(t)
	if len(e.runner.agents) != 1 {
		t.Fatalf("%d runs, want the automatic one", len(e.runner.agents))
	}
	if ran, err := e.svc.RunState(context.Background(), 5); err != nil || ran {
		t.Errorf("RunState = %t, %v; want the review held", ran, err)
	}
}

// outcomeLogged fails the test unless the log holds the outcome line of an automatic run with the
// fields of NFR-5.
func outcomeLogged(t *testing.T, logs, tip string) {
	t.Helper()
	for _, line := range strings.Split(logs, "\n") {
		if !strings.Contains(line, "msg=resolve-conflicts ") {
			continue
		}
		for _, want := range []string{"issue=5", "pull=900", "base=ai/4-parent", "tip=" + tip, "agent=implementer", "auto=true", "outcome="} {
			if !strings.Contains(line, want) {
				t.Errorf("the outcome line misses %q:\n%s", want, line)
			}
		}
		return
	}
	t.Errorf("no outcome line in the log:\n%s", logs)
}

// NFR-5: a part whose branch holds the tip of its base is skipped with a debug line naming it.
func TestAutoResolveLogsAnUpToDatePart(t *testing.T) {
	e := newAutoEnv(t)
	e.mem.MergeBranch("ai/5-x", autoParent)
	var logs bytes.Buffer
	e.svc.Log = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	e.auto(t)
	if len(e.runner.tasks) != 0 || len(e.records()) != 0 {
		t.Fatalf("runs %d, records %d: want none", len(e.runner.tasks), len(e.records()))
	}
	for _, want := range []string{"no automatic resolve-conflicts", `condition="up to date"`, "issue=5", "pull=900", "tip=", "agent=implementer"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the log misses %q:\n%s", want, logs.String())
		}
	}
}

// AC-8, AC-11, AC-13, AC-14, FR-6, FR-7, FR-8, FR-15, EC-1, EC-3, EC-5, EC-6: nothing starts and no tip
// is recorded when a condition leaves the part out or holds it; the log names the condition.
func TestAutoResolveHoldsAndSkips(t *testing.T) {
	tests := map[string]struct {
		arrange   func(t *testing.T, e *resolveEnv)
		condition string // "" when the skip is logged at debug level only
	}{
		"ai/working":      {func(t *testing.T, e *resolveEnv) { addLabel(t, e.mem, 5, labelWorking) }, labelWorking},
		"ai/paused":       {func(t *testing.T, e *resolveEnv) { addLabel(t, e.mem, 5, labelPaused) }, labelPaused},
		"ai/needs-input":  {func(t *testing.T, e *resolveEnv) { addLabel(t, e.mem, 5, labelNeedsInput) }, labelNeedsInput},
		"ai/failed":       {func(t *testing.T, e *resolveEnv) { addLabel(t, e.mem, 5, labelFailed) }, labelFailed},
		"harness/ignore":  {func(t *testing.T, e *resolveEnv) { addLabel(t, e.mem, 5, labelIgnore) }, labelIgnore},
		"HARNESS_PAUSED":  {func(_ *testing.T, e *resolveEnv) { e.svc.Paused = true }, condPaused},
		"job time":        {func(_ *testing.T, e *resolveEnv) { e.svc.Deadline = time.Now().Add(time.Minute) }, condJobTime},
		"a real deferral": {deferPart, labelDeferred},
		"budget reached": {func(_ *testing.T, e *resolveEnv) {
			e.svc.Agents.Claude.TicketBudgetUSD = 1
			e.mem.AddComment(5, "ai-bot", "an earlier run\n"+usage.Format(usage.Record{Version: usage.Version, RunID: "1-c1", Agent: "implementer", Model: "m", Usage: usage.Usage{CostUSD: 2}, Outcome: usage.OK, Ticket: 5}))
		}, condBudget},
		"standard":    {func(_ *testing.T, e *resolveEnv) { e.svc.States.Project.Autonomy = project.AutonomyStandard }, ""},
		"guided":      {func(_ *testing.T, e *resolveEnv) { e.svc.States.Project.Autonomy = project.AutonomyGuided }, ""},
		"in progress": {func(t *testing.T, e *resolveEnv) { moveTo(t, e.mem, 5, "status/in-review", "status/in-progress") }, ""},
		"a fork": {func(_ *testing.T, e *resolveEnv) {
			e.mem.Pulls[0].Fork, e.mem.Pulls[0].HeadRepo = true, "someone/fork"
		}, ""},
		"a person's pull request": {func(_ *testing.T, e *resolveEnv) { e.mem.Pulls[0].Author = "dev" }, ""},
		"into the trunk, clean": {func(_ *testing.T, e *resolveEnv) {
			e.mem.Pulls[0].Base = "main"
			e.mem.SetMergeState(900, forge.MergeClean)
		}, ""},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			e := newAutoEnv(t, agent.Result{Text: resolution}, agent.Result{Text: "an answer"})
			var logs bytes.Buffer
			e.svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
			e.svc.Agents.Claude.Timeout = 30 * time.Minute
			tc.arrange(t, e)
			before := len(e.runner.tasks)
			e.auto(t)
			if len(e.runner.tasks) != before || len(e.work.pushed) != 0 {
				t.Errorf("runs %d (before %d), pushed %v: want none", len(e.runner.tasks), before, e.work.pushed)
			}
			if recs := e.records(); len(recs) != 0 {
				t.Errorf("a tip was recorded: %q", recs)
			}
			if tc.condition != "" {
				for _, want := range []string{"automatic resolve-conflicts held", "condition=" + quoteLog(tc.condition), "issue=5", "pull=900", "base=ai/4-parent", "tip=", "agent=implementer"} {
					if !strings.Contains(logs.String(), want) {
						t.Errorf("the log misses %q:\n%s", want, logs.String())
					}
				}
			}
		})
	}
}

// quoteLog is a value as slog's text handler writes it.
func quoteLog(v string) string {
	if strings.ContainsAny(v, " =\"") {
		return `"` + v + `"`
	}
	return v
}

// deferPart gives #5 a real deferral: ai/deferred and a pending deferral marker.
func deferPart(t *testing.T, e *resolveEnv) {
	t.Helper()
	addLabel(t, e.mem, 5, labelDeferred)
	lim := &agent.UsageLimitError{Agent: "implementer", ResetAt: time.Now().Add(time.Hour)}
	e.mem.AddComment(5, "ai-bot", "deferred\n"+commandDeferralMarker(lim, Command{Verb: "ask", Number: 5, CommentID: 1}, 0, ""))
}

// AC-10, AC-12, EC-9, EC-10: a hold records nothing, so the pass of a later job on the same tip runs.
func TestAutoResolveRunsOnceTheHoldEnds(t *testing.T) {
	e := newAutoEnv(t, agent.Result{Text: resolution})
	e.work.merges = conflictIn("a.go")
	addLabel(t, e.mem, 5, labelWorking)
	e.auto(t)
	if len(e.runner.tasks) != 0 {
		t.Fatalf("ran while ai/working")
	}
	if err := e.mem.RemoveIssueLabel(context.Background(), 5, labelWorking); err != nil {
		t.Fatal(err)
	}
	e.auto(t)
	if len(e.runner.tasks) != 1 || len(e.records()) != 1 {
		t.Errorf("runs %d, records %d: want 1 and 1", len(e.runner.tasks), len(e.records()))
	}
}

// AC-15, EC-11, TD-3: a clean trial merge starts nothing and records nothing; a trial merge that
// conflicts but a run's merge that proves clean is pushed with no agent run, and the report says so.
func TestAutoResolveWithACleanMerge(t *testing.T) {
	t.Run("clean trial merge", func(t *testing.T) {
		e := newAutoEnv(t)
		e.work.merge = gitops.MergeResult{Merged: true}
		e.auto(t)
		if len(e.records()) != 0 || len(e.work.pushed) != 0 {
			t.Errorf("records %q, pushed %v", e.records(), e.work.pushed)
		}
	})
	t.Run("the run's merge proves clean", func(t *testing.T) {
		e := newAutoEnv(t)
		e.work.merges = []gitops.MergeResult{{Merged: true}}
		e.auto(t)
		recs := e.records()
		if len(recs) != 1 || !strings.Contains(recs[0], "without conflicts and with no agent run") || len(e.runner.tasks) != 0 || len(e.work.pushed) != 1 {
			t.Errorf("records %q, runs %d, pushed %v", recs, len(e.runner.tasks), e.work.pushed)
		}
	})
}

// NFR-2, EC-7: of two jobs that claim the same tip, the later deletes its claim and does nothing.
func TestTwoJobsClaimTheSameTipOnce(t *testing.T) {
	e := newAutoEnv(t)
	ctx := context.Background()
	a := autoTrigger{pull: 900, head: "ai/5-x", base: autoParent, tip: "abc"}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	first, won, err := e.svc.claimAuto(ctx, 5, a, log)
	if err != nil || !won {
		t.Fatalf("first claim: %v, %t", err, won)
	}
	if _, won, err := e.svc.claimAuto(ctx, 5, a, log); err != nil || won {
		t.Fatalf("second claim: %v, won %t", err, won)
	}
	recs := e.records()
	if len(recs) != 1 {
		t.Fatalf("records %q, want the first only", recs)
	}
	cs, err := e.mem.ListComments(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := autoRecorded(cs, "ai-bot", a); c.ID != first.ID {
		t.Errorf("the record kept is %d, want %d", c.ID, first.ID)
	}
}

// AC-7, FR-13: a person's command runs with its guidance whatever tip is recorded.
func TestAPersonsResolveConflictsRunsWithARecordedTip(t *testing.T) {
	e := newAutoEnv(t, agent.Result{Text: "NEEDS_INPUT: which?"}, agent.Result{Text: resolution})
	e.work.merges = conflictIn("a.go")
	e.auto(t)
	e.work.merges = conflictIn("a.go")
	id := e.command(t, 5, "keep both")
	if len(e.runner.tasks) != 2 || !strings.Contains(e.runner.tasks[1], "## Guidance from @dev\n\nkeep both") {
		t.Fatalf("runs %d, tasks %q", len(e.runner.tasks), e.runner.tasks)
	}
	if r := e.report(t, id); strings.Contains(r, autoResolveLead) || !strings.Contains(r, "✅ **Merged") {
		t.Errorf("the command's report:\n%s", r)
	}
}

// AC-16, AC-17, EC-12, EC-13: during the run a person's command is refused, and `/ai stop` stops it;
// the tip stays recorded, so a later pass starts no run.
func TestAutoResolveStoppedKeepsItsRecord(t *testing.T) {
	e := newAutoEnv(t)
	e.work.merges = conflictIn("a.go")
	var refusal string
	e.hooked(func() {
		e.mem.AddComment(5, "dev", "/ai resolve-conflicts")
		if _, err := e.job().HandleIssue(context.Background(), 5); err != nil {
			t.Error(err)
		}
		comments := e.mem.Comments[5]
		refusal = comments[len(comments)-1]
		addLabel(t, e.mem, 5, labelPaused)
	}, agent.Result{Text: resolution})
	e.auto(t)
	if !strings.Contains(refusal, "An agent is working on ticket #5") {
		t.Errorf("the person's command was not refused: %q", refusal)
	}
	recs := e.records()
	if len(recs) != 1 || !strings.Contains(recs[0], "was stopped (`ai/paused`)") {
		t.Fatalf("records %q", recs)
	}
	if err := e.mem.RemoveIssueLabel(context.Background(), 5, labelPaused); err != nil {
		t.Fatal(err)
	}
	e.auto(t)
	if len(e.runner.tasks) != 1 || len(e.work.pushed) != 0 {
		t.Errorf("runs %d, pushed %v after the stop", len(e.runner.tasks), e.work.pushed)
	}
}

// AC-22, EC-15, TD-7: an automatic run stopped by the usage limit becomes a kind=auto deferral that
// keeps the record; the wake runs it once with the 🤖 line, writes no second record, and posts no
// "does not start again" note.
func TestAutoResolveStoppedByTheUsageLimit(t *testing.T) {
	ctx := context.Background()
	e := newAutoEnv(t)
	e.work.merges = []gitops.MergeResult{{Conflicts: []string{"a.go"}}, {Conflicts: []string{"a.go"}}}
	c := &clock{now: at(16, 0)}
	e.svc.Now = c.Now
	runner := &limitRunner{steps: []limitStep{{res: agent.Result{Turns: 2, CostUSD: 0.3}, err: limitAt("implementer")}, resolved}}
	e.svc.Runner = runner
	e.auto(t)
	if !e.labels(t).HasLabel(labelDeferred) {
		t.Fatalf("labels %v, want ai/deferred", e.labels(t).Labels)
	}
	recs := e.records()
	if len(recs) != 1 || !strings.Contains(recs[0], "kind=auto pull=900 base=ai/4-parent tip=") || !strings.Contains(recs[0], "label=none -->") {
		t.Fatalf("records %q", recs)
	}
	c.now = at(17, 0)
	if woke, err := WakeDeferred(ctx, e.mem, "ai-bot", c.now, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil || woke != 1 {
		t.Fatalf("WakeDeferred = %d, %v", woke, err)
	}
	for range 2 {
		j := e.job()
		if _, err := j.HandleIssue(ctx, 5); err != nil {
			t.Fatal(err)
		}
		if err := j.AutoResolve(ctx, 5); err != nil {
			t.Fatal(err)
		}
	}
	if runner.calls != 2 || len(e.work.pushed) != 1 {
		t.Fatalf("calls %d, pushed %v: want one merge after the reset", runner.calls, e.work.pushed)
	}
	merged := withBot(e.mem, 5, "✅ **Merged")
	if !strings.Contains(merged, autoResolveLead) || !strings.Contains(merged, "deferred-resume deferral=") || autoResolveRe.MatchString(merged) {
		t.Errorf("the merge report:\n%s", merged)
	}
	for _, c := range e.mem.Comments[5] {
		if strings.Contains(c, "does not start again") {
			t.Errorf("a note says the run does not start again:\n%s", c)
		}
	}
	if len(e.records()) != 1 {
		t.Errorf("records %d, want the deferral's only", len(e.records()))
	}
	if is := e.labels(t); is.HasLabel(labelDeferred) || is.HasLabel(labelWorking) {
		t.Errorf("labels = %v", is.Labels)
	}
}

// TD-7: a kind=auto deferral whose ticket is no longer under `auto` is retired with a note naming the
// command.
func TestADeferredAutoResolveRetiredWhenTheLevelChanged(t *testing.T) {
	ctx := context.Background()
	e := newAutoEnv(t)
	e.work.merges = conflictIn("a.go")
	c := &clock{now: at(16, 0)}
	e.svc.Now = c.Now
	runner := &limitRunner{steps: []limitStep{{res: agent.Result{Turns: 2}, err: limitAt("implementer")}, resolved}}
	e.svc.Runner = runner
	e.auto(t)
	e.svc.States.Project.Autonomy = project.AutonomyGuided
	c.now = at(17, 0)
	if _, err := WakeDeferred(ctx, e.mem, "ai-bot", c.now, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	if _, err := e.job().HandleIssue(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if runner.calls != 1 {
		t.Errorf("calls %d, want 1", runner.calls)
	}
	if d := withBot(e.mem, 5, "kind=auto"); !strings.Contains(d, "no longer `auto`") || !strings.Contains(d, "Post `/ai resolve-conflicts` again") {
		t.Errorf("the deferral:\n%s", d)
	}
}

// TD-7: the deferral markers of the three earlier kinds still read as before, and kind=auto reads.
func TestParseDeferralReadsTheAutoKind(t *testing.T) {
	lim := &agent.UsageLimitError{Agent: "implementer", ResetAt: at(16, 50)}
	cmd := Command{Verb: resolveVerb, Number: 5, auto: &autoTrigger{pull: 900, base: "ai/4-parent", tip: "abc123"}}
	d, ok := parseDeferral(forge.Comment{Body: commandDeferralMarker(lim, cmd, 42, labelFailed)})
	if !ok || d.kind != deferralAuto || d.entry != 42 || d.label != labelFailed || d.auto == nil || *d.auto != (autoTrigger{pull: 900, base: "ai/4-parent", tip: "abc123"}) || d.verb != resolveVerb {
		t.Errorf("auto deferral = %+v, %t", d, ok)
	}
	d, ok = parseDeferral(forge.Comment{Body: commandDeferralMarker(lim, Command{Verb: resolveVerb, Number: 7, CommentID: 3}, 9, "")})
	if !ok || d.kind != deferralCommand || d.on != 7 || d.cmdComment != 3 || d.entry != 9 || d.auto != nil {
		t.Errorf("command deferral = %+v, %t", d, ok)
	}
	d, ok = parseDeferral(forge.Comment{Body: deferralMarker(lim, deferralFix, 12)})
	if !ok || d.kind != deferralFix || d.entry != 12 {
		t.Errorf("fix deferral = %+v, %t", d, ok)
	}
}

// TD-7: the sweep fails a lost automatic claim with a text that names the command, keeping the record.
func TestTheSweepFailsALostAutoResolveClaim(t *testing.T) {
	mem := forge.NewMemory(nil)
	mem.AddIssue(5, true)
	a := autoTrigger{pull: 900, head: "ai/5-x", base: autoParent, tip: "abc"}
	mem.AddComment(5, "ai-bot", claimPrefix+" working\n\n"+a.line()+"\n\n"+a.record())
	if err := failClaim(context.Background(), mem, "ai-bot", 5, time.Now(), ""); err != nil {
		t.Fatal(err)
	}
	got := mem.Comments[5][0]
	if !strings.Contains(got, "post `/ai resolve-conflicts` to run it") || !strings.Contains(got, a.record()) {
		t.Errorf("the swept claim:\n%s", got)
	}
}

// TD-1, TD-2, NFR-1: the merge pass hands a conflicting part over to an agents job on a platform that
// starts one for the bot's label changes (ai/deferred added, then removed, and no comment), and not when
// the conditions hold it, the tip is recorded, or the platform starts no job.
func TestTheMergePassHandsAConflictOver(t *testing.T) {
	tests := map[string]struct {
		labelJobs bool
		arrange   func(t *testing.T, e *resolveEnv)
		want      bool
	}{
		"clear, on Gitea":     {true, nil, true},
		"clear, on GitHub":    {false, nil, false},
		"held by ai/failed":   {true, func(t *testing.T, e *resolveEnv) { addLabel(t, e.mem, 5, labelFailed) }, false},
		"under standard":      {true, func(_ *testing.T, e *resolveEnv) { e.svc.States.Project.Autonomy = project.AutonomyStandard }, false},
		"the tip is recorded": {true, recordTip, false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			e := newAutoEnv(t)
			e.svc.LabelJobs = tc.labelJobs
			if tc.arrange != nil {
				tc.arrange(t, e)
			}
			before := len(e.mem.Comments[5])
			e.svc.HandOffConflict(ctx, 5)
			events, err := e.mem.LabelEvents(ctx, 5)
			if err != nil {
				t.Fatal(err)
			}
			var flips []bool
			for _, ev := range events {
				if ev.Label == labelDeferred {
					flips = append(flips, ev.Added)
				}
			}
			handed := len(flips) == 2 && flips[0] && !flips[1]
			if handed != tc.want || (!tc.want && len(flips) != 0) {
				t.Errorf("ai/deferred events %v, want a hand-off: %t", flips, tc.want)
			}
			if e.labels(t).HasLabel(labelDeferred) {
				t.Error("ai/deferred stayed on the part")
			}
			if len(e.mem.Comments[5]) != before {
				t.Errorf("the hand-off wrote a comment")
			}
		})
	}
}

// recordTip records an automatic run for the part's current tip.
func recordTip(t *testing.T, e *resolveEnv) {
	t.Helper()
	tip, err := e.mem.BranchHead(context.Background(), autoParent)
	if err != nil {
		t.Fatal(err)
	}
	e.mem.AddComment(5, "ai-bot", "earlier\n"+autoTrigger{pull: 900, base: autoParent, tip: strings.ToLower(tip)}.record())
}

// neutralise keeps a person or an agent from writing a record.
func TestNeutraliseBreaksTheAutoResolveRecord(t *testing.T) {
	rec := autoTrigger{pull: 900, base: autoParent, tip: "abc"}.record()
	if got := neutralise(rec); autoResolveRe.MatchString(got) {
		t.Errorf("neutralise(%q) = %q", rec, got)
	}
}

// AC-1, FR-2, TD-1: the merge pass of the parent #4 finds that part #5 conflicts, notes it, and hands it
// over through Service.HandOffConflict: ai/deferred is added and removed on #5, with no other comment.
func TestTheMergePassHandsAConflictOverThroughTheService(t *testing.T) {
	ctx := context.Background()
	e := newAutoEnv(t)
	e.svc.LabelJobs = true
	e.mem.SetTitle(5, "x")
	recordBranch(e.mem, 4, autoParent)
	fake := newFakeCopy(e.mem)
	fake.conflicts["ai/5-x"] = []string{"a.go"}
	pd := PartsDone{T: e.mem, Catalog: featureV7(t), Copy: fake.open, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Handoff: e.svc.HandOffConflict}
	before := len(e.mem.Comments[5])
	if err := pd.MergeParent(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if n := countWith(e.mem, 5, "ai-harness:parent-merge"); n != 1 || len(e.mem.Comments[5]) != before+1 {
		t.Fatalf("%d parent-merge note(s), %d new comment(s): want the note only", n, len(e.mem.Comments[5])-before)
	}
	events, err := e.mem.LabelEvents(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	var flips []bool
	for _, ev := range events {
		if ev.Label == labelDeferred {
			flips = append(flips, ev.Added)
		}
	}
	if len(flips) != 2 || !flips[0] || flips[1] {
		t.Errorf("ai/deferred events %v, want added then removed", flips)
	}
}

// TD-8: the agents job of a merged pull request runs the pass for every open pull request with the same
// base, and for nothing else.
func TestAutoResolveAfterMerge(t *testing.T) {
	tests := map[string]struct {
		base   string // the sibling's base
		merged bool
		want   int // the runs of #5
	}{
		"a sibling merged into the parent branch": {base: autoParent, merged: true, want: 1},
		"a sibling merged into the trunk":         {base: "main", merged: true},
		"a sibling still open":                    {base: autoParent},
		"a sibling merged into another branch":    {base: "ai/9-other", merged: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			e := newAutoEnv(t, agent.Result{Text: resolution})
			e.work.merges = conflictIn("a.go")
			if err := e.mem.CreateBranch(ctx, "main", "ai/9-other", "start", map[string]string{"o.txt": "x"}); err != nil {
				t.Fatal(err)
			}
			sib, err := e.mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/6-y", Base: tc.base, Title: "feat: y", Body: "Closes #6"})
			if err != nil {
				t.Fatal(err)
			}
			if tc.merged {
				for i := range e.mem.Pulls {
					if e.mem.Pulls[i].Number == sib.Number {
						e.mem.Pulls[i].Merged, e.mem.Pulls[i].Open = true, false
					}
				}
				e.mem.SetOpen(sib.Number, false)
			}
			if err := e.svc.AutoResolveAfterMerge(ctx, sib.Number); err != nil {
				t.Fatal(err)
			}
			if len(e.runner.tasks) != tc.want || len(e.records()) != tc.want {
				t.Errorf("runs %d, records %d: want %d", len(e.runner.tasks), len(e.records()), tc.want)
			}
		})
	}
}
