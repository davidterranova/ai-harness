package optin

import (
	"reflect"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestDue(t *testing.T) {
	rules := []Suite{
		{Name: "claude-it", Command: "make test-claude-it", Paths: []string{"harness/agents/**", "harness/claude.yaml"}},
		{Name: "sandbox-it", Command: "make test-sandbox-it", Paths: []string{"internal/sandbox/**"}},
	}
	complete := func(files ...forge.ChangedFile) forge.ChangedFiles {
		return forge.ChangedFiles{Files: files, Complete: true}
	}
	type due struct {
		name       string
		matched    []string
		incomplete bool
	}
	tests := []struct {
		name    string
		rules   []Suite
		files   forge.ChangedFiles
		records []Record
		want    []due
	}{
		{name: "no rules", files: complete(forge.ChangedFile{Path: "harness/claude.yaml"})},
		{name: "EC-1 no path matches", rules: rules, files: complete(forge.ChangedFile{Path: "docs/usage.md"})},
		{
			name:  "matches in rule order, paths sorted",
			rules: rules,
			files: complete(
				forge.ChangedFile{Path: "internal/sandbox/b.go"},
				forge.ChangedFile{Path: "harness/claude.yaml"},
				forge.ChangedFile{Path: "harness/agents/implementer.yaml"},
				forge.ChangedFile{Path: "docs/usage.md"},
			),
			want: []due{
				{name: "claude-it", matched: []string{"harness/agents/implementer.yaml", "harness/claude.yaml"}},
				{name: "sandbox-it", matched: []string{"internal/sandbox/b.go"}},
			},
		},
		{
			name:  "EC-2 a rename counts its old path",
			rules: rules,
			files: complete(forge.ChangedFile{Path: "internal/x/a.go", PreviousPath: "internal/sandbox/a.go"}),
			want:  []due{{name: "sandbox-it", matched: []string{"internal/sandbox/a.go"}}},
		},
		{
			name:  "EC-3 a deleted file counts",
			rules: rules,
			files: complete(forge.ChangedFile{Path: "internal/sandbox/a.go"}),
			want:  []due{{name: "sandbox-it", matched: []string{"internal/sandbox/a.go"}}},
		},
		{
			name:    "a recorded suite is not due; a record of a suite that does not apply is ignored",
			rules:   rules,
			files:   complete(forge.ChangedFile{Path: "harness/claude.yaml"}, forge.ChangedFile{Path: "internal/sandbox/a.go"}),
			records: []Record{{Suite: "claude-it", Outcome: OutcomeRun, By: "alice", Command: 7}, {Suite: "other", Outcome: OutcomeDismissed}},
			want:    []due{{name: "sandbox-it", matched: []string{"internal/sandbox/a.go"}}},
		},
		{
			name:  "EC-16 an incomplete listing makes every suite due",
			rules: rules,
			files: forge.ChangedFiles{Files: []forge.ChangedFile{{Path: "docs/usage.md"}}},
			want:  []due{{name: "claude-it", incomplete: true}, {name: "sandbox-it", incomplete: true}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []due
			for _, p := range Due(tt.rules, tt.files, tt.records) {
				got = append(got, due{name: p.Name, matched: p.Matched, incomplete: p.Incomplete})
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Due = %+v, want %+v", got, tt.want)
			}
		})
	}
}
