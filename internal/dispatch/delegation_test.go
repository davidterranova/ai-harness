package dispatch

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"reflect"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// shippedService is a Service on the shipped catalog, logging into the returned buffer.
func shippedService(t *testing.T, runner agent.Runner, projectOff bool) (*Service, *bytes.Buffer) {
	t.Helper()
	cfg, err := agent.Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	// The forge is empty: runAgent reads it only for the deferred tickets, and there are none.
	svc := &Service{T: forge.NewMemory(nil), Agents: cfg, Runner: runner, Dir: "/w", RunURL: "https://git/run/1",
		States: &StateRunner{Project: project.Config{DelegationOff: projectOff}},
		Log:    slog.New(slog.NewTextHandler(&logs, nil))}
	return svc, &logs
}

func commentsBy(author string, bodies ...string) []forge.Comment {
	var out []forge.Comment
	for _, b := range bodies {
		out = append(out, forge.Comment{Author: author, Body: b})
	}
	return out
}

func TestRunAgentPlansDelegationFromTheFinalModel(t *testing.T) {
	const (
		fast, def, xstrong = "claude-haiku-5-5", "claude-sonnet-5-5", "claude-fable-5-2"
	)
	tests := map[string]struct {
		agent      string
		model      string // the final model; empty keeps the agent's own
		projectOff bool
		on         bool
		reason     string
		m2         string
	}{
		"implementer is strong":                 {agent: "implementer", on: true, m2: fast},
		"implementer, retry --model xstrong":    {agent: "implementer", model: xstrong, on: true, m2: def},
		"implementer, retry --model default":    {agent: "implementer", model: def, on: true, m2: fast},
		"implementer, retry --model fast":       {agent: "implementer", model: fast, reason: "fast"},
		"implementer, a model id with no alias": {agent: "implementer", model: "claude-unknown-1", reason: "no rank"},
		"project.yaml turns it off":             {agent: "implementer", projectOff: true, reason: "project.yaml"},
		"the reviewer does not delegate":        {agent: "reviewer", reason: "catalog"},
		"nor the reproducer":                    {agent: "reproducer", reason: "catalog"},
		"reviewer, retry --model xstrong":       {agent: "reviewer", model: xstrong, reason: "catalog"},
		"the catalog turns it off":              {agent: "assistant", reason: "catalog"},
		"the catalog beats project.yaml":        {agent: "assistant", projectOff: true, reason: "catalog"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			runner := &fakeRunner{res: agent.Result{Turns: 1}}
			svc, logs := shippedService(t, runner, tc.projectOff)
			a, err := svc.Agents.Agent(tc.agent)
			if err != nil {
				t.Fatal(err)
			}
			if tc.model != "" {
				a = Override{Model: tc.model}.apply(a)
			}
			res, err := svc.runAgent(context.Background(), 1, a, fixedTask("t", "t"), &resumeGate{}, "")
			if err != nil {
				t.Fatal(err)
			}
			got := runner.calls[0].Delegation
			if got.On != tc.on || got.Off != tc.reason || got.M2 != tc.m2 {
				t.Fatalf("delegation = %+v", got)
			}
			if !reflect.DeepEqual(res.Delegation, got) {
				t.Errorf("result delegation = %+v, want the run's %+v", res.Delegation, got)
			}
			wantFooter := "delegation on"
			if !tc.on {
				wantFooter = "delegation off (" + tc.reason + ")"
			}
			if f := footer(a, res, "https://git/run/1"); !strings.Contains(f, " · "+wantFooter+" · ") {
				t.Errorf("footer misses %q:\n%s", wantFooter, f)
			}
			// One structured log entry per run, which names M-2 only.
			if n := strings.Count(logs.String(), "msg=delegation"); n != 1 {
				t.Fatalf("%d delegation log entries:\n%s", n, logs)
			}
			for _, want := range []string{"agent=" + tc.agent, "m2=" + strings.TrimSpace(tc.m2)} {
				if !strings.Contains(logs.String(), want) {
					t.Errorf("log misses %q:\n%s", want, logs)
				}
			}
			if strings.Contains(logs.String(), " m1=") {
				t.Errorf("log names M-1:\n%s", logs)
			}
			if tc.reason != "" && !strings.Contains(logs.String(), `reason="`+tc.reason+`"`) && !strings.Contains(logs.String(), "reason="+tc.reason) {
				t.Errorf("log misses the reason %q:\n%s", tc.reason, logs)
			}
		})
	}
}

func TestFooterSaysWhetherAndWhatDelegated(t *testing.T) {
	a := agent.Agent{Name: "reviewer", Model: "opus", Effort: "high"}
	tests := map[string]struct {
		res   agent.Result
		wants []string
		not   []string
	}{
		"on, one model": {
			agent.Result{Turns: 2, Delegation: agent.Delegation{On: true}},
			[]string{"reviewer · opus · effort high · delegation on · 2 turns"}, nil,
		},
		"off, with the reason": {
			agent.Result{Delegation: agent.Delegation{Off: agent.ReasonProject}},
			[]string{"delegation off (project.yaml)"}, []string{"delegation on"},
		},
		"two models": {
			agent.Result{Models: []string{"haiku", "opus"}, Delegation: agent.Delegation{On: true}},
			[]string{"reviewer · opus, haiku · effort high · delegation on"}, nil,
		},
		"cost and tokens of the whole run": {
			agent.Result{CostUSD: 0.42, InputTokens: 110, OutputTokens: 45, Models: []string{"haiku", "opus"}},
			[]string{"110 in / 45 out tokens · ~$0.42"}, nil,
		},
		"no plan, as before": {
			agent.Result{Turns: 1},
			[]string{"reviewer · opus · effort high · 1 turns"}, []string{"delegation"},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got := footer(a, tc.res, "https://git/run/1")
			for _, want := range tc.wants {
				if !strings.Contains(got, want) {
					t.Errorf("footer misses %q:\n%s", want, got)
				}
			}
			for _, not := range tc.not {
				if strings.Contains(got, not) {
					t.Errorf("footer holds %q:\n%s", not, got)
				}
			}
			info, ok := ParseRun(got)
			if !ok || info.Agent != "reviewer" || info.CostUSD != tc.res.CostUSD {
				t.Errorf("ParseRun = %+v, %t", info, ok)
			}
		})
	}
}

func TestParseRunReadsFootersFromBeforeDelegation(t *testing.T) {
	old := "<sub>reviewer · claude-opus-5-5 · effort high · 12 turns · 3m1s · 120 in / 900 out tokens · ~$0.71 · v0.14.1 · [run](https://git/run/9)</sub>"
	older := "<sub>implementer · claude-sonnet-5-5 · 4 turns · 1m0s · 1 in / 2 out tokens · ~$1.50 · [run](https://git/run/8)</sub>"
	// A footer of a release where every agent delegated, with its subagent's model.
	delegated := "<sub>reviewer · claude-opus-5-5, claude-haiku-5-5 · effort high · delegation on · 9 turns · 2m0s · 50 in / 400 out tokens · ~$0.40 · v0.14.1 · [run](https://git/run/7)</sub>"
	for body, want := range map[string]RunInfo{
		old:       {Agent: "reviewer", CostUSD: 0.71},
		older:     {Agent: "implementer", CostUSD: 1.50},
		delegated: {Agent: "reviewer", CostUSD: 0.40},
	} {
		if got, ok := ParseRun(body); !ok || got != want {
			t.Errorf("ParseRun(%q) = %+v, %t, want %+v", body, got, ok, want)
		}
	}
	newer := footer(agent.Agent{Name: "reviewer", Model: "opus"}, agent.Result{CostUSD: 0.9, Models: []string{"haiku"}, Delegation: agent.Delegation{Off: agent.ReasonCatalog}}, "https://git/run/1")
	comments := commentsBy("ai-bot", old, older, delegated, newer)
	if got := botService().spentOn(1, comments); got < 3.51-1e-9 || got > 3.51+1e-9 {
		t.Errorf("spentOn = %v, want 0.71 + 1.50 + 0.40 + 0.90 (the new footer's whole-run cost)", got)
	}
}

func TestPlaceholderSaysWhetherTheRunDelegates(t *testing.T) {
	svc, _ := shippedService(t, &fakeRunner{}, false)
	implementer, _ := svc.Agents.Agent("implementer")
	if got := svc.placeholderLine(implementer); !strings.Contains(got, "delegation on (M-2 claude-haiku-5-5)") || strings.Contains(got, "M-1") {
		t.Errorf("placeholder = %s", got)
	}
	for _, name := range []string{"refiner", "challenger", "architect", "reproducer", "reviewer", "assistant"} {
		a, _ := svc.Agents.Agent(name)
		if got := svc.placeholderLine(a); !strings.Contains(got, "delegation off (catalog)") {
			t.Errorf("%s: placeholder = %s", name, got)
		}
	}
}
