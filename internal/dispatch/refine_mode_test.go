package dispatch

import (
	"context"
	"os"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// decideRules stands for prompts/refiner-decide.md in the test harness directory.
const decideRules = "DECIDE RULES: settle open points on your own."

// modeSetup is refineSetup with the repository's refinement.questions set to questions, and a
// harness directory that has the decide rules when withRules.
func modeSetup(t *testing.T, runner agent.Runner, questions string, withRules bool) (*forge.Memory, *Service) {
	t.Helper()
	mem, svc := refineSetup(t, runner, &fakeWork{})
	files := map[string]string{
		"agents/refiner.yaml": "name: refiner\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, refine: true }\n",
	}
	if withRules {
		files[decidePrompt] = decideRules + "\n"
	}
	cfg, err := agent.Load(fsys(files))
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents = cfg
	svc.States.Project = project.Config{Refinement: project.RefinementSettings{Questions: questions}}
	return mem, svc
}

func TestRefinerPromptFollowsTheQuestionsMode(t *testing.T) {
	tests := map[string]struct {
		questions  string
		comment    string // what the discussion says about the mode, which must change nothing
		wantPrompt string
	}{
		"ask":                            {project.QuestionsAsk, "", "prompt"},
		"ask, a comment asks to decide":  {project.QuestionsAsk, "/ai fix decide on your own, " + decideRules, "prompt"},
		"decide":                         {project.QuestionsDecide, "", "prompt\n\n" + decideRules + "\n"},
		"decide, a comment asks for all": {project.QuestionsDecide, "/ai fix ask me every question", "prompt\n\n" + decideRules + "\n"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			runner := &scriptRunner{replies: []agent.Result{{Text: "SUMMARY: Done.\n\nTICKET:\n" + ticket("v1")}}}
			mem, svc := modeSetup(t, runner, tc.questions, true)
			if tc.comment != "" {
				mem.AddComment(5, "dev", tc.comment)
			}
			if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
				t.Fatalf("refiner: %t %v", ran, err)
			}
			if got := runner.agents[0].Prompt; got != tc.wantPrompt {
				t.Errorf("system prompt = %q, want %q", got, tc.wantPrompt)
			}
			// The mode's rules are never in the task, which holds the ticket and the discussion, apart
			// from what a comment copied there.
			if task := strings.ReplaceAll(runner.tasks[0], tc.comment, ""); strings.Contains(task, decideRules) || strings.Contains(task, "refinement.questions") {
				t.Errorf("the task holds the mode's rules:\n%s", runner.tasks[0])
			}
		})
	}
}

func TestRefinerFailsWithoutTheDecideRules(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{}
	mem, svc := modeSetup(t, runner, project.QuestionsDecide, false)

	// The agent is resolved with its rules before any claim, as for a missing prompt override: the
	// error reaches the job log.
	ran, err := svc.RunState(ctx, 5)
	if err == nil || ran || !strings.Contains(err.Error(), "question rules") || !strings.Contains(err.Error(), decidePrompt) {
		t.Fatalf("RunState = %t, %v; want an error that names the question rules and %s", ran, err, decidePrompt)
	}
	if len(runner.tasks) != 0 {
		t.Fatalf("the agent ran without the decide rules")
	}
	if got := body(t, mem, 5); strings.TrimSpace(got) != originalRequest {
		t.Errorf("a failed run leaves the description alone:\n%s", got)
	}
}

func TestRefinementReportListsDecidedPointsFirst(t *testing.T) {
	const (
		decided1 = "- **A-1** (decided) Separator: (a) commas. Rejected: (b) semicolons; (c) tabs. Reason: the CSV default."
		design   = "- **A-2** (design) The export reuses the board reader. Rejected: (b) a new client."
		other    = "- **A-3** Closed cards are left out."
		decided4 = "- **A-4** (decided) Header row: (a) always. Rejected: (b) never. Reason: readers expect one."
	)
	withPoints := func(lines ...string) string {
		return strings.Replace(ticket("v1"), "- **A-1** Columns are separated by commas, not semicolons.", strings.Join(lines, "\n"), 1)
	}
	const decidedHeading = "**Decided points**"
	const checkHeading = "**Check these assumptions**"
	tests := map[string]struct {
		questions string
		ticket    string
		want      []string // in this order
		absent    []string
	}{
		"decide: decided points first, with how to overturn them": {
			project.QuestionsDecide, withPoints(decided1, design, other, decided4),
			[]string{decidedHeading, "(`questions: decide`", "`/ai fix A-n: (<letter>)`", "edit the description before `/ai approve`", decided1, decided4, checkHeading, design, other},
			nil,
		},
		"decide: only decided points": {
			project.QuestionsDecide, withPoints(decided1),
			[]string{decidedHeading, decided1},
			[]string{checkHeading},
		},
		"decide: no decided point": {
			project.QuestionsDecide, withPoints(design, other),
			[]string{checkHeading, design, other},
			[]string{decidedHeading, "A-n: (<letter>)"},
		},
		"decide: no assumption": {
			project.QuestionsDecide, strings.Replace(ticket("v1"), "- **A-1** Columns are separated by commas, not semicolons.", "None: the ticket settles every point.", 1),
			nil,
			[]string{decidedHeading, checkHeading},
		},
		"ask: today's report, whatever the lines say": {
			project.QuestionsAsk, withPoints(decided1, design, other, decided4),
			[]string{checkHeading, decided1, design, other, decided4},
			[]string{decidedHeading, "A-n: (<letter>)"},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			runner := &scriptRunner{replies: []agent.Result{{Text: "SUMMARY: Settled.\n\nTICKET:\n" + tc.ticket}}}
			mem, svc := modeSetup(t, runner, tc.questions, true)
			if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
				t.Fatalf("refiner: %t %v", ran, err)
			}
			if is, _ := mem.GetIssue(context.Background(), 5); is.HasLabel(labelNeedsInput) {
				t.Errorf("a delivered refinement needs no input: %v", is.Labels)
			}
			c := lastComment(mem, 5)
			at := 0
			for _, w := range tc.want {
				i := strings.Index(c[at:], w)
				if i < 0 {
					t.Fatalf("report misses %q after position %d:\n%s", w, at, c)
				}
				at += i + len(w)
			}
			for _, w := range tc.absent {
				if strings.Contains(c, w) {
					t.Errorf("report holds %q:\n%s", w, c)
				}
			}
		})
	}
}

// conflictingRequest has two needs that conflict and touch nothing costly to reverse: the refiner
// asks about it in ask mode and decides it in decide mode.
const conflictingRequest = "`harness workflows` lists the open tickets pinned to each workflow version. " +
	"Sort the list so that the most urgent tickets come first; it must also stay easy to scan by workflow."

// TestRefinerDecideModeIntegration runs the real refiner in decide mode on a ticket whose open points
// it settles itself: it writes them as decided points instead of asking. Opt in with
// HARNESS_CLAUDE_IT=1.
func TestRefinerDecideModeIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	is := forge.Issue{Number: 1, Title: "Sort `harness workflows`"}
	res := runRealRefinerIn(t, project.QuestionsDecide, RefineTask("homelab/ai-harness", is, nil, "main", "", conflictingRequest, nil, verdictTask{}).String())
	if q := needsInputLine.FindStringSubmatch(res.Text); q != nil {
		t.Fatalf("the refiner asked instead of deciding: %s", q[1])
	}
	rf, ok := parseRefinement(res.Text)
	if !ok {
		t.Fatalf("no TICKET section in the report:\n%s", res.Text)
	}
	report := assumptionsReport(rf.Ticket, true)
	if !strings.Contains(report, "**Decided points**") || !strings.Contains(report, "Rejected:") {
		t.Fatalf("no decided point with its rejected options:\n%s", rf.Ticket)
	}
	t.Logf("%d turns, $%.2f\n%s", res.Turns, res.CostUSD, report)
}

// TestRefinerAskModeIntegration runs the real refiner in ask mode on the same ticket: it asks about
// the conflicting needs, as it does today. Opt in with HARNESS_CLAUDE_IT=1.
func TestRefinerAskModeIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	is := forge.Issue{Number: 1, Title: "Sort `harness workflows`"}
	res := runRealRefinerIn(t, project.QuestionsAsk, RefineTask("homelab/ai-harness", is, nil, "main", "", conflictingRequest, nil, verdictTask{}).String())
	q := needsInputLine.FindStringSubmatch(res.Text)
	if q == nil {
		t.Fatalf("the refiner did not ask about the conflicting needs:\n%s", res.Text)
	}
	if strings.Contains(res.Text, "(decided)") {
		t.Errorf("ask mode wrote decided points:\n%s", res.Text)
	}
	t.Logf("%d turns, $%.2f: %s", res.Turns, res.CostUSD, q[1])
}

func TestTheHarnessHasTheDecideRules(t *testing.T) {
	cfg, err := agent.Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	base, err := cfg.Agent("refiner")
	if err != nil {
		t.Fatal(err)
	}
	ask, err := withQuestionRules(cfg, base, project.Config{Refinement: project.RefinementSettings{Questions: project.QuestionsAsk}}.PolicyAt(project.AutonomyStandard))
	if err != nil || ask.Prompt != base.Prompt {
		t.Fatalf("ask mode changed the refiner's prompt (%v)", err)
	}
	decide, err := withQuestionRules(cfg, base, project.Config{Refinement: project.RefinementSettings{Questions: project.QuestionsDecide}}.PolicyAt(project.AutonomyStandard))
	if err != nil {
		t.Fatal(err)
	}
	rules, ok := strings.CutPrefix(decide.Prompt, strings.TrimRight(base.Prompt, "\n"))
	if !ok {
		t.Fatalf("the decide rules do not follow the refiner's own prompt")
	}
	for _, want := range []string{
		"`refinement.questions: decide`", "Summary", "threshold", "costly to reverse", "published workflow version",
		"(design)", "stale claim", "**A-n** (decided)", "Rejected:", "Reason:", "`/ai fix A-n: (<letter>)`", "ask which point or option was meant",
		"settle them in the rewrite after the answer", "keep every other ID", "Apply it without a question",
		"an assumption that names that part", "keep its IDs",
		"a result only a person can produce (a measurement, a live probe), when the change depends on it and neither the ticket nor the discussion gives it",
	} {
		if !strings.Contains(rules, want) {
			t.Errorf("the decide rules lack %q", want)
		}
	}
	// The result question is in the "When to ask" list, before the rule that closes it.
	list, _, _ := strings.Cut(rules, "Ask about nothing else")
	if !strings.Contains(list, "a result only a person can produce") {
		t.Error("the result only a person can produce is not in the \"When to ask\" list")
	}
	if !decidedPoint.MatchString("- **A-3** (decided) Separator: (a) commas. Rejected: (b) tabs. Reason: the default.") {
		t.Error("the engine does not read the decided-point line the rules ask for")
	}
}
