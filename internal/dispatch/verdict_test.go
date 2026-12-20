package dispatch

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// verdictCatalog is feature@8 and feature@9 as far as the engine needs them: feature@9 adds the move
// from Refinement to Architecture by the design_required event.
func verdictCatalog(t *testing.T) workflow.Catalog {
	t.Helper()
	states := []workflow.State{
		{ID: "refinement", Label: "status/refinement", Column: "Refinement", OnEnter: &workflow.Hook{Agent: "refiner"}},
		{ID: "architecture", Label: "status/architecture", Column: "Architecture", OnEnter: &workflow.Hook{Agent: "architect"}},
		{ID: "todo", Label: "status/todo", Column: "Todo"},
		{ID: "split", Label: "status/split", Column: "Split"},
		{ID: "done", Label: "status/done", Column: "Done"},
	}
	v8 := []workflow.Transition{
		{From: "refinement", To: "todo", By: []string{"human"}},
		{From: "refinement", To: "architecture", By: []string{"human"}},
		{From: "architecture", To: "todo", By: []string{"human"}},
		{From: "architecture", To: "refinement", By: []string{"human"}},
		{From: "refinement", To: "split", By: []string{"event:split_approved"}},
		{From: "architecture", To: "split", By: []string{"event:split_approved"}},
		{From: "split", To: "done", By: []string{"event:parts_done"}},
	}
	v9 := append(append([]workflow.Transition{}, v8...), workflow.Transition{From: "refinement", To: "architecture", By: []string{"event:design_required"}})
	cat, err := workflow.NewCatalog(
		workflow.Workflow{Name: "feature", Version: 8, Board: "Feature", ClosedState: "done", SplitState: "split", States: states, Transitions: v8},
		workflow.Workflow{Name: "feature", Version: 9, Board: "Feature", ClosedState: "done", SplitState: "split", States: states, Transitions: v9},
	)
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// verdictSetup is ticket #5 on feature@<version>, in Refinement, with the given body. The refiner
// and the architect are defined.
func verdictSetup(t *testing.T, runner agent.Runner, version int, body string) (*forge.Memory, *Service) {
	t.Helper()
	mem, svc := setup(t, runner)
	cfg, err := agent.Load(fsys(map[string]string{
		"agents/refiner.yaml":   "name: refiner\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, refine: true }\n",
		"agents/architect.yaml": "name: architect\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, design: true }\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents = cfg
	svc.AllowedUsers = []string{"dev"}
	svc.States = &StateRunner{Catalog: verdictCatalog(t), Project: project.Config{}, Work: &fakeWork{},
		Checks: func(context.Context, string, string) (string, error) {
			t.Error("no project check runs here")
			return "", nil
		}}
	ctx := context.Background()
	for _, name := range []string{"status/refinement", "status/architecture", "status/todo", "status/split", "status/done", "workflow/feature@8", "workflow/feature@9"} {
		if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	mem.AddIssue(5, true, fmt.Sprintf("workflow/feature@%d", version), "status/refinement")
	if err := mem.EditIssueBody(ctx, 5, body); err != nil {
		t.Fatal(err)
	}
	return mem, svc
}

// verdictBlock is a verdict block as a person may have left it.
func verdictBlock(line string) string { return verdictBegin + "\n" + line + "\n" + verdictEnd }

const (
	requiredLine  = "**Design:** required. It adds a workflow version."
	notNeededLine = "**Design:** not needed. A local change in one package."
)

// verdictTicketBody is #5 refined, with the verdict block (none when empty), a proposed split by the
// given author (none when empty) and a design when asked.
func verdictTicketBody(verdict, splitBy string, design bool) string {
	rf := refinement{Ticket: ticket("v1")}
	if splitBy != "" {
		rf.Subtickets = []subticket{{Title: "Export <open> cards", Body: ticket("part 1"), By: splitBy}, {Title: "Schedule the export", Body: ticket("part 2"), By: splitBy}}
	}
	b := refinedBody(rf, originalRequest)
	if verdict != "" {
		b = strings.Replace(b, rf.Ticket+"\n", rf.Ticket+"\n\n"+verdictBlock(verdict)+"\n", 1)
	}
	if design {
		b = insertDesign(b, renderDesign(designDoc("v1", twoOptions, noDecisions, uncovered)))
	}
	return b
}

func TestParseVerdictLine(t *testing.T) {
	tests := []struct {
		rest        string
		want        designVerdict
		wantProblem string
	}{
		{rest: "required — it adds a workflow version", want: designVerdict{Value: "required", Reason: "it adds a workflow version"}},
		{rest: " not needed — one function changes", want: designVerdict{Value: "not needed", Reason: "one function changes"}},
		{rest: "REQUIRED – a new port", want: designVerdict{Value: "required", Reason: "a new port"}},
		{rest: "Not Needed - a typo", want: designVerdict{Value: "not needed", Reason: "a typo"}},
		{rest: "required: tokens", want: designVerdict{Value: "required", Reason: "tokens"}},
		{rest: "**required** — two approaches", want: designVerdict{Value: "required", Reason: "two approaches"}},
		{rest: "required", want: designVerdict{Value: "required"}, wantProblem: "has no reason"},
		{rest: "required —  ", want: designVerdict{Value: "required"}, wantProblem: "has no reason"},
		{rest: "maybe — unsure", wantProblem: "`required` or `not needed`"},
		{rest: "requiredness — x", wantProblem: "`required` or `not needed`"},
		{rest: "", wantProblem: "`required` or `not needed`"},
	}
	for _, tt := range tests {
		t.Run(tt.rest, func(t *testing.T) {
			got, problem := parseVerdictLine(tt.rest)
			if got != tt.want {
				t.Errorf("verdict = %+v, want %+v", got, tt.want)
			}
			if (problem == "") != (tt.wantProblem == "") || !strings.Contains(problem, tt.wantProblem) {
				t.Errorf("problem = %q, want %q", problem, tt.wantProblem)
			}
		})
	}
}

func TestCurrentVerdict(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		want     designVerdict
		wantOK   bool
		required bool
	}{
		{name: "as the engine writes it", body: verdictTicketBody(requiredLine, "", false), want: designVerdict{Value: "required", Reason: "It adds a workflow version."}, wantOK: true, required: true},
		{name: "not needed", body: verdictTicketBody(notNeededLine, "", false), want: designVerdict{Value: "not needed", Reason: "A local change in one package."}, wantOK: true},
		{name: "edited to maybe", body: verdictTicketBody("**Design:** maybe. Ask the architect.", "", false), want: designVerdict{Value: "maybe", Reason: "Ask the architect."}, wantOK: true},
		{name: "no bold, upper case", body: verdictTicketBody("Design: REQUIRED, new port", "", false), want: designVerdict{Value: "REQUIRED", Reason: "new port"}, wantOK: true, required: true},
		{name: "a value with a comma", body: verdictTicketBody("**Design:** Required, but only for the CLI part", "", false), want: designVerdict{Value: "Required", Reason: "but only for the CLI part"}, wantOK: true, required: true},
		{name: "a bare value", body: verdictTicketBody("required", "", false), want: designVerdict{Value: "required"}, wantOK: true, required: true},
		{name: "a line before the verdict", body: verdictTicketBody("Edited by @dev.\n**Design:** not needed - small", "", false), want: designVerdict{Value: "not needed", Reason: "small"}, wantOK: true},
		{name: "an empty block", body: verdictTicketBody("  ", "", false)},
		{name: "no block", body: verdictTicketBody("", "", false)},
		{name: "a missing end marker", body: strings.Replace(verdictTicketBody(requiredLine, "", false), verdictEnd, "", 1)},
		{name: "only in the original request", body: refinedBody(refinement{Ticket: ticket("v1")}, verdictBlock(requiredLine))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := currentVerdict(tt.body)
			if got != tt.want || ok != tt.wantOK {
				t.Fatalf("currentVerdict = %+v, %t, want %+v, %t", got, ok, tt.want, tt.wantOK)
			}
			if got.required() != tt.required {
				t.Errorf("required() = %t, want %t", got.required(), tt.required)
			}
		})
	}
}

func TestVerdictBlockIsNotPartOfTheRefinedTicket(t *testing.T) {
	b := verdictTicketBody(requiredLine, authorRefiner, true)
	refined, _ := splitBody(b)
	for name, got := range map[string]string{"withoutVerdict": withoutVerdict(withoutDesign(refined)), "refinedTicket": refinedTicket(b)} {
		if strings.Contains(got, verdictBegin) || strings.Contains(got, "It adds a workflow version") || !strings.Contains(got, "(v1)") {
			t.Errorf("%s:\n%s", name, got)
		}
	}
	if got := refinedTicket(b); strings.Contains(got, splitHeading) || strings.Contains(got, designBegin) {
		t.Errorf("refinedTicket keeps only the ticket:\n%s", got)
	}
	if got := withoutVerdict("no block here"); got != "no block here" {
		t.Errorf("withoutVerdict changed a text without a block: %q", got)
	}
}

func TestParseRefinementReadsTheVerdictBeforeTheTicket(t *testing.T) {
	tests := []struct {
		name        string
		text        string
		want        *designVerdict
		wantProblem bool
		ticketHas   string
	}{
		{name: "none", text: "SUMMARY: s\nTICKET:\n## Summary\nA."},
		{name: "before the ticket", text: "SUMMARY: s\nDESIGN: required — a new port\nTICKET:\n## Summary\nA.", want: &designVerdict{Value: "required", Reason: "a new port"}},
		{name: "a wrong value", text: "DESIGN: maybe\nTICKET:\n## Summary\nA.", want: &designVerdict{}, wantProblem: true},
		{name: "after the ticket it is ticket text", text: "TICKET:\n## Summary\nA.\nDESIGN: required — x", ticketHas: "DESIGN: required — x"},
		{name: "the first line counts", text: "DESIGN: not needed — small\nDESIGN: required — big\nTICKET:\n## Summary\nA.", want: &designVerdict{Value: "not needed", Reason: "small"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rf, ok := parseRefinement(tt.text)
			if !ok {
				t.Fatalf("not a report: %+v", rf)
			}
			if (rf.Verdict == nil) != (tt.want == nil) || (rf.Verdict != nil && *rf.Verdict != *tt.want) {
				t.Errorf("verdict = %+v, want %+v", rf.Verdict, tt.want)
			}
			if (rf.VerdictProblem != "") != tt.wantProblem {
				t.Errorf("problem = %q", rf.VerdictProblem)
			}
			if !strings.Contains(rf.Ticket, tt.ticketHas) {
				t.Errorf("ticket = %q", rf.Ticket)
			}
		})
	}
}

// refinerReport is a refiner's report with the given DESIGN: line, and a SIZE: line (neither when
// empty).
func refinerReport(design, marker string) agent.Result {
	text := "SUMMARY: Settled it.\n\n"
	if design != "" {
		text += "DESIGN: " + design + "\n\nSIZE: medium — two files in one package\n\n"
	}
	return agent.Result{Text: text + "TICKET:\n" + ticket(marker)}
}

// AC-2, AC-6, AC-9, AC-11, AC-21, AC-39: the verdict is asked for and written on feature@9 only.
func TestRefinerGivesADesignVerdictOnFeature9Only(t *testing.T) {
	tests := []struct {
		version int
		ask     bool
	}{
		{version: 9, ask: true},
		{version: 8},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("feature@%d", tt.version), func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{replies: []agent.Result{refinerReport("required — it adds a workflow version", "v1")}}
			mem, svc := verdictSetup(t, runner, tt.version, originalRequest)

			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("refiner: %t %v", ran, err)
			}
			if len(runner.tasks) != 1 {
				t.Fatalf("a refinement is one agent run, got %d", len(runner.tasks))
			}
			task, got, c := runner.tasks[0], body(t, mem, 5), lastComment(mem, 5)
			if asked := strings.Contains(task, "### Design verdict") && strings.Contains(task, "`DESIGN: required — <reason>`"); asked != tt.ask {
				t.Errorf("task asks for a verdict: %t, want %t:\n%s", asked, tt.ask, task)
			}
			if wrote := strings.Contains(got, verdictBegin); wrote != tt.ask {
				t.Fatalf("body holds a verdict: %t, want %t:\n%s", wrote, tt.ask, got)
			}
			if reported := strings.Contains(c, "**Design verdict:** required. it adds a workflow version"); reported != tt.ask {
				t.Errorf("report states the verdict: %t, want %t:\n%s", reported, tt.ask, c)
			}
			if !tt.ask {
				return
			}
			if !strings.Contains(task, "The description holds no verdict and no size yet.") {
				t.Errorf("task says there is no verdict yet:\n%s", task)
			}
			if !strings.Contains(got, verdictBlock("**Design:** required. it adds a workflow version\n**Size:** medium. two files in one package")) {
				t.Errorf("verdict block:\n%s", got)
			}
			if strings.Index(got, "(v1)") > strings.Index(got, verdictBegin) || strings.Index(got, verdictEnd) > strings.Index(got, originalBegin) {
				t.Errorf("order must be ticket, verdict, original:\n%s", got)
			}
			if !strings.Contains(c, "set the verdict in the description to `not needed`, or delete its block, before `/ai approve`") {
				t.Errorf("report misses the edit that skips the design:\n%s", c)
			}
			if strings.Contains(c, "verdict changed") {
				t.Errorf("a first verdict is no change:\n%s", c)
			}
		})
	}
}

// AC-7, AC-8, AC-10: the task shows the verdict a person edited, and the new one replaces it.
func TestRefinerReplacesTheVerdictAndSaysItChanged(t *testing.T) {
	ctx := context.Background()
	edited := "**Design:** not needed. Small, says @dev."
	runner := &scriptRunner{replies: []agent.Result{refinerReport("required — the parts depend on each other", "v2")}}
	mem, svc := verdictSetup(t, runner, 9, verdictTicketBody(edited, "", false))

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("refiner: %t %v", ran, err)
	}
	task := runner.tasks[0]
	if !strings.Contains(task, "as a person may have edited them:\n\n"+edited) {
		t.Errorf("task misses the current verdict:\n%s", task)
	}
	if strings.Contains(task, verdictBegin) || strings.Count(task, "Small, says @dev.") != 1 {
		t.Errorf("the verdict is shown once, without the engine's markers:\n%s", task)
	}
	got := body(t, mem, 5)
	if strings.Count(got, verdictBegin) != 1 || !strings.Contains(got, "**Design:** required. the parts depend on each other") || strings.Contains(got, "not needed") {
		t.Errorf("the new verdict replaces the old one:\n%s", got)
	}
	if c := lastComment(mem, 5); !strings.Contains(c, `The verdict changed from "not needed" to "required": the parts depend on each other`) {
		t.Errorf("report misses the change:\n%s", c)
	}
}

// AC-6: the verdict comes after the ticket and before the design and the split.
func TestRefinerWritesTheVerdictBeforeTheDesignAndTheSplit(t *testing.T) {
	for _, splitBy := range []string{authorRefiner, authorArchitect} {
		t.Run(splitBy, func(t *testing.T) {
			ctx := context.Background()
			report := refinerReport("not needed — one package", "v2")
			report.Text += "\n\nSUBTICKET: Export <open> cards\n" + ticket("part 1") + "\nAfter: none"
			runner := &scriptRunner{replies: []agent.Result{report}}
			mem, svc := verdictSetup(t, runner, 9, verdictTicketBody(requiredLine, splitBy, true))

			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("refiner: %t %v", ran, err)
			}
			got := body(t, mem, 5)
			order := []string{"(v2)", verdictBegin, designBegin, splitHeading, originalBegin}
			for i := 1; i < len(order); i++ {
				a, b := strings.Index(got, order[i-1]), strings.Index(got, order[i])
				if a < 0 || b < 0 || a > b {
					t.Fatalf("%q must come before %q:\n%s", order[i-1], order[i], got)
				}
			}
			if strings.Count(got, verdictBegin) != 1 {
				t.Errorf("one verdict block:\n%s", got)
			}
		})
	}
}

// AC-4, AC-5, EC-13: a report without a usable verdict is asked again, then fails the run.
func TestRefinerReportWithoutAVerdict(t *testing.T) {
	tests := []struct {
		name      string
		replies   []agent.Result
		wantRetry string
		wantFail  bool
	}{
		{name: "missing, then given", replies: []agent.Result{refinerReport("", "v2"), refinerReport("not needed — small", "v2")}, wantRetry: "The report has no design verdict"},
		{name: "no reason, then given", replies: []agent.Result{refinerReport("required", "v2"), refinerReport("required — a port", "v2")}, wantRetry: "The `DESIGN:` line has no reason"},
		{name: "missing twice", replies: []agent.Result{refinerReport("", "v2"), refinerReport("", "v2")}, wantFail: true},
		{name: "a wrong value twice", replies: []agent.Result{refinerReport("maybe — unsure", "v2"), refinerReport("maybe — unsure", "v2")}, wantFail: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{replies: tt.replies}
			start := verdictTicketBody(notNeededLine, "", false)
			mem, svc := verdictSetup(t, runner, 9, start)

			if _, err := svc.RunState(ctx, 5); err != nil {
				t.Fatal(err)
			}
			if len(runner.tasks) != 2 {
				t.Fatalf("runs = %d, want 2", len(runner.tasks))
			}
			is, _ := mem.GetIssue(ctx, 5)
			if tt.wantFail {
				if c := lastComment(mem, 5); !is.HasLabel("ai/failed") || !strings.Contains(c, "no usable refinement") {
					t.Errorf("labels %v, comment:\n%s", is.Labels, c)
				}
				if got := body(t, mem, 5); got != strings.TrimRight(start, "\n")+"\n" {
					t.Errorf("a failed run leaves the description:\n%s", got)
				}
				return
			}
			if !strings.Contains(runner.tasks[1], tt.wantRetry) || !strings.Contains(runner.tasks[1], "a `DESIGN:` line with your verdict") {
				t.Errorf("second task:\n%s", runner.tasks[1])
			}
			if got := body(t, mem, 5); !strings.Contains(got, "(v2)") || strings.Count(got, verdictBegin) != 1 {
				t.Errorf("body:\n%s", got)
			}
		})
	}
}

// AC-32, EC-12: a question leaves the verdict as it is.
func TestRefinerQuestionKeepsTheVerdict(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "NEEDS_INPUT: 1. **Which format?**\n\n   Suggestion: CSV."}}}
	start := verdictTicketBody(requiredLine, "", false)
	mem, svc := verdictSetup(t, runner, 9, start)

	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if got := body(t, mem, 5); got != strings.TrimRight(start, "\n")+"\n" {
		t.Fatalf("a question leaves the description:\n%s", got)
	}
}

// AC-12 to AC-30 (FR-11, FR-16, FR-18): where `/ai approve` in Refinement sends a ticket, by its
// workflow version, its design verdict, its split and its design.
func TestApproveFollowsTheDesignVerdict(t *testing.T) {
	const (
		toDesign = "✅ Approved, and sent to **Architecture**: the refiner judged that this ticket needs a technical design. Reason: It adds a workflow version."
		skipNow  = "To skip the design now: `/ai stop`, then `/ai refine` to bring the ticket back to **Refinement** (no agent starts while it is paused), set the design verdict in the description to `not needed`, or delete its block, `/ai approve`, and `/ai resume` once it has moved on."
		skipNext = "To skip it on a later approval in **Refinement**: set the design verdict in the description to `not needed`, or delete its block before `/ai approve`."
	)
	tests := []struct {
		name       string
		version    int
		verdict    string
		splitBy    string
		design     bool
		paused     bool
		command    string
		wantStatus string
		wantParts  int
		want       []string
		notWant    []string
	}{
		{name: "required goes to Architecture", version: 9, verdict: requiredLine, wantStatus: "status/architecture",
			want: []string{toDesign, "The `architect` agent works in this state", skipNow, skipNext}, notWant: []string{"proposed split"}},
		{name: "required with a refiner split creates no part", version: 9, verdict: requiredLine, splitBy: authorRefiner, wantStatus: "status/architecture",
			want: []string{toDesign, "The proposed split stays in the description for the architect; its parts are created on `/ai approve` in **Architecture**."}},
		{name: "required with an architect split goes to Architecture", version: 9, verdict: requiredLine, splitBy: authorArchitect, wantStatus: "status/architecture",
			want: []string{toDesign}, notWant: []string{"written by the architect"}},
		{name: "required with a design goes to Architecture again", version: 9, verdict: requiredLine, design: true, wantStatus: "status/architecture",
			want: []string{toDesign}},
		{name: "required in upper case", version: 9, verdict: "Design: REQUIRED", wantStatus: "status/architecture",
			want: []string{"sent to **Architecture**"}},
		{name: "required on a paused ticket", version: 9, verdict: requiredLine, paused: true, wantStatus: "status/architecture",
			want: []string{toDesign, "The ticket is paused (`ai/paused`): no agent starts until `/ai resume`."}, notWant: []string{"agent works in this state; its report follows"}},
		{name: "not needed goes to Todo", version: 9, verdict: notNeededLine, wantStatus: "status/todo",
			want: []string{"Approved: the ticket moves to **Todo**", "The refiner judged that no design is needed (A local change in one package). `/ai design` sends the ticket to **Architecture** anyway."}},
		{name: "not needed with a refiner split creates the parts", version: 9, verdict: notNeededLine, splitBy: authorRefiner, wantStatus: "status/split", wantParts: 2,
			want: []string{"split into 2 tickets, each in **Todo**", "`/ai design` on a part sends that part to **Architecture** anyway."}},
		{name: "not needed with an architect split is refused", version: 9, verdict: notNeededLine, splitBy: authorArchitect, wantStatus: "status/refinement",
			want: []string{"written by the architect"}},
		{name: "another value goes to Todo and is quoted", version: 9, verdict: "**Design:** maybe. Ask the architect.", wantStatus: "status/todo",
			want: []string{"Approved: the ticket moves to **Todo**", `The design verdict reads "maybe", which is not ` + "`required`"}},
		{name: "no verdict goes to Todo", version: 9, wantStatus: "status/todo",
			want: []string{"Approved: the ticket moves to **Todo**."}, notWant: []string{"verdict", "no design is needed"}},
		{name: "feature@8 ignores a required verdict", version: 8, verdict: requiredLine, wantStatus: "status/todo",
			want: []string{"Approved: the ticket moves to **Todo**."}, notWant: []string{"verdict", "Architecture**:"}},
		{name: "feature@8 with a split creates the parts", version: 8, verdict: requiredLine, splitBy: authorRefiner, wantStatus: "status/split", wantParts: 2,
			want: []string{"split into 2 tickets"}, notWant: []string{"verdict"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc := verdictSetup(t, &scriptRunner{}, tt.version, verdictTicketBody(tt.verdict, tt.splitBy, tt.design))
			if tt.paused {
				addLabel(t, mem, 5, labelPaused)
			}
			reply := command(t, mem, svc, "/ai approve")

			if got := statusOf(t, mem); got != tt.wantStatus {
				t.Errorf("status = %s, want %s; reply:\n%s", got, tt.wantStatus, reply)
			}
			if got := len(parts(t, mem)); got != tt.wantParts {
				t.Errorf("parts = %d, want %d", got, tt.wantParts)
			}
			for _, want := range tt.want {
				if !strings.Contains(reply, want) {
					t.Errorf("reply misses %q:\n%s", want, reply)
				}
			}
			for _, not := range tt.notWant {
				if strings.Contains(reply, not) {
					t.Errorf("reply must not hold %q:\n%s", not, reply)
				}
			}
			if tt.wantStatus == "status/architecture" && !strings.Contains(body(t, mem, 5), verdictBegin) {
				t.Error("the verdict stays in the description")
			}
		})
	}
}

// The way to skip the design that the approval reply gives works with the commands as they are: a
// person's move by label would be reverted.
func TestTheWayToSkipTheDesignAfterApprovalWorks(t *testing.T) {
	ctx := context.Background()
	mem, svc := verdictSetup(t, &scriptRunner{}, 9, verdictTicketBody(requiredLine, "", false))
	command(t, mem, svc, "/ai approve")
	if statusOf(t, mem) != "status/architecture" {
		t.Fatalf("status = %s", statusOf(t, mem))
	}

	command(t, mem, svc, "/ai stop")
	if reply := command(t, mem, svc, "/ai refine"); statusOf(t, mem) != "status/refinement" || !strings.Contains(reply, "no agent starts until `/ai resume`") {
		t.Fatalf("status %s, reply:\n%s", statusOf(t, mem), reply)
	}
	if err := mem.EditIssueBody(ctx, 5, strings.Replace(rawBody(t, mem, 5), requiredLine, "**Design:** not needed. Skipped by @dev.", 1)); err != nil {
		t.Fatal(err)
	}
	if reply := command(t, mem, svc, "/ai approve"); statusOf(t, mem) != "status/todo" {
		t.Fatalf("status %s, reply:\n%s", statusOf(t, mem), reply)
	}
	command(t, mem, svc, "/ai resume")
	if is, _ := mem.GetIssue(ctx, 5); is.HasLabel(labelPaused) {
		t.Errorf("resumed: %v", is.Labels)
	}
}

// AC-30, AC-31, AC-34 (EC-10, EC-11, NFR-3): the override is announced for the architect, the move is
// logged, and a second approval moves nothing.
func TestApproveToArchitectureLogsAndAnnouncesTheOverride(t *testing.T) {
	ctx := context.Background()
	mem, svc := verdictSetup(t, &scriptRunner{}, 9, verdictTicketBody(requiredLine, "", false))
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))

	reply := command(t, mem, svc, "/ai approve --model default")

	if statusOf(t, mem) != "status/architecture" || !strings.Contains(reply, "sent to **Architecture**") {
		t.Fatalf("status %s, reply:\n%s", statusOf(t, mem), reply)
	}
	comments := mem.Comments[5]
	if notice := comments[len(comments)-2]; !strings.Contains(notice, "The next `architect` run uses model `claude-sonnet-5-5`") {
		t.Errorf("the override is announced for the architect:\n%s", notice)
	}
	line := ""
	for _, l := range strings.Split(logs.String(), "\n") {
		if strings.Contains(l, `msg="ticket moved by command"`) {
			line = l
		}
	}
	for _, want := range []string{"level=INFO", "issue=5", "from=refinement", "to=architecture", "author=dev", "event=design_required"} {
		if !strings.Contains(line, want) {
			t.Errorf("log line misses %q: %q", want, line)
		}
	}

	again := command(t, mem, svc, "/ai approve")
	if statusOf(t, mem) != "status/architecture" || !strings.Contains(again, "no design yet") {
		t.Errorf("a second approval moves nothing: status %s, reply:\n%s", statusOf(t, mem), again)
	}
	if is, _ := mem.GetIssue(ctx, 5); len(parts(t, mem)) != 0 || !is.Open {
		t.Errorf("no part, and the ticket stays open: %v", is.Labels)
	}
}
