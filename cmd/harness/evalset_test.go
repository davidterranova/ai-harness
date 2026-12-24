package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/eval"
)

// AC-17: `harness validate` passes with the repository's eval set, and fails on a copy of the harness
// directory whose set lists a ticket twice (EC-10).
func TestValidateChecksTheEvalSet(t *testing.T) {
	project := filepath.Join(t.TempDir(), "project.yaml")
	if err := os.WriteFile(project, []byte("workflows:\n  default: feature\n  enabled:\n    feature: 8\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(t.TempDir(), "harness")
	if err := os.CopyFS(copied, os.DirFS("../../harness")); err != nil {
		t.Fatal(err)
	}
	set := filepath.Join(copied, "eval", "set.yaml")
	raw, err := os.ReadFile(set)
	if err != nil {
		t.Fatal(err)
	}
	dup := string(raw) + "  - id: 240\n    runs: [{agent: reviewer, round: 1}]\n"
	if err := os.WriteFile(set, []byte(dup), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, harness, want string
	}{
		{"the repository's set", "../../harness", ""},
		{"a duplicate ticket", copied, "#240 is listed twice"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut strings.Builder
			err := run(t.Context(), []string{"validate", "--harness", tc.harness, "--project", project}, &out, &errOut, func(string) string { return "" })
			switch {
			case tc.want == "" && err != nil:
				t.Fatalf("validate = %v", err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "eval/set.yaml")):
				t.Fatalf("validate = %v, want an error naming eval/set.yaml and %q", err, tc.want)
			}
		})
	}
}

// #599 AC-2: the repository's set holds at least 5 undesigned small tickets that list both a first
// review and a first implementer run, so a `small` cell can be measured on each agent (FR-3).
func TestEvalSetHoldsEnoughUndesignedSmallTickets(t *testing.T) {
	set, ok, err := eval.LoadSet(os.DirFS("../../harness"))
	if err != nil || !ok {
		t.Fatalf("LoadSet = %v, %v", ok, err)
	}
	var ids []int64
	for _, tk := range set.Tickets {
		if tk.Size != "small" || tk.Designed {
			continue
		}
		var reviewer, implementer bool
		for _, r := range tk.Runs {
			reviewer = reviewer || (r.Agent == "reviewer" && r.Round == 1)
			implementer = implementer || (r.Agent == "implementer" && r.Round == 1)
		}
		if reviewer && implementer {
			ids = append(ids, tk.ID)
		}
	}
	if len(ids) < 5 || !slices.Contains(ids, 389) {
		t.Fatalf("undesigned small tickets with a review and an implementer run = %v, want at least 5, #389 included", ids)
	}
}
