package dispatch

import (
	"context"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// archBody is a part the architect wrote: the refinement template, then its technical design slice.
func archBody(tag, binding, covers string) string {
	return ticket(tag) + "\n\n## Technical design\n- Binding decisions: " + binding + "\n- Components: internal/export\n- After: none\n- Covers: " + covers
}

const allCovers = "FR-1, AC-1, AC-2"

// archParts is a split by the architect: two parts that cover the ticket() requirements.
func archParts() []subticket {
	return []subticket{
		{Title: "Export open cards", Body: archBody("part 1", "TD-1", "FR-1, AC-1"), By: authorArchitect},
		{Title: "Handle empty boards", Body: archBody("part 2", "TD-1", "AC-2"), By: authorArchitect},
	}
}

// splitReply is an architect's report with a design and the given parts.
func splitReply(why string, parts []subticket) agent.Result {
	text := "SUMMARY: Designed.\n"
	if why != "" {
		text += "SPLIT: " + why + "\n"
	}
	text += "\nDESIGN:\n" + designDoc("split", noOptions, oneDecision, allCovered)
	for _, p := range parts {
		text += "\n\nSUBTICKET: " + p.Title + "\n" + p.Body
	}
	return agent.Result{Text: text}
}

func TestArchitectReplacesTheSplit(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{splitReply("The design groups the work by component.", archParts())}}
	mem, svc := designSetup(t, runner, "status/architecture")
	withDesignBlock(t, mem, twoParts, designDoc("v1", twoOptions, noDecisions, uncovered))

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("architect: %t %v", ran, err)
	}

	got := body(t, mem, 5)
	parts := parseSplit(got)
	if len(parts) != 2 || parts[0].Title != "Export open cards" || parts[1].Title != "Handle empty boards" || parts[1].Body != archParts()[1].Body {
		t.Fatalf("the split holds exactly the architect's parts: %+v", parts)
	}
	if strings.Count(got, "<!-- ai-harness:subticket by=architect -->") != 2 || strings.Contains(got, "by=refiner") || strings.Contains(got, "Schedule the export") {
		t.Errorf("every marker says by=architect, and the refiner's parts are gone:\n%s", got)
	}
	if i, j, k, l := strings.Index(got, "(v1)"), strings.Index(got, designBegin), strings.Index(got, splitHeading), strings.Index(got, originalBegin); i >= j || j >= k || k >= l {
		t.Errorf("order must be ticket, design, split, original:\n%s", got)
	}
	if !strings.HasSuffix(got, "\n"+originalBegin+"\n"+originalOpen+"\n\n"+originalRequest+"\n\n</details>\n"+originalEnd+"\n") {
		t.Errorf("the original request is unchanged:\n%s", got)
	}
	c := lastComment(mem, 5)
	for _, want := range []string{"The design groups the work by component.", "2 before, by refiner", "- new: Handle empty boards", "- removed: Schedule the export"} {
		if !strings.Contains(c, want) {
			t.Errorf("the report misses %q:\n%s", want, c)
		}
	}
}

func TestArchitectReportSaysWhatChangedInTheSplit(t *testing.T) {
	ctx := context.Background()
	before := archParts()
	after := []subticket{before[0], {Title: before[1].Title, Body: archBody("part 2 again", "TD-1", "AC-2"), By: authorArchitect}, {Title: "Schedule it", Body: archBody("part 3", "TD-1", "AC-2"), By: authorArchitect}}
	runner := &scriptRunner{replies: []agent.Result{splitReply("A third part for scheduling.", after)}}
	mem, svc := designSetup(t, runner, "status/architecture")
	withDesignBlock(t, mem, refinement{Ticket: ticket("v1"), Subtickets: before}, designDoc("v1", twoOptions, noDecisions, uncovered))

	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Fatal(err)
	}
	c := lastComment(mem, 5)
	for _, want := range []string{"A third part for scheduling.", "- kept: Export open cards", "- changed: Handle empty boards", "- new: Schedule it", "2 before, by architect"} {
		if !strings.Contains(c, want) {
			t.Errorf("the report misses %q:\n%s", want, c)
		}
	}
}

func TestArchitectWithoutPartsLeavesTheSplitAsItIs(t *testing.T) {
	ctx := context.Background()
	doc := designDoc("v2", noOptions, oneDecision, allCovered)
	runner := &scriptRunner{replies: []agent.Result{designReply("Recorded.", doc)}}
	mem, svc := designSetup(t, runner, "status/architecture")
	rf := refinement{Ticket: ticket("v1"), Subtickets: archParts()}
	withDesignBlock(t, mem, rf, designDoc("v1", twoOptions, noDecisions, uncovered))
	before := body(t, mem, 5)

	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Fatal(err)
	}
	got := flatBody(t, mem, 5)
	wantBody := insertDesign(before, renderDesign(doc))
	if got != wantBody {
		t.Fatalf("only the design changes:\n%s", got)
	}
	if c := nextactions.Strip(lastComment(mem, 5)); strings.Contains(c, "**Split**") {
		t.Errorf("the report says nothing of a split that did not change:\n%s", c)
	}
	if !strings.Contains(runner.tasks[0], "#### Handle empty boards (written by the architect)") {
		t.Errorf("the task holds the split with its authors:\n%s", runner.tasks[0])
	}
}

func TestArchitectSplitIsCheckedBeforeItIsDelivered(t *testing.T) {
	good := splitReply("Why.", archParts())
	withParts := func(mod func(p []subticket)) agent.Result {
		p := archParts()
		mod(p)
		return splitReply("Why.", p)
	}
	tests := []struct {
		name      string
		bad       agent.Result
		wantRetry string
	}{
		{name: "an AC no part cites", bad: withParts(func(p []subticket) { p[1].Body = archBody("p2", "TD-1", "") }), wantRetry: "AC-2"},
		{name: "an FR no part cites", bad: withParts(func(p []subticket) { p[0].Body = archBody("p1", "TD-1", "AC-1, AC-2") }), wantRetry: "No part cites FR-1"},
		{name: "a decision that is not agreed", bad: withParts(func(p []subticket) { p[0].Body = archBody("p1", "TD-1, TD-4", "FR-1, AC-1") }), wantRetry: "names TD-4"},
		{name: "no line for the components", bad: withParts(func(p []subticket) {
			p[0].Body = strings.Replace(p[0].Body, "- Components: internal/export\n", "", 1)
		}), wantRetry: "lacks the line `Components:`"},
		{name: "no technical design slice", bad: withParts(func(p []subticket) { p[0].Body = ticket("p1") }), wantRetry: "lacks the `## Technical design` slice"},
		{name: "no reason for the split", bad: splitReply("", archParts()), wantRetry: "`SPLIT:` line"},
		{name: "an engine marker in a part", bad: withParts(func(p []subticket) { p[0].Body += "\n" + subticketEnd }), wantRetry: "must not contain the engine marker"},
	}
	for _, tt := range tests {
		t.Run(tt.name+", then a good report", func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{replies: []agent.Result{tt.bad, good}}
			mem, svc := designSetup(t, runner, "status/architecture")
			if _, err := svc.RunState(ctx, 5); err != nil {
				t.Fatal(err)
			}
			if len(runner.tasks) != 2 || !strings.Contains(runner.tasks[1], tt.wantRetry) {
				t.Fatalf("the agent gets one more attempt, told %q: %q", tt.wantRetry, runner.tasks)
			}
			if n := len(parseSplit(body(t, mem, 5))); n != 2 {
				t.Errorf("the second report is delivered: %d parts", n)
			}
		})
		t.Run(tt.name+", then the run fails", func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{replies: []agent.Result{tt.bad, tt.bad}}
			mem, svc := designSetup(t, runner, "status/architecture")
			before := body(t, mem, 5)
			if _, err := svc.RunState(ctx, 5); err != nil {
				t.Fatal(err)
			}
			is, _ := mem.GetIssue(ctx, 5)
			if !is.HasLabel("ai/failed") || body(t, mem, 5) != before || !strings.Contains(lastComment(mem, 5), tt.wantRetry) {
				t.Fatalf("the run fails with the body unchanged: labels %v, comment:\n%s", is.Labels, lastComment(mem, 5))
			}
		})
	}
}

func TestArchitectSplitOfNineFailsTheRun(t *testing.T) {
	ctx := context.Background()
	var nine []subticket
	for i := 0; i < MaxSubtickets+1; i++ {
		nine = append(nine, subticket{Title: "Part " + string(rune('A'+i)), Body: archBody("p", "TD-1", allCovers), By: authorArchitect})
	}
	runner := &scriptRunner{replies: []agent.Result{splitReply("Why.", nine)}}
	mem, svc := designSetup(t, runner, "status/architecture")
	before := body(t, mem, 5)

	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Fatal(err)
	}
	is, _ := mem.GetIssue(ctx, 5)
	if !is.HasLabel("ai/failed") || len(runner.tasks) != 1 || body(t, mem, 5) != before || !strings.Contains(lastComment(mem, 5), "at most 8") {
		t.Fatalf("labels %v, runs %d, comment:\n%s", is.Labels, len(runner.tasks), lastComment(mem, 5))
	}
}

func TestRefinerKeepsAnArchitectSplit(t *testing.T) {
	tests := []struct {
		name        string
		report      string
		wantComment string
	}{
		{name: "parts over it are dropped", report: "SUMMARY: Reworded.\n\nTICKET:\n" + ticket("v2") + "\n\nSUBTICKET: Mine\n" + ticket("mine") + "\nAfter: none", wantComment: "what this refinement proposed (1 parts) was dropped"},
		{name: "no parts", report: "SUMMARY: Reworded.\n\nTICKET:\n" + ticket("v2"), wantComment: "the architect wrote it, and it is kept as it is"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{replies: []agent.Result{{Text: tt.report}}}
			mem, svc := designSetup(t, runner, "status/refinement")
			design := designDoc("kept", noOptions, oneDecision, allCovered)
			before := withDesignBlock(t, mem, refinement{Ticket: ticket("v1"), Subtickets: archParts()}, design)

			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("refiner: %t %v", ran, err)
			}

			got := flatBody(t, mem, 5)
			bs, be, _ := findSplit(before)
			gs, ge, ok := findSplit(got)
			if !ok || got[gs:ge] != before[bs:be] {
				t.Fatalf("the split is byte for byte the same:\n%s", got)
			}
			if !strings.Contains(got, "(v2)") || strings.Contains(got, "Mine") || strings.Count(got, renderDesign(design)) != 1 {
				t.Errorf("the ticket is new, the design is kept, the refiner's parts are gone:\n%s", got)
			}
			if i, j, k, l := strings.Index(got, "(v2)"), strings.Index(got, designBegin), strings.Index(got, splitHeading), strings.Index(got, originalBegin); i >= j || j >= k || k >= l {
				t.Errorf("order must be ticket, design, split, original:\n%s", got)
			}
			if !strings.Contains(runner.tasks[0], "by=architect") || !strings.Contains(runner.tasks[0], "Handle empty boards") || !strings.Contains(runner.tasks[0], "add an assumption") {
				t.Errorf("the task holds the architect's split and says what to do:\n%s", runner.tasks[0])
			}
			if c := lastComment(mem, 5); !strings.Contains(c, tt.wantComment) {
				t.Errorf("the report misses %q:\n%s", tt.wantComment, c)
			}
		})
	}
}

func TestRefinerSplitIsMarkedByRefiner(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "TICKET:\n" + ticket("v1") + "\n\nSUBTICKET: One\n" + ticket("p") + "\nAfter: none"}}}
	mem, svc := designSetup(t, runner, "status/refinement")
	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Fatal(err)
	}
	got := body(t, mem, 5)
	if !strings.Contains(got, "<!-- ai-harness:subticket by=refiner -->") || strings.Contains(got, "by=architect") {
		t.Fatalf("the marker says who wrote the part:\n%s", got)
	}
	if strings.Contains(runner.tasks[0], "add an assumption") {
		t.Errorf("a refiner split gets no architect note:\n%s", runner.tasks[0])
	}
}

func TestParseSplitReadsTheAuthor(t *testing.T) {
	block := func(start string) string {
		return start + "\n<details><summary>P</summary>\n\nBody.\n\n</details>\n" + subticketEnd
	}
	tests := []struct {
		name   string
		marker string
		want   string
	}{
		{name: "no by=", marker: "<!-- ai-harness:subticket -->", want: authorRefiner},
		{name: "refiner", marker: "<!-- ai-harness:subticket by=refiner -->", want: authorRefiner},
		{name: "architect", marker: "<!-- ai-harness:subticket by=architect -->", want: authorArchitect},
		{name: "unknown author", marker: "<!-- ai-harness:subticket by=someone -->", want: authorRefiner},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseSplit(block(tt.marker))
			if len(got) != 1 || got[0].Title != "P" || got[0].Body != "Body." || got[0].author() != tt.want {
				t.Fatalf("parseSplit = %+v, want a part by %s", got, tt.want)
			}
		})
	}
}

func TestParseDesignReadsTheSplit(t *testing.T) {
	text := "SUMMARY: s\nSPLIT: because\n\nDESIGN:\n## Technical design\nD.\n\nSUBTICKET: One\n## Summary\n1.\nSUBTICKET:  Two \n## Summary\n2.\n"
	got, ok := parseDesign(text)
	if !ok || got.SplitWhy != "because" || got.Design != "## Technical design\nD." || len(got.Subtickets) != 2 {
		t.Fatalf("parseDesign = %+v, %t", got, ok)
	}
	if got.Subtickets[1].Title != "Two" || got.Subtickets[1].Body != "## Summary\n2." || got.Subtickets[0].By != authorArchitect {
		t.Errorf("parts = %+v", got.Subtickets)
	}
}

func TestApproveWithAnArchitectSplit(t *testing.T) {
	t.Run("in Refinement it creates nothing and asks to approve in Architecture", func(t *testing.T) {
		ctx := context.Background()
		mem, svc := designSetup(t, &scriptRunner{}, "status/refinement")
		withDesignBlock(t, mem, refinement{Ticket: ticket("v1"), Subtickets: archParts()}, designDoc("kept", noOptions, oneDecision, allCovered))

		reply := command(t, mem, svc, "/ai approve")

		is, _ := mem.GetIssue(ctx, 5)
		if len(parts(t, mem)) != 0 || !is.HasLabel("status/refinement") || !is.Open {
			t.Fatalf("nothing is created, the ticket stays: parts %v, labels %v", parts(t, mem), is.Labels)
		}
		if !strings.Contains(reply, "written by the architect") || !strings.Contains(reply, "approve it there") || !strings.Contains(reply, "**Architecture**") {
			t.Errorf("reply = %q", reply)
		}
	})
	t.Run("in Architecture it creates the part as a human edited it", func(t *testing.T) {
		ctx := context.Background()
		mem, svc := designSetup(t, &scriptRunner{}, "status/architecture")
		b := withDesignBlock(t, mem, refinement{Ticket: ticket("v1"), Subtickets: archParts()}, designDoc("agreed", noOptions, oneDecision, allCovered))
		if err := mem.EditIssueBody(ctx, 5, strings.Replace(b, "Components: internal/export", "Components: EDITED BY HAND", 1)); err != nil {
			t.Fatal(err)
		}

		command(t, mem, svc, "/ai approve")

		got := parts(t, mem)
		if len(got) != 2 || !strings.Contains(got["Export open cards"].Body, "Components: EDITED BY HAND") {
			t.Fatalf("parts = %v", got)
		}
		if is, _ := mem.GetIssue(ctx, 5); !is.HasLabel("status/split") {
			t.Errorf("the ticket moves to Split: %v", is.Labels)
		}
	})
}
