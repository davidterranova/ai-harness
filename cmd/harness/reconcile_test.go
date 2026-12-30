package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/boardsync"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// onGitHub is the memory forge as a platform that starts no job for the bot's label changes.
type onGitHub struct{ *forge.Memory }

func (onGitHub) Kind() string { return forge.KindGitHub }

// enginesFixture is the engines of a repository under auto on GitHub, with HARNESS_PAUSED off.
func enginesFixture(t *testing.T) (*forge.Memory, engines, *bytes.Buffer) {
	t.Helper()
	cat, proj, agents := blockFixture(t)
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.Bot = "ai-bot"
	logs := &bytes.Buffer{}
	getenv := func(name string) string {
		if name == "HARNESS_PAUSED" {
			return "false"
		}
		return ""
	}
	return mem, engines{
		client: onGitHub{mem}, agents: agents, cat: cat, proj: proj, getenv: getenv,
		log: slog.New(slog.NewTextHandler(logs, nil)),
	}, logs
}

// TD-4 of #715: on a platform that starts no job for a label change, only the reconcile, in its engine and
// in its queue pass, takes a due agent for one that no job will start.
func TestOnlyTheReconcileHasNoAgentsJob(t *testing.T) {
	_, eng, _ := enginesFixture(t)
	ensure := func(context.Context, string) error { return nil }
	engine, queue := eng.forReconcile("ai-bot", ensure)
	for name, tt := range map[string]struct {
		svc  *dispatch.Service
		want bool
	}{
		"the reconcile's engine":     {engine, true},
		"the reconcile's queue pass": {queue, true},
		"sync-issue's queue pass":    {eng.forSyncIssue("ai-bot", ensure), false},
	} {
		if tt.svc == nil {
			t.Errorf("%s: no service", name)
			continue
		}
		if tt.svc.LabelJobs || tt.svc.NoAgentsJob != tt.want {
			t.Errorf("%s: LabelJobs = %t, NoAgentsJob = %t, want false, %t", name, tt.svc.LabelJobs, tt.svc.NoAgentsJob, tt.want)
		}
	}

	eng.agentsErr = errors.New("not loaded")
	if engine, queue := eng.forReconcile("ai-bot", ensure); engine != nil || queue != nil || eng.forSyncIssue("ai-bot", ensure) != nil {
		t.Error("a service is built without the agents")
	}
}

// TD-5 e of #715: the reconcile ends with the label needs/you. A deferred run it wakes is a person's only
// from there: its agent is due, and on GitHub no job starts it.
func TestTheReconcileEndsWithNeedsYou(t *testing.T) {
	ctx := context.Background()
	mem, eng, logs := enginesFixture(t)
	mem.AddIssue(4, true, "workflow/feature@11", "status/in-progress", nextactions.LabelDeferred)
	mem.AddComment(4, mem.Bot, fmt.Sprintf("🕓 deferred\n\n%sagent=implementer entry=%d round=1 -->\n<!-- ai-harness:deferred until=2026-01-02T15:00:00Z agent=implementer kind=state -->",
		nextactions.RunTagPrefix, mem.Events[4][1].ID))
	next := newNextActions(eng.cat, eng.proj, eng.agents.Plans, eng.log)
	svc := boardsync.New(eng.client, eng.cat, eng.proj, eng.log)
	svc.Plans = eng.agents.Plans
	var out bytes.Buffer
	err := reconciler{
		engines: eng, svc: svc, next: next,
		partsDone: dispatch.PartsDone{T: eng.client, Catalog: eng.cat, Next: next, Log: eng.log},
		copy: func(context.Context) (dispatch.MergeCopy, func(), error) {
			return nil, nil, errors.New("no pass needs a working copy")
		},
		closedSince: 24 * time.Hour, staleAfter: time.Hour, stdout: &out,
	}.run(ctx)
	if err != nil {
		t.Fatalf("%v\n%s", err, logs)
	}
	if !strings.Contains(out.String(), "woke 1 deferred run(s)\n") {
		t.Errorf("the deferred run was not woken:\n%s", out.String())
	}
	if got := labelsOf(t, mem, 4); !slices.Contains(got, nextactions.LabelNeedsYou) || slices.Contains(got, nextactions.LabelDeferred) {
		t.Errorf("labels = %v, want needs/you and no ai/deferred\n%s", got, logs)
	}
}
