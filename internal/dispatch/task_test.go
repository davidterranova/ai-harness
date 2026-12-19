package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"unicode/utf8"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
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

// AC-5, AC-6, AC-7, FR-3, FR-4, FR-5: a task over the limit is cut in the order of the ranks (A-1),
// whatever the order of its sections, each part down to nothing before the next; a note at the top
// names what was cut or left out, the fixed sections stay whole, and the result is within the limit.
func TestFitCutsInTheOrderOfTheRanks(t *testing.T) {
	instructions := "Do it.\n"
	answer := "\n## Answer\n\n" + strings.Repeat("A", 500) + "\n"
	merge := "\n## Merge conflicts\n\nIn `a.go`.\n"
	tk := task{
		fixed(instructionsPart, "", instructions),
		clipped(ticketBodyPart, rankTicketBody, "## Ticket\n\n", strings.Repeat("b", 2000), noLimit, "\n"),
		threadOf(discussionPart, rankDiscussion, "\n## Discussion\n\n", []string{strings.Repeat("x", 1000), strings.Repeat("y", 1000), strings.Repeat("z", 1000)}, 1000, noLimit, "\n"),
		fixed(answerPart, answerShorten, answer),
		clipped(designPart, rankDesign, "\n### Design\n\n", strings.Repeat("D", 2000), noLimit, "\n"),
		fixed(mergePart, "", merge),
	}
	full := len(tk.String())
	tests := []struct {
		name     string
		limit    int
		wantNote string
		gone     []string // text the cut must have removed
		kept     []string // text the cut must have kept
		wantErr  bool
	}{
		{name: "the discussion is cut first", limit: full - 500,
			wantNote: "(cut: the discussion)", gone: []string{strings.Repeat("x", 1000)},
			kept: []string{strings.Repeat("z", 1000), strings.Repeat("D", 2000), strings.Repeat("b", 2000)}},
		{name: "then left out, and the design is cut", limit: full - 3500,
			wantNote: "(cut: the technical design; left out: the discussion)", gone: []string{strings.Repeat("z", 1000), strings.Repeat("D", 2000)},
			kept: []string{"Left out to fit the task: the discussion.", strings.Repeat("b", 2000)}},
		{name: "the ticket body comes last", limit: full - 6000,
			wantNote: "(cut: the ticket's description; left out: the discussion, the technical design)", gone: []string{strings.Repeat("b", 2000)},
			kept: []string{"Left out to fit the task: the technical design.", "## Ticket\n\n" + strings.Repeat("b", 100)}},
		{name: "too large once every part is left out", limit: full - 7000, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text, cut, err := tk.fit(tt.limit)
			if tt.wantErr {
				var big *taskTooLargeError
				if !errors.As(err, &big) || big.part != answerPart || big.shorten != answerShorten || big.size != full {
					t.Fatalf("fit error = %#v, want the answer, the largest fixed section", err)
				}
				return
			}
			if err != nil || !cut {
				t.Fatalf("fit = cut %t, %v", cut, err)
			}
			if len(text) > tt.limit {
				t.Errorf("the task is %d bytes, over the limit of %d", len(text), tt.limit)
			}
			if !strings.HasPrefix(text, "_Note: this task was shortened to fit the limit of") || !strings.Contains(text, tt.wantNote) {
				t.Errorf("the note does not say %q:\n%.300s", tt.wantNote, text)
			}
			for _, w := range append([]string{instructions, answer, merge}, tt.kept...) {
				if !strings.Contains(text, w) {
					t.Errorf("the task lost %.60q", w)
				}
			}
			for _, w := range tt.gone {
				if strings.Contains(text, w) {
					t.Errorf("the task still holds %.60q", w)
				}
			}
		})
	}
}

// AC-19, EC-7: a cut whose byte limit falls inside a multi-byte character keeps to the boundary before
// it.
func TestFitKeepsToRuneBoundaries(t *testing.T) {
	tk := task{
		fixed(instructionsPart, "", "Do it.\n"),
		clipped(ticketBodyPart, rankTicketBody, "", strings.Repeat("é", 1000), noLimit, "\n"),
		threadOf(discussionPart, rankDiscussion, "\n## Discussion\n\n", []string{strings.Repeat("ü", 600)}, 1001, noLimit, "\n"),
	}
	for limit := 900; limit < 1000; limit++ {
		text, cut, err := tk.fit(limit)
		if err != nil || !cut {
			t.Fatalf("fit(%d) = cut %t, %v", limit, cut, err)
		}
		if !utf8.ValidString(text) || len(text) > limit {
			t.Fatalf("fit(%d) = %d bytes, valid UTF-8 %t", limit, len(text), utf8.ValidString(text))
		}
	}
	// The discussion's only entry, cut to its per-entry limit inside a character, is valid too.
	if s := tk.String(); !utf8.ValidString(s) {
		t.Fatal("String() is not valid UTF-8")
	}
}

// AC-4, AC-5, AC-6, AC-7, AC-8, EC-2: an implementer round over the limit because of its discussion
// and its review feedback is cut to fit, in the order of A-1, and starts: the discussion is left out,
// the oldest reviews go, the answer, the instructions and the description stay whole, and a warning is
// logged.
func TestAnImplementerRoundOverTheLimitIsCutToFit(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "NEEDS_INPUT: Which table?"},
		{Text: "COMMIT: build: add the table (#4)\n\nAdds it."},
	}}
	mem, svc, _ := reviewSetup(t, runner)
	if err := mem.EditIssueBody(ctx, 4, "Ticket.\n"+strings.Repeat("b", 70000)); err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		mem.AddComment(4, "dev", fmt.Sprintf("comment %02d %s", i, strings.Repeat("c", 12000)))
	}
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	answer := "Use the table. " + strings.Repeat("a", 60000)
	mem.AddComment(4, "dev", answer)
	is, _ := mem.GetIssue(ctx, 4)
	description := strings.Repeat("d", 40000)
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: BranchName(4, is.Title), Base: "main", Title: "Add the table", Body: "Closes #4\n\n" + description})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 12 {
		if err := mem.CreateReview(ctx, pr.Number, forge.ReviewComment, fmt.Sprintf("review %02d %s", i, strings.Repeat("r", 15000))); err != nil {
			t.Fatal(err)
		}
	}
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))

	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if len(runner.tasks) != 2 {
		t.Fatalf("the runner ran %d times, want 2", len(runner.tasks))
	}
	got := runner.tasks[1]
	if len(got) > taskLimit {
		t.Errorf("the task is %d bytes, over the limit of %d", len(got), taskLimit)
	}
	if note := "(cut: the review feedback; left out: the discussion)"; !strings.HasPrefix(got, "_Note: this task was shortened to fit the limit of 256000 bytes") || !strings.Contains(got, note) {
		t.Errorf("the note does not say %q:\n%.300s", note, got)
	}
	for _, w := range []string{"Implement issue #4 of the repository", "## Answer to your question, from @dev\n\n" + answer + "\n",
		"Closes #4\n\n" + strings.Repeat("d", descriptionLimit-len("Closes #4\n\n")) + " …", "followed by the whole new description",
		"Ticket.\n" + strings.Repeat("b", ticketBodyLimit-len("Ticket.\n")) + " …", "review 11 ", "Left out to fit the task: the discussion."} {
		if !strings.Contains(got, w) {
			t.Errorf("the task lost %.60q", w)
		}
	}
	wantNot(t, got, "review 00 ", "comment 09 ")
	if l := logs.String(); !strings.Contains(l, `level=WARN msg="task cut to fit" issue=4 agent=implementer size=`) || !strings.Contains(l, "limit=256000") {
		t.Errorf("no warning of the cut in the log:\n%s", l)
	}
}

// AC-6, FR-5: an implementer round over the limit because of its answer is cut to fit, and what is
// never cut stays whole: the binding decisions while the design text is cut, the merge section of a
// merge with conflicts, and the note on a kept CI change at the next attempt.
func TestAnImplementerRoundCutToFitKeepsItsFixedParts(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "NEEDS_INPUT: Which table?"},
		{Text: "COMMIT: build: add the table (#4)\n\nAdds it."},
		{Text: "COMMIT: build: add the table (#4)\n\nFixes the check."},
	}}
	work := &fakeWork{}
	failed := false
	checks := func(context.Context, string, string) (string, error) {
		if !failed { // the round's first attempt fails its check, so the next attempt is told of its CI change
			failed = true
			return "lint failed", errors.New("exit status 1")
		}
		return "ok", nil
	}
	mem, svc := workSetup(t, runner, work, checks)
	design := "### Agreed decisions\n\n- **TD-1** Keep the table in memory.\n\n### Architecture\n\n" + strings.Repeat("D", 40000)
	if err := mem.EditIssueBody(ctx, 4, "Ticket.\n"+strings.Repeat("b", 70000)+"\n\n"+renderDesign(design)); err != nil {
		t.Fatal(err)
	}
	for i := range 6 {
		mem.AddComment(4, "dev", fmt.Sprintf("comment %02d %s", i, strings.Repeat("c", 12000)))
	}
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	answer := "Use the table. " + strings.Repeat("a", 180000)
	mem.AddComment(4, "dev", answer)
	work.resumed = true
	work.merge = gitops.MergeResult{Conflicts: []string{"store.go"}}
	work.changed = [][]string{{".github/workflows/ci.yaml", "store.go"}, {"store.go"}}
	work.calls = 0
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))

	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if len(runner.tasks) != 3 {
		t.Fatalf("the runner ran %d times, want 3", len(runner.tasks))
	}
	got := runner.tasks[1]
	if len(got) > taskLimit {
		t.Errorf("the task is %d bytes, over the limit of %d", len(got), taskLimit)
	}
	if note := "(cut: the technical design; left out: the discussion)"; !strings.Contains(got, note) {
		t.Errorf("the note does not say %q:\n%.300s", note, got)
	}
	decisions := "\n## Technical design\n\nBinding decisions (agreed, so binding; a departure from one needs a question first):\n\n- **TD-1** Keep the table in memory.\n\nOptions under discussion (O-n) are not binding.\n"
	merge := mergeTask(work.base, work.merge)
	if !strings.Contains(merge, "## Merge conflicts") {
		t.Fatalf("the merge section has no conflicts: %q", merge)
	}
	for _, w := range []string{"Implement issue #4 of the repository", answer, decisions, merge, "\n### Design\n\n### Agreed decisions"} {
		if !strings.Contains(got, w) {
			t.Errorf("the task lost %.80q", w)
		}
	}
	wantNot(t, got, strings.Repeat("D", 30000))
	if !strings.Contains(logs.String(), `msg="task cut to fit" issue=4 agent=implementer`) {
		t.Errorf("no warning of the cut in the log:\n%s", logs.String())
	}
	if kept := "Note: the engine took your changes to `.github/workflows/ci.yaml` out of the working tree"; !strings.Contains(runner.tasks[2], kept) {
		t.Errorf("the next attempt is not told about its CI change:\n%.300s", runner.tasks[2])
	}
}

// FR-5: the note on the kept CI changes, added to the task at each attempt, is never cut: the parts
// that can be are cut or left out first, and a task still too large names its largest fixed part.
func TestTheNoteOnKeptCIChangesIsNeverCut(t *testing.T) {
	r := &stateRun{ci: ciChanges{".github/workflows/ci.yaml": "diff --git a/.github/workflows/ci.yaml\n"}}
	kept := r.ciKept()
	tk := r.withCIKept(task{
		fixed(instructionsPart, "", "Do it.\n"),
		threadOf(discussionPart, rankDiscussion, "\n## Discussion\n\n", []string{strings.Repeat("x", 1000), strings.Repeat("y", 1000)}, 1000, noLimit, "\n"),
		clipped(ticketBodyPart, rankTicketBody, "## Ticket\n\n", strings.Repeat("b", 1000), noLimit, "\n"),
	})
	full := len(tk.String())
	text, cut, err := tk.fit(full - 1500)
	if err != nil || !cut {
		t.Fatalf("fit = cut %t, %v", cut, err)
	}
	if !strings.Contains(text, kept) || !strings.Contains(text, "left out: the discussion") {
		t.Errorf("the cut task lost the note on the kept CI changes, or kept the discussion:\n%s", text)
	}
	var big *taskTooLargeError
	if _, _, err := tk.fit(len(kept) - 1); !errors.As(err, &big) || big.part != ciKeptPart {
		t.Errorf("fit error = %#v, want the note on the kept CI changes, the largest fixed part", err)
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

// AC-9, AC-10, AC-11, EC-3, FR-9, FR-10, FR-12: an answer over the task limit keeps the state's agent
// from starting: the runner is not called, the ticket gets ai/failed, and the comment names the
// answer, says a retry fails the same way until it is shortened, and how to start again.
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
	for _, w := range []string{"the task is too large", "its task is too large", "A retry fails the same way until the answer to the agent's question is shortened",
		"To do so, edit your answer to the agent's question, then comment `/ai retry` to run the agent again."} {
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

// FR-3, FR-4, FR-5, NFR-5: `/ai ask` with a 200 000-byte question, a long body and a long thread
// runs with a task within the limit: the question is whole, and the thread is left out before the
// body is cut.
func TestAnAskOverTheLimitIsCutToFit(t *testing.T) {
	ctx := context.Background()
	runner := &fakeRunner{res: agent.Result{Text: "Because."}}
	mem, svc := setup(t, runner)
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	body := "Ticket.\n" + strings.Repeat("b", 70000)
	if err := mem.EditIssueBody(ctx, 7, body); err != nil {
		t.Fatal(err)
	}
	for i := range 6 {
		mem.AddComment(7, "dev", fmt.Sprintf("comment %02d %s", i, strings.Repeat("c", 12000)))
	}
	question := strings.Repeat("why ", 50000)
	mem.AddComment(7, "dev", "/ai ask "+question+"?")
	if _, err := svc.HandleIssue(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("the runner ran %d times, want 1", len(runner.calls))
	}
	got := runner.calls[0].Task
	if len(got) > taskLimit {
		t.Errorf("the task is %d bytes, over the limit of %d", len(got), taskLimit)
	}
	if note := "(cut: the ticket's description; left out: the earlier comments)"; !strings.HasPrefix(got, "_Note: this task was shortened to fit the limit of 256000 bytes") || !strings.Contains(got, note) {
		t.Errorf("the note does not say %q:\n%.300s", note, got)
	}
	for _, w := range []string{"You are answering a question asked on issue #7", "\n## Question from @dev\n\n" + question + "?\n",
		"## Issue #7: ", "Ticket.\nbbb", "Left out to fit the task: the earlier comments."} {
		if !strings.Contains(got, w) {
			t.Errorf("the task lost %.60q", w)
		}
	}
	wantNot(t, got, "comment 05 ", strings.Repeat("b", 60000))
	if l := logs.String(); !strings.Contains(l, `level=WARN msg="task cut to fit" issue=7 agent=assistant`) {
		t.Errorf("no warning of the cut in the log:\n%s", l)
	}
	if reply := mem.Comments[7][len(mem.Comments[7])-1]; !strings.Contains(reply, "Because.") {
		t.Errorf("the answer is not posted:\n%.300s", reply)
	}
}

// FR-3, FR-4, FR-5, TD-4: the tasks of `/ai ask` on a pull request and on a line are cut in the order
// of A-1, the line's thread with the discussions; the question and the diff hunk are never cut, and a
// task too large once all else is cut names the question.
func TestTheTasksOfAskOnAPullRequestAreCutInTheOrderOfA1(t *testing.T) {
	long := func(prefix string, n int) []string {
		var out []string
		for i := range n {
			out = append(out, fmt.Sprintf("%s %02d %s", prefix, i, strings.Repeat("c", commentLimit)))
		}
		return out
	}
	var discussion, conversation []forge.Comment
	for i, e := range long("ticket", 6) {
		discussion = append(discussion, forge.Comment{ID: int64(i + 1), Author: "dev", Body: e})
	}
	for i, e := range long("pr", 6) {
		conversation = append(conversation, forge.Comment{ID: int64(i + 1), Author: "dev", Body: e})
	}
	pa := pullAsk{
		PR:         forge.PullRequest{Number: 9, Title: "T", Head: "ai/7-t", Base: "main", Body: "Closes #7\n\n" + strings.Repeat("d", 10000)},
		Ticket:     forge.Issue{Number: 7, Title: "t", Body: "Ticket.\n" + strings.Repeat("b", 70000)},
		Discussion: discussion,
		CodeReady:  true,
	}
	question := strings.Repeat("why ", 50000)
	line := forge.LineComment{Path: "a.go", Line: 5, DiffHunk: strings.Repeat("h", commentLimit+500)}
	lineCmd := Command{CommentID: 99, Author: "dev", Args: question, Line: &line}
	tests := []struct {
		name  string
		task  task
		limit int
		note  string
		want  []string
		gone  []string
	}{
		{
			name: "a pull request", task: AskPullTask("o/r", pa, conversation, Command{CommentID: 99, Author: "dev", Args: question}), limit: taskLimit,
			note: "(cut: the linked ticket's description; left out: the description of the pull request, the discussion of the linked ticket, the earlier comments)",
			want: []string{"## Pull request #9: T", "## Linked ticket #7: t\n\nTicket.\nbbb", "Left out to fit the task: the discussion of the linked ticket."},
			gone: []string{"ticket 05 ", "pr 05 ", "Closes #7"},
		},
		{
			name: "a line", task: AskLineTask("o/r", pa, lineCmd, long("**dev**: line", 6)), limit: taskLimit,
			note: "(cut: the linked ticket's description; left out: the description of the pull request, the discussion of the linked ticket, the earlier comments of the line's thread)",
			want: []string{commentedLine(line), "Left out to fit the task: the earlier comments of the line's thread."},
			gone: []string{"ticket 05 ", "line 05 ", "Closes #7"},
		},
		{
			name: "a line with less to cut", task: AskLineTask("o/r", pa, lineCmd, long("**dev**: line", 6)), limit: taskLimit + 70000,
			note: "(left out: the discussion of the linked ticket)",
			want: []string{commentedLine(line), "Closes #7", "Ticket.\n" + strings.Repeat("b", ticketBodyLimit-len("Ticket.\n")) + " …", "line 05 "},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, cut, err := tt.task.fit(tt.limit)
			if err != nil || !cut {
				t.Fatalf("fit = cut %t, %v", cut, err)
			}
			if len(got) > tt.limit {
				t.Errorf("the task is %d bytes, over the limit of %d", len(got), tt.limit)
			}
			if !strings.Contains(got, tt.note) {
				t.Errorf("the note does not say %q:\n%.400s", tt.note, got)
			}
			for _, w := range append(tt.want, "\n## Question from @dev\n\n"+question+"\n") {
				if !strings.Contains(got, w) {
					t.Errorf("the task lost %.60q", w)
				}
			}
			wantNot(t, got, tt.gone...)
		})
	}

	var big *taskTooLargeError
	if _, _, err := AskLineTask("o/r", pa, lineCmd, nil).fit(len(question)); !errors.As(err, &big) || big.part != questionPart || big.shorten != questionShorten {
		t.Errorf("fit error = %#v, want the question, the largest fixed part", err)
	}
}
