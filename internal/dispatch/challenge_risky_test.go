package dispatch

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// riskySetup is verdictSetup with a challenger in the catalog and refinement.challenge set to mode.
func riskySetup(t *testing.T, runner agent.Runner, mode project.ChallengeMode, version int, body string) (*forge.Memory, *Service) {
	t.Helper()
	mem, svc := verdictSetup(t, runner, version, body)
	cfg, err := agent.Load(fsys(map[string]string{
		"agents/refiner.yaml":    "name: refiner\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, refine: true }\n",
		"agents/challenger.yaml": "name: challenger\nprompt: p.md\ntools: { allow: [Read] }\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents = cfg
	svc.Dir = t.TempDir()
	svc.States.Project.Refinement.Challenge = mode
	return mem, svc
}

// splitRefinerReport is a refiner's report with the given DESIGN: line (none when empty) that proposes
// a split in two parts.
func splitRefinerReport(design string) agent.Result {
	r := refinerReport(design, "v2")
	r.Text += "\n\nSUBTICKET: Export\n" + ticket("p1") + "\n\nAfter: none\n\nSUBTICKET: Import\n" + ticket("p2") + "\n\nAfter: Export"
	return r
}

func costing(r agent.Result, cost float64) agent.Result {
	r.CostUSD = cost
	return r
}

// TestRiskyChallenge holds #334: under refinement.challenge: risky, a round is challenged only when the
// refiner's verdict for the round is required or the written description holds a split; otherwise the
// report says why the challenge was skipped, with the refiner's footer and the skipped marker only.
// The budget's reason wins, and on and off keep their meaning.
func TestRiskyChallenge(t *testing.T) {
	const (
		notNeeded           = "not needed — a local change in one package"
		required            = "required — it adds a port"
		skipNoVerdictPrefix = "🔎 The challenge was skipped: the workflow version `feature@8` asks for no design verdict and the ticket proposes no split."
		skipNotNeeded       = "🔎 The challenge was skipped: the design verdict is `not needed` and the ticket proposes no split."
	)
	budget := func(v float64) *float64 { return &v }
	tests := []struct {
		name    string
		mode    project.ChallengeMode
		version int
		body    string
		budget  *float64
		refiner agent.Result
		// challenged: the challenger runs once; otherwise it never runs.
		challenged bool
		outcome    string // the marker's outcome; "" for none
		report     []string
		absent     []string
	}{
		{
			name: "AC-4 AC-5 AC-6 AC-7 not needed and no split: skipped", mode: project.ChallengeRisky, version: 9,
			body: originalRequest, refiner: refinerReport(notNeeded, "v2"),
			outcome: ChallengeSkipped, report: []string{skipNotNeeded},
		},
		{
			name: "AC-8 required and no split: challenged", mode: project.ChallengeRisky, version: 9,
			body: originalRequest, refiner: refinerReport(required, "v2"),
			challenged: true, outcome: ChallengeDone,
		},
		{
			name: "AC-9 not needed with a split: challenged", mode: project.ChallengeRisky, version: 9,
			body: originalRequest, refiner: splitRefinerReport(notNeeded),
			challenged: true, outcome: ChallengeDone,
		},
		{
			name: "AC-10 EC-3 a kept architect split and no parts in the report: challenged", mode: project.ChallengeRisky, version: 9,
			body: verdictTicketBody(notNeededLine, authorArchitect, false), refiner: refinerReport(notNeeded, "v2"),
			challenged: true, outcome: ChallengeDone,
		},
		{
			name: "AC-11 EC-4 a kept architect split and parts in the report: challenged", mode: project.ChallengeRisky, version: 9,
			body: verdictTicketBody(notNeededLine, authorArchitect, false), refiner: splitRefinerReport(notNeeded),
			challenged: true, outcome: ChallengeDone, report: []string{"what this refinement proposed (2 parts) was dropped"},
		},
		{
			name: "AC-12 EC-1 feature@8 and no split: skipped for the missing verdict", mode: project.ChallengeRisky, version: 8,
			body: originalRequest, refiner: refinerReport("", "v2"),
			outcome: ChallengeSkipped, report: []string{skipNoVerdictPrefix},
		},
		{
			name: "AC-13 EC-1 feature@8 with a split: challenged", mode: project.ChallengeRisky, version: 8,
			body: originalRequest, refiner: splitRefinerReport(""),
			challenged: true, outcome: ChallengeDone,
		},
		{
			name: "AC-14 EC-2 a person's required in the description does not count", mode: project.ChallengeRisky, version: 9,
			body: verdictTicketBody(requiredLine, "", false), refiner: refinerReport(notNeeded, "v2"),
			outcome: ChallengeSkipped, report: []string{skipNotNeeded},
		},
		{
			name: "AC-15 EC-2 a deleted verdict block, and the report's required counts", mode: project.ChallengeRisky, version: 9,
			body: verdictTicketBody("", "", false), refiner: refinerReport(required, "v2"),
			challenged: true, outcome: ChallengeDone,
		},
		{
			name: "AC-16 EC-5 a refiner split of an earlier round that this round drops: skipped", mode: project.ChallengeRisky, version: 9,
			body: verdictTicketBody(notNeededLine, authorRefiner, false), refiner: refinerReport(notNeeded, "v2"),
			outcome: ChallengeSkipped, report: []string{skipNotNeeded},
		},
		{
			name: "AC-18 EC-7 not risky and no budget left: the budget's reason", mode: project.ChallengeRisky, version: 9, budget: budget(1),
			body: originalRequest, refiner: costing(refinerReport(notNeeded, "v2"), 1),
			outcome: ChallengeSkipped, report: []string{"🔎 The challenge was skipped: the agents have spent about $1.00 on this ticket, and its budget is $1.00."},
			absent: []string{"proposes no split", "Ticket budget reached"},
		},
		{
			name: "AC-19 EC-7 risky and no budget left: the budget's reason", mode: project.ChallengeRisky, version: 9, budget: budget(1),
			body: originalRequest, refiner: costing(refinerReport(required, "v2"), 1),
			outcome: ChallengeSkipped, report: []string{"🔎 The challenge was skipped: the agents have spent about $1.00 on this ticket, and its budget is $1.00."},
			absent: []string{"Ticket budget reached"},
		},
		{
			name: "AC-20 on: not needed and no split is challenged", mode: project.ChallengeOn, version: 9,
			body: originalRequest, refiner: refinerReport(notNeeded, "v2"),
			challenged: true, outcome: ChallengeDone,
		},
		{
			name: "AC-21 off: a risky round is not challenged", mode: project.ChallengeOff, version: 9,
			body: originalRequest, refiner: refinerReport(required, "v2"),
			absent: []string{"challenge"},
		},
		{
			name: "AC-21 no key: a risky round is not challenged", mode: "", version: 9,
			body: originalRequest, refiner: refinerReport(required, "v2"),
			absent: []string{"challenge"},
		},
		{
			name: "AC-26 EC-10 a question: no challenge decision", mode: project.ChallengeRisky, version: 9,
			body: originalRequest, refiner: agent.Result{Text: "NEEDS_INPUT: commas or semicolons?"},
			report: []string{questionMarker}, absent: []string{"challenge"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &roleRunner{replies: map[string][]agent.Result{"refiner": {tt.refiner}, "challenger": {noFindings}}}
			mem, svc := riskySetup(t, runner, tt.mode, tt.version, tt.body)
			var log bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&log, nil))
			svc.States.Project.TicketBudgetUSD = tt.budget
			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			report := lastComment(mem, 5)
			want := 0
			if tt.challenged {
				want = 1
			}
			if n := runner.count("challenger"); n != want {
				t.Errorf("the challenger ran %d times, want %d", n, want)
			}
			if n := runner.count("refiner"); n != 1 {
				t.Errorf("the refiner ran %d times, want 1", n)
			}
			c, ok := ParseChallenge(report)
			if tt.outcome == "" && ok || tt.outcome != "" && c.Outcome != tt.outcome {
				t.Errorf("challenge marker = %+v, %t; want outcome %q", c, ok, tt.outcome)
			}
			for _, w := range tt.report {
				if !strings.Contains(report, w) {
					t.Errorf("report misses %q:\n%s", w, report)
				}
			}
			for _, w := range tt.absent {
				if strings.Contains(report, w) {
					t.Errorf("report holds %q:\n%s", w, report)
				}
			}
			if is, _ := mem.GetIssue(ctx, 5); is.HasLabel("ai/failed") {
				t.Errorf("AC-23 NFR-4: no ai/failed: %v", is.Labels)
			}
			if tt.outcome != ChallengeSkipped {
				return
			}
			// AC-6 AC-7 AC-22 FR-10 NFR-1: the refiner's footer and record only, the skipped marker with
			// no count, and nothing the digest reads as a challenger run, a failed run or a challenge.
			if c != (ChallengeInfo{Outcome: ChallengeSkipped}) || c.Challenged() {
				t.Errorf("AC-7: marker = %+v", c)
			}
			if strings.Contains(report, "<sub>challenger") || strings.Count(report, "<sub>refiner") != 1 {
				t.Errorf("AC-6: the refiner's footer only:\n%s", report)
			}
			runs, err := usage.ReadAll(report)
			if err != nil || len(runs) != 1 || runs[0].Agent != "refiner" || runs[0].Failed {
				t.Errorf("AC-22: runs = %+v, %v; want the refiner's, not failed", runs, err)
			}
			if usage.Failure(report) {
				t.Errorf("NFR-4: the report reads as a failed run:\n%s", report)
			}
			// AC-24 NFR-3: logged at Info with the issue, the agent and the reason.
			if !strings.Contains(log.String(), `level=INFO msg="challenge skipped" issue=5 agent=challenger reason=`) {
				t.Errorf("AC-24: log misses the skip:\n%s", log.String())
			}
		})
	}
}

// TestRiskyChallengeAndFix: a round that risky skipped leaves `/ai fix` answered with challenged=no
// (AC-25, EC-11), and a round `/ai fix` started is never challenged, risky or not, and has no
// challenge status or marker (AC-17, FR-8, EC-6).
func TestRiskyChallengeAndFix(t *testing.T) {
	ctx := context.Background()
	runner := &roleRunner{replies: map[string][]agent.Result{
		"refiner":    {refinerReport("not needed — small", "v2"), refinerReport("required — it adds a port", "v3")},
		"challenger": {noFindings},
	}}
	mem, svc := riskySetup(t, runner, project.ChallengeRisky, 9, originalRequest)
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if c, ok := ParseChallenge(lastComment(mem, 5)); !ok || c.Outcome != ChallengeSkipped {
		t.Fatalf("the first round is skipped: %+v, %t", c, ok)
	}
	ack := command(t, mem, svc, "/ai fix use semicolons")
	if challenged, ok := ParseFixAck(ack); !ok || challenged {
		t.Errorf("AC-25: the fix answer says challenged=no: %t, %t\n%s", challenged, ok, ack)
	}
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("fix round: RunState = %t, %v", ran, err)
	}
	report := lastComment(mem, 5)
	if n := runner.count("challenger"); n != 0 {
		t.Errorf("AC-17: the challenger ran %d times", n)
	}
	if !strings.Contains(report, "required") || strings.Contains(report, "ai-harness:challenge") || strings.Contains(report, "🔎") {
		t.Errorf("AC-17: a fix round's report has no challenge status or marker:\n%s", report)
	}
}
