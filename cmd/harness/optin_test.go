package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestValidateChecksTheOptInTests: `harness validate` refuses an opt_in_tests entry without a command,
// or two entries of the same name, naming the file, the key and the entry (#527 AC-23, FR-2, EC-14);
// valid suites pass.
func TestValidateChecksTheOptInTests(t *testing.T) {
	const base = "workflows:\n  default: feature\n  enabled:\n    feature: 8\n"
	const suite = "  - name: claude-it\n    command: make test-claude-it\n    paths: [harness/**]\n"
	tests := map[string]struct {
		extra string
		want  string // "" for no error
	}{
		"valid suites":     {"opt_in_tests:\n" + suite + "  - name: sandbox-it\n    command: make test-sandbox-it\n    paths: [internal/sandbox/**]\n", ""},
		"no command":       {"opt_in_tests:\n" + suite + "  - name: sandbox-it\n    paths: [internal/sandbox/**]\n", "opt_in_tests[1] (sandbox-it): no command"},
		"a duplicate name": {"opt_in_tests:\n" + suite + suite, `opt_in_tests[1]: name "claude-it" is used twice`},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "project.yaml")
			if err := os.WriteFile(file, []byte(base+tc.extra), 0o600); err != nil {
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
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("validate = %v, want an error naming %s", err, tc.want)
			}
		})
	}
}
