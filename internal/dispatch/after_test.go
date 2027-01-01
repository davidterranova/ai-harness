package dispatch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/claudeit"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestPartAfter(t *testing.T) {
	tests := []struct {
		name   string
		body   string
		want   []string
		wantOK bool
	}{
		{name: "no line", body: ticket("p")},
		{name: "an empty line", body: ticket("p") + "\nAfter:"},
		{name: "none", body: ticket("p") + "\nAfter: none", wantOK: true},
		{name: "None with a dot", body: ticket("p") + "\nAfter: None.", wantOK: true},
		{name: "titles separated by ;", body: ticket("p") + "\nAfter: Export cards; Schedule the export", want: []string{"Export cards", "Schedule the export"}, wantOK: true},
		{name: "spaces, an empty item and a title twice (EC-4)", body: "After:  A ;; A ", want: []string{"A"}, wantOK: true},
		{name: "the architect's bullet", body: "## Technical design\n- Binding decisions: TD-1\n- After: A\n- Covers: FR-1", want: []string{"A"}, wantOK: true},
		{name: "bold", body: "**After:** A", want: []string{"A"}, wantOK: true},
		{name: "the last line counts (A-6)", body: "After: A\n\n## Context\nx\n\nAfter: B", want: []string{"B"}, wantOK: true},
		{name: "a line that only mentions After is no line", body: "Do this After: lunch", wantOK: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := partAfter(tt.body)
			if ok != tt.wantOK || !slices.Equal(got, tt.want) {
				t.Fatalf("partAfter = %q, %t, want %q, %t", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

// orderedParts is a split whose parts end with the given After: lines; an empty line leaves it out.
func orderedParts(lines map[string]string, titles ...string) []subticket {
	out := make([]subticket, len(titles))
	for i, title := range titles {
		body := ticket(title)
		if l, ok := lines[title]; ok {
			body += "\n\nAfter: " + l
		}
		out[i] = subticket{Title: title, Body: body}
	}
	return out
}

func TestSplitOrder(t *testing.T) {
	tests := []struct {
		name       string
		parts      []subticket
		required   bool
		want       [][]int
		wantFaults []string
	}{
		{
			name:  "a chain",
			parts: orderedParts(map[string]string{"A": "none", "B": "A", "C": "A; B"}, "A", "B", "C"),
			want:  [][]int{nil, {0}, {0, 1}},
		},
		{
			name:  "a missing line reads as none at approval (EC-3)",
			parts: orderedParts(map[string]string{"B": "A"}, "A", "B"),
			want:  [][]int{nil, {0}},
		},
		{
			name:       "a missing line is a fault in a report (FR-4)",
			parts:      orderedParts(map[string]string{"B": "A"}, "A", "B"),
			required:   true,
			want:       [][]int{nil, {0}},
			wantFaults: []string{"Sub-ticket 1 (\"A\") has no `After:` line"},
		},
		{
			name:       "an unknown title (EC-1)",
			parts:      orderedParts(map[string]string{"A": "none", "B": "Exprot"}, "A", "B"),
			want:       [][]int{nil, nil},
			wantFaults: []string{"The part \"B\" names \"Exprot\" on its `After:` line, which is not the title of another part of this split."},
		},
		{
			name:       "an older line separated by , (EC-1)",
			parts:      orderedParts(map[string]string{"A": "none", "B": "none", "C": "A, B"}, "A", "B", "C"),
			want:       [][]int{nil, nil, nil},
			wantFaults: []string{"The part \"C\" names \"A, B\""},
		},
		{
			name:       "a part that names itself (EC-2)",
			parts:      orderedParts(map[string]string{"A": "A"}, "A"),
			want:       [][]int{{0}},
			wantFaults: []string{"The part \"A\" names itself on its `After:` line."},
		},
		{
			name:       "a cycle (EC-2)",
			parts:      orderedParts(map[string]string{"A": "C", "B": "A", "C": "B"}, "A", "B", "C"),
			want:       [][]int{{2}, {0}, {1}},
			wantFaults: []string{"The `After:` lines of the parts \"A\" → \"C\" → \"B\" → \"A\" form a cycle."},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, faults := splitOrder(tt.parts, tt.required)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("after = %v, want %v", got, tt.want)
			}
			if len(faults) != len(tt.wantFaults) {
				t.Fatalf("faults = %q, want %q", faults, tt.wantFaults)
			}
			for i, f := range faults {
				if !strings.HasPrefix(f, tt.wantFaults[i]) {
					t.Errorf("fault %d = %q, want it to start with %q", i, f, tt.wantFaults[i])
				}
			}
		})
	}
}

func TestReportsCheckTheAfterLines(t *testing.T) {
	arch := func(after ...string) []subticket {
		out := archParts()
		for i := range out {
			out[i].Body = strings.Replace(out[i].Body, "- After: none", "- After: "+after[i], 1)
		}
		return out
	}
	tests := []struct {
		name     string
		problems []string
		want     string
	}{
		{name: "a refiner part with no After line (AC-4)", problems: refinement{Ticket: ticket("t"), Subtickets: orderedParts(map[string]string{"B": "A"}, "A", "B")}.problems(false), want: "Sub-ticket 1 (\"A\") has no `After:` line"},
		{name: "a refiner part naming an unknown title (AC-5)", problems: refinement{Ticket: ticket("t"), Subtickets: orderedParts(map[string]string{"A": "none", "B": "C"}, "A", "B")}.problems(false), want: "names \"C\""},
		{name: "a refiner cycle (AC-5)", problems: refinement{Ticket: ticket("t"), Subtickets: orderedParts(map[string]string{"A": "B", "B": "A"}, "A", "B")}.problems(false), want: "form a cycle"},
		{name: "an architect part with no After line (AC-4)", problems: designReport{SplitWhy: "w", Design: "d", Subtickets: []subticket{{Title: "A", Body: strings.Replace(archBody("p", "", allCovers), "- After: none\n", "", 1)}}}.splitProblems(""), want: "lacks the line `After:`"},
		{name: "an architect line separated by , (AC-5)", problems: designReport{SplitWhy: "w", Subtickets: arch("none", "Export open cards, Other")}.splitProblems(""), want: "names \"Export open cards, Other\""},
		{name: "an architect cycle (AC-5)", problems: designReport{SplitWhy: "w", Subtickets: arch("Handle empty boards", "Export open cards")}.splitProblems(""), want: "form a cycle"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(strings.Join(tt.problems, "\n"), tt.want) {
				t.Fatalf("problems %q miss %q", tt.problems, tt.want)
			}
		})
	}
	t.Run("valid lines are no problem", func(t *testing.T) {
		if p := (refinement{Ticket: ticket("t"), Subtickets: orderedParts(map[string]string{"A": "none", "B": "A"}, "A", "B")}).problems(false); len(p) > 0 {
			t.Errorf("refiner problems %q", p)
		}
		if p := (designReport{SplitWhy: "w", Design: designDoc("d", noOptions, oneDecision, allCovered), Subtickets: arch("none", "Export open cards")}).splitProblems(""); len(p) > 0 {
			t.Errorf("architect problems %q", p)
		}
	})
}

// orderedSplit writes into #5 a refined body whose parts end with the given After: lines.
func orderedSplit(t *testing.T, mem *forge.Memory, lines map[string]string, titles ...string) {
	t.Helper()
	body := refinedBody(refinement{Ticket: ticket("parent"), Subtickets: orderedParts(lines, titles...)}, originalRequest)
	if err := mem.EditIssueBody(context.Background(), 5, body); err != nil {
		t.Fatal(err)
	}
}

// blockedBy returns the titles of the issues that block the part with the given title.
func blockedBy(t *testing.T, mem *forge.Memory, title string) []string {
	t.Helper()
	all := parts(t, mem)
	byNumber := map[int64]string{}
	for tt, p := range all {
		byNumber[p.Number] = tt
	}
	numbers, err := mem.ListBlockedBy(context.Background(), all[title].Number)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, n := range numbers.Local() {
		out = append(out, byNumber[n])
	}
	slices.Sort(out)
	return out
}

func TestApproveRecordsThePartDependencies(t *testing.T) {
	tests := []struct {
		name  string
		lines map[string]string
		want  map[string][]string
	}{
		{name: "B after A (AC-10)", lines: map[string]string{"A": "none", "B": "A", "C": "A; B"}, want: map[string][]string{"A": nil, "B": {"A"}, "C": {"A", "B"}}},
		{name: "no After line (AC-38)", lines: map[string]string{}, want: map[string][]string{"A": nil, "B": nil, "C": nil}},
		{name: "spaces, an empty item and a title twice (AC-39)", lines: map[string]string{"B": " A ;; A "}, want: map[string][]string{"A": nil, "B": {"A"}, "C": nil}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc := v7Setup(t, &scriptRunner{}, "status/refinement", &fakeWork{})
			orderedSplit(t, mem, tt.lines, "A", "B", "C")

			reply := command(t, mem, svc, "/ai approve")

			if !strings.Contains(reply, "split into 3 tickets") || strings.Contains(reply, "not recorded") {
				t.Fatalf("reply = %q", reply)
			}
			for title, want := range tt.want {
				if got := blockedBy(t, mem, title); !slices.Equal(got, want) {
					t.Errorf("%s is blocked by %q, want %q", title, got, want)
				}
			}
		})
	}
}

func TestApproveRefusesWrongAfterLines(t *testing.T) {
	tests := []struct {
		name  string
		lines map[string]string
		want  []string
	}{
		{name: "an unknown title (AC-7, AC-8)", lines: map[string]string{"B": "Exprot"}, want: []string{"\"B\" names \"Exprot\""}},
		{name: "an older line separated by , (EC-1)", lines: map[string]string{"C": "A, B"}, want: []string{"\"C\" names \"A, B\""}},
		{name: "a cycle (AC-9)", lines: map[string]string{"A": "B", "B": "A"}, want: []string{"\"A\" → \"B\" → \"A\" form a cycle"}},
		{name: "a part that names itself", lines: map[string]string{"C": "C"}, want: []string{"\"C\" names itself"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc := v7Setup(t, &scriptRunner{}, "status/refinement", &fakeWork{})
			orderedSplit(t, mem, tt.lines, "A", "B", "C")

			reply := command(t, mem, svc, "/ai approve")

			if !strings.Contains(reply, "Not approved") || !strings.Contains(reply, "Nothing was created") {
				t.Errorf("reply = %q", reply)
			}
			for _, w := range tt.want {
				if !strings.Contains(reply, w) {
					t.Errorf("the reply misses %q:\n%s", w, reply)
				}
			}
			if _, branch := mem.Files[parentBranchOf5]; branch || len(parts(t, mem)) != 0 || status(mem, 5) != "status/refinement" {
				t.Errorf("parent branch %t, parts %v, status %s: nothing is created", branch, parts(t, mem), status(mem, 5))
			}
		})
	}
}

func TestApproveAgainAddsTheMissingPartDependencies(t *testing.T) {
	mem, svc := v7Setup(t, &scriptRunner{}, "status/refinement", &fakeWork{})
	orderedSplit(t, mem, map[string]string{"B": "A"}, "A", "B", "C")
	command(t, mem, svc, "/ai approve")
	if status(mem, 5) != "status/split" {
		t.Fatalf("status = %s, want status/split", status(mem, 5))
	}
	// A person extends the line (AC-40) and approves again, the ticket still in Split.
	orderedSplit(t, mem, map[string]string{"B": "A", "C": "B"}, "A", "B", "C")

	reply := command(t, mem, svc, "/ai approve")

	if !strings.Contains(reply, "is split") || strings.Contains(reply, "not recorded") || len(parts(t, mem)) != 3 {
		t.Fatalf("reply = %q, parts %v", reply, parts(t, mem))
	}
	if got := blockedBy(t, mem, "B"); !slices.Equal(got, []string{"A"}) { // once (AC-11)
		t.Errorf("B is blocked by %q", got)
	}
	if got := blockedBy(t, mem, "C"); !slices.Equal(got, []string{"B"}) {
		t.Errorf("C is blocked by %q", got)
	}
}

func TestApproveInSplit(t *testing.T) {
	tests := []struct {
		name   string
		lines  map[string]string
		titles []string
		refuse bool
		want   []string
		absent []string
		deps   map[string][]string
	}{
		{name: "wrong lines are refused", lines: map[string]string{"B": "A", "C": "Exprot"}, titles: []string{"A", "B", "C"}, want: []string{"Not approved", "\"C\" names \"Exprot\"", "stays in **Split**"}, deps: map[string][]string{"B": {"A"}, "C": nil}},
		{name: "a refused dependency is named", lines: map[string]string{"B": "A", "C": "B"}, titles: []string{"A", "B", "C"}, refuse: true, want: []string{"is split", "were not recorded (see the log)"}, deps: map[string][]string{"B": {"A"}, "C": nil}},
		{name: "a part with no ticket is left out", lines: map[string]string{"B": "A", "D": "C"}, titles: []string{"A", "B", "C", "D"}, want: []string{"is split"}, absent: []string{"not recorded"}, deps: map[string][]string{"B": {"A"}, "C": nil}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc := v7Setup(t, &scriptRunner{}, "status/refinement", &fakeWork{})
			orderedSplit(t, mem, map[string]string{"B": "A"}, "A", "B", "C")
			command(t, mem, svc, "/ai approve")
			if tt.refuse {
				svc.T = refusingDeps{mem}
			}
			orderedSplit(t, mem, tt.lines, tt.titles...)

			reply := command(t, mem, svc, "/ai approve")

			for _, w := range tt.want {
				if !strings.Contains(reply, w) {
					t.Errorf("the reply misses %q:\n%s", w, reply)
				}
			}
			for _, a := range tt.absent {
				if strings.Contains(reply, a) {
					t.Errorf("the reply has %q:\n%s", a, reply)
				}
			}
			if len(parts(t, mem)) != 3 || status(mem, 5) != "status/split" {
				t.Errorf("parts %v, status %s: nothing is created and the ticket stays in Split", parts(t, mem), status(mem, 5))
			}
			for title, want := range tt.deps {
				if got := blockedBy(t, mem, title); !slices.Equal(got, want) {
					t.Errorf("%s is blocked by %q, want %q", title, got, want)
				}
			}
		})
	}
}

func TestApproveCompletesWhenThePartDependenciesAreRefused(t *testing.T) {
	mem, svc := v7Setup(t, &scriptRunner{}, "status/refinement", &fakeWork{})
	svc.T = refusingDeps{mem}
	orderedSplit(t, mem, map[string]string{"B": "A"}, "A", "B")

	reply := command(t, mem, svc, "/ai approve")

	ps := parts(t, mem)
	if len(ps) != 2 || status(mem, 5) != "status/split" {
		t.Fatalf("the split completes: parts %v, status %s", ps, status(mem, 5))
	}
	if want := fmt.Sprintf("were not recorded (see the log): #%d after #%d", ps["B"].Number, ps["A"].Number); !strings.Contains(reply, want) {
		t.Errorf("the reply misses %q:\n%s", want, reply)
	}
}

func TestMergedPartBlockedByAnOpenPart(t *testing.T) {
	ctx := context.Background()
	mem, pd := splitFixture(t)
	addPart(t, mem, 6, 5, true) // A
	addPart(t, mem, 7, 5, true) // B, after A
	if err := mem.AddBlockedBy(ctx, 7, 6); err != nil {
		t.Fatal(err)
	}
	mem.Pulls = append(mem.Pulls, forge.PullRequest{Number: 901, Head: "ai/7-b", Base: "ai/5-parent", Merged: true})

	for i := 0; i < 2; i++ { // the event, then a reconcile: one comment (AC-12)
		if err := pd.AfterMerge(ctx, 901); err != nil {
			t.Fatal(err)
		}
		if err := pd.CloseMerged(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if open, label := state(t, mem, 7); !open || label != "status/done" {
		t.Fatalf("B open=%t label=%q, want open in Done", open, label)
	}
	var said []string
	for _, c := range mem.Comments[7] {
		if strings.Contains(c, "<!-- ai-harness:part-blocked #7 -->") {
			said = append(said, c)
		}
	}
	if len(said) != 1 || !strings.Contains(said[0], "blocked by the open issues #6") || !strings.Contains(said[0], "#901") {
		t.Fatalf("comments on B = %q, want one that names #6", said)
	}

	// A closes: the next reconcile closes B (AC-13).
	if err := mem.CloseIssue(ctx, 6); err != nil {
		t.Fatal(err)
	}
	if err := pd.CloseMerged(ctx); err != nil {
		t.Fatal(err)
	}
	if open, _ := state(t, mem, 7); open {
		t.Fatal("B is still open after its blocker closed")
	}
}

func TestMergedPartWhoseBlockersCannotBeRead(t *testing.T) {
	ctx := context.Background()
	mem, pd := splitFixture(t)
	addPart(t, mem, 6, 5, true)
	addPart(t, mem, 7, 5, true)
	if err := mem.AddBlockedBy(ctx, 7, 6); err != nil {
		t.Fatal(err)
	}
	mem.Pulls = append(mem.Pulls, forge.PullRequest{Number: 901, Head: "ai/7-b", Base: "ai/5-parent", Merged: true})
	pd.T = unreadableDeps{mem}

	if err := pd.AfterMerge(ctx, 901); err == nil || !strings.Contains(err.Error(), "list the issues blocking #7") {
		t.Fatalf("err = %v, want the failure to list the blockers", err)
	}
}

// runRealAgent runs a real agent of harness/ on task in a clean copy of this repository, on the default
// model to keep the cost to cents.
func runRealAgent(t *testing.T, name, task string) agent.Result {
	t.Helper()
	repo := claudeit.RepoCopy(t)
	cfg := itConfig(t, repo)
	a, err := cfg.Agent(name)
	if err != nil {
		t.Fatal(err)
	}
	if a.Model, err = cfg.ResolveModel("default"); err != nil {
		t.Fatal(err)
	}
	a.MaxTurns = 30
	res, err := newITCLI(t, a, repo).Run(context.Background(), agent.Request{Agent: a, Task: task, Dir: repo})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return res
}

// jsonFlagsRequest asks for two changes where the second uses code the first adds, split in two.
const jsonFlagsRequest = "Scripts need JSON output. Add a `--json` flag to `harness version` that prints `{\"version\": \"…\"}`, through a new shared helper `writeJSON` in `cmd/harness`. Then add a `--json` flag to `harness workflows` that prints the list as a JSON array through that same helper. Split this into two parts, one per flag: the second uses the helper the first adds."

// checkAfterLines fails the test unless each part has a valid `After:` line, at least one part names
// another, and a part that names one gives a reason in its Context section (AC-1, AC-2, AC-3).
func checkAfterLines(t *testing.T, parts []subticket, text string) {
	t.Helper()
	if len(parts) < 2 {
		t.Fatalf("want a split, got %d parts:\n%s", len(parts), text)
	}
	if _, faults := splitOrder(parts, true); len(faults) > 0 {
		t.Fatalf("After: faults %q:\n%s", faults, text)
	}
	named := false
	for _, p := range parts {
		titles, _ := partAfter(p.Body)
		_, why, _ := strings.Cut(p.Body, "## Context")
		why, _, _ = strings.Cut(why, "## Functional requirements")
		for _, title := range titles {
			named = true
			if !strings.Contains(strings.ToLower(why), strings.ToLower(title)) && !strings.Contains(why, "writeJSON") {
				t.Errorf("the part %q comes after %q, but its Context gives no reason:\n%s", p.Title, title, why)
			}
		}
	}
	if !named {
		t.Errorf("no part comes after another, though the second uses the helper the first adds:\n%s", text)
	}
}

// TestRefinerAfterLinesIntegration runs the real refiner on a request that asks for a split whose
// second part uses what the first adds, and checks the `After:` lines of its parts (AC-55). Opt in
// with HARNESS_CLAUDE_IT=1.
func TestRefinerAfterLinesIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	is := forge.Issue{Number: 1, Title: "JSON output for `harness version` and `harness workflows`"}
	res := runRealAgent(t, "refiner", RefineTask("homelab/ai-harness", is, nil, "main", "", jsonFlagsRequest, nil, verdictTask{}).String())
	rf, ok := parseRefinement(res.Text)
	if !ok {
		t.Fatalf("no TICKET section in the report:\n%s", res.Text)
	}
	if p := rf.problems(false); len(p) > 0 {
		t.Fatalf("report problems %v:\n%s", p, res.Text)
	}
	checkAfterLines(t, rf.Subtickets, res.Text)
	t.Logf("%d turns, $%.2f", res.Turns, res.CostUSD)
}

// jsonFlagsRefined is the refined ticket of jsonFlagsRequest, and jsonFlagsDesign its design with one
// agreed decision.
const (
	jsonFlagsRefined = "## Summary\nScripts need the engine version and the workflows as JSON.\n\n## Context\n`harness version` and `harness workflows` print text (`cmd/harness`).\n\n## Functional requirements\n- **FR-1** The system shall print the engine version as a JSON object with `harness version --json`.\n- **FR-2** The system shall print the workflows as a JSON array with `harness workflows --json`.\n\n## Non-functional requirements\n- Performance: not applicable, the output is small.\n\n## Edge cases\n- **EC-1** No workflow → `[]`.\n\n## Acceptance criteria\n- **AC-1** Given the engine, when `harness version --json` runs, then it prints `{\"version\": \"…\"}`. (FR-1)\n- **AC-2** Given no workflow, when `harness workflows --json` runs, then it prints `[]`. (FR-2, EC-1)\n\n## Out of scope\n- Other commands: not asked.\n\n## Assumptions and open questions\n- **A-1** The JSON is written on one line."
	jsonFlagsDesign  = "## Technical design\n\n### Options under discussion\nNone left: TD-1 settles them.\n\n### Agreed decisions\n- **TD-1** A shared helper `writeJSON(w io.Writer, v any) error` in `cmd/harness/json.go`, used by both commands (serves FR-1, FR-2; agreed in @dev's comment: \"one helper\")\n  - Rationale: one encoding for every command.\n\n### Architecture\n`cmd/harness/json.go` adds `writeJSON`; `version` and `workflows` call it under `--json`.\n\n### Data and migration\nNone: no stored data.\n\n### Test strategy\nTable-driven tests of each command's output.\n\n### Coverage\n- **FR-1** → TD-1\n- **FR-2** → TD-1\n\n### Risks and open questions\n- None."
)

// TestArchitectAfterLinesIntegration runs the real architect on a designed ticket whose discussion asks
// for a split, and checks the `After:` lines of its parts (AC-55). Opt in with HARNESS_CLAUDE_IT=1.
func TestArchitectAfterLinesIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	is := forge.Issue{Number: 1, Title: "JSON output for `harness version` and `harness workflows`"}
	fix := forge.Comment{ID: 2, Author: "dev", Body: "/ai fix Split this into two parts: first `harness version --json`, which adds the `writeJSON` helper of TD-1, then `harness workflows --json`, which uses it."}
	res := runRealAgent(t, "architect", DesignTask("homelab/ai-harness", is, []forge.Comment{fix}, "main", jsonFlagsRefined, jsonFlagsDesign, jsonFlagsRequest, nil, nil).String())
	rep, ok := parseDesign(res.Text)
	if !ok {
		t.Fatalf("no DESIGN section in the report:\n%s", res.Text)
	}
	if p := rep.problems(jsonFlagsRefined); len(p) > 0 {
		t.Fatalf("report problems %v:\n%s", p, res.Text)
	}
	checkAfterLines(t, rep.Subtickets, res.Text)
	t.Logf("%d turns, $%.2f", res.Turns, res.CostUSD)
}

// unreadableDeps is a tracker whose blockers cannot be listed.
type unreadableDeps struct{ *forge.Memory }

func (unreadableDeps) ListBlockedBy(context.Context, int64) (forge.Blockers, error) {
	return nil, errors.New("platform unavailable")
}
