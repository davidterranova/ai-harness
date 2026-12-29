package dispatch

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// featureUpTo13 holds feature@2 and the same workflow as feature@11 and feature@13.
func featureUpTo13(t *testing.T) workflow.Catalog {
	t.Helper()
	all := featureV2(t).All()
	for _, v := range []int{11, 13} {
		w := all[0]
		w.Version = v
		all = append(all, w)
	}
	cat, err := workflow.NewCatalog(all...)
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// AC-11 of #670: the report of a run names the newest version, and not as a command to wait with.
func TestARunsReportNamesTheNewestVersion(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: add a Makefile (#4)\n\nAdds targets."}}}
	mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"Makefile"}}}, nil)
	svc.States.Catalog = featureUpTo13(t)
	svc.States.Project.Enabled = map[string]int{"feature": 11}
	if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: "workflow/feature@11"}); err != nil {
		t.Fatal(err)
	}
	addLabel(t, mem, 4, "workflow/feature@11")

	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	c := lastComment(mem, 4)
	endsWithBlock(t, c, "`/ai migrate feature@13`")
	if strings.Contains(c, "once the agent is done") {
		t.Errorf("the run is over, and the block says to wait for it:\n%s", c)
	}
}

func TestMigrateCreatesTheLabelsBeforeItMoves(t *testing.T) {
	tests := []struct {
		name    string
		command string
		labels  []string
		fail    error
		calls   int
		moved   bool
	}{
		{name: "it moves the ticket once the labels exist", command: "/ai migrate feature@13", calls: 1, moved: true},
		{name: "a failure leaves the ticket where it was", command: "/ai migrate feature@13", fail: errors.New("boom"), calls: 1},
		{name: "refused while an agent works", command: "/ai migrate feature@13", labels: []string{"ai/working"}},
		{name: "refused for an unknown version", command: "/ai migrate feature@14"},
		{name: "refused for the version it follows", command: "/ai migrate feature@2"},
		{name: "refused for a workflow that is not enabled", command: "/ai migrate bug@1"},
		{name: "refused for a status the target lacks", command: "/ai migrate feature@13", labels: []string{"status/in-review"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
			all := append(featureUpTo13(t).All(), bugV1(t).All()...)
			for i, w := range all {
				if w.Version == 13 { // feature@13 has no In Review
					w.States = slices.DeleteFunc(slices.Clone(w.States), func(s workflow.State) bool { return s.ID == "in-review" })
					w.Transitions = nil
					all[i] = w
				}
			}
			cat, err := workflow.NewCatalog(all...)
			if err != nil {
				t.Fatal(err)
			}
			svc.States.Catalog = cat
			svc.States.Project.Enabled = map[string]int{"feature": 2}
			for _, l := range tt.labels {
				addLabel(t, mem, 4, l)
			}
			calls := 0
			svc.EnsureVersionLabels = func(ctx context.Context, ref workflow.Ref) error {
				calls++
				if ref != (workflow.Ref{Name: "feature", Version: 13}) {
					t.Errorf("labels asked for %s", ref)
				}
				if is, _ := mem.GetIssue(ctx, 4); !is.HasLabel("workflow/feature@2") {
					t.Errorf("the ticket moved before its labels exist: %v", is.Labels)
				}
				if tt.fail != nil {
					return tt.fail
				}
				_, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: ref.Label()})
				return err
			}
			before, _ := mem.GetIssue(ctx, 4)
			mem.AddComment(4, "dev", tt.command)
			if _, err := svc.HandleIssue(ctx, 4); !errors.Is(err, tt.fail) {
				t.Fatalf("HandleIssue error = %v, want %v", err, tt.fail)
			}
			if calls != tt.calls {
				t.Errorf("the labels were asked for %d times, want %d", calls, tt.calls)
			}
			after, _ := mem.GetIssue(ctx, 4)
			if tt.moved {
				if !after.HasLabel("workflow/feature@13") || after.HasLabel("workflow/feature@2") {
					t.Errorf("labels %v", after.Labels)
				}
			} else if !slices.Equal(after.Labels, before.Labels) {
				t.Errorf("labels %v, were %v", after.Labels, before.Labels)
			}
		})
	}
}
