package dispatch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// The runs the engine-made moves chain in one job (#438): the queue RunOpened drains, the time gate
// before each queued run, the budget, a refused move, the reproduction's delivery and the approvals.

const implementerReply = "COMMIT: feat: export the board (#5)\n\nAdds the export."

// ranAgents names the agents a scriptRunner ran, in order.
func ranAgents(r *scriptRunner) []string {
	out := make([]string, len(r.agents))
	for i, a := range r.agents {
		out[i] = a.Name
	}
	return out
}

// claims counts the bot's comments on issue n that claim a run of the agent.
func claims(mem *forge.Memory, n int64, agentName string) int {
	count := 0
	for _, c := range mem.Comments[n] {
		if strings.Contains(c, fmt.Sprintf("%sagent=%s entry=", nextactions.RunTagPrefix, agentName)) {
			count++
		}
	}
	return count
}

// FR-18, AC-8: RunOpened drains its queue in passes: the refiner's round, queued, moves the ticket on
// and queues the implementer, which runs in a later pass of the same job.
func TestEngineQueuedRunStartsInTheJob(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: cleanRefinement + ticket("v1")}, {Text: implementerReply}}}
	mem, svc := autoSetup(t, runner, "feature@10", "status/refinement", originalRequest, project.AutonomyAuto)
	svc.queue(openedPart{ticket: 5, part: 5})

	if err := svc.RunOpened(ctx); err != nil {
		t.Logf("RunOpened: %v", err) // the implementer's run itself is not what this test checks
	}

	if got := ranAgents(runner); len(got) < 2 || !slices.Equal(got[:2], []string{"refiner", "implementer"}) {
		t.Errorf("agents run = %v, want the refiner then the implementer", got)
	}
	if len(svc.opened) != 0 {
		t.Errorf("queue left = %v", svc.opened)
	}
	if got := statusOf(t, mem); got == "status/refinement" || got == "status/todo" {
		t.Errorf("status = %s: the ticket did not move on", got)
	}
}

// FR-19, EC-15: the gate runs again before each queued engine run: a run whose job has no longer its
// agent's time is not claimed, and its ticket gets the not-started note.
func TestStartGateHoldsAQueuedRunShortOnTime(t *testing.T) {
	ctx := context.Background()
	clock := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	runner := &scriptRunner{replies: []agent.Result{{Text: cleanRefinement + ticket("v1")}, {Text: implementerReply}}}
	mem, svc := autoSetup(t, runner, "feature@10", "status/refinement", originalRequest, project.AutonomyAuto)
	svc.Now = func() time.Time { return clock }
	svc.Deadline = clock.Add(40 * time.Minute)
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("refiner: %t %v", ran, err)
	}
	if len(svc.opened) != 1 || !svc.opened[0].engine {
		t.Fatalf("queue = %v, want the implementer queued", svc.opened)
	}
	clock = clock.Add(15 * time.Minute) // another run of the job took the time

	if err := svc.RunOpened(ctx); err != nil {
		t.Fatal(err)
	}

	if got := ranAgents(runner); !slices.Equal(got, []string{"refiner"}) {
		t.Errorf("agents run = %v, want the refiner only", got)
	}
	if n := claims(mem, 5, "implementer"); n != 0 {
		t.Errorf("the implementer's run was claimed %d times", n)
	}
	note := lastComment(mem, 5)
	for _, want := range []string{"The `implementer` agent did not start in this job", "Comment `/ai retry` to start it"} {
		if !strings.Contains(note, want) {
			t.Errorf("note misses %q:\n%s", want, note)
		}
	}
}

// otherJob is a second job's Service on the same repository, with its own runner and no deadline.
func otherJob(svc *Service, runner agent.Runner) *Service {
	return &Service{T: svc.T, Agents: svc.Agents, Runner: runner, Bot: svc.Bot, Repo: svc.Repo, Dir: svc.Dir, RunURL: svc.RunURL,
		Log: svc.Log, States: svc.States, AllowedUsers: svc.AllowedUsers}
}

// AC-41, FR-19, EC-15: on a forge that starts a job for the bot's label change, a job short on time
// leaves the agent to that job: the agent runs once, there.
func TestShortJobLeavesTheRunToTheLabelJob(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	first := &scriptRunner{replies: []agent.Result{{Text: cleanRefinement + ticket("v1")}}}
	mem, svc := autoSetup(t, first, "feature@10", "status/refinement", originalRequest, project.AutonomyAuto)
	svc.Now = func() time.Time { return now }
	svc.Deadline, svc.LabelJobs = now.Add(10*time.Minute), true
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("refiner: %t %v", ran, err)
	}
	if err := svc.RunOpened(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lastComment(mem, 5), "The job that this label change starts runs it") {
		t.Errorf("report:\n%s", lastComment(mem, 5))
	}

	second := &scriptRunner{replies: []agent.Result{{Text: implementerReply}}}
	label := otherJob(svc, second)
	if _, err := label.RunState(ctx, 5); err != nil {
		t.Logf("label job: %v", err)
	}
	// The first job's dispatch ends after it: nothing left to run there.
	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Logf("first job again: %v", err)
	}

	if got := ranAgents(first); !slices.Equal(got, []string{"refiner"}) {
		t.Errorf("first job ran %v, want the refiner only", got)
	}
	if got := ranAgents(second); len(got) == 0 || got[0] != "implementer" {
		t.Errorf("label job ran %v, want the implementer", got)
	}
	if n := claims(mem, 5, "implementer"); n != 1 {
		t.Errorf("the implementer's run was claimed %d times, want once", n)
	}
}

// AC-27, EC-13: an engine-queued run on a ticket whose budget is reached stops on the budget.
func TestEngineQueuedRunStopsOnTheBudget(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: cleanRefinement + ticket("v1"), CostUSD: 2}, {Text: implementerReply}}}
	mem, svc := autoSetup(t, runner, "feature@10", "status/refinement", originalRequest, project.AutonomyAuto)
	budget := 1.0
	svc.States.Project.TicketBudgetUSD = &budget
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("refiner: %t %v", ran, err)
	}
	if err := svc.RunOpened(ctx); err != nil {
		t.Fatal(err)
	}
	if got := ranAgents(runner); !slices.Equal(got, []string{"refiner"}) {
		t.Errorf("agents run = %v, want the refiner only", got)
	}
	if got := lastComment(mem, 5); !strings.Contains(got, "Ticket budget reached") || !strings.Contains(got, "the `implementer` agent did not start") {
		t.Errorf("last comment:\n%s", got)
	}
}

// refusingForge refuses to add one label, as a platform that rejects a status change.
type refusingForge struct {
	*forge.Memory
	label string
}

func (f refusingForge) AddIssueLabels(ctx context.Context, number int64, labels []string) error {
	if slices.Contains(labels, f.label) {
		return errors.New("the platform refused the label")
	}
	return f.Memory.AddIssueLabels(ctx, number, labels)
}

// AC-22, EC-6: a refused engine-made move leaves the ticket where it is, and the report names the
// failed move and the command that makes it.
func TestRefusedEngineMove(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: cleanRefinement + ticket("v1")}}}
	mem, svc := autoSetup(t, runner, "feature@10", "status/refinement", originalRequest, project.AutonomyAuto)
	svc.T = refusingForge{Memory: mem, label: "status/todo"}
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("refiner: %t %v", ran, err)
	}
	if got := statusOf(t, mem); got != "status/refinement" {
		t.Errorf("status = %s, want status/refinement", got)
	}
	report := lastComment(mem, 5)
	for _, want := range []string{"The engine's move out of Refinement failed", "the platform refused the label", "Comment `/ai approve` to make the move"} {
		if !strings.Contains(report, want) {
			t.Errorf("report misses %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, "ai-harness:auto-move") || len(svc.opened) != 0 {
		t.Errorf("a failed move left a marker or a queued run:\n%s\n%v", report, svc.opened)
	}
}

// bugV2 is bugV1 and bug@2: bug@1 plus Confirm → Fix by `event:auto_approved`.
func bugV2(t *testing.T) workflow.Catalog {
	t.Helper()
	v1, _ := bugV1(t).Get(workflow.Ref{Name: "bug", Version: 1})
	v2 := v1
	v2.Version = 2
	v2.Transitions = slices.Clone(v1.Transitions)
	for i, tr := range v2.Transitions {
		if tr.From == "confirm" && tr.To == "in-progress" {
			v2.Transitions[i].By = []string{"human", workflow.EventActor(workflow.EventAutoApproved)}
		}
	}
	cat, err := workflow.NewCatalog(v1, v2)
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// AC-12, FR-14, FR-18: under `auto`, the delivery of a reproduction on bug@2 moves the bug from Confirm
// to Fix, and the implementer runs in the same job.
func TestReproductionDeliveryMovesBug2ToFix(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "COMMIT: test: reproduce the double count (#10)\n\nAdds TestBug, which counts one event twice.\nTEST: fails go test ./counter -run TestBug"},
		{Text: "COMMIT: fix: count each event once (#10)\n\nTestBug passes now."},
	}}
	work := &fakeWork{changed: [][]string{{"counter/counter_test.go"}}}
	mem, svc, _ := bugSetup(t, runner, work)
	svc.States.Catalog = bugV2(t)
	svc.States.Project.Autonomy = project.AutonomyAuto
	if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: "workflow/bug@2"}); err != nil {
		t.Fatal(err)
	}
	mem.AddIssue(10, true, "workflow/bug@2", "status/reproduce")

	if ran, err := svc.RunState(ctx, 10); err != nil || !ran {
		t.Fatalf("reproducer: %t %v", ran, err)
	}
	if got := status(mem, 10); got != "status/in-progress" {
		t.Fatalf("status = %s, want status/in-progress (Fix)", got)
	}
	report := lastComment(mem, 10)
	for _, want := range []string{"from **Confirm** to **Fix**", "ai-harness:auto-move event=auto_approved from=confirm to=in-progress"} {
		if !strings.Contains(report, want) {
			t.Errorf("report misses %q:\n%s", want, report)
		}
	}
	if len(svc.opened) != 1 || !svc.opened[0].engine || svc.opened[0].part != 10 {
		t.Fatalf("queue = %v, want the implementer of #10 queued", svc.opened)
	}
	if err := svc.RunOpened(ctx); err != nil {
		t.Fatal(err)
	}
	if got := ranAgents(runner); !slices.Equal(got, []string{"reproducer", "implementer"}) {
		t.Errorf("agents run = %v", got)
	}
	if got := status(mem, 10); got != "status/in-review" {
		t.Errorf("status = %s, want status/in-review", got)
	}
}

// AC-10, FR-12, EC-12: under `auto`, a person's approval of a split starts the parts nothing blocks, as
// `--start` does, and queues them as the engine's runs; below `auto`, nothing starts.
func TestSplitApprovalStartsPartsUnderAuto(t *testing.T) {
	for _, level := range []project.Autonomy{project.AutonomyAuto, project.AutonomyStandard} {
		t.Run(string(level), func(t *testing.T) {
			ctx := context.Background()
			mem, svc, _ := approveStartSetup(t, "feature@6", "architecture", "")
			svc.States.Project.Autonomy = level
			body := refinedBody(refinement{Ticket: ticket("parent"), Subtickets: orderedParts(map[string]string{"A": "none", "B": "none", "C": "A"}, "A", "B", "C")}, originalRequest)
			if err := mem.EditIssueBody(ctx, 5, insertDesign(body, renderDesign(designDoc("v1", twoOptions, noDecisions, uncovered)))); err != nil {
				t.Fatal(err)
			}

			reply := command(t, mem, svc, "/ai approve")

			got := parts(t, mem)
			auto := level == project.AutonomyAuto
			for title, started := range map[string]bool{"A": auto, "B": auto, "C": false} {
				want := "status/todo"
				if started {
					want = "status/in-progress"
				}
				if s := statusOfIssue(t, mem, got[title].Number); s != want {
					t.Errorf("part %s is in %s, want %s", title, s, want)
				}
			}
			if !auto {
				if len(svc.opened) != 0 || strings.Contains(reply, "Parts started by the engine") {
					t.Errorf("parts started below auto:\n%s\n%v", reply, svc.opened)
				}
				return
			}
			a, b, c := got["A"].Number, got["B"].Number, got["C"].Number
			if want := []openedPart{{ticket: 5, part: a, engine: true}, {ticket: 5, part: b, engine: true}}; !slices.Equal(svc.opened, want) {
				t.Errorf("queued = %v, want %v", svc.opened, want)
			}
			for _, w := range []string{"Parts started by the engine", "`/ai stop`", fmt.Sprintf("- #%d C: waits for #%d.", c, a)} {
				if !strings.Contains(reply, w) {
					t.Errorf("reply misses %q:\n%s", w, reply)
				}
			}
		})
	}
}

// EC-12: the engine's start of a part that an open issue blocks holds it in Todo, and the note names
// the blocker.
func TestAutoStartHoldsABlockedPart(t *testing.T) {
	ctx := context.Background()
	mem, svc := autoSetup(t, nil, "feature@10", "status/split", originalRequest, project.AutonomyAuto)
	labels := []string{"workflow/feature@10", "status/todo"}
	first, err := mem.CreatePart(ctx, 5, "A", "part A", labels)
	if err != nil {
		t.Fatal(err)
	}
	second, err := mem.CreatePart(ctx, 5, "B", "part B", labels)
	if err != nil {
		t.Fatal(err)
	}
	if err := mem.AddBlockedBy(ctx, second.Number, first.Number); err != nil {
		t.Fatal(err)
	}
	w, todo, _ := svc.currentState(mustIssue(t, mem, second.Number))

	res, ok := svc.autoStart(ctx, second.Number, w, todo, moveKey{entry: 1})

	if !ok || res.moved || !strings.Contains(res.held, fmt.Sprintf("waits for #%d", first.Number)) {
		t.Fatalf("result = %+v, want held by #%d", res, first.Number)
	}
	if s := statusOfIssue(t, mem, second.Number); s != "status/todo" {
		t.Errorf("part B is in %s, want status/todo", s)
	}
	if note := svc.autoNote(ctx, second.Number, w, []autoResult{res}); !strings.Contains(note, fmt.Sprintf("#%d", first.Number)) || !strings.Contains(note, "Comment `/ai start`") {
		t.Errorf("note:\n%s", note)
	}
}

// FR-17, NFR-3: the note of an engine-made move goes in the tail of a challenged round's report,
// which fitReport never cuts, so the note and its marker stay even when the report is cut to fit.
func TestChallengedReportKeepsTheMoveNote(t *testing.T) {
	var findings []*challengeFinding
	for i := 1; i <= 5; i++ {
		findings = append(findings, &challengeFinding{N: i, Kind: kindAmend, Status: findingApplied,
			Failure: strings.Repeat("a long failure ", 400), Proposed: strings.Repeat("a long proposal ", 400)})
	}
	cr := &challengeRound{Outcome: ChallengeDone, Ran: true, Findings: findings}
	marker := fmt.Sprintf(autoMoveFormat, workflow.EventAutoApproved, "refinement", "todo", 3, 1)
	note := "\n🤖 **Moved by the engine**\n" + marker + "\n"

	out := fitChallengedReport(cr, strings.Repeat("refined ", challengeReportLimit/4), "", note, "footer", "<!-- tag -->")

	if len(out) > challengeReportLimit {
		t.Errorf("report is %d bytes, over the limit %d", len(out), challengeReportLimit)
	}
	if !strings.Contains(out, marker) || !strings.Contains(out, "Moved by the engine") {
		t.Error("the move note or its marker was cut")
	}
	if !strings.HasSuffix(out, "footer\n\n<!-- tag -->") {
		t.Errorf("the closing and the run tag do not end the report:\n%s", out[max(0, len(out)-200):])
	}
}
