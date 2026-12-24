package nextactions

import (
	"context"
	"errors"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

const featureV6 = `
name: feature
version: 6
board: Feature
closed_state: done
split_state: split
states:
  - { id: refinement,  label: status/refinement,  column: Refinement,  on_enter: refiner }
  - { id: architecture, label: status/architecture, column: Architecture, on_enter: architect }
  - { id: todo,        label: status/todo,        column: Todo }
  - { id: in-progress, label: status/in-progress, column: In Progress, on_enter: implementer }
  - { id: in-review,   label: status/in-review,   column: In Review,   on_enter: reviewer }
  - { id: split,       label: status/split,       column: Split }
  - { id: done,        label: status/done,        column: Done }
transitions:
  - { from: refinement,   to: todo,         by: human }
  - { from: refinement,   to: architecture, by: human }
  - { from: architecture, to: todo,         by: human }
  - { from: architecture, to: refinement,   by: human }
  - { from: todo,         to: refinement,   by: human }
  - { from: todo,         to: architecture, by: human }
  - { from: todo,         to: in-progress,  by: human }
  - { from: in-progress,  to: todo,         by: human }
  - { from: in-progress,  to: in-review,    by: [agent:implementer, human] }
  - { from: in-review,    to: in-progress,  by: [agent:reviewer, human] }
  - { from: in-review,    to: done,         by: [human, event:pr_merged] }
  - { from: refinement,   to: split,        by: event:split_approved }
  - { from: split,        to: done,         by: event:parts_done }
`

const bugV1 = `
name: bug
version: 1
board: Bugs
closed_state: done
states:
  - { id: triage,      label: status/triage,      column: Triage }
  - { id: reproduce,   label: status/reproduce,   column: Reproduce, on_enter: reproducer }
  - { id: confirm,     label: status/confirm,     column: Confirm }
  - { id: in-progress, label: status/in-progress, column: Fix,       on_enter: implementer }
  - { id: in-review,   label: status/in-review,   column: In Review, on_enter: reviewer }
  - { id: done,        label: status/done,        column: Done }
transitions:
  - { from: triage,      to: reproduce,   by: human }
  - { from: reproduce,   to: triage,      by: human }
  - { from: reproduce,   to: confirm,     by: [agent:reproducer, human] }
  - { from: confirm,     to: reproduce,   by: human }
  - { from: confirm,     to: in-progress, by: human }
  - { from: in-progress, to: confirm,     by: human }
  - { from: in-progress, to: in-review,   by: [agent:implementer, human] }
  - { from: in-review,   to: in-progress, by: [agent:reviewer, human] }
  - { from: in-review,   to: done,        by: [human, event:pr_merged] }
`

// featureDesignGated is featureV6 with the design_required move of feature@9.
const featureDesignGated = featureV6 + "  - { from: refinement,   to: architecture, by: event:design_required }\n"

// noStart is a workflow whose approved state has no `/ai start` move.
const noStart = `
name: plain
version: 1
board: Plain
closed_state: done
states:
  - { id: refinement, label: status/refinement, column: Refinement, on_enter: refiner }
  - { id: todo,       label: status/todo,       column: Todo }
  - { id: done,       label: status/done,       column: Done }
transitions:
  - { from: refinement, to: todo, by: human }
  - { from: todo,       to: done, by: human }
`

func decode(t *testing.T, raw string) workflow.Workflow {
	t.Helper()
	w, err := workflow.Decode([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func planner(name string) bool { return name == "refiner" || name == "architect" }

// block builds the block of a ticket in the given state (an id) of a workflow.
func block(t *testing.T, raw, state string, open bool, labels ...string) string {
	t.Helper()
	w := decode(t, raw)
	st, ok := w.StateByID(state)
	if !ok {
		t.Fatalf("no state %q", state)
	}
	return Build(Ticket{Workflow: w, State: st, Open: open, Labels: labels, Plans: planner})
}

func TestBuild(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		state   string
		open    bool
		labels  []string
		want    []string
		notWant []string
	}{
		{name: "names the state and the workflow", raw: featureV6, state: "todo", open: true,
			want: []string{"**Todo** (`status/todo`)", "`feature@6`"}},
		{name: "feature@6 Todo lists its moves as commands", raw: featureV6, state: "todo", open: true,
			want:    []string{"`/ai start`: move the ticket to **In Progress**", "`/ai refine`", "`/ai design`"},
			notWant: []string{"**Done**", "`/ai approve`", "`/ai fix", "`/ai retry`", "status label", "drag"}},
		{name: "feature@6 In Progress lists back", raw: featureV6, state: "in-progress", open: true,
			want: []string{"`/ai back`: move the ticket to **Todo**"}},
		{name: "bug@1 Confirm lists Reproduce and Fix as commands", raw: bugV1, state: "confirm", open: true,
			want:    []string{"`/ai reproduce`: move the ticket to **Reproduce**", "`/ai approve`: move the ticket to **Fix**"},
			notWant: []string{"status label", "drag"}},
		{name: "bug@1 Reproduce goes back", raw: bugV1, state: "reproduce", open: true,
			want: []string{"`/ai back`: move the ticket to **Triage**"}},
		{name: "a state with an agent names it", raw: featureV6, state: "in-review", open: true,
			want: []string{"the `reviewer` agent runs", "`/ai retry`", "`/ai stop`",
				"`/ai fix <what to change>`: send the ticket back with your instructions. **Then:** the ticket goes to **In Progress**"},
			notWant: []string{"`/ai approve`"}},
		{name: "a planning state without ai label", raw: featureV6, state: "refinement", open: true,
			want:    []string{"`/ai ask", "`/ai approve`", "`/ai fix <what to change>`: the `refiner` agent runs again", "`/ai retry`", "`/ai migrate"},
			notWant: []string{"What the labels ask"}},
		{name: "needs-input asks for a plain comment", raw: featureV6, state: "refinement", open: true, labels: []string{LabelNeedsInput},
			want: []string{"Answer in a plain comment (no `/ai`)"}},
		{name: "failed lists retry", raw: featureV6, state: "in-progress", open: true, labels: []string{LabelFailed},
			want: []string{"`ai/failed`: the last run failed. Read the failure comment", "- `/ai retry`"}},
		{name: "deferred says it runs again by itself, and lists retry and stop", raw: featureV6, state: "in-progress", open: true, labels: []string{LabelDeferred},
			want: []string{"`ai/deferred`: the agent waits for the usage limit to reset", "- `/ai retry`", "- `/ai stop`"}},
		{name: "paused says how to resume and drops fix and retry", raw: featureV6, state: "refinement", open: true, labels: []string{LabelPaused},
			want:    []string{"`ai/paused`: agents are paused on this ticket.", "- `/ai resume`", "`/ai ask", "`/ai approve`"},
			notWant: []string{"- `/ai retry`", "- `/ai fix", "- `/ai stop`"}},
		{name: "working lists stop and ask only", raw: featureV6, state: "refinement", open: true, labels: []string{LabelWorking},
			want:    []string{"Wait for its report in a comment", "- `/ai stop`", "- `/ai ask", "an agent is working. Wait for its report in a comment, or stop it."},
			notWant: []string{"- `/ai approve`", "- `/ai fix", "- `/ai retry`", "- `/ai migrate", "- `/ai design`", "- `/ai resume`"}},
		{name: "a closed ticket is done and takes ask only", raw: featureV6, state: "in-review", open: false, labels: []string{LabelFailed},
			want:    []string{"is done", "- `/ai ask"},
			notWant: []string{"Move the ticket", "`/ai retry`", "`/ai stop`", "`/ai approve`", "- `/ai migrate", "In Review"}},
		{name: "a split ticket waits for its parts", raw: featureV6, state: "split", open: true,
			want:    []string{"waits for its parts", "closes on its own once they are done", "Wait for the parts", "- `/ai ask", "- `/ai start`: start every part still in **Todo** that no open issue blocks: each moves to **In Progress**", "A blocked part waits"},
			notWant: []string{"`/ai approve`", "`/ai fix", "`/ai retry`"}},
		{name: "a state with no agent and no move", raw: bugV1, state: "triage", open: true,
			want:    []string{"`/ai reproduce`: move the ticket to **Reproduce**"},
			notWant: []string{"Agent:"}},
		// #557 FR-11, AC-9, AC-22: a review the automatic CI round holds (a label, the budget) or skips
		// (a split ticket's parent pull request) keeps the line that names `/ai fix`.
		{name: "AC-9 review held by needs-input names fix", raw: featureV6, state: "in-review", open: true, labels: []string{LabelNeedsInput},
			want: []string{"`/ai fix <what to change>`: send the ticket back with your instructions. **Then:** the ticket goes to **In Progress**"}},
		{name: "AC-9 review held by failed names fix", raw: featureV6, state: "in-review", open: true, labels: []string{LabelFailed},
			want: []string{"`/ai fix <what to change>`: send the ticket back with your instructions. **Then:** the ticket goes to **In Progress**"}},
		{name: "AC-9 review held by deferred names fix", raw: featureV6, state: "in-review", open: true, labels: []string{LabelDeferred},
			want: []string{"`/ai fix <what to change>`: send the ticket back with your instructions. **Then:** the ticket goes to **In Progress**"}},
		{name: "AC-9 review held by paused names fix", raw: featureV6, state: "in-review", open: true, labels: []string{LabelPaused},
			want:    []string{"`/ai fix <what to change>`: send the ticket back with your instructions. **Then:** the ticket goes to **In Progress**", "- `/ai resume`"},
			notWant: []string{"- `/ai retry`"}},
		{name: "AC-9 review held by working names fix", raw: featureV6, state: "in-review", open: true, labels: []string{LabelWorking},
			want:    []string{"`/ai fix <what to change>`: send the ticket back with your instructions. **Then:** the ticket goes to **In Progress**"},
			notWant: []string{"- `/ai retry`"}},
		{name: "AC-9 review held by its budget, AC-22 a split parent: no label, fix named", raw: featureV6, state: "in-review", open: true,
			want: []string{"`/ai fix <what to change>`: send the ticket back with your instructions. **Then:** the ticket goes to **In Progress**"}},
		{name: "review offers resolve-conflicts", raw: featureV6, state: "in-review", open: true,
			want: []string{"- `/ai resolve-conflicts [guidance]`: when the pull request conflicts with its base"}},
		{name: "bug@1 review offers resolve-conflicts with needs-input", raw: bugV1, state: "in-review", open: true, labels: []string{LabelNeedsInput},
			want: []string{"- `/ai resolve-conflicts"}},
		{name: "review while an agent works offers no resolve-conflicts", raw: featureV6, state: "in-review", open: true, labels: []string{LabelWorking},
			notWant: []string{"/ai resolve-conflicts"}},
		{name: "a paused review offers no resolve-conflicts", raw: featureV6, state: "in-review", open: true, labels: []string{LabelPaused},
			notWant: []string{"/ai resolve-conflicts"}},
		{name: "in progress offers no resolve-conflicts", raw: featureV6, state: "in-progress", open: true,
			notWant: []string{"/ai resolve-conflicts"}},
		{name: "Refinement offers approve --start (AC-5 of #428)", raw: featureV6, state: "refinement", open: true,
			want:    []string{"- `/ai approve --start`: approve the ticket and start it at once: it moves to **Todo**, then to **In Progress**, as `/ai start` would. A split starts every part that no open issue blocks. **Then:** the ticket goes to **In Progress**"},
			notWant: []string{"design verdict"}},
		{name: "Architecture offers approve --start (AC-5 of #428)", raw: featureV6, state: "architecture", open: true,
			want: []string{"- `/ai approve --start`: approve the ticket and start it at once: it moves to **Todo**, then to **In Progress**"}},
		{name: "Refinement with a design verdict says where a required one goes", raw: featureDesignGated, state: "refinement", open: true,
			want: []string{"- `/ai approve --start`:", "A `required` design verdict sends the ticket to **Architecture** instead, unstarted."}},
		{name: "no approve --start when the approved state has no start move (FR-6 of #428)", raw: noStart, state: "refinement", open: true,
			want:    []string{"- `/ai approve`:"},
			notWant: []string{"--start"}},
		{name: "no approve --start while the refiner works", raw: featureV6, state: "refinement", open: true, labels: []string{LabelWorking},
			notWant: []string{"--start"}},
		{name: "bug@1 Confirm offers no approve --start", raw: bugV1, state: "confirm", open: true,
			notWant: []string{"--start"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := block(t, tt.raw, tt.state, tt.open, tt.labels...)
			if !strings.HasPrefix(got, Begin+"\n---\n<details><summary>Next possible actions</summary>\n") || !strings.HasSuffix(got, "</details>\n"+End) {
				t.Errorf("format of the block:\n%s", got)
			}
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("missing %q in:\n%s", w, got)
				}
			}
			for _, w := range tt.notWant {
				if strings.Contains(got, w) {
					t.Errorf("unexpected %q in:\n%s", w, got)
				}
			}
		})
	}
}

func TestBuildCoversEveryStateOfEveryWorkflow(t *testing.T) {
	for _, raw := range []string{featureV6, bugV1} {
		w := decode(t, raw)
		for _, st := range w.States {
			for _, labels := range [][]string{nil, {LabelWorking}, {LabelNeedsInput}, {LabelFailed}, {LabelPaused}, {LabelDeferred}} {
				got := Build(Ticket{Workflow: w, State: st, Open: true, Labels: labels, Plans: planner})
				if !strings.Contains(got, st.Column) || !strings.Contains(got, "/ai ask") {
					t.Errorf("%s %s %v:\n%s", w.Ref(), st.ID, labels, got)
				}
			}
		}
	}
}

// TestBuildNamesTheLevel holds FR-18 of #430 (AC-15): the block names the ticket's level, and
// whether a command or the repository set it; without a level it names none.
func TestBuildNamesTheLevel(t *testing.T) {
	w := decode(t, featureV6)
	st, _ := w.StateByID("todo")
	tests := map[string]struct {
		level      *Autonomy
		has, lacks []string
	}{
		"set by a command (AC-15)": {&Autonomy{Level: "auto", Command: 41, On: 5, Verb: "refine"},
			[]string{"**Involvement level:** `auto`", "`/ai refine --autonomy auto`", "comment 41 on #5"}, []string{"repository's"}},
		"the repository's": {&Autonomy{Level: "standard"}, []string{"**Involvement level:** `standard`, the repository's"}, []string{"--autonomy"}},
		"none":             {nil, nil, []string{"Involvement level"}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got := Build(Ticket{Workflow: w, State: st, Open: true, Autonomy: tc.level})
			for _, want := range tc.has {
				if !strings.Contains(got, want) {
					t.Errorf("the block lacks %q:\n%s", want, got)
				}
			}
			for _, unwanted := range tc.lacks {
				if strings.Contains(got, unwanted) {
					t.Errorf("the block holds %q:\n%s", unwanted, got)
				}
			}
		})
	}
}

// TestBuildSaysTheEngineResolvesConflictsUnderAuto is AC-18 of #569: under `auto`, a ticket in review
// is told that the engine merges the base once per tip and how to steer it; not under `standard`.
func TestBuildSaysTheEngineResolvesConflictsUnderAuto(t *testing.T) {
	w := decode(t, featureV6)
	review, _ := w.StateByID("in-review")
	todo, _ := w.StateByID("todo")
	tests := map[string]struct {
		state workflow.State
		level *Autonomy
		want  bool
	}{
		"in review under auto":     {review, &Autonomy{Level: "auto"}, true},
		"in review under standard": {review, &Autonomy{Level: "standard"}, false},
		"in review, no level":      {review, nil, false},
		"todo under auto":          {todo, &Autonomy{Level: "auto"}, false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got := Build(Ticket{Workflow: w, State: tc.state, Open: true, Autonomy: tc.level})
			has := strings.Contains(got, "once for each tip of the base") && strings.Contains(got, "`/ai resolve-conflicts <guidance>` steers it")
			if has != tc.want {
				t.Errorf("the sentence of FR-14 present: %t, want %t:\n%s", has, tc.want, got)
			}
		})
	}
}

func TestBuildNamesTheTicketOfAPullRequest(t *testing.T) {
	w := decode(t, featureV6)
	st, _ := w.StateByID("in-review")
	got := Build(Ticket{Number: 12, Workflow: w, State: st, Open: true})
	if !strings.Contains(got, "Ticket #12 is in **In Review**") {
		t.Errorf("the block names the ticket:\n%s", got)
	}
}

func TestApply(t *testing.T) {
	blockA, blockB := Begin+"\nA\n"+End, Begin+"\nB\n"+End
	tests := []struct {
		name, body, block, want string
		wantErr                 error
	}{
		{name: "no block yet: appended after a blank line", body: "text", block: blockA, want: "text\n\n" + blockA + "\n"},
		{name: "an empty description", body: "", block: blockA, want: blockA + "\n"},
		{name: "a trailing newline is kept", body: "text\n", block: blockA, want: "text\n\n" + blockA + "\n"},
		{name: "the block is replaced in place, the rest is untouched",
			body: "before\n\n" + blockA + "\n", block: blockB, want: "before\n\n" + blockB + "\n"},
		{name: "the same block changes nothing", body: "x\n\n" + blockA + "\n", block: blockA, want: "x\n\n" + blockA + "\n"},
		{name: "text written after the block moves the block to the end",
			body: "before\n\n" + blockA + "\n\nafter\n", block: blockB, want: "before\n\n\n\nafter\n\n" + blockB + "\n"},
		{name: "a start marker without an end marker", body: "x\n" + Begin + "\nA", block: blockB, wantErr: ErrMarkers},
		{name: "two blocks", body: blockA + "\n" + blockA, block: blockB, wantErr: ErrMarkers},
		{name: "an end marker before the start marker", body: End + Begin, block: blockB, wantErr: ErrMarkers},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Apply(tt.body, tt.block)
			if !errors.Is(err, tt.wantErr) || got != tt.want {
				t.Errorf("Apply = %q, %v; want %q, %v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestStripAndCarry(t *testing.T) {
	blk := Begin + "\nA\n" + End
	tests := []struct {
		name, text, strip, carryTo, carry string
	}{
		{name: "no block", text: "text\n", strip: "text\n", carryTo: "new", carry: "new"},
		{name: "a block at the end", text: "text\n\n" + blk + "\n", strip: "text", carryTo: "new", carry: "new\n\n" + blk + "\n"},
		{name: "a block in the middle", text: "a\n\n" + blk + "\n\nb", strip: "a\n\nb", carryTo: "new", carry: "new\n\n" + blk + "\n"},
		{name: "only a block", text: blk, strip: "", carryTo: "", carry: blk + "\n"},
		{name: "unbalanced markers are left alone", text: "x " + Begin, strip: "x " + Begin, carryTo: "new", carry: "new"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Strip(tt.text); got != tt.strip {
				t.Errorf("Strip = %q, want %q", got, tt.strip)
			}
			if got := Carry(tt.text, tt.carryTo); got != tt.carry {
				t.Errorf("Carry = %q, want %q", got, tt.carry)
			}
		})
	}
}

func TestAppendTo(t *testing.T) {
	if got := AppendTo("report\n\n", "BLOCK"); got != "report\n\nBLOCK" {
		t.Errorf("AppendTo = %q", got)
	}
	if got := AppendTo("report", ""); got != "report" {
		t.Errorf("an empty block leaves the comment alone: %q", got)
	}
}

// failingWrites is a tracker whose description cannot be written.
type failingWrites struct{ *forge.Memory }

func (failingWrites) EditIssueBody(context.Context, int64, string) error { return errors.New("boom") }

func TestUpdate(t *testing.T) {
	ctx := context.Background()
	build := func(text string) func(forge.Issue) (string, bool) {
		return func(forge.Issue) (string, bool) { return Begin + "\n" + text + "\n" + End, true }
	}
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(1, true)
	if err := mem.EditIssueBody(ctx, 1, "Human text."); err != nil {
		t.Fatal(err)
	}

	if wrote, err := Update(ctx, mem, 1, build("one")); err != nil || !wrote {
		t.Fatalf("first update: %t %v", wrote, err)
	}
	if wrote, err := Update(ctx, mem, 1, build("one")); err != nil || wrote {
		t.Errorf("a current block is not written again: %t %v", wrote, err)
	}
	if wrote, err := Update(ctx, mem, 1, func(forge.Issue) (string, bool) { return "", false }); err != nil || wrote {
		t.Errorf("nothing to show writes nothing: %t %v", wrote, err)
	}
	// A human edit saved before the update is read is kept.
	is, _ := mem.GetIssue(ctx, 1)
	if err := mem.EditIssueBody(ctx, 1, "Edited by a human.\n\n"+strings.TrimPrefix(is.Body, "Human text.\n\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := Update(ctx, mem, 1, build("two")); err != nil {
		t.Fatal(err)
	}
	is, _ = mem.GetIssue(ctx, 1)
	if !strings.HasPrefix(is.Body, "Edited by a human.\n\n"+Begin+"\ntwo\n"+End) {
		t.Errorf("body = %q", is.Body)
	}

	if _, err := Update(ctx, failingWrites{mem}, 1, build("three")); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("a failed write is reported: %v", err)
	}
	mem.AddIssue(2, true)
	if err := mem.EditIssueBody(ctx, 2, "x "+Begin); err != nil {
		t.Fatal(err)
	}
	if wrote, err := Update(ctx, mem, 2, build("x")); !errors.Is(err, ErrMarkers) || wrote {
		t.Errorf("unbalanced markers: %t %v", wrote, err)
	}
	if b := mustBody(t, mem, 2); b != "x "+Begin {
		t.Errorf("the description is unchanged: %q", b)
	}
}

func mustBody(t *testing.T, m *forge.Memory, n int64) string {
	t.Helper()
	is, err := m.GetIssue(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	return is.Body
}
