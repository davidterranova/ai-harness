package boardsync

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// featuresUpTo is a catalog of feature@11 to feature@last; from feature@13 on, a version also has the
// Architecture state.
func featuresUpTo(t *testing.T, last int) workflow.Catalog {
	t.Helper()
	var ws []workflow.Workflow
	for v := 11; v <= last; v++ {
		ids := []string{"todo", "in-progress", "done"}
		if v >= 13 {
			ids = append(ids, "architecture")
		}
		ws = append(ws, workflow.Workflow{Name: "feature", Version: v, Board: "Feature", ClosedState: "done", States: states(ids...)})
	}
	cat, err := workflow.NewCatalog(ws...)
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

func featureAt(v int) project.Config {
	return project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": v}}
}

// descriptionWrites counts the description writes, of issues and of pull requests.
type descriptionWrites struct {
	*forge.Memory
	n int
}

func (d *descriptionWrites) EditIssueBody(ctx context.Context, number int64, body string) error {
	d.n++
	return d.Memory.EditIssueBody(ctx, number, body)
}

func (d *descriptionWrites) EditPullRequestBody(ctx context.Context, number int64, body string) error {
	d.n++
	return d.Memory.EditPullRequestBody(ctx, number, body)
}

// AC-8 and AC-9 of #670: the first reconcile with a newer catalog names the new version in the ticket
// and in its pull request, and the next one writes neither.
func TestReconcileNamesTheNewestVersionOnce(t *testing.T) {
	ctx := context.Background()
	f := &descriptionWrites{Memory: forge.NewMemory(workflow.ExclusiveScopes)}
	f.AddIssue(1, true, "workflow/feature@11", "status/todo")
	pr, err := f.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/1-x", Base: "main", Body: "Closes #1"})
	if err != nil {
		t.Fatal(err)
	}
	reconcile := func(last int) {
		t.Helper()
		svc := New(f, featuresUpTo(t, last), featureAt(11), slog.New(slog.NewTextHandler(io.Discard, nil)))
		svc.Bot = f.Bot
		if _, failed, err := svc.Reconcile(ctx, time.Now().Add(-time.Hour)); err != nil || failed != 0 {
			t.Fatalf("reconcile: %d failed, %v", failed, err)
		}
	}
	names := func(command string) {
		t.Helper()
		for where, body := range map[string]string{"ticket": bodyOf(t, f.Memory, 1), "pull request": pullBody(t, f.Memory, pr)} {
			if !strings.Contains(body, command) {
				t.Errorf("the block of the %s lacks %s:\n%s", where, command, body)
			}
		}
	}
	reconcile(12)
	names("`/ai migrate feature@12`")
	reconcile(13)
	names("`/ai migrate feature@13`")
	f.n = 0
	reconcile(13)
	if f.n != 0 {
		t.Errorf("a reconcile with nothing changed wrote %d descriptions", f.n)
	}
}

func labelsByName(t *testing.T, mem *forge.Memory) map[string]forge.Label {
	t.Helper()
	all, err := mem.ListLabels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]forge.Label{}
	for _, l := range all {
		out[l.Name] = l
	}
	return out
}

// FR-7 of #670: only the labels the repository lacks are created, as the label sync would once the
// version is enabled, and the label sync that follows changes nothing.
func TestEnsureVersionLabelsCreatesOnlyWhatIsMissing(t *testing.T) {
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cat, proj := featuresUpTo(t, 13), featureAt(11)
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	if err := New(mem, cat, proj, log).SyncLabels(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: "status/todo", Description: "written by a person"}); err != nil {
		t.Fatal(err)
	}
	before := labelsByName(t, mem)
	for _, name := range []string{"workflow/feature@12", "workflow/feature@13", "status/architecture"} {
		if _, ok := before[name]; ok {
			t.Fatalf("the label sync created %s, of a version above the enabled one", name)
		}
	}

	ref := workflow.Ref{Name: "feature", Version: 13}
	if err := New(mem, cat, proj, log).EnsureVersionLabels(ctx, ref); err != nil {
		t.Fatal(err)
	}
	if proj.Enabled["feature"] != 11 {
		t.Errorf("the project's enabled version changed to %d", proj.Enabled["feature"])
	}
	want := labelsByName(t, mem)
	enabled := forge.NewMemory(workflow.ExclusiveScopes)
	if err := New(enabled, cat, featureAt(13), log).SyncLabels(ctx); err != nil {
		t.Fatal(err)
	}
	synced := labelsByName(t, enabled)
	for name, l := range want {
		old, existed := before[name]
		switch {
		case existed && l != old:
			t.Errorf("existing label changed: %+v, was %+v", l, old)
		case !existed && name != "workflow/feature@13" && name != "status/architecture":
			t.Errorf("created %s, which is no label of %s", name, ref)
		case !existed && l != synced[name]:
			t.Errorf("created %+v, the label sync of an enabled version gives %+v", l, synced[name])
		}
	}
	if len(want) != len(before)+2 {
		t.Errorf("%d labels created, want 2", len(want)-len(before))
	}

	// The person's description goes back at the next label sync, as before; the created labels stay.
	if err := New(mem, cat, proj, log).SyncLabels(ctx); err != nil {
		t.Fatal(err)
	}
	want["status/todo"] = synced["status/todo"]
	if got := labelsByName(t, mem); !reflect.DeepEqual(got, want) {
		t.Errorf("the label sync after it changed the labels:\n%v\nwant\n%v", got, want)
	}
}

// noNewLabels is a forge that refuses to create a label.
type noNewLabels struct{ *forge.Memory }

func (noNewLabels) EnsureLabel(context.Context, forge.LabelSpec) (forge.Label, error) {
	return forge.Label{}, errors.New("boom")
}

func TestEnsureVersionLabelsReturnsTheFailure(t *testing.T) {
	svc := New(noNewLabels{forge.NewMemory(workflow.ExclusiveScopes)}, featuresUpTo(t, 13), featureAt(11), slog.New(slog.NewTextHandler(io.Discard, nil)))
	err := svc.EnsureVersionLabels(context.Background(), workflow.Ref{Name: "feature", Version: 13})
	if err == nil || !strings.Contains(err.Error(), "boom") || !strings.Contains(err.Error(), "create label") {
		t.Errorf("error = %v", err)
	}
}
