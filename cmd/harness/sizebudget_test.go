package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestValidateChecksTheBudgetsBySize: `harness validate` refuses a budget by size above the ceiling in
// force, which comes from harness/claude.yaml when project.yaml sets none, with the file and the key
// (FR-8, AC-8); an empty map passes (AC-9).
func TestValidateChecksTheBudgetsBySize(t *testing.T) {
	const base = "workflows:\n  default: feature\n  enabled:\n    feature: 8\n"
	tests := map[string]struct {
		limits string
		want   string // "" for no error
	}{
		"above the harness ceiling":         {"limits: { ticket_budget_usd: 20, ticket_budget_usd_by_size: { large: 60 } }\n", "limits.ticket_budget_usd_by_size.large"},
		"above the ceiling with no budget":  {"limits: { ticket_budget_usd_by_size: { large: 60 } }\n", "limits.ticket_budget_usd_by_size.large"},
		"under the ceiling":                 {"limits: { ticket_budget_usd: 20, ticket_budget_usd_by_size: { small: 10, large: 50 } }\n", ""},
		"no ceiling when the budget is off": {"limits: { ticket_budget_usd: 0, ticket_budget_usd_by_size: { large: 60 } }\n", ""},
		"an empty map":                      {"limits: { ticket_budget_usd_by_size: {} }\n", ""},
		"an unknown size":                   {"limits: { ticket_budget_usd_by_size: { huge: 10 } }\n", "limits.ticket_budget_usd_by_size.huge"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "project.yaml")
			if err := os.WriteFile(file, []byte(base+tc.limits), 0o600); err != nil {
				t.Fatal(err)
			}
			var out, errOut strings.Builder
			err := run(t.Context(), []string{"validate", "--harness", "../../harness", "--project", file}, &out, &errOut, func(string) string { return "" })
			if tc.want == "" {
				if err != nil {
					t.Fatalf("validate = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), file) {
				t.Errorf("validate = %v, want an error naming %s and %s", err, file, tc.want)
			}
		})
	}
}

// AC-1 of #677: `harness validate` takes every mode of upgrades.
func TestValidateTakesTheUpgradeModes(t *testing.T) {
	for _, mode := range []string{"propose", "auto", "off"} {
		file := filepath.Join(t.TempDir(), "project.yaml")
		if err := os.WriteFile(file, []byte("workflows:\n  default: feature\n  enabled:\n    feature: latest\nupgrades: "+mode+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		var out, errOut strings.Builder
		if err := run(t.Context(), []string{"validate", "--harness", "../../harness", "--project", file}, &out, &errOut, func(string) string { return "" }); err != nil {
			t.Errorf("upgrades: %s: validate = %v", mode, err)
		}
	}
}

// AC-18: the repository's own project.yaml validates.
func TestTheRepositoryProjectValidates(t *testing.T) {
	var out, errOut strings.Builder
	if err := run(t.Context(), []string{"validate", "--harness", "../../harness", "--project", "../../.ai-harness/project.yaml"}, &out, &errOut, func(string) string { return "" }); err != nil {
		t.Fatalf("validate = %v", err)
	}
}
