package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// TestRefinementQuestionsInTheProjectFile checks refinement.questions through loadConfig, which both
// `harness validate` and `harness dispatch` read the project file with (dispatch before any agent
// runs), and through `harness validate` itself.
func TestRefinementQuestionsInTheProjectFile(t *testing.T) {
	const base = "workflows:\n  default: feature\n  enabled:\n    feature: 8\n"
	tests := map[string]struct {
		extra   string
		want    string
		wantErr []string
	}{
		"no refinement key": {"", project.QuestionsAsk, nil},
		"empty refinement":  {"refinement: {}\n", project.QuestionsAsk, nil},
		"decide":            {"refinement:\n  questions: decide\n", project.QuestionsDecide, nil},
		"capitalised":       {"refinement:\n  questions: Decide\n", "", []string{"project.yaml", `"Decide"`, "ask", "decide"}},
		"unknown key":       {"refinement:\n  mode: decide\n", "", []string{"project.yaml", "field mode not found"}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "project.yaml")
			if err := os.WriteFile(file, []byte(base+tc.extra), 0o600); err != nil {
				t.Fatal(err)
			}
			_, proj, err := loadConfig(options{harnessDir: "../../harness", projectFile: file})
			var out, errOut strings.Builder
			verr := run(t.Context(), []string{"validate", "--harness", "../../harness", "--project", file}, &out, &errOut, func(string) string { return "" })
			if tc.wantErr != nil {
				for _, e := range []error{err, verr} {
					if e == nil {
						t.Fatalf("no error, want one naming %q", tc.wantErr)
					}
					for _, w := range tc.wantErr {
						if !strings.Contains(e.Error(), w) {
							t.Errorf("error %q does not name %q", e, w)
						}
					}
				}
				return
			}
			if err != nil || verr != nil || proj.Refinement.Questions != tc.want {
				t.Fatalf("loadConfig = %q, %v; validate = %v; want %q", proj.Refinement.Questions, err, verr, tc.want)
			}
		})
	}
}
