package main

import (
	"context"
	"io"
	"log/slog"
	"regexp"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/boardsync"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func migrateLineOf(t *testing.T, f *countingForge, n int64) string {
	t.Helper()
	is, err := f.GetIssue(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(is.Body, "\n") {
		if strings.Contains(l, "`/ai migrate") {
			return l
		}
	}
	t.Fatalf("no /ai migrate line:\n%s", is.Body)
	return ""
}

func newestFeature(t *testing.T, cat workflow.Catalog) workflow.Ref {
	t.Helper()
	vs := cat.Versions("feature")
	if len(vs) == 0 {
		t.Fatal("no feature version")
	}
	return vs[len(vs)-1].Ref()
}

// AC-10 of #670: the dispatcher, the builder of the sweep and the board sync write the same
// `/ai migrate` line, so none rewrites the description another wrote.
func TestTheThreeBuildersWriteTheSameMigrateLine(t *testing.T) {
	ctx := context.Background()
	f := &countingForge{Memory: forge.NewMemory(workflow.ExclusiveScopes)}
	next, svc := builders(t, f, func(r func(context.Context, forge.Issue) (nextactions.Approval, error)) func(context.Context, forge.Issue) (nextactions.Approval, error) {
		return r
	})
	cat, proj, agents := blockFixture(t)
	f.AddIssue(7, true, "workflow/feature@11", "status/todo")
	job := &dispatch.Service{
		T: f, Agents: agents, Bot: f.Bot, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Repo: f.Repo(),
		AllowedUsers: []string{"dev"},
		States:       &dispatch.StateRunner{Catalog: cat, Project: proj},
	}
	f.AddComment(7, "dev", "/ai stop")
	if _, err := job.HandleIssue(ctx, 7); err != nil {
		t.Fatal(err)
	}
	want := migrateLineOf(t, f, 7)
	if command := "`/ai migrate " + newestFeature(t, cat).String() + "`"; !strings.Contains(want, command) {
		t.Fatalf("the dispatcher's line %q lacks %s", want, command)
	}

	f.edits = 0
	next.Sync(ctx, f, 7)
	if got := migrateLineOf(t, f, 7); got != want || f.edits != 0 {
		t.Errorf("the sweep's builder made %d edits and wrote %q, the dispatcher wrote %q", f.edits, got, want)
	}
	if _, err := svc.SyncIssue(ctx, 7, "", true); err != nil {
		t.Fatal(err)
	}
	if got := migrateLineOf(t, f, 7); got != want || f.edits != 0 {
		t.Errorf("the board sync made %d edits and wrote %q, the dispatcher wrote %q", f.edits, got, want)
	}
}

var shownMigrate = regexp.MustCompile("`(/ai migrate [a-z]+@[0-9]+)`")

// AC-4 and AC-14 of #670: the command the block shows works in a repository that sets an older version
// and has only the labels the label sync creates.
func TestTheShownMigrateCommandWorksAboveTheSetVersion(t *testing.T) {
	for _, set := range []int{11, 12} {
		from := workflow.Ref{Name: "feature", Version: set}
		t.Run(from.String(), func(t *testing.T) {
			ctx := context.Background()
			log := slog.New(slog.NewTextHandler(io.Discard, nil))
			cat, proj, agents := blockFixture(t)
			proj.Enabled = map[string]int{"feature": set}
			newest := newestFeature(t, cat)
			f := &countingForge{Memory: forge.NewMemory(workflow.ExclusiveScopes)}
			sync := boardsync.New(f, cat, proj, log)
			sync.Bot = f.Bot
			if err := sync.SyncLabels(ctx); err != nil {
				t.Fatal(err)
			}
			labels := func() map[string]bool {
				all, err := f.ListLabels(ctx)
				if err != nil {
					t.Fatal(err)
				}
				out := map[string]bool{}
				for _, l := range all {
					out[l.Name] = true
				}
				return out
			}
			if before := labels(); before[newest.Label()] || (set == 11 && before["status/ux"]) {
				t.Fatalf("the label sync created labels above feature@%d: %v", set, before)
			}
			f.AddIssue(7, true, from.Label(), "status/todo")
			if _, err := sync.SyncIssue(ctx, 7, "", true); err != nil {
				t.Fatal(err)
			}
			m := shownMigrate.FindStringSubmatch(migrateLineOf(t, f, 7))
			if m == nil {
				t.Fatalf("no command in %q", migrateLineOf(t, f, 7))
			}

			job := &dispatch.Service{
				T: f, Agents: agents, Bot: f.Bot, Log: log, Repo: f.Repo(), AllowedUsers: []string{"dev"},
				States:              &dispatch.StateRunner{Catalog: cat, Project: proj},
				EnsureVersionLabels: boardsync.New(f, cat, proj, log).EnsureVersionLabels,
			}
			f.AddComment(7, "dev", m[1])
			if _, err := job.HandleIssue(ctx, 7); err != nil {
				t.Fatal(err)
			}
			is, err := f.GetIssue(ctx, 7)
			if err != nil {
				t.Fatal(err)
			}
			if !is.HasLabel(newest.Label()) || is.HasLabel(from.Label()) || !is.HasLabel("status/todo") {
				t.Errorf("labels of the ticket: %v", is.Labels)
			}
			if after := labels(); !after[newest.Label()] || !after["status/ux"] {
				t.Errorf("labels of the repository: %v", after)
			}
			if got := migrateLineOf(t, f, 7); !strings.Contains(got, "follows `"+newest.String()+"`, the newest version") {
				t.Errorf("the line after the move: %q", got)
			}
		})
	}
}
