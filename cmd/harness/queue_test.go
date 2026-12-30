package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/boardsync"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// queueFixture is a repository under auto, its board sync and the engine of the queue pass, with no ai/*
// label yet.
func queueFixture(t *testing.T) (*forge.Memory, *boardsync.Service, *dispatch.Service, *bytes.Buffer) {
	t.Helper()
	cat, proj, agents := blockFixture(t)
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	svc := boardsync.New(mem, cat, proj, log)
	svc.Plans, svc.Bot = agents.Plans, mem.Bot
	engine := &dispatch.Service{T: mem, Agents: agents, Bot: mem.Bot, Log: log, Repo: mem.Repo(), LabelJobs: true,
		States: &dispatch.StateRunner{Catalog: cat, Project: proj}}
	return mem, svc, engine, &logs
}

func aiLabels(t *testing.T, mem *forge.Memory, n int64) []string {
	t.Helper()
	is, err := mem.GetIssue(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(is.Labels, func(l string) bool { return !strings.HasPrefix(l, "ai/") })
}

// AC-1, AC-5, AC-18, AC-20, EC-14: the steps of sync-issue on a new issue under auto, whose refiner is due
// once the board sync placed it. The label is created when it is missing.
func TestSyncIssueQueuesANewIssue(t *testing.T) {
	tests := map[string]struct {
		paused  string
		noAgent bool
		want    []string
		log     string
	}{
		"not paused":             {paused: "false", want: []string{"ai/queued"}},
		"paused":                 {paused: "true"},
		"the variable is absent": {log: "HARNESS_PAUSED is not passed"},
		"no agents":              {paused: "false", noAgent: true, log: "the agents are not loaded"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc, engine, logs := queueFixture(t)
			if tt.noAgent {
				engine = nil
			}
			mem.AddIssue(3, true)
			if _, err := svc.SyncIssue(ctx, 3, workflow.ActorHuman, true); err != nil {
				t.Fatal(err)
			}
			queue := queueService(engine, tt.paused, svc.EnsureAgentLabel, slog.New(slog.NewTextHandler(logs, nil)))
			if queue != nil {
				queue.QueueTicket(ctx, 3)
			}
			if got := aiLabels(t, mem, 3); !slices.Equal(got, tt.want) {
				t.Errorf("labels = %v, want %v\n%s", got, tt.want, logs)
			}
			if tt.log != "" && (queue != nil || !strings.Contains(logs.String(), tt.log)) {
				t.Errorf("the log lacks %q:\n%s", tt.log, logs)
			}
			if len(tt.want) == 0 {
				return
			}
			labels, err := mem.ListLabels(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(labels, func(l forge.Label) bool {
				return l.Name == "ai/queued" && l.Exclusive && l.Description == "An agent run is due and waits for a runner"
			}) {
				t.Errorf("the label is not as specified: %+v", labels)
			}
			// A closed ticket loses it at its next sync.
			if err := mem.CloseIssue(ctx, 3); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.SyncIssue(ctx, 3, "", true); err != nil {
				t.Fatal(err)
			}
			queue.QueueTicket(ctx, 3)
			if got := aiLabels(t, mem, 3); len(got) != 0 {
				t.Errorf("labels once closed = %v", got)
			}
		})
	}
}

// AC-14, NFR-5: the reconcile fails only what was queued before its board sync, and prints how many.
func TestReconcileQueuedFailsAtTheSecondReconcile(t *testing.T) {
	ctx := context.Background()
	mem, svc, engine, logs := queueFixture(t)
	if err := svc.SyncLabels(ctx); err != nil { // the reconcile starts with it
		t.Fatal(err)
	}
	mem.AddIssue(3, true)
	queue := queueService(engine, "false", svc.EnsureAgentLabel, slog.New(slog.NewTextHandler(logs, nil)))
	for i, want := range []struct{ out, label string }{{"synced\nfailed 0 queued ticket(s)\n", "ai/queued"}, {"synced\nfailed 1 queued ticket(s)\n", "ai/failed"}} {
		var out bytes.Buffer
		err := reconcileQueued(ctx, queue, &out, func() error {
			out.WriteString("synced\n")
			_, err := svc.SyncIssue(ctx, 3, "", true)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := aiLabels(t, mem, 3); out.String() != want.out || !slices.Equal(got, []string{want.label}) {
			t.Errorf("reconcile %d: printed %q, labels %v\n%s", i+1, out.String(), got, logs)
		}
	}
	errSync := errors.New("sync failed")
	for name, q := range map[string]*dispatch.Service{"with the pass": queue, "without it": nil} {
		if err := reconcileQueued(ctx, q, &bytes.Buffer{}, func() error { return errSync }); !errors.Is(err, errSync) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// fakeJob adds the two ends of an agents job to fakeIssueRunner.
type fakeJob struct {
	fakeIssueRunner
	commands error
}

func (f *fakeJob) HandleIssue(context.Context, int64) (int, error) {
	f.calls = append(f.calls, "commands")
	return 0, f.commands
}

func (f *fakeJob) SettleQueue(context.Context, int64) { f.calls = append(f.calls, "settle") }

func (f *fakeJob) SettleTickets(context.Context, int64) { f.calls = append(f.calls, "needs/you") }

// FR-6, TD-1: a job settles the queue after its steps, whatever they gave, and then only the label
// needs/you, which follows the ai/* label the queue leaves (#715).
func TestAnAgentsJobSettlesTheQueueLast(t *testing.T) {
	failed := errors.New("failed")
	for name, f := range map[string]*fakeJob{
		"all succeed":         {},
		"the commands fail":   {commands: failed},
		"the state run fails": {fakeIssueRunner: fakeIssueRunner{fakeOpener: fakeOpener{state: failed}, ticket: 5}},
	} {
		t.Run(name, func(t *testing.T) {
			err := answerIssue(context.Background(), f, 5, &bytes.Buffer{})
			if (name != "all succeed") != errors.Is(err, failed) {
				t.Errorf("err = %v", err)
			}
			if i := slices.Index(f.calls, "settle"); i < 0 || !slices.Equal(f.calls[i:], []string{"settle", "needs/you"}) {
				t.Errorf("calls = %v, want one settle, then needs/you, last", f.calls)
			}
		})
	}
}
