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

// designCatalog is feature@6 as far as the engine needs it: Refinement, Architecture, Todo, Split.
func designCatalog(t *testing.T) workflow.Catalog {
	t.Helper()
	cat, err := workflow.NewCatalog(workflow.Workflow{
		Name: "feature", Version: 6, Board: "Feature", ClosedState: "done", SplitState: "split",
		States: []workflow.State{
			{ID: "refinement", Label: "status/refinement", Column: "Refinement", OnEnter: &workflow.Hook{Agent: "refiner"}},
			{ID: "architecture", Label: "status/architecture", Column: "Architecture", OnEnter: &workflow.Hook{Agent: "architect"}},
			{ID: "todo", Label: "status/todo", Column: "Todo"},
			{ID: "split", Label: "status/split", Column: "Split"},
			{ID: "done", Label: "status/done", Column: "Done"},
		},
		Transitions: []workflow.Transition{
			{From: "refinement", To: "todo", By: []string{"human"}},
			{From: "refinement", To: "architecture", By: []string{"human"}},
			{From: "architecture", To: "todo", By: []string{"human"}},
			{From: "architecture", To: "refinement", By: []string{"human"}},
			{From: "refinement", To: "split", By: []string{"event:split_approved"}},
			{From: "architecture", To: "split", By: []string{"event:split_approved"}},
			{From: "split", To: "done", By: []string{"event:parts_done"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

const (
	twoOptions  = "- **O-1** A flat CLI\n  - Trade-offs: simple (FR-1)\n- **O-2** A subcommand per format\n  - Trade-offs: extensible (NFR-1)\n- Recommendation: O-2, because it grows."
	noOptions   = "None left: the decisions below settle them."
	noDecisions = "None yet: no human chose an option."
	oneDecision = "- **TD-1** A subcommand per format (serves FR-1, NFR-1; agreed in @dev's comment: \"O-2\")\n  - Rationale: it grows."
	uncovered   = "- **FR-1** → not covered yet\n- **NFR-1** → not covered yet"
	allCovered  = "- **FR-1** → TD-1\n- **NFR-1** → TD-1"
)

// designDoc is a design with every section of the template; tag tells versions apart.
func designDoc(tag, options, decisions, coverage string) string {
	return fmt.Sprintf(`## Technical design

### Options under discussion
%s

### Agreed decisions
%s

### Architecture
Components (%s).

### Data and migration
None: no stored data.

### Test strategy
Table-driven tests.

### Coverage
%s

### Risks and open questions
- None.`, options, decisions, tag, coverage)
}

// designReply is an architect's report holding a design.
func designReply(summary, design string) agent.Result {
	return agent.Result{Text: "SUMMARY: " + summary + "\n\nDESIGN:\n" + design}
}

// designSetup is ticket #5 on feature@6, in the given state (a status label), whose body is the
// refined ticket with the author's request. The architect and the refiner are defined.
func designSetup(t *testing.T, runner agent.Runner, status string) (*forge.Memory, *Service) {
	t.Helper()
	mem, svc := setup(t, runner)
	cfg, err := agent.Load(fsys(map[string]string{
		"agents/assistant.yaml": "name: assistant\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true }\n",
		"agents/refiner.yaml":   "name: refiner\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, refine: true }\n",
		"agents/architect.yaml": "name: architect\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, design: true }\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents = cfg
	svc.AllowedUsers = []string{"dev"}
	svc.States = &StateRunner{Catalog: designCatalog(t), Project: project.Config{}, Work: &fakeWork{},
		Checks: func(context.Context, string, string) (string, error) {
			t.Error("a design runs no project check")
			return "", nil
		}}
	ctx := context.Background()
	for _, name := range []string{"status/refinement", "status/architecture", "status/todo", "status/split", "status/done", "workflow/feature@6"} {
		if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	mem.AddIssue(5, true, "workflow/feature@6", status)
	if err := mem.EditIssueBody(ctx, 5, refinedBody(refinement{Ticket: ticket("v1")}, originalRequest)); err != nil {
		t.Fatal(err)
	}
	return mem, svc
}

// withDesignBlock is the body of #5 with a design in it, in front of the original request.
func withDesignBlock(t *testing.T, mem *forge.Memory, rf refinement, design string) string {
	t.Helper()
	b := insertDesign(refinedBody(rf, originalRequest), renderDesign(design))
	if err := mem.EditIssueBody(context.Background(), 5, b); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestArchitectWritesTheDesignAfterTheTicket(t *testing.T) {
	ctx := context.Background()
	doc := designDoc("v1", twoOptions, noDecisions, uncovered)
	runner := &scriptRunner{replies: []agent.Result{designReply("Two options for the format.", doc)}}
	mem, svc := designSetup(t, runner, "status/architecture")
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	split := refinement{Ticket: ticket("v1"), Subtickets: []subticket{{Title: "Export open cards", Body: ticket("part 1")}}}
	before := refinedBody(split, originalRequest)
	if err := mem.EditIssueBody(ctx, 5, before); err != nil {
		t.Fatal(err)
	}

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("architect: %t %v", ran, err)
	}

	got := flatBody(t, mem, 5)
	if strings.Count(got, designBegin) != 1 || strings.Count(got, designEnd) != 1 || !strings.Contains(got, "- **O-1** A flat CLI") || strings.Contains(got, "**TD-") {
		t.Fatalf("the body holds one design with an option and no decision:\n%s", got)
	}
	if i, j, k, l := strings.Index(got, "(v1)"), strings.Index(got, designBegin), strings.Index(got, splitHeading), strings.Index(got, originalBegin); i >= j || j >= k || k >= l {
		t.Errorf("order must be ticket, design, split, original:\n%s", got)
	}
	if rest := strings.Replace(got, renderDesign(doc)+"\n\n", "", 1); rest != before {
		t.Errorf("everything but the design block stays byte for byte:\n%s", rest)
	}
	if is, _ := mem.GetIssue(ctx, 5); !is.HasLabel("status/architecture") || is.HasLabel("ai/working") {
		t.Errorf("the ticket stays in Architecture, idle: %v", is.Labels)
	}
	c := lastComment(mem, 5)
	for _, want := range []string{"designed this ticket", "Two options for the format.", "**Options still open**", "- **O-2** A subcommand per format", "**Not covered yet**", "- **NFR-1** → not covered yet", "`/ai approve`", "`/ai fix"} {
		if !strings.Contains(c, want) {
			t.Errorf("report misses %q:\n%s", want, c)
		}
	}
	for _, want := range []string{"### Refined ticket\n\n## Summary", "### Original request\n\n" + originalRequest, "#### Export open cards (written by the refiner)"} {
		if !strings.Contains(runner.tasks[0], want) {
			t.Errorf("first task misses %q:\n%s", want, runner.tasks[0])
		}
	}
	if strings.Contains(runner.tasks[0], "Current design") || strings.Contains(runner.tasks[0], "Proposed split") {
		t.Errorf("the first task has no design, and the split is not repeated with its markup:\n%s", runner.tasks[0])
	}
	if l := logs.String(); !strings.Contains(l, "design delivered") || !strings.Contains(l, "issue=5") || !strings.Contains(l, "agent=architect") {
		t.Errorf("the delivery is logged with issue and agent:\n%s", l)
	}
}

func TestArchitectNextRoundStartsFromTheDesignAndTheChoice(t *testing.T) {
	ctx := context.Background()
	first := designDoc("round 1", twoOptions, noDecisions, uncovered)
	second := designDoc("round 2", noOptions, oneDecision, allCovered)
	runner := &scriptRunner{replies: []agent.Result{designReply("Options.", first), designReply("Recorded O-2.", second)}}
	mem, svc := designSetup(t, runner, "status/architecture")

	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Fatal(err)
	}
	mem.AddComment(5, "dev", "/ai fix O-2, with the flag kept flat")
	if reply := command2(t, mem, svc, 5); !strings.Contains(reply, "designs this ticket again") {
		t.Fatalf("reply = %q", reply)
	}
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("second round: %t %v", ran, err)
	}

	task := runner.tasks[1]
	for _, want := range []string{"### Current design", "Components (round 1).", "/ai fix O-2, with the flag kept flat"} {
		if !strings.Contains(task, want) {
			t.Errorf("second task misses %q:\n%s", want, task)
		}
	}
	got := body(t, mem, 5)
	if strings.Count(got, designBegin) != 1 || !strings.Contains(got, "Components (round 2).") || strings.Contains(got, "round 1") || !strings.Contains(got, "**TD-1**") {
		t.Fatalf("the second design replaces the first:\n%s", got)
	}
	if c := lastComment(mem, 5); !strings.Contains(c, "No option is left open.") || !strings.Contains(c, "Every requirement is covered") {
		t.Errorf("report:\n%s", c)
	}
}

// command2 handles the pending commands of ticket n: the command is already posted.
func command2(t *testing.T, mem *forge.Memory, svc *Service, n int64) string {
	t.Helper()
	if _, err := svc.HandleIssue(context.Background(), n); err != nil {
		t.Fatal(err)
	}
	return lastComment(mem, n)
}

func TestArchitectKeepsTheIDsOfWhatDidNotChange(t *testing.T) {
	ctx := context.Background()
	opts := "- **O-1** A flat CLI\n- **O-3** A new idea"
	runner := &scriptRunner{replies: []agent.Result{designReply("Kept O-1.", designDoc("v2", opts, oneDecision, uncovered))}}
	mem, svc := designSetup(t, runner, "status/architecture")
	withDesignBlock(t, mem, refinement{Ticket: ticket("v1")}, designDoc("v1", "- **O-1** A flat CLI\n- **O-2** Another", oneDecision, uncovered))

	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Fatal(err)
	}
	got := body(t, mem, 5)
	if !strings.Contains(got, "- **O-1** A flat CLI") || !strings.Contains(got, "- **O-3** A new idea") || !strings.Contains(got, "**TD-1**") || strings.Contains(got, "Another") {
		t.Fatalf("the body:\n%s", got)
	}
}

func TestArchitectReadsTheCurrentDesignAsTheHumanLeftIt(t *testing.T) {
	tests := []struct {
		name        string
		edit        func(b string) string
		wantCurrent bool
		want        string
	}{
		{name: "edited by hand", edit: func(b string) string {
			return strings.Replace(b, "Components (v1).", "Components (EDITED BY HAND).", 1)
		}, wantCurrent: true, want: "EDITED BY HAND"},
		{name: "markers removed", edit: func(b string) string {
			return strings.NewReplacer(designBegin, "", designEnd, "").Replace(b)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{replies: []agent.Result{designReply("Again.", designDoc("v2", twoOptions, noDecisions, uncovered))}}
			mem, svc := designSetup(t, runner, "status/architecture")
			b := withDesignBlock(t, mem, refinement{Ticket: ticket("v1")}, designDoc("v1", twoOptions, noDecisions, uncovered))
			if err := mem.EditIssueBody(ctx, 5, tt.edit(b)); err != nil {
				t.Fatal(err)
			}

			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("architect: %t %v", ran, err)
			}
			task := runner.tasks[0]
			if has := strings.Contains(task, "### Current design"); has != tt.wantCurrent {
				t.Errorf("current design in the task = %t, want %t:\n%s", has, tt.wantCurrent, task)
			}
			if tt.want != "" && !strings.Contains(task, tt.want) {
				t.Errorf("the task misses %q:\n%s", tt.want, task)
			}
		})
	}
}

func TestArchitectAsksBeforeDesigning(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "NEEDS_INPUT: 1. You chose O-7, which does not exist: (a) O-1 (b) O-2; I would pick (a)."},
		designReply("Answered.", designDoc("answered", twoOptions, noDecisions, uncovered)),
	}}
	mem, svc := designSetup(t, runner, "status/architecture")
	before := body(t, mem, 5)

	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if is, _ := mem.GetIssue(ctx, 5); !is.HasLabel("ai/needs-input") || body(t, mem, 5) != before {
		t.Fatalf("a question leaves the body alone and sets ai/needs-input: %v", is.Labels)
	}
	if q := lastComment(mem, 5); !strings.Contains(q, "which does not exist") || !strings.Contains(q, questionMarker) {
		t.Fatalf("question = %q", q)
	}

	mem.AddComment(5, "dev", "(a)")
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("resume: %t %v", ran, err)
	}
	if !strings.Contains(runner.tasks[1], "Answer to your question, from @dev") || !strings.Contains(body(t, mem, 5), "(answered)") {
		t.Fatalf("the answer resumes the run:\n%s", runner.tasks[1])
	}
}

func TestArchitectReportsAreCheckedAgainstTheTemplate(t *testing.T) {
	good := designDoc("fixed", twoOptions, noDecisions, uncovered)
	noCoverage := strings.Replace(designDoc("x", twoOptions, noDecisions, uncovered), "### Coverage", "### Requirements", 1)
	withMarker := designDoc("x", twoOptions, noDecisions, uncovered) + "\n" + originalEnd
	tests := []struct {
		name      string
		replies   []string
		wantBody  string // a substring of the final body; empty: unchanged
		wantRetry string // a substring of the second task
		wantFail  string // a substring of the failure comment
	}{
		{
			name:      "no DESIGN section, then a report",
			replies:   []string{"I think the design is fine.", "DESIGN:\n" + good},
			wantBody:  "(fixed)",
			wantRetry: "no `DESIGN:` section",
		},
		{
			name:      "a missing section is named",
			replies:   []string{"DESIGN:\n" + noCoverage, "DESIGN:\n" + good},
			wantBody:  "(fixed)",
			wantRetry: "lacks the sections `### Coverage`",
		},
		{
			name:      "an engine marker is refused",
			replies:   []string{"DESIGN:\n" + withMarker, "DESIGN:\n" + good},
			wantBody:  "(fixed)",
			wantRetry: "must not contain the engine marker",
		},
		{
			name:     "two unusable reports fail the run",
			replies:  []string{"no report", "still no report"},
			wantFail: "no usable design",
		},
		{
			name:     "a section still missing fails the run",
			replies:  []string{"DESIGN:\n" + noCoverage, "DESIGN:\n" + noCoverage},
			wantFail: "lacks the sections `### Coverage`",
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
			mem, svc := designSetup(t, runner, "status/architecture")
			var logs bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
			before := body(t, mem, 5)

			if _, err := svc.RunState(ctx, 5); err != nil {
				t.Fatal(err)
			}
			got := body(t, mem, 5)
			if tt.wantBody == "" && got != before {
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
				if l := logs.String(); !strings.Contains(l, "state run failed") || !strings.Contains(l, "issue=5") || !strings.Contains(l, "agent=architect") {
					t.Errorf("the failure is logged with issue and agent:\n%s", l)
				}
			}
		})
	}
}

func TestArchitectDoesNotStartOnATicketThatWasNeverRefined(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{}
	mem, svc := designSetup(t, runner, "status/architecture")
	if err := mem.EditIssueBody(ctx, 5, originalRequest); err != nil {
		t.Fatal(err)
	}

	for round := 1; round <= 2; round++ {
		if ran, err := svc.RunState(ctx, 5); err != nil || ran {
			t.Fatalf("round %d: RunState = %t, %v", round, ran, err)
		}
	}
	if len(runner.tasks) != 0 {
		t.Fatalf("no agent runs: %q", runner.tasks)
	}
	if n := len(mem.Comments[5]); n != 1 || !strings.Contains(lastComment(mem, 5), "needs refinement first") {
		t.Fatalf("one notice, said once: %q", mem.Comments[5])
	}
	if is, _ := mem.GetIssue(ctx, 5); is.HasLabel("ai/failed") || is.HasLabel("ai/needs-input") {
		t.Errorf("this is not a failed run: %v", is.Labels)
	}
}

func TestArchitectStopsAtTheTicketBudget(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{}
	mem, svc := designSetup(t, runner, "status/architecture")
	budget := 1.0
	svc.States.Project.TicketBudgetUSD = &budget
	mem.AddComment(5, "ai-bot", "report\n\n<sub>refiner · m · 9 turns · 3s · 1 in / 2 out tokens · ~$1.20 · [run](https://git/run/2)</sub>")

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran || len(runner.tasks) != 0 {
		t.Fatalf("RunState = %t, %v; agent runs %d", ran, err, len(runner.tasks))
	}
	if is, _ := mem.GetIssue(ctx, 5); !is.HasLabel("ai/failed") || !strings.Contains(lastComment(mem, 5), "Ticket budget reached") {
		t.Fatalf("labels %v, comment %q", is.Labels, lastComment(mem, 5))
	}
}

func TestRefinerKeepsTheDesignBlock(t *testing.T) {
	ctx := context.Background()
	design := designDoc("kept", twoOptions, noDecisions, uncovered)
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "SUMMARY: Reworded.\n\nTICKET:\n" + ticket("v2") + "\n\nSUBTICKET: Export open cards\n" + ticket("part 1") + "\n\nAfter: none"},
	}}
	mem, svc := designSetup(t, runner, "status/refinement")
	withDesignBlock(t, mem, refinement{Ticket: ticket("v1")}, design)
	block := renderDesign(design)

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("refiner: %t %v", ran, err)
	}

	if strings.Contains(runner.tasks[0], "Technical design") || strings.Contains(runner.tasks[0], designBegin) {
		t.Errorf("the refiner is not shown the design:\n%s", runner.tasks[0])
	}
	got := body(t, mem, 5)
	if strings.Count(got, block) != 1 || !strings.Contains(got, "(v2)") || strings.Contains(got, "(v1)") {
		t.Fatalf("the refined ticket is new, the design block is the same:\n%s", got)
	}
	if i, j, k, l := strings.Index(got, "(v2)"), strings.Index(got, designBegin), strings.Index(got, splitHeading), strings.Index(got, originalBegin); i >= j || j >= k || k >= l {
		t.Errorf("order must be ticket, design, split, original:\n%s", got)
	}
}

func TestDesignBlockHelpers(t *testing.T) {
	ticketOnly := refinedBody(refinement{Ticket: "## Summary\nT."}, "The request.")
	withSplit := refinedBody(refinement{Ticket: "## Summary\nT.", Subtickets: []subticket{{Title: "P", Body: "## Summary\nP."}}}, "The request.")
	block := renderDesign("## Technical design\nD.")
	tests := []struct {
		name string
		body string
		want string
	}{
		{name: "no split", body: ticketOnly, want: "## Summary\nT.\n\n" + block + "\n\n" + originalBegin},
		{name: "before the split", body: withSplit, want: "## Summary\nT.\n\n" + block + "\n\n" + splitHeading},
		{name: "no original block", body: "## Summary\nT.", want: "## Summary\nT.\n\n" + block + "\n\n"},
		{name: "no ticket at all", body: "", want: block + "\n\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := insertDesign(tt.body, block)
			if !strings.Contains(got, tt.want) {
				t.Fatalf("insertDesign =\n%q\nwant it to contain\n%q", got, tt.want)
			}
			if again := insertDesign(got, renderDesign("## Technical design\nD.")); again != got {
				t.Errorf("replacing the block with itself changes the body:\n%q", again)
			}
			if text, ok := currentDesign(got); !ok || text != "## Technical design\nD." {
				t.Errorf("currentDesign = %q, %t", text, ok)
			}
			if rest := withoutDesign(got); strings.Contains(rest, designBegin) {
				t.Errorf("withoutDesign keeps the block:\n%s", rest)
			}
		})
	}
	// A block in the author's original request is not the design.
	if _, ok := currentDesign(ticketOnly + "\n" + designBegin + "\nx\n" + designEnd); ok {
		t.Errorf("a block after the original request is not the design")
	}
	if got := refinedTicket(insertDesign(withSplit, block)); got != "## Summary\nT." {
		t.Errorf("refinedTicket = %q", got)
	}
}

func TestParseDesign(t *testing.T) {
	tests := []struct {
		name        string
		text        string
		wantOK      bool
		wantSummary string
		wantDesign  string
	}{
		{name: "no DESIGN", text: "SUMMARY: x\n\nhello"},
		{name: "empty DESIGN", text: "DESIGN:\n\n"},
		{name: "summary and design", text: "Preamble.\nSUMMARY: Settled.\n\nDESIGN:\n## Technical design\nA.\n", wantOK: true, wantSummary: "Settled.", wantDesign: "## Technical design\nA."},
		{name: "wrapped in a fence", text: "```\nSUMMARY: s\nDESIGN:\n## Technical design\nB.\n```", wantOK: true, wantSummary: "s", wantDesign: "## Technical design\nB."},
		{name: "a SUMMARY line inside the design is design", text: "DESIGN:\n## Technical design\nSUMMARY: not a summary", wantOK: true, wantDesign: "## Technical design\nSUMMARY: not a summary"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseDesign(tt.text)
			if ok != tt.wantOK {
				t.Fatalf("ok = %t, want %t (%+v)", ok, tt.wantOK, got)
			}
			if ok && (got.Summary != tt.wantSummary || got.Design != tt.wantDesign) {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestOpenOptionsAndUncoveredRequirements(t *testing.T) {
	d := designDoc("x", twoOptions, noDecisions, uncovered)
	if got := openOptions(d); len(got) != 2 || got[0] != "- **O-1** A flat CLI" {
		t.Errorf("openOptions = %q", got)
	}
	if got := uncoveredRequirements(d); len(got) != 2 || got[1] != "- **NFR-1** → not covered yet" {
		t.Errorf("uncovered = %q", got)
	}
	if d := designDoc("x", noOptions, oneDecision, allCovered); len(openOptions(d)) != 0 || len(uncoveredRequirements(d)) != 0 {
		t.Errorf("nothing open, nothing uncovered: %q %q", openOptions(d), uncoveredRequirements(d))
	}
}
