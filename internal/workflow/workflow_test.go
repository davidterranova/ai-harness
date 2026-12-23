package workflow

import (
	"errors"
	"strings"
	"testing"
	"testing/fstest"
)

const featureV1 = `
name: feature
version: 1
board: Feature
closed_state: done
states:
  - { id: todo, label: status/todo, column: Todo }
  - { id: done, label: status/done, column: Done }
transitions:
  - { from: todo, to: done, by: human }
  - { from: todo, to: done, by: [human, event:pr_merged] }
`

func TestLoadCatalog(t *testing.T) {
	cat, err := LoadCatalog(fstest.MapFS{"feature/v1.yaml": {Data: []byte(featureV1)}})
	if err != nil {
		t.Fatalf("LoadCatalog: %v", err)
	}
	w, ok := cat.Get(Ref{Name: "feature", Version: 1})
	if !ok {
		t.Fatal("feature@1 not in catalog")
	}
	if w.Board != "Feature" || w.FirstState().ID != "todo" || len(w.Transitions[1].By) != 2 {
		t.Fatalf("unexpected workflow: %+v", w)
	}
}

func TestLoadCatalogRejects(t *testing.T) {
	tests := map[string]struct {
		files fstest.MapFS
		want  string
	}{
		"path and content disagree": {
			files: fstest.MapFS{"feature/v2.yaml": {Data: []byte(featureV1)}},
			want:  "path says feature@2",
		},
		"bad file name": {
			files: fstest.MapFS{"feature/latest.yaml": {Data: []byte(featureV1)}},
			want:  "must be named <name>/v<N>.yaml",
		},
		"unknown field": {
			files: fstest.MapFS{"feature/v1.yaml": {Data: []byte(featureV1 + "colour: red\n")}},
			want:  "field colour not found",
		},
		"invalid workflow": {
			files: fstest.MapFS{"feature/v1.yaml": {Data: []byte(strings.Replace(featureV1, "closed_state: done", "closed_state: gone", 1))}},
			want:  `closed_state "gone" is not a state`,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := LoadCatalog(tc.files)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want error containing %q", err, tc.want)
			}
		})
	}
}

func TestValidate(t *testing.T) {
	valid := Workflow{
		Name: "feature", Version: 1, Board: "Feature", ClosedState: "done",
		States:      []State{{ID: "todo", Label: "status/todo", Column: "Todo"}, {ID: "done", Label: "status/done", Column: "Done"}},
		Transitions: []Transition{{From: "todo", To: "done", By: []string{"human"}}},
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid workflow rejected: %v", err)
	}
	tests := map[string]struct {
		mutate func(*Workflow)
		want   string
	}{
		"label without status prefix": {func(w *Workflow) { w.States[0].Label = "todo" }, `must start with "status/"`},
		"duplicate column":            {func(w *Workflow) { w.States[1].Column = "Todo" }, `duplicate column "Todo"`},
		"duplicate id":                {func(w *Workflow) { w.States[1].ID = "todo"; w.ClosedState = "todo" }, `duplicate id`},
		"unknown transition target":   {func(w *Workflow) { w.Transitions[0].To = "nowhere" }, `to "nowhere" is not a state`},
		"bad actor":                   {func(w *Workflow) { w.Transitions[0].By = []string{"robot"} }, `by "robot"`},
		"no board":                    {func(w *Workflow) { w.Board = " " }, "board is required"},
		"split state unknown":         {func(w *Workflow) { w.SplitState = "nowhere" }, `split_state "nowhere" is not a state`},
		"split state is the closed":   {func(w *Workflow) { w.SplitState = "done" }, "split_state must not be the closed_state"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			w := valid
			w.States = append([]State(nil), valid.States...)
			w.Transitions = append([]Transition(nil), valid.Transitions...)
			tc.mutate(&w)
			if err := w.Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want error containing %q", err, tc.want)
			}
		})
	}
}

// TD-3 of #552: an event leads out of a state to one target, except auto_approved to two when one of
// them is the state's design_required target.
func TestValidateEventTargets(t *testing.T) {
	states := []State{
		{ID: "refinement", Label: "status/refinement", Column: "Refinement"},
		{ID: "architecture", Label: "status/architecture", Column: "Architecture"},
		{ID: "todo", Label: "status/todo", Column: "Todo"},
		{ID: "done", Label: "status/done", Column: "Done"},
	}
	designRequired := Transition{From: "refinement", To: "architecture", By: []string{EventActor(EventDesignRequired)}}
	tests := map[string]struct {
		transitions []Transition
		want        string // "" for valid
	}{
		"one target per event": {transitions: []Transition{
			designRequired,
			{From: "refinement", To: "todo", By: []string{ActorHuman, EventActor(EventAutoApproved)}},
		}},
		"the feature@11 pair": {transitions: []Transition{
			{From: "refinement", To: "todo", By: []string{ActorHuman, EventActor(EventAutoApproved)}},
			designRequired,
			{From: "refinement", To: "architecture", By: []string{EventActor(EventAutoApproved)}},
		}},
		"one event on two lines to the same target": {transitions: []Transition{
			designRequired,
			{From: "refinement", To: "architecture", By: []string{ActorHuman, EventActor(EventDesignRequired)}},
		}},
		"two targets by design_required": {transitions: []Transition{
			designRequired,
			{From: "refinement", To: "todo", By: []string{EventActor(EventDesignRequired)}},
		}, want: `event "design_required" leads out of state "refinement" to more than one state (architecture, todo)`},
		"two targets by auto_approved, neither the design target": {transitions: []Transition{
			{From: "refinement", To: "todo", By: []string{EventActor(EventAutoApproved)}},
			{From: "refinement", To: "done", By: []string{EventActor(EventAutoApproved)}},
		}, want: `event "auto_approved" leads out of state "refinement" to more than one state (todo, done)`},
		"two targets by auto_approved, no design_required move": {transitions: []Transition{
			{From: "refinement", To: "todo", By: []string{EventActor(EventAutoApproved)}},
			{From: "refinement", To: "architecture", By: []string{EventActor(EventAutoApproved)}},
		}, want: `event "auto_approved" leads out of state "refinement"`},
		"three targets by auto_approved": {transitions: []Transition{
			designRequired,
			{From: "refinement", To: "todo", By: []string{EventActor(EventAutoApproved)}},
			{From: "refinement", To: "architecture", By: []string{EventActor(EventAutoApproved)}},
			{From: "refinement", To: "done", By: []string{EventActor(EventAutoApproved)}},
		}, want: `event "auto_approved" leads out of state "refinement" to more than one state (todo, architecture, done)`},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			w := Workflow{Name: "feature", Version: 1, Board: "Feature", ClosedState: "done", States: states, Transitions: tc.transitions}
			err := w.Validate()
			if tc.want == "" {
				if err != nil {
					t.Fatalf("valid workflow rejected: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want error containing %q", err, tc.want)
			}
		})
	}
}

func TestParseRefAndLabel(t *testing.T) {
	ref, err := ParseRef("feature@2")
	if err != nil || ref != (Ref{Name: "feature", Version: 2}) || ref.Label() != "workflow/feature@2" {
		t.Fatalf("ParseRef: %v %v", ref, err)
	}
	for _, bad := range []string{"feature", "feature@0", "feature@x", "Feature@1", "@1"} {
		if _, err := ParseRef(bad); !errors.Is(err, ErrInvalidRef) {
			t.Errorf("ParseRef(%q) = %v, want ErrInvalidRef", bad, err)
		}
	}
	tests := []struct {
		label   string
		name    string
		version int
		ok      bool
	}{
		{"workflow/bug", "bug", 0, true},
		{"workflow/feature@2", "feature", 2, true},
		{"workflow/feature@two", "", 0, false},
		{"workflow/Bug", "", 0, false},
		{"status/todo", "", 0, false},
	}
	for _, tc := range tests {
		name, version, ok := ParseLabel(tc.label)
		if name != tc.name || version != tc.version || ok != tc.ok {
			t.Errorf("ParseLabel(%q) = %q %d %t", tc.label, name, version, ok)
		}
	}
}

func TestCheckImmutable(t *testing.T) {
	base := map[string][]byte{"harness/workflows/feature/v1.yaml": []byte("a")}
	if removed, err := CheckImmutable(base, map[string][]byte{"harness/workflows/feature/v1.yaml": []byte("a"), "harness/workflows/feature/v2.yaml": []byte("b")}); err != nil || len(removed) != 0 {
		t.Fatalf("adding a version must be allowed: %v, %v", removed, err)
	}
	if _, err := CheckImmutable(base, map[string][]byte{"harness/workflows/feature/v1.yaml": []byte("changed")}); err == nil || !strings.Contains(err.Error(), "cannot change") {
		t.Fatalf("editing a version must fail, got %v", err)
	}
	// Removing is not an error here: harness workflows --base checks that no ticket is pinned to it.
	if removed, err := CheckImmutable(base, map[string][]byte{}); err != nil || len(removed) != 1 || removed[0] != "harness/workflows/feature/v1.yaml" {
		t.Fatalf("a removed version must be reported, got %v, %v", removed, err)
	}
}

func TestSplitStateAndItsEvents(t *testing.T) {
	const src = `
name: feature
version: 6
board: Feature
closed_state: done
split_state: split
states:
  - { id: refinement, label: status/refinement, column: Refinement }
  - { id: todo, label: status/todo, column: Todo }
  - { id: split, label: status/split, column: Split }
  - { id: done, label: status/done, column: Done }
transitions:
  - { from: refinement, to: todo, by: human }
  - { from: refinement, to: split, by: event:split_approved }
  - { from: split, to: done, by: event:parts_done }
`
	w, err := Decode([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Validate(); err != nil {
		t.Fatal(err)
	}
	if w.SplitState != "split" {
		t.Fatalf("SplitState = %q", w.SplitState)
	}
	tests := []struct {
		from, to, actor string
		want            bool
	}{
		{"refinement", "split", EventActor(EventSplitApproved), true},
		{"refinement", "split", ActorHuman, false}, // a human moving it by label is reverted (EC-23)
		{"split", "todo", ActorHuman, false},
		{"split", "done", EventActor("parts_done"), true},
		{"split", "done", ActorHuman, false}, // closing the ticket moves it to Done, which is not a label move
	}
	for _, tc := range tests {
		if got := w.Allows(tc.from, tc.to, tc.actor); got != tc.want {
			t.Errorf("Allows(%s, %s, %s) = %t", tc.from, tc.to, tc.actor, got)
		}
	}
}

func TestPartsDoneStateAndTheParentBranch(t *testing.T) {
	states := []State{{ID: "todo", Label: "status/todo", Column: "Todo"}, {ID: "review", Label: "status/review", Column: "Review"},
		{ID: "split", Label: "status/split", Column: "Split"}, {ID: "done", Label: "status/done", Column: "Done"}}
	tests := map[string]struct {
		split       string
		transitions []Transition
		wantState   string
		wantBranch  bool
	}{
		"parts done closes the ticket":    {split: "split", transitions: []Transition{{From: "split", To: "done", By: []string{"event:parts_done"}}}, wantState: "done"},
		"parts done sends it to review":   {split: "split", transitions: []Transition{{From: "split", To: "review", By: []string{"event:parts_done"}}}, wantState: "review", wantBranch: true},
		"another event is not parts done": {split: "split", transitions: []Transition{{From: "split", To: "review", By: []string{"human"}}}},
		"no split state":                  {transitions: []Transition{{From: "split", To: "review", By: []string{"event:parts_done"}}}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			w := Workflow{Name: "feature", Version: 1, Board: "B", ClosedState: "done", SplitState: tt.split, States: states, Transitions: tt.transitions}
			to, ok := w.PartsDoneState()
			if got := to.ID; got != tt.wantState || ok != (tt.wantState != "") {
				t.Errorf("PartsDoneState = %q, %t, want %q", got, ok, tt.wantState)
			}
			if got := w.KeepsParentBranch(); got != tt.wantBranch {
				t.Errorf("KeepsParentBranch = %t, want %t", got, tt.wantBranch)
			}
		})
	}
}

func TestFixPartTarget(t *testing.T) {
	states := []State{{ID: "review", Label: "status/review", Column: "Review"},
		{ID: "split", Label: "status/split", Column: "Split"}, {ID: "done", Label: "status/done", Column: "Done"}}
	withEvent := []Transition{{From: "review", To: "split", By: []string{"event:fix_part_opened"}}}
	byHuman := []Transition{{From: "review", To: "split", By: []string{"human"}}}
	tests := map[string]struct {
		transitions []Transition
		from        string
		want        string
	}{
		"the event leads from review to split": {transitions: withEvent, from: "review", want: "split"},
		"not from another state":               {transitions: withEvent, from: "done"},
		"another actor is not the event":       {transitions: byHuman, from: "review"},
		"no transition":                        {from: "review"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			w := Workflow{Name: "feature", Version: 1, Board: "B", ClosedState: "done", SplitState: "split", States: states, Transitions: tt.transitions}
			from, _ := w.StateByID(tt.from)
			to, ok := w.FixPartTarget(from)
			if to.ID != tt.want || ok != (tt.want != "") {
				t.Errorf("FixPartTarget(%s) = %q, %t, want %q", tt.from, to.ID, ok, tt.want)
			}
			if tt.want != "" && w.Allows(tt.from, tt.want, ActorHuman) {
				t.Errorf("a human must not be allowed review → split")
			}
		})
	}
}

func TestDesignRequiredTarget(t *testing.T) {
	states := []State{{ID: "refinement", Label: "status/refinement", Column: "Refinement"},
		{ID: "architecture", Label: "status/architecture", Column: "Architecture"}, {ID: "done", Label: "status/done", Column: "Done"}}
	human := Transition{From: "refinement", To: "architecture", By: []string{"human"}}
	event := Transition{From: "refinement", To: "architecture", By: []string{"event:design_required"}}
	tests := map[string]struct {
		transitions []Transition
		from        string
		want        string
	}{
		"the event leads from refinement to architecture": {transitions: []Transition{human, event}, from: "refinement", want: "architecture"},
		"not from another state":                          {transitions: []Transition{human, event}, from: "done"},
		"a human move alone is not the event":             {transitions: []Transition{human}, from: "refinement"},
		"another event is not this one":                   {transitions: []Transition{{From: "refinement", To: "architecture", By: []string{"event:split_approved"}}}, from: "refinement"},
		"no transition":                                   {from: "refinement"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			w := Workflow{Name: "feature", Version: 1, Board: "B", ClosedState: "done", States: states, Transitions: tt.transitions}
			from, _ := w.StateByID(tt.from)
			to, ok := w.DesignRequiredTarget(from)
			if to.ID != tt.want || ok != (tt.want != "") {
				t.Errorf("DesignRequiredTarget(%s) = %q, %t, want %q", tt.from, to.ID, ok, tt.want)
			}
		})
	}
}

func TestApprovedState(t *testing.T) {
	states := []State{{ID: "refinement", Label: "status/refinement", Column: "Refinement"},
		{ID: "architecture", Label: "status/architecture", Column: "Architecture"}, {ID: "todo", Label: "status/todo", Column: "Todo"},
		{ID: "in-progress", Label: "status/in-progress", Column: "In Progress"}, {ID: "done", Label: "status/done", Column: "Done"}}
	human := func(from, to string) Transition { return Transition{From: from, To: to, By: []string{"human"}} }
	tests := map[string]struct {
		transitions []Transition
		from        string
		want        string
	}{
		"Refinement skips the optional Architecture": {transitions: []Transition{human("refinement", "architecture"), human("refinement", "todo")}, from: "refinement", want: "todo"},
		"Architecture goes on to Todo":               {transitions: []Transition{human("architecture", "refinement"), human("architecture", "todo")}, from: "architecture", want: "todo"},
		"an earlier state is no approval":            {transitions: []Transition{human("todo", "refinement")}, from: "todo"},
		"the closed state is no approval":            {transitions: []Transition{human("todo", "done")}, from: "todo"},
		"an event's move is no approval":             {transitions: []Transition{{From: "refinement", To: "todo", By: []string{"event:design_required"}}}, from: "refinement"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			w := Workflow{Name: "feature", Version: 1, Board: "B", ClosedState: "done", States: states, Transitions: tt.transitions}
			from, _ := w.StateByID(tt.from)
			to, ok := w.ApprovedState(from)
			if to.ID != tt.want || ok != (tt.want != "") {
				t.Errorf("ApprovedState(%s) = %q, %t, want %q", tt.from, to.ID, ok, tt.want)
			}
		})
	}
}

func TestOnEnterAndAllows(t *testing.T) {
	const src = `
name: feature
version: 2
board: Feature
closed_state: done
states:
  - { id: todo, label: status/todo, column: Todo }
  - { id: doing, label: status/doing, column: Doing, on_enter: implementer }
  - { id: check, label: status/check, column: Check, on_enter: { agent: implementer, prompt: prompts/reproduce.md, model: strong } }
  - { id: done, label: status/done, column: Done }
transitions:
  - { from: todo, to: doing, by: human }
  - { from: doing, to: done, by: [agent:implementer, event:pr_merged] }
`
	w, err := Decode([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Validate(); err != nil {
		t.Fatal(err)
	}
	if h := w.States[1].OnEnter; h == nil || h.Agent != "implementer" || h.Prompt != "" {
		t.Fatalf("scalar on_enter = %+v", h)
	}
	if h := w.States[2].OnEnter; h == nil || h.Agent != "implementer" || h.Prompt != "prompts/reproduce.md" || h.Model != "strong" {
		t.Fatalf("mapping on_enter = %+v", h)
	}
	if w.States[0].OnEnter != nil {
		t.Fatal("todo has no agent")
	}
	tests := []struct {
		from, to, actor string
		want            bool
	}{
		{"todo", "doing", ActorHuman, true},
		{"todo", "doing", AgentActor("implementer"), false},
		{"doing", "done", AgentActor("implementer"), true},
		{"doing", "done", EventActor("pr_merged"), true},
		{"doing", "done", ActorHuman, false},
		{"todo", "done", ActorHuman, false},
		{"done", "done", ActorHuman, true},
	}
	for _, tc := range tests {
		if got := w.Allows(tc.from, tc.to, tc.actor); got != tc.want {
			t.Errorf("Allows(%s, %s, %s) = %t", tc.from, tc.to, tc.actor, got)
		}
	}
	if got := w.Agents(); len(got) != 2 || got[0] != "implementer" {
		t.Fatalf("Agents = %v", got)
	}
}

func TestMoveCommands(t *testing.T) {
	w := Workflow{
		States: []State{
			{ID: "refinement"}, {ID: "todo"}, {ID: "in-progress"}, {ID: "in-review"}, {ID: "done"},
		},
		Transitions: []Transition{
			{From: "refinement", To: "todo", By: []string{ActorHuman}},
			{From: "todo", To: "refinement", By: []string{ActorHuman}},
			{From: "todo", To: "in-progress", By: []string{ActorHuman}},
			{From: "in-progress", To: "todo", By: []string{ActorHuman}},
			{From: "in-progress", To: "in-review", By: []string{AgentActor("implementer"), ActorHuman}},
			{From: "in-review", To: "done", By: []string{EventActor("pr_merged")}},
		},
	}
	verbs := func(from string) string {
		var out []string
		for _, m := range w.MoveCommands(State{ID: from}) {
			out = append(out, m.Verb+">"+m.To.ID)
		}
		return strings.Join(out, ",")
	}
	for from, want := range map[string]string{
		"todo":        "refine>refinement,start>in-progress",
		"in-progress": "back>todo", // the skip to In Review has no command
		"refinement":  "",          // approve is not a move command here: an agent plans
		"in-review":   "",          // only the pr_merged event moves it
	} {
		if got := verbs(from); got != want {
			t.Errorf("MoveCommands(%s) = %q, want %q", from, got, want)
		}
	}
	if m, ok := w.MoveFor(State{ID: "todo"}, VerbStart); !ok || m.To.ID != "in-progress" {
		t.Errorf("MoveFor(todo, start) = %+v, %t", m, ok)
	}
	if _, ok := w.MoveFor(State{ID: "todo"}, VerbDesign); ok {
		t.Error("a workflow with no Architecture has no design move")
	}
	if !w.MovesInto(VerbStart, State{ID: "in-progress"}) || w.MovesInto(VerbStart, State{ID: "todo"}) {
		t.Error("MovesInto names the target of the command")
	}
}

// The moves of a Backlog state (feature@10): `/ai refine` and `/ai design` out of it, `/ai back` to it
// from Todo. The moves the engine makes by event have no command.
func TestMoveCommandsWithBacklog(t *testing.T) {
	w := Workflow{
		States: []State{{ID: "backlog"}, {ID: "refinement"}, {ID: "architecture"}, {ID: "todo"}, {ID: "in-progress"}},
		Transitions: []Transition{
			{From: "backlog", To: "refinement", By: []string{ActorHuman}},
			{From: "backlog", To: "architecture", By: []string{ActorHuman}},
			{From: "todo", To: "backlog", By: []string{ActorHuman}},
			{From: "refinement", To: "todo", By: []string{ActorHuman, EventActor(EventAutoApproved)}},
			{From: "todo", To: "refinement", By: []string{ActorHuman}},
			{From: "todo", To: "in-progress", By: []string{ActorHuman, EventActor(EventAutoStarted)}},
		},
	}
	tests := []struct {
		from string
		want string
	}{
		{"backlog", "refine>refinement,design>architecture"},
		{"todo", "back>backlog,refine>refinement,start>in-progress"},
		{"refinement", ""},
	}
	for _, tt := range tests {
		var got []string
		for _, m := range w.MoveCommands(State{ID: tt.from}) {
			got = append(got, m.Verb+">"+m.To.ID)
		}
		if strings.Join(got, ",") != tt.want {
			t.Errorf("MoveCommands(%s) = %q, want %q", tt.from, strings.Join(got, ","), tt.want)
		}
	}
	if !w.MovesInto(VerbBack, State{ID: "backlog"}) {
		t.Error("`/ai back` moves a ticket into Backlog")
	}
}
