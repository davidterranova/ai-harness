package dispatch

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// limitAt is the usage-limit stop of agent name, which resets at 16:50 on the tests' day.
func limitAt(name string) *agent.UsageLimitError {
	return &agent.UsageLimitError{Agent: name, ResetAt: at(16, 50)}
}

// pendingCount is how many deferrals of ticket n are pending.
func pendingCount(t *testing.T, mem *forge.Memory, n int64) int {
	t.Helper()
	comments, err := mem.ListComments(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, c := range comments {
		if d, ok := parseDeferral(c); ok && c.Author == "ai-bot" && deferralPending(comments, "ai-bot", n, d) {
			count++
		}
	}
	return count
}

// withBot is the bot's comment on n that holds want, "" when none does.
func withBot(mem *forge.Memory, n int64, want string) string {
	comments, _ := mem.ListComments(context.Background(), n)
	for _, c := range comments {
		if c.Author == "ai-bot" && strings.Contains(c.Body, want) {
			return c.Body
		}
	}
	return ""
}

// askEnv is issue #7 of a repository the harness is not onboarded in, with a settable clock.
func askEnv(t *testing.T, runner agent.Runner, label string) (*forge.Memory, *Service, *clock) {
	t.Helper()
	mem, svc := setup(t, runner)
	c := &clock{now: at(16, 0)}
	svc.Now = c.Now
	if label != "" {
		svc.setAgentLabel(context.Background(), 7, label)
	}
	return mem, svc, c
}

// AC-12, FR-29, TD-2, NFR-9: `/ai ask` on an issue stopped by the usage limit is deferred, with the
// label it puts back in its marker; on an issue that already waits for a reset it is answered instead.
func TestAskOnAnIssueStoppedByTheUsageLimit(t *testing.T) {
	tests := map[string]struct {
		label     string
		gated     bool
		waiting   bool // the issue has a pending deferral already
		want      []string
		wantLabel string
		deferred  bool
		record    bool
		calls     int // how many times the CLI started
	}{
		"deferred": {
			want:      []string{"`assistant` agent was paused by the usage limit until 2026-12-24 16:50 UTC", "`/ai retry` to run it now", Marker(7001), "kind=command verb=ask on=7 comment=7001 entry=0 label=none -->"},
			wantLabel: labelDeferred, deferred: true, record: true, calls: 1,
		},
		"deferred, needs-input kept in the marker": {
			label: labelNeedsInput, want: []string{"label=ai/needs-input -->"}, wantLabel: labelDeferred, deferred: true, record: true, calls: 1,
		},
		"held by the gate: no record": {
			gated: true, want: []string{"kind=command verb=ask"}, wantLabel: labelDeferred, deferred: true, calls: 1,
		},
		// FR-10: the gate counts the issue's own deferral, though `ai/working` replaced its `ai/deferred`.
		"a pending deferral already: held, answered with the reset time": {
			label: labelDeferred, waiting: true,
			want:      []string{"could not answer: it reached the usage limit", "It resets at 2026-12-24 16:50 UTC", "Post `/ai ask` again after that time", "already has a run waiting"},
			wantLabel: labelDeferred,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			lim := limitAt("assistant")
			lim.Gated = tc.gated
			runner := &fakeRunner{res: agent.Result{Turns: 2, CostUSD: 0.25}, err: lim}
			if tc.gated {
				runner.res = agent.Result{}
			}
			mem, svc, _ := askEnv(t, runner, tc.label)
			if tc.waiting {
				mem.AddComment(7, "ai-bot", "🕓 Deferred\n\n"+commandDeferralMarker(limitAt("assistant"), Command{Verb: "ask", Number: 7, CommentID: 1}, 0, ""))
			}
			mem.AddComment(7, "dev", "/ai ask what is left?")
			if _, err := svc.HandleIssue(context.Background(), 7); err != nil {
				t.Fatal(err)
			}
			body := withBot(mem, 7, Marker(lastID(mem, 7, "dev")))
			for _, want := range tc.want {
				if !strings.Contains(body, want) {
					t.Errorf("the reply misses %q:\n%s", want, body)
				}
			}
			is, _ := mem.GetIssue(context.Background(), 7)
			for _, l := range []string{labelDeferred, labelFailed, labelNeedsInput, labelWorking} {
				if is.HasLabel(l) != (l == tc.wantLabel) {
					t.Errorf("labels = %v, want %s", is.Labels, tc.wantLabel)
				}
			}
			if _, isDeferred := parseDeferral(forge.Comment{Body: body}); isDeferred != tc.deferred {
				t.Errorf("deferral marker = %t, want %t", isDeferred, tc.deferred)
			}
			if n := pendingCount(t, mem, 7); n != 1 {
				t.Errorf("%d pending deferrals, want 1", n)
			}
			run, ok, _ := usage.Read(body)
			if usage.HasRecord(body) != tc.record || (tc.record && (!ok || run.Deferred != tc.deferred)) {
				t.Errorf("record = %+v, %t", run, ok)
			}
			if len(runner.calls) != tc.calls {
				t.Errorf("the CLI started %d times, want %d", len(runner.calls), tc.calls)
			}
		})
	}
}

// lastID is the id of the last comment of author on n.
func lastID(mem *forge.Memory, n int64, author string) int64 {
	comments, _ := mem.ListComments(context.Background(), n)
	var id int64
	for _, c := range comments {
		if c.Author == author {
			id = c.ID
		}
	}
	return id
}

// AC-39, AC-40, EC-20: `/ai ask` on a pull request, in the conversation or on a line, is answered with
// the reset time, puts back its label and is never run again by itself.
func TestAskOnAPullRequestStoppedByTheUsageLimit(t *testing.T) {
	for _, line := range []bool{false, true} {
		t.Run(map[bool]string{false: "conversation", true: "line"}[line], func(t *testing.T) {
			ctx := context.Background()
			runner := &fakeRunner{res: agent.Result{Turns: 1, CostUSD: 0.1}, err: limitAt("assistant")}
			mem, svc, pr := linePull(t, runner, true)
			c := &clock{now: at(16, 0)}
			svc.Now = c.Now
			svc.setAgentLabel(ctx, pr, labelNeedsInput)
			var body string
			if line {
				addLine(mem, pr, "dev", "/ai ask why?")
				handle(t, svc, pr)
				lines, _ := mem.ListLineComments(ctx, pr)
				body = lines[len(lines)-1].Body
			} else {
				mem.AddComment(pr, "dev", "/ai ask why?")
				handle(t, svc, pr)
				body = withBot(mem, pr, Marker(lastID(mem, pr, "dev")))
			}
			for _, want := range []string{"could not answer: it reached the usage limit", "It resets at 2026-12-24 16:50 UTC", "Post `/ai ask` again after that time"} {
				if !strings.Contains(body, want) {
					t.Errorf("the reply misses %q:\n%s", want, body)
				}
			}
			if strings.Contains(body, usage.DeferredMarker) {
				t.Errorf("the reply is a deferral:\n%s", body)
			}
			is, _ := mem.GetIssue(ctx, pr)
			if !is.HasLabel(labelNeedsInput) || is.HasLabel(labelFailed) || is.HasLabel(labelDeferred) {
				t.Errorf("labels = %v", is.Labels)
			}

			// After the reset, the reconcile wakes nothing and no agent starts.
			c.now = at(17, 0)
			if woke, err := WakeDeferred(ctx, mem, "ai-bot", c.now, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil || woke != 0 {
				t.Errorf("WakeDeferred = %d, %v", woke, err)
			}
			runner.err = nil
			handle(t, svc, pr)
			if len(runner.calls) != 1 {
				t.Errorf("the agent ran %d times, want 1", len(runner.calls))
			}
		})
	}
}

// AC-60, AC-62, FR-13, FR-29, TD-4, NFR-5: a deferred `/ai ask` on an issue is answered once after the
// reset, in a new claim comment the deferral links to, and the issue gets its label back, also when the
// job's time runs out before the answer starts.
func TestADeferredAskIsAnsweredOnceAfterTheReset(t *testing.T) {
	tests := map[string]struct {
		jobOver bool // the resuming job's deadline has passed
		calls   int
		reply   string // what the claim of the resumed run holds in the end
	}{
		"answered":                     {calls: 2, reply: "Two things are left."},
		"the job's time ran out first": {jobOver: true, calls: 1, reply: "job's time ran out"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			runner := &limitRunner{steps: []limitStep{
				{res: agent.Result{Turns: 2, CostUSD: 0.25}, err: limitAt("assistant")},
				{res: agent.Result{Text: "Two things are left.", Turns: 3}},
			}}
			mem, svc, c := askEnv(t, runner, labelNeedsInput)
			mem.AddComment(7, "dev", "/ai ask what is left?")
			cmdID := lastID(mem, 7, "dev")
			if _, err := svc.HandleIssue(ctx, 7); err != nil {
				t.Fatal(err)
			}
			deferral := withBot(mem, 7, "kind=command")
			if deferral == "" {
				t.Fatalf("no deferral: %q", mem.Comments[7])
			}

			// Before the reset, another event on the issue runs nothing, and reads the issue's comments
			// once, as any job does (NFR-2).
			c.now = at(16, 30)
			job := func() *Service { j := *svc; j.gateRead, j.gateUntil, j.undeferred = false, time.Time{}, nil; return &j }
			if reads, err := commentReads(ctx, mem, job(), 7); err != nil || runner.calls != 1 || reads != 1 {
				t.Fatalf("before the reset: calls %d, %d comment reads, %v", runner.calls, reads, err)
			}

			// After the reset, the reconcile wakes it and the issue's job answers it once.
			c.now = at(17, 0)
			if woke, err := WakeDeferred(ctx, mem, "ai-bot", c.now, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil || woke != 1 {
				t.Fatalf("WakeDeferred = %d, %v", woke, err)
			}
			for range 2 {
				j := job()
				if tc.jobOver {
					j.Deadline = at(16, 59)
				}
				if _, err := j.HandleIssue(ctx, 7); err != nil {
					t.Fatal(err)
				}
			}
			if runner.calls != tc.calls {
				t.Fatalf("the agent ran %d times, want %d", runner.calls, tc.calls)
			}
			comments, _ := mem.ListComments(ctx, 7)
			var replies []forge.Comment
			for _, x := range comments {
				if x.Author == "ai-bot" && strings.Contains(x.Body, "<!-- ai-harness:deferred-resume deferral=") {
					replies = append(replies, x)
				}
			}
			if len(replies) != 1 {
				t.Fatalf("%d resumed runs, want 1: %q", len(replies), mem.Comments[7])
			}
			for _, want := range []string{Marker(cmdID), tc.reply} {
				if !strings.Contains(replies[0].Body, want) {
					t.Errorf("the reply misses %q:\n%s", want, replies[0].Body)
				}
			}
			first := withBot(mem, 7, "kind=command")
			if !strings.Contains(first, fmt.Sprintf("#issuecomment-%d", replies[0].ID)) || !usage.HasRecord(first) {
				t.Errorf("the deferral comment does not link the claim or lost its record:\n%s", first)
			}
			is, _ := mem.GetIssue(ctx, 7)
			if !is.HasLabel(labelNeedsInput) || is.HasLabel(labelDeferred) || is.HasLabel(labelWorking) {
				t.Errorf("labels = %v, want ai/needs-input", is.Labels)
			}
			if n := pendingCount(t, mem, 7); n != 0 {
				t.Errorf("%d pending deferrals after the answer", n)
			}
			// NFR-2: once resumed, the old deferral costs a later job no other read.
			if reads, err := commentReads(ctx, mem, job(), 7); err != nil || reads != 1 || runner.calls != tc.calls {
				t.Errorf("a later job: %d comment reads, want 1; calls %d; %v", reads, runner.calls, err)
			}
		})
	}
}

// commentReads runs the job of issue n on mem with no new command, and returns how many times it read
// the issue's comments.
func commentReads(ctx context.Context, mem *forge.Memory, j *Service, n int64) (int, error) {
	counting := &countingForge{Memory: mem, reads: map[int64]int{}}
	j.T = counting
	_, err := j.HandleIssue(ctx, n)
	return counting.reads[n], err
}

// resolveDeferEnv is the resolve env with a conflict the implementer resolves, a settable clock, and
// a runner whose first call stops on the usage limit, then answers with then.
func resolveDeferEnv(t *testing.T, label string, then ...limitStep) (*resolveEnv, *limitRunner, *clock) {
	t.Helper()
	work := &fakeWork{merge: gitops.MergeResult{Conflicts: []string{"a.go"}}, changed: [][]string{{"a.go"}}, edited: []string{"a.go"}}
	e := newResolveEnv(t, "status/in-review", work)
	c := &clock{now: at(16, 0)}
	e.svc.Now = c.Now
	runner := &limitRunner{steps: append([]limitStep{{res: agent.Result{Turns: 2, CostUSD: 0.3}, err: limitAt("implementer")}}, then...)}
	e.svc.Runner = runner
	if label != "" {
		addLabel(t, e.mem, 5, label)
	}
	return e, runner, c
}

// job is a new dispatch job of the env: a Service whose gate has read nothing.
func (e *resolveEnv) job() *Service {
	j := *e.svc
	j.gateRead, j.gateUntil, j.retried, j.undeferred = false, time.Time{}, nil, nil
	j.holds, j.released, j.heldCommands, j.heldLogged = nil, nil, nil, nil
	return &j
}

var resolved = limitStep{res: agent.Result{Text: resolution, Turns: 4}}

// AC-11, AC-61, FR-6, FR-13, FR-29: `/ai resolve-conflicts` stopped by the usage limit, written on the
// ticket or on its pull request, is deferred on the ticket and merges once after the reset, then puts
// back the ticket's label.
func TestResolveConflictsStoppedByTheUsageLimitIsDeferred(t *testing.T) {
	for name, onPull := range map[string]bool{"on the ticket": false, "on the pull request": true} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			e, runner, c := resolveDeferEnv(t, labelNeedsInput, resolved)
			on := int64(5)
			if onPull {
				on = e.pr.Number
			}
			id := e.command(t, on, "")

			is := e.labels(t)
			if !is.HasLabel(labelDeferred) || is.HasLabel(labelFailed) || is.HasLabel(labelNeedsInput) {
				t.Fatalf("labels = %v, want ai/deferred", is.Labels)
			}
			report := e.report(t, id)
			for _, want := range []string{"`implementer` agent was paused by the usage limit until 2026-12-24 16:50 UTC", "Nothing was pushed",
				fmt.Sprintf("kind=command verb=resolve-conflicts on=%d comment=%d entry=", on, id), "label=ai/needs-input -->"} {
				if !strings.Contains(report, want) {
					t.Errorf("the report misses %q:\n%s", want, report)
				}
			}
			if run, ok, _ := usage.Read(report); !ok || !run.Deferred || run.CostUSD != 0.3 {
				t.Errorf("record = %+v, %t", run, ok)
			}
			if len(e.work.pushed) != 0 {
				t.Fatalf("pushed %v", e.work.pushed)
			}

			c.now = at(17, 0)
			if woke, err := WakeDeferred(ctx, e.mem, "ai-bot", c.now, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil || woke != 1 {
				t.Fatalf("WakeDeferred = %d, %v", woke, err)
			}
			for range 2 {
				if _, err := e.job().HandleIssue(ctx, 5); err != nil {
					t.Fatal(err)
				}
			}
			if runner.calls != 2 || len(e.work.pushed) != 1 {
				t.Fatalf("calls %d, pushed %v: want one merge after the reset", runner.calls, e.work.pushed)
			}
			merged := withBot(e.mem, 5, "✅ **Merged")
			if !strings.Contains(merged, "deferred-resume deferral=") || !strings.Contains(merged, Marker(id)) {
				t.Errorf("the merge report:\n%s", merged)
			}
			if is := e.labels(t); !is.HasLabel(labelNeedsInput) || is.HasLabel(labelDeferred) || is.HasLabel(labelWorking) {
				t.Errorf("labels = %v, want ai/needs-input back", is.Labels)
			}
			if n := pendingCount(t, e.mem, 5); n != 0 {
				t.Errorf("%d pending deferrals after the merge", n)
			}
		})
	}
}

// FR-10, TD-2: `/ai resolve-conflicts` on a ticket that waits for a reset does not start the CLI, though
// the command took the ticket's ai/deferred off before the gate listed the deferred tickets: it is
// answered with the reset time, and the ticket keeps its label and its one pending deferral.
func TestResolveConflictsOnADeferredTicketWaitsForTheReset(t *testing.T) {
	e, runner, _ := resolveDeferEnv(t, labelDeferred, resolved)
	e.mem.AddComment(5, "ai-bot", "🕓 Deferred\n\n"+commandDeferralMarker(limitAt("assistant"), Command{Verb: "ask", Number: 5, CommentID: 1}, 0, ""))

	id := e.command(t, 5, "")

	if runner.calls != 0 || len(e.work.pushed) != 0 {
		t.Fatalf("the CLI started %d times, pushed %v", runner.calls, e.work.pushed)
	}
	report := e.report(t, id)
	for _, want := range []string{"It resets at 2026-12-24 16:50 UTC", "Post `/ai resolve-conflicts` again after that time", "already has a run waiting"} {
		if !strings.Contains(report, want) {
			t.Errorf("the report misses %q:\n%s", want, report)
		}
	}
	if usage.HasRecord(report) {
		t.Errorf("the held run left a record:\n%s", report)
	}
	if is := e.labels(t); !is.HasLabel(labelDeferred) || is.HasLabel(labelWorking) || is.HasLabel(labelFailed) {
		t.Errorf("labels = %v, want ai/deferred", is.Labels)
	}
	if n := pendingCount(t, e.mem, 5); n != 1 {
		t.Errorf("%d pending deferrals, want 1", n)
	}
}

// FR-15: a ticket that moved before the wake does not run its deferred command; the deferral is retired.
func TestADeferredCommandDoesNotRunOnATicketThatMoved(t *testing.T) {
	ctx := context.Background()
	e, runner, c := resolveDeferEnv(t, "", resolved)
	e.command(t, 5, "")
	if err := e.mem.RemoveIssueLabel(ctx, 5, "status/in-review"); err != nil {
		t.Fatal(err)
	}
	addLabel(t, e.mem, 5, "status/in-progress")
	addLabel(t, e.mem, 5, "status/in-review")

	c.now = at(17, 0)
	if _, err := e.job().HandleIssue(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if runner.calls != 1 {
		t.Errorf("the agent ran %d times, want 1", runner.calls)
	}
	if d := withBot(e.mem, 5, "kind=command"); !strings.Contains(d, "superseded -->") || !strings.Contains(d, "the ticket moved") {
		t.Errorf("the deferral is not retired:\n%s", d)
	}
	if n := pendingCount(t, e.mem, 5); n != 0 {
		t.Errorf("%d pending deferrals", n)
	}
}

// FR-29: a deferred `/ai resolve-conflicts` that ends after the reset without running (refused, or its
// deferral retired) puts back the label of its marker; a ticket that moved keeps the labels of its new
// state.
func TestADeferredCommandThatDoesNotRunPutsBackItsLabel(t *testing.T) {
	tests := map[string]struct {
		before    func(t *testing.T, e *resolveEnv, cmd int64)
		want      string // in the bot's comment that ends the command
		wantLabel bool   // ai/needs-input is back
	}{
		"the pull request was closed": {
			before: func(t *testing.T, e *resolveEnv, _ int64) {
				if err := e.mem.ClosePullRequest(context.Background(), e.pr.Number); err != nil {
					t.Fatal(err)
				}
			},
			want: "deferred-resume deferral=", wantLabel: true,
		},
		"the command was deleted": {
			before: func(t *testing.T, e *resolveEnv, cmd int64) {
				if err := e.mem.DeleteComment(context.Background(), cmd); err != nil {
					t.Fatal(err)
				}
			},
			want: "its comment was deleted or changed", wantLabel: true,
		},
		"the ticket moved": {
			before: func(t *testing.T, e *resolveEnv, _ int64) {
				ctx := context.Background()
				if err := e.mem.RemoveIssueLabel(ctx, 5, "status/in-review"); err != nil {
					t.Fatal(err)
				}
				addLabel(t, e.mem, 5, "status/in-progress")
				addLabel(t, e.mem, 5, "status/in-review")
			},
			want: whyMoved,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			e, runner, c := resolveDeferEnv(t, labelNeedsInput, resolved)
			id := e.command(t, 5, "")
			tc.before(t, e, id)

			c.now = at(17, 0)
			if woke, err := WakeDeferred(ctx, e.mem, "ai-bot", c.now, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil || woke != 1 {
				t.Fatalf("WakeDeferred = %d, %v", woke, err)
			}
			if _, err := e.job().HandleIssue(ctx, 5); err != nil {
				t.Fatal(err)
			}
			if runner.calls != 1 || len(e.work.pushed) != 0 {
				t.Errorf("calls %d, pushed %v: want no run after the reset", runner.calls, e.work.pushed)
			}
			if withBot(e.mem, 5, tc.want) == "" {
				t.Errorf("no comment holds %q: %q", tc.want, e.mem.Comments[5])
			}
			is := e.labels(t)
			if is.HasLabel(labelNeedsInput) != tc.wantLabel || is.HasLabel(labelDeferred) || is.HasLabel(labelFailed) {
				t.Errorf("labels = %v, want ai/needs-input back: %t", is.Labels, tc.wantLabel)
			}
			if n := pendingCount(t, e.mem, 5); n != 0 {
				t.Errorf("%d pending deferrals", n)
			}
		})
	}
}

// TD-2: a command stopped on a ticket that already waits for a reset is answered, not deferred again;
// a state run deferred while a command deferral is pending supersedes it.
func TestOnePendingDeferralPerTicket(t *testing.T) {
	t.Run("a second command is answered", func(t *testing.T) {
		e, _, _ := resolveDeferEnv(t, "")
		e.command(t, 5, "")
		second := e.command(t, 5, "keep both")
		report := e.report(t, second)
		for _, want := range []string{"stopped: it reached the usage limit", "It resets at 2026-12-24 16:50 UTC", "Post `/ai resolve-conflicts` again after that time", "already has a run waiting"} {
			if !strings.Contains(report, want) {
				t.Errorf("the report misses %q:\n%s", want, report)
			}
		}
		if n := pendingCount(t, e.mem, 5); n != 1 {
			t.Errorf("%d pending deferrals, want 1", n)
		}
		if !e.labels(t).HasLabel(labelDeferred) {
			t.Errorf("labels = %v", e.labels(t).Labels)
		}
	})
	t.Run("a state run supersedes a command", func(t *testing.T) {
		e := newDeferEnv(t)
		cmdDeferral := "🕓 Deferred\n\n" + commandDeferralMarker(limitAt("assistant"), Command{Verb: "ask", Number: 4, CommentID: 1}, 0, "")
		e.mem.AddComment(4, "ai-bot", cmdDeferral)
		e.deferUntil(4, at(17, 30))

		d := withBot(e.mem, 4, "kind=command")
		if !strings.Contains(d, "superseded -->") || !strings.Contains(d, "Post `/ai ask` again after the usage limit resets") {
			t.Errorf("the command deferral is not superseded:\n%s", d)
		}
		if n := pendingCount(t, e.mem, 4); n != 1 {
			t.Errorf("%d pending deferrals, want 1", n)
		}
		comments, _ := e.mem.ListComments(context.Background(), 4)
		if p, ok := pendingDeferral(comments, "ai-bot", 4, anyStay); !ok || p.kind != deferralState {
			t.Errorf("pending = %+v, %t; want the state run's", p, ok)
		}
	})
	t.Run("a state run of a stay the ticket left does not hold a command", func(t *testing.T) {
		ctx := context.Background()
		e := newDeferEnv(t)
		cfg, err := agent.Load(fsys(map[string]string{
			"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
			"agents/assistant.yaml":   "name: assistant\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true }\n",
		}))
		if err != nil {
			t.Fatal(err)
		}
		e.base.Agents = cfg
		e.deferUntil(4, at(16, 50))
		moveTo(t, e.mem, 4, "status/in-progress", "status/todo")
		e.clock.now = at(17, 0)
		if woke, err := e.wake(e.clock.now); err != nil || woke != 1 {
			t.Fatalf("wake = %d, %v", woke, err)
		}
		e.mem.AddComment(4, "dev", "/ai ask what is left?")
		lim := limitAt("assistant")
		lim.ResetAt = at(21, 0)
		if _, err := e.job(&fakeRunner{res: agent.Result{Turns: 2, CostUSD: 0.25}, err: lim}).HandleIssue(ctx, 4); err != nil {
			t.Fatal(err)
		}
		body := withBot(e.mem, 4, Marker(lastID(e.mem, 4, "dev")))
		if !strings.Contains(body, "kind=command verb=ask") || strings.Contains(body, "already has a run waiting") {
			t.Errorf("the ask is not deferred:\n%s", body)
		}
		if !e.has(4, labelDeferred) {
			t.Errorf("labels = %v", e.labels(4))
		}
	})
}

// moveTo moves ticket n from one status label to another.
func moveTo(t *testing.T, mem *forge.Memory, n int64, from, to string) {
	t.Helper()
	if err := mem.RemoveIssueLabel(context.Background(), n, from); err != nil {
		t.Fatal(err)
	}
	addLabel(t, mem, n, to)
}

// EC-8: `/ai retry` on a ticket that left the stay its state run was deferred in, for a state with no
// agent, is answered as on any ticket there: the deferral is retired, nothing is said to run.
func TestRetryAfterADeferredTicketMovedToAStateWithNoAgent(t *testing.T) {
	tests := map[string]struct {
		now  time.Time
		wake bool
	}{
		"after the reset and the wake": {now: at(17, 0), wake: true},
		"before the reset":             {now: at(16, 30)},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			e := newDeferEnv(t)
			e.deferUntil(4, at(16, 50))
			moveTo(t, e.mem, 4, "status/in-progress", "status/todo")
			e.clock.now = tc.now
			if tc.wake {
				if woke, err := e.wake(tc.now); err != nil || woke != 1 {
					t.Fatalf("wake = %d, %v", woke, err)
				}
			}
			e.mem.AddComment(4, "dev", "/ai retry")
			runner := &limitRunner{steps: []limitStep{{res: agent.Result{Turns: 1}}}}
			if _, err := e.job(runner).HandleIssue(ctx, 4); err != nil {
				t.Fatal(err)
			}
			if c := lastComment(e.mem, 4); !strings.Contains(c, "No agent runs in **Todo**") || strings.Contains(c, "deferred") {
				t.Errorf("reply = %q", c)
			}
			if runner.calls != 0 {
				t.Errorf("the agent ran %d times", runner.calls)
			}
		})
	}
}

// AC-17, AC-18, EC-6, FR-11: `/ai retry` before the reset runs the deferred run in that job, past the
// gate; a run that stops again is deferred anew, with one pending deferral.
func TestRetryRunsADeferredStateRunNow(t *testing.T) {
	for name, again := range map[string]bool{"it answers": false, "it stops again": true} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			e := newDeferEnv(t)
			e.deferUntil(4, at(16, 50))
			e.mem.AddComment(4, "dev", "/ai retry")
			runner := &limitRunner{steps: []limitStep{{res: agent.Result{Text: "COMMIT: build: add a Makefile (#4)\n\nDone.", Turns: 4}}}}
			if again {
				runner = stopsAt(at(17, 40), agent.Result{Turns: 1})
			}
			job := e.job(runner)
			if _, err := job.HandleIssue(ctx, 4); err != nil {
				t.Fatal(err)
			}
			if ran, err := job.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if runner.calls != 1 {
				t.Fatalf("the agent ran %d times, want 1", runner.calls)
			}
			if n := pendingCount(t, e.mem, 4); n != map[bool]int{false: 0, true: 1}[again] {
				t.Errorf("%d pending deferrals", n)
			}
			if e.has(4, labelDeferred) != again {
				t.Errorf("labels = %v", e.labels(4))
			}
		})
	}
}

// AC-18, FR-11, NFR-5: `/ai retry` before the reset finishes a deferred fix round in that job and
// retires its deferral, though the retry marker, not the deferral, names the resume; a round that
// stops again is deferred anew, with one pending deferral.
func TestRetryRunsADeferredFixRoundNow(t *testing.T) {
	for name, again := range map[string]bool{"it answers": false, "it stops again": true} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc, _ := humanSetup(t)
			svc.Now = (&clock{now: at(16, 0)}).Now
			flaky := &limitBlock{Memory: mem, err: &agent.UsageLimitError{Agent: "reviewer", ResetAt: at(16, 50)}}
			svc.T = flaky
			command(t, mem, svc, "/ai fix handle closed cards")
			if n := pendingCount(t, mem, 5); n != 1 {
				t.Fatalf("%d pending deferrals after the stop, want 1", n)
			}

			flaky.err = nil
			if again {
				flaky.err = &agent.UsageLimitError{Agent: "reviewer", ResetAt: at(17, 30)}
			}
			command(t, mem, svc, "/ai retry")
			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}

			if n := pendingCount(t, mem, 5); n != map[bool]int{false: 0, true: 1}[again] {
				t.Errorf("%d pending deferrals, comments:\n%v", n, mem.Comments[5])
			}
			if is, _ := mem.GetIssue(ctx, 5); is.HasLabel(labelDeferred) != again {
				t.Errorf("labels = %v", is.Labels)
			}
		})
	}
}

// TD-5, FR-11: `/ai retry` on a ticket whose deferral is a command runs that command now, not the
// state's agent. The command keeps its own flags: the retry's `--model` and `--effort` record no
// override, and its reply says so.
func TestRetryRunsADeferredCommandNow(t *testing.T) {
	tests := map[string]struct {
		args      string
		flagsNote bool
	}{
		"no flags":         {},
		"with --effort":    {args: " --effort max", flagsNote: true},
		"with --budget 30": {args: " --budget 30"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			e, runner, _ := resolveDeferEnv(t, "", resolved)
			id := e.command(t, 5, "")
			e.mem.AddComment(5, "dev", "/ai retry"+tc.args)
			if _, err := e.job().HandleIssue(ctx, 5); err != nil {
				t.Fatal(err)
			}
			if runner.calls != 2 || len(e.work.pushed) != 1 {
				t.Fatalf("calls %d, pushed %v: want the merge now", runner.calls, e.work.pushed)
			}
			ack := withBot(e.mem, 5, "🔁")
			if !strings.Contains(ack, "deferred `/ai resolve-conflicts` now") || strings.Contains(ack, retryMarker) {
				t.Errorf("the retry's reply:\n%s", ack)
			}
			if strings.Contains(ack, "do not apply to it") != tc.flagsNote || strings.Contains(ack, "ai-harness:override") {
				t.Errorf("the retry's reply about its flags:\n%s", ack)
			}
			if merged := withBot(e.mem, 5, "✅ **Merged"); !strings.Contains(merged, Marker(id)) {
				t.Errorf("no merge report:\n%s", merged)
			}
			if e.labels(t).HasLabel(labelDeferred) {
				t.Errorf("labels = %v", e.labels(t).Labels)
			}
		})
	}
}

// FR-11, TD-5: `/ai retry` runs a deferred `/ai ask` now on an issue with no workflow status, in a
// repository the harness is not onboarded in, as the deferral comment offers. Without a deferral it
// still needs a workflow.
func TestRetryRunsADeferredAskWithoutAWorkflow(t *testing.T) {
	tests := map[string]struct {
		deferred bool
		calls    int
		reply    string
	}{
		"deferred ask: answered now": {deferred: true, calls: 2, reply: "deferred `/ai ask` now"},
		"nothing deferred":           {calls: 0, reply: "needs a repository with a workflow"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			runner := &limitRunner{steps: []limitStep{
				{res: agent.Result{Turns: 2, CostUSD: 0.25}, err: limitAt("assistant")},
				{res: agent.Result{Text: "Two things are left.", Turns: 3}},
			}}
			mem, svc, _ := askEnv(t, runner, labelNeedsInput)
			if tc.deferred {
				mem.AddComment(7, "dev", "/ai ask what is left?")
				if _, err := svc.HandleIssue(ctx, 7); err != nil {
					t.Fatal(err)
				}
			}
			mem.AddComment(7, "dev", "/ai retry")
			j := *svc
			j.gateRead, j.gateUntil, j.undeferred = false, time.Time{}, nil
			if _, err := j.HandleIssue(ctx, 7); err != nil {
				t.Fatal(err)
			}
			if runner.calls != tc.calls {
				t.Fatalf("the agent ran %d times, want %d", runner.calls, tc.calls)
			}
			if withBot(mem, 7, tc.reply) == "" {
				t.Errorf("no reply holds %q: %q", tc.reply, mem.Comments[7])
			}
			if tc.deferred && withBot(mem, 7, "Two things are left.") == "" {
				t.Errorf("no answer: %q", mem.Comments[7])
			}
			is, _ := mem.GetIssue(ctx, 7)
			if !is.HasLabel(labelNeedsInput) || is.HasLabel(labelDeferred) {
				t.Errorf("labels = %v, want ai/needs-input", is.Labels)
			}
			if n := pendingCount(t, mem, 7); n != 0 {
				t.Errorf("%d pending deferrals", n)
			}
		})
	}
}

// AC-63, EC-7: `/ai resume` before the reset puts ai/deferred back instead of starting the agent, and
// the reconcile after the reset wakes the ticket.
func TestResumeBeforeTheResetKeepsTheTicketDeferred(t *testing.T) {
	ctx := context.Background()
	e := newDeferEnv(t)
	e.deferUntil(4, at(16, 50))
	runner := &limitRunner{steps: []limitStep{{res: agent.Result{Text: "COMMIT: x (#4)\n\nDone."}}}}
	e.mem.AddComment(4, "dev", "/ai stop")
	if _, err := e.job(runner).HandleIssue(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if !e.has(4, labelPaused) || e.has(4, labelDeferred) {
		t.Fatalf("after the stop: %v", e.labels(4))
	}
	e.clock.now = at(16, 10)
	e.mem.AddComment(4, "dev", "/ai resume")
	job := e.job(runner)
	if _, err := job.HandleIssue(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if _, err := job.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if !e.has(4, labelDeferred) || e.has(4, labelPaused) || runner.calls != 0 {
		t.Fatalf("after the resume: %v, calls %d", e.labels(4), runner.calls)
	}
	if reply := withBot(e.mem, 4, "▶️ Resumed"); !strings.Contains(reply, "waits for the usage limit to reset at 2026-12-24 16:50 UTC") {
		t.Errorf("the resume's reply:\n%s", reply)
	}
	if woke, err := e.wake(at(17, 0)); err != nil || woke != 1 || e.has(4, labelDeferred) {
		t.Errorf("WakeDeferred = %d, %v; labels %v", woke, err, e.labels(4))
	}
}

// limitedRole is a roleRunner whose agent name stops on the usage limit.
type limitedRole struct {
	roleRunner
	name string
}

func (r *limitedRole) Run(ctx context.Context, req agent.Request) (agent.Result, error) {
	if req.Agent.Name == r.name {
		r.runs = append(r.runs, req)
		return agent.Result{Turns: 1, CostUSD: 0.1}, limitAt(r.name)
	}
	return r.roleRunner.Run(ctx, req)
}

// AC-43, EC-17, A-9: a challenger stopped by the usage limit is a challenge failure whose note gives
// the reset time; the ticket is not deferred.
func TestAChallengerStoppedByTheUsageLimitIsNotDeferred(t *testing.T) {
	ctx := context.Background()
	runner := &limitedRole{roleRunner: roleRunner{replies: map[string][]agent.Result{"refiner": {firstReport}}}, name: "challenger"}
	mem, svc := challengeSetup(t, runner, true)
	if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: labelDeferred}); err != nil {
		t.Fatal(err)
	}
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	report := lastComment(mem, 5)
	if c, ok := ParseChallenge(report); !ok || c.Outcome != ChallengeFailed {
		t.Errorf("challenge = %+v, %t", c, ok)
	}
	if !strings.Contains(report, "challenge did not run: the challenger reached the usage limit, which resets at 2026-12-24 16:50 UTC") {
		t.Errorf("the note misses the reset time:\n%s", report)
	}
	if is, _ := mem.GetIssue(ctx, 5); is.HasLabel(labelDeferred) || is.HasLabel(labelFailed) {
		t.Errorf("labels = %v", is.Labels)
	}
	if strings.Contains(report, usage.DeferredMarker) {
		t.Errorf("the report is a deferral:\n%s", report)
	}
}

// AC-44, EC-18, A-10: a run with kept work that stops on the usage limit fails, and its message gives
// the reset time.
func TestARunWithKeptWorkStoppedByTheUsageLimitFails(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{changed: [][]string{{"x.go"}}, pushErrs: []error{errMoved, nil}, remote: []gitops.MergeResult{{Conflicts: []string{"x.go"}}}}
	runner := &callHookRunner{scriptRunner: scriptRunner{replies: []agent.Result{{Text: "COMMIT: feat: x (#4)\n\nDoes x."}, {}}}}
	runner.on = map[int]func() error{2: func() error { return limitAt("implementer") }}
	mem, svc := workSetup(t, runner, work, nil)
	svc.Now = (&clock{now: at(16, 0)}).Now

	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	is, _ := mem.GetIssue(ctx, 4)
	if !is.HasLabel(labelFailed) || is.HasLabel(labelDeferred) {
		t.Errorf("labels = %v", is.Labels)
	}
	c := lastComment(mem, 4)
	for _, want := range []string{"`" + keptAt + "`", "stopped on the usage limit, which resets at 2026-12-24 16:50 UTC"} {
		if !strings.Contains(c, want) {
			t.Errorf("the message misses %q:\n%s", want, c)
		}
	}
	if strings.Contains(c, usage.DeferredMarker) {
		t.Errorf("the message is a deferral:\n%s", c)
	}
}

// NFR-5, TD-4: of two jobs that claim one deferred command at once, only the oldest claim stays.
func TestTheOldestClaimOfADeferredCommandWins(t *testing.T) {
	ctx := context.Background()
	mem, svc, _ := askEnv(t, &fakeRunner{}, "")
	cmd := Command{CommentID: 7001, Author: "dev", Verb: "ask", Number: 7, resume: fmt.Sprintf(resumeTagFmt, 7002)}
	first, won, err := svc.claimResume(ctx, 7, cmd, replyBody(cmd, "⏳ first"))
	if err != nil || !won {
		t.Fatalf("first claim = %t, %v", won, err)
	}
	second, won, err := svc.claimResume(ctx, 7, cmd, replyBody(cmd, "⏳ second"))
	if err != nil || won {
		t.Fatalf("second claim = %t, %v", won, err)
	}
	comments, _ := mem.ListComments(ctx, 7)
	for _, c := range comments {
		if c.ID == second.ID {
			t.Errorf("the second claim was kept")
		}
	}
	if !resumed(comments, "ai-bot", 7002) || first.ID == 0 {
		t.Errorf("the first claim is gone: %+v", comments)
	}
}
