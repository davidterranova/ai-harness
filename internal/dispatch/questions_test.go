package dispatch

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// The rules of questions.go in the test harness directory (fsys).
const (
	questionsRules         = "QUESTION LAYOUT: lettered options and a recommendation."
	architectDecideRules   = "ARCHITECT DECIDES: record the recommended option as (decided)."
	implementerDecideRules = "IMPLEMENTER DECIDES: settle open points, list Decisions taken."
	askFirstRules          = "ASK FIRST: every question before any change."
	// bashRules stands for prompts/bash.md (bashrules.go).
	bashRules = "BASH: one command per call."
)

// The question settings of a repository: none, the refiner's alone (refinement.questions), every
// agent's (questions).
var (
	askAll       = project.Config{Questions: project.QuestionsAsk, Refinement: project.RefinementSettings{Questions: project.QuestionsAsk}}
	refinerOnly  = project.Config{Questions: project.QuestionsAsk, Refinement: project.RefinementSettings{Questions: project.QuestionsDecide}}
	decideForAll = project.Config{Questions: project.QuestionsDecide, Refinement: project.RefinementSettings{Questions: project.QuestionsDecide}}
)

// TestQuestionRulesOfTheHarness resolves each state's agent of the real harness and catalog under each
// setting, and reads which rules its system prompt holds (FR-2, FR-8, FR-13, FR-16, FR-17, FR-18 of
// #373; AC-4 under F-5 (b), AC-12, AC-22 to AC-24, AC-32).
func TestQuestionRulesOfTheHarness(t *testing.T) {
	agents, err := agent.Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workflow.LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	const (
		layout      = "How to ask a question."
		askFirst    = "Ask first. This applies on top of everything above."
		implDecides = "Settle every other open point yourself, the options the design left open (O-n) included"
		archDecides = "record the one you recommend as an agreed decision marked `(decided)`"
		refDecides  = "Open points: decide mode."
		fixRules    = "already holds a test that fails because of the bug"
		reviewDn    = "has a \"Decisions taken\" section, check each decision D-n"
	)
	f9 := workflow.Ref{Name: "feature", Version: 9}
	tests := map[string]struct {
		proj       project.Config
		ref        workflow.Ref
		state      string
		has, lacks []string
	}{
		"ask: refiner":                       {askAll, f9, "refinement", nil, []string{refDecides, layout}},
		"refiner only: refiner decides":      {refinerOnly, f9, "refinement", []string{refDecides}, []string{layout}},
		"refiner only: architect asks":       {refinerOnly, f9, "architecture", []string{layout}, []string{archDecides}},
		"refiner only: implementer asks":     {refinerOnly, f9, "in-progress", []string{askFirst, layout}, []string{implDecides}},
		"decide: refiner":                    {decideForAll, f9, "refinement", []string{refDecides}, []string{layout}},
		"ask: architect":                     {askAll, f9, "architecture", []string{layout}, []string{archDecides}},
		"decide: architect":                  {decideForAll, f9, "architecture", []string{layout, archDecides}, nil},
		"ask: implementer on feature@9":      {askAll, f9, "in-progress", []string{askFirst, layout}, []string{implDecides}},
		"decide: implementer on feature@9":   {decideForAll, f9, "in-progress", []string{implDecides, layout}, []string{askFirst}},
		"decide: implementer on feature@4":   {decideForAll, workflow.Ref{Name: "feature", Version: 4}, "in-progress", []string{implDecides, layout}, []string{askFirst}},
		"decide: implementer on bug@1 Fix":   {decideForAll, workflow.Ref{Name: "bug", Version: 1}, "in-progress", []string{fixRules, layout}, []string{implDecides, askFirst}},
		"decide: reproducer":                 {decideForAll, workflow.Ref{Name: "bug", Version: 1}, "reproduce", nil, []string{layout, implDecides}},
		"decide: reviewer checks every D-n":  {decideForAll, f9, "in-review", []string{reviewDn}, []string{layout, implDecides}},
		"ask: reviewer checks every D-n too": {askAll, f9, "in-review", []string{reviewDn}, nil},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			w, ok := cat.Get(tc.ref)
			if !ok {
				t.Fatalf("%s is not in the catalog", tc.ref)
			}
			st, ok := w.StateByID(tc.state)
			if !ok || st.OnEnter == nil {
				t.Fatalf("%s has no state %s with an agent", tc.ref, tc.state)
			}
			a, err := questionRules(agents, st.OnEnter, tc.proj.PolicyAt(project.AutonomyStandard))
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.has {
				if !strings.Contains(a.Prompt, want) {
					t.Errorf("the %s's system prompt lacks %q", a.Name, want)
				}
			}
			for _, unwanted := range tc.lacks {
				if strings.Contains(a.Prompt, unwanted) {
					t.Errorf("the %s's system prompt holds %q", a.Name, unwanted)
				}
			}
		})
	}
}

// TestArchitectRulesComeFromTheSettingAlone: what a comment says about asking changes nothing (FR-4,
// AC-8, AC-12), and the rules are in the system prompt, never in the task.
func TestArchitectRulesComeFromTheSettingAlone(t *testing.T) {
	const comment = "Please ask first: do not decide anything on your own."
	tests := map[string]struct {
		proj   project.Config
		decide bool
	}{
		"decide, a comment asks to ask": {decideForAll, true},
		"ask":                           {askAll, false},
		"refinement.questions only":     {refinerOnly, false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			runner := &scriptRunner{replies: []agent.Result{designReply("Options.", designDoc("v1", twoOptions, noDecisions, uncovered))}}
			mem, svc := designSetup(t, runner, "status/architecture")
			svc.States.Project = tc.proj
			mem.AddComment(5, "dev", comment)
			if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
				t.Fatalf("architect: %t %v", ran, err)
			}
			p := runner.agents[0].Prompt
			if strings.Contains(p, architectDecideRules) != tc.decide || !strings.Contains(p, questionsRules) {
				t.Errorf("system prompt = %q, want the decide rules: %t, and the layout", p, tc.decide)
			}
			if strings.Contains(runner.tasks[0], architectDecideRules) || strings.Contains(runner.tasks[0], questionsRules) {
				t.Errorf("the task holds the rules:\n%s", runner.tasks[0])
			}
		})
	}
}

// TestResolveConflictsGetsTheRulesOfInProgress: `/ai resolve-conflicts` resolves its implementer as
// In Progress does, so the decide rules replace ask first under decide (EC-19, AC-47, AC-50).
func TestResolveConflictsGetsTheRulesOfInProgress(t *testing.T) {
	tests := map[string]struct {
		proj       project.Config
		has, lacks string
	}{
		"decide": {decideForAll, implementerDecideRules, askFirstRules},
		"ask":    {askAll, askFirstRules, implementerDecideRules},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			e := newResolveEnv(t, "status/in-review", &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}}, agent.Result{Text: resolution})
			w, _ := featureV7(t).Get(workflow.Ref{Name: "feature", Version: 7})
			for i, st := range w.States {
				if st.ID == "in-progress" {
					w.States[i].OnEnter = &workflow.Hook{Agent: "implementer", Prompt: askFirstPrompt}
				}
			}
			cat, err := workflow.NewCatalog(w)
			if err != nil {
				t.Fatal(err)
			}
			e.svc.States.Catalog = cat
			e.svc.States.Project.Questions, e.svc.States.Project.Refinement = tc.proj.Questions, tc.proj.Refinement
			e.command(t, 5, "")
			if len(e.runner.agents) != 1 {
				t.Fatalf("%d agent runs, want 1", len(e.runner.agents))
			}
			p := e.runner.agents[0].Prompt
			if !strings.Contains(p, tc.has) || strings.Contains(p, tc.lacks) || !strings.Contains(p, questionsRules) {
				t.Errorf("system prompt = %q, want %q and the layout, not %q", p, tc.has, tc.lacks)
			}
		})
	}
}

// question is an agent's reply that asks two questions, after what it found.
const question = "I read the export code.\n\nNEEDS_INPUT: 1. **Export closed cards?**\n\n   - (a) Yes.\n   - (b) No.\n\n   Recommendation: (b).\n\n2. **Maximum size?**\n\n   Recommendation: 10 000 cards."

// TestQuestionCommentEndsWithTheOKLine: the question of the refiner, the architect and the implementer
// ends its instructions with the ok line, the reproducer's does not, and the readers of a question
// comment read it as before (FR-19, NFR-4, AC-33, AC-34, AC-36, AC-37).
func TestQuestionCommentEndsWithTheOKLine(t *testing.T) {
	ask := []agent.Result{{Text: question}}
	tests := map[string]struct {
		setup  func(t *testing.T) (*forge.Memory, *Service, int64)
		wantOK bool
	}{
		"refiner": {func(t *testing.T) (*forge.Memory, *Service, int64) {
			mem, svc := refineSetup(t, &scriptRunner{replies: ask}, &fakeWork{})
			return mem, svc, 5
		}, true},
		"architect": {func(t *testing.T) (*forge.Memory, *Service, int64) {
			mem, svc := designSetup(t, &scriptRunner{replies: ask}, "status/architecture")
			return mem, svc, 5
		}, true},
		"implementer": {func(t *testing.T) (*forge.Memory, *Service, int64) {
			mem, svc := workSetup(t, &scriptRunner{replies: ask}, &fakeWork{}, nil)
			return mem, svc, 4
		}, true},
		"reproducer": {func(t *testing.T) (*forge.Memory, *Service, int64) {
			mem, svc, _ := bugSetup(t, &scriptRunner{replies: ask}, &fakeWork{})
			return mem, svc, 9
		}, false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			mem, svc, n := tc.setup(t)
			svc.States.Project.Questions = project.QuestionsAsk // either setting: the line depends on the agent
			if ran, err := svc.RunState(context.Background(), n); err != nil || !ran {
				t.Fatalf("RunState: %t %v", ran, err)
			}
			c := lastComment(mem, n)
			if !strings.Contains(c, questionMarker) {
				t.Fatalf("no question comment:\n%s", c)
			}
			instructions := "Reply in a comment; the agent resumes with your answer."
			if tc.wantOK {
				instructions += "\n" + okLine
			}
			if !strings.Contains(c, "\n\n"+instructions+"\n\n") {
				t.Errorf("the comment's instructions are not %q:\n%s", instructions, c)
			}
			if !tc.wantOK && strings.Contains(c, okLine) {
				t.Errorf("the %s's question has the ok line:\n%s", name, c)
			}
			if info, ok := ParseQuestion(c); !ok || info.Questions != 2 {
				t.Errorf("ParseQuestion = %+v, %t; want 2 questions", info, ok)
			}
			cut := challengeDiscussion([]forge.Comment{{Body: c}})[0].Body
			if strings.Contains(cut, "I read the export code.") || !strings.Contains(cut, "Maximum size?") || !strings.Contains(cut, instructions) {
				t.Errorf("challengeDiscussion did not cut what the agent found only:\n%s", cut)
			}
		})
	}
}

// TestPlainOK holds A-5: the whole reply is ok, in any case, with spaces and one trailing . or !.
func TestPlainOK(t *testing.T) {
	tests := map[string]bool{
		"ok": true, "OK": true, "ok.": true, " Ok! ": true, "OK.\n": true,
		"ok?": false, "ok for 1 and 2": false, "ok, but 3: (b)": false, "ok..": false, "okay": false, "": false, "not ok": false,
	}
	for reply, want := range tests {
		if got := plainOK.MatchString(reply); got != want {
			t.Errorf("plainOK(%q) = %t, want %t", reply, got, want)
		}
	}
}

// TestTookEveryRecommendation holds FR-20: a plain ok to a question with the ok line, and no person's
// comment after it (AC-39 to AC-41, AC-48, AC-49, EC-14, EC-15, EC-20, EC-21).
func TestTookEveryRecommendation(t *testing.T) {
	withLine := "❓ **The `implementer` agent needs an answer before it can continue.**\n\n1. **A?**\n\nReply in a comment; the agent resumes with your answer.\n" + okLine + "\n\n" + questionMarker
	withoutLine := "❓ **The `implementer` agent needs an answer before it can continue.**\n\n1. **A?**\n\nReply in a comment; the agent resumes with your answer.\n\n" + questionMarker
	tests := map[string]struct {
		question string
		answer   string
		after    []forge.Comment
		want     bool
	}{
		"ok":                          {withLine, "ok", nil, true},
		"OK.":                         {withLine, "OK.", nil, true},
		"ok, then the bot's reply":    {withLine, "ok", []forge.Comment{{ID: 4, Author: "ai-bot", Body: "⏳"}}, true},
		"mixed reply":                 {withLine, "ok, but 3: (b)", nil, false},
		"ok?":                         {withLine, "ok?", nil, false},
		"ok for 1 and 2":              {withLine, "ok for 1 and 2", nil, false},
		"a question without the line": {withoutLine, "ok", nil, false},
		"a later comment of a person": {withLine, "ok", []forge.Comment{{ID: 4, Author: "dev", Body: "but 3: (b)"}}, false},
		"a later command":             {withLine, "ok", []forge.Comment{{ID: 4, Author: "dev", Body: "/ai retry"}}, false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			answer := forge.Comment{ID: 3, Author: "dev", Body: tc.answer}
			comments := append([]forge.Comment{{ID: 1, Author: "ai-bot", Body: "an older question without the line\n\n" + questionMarker}, {ID: 2, Author: "ai-bot", Body: tc.question}, answer}, tc.after...)
			if got := tookEveryRecommendation(comments, "ai-bot", &answer); got != tc.want {
				t.Fatalf("tookEveryRecommendation = %t, want %t", got, tc.want)
			}
			task := answerSection(withOKNote(comments, "ai-bot", &answer)).String()
			if !strings.Contains(task, tc.answer) {
				t.Errorf("the answer is not passed as written:\n%s", task)
			}
			if note := "replied `ok`: take the recommendation of every question you asked"; strings.Contains(task, note) != tc.want {
				t.Errorf("the task holds the note: %t, want %t:\n%s", strings.Contains(task, note), tc.want, task)
			}
		})
	}
	if withOKNote(nil, "ai-bot", nil) != nil {
		t.Error("no answer stays no answer")
	}
}

// TestOKReplyReachesTheAgent: a person's ok to the implementer's question runs it again with the note,
// and an answer to a question written before #373 is still taken (FR-20, AC-38, AC-39, AC-48).
func TestOKReplyReachesTheAgent(t *testing.T) {
	tests := map[string]struct {
		oldQuestion bool
		reply       string
		note        bool
	}{
		"ok to a question with the line":    {false, "OK.", true},
		"ok to a question of before":        {true, "ok", false},
		"an answer to a question of before": {true, "1: (a)", false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{replies: []agent.Result{{Text: question}, {Text: "COMMIT: feat: x (#4)\n\nx\n\nDecisions taken: None"}}}
			mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"x.go"}}}, nil)
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("first run: %t %v", ran, err)
			}
			if tc.oldQuestion { // the comment as the engine wrote it before the ok line
				comments, _ := mem.ListComments(ctx, 4)
				q := comments[len(comments)-1]
				if err := mem.EditComment(ctx, q.ID, strings.Replace(q.Body, "\n"+okLine, "", 1)); err != nil {
					t.Fatal(err)
				}
			}
			mem.AddComment(4, "dev", tc.reply)
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("the answer did not run the agent again: %t %v", ran, err)
			}
			task := runner.tasks[1]
			if !strings.Contains(task, "## Answer to your question, from @dev\n\n"+tc.reply) {
				t.Errorf("the answer is not passed as written:\n%s", task)
			}
			if got := strings.Contains(task, "@dev replied `ok`: take the recommendation of every question you asked."); got != tc.note {
				t.Errorf("the task holds the note: %t, want %t", got, tc.note)
			}
		})
	}
}

// swapDesign has two agreed decisions, TD-2 decided by the architect with O-3 rejected, and O-1 to O-3.
var swapDesign = designDoc("v1",
	"- **O-1** A flat CLI\n- **O-2** A subcommand per format\n- **O-3** A config file\n- Recommendation: O-2.",
	"- **TD-1** A flat CLI (agreed in @dev's comment: \"O-1\"). Rejected: **O-2** subcommands.\n- **TD-2** (decided) A subcommand per format. Rejected: **O-3** a config file.\n  - Rationale: it grows.",
	allCovered)

// TestFixDecisionWithAnOption holds FR-11 and FR-12: `/ai fix TD-n: O-m` runs the architect again when
// the design defines both IDs, and is refused, with no run, no label change and a log entry, when it
// does not or when there is no design (AC-15, AC-17 to AC-21, EC-2, EC-3, EC-12, NFR-1, NFR-5).
func TestFixDecisionWithAnOption(t *testing.T) {
	tests := map[string]struct {
		design  bool // false: the architect's first run asked a question, so there is no design
		command string
		label   string // an ai/* label the ticket has
		reply   []string
		runs    bool
		refused bool
	}{
		"valid IDs":                 {true, "/ai fix TD-2: O-3", "", []string{"designs this ticket again"}, true, false},
		"valid IDs, with more text": {true, "/ai fix TD-2: O-3, and keep the flag", "", []string{"designs this ticket again"}, true, false},
		"a person's decision":       {true, "/ai fix TD-1:O-2", "", []string{"designs this ticket again"}, true, false},
		"unknown decision":          {true, "/ai fix TD-9: O-1", "", []string{"TD-9 is not an agreed decision", "the decisions TD-1, TD-2", "the options O-1, O-2, O-3"}, false, true},
		"unknown option":            {true, "/ai fix TD-2: O-7", "", []string{"O-7 is not an option of the design", "TD-1, TD-2"}, false, true},
		"no design":                 {false, "/ai fix TD-1: O-1", "", []string{"This ticket has no design yet"}, false, true},
		"another /ai fix":           {true, "/ai fix the TD-9 note is wrong", "", []string{"designs this ticket again"}, true, false},
		"the architect is working":  {true, "/ai fix TD-2: O-3", labelWorking, []string{"already working on this ticket"}, false, false},
		"the ticket is paused":      {true, "/ai fix TD-9: O-3", labelPaused, []string{"This ticket is paused"}, false, false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			first := designReply("Decided.", swapDesign)
			if !tc.design {
				first = agent.Result{Text: question}
			}
			runner := &scriptRunner{replies: []agent.Result{first, designReply("Swapped.", swapDesign)}}
			mem, svc := designSetup(t, runner, "status/architecture")
			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("first run: %t %v", ran, err)
			}
			var logs bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
			if tc.label != "" {
				addLabel(t, mem, 5, tc.label)
			}
			before, _ := mem.GetIssue(ctx, 5)
			mem.AddComment(5, "dev", tc.command)
			reply := command2(t, mem, svc, 5)
			for _, want := range tc.reply {
				if !strings.Contains(reply, want) {
					t.Errorf("reply misses %q:\n%s", want, reply)
				}
			}
			if strings.Contains(reply, retryMarker) == (!tc.runs) {
				t.Errorf("retry marker in the reply: %t, want %t", strings.Contains(reply, retryMarker), tc.runs)
			}
			if !tc.runs {
				after, _ := mem.GetIssue(ctx, 5)
				if strings.Join(after.Labels, ",") != strings.Join(before.Labels, ",") {
					t.Errorf("labels %v, were %v", after.Labels, before.Labels)
				}
			}
			if tc.label == "" {
				ran, err := svc.RunState(ctx, 5)
				if err != nil || ran != tc.runs {
					t.Fatalf("RunState = %t, %v; want %t", ran, err, tc.runs)
				}
				if tc.runs && !strings.Contains(runner.tasks[1], tc.command) {
					t.Errorf("the architect's discussion lacks the command:\n%s", runner.tasks[1])
				}
			}
			l := logs.String()
			if logged := strings.Contains(l, "refused /ai fix TD-n: O-m"); logged != tc.refused {
				t.Errorf("refusal logged: %t, want %t:\n%s", logged, tc.refused, l)
			} else if tc.refused && (!strings.Contains(l, "issue=5") || !strings.Contains(l, "author=dev") || !strings.Contains(l, "reason=")) {
				t.Errorf("the refusal's log entry lacks issue, author or reason:\n%s", l)
			}
		})
	}
}

// TestDesignReportListsDecidedDecisionsFirst holds FR-9 and FR-10: the architect's own decisions come
// first, under their heading, and an option a decision names anywhere is not open (AC-13, AC-14).
func TestDesignReportListsDecidedDecisionsFirst(t *testing.T) {
	const (
		options   = "- **O-1** A flat CLI\n- **O-2** A subcommand per format\n- **O-3** A config file\n- **O-4** An environment variable"
		decided   = "- **TD-1** (decided) A flat CLI, as O-1 proposes (serves FR-1)."
		decisions = decided + "\n  Rejected: **O-2** subcommands.\n  - Rationale: simple.\n- **TD-2** Env (agreed in @dev's comment: \"O-4\")."
	)
	runner := &scriptRunner{replies: []agent.Result{designReply("Decided.", designDoc("v1", options, decisions, allCovered))}}
	mem, svc := designSetup(t, runner, "status/architecture")
	svc.States.Project = decideForAll
	if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
		t.Fatalf("architect: %t %v", ran, err)
	}
	c := lastComment(mem, 5)
	heading := strings.Index(c, "**Decided by the architect**")
	open := strings.Index(c, "**Options still open**")
	if heading < 0 || open < heading || !strings.Contains(c[heading:open], "`/ai fix TD-n: O-m`") || !strings.Contains(c[heading:open], decided) {
		t.Fatalf("the decided decisions are not listed first, with how to overturn one:\n%s", c)
	}
	rest := c[open:]
	for _, gone := range []string{"**O-1**", "**O-2**", "**O-4**"} {
		if strings.Contains(rest, gone) {
			t.Errorf("%s is named by a decision, yet listed as open:\n%s", gone, rest)
		}
	}
	if !strings.Contains(rest, "- **O-3** A config file") {
		t.Errorf("O-3 is still open:\n%s", rest)
	}

	// Without a (decided) decision, there is no such heading.
	if got := decidedDecisions(designDoc("v1", twoOptions, oneDecision, allCovered)); len(got) != 0 {
		t.Errorf("decidedDecisions = %q, want none", got)
	}
}
