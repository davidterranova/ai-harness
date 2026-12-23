package dispatch

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// The engine's move out of Refinement to Architecture under `auto` on feature@11 (#552): a clean
// refiner round with a `required` design verdict goes where `/ai approve` would send it.

const requiredRefinement = "SUMMARY: Settled the port.\nDESIGN: required — a new port\nSIZE: large — a new port\nTICKET:\n"

// designMoveLine is the 🤖 line of the move (TD-5).
const designMoveLine = "🤖 **Moved by the engine** (`autonomy: auto`, `event:auto_approved`): from **Refinement** to **Architecture**, as the round ended cleanly and the refiner's design verdict is `required`: the architect designs it first."

// AC-1, AC-3, AC-4, AC-5, AC-6, AC-7, AC-9, AC-19: a refiner round under each version, level and
// verdict.
func TestRefinementGoesToArchitectureUnderAuto(t *testing.T) {
	selfDepends := strings.Replace(ticket("v1"), "## Context\n", "## Context\nDepends on #5\n", 1)
	tests := map[string]struct {
		ref    string
		level  project.Autonomy
		record project.Autonomy // the level the ticket's latest command set, "" for none
		report string
		want   string
		note   []string // "" note: no 🤖 line at all
	}{
		"AC-1: feature@11, auto, required": {ref: "feature@11", level: project.AutonomyAuto, report: requiredRefinement + ticket("v1"), want: "status/architecture",
			note: []string{designMoveLine, "`/ai stop`", "--autonomy guided", "The `architect` agent works in this state; it starts in this job",
				"<!-- ai-harness:auto-move event=auto_approved from=refinement to=architecture entry="}},
		"AC-5: feature@11, auto, not needed": {ref: "feature@11", level: project.AutonomyAuto, report: cleanRefinement + ticket("v1"), want: "status/in-progress",
			note: []string{"from **Refinement** to **Todo**, as the round ended cleanly.", "from **Todo** to **In Progress**", "event=auto_approved from=refinement to=todo"}},
		"AC-6: feature@10, auto, required": {ref: "feature@10", level: project.AutonomyAuto, report: requiredRefinement + ticket("v1"), want: "status/refinement",
			note: []string{"Not moved on by the engine", "the design verdict is `required`: `/ai approve` sends the ticket to the architect"}},
		"AC-7: feature@11, latest command guided":   {ref: "feature@11", level: project.AutonomyAuto, record: project.AutonomyGuided, report: requiredRefinement + ticket("v1"), want: "status/refinement"},
		"AC-7: feature@11, latest command standard": {ref: "feature@11", level: project.AutonomyAuto, record: project.AutonomyStandard, report: requiredRefinement + ticket("v1"), want: "status/refinement"},
		"AC-7: feature@11, repository standard":     {ref: "feature@11", level: project.AutonomyStandard, report: requiredRefinement + ticket("v1"), want: "status/refinement"},
		"AC-9: feature@11, required with a split": {ref: "feature@11", level: project.AutonomyAuto, want: "status/refinement",
			report: requiredRefinement + ticket("v1") + "\n\nSUBTICKET: Part 1\n" + ticket("p") + "\nAfter: none",
			note:   []string{"Not moved on by the engine", "the description proposes a split", "Comment `/ai approve` to move it on."}},
		// AC-11: a report with no verdict is sent back to the refiner, so the hold is checked in
		// TestRefineHolds ("design move, no verdict").
		"AC-19: feature@11, a Depends on line naming the ticket": {ref: "feature@11", level: project.AutonomyAuto, report: requiredRefinement + selfDepends, want: "status/architecture",
			note: []string{designMoveLine}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{replies: []agent.Result{{Text: tt.report}}}
			mem, svc := autoSetup(t, runner, tt.ref, "status/refinement", originalRequest, tt.level)
			if tt.record != "" {
				mem.AddComment(5, "dev", "/ai refine --autonomy "+string(tt.record))
				mem.AddComment(5, "ai-bot", autonomyRecord{level: tt.record, cmd: lastCommentID(t, mem, 5), on: 5}.marker())
			}
			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("refiner: %t %v", ran, err)
			}
			if got := statusOf(t, mem); got != tt.want {
				t.Errorf("status = %s, want %s", got, tt.want)
			}
			report := lastComment(mem, 5)
			if len(tt.note) == 0 && strings.Contains(report, "🤖") {
				t.Errorf("report has an engine note:\n%s", report)
			}
			for _, want := range tt.note {
				if !strings.Contains(report, want) {
					t.Errorf("report misses %q:\n%s", want, report)
				}
			}
			if tt.want == "status/architecture" {
				if got := strings.Count(report, "ai-harness:auto-move"); got != 1 {
					t.Errorf("report has %d move markers, want 1:\n%s", got, report)
				}
				if want := []openedPart{{ticket: 5, part: 5, engine: true}}; !slices.Equal(svc.opened, want) {
					t.Errorf("queued = %v, want the architect queued", svc.opened)
				}
				// AC-19, TD-4: the move to the design target checks and records no `Depends on` line.
				if got, _ := mem.ListBlockedBy(ctx, 5); len(got) != 0 {
					t.Errorf("#5 blocked by %v, want none", got)
				}
			}
		})
	}
}

// AC-10, EC-4: a ticket that `/ai design` sent to Refinement, never refined, stays there after a clean
// `required` round on feature@11, and the note names that hold.
func TestDesignRequestHoldsTheEngineDesignMove(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: requiredRefinement + ticket("v1")}}}
	mem, svc := autoSetup(t, runner, "feature@11", "status/backlog", unrefinedBody, project.AutonomyAuto)
	command(t, mem, svc, "/ai design")
	if got := statusOf(t, mem); got != "status/refinement" {
		t.Fatalf("status after /ai design = %s, want status/refinement", got)
	}
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("refiner: %t %v", ran, err)
	}
	if got := statusOf(t, mem); got != "status/refinement" {
		t.Errorf("status = %s, want status/refinement", got)
	}
	report := lastComment(mem, 5)
	for _, want := range []string{"Not moved on by the engine", "`/ai design` sent the ticket here, never refined"} {
		if !strings.Contains(report, want) {
			t.Errorf("report misses %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, "ai-harness:auto-move") {
		t.Errorf("a held round left a marker:\n%s", report)
	}
}

// AC-2, AC-16, EC-9: after the move, the architect runs in the same job and reports in a comment; the
// job of the label change then starts no second architect round for the same stay.
func TestEngineDesignMoveRunsTheArchitectInTheJob(t *testing.T) {
	ctx := context.Background()
	const covered, decided, option = "- **FR-1** → TD-1", "- **TD-1** Option **O-1**: one package.", "- **O-1** One package."
	// An open risk keeps the designed ticket in Architecture, so the chain stops there.
	design := designOf("- The cache may go stale.", covered, option, decided)
	runner := &scriptRunner{replies: []agent.Result{{Text: requiredRefinement + ticket("v1")}, {Text: "SUMMARY: One package.\n\nDESIGN:\n" + design}}}
	mem, svc := autoSetup(t, runner, "feature@11", "status/refinement", originalRequest, project.AutonomyAuto)
	svc.queue(openedPart{ticket: 5, part: 5})

	if err := svc.RunOpened(ctx); err != nil {
		t.Fatal(err)
	}

	if got := ranAgents(runner); !slices.Equal(got, []string{"refiner", "architect"}) {
		t.Errorf("agents run = %v, want the refiner then the architect", got)
	}
	if got := statusOf(t, mem); got != "status/architecture" {
		t.Errorf("status = %s, want status/architecture", got)
	}
	if report := lastComment(mem, 5); !strings.Contains(report, "agent designed this ticket") {
		t.Errorf("last comment is not the architect's report:\n%s", report)
	}

	label := &scriptRunner{replies: []agent.Result{{Text: "SUMMARY: again\n\nDESIGN:\n" + design}}}
	if ran, err := otherJob(svc, label).RunState(ctx, 5); err != nil || ran {
		t.Errorf("label job: ran %t, %v; want no run", ran, err)
	}
	if got := ranAgents(label); len(got) != 0 {
		t.Errorf("label job ran %v, want nothing", got)
	}
	if n := claims(mem, 5, "architect"); n != 1 {
		t.Errorf("the architect's run was claimed %d times, want once", n)
	}
}

// AC-15, EC-8: a job short of the architect's timeout moves the ticket all the same, and the note says
// the architect did not start in this job, worded by the platform.
func TestEngineDesignMoveShortOnTime(t *testing.T) {
	now := time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)
	tests := map[string]struct {
		labelJobs bool
		want      string
	}{
		"GitHub": {want: "Comment `/ai retry` to start it"},
		"Gitea":  {labelJobs: true, want: "The job that this label change starts runs it"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{replies: []agent.Result{{Text: requiredRefinement + ticket("v1")}}}
			mem, svc := autoSetup(t, runner, "feature@11", "status/refinement", originalRequest, project.AutonomyAuto)
			svc.Now = func() time.Time { return now }
			svc.Deadline, svc.LabelJobs = now.Add(10*time.Minute), tt.labelJobs
			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("refiner: %t %v", ran, err)
			}
			if got := statusOf(t, mem); got != "status/architecture" {
				t.Errorf("status = %s, want status/architecture", got)
			}
			if len(svc.opened) != 0 {
				t.Errorf("queued = %v, want nothing", svc.opened)
			}
			report := lastComment(mem, 5)
			for _, want := range []string{designMoveLine, "The `architect` agent did not start in this job", tt.want} {
				if !strings.Contains(report, want) {
					t.Errorf("report misses %q:\n%s", want, report)
				}
			}
		})
	}
}

// AC-17, EC-11, NFR-4: a refused status change leaves the ticket in Refinement; the note names the
// failure and `/ai approve`, and the log the failed move.
func TestRefusedEngineDesignMove(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: requiredRefinement + ticket("v1")}}}
	mem, svc := autoSetup(t, runner, "feature@11", "status/refinement", originalRequest, project.AutonomyAuto)
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	svc.T = refusingForge{Memory: mem, label: "status/architecture"}
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("refiner: %t %v", ran, err)
	}
	if got := statusOf(t, mem); got != "status/refinement" {
		t.Errorf("status = %s, want status/refinement", got)
	}
	report := lastComment(mem, 5)
	for _, want := range []string{"The engine's move out of Refinement failed", "the platform refused the label", "[Run log](", "Comment `/ai approve` to make the move"} {
		if !strings.Contains(report, want) {
			t.Errorf("report misses %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, "ai-harness:auto-move") || len(svc.opened) != 0 {
		t.Errorf("a failed move left a marker or a queued run:\n%s\n%v", report, svc.opened)
	}
	if !strings.Contains(logs.String(), `msg="engine move failed" issue=5 from=refinement to=architecture event=auto_approved`) {
		t.Errorf("log misses the failed move:\n%s", logs.String())
	}
}

// AC-13, AC-14, EC-6, EC-7, NFR-3: the move to Architecture holds a paused or closed ticket, one moved
// meanwhile and one made already by another run of the round.
func TestEngineDesignMoveHolds(t *testing.T) {
	ctx := context.Background()
	tests := map[string]struct {
		prepare func(t *testing.T, mem *forge.Memory, svc *Service)
		want    string
	}{
		"paused": {prepare: func(t *testing.T, mem *forge.Memory, _ *Service) {
			if err := mem.AddLabelsByHand(5, "ai-bot", labelPaused); err != nil {
				t.Fatal(err)
			}
		}, want: "paused"},
		"closed": {prepare: func(_ *testing.T, mem *forge.Memory, _ *Service) { mem.SetOpen(5, false) }, want: "the ticket is closed"},
		"moved by a person": {prepare: func(t *testing.T, _ *forge.Memory, svc *Service) {
			if err := svc.setStatus(ctx, 5, "status/todo"); err != nil {
				t.Fatal(err)
			}
		}, want: "no longer in **Refinement**"},
		"made already": {prepare: func(_ *testing.T, mem *forge.Memory, _ *Service) {
			mem.AddComment(5, "ai-bot", fmt.Sprintf(autoMoveFormat, workflow.EventAutoApproved, "refinement", "architecture", 7, 1))
		}, want: "another run made this move already"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			mem, svc := autoSetup(t, nil, "feature@11", "status/refinement", originalRequest, project.AutonomyAuto)
			w, from, _ := svc.currentState(mustIssue(t, mem, 5))
			before := statusOf(t, mem)
			tt.prepare(t, mem, svc)
			if name == "moved by a person" {
				before = "status/todo"
			}
			to, _ := approvalTarget(w, from, &designVerdict{Value: "required"})
			note := svc.advance(ctx, 5, w, from, to, moveKey{entry: 7, round: 1}, func() []string { return nil })
			if !strings.Contains(note, tt.want) || strings.Contains(note, "Moved by the engine") || strings.Contains(note, "ai-harness:auto-move") {
				t.Errorf("note = %q, want held by %q and no marker", note, tt.want)
			}
			if got := statusOf(t, mem); got != before {
				t.Errorf("status = %s, want %s", got, before)
			}
		})
	}
}

// AC-14, NFR-3: the same round's delivery run twice makes one move and writes one marker.
func TestEngineDesignMoveOncePerRound(t *testing.T) {
	ctx := context.Background()
	mem, svc := autoSetup(t, nil, "feature@11", "status/refinement", originalRequest, project.AutonomyAuto)
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	w, from, _ := svc.currentState(mustIssue(t, mem, 5))
	to, _ := approvalTarget(w, from, &designVerdict{Value: "required"})
	key := moveKey{entry: 3, round: 1}
	first := svc.advance(ctx, 5, w, from, to, key, nil)
	mem.AddComment(5, "ai-bot", first)
	if err := svc.setStatus(ctx, 5, "status/refinement"); err != nil { // a second run that read the old state
		t.Fatal(err)
	}
	second := svc.advance(ctx, 5, w, from, to, key, nil)
	if strings.Contains(second, "ai-harness:auto-move") || strings.Contains(second, "Moved by the engine") {
		t.Errorf("second run wrote a move:\n%s", second)
	}
	if got := statusOf(t, mem); got != "status/refinement" {
		t.Errorf("status = %s: the second run set it again", got)
	}
	if got := strings.Count(logs.String(), `msg="ticket moved by the engine" issue=5 from=refinement to=architecture event=auto_approved`); got != 1 {
		t.Errorf("move logged %d times, want once:\n%s", got, logs.String())
	}
}

// AC-18, EC-12, NFR-4: a level that cannot be read makes no move and logs the error with the issue.
func TestEngineDesignMoveLevelUnread(t *testing.T) {
	ctx := context.Background()
	mem, svc := autoSetup(t, nil, "feature@11", "status/refinement", originalRequest, project.AutonomyAuto)
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	w, from, _ := svc.currentState(mustIssue(t, mem, 5))
	to, _ := approvalTarget(w, from, &designVerdict{Value: "required"})
	svc.T = &failComments{Memory: mem, issue: 5}

	if note := svc.advance(ctx, 5, w, from, to, moveKey{entry: 3, round: 1}, nil); note != "" {
		t.Errorf("note = %q, want none", note)
	}
	if got := statusOf(t, mem); got != "status/refinement" {
		t.Errorf("status = %s, want status/refinement", got)
	}
	if !strings.Contains(logs.String(), `level=ERROR msg="engine move not made: the involvement level cannot be read" issue=5 error=`) {
		t.Errorf("log misses the error:\n%s", logs.String())
	}
}

// AC-12, FR-8: `/ai approve` on a ticket held in Refinement on feature@11 with a `required` verdict
// sends it to Architecture by `event:design_required`, with today's reply.
func TestApproveRequiredOnFeature11(t *testing.T) {
	mem, svc := autoSetup(t, nil, "feature@11", "status/refinement", verdictTicketBody(requiredLine, "", false), project.AutonomyAuto)
	reply := command(t, mem, svc, "/ai approve")
	if got := statusOf(t, mem); got != "status/architecture" {
		t.Fatalf("status = %s, want status/architecture\n%s", got, reply)
	}
	for _, want := range []string{"✅ Approved, and sent to **Architecture**: the refiner judged that this ticket needs a technical design."} {
		if !strings.Contains(reply, want) {
			t.Errorf("reply misses %q:\n%s", want, reply)
		}
	}
	if strings.Contains(reply, "ai-harness:auto-move") {
		t.Errorf("a person's approval wrote an engine marker:\n%s", reply)
	}
}

// TD-1 of #552: the engine's approval goes where `/ai approve` would send the ticket.
func TestApprovalTarget(t *testing.T) {
	cat := autoCatalog(t)
	required, notNeeded := &designVerdict{Value: "required"}, &designVerdict{Value: "not needed"}
	tests := map[string]struct {
		version    int
		verdict    *designVerdict
		want       string
		designAuto bool
	}{
		"feature@11, required":   {version: 11, verdict: required, want: "architecture", designAuto: true},
		"feature@11, not needed": {version: 11, verdict: notNeeded, want: "todo", designAuto: true},
		"feature@11, no verdict": {version: 11, want: "todo", designAuto: true},
		"feature@10, required":   {version: 10, verdict: required, want: "architecture"},
		"feature@10, not needed": {version: 10, verdict: notNeeded, want: "todo"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			w, _ := cat.Get(workflow.Ref{Name: "feature", Version: tt.version})
			from, _ := w.StateByID("refinement")
			if to, ok := approvalTarget(w, from, tt.verdict); !ok || to.ID != tt.want {
				t.Errorf("target = %q, %t; want %q", to.ID, ok, tt.want)
			}
			if got := designAuto(w, from); got != tt.designAuto {
				t.Errorf("designAuto = %t, want %t", got, tt.designAuto)
			}
		})
	}
}
