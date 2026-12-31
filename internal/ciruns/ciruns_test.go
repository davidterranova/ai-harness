package ciruns

import (
	"slices"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestLatest(t *testing.T) {
	run := func(id int64, workflow string) forge.Run { return forge.Run{ID: id, Workflow: workflow} }
	tests := map[string]struct {
		runs []forge.Run
		want []int64
	}{
		"no run":                                  {nil, nil},
		"one per workflow, newest first":          {[]forge.Run{run(1, "a.yaml"), run(5, "b.yaml"), run(3, "a.yaml")}, []int64{5, 3}},
		"the latest whatever the order":           {[]forge.Run{run(3, "a.yaml"), run(1, "a.yaml")}, []int64{3}},
		"the engine's own workflows are left out": {[]forge.Run{run(9, "agents.yaml"), run(8, "agents.yml"), run(7, "harness.yaml"), run(6, "harness.yml"), run(1, "ci.yaml")}, []int64{1}},
		"a name that only holds an engine's":      {[]forge.Run{run(2, "test-harness.yaml")}, []int64{2}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var got []int64
			for _, r := range Latest(tt.runs) {
				got = append(got, r.ID)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("Latest = %v, want %v", got, tt.want)
			}
		})
	}
}
