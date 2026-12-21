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

// AC-1, AC-2, AC-3, EC-1 (#465): the refined ticket, the design, the split, the ticket's description
// and the pull request description have no limit of their own: a task under taskLimit holds them
// whole, with no cut note.
func TestPartsAreWholeWhileTheTaskFits(t *testing.T) {
	refined := "## Summary\n\n" + strings.Repeat("r", 90000)
	design := "### Agreed decisions\n\n- **TD-1** Keep it.\n\n" + strings.Repeat("D", 60000)
	split := []subticket{{Title: "Part one", Body: strings.Repeat("s", 60000)}}
	splitText := "#### Part one (written by the refiner)\n\n" + split[0].Body
	ticket := forge.Issue{Number: 7, Title: "t", Body: "Ticket.\n" + strings.Repeat("b", 90000)}
	patch := "\n\n## CI handoff\n\n```diff\n--- a/.github/workflows/ci.yaml\n+++ b/.github/workflows/ci.yaml\n@@ -1 +1 @@\n-old\n+new\n```"
	pr := forge.PullRequest{Number: 9, Title: "T", Head: "ai/7-t", Base: "main", Body: "Closes #7\n\n" + strings.Repeat("d", 30000-len("Closes #7\n\n")-len(patch)) + patch}
	pa := pullAsk{PR: pr, Ticket: ticket, CodeReady: true}
	tests := []struct {
		name string
		task task
		want []string
	}{
		{"the refiner", RefineTask("o/r", forge.Issue{Number: 7, Title: "t"}, nil, "main", refined, "Please.", nil, verdictTask{}), []string{refined}},
		{"the challenger", ChallengeTask("o/r", forge.Issue{Number: 7, Title: "t"}, nil, "main", refined, "Please.", false), []string{refined}},
		{"the architect", DesignTask("o/r", forge.Issue{Number: 7, Title: "t"}, nil, "main", refined, design, "Please.", split, nil), []string{refined, design, splitText}},
		{"an agent bound by the design", task{fixed(instructionsPart, "", "Implement #7.\n")}.and(designTask("", agreedDecisions(design), design, true)...), []string{design}},
		{"the implementer", WorkTask("o/r", ticket, nil, "ai/7-t", false, nil), []string{ticket.Body}},
		{"the reproducer", ReproduceTask("o/r", ticket, nil, "ai/7-t", false, nil), []string{ticket.Body}},
		{"the reviewer", ReviewTask("o/r", ticket, pr, "checks", firstRound), []string{ticket.Body, pr.Body}},
		{"the implementer's later round", task{fixed(instructionsPart, "", "Implement #7.\n"), descriptionTask(pr)}, []string{pr.Body}},
		{"/ai ask on a pull request", AskPullTask("o/r", pa, nil, Command{CommentID: 99, Author: "dev", Args: "why?"}), []string{ticket.Body, pr.Body}},
		{"/ai ask on a line", AskLineTask("o/r", pa, Command{CommentID: 99, Author: "dev", Args: "why?", Line: &forge.LineComment{Path: "a.go", Line: 5, DiffHunk: "@@ -1 +1 @@"}}, nil), []string{pr.Body}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, cut, err := tt.task.fit(taskLimit)
			if err != nil || cut {
				t.Fatalf("fit = cut %t, %v; want the task whole", cut, err)
			}
			if len(got) > taskLimit {
				t.Errorf("the task is %d bytes, over the limit of %d", len(got), taskLimit)
			}
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("the task does not hold the whole part %.60q (%d bytes)", w, len(w))
				}
			}
			wantNot(t, got, "shortened to fit", "Cut here to fit", "Left out to fit")
		})
	}
}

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
		"Closes #4\n\n" + description + "\n", "followed by the whole new description",
		"Ticket.\n" + strings.Repeat("b", 70000) + "\n", "review 11 ", "Left out to fit the task: the discussion."} {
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
	answer := "Use the table. " + strings.Repeat("a", 120000)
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
	// The ticket's description, at a higher rank, holds the design whole; the design's own section is cut.
	if n := strings.Count(got, strings.Repeat("D", 40000)); n != 1 {
		t.Errorf("the whole design text appears %d times, want once (in the ticket's description only)", n)
	}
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

// The tasks of the other state agents, under the limit, are their text from before they were cut into
// sections, byte for byte.
func TestTheStateAgentsTasksAreUnchangedUnderTheLimit(t *testing.T) {
	is := forge.Issue{Number: 3, Title: "Export", Body: "Ticket body."}
	comments := []forge.Comment{{ID: 1, Author: "dev", Body: "First."}, {ID: 2, Author: "lead", Body: "Second."}}
	answer := &forge.Comment{ID: 3, Author: "dev", Body: "Yes."}
	pr := forge.PullRequest{Number: 9, Head: "ai/3-export", Base: "main", Body: "Closes #3\n\nAdds it."}
	split := []subticket{{Title: "Part one", Body: "One."}, {Title: "Part two", Body: "Two.", By: authorArchitect}}
	refineHead := "Refine issue #3 of the repository o/r. The repository is checked out in the current directory, on the branch `main`, which its pull request targets, for reading only.\n\n## Issue #3: Export\n\n### Original request\n\n"
	refinedVersion := "\n### Current refined version\n\nThe ticket was refined before. Start from this version and change what the discussion asks for, such as a `/ai fix` instruction or an answer.\n\nRefined.\n"
	verdict := "\n### Design verdict\n\nJudge whether this ticket needs a technical design by the architect before it is built, by the design criteria of your instructions. Give the verdict on a `DESIGN:` line between `SUMMARY:` and `TICKET:`: " + verdictLineHelp + ", with a one-line reason. On `/ai approve`, a ticket judged `required` goes to Architecture, where the architect designs it; any other goes on as it does today.\n\n" +
		"Judge the ticket's size too, by the size criteria of your instructions, and give it on a `SIZE:` line between `SUMMARY:` and `TICKET:`: " + sizeLineHelp + ", with a one-line reason.\n\n"
	answerText := "\n## Answer to your question, from @dev\n\nYes.\n"
	challengeHead := "Challenge the refined ticket of issue #3 of the repository o/r before a person reads it. The repository is checked out in the current directory, on the branch `main`, which its pull request targets, for reading only.\n\n## Issue #3: Export\n\n### Original request\n\n"
	challengeReport := "\n## Your report\n\nEnd with the line `FINDINGS: none`, or with 1 to 6 findings, each in this form:\n\n```\nF-<n> <amend|cut|escalate>\nPart: <title of the part>   (only for a finding on a part of the proposed split; `Part: ticket` for the ticket itself when it has a split)\nIDs: <ID, …>   (or Summary, Context, Out of scope)\nFailure: <the failure it prevents, with the code path or the sentence of the ticket that shows it>\nProposed: <the text to put in the ticket>\n```\n"
	designHead := "Design issue #3 of the repository o/r. The repository is checked out in the current directory, on the branch `main`, which its pull request targets, for reading only.\n\n## Issue #3: Export\n\n### Refined ticket\n\n"
	empty := "(empty: the author wrote only the title)"
	tests := []struct {
		name string
		got  task
		want string
	}{
		{"refiner, everything", RefineTask("o/r", is, comments, "main", "Refined.", "Original.", answer, verdictTask{Ask: true, Current: "Verdict."}),
			refineHead + "Original.\n" + refinedVersion + verdict + "The verdict and the size in the description now, as a person may have edited them:\n\nVerdict.\n\nJudge again: your verdict and your size replace them. If you change one, say why in its reason.\n" + discussion(comments) + answerText},
		{"refiner, a first round", RefineTask("o/r", is, nil, "main", "", "", nil, verdictTask{Ask: true}),
			refineHead + empty + "\n" + verdict + "The description holds no verdict and no size yet.\n"},
		{"refiner, no verdict asked", RefineTask("o/r", is, comments, "main", "", "Original.", nil, verdictTask{}),
			refineHead + "Original.\n" + discussion(comments)},
		{"challenger, with principles", ChallengeTask("o/r", is, comments, "main", "Refined.", "Original.", true),
			challengeHead + "Original.\n\n### Refined ticket\n\nRefined.\n\n### Principles\n\nThe repository states its standing preferences in `" + principlesFile + "`. Read it, and cite it in each finding that rests on it.\n" + discussion(comments) + challengeReport},
		{"challenger, no principles nor discussion", ChallengeTask("o/r", is, nil, "main", "Refined.", "", false),
			challengeHead + empty + "\n\n### Refined ticket\n\nRefined.\n" + challengeReport},
		{"architect, everything", DesignTask("o/r", is, comments, "main", "Refined.", "Design.", "Original.", split, answer),
			designHead + "Refined.\n\n### Current design\n\nThe ticket was designed before; a human may have edited it. Start from this design and change what the discussion asks for, such as a `/ai fix` instruction, a chosen option or an answer.\n\nDesign.\n" +
				"\n### Current split\n\nThe ticket holds this split, with the author of each part. A human may have edited it. Write your own split with `SUBTICKET:` sections to replace it as a whole, or no `SUBTICKET:` section to leave it as it is.\n\n#### Part one (written by the refiner)\n\nOne.\n\n#### Part two (written by the architect)\n\nTwo.\n" +
				"\n### Original request\n\nOriginal.\n" + discussion(comments) + answerText},
		{"architect, a first round", DesignTask("o/r", is, nil, "main", "", "", "", nil, nil),
			designHead + empty + "\n\n### Original request\n\n" + empty + "\n"},
		{"reviewer", ReviewTask("o/r", is, pr, "All passed.", firstRound),
			"This is review round 1 of 3.\n\nReview pull request #9 of the repository o/r: branch `ai/3-export` into `main`. The branch is checked out in the current directory; see the change with `git diff origin/main...HEAD` and `git log origin/main..HEAD`.\n\n## Ticket #3: Export\n\nTicket body.\n\n## Pull request description\n\nCloses #3\n\nAdds it.\n\n## Checks\n\nAll passed.\n"},
		{"reproducer", ReproduceTask("o/r", is, comments, "ai/3-export", true, answer),
			"Reproduce the bug of issue #3 of the repository o/r. The repository is checked out in the current directory, on the branch `ai/3-export`.\n\nThe branch already holds earlier work on this issue: continue from it.\n\n## Issue #3: Export\n\nTicket body.\n" + discussion(comments) + answerText},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.got.String(); got != tt.want {
				t.Errorf("task changed:\n got %q\nwant %q", got, tt.want)
			}
			if text, cut, err := tt.got.fit(taskLimit); err != nil || cut || text != tt.want {
				t.Errorf("fit under the limit = cut %t, %v, or another text", cut, err)
			}
		})
	}
}

// AC-5, AC-6, AC-7, FR-3, FR-4, FR-5: the tasks of the other state agents, over the limit, are cut in
// the order of A-1 (each part down to nothing before the next), a note says what was cut, and what is
// never cut stays whole. Once every part that can be cut is left out, the task is too large, and the
// error names its largest fixed part.
func TestTheStateAgentsTasksAreCutInTheOrderOfTheRanks(t *testing.T) {
	is := forge.Issue{Number: 3, Title: "Export", Body: strings.Repeat("b", 60000)}
	comments := []forge.Comment{{ID: 1, Author: "dev", Body: strings.Repeat("x", 10000)}, {ID: 2, Author: "lead", Body: strings.Repeat("y", 10000)}}
	disc := len(discussion(comments))
	answer := &forge.Comment{ID: 3, Author: "dev", Body: strings.Repeat("A", 5000)}
	answerText := "\n## Answer to your question, from @dev\n\n" + answer.Body + "\n"
	refined, design, original := strings.Repeat("R", 30000), strings.Repeat("D", 30000), strings.Repeat("O", 8000)
	split := []subticket{{Title: "Part one", Body: strings.Repeat("S", 30000)}}
	splitText := "#### Part one (written by the refiner)\n\n" + split[0].Body
	verdict := verdictTask{Ask: true, Current: "Verdict: not needed."}
	checks := "The engine ran the repository's checks on this branch:\n\n- `make check`: **failed**\n\n```\n" + strings.Repeat("e", 5000) + "\n```\n"
	pr := forge.PullRequest{Number: 9, Head: "ai/3-export", Base: "main", Body: strings.Repeat("d", 5000)}
	decisions := []string{"- **TD-1** Keep the table in memory."}
	review := ReviewTask("o/r", is, pr, checks, firstRound).and(designTask("", decisions, design, true)...).and(fixed(wholeFeaturePart, "", wholeFeatureTask))
	tests := []struct {
		name string
		tk   task
		// removed is how many bytes the limit takes off the whole task: the parts to leave out, and
		// half of the part to cut.
		removed  int
		wantNote string
		kept     []string // what is never cut
		gone     []string
		wantPart string // the largest fixed part, named when nothing is left to cut
	}{
		{name: "refiner", tk: RefineTask("o/r", is, comments, "main", refined, original, answer, verdict),
			removed: disc + len(refined) + len(original)/2, wantNote: "(cut: the original request; left out: the refined ticket, the discussion)",
			kept: []string{"Refine issue #3 of the repository o/r.", "### Design verdict", "Verdict: not needed.", answerText, "Left out to fit the task: the refined ticket."},
			gone: []string{original, strings.Repeat("x", 1000)}, wantPart: answerPart},
		{name: "amend run", tk: RefineTask("o/r", is, comments, "main", refined, original, nil, verdict).and(fixed(findingsPart, "", amendTask([]*challengeFinding{{N: 1, IDs: []string{"FR-1"}, Failure: "F", Proposed: strings.Repeat("P", 6000)}}))),
			removed: disc + len(refined) + len(original)/2, wantNote: "(cut: the original request; left out: the refined ticket, the discussion)",
			kept: []string{"## Findings to apply", strings.Repeat("P", 6000), "Verdict: not needed."}, wantPart: findingsPart},
		{name: "challenger", tk: ChallengeTask("o/r", is, comments, "main", refined, original, true),
			removed: disc + len(refined) + len(original)/2, wantNote: "(cut: the original request; left out: the refined ticket, the discussion)",
			kept: []string{"Challenge the refined ticket of issue #3", "### Principles", "## Your report\n\nEnd with the line `FINDINGS: none`"},
			gone: []string{original}, wantPart: reportPart},
		{name: "architect", tk: DesignTask("o/r", is, comments, "main", refined, design, original, split, answer),
			removed:  disc + len(design) + len(refined) + len(splitText) + len(original)/2,
			wantNote: "(cut: the original request; left out: the refined ticket, the technical design, the split, the discussion)",
			kept:     []string{"Design issue #3 of the repository o/r.", answerText, "### Current split\n\n", "Left out to fit the task: the split."},
			gone:     []string{original}, wantPart: answerPart},
		{name: "reviewer", tk: review,
			removed: len(pr.Body) + len(design) + len(is.Body)/2, wantNote: "(cut: the ticket's description; left out: the description of the pull request, the technical design)",
			kept: []string{"Review pull request #9 of the repository o/r", "## Checks\n\n" + checks, "- **TD-1** Keep the table in memory.", wholeFeatureTask, "## Pull request description\n\n_(Left out to fit the task: the description of the pull request.)_"},
			gone: []string{is.Body}, wantPart: checksPart},
		{name: "reproducer", tk: ReproduceTask("o/r", is, comments, "ai/3-export", false, answer).and(fixed(mergePart, "", "\n## Merge conflicts\n\nIn `a.go`.\n")),
			removed: disc + len(is.Body)/2, wantNote: "(cut: the ticket's description; left out: the discussion)",
			kept: []string{"Reproduce the bug of issue #3", answerText, "\n## Merge conflicts\n\nIn `a.go`.\n"},
			gone: []string{is.Body}, wantPart: answerPart},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			full := len(tt.tk.String())
			limit := full - tt.removed
			text, cut, err := tt.tk.fit(limit)
			if err != nil || !cut {
				t.Fatalf("fit = cut %t, %v", cut, err)
			}
			if len(text) > limit {
				t.Errorf("the task is %d bytes, over the limit of %d", len(text), limit)
			}
			if !strings.HasPrefix(text, fmt.Sprintf("_Note: this task was shortened to fit the limit of %d bytes %s._", limit, tt.wantNote)) {
				t.Errorf("the note does not say %q:\n%.300s", tt.wantNote, text)
			}
			for _, w := range tt.kept {
				if !strings.Contains(text, w) {
					t.Errorf("the task lost %.80q", w)
				}
			}
			wantNot(t, text, tt.gone...)
			var big *taskTooLargeError
			if _, _, err := tt.tk.fit(500); !errors.As(err, &big) || big.part != tt.wantPart {
				t.Errorf("fit error = %#v, want the largest fixed part, %s", err, tt.wantPart)
			}
		})
	}
}

// FR-5: the design verdict, which a person may have edited, is never cut, and a task too large
// because of it says to shorten it.
func TestARefinerTaskTooLargeBecauseOfItsVerdictNamesIt(t *testing.T) {
	tk := RefineTask("o/r", forge.Issue{Number: 3, Title: "Export"}, nil, "main", "", "Original.", nil, verdictTask{Ask: true, Current: strings.Repeat("v", 2000)})
	var big *taskTooLargeError
	if _, _, err := tk.fit(1000); !errors.As(err, &big) || big.part != verdictPart || big.shorten != verdictShorten {
		t.Fatalf("fit error = %#v, want the design verdict", err)
	}
}

// AC-4, AC-8, NFR-5, EC-2: an architect's round over the limit because of its answer is cut to fit and
// starts: the discussion and the design go first, the answer stays whole, and a warning is logged.
func TestAnArchitectRoundOverTheLimitIsCutToFit(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "NEEDS_INPUT: Which format?"},
		designReply("CSV.", designDoc("v1", twoOptions, noDecisions, uncovered)),
	}}
	mem, svc := designSetup(t, runner, "status/architecture")
	withDesignBlock(t, mem, refinement{Ticket: ticket("v1")}, "### Agreed decisions\n\nNone.\n\n"+strings.Repeat("D", 30000))
	for i := range 4 {
		mem.AddComment(5, "dev", fmt.Sprintf("comment %02d %s", i, strings.Repeat("c", 12000)))
	}
	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Fatal(err)
	}
	answer := "CSV. " + strings.Repeat("a", 230000)
	mem.AddComment(5, "dev", answer)
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if len(runner.tasks) != 2 {
		t.Fatalf("the runner ran %d times, want 2", len(runner.tasks))
	}
	got := runner.tasks[1]
	if len(got) > taskLimit {
		t.Errorf("the task is %d bytes, over the limit of %d", len(got), taskLimit)
	}
	if note := "(cut: the technical design; left out: the discussion)"; !strings.HasPrefix(got, "_Note: this task was shortened to fit the limit of 256000 bytes") || !strings.Contains(got, note) {
		t.Errorf("the note does not say %q:\n%.300s", note, got)
	}
	for _, w := range []string{"Design issue #5 of the repository", "## Answer to your question, from @dev\n\n" + answer + "\n", "Left out to fit the task: the discussion."} {
		if !strings.Contains(got, w) {
			t.Errorf("the task lost %.60q", w)
		}
	}
	if !strings.Contains(logs.String(), `msg="task cut to fit" issue=5 agent=architect`) {
		t.Errorf("no warning of the cut in the log:\n%s", logs.String())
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
			name: "a line with less to cut", task: AskLineTask("o/r", pa, lineCmd, long("**dev**: line", 6)), limit: taskLimit + 80000,
			note: "(left out: the discussion of the linked ticket)",
			want: []string{commentedLine(line), "Closes #7", "Ticket.\n" + strings.Repeat("b", 70000) + "\n", "line 05 "},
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
