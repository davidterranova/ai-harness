package dispatch

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// ownPull adds alice's pull request #901 from docs/x into main, linked to no ticket, beside the env's
// ticket #5 and its pull request #900 (#420).
func (e *resolveEnv) ownPull(t *testing.T) int64 {
	t.Helper()
	pr, err := e.mem.CreatePullRequest(context.Background(), forge.PullRequest{Head: "docs/x", Base: "main", Title: "docs: x", Body: "A docs change.", Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	return pr.Number
}

func (e *resolveEnv) issue(t *testing.T, n int64) forge.Issue {
	t.Helper()
	is, err := e.mem.GetIssue(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	return is
}

// A pull request linked to no ticket is the command's context of its own: the reply on it is the
// report, which names no ticket and no state, its own ai/* label is put back, and the ticket of the
// env is left alone (FR-3, FR-7, FR-8, FR-9).
func TestResolveConflictsOnAPullRequestOfItsOwn(t *testing.T) {
	until := time.Now().Add(time.Hour)
	tests := []struct {
		name    string
		work    *fakeWork
		replies []string
		label   string // the pull request's ai/* label before the command
		args    string
		arrange func(t *testing.T, e *resolveEnv, pull int64)
		pushed  []string
		agents  int
		want    []string
		notWant []string
		check   func(t *testing.T, e *resolveEnv, pull int64, report string)
	}{
		{name: "a clean merge (AC-1, AC-2)", work: &fakeWork{merges: []gitops.MergeResult{{Merged: true}}},
			pushed: []string{"docs/x"}, want: []string{"✅ Merged `main` into `docs/x` in `abc123`, without conflicts and with no agent run."}, notWant: []string{"usage"},
			check: func(t *testing.T, e *resolveEnv, pull int64, _ string) {
				if m := e.work.messages[0]; !strings.HasSuffix(m, "Refs #901") {
					t.Errorf("merge message = %q", m)
				}
			}},
		{name: "a conflict resolved (AC-3, AC-5)", label: labelFailed,
			work:    &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}},
			replies: []string{resolution}, pushed: []string{"docs/x"}, agents: 1,
			want:    []string{"✅ **Merged `main` into `docs/x`** (pull request #901) in `abc123`, with the conflicts resolved by the `implementer` agent.\n", "`go test ./...` passed", "ai-harness:usage", `"ticket":901`},
			notWant: []string{`"workflow"`},
			check: func(t *testing.T, e *resolveEnv, pull int64, _ string) {
				if a := e.runner.agents[0]; a.Name != "implementer" || a.Model != "claude-sonnet-5-5" {
					t.Errorf("agent %s with %s, want the implementer as In Progress sets it", a.Name, a.Model)
				}
			}},
		{name: "a stop during the run (AC-10)", work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}},
			arrange: func(t *testing.T, e *resolveEnv, pull int64) {
				e.hooked(func() { addLabel(t, e.mem, pull, labelPaused) }, agent.Result{Text: resolution})
			},
			label: labelPaused, agents: 1, // the label the pull request carries after the run
			want: []string{"was stopped (`ai/paused`)", "nothing was pushed"}},
		{name: "a protected branch (AC-11)", work: &fakeWork{merges: []gitops.MergeResult{{Merged: true}}, pushErr: errRefused},
			want: []string{"the platform refused the push to `docs/x`", "protected branch hook declined", "Nothing was pushed: `docs/x` is as it was"}},
		{name: "the branch moves once under a clean merge (AC-12)", work: &fakeWork{merges: []gitops.MergeResult{{Merged: true}, {Merged: true}}, pushErrs: []error{errMoved, nil}},
			pushed: []string{"docs/x"}, want: []string{"without conflicts"},
			check: func(t *testing.T, e *resolveEnv, _ int64, _ string) {
				if len(e.work.merged) != 2 {
					t.Errorf("merged %v, want the base merged into the new tip", e.work.merged)
				}
			}},
		{name: "the branch moves once during the agent's run (AC-13)", work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}, pushErrs: []error{errMoved, nil}},
			replies: []string{resolution}, pushed: []string{"docs/x"}, agents: 1, want: []string{"✅ **Merged"}},
		{name: "the branch keeps moving: the merge is kept (AC-13)", work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}, pushErrs: []error{errMoved, errMoved, errMoved, nil}},
			replies: []string{resolution}, pushed: []string{"docs/x-kept-abc123"}, agents: 1,
			want: []string{"kept on the branch `docs/x-kept-abc123`", "Merge `docs/x-kept-abc123` into `docs/x` by hand"}},
		{name: "the budget is reached (AC-14)", work: &fakeWork{merges: conflictIn("a.go")},
			arrange: func(t *testing.T, e *resolveEnv, pull int64) {
				e.svc.Agents.Claude.TicketBudgetUSD = 1
				e.mem.AddReview(pull, "ai-bot", forge.ReviewComment, "an earlier review\n"+usage.Format(usage.Record{Version: usage.Version, RunID: "1-c1", Agent: "reviewer", Model: "m", Usage: usage.Usage{CostUSD: 2}, Outcome: usage.OK, Ticket: pull}))
			},
			want: []string{"💸 **Budget reached**: agents have spent about $2.00 on this pull request, and its budget is $1.00", "give the pull request a higher budget", "/ai resolve-conflicts --budget", "was abandoned"}},
		{name: "a size in the pull request's body gives no budget (#484 AC-14, EC-8)", work: &fakeWork{merges: conflictIn("a.go")},
			arrange: func(t *testing.T, e *resolveEnv, pull int64) {
				e.svc.Agents.Claude.TicketBudgetUSD = 1
				e.svc.States.Project.TicketBudgetBySize = map[string]float64{"large": 40}
				if err := e.mem.EditIssueBody(context.Background(), pull, sizedBody("**Size:** large. x", false)); err != nil {
					t.Fatal(err)
				}
				e.mem.AddReview(pull, "ai-bot", forge.ReviewComment, "an earlier review\n"+usage.Format(usage.Record{Version: usage.Version, RunID: "1-c1", Agent: "reviewer", Model: "m", Usage: usage.Usage{CostUSD: 2}, Outcome: usage.OK, Ticket: pull}))
			},
			want:    []string{"💸 **Budget reached**: agents have spent about $2.00 on this pull request, and its budget is $1.00", "set `limits.ticket_budget_usd`"},
			notWant: []string{"ticket_budget_usd_by_size"}},
		{name: "a raised budget lets the agent start (AC-15)", args: "--budget 30", work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}},
			arrange: func(t *testing.T, e *resolveEnv, pull int64) {
				e.svc.Agents.Claude.TicketBudgetUSD = 1
				e.mem.AddComment(pull, "ai-bot", "an earlier run\n"+usage.Format(usage.Record{Version: usage.Version, RunID: "1-c1", Agent: "implementer", Model: "m", Usage: usage.Usage{CostUSD: 2}, Outcome: usage.OK, Ticket: pull}))
			},
			replies: []string{resolution}, pushed: []string{"docs/x"}, agents: 1, want: []string{"✅ **Merged"},
			check: func(t *testing.T, e *resolveEnv, pull int64, _ string) {
				var note string
				for _, c := range e.mem.Comments[pull] {
					if strings.Contains(c, "<!-- ai-harness:budget usd=30.00") {
						note = c
					}
				}
				if note == "" {
					t.Fatal("the budget is not recorded on the pull request")
				}
				if !strings.Contains(note, "The budget of this pull request is now $30.00") || strings.Contains(note, "ticket") {
					t.Errorf("budget note names a ticket (FR-9):\n%s", note)
				}
			}},
		{name: "a usage limit (AC-16)", work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}},
			arrange: func(t *testing.T, e *resolveEnv, _ int64) {
				e.svc.Runner = stopsAt(until, agent.Result{Turns: 2, CostUSD: 0.5})
			},
			want:    []string{"reached the usage limit", "Post `/ai resolve-conflicts` again after that time", "Nothing was pushed: `docs/x` is as it was", "ai-harness:usage"},
			notWant: []string{"ai-harness:deferred", "this ticket"},
			check: func(t *testing.T, e *resolveEnv, pull int64, _ string) {
				if e.issue(t, pull).HasLabel(labelDeferred) {
					t.Error("the pull request is deferred")
				}
			}},
		{name: "a question (AC-17)", work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}},
			replies: []string{"NEEDS_INPUT: Which name wins, `Total` or `Sum`?"}, agents: 1,
			want: []string{"asked a question", "Which name wins", "post `/ai resolve-conflicts <your answer>`", "Nothing was pushed"}},
		{name: "a CI file on a person's pull request (AC-19)", work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{".github/workflows/x.yaml", "a.go"}, {"a.go"}}},
			replies: []string{resolution}, pushed: []string{"docs/x"}, agents: 1,
			want:    []string{"The agent changed CI files (`.github/workflows/x.yaml`)", "Apply it by hand: `/ai apply-ci` does not apply it"},
			notWant: []string{"comment `/ai apply-ci"},
			check: func(t *testing.T, e *resolveEnv, pull int64, _ string) {
				if fmt.Sprint(e.work.restored) != "[.github/workflows/x.yaml]" {
					t.Errorf("restored %v: the base's version must stay", e.work.restored)
				}
				var handoff string
				for _, c := range e.mem.Comments[pull] {
					if strings.Contains(c, "diff --git a/.github/workflows/x.yaml") {
						handoff = c
					}
				}
				if !strings.Contains(handoff, "Apply it by hand") || strings.Contains(handoff, "comment `/ai apply-ci") {
					t.Errorf("handoff on the pull request:\n%s", handoff)
				}
			}},
		{name: "the head branch was deleted (AC-21)", work: &fakeWork{merges: []gitops.MergeResult{{Merged: true}}},
			arrange: func(t *testing.T, e *resolveEnv, _ int64) { e.work.resumed = false },
			want:    []string{"the branch docs/x of pull request #901 is not on the remote"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var replies []agent.Result
			for _, r := range tt.replies {
				replies = append(replies, agent.Result{Text: r, Turns: 3, CostUSD: 0.4})
			}
			e := newResolveEnv(t, "status/in-review", tt.work, replies...)
			pull := e.ownPull(t)
			if tt.label != "" && tt.label != labelPaused {
				addLabel(t, e.mem, pull, tt.label)
			}
			var during forge.Issue
			if tt.arrange != nil {
				tt.arrange(t, e, pull)
			} else if len(tt.replies) > 0 {
				e.hooked(func() { during = e.issue(t, pull) }, replies...)
			}
			id := e.command(t, pull, tt.args)
			got := e.replies(pull, id)
			if len(got) != 1 {
				t.Fatalf("%d replies on the pull request, want 1: %q", len(got), got)
			}
			report := got[0]
			for _, w := range tt.want {
				if !strings.Contains(report, w) {
					t.Errorf("report misses %q:\n%s", w, report)
				}
			}
			for _, w := range append(tt.notWant, "Ticket #", "The ticket", "stays in", "On it", "ai-harness:next", "Next possible actions", claimPrefix) {
				if strings.Contains(report, w) {
					t.Errorf("report holds %q:\n%s", w, report)
				}
			}
			if fmt.Sprint(e.work.pushed) != fmt.Sprint(tt.pushed) {
				t.Errorf("pushed %v, want %v", e.work.pushed, tt.pushed)
			}
			if len(e.runner.tasks) != tt.agents {
				t.Errorf("%d agent runs, want %d", len(e.runner.tasks), tt.agents)
			}
			if len(tt.replies) > 0 && tt.arrange == nil && !during.HasLabel(labelWorking) {
				t.Errorf("labels during the run %v, want %s", during.Labels, labelWorking)
			}
			after := e.issue(t, pull)
			for _, l := range []string{labelWorking, labelFailed, labelNeedsInput, labelPaused, labelDeferred} {
				if after.HasLabel(l) != (l == tt.label) {
					t.Errorf("labels of the pull request after the run %v, want %q", after.Labels, tt.label)
				}
			}
			if len(e.replies(5, id)) != 0 || len(e.mem.Comments[5]) != 0 {
				t.Errorf("the ticket #5 got comments: %q", e.mem.Comments[5])
			}
			if tt.check != nil {
				tt.check(t, e, pull, report)
			}
		})
	}
}

// A pull request of its own that carries ai/working or ai/paused declines the command (AC-9).
func TestResolveConflictsOnAPullRequestOfItsOwnDeclines(t *testing.T) {
	for label, want := range map[string]string{
		labelWorking: "An agent is working on pull request #901. Post `/ai resolve-conflicts` again once its report is in.",
		labelPaused:  "Pull request #901 is paused: `/ai resume` it first.",
	} {
		t.Run(label, func(t *testing.T) {
			work := &fakeWork{merges: []gitops.MergeResult{{Merged: true}}}
			e := newResolveEnv(t, "status/in-review", work)
			pull := e.ownPull(t)
			addLabel(t, e.mem, pull, label)
			id := e.command(t, pull, "")
			if got := e.replies(pull, id); len(got) != 1 || !strings.Contains(got[0], want) {
				t.Fatalf("replies %q, want %q", got, want)
			}
			if len(work.merged) != 0 || len(work.pushed) != 0 {
				t.Errorf("merged %v, pushed %v", work.merged, work.pushed)
			}
		})
	}
}

// A person's pull request linked to a ticket runs in the ticket's context: the report on the ticket,
// a pointer on the pull request, and the ticket's budget (AC-6).
func TestResolveConflictsOnAPersonsLinkedPullRequest(t *testing.T) {
	work := &fakeWork{merges: conflictIn("a.go")}
	e := newResolveEnv(t, "status/in-review", work)
	e.mem.Pulls[0].Author, e.mem.Pulls[0].Head = "alice", "docs/5-x"
	e.svc.Agents.Claude.TicketBudgetUSD = 1
	e.mem.AddComment(5, "ai-bot", "an earlier run\n"+usage.Format(usage.Record{Version: usage.Version, RunID: "1-c1", Agent: "implementer", Model: "m", Usage: usage.Usage{CostUSD: 2}, Outcome: usage.OK, Ticket: 5}))
	id := e.command(t, e.pr.Number, "")
	if r := e.report(t, id); !strings.Contains(r, "Ticket budget reached") {
		t.Errorf("report on the ticket:\n%s", r)
	}
	if got := e.replies(e.pr.Number, id); len(got) != 1 || !strings.Contains(got[0], "goes on [ticket #5]") {
		t.Errorf("replies on the pull request: %q", got)
	}
}

// On the ticket, the harness's ai/<n>-… pull request is brought up to date, whatever comes first in
// the list, and a person's linked pull request is left alone (AC-26).
func TestResolveConflictsOnATicketPicksTheHarnesssPullRequest(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{merges: []gitops.MergeResult{{Merged: true}}}
	e := newResolveEnv(t, "status/in-review", work)
	bots := e.mem.Pulls[0]
	person, err := e.mem.CreatePullRequest(ctx, forge.PullRequest{Head: "docs/5-y", Base: "main", Title: "y", Body: "Closes #5", Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	e.mem.Pulls[0], e.mem.Pulls[1] = person, bots // the person's is listed first
	e.command(t, 5, "")
	if fmt.Sprint(work.pushed) != "[ai/5-x]" {
		t.Errorf("pushed %v, want the harness's ai/5-x only", work.pushed)
	}
}

// A refusal for a fork and a run on a pull request of its own are logged with the pull request (AC-23).
func TestResolveConflictsOnAPullRequestLogsIt(t *testing.T) {
	var buf bytes.Buffer
	e := newResolveEnv(t, "status/in-review", &fakeWork{merges: []gitops.MergeResult{{}}})
	e.svc.Log = slog.New(slog.NewTextHandler(&buf, nil))
	pull := e.ownPull(t)
	fork := e.mem.AddForkPullRequest(forge.PullRequest{Head: "docs/z", Base: "main", Title: "z", Author: "someone"}, "someone/r")
	e.command(t, pull, "")
	e.command(t, fork.Number, "")
	for _, want := range []string{
		`msg=resolve-conflicts pull=901 branch=docs/x base=main conflicts=[] outcome="up to date"`,
		"msg=\"refused /ai resolve-conflicts\" issue=902 author=dev reason=\"The branch `docs/z` of pull request #902 is in the fork `someone/r`",
		"pull=902",
	} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("log misses %q:\n%s", want, buf.String())
		}
	}
}

// A lost job on a pull request of its own: the sweep says to post the command again and takes
// ai/working off the pull request (AC-18).
func TestASweptResolveConflictsOnAPullRequestOfItsOwn(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}}
	e := newResolveEnv(t, "status/in-review", work)
	pull := e.ownPull(t)
	var swept string
	var labels forge.Issue
	e.hooked(func() {
		if n, err := sweepStale(ctx, e.mem, "ai-bot", time.Now().Add(1000*time.Hour), 70*time.Minute, nil); err != nil || n != 1 {
			t.Fatalf("SweepStale = %d, %v", n, err)
		}
		for _, c := range e.mem.Comments[pull] {
			if strings.Contains(c, "never reported") {
				swept = c
			}
		}
		labels = e.issue(t, pull)
	}, agent.Result{Text: resolution})
	e.command(t, pull, "")
	if !strings.Contains(swept, "Post the command again to retry.") || strings.Contains(swept, "/ai retry") {
		t.Errorf("swept claim:\n%s", swept)
	}
	if labels.HasLabel(labelWorking) {
		t.Errorf("labels after the sweep %v", labels.Labels)
	}
	if len(work.pushed) != 0 {
		t.Errorf("a lost run pushed %v", work.pushed)
	}
}
