package dispatch

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// AC-7, AC-33, AC-38, FR-9, EC-18: the dispatch of a new issue places it in Refinement under `auto`
// when its version starts in a state with no agent that `/ai refine` leaves, and the refiner runs in
// the same job; any other issue waits for the board sync, in its first state.
func TestNewIssuePlacement(t *testing.T) {
	tests := map[string]struct {
		level  project.Autonomy
		labels []string
		want   string // the status after the dispatch, "" for none
		agent  string // the agent that ran, "" for none
	}{
		"auto, a feature (AC-7, AC-38)":        {level: project.AutonomyAuto, labels: []string{"workflow/feature"}, want: "status-moved", agent: "refiner"},
		"auto, no workflow label (default)":    {level: project.AutonomyAuto, want: "status-moved", agent: "refiner"},
		"auto, a bug in Triage (AC-33)":        {level: project.AutonomyAuto, labels: []string{"workflow/bug"}},
		"auto, feature@9 starts with an agent": {level: project.AutonomyAuto, labels: []string{"workflow/feature@9"}},
		"standard, a feature":                  {level: project.AutonomyStandard, labels: []string{"workflow/feature"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{replies: []agent.Result{{Text: cleanRefinement + ticket("v1")}, {Text: implementerReply}}}
			mem, svc := autoSetup(t, runner, "feature@10", "status/refinement", originalRequest, tt.level)
			svc.States.Project.Enabled = map[string]int{"feature": 10, "bug": 2}
			svc.States.Project.DefaultWorkflow = "feature"
			for _, l := range []string{"workflow/feature", "workflow/bug"} {
				if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: l}); err != nil {
					t.Fatal(err)
				}
			}
			mem.AddIssue(6, true, tt.labels...)

			ran, err := svc.RunState(ctx, 6)
			if err != nil {
				t.Fatal(err)
			}

			is := mustIssue(t, mem, 6)
			hasStatus := slices.ContainsFunc(is.Labels, func(l string) bool { return strings.HasPrefix(l, "status/") })
			if tt.want == "" {
				if hasStatus || ran || len(runner.agents) != 0 {
					t.Errorf("labels %v, ran %t, agents %v: want the issue left to the board sync", is.Labels, ran, ranAgents(runner))
				}
				return
			}
			if !ran || ranAgents(runner)[0] != tt.agent {
				t.Fatalf("ran %t, agents %v, want the %s", ran, ranAgents(runner), tt.agent)
			}
			if !is.HasLabel("workflow/feature@10") || is.HasLabel("status/backlog") {
				t.Errorf("labels = %v, want feature@10 out of Backlog", is.Labels)
			}
			// FR-17: the placement is noted, once, though the refiner started in the job.
			notes := placementNotes(mem, 6)
			if len(notes) != 1 {
				t.Fatalf("placement notes = %d, want 1:\n%s", len(notes), strings.Join(mem.Comments[6], "\n---\n"))
			}
			for _, want := range []string{"Placed by the engine", "from **Backlog** straight to **Refinement**", "`/ai stop`", "--autonomy guided",
				"ai-harness:auto-move event=placed from=backlog to=refinement"} {
				if !strings.Contains(notes[0], want) {
					t.Errorf("note misses %q:\n%s", want, notes[0])
				}
			}
			if strings.Contains(notes[0], "did not start") {
				t.Errorf("the refiner started, the note says otherwise:\n%s", notes[0])
			}
		})
	}
}

// placementNotes are the bot's comments on a placement.
func placementNotes(mem *forge.Memory, n int64) []string {
	var out []string
	for i, c := range mem.Comments[n] {
		if mem.Authors[n][i] == mem.Bot && strings.Contains(c, "Placed by the engine") {
			out = append(out, c)
		}
	}
	return out
}

// NFR-3, FR-17: when the board sync noted the placement of the same new issue already (both placed it
// at once), the dispatch adds no second note; when the refiner does not start, it says only that.
func TestPlacementNotedOnce(t *testing.T) {
	for _, short := range []bool{false, true} {
		t.Run(map[bool]string{false: "the refiner starts", true: "short on time"}[short], func(t *testing.T) {
			ctx := context.Background()
			now := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
			runner := &scriptRunner{replies: []agent.Result{{Text: cleanRefinement + ticket("v1")}}}
			mem, svc := autoSetup(t, runner, "feature@10", "status/refinement", originalRequest, project.AutonomyAuto)
			svc.States.Project.Enabled = map[string]int{"feature": 10}
			svc.States.Project.DefaultWorkflow = "feature"
			if short {
				svc.Now = func() time.Time { return now }
				svc.Deadline = now.Add(30 * time.Second) // the refiner's timeout is 1m
			}
			mem.AddIssue(6, true)
			w, _ := svc.States.Catalog.Get(svc.States.Project.WorkflowFor(nil, svc.States.Catalog).Ref)
			mem.AddComment(6, mem.Bot, "**ai-harness**\n\n- "+project.PlacementNote(w, svc.States.Project.EntryState(w)))

			if _, err := svc.RunState(ctx, 6); err != nil {
				t.Fatal(err)
			}

			if n := len(placementNotes(mem, 6)); n != 1 {
				t.Errorf("placement notes = %d, want 1", n)
			}
			notStarted := slices.ContainsFunc(mem.Comments[6], func(c string) bool { return strings.Contains(c, "did not start in this job") })
			if notStarted != short {
				t.Errorf("not-started line posted %t, want %t", notStarted, short)
			}
		})
	}
}

// FR-19, TD-1: the refiner of a placement starts in the job only with its timeout left; else the
// placement's comment says so, with the platform's wording.
func TestPlacementShortOnTime(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	runner := &scriptRunner{replies: []agent.Result{{Text: cleanRefinement + ticket("v1")}}}
	mem, svc := autoSetup(t, runner, "feature@10", "status/refinement", originalRequest, project.AutonomyAuto)
	svc.States.Project.Enabled = map[string]int{"feature": 10}
	svc.States.Project.DefaultWorkflow = "feature"
	svc.Now = func() time.Time { return now }
	svc.Deadline = now.Add(30 * time.Second) // the refiner's timeout is 1m
	mem.AddIssue(6, true)

	if ran, err := svc.RunState(ctx, 6); err != nil || ran {
		t.Fatalf("ran %t, %v: want no run", ran, err)
	}
	if got := statusOfIssue(t, mem, 6); got != "status/refinement" {
		t.Errorf("status = %s, want status/refinement", got)
	}
	note := lastComment(mem, 6)
	for _, want := range []string{"Placed by the engine", "**Refinement**", "did not start in this job", "Comment `/ai retry` to start it", "`/ai stop`"} {
		if !strings.Contains(note, want) {
			t.Errorf("note misses %q:\n%s", want, note)
		}
	}
	if len(runner.agents) != 0 {
		t.Errorf("agents run: %v", ranAgents(runner))
	}
}

// entryID: a stay begins at an add of the label after it was removed; a second add with no removal
// between (two jobs placing the same new issue, NFR-3) is the same stay.
func TestEntryID(t *testing.T) {
	const l = "status/refinement"
	add := func(id int64) forge.LabelEvent { return forge.LabelEvent{ID: id, Label: l, Added: true} }
	remove := func(id int64) forge.LabelEvent { return forge.LabelEvent{ID: id, Label: l} }
	tests := map[string]struct {
		events []forge.LabelEvent
		want   int64
	}{
		"none":                       {want: 0},
		"one add":                    {events: []forge.LabelEvent{add(3)}, want: 3},
		"two adds, no removal":       {events: []forge.LabelEvent{add(3), add(4)}, want: 3},
		"add, removal, add":          {events: []forge.LabelEvent{add(3), remove(5), add(8)}, want: 8},
		"out of order":               {events: []forge.LabelEvent{add(8), remove(5), add(3)}, want: 8},
		"other labels do not count":  {events: []forge.LabelEvent{add(3), {ID: 4, Label: "status/todo", Added: true}}, want: 3},
		"double add after a removal": {events: []forge.LabelEvent{add(3), remove(5), add(8), add(9)}, want: 8},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got := entryID(tt.events, l); got != tt.want {
				t.Errorf("entryID = %d, want %d", got, tt.want)
			}
		})
	}
}
