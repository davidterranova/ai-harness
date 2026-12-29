package dispatch

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

const (
	guidelinesHeading = "## Repository guidelines"
	guidelinesPart    = " · repository guidelines · "
)

// withGuidelines sets guidelines (agent -> text) on the agents, as cmd/harness does at the start of a job.
func withGuidelines(t *testing.T, agents agent.Config, texts map[string]string) agent.Config {
	t.Helper()
	repo := fstest.MapFS{}
	for name, text := range texts {
		repo["guidelines/"+name+".md"] = &fstest.MapFile{Data: []byte(text)}
	}
	out, err := agents.WithGuidelines(repo, ".ai-harness")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// checkoutWith is a checkout whose branch holds text as every agent's guidelines.
func checkoutWith(t *testing.T, text string) string {
	t.Helper()
	dir := t.TempDir()
	guidelines := filepath.Join(dir, ".ai-harness", "guidelines")
	if err := os.MkdirAll(guidelines, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"implementer.md", "reviewer.md"} {
		if err := os.WriteFile(filepath.Join(guidelines, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// AC-1, AC-4, AC-5, AC-11: across an implementer's and a reviewer's run, the reviewer alone gets its
// guidelines, as loaded at the start of the job, never those of the branch in the checkout.
func TestOnlyTheNamedAgentGetsItsGuidelines(t *testing.T) {
	tests := map[string]struct {
		loaded map[string]string
		want   string // how the reviewer's prompt ends; "" for the harness's prompt alone
	}{
		"AC-1, AC-4: the branch changes them": {map[string]string{"reviewer": "TEXT A"}, "\n\nTEXT A"},
		"AC-5: the branch adds them":          {nil, ""},
		"AC-11: only whitespace":              {map[string]string{"reviewer": " \n\t"}, ""},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			runner := &scriptRunner{replies: []agent.Result{
				{Text: "COMMIT: build: add a Makefile (#4)\n\nAdds the targets."},
				{Text: "Looks right.\n\nVERDICT: approve"},
			}}
			mem, svc, _ := reviewSetup(t, runner)
			svc.Agents = withGuidelines(t, svc.Agents, tc.loaded)
			svc.Dir = checkoutWith(t, "TEXT B")
			for range 2 {
				if ran, err := svc.RunState(context.Background(), 4); err != nil || !ran {
					t.Fatalf("RunState = %t, %v", ran, err)
				}
			}
			implementer, reviewer := runner.agents[0], runner.agents[1]
			if implementer.Name != "implementer" || implementer.SystemPrompt() != implementer.Prompt {
				t.Errorf("the implementer's prompt = %q", implementer.SystemPrompt())
			}
			got := reviewer.SystemPrompt()
			if reviewer.Name != "reviewer" || !strings.HasSuffix(got, tc.want) || strings.Contains(got, "TEXT B") {
				t.Errorf("the reviewer's prompt = %q, want it to end with %q", got, tc.want)
			}
			if tc.want == "" && got != reviewer.Prompt {
				t.Errorf("the reviewer's prompt = %q, want the harness's %q", got, reviewer.Prompt)
			}
			reviews, err := mem.ListReviews(context.Background(), mem.Pulls[0].Number)
			if err != nil || len(reviews) != 1 {
				t.Fatalf("reviews = %+v, %v; want one", reviews, err)
			}
			if c := reviews[0].Body; !strings.Contains(c, "<sub>reviewer · ") || strings.Contains(c, guidelinesPart) != (tc.want != "") {
				t.Errorf("the reviewer's footer says %q: want %t in\n%s", guidelinesPart, tc.want != "", c)
			}
		})
	}
}

// AC-2: the guidelines come after the prompt of the workflow state and the question rules.
func TestGuidelinesFollowTheStatesPromptAndTheQuestionRules(t *testing.T) {
	agents, err := agent.Load(fsys(map[string]string{
		"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
		"prompts/state.md":        "STATE PROMPT",
	}))
	if err != nil {
		t.Fatal(err)
	}
	agents = withGuidelines(t, agents, map[string]string{"implementer": "OUR RULES"})
	for _, promptFile := range []string{"prompts/state.md", askFirstPrompt} {
		a, err := questionRules(agents, &workflow.Hook{Agent: "implementer", Prompt: promptFile}, decideForAll.PolicyAt("standard"))
		if err != nil {
			t.Fatal(err)
		}
		got := a.SystemPrompt()
		if !strings.HasPrefix(got, strings.TrimRight(a.Prompt, "\n")+"\n\n"+guidelinesHeading) || !strings.HasSuffix(got, "\n\nOUR RULES") {
			t.Errorf("%s: system prompt = %q, want the guidelines last", promptFile, got)
		}
		if !strings.Contains(a.Prompt, questionsRules) {
			t.Errorf("%s: the harness's prompt %q lacks the question rules", promptFile, a.Prompt)
		}
	}
}

// AC-6, AC-13: a check retry, a turn-limit resume and a cold run after a failed resume keep the
// guidelines the job started with, and the footer says so, also when the run fails.
func TestRetriesAndResumesKeepTheGuidelines(t *testing.T) {
	tests := map[string]struct {
		steps  []runStep
		checks CheckRunner
		failed bool
	}{
		"a check retry": {
			steps:  []runStep{finished(implementerReport, sess1, 5, 1), finished(implementerReport, sess1, 3, 1)},
			checks: checksFailing(1),
		},
		"a turn-limit resume": {steps: []runStep{atTurnLimit("implementer", sess1, 5, 1), finished(implementerReport, sess1, 3, 1)}},
		"a cold run after a failed resume": {
			steps:  []runStep{finished(implementerReport, sess1, 5, 1), resumeFails("implementer", 0.02), finished(implementerReport, sess2, 3, 1)},
			checks: checksFailing(1),
		},
		"AC-13: a failed run": {
			steps:  []runStep{atTurnLimit("implementer", sess1, 5, 1), atTurnLimit("implementer", sess1, 3, 1)},
			failed: true,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			runner := &stepRunner{steps: tc.steps}
			mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"x.go"}}}, tc.checks)
			svc.Agents = withGuidelines(t, svc.Agents, map[string]string{"implementer": "TEXT A"})
			svc.Dir = checkoutWith(t, "TEXT B")
			if _, err := svc.RunState(context.Background(), 4); err != nil {
				t.Fatal(err)
			}
			if len(runner.reqs) != len(tc.steps) {
				t.Fatalf("%d calls, want %d", len(runner.reqs), len(tc.steps))
			}
			for i, req := range runner.reqs {
				if got := req.Agent.SystemPrompt(); !strings.HasSuffix(got, "\n\nTEXT A") || strings.Contains(got, "TEXT B") {
					t.Errorf("call %d: system prompt = %q", i, got)
				}
			}
			c := lastComment(mem, 4)
			if !strings.Contains(c, "<sub>implementer · ") || !strings.Contains(c, guidelinesPart) {
				t.Errorf("the footer does not mention the guidelines:\n%s", c)
			}
			if got := strings.Contains(c, "agent stopped:"); got != tc.failed {
				t.Errorf("a failure comment: %t, want %t:\n%s", got, tc.failed, c)
			}
		})
	}
}

// AC-12: in a comment that reports two agents, each footer speaks for its own agent.
func TestEachFooterSpeaksForItsOwnAgent(t *testing.T) {
	for _, guided := range []string{"refiner", "challenger"} {
		t.Run(guided, func(t *testing.T) {
			runner := &roleRunner{replies: map[string][]agent.Result{"refiner": {firstReport}, "challenger": {noFindings}}}
			mem, svc := challengeSetup(t, runner, true)
			svc.Agents = withGuidelines(t, svc.Agents, map[string]string{guided: "OUR RULES"})
			if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			footers := map[string]string{}
			for line := range strings.Lines(lastComment(mem, 5)) {
				for _, name := range []string{"refiner", "challenger"} {
					if strings.HasPrefix(line, "<sub>"+name+" · ") {
						footers[name] = line
					}
				}
			}
			if len(footers) != 2 {
				t.Fatalf("footers = %q, want the refiner's and the challenger's", footers)
			}
			for name, f := range footers {
				if got := strings.Contains(f, guidelinesPart); got != (name == guided) {
					t.Errorf("the %s's footer mentions guidelines: %t\n%s", name, got, f)
				}
			}
		})
	}
}

// AC-14: a real footer without a record reads the same with and without the mention, which sits after
// the delegation and before the resumes.
func TestAFooterWithGuidelinesReadsTheSame(t *testing.T) {
	a := agent.Agent{Name: "reviewer", Model: "claude-opus-5-6", Effort: "high"}
	res := agent.Result{Turns: 28, Duration: time.Minute, CostUSD: 2.1, Segments: make([]agent.Result, 1),
		Delegation: agent.Delegation{Off: agent.ReasonCatalog}}
	const link = "https://git/run/7"
	plain := footer(a, res, link)
	a.Guidelines = "OUR RULES"
	guided := footer(a, res, link)
	if strings.Replace(guided, guidelinesPart, " · ", 1) != plain || !strings.Contains(guided, "delegation off (catalog)"+guidelinesPart+"resumed ×1") {
		t.Fatalf("footers\n%s\n%s", plain, guided)
	}
	want, ok, err := usage.Read(plain)
	if !ok || err != nil {
		t.Fatalf("Read(plain) = %t, %v", ok, err)
	}
	got, ok, err := usage.Read(guided)
	if !ok || err != nil || got.Agent != want.Agent || got.CostUSD != want.CostUSD || got.Engine != want.Engine || got.Failed != want.Failed {
		t.Errorf("Read = %+v, %t, %v; want %+v", got, ok, err, want)
	}
	if !strings.HasSuffix(got.Key, "[run]("+link+")</sub>") {
		t.Errorf("the run's key %q lacks the run link", got.Key)
	}
}

// AC-17: the weekly retro gets retro.md.
func TestTheRetroGetsItsGuidelines(t *testing.T) {
	runner := &retroRunner{replies: []retroReply{retroSays("RETRO: none — nothing recurred")}}
	mem, svc := retroSetup(t, runner)
	svc.Agents = withGuidelines(t, svc.Agents, map[string]string{"retro": "OUR RULES"})
	svc.Retro(context.Background(), retroDigest, retroInput(), false)
	if len(runner.calls) != 1 || !strings.HasSuffix(runner.calls[0].Agent.SystemPrompt(), "\n\nOUR RULES") {
		t.Fatalf("calls = %+v, want one with the guidelines", runner.calls)
	}
	if c := lastComment(mem, retroDigest); !strings.Contains(c, guidelinesPart) {
		t.Errorf("the footer does not mention the guidelines:\n%s", c)
	}
}
