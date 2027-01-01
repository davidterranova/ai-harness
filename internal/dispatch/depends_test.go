package dispatch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

func TestDependencies(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []int64
	}{
		{name: "plain", text: "Depends on #3, because it needs the port.", want: []int64{3}},
		{name: "bullet, bold and colon", text: "- **Depends on:** #4 for the parser", want: []int64{4}},
		{name: "bold around the words", text: "* **Depends on** #4", want: []int64{4}},
		{name: "several refs", text: "Depends on #3, #4 and #5: the three parts", want: []int64{3, 4, 5}},
		{name: "refs in the reason are not read", text: "Depends on #3, as #445 did with #444", want: []int64{3}},
		{name: "several lines, a ref twice", text: "Depends on #3\ntext\ndepends on #4, #3", want: []int64{3, 4}},
		{name: "prose", text: "Depends on the forge port (#3).\nIt depends on #9 too."},
		{name: "no line", text: "## Context\nBoards are read in #3."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := dependsRefs(dependencies(tt.text)); !slices.Equal(got, tt.want) {
				t.Errorf("refs = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTicketTextLeavesOutTheEngineBlocks(t *testing.T) {
	body := refinedBody(refinement{Ticket: ticket("t") + "\n\nDepends on #3, the port.",
		Subtickets: []subticket{{Title: "P", Body: ticket("p") + "\n\nDepends on #4"}}}, "Depends on #5 in the request")
	body = insertDesign(body, renderDesign("## Technical design\n\nDepends on #6 in the design"))
	if got := dependsRefs(dependencies(ticketText(body))); !slices.Equal(got, []int64{3}) {
		t.Errorf("refs = %v, want [3]", got)
	}
}

// dependsBody is #5 refined, with no split, its context holding the line.
func dependsBody(line string) string {
	return refinedBody(refinement{Ticket: strings.Replace(ticket("v1"), "## Context\n", "## Context\n"+line+"\n", 1)}, originalRequest)
}

// addBlockedByFails is a forge that refuses every dependency.
type addBlockedByFails struct{ *forge.Memory }

func (addBlockedByFails) AddBlockedBy(context.Context, int64, int64) error {
	return errors.New("dependencies are disabled")
}

func TestApproveRecordsTheDependsOnLines(t *testing.T) {
	tests := []struct {
		name    string
		line    string
		cmd     string
		refuse  bool // the platform refuses the dependencies
		want    string
		blocked []int64
		reply   []string
	}{
		{name: "an open blocker holds `--start` (AC-7)", line: "Depends on #20, the port.", cmd: "/ai approve --start",
			want: "status/todo", blocked: []int64{20},
			reply: []string{"✅ Approved: the ticket moves to **Todo**.", "⏳ Not started: this ticket waits for #20", waitingMarker(5)}},
		{name: "a closed blocker is recorded and does not hold (AC-25)", line: "Depends on #21", cmd: "/ai approve --start",
			want: "status/in-progress", blocked: []int64{21}},
		{name: "a plain approve records it", line: "- **Depends on:** #20 and #21", cmd: "/ai approve",
			want: "status/todo", blocked: []int64{20, 21}},
		{name: "a refused dependency: approved, not started (AC-11)", line: "Depends on #21", cmd: "/ai approve --start", refuse: true,
			want:  "status/todo",
			reply: []string{"✅ Approved: the ticket moves to **Todo**.", "not recorded (see the log): #21", "then comment `/ai start`"}},
		{name: "the ticket itself (AC-9)", line: "Depends on #5", cmd: "/ai approve", want: "status/refinement",
			reply: []string{"❌ Not approved: the `Depends on` lines are wrong.", "`Depends on #5`: #5 is this ticket itself."}},
		{name: "a pull request (AC-9)", line: "Depends on #{pr}", cmd: "/ai approve", want: "status/refinement",
			reply: []string{"is a pull request, not an issue."}},
		{name: "no issue (AC-9)", line: "Depends on #99", cmd: "/ai approve", want: "status/refinement",
			reply: []string{"`Depends on #99`: #99 is no issue of this repository."}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc, runner := approveStartSetup(t, "feature@6", "refinement", dependsBody(tt.line))
			runner.replies = []agent.Result{{Text: "COMMIT: feat: x (#5)\n\nDid it."}}
			mem.AddIssue(20, true)
			mem.AddIssue(21, false)
			pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/9-x", Base: "main"})
			if err != nil {
				t.Fatal(err)
			}
			if err := mem.EditIssueBody(ctx, 5, dependsBody(strings.ReplaceAll(tt.line, "{pr}", fmt.Sprint(pr.Number)))); err != nil {
				t.Fatal(err)
			}
			if tt.refuse {
				svc.T = addBlockedByFails{mem}
			}

			reply := command(t, mem, svc, tt.cmd)

			if got := statusOf(t, mem); got != tt.want {
				t.Errorf("status = %s, want %s:\n%s", got, tt.want, reply)
			}
			if got, _ := mem.ListBlockedBy(ctx, 5); !slices.Equal(got.Local(), tt.blocked) {
				t.Errorf("#5 blocked by %v, want %v", got, tt.blocked)
			}
			for _, w := range tt.reply {
				if !strings.Contains(reply, w) {
					t.Errorf("reply misses %q:\n%s", w, reply)
				}
			}
		})
	}
}

func TestApproveRecordsTheDependsOnLinesOfEachPart(t *testing.T) {
	tests := []struct {
		name   string
		above  string // a line in the ticket's text, above the parts
		lineP  string // the line of part "P"
		parts  bool   // parts are created
		blockP []int64
		reply  string
	}{
		{name: "a part's line (AC-12)", lineP: "Depends on #20", parts: true, blockP: []int64{20}},
		{name: "the split ticket itself (AC-13)", lineP: "Depends on #5", reply: "`Depends on #5`: #5 is this ticket itself."},
		{name: "a line above the parts (AC-30)", above: "Depends on #20", lineP: "Depends on #20",
			reply: "`Depends on #20` stands outside every part: move it into the part that needs it."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			body := refinedBody(refinement{Ticket: ticket("parent") + "\n\n" + tt.above, Subtickets: []subticket{
				{Title: "P", Body: ticket("p") + "\n\n" + tt.lineP}, {Title: "Q", Body: ticket("q")}}}, originalRequest)
			mem, svc, _ := approveStartSetup(t, "feature@6", "refinement", body)
			mem.AddIssue(20, true)

			reply := command(t, mem, svc, "/ai approve")

			ps := parts(t, mem)
			if (len(ps) > 0) != tt.parts {
				t.Fatalf("parts %v, want created: %t:\n%s", ps, tt.parts, reply)
			}
			if tt.parts {
				if got, _ := mem.ListBlockedBy(ctx, ps["P"].Number); !slices.Equal(got.Local(), tt.blockP) {
					t.Errorf("P blocked by %v, want %v", got, tt.blockP)
				}
				if got, _ := mem.ListBlockedBy(ctx, ps["Q"].Number); len(got) != 0 {
					t.Errorf("Q blocked by %v", got)
				}
			}
			if tt.reply != "" && !strings.Contains(reply, tt.reply) {
				t.Errorf("reply misses %q:\n%s", tt.reply, reply)
			}
		})
	}
}

func TestSplitDependsFaultsAcceptsTheLinesTheArchitectCarried(t *testing.T) {
	mem, svc, _ := moveSetup(t, "feature@6", "architecture")
	mem.AddIssue(20, true)
	mem.AddIssue(21, true)
	parts := []subticket{{Title: "P", Body: "Depends on #20"}}
	for _, tt := range []struct {
		above     string
		architect bool
		faults    int
	}{
		{above: "Depends on #20", architect: true},
		{above: "Depends on #21", architect: true, faults: 1},
		{above: "Depends on #20", faults: 1},
	} {
		got, err := svc.splitDependsFaults(context.Background(), 5, tt.above, parts, tt.architect)
		if err != nil || len(got) != tt.faults {
			t.Errorf("%q, architect %t: faults %v, %v; want %d", tt.above, tt.architect, got, err, tt.faults)
		}
	}
}

func TestTheEngineApprovalRecordsTheDependsOnLines(t *testing.T) {
	tests := []struct {
		name    string
		line    string
		want    string
		blocked []int64
		note    []string
	}{
		{name: "an open blocker (AC-4, AC-5)", line: "Depends on #20, the port.", want: "status/todo", blocked: []int64{20},
			note: []string{"from **Refinement** to **Todo**", "it waits for #20, the open issues that block it", waitingMarker(5)}},
		{name: "a faulty line (AC-10)", line: "Depends on #5", want: "status/refinement",
			note: []string{"a `Depends on` line is wrong: `Depends on #5`: #5 is this ticket itself."}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			report := cleanRefinement + strings.Replace(ticket("v1"), "## Context\n", "## Context\n"+tt.line+"\n", 1)
			runner := &scriptRunner{replies: []agent.Result{{Text: report}}}
			mem, svc := autoSetup(t, runner, "feature@10", "status/refinement", originalRequest, project.AutonomyAuto)
			mem.AddIssue(20, true)

			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("refiner: %t %v", ran, err)
			}

			if got := statusOf(t, mem); got != tt.want {
				t.Errorf("status = %s, want %s", got, tt.want)
			}
			if got, _ := mem.ListBlockedBy(ctx, 5); !slices.Equal(got.Local(), tt.blocked) {
				t.Errorf("#5 blocked by %v, want %v", got, tt.blocked)
			}
			note := lastComment(mem, 5)
			for _, w := range tt.note {
				if !strings.Contains(note, w) {
					t.Errorf("note misses %q:\n%s", w, note)
				}
			}
			if len(svc.opened) != 0 {
				t.Errorf("runs queued: %v", svc.opened)
			}
		})
	}
}

func TestTheEngineApprovalStartsNothingAfterARefusedDependency(t *testing.T) {
	ctx := context.Background()
	report := cleanRefinement + strings.Replace(ticket("v1"), "## Context\n", "## Context\nDepends on #21\n", 1)
	runner := &scriptRunner{replies: []agent.Result{{Text: report}}}
	mem, svc := autoSetup(t, runner, "feature@10", "status/refinement", originalRequest, project.AutonomyAuto)
	mem.AddIssue(21, false)
	svc.T = addBlockedByFails{mem}

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("refiner: %t %v", ran, err)
	}

	if got := statusOf(t, mem); got != "status/todo" { // FR-12
		t.Errorf("status = %s, want status/todo", got)
	}
	if note := lastComment(mem, 5); !strings.Contains(note, "not recorded (see the log): #21") {
		t.Errorf("note:\n%s", note)
	}
}
