package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRepositorySettingsAreCheckedBeforeAnyRun: `harness validate` and `harness dispatch` refuse an
// invalid claude.defaults or agents.<name> value, or a model that resolves to nothing, with the key
// (AC-20 to AC-22, AC-24 to AC-26, AC-31). dispatch refuses it before it opens the forge, so before any
// run: the empty environment of the test would fail it there otherwise.
func TestRepositorySettingsAreCheckedBeforeAnyRun(t *testing.T) {
	const base = "workflows:\n  default: feature\n  enabled:\n    feature: 8\n"
	tests := map[string]struct {
		extra    string
		want     string
		dispatch bool // dispatch refuses it too; agent names are checked by validate only (A-8)
	}{
		"AC-20 effort":                 {"claude: { defaults: { effort: extreme } }\n", "claude.defaults.effort", true},
		"AC-20 effort of an agent":     {"agents: { reviewer: { effort: extreme } }\n", "agents.reviewer.effort", true},
		"AC-21 max_turns":              {"agents: { implementer: { max_turns: 0 } }\n", "agents.implementer.max_turns", true},
		"AC-21 subagent_max_turns":     {"claude: { defaults: { subagent_max_turns: 0 } }\n", "claude.defaults.subagent_max_turns", true},
		"AC-22 timeout":                {"agents: { implementer: { timeout: -5m } }\n", "agents.implementer.timeout", true},
		"AC-25 AC-26 an unknown alias": {"agents: { implementer: { model: huge } }\n", "agents.implementer.model", true},
		"an unknown default alias":     {"claude: { defaults: { model: huge } }\n", "claude.defaults.model", true},
		"AC-31 an unknown agent":       {"agents: { unknown: { max_turns: 3 } }\n", `"unknown"`, false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "project.yaml")
			if err := os.WriteFile(file, []byte(base+tc.extra), 0o600); err != nil {
				t.Fatal(err)
			}
			var out, errOut strings.Builder
			err := run(t.Context(), []string{"validate", "--harness", "../../harness", "--project", file}, &out, &errOut, func(string) string { return "" })
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), file) {
				t.Errorf("validate = %v, want an error naming %s and %s", err, file, tc.want)
			}
			err = run(t.Context(), []string{"dispatch", "--issue", "1", "--harness", "../../harness", "--project", file}, &out, &errOut, func(string) string { return "" })
			if named := err != nil && strings.Contains(err.Error(), tc.want); named != tc.dispatch {
				t.Errorf("dispatch = %v, want an error naming %s: %t", err, tc.want, tc.dispatch)
			}
		})
	}
}

// AC-10, AC-11: an alias the repository defines can be named; validate accepts it.
func TestRepositoryAliasesValidate(t *testing.T) {
	file := filepath.Join(t.TempDir(), "project.yaml")
	raw := "workflows:\n  default: feature\n  enabled:\n    feature: 8\nclaude:\n  models: { huge: claude-huge-1 }\n  defaults: { model: huge, effort: medium }\nagents:\n  implementer: { model: huge, max_turns: 120, timeout: 90m }\n"
	if err := os.WriteFile(file, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut strings.Builder
	if err := run(t.Context(), []string{"validate", "--harness", "../../harness", "--project", file}, &out, &errOut, func(string) string { return "" }); err != nil {
		t.Fatalf("validate = %v", err)
	}
}
