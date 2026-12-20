package dispatch

import (
	"context"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

const (
	keepCost = nextactions.CostBegin + "\n### Cost\n~$1.00 so far.\n" + nextactions.CostEnd
	keepNext = nextactions.Begin + "\n### Next possible actions\n- `/ai approve`\n" + nextactions.End
	// quotesSplit is design or ticket text that holds the split heading on a line of its own.
	quotesSplit = "\n\nThe parts are listed under\n\n" + splitHeading + "\n\nbelow."
)

// shapedBody is a description shaped like #444's at 17:30 (#446): the refined ticket, the design
// verdict, the design, the architect's split, the original request, the cost section and the
// next-actions block. With designAfterSplit, the design block sits after the split.
func shapedBody(t *testing.T, ticketText, design string, parts []subticket, designAfterSplit bool) string {
	t.Helper()
	rf := refinement{Ticket: ticketText, Verdict: &designVerdict{Value: verdictRequired, Reason: "A new format."}, Subtickets: parts}
	b := refinedBody(rf, originalRequest)
	if designAfterSplit {
		at := strings.Index(b, originalBegin)
		b = b[:at] + renderDesign(design) + "\n\n" + b[at:]
	} else {
		b = insertDesign(b, renderDesign(design))
	}
	// As ApplyCost and Apply write them; built by hand, so a design that quotes their markers fits.
	b = strings.TrimRight(b, "\n") + "\n\n" + keepCost + "\n\n" + keepNext + "\n"
	if got, ok := currentDesign(b); !ok || got != design {
		t.Fatalf("the starting body holds no design block:\n%s", b)
	}
	return b
}

func titlesOf(parts []subticket) string {
	var out []string
	for _, p := range parts {
		out = append(out, p.Title+"="+p.Body)
	}
	return strings.Join(out, " | ")
}

// The regression test of #446: an architect round that replaces the split of a #444-shaped body, with
// a design that quotes the split heading, leaves its design, its split and every other block.
func TestArchitectRoundReplacingTheSplitOfA444ShapedBody(t *testing.T) {
	ctx := context.Background()
	design := designDoc("round 2", noOptions, oneDecision, allCovered) + quotesSplit
	before := archParts()
	after := []subticket{
		{Title: before[0].Title, Body: archBody("part 1 again", "TD-1", "FR-1, AC-1"), By: authorArchitect},
		{Title: before[1].Title, Body: archBody("part 2 again", "TD-1", "AC-2"), By: authorArchitect},
	}
	reply := "SUMMARY: Updates the design to match the re-refined ticket.\nSPLIT: The parts follow the new ticket.\n\nDESIGN:\n" + design
	for _, p := range after {
		reply += "\n\nSUBTICKET: " + p.Title + "\n" + p.Body
	}
	runner := &scriptRunner{replies: []agent.Result{{Text: reply}}}
	mem, svc := designSetup(t, runner, "status/architecture")
	start := shapedBody(t, ticket("v1"), designDoc("round 1", twoOptions, noDecisions, uncovered), before, false)
	if err := mem.EditIssueBody(ctx, 5, start); err != nil {
		t.Fatal(err)
	}

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("architect: %t %v", ran, err)
	}

	got := rawBody(t, mem, 5)
	if d, ok := currentDesign(got); !ok || d != design {
		t.Fatalf("the description holds the delivered design:\n%s", got)
	}
	if g, w := titlesOf(currentSplit(got)), titlesOf(after); g != w {
		t.Errorf("split = %s, want %s", g, w)
	}
	order := []string{"(v1)", verdictBegin, designBegin, "\n" + splitHeading + "\n\nEach part", originalBegin, nextactions.CostBegin, nextactions.Begin}
	for i := 1; i < len(order); i++ {
		if a, b := strings.Index(got, order[i-1]), strings.Index(got, order[i]); a < 0 || b < 0 || a >= b {
			t.Fatalf("%q must come before %q:\n%s", order[i-1], order[i], got)
		}
	}
	if is, _ := mem.GetIssue(ctx, 5); is.HasLabel("ai/failed") || !strings.Contains(lastComment(mem, 5), "designed this ticket") {
		t.Errorf("the run reports the design: labels %v\n%s", is.Labels, lastComment(mem, 5))
	}
}

// Every engine write of a description keeps a design block it does not mean to change (#446).
func TestDescriptionWritesKeepTheDesignBlock(t *testing.T) {
	oldDesign := designDoc("old", twoOptions, noDecisions, uncovered)
	newDesign := designDoc("new", noOptions, oneDecision, allCovered)
	newParts := []subticket{{Title: "New part", Body: archBody("new part", "TD-1", allCovers), By: authorArchitect}}
	quotingPart := archParts()
	quotingPart[1].Body += quotesSplit
	bodies := []struct {
		name             string
		ticket, design   string
		parts            []subticket
		designAfterSplit bool
	}{
		{name: "design before the split", ticket: ticket("v1"), design: oldDesign, parts: archParts()},
		{name: "design after the split", ticket: ticket("v1"), design: oldDesign, parts: archParts(), designAfterSplit: true},
		{name: "refined ticket quoting the split heading", ticket: ticket("v1") + quotesSplit, design: oldDesign, parts: archParts()},
		{name: "design quoting the split heading", ticket: ticket("v1"), design: oldDesign + quotesSplit, parts: archParts()},
		{name: "design after the split, quoting its heading", ticket: ticket("v1"), design: oldDesign + quotesSplit, parts: archParts(), designAfterSplit: true},
		{name: "part quoting the split heading", ticket: ticket("v1"), design: oldDesign, parts: quotingPart},
		{name: "design quoting a part marker", ticket: ticket("v1"), design: oldDesign + "\n\nParts start with `" + subticketBegin + " by=architect -->`.", parts: archParts()},
		{name: "design quoting the next-actions marker", ticket: ticket("v1"), design: oldDesign + "\n\nThe block starts with `" + nextactions.Begin + "`.", parts: archParts()},
	}
	type outcome struct {
		design string
		parts  []subticket
	}
	writes := []struct {
		name  string
		write func(t *testing.T, mem *forge.Memory, svc *Service, body string) string
		want  func(design string, parts []subticket) outcome
	}{
		{
			name: "deliverDesign without a split",
			write: func(t *testing.T, _ *forge.Memory, _ *Service, body string) string {
				return insertDesign(body, renderDesign(newDesign))
			},
			want: func(_ string, parts []subticket) outcome { return outcome{newDesign, parts} },
		},
		{
			name: "deliverDesign replacing the split",
			write: func(t *testing.T, _ *forge.Memory, _ *Service, body string) string {
				return replaceSplit(insertDesign(body, renderDesign(newDesign)), newParts)
			},
			want: func(string, []subticket) outcome { return outcome{newDesign, newParts} },
		},
		{
			name: "replaceSplit alone",
			write: func(t *testing.T, _ *forge.Memory, _ *Service, body string) string {
				return replaceSplit(body, newParts)
			},
			want: func(design string, _ []subticket) outcome { return outcome{design, newParts} },
		},
		{
			name: "writeRefinement keeping the architect's split",
			write: func(t *testing.T, mem *forge.Memory, svc *Service, body string) string {
				r := &stateRun{s: svc, is: forge.Issue{Number: 5, Body: body}}
				w, err := r.writeRefinement(context.Background(), refinement{Ticket: ticket("v2")}, originalRequest, body)
				if err != nil {
					t.Fatal(err)
				}
				return w.Body
			},
			want: func(design string, parts []subticket) outcome { return outcome{design, parts} },
		},
		{
			name: "writeCost",
			write: func(t *testing.T, mem *forge.Memory, svc *Service, _ string) string {
				svc.writeCost(context.Background(), 5, nextactions.CostBegin+"\n### Cost\n~$2.00 so far.\n"+nextactions.CostEnd)
				return rawBody(t, mem, 5)
			},
			want: func(design string, parts []subticket) outcome { return outcome{design, parts} },
		},
		{
			name: "next actions",
			write: func(t *testing.T, mem *forge.Memory, svc *Service, _ string) string {
				block := nextactions.Begin + "\n### Next possible actions\n- `/ai retry`\n" + nextactions.End
				if _, err := nextactions.Update(context.Background(), mem, 5, func(forge.Issue) (string, bool) { return block, true }); err != nil {
					t.Log(err) // unbalanced markers: nothing is written
				}
				return rawBody(t, mem, 5)
			},
			want: func(design string, parts []subticket) outcome { return outcome{design, parts} },
		},
	}
	for _, b := range bodies {
		for _, w := range writes {
			t.Run(b.name+"/"+w.name, func(t *testing.T) {
				mem, svc := designSetup(t, &scriptRunner{}, "status/architecture")
				start := shapedBody(t, b.ticket, b.design, b.parts, b.designAfterSplit)
				if err := mem.EditIssueBody(context.Background(), 5, start); err != nil {
					t.Fatal(err)
				}
				got := w.write(t, mem, svc, start)
				want := w.want(b.design, b.parts)
				if d, ok := currentDesign(got); !ok || d != want.design {
					t.Fatalf("design lost or changed:\n%s", got)
				}
				if g, wp := titlesOf(currentSplit(got)), titlesOf(want.parts); g != wp {
					t.Errorf("split = %s\nwant    %s\nbody:\n%s", g, wp, got)
				}
				if !strings.Contains(got, "## Summary") || !strings.Contains(got, originalRequest) {
					t.Errorf("the refined ticket or the original request is gone:\n%s", got)
				}
			})
		}
	}
}

// lossyForge drops the design block from every description it is given, as a write that loses it.
type lossyForge struct{ *forge.Memory }

func (f lossyForge) EditIssueBody(ctx context.Context, number int64, body string) error {
	return f.Memory.EditIssueBody(ctx, number, withoutDesign(body))
}

// A design that is missing from the description after the write fails the run, with a comment (#446).
func TestADesignLostByTheWriteFailsTheRun(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{designReply("Designed.", designDoc("v1", noOptions, oneDecision, allCovered))}}
	mem, svc := designSetup(t, runner, "status/architecture")
	svc.T = lossyForge{mem}

	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Fatal(err)
	}

	is, _ := mem.GetIssue(ctx, 5)
	c := lastComment(mem, 5)
	if !is.HasLabel("ai/failed") || !strings.Contains(c, "design is missing from the description") || !strings.Contains(c, "/ai retry") || strings.Contains(c, "designed this ticket") {
		t.Fatalf("the run fails and says why: labels %v\n%s", is.Labels, c)
	}
}

// A description the engine built without the reported design is never written: the run fails, with a
// comment, and the description is unchanged (#446).
func TestABuiltBodyWithoutTheReportedDesignIsNotWritten(t *testing.T) {
	ctx := context.Background()
	design := designDoc("v1", noOptions, oneDecision, allCovered)
	runner := &scriptRunner{replies: []agent.Result{designReply("Designed.", design)}}
	mem, svc := designSetup(t, runner, "status/architecture")
	// A design block cut short: its opening marker is left without the closing one, so the block
	// insertDesign adds closes the stray one, and the design the body holds is not the reported one.
	start := refinedBody(refinement{Ticket: ticket("v1")}, originalRequest)
	at := strings.Index(start, originalBegin)
	start = start[:at] + designBegin + "\nA design cut short.\n\n" + start[at:]
	if err := mem.EditIssueBody(ctx, 5, start); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Fatal(err)
	}

	// The cost section and the next-actions block that the failure adds are not the design's write.
	if got := nextactions.Strip(rawBody(t, mem, 5)); strings.TrimSpace(got) != strings.TrimSpace(start) {
		t.Errorf("the description is unchanged:\n%s", got)
	}
	is, _ := mem.GetIssue(ctx, 5)
	c := lastComment(mem, 5)
	if !is.HasLabel("ai/failed") || !strings.Contains(c, "the design was not written in the description") || !strings.Contains(c, "/ai retry") || strings.Contains(c, "designed this ticket") {
		t.Fatalf("the run fails and says why: labels %v\n%s", is.Labels, c)
	}
}

// A refinement keeps what another job wrote in the description while the refiner ran (#446).
func TestRefinementKeepsAWriteMadeDuringTheRun(t *testing.T) {
	ctx := context.Background()
	design := designDoc("written during the run", twoOptions, noDecisions, uncovered)
	var mem *forge.Memory
	runner := &hookRunner{scriptRunner: scriptRunner{replies: []agent.Result{{Text: "SUMMARY: Reworded.\n\nTICKET:\n" + ticket("v2")}}}}
	runner.before = func() {
		is, err := mem.GetIssue(ctx, 5)
		if err != nil {
			t.Fatal(err)
		}
		if err := mem.EditIssueBody(ctx, 5, insertDesign(is.Body, renderDesign(design))); err != nil {
			t.Fatal(err)
		}
	}
	mem, svc := designSetup(t, runner, "status/refinement")

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("refiner: %t %v", ran, err)
	}

	got := rawBody(t, mem, 5)
	if d, ok := currentDesign(got); !ok || d != design || !strings.Contains(got, "(v2)") {
		t.Fatalf("the refined ticket is written and the design written during the run is kept:\n%s", got)
	}
}

// `/ai approve` tells a ticket never designed apart from one whose description lost its design (#446).
func TestApproveTellsNoDesignFromALostDesign(t *testing.T) {
	tests := []struct {
		name     string
		comments []string
		want     string
		notWant  string
	}{
		{name: "never designed", want: "no design yet", notWant: "missing"},
		{name: "a report by another account does not count", comments: []string{"dev:📐 **The `architect`" + designedReport}, want: "no design yet", notWant: "missing"},
		{name: "the architect delivered a design", comments: []string{"ai-bot:📐 **The `architect`" + designedReport + " Designed."}, want: "The design is missing from the description", notWant: "wait for the architect's report"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc := designSetup(t, &scriptRunner{}, "status/architecture")
			if err := mem.EditIssueBody(ctx, 5, refinedBody(twoParts, originalRequest)); err != nil {
				t.Fatal(err)
			}
			for _, c := range tt.comments {
				author, text, _ := strings.Cut(c, ":")
				mem.AddComment(5, author, text)
			}

			reply := command(t, mem, svc, "/ai approve")

			if !strings.Contains(reply, tt.want) || strings.Contains(reply, tt.notWant) {
				t.Errorf("reply = %q, want %q and not %q", reply, tt.want, tt.notWant)
			}
			if tt.want != "no design yet" && !strings.Contains(reply, "`/ai retry` writes the design again") {
				t.Errorf("the reply says how to write the design again: %q", reply)
			}
			if is, _ := mem.GetIssue(ctx, 5); !is.HasLabel("status/architecture") || len(parts(t, mem)) != 0 {
				t.Errorf("nothing moves and nothing is created: %v", is.Labels)
			}
		})
	}
}
