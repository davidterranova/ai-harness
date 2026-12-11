package boardsync

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func revertCatalog(t *testing.T) (workflow.Catalog, project.Config) {
	t.Helper()
	cat, err := workflow.NewCatalog(
		workflow.Workflow{
			Name: "feature", Version: 5, Board: "Feature", ClosedState: "done",
			States: states("todo", "in-progress", "in-review", "done"),
			Transitions: []workflow.Transition{
				{From: "todo", To: "in-progress", By: []string{"human"}},
				{From: "in-progress", To: "todo", By: []string{"human"}},
				{From: "in-progress", To: "in-review", By: []string{"agent:implementer", "human"}},
			},
		},
		workflow.Workflow{
			Name: "feature", Version: 6, Board: "Feature", ClosedState: "done",
			States: states("refinement", "todo", "in-progress", "in-review", "done"),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	return cat, project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 6}}
}

// revertEnv is a repository where the harness account is "ai-bot" and people are anyone else.
type revertEnv struct {
	t    *testing.T
	mem  *forge.Memory
	logs *bytes.Buffer
	cat  workflow.Catalog
	proj project.Config
}

func newRevertEnv(t *testing.T) *revertEnv {
	t.Helper()
	cat, proj := revertCatalog(t)
	e := &revertEnv{t: t, mem: forge.NewMemory(workflow.ExclusiveScopes), logs: &bytes.Buffer{}, cat: cat, proj: proj}
	if err := e.svc().SyncLabels(context.Background()); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *revertEnv) svc() *Service {
	s := New(e.mem, e.cat, e.proj, slog.New(slog.NewTextHandler(e.logs, nil)))
	s.Bot = e.mem.Bot
	return s
}

// sync runs the sync a label event of sender starts.
func (e *revertEnv) sync(n int64, sender string) {
	e.t.Helper()
	actor := ""
	if sender != e.mem.Bot {
		actor = workflow.ActorHuman
	}
	if _, err := e.svc().SyncIssue(context.Background(), n, actor, true); err != nil {
		e.t.Fatal(err)
	}
}

func (e *revertEnv) add(n int64, who, label string) {
	e.t.Helper()
	e.mem.Actor = who
	defer func() { e.mem.Actor = "" }()
	labels, _ := e.mem.ListLabels(context.Background())
	for _, l := range labels {
		if l.Name == label {
			if err := e.mem.AddIssueLabels(context.Background(), n, []string{l.Name}); err != nil {
				e.t.Fatal(err)
			}
			return
		}
	}
	e.t.Fatalf("no label %s", label)
}

func (e *revertEnv) remove(n int64, who, label string) {
	e.t.Helper()
	e.mem.Actor = who
	defer func() { e.mem.Actor = "" }()
	labels, _ := e.mem.ListLabels(context.Background())
	for _, l := range labels {
		if l.Name == label {
			if err := e.mem.RemoveIssueLabel(context.Background(), n, l.Name); err != nil {
				e.t.Fatal(err)
			}
			return
		}
	}
	e.t.Fatalf("no label %s", label)
}

func (e *revertEnv) labels(n int64) forge.Issue {
	e.t.Helper()
	is, err := e.mem.GetIssue(context.Background(), n)
	if err != nil {
		e.t.Fatal(err)
	}
	return is
}

// ticket opens a feature@5 ticket the harness accepted in Todo.
func (e *revertEnv) ticket(n int64) {
	e.mem.AddIssue(n, true, "workflow/feature@5")
	e.sync(n, e.mem.Bot)
}

func TestAPersonsStatusChangeIsReverted(t *testing.T) {
	tests := map[string]struct {
		change func(e *revertEnv)
		want   string
	}{
		"a status the workflow allows, set by the owner": {
			change: func(e *revertEnv) { e.add(1, "owner", "status/in-progress") },
			want:   "status/todo",
		},
		"a status of another workflow": {
			change: func(e *revertEnv) { e.add(1, "dev", "status/refinement") },
			want:   "status/todo",
		},
		"the status label removed": {
			change: func(e *revertEnv) { e.remove(1, "dev", "status/todo") },
			want:   "status/todo",
		},
		"two changes before the sync runs": {
			change: func(e *revertEnv) {
				e.add(1, "dev", "status/in-progress")
				e.add(1, "dev", "status/in-review")
			},
			want: "status/todo",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			e := newRevertEnv(t)
			e.ticket(1)
			tc.change(e)
			e.sync(1, "dev")

			is := e.labels(1)
			var status []string
			for _, l := range is.Labels {
				if strings.HasPrefix(l, "status/") {
					status = append(status, l)
				}
			}
			if len(status) != 1 || status[0] != tc.want {
				t.Fatalf("status labels = %v, want [%s]", status, tc.want)
			}
			if _, col := e.mem.Card(is.Number); col != "Todo" {
				t.Errorf("card in %q, want Todo", col)
			}
			if n := len(e.mem.Comments[1]); n != 1 || !strings.Contains(e.mem.Comments[1][0], "`/ai start`") {
				t.Fatalf("comments = %q, want one naming /ai start", e.mem.Comments[1])
			}
			// A second sync, as for the next event, changes nothing and says nothing.
			e.sync(1, "dev")
			if n := len(e.mem.Comments[1]); n != 1 {
				t.Errorf("%d comments after a second sync, want 1", n)
			}
		})
	}
}

func TestARevertIsLoggedWithItsActor(t *testing.T) {
	e := newRevertEnv(t)
	e.ticket(1)
	e.add(1, "dev", "status/in-progress")
	e.sync(1, "dev")
	out := e.logs.String()
	if n := strings.Count(out, "change by a person reverted"); n != 1 {
		t.Fatalf("%d revert entries, want 1:\n%s", n, out)
	}
	for _, want := range []string{"issue=1", "label=status/in-progress", "actor=dev", "restored=status/todo"} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
}

func TestTheHarnessAccountsStatusChangeStays(t *testing.T) {
	e := newRevertEnv(t)
	e.ticket(1)
	e.add(1, e.mem.Bot, "status/in-progress")
	e.sync(1, e.mem.Bot)
	if !e.labels(1).HasLabel("status/in-progress") || len(e.mem.Comments[1]) != 0 {
		t.Fatalf("labels %v, comments %q", e.labels(1).Labels, e.mem.Comments[1])
	}
	// A person's later, unrelated edit does not undo the bot's move.
	e.sync(1, "dev")
	if !e.labels(1).HasLabel("status/in-progress") {
		t.Fatalf("labels %v: the bot's status was reverted", e.labels(1).Labels)
	}
}

func TestARevertRestoresTheLastAcceptedStatusWhileAnAgentWorks(t *testing.T) {
	e := newRevertEnv(t)
	e.ticket(1)
	e.add(1, e.mem.Bot, "status/in-progress")
	e.add(1, e.mem.Bot, "ai/working")
	e.add(1, "dev", "status/todo")
	e.sync(1, "dev")
	is := e.labels(1)
	if !is.HasLabel("status/in-progress") || is.HasLabel("status/todo") || !is.HasLabel("ai/working") {
		t.Fatalf("labels = %v", is.Labels)
	}
}

func TestATicketOpenedWithAStatusStartsInTheFirstState(t *testing.T) {
	e := newRevertEnv(t)
	e.mem.AddIssue(1, true, "workflow/feature@6")
	e.add(1, "dev", "status/todo")
	e.sync(1, "dev")
	if is := e.labels(1); !is.HasLabel("status/refinement") || is.HasLabel("status/todo") {
		t.Fatalf("labels = %v", is.Labels)
	}
	if len(e.mem.Comments[1]) != 1 {
		t.Fatalf("comments = %q", e.mem.Comments[1])
	}
}

func TestAClosedTicketKeepsItsClosedState(t *testing.T) {
	e := newRevertEnv(t)
	e.ticket(1)
	e.mem.SetOpen(1, false)
	e.sync(1, e.mem.Bot)
	e.add(1, "dev", "status/todo")
	e.sync(1, "dev")
	if is := e.labels(1); !is.HasLabel("status/done") || is.HasLabel("status/todo") {
		t.Fatalf("labels = %v", is.Labels)
	}
}

func TestAPersonsPausedChangeIsReverted(t *testing.T) {
	tests := map[string]struct {
		paused      bool // before the change
		change      func(e *revertEnv)
		wantPaused  bool
		wantCommand string
	}{
		"removed": {paused: true, change: func(e *revertEnv) { e.remove(1, "dev", "ai/paused") }, wantPaused: true, wantCommand: "/ai resume"},
		"added":   {paused: false, change: func(e *revertEnv) { e.add(1, "dev", "ai/paused") }, wantPaused: false, wantCommand: "/ai stop"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			e := newRevertEnv(t)
			e.ticket(1)
			if tc.paused {
				e.add(1, e.mem.Bot, "ai/paused")
			}
			tc.change(e)
			e.sync(1, "dev")
			if got := e.labels(1).HasLabel("ai/paused"); got != tc.wantPaused {
				t.Fatalf("ai/paused = %t, want %t", got, tc.wantPaused)
			}
			if n := len(e.mem.Comments[1]); n != 1 || !strings.Contains(e.mem.Comments[1][0], tc.wantCommand) {
				t.Fatalf("comments = %q, want one naming %s", e.mem.Comments[1], tc.wantCommand)
			}
			e.sync(1, "dev")
			if n := len(e.mem.Comments[1]); n != 1 {
				t.Errorf("%d comments after a second sync, want 1", n)
			}
		})
	}
}

func TestThePausedLabelOfTheHarnessAccountStays(t *testing.T) {
	e := newRevertEnv(t)
	e.ticket(1)
	e.add(1, e.mem.Bot, "ai/paused")
	e.sync(1, e.mem.Bot)
	if !e.labels(1).HasLabel("ai/paused") || len(e.mem.Comments[1]) != 0 {
		t.Fatalf("labels %v, comments %q", e.labels(1).Labels, e.mem.Comments[1])
	}
}

func TestNothingIsRevertedWithoutTheBotLogin(t *testing.T) {
	e := newRevertEnv(t)
	e.ticket(1)
	e.add(1, "dev", "status/in-progress")
	s := New(e.mem, e.cat, e.proj, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if _, err := s.SyncIssue(context.Background(), 1, workflow.ActorHuman, true); err != nil {
		t.Fatal(err)
	}
	// With no bot login the history cannot tell who did what, so the change is not reverted by it.
	if !e.labels(1).HasLabel("status/in-progress") {
		t.Fatalf("labels = %v", e.labels(1).Labels)
	}
}
