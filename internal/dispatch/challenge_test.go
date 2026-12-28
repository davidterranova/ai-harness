package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/claudeit"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// roleRunner scripts each agent's replies by its name, in order.
type roleRunner struct {
	replies map[string][]agent.Result
	runs    []agent.Request
	hook    func(name string, i int)
}

func (r *roleRunner) count(name string) int {
	n := 0
	for _, req := range r.runs {
		if req.Agent.Name == name {
			n++
		}
	}
	return n
}

func (r *roleRunner) tasks(name string) []string {
	var out []string
	for _, req := range r.runs {
		if req.Agent.Name == name {
			out = append(out, req.Task)
		}
	}
	return out
}

func (r *roleRunner) Run(_ context.Context, req agent.Request) (agent.Result, error) {
	name := req.Agent.Name
	i := r.count(name)
	r.runs = append(r.runs, req)
	if r.hook != nil {
		r.hook(name, i)
	}
	if i >= len(r.replies[name]) {
		return agent.Result{}, errors.New("unexpected run of " + name)
	}
	return r.replies[name][i], nil
}

// challengeSetup is refineSetup with a challenger in the catalog, refinement.challenge set to on, and
// the agent labels.
func challengeSetup(t *testing.T, runner agent.Runner, on bool) (*forge.Memory, *Service) {
	t.Helper()
	mem, svc := refineSetup(t, runner, &fakeWork{})
	cfg, err := agent.Load(fsys(map[string]string{
		"claude.yaml":            "auth: { mode: oauth_token }\nmodels: { default: claude-sonnet-5-5, strong: claude-opus-5-5 }\ndefaults: { model: default, max_turns: 5, timeout: 1m }\n",
		"agents/refiner.yaml":    "name: refiner\nprompt: p.md\nmodel: strong\neffort: high\ntools: { allow: [Read] }\ncan: { comment: true, refine: true }\n",
		"agents/challenger.yaml": "name: challenger\nprompt: p.md\nmodel: strong\neffort: high\ntools: { allow: [Read] }\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents = cfg
	svc.States.Project.Refinement.Challenge = project.ChallengeOff
	if on {
		svc.States.Project.Refinement.Challenge = project.ChallengeOn
	}
	svc.Dir = t.TempDir()
	for _, name := range []string{"ai/working", "ai/paused", "ai/failed", "ai/needs-input"} {
		if _, err := mem.EnsureLabel(context.Background(), forge.LabelSpec{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	return mem, svc
}

func reply(text string, cost float64) agent.Result {
	return agent.Result{Text: text, CostUSD: cost, Turns: 3}
}

// refined is a refiner's report of ticket(marker), with extra appended to the ticket.
func challengedReport(marker, findings, extra string) string {
	return "SUMMARY: refined " + marker + "\n\n" + findings + "TICKET:\n" + ticket(marker) + extra
}

// block is one finding of a challenger's report.
func block(n int, kind, part, ids, proposed string) string {
	p := ""
	if part != "" {
		p = "Part: " + part + "\n"
	}
	return fmt.Sprintf("F-%d %s\n%sIDs: %s\nFailure: internal/boardsync/board.go:12 drops closed cards (F-%d).\nProposed: %s\n\n", n, kind, p, ids, n, proposed)
}

var (
	firstReport  = reply(challengedReport("v1", "", ""), 0.5)
	noFindings   = reply("I read the code.\n\nFINDINGS: none", 0.25)
	amendAndCut  = reply(block(1, "amend", "", "EC-1", "- **EC-2** A board with only closed cards → the header only.")+block(2, "cut", "", "NFR-1", "DROP-NFR-1 the 2 s bound."), 0.25)
	amendApplied = reply(challengedReport("v2", "FINDINGS:\nF-1 applied\n\n", "\n- **EC-2** A board with only closed cards → the header only."), 0.5)
	splitReport  = reply(challengedReport("v1", "", "\n\nSUBTICKET: Export\n"+ticket("p1")+"\n\nAfter: none\n\nSUBTICKET: Import\n"+ticket("p2")+"\n\nAfter: Export"), 0.5)
	garbage      = reply("I looked around and all seems fine.", 0.1)
)

type roundResult struct {
	mem    *forge.Memory
	runner *roleRunner
	report string
	body   string
	log    string
	is     forge.Issue
}

func TestChallengeRound(t *testing.T) {
	budget := func(v float64) *float64 { return &v }
	tests := []struct {
		name    string
		off     bool
		budget  *float64
		replies map[string][]agent.Result
		// prep runs before the round and returns the runner's hook, if any.
		prep    func(t *testing.T, mem *forge.Memory, svc *Service, r *roleRunner) func(string, int)
		runs    map[string]int
		outcome string      // the marker's outcome; "" for none
		cause   usage.Cause // the cause in the challenger's record, when the challenge failed
		report  []string
		absent  []string
		check   func(t *testing.T, got roundResult)
	}{
		{
			name: "AC-1 off: only the refiner", off: true,
			replies: map[string][]agent.Result{"refiner": {firstReport}},
			runs:    map[string]int{"refiner": 1},
			absent:  []string{"challenge", "<sub>challenger"},
		},
		{
			name:    "AC-3 AC-7 AC-8 EC-5 AC-19 a new ticket is challenged, no finding",
			replies: map[string][]agent.Result{"refiner": {firstReport}, "challenger": {noFindings}},
			runs:    map[string]int{"refiner": 1, "challenger": 1},
			outcome: ChallengeDone,
			report:  []string{"refined this ticket", "found nothing to change", "<sub>refiner", "<sub>challenger"},
			absent:  []string{"For you to decide", "Changed after the challenge"},
			prep: func(t *testing.T, mem *forge.Memory, _ *Service, _ *roleRunner) func(string, int) {
				return func(name string, _ int) {
					if name != "challenger" {
						return
					}
					if b := body(t, mem, 5); !strings.Contains(b, "(v1)") {
						t.Errorf("AC-7: the description holds the refined ticket when the challenger starts:\n%s", b)
					}
					if is, _ := mem.GetIssue(context.Background(), 5); !is.HasLabel("ai/working") {
						t.Errorf("AC-8: ai/working during the challenge: %v", is.Labels)
					}
				}
			},
			check: func(t *testing.T, got roundResult) {
				if got.is.HasLabel("ai/working") {
					t.Errorf("ai/working is cleared with the report: %v", got.is.Labels)
				}
			},
		},
		{
			name:    "AC-6 EC-3 a question: no challenge",
			replies: map[string][]agent.Result{"refiner": {reply("NEEDS_INPUT: commas or semicolons?", 0.2)}},
			runs:    map[string]int{"refiner": 1},
			report:  []string{questionMarker, "commas or semicolons?"},
			absent:  []string{"<sub>challenger", "ai-harness:challenge"},
		},
		{
			name:    "AC-18 AC-20 AC-23 AC-37 an amend applied, a cut for the person",
			replies: map[string][]agent.Result{"refiner": {firstReport, amendApplied}, "challenger": {amendAndCut}},
			runs:    map[string]int{"refiner": 2, "challenger": 1},
			outcome: ChallengeDone,
			report:  []string{"**Changed after the challenge**", "**F-1** (EC-1)", "**For you to decide**", "**F-2** cut (NFR-1)", "DROP-NFR-1", "/ai fix", "1 amend, 1 cut, 0 escalate); 1 applied, 0 declined"},
			check: func(t *testing.T, got roundResult) {
				amend := got.runner.tasks("refiner")[1]
				if !strings.Contains(amend, "## Findings to apply") || !strings.Contains(amend, "the header only") || strings.Contains(amend, "DROP-NFR-1") || !strings.Contains(amend, "(v1)") {
					t.Errorf("AC-18: the amend task holds the amend finding only, on the written ticket:\n%s", amend)
				}
				if !strings.Contains(got.body, "(v2)") || !strings.Contains(got.body, "**EC-2**") || strings.Contains(got.body, "DROP-NFR-1") {
					t.Errorf("AC-20: the description holds the amended ticket, without the cut:\n%s", got.body)
				}
				if strings.Count(got.report, "<sub>refiner") != 1 || strings.Count(got.report, "<sub>challenger") != 1 {
					t.Errorf("AC-37: one footer per agent:\n%s", got.report)
				}
				if !strings.Contains(got.report, "~$1.00") || !strings.Contains(got.report, "~$0.25") {
					t.Errorf("the refiner's footer holds both its runs, the challenger's its own:\n%s", got.report)
				}
				if c, ok := ParseChallenge(got.report); !ok || c != (ChallengeInfo{Outcome: ChallengeDone, Amend: 1, Cut: 1, Applied: 1}) {
					t.Errorf("marker = %+v, %t", c, ok)
				}
			},
		},
		{
			name: "AC-36 EC-16 applied, declined and escalated",
			replies: map[string][]agent.Result{
				"refiner":    {firstReport, reply(challengedReport("v2", "FINDINGS:\nF-1 applied\nF-2 declined: the author asked for commas.\n\n", ""), 0.5)},
				"challenger": {reply(block(1, "amend", "", "FR-1", "APPLY-ME")+block(2, "amend", "", "A-1", "DECLINE-ME")+block(3, "escalate", "", "Out of scope", "ESCALATE-ME"), 0.3)},
			},
			runs:    map[string]int{"refiner": 2, "challenger": 1},
			outcome: ChallengeDone,
			report:  []string{"**Changed after the challenge**", "**F-1** (FR-1): APPLY-ME", "**For you to decide**", "**F-3** escalate (Out of scope)", "ESCALATE-ME", "**Declined**", "**F-2** amend (A-1): the author asked for commas."},
		},
		{
			name: "AC-15 seven findings: one more attempt",
			replies: map[string][]agent.Result{"refiner": {firstReport}, "challenger": {
				reply(strings.Repeat(block(1, "escalate", "", "FR-1", "x"), 7), 0.1), noFindings}},
			runs:    map[string]int{"refiner": 1, "challenger": 2},
			outcome: ChallengeDone,
			check: func(t *testing.T, got roundResult) {
				if retry := got.runner.tasks("challenger")[1]; !strings.Contains(retry, "at most 6") {
					t.Errorf("the retry names the problem:\n%s", retry)
				}
			},
		},
		{
			name: "AC-16 an unknown ID: one more attempt",
			replies: map[string][]agent.Result{"refiner": {firstReport}, "challenger": {
				reply(block(1, "amend", "", "FR-9", "x"), 0.1), noFindings}},
			runs:    map[string]int{"refiner": 1, "challenger": 2},
			outcome: ChallengeDone,
			check: func(t *testing.T, got roundResult) {
				if retry := got.runner.tasks("challenger")[1]; !strings.Contains(retry, "FR-9, which the ticket does not define") {
					t.Errorf("the retry names the ID:\n%s", retry)
				}
			},
		},
		{
			name: "AC-17 EC-14 a split: an ID without its part, one more attempt",
			replies: map[string][]agent.Result{"refiner": {splitReport}, "challenger": {
				reply(block(1, "escalate", "", "FR-1", "x"), 0.1), reply(block(1, "escalate", "Import", "FR-1", "IMPORT-FR1"), 0.1)}},
			runs:    map[string]int{"refiner": 1, "challenger": 2},
			outcome: ChallengeDone,
			report:  []string{"part “Import”: FR-1", "IMPORT-FR1"},
			check: func(t *testing.T, got roundResult) {
				if retry := got.runner.tasks("challenger")[1]; !strings.Contains(retry, "without a `Part:` line") {
					t.Errorf("the retry names the missing part:\n%s", retry)
				}
				if task := got.runner.tasks("challenger")[0]; !strings.Contains(task, "## Proposed split") || !strings.Contains(task, "(p2)") {
					t.Errorf("FR-11: the challenger reads the split:\n%s", task)
				}
			},
		},
		{
			name: "AC-21 an amend report that drops an ID: one more attempt",
			replies: map[string][]agent.Result{"refiner": {firstReport,
				reply(strings.Replace(amendApplied.Text, "- **EC-1**", "- EC", 1), 0.5), amendApplied}, "challenger": {amendAndCut}},
			runs:    map[string]int{"refiner": 3, "challenger": 1},
			outcome: ChallengeDone,
			check: func(t *testing.T, got roundResult) {
				if retry := got.runner.tasks("refiner")[2]; !strings.Contains(retry, "lost the IDs EC-1") {
					t.Errorf("the retry names the dropped ID:\n%s", retry)
				}
				if !strings.Contains(got.body, "(v2)") {
					t.Errorf("the retry's ticket is written:\n%s", got.body)
				}
			},
		},
		{
			name: "AC-22 EC-9 an amend report that drops an ID twice keeps the first version",
			replies: map[string][]agent.Result{"refiner": {firstReport,
				reply(strings.Replace(amendApplied.Text, "- **EC-1**", "- EC", 1), 0.5), reply(strings.Replace(amendApplied.Text, "- **EC-1**", "- EC", 1), 0.5)}, "challenger": {amendAndCut}},
			runs:    map[string]int{"refiner": 3, "challenger": 1},
			outcome: ChallengeDone,
			report:  []string{"**F-1** amend (EC-1)", "did not finish", "lost the IDs EC-1"},
			absent:  []string{"Changed after the challenge"},
			check: func(t *testing.T, got roundResult) {
				if !strings.Contains(got.body, "(v1)") {
					t.Errorf("the first version stands:\n%s", got.body)
				}
			},
		},
		{
			name: "AC-25 AC-26 EC-7 the budget is reached after the refiner", budget: budget(1),
			replies: map[string][]agent.Result{"refiner": {reply(firstReport.Text, 1)}},
			runs:    map[string]int{"refiner": 1},
			outcome: ChallengeSkipped,
			report:  []string{"challenge was skipped", "its budget is $1.00"},
			absent:  []string{"Ticket budget reached", "<sub>challenger"},
		},
		{
			name: "AC-27 EC-8 the budget is reached after the challenger", budget: budget(2),
			replies: map[string][]agent.Result{"refiner": {firstReport}, "challenger": {reply(amendAndCut.Text, 1.5)}},
			runs:    map[string]int{"refiner": 1, "challenger": 1},
			outcome: ChallengeDone,
			report:  []string{"**For you to decide**", "**F-1** amend (EC-1)", "the refiner did not run again", "its budget is $2.00"},
			absent:  []string{"Ticket budget reached"},
		},
		{
			name:    "AC-28 AC-29 EC-6 a challenger unusable twice",
			replies: map[string][]agent.Result{"refiner": {firstReport}, "challenger": {garbage, garbage}},
			runs:    map[string]int{"refiner": 1, "challenger": 2},
			outcome: ChallengeFailed,
			cause:   usage.CauseReport,
			report:  []string{"challenge did not run: its report was unusable twice", "<sub>challenger"},
			check: func(t *testing.T, got roundResult) {
				if !strings.Contains(got.body, "(v1)") {
					t.Errorf("the refined ticket stands:\n%s", got.body)
				}
			},
		},
		{
			name:    "EC-6 a challenger that fails",
			replies: map[string][]agent.Result{"refiner": {firstReport}},
			runs:    map[string]int{"refiner": 1, "challenger": 1},
			outcome: ChallengeFailed,
			cause:   usage.CauseOther,
			report:  []string{"challenge did not run: unexpected run of challenger"},
		},
		{
			name:    "AC-30 a challenger stopped by the job deadline",
			replies: map[string][]agent.Result{"refiner": {firstReport}},
			runs:    map[string]int{"refiner": 1},
			outcome: ChallengeFailed,
			cause:   usage.CauseJobDeadline,
			report:  []string{"challenge did not run: the job's time ran out"},
			prep: func(t *testing.T, _ *forge.Memory, svc *Service, _ *roleRunner) func(string, int) {
				clock := withJobDeadline(svc)
				return func(name string, _ int) {
					if name == "refiner" {
						clock.t = jobStart.Add(51 * time.Minute)
					}
				}
			},
		},
		{
			name:    "AC-31 EC-9 an amend run that asks",
			replies: map[string][]agent.Result{"refiner": {firstReport, reply("NEEDS_INPUT: which cards count as closed?", 0.2)}, "challenger": {amendAndCut}},
			runs:    map[string]int{"refiner": 2, "challenger": 1},
			outcome: ChallengeDone,
			report:  []string{"**F-1** amend (EC-1)", "asked a question instead of applying it", "> which cards count as closed?"},
			absent:  []string{questionMarker},
		},
		{
			name:    "AC-32 EC-9 an amend run that fails",
			replies: map[string][]agent.Result{"refiner": {firstReport}, "challenger": {amendAndCut}},
			runs:    map[string]int{"refiner": 2, "challenger": 1},
			outcome: ChallengeDone,
			report:  []string{"**F-1** amend (EC-1)", "did not finish: unexpected run of refiner"},
		},
		{
			name:    "AC-33 EC-10 an amend report silent on a finding twice",
			replies: map[string][]agent.Result{"refiner": {firstReport, reply(challengedReport("v2", "", ""), 0.5), reply(challengedReport("v2", "", ""), 0.5)}, "challenger": {amendAndCut}},
			runs:    map[string]int{"refiner": 3, "challenger": 1},
			outcome: ChallengeDone,
			report:  []string{"**F-1** amend (EC-1)", "neither applied nor declined"},
			check: func(t *testing.T, got roundResult) {
				if !strings.Contains(got.body, "(v2)") {
					t.Errorf("the amended ticket is written:\n%s", got.body)
				}
			},
		},
		{
			name:    "AC-34 EC-11 a description edited before the amend run",
			replies: map[string][]agent.Result{"refiner": {firstReport}, "challenger": {amendAndCut}},
			runs:    map[string]int{"refiner": 1, "challenger": 1},
			outcome: ChallengeDone,
			report:  []string{"**F-1** amend (EC-1)", "edited after the refinement"},
			prep: func(t *testing.T, mem *forge.Memory, _ *Service, _ *roleRunner) func(string, int) {
				return func(name string, _ int) {
					if name == "challenger" {
						_ = mem.EditIssueBody(context.Background(), 5, "A PERSON'S EDIT")
					}
				}
			},
			check: func(t *testing.T, got roundResult) {
				if got.body != "A PERSON'S EDIT\n" {
					t.Errorf("the person's edit stays:\n%s", got.body)
				}
			},
		},
		{
			name:    "a description edited during the amend run is kept",
			replies: map[string][]agent.Result{"refiner": {firstReport, amendApplied}, "challenger": {amendAndCut}},
			runs:    map[string]int{"refiner": 2, "challenger": 1},
			outcome: ChallengeDone,
			report:  []string{"**F-1** amend (EC-1)", "edited during the refiner's run"},
			absent:  []string{"Changed after the challenge"},
			prep: func(t *testing.T, mem *forge.Memory, _ *Service, _ *roleRunner) func(string, int) {
				return func(name string, i int) {
					if name == "refiner" && i == 1 {
						_ = mem.EditIssueBody(context.Background(), 5, "A PERSON'S EDIT")
					}
				}
			},
			check: func(t *testing.T, got roundResult) {
				if got.body != "A PERSON'S EDIT\n" {
					t.Errorf("the person's edit stays:\n%s", got.body)
				}
			},
		},
		{
			name: "FR-17 a challenger that asks: one more attempt",
			replies: map[string][]agent.Result{"refiner": {firstReport}, "challenger": {
				reply("NEEDS_INPUT: should closed cards count?", 0.1), noFindings}},
			runs:    map[string]int{"refiner": 1, "challenger": 2},
			outcome: ChallengeDone,
			report:  []string{"found nothing to change"},
			absent:  []string{questionMarker, "should closed cards count?"},
			check: func(t *testing.T, got roundResult) {
				if retry := got.runner.tasks("challenger")[1]; !strings.Contains(retry, "You asked a question") {
					t.Errorf("the retry says a question is not a report:\n%s", retry)
				}
				if got.is.HasLabel("ai/needs-input") {
					t.Errorf("the challenger's question is not posted: %v", got.is.Labels)
				}
			},
		},
		{
			name: "FR-17 EC-6 a challenger that asks twice",
			replies: map[string][]agent.Result{"refiner": {firstReport}, "challenger": {
				reply("NEEDS_INPUT: should closed cards count?", 0.1), reply("NEEDS_INPUT: and archived ones?", 0.1)}},
			runs:    map[string]int{"refiner": 1, "challenger": 2},
			outcome: ChallengeFailed,
			cause:   usage.CauseReport,
			report:  []string{"challenge did not run: its report was unusable twice", "<sub>challenger"},
			absent:  []string{questionMarker},
			check: func(t *testing.T, got roundResult) {
				if !strings.Contains(got.body, "(v1)") {
					t.Errorf("the refined ticket stands:\n%s", got.body)
				}
			},
		},
		{
			name:    "AC-35 EC-12 paused during the challenge",
			replies: map[string][]agent.Result{"refiner": {firstReport}, "challenger": {amendAndCut}},
			runs:    map[string]int{"refiner": 1, "challenger": 1},
			outcome: ChallengeStopped,
			report:  []string{"round stopped after the refinement", "<sub>challenger"},
			prep: func(t *testing.T, mem *forge.Memory, _ *Service, _ *roleRunner) func(string, int) {
				return func(name string, _ int) {
					if name == "challenger" {
						addLabel(t, mem, 5, "ai/paused")
					}
				}
			},
			check: func(t *testing.T, got roundResult) {
				if !strings.Contains(got.body, "(v1)") || !got.is.HasLabel("ai/paused") {
					t.Errorf("the first version stays, and ai/paused: %v\n%s", got.is.Labels, got.body)
				}
			},
		},
		{
			name:    "EC-12 paused during the amend run",
			replies: map[string][]agent.Result{"refiner": {firstReport, amendApplied}, "challenger": {amendAndCut}},
			runs:    map[string]int{"refiner": 2, "challenger": 1},
			outcome: ChallengeDone,
			report:  []string{"round stopped after the refinement", "during the refiner's run with the findings", "**F-1** amend (EC-1)", "**F-2** cut"},
			prep: func(t *testing.T, mem *forge.Memory, _ *Service, _ *roleRunner) func(string, int) {
				return func(name string, i int) {
					if name == "refiner" && i == 1 {
						addLabel(t, mem, 5, "ai/paused")
					}
				}
			},
			check: func(t *testing.T, got roundResult) {
				if !strings.Contains(got.body, "(v1)") {
					t.Errorf("the first version stays:\n%s", got.body)
				}
			},
		},
		{
			name:    "AC-11 EC-21 the design block is kept and not shown to the challenger",
			replies: map[string][]agent.Result{"refiner": {firstReport}, "challenger": {noFindings}},
			runs:    map[string]int{"refiner": 1, "challenger": 1},
			outcome: ChallengeDone,
			prep: func(t *testing.T, mem *forge.Memory, _ *Service, _ *roleRunner) func(string, int) {
				b := ticket("v0") + "\n\n" + designBegin + "\n## Technical design\nSECRET-DESIGN\n" + designEnd + "\n\n" + originalBegin + "\n" + originalOpen + "\n\n" + originalRequest + "\n\n</details>\n" + originalEnd + "\n"
				_ = mem.EditIssueBody(context.Background(), 5, b)
				return nil
			},
			check: func(t *testing.T, got roundResult) {
				task := got.runner.tasks("challenger")[0]
				if strings.Contains(task, "SECRET-DESIGN") || !strings.Contains(task, "(v1)") || !strings.Contains(task, originalRequest) {
					t.Errorf("the challenger's task:\n%s", task)
				}
				if !strings.Contains(got.body, "SECRET-DESIGN") {
					t.Errorf("the design block stays in the description:\n%s", got.body)
				}
			},
		},
		{
			name:    "EC-14 an amend on a part the architect wrote is for the person",
			replies: map[string][]agent.Result{"refiner": {firstReport}, "challenger": {reply(block(1, "amend", "Export", "FR-1", "PART-AMEND"), 0.2)}},
			runs:    map[string]int{"refiner": 1, "challenger": 1},
			outcome: ChallengeDone,
			report:  []string{"**F-1** amend (part “Export”: FR-1)", "the architect wrote", "PART-AMEND"},
			prep: func(t *testing.T, mem *forge.Memory, _ *Service, _ *roleRunner) func(string, int) {
				b := refinedBody(refinement{Ticket: ticket("v0"), Subtickets: []subticket{{Title: "Export", Body: ticket("p1"), By: authorArchitect}}}, originalRequest)
				_ = mem.EditIssueBody(context.Background(), 5, b)
				return nil
			},
		},
		{
			name: "AC-44 EC-19 a report too long is cut",
			replies: map[string][]agent.Result{"refiner": {firstReport}, "challenger": {reply(
				block(1, "escalate", "", "FR-1", strings.Repeat("long text ", 2000))+block(2, "escalate", "", "AC-1", strings.Repeat("long text ", 2000))+
					block(3, "cut", "", "NFR-1", strings.Repeat("long text ", 2000))+block(4, "cut", "", "EC-1", strings.Repeat("long text ", 2000)), 0.3)}},
			runs:    map[string]int{"refiner": 1, "challenger": 1},
			outcome: ChallengeDone,
			report:  []string{"To fit the size limit of a comment", "**F-4** cut"},
			check: func(t *testing.T, got roundResult) {
				if len(got.report) > maxCommentBody {
					t.Errorf("the report is %d bytes long", len(got.report))
				}
			},
		},
		{
			name: "EC-19 a long failure is cut, and its finding kept",
			replies: map[string][]agent.Result{"refiner": {firstReport}, "challenger": {reply(
				"F-1 escalate\nIDs: FR-1\nFailure: "+strings.Repeat("long failure ", 4000)+"\nProposed: FIRST\n\n"+
					"F-2 escalate\nIDs: AC-1\nFailure: "+strings.Repeat("long failure ", 4000)+"\nProposed: SECOND\n", 0.3)}},
			runs:    map[string]int{"refiner": 1, "challenger": 1},
			outcome: ChallengeDone,
			report:  []string{"To fit the size limit of a comment", "**F-1** escalate", "FIRST", "**F-2** escalate", "SECOND"},
			check: func(t *testing.T, got roundResult) {
				if len(got.report) > maxCommentBody {
					t.Errorf("the report is %d bytes long", len(got.report))
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &roleRunner{replies: tt.replies}
			mem, svc := challengeSetup(t, runner, !tt.off)
			var log bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&log, nil))
			svc.States.Project.TicketBudgetUSD = tt.budget
			if tt.prep != nil {
				runner.hook = tt.prep(t, mem, svc, runner)
			}
			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			got := roundResult{mem: mem, runner: runner, report: lastComment(mem, 5), body: body(t, mem, 5), log: log.String()}
			got.is, _ = mem.GetIssue(ctx, 5)
			for _, name := range []string{"refiner", "challenger"} {
				if n := runner.count(name); n != tt.runs[name] {
					t.Errorf("%s ran %d times, want %d", name, n, tt.runs[name])
				}
			}
			if got.is.HasLabel("ai/failed") {
				t.Errorf("NFR-3: no ai/failed after the first write: %v", got.is.Labels)
			}
			c, ok := ParseChallenge(got.report)
			if tt.outcome == "" && ok || tt.outcome != "" && c.Outcome != tt.outcome {
				t.Errorf("challenge marker = %+v, %t; want outcome %q", c, ok, tt.outcome)
			}
			if runs, _ := usage.ReadAll(got.report); tt.outcome == ChallengeFailed {
				for _, run := range runs {
					if run.Record != nil && run.Agent != challengerAgent && run.Record.Cause != "" {
						t.Errorf("the refiner's record has the cause %q", run.Record.Cause)
					}
					if run.Record != nil && run.Agent == challengerAgent && run.Record.Cause != tt.cause {
						t.Errorf("the challenger's record has the cause %q, want %q", run.Record.Cause, tt.cause)
					}
				}
			}
			if tt.outcome != "" && !strings.Contains(got.body, "Maintainers need") && !strings.Contains(got.body, "A PERSON'S EDIT") {
				t.Errorf("the description lost the refinement:\n%s", got.body)
			}
			for _, w := range tt.report {
				if !strings.Contains(got.report, w) {
					t.Errorf("report misses %q:\n%s", w, got.report)
				}
			}
			for _, w := range tt.absent {
				if strings.Contains(got.report, w) {
					t.Errorf("report holds %q:\n%s", w, got.report)
				}
			}
			if tt.check != nil {
				tt.check(t, got)
			}
		})
	}
}

// TestChallengeFollowsTheCommandThatStartedTheRound: entry, `/ai retry` and an answer are challenged,
// `/ai fix` is not, and wins over a `/ai retry` posted with it (FR-3, FR-4, FR-6, EC-4, EC-17, A-5).
func TestChallengeFollowsTheCommandThatStartedTheRound(t *testing.T) {
	ctx := context.Background()
	runner := &roleRunner{replies: map[string][]agent.Result{
		"refiner":    {firstReport, reply(challengedReport("v2", "", ""), 0.5), reply(challengedReport("v3", "", ""), 0.5), reply(challengedReport("v4", "", ""), 0.5), reply("NEEDS_INPUT: commas?", 0.1), reply(challengedReport("v5", "", ""), 0.5)},
		"challenger": {amendAndCut, noFindings, noFindings},
	}}
	// The first round's amend run is not scripted: it fails, and the round still ends challenged.
	runner.replies["refiner"] = append([]agent.Result{firstReport, reply("broken", 0.1), reply("broken", 0.1)}, runner.replies["refiner"][1:]...)
	mem, svc := challengeSetup(t, runner, true)
	round := func(step string) {
		t.Helper()
		if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
			t.Fatalf("%s: RunState = %t, %v", step, ran, err)
		}
	}
	round("entry")
	if n := runner.count("challenger"); n != 1 {
		t.Fatalf("AC-3: the entry round is challenged: %d", n)
	}

	ack := command(t, mem, svc, "/ai fix use semicolons")
	if challenged, ok := ParseFixAck(ack); !ok || !challenged {
		t.Errorf("FR-6 FR-29: the fix answer records the challenged refinement: %t, %t\n%s", challenged, ok, ack)
	}
	if name, ok := ParseRefineAgain(ack); !ok || name != "refiner" {
		t.Errorf("ParseRefineAgain = %q, %t", name, ok)
	}
	round("fix")
	if n := runner.count("challenger"); n != 1 {
		t.Errorf("AC-5: a /ai fix round is not challenged: %d", n)
	}
	if strings.Contains(lastComment(mem, 5), "ai-harness:challenge") {
		t.Errorf("a fix round's report has no challenge marker:\n%s", lastComment(mem, 5))
	}

	if ack := command(t, mem, svc, "/ai fix again"); !strings.Contains(ack, fixMarker(false)) {
		t.Errorf("the last refinement was not challenged:\n%s", ack)
	}
	command(t, mem, svc, "/ai retry")
	round("fix and retry")
	if n := runner.count("challenger"); n != 1 {
		t.Errorf("A-5: /ai fix wins over /ai retry: %d", n)
	}

	command(t, mem, svc, "/ai retry")
	round("retry")
	if n := runner.count("challenger"); n != 2 {
		t.Errorf("AC-4 EC-17: a /ai retry after a fix round is challenged: %d", n)
	}

	command(t, mem, svc, "/ai retry")
	round("question")
	if n := runner.count("challenger"); n != 2 {
		t.Errorf("a question round is not challenged: %d", n)
	}
	mem.AddComment(5, "dev", "Semicolons.")
	round("answer")
	if n := runner.count("challenger"); n != 3 {
		t.Errorf("AC-4: the round after an answer is challenged: %d", n)
	}
}

func TestFixInDesignHasNoFixMarker(t *testing.T) {
	if strings.Contains(fixMarker(true), retryMarker) {
		t.Fatal("the fix marker is not the retry marker")
	}
	if _, ok := ParseFixAck("🔁 The refiner refines this ticket again with your instructions.\n\n" + retryMarker); ok {
		t.Error("NFR-4: an answer without the marker reads as a retry")
	}
}

// TestChallengerAgentSettings: the repository's agents.challenger applies to the challenger, and a
// command's --model and --effort to the refiner's runs only (FR-10, EC-20, AC-10, AC-45).
func TestChallengerAgentSettings(t *testing.T) {
	ctx := context.Background()
	runner := &roleRunner{replies: map[string][]agent.Result{"refiner": {firstReport, amendApplied}, "challenger": {amendAndCut}}}
	mem, svc := challengeSetup(t, runner, true)
	svc.States.Project.Agents = map[string]project.AgentSettings{"challenger": {Settings: agent.Settings{Model: "default"}, Deny: []string{"Bash(rm:*)"}}}
	svc.Agents = forRepo(t, svc.Agents, svc.States.Project)
	mem.AddComment(5, "ai-bot", "🎛️ The next `refiner` run uses effort max.\n\n<!-- ai-harness:override agent=refiner cmd=1 model= effort=max -->")
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	for _, req := range runner.runs {
		switch a := req.Agent; a.Name {
		case "refiner":
			if a.Effort != "max" {
				t.Errorf("AC-45: the refiner's runs use the command's effort: %q", a.Effort)
			}
		case "challenger":
			if a.Effort != "high" || a.Model != "claude-sonnet-5-5" || !slices.Contains(a.Deny, "Bash(rm:*)") {
				t.Errorf("AC-10 AC-45: challenger = model %q, effort %q, deny %v", a.Model, a.Effort, a.Deny)
			}
		}
	}
	if runner.count("refiner") != 2 {
		t.Errorf("refiner runs: %d", runner.count("refiner"))
	}
}

// TestFromFix: a `/ai fix` answer marks a round only within the entry of the run it follows, as `due`
// reads the round; a ticket that left the state before the fix round ran starts its next entry
// challenged (FR-4, EC-4, A-5, NFR-4).
func TestFromFix(t *testing.T) {
	const bot = "ai-bot"
	report := func(id, entry int64) forge.Comment {
		return forge.Comment{ID: id, Author: bot, Body: "📝 refined\n\n" + runTag("refiner", entry, 1)}
	}
	ack := func(id int64, fix bool) forge.Comment {
		b := "🔁 again\n\n" + retryMarker
		if fix {
			b += "\n" + fixMarker(true)
		}
		return forge.Comment{ID: id, Author: bot, Body: b}
	}
	tests := []struct {
		name     string
		comments []forge.Comment
		entry    int64
		want     bool
	}{
		{name: "no run yet", comments: nil, entry: 10, want: false},
		{name: "a fix after the run", comments: []forge.Comment{report(1, 10), ack(2, true)}, entry: 10, want: true},
		{name: "a retry after the run", comments: []forge.Comment{report(1, 10), ack(2, false)}, entry: 10, want: false},
		{name: "a fix and a retry: the fix wins", comments: []forge.Comment{report(1, 10), ack(2, false), ack(3, true)}, entry: 10, want: true},
		{name: "a fix before the last run", comments: []forge.Comment{report(1, 10), ack(2, true), report(3, 10)}, entry: 10, want: false},
		{name: "a fix left from an earlier entry", comments: []forge.Comment{report(1, 10), ack(2, true)}, entry: 20, want: false},
		{name: "a fix written by a person", comments: []forge.Comment{report(1, 10), {ID: 2, Author: "dev", Body: retryMarker + fixMarker(true)}}, entry: 10, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := fromFix(tt.comments, bot, "refiner", tt.entry); got != tt.want {
				t.Errorf("fromFix = %t, want %t", got, tt.want)
			}
		})
	}
}

// TestChallengeLogs: the round logs the challenge's start and outcome with the issue, the agent and the
// counts by kind, and the amend run's (NFR-5, AC-48).
func TestChallengeLogs(t *testing.T) {
	runner := &roleRunner{replies: map[string][]agent.Result{"refiner": {firstReport, amendApplied}, "challenger": {amendAndCut}}}
	_, svc := challengeSetup(t, runner, true)
	var log bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&log, nil))
	if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	for _, want := range []string{
		`msg="challenge started" issue=5 agent=challenger`,
		`msg="challenge done" issue=5 agent=challenger amend=1 cut=1 escalate=0`,
		`msg="amend run started" issue=5 agent=refiner amend=1`,
		`msg="amend run done" issue=5 agent=refiner amend=1 applied=1 declined=0`,
	} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("log misses %s:\n%s", want, log.String())
		}
	}
}

// TestChallengeTask: the challenger's task drops the refiner's notes of question comments, and names
// the principles file only when the checkout holds it with text (FR-11, FR-12, AC-11 to AC-13).
func TestChallengeTask(t *testing.T) {
	comments := []forge.Comment{
		{ID: 1, Author: "ai-bot", Body: "❓ **The `refiner` agent needs an answer before it can continue.**\n\n1. Commas?\n\n**What the agent found:**\n\nREFINER-NOTES\n\nReply in a comment; the agent resumes with your answer.\n\n" + questionMarker},
		{ID: 2, Author: "dev", Body: "Commas."},
	}
	is := forge.Issue{Number: 5, Title: "CSV"}
	for _, tt := range []struct {
		name, principles string
		want             bool
	}{
		{"missing", "", false},
		{"empty", "  \n", false},
		{"with text", "No new syntax when an existing mechanism works.", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.name != "missing" {
				if err := os.MkdirAll(filepath.Join(dir, ".ai-harness"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, principlesFile), []byte(tt.principles), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			task := ChallengeTask("o/r", is, comments, "main", ticket("v1"), originalRequest, hasPrinciples(dir)).String()
			if got := strings.Contains(task, principlesFile); got != tt.want {
				t.Errorf("names %s: %t, want %t", principlesFile, got, tt.want)
			}
			for _, w := range []string{originalRequest, "(v1)", "1. Commas?", "**dev**: Commas.", "FINDINGS: none"} {
				if !strings.Contains(task, w) {
					t.Errorf("task misses %q:\n%s", w, task)
				}
			}
			if strings.Contains(task, "REFINER-NOTES") || strings.Contains(task, "What the agent found") {
				t.Errorf("the task holds the refiner's notes:\n%s", task)
			}
		})
	}
}

// TestChallengerReportIntegration runs the shipped challenger on a refined ticket: the engine must parse
// its report. Opt in with HARNESS_CLAUDE_IT=1; it uses the local Claude login, on the default model.
func TestChallengerReportIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	repo := claudeit.RepoCopy(t)
	cfg := itConfig(t, repo)
	a, err := cfg.Agent(challengerAgent)
	if err != nil {
		t.Fatal(err)
	}
	if a.Model, err = cfg.ResolveModel("default"); err != nil {
		t.Fatal(err)
	}
	a.MaxTurns = 25
	view := ticket("v1")
	task := ChallengeTask("homelab/ai-harness", forge.Issue{Number: 1, Title: "Export the board as CSV"}, nil, "main", view, originalRequest, false).String()
	res, err := newITCLI(t, a, repo).Run(context.Background(), agent.Request{Agent: a, Task: task, Dir: repo})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	found, problems := parseChallenge(res.Text, readIDs(view))
	if len(problems) > 0 {
		t.Fatalf("report problems %v:\n%s", problems, res.Text)
	}
	t.Logf("%d findings, %d turns, $%.2f\n%s", len(found), res.Turns, res.CostUSD, res.Text)
}

// TestRefinerAmendReportIntegration runs the shipped refiner with one amend finding: the engine must
// parse its report, keep every ID and read what it did with the finding. Opt in with HARNESS_CLAUDE_IT=1.
func TestRefinerAmendReportIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	first := ticket("v1")
	f := &challengeFinding{N: 1, Kind: kindAmend, IDs: []string{"EC-1"}, Failure: "A board whose cards are all closed is not covered: EC-1 covers an empty board only.",
		Proposed: "- **EC-2** A board whose cards are all closed → a CSV with the header row only."}
	task := RefineTask("homelab/ai-harness", forge.Issue{Number: 1, Title: "Export the board as CSV"}, nil, "main", first, originalRequest, nil, verdictTask{}).String() + amendTask([]*challengeFinding{f})
	res := runRealRefiner(t, task)
	rf, ok := parseRefinement(res.Text)
	if !ok {
		t.Fatalf("no TICKET section in the report:\n%s", res.Text)
	}
	if p := append(rf.problems(false), missingIDs(readIDs(first), rf)...); len(p) > 0 {
		t.Fatalf("report problems %v:\n%s", p, res.Text)
	}
	if _, ok := parseAmendFindings(res.Text)[1]; !ok {
		t.Fatalf("the report says nothing of F-1:\n%s", res.Text)
	}
	t.Logf("%d turns, $%.2f\n%s", res.Turns, res.CostUSD, res.Text)
}

// TestAmendMovesAStepForAPerson holds #654: an amend that moves a step to a `For a person` line
// loses no ID when the requirement stays in its list, reworded; one that drops it from the list does.
func TestAmendMovesAStepForAPerson(t *testing.T) {
	const (
		fr     = "- **FR-1** The system shall export the open cards of a board as CSV."
		person = "- For a person: run `harness eval`; its result decides whether to keep the export."
	)
	tests := map[string]struct {
		line string // what replaces FR-1
		lost bool
	}{
		"reworded in place":     {"- **FR-1** The system shall export open cards as CSV.", false},
		"a pointer to the line": {"- **FR-1** See the `For a person` line under Out of scope.", false},
		"moved out of its list": {"", true},
	}
	first := ticket("v1")
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			amended := strings.Replace(first, fr, tc.line, 1)
			amended = strings.Replace(amended, "## Out of scope\n", "## Out of scope\n"+person+"\n", 1)
			rf, ok := parseRefinement("SUMMARY: Moved.\n\nFINDINGS:\nF-1 applied\n\nTICKET:\n" + amended)
			if !ok || !strings.Contains(rf.Ticket, person) {
				t.Fatalf("parsed %t:\n%s", ok, rf.Ticket)
			}
			if got := missingIDs(readIDs(first), rf); (len(got) > 0) != tc.lost {
				t.Errorf("missingIDs = %v, want a lost ID: %t", got, tc.lost)
			}
		})
	}
}

func TestParseChallengeReport(t *testing.T) {
	ids := readIDs(ticket("v1"))
	tests := []struct {
		name     string
		text     string
		findings int
		problem  string
	}{
		{"none", "FINDINGS: none", 0, ""},
		{"one, in a fence", "```\n" + block(1, "amend", "", "FR-1, Summary", "x") + "```", 1, ""},
		{"multiline proposed", "F-1 cut\nIDs: NFR-1\nFailure: f\nProposed:\n- line one\n- line two\n", 1, ""},
		{"nothing", "all good", 0, "neither the line `FINDINGS: none`"},
		{"unknown kind", block(1, "remove", "", "FR-1", "x"), 1, `the kind "remove"`},
		{"no failure", "F-1 amend\nIDs: FR-1\nProposed: x\n", 1, "no `Failure:` line"},
		{"no IDs", "F-1 amend\nFailure: f\nProposed: x\n", 1, "no `IDs:` line"},
		{"not an ID", block(1, "amend", "", "Requirements", "x"), 1, "neither an ID"},
		{"unknown part", block(1, "amend", "Import", "FR-1", "x"), 1, `the part "Import"`},
		{"twice numbered", block(1, "amend", "", "FR-1", "x") + block(1, "cut", "", "FR-1", "y"), 2, "Two findings are numbered F-1"},
		{"none and findings", "FINDINGS: none\n" + block(1, "amend", "", "FR-1", "x"), 1, "one or the other"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, problems := parseChallenge(tt.text, ids)
			if len(got) != tt.findings {
				t.Errorf("findings = %d, want %d", len(got), tt.findings)
			}
			joined := strings.Join(problems, "\n")
			if tt.problem == "" && len(problems) > 0 || tt.problem != "" && !strings.Contains(joined, tt.problem) {
				t.Errorf("problems = %q, want %q", joined, tt.problem)
			}
		})
	}
}
