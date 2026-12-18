package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"syscall"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// errE2BIG is what a runner returns when exec refuses the command line (EC-5).
var errE2BIG = fmt.Errorf("run claude: fork/exec /usr/bin/claude: %w", syscall.E2BIG)

// honest are the parts of the advice for a run that cannot start (FR-10).
var honest = []string{"could not start", "A retry fails the same way until the cause is removed", "too large for the command line", "report this to the harness maintainers"}

func wantHonest(t *testing.T, comment string) {
	t.Helper()
	for _, w := range honest {
		if !strings.Contains(comment, w) {
			t.Errorf("comment misses %q:\n%s", w, comment)
		}
	}
}

func wantNot(t *testing.T, comment string, notWant ...string) {
	t.Helper()
	for _, w := range notWant {
		if strings.Contains(comment, w) {
			t.Errorf("comment holds %q:\n%s", w, comment)
		}
	}
}

// AC-12, AC-14, FR-12, NFR-5: a state run whose agent cannot start says so and sets ai/failed; any
// other failure still advises /ai retry.
func TestAStateRunThatCannotStartSaysARetryFailsTheSameWay(t *testing.T) {
	tests := []struct {
		name    string
		err     error
		want    []string
		notWant []string
	}{
		{"exec fails with E2BIG", errE2BIG, append(honest, "comment `/ai retry` to run the agent again", "[Run log](https://git/run/1)"),
			[]string{"Comment `/ai retry` to run it again."}},
		{"an argument over the limit", &agent.StartError{Reason: "argument 9 of the claude command line is 140000 bytes"}, honest,
			[]string{"Comment `/ai retry` to run it again."}},
		{"another failure", errors.New("agent implementer timed out after 40m0s"), []string{"timed out", "Comment `/ai retry` to run it again."},
			[]string{"could not start", "harness maintainers"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc := workSetup(t, funcRunner(func(context.Context) error { return tt.err }), &fakeWork{}, nil)
			var logs bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&logs, nil))

			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if is, _ := mem.GetIssue(ctx, 4); !is.HasLabel("ai/failed") || is.HasLabel("ai/working") {
				t.Errorf("labels = %v", is.Labels)
			}
			c := lastComment(mem, 4)
			for _, w := range tt.want {
				if !strings.Contains(c, w) {
					t.Errorf("report misses %q:\n%s", w, c)
				}
			}
			wantNot(t, c, tt.notWant...)
			if l := logs.String(); !strings.Contains(l, "level=ERROR") || !strings.Contains(l, "issue=4") || !strings.Contains(l, "agent=implementer") || !strings.Contains(l, "error=") {
				t.Errorf("no error log with issue, agent and error:\n%s", l)
			}
		})
	}
}

// AC-18, EC-6: each /ai retry with nothing changed fails the same way and posts one comment.
func TestARetryOfARunThatCannotStartFailsAgainWithOneComment(t *testing.T) {
	ctx := context.Background()
	calls := 0
	mem, svc := workSetup(t, funcRunner(func(context.Context) error { calls++; return errE2BIG }), &fakeWork{}, nil)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	for retry := 1; retry <= 2; retry++ {
		before := len(mem.Comments[4])
		mem.AddComment(4, "dev", "/ai retry")
		if _, err := svc.HandleIssue(ctx, 4); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RunState(ctx, 4); err != nil {
			t.Fatal(err)
		}
		if calls != retry+1 {
			t.Fatalf("retry %d: %d runs, want %d", retry, calls, retry+1)
		}
		var honestNew int
		for _, c := range mem.Comments[4][before+1:] {
			if strings.Contains(c, "A retry fails the same way") {
				honestNew++
			}
		}
		if honestNew != 1 {
			t.Errorf("retry %d: %d comments with the advice, want 1: %q", retry, honestNew, mem.Comments[4][before+1:])
		}
		wantHonest(t, lastComment(mem, 4))
		if is, _ := mem.GetIssue(ctx, 4); !is.HasLabel("ai/failed") {
			t.Errorf("retry %d: labels = %v", retry, is.Labels)
		}
	}
}

// AC-21, EC-9: a ticket in In Progress with ai/failed whose task is over 131 072 bytes runs the
// implementer on /ai retry: the task goes on stdin, so its size alone does not keep it from starting.
func TestARetryOfAFailedTicketWithALargeTaskRunsTheImplementer(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: implementerReport}}}
	mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"x.go"}}}, nil)
	body := "Ticket.\n\n" + renderDesign("### Agreed decisions\n- **TD-1** "+strings.Repeat("y", agent.MaxArgLen+1000))
	if err := mem.EditIssueBody(ctx, 4, body); err != nil {
		t.Fatal(err)
	}
	svc.setAgentLabel(ctx, 4, labelFailed)
	mem.AddComment(4, "dev", "/ai retry")
	if _, err := svc.HandleIssue(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if len(runner.tasks) != 1 || len(runner.tasks[0]) <= agent.MaxArgLen {
		t.Fatalf("runs %d, want the implementer's with a task over %d bytes", len(runner.tasks), agent.MaxArgLen)
	}
}

// FR-11: a run that cannot start keeps its commit on a kept branch, and says a retry fails the same
// way instead of advising /ai retry.
func TestAKeptRunThatCannotStartSaysARetryFailsTheSameWay(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{changed: [][]string{{"x.go"}}, pushErrs: []error{errMoved, nil}, remote: []gitops.MergeResult{{Conflicts: []string{"x.go"}}}}
	runner := &callHookRunner{
		scriptRunner: scriptRunner{replies: []agent.Result{{Text: "COMMIT: feat: x (#4)\n\nDoes x."}, {}}},
		on:           map[int]func() error{2: func() error { return errE2BIG }},
	}
	mem, svc := workSetup(t, runner, work, nil)
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if is, _ := mem.GetIssue(ctx, 4); !is.HasLabel("ai/failed") {
		t.Errorf("labels = %v", is.Labels)
	}
	c := lastComment(mem, 4)
	wantHonest(t, c)
	if !strings.Contains(c, "`"+keptAt+"`") {
		t.Errorf("report misses the kept branch:\n%s", c)
	}
	wantNot(t, c, "run the agent again from")
}

// AC-13, AC-14: `/ai ask` on a ticket and on a line carries the honest message when the agent cannot
// start, and still advises posting the command again otherwise.
func TestAnAskThatCannotStartSaysARetryFailsTheSameWay(t *testing.T) {
	tests := []struct {
		name    string
		err     error
		want    []string
		notWant []string
	}{
		{"cannot start", errE2BIG, append(honest, "post `/ai ask` again to run the agent again"), []string{"Post the command again to retry."}},
		{"another failure", errors.New("agent assistant timed out"), []string{"Post the command again to retry."}, []string{"could not start"}},
	}
	for _, tt := range tests {
		t.Run(tt.name+" on a ticket", func(t *testing.T) {
			ctx := context.Background()
			mem, svc := setup(t, &fakeRunner{err: tt.err})
			mem.AddComment(7, "dev", "/ai ask why?")
			if _, err := svc.HandleIssue(ctx, 7); err != nil {
				t.Fatal(err)
			}
			reply := mem.Comments[7][1]
			for _, w := range append(tt.want, "could not answer") {
				if !strings.Contains(reply, w) {
					t.Errorf("reply misses %q:\n%s", w, reply)
				}
			}
			wantNot(t, reply, tt.notWant...)
			if is, _ := mem.GetIssue(ctx, 7); !is.HasLabel("ai/failed") {
				t.Errorf("labels = %v", is.Labels)
			}
		})
		t.Run(tt.name+" on a line", func(t *testing.T) {
			mem, svc, pr := linePull(t, &fakeRunner{err: tt.err}, true)
			addLine(mem, pr, "dev", "/ai ask why?")
			handle(t, svc, pr)
			lines, _ := mem.ListLineComments(context.Background(), pr)
			if len(lines) != 2 {
				t.Fatalf("line comments = %+v", lines)
			}
			for _, w := range tt.want {
				if !strings.Contains(lines[1].Body, w) {
					t.Errorf("reply misses %q:\n%s", w, lines[1].Body)
				}
			}
			wantNot(t, lines[1].Body, tt.notWant...)
		})
	}
}

// AC-13, NFR-5: `/ai resolve-conflicts` carries the honest message, and logs the failure as an error,
// whether nothing was pushed or its merge is kept on a branch of its own.
func TestAResolveConflictsThatCannotStartSaysARetryFailsTheSameWay(t *testing.T) {
	tests := []struct {
		name    string
		work    *fakeWork
		runner  agent.Runner
		want    []string
		notWant []string
	}{
		{name: "nothing pushed", work: &fakeWork{merges: conflictIn("a.go")},
			runner:  funcRunner(func(context.Context) error { return errE2BIG }),
			want:    []string{"`ai/5-x` is as it was", "merge `main` into `ai/5-x` by hand"},
			notWant: []string{"<guidance>"}},
		{name: "the merge is kept", // the branch moves, and the agent cannot start to resolve what it gained
			work: &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}, pushErrs: []error{errMoved, nil}, remote: []gitops.MergeResult{{Conflicts: []string{"b.go"}}}},
			runner: &callHookRunner{
				scriptRunner: scriptRunner{replies: []agent.Result{{Text: resolution}, {}}},
				on:           map[int]func() error{2: func() error { return errE2BIG }},
			},
			want:    []string{"kept on the branch `ai/5-x-kept-abc123`", "Merge `ai/5-x-kept-abc123` into `ai/5-x` by hand.\n\n"},
			notWant: []string{"by hand, or post `/ai resolve-conflicts` again"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newResolveEnv(t, "status/in-review", tt.work)
			e.svc.Runner = tt.runner
			var logs bytes.Buffer
			e.svc.Log = slog.New(slog.NewTextHandler(&logs, nil))

			report := nextactions.Strip(e.report(t, e.command(t, 5, "")))
			wantHonest(t, report)
			for _, w := range append(tt.want, "`/ai resolve-conflicts` failed:**", "post `/ai resolve-conflicts` again to run the agent again") {
				if !strings.Contains(report, w) {
					t.Errorf("report misses %q:\n%s", w, report)
				}
			}
			wantNot(t, report, append(tt.notWant, "/ai retry")...)
			if l := logs.String(); !strings.Contains(l, "level=ERROR") || !strings.Contains(l, "agent cannot start") || !strings.Contains(l, "issue=5") || !strings.Contains(l, "agent=implementer") || !strings.Contains(l, "error=") {
				t.Errorf("no error log with issue, agent and error:\n%s", l)
			}
		})
	}
}
