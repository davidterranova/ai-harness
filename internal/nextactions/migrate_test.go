package nextactions

import (
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// migrateCatalog holds feature@9, feature@12, feature@13, bug@1 and bug@2, one state each.
func migrateCatalog(t *testing.T) workflow.Catalog {
	t.Helper()
	var ws []workflow.Workflow
	for _, ref := range []workflow.Ref{{Name: "feature", Version: 13}, {Name: "feature", Version: 9}, {Name: "feature", Version: 12}, {Name: "bug", Version: 1}, {Name: "bug", Version: 2}} {
		ws = append(ws, workflow.Workflow{Name: ref.Name, Version: ref.Version, Board: ref.Name, ClosedState: "done", States: []workflow.State{
			{ID: "todo", Label: "status/todo", Column: "Todo"},
			{ID: "done", Label: "status/done", Column: "Done"},
		}})
	}
	cat, err := workflow.NewCatalog(ws...)
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

func TestNewest(t *testing.T) {
	cat := migrateCatalog(t)
	tests := []struct {
		name    string
		enabled map[string]int
		of      string
		want    workflow.Ref
	}{
		{"the highest number, not the last string (EC-5)", map[string]int{"feature": 13}, "feature", workflow.Ref{Name: "feature", Version: 13}},
		{"a set version does not limit it (EC-1)", map[string]int{"feature": 12}, "feature", workflow.Ref{Name: "feature", Version: 13}},
		{"only the ticket's own workflow (AC-3)", map[string]int{"feature": 13, "bug": 1}, "bug", workflow.Ref{Name: "bug", Version: 2}},
		{"a workflow that is not enabled (AC-5)", map[string]int{"feature": 13}, "bug", workflow.Ref{}},
		{"no enabled workflow known", nil, "feature", workflow.Ref{}},
		{"a workflow the catalog lacks", map[string]int{"research": 1}, "research", workflow.Ref{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Newest(cat, tt.enabled, workflow.Workflow{Name: tt.of, Version: 1}); got != tt.want {
				t.Errorf("Newest = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTheMigrateLine(t *testing.T) {
	const (
		today   = "\n`/ai migrate`, to follow another version of a workflow, is described under \"Comment commands\" in `docs/usage.md`.\n"
		pointer = "described under \"Comment commands\" in `docs/usage.md`."
		later   = "once the agent is done"
	)
	cat := migrateCatalog(t)
	all := map[string]int{"feature": 12, "bug": 1}
	tests := []struct {
		name    string
		ref     workflow.Ref
		enabled map[string]int
		closed  bool
		labels  []string
		want    []string
		notWant []string
	}{
		{name: "AC-1 an older version", ref: workflow.Ref{Name: "feature", Version: 9}, enabled: all,
			want: []string{"`/ai migrate feature@13`", pointer}, notWant: []string{later}},
		{name: "AC-2 the newest version", ref: workflow.Ref{Name: "feature", Version: 13}, enabled: all,
			want: []string{"follows `feature@13`, the newest version", pointer}, notWant: []string{"/ai migrate feature@", later}},
		{name: "AC-3 another workflow", ref: workflow.Ref{Name: "bug", Version: 1}, enabled: all,
			want: []string{"`/ai migrate bug@2`", pointer}, notWant: []string{"feature@"}},
		{name: "AC-5 a workflow that is not enabled", ref: workflow.Ref{Name: "bug", Version: 1}, enabled: map[string]int{"feature": 12},
			want: []string{today}, notWant: []string{"bug@2", "newest version"}},
		{name: "AC-6 a closed ticket", ref: workflow.Ref{Name: "feature", Version: 9}, enabled: all, closed: true,
			want: []string{today}, notWant: []string{"feature@13", "newest version"}},
		{name: "AC-7 an agent works", ref: workflow.Ref{Name: "feature", Version: 9}, enabled: all, labels: []string{LabelWorking},
			want: []string{"`/ai migrate feature@13`", later, pointer}},
		{name: "an agent works on the newest version", ref: workflow.Ref{Name: "feature", Version: 13}, enabled: all, labels: []string{LabelWorking},
			want: []string{"follows `feature@13`, the newest version"}, notWant: []string{later}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w, ok := cat.Get(tt.ref)
			if !ok {
				t.Fatalf("no %s", tt.ref)
			}
			got := Build(Ticket{Workflow: w, State: w.States[0], Newest: Newest(cat, tt.enabled, w), Open: !tt.closed, Labels: tt.labels})
			for _, s := range tt.want {
				if !strings.Contains(got, s) {
					t.Errorf("the block lacks %q:\n%s", s, got)
				}
			}
			for _, s := range tt.notWant {
				if strings.Contains(got, s) {
					t.Errorf("the block holds %q:\n%s", s, got)
				}
			}
		})
	}
}
