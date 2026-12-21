package dispatch

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// approveStartWorkflows are moveWorkflows, feature@9 as published but for its parent branch (a split
// closes when its parts are done, as on feature@6), and plain@1, whose approved state has no `/ai
// start` move.
func approveStartWorkflows() fstest.MapFS {
	fs := fstest.MapFS{}
	for name, f := range moveWorkflows {
		fs[name] = f
	}
	fs["feature/v9.yaml"] = &fstest.MapFile{Data: []byte(`
name: feature
version: 9
board: Feature
closed_state: done
split_state: split
states:
  - { id: refinement,   label: status/refinement,   column: Refinement,   on_enter: refiner }
  - { id: architecture, label: status/architecture, column: Architecture, on_enter: architect }
  - { id: todo,         label: status/todo,         column: Todo }
  - { id: in-progress,  label: status/in-progress,  column: In Progress,  on_enter: implementer }
  - { id: in-review,    label: status/in-review,    column: In Review,    on_enter: reviewer }
  - { id: split,        label: status/split,        column: Split }
  - { id: done,         label: status/done,         column: Done }
transitions:
  - { from: refinement,   to: todo,         by: human }
  - { from: refinement,   to: architecture, by: human }
  - { from: architecture, to: todo,         by: human }
  - { from: architecture, to: refinement,   by: human }
  - { from: todo,         to: refinement,   by: human }
  - { from: todo,         to: architecture, by: human }
  - { from: todo,         to: in-progress,  by: human }
  - { from: in-progress,  to: todo,         by: human }
  - { from: in-progress,  to: in-review,    by: [agent:implementer, human] }
  - { from: in-review,    to: in-progress,  by: [agent:reviewer, human] }
  - { from: in-review,    to: done,         by: [human, event:pr_merged] }
  - { from: refinement,   to: split,        by: event:split_approved }
  - { from: architecture, to: split,        by: event:split_approved }
  - { from: split,        to: done,         by: event:parts_done }
  - { from: refinement,   to: architecture, by: event:design_required }
`)}
	fs["plain/v1.yaml"] = &fstest.MapFile{Data: []byte(`
name: plain
version: 1
board: Plain
closed_state: done
states:
  - { id: refinement, label: status/refinement, column: Refinement, on_enter: refiner }
  - { id: todo,       label: status/todo,       column: Todo }
  - { id: done,       label: status/done,       column: Done }
transitions:
  - { from: refinement, to: todo, by: human }
  - { from: todo,       to: done, by: human }
`)}
	return fs
}

// approveStartSetup is moveSetup with the workflows of approveStartWorkflows and the refiner, the
// architect and the implementer defined; #5 gets the body.
func approveStartSetup(t *testing.T, ref, status, body string, extra ...string) (*forge.Memory, *Service, *scriptRunner) {
	t.Helper()
	mem, svc, runner := moveSetup(t, ref, status, extra...)
	cat, err := workflow.LoadCatalog(approveStartWorkflows())
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := agent.Load(fsys(map[string]string{
		"agents/refiner.yaml":     "name: refiner\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, refine: true }\n",
		"agents/architect.yaml":   "name: architect\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, design: true }\n",
		"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents, svc.States.Catalog = cfg, cat
	if err := mem.EditIssueBody(context.Background(), 5, body); err != nil {
		t.Fatal(err)
	}
	return mem, svc, runner
}

// repliesTo counts the bot's replies to the newest command on issue n.
func repliesTo(t *testing.T, mem *forge.Memory, n int64) int {
	t.Helper()
	comments, err := mem.ListComments(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	var cmd int64
	for _, c := range comments {
		if c.Author == "dev" {
			cmd = c.ID
		}
	}
	count := 0
	for _, c := range comments {
		if c.Author == mem.Bot && strings.Contains(c.Body, fmt.Sprintf("<!-- ai-harness:reply-to=%d -->", cmd)) {
			count++
		}
	}
	return count
}

func TestApproveStart(t *testing.T) {
	refined := refinedBody(refinement{Ticket: ticket("v1")}, originalRequest)
	tests := []struct {
		name      string
		ref       string
		status    string
		body      string
		labels    []string
		command   string
		failLabel string // a label the forge refuses to add
		want      string // #5's status after the command
		reply     []string
		notReply  []string
		runs      string // the agent that runs on #5 next, "" for none
		effort    string // its effort
	}{
		{
			name: "a refined ticket with a not-needed verdict (AC-1, AC-2)", ref: "feature@9", status: "refinement",
			body: verdictTicketBody(notNeededLine, "", false), command: "/ai approve --start", want: "status/in-progress",
			reply:    []string{"✅ Approved and started: the ticket moves to **Todo**, then to **In Progress**.", "The `implementer` agent works in this state", "The refiner judged that no design is needed"},
			notReply: []string{"change nothing", "Not started"},
			runs:     "implementer",
		},
		{
			name: "flags before --start go to the implementer (AC-4)", ref: "feature@9", status: "refinement",
			body: verdictTicketBody(notNeededLine, "", false), command: "/ai approve --effort max --start", want: "status/in-progress",
			reply:    []string{"✅ Approved and started"},
			notReply: []string{"change nothing"},
			runs:     "implementer", effort: "max",
		},
		{
			name: "--start before the flags", ref: "feature@9", status: "refinement",
			body: refined, command: "/ai approve --start --effort high", want: "status/in-progress",
			runs: "implementer", effort: "high",
		},
		{
			name: "a required verdict goes to Architecture, unstarted (AC-7)", ref: "feature@9", status: "refinement",
			body: verdictTicketBody(requiredLine, "", false), command: "/ai approve --start", want: "status/architecture",
			reply: []string{"✅ Approved, and sent to **Architecture**", "The `architect` agent works in this state",
				"Not started (`--start`): the ticket goes to **Architecture** first. Once the architect's design is in, `/ai approve --start` there approves and starts it."},
		},
		{
			name: "a paused ticket moves on and waits for /ai resume (AC-9)", ref: "feature@9", status: "refinement",
			body: refined, labels: []string{"ai/paused"}, command: "/ai approve --start", want: "status/in-progress",
			reply:    []string{"✅ Approved and started", "The ticket is paused (`ai/paused`): no agent starts until `/ai resume`."},
			notReply: []string{"The `implementer` agent works"},
		},
		{
			name: "a bug in Confirm moves to Fix (AC-10)", ref: "bug@1", status: "confirm",
			command: "/ai approve --start", want: "status/in-progress",
			reply: []string{"Moved from **Confirm** to **Fix**", "The `implementer` agent works in this state"},
			runs:  "implementer",
		},
		{
			name: "nothing to start in the approved state (AC-11)", ref: "plain@1", status: "refinement",
			body: refined, command: "/ai approve --start", want: "status/todo",
			reply: []string{"✅ Approved: the ticket moves to **Todo**.", "Nothing to start (`--start`): workflow `plain@1` has no `/ai start` move out of **Todo**."},
		},
		{
			name: "a start that fails leaves the ticket approved (AC-12)", ref: "feature@9", status: "refinement",
			body: refined, command: "/ai approve --effort max --start", failLabel: "status/in-progress", want: "status/todo",
			reply: []string{"✅ Approved: the ticket moves to **Todo**.", "Not started: the move to **In Progress** failed: HTTP 500",
				"The ticket stays approved in **Todo**: comment `/ai start` to start it.", "its flags (`--model`, `--effort`, `--budget`) change nothing"},
		},
		{
			name: "a wrong flag refuses the command (AC-13)", ref: "feature@9", status: "refinement",
			body: refined, command: "/ai approve --budget abc --start", want: "status/refinement",
			reply: []string{"`--budget`: \"abc\" is not an amount of dollars", "nothing was done"},
		},
		{
			name: "--start with a value is refused", ref: "feature@9", status: "refinement",
			body: refined, command: "/ai approve --start=now", want: "status/refinement",
			reply: []string{"`--start` takes no value", "nothing was done"},
		},
		{
			name: "without --start, as before (NFR-1)", ref: "feature@9", status: "refinement",
			body: refined, command: "/ai approve", want: "status/todo",
			reply:    []string{"✅ Approved: the ticket moves to **Todo**."},
			notReply: []string{"started", "Not started", "Nothing to start"},
		},
		{
			name: "feature@5 starts too (NFR-1)", ref: "feature@5", status: "refinement",
			body: refined, command: "/ai approve --start", want: "status/in-progress",
			reply: []string{"✅ Approved and started: the ticket moves to **Todo**, then to **In Progress**."},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc, runner := approveStartSetup(t, tt.ref, tt.status, tt.body, tt.labels...)
			if tt.failLabel != "" {
				svc.T = &labelsFail{Memory: mem, label: tt.failLabel}
			}
			runner.replies = []agent.Result{{Text: "COMMIT: feat: x (#5)\n\nDid it." + coverageOfRefined}}

			reply := command(t, mem, svc, tt.command)

			if got := statusOf(t, mem); got != tt.want {
				t.Errorf("#5 is in %s, want %s:\n%s", got, tt.want, reply)
			}
			if n := repliesTo(t, mem, 5); n != 1 {
				t.Errorf("%d replies to the command, want 1", n)
			}
			for _, w := range tt.reply {
				if !strings.Contains(reply, w) {
					t.Errorf("reply misses %q:\n%s", w, reply)
				}
			}
			for _, w := range tt.notReply {
				if strings.Contains(reply, w) {
					t.Errorf("reply has %q:\n%s", w, reply)
				}
			}
			if tt.runs == "" {
				return
			}
			svc.T = mem
			if _, err := svc.RunState(ctx, 5); err != nil {
				t.Fatal(err)
			}
			if len(runner.agents) != 1 || runner.agents[0].Name != tt.runs || runner.agents[0].Effort != tt.effort {
				t.Fatalf("runs = %+v, want one %s run with effort %q", runner.agents, tt.runs, tt.effort)
			}
		})
	}
}

func TestApproveStartOnAPausedTicketRunsNoAgent(t *testing.T) {
	mem, svc, runner := approveStartSetup(t, "feature@9", "refinement", refinedBody(refinement{Ticket: ticket("v1")}, originalRequest), "ai/paused")
	command(t, mem, svc, "/ai approve --start")

	if ran, err := svc.RunState(context.Background(), 5); err != nil || ran || len(runner.tasks) != 0 { // AC-9
		t.Fatalf("RunState = %t, %v; runs %d", ran, err, len(runner.tasks))
	}
}

func TestApproveStartIsLoggedAsAStart(t *testing.T) {
	mem, svc, _ := approveStartSetup(t, "feature@9", "refinement", refinedBody(refinement{Ticket: ticket("v1")}, originalRequest))
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))

	command(t, mem, svc, "/ai approve --start")

	if want := `msg="ticket moved by command" issue=5 from=todo to=in-progress author=dev`; !strings.Contains(logs.String(), want) { // NFR-3
		t.Errorf("log lacks %q:\n%s", want, logs.String())
	}
}

func TestApproveStartAgainIsRefused(t *testing.T) {
	mem, svc, _ := approveStartSetup(t, "feature@9", "refinement", refinedBody(refinement{Ticket: ticket("v1")}, originalRequest))
	command(t, mem, svc, "/ai approve --start")

	reply := command(t, mem, svc, "/ai approve --start")

	if got := statusOf(t, mem); got != "status/in-progress" { // AC-14
		t.Errorf("#5 moved to %s", got)
	}
	if !strings.Contains(reply, "This ticket is in **In Progress**") {
		t.Errorf("reply:\n%s", reply)
	}
}

func TestApproveStartLeavesABlockedPartInTodo(t *testing.T) {
	ctx := context.Background()
	mem, svc, _ := approveStartSetup(t, "feature@6", "split", "parent")
	p := newPart(t, mem, "Second", "refinement")
	if err := mem.EditIssueBody(ctx, p, refinedBody(refinement{Ticket: ticket("p")}, originalRequest)); err != nil {
		t.Fatal(err)
	}
	mem.AddIssue(20, true)
	markBlockedBy(t, mem, p, 20)

	reply := commandOn(t, mem, svc, p, "/ai approve --effort max --start")

	if got := statusOfIssue(t, mem, p); got != "status/todo" { // AC-8
		t.Errorf("part is in %s", got)
	}
	for _, w := range []string{"✅ Approved: the ticket moves to **Todo**.", "⏳ Not started: this part of #5 waits for #20, the open issues that block it, so it stays in **Todo**.",
		"its flags (`--model`, `--effort`, `--budget`) change nothing"} {
		if !strings.Contains(reply, w) {
			t.Errorf("reply misses %q:\n%s", w, reply)
		}
	}
	if someComment(mem, p, "<!-- ai-harness:override") {
		t.Error("a part left waiting recorded its flags")
	}
}

func TestApproveStartWhenTheBlockersCannotBeRead(t *testing.T) {
	ctx := context.Background()
	mem, svc, _ := approveStartSetup(t, "feature@6", "split", "parent")
	p := newPart(t, mem, "Second", "refinement")
	if err := mem.EditIssueBody(ctx, p, refinedBody(refinement{Ticket: ticket("p")}, originalRequest)); err != nil {
		t.Fatal(err)
	}
	svc.T = blockersFail{Memory: mem, of: p}

	reply := commandOn(t, mem, svc, p, "/ai approve --start")

	if got := statusOfIssue(t, mem, p); got != "status/todo" {
		t.Errorf("part is in %s", got)
	}
	if !strings.Contains(reply, "Not started: the blockers of this ticket could not be read (") || !strings.Contains(reply, "Comment `/ai start` to start it.") {
		t.Errorf("reply:\n%s", reply)
	}
}

func TestApproveStartOnASplitStartsThePartsNothingBlocks(t *testing.T) {
	ctx := context.Background()
	mem, svc, _ := approveStartSetup(t, "feature@6", "architecture", "")
	body := refinedBody(refinement{Ticket: ticket("parent"), Subtickets: orderedParts(map[string]string{"A": "none", "B": "none", "C": "A"}, "A", "B", "C")}, originalRequest)
	if err := mem.EditIssueBody(ctx, 5, insertDesign(body, renderDesign(designDoc("v1", twoOptions, noDecisions, uncovered)))); err != nil {
		t.Fatal(err)
	}

	reply := command(t, mem, svc, "/ai approve --effort max --start")

	got := parts(t, mem)
	for title, want := range map[string]string{"A": "status/in-progress", "B": "status/in-progress", "C": "status/todo"} { // AC-3
		if s := statusOfIssue(t, mem, got[title].Number); s != want {
			t.Errorf("part %s is in %s, want %s", title, s, want)
		}
	}
	a, b, c := got["A"].Number, got["B"].Number, got["C"].Number
	for _, w := range []string{
		"✅ Approved and split into 3 tickets, each in **Todo**", "Started:",
		fmt.Sprintf("- #%d A: moved from **Todo** to **In Progress**; the `implementer` agent starts.", a),
		"Not started:", fmt.Sprintf("- #%d C: waits for #%d.", c, a),
		"The agent of each started part reports in a comment on the part.",
		fmt.Sprintf("<!-- ai-harness:waiting #%d -->", c),
	} {
		if !strings.Contains(reply, w) {
			t.Errorf("reply misses %q:\n%s", w, reply)
		}
	}
	if strings.Contains(reply, "change nothing") {
		t.Errorf("the flags went to the started parts:\n%s", reply)
	}
	if want := []openedPart{{ticket: 5, part: a}, {ticket: 5, part: b}}; !slices.Equal(svc.opened, want) {
		t.Errorf("parts queued for their agents = %v, want %v", svc.opened, want)
	}
	if !someComment(mem, a, "ai-harness:override agent=implementer") || someComment(mem, c, "ai-harness:override") {
		t.Error("the flags are recorded for the started parts only (FR-5)")
	}
	if n := repliesTo(t, mem, 5); n != 1 {
		t.Errorf("%d replies to the command, want 1", n)
	}
}

func TestStartFlagIsRefusedOnOtherCommands(t *testing.T) {
	for _, text := range []string{"/ai start --start", "/ai fix --start text", "/ai retry --effort high --start", "/ai stop --start", "/ai resume --start", "/ai ask --start where?"} {
		t.Run(text, func(t *testing.T) {
			ctx := context.Background()
			mem, svc, runner := moveSetup(t, "feature@6", "todo")

			reply := command(t, mem, svc, text)

			if !strings.Contains(reply, "only `/ai approve` takes `--start`") || !strings.Contains(reply, "nothing was done") { // AC-6
				t.Errorf("reply:\n%s", reply)
			}
			is, err := mem.GetIssue(ctx, 5)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(is.Labels, []string{"workflow/feature@6", "status/todo"}) || len(runner.tasks) != 0 {
				t.Errorf("labels %v, runs %d: nothing moves", is.Labels, len(runner.tasks))
			}
		})
	}
}

func TestFlagsIn(t *testing.T) {
	tests := []struct {
		args string
		want map[string]string
	}{
		{"", map[string]string{}},
		{"text --start", map[string]string{}},
		{"--start", map[string]string{"start": ""}},
		{"--start --rounds 2 rest", map[string]string{"start": "", "rounds": "2"}},
		{"--effort --start", map[string]string{"effort": "", "start": ""}},
		{"--model x --rounds", map[string]string{"model": "x", "rounds": ""}},
		{"--rounds= --start=x", map[string]string{"rounds": "", "start": ""}},
	}
	for _, tt := range tests {
		t.Run(tt.args, func(t *testing.T) {
			got := flagsIn(tt.args)
			if len(got) != len(tt.want) {
				t.Fatalf("flagsIn(%q) = %v, want %v", tt.args, got, tt.want)
			}
			for k, v := range tt.want {
				if g, ok := got[k]; !ok || g != v {
					t.Errorf("flagsIn(%q) = %v, want %v", tt.args, got, tt.want)
				}
			}
		})
	}
}
