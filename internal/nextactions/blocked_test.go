package nextactions

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// TD-2 of #744: the states before the work starts, for every published version. The rule names no state, so a
// new version whose states come in another order fails here.
func TestBeforeWorkOverTheCatalog(t *testing.T) {
	want := map[string][]string{
		"feature@4":  {"todo"},
		"feature@5":  {"refinement", "todo"},
		"feature@6":  {"refinement", "architecture", "todo"},
		"feature@7":  {"refinement", "architecture", "todo"},
		"feature@8":  {"refinement", "architecture", "todo"},
		"feature@9":  {"refinement", "architecture", "todo"},
		"feature@10": {"backlog", "refinement", "architecture", "todo"},
		"feature@11": {"backlog", "refinement", "architecture", "todo"},
		"feature@12": {"backlog", "refinement", "ux", "architecture", "todo"},
		"feature@13": {"backlog", "refinement", "ux", "architecture", "todo"},
		"feature@14": {"backlog", "refinement", "ux", "architecture", "todo"},
		"bug@1":      {"triage", "reproduce", "confirm"},
		"bug@2":      {"triage", "reproduce", "confirm"},
	}
	for _, w := range catalog(t).All() {
		t.Run(w.Ref().String(), func(t *testing.T) {
			var before, shown []string
			for _, st := range w.States {
				if beforeWork(w, st) {
					before = append(before, st.ID)
				}
				if BlockersShow(w, st) {
					shown = append(shown, st.ID)
				}
			}
			states, ok := want[w.Ref().String()]
			if !ok {
				t.Fatalf("a new version: list its states before the work starts here; the rule finds %v", before)
			}
			if !slices.Equal(before, states) {
				t.Errorf("before the work starts: %v, want %v", before, states)
			}
			queues := slices.DeleteFunc(slices.Clone(states), func(id string) bool { return id == "backlog" || id == "triage" })
			if !slices.Equal(shown, queues) {
				t.Errorf("blockers show in %v, want %v", shown, queues)
			}
		})
	}
	noWork := workflow.Workflow{States: []workflow.State{{ID: "todo"}, {ID: "done"}}, ClosedState: "done"}
	if beforeWork(noWork, noWork.States[0]) {
		t.Error("a workflow with no implementer state has a state before the work starts")
	}
}

// commandLine is the line of a command in a section of the block, "" when it is not there.
func commandLine(section, cmd string) string {
	for _, l := range commandLines(section) {
		if strings.HasPrefix(l, "- `"+cmd+"`") {
			return l
		}
	}
	return ""
}

func toTodo(t *testing.T, w workflow.Workflow) *Approval {
	t.Helper()
	todo, ok := w.StateByID("todo")
	if !ok {
		return nil
	}
	return &Approval{Route: ApproveTo, To: todo}
}

// AC-18, AC-19 and FR-8, FR-9 of #744: the expected step of a blocked ticket, and the command that stays
// below it.
func TestTheExpectedStepOfABlockedTicket(t *testing.T) {
	const nothing = "- Nothing is required until #7 is closed or the dependency is removed."
	feature, bug := workflow.Ref{Name: "feature", Version: 13}, workflow.Ref{Name: "bug", Version: 2}
	tests := map[string]struct {
		ref     workflow.Ref
		state   string
		blocked Blocked
		step    string // the whole expected section
		other   string // a command listed below it
	}{
		"Refinement":   {feature, "refinement", Blocked{By: local(7)}, nothing, "/ai approve"},
		"Architecture": {feature, "architecture", Blocked{By: local(7)}, nothing, "/ai approve"},
		"Reproduce":    {bug, "reproduce", Blocked{By: local(7)}, nothing, "/ai retry"},
		"Confirm":      {bug, "confirm", Blocked{By: local(7)}, nothing, "/ai approve"},
		"Architecture, a part": {feature, "architecture", Blocked{By: local(7), Part: true}, nothing,
			"/ai approve"},
		"Architecture, two blockers": {feature, "architecture", Blocked{By: local(7, 9)},
			"- Nothing is required until #7, #9 are closed or the dependencies are removed.", "/ai approve"},
		"AC-19: Architecture, a direct cycle": {feature, "architecture", Blocked{By: local(7, 9), Mutual: []int64{9}},
			"- Nothing is required until #7, #9 are closed or the dependencies are removed. #9 and this ticket block each other: remove one of the two dependencies.", "/ai approve"},
		"Todo": {feature, "todo", Blocked{By: local(7)},
			nothing + " To have this ticket start by itself once #7 closes with a merge, comment `/ai start` now, if not done yet.", "/ai start"},
		"Todo, two blockers": {feature, "todo", Blocked{By: local(7, 9)},
			"- Nothing is required until #7, #9 are closed or the dependencies are removed. To have this ticket start by itself once #7, #9 close with a merge, comment `/ai start` now, if not done yet.", "/ai start"},
		"Todo, a part": {feature, "todo", Blocked{By: local(7), Part: true},
			nothing + " `/ai start` works once #7 is closed.", "/ai start"},
		"#801: Todo, a blocker elsewhere": {feature, "todo", Blocked{By: forge.Blockers{{Repo: "o/x", Number: 7, Open: true}}},
			"- Nothing is required until o/x#7 is closed or the dependency is removed. `/ai start` works once o/x#7 is closed.", "/ai start"},
		"#801: Architecture, one that cannot be read": {feature, "architecture", Blocked{By: forge.Blockers{{Open: true}}},
			"- Nothing is required until a blocker that the bot's token cannot read is closed or the dependency is removed. The harness follows the blocker it cannot read once the bot has read access to its repository.", "/ai approve"},
	}
	for name, tt := range tests {
		// With the label too: the block is rebuilt before the reconcile removes it.
		for _, labels := range [][]string{nil, {LabelNeedsYou}} {
			t.Run(name+"/"+strings.Join(labels, ""), func(t *testing.T) {
				w, st := catState(t, tt.ref, tt.state)
				expected, other := sections(t, Build(Ticket{Workflow: w, State: st, Open: true, Labels: labels, Plans: planner, Blocked: tt.blocked}))
				if got := strings.TrimSpace(strings.TrimPrefix(expected, "**Expected next step:**")); got != tt.step {
					t.Errorf("expected step:\n%s\nwant:\n%s", got, tt.step)
				}
				if commandLine(other, tt.other) == "" {
					t.Errorf("%s is not below:\n%s", tt.other, other)
				}
			})
		}
	}
}

// FR-8, TD-4 of #744: an ai/* label keeps its step on a blocked ticket.
func TestALabelComesBeforeTheBlockers(t *testing.T) {
	for _, state := range []string{"architecture", "todo"} {
		for _, r := range labelRules {
			w, st := catState(t, workflow.Ref{Name: "feature", Version: 13}, state)
			step := func(b Blocked) string {
				expected, _ := sections(t, Build(Ticket{Workflow: w, State: st, Open: true, Labels: []string{r.label}, Plans: planner, Blocked: b}))
				return expected
			}
			if got, want := step(Blocked{By: local(7)}), step(Blocked{}); got != want {
				t.Errorf("%s in %s:\n%s\nwant the step without a blocker:\n%s", r.label, state, got, want)
			}
		}
	}
}

// AC-25, FR-9 of #744: only `/ai approve --start` and `/ai start` change their outcome on a blocked ticket,
// as the replies of the commands word it; `/ai approve` keeps its line and its note on `auto`.
func TestTheOutcomesOfABlockedTicket(t *testing.T) {
	alone := "It starts by itself once #7 closes with a merge. If the dependency is removed or #7 closes without a merge, comment `/ai start`."
	tests := map[string]struct {
		blocked Blocked
		starts  string
	}{
		"not a part": {Blocked{By: local(7)}, alone},
		"two blockers": {Blocked{By: local(7, 9)},
			"It starts by itself once #7, #9 close with a merge. If the dependencies are removed or one of them closes without a merge, comment `/ai start`."},
		"a part": {Blocked{By: local(7), Part: true}, "Comment `/ai start` once #7 is closed or the dependency is removed."},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			w, st := catState(t, workflow.Ref{Name: "feature", Version: 13}, "architecture")
			tk := Ticket{Workflow: w, State: st, Open: true, Plans: planner, Approval: toTodo(t, w), Autonomy: &Autonomy{Level: "auto"}}
			free := Build(tk)
			tk.Blocked = tt.blocked
			held := Build(tk)
			if got, want := commandLine(held, "/ai approve"), commandLine(free, "/ai approve"); got != want || got == "" {
				t.Errorf("/ai approve = %q, want the line without a blocker %q", got, want)
			}
			line := commandLine(held, "/ai approve --start")
			if !strings.HasSuffix(line, "**Then:** the ticket goes to **Todo** and stays there, and no agent runs. "+tt.starts) ||
				strings.Contains(line, "implementer") || strings.Contains(line, "at once") {
				t.Errorf("/ai approve --start = %q", line)
			}
			tk.State, _ = w.StateByID("todo")
			if line := commandLine(Build(tk), "/ai start"); !strings.Contains(line, "**Then:** the ticket stays in **Todo**, and no agent runs: #7") || !strings.HasSuffix(line, tt.starts) {
				t.Errorf("/ai start = %q", line)
			}
		})
	}
	t.Run("a split keeps its line", func(t *testing.T) {
		w, st := catState(t, workflow.Ref{Name: "feature", Version: 13}, "architecture")
		todo, _ := w.StateByID("todo")
		split, _ := w.StateByID("split")
		tk := Ticket{Workflow: w, State: st, Open: true, Plans: planner, Approval: &Approval{Route: ApproveSplit, To: split, PartsIn: todo, Parts: 2}}
		want := commandLine(Build(tk), "/ai approve --start")
		tk.Blocked = Blocked{By: local(7)}
		if got := commandLine(Build(tk), "/ai approve --start"); got != want || got == "" {
			t.Errorf("/ai approve --start = %q, want %q", got, want)
		}
	})
}

// blockedReads is a forge that counts the reads of FillBlocked, and fails some.
type blockedReads struct {
	partsFail
	lists, parents int
	failList       int64 // the issue whose blockers cannot be listed
}

func (f *blockedReads) ListBlockedBy(ctx context.Context, n int64) (forge.Blockers, error) {
	f.lists++
	if n == f.failList {
		return partsFail{blockers: true}.ListBlockedBy(ctx, n)
	}
	return f.Memory.ListBlockedBy(ctx, n)
}

func (f *blockedReads) PartOf(ctx context.Context, n int64) (int64, error) {
	f.parents++
	return f.partsFail.PartOf(ctx, n)
}

// AC-24 and TD-3 of #744: what the block's reader finds, and what it reads for it. #8 is the ticket, #5 its
// split ticket, #20 and #21 are open, #30 is closed, #40 is deleted.
func TestFillBlocked(t *testing.T) {
	ctx := context.Background()
	feature := workflow.Ref{Name: "feature", Version: 13}
	tests := map[string]struct {
		ref            workflow.Ref
		state          string
		labels         []string
		closed, part   bool
		blockers       []int64
		mutual         bool // #8 blocks #21 in return
		elsewhere      map[int64]forge.Blocker
		failList       int64
		failPart       bool
		want           Blocked
		lists, parents int
		warns          bool
	}{
		"Architecture":                {ref: feature, state: "architecture", blockers: []int64{21, 20, 30, 40}, want: Blocked{By: local(20, 21)}, lists: 3, parents: 1},
		"a part":                      {ref: feature, state: "todo", part: true, blockers: []int64{20}, want: Blocked{By: local(20), Part: true}, lists: 2, parents: 1},
		"a direct cycle":              {ref: feature, state: "architecture", blockers: []int64{20, 21}, mutual: true, want: Blocked{By: local(20, 21), Mutual: []int64{21}}, lists: 3, parents: 1},
		"an ai label: no cycle check": {ref: feature, state: "architecture", labels: []string{LabelFailed}, blockers: []int64{21}, mutual: true, want: Blocked{By: local(21)}, lists: 1, parents: 1},
		"no open blocker":             {ref: feature, state: "architecture", blockers: []int64{30, 40}, lists: 1},
		"AC-24: Backlog":              {ref: feature, state: "backlog", blockers: []int64{20}},
		"AC-24: Triage":               {ref: workflow.Ref{Name: "bug", Version: 2}, state: "triage", blockers: []int64{20}},
		"In Progress":                 {ref: feature, state: "in-progress", blockers: []int64{20}},
		"a closed ticket":             {ref: feature, state: "architecture", closed: true, blockers: []int64{20}},
		"the list cannot be read":     {ref: feature, state: "architecture", blockers: []int64{20}, failList: 8, lists: 1, warns: true},
		"the parent cannot be read":   {ref: feature, state: "architecture", blockers: []int64{20}, failPart: true, lists: 1, parents: 1, warns: true},
		"one cycle check fails":       {ref: feature, state: "architecture", blockers: []int64{20, 21}, mutual: true, failList: 20, want: Blocked{By: local(20, 21), Mutual: []int64{21}}, lists: 3, parents: 1, warns: true},
		"#801: the ticket blocks the issue here with the number of its blocker elsewhere": {ref: feature, state: "architecture", mutual: true,
			elsewhere: map[int64]forge.Blocker{8: {Repo: "o/other", Number: 21, Open: true}},
			want:      Blocked{By: forge.Blockers{{Repo: "o/other", Number: 21, Open: true}}}, lists: 1, parents: 1},
		"#801: an issue elsewhere with the ticket's number blocks its blocker": {ref: feature, state: "architecture", blockers: []int64{21},
			elsewhere: map[int64]forge.Blocker{21: {Repo: "o/other", Number: 8, Open: true}},
			want:      Blocked{By: local(21)}, lists: 2, parents: 1},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			for _, n := range []int64{5, 8, 20, 21, 40} {
				mem.AddIssue(n, true)
			}
			mem.AddIssue(30, false)
			if tt.part {
				mem.LinkPart(8, 5)
			}
			block := func(n, by int64) {
				if err := mem.AddBlockedBy(ctx, n, by); err != nil {
					t.Fatal(err)
				}
			}
			for _, b := range tt.blockers {
				block(8, b)
			}
			if tt.mutual {
				block(21, 8)
			}
			for n, b := range tt.elsewhere {
				mem.SetBlockedElsewhere(n, b)
			}
			mem.DeleteIssue(40)
			f := &blockedReads{partsFail: partsFail{Memory: mem, partOf: tt.failPart}, failList: tt.failList}
			w, st := catState(t, tt.ref, tt.state)
			tk := Ticket{Workflow: w, State: st, Open: !tt.closed, Labels: tt.labels, Plans: planner}
			free := Build(tk)
			var logs bytes.Buffer
			FillBlocked(ctx, f, &tk, 8, slog.New(slog.NewTextHandler(&logs, nil)))

			if !slices.Equal(tk.Blocked.By, tt.want.By) || !slices.Equal(tk.Blocked.Mutual, tt.want.Mutual) || tk.Blocked.Part != tt.want.Part {
				t.Errorf("Blocked = %+v, want %+v", tk.Blocked, tt.want)
			}
			if f.lists != tt.lists || f.parents != tt.parents {
				t.Errorf("%d dependency lists and %d parents read, want %d and %d", f.lists, f.parents, tt.lists, tt.parents)
			}
			if warned := strings.Contains(logs.String(), "level=WARN") && strings.Contains(logs.String(), "issue=8") && strings.Contains(logs.String(), "boom"); warned != tt.warns {
				t.Errorf("warned %t, want %t:\n%s", warned, tt.warns, logs.String())
			}
			if len(tt.want.By) == 0 && Build(tk) != free {
				t.Errorf("the block differs from the one of a ticket that is not blocked:\n%s", Build(tk))
			}
		})
	}
}
