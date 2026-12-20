package dispatch

import (
	"context"
	"errors"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

const hunk = "@@ -10,3 +10,4 @@\n func a() {}\n+func b() {}"

// linePull sets up ticket 7 and an open pull request on it; threads tells whether the forge takes
// replies in a line's thread (GitHub) or not (Gitea).
func linePull(t *testing.T, runner agent.Runner, threads bool) (*forge.Memory, *Service, int64) {
	t.Helper()
	mem, svc := setup(t, runner)
	svc.Work = &fakeWork{resumed: true}
	mem.ThreadReplies = threads
	pr, err := mem.CreatePullRequest(context.Background(), forge.PullRequest{Head: "ai/7-thing", Base: "main", Title: "Add the thing", Body: "Adds the thing."})
	if err != nil {
		t.Fatal(err)
	}
	return mem, svc, pr.Number
}

func addLine(mem *forge.Memory, pr int64, author, body string) forge.LineComment {
	return mem.AddLineComment(pr, forge.LineComment{Author: author, Body: body, Path: "internal/x.go", Line: 12, DiffHunk: hunk, URL: "https://git/pulls/line"})
}

func handle(t *testing.T, svc *Service, pr int64) int {
	t.Helper()
	n, err := svc.HandleIssue(context.Background(), pr)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPendingLines(t *testing.T) {
	lines := []forge.LineComment{
		{ID: 1, Author: "dev", Body: "/ai ask one"},
		{ID: 2, Author: "dev", Body: "no command here"},
		{ID: 3, Author: "ai-bot", Body: "/ai ask from the bot"},
		{ID: 4, Author: "dev", Body: "/ai ask answered in the thread"},
		{ID: 5, Author: "ai-bot", Body: "answer " + LineMarker(4)},
		{ID: 6, Author: "dev", Body: "/ai ask answered in the conversation"},
		{ID: 7, Author: "dev", Body: "/ai ask the conversation's marker is not its marker"},
		{ID: 8, Author: "dev", Body: "quoting " + LineMarker(1)}, // a human copying a marker does not count
	}
	conversation := []forge.Comment{
		{ID: 1, Author: "ai-bot", Body: "answer " + LineMarker(6)},
		{ID: 7, Author: "ai-bot", Body: "answer to the conversation's comment 7 " + Marker(7)},
	}
	var got []int64
	for _, c := range PendingLines(lines, conversation, "ai-bot") {
		got = append(got, c.CommentID)
		if c.Line == nil || c.Line.ID != c.CommentID {
			t.Errorf("command %d: line = %+v", c.CommentID, c.Line)
		}
	}
	if want := []int64{1, 7}; !equalIDs(got, want) {
		t.Errorf("pending line commands = %v, want %v", got, want)
	}
}

func equalIDs(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestAskInALineCommentIsAnsweredInTheThread(t *testing.T) {
	runner := &fakeRunner{res: agent.Result{Text: "Because b is new.", Turns: 2}}
	mem, svc, pr := linePull(t, runner, true)
	mem.AddComment(7, "dev", "The implementer's report: added b.")
	root := addLine(mem, pr, "dev", "/ai ask why b?")

	if n := handle(t, svc, pr); n != 1 {
		t.Fatalf("answered %d, want 1", n)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("runner calls = %d, want 1", len(runner.calls))
	}
	task := runner.calls[0].Task
	for _, want := range []string{
		"line comment on the diff of pull request #900", "Add the thing", "git diff origin/main...HEAD",
		"Linked ticket #7", "added b.", "`internal/x.go` line 12", "func b() {}", "why b?",
	} {
		if !strings.Contains(task, want) {
			t.Errorf("task misses %q:\n%s", want, task)
		}
	}
	lines, _ := mem.ListLineComments(context.Background(), pr)
	if len(lines) != 2 || lines[1].Author != "ai-bot" || lines[1].ThreadID != root.ThreadID {
		t.Fatalf("line comments = %+v, want the answer in the thread of %d", lines, root.ID)
	}
	for _, want := range []string{"Because b is new.", "assistant · claude-sonnet-5-5 · delegation off (no rank) · 2 turns", "https://git/run/1", LineMarker(root.ID)} {
		if !strings.Contains(lines[1].Body, want) {
			t.Errorf("answer %q misses %q", lines[1].Body, want)
		}
	}
	if len(mem.Comments[pr]) != 0 {
		t.Errorf("the conversation got %q, want nothing", mem.Comments[pr])
	}
	if n := handle(t, svc, pr); n != 0 || len(runner.calls) != 1 {
		t.Errorf("second run answered %d with %d agent runs, want it left alone", n, len(runner.calls))
	}
}

func TestAskInALineCommentFallsBackToTheConversation(t *testing.T) {
	runner := &fakeRunner{res: agent.Result{Text: "Because b is new."}}
	mem, svc, pr := linePull(t, runner, false)
	root := addLine(mem, pr, "dev", "/ai ask why b?")

	if n := handle(t, svc, pr); n != 1 {
		t.Fatalf("answered %d, want 1", n)
	}
	if lines, _ := mem.ListLineComments(context.Background(), pr); len(lines) != 1 {
		t.Fatalf("line comments = %+v, want only the question", lines)
	}
	if len(mem.Comments[pr]) != 1 {
		t.Fatalf("conversation = %q, want the answer", mem.Comments[pr])
	}
	for _, want := range []string{"On `internal/x.go` line 12", "[line comment](https://git/pulls/line)", "Because b is new.", LineMarker(root.ID)} {
		if !strings.Contains(mem.Comments[pr][0], want) {
			t.Errorf("answer %q misses %q", mem.Comments[pr][0], want)
		}
	}
	if n := handle(t, svc, pr); n != 0 || len(runner.calls) != 1 {
		t.Errorf("second run answered %d with %d agent runs, want it left alone", n, len(runner.calls))
	}
}

func TestAFollowUpInTheThreadSeesTheEarlierQuestionsAndAnswers(t *testing.T) {
	for _, threads := range []bool{true, false} {
		name := "conversation"
		if threads {
			name = "thread"
		}
		t.Run(name, func(t *testing.T) {
			runner := &fakeRunner{res: agent.Result{Text: "Because b is new."}}
			mem, svc, pr := linePull(t, runner, threads)
			root := addLine(mem, pr, "dev", "/ai ask why b?")
			handle(t, svc, pr)
			mem.AddLineComment(pr, forge.LineComment{Author: "dev", Body: "a human aside", Path: "internal/x.go", Line: 12, ThreadID: root.ThreadID})
			mem.AddLineComment(pr, forge.LineComment{Author: "dev", Body: "/ai ask and c?", Path: "internal/x.go", Line: 12, DiffHunk: hunk, ThreadID: root.ThreadID})
			// Another thread, which the follow-up must not see.
			mem.AddLineComment(pr, forge.LineComment{Author: "dev", Body: "unrelated thread", Path: "internal/y.go", Line: 3})

			if n := handle(t, svc, pr); n != 1 {
				t.Fatalf("answered %d, want 1", n)
			}
			task := runner.calls[1].Task
			for _, want := range []string{"Earlier comments of this thread", "/ai ask why b?", "Because b is new.", "a human aside", "and c?"} {
				if !strings.Contains(task, want) {
					t.Errorf("task misses %q:\n%s", want, task)
				}
			}
			if strings.Contains(task, "unrelated thread") || strings.Contains(task, "ai-harness:reply-to") {
				t.Errorf("task holds another thread or a marker:\n%s", task)
			}
		})
	}
}

func TestLineAndConversationCommentsWithTheSameIDAreSeparate(t *testing.T) {
	runner := &fakeRunner{res: agent.Result{Text: "ok"}}
	mem, svc, pr := linePull(t, runner, true)
	mem.AddComment(pr, "dev", "/ai ask in the conversation") // id 900001
	mem.AddLineComment(pr, forge.LineComment{ID: pr*1000 + 1, Author: "dev", Body: "/ai ask on a line", Path: "internal/x.go", Line: 12})

	// Answering the conversation's command leaves the line's pending, and the other way round.
	mem.AddComment(pr, mem.Bot, "answer "+Marker(pr*1000+1))
	comments, _ := mem.ListComments(context.Background(), pr)
	lines, _ := mem.ListLineComments(context.Background(), pr)
	if comments[0].ID != lines[0].ID {
		t.Fatalf("setup: ids %d and %d differ", comments[0].ID, lines[0].ID)
	}
	if got := PendingLines(lines, comments, mem.Bot); len(got) != 1 {
		t.Fatalf("the reply to the conversation's command hides the line's: %+v", got)
	}
	if n := handle(t, svc, pr); n != 1 || len(runner.calls) != 1 || !strings.Contains(runner.calls[0].Task, "on a line") {
		t.Fatalf("answered %d, runner calls %d, want the line command answered alone", n, len(runner.calls))
	}
}

func TestACommandInTheConversationAndOneOnALineAreBothAnswered(t *testing.T) {
	runner := &fakeRunner{res: agent.Result{Text: "ok"}}
	mem, svc, pr := linePull(t, runner, true)
	mem.AddComment(pr, "dev", "/ai ask in the conversation")
	addLine(mem, pr, "dev", "/ai ask on a line")
	if n := handle(t, svc, pr); n != 2 || len(runner.calls) != 2 {
		t.Fatalf("answered %d with %d agent runs, want 2", n, len(runner.calls))
	}
	if !strings.Contains(runner.calls[0].Task, "in the conversation") || !strings.Contains(runner.calls[1].Task, "on a line") {
		t.Errorf("tasks out of order: %q", []string{runner.calls[0].Task, runner.calls[1].Task})
	}
}

func TestOtherCommandsAndSpecialCasesInALineComment(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		paused  bool
		merged  bool
		want    string
		noReply bool
	}{
		{name: "another verb", body: "/ai fix rename it", want: "Only `/ai ask <question>` works in a line comment. Write `/ai fix` in the pull request's conversation"},
		{name: "start", body: "/ai start", want: "Write `/ai start` in the pull request's conversation"},
		{name: "an unknown verb", body: "/ai deploy", want: "Only `/ai ask"},
		{name: "ask without a question", body: "/ai ask", want: "Ask a question after the command"},
		{name: "paused", body: "/ai ask why?", paused: true, want: "The harness is paused"},
		{name: "paused, another verb", body: "/ai fix x", paused: true, want: "The harness is paused"},
		{name: "merged", body: "/ai ask why?", merged: true, want: "open pull requests only"},
		{name: "a bad flag", body: "/ai ask --model nope why?", want: "nothing was done"},
		{name: "rounds", body: "/ai ask --rounds 2 why?", want: "only `/ai retry` takes `--rounds`"},
		{name: "rounds with an invalid value", body: "/ai ask --rounds two why?", want: "only `/ai retry` takes `--rounds`"},
		{name: "start (AC-6 of #428)", body: "/ai ask --start why?", want: "only `/ai approve` takes `--start`"},
		{name: "no command", body: "looks fine to me", noReply: true},
	}
	for _, tt := range tests {
		for _, threads := range []bool{true, false} {
			t.Run(tt.name, func(t *testing.T) {
				runner := &fakeRunner{res: agent.Result{Text: "ok"}}
				mem, svc, pr := linePull(t, runner, threads)
				svc.Paused = tt.paused
				if tt.merged {
					mem.Pulls[0].Open, mem.Pulls[0].Merged = false, true
				}
				addLine(mem, pr, "dev", tt.body)

				n := handle(t, svc, pr)

				if len(runner.calls) != 0 {
					t.Errorf("an agent ran: %q", runner.calls[0].Task)
				}
				lines, _ := mem.ListLineComments(context.Background(), pr)
				posted := append([]string(nil), mem.Comments[pr]...)
				for _, l := range lines[1:] {
					posted = append(posted, l.Body)
				}
				if tt.noReply {
					if n != 0 || len(posted) != 0 {
						t.Errorf("answered %d, posted %q, want nothing", n, posted)
					}
					return
				}
				if len(posted) != 1 || !strings.Contains(posted[0], tt.want) || !strings.Contains(posted[0], LineMarker(1)) {
					t.Errorf("posted %q, want one reply with %q and the line marker", posted, tt.want)
				}
				if threads && len(lines) != 2 || !threads && len(lines) != 1 {
					t.Errorf("line comments = %d with threads %t: the reply is in the wrong place", len(lines), threads)
				}
				if again := handle(t, svc, pr); again != 0 {
					t.Errorf("second run answered %d, want 0", again)
				}
			})
		}
	}
}

func TestLineCommandsOfBotsAndStrangersAreIgnored(t *testing.T) {
	runner := &fakeRunner{res: agent.Result{Text: "ok"}}
	mem, svc, pr := linePull(t, runner, true)
	addLine(mem, pr, mem.Bot, "/ai ask from the bot")
	addLine(mem, pr, "stranger", "/ai ask from a user without access")
	if n := handle(t, svc, pr); n != 0 || len(runner.calls) != 0 {
		t.Fatalf("answered %d with %d agent runs, want none", n, len(runner.calls))
	}
	if lines, _ := mem.ListLineComments(context.Background(), pr); len(lines) != 2 {
		t.Errorf("line comments = %+v, want no reply", lines)
	}
}

func TestLineCommandsCountTowardTheRunLimit(t *testing.T) {
	runner := &fakeRunner{res: agent.Result{Text: "ok"}}
	mem, svc, pr := linePull(t, runner, true)
	mem.AddComment(pr, "dev", "/ai ask in the conversation")
	for i := 0; i < MaxPerRun; i++ {
		addLine(mem, pr, "dev", "/ai fix on a line")
	}
	if n := handle(t, svc, pr); n != MaxPerRun {
		t.Fatalf("answered %d, want %d", n, MaxPerRun)
	}
	if lines, _ := mem.ListLineComments(context.Background(), pr); len(PendingLines(lines, nil, mem.Bot)) != 1 {
		t.Errorf("pending line commands = %d, want 1 left for the next run", len(PendingLines(lines, nil, mem.Bot)))
	}
	if n := handle(t, svc, pr); n != 1 {
		t.Errorf("second run answered %d, want 1", n)
	}
}

func TestAFailingThreadReplyLeavesTheCommandPending(t *testing.T) {
	runner := &fakeRunner{res: agent.Result{Text: "ok"}}
	mem, svc, pr := linePull(t, runner, true)
	addLine(mem, pr, "dev", "/ai ask why?")
	mem.ReplyErr = errors.New("HTTP 500")

	if _, err := svc.HandleIssue(context.Background(), pr); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("HandleIssue error = %v, want the reply's", err)
	}
	if len(runner.calls) != 0 {
		t.Error("the agent ran without a claim")
	}
	mem.ReplyErr = nil
	if n := handle(t, svc, pr); n != 1 {
		t.Errorf("next run answered %d, want the command still pending", n)
	}
}

// failingEdit refuses to edit a line comment.
type failingEdit struct{ *forge.Memory }

func (failingEdit) EditLineComment(context.Context, int64, string) error {
	return errors.New("HTTP 500")
}

func TestAFailingEditOfTheReplyLeavesTheCommandPending(t *testing.T) {
	runner := &fakeRunner{res: agent.Result{Text: "ok"}}
	mem, svc, pr := linePull(t, runner, true)
	addLine(mem, pr, "dev", "/ai ask why?")
	svc.T = failingEdit{mem}

	if _, err := svc.HandleIssue(context.Background(), pr); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("HandleIssue error = %v, want the edit's", err)
	}
	if lines, _ := mem.ListLineComments(context.Background(), pr); len(lines) != 1 {
		t.Fatalf("line comments = %+v, want the placeholder deleted", lines)
	}
	svc.T = mem
	if n := handle(t, svc, pr); n != 1 {
		t.Errorf("next run answered %d, want the command still pending", n)
	}
}

func TestAFailingAgentRunBecomesTheFailureReply(t *testing.T) {
	runner := &fakeRunner{err: errors.New("agent assistant timed out")}
	mem, svc, pr := linePull(t, runner, true)
	addLine(mem, pr, "dev", "/ai ask why?")
	handle(t, svc, pr)
	lines, _ := mem.ListLineComments(context.Background(), pr)
	if len(lines) != 2 || !strings.Contains(lines[1].Body, "could not answer: agent assistant timed out") || strings.Contains(lines[1].Body, "⏳") {
		t.Fatalf("line comments = %+v, want the placeholder to hold the failure", lines)
	}
	if n := handle(t, svc, pr); n != 0 {
		t.Errorf("second run answered %d, want 0", n)
	}
}

func TestTwoRunsAnswerALineCommandOnce(t *testing.T) {
	for _, threads := range []bool{true, false} {
		runner := &fakeRunner{res: agent.Result{Text: "ok"}}
		mem, svc, pr := linePull(t, runner, threads)
		root := addLine(mem, pr, "dev", "/ai ask race")
		cmd := Command{CommentID: root.ID, Author: "dev", Verb: "ask", Args: "race", Line: &root}
		// Another run claimed the command first: its placeholder is older than ours will be.
		if _, err := svc.postLine(context.Background(), pr, cmd, "⏳ claimed elsewhere"); err != nil {
			t.Fatal(err)
		}
		if err := svc.askLine(context.Background(), pr, cmd, mem.Pulls[0]); err != nil {
			t.Fatal(err)
		}
		if len(runner.calls) != 0 {
			t.Errorf("threads %t: the run that lost the claim ran the agent", threads)
		}
		lines, _ := mem.ListLineComments(context.Background(), pr)
		got := len(lines)
		for _, c := range mem.Comments[pr] {
			if c != "" { // a deleted comment is blanked
				got++
			}
		}
		if got != 2 {
			t.Errorf("threads %t: %d comments, want the question and one claim", threads, got)
		}
	}
}

func TestAskLineTask(t *testing.T) {
	pa := pullAsk{PR: forge.PullRequest{Number: 4, Title: "T", Head: "f", Base: "main"}, TicketNote: "No ticket.", CodeReady: true}
	tests := []struct {
		name    string
		line    forge.LineComment
		thread  []string
		want    []string
		notWant []string
	}{
		{
			name: "a line", line: forge.LineComment{Path: "a.go", Line: 5, DiffHunk: hunk},
			want:    []string{"`a.go` line 5", hunk, "Question from @dev"},
			notWant: []string{"may have changed", "Earlier comments of this thread", "whole file"},
		},
		{
			name: "a range", line: forge.LineComment{Path: "a.go", StartLine: 3, Line: 5},
			want: []string{"`a.go` lines 3 to 5"},
		},
		{
			name: "a whole file", line: forge.LineComment{Path: "a.go"},
			want:    []string{"`a.go` (the whole file, no line)"},
			notWant: []string{"line 0", "diff hunk"},
		},
		{
			name: "outdated", line: forge.LineComment{Path: "a.go", Line: 5, DiffHunk: hunk, Outdated: true},
			want: []string{"the line may have changed on the branch since", hunk},
		},
		{
			name: "a hunk with a fence in it", line: forge.LineComment{Path: "a.md", Line: 1, DiffHunk: "+```go\n+x\n+```"},
			want: []string{"````diff\n+```go"},
		},
		{
			name: "a long hunk is cut", line: forge.LineComment{Path: "a.go", Line: 1, DiffHunk: strings.Repeat("x", commentLimit+500)},
			want: []string{"Cut here to fit"},
		},
		{
			name: "the thread", line: forge.LineComment{Path: "a.go", Line: 5}, thread: []string{"**dev**: first", "**ai-bot**: second"},
			want: []string{"Earlier comments of this thread", "**dev**: first\n\n**ai-bot**: second"},
		},
		{
			name: "a long thread loses its oldest", line: forge.LineComment{Path: "a.go", Line: 5},
			thread: []string{"oldest " + strings.Repeat("x", commentLimit), "b " + strings.Repeat("y", commentLimit), "c " + strings.Repeat("z", commentLimit), "d " + strings.Repeat("w", commentLimit), "newest"},
			want:   []string{"oldest comment is left out", "newest"}, notWant: []string{"oldest x"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			task := AskLineTask("o/r", pa, Command{CommentID: 9, Author: "dev", Args: "why?", Line: &tt.line}, tt.thread).String()
			for _, w := range tt.want {
				if !strings.Contains(task, w) {
					t.Errorf("task misses %q:\n%s", w, task)
				}
			}
			for _, w := range tt.notWant {
				if strings.Contains(task, w) {
					t.Errorf("task holds %q:\n%s", w, task)
				}
			}
		})
	}
}
