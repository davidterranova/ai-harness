package dispatch

import (
	"context"
	"errors"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// FR-2, FR-6: a task of fixed sections fits whole under the limit, byte for byte as String(), and is
// a *taskTooLargeError naming its largest section over it.
func TestFitOfFixedSections(t *testing.T) {
	tk := task{
		fixed("the instructions", "", "Implement #4.\n"),
		fixed("the answer", "edit your answer comment", "\n## Answer\n\n"+strings.Repeat("a", 60)),
		fixed("the note", "", "\n\nNote."),
	}
	size := len(tk.String())
	tests := []struct {
		name    string
		limit   int
		wantErr *taskTooLargeError
	}{
		{name: "well under the limit", limit: 1000},
		{name: "exactly at the limit", limit: size},
		{name: "one byte over", limit: size - 1, wantErr: &taskTooLargeError{part: "the answer", shorten: "edit your answer comment", size: size, limit: size - 1}},
		{name: "the limit is smaller than any section", limit: 1, wantErr: &taskTooLargeError{part: "the answer", shorten: "edit your answer comment", size: size, limit: 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text, cut, err := tk.fit(tt.limit)
			if cut {
				t.Errorf("cut = true, but a fixed section is never cut")
			}
			if tt.wantErr == nil {
				if err != nil || text != tk.String() {
					t.Fatalf("fit = %q, %v; want String() %q", text, err, tk.String())
				}
				return
			}
			var big *taskTooLargeError
			if !errors.As(err, &big) || *big != *tt.wantErr {
				t.Fatalf("fit error = %#v, want %#v", err, tt.wantErr)
			}
			if text != "" {
				t.Errorf("fit returned text with its error: %q", text)
			}
			if !agent.CannotStart(err) || !errors.Is(err, agent.ErrCannotStart) {
				t.Errorf("a task over the limit must be an agent that cannot start: %v", err)
			}
		})
	}
}

func TestTaskAndLeavesTheTaskAsItIs(t *testing.T) {
	base := make(task, 1, 4) // room to append in place: and must not use it
	base[0] = fixed("a", "", "A")
	one := base.and(fixed("b", "", "B"))
	two := base.and(fixed("c", "", "C"))
	if got := base.String() + one.String() + two.String(); got != "AABAC" {
		t.Fatalf("got %q, want %q", got, "AABAC")
	}
}

// FR-10: the advice for a task over the limit names its largest part, says a retry fails the same
// way until it is shortened, and says how: by a person, or by the maintainers when no person can.
func TestCannotStartAdviceForATaskTooLarge(t *testing.T) {
	tests := []struct {
		name    string
		err     error
		want    []string
		notWant []string
	}{
		{"a part a person shortens", &taskTooLargeError{part: "the answer", shorten: "edit your answer comment", size: 300000, limit: taskLimit},
			[]string{"its task is too large", "300000 bytes, over the limit of 256000", "A retry fails the same way until the answer is shortened", "To do so, edit your answer comment, then comment `/ai retry` to run the agent again."},
			[]string{"maintainers", "command line"}},
		{"a part the engine writes", &taskTooLargeError{part: followUpPart, size: 300000, limit: taskLimit},
			[]string{"its task is too large", "until the engine's follow-up is shortened", "report this to the harness maintainers", "comment `/ai retry` to run the agent again"},
			[]string{"command line"}},
		{"a command line too large", errE2BIG, honest, []string{"task is too large"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := cannotStartAdvice(tt.err, "comment `/ai retry`")
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("advice misses %q:\n%s", w, got)
				}
			}
			wantNot(t, got, tt.notWant...)
		})
	}
}

// AC-9, AC-10, EC-3, FR-9, FR-10, FR-12: an answer over the task limit keeps the state's agent from
// starting: the runner is not called, the ticket gets ai/failed, and the comment says why and how to
// start again.
func TestAStateRunWhoseTaskIsOverTheLimitDoesNotStart(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "NEEDS_INPUT: Should `make lint` install golangci-lint?"},
		{Text: implementerReport},
	}}
	mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"x.go"}}}, nil)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	mem.AddComment(4, "dev", strings.Repeat("y", taskLimit+1))
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if len(runner.tasks) != 1 {
		t.Fatalf("the runner ran %d times, want only the first round's run", len(runner.tasks))
	}
	if is, _ := mem.GetIssue(ctx, 4); !is.HasLabel("ai/failed") || is.HasLabel("ai/working") {
		t.Errorf("labels = %v", is.Labels)
	}
	c := lastComment(mem, 4)
	for _, w := range []string{"the task is too large", "its task is too large", "A retry fails the same way until " + ticketPart + " is shortened", ticketShorten, "comment `/ai retry` to run the agent again"} {
		if !strings.Contains(c, w) {
			t.Errorf("report misses %q:\n%s", w, c)
		}
	}
	wantNot(t, c, "Comment `/ai retry` to run it again.", "command line")
}

// FR-9, FR-10: `/ai ask` with a question over the task limit does not start the assistant, and says
// to shorten the question.
func TestAnAskWhoseTaskIsOverTheLimitDoesNotStart(t *testing.T) {
	ctx := context.Background()
	runner := &fakeRunner{}
	mem, svc := setup(t, runner)
	mem.AddComment(7, "dev", "/ai ask "+strings.Repeat("why ", taskLimit/4+1))
	if _, err := svc.HandleIssue(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("the runner ran %d times, want none", len(runner.calls))
	}
	reply := mem.Comments[7][1]
	for _, w := range []string{"could not answer", "its task is too large", "shorten your question, then post `/ai ask` again"} {
		if !strings.Contains(reply, w) {
			t.Errorf("reply misses %q:\n%s", w, reply)
		}
	}
	if is, _ := mem.GetIssue(ctx, 7); !is.HasLabel("ai/failed") {
		t.Errorf("labels = %v", is.Labels)
	}
}
