package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// AC-3 of #794: `harness validate` checks ci_workflows, and names the file, the key and the entry. The kinds
// of invalid value are tested in internal/project.
func TestValidateChecksTheCIWorkflows(t *testing.T) {
	for entry, ok := range map[string]bool{"ci": true, "Harness": false, "'c*'": false, "''": false} {
		t.Run(entry, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "project.yaml")
			if err := os.WriteFile(file, []byte("workflows:\n  default: feature\n  enabled:\n    feature: latest\nci_workflows: ["+entry+"]\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			var out, errOut strings.Builder
			err := run(t.Context(), []string{"validate", "--harness", "../../harness", "--project", file}, &out, &errOut, func(string) string { return "" })
			if ok {
				if err != nil {
					t.Errorf("validate = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "ci_workflows[0]") || !strings.Contains(err.Error(), file) {
				t.Errorf("validate = %v, want an error naming %s and the entry", err, file)
			}
		})
	}
}
