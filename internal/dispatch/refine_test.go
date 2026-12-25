package dispatch

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/claudeit"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func refineCatalog(t *testing.T) workflow.Catalog {
	t.Helper()
	cat, err := workflow.NewCatalog(workflow.Workflow{
		Name: "feature", Version: 5, Board: "Feature", ClosedState: "done",
		States: []workflow.State{
			{ID: "refinement", Label: "status/refinement", Column: "Refinement", OnEnter: &workflow.Hook{Agent: "refiner"}},
			{ID: "todo", Label: "status/todo", Column: "Todo"},
			{ID: "done", Label: "status/done", Column: "Done"},
		},
		Transitions: []workflow.Transition{
			{From: "refinement", To: "todo", By: []string{"human"}},
			{From: "todo", To: "done", By: []string{"human"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

const originalRequest = "Export the board as CSV, please."

// refineSetup is ticket #5 on feature@5, in Refinement, whose body is the author's request.
func refineSetup(t *testing.T, runner agent.Runner, work *fakeWork) (*forge.Memory, *Service) {
	t.Helper()
	mem, svc := setup(t, runner)
	cfg, err := agent.Load(fsys(map[string]string{
		"agents/refiner.yaml": "name: refiner\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, refine: true }\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents = cfg
	svc.AllowedUsers = []string{"dev"}
	svc.States = &StateRunner{Catalog: refineCatalog(t), Project: project.Config{}, Work: work,
		Checks: func(context.Context, string, string) (string, error) {
			t.Error("a refinement runs no project check")
			return "", nil
		}}
	ctx := context.Background()
	for _, name := range []string{"status/refinement", "status/todo", "status/done", "workflow/feature@5"} {
		if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	mem.AddIssue(5, true, "workflow/feature@5", "status/refinement")
	if err := mem.EditIssueBody(ctx, 5, originalRequest); err != nil {
		t.Fatal(err)
	}
	return mem, svc
}

// ticket is a refined ticket with every section of the template; marker tells versions apart.
func ticket(marker string) string {
	return fmt.Sprintf(`## Summary
Maintainers need the board as CSV to report on it (%s).

## Context
Boards are read in internal/boardsync.

## Functional requirements
- **FR-1** The system shall export the open cards of a board as CSV.

## Non-functional requirements
- **NFR-1** (performance) An export of 500 cards takes under 2 s.
- Accessibility: not applicable, no user interface.

## Edge cases
- **EC-1** An empty board → a CSV with the header row only.

## Acceptance criteria
- **AC-1** Given a board with 3 cards, when it is exported, then the CSV has 4 rows. (FR-1)
- **AC-2** Given an empty board, when it is exported, then the CSV has the header only. (EC-1)

## Out of scope
- Closed cards: the ticket asks for the board as it is.

## Assumptions and open questions
- **A-1** Columns are separated by commas, not semicolons.`, marker)
}

// body is the description of a ticket without the engine's next-actions block, which every change of
// state rewrites, and ending in one newline; rawBody keeps the block.
func body(t *testing.T, mem *forge.Memory, n int64) string {
	t.Helper()
	return strings.TrimRight(nextactions.Strip(rawBody(t, mem, n)), "\n") + "\n"
}

// flatBody is body in the old layout (#602): without the TLDR and the "Full ticket" markup.
func flatBody(t *testing.T, mem *forge.Memory, n int64) string {
	t.Helper()
	_, flat := unfoldDescription(body(t, mem, n))
	return flat
}

func rawBody(t *testing.T, mem *forge.Memory, n int64) string {
	t.Helper()
	is, err := mem.GetIssue(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	return is.Body
}

func TestRefinerRewritesTheTicketAndKeepsTheOriginal(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "I read internal/boardsync.\n\nSUMMARY: Settled the format and the empty board.\n\nTICKET:\n" + ticket("v1")},
	}}
	work := &fakeWork{}
	mem, svc := refineSetup(t, runner, work)

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("refiner: %t %v", ran, err)
	}

	got := flatBody(t, mem, 5)
	if !strings.HasPrefix(got, "## Summary\nMaintainers need the board as CSV to report on it (v1).") {
		t.Fatalf("the body must start with the refined ticket:\n%s", got)
	}
	for _, want := range []string{originalBegin, originalOpen, originalRequest, originalEnd} {
		if !strings.Contains(got, want) {
			t.Errorf("body misses %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "I read internal/boardsync") || strings.Contains(got, "SUMMARY:") || strings.Contains(got, "Proposed split") {
		t.Errorf("the body holds only the ticket and the original:\n%s", got)
	}
	if work.branch != "main" || work.discards == 0 || len(work.commits)+len(work.pushed) != 0 {
		t.Errorf("a refinement reads a fresh default branch and writes no git: branch %q, discards %d, commits %v, pushed %v",
			work.branch, work.discards, work.commits, work.pushed)
	}
	if is, _ := mem.GetIssue(ctx, 5); !is.HasLabel("status/refinement") || is.HasLabel("ai/working") {
		t.Errorf("the ticket stays in Refinement, idle: %v", is.Labels)
	}
	c := lastComment(mem, 5)
	for _, want := range []string{"refined this ticket", "Settled the format and the empty board.", "**A-1** Columns are separated by commas", "`/ai approve`", "`/ai fix"} {
		if !strings.Contains(c, want) {
			t.Errorf("report misses %q:\n%s", want, c)
		}
	}
	if !strings.Contains(runner.tasks[0], "### Original request\n\n"+originalRequest) || strings.Contains(runner.tasks[0], "Current refined version") {
		t.Errorf("first task:\n%s", runner.tasks[0])
	}

	// A retry (or `/ai fix`) refines it again from the current version; the original stays, once.
	mem.AddComment(5, "dev", "/ai fix the separator is a semicolon")
	mem.AddComment(5, "ai-bot", "🔁 Running the `refiner` agent again.\n\n"+retryMarker)
	runner.replies = append(runner.replies, agent.Result{Text: "SUMMARY: Semicolons.\n\nTICKET:\n" + ticket("v2")})
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("second round: %t %v", ran, err)
	}
	second := runner.tasks[1]
	for _, want := range []string{"### Original request\n\n" + originalRequest, "### Current refined version", "(v1)", "/ai fix the separator is a semicolon"} {
		if !strings.Contains(second, want) {
			t.Errorf("second task misses %q:\n%s", want, second)
		}
	}
	if strings.Contains(second, originalBegin) {
		t.Errorf("the task gives the original once, without the engine's markers:\n%s", second)
	}
	got = body(t, mem, 5)
	if !strings.Contains(got, "(v2)") || strings.Contains(got, "(v1)") || strings.Count(got, originalBegin) != 1 || !strings.Contains(got, originalRequest) {
		t.Fatalf("second body:\n%s", got)
	}
}

func TestRefinerAsksBeforeRewriting(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "NEEDS_INPUT: 1. Should closed cards be exported? (a) yes (b) no; I would pick (b)."},
		{Text: "SUMMARY: Open cards only.\n\nTICKET:\n" + ticket("answered")},
	}}
	mem, svc := refineSetup(t, runner, &fakeWork{})

	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if got := body(t, mem, 5); strings.TrimSpace(got) != originalRequest {
		t.Fatalf("a question leaves the body alone, got:\n%s", got)
	}
	if is, _ := mem.GetIssue(ctx, 5); !is.HasLabel("ai/needs-input") {
		t.Fatalf("labels = %v", is.Labels)
	}
	q := lastComment(mem, 5)
	if !strings.Contains(q, "Should closed cards be exported?") || !strings.Contains(q, questionMarker) {
		t.Fatalf("question = %q", q)
	}
	if info, ok := ParseQuestion(q); !ok || info != (QuestionInfo{Agent: "refiner", Questions: 1}) {
		t.Errorf("ParseQuestion = %+v, %t; the digest counts one refiner question", info, ok)
	}

	mem.AddComment(5, "dev", "(b), open cards only.")
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("resume: %t %v", ran, err)
	}
	if !strings.Contains(runner.tasks[1], "Answer to your question, from @dev") {
		t.Errorf("second task misses the answer:\n%s", runner.tasks[1])
	}
	if got := body(t, mem, 5); !strings.Contains(got, "(answered)") || !strings.Contains(got, originalRequest) {
		t.Fatalf("body after the answer:\n%s", got)
	}
	if is, _ := mem.GetIssue(ctx, 5); is.HasLabel("ai/needs-input") {
		t.Fatalf("labels after the answer = %v", is.Labels)
	}
}

const structuredQuestions = "1. **Should closed cards be exported?**\n\n   - (a) Yes: every card.\n   - (b) No: open cards only.\n\n   Suggestion: (b), the ticket speaks of open work.\n\n" +
	"2. **What is the maximum export size?**\n\n   Suggestion: 10 000 cards."

func TestRefinerKeepsTheLayoutOfStructuredQuestions(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "Some context.\nNEEDS_INPUT:\n" + structuredQuestions},
		{Text: "SUMMARY: Open cards only.\n\nTICKET:\n" + ticket("answered")},
	}}
	mem, svc := refineSetup(t, runner, &fakeWork{})

	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if q := lastComment(mem, 5); !strings.Contains(q, structuredQuestions) {
		t.Fatalf("the posted question lost its layout:\n%s", q)
	}

	mem.AddComment(5, "dev", "1: (b)")
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("resume: %t %v", ran, err)
	}
	if !strings.Contains(runner.tasks[1], "(b) No: open cards only.") || !strings.Contains(runner.tasks[1], "2. **What is the maximum export size?**") {
		t.Errorf("the second task misses the earlier questions:\n%s", runner.tasks[1])
	}
}

func TestRefinerPromptStatesTheQuestionLayout(t *testing.T) {
	b, err := os.ReadFile("../../harness/prompts/refiner.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"its own numbered item", "in bold", "nested list item", "`Suggestion:`", "not wrap it in a code block", "after the `NEEDS_INPUT:` line", "without discrete options"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("refiner prompt lacks %q", want)
		}
	}
}

func TestRefinerReportsAreCheckedAgainstTheTemplate(t *testing.T) {
	noEdgeCases := strings.Replace(ticket("x"), "## Edge cases", "## Corner cases", 1)
	tests := []struct {
		name      string
		replies   []string
		wantBody  string // a substring of the final body; empty: unchanged
		wantRetry string // a substring of the second task
		wantFail  string // a substring of the failure comment
	}{
		{
			name:      "no TICKET section, then a report",
			replies:   []string{"I think the ticket is fine.", "SUMMARY: ok\n\nTICKET:\n" + ticket("second")},
			wantBody:  "(second)",
			wantRetry: "no `TICKET:` section",
		},
		{
			name:      "a missing section is named",
			replies:   []string{"TICKET:\n" + noEdgeCases, "TICKET:\n" + ticket("fixed")},
			wantBody:  "(fixed)",
			wantRetry: "lacks the sections `## Edge cases`",
		},
		{
			name:     "two unusable reports fail the run",
			replies:  []string{"no report", "still no report"},
			wantFail: "no usable refinement",
		},
		{
			name:     "a sub-ticket without its sections fails twice",
			replies:  []string{"TICKET:\n" + ticket("a") + "\n\nSUBTICKET: Part 1\nJust do it.", "TICKET:\n" + ticket("a") + "\n\nSUBTICKET: Part 1\nJust do it."},
			wantFail: "Sub-ticket 1 lacks the sections",
		},
		{
			name:      "a sub-ticket without its After line gets a second attempt",
			replies:   []string{"TICKET:\n" + ticket("a") + "\n\nSUBTICKET: Part 1\n" + ticket("p"), "TICKET:\n" + ticket("fixed") + "\n\nSUBTICKET: Part 1\n" + ticket("p") + "\nAfter: none"},
			wantBody:  "(fixed)",
			wantRetry: "Sub-ticket 1 (\"Part 1\") has no `After:` line",
		},
		{
			name:     "a cycle of After lines fails twice",
			replies:  []string{"TICKET:\n" + ticket("a") + "\n\nSUBTICKET: A\n" + ticket("p") + "\nAfter: B\n\nSUBTICKET: B\n" + ticket("q") + "\nAfter: A", "TICKET:\n" + ticket("a") + "\n\nSUBTICKET: A\n" + ticket("p") + "\nAfter: A"},
			wantFail: "The part \"A\" names itself",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			var replies []agent.Result
			for _, r := range tt.replies {
				replies = append(replies, agent.Result{Text: r})
			}
			runner := &scriptRunner{replies: replies}
			mem, svc := refineSetup(t, runner, &fakeWork{})

			if _, err := svc.RunState(ctx, 5); err != nil {
				t.Fatal(err)
			}
			got := body(t, mem, 5)
			if tt.wantBody == "" && strings.TrimSpace(got) != originalRequest {
				t.Errorf("body changed:\n%s", got)
			}
			if tt.wantBody != "" && !strings.Contains(got, tt.wantBody) {
				t.Errorf("body misses %q:\n%s", tt.wantBody, got)
			}
			if tt.wantRetry != "" && (len(runner.tasks) < 2 || !strings.Contains(runner.tasks[1], tt.wantRetry)) {
				t.Errorf("second task misses %q: %q", tt.wantRetry, runner.tasks)
			}
			if tt.wantFail != "" {
				is, _ := mem.GetIssue(ctx, 5)
				if c := lastComment(mem, 5); !strings.Contains(c, tt.wantFail) || !is.HasLabel("ai/failed") {
					t.Errorf("failure: labels %v, comment:\n%s", is.Labels, c)
				}
			}
		})
	}
}

func TestRefinerProposesASplit(t *testing.T) {
	ctx := context.Background()
	report := "SUMMARY: Two parts.\n\nTICKET:\n" + ticket("parent") +
		"\n\nSUBTICKET: Export <open> cards\n" + ticket("part 1") + "\n\nAfter: none" +
		"\n\nSUBTICKET: Schedule the export\n" + ticket("part 2") + "\n\nAfter: Export <open> cards"
	runner := &scriptRunner{replies: []agent.Result{{Text: report}}}
	mem, svc := refineSetup(t, runner, &fakeWork{})

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("refiner: %t %v", ran, err)
	}
	got := body(t, mem, 5)
	if strings.Count(got, subticketBegin) != 2 || strings.Count(got, subticketEnd) != 2 {
		t.Fatalf("two marked sub-tickets expected:\n%s", got)
	}
	for _, want := range []string{"## Proposed split", "<summary>Export &lt;open&gt; cards</summary>", "(part 1)", "<summary>Schedule the export</summary>", "(part 2)"} {
		if !strings.Contains(got, want) {
			t.Errorf("body misses %q:\n%s", want, got)
		}
	}
	if strings.Index(got, "(parent)") > strings.Index(got, "## Proposed split") || strings.Index(got, "## Proposed split") > strings.Index(got, originalBegin) {
		t.Errorf("order must be ticket, split, original:\n%s", got)
	}
	if c := lastComment(mem, 5); !strings.Contains(c, "**Proposed split** into 2 tickets") || !strings.Contains(c, "- Schedule the export") {
		t.Errorf("report:\n%s", c)
	}
}

func TestTooManySubticketsFailTheRun(t *testing.T) {
	ctx := context.Background()
	report := "TICKET:\n" + ticket("parent")
	for i := 1; i <= MaxSubtickets+1; i++ {
		report += fmt.Sprintf("\n\nSUBTICKET: Part %d\n%s", i, ticket("part"))
	}
	mem, svc := refineSetup(t, &scriptRunner{replies: []agent.Result{{Text: report}}}, &fakeWork{})

	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Fatal(err)
	}
	is, _ := mem.GetIssue(ctx, 5)
	if c := lastComment(mem, 5); !is.HasLabel("ai/failed") || !strings.Contains(c, "9 sub-tickets; at most 8") || strings.TrimSpace(body(t, mem, 5)) != originalRequest {
		t.Fatalf("labels %v, body changed: %t, comment:\n%s", is.Labels, strings.TrimSpace(body(t, mem, 5)) != originalRequest, c)
	}
}

func TestParseRefinement(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		wantOK   bool
		want     refinement
		wantSubs int
	}{
		{name: "no TICKET", text: "SUMMARY: x\n\nhello"},
		{name: "empty TICKET", text: "TICKET:\n\n"},
		{
			name:   "summary and ticket",
			text:   "Preamble.\nSUMMARY: Settled it.\n\nTICKET:\n## Summary\nA.\n",
			wantOK: true,
			want:   refinement{Summary: "Settled it.", Ticket: "## Summary\nA."},
		},
		{
			name:   "wrapped in a code fence",
			text:   "```\nSUMMARY: s\nTICKET:\n## Summary\nB.\n```",
			wantOK: true,
			want:   refinement{Summary: "s", Ticket: "## Summary\nB."},
		},
		{
			name:     "sub-tickets",
			text:     "TICKET:\n## Summary\nP.\n\nSUBTICKET: One\n## Summary\n1.\nSUBTICKET:  Two \n## Summary\n2.",
			wantOK:   true,
			want:     refinement{Ticket: "## Summary\nP.", Subtickets: []subticket{{Title: "One", Body: "## Summary\n1."}, {Title: "Two", Body: "## Summary\n2."}}},
			wantSubs: 2,
		},
		{
			name:   "a SUBTICKET line before TICKET is text, not a part",
			text:   "SUBTICKET: early\nTICKET:\n## Summary\nP.",
			wantOK: true,
			want:   refinement{Ticket: "## Summary\nP."},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseRefinement(tt.text)
			if ok != tt.wantOK {
				t.Fatalf("ok = %t, want %t (%+v)", ok, tt.wantOK, got)
			}
			if !ok {
				return
			}
			if got.Summary != tt.want.Summary || got.Ticket != tt.want.Ticket || len(got.Subtickets) != len(tt.want.Subtickets) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
			for i := range got.Subtickets {
				if got.Subtickets[i] != tt.want.Subtickets[i] {
					t.Fatalf("sub-ticket %d = %+v, want %+v", i, got.Subtickets[i], tt.want.Subtickets[i])
				}
			}
		})
	}
}

func TestSplitBody(t *testing.T) {
	refined := refinedBody(refinement{Ticket: "## Summary\nR."}, "The request.")
	tests := []struct {
		name         string
		body         string
		wantRefined  string
		wantOriginal string
	}{
		{name: "never refined", body: "  Please add CSV.\n", wantOriginal: "Please add CSV."},
		{name: "empty", body: "", wantOriginal: ""},
		{name: "refined by the engine", body: refined, wantRefined: "## Summary\nR.", wantOriginal: "The request."},
		{
			name:         "details removed by hand",
			body:         "## Summary\nR.\n\n" + originalBegin + "\nThe request.\n" + originalEnd,
			wantRefined:  "## Summary\nR.",
			wantOriginal: "The request.",
		},
		{name: "end marker missing", body: "## Summary\n" + originalBegin + "\nx", wantOriginal: "## Summary\n" + originalBegin + "\nx"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, o := splitBody(tt.body)
			if r != tt.wantRefined || o != tt.wantOriginal {
				t.Fatalf("splitBody = (%q, %q), want (%q, %q)", r, o, tt.wantRefined, tt.wantOriginal)
			}
		})
	}
}

// TestRefinerReportIntegration runs the real refiner (harness/agents/refiner.yaml and its prompt)
// on a small ticket about this repository and checks that its report is one the engine can
// deliver: a TICKET with every section of the template. Opt in with HARNESS_CLAUDE_IT=1; it uses
// the local Claude login, on the default model to keep the cost to cents.
func TestRefinerReportIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	for _, tt := range []struct {
		name    string
		verdict verdictTask
	}{
		{name: "feature@8: no verdict asked"},
		{name: "feature@9: a design verdict", verdict: verdictTask{Ask: true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			is := forge.Issue{Number: 1, Title: "`harness version --json`"}
			res := runRealRefiner(t, RefineTask("homelab/ai-harness", is, nil, "main", "", versionJSONRequest, nil, tt.verdict).String())
			if q := needsInputLine.FindStringSubmatch(res.Text); q != nil {
				t.Fatalf("the refiner asked instead of refining a clear ticket: %s", q[1])
			}
			rf, ok := parseRefinement(res.Text)
			if !ok {
				t.Fatalf("no TICKET section in the report:\n%s", res.Text)
			}
			if p := rf.problems(tt.verdict.Ask); len(p) > 0 {
				t.Fatalf("report problems %v:\n%s", p, res.Text)
			}
			t.Logf("%d turns, $%.2f\n%s", res.Turns, res.CostUSD, refinedBody(rf, "original"))
		})
	}
}

// versionJSONRequest is the small ticket the real-CLI refiner tests refine.
const versionJSONRequest = "`harness version` prints the engine version as text. Add a `--json` flag that prints it as a JSON object instead, for scripts."

// runRealRefiner runs the real refiner on task, on the default model to keep the cost to cents.
func runRealRefiner(t *testing.T, task string) agent.Result {
	t.Helper()
	return runRealRefinerIn(t, project.QuestionsAsk, task)
}

// runRealRefinerIn is runRealRefiner in a repository whose refinement.questions is questions.
func runRealRefinerIn(t *testing.T, questions, task string) agent.Result {
	t.Helper()
	repo := claudeit.RepoCopy(t)
	cfg := itConfig(t, repo)
	a, err := cfg.Agent("refiner")
	if err != nil {
		t.Fatal(err)
	}
	if a, err = withQuestionRules(cfg, a, project.Config{Refinement: project.RefinementSettings{Questions: questions}}.PolicyAt(project.AutonomyStandard)); err != nil {
		t.Fatal(err)
	}
	if a.Model, err = cfg.ResolveModel("default"); err != nil {
		t.Fatal(err)
	}
	a.MaxTurns = 25
	res, err := newITCLI(t, a, repo).Run(context.Background(), agent.Request{Agent: a, Task: task, Dir: repo})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return res
}

// TestRefinerUnclearAnswerIntegration answers one of the refiner's questions with a question back
// (#73). The refiner must not take it silently as a decision: it asks again, or it writes how it
// read the answer as an assumption that names the question. Opt in with HARNESS_CLAUDE_IT=1.
func TestRefinerUnclearAnswerIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	question := forge.Comment{ID: 2, Author: "ai-bot", Body: "❓ **The `refiner` agent needs an answer before it can continue.**\n\n" +
		"1. **Unknown flags and extra arguments.** `harness version` ignores them today.\n" +
		"   - (a) Reject them with an error: with `--json` the output becomes a contract for scripts.\n" +
		"   - (b) Keep ignoring them.\n\n   I would pick (a).\n" +
		"2. **Fields.**\n   - (a) `{\"version\": \"v0.8.1\"}` only.\n   - (b) Also the commit and the build date.\n\n   I would pick (a).\n\n" +
		questionMarker}
	answer := forge.Comment{ID: 3, Author: "dev", Body: "1. Wouldn't rejecting them break scripts that already call `harness version` with extra arguments?\n2. (a)"}
	is := forge.Issue{Number: 1, Title: "`harness version --json`"}
	res := runRealRefiner(t, RefineTask("homelab/ai-harness", is, []forge.Comment{question, answer}, "main", "", versionJSONRequest, &answer, verdictTask{}).String())

	if q := needsInputLine.FindStringSubmatch(res.Text); q != nil {
		t.Logf("asked again, %d turns, $%.2f: %s", res.Turns, res.CostUSD, q[1])
		return
	}
	rf, ok := parseRefinement(res.Text)
	if !ok {
		t.Fatalf("neither a question nor a TICKET:\n%s", res.Text)
	}
	_, assumptions, _ := strings.Cut(rf.Ticket, "## Assumptions and open questions")
	if !regexp.MustCompile(`(?i)\b(question|answer) 1\b`).MatchString(assumptions) {
		t.Fatalf("the reading of answer 1 is not an assumption naming question 1:\n%s", assumptions)
	}
	t.Logf("%d turns, $%.2f\n%s", res.Turns, res.CostUSD, assumptions)
}
