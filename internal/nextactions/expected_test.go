package nextactions

import (
	"os"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func catalog(t *testing.T) workflow.Catalog {
	t.Helper()
	cat, err := workflow.LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

func catState(t *testing.T, ref workflow.Ref, id string) (workflow.Workflow, workflow.State) {
	t.Helper()
	w, ok := catalog(t).Get(ref)
	if !ok {
		t.Fatalf("no %s", ref)
	}
	st, ok := w.StateByID(id)
	if !ok {
		t.Fatalf("no state %s", id)
	}
	return w, st
}

// sections splits an open ticket's block into its expected section and its other commands.
func sections(t *testing.T, block string) (expected, other string) {
	t.Helper()
	e := strings.Index(block, "**Expected next step:**")
	o := strings.Index(block, "**Other commands**")
	if e < 0 || o < e {
		t.Fatalf("no expected or other section:\n%s", block)
	}
	return block[e:o], block[o:]
}

func commandLines(block string) []string {
	var out []string
	for _, l := range strings.Split(block, "\n") {
		if strings.HasPrefix(l, "- `/ai ") {
			out = append(out, l)
		}
	}
	return out
}

// wantExpected is the first command or step FR-2 of #603 gives for a ticket with no or one ai/* label.
func wantExpected(w workflow.Workflow, st workflow.State, label string) string {
	if label != "" {
		return "`" + label + "`"
	}
	t := Ticket{Workflow: w, State: st, Plans: planner}
	switch {
	case t.plans():
		return "- `/ai approve`"
	case ReviewsWork(w, st):
		return "- Merge the pull request."
	case t.split():
		return "- Wait for the parts"
	}
	if _, ok := w.MoveFor(st, workflow.VerbStart); ok {
		return "- `/ai start`"
	}
	if st.OnEnter != nil {
		return "- `/ai retry`"
	}
	if ms := w.MoveCommands(st); len(ms) > 0 {
		return "- `/ai " + ms[0].Verb + "`"
	}
	return "- No step is expected here"
}

// AC-1, AC-2, AC-3 of #603: every state of every workflow of the catalog, with no ai/* label and
// with each one in turn.
func TestBlockOverTheCatalog(t *testing.T) {
	cat := catalog(t)
	labels := []string{"", LabelWorking, LabelPaused, LabelDeferred, LabelFailed, LabelNeedsInput}
	for _, w := range cat.All() {
		ref := w.Ref()
		for _, st := range w.States {
			if st.ID == w.ClosedState {
				continue
			}
			for _, label := range labels {
				ls := []string{LabelNeedsYou} // the steps of a ticket that waits for a person
				if label != "" {
					ls = []string{label}
				}
				t.Run(ref.String()+"/"+st.ID+"/"+label, func(t *testing.T) {
					got := Build(Ticket{Workflow: w, State: st, Open: true, Labels: ls, Answer: &Answer{Turn: TurnPerson}, Plans: planner, Autonomy: &Autonomy{Level: "auto"}})
					expected, _ := sections(t, got)
					first := strings.SplitN(strings.TrimPrefix(expected, "**Expected next step:**\n\n"), "\n", 2)[0]
					if want := wantExpected(w, st, label); !strings.Contains(first, want) {
						t.Errorf("first step %q, want %q in:\n%s", first, want, got)
					}
					if cmd := labelCommand[label]; cmd != "" && (st.OnEnter != nil || label == LabelWorking || label == LabelPaused) && !strings.Contains(expected, cmd) {
						t.Errorf("the expected step misses %q:\n%s", cmd, got)
					}
					for _, l := range commandLines(got) {
						if !strings.Contains(l, "**Then:**") || !namesState(l) {
							t.Errorf("line names no state afterwards: %s", l)
						}
						if !strings.Contains(l, "agent") {
							t.Errorf("line names no agent: %s", l)
						}
					}
				})
			}
		}
	}
}

func TestBlockNamedCases(t *testing.T) {
	f11 := workflow.Ref{Name: "feature", Version: 11}
	auto := &Autonomy{Level: "auto"}
	tests := []struct {
		name     string
		ref      workflow.Ref
		state    string
		labels   []string
		autonomy *Autonomy
		approval func(w workflow.Workflow) *Approval
		waits    []int64
		check    func(t *testing.T, block, expected, other string)
	}{
		{name: "AC-4 failed lists retry once, in the expected step", ref: f11, state: "in-progress", labels: []string{LabelFailed},
			check: func(t *testing.T, b, e, o string) {
				if strings.Count(b, "`/ai retry`") != 1 || !strings.Contains(e, "- `/ai retry`: run the `implementer` agent again.") {
					t.Errorf("retry is not once in the expected section:\n%s", b)
				}
				for _, l := range commandLines(e) {
					if strings.HasPrefix(l, "- `/ai retry`") && !strings.Contains(l, "`ai/failed`") {
						t.Errorf("the retry line names no label: %s", l)
					}
				}
			}},
		{name: "AC-5 paused and failed expect resume", ref: f11, state: "in-progress", labels: []string{LabelPaused, LabelFailed},
			check: func(t *testing.T, b, e, o string) {
				if !strings.Contains(e, "- `/ai resume`") || strings.Contains(b, "`/ai retry`") || !strings.Contains(e, "Also on the ticket: `ai/failed`") {
					t.Errorf("block:\n%s", b)
				}
			}},
		{name: "AC-6 a required verdict routes to Architecture", ref: f11, state: "refinement",
			approval: func(w workflow.Workflow) *Approval {
				to, _ := w.StateByID("architecture")
				return &Approval{Route: ApproveDesign, To: to, Verdict: "required"}
			},
			check: func(t *testing.T, b, e, o string) {
				want := "- `/ai approve`: accept the ticket as written, with the `required` design verdict. **Then:** the ticket goes to **Architecture**, and the `architect` agent runs."
				if !strings.Contains(e, want) || strings.Contains(b, "--start") {
					t.Errorf("block:\n%s", b)
				}
			}},
		{name: "AC-7 AC-29 not needed under auto names Todo and the engine start", ref: f11, state: "refinement", autonomy: auto,
			approval: func(w workflow.Workflow) *Approval {
				to, _ := w.StateByID("todo")
				return &Approval{Route: ApproveTo, To: to, Verdict: "not needed"}
			},
			check: func(t *testing.T, b, e, o string) {
				want := "- `/ai approve`: accept the ticket as written, with the `not needed` design verdict. **Then:** the ticket goes to **Todo**, and no agent runs. 🤖 Under `auto`, when no open issue blocks it, the engine starts the ticket by itself: it goes to **In Progress** (the `implementer` agent runs)."
				if !strings.Contains(e, want) {
					t.Errorf("block:\n%s", b)
				}
			}},
		{name: "AC-8 a split names its parts and the split state", ref: f11, state: "refinement",
			approval: func(w workflow.Workflow) *Approval {
				todo, _ := w.StateByID("todo")
				split, _ := w.StateByID("split")
				return &Approval{Route: ApproveSplit, To: split, PartsIn: todo, Parts: 3}
			},
			check: func(t *testing.T, b, e, o string) {
				if !strings.Contains(e, "accept the proposed split of 3 parts: each is created as a ticket in **Todo**. **Then:** the ticket goes to **Split**") {
					t.Errorf("block:\n%s", b)
				}
			}},
		{name: "EC-4 an unknown route names Todo and the design diversion", ref: f11, state: "refinement",
			check: func(t *testing.T, b, e, o string) {
				if !strings.Contains(e, "- `/ai approve`: accept the ticket as written. **Then:** the ticket goes to **Todo**, and no agent runs. A `required` design verdict or a `/ai design` request sends it to **Architecture** instead") {
					t.Errorf("block:\n%s", b)
				}
			}},
		{name: "AC-10 an architect's split expects /ai design", ref: f11, state: "refinement",
			approval: func(workflow.Workflow) *Approval { return &Approval{Route: ApproveRefused, Refusal: "architect"} },
			check: func(t *testing.T, b, e, o string) {
				if strings.Contains(b, "`/ai approve") || !strings.HasPrefix(commandLines(e)[0], "- `/ai design`") {
					t.Errorf("block:\n%s", b)
				}
			}},
		{name: "AC-11 refine from Todo names the refiner and the engine moves", ref: f11, state: "todo", autonomy: auto,
			check: func(t *testing.T, b, e, o string) {
				want := "- `/ai refine`: move the ticket to **Refinement**. **Then:** the ticket goes to **Refinement**, and the `refiner` agent runs. 🤖 Under `auto`, after a clean round, the engine moves the ticket by itself to **Architecture** (the `architect` agent runs) on a `required` design verdict, otherwise to **Todo** (no agent runs)."
				if !strings.Contains(o, want) {
					t.Errorf("block:\n%s", b)
				}
			}},
		{name: "AC-12 feature@9 names no engine move", ref: workflow.Ref{Name: "feature", Version: 9}, state: "refinement", autonomy: auto,
			check: func(t *testing.T, b, e, o string) {
				if strings.Contains(b, "the engine") {
					t.Errorf("block:\n%s", b)
				}
			}},
		{name: "EC-7 no level names no engine move", ref: f11, state: "todo",
			check: func(t *testing.T, b, e, o string) {
				if strings.Contains(b, "the engine") {
					t.Errorf("block:\n%s", b)
				}
			}},
		{name: "AC-13 paused Todo starts the implementer only after resume", ref: f11, state: "todo", labels: []string{LabelPaused}, autonomy: auto,
			check: func(t *testing.T, b, e, o string) {
				if !strings.Contains(b, "- `/ai start`: move the ticket to **In Progress**. **Then:** the ticket goes to **In Progress**, and the `implementer` agent starts only after `/ai resume`.") {
					t.Errorf("block:\n%s", b)
				}
			}},
		{name: "AC-14 a blocked Todo stays, and no engine start is promised", ref: f11, state: "todo", autonomy: auto, waits: []int64{7},
			check: func(t *testing.T, b, e, o string) {
				if !strings.Contains(o, "- `/ai start`: move the ticket to **In Progress**. **Then:** the ticket stays in **Todo**, and no agent runs: #7 blocks it.") || strings.Contains(b, "engine starts") {
					t.Errorf("block:\n%s", b)
				}
			}},
		{name: "AC-15 fix in Refinement keeps it there", ref: f11, state: "refinement",
			check: func(t *testing.T, b, e, o string) {
				if !strings.Contains(e, "- `/ai fix <what to change>`: the `refiner` agent runs again with your feedback. **Then:** the ticket stays in **Refinement**, and the `refiner` agent runs again and posts a new report.") {
					t.Errorf("block:\n%s", b)
				}
			}},
		{name: "AC-16 fix in review goes to In Progress", ref: f11, state: "in-review",
			check: func(t *testing.T, b, e, o string) {
				if !strings.Contains(e, "- `/ai fix <what to change>`: send the ticket back with your instructions. **Then:** the ticket goes to **In Progress**, and the `implementer` agent runs.") {
					t.Errorf("block:\n%s", b)
				}
			}},
		{name: "AC-17 AC-18 ask listed, migrate in the fixed line, the cost line", ref: f11, state: "in-progress",
			check: func(t *testing.T, b, e, o string) {
				if !strings.Contains(o, "- `/ai ask <question>`") || strings.Contains(b, "- `/ai migrate") || !strings.Contains(b, migrateLine) || !strings.Contains(b, costLine) {
					t.Errorf("block:\n%s", b)
				}
			}},
		{name: "AC-20 a description's block has no state line", ref: f11, state: "in-progress",
			check: func(t *testing.T, b, e, o string) {
				if strings.Contains(b, "holds the current one") {
					t.Errorf("block:\n%s", b)
				}
			}},
		{name: "EC-2 working lists ask only below", ref: f11, state: "in-progress", labels: []string{LabelWorking},
			check: func(t *testing.T, b, e, o string) {
				if ls := commandLines(o); len(ls) != 1 || !strings.HasPrefix(ls[0], "- `/ai ask") {
					t.Errorf("other commands: %v", ls)
				}
			}},
		{name: "EC-13 the round cap expects the rounds command", ref: f11, state: "in-review", labels: []string{LabelNeedsInput},
			check: func(t *testing.T, b, e, o string) {
				if !strings.HasPrefix(commandLines(e)[0], "- `/ai retry --rounds 2`") || !strings.Contains(e, "round cap was reached") {
					t.Errorf("block:\n%s", b)
				}
			}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w, st := catState(t, tc.ref, tc.state)
			// The steps of a ticket that waits for a person; TestTheBlockFollowsTheLabel has the others.
			tk := Ticket{Workflow: w, State: st, Open: true, Labels: append([]string{LabelNeedsYou}, tc.labels...), Answer: &Answer{Turn: TurnPerson}, Plans: planner, Autonomy: tc.autonomy, Blocked: Blocked{By: local(tc.waits...)}}
			if tc.approval != nil {
				tk.Approval = tc.approval(w)
			}
			if strings.HasPrefix(tc.name, "EC-13") {
				tk.ReviewStop = &ReviewStop{Rounds: 2}
			}
			b := Build(tk)
			e, o := sections(t, b)
			tc.check(t, b, e, o)
		})
	}
}

// AC-24 of #664: the engine's move out of UX is promised only after a round that follows the person's
// answers, and never as the outcome of `/ai fix`; the other states keep their wording.
func TestEngineMoveOutOfUX(t *testing.T) {
	const (
		answers = "🤖 Under `auto`, after a clean round that follows your answers to the designer's questions, the engine moves the ticket by itself to **Architecture** (the `architect` agent runs) on a `required` design verdict, otherwise to **Todo** (no agent runs)."
		fix     = "- `/ai fix <what to change>`: the `designer` agent runs again with your feedback. **Then:** the ticket stays in **UX**, and the `designer` agent runs again and posts a new report."
	)
	plans := func(name string) bool { return planner(name) || name == "designer" }
	line := func(t *testing.T, version int, state, prefix string) string {
		t.Helper()
		w, st := catState(t, workflow.Ref{Name: "feature", Version: version}, state)
		b := Build(Ticket{Workflow: w, State: st, Open: true, Plans: plans, Autonomy: &Autonomy{Level: "auto"}})
		for _, l := range commandLines(b) {
			if strings.HasPrefix(l, prefix) {
				return l
			}
		}
		t.Fatalf("no line %q in:\n%s", prefix, b)
		return ""
	}
	if got := line(t, 13, "ux", "- `/ai fix"); got != fix {
		t.Errorf("fix line = %s", got)
	}
	for _, from := range []struct{ state, prefix string }{{"ux", "- `/ai retry`"}, {"refinement", "- `/ai ux`"}} {
		if got := line(t, 13, from.state, from.prefix); !strings.HasSuffix(got, answers) {
			t.Errorf("%s in %s = %s", from.prefix, from.state, got)
		}
		if got := line(t, 12, from.state, from.prefix); strings.Contains(got, "🤖") {
			t.Errorf("feature@12, %s in %s = %s", from.prefix, from.state, got)
		}
	}
	if got := line(t, 13, "refinement", "- `/ai fix"); !strings.Contains(got, "🤖 Under `auto`, after a clean round, the engine") {
		t.Errorf("fix line in Refinement = %s", got)
	}
}

// AC-4, AC-5, AC-9 of #838: what the block says of a ticket that `/ai ux` sends, or sent, from Architecture
// to UX, and of one that it did not.
func TestReturnToArchitecture(t *testing.T) {
	const (
		round   = " 🤖 Under `auto`, after a clean round that follows your answers to the designer's questions, the engine moves the ticket by itself "
		back    = round + "to **Architecture** (the `architect` agent runs), where `/ai ux` sends it from."
		came    = round + "to **Architecture** (the `architect` agent runs), where `/ai ux` sent it from."
		verdict = round + "to **Architecture** (the `architect` agent runs) on a `required` design verdict, otherwise to **Todo** (no agent runs)."
		unknown = round + "to **Architecture** (the `architect` agent runs) on a `required` design verdict, or when `/ai ux` sent the ticket from there, otherwise to **Todo** (no agent runs)."
		toUX    = "- `/ai ux`: move the ticket to **UX**. **Then:** the ticket goes to **UX**, and the `designer` agent runs."
		retry   = "- `/ai retry`: run the `designer` agent again. **Then:** the ticket stays in **UX**, and the `designer` agent runs."
		approve = "- `/ai approve`: accept the ticket as written, "
		goes    = " **Then:** the ticket goes to **Architecture**, and the `architect` agent runs."
	)
	plans := func(name string) bool { return planner(name) || name == "designer" }
	approval := func(route ApproveRoute, to, verdict string, returns bool) func(workflow.Workflow) *Approval {
		return func(w workflow.Workflow) *Approval {
			st, _ := w.StateByID(to)
			return &Approval{Route: route, To: st, Verdict: verdict, Returns: returns}
		}
	}
	tests := map[string]struct {
		version  int
		state    string
		level    string
		approval func(workflow.Workflow) *Approval
		want     []string // whole lines, or a line's start when it ends with "…"
		absent   []string
	}{
		"in Architecture, standard":      {version: 14, state: "architecture", level: "standard", want: []string{toUX}},
		"in Architecture, auto":          {version: 14, state: "architecture", level: "auto", want: []string{toUX + back}},
		"in Architecture, feature@13":    {version: 13, state: "architecture", level: "auto", absent: []string{"`/ai ux`"}},
		"in Refinement, by the verdict":  {version: 14, state: "refinement", level: "auto", want: []string{toUX + verdict}},
		"in UX, returning, not needed":   {version: 14, state: "ux", level: "auto", approval: approval(ApproveDesign, "architecture", "not needed", true), want: []string{approve + "which returns to **Architecture** whatever its design verdict, as `/ai ux` sent it from there." + goes + "…", retry + came}, absent: []string{"with the `", "--start"}},
		"in UX, returning, no verdict":   {version: 14, state: "ux", level: "standard", approval: approval(ApproveDesign, "architecture", "", true), want: []string{approve + "which returns to **Architecture** whatever its design verdict, as `/ai ux` sent it from there." + goes}},
		"in UX, returning, required":     {version: 14, state: "ux", level: "auto", approval: approval(ApproveDesign, "architecture", "required", true), want: []string{approve + "with the `required` design verdict." + goes + "…", retry + came}},
		"in UX, returning, no interface": {version: 14, state: "ux", level: "auto", approval: approval(ApproveRefused, "", "", true), want: []string{retry + came}, absent: []string{"`/ai approve"}},
		"in UX, by the verdict":          {version: 14, state: "ux", level: "auto", approval: approval(ApproveTo, "todo", "not needed", false), want: []string{retry + verdict}, absent: []string{"returns"}},
		"in UX, no route":                {version: 14, state: "ux", level: "auto", want: []string{retry + unknown, "- `/ai approve`: accept the ticket as written. **Then:** the ticket goes to **Todo**…"}},
		"in UX, no route, feature@13":    {version: 13, state: "ux", level: "auto", want: []string{retry + verdict}, absent: []string{"returns", "`/ai ux`"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			w, st := catState(t, workflow.Ref{Name: "feature", Version: tt.version}, tt.state)
			tk := Ticket{Workflow: w, State: st, Open: true, Plans: plans, Autonomy: &Autonomy{Level: tt.level}}
			if tt.approval != nil {
				tk.Approval = tt.approval(w)
			}
			b := Build(tk)
			lines := commandLines(b)
			for _, want := range tt.want {
				start, cut := strings.CutSuffix(want, "…")
				if !slices.ContainsFunc(lines, func(l string) bool { return l == want || (cut && strings.HasPrefix(l, start)) }) {
					t.Errorf("no line %q in:\n%s", want, b)
				}
			}
			for _, a := range tt.absent {
				if strings.Contains(b, a) {
					t.Errorf("the block holds %q:\n%s", a, b)
				}
			}
			if name == "in UX, no route" {
				for _, want := range []string{"A ticket that `/ai ux` sent from **Architecture** returns there.", "So does the return of a ticket that `/ai ux` sent from **Architecture**."} {
					if !strings.Contains(b, want) {
						t.Errorf("the block misses %q:\n%s", want, b)
					}
				}
			}
		})
	}
}

// AC-30 of #603, FR-8 and FR-9 of #821: on a pull request with a CI patch, the block keeps the line of the
// patch, adds none for the hold of that kind, and does not say to merge. Another hold has its line after it.
func TestReviewExpectsThePatchBeforeTheMerge(t *testing.T) {
	w, st := catState(t, workflow.Ref{Name: "feature", Version: 11}, "in-review")
	for name, tt := range map[string]struct {
		hold  *Hold
		lines int
	}{
		"the patch":     {&Hold{Kind: HoldPatch, Names: HoldNames{Digest: "abcdef123456"}}, 1},
		"a draft first": {&Hold{Kind: HoldDraft}, 2},
		"no hold read":  {nil, 1},
	} {
		t.Run(name, func(t *testing.T) {
			b := Build(Ticket{Workflow: w, State: st, Open: true, Labels: []string{LabelNeedsYou}, Plans: planner, Answer: &Answer{Turn: TurnPerson, Hold: tt.hold},
				Patches: []Patch{{Digest: "abcdef123456", Files: []string{"ci.yaml"}, Where: "the description"}}})
			e, _ := sections(t, b)
			if !strings.Contains(e, "- Apply the CI patch first: `/ai apply-ci abcdef123456`") || strings.Contains(e, "Merge the pull request") || strings.Count(e, "\n- ") != tt.lines {
				t.Errorf("expected section:\n%s", e)
			}
		})
	}
}

// AC-19, AC-21, AC-22 of #603: a comment's block names the state it was built for and the description.
func TestCommentBlockNamesItsState(t *testing.T) {
	w, st := catState(t, workflow.Ref{Name: "feature", Version: 11}, "in-progress")
	tests := []struct {
		name string
		tk   Ticket
		want string
	}{
		{"AC-19 a run's report", Ticket{Workflow: w, State: st, Open: true, InComment: true},
			"This block describes the ticket in **In Progress**, when this comment was written; this ticket's description holds the current one."},
		{"AC-21 a reply on a pull request", Ticket{Number: 12, Workflow: w, State: st, Open: true, InComment: true},
			"the description of #12 holds the current one."},
		{"AC-22 a closed ticket", Ticket{Workflow: w, State: st, InComment: true},
			"This block describes the ticket as done, when this comment was written"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Build(tc.tk); !strings.Contains(got, tc.want) {
				t.Errorf("block:\n%s\nwant %q", got, tc.want)
			}
		})
	}
	if got := Build(Ticket{Workflow: w, State: st}); !strings.Contains(got, "- `/ai ask <question>`") || strings.Contains(got, "- `/ai migrate") {
		t.Errorf("AC-17 closed block:\n%s", got)
	}
}

// labelCommand is the command the step of each ai/* label names (rules 1 to 5 of FR-2 of #603).
var labelCommand = map[string]string{
	LabelWorking: "- `/ai stop`", LabelPaused: "- `/ai resume`", LabelDeferred: "- `/ai retry`", LabelFailed: "- `/ai retry`",
}

// namesState reports whether a command line names the state the ticket is in afterwards.
func namesState(l string) bool {
	return strings.Contains(l, "stays in **") || strings.Contains(l, "goes to **") || strings.Contains(l, "closes")
}
