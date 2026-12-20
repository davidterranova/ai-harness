package boardsync

import (
	"os"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// AC-7, AC-33, FR-9, EC-18 of #438: the board sync places a new issue by the rule the dispatch places
// it by (project.Config.EntryState): Refinement for a feature@10 issue under `autonomy: auto`, its
// first state otherwise, and a bug in Triage at every level. An issue with a status keeps it.
func TestDecidePlacesANewIssueByTheLevel(t *testing.T) {
	cat, err := workflow.LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]struct {
		level  project.Autonomy
		labels []string
		want   string
	}{
		"auto, a feature":               {level: project.AutonomyAuto, labels: []string{"workflow/feature"}, want: "refinement"},
		"auto, no workflow label":       {level: project.AutonomyAuto, want: "refinement"},
		"auto, a bug":                   {level: project.AutonomyAuto, labels: []string{"workflow/bug"}, want: "triage"},
		"auto, a feature with a status": {level: project.AutonomyAuto, labels: []string{"workflow/feature@10", "status/backlog"}, want: "backlog"},
		"standard, a feature":           {level: project.AutonomyStandard, labels: []string{"workflow/feature"}, want: "backlog"},
		"no level, a feature":           {labels: []string{"workflow/feature"}, want: "backlog"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			proj := project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 10, "bug": 2}, Autonomy: tt.level}
			is := forge.Issue{Open: true, Labels: tt.labels}

			d := Decide(is, nil, cat, proj)

			if d.Skip || d.State.ID != tt.want {
				t.Fatalf("decision = %+v, want state %s", d, tt.want)
			}
			// FR-17: a placement past the first state is explained, with the marker the dispatch reads.
			notes := strings.Join(d.Notes, "\n")
			placed := strings.Contains(notes, "Placed by the engine")
			if wantNote := tt.want == "refinement"; placed != wantNote {
				t.Errorf("placement note %t, want %t: %v", placed, wantNote, d.Notes)
			} else if placed && !strings.Contains(notes, "ai-harness:auto-move event=placed from=backlog to=refinement") {
				t.Errorf("the note has no marker: %v", d.Notes)
			}
			// The dispatch's rule: the same version and, for an issue with no status, the same state.
			ch := proj.WorkflowFor(is.Labels, cat)
			w, _ := cat.Get(ch.Ref)
			if ch.Ref != d.Workflow || (len(tt.labels) < 2 && proj.EntryState(w).ID != d.State.ID) {
				t.Errorf("the dispatch's rule gives %s in %s, the sync %s in %s", ch.Ref, proj.EntryState(w).ID, d.Workflow, d.State.ID)
			}
		})
	}
}
