package dispatch

import (
	"bytes"
	"context"
	"errors"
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

// The engine's split under `auto` (#588): a clean architect round whose design has a split of at most
// 5 parts, and nothing else held, approves and splits the ticket as `/ai approve` would.

// cleanDesign is a design that holds nothing: no risk item, every requirement covered, no option open.
var cleanDesign = designOf("None: the change is local.", "- **FR-1** → TD-1", "- **O-1** One package.", "- **TD-1** Option **O-1**: one package.")

// archPart is an architect's part with its `After:` line and the requirements it covers; extra lines
// go at the end of its text.
func archPart(title, after, covers string, extra ...string) subticket {
	body := ticket(title) + "\n\n## Technical design\n- Binding decisions: TD-1\n- Components: internal/export\n- After: " + after + "\n- Covers: " + covers
	for _, e := range extra {
		body += "\n" + e
	}
	return subticket{Title: title, Body: body, By: authorArchitect}
}

// threeParts is a split where B comes after A, and C after none.
func threeParts(extra ...string) []subticket {
	return []subticket{archPart("A", "none", "FR-1, AC-1"), archPart("B", "A", "AC-2", extra...), archPart("C", "none", "AC-1")}
}

// sixPartBody is a refined description whose split has six parts.
func sixPartBody() string {
	var ps []subticket
	for i := range 6 {
		ps = append(ps, subticket{Title: fmt.Sprintf("P%d", i), Body: ticket(fmt.Sprintf("p%d", i)), By: authorArchitect})
	}
	return refinedBody(refinement{Ticket: ticket("v1"), Subtickets: ps}, originalRequest)
}

// architectSplit is the architect's report with the design and the parts.
func architectSplit(design string, ps []subticket) agent.Result {
	text := "SUMMARY: Designed.\nSPLIT: one part per step.\n\nDESIGN:\n" + design
	for _, p := range ps {
		text += "\n\nSUBTICKET: " + p.Title + "\n" + p.Body
	}
	return agent.Result{Text: text}
}

// splitRound runs one architect round on ticket #5, in Architecture on ref under level, whose report
// holds the design and the parts. prepare runs before the round. It returns the forge, the service, the
// round's report and the log.
func splitRound(t *testing.T, ref string, level project.Autonomy, design string, ps []subticket, prepare func(*forge.Memory, *Service)) (*forge.Memory, *Service, string, string) {
	t.Helper()
	runner := &scriptRunner{replies: []agent.Result{architectSplit(design, ps)}}
	mem, svc := autoSetup(t, runner, ref, "status/architecture", refinedBody(refinement{Ticket: ticket("v1")}, originalRequest), level)
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	if prepare != nil {
		prepare(mem, svc)
	}
	if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
		t.Fatalf("architect: %t %v", ran, err)
	}
	report := lastComment(mem, 5)
	for _, c := range mem.Comments[5] { // the round's report, not the record of the parent branch
		if strings.Contains(c, designedReport) {
			report = c
		}
	}
	return mem, svc, report, logs.String()
}

// AC-1, AC-2, AC-3, AC-4: a clean round with a 3-part split splits the ticket, starts the parts nothing
// blocks, records the others as waiting, and reports and logs the split once.
func TestEngineSplitsADesignedTicket(t *testing.T) {
	ctx := context.Background()
	mem, svc, report, logs := splitRound(t, "feature@10", project.AutonomyAuto, cleanDesign, threeParts(), nil)

	if got := statusOf(t, mem); got != "status/split" {
		t.Fatalf("status = %s, want status/split\n%s", got, report)
	}
	got := parts(t, mem)
	if len(got) != 3 {
		t.Fatalf("parts = %v, want 3", got)
	}
	a, b, c := got["A"].Number, got["B"].Number, got["C"].Number
	for title, p := range got {
		if !strings.Contains(p.Body, fmt.Sprintf(designLinkFormat, 5)) {
			t.Errorf("part %s misses the design link:\n%s", title, p.Body)
		}
	}
	// AC-1: the dependency of B's `After:` line.
	if blockers, _ := mem.ListBlockedBy(ctx, b); !slices.Contains(blockers, a) {
		t.Errorf("#%d (B) blocked by %v, want #%d (A)", b, blockers, a)
	}
	// AC-2: A and C start, B waits for A.
	for n, want := range map[int64]string{a: "status/in-progress", b: "status/todo", c: "status/in-progress"} {
		if s := statusOfIssue(t, mem, n); s != want {
			t.Errorf("part #%d is in %s, want %s", n, s, want)
		}
	}
	if want := []openedPart{{ticket: 5, part: a, engine: true}, {ticket: 5, part: c, engine: true}}; !slices.Equal(svc.opened, want) {
		t.Errorf("queued = %v, want %v", svc.opened, want)
	}
	// AC-3: the note lists each part, what started and what waits, then the steer line and the marker.
	marker := "<!-- ai-harness:auto-move event=split_approved from=architecture to=split entry="
	for _, want := range []string{
		"🤖 **Approved and split by the engine** (`autonomy: auto`, `event:split_approved`): from **Architecture** to **Split**",
		fmt.Sprintf("- #%d A ", a), fmt.Sprintf("- #%d B ", b), fmt.Sprintf("- #%d C ", c),
		"Started:", fmt.Sprintf("- #%d A: moved from **Todo** to **In Progress**", a),
		"Not started:", fmt.Sprintf("- #%d B: waits for #%d.", b, a),
		waitingMarker(b), steerLine, marker,
	} {
		if !strings.Contains(report, want) {
			t.Errorf("report misses %q:\n%s", want, report)
		}
	}
	if i, j := strings.Index(report, "Not started:"), strings.Index(report, steerLine); i > j {
		t.Errorf("the steer line comes before the parts:\n%s", report)
	}
	if j, k := strings.Index(report, steerLine), strings.Index(report, marker); j > k {
		t.Errorf("the marker comes before the steer line:\n%s", report)
	}
	if strings.Count(report, "ai-harness:auto-move") != 1 {
		t.Errorf("report has %d move markers, want 1:\n%s", strings.Count(report, "ai-harness:auto-move"), report)
	}
	// AC-4: one log entry for the split, with the issue, the parts and the event.
	if n := strings.Count(logs, `msg="ticket split by the engine" issue=5 parts=3 state=split event=split_approved`); n != 1 {
		t.Errorf("log has %d entries for the split, want 1:\n%s", n, logs)
	}
	// The architect's split section says who created the parts, and the log names the engine as the
	// one who started them.
	if want := "The engine created the parts: see its note below."; !strings.Contains(report, want) {
		t.Errorf("report misses %q:\n%s", want, report)
	}
	wantNot(t, report, "The parts are created on `/ai approve` in this state.")
	if n := strings.Count(logs, `msg="part started by the engine" issue=5`); n != 2 {
		t.Errorf("log has %d engine part starts, want 2:\n%s", n, logs)
	}
	wantNot(t, logs, "part started by command")
}

// AC-5, AC-6, AC-7, AC-11, AC-12, AC-13: what holds the engine's split creates no part and leaves the
// ticket in Architecture; the note (or the log) names the cause.
func TestEngineSplitHolds(t *testing.T) {
	var six []subticket
	for i := range 6 {
		six = append(six, archPart(fmt.Sprintf("P%d", i), "none", "FR-1, AC-1, AC-2"))
	}
	tests := map[string]struct {
		ref     string
		level   project.Autonomy
		design  string
		parts   []subticket
		prepare func(*forge.Memory, *Service)
		note    []string // "" note: no 🤖 line at all
		log     string
	}{
		"AC-5: six parts": {parts: six, note: []string{"Not moved on by the engine", "the split has 6 parts, more than the limit of 5"}},
		"AC-6: an open risk": {design: designOf("- The cache may go stale.", "- **FR-1** → TD-1", "- **O-1** One package.", "- **TD-1** Option **O-1**: one package."),
			note: []string{"Not moved on by the engine", "open risk or question: The cache may go stale."}},
		"AC-7: a Depends on line naming a pull request": {parts: threeParts("Depends on #900 — the pull request"),
			prepare: func(mem *forge.Memory, _ *Service) {
				mem.AddForkPullRequest(forge.PullRequest{Head: "x", Base: "main", Title: "a pull request"}, "fork/repo") // #900
			},
			note: []string{"Not split by the engine", "`Depends on` lines are wrong", "Depends on #900", "comment `/ai approve` again"}},
		"AC-11: paused during the round": {prepare: func(mem *forge.Memory, svc *Service) {
			svc.T = pauseOnWrite{Memory: mem}
		}, note: []string{"Not moved on by the engine", "the ticket is paused"}},
		"AC-12: repository standard": {level: project.AutonomyStandard},
		"AC-12: latest command guided": {prepare: func(mem *forge.Memory, _ *Service) {
			mem.AddComment(5, "dev", "/ai refine --autonomy guided")
			mem.AddComment(5, "ai-bot", autonomyRecord{level: project.AutonomyGuided, cmd: lastCommentID(t, mem, 5), on: 5}.marker())
		}},
		"AC-13: feature@9": {ref: "feature@9", log: "workflow `feature@9` has no `event:auto_approved` move out of **Architecture**"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ref, level, design, ps := tt.ref, tt.level, tt.design, tt.parts
			if ref == "" {
				ref = "feature@10"
			}
			if level == "" {
				level = project.AutonomyAuto
			}
			if design == "" {
				design = cleanDesign
			}
			if ps == nil {
				ps = threeParts()
			}
			mem, svc, report, logs := splitRound(t, ref, level, design, ps, tt.prepare)
			if got := parts(t, mem); len(got) != 0 {
				t.Errorf("parts = %v, want none", got)
			}
			if got := statusOf(t, mem); got != "status/architecture" {
				t.Errorf("status = %s, want status/architecture", got)
			}
			if len(svc.opened) != 0 || strings.Contains(report, "ai-harness:auto-move") {
				t.Errorf("a held split queued %v or left a marker:\n%s", svc.opened, report)
			}
			if len(tt.note) == 0 && strings.Contains(report, "🤖") {
				t.Errorf("report has an engine note:\n%s", report)
			}
			for _, want := range tt.note {
				if !strings.Contains(report, want) {
					t.Errorf("report misses %q:\n%s", want, report)
				}
			}
			if tt.log != "" && !strings.Contains(logs, tt.log) {
				t.Errorf("log misses %q:\n%s", tt.log, logs)
			}
		})
	}
}

// pauseOnWrite pauses the ticket once the round writes its description: a person's `/ai stop` that
// lands after the agent's run, before the end of the round.
type pauseOnWrite struct{ *forge.Memory }

func (f pauseOnWrite) EditIssueBody(ctx context.Context, number int64, body string) error {
	if err := f.Memory.EditIssueBody(ctx, number, body); err != nil {
		return err
	}
	return f.AddLabelsByHand(number, "ai-bot", labelPaused)
}

// keptBranchCatalog is autoCatalog with feature@10 keeping the parent branch of a split: a split ticket
// goes to review once its parts are done.
func keptBranchCatalog(t *testing.T) workflow.Catalog {
	t.Helper()
	var all []workflow.Workflow
	for _, w := range autoCatalog(t).All() {
		if w.Name == "feature" && w.Version == 10 {
			w.States = append(slices.Clone(w.States), workflow.State{ID: "in-review", Label: "status/in-review", Column: "In Review"})
			w.Transitions = slices.Clone(w.Transitions)
			for i, tr := range w.Transitions {
				if tr.From == "split" {
					w.Transitions[i].To = "in-review"
				}
			}
		}
		all = append(all, w)
	}
	cat, err := workflow.NewCatalog(all...)
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// AC-8, EC-4: a refused push of the parent branch creates nothing, and the note names the cause and
// `/ai approve`.
func TestEngineSplitStopsOnTheParentBranch(t *testing.T) {
	mem, _, report, _ := splitRound(t, "feature@10", project.AutonomyAuto, cleanDesign, threeParts(), func(mem *forge.Memory, svc *Service) {
		svc.States.Catalog = keptBranchCatalog(t)
		mem.BranchErr = errors.New("protected branch: push refused")
	})
	if got := parts(t, mem); len(got) != 0 || len(mem.Pulls) != 0 {
		t.Errorf("parts %v, pulls %v: nothing may be created", got, mem.Pulls)
	}
	if got := statusOf(t, mem); got != "status/architecture" {
		t.Errorf("status = %s, want status/architecture", got)
	}
	for _, want := range []string{"Not split by the engine", "push refused", "comment `/ai approve` again: it goes on where it stopped"} {
		if !strings.Contains(report, want) {
			t.Errorf("report misses %q:\n%s", want, report)
		}
	}
}

// failingPart refuses to create the part with the given title.
type failingPart struct {
	*forge.Memory
	title string
}

func (f failingPart) CreatePart(ctx context.Context, parent int64, title, body string, labels []string) (forge.Issue, error) {
	if title == f.title {
		return forge.Issue{}, errors.New("the platform is down")
	}
	return f.Memory.CreatePart(ctx, parent, title, body, labels)
}

// AC-9, EC-5, EC-7, EC-13, NFR-1: a part that cannot be created keeps the ticket in Architecture with the
// parts made so far; a second engine split or a person's `/ai approve` creates only the missing part
// and moves the ticket to Split once.
func TestEngineSplitResumesAfterAFailedPart(t *testing.T) {
	for _, again := range []string{"engine", "/ai approve"} {
		t.Run(again, func(t *testing.T) {
			ctx := context.Background()
			mem, svc, report, _ := splitRound(t, "feature@10", project.AutonomyAuto, cleanDesign, threeParts(), func(mem *forge.Memory, svc *Service) {
				svc.T = failingPart{Memory: mem, title: "B"}
			})
			if got := parts(t, mem); len(got) != 1 {
				t.Fatalf("parts = %v, want A only", got)
			}
			if got := statusOf(t, mem); got != "status/architecture" {
				t.Errorf("status = %s, want status/architecture", got)
			}
			for _, want := range []string{"The engine's split failed", "the platform is down", "comment `/ai approve`: it resumes the split where it stopped"} {
				if !strings.Contains(report, want) {
					t.Errorf("report misses %q:\n%s", want, report)
				}
			}
			svc.T = mem
			svc.opened = nil
			if again == "engine" {
				w, from, _ := svc.currentState(mustIssue(t, mem, 5))
				svc.autoSplit(ctx, 5, w, from, moveKey{entry: 99, round: 2}, nil)
			} else {
				command(t, mem, svc, "/ai approve")
			}
			if got := parts(t, mem); len(got) != 3 {
				t.Errorf("parts = %v, want exactly 3", got)
			}
			if got := statusOf(t, mem); got != "status/split" {
				t.Errorf("status = %s, want status/split", got)
			}
		})
	}
}

// AC-10, EC-7, EC-13: after the engine's split, a person's `/ai approve` creates nothing and lists the
// parts; a second run of the engine's split holds, as the ticket is no longer in Architecture.
func TestApproveAfterTheEngineSplit(t *testing.T) {
	ctx := context.Background()
	mem, svc, _, _ := splitRound(t, "feature@10", project.AutonomyAuto, cleanDesign, threeParts(), nil)
	before := parts(t, mem)
	if len(before) != 3 {
		t.Fatalf("parts = %v, want 3", before)
	}
	reply := command(t, mem, svc, "/ai approve")
	if got := parts(t, mem); len(got) != 3 {
		t.Errorf("parts = %v, want the same 3", got)
	}
	for title, p := range before {
		if !strings.Contains(reply, fmt.Sprintf("- #%d %s", p.Number, title)) {
			t.Errorf("reply misses part %s:\n%s", title, reply)
		}
	}
	w := mustWorkflow(t, svc, "feature@10")
	arch, _ := w.StateByID("architecture")
	note, split := svc.autoSplit(ctx, 5, w, arch, moveKey{entry: 1, round: 1}, nil)
	if split || !strings.Contains(note, "the ticket is no longer in **Architecture**") {
		t.Errorf("split %t, note:\n%s", split, note)
	}
	if got := parts(t, mem); len(got) != 3 || statusOf(t, mem) != "status/split" {
		t.Errorf("parts %v, status %s", got, statusOf(t, mem))
	}
}

// mustWorkflow is the workflow of the reference in the service's catalog.
func mustWorkflow(t *testing.T, svc *Service, ref string) workflow.Workflow {
	t.Helper()
	r, err := workflow.ParseRef(ref)
	if err != nil {
		t.Fatal(err)
	}
	w, ok := svc.States.Catalog.Get(r)
	if !ok {
		t.Fatalf("no workflow %s", ref)
	}
	return w
}

// refusingBlocker refuses every dependency on the given blocker.
type refusingBlocker struct {
	*forge.Memory
	blocker int64
}

func (f refusingBlocker) AddBlockedBy(ctx context.Context, number, blocker int64) error {
	if blocker == f.blocker {
		return errors.New("the platform refused the dependency")
	}
	return f.Memory.AddBlockedBy(ctx, number, blocker)
}

// AC-14, EC-10: a refused `Depends on` dependency of a part lets the split stand, starts no part, and
// the note names the dependency not recorded.
func TestEngineSplitWithARefusedDependency(t *testing.T) {
	mem, svc, report, _ := splitRound(t, "feature@10", project.AutonomyAuto, cleanDesign, threeParts("Depends on #6 — the API"), func(mem *forge.Memory, svc *Service) {
		mem.AddIssue(6, true)
		svc.T = refusingBlocker{Memory: mem, blocker: 6}
	})
	if got := statusOf(t, mem); got != "status/split" {
		t.Fatalf("status = %s, want status/split\n%s", got, report)
	}
	got := parts(t, mem)
	for title, p := range got {
		if s := statusOfIssue(t, mem, p.Number); s != "status/todo" {
			t.Errorf("part %s is in %s, want status/todo", title, s)
		}
	}
	if len(svc.opened) != 0 {
		t.Errorf("queued = %v, want nothing", svc.opened)
	}
	want := fmt.Sprintf("These dependencies of the `Depends on` lines were not recorded (see the log): #%d on #6. No part is started", got["B"].Number)
	if !strings.Contains(report, want) {
		t.Errorf("report misses %q:\n%s", want, report)
	}
}

// AC-15, EC-11: a job with less time left than the implementer's timeout starts the parts' moves, but
// no implementer in this job, and the note says so.
func TestEngineSplitShortOnTime(t *testing.T) {
	now := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	mem, svc, report, _ := splitRound(t, "feature@10", project.AutonomyAuto, cleanDesign, threeParts(), func(_ *forge.Memory, svc *Service) {
		svc.Now = func() time.Time { return now }
		svc.Deadline = now.Add(10 * time.Minute)
	})
	if got := statusOf(t, mem); got != "status/split" {
		t.Fatalf("status = %s, want status/split\n%s", got, report)
	}
	if want := "The `implementer` agent did not start in this job"; !strings.Contains(report, want) {
		t.Errorf("report misses %q:\n%s", want, report)
	}
	// The split ticket has no agent in Split: the note sends the reader to the parts, not to `/ai
	// retry` here, which is refused.
	if want := "Comment `/ai retry` on a part to start it there"; !strings.Contains(report, want) {
		t.Errorf("report misses %q:\n%s", want, report)
	}
	wantNot(t, report, "Comment `/ai retry` to start it.")
	if reply := command(t, mem, svc, "/ai retry"); !strings.Contains(reply, "nothing to retry") {
		t.Errorf("/ai retry on the split ticket: %s, want it refused", reply)
	}
	// The started part's run stays queued as the engine's, and its start gate comments on the part.
	a := parts(t, mem)["A"].Number
	if !slices.ContainsFunc(svc.opened, func(o openedPart) bool { return o.part == a && o.engine }) {
		t.Fatalf("queued = %+v, want the engine's run of #%d", svc.opened, a)
	}
	if err := svc.RunOpened(context.Background()); err != nil {
		t.Fatal(err)
	}
	note := lastComment(mem, a)
	if want := "The `implementer` agent did not start in this job"; !strings.Contains(note, want) || !strings.Contains(note, "/ai retry") {
		t.Errorf("part #%d's note = %q, want %q and `/ai retry`", a, note, want)
	}
	if reply := commandOn(t, mem, svc, a, "/ai retry"); strings.Contains(reply, "nothing to retry") {
		t.Errorf("/ai retry on the part: %s, want it accepted", reply)
	}
}

// AC-16, FR-8: on feature@11, a clean refiner round with a `required` verdict and a refiner's split
// moves the ticket to Architecture, creates no part, and leaves the split as it is.
func TestRefinerSplitGoesToTheArchitect(t *testing.T) {
	report := requiredRefinement + ticket("v1") + "\n\nSUBTICKET: Part 1\n" + ticket("p") + "\nAfter: none"
	runner := &scriptRunner{replies: []agent.Result{{Text: report}}}
	mem, svc := autoSetup(t, runner, "feature@11", "status/refinement", originalRequest, project.AutonomyAuto)
	if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
		t.Fatalf("refiner: %t %v", ran, err)
	}
	split := currentSplit(body(t, mem, 5))
	if got := statusOf(t, mem); got != "status/architecture" {
		t.Errorf("status = %s, want status/architecture\n%s", got, lastComment(mem, 5))
	}
	if got := parts(t, mem); len(got) != 0 {
		t.Errorf("parts = %v, want none", got)
	}
	if len(split) != 1 || split[0].Title != "Part 1" {
		t.Errorf("split = %+v, want Part 1 kept", split)
	}
	if !strings.Contains(lastComment(mem, 5), designMoveLine) {
		t.Errorf("report misses the move:\n%s", lastComment(mem, 5))
	}
}
