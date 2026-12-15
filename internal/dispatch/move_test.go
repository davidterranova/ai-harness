package dispatch

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// moveWorkflows are the published versions the move commands must work on (NFR-4), as the
// repository ships them.
var moveWorkflows = fstest.MapFS{
	"feature/v4.yaml": {Data: []byte(`
name: feature
version: 4
board: Feature
closed_state: done
states:
  - { id: todo,        label: status/todo,        column: Todo }
  - { id: in-progress, label: status/in-progress, column: In Progress, on_enter: implementer }
  - { id: in-review,   label: status/in-review,   column: In Review,   on_enter: reviewer }
  - { id: done,        label: status/done,        column: Done }
transitions:
  - { from: todo,        to: in-progress, by: human }
  - { from: in-progress, to: todo,        by: human }
  - { from: in-progress, to: in-review,   by: [agent:implementer, human] }
  - { from: in-review,   to: in-progress, by: [agent:reviewer, human] }
  - { from: in-review,   to: done,        by: [human, event:pr_merged] }
`)},
	"feature/v5.yaml": {Data: []byte(`
name: feature
version: 5
board: Feature
closed_state: done
states:
  - { id: refinement,  label: status/refinement,  column: Refinement,  on_enter: refiner }
  - { id: todo,        label: status/todo,        column: Todo }
  - { id: in-progress, label: status/in-progress, column: In Progress, on_enter: implementer }
  - { id: in-review,   label: status/in-review,   column: In Review,   on_enter: reviewer }
  - { id: done,        label: status/done,        column: Done }
transitions:
  - { from: refinement,  to: todo,        by: human }
  - { from: todo,        to: refinement,  by: human }
  - { from: todo,        to: in-progress, by: human }
  - { from: in-progress, to: todo,        by: human }
  - { from: in-progress, to: in-review,   by: [agent:implementer, human] }
  - { from: in-review,   to: in-progress, by: [agent:reviewer, human] }
  - { from: in-review,   to: done,        by: [human, event:pr_merged] }
`)},
	"feature/v6.yaml": {Data: []byte(`
name: feature
version: 6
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
`)},
	"bug/v1.yaml": {Data: []byte(`
name: bug
version: 1
board: Bugs
closed_state: done
states:
  - { id: triage,      label: status/triage,      column: Triage }
  - { id: reproduce,   label: status/reproduce,   column: Reproduce, on_enter: reproducer }
  - { id: confirm,     label: status/confirm,     column: Confirm }
  - { id: in-progress, label: status/in-progress, column: Fix,       on_enter: implementer }
  - { id: in-review,   label: status/in-review,   column: In Review, on_enter: reviewer }
  - { id: done,        label: status/done,        column: Done }
transitions:
  - { from: triage,      to: reproduce,   by: human }
  - { from: reproduce,   to: triage,      by: human }
  - { from: reproduce,   to: confirm,     by: [agent:reproducer, human] }
  - { from: confirm,     to: reproduce,   by: human }
  - { from: confirm,     to: in-progress, by: human }
  - { from: in-progress, to: confirm,     by: human }
  - { from: in-progress, to: in-review,   by: [agent:implementer, human] }
  - { from: in-review,   to: in-progress, by: [agent:reviewer, human] }
  - { from: in-review,   to: done,        by: [human, event:pr_merged] }
`)},
}

// moveSetup is ticket #5 of a workflow version ("feature@6") in a status ("todo"), with extra labels.
func moveSetup(t *testing.T, ref, status string, extra ...string) (*forge.Memory, *Service, *scriptRunner) {
	t.Helper()
	runner := &scriptRunner{}
	mem, svc := setup(t, runner)
	cat, err := workflow.LoadCatalog(moveWorkflows)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := agent.Load(fsys(map[string]string{
		"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
		"agents/architect.yaml":   "name: architect\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, design: true }\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents = cfg
	svc.AllowedUsers = []string{"dev"}
	svc.States = &StateRunner{Catalog: cat, Project: project.Config{}, Work: &fakeWork{changed: [][]string{{"f.go"}}},
		Checks: func(context.Context, string, string) (string, error) { return "", nil }}
	ctx := context.Background()
	for _, name := range []string{"status/triage", "status/reproduce", "status/confirm", "status/refinement", "status/architecture",
		"status/todo", "status/in-progress", "status/in-review", "status/split", "status/done"} {
		if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"workflow/" + ref, "harness/ignore"} {
		if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	mem.AddIssue(5, true, append([]string{"workflow/" + ref, "status/" + status}, extra...)...)
	return mem, svc, runner
}

// statusOf returns the status label of #5.
func statusOf(t *testing.T, mem *forge.Memory) string {
	t.Helper()
	is, err := mem.GetIssue(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range is.Labels {
		if strings.HasPrefix(l, "status/") {
			return l
		}
	}
	return ""
}

func TestMoveCommandsMoveTheTicket(t *testing.T) {
	tests := []struct {
		name, ref, from, command, want string
	}{
		{"start (feature@6)", "feature@6", "todo", "/ai start", "status/in-progress"},
		{"start (feature@4)", "feature@4", "todo", "/ai start", "status/in-progress"},
		{"design from Refinement", "feature@6", "refinement", "/ai design", "status/architecture"},
		{"design from Todo", "feature@6", "todo", "/ai design", "status/architecture"},
		{"refine from Architecture", "feature@6", "architecture", "/ai refine", "status/refinement"},
		{"refine from Todo", "feature@5", "todo", "/ai refine", "status/refinement"},
		{"reproduce from Confirm", "bug@1", "confirm", "/ai reproduce", "status/reproduce"},
		{"reproduce from Triage", "bug@1", "triage", "/ai reproduce", "status/reproduce"},
		{"approve a confirmed bug", "bug@1", "confirm", "/ai approve", "status/in-progress"},
		{"back from In Progress (feature)", "feature@5", "in-progress", "/ai back", "status/todo"},
		{"back from Fix (bug)", "bug@1", "in-progress", "/ai back", "status/confirm"},
		{"back from Reproduce (bug)", "bug@1", "reproduce", "/ai back", "status/triage"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc, _ := moveSetup(t, tt.ref, tt.from)
			reply := command(t, mem, svc, tt.command)
			if got := statusOf(t, mem); got != tt.want {
				t.Fatalf("status = %s, want %s; reply:\n%s", got, tt.want, reply)
			}
			if n := len(mem.Comments[5]); n != 2 {
				t.Errorf("the thread has %d comments, want the command and one reply", n)
			}
			if !strings.Contains(reply, "✅ Moved from") || !strings.Contains(reply, "Next possible actions") || !strings.HasSuffix(strings.TrimSpace(reply), "<!-- /ai-harness:next -->") {
				t.Errorf("the reply names the move and ends with the block:\n%s", reply)
			}
		})
	}
}

func TestMoveCommandsChangeNothingWhereThereIsNoMove(t *testing.T) {
	tests := []struct {
		name, ref, from, command string
		extra                    []string
		want                     []string
	}{
		{name: "design from Todo of feature@5", ref: "feature@5", from: "todo", command: "/ai design",
			want: []string{"`/ai start`", "`/ai refine`"}},
		{name: "a state with no command", ref: "feature@6", from: "split", command: "/ai design",
			want: []string{"no `/ai` command that moves a ticket out of **Split**"}},
		{name: "start on a split ticket with no parts", ref: "feature@6", from: "split", command: "/ai start",
			want: []string{"it has no parts to start"}},
		{name: "back where nothing is behind", ref: "feature@6", from: "todo", command: "/ai back",
			want: []string{"`/ai start`"}},
		{name: "already in the target state", ref: "feature@6", from: "in-progress", command: "/ai start",
			want: []string{"already in **In Progress**"}},
		{name: "an agent is working", ref: "feature@5", from: "in-progress", command: "/ai back", extra: []string{"ai/working"},
			want: []string{"/ai stop"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc, _ := moveSetup(t, tt.ref, tt.from, tt.extra...)
			before := statusOf(t, mem)
			reply := command(t, mem, svc, tt.command)
			if got := statusOf(t, mem); got != before {
				t.Errorf("status changed from %s to %s", before, got)
			}
			for _, w := range tt.want {
				if !strings.Contains(reply, w) {
					t.Errorf("reply misses %q:\n%s", w, reply)
				}
			}
			if n := len(mem.Comments[5]); n != 2 {
				t.Errorf("the thread has %d comments, want the command and one reply", n)
			}
		})
	}
}

func TestMoveCommandsDeclineTickets(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*forge.Memory)
		want  string
	}{
		{"closed", func(m *forge.Memory) { m.SetOpen(5, false) }, "closed"},
		{"harness/ignore", func(m *forge.Memory) { addLabel(t, m, 5, "harness/ignore") }, "harness/ignore"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc, _ := moveSetup(t, "feature@6", "todo")
			tt.setup(mem)
			reply := command(t, mem, svc, "/ai start")
			if got := statusOf(t, mem); got != "status/todo" || !strings.Contains(reply, tt.want) {
				t.Errorf("status %s, reply:\n%s", got, reply)
			}
		})
	}
}

func TestMoveOfAPausedTicketSaysNoAgentStartsUntilResume(t *testing.T) {
	mem, svc, _ := moveSetup(t, "feature@6", "todo", "ai/paused")
	reply := command(t, mem, svc, "/ai start")
	if got := statusOf(t, mem); got != "status/in-progress" {
		t.Fatalf("status = %s", got)
	}
	if !strings.Contains(reply, "no agent starts until `/ai resume`") {
		t.Errorf("reply:\n%s", reply)
	}
	if is, _ := mem.GetIssue(context.Background(), 5); !is.HasLabel("ai/paused") {
		t.Errorf("a move keeps the pause: %v", is.Labels)
	}
}

func TestMoveCommandOnAPullRequestPointsToTheTicket(t *testing.T) {
	ctx := context.Background()
	mem, svc, _ := moveSetup(t, "feature@6", "todo")
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/5-x", Title: "x", Body: "Closes #5"})
	if err != nil {
		t.Fatal(err)
	}
	mem.AddComment(pr.Number, "dev", "/ai start")
	if n, err := svc.HandleIssue(ctx, pr.Number); err != nil || n != 1 {
		t.Fatalf("HandleIssue = %d, %v", n, err)
	}
	if reply := lastComment(mem, pr.Number); !strings.Contains(reply, "ticket #5") {
		t.Errorf("reply:\n%s", reply)
	}
	if got := statusOf(t, mem); got != "status/todo" {
		t.Errorf("status = %s", got)
	}
}

func TestMoveCommandsAreServedToAllowedUsersOnly(t *testing.T) {
	ctx := context.Background()
	mem, svc, _ := moveSetup(t, "feature@6", "todo")
	mem.AddComment(5, "stranger", "/ai start")
	if n, err := svc.HandleIssue(ctx, 5); err != nil || n != 0 {
		t.Fatalf("HandleIssue = %d, %v", n, err)
	}
	if got := statusOf(t, mem); got != "status/todo" || len(mem.Comments[5]) != 1 {
		t.Errorf("status %s, %d comments", got, len(mem.Comments[5]))
	}
}

func TestMoveCommandsGiveWayToTheKillSwitch(t *testing.T) {
	mem, svc, _ := moveSetup(t, "feature@6", "todo")
	svc.Paused = true
	if reply := command(t, mem, svc, "/ai start"); !strings.Contains(reply, "The harness is paused") {
		t.Errorf("reply:\n%s", reply)
	}
	if got := statusOf(t, mem); got != "status/todo" {
		t.Errorf("status = %s", got)
	}
}

// failingLabels is a forge whose label changes fail.
type failingLabels struct{ *forge.Memory }

func (failingLabels) AddIssueLabels(context.Context, int64, []string) error {
	return errors.New("gitea is down")
}

func TestAFailedMoveIsReportedWithTheRunLog(t *testing.T) {
	mem, svc, _ := moveSetup(t, "feature@6", "todo")
	svc.T = failingLabels{mem}
	reply := command(t, mem, svc, "/ai start")
	if !strings.Contains(reply, "The move to **In Progress** failed") || !strings.Contains(reply, "https://git/run/1") {
		t.Errorf("reply:\n%s", reply)
	}
	if got := statusOf(t, mem); got != "status/todo" {
		t.Errorf("status = %s", got)
	}
}

func TestACommandThatStoppedBeforeItsReplyIsAnsweredOnceWithoutAnotherMove(t *testing.T) {
	// The run moved the ticket, then died: the command has no reply, and the ticket is in the target.
	mem, svc, _ := moveSetup(t, "feature@6", "in-progress")
	mem.AddComment(5, "dev", "/ai start")
	if n, err := svc.HandleIssue(context.Background(), 5); err != nil || n != 1 {
		t.Fatalf("HandleIssue = %d, %v", n, err)
	}
	if got := statusOf(t, mem); got != "status/in-progress" {
		t.Errorf("status = %s", got)
	}
	if n := len(mem.Comments[5]); n != 2 {
		t.Errorf("the thread has %d comments, want the command and one reply", n)
	}
	if n, _ := svc.HandleIssue(context.Background(), 5); n != 0 {
		t.Errorf("the answered command was answered again")
	}
}

func TestARunThatLostTheRaceDeletesItsReply(t *testing.T) {
	ctx := context.Background()
	mem, svc, _ := moveSetup(t, "feature@6", "todo")
	// Another run answered first: its reply carries the command's marker and is older.
	first := Marker(7005)
	mem.AddComment(5, "ai-bot", "first "+first)
	if err := svc.postOnce(ctx, 5, Command{CommentID: 7005, Author: "dev", Verb: "start"}, "second "+first); err != nil {
		t.Fatal(err)
	}
	if c := mem.Comments[5]; len(c) != 2 || !strings.HasPrefix(c[0], "first") || c[1] != "" {
		t.Errorf("the older reply stays and the later one is deleted: %q", c)
	}
}

func TestResumeRemovesThePauseAndStartsTheAgent(t *testing.T) {
	ctx := context.Background()
	mem, svc, runner := moveSetup(t, "feature@6", "in-progress", "ai/paused")
	runner.replies = []agent.Result{{Text: "COMMIT: feat: x (#5)\n\nDid it."}}
	reply := command(t, mem, svc, "/ai resume")
	if is, _ := mem.GetIssue(ctx, 5); is.HasLabel("ai/paused") {
		t.Fatalf("labels = %v", is.Labels)
	}
	if !strings.Contains(reply, "Resumed") || !strings.Contains(reply, "`implementer` agent starts now") {
		t.Errorf("reply:\n%s", reply)
	}
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran || len(runner.tasks) != 1 {
		t.Fatalf("RunState = %t, %v; agent runs %d", ran, err, len(runner.tasks))
	}
}

func TestResumeNeedsAPausedTicket(t *testing.T) {
	mem, svc, _ := moveSetup(t, "feature@6", "todo")
	if reply := command(t, mem, svc, "/ai resume"); !strings.Contains(reply, "is not paused") {
		t.Errorf("reply:\n%s", reply)
	}
}

func TestAnUnknownCommandListsTheMoveCommands(t *testing.T) {
	mem, svc, _ := moveSetup(t, "feature@6", "todo")
	reply := command(t, mem, svc, "/ai unknown")
	for _, want := range []string{"/ai start", "/ai design", "/ai refine", "/ai reproduce", "/ai back", "/ai resume"} {
		if !strings.Contains(reply, want) {
			t.Errorf("reply misses %q:\n%s", want, reply)
		}
	}
}

func TestDesignOnAnUnrefinedTicketMovesItAndStartsNoArchitect(t *testing.T) {
	ctx := context.Background()
	mem, svc, runner := moveSetup(t, "feature@6", "todo")
	command(t, mem, svc, "/ai design")
	if got := statusOf(t, mem); got != "status/architecture" {
		t.Fatalf("status = %s", got)
	}
	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if len(runner.tasks) != 0 {
		t.Errorf("the architect ran %d times on a ticket that was never refined", len(runner.tasks))
	}
}
