package project

import (
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func catalog(t *testing.T) workflow.Catalog {
	t.Helper()
	cat, err := workflow.NewCatalog(workflow.Workflow{
		Name: "feature", Version: 1, Board: "Feature", ClosedState: "done",
		States: []workflow.State{{ID: "todo", Label: "status/todo", Column: "Todo"}, {ID: "done", Label: "status/done", Column: "Done"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

func TestDecodeAndValidate(t *testing.T) {
	cfg, err := Decode([]byte("workflows:\n  default: feature\n  enabled:\n    feature: 1\n"))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if err := cfg.Validate(catalog(t)); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if ref, ok := cfg.Pin("feature"); !ok || ref.String() != "feature@1" {
		t.Fatalf("Pin = %v %t", ref, ok)
	}
}

func TestValidateRejects(t *testing.T) {
	tests := map[string]struct {
		cfg  Config
		want string
	}{
		"default not enabled": {Config{DefaultWorkflow: "bug", Enabled: map[string]int{"feature": 1}}, `"bug" is not enabled`},
		"unknown version":     {Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 2}}, "feature@2 is not in the catalog"},
		"nothing enabled":     {Config{DefaultWorkflow: "feature"}, "at least one workflow"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if err := tc.cfg.Validate(catalog(t)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want error containing %q", err, tc.want)
			}
		})
	}
}

func TestDecodeRejectsUnknownFields(t *testing.T) {
	if _, err := Decode([]byte("workflow:\n  default: feature\n")); err == nil {
		t.Fatal("a typo in a field name must be rejected")
	}
}
