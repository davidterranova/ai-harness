package dispatch

import (
	"bytes"
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// forRepo applies a repository's settings to the agents, as cmd/harness does once it has read
// project.yaml.
func forRepo(t *testing.T, agents agent.Config, proj project.Config) agent.Config {
	t.Helper()
	merged, err := agents.ForRepo(proj.Repo())
	if err != nil {
		t.Fatal(err)
	}
	return merged
}

// projectYAML decodes the settings of a project.yaml.
func projectYAML(t *testing.T, raw string) project.Config {
	t.Helper()
	proj, err := project.Decode([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return proj
}

// AC-1, AC-2, AC-34: `/ai ask` runs the assistant with the repository's claude.defaults and
// agents.assistant, and its footer shows the effort; without project.yaml, with claude.yaml's.
func TestAskRunsWithTheRepositorysSettings(t *testing.T) {
	tests := []struct {
		name    string
		project string // "" for a repository without project.yaml
		effort  string
		turns   int
		footer  string
	}{
		{"no project.yaml", "", "", 5, "assistant · claude-sonnet-5-5 · delegation"},
		{"claude.defaults.effort", "claude: { defaults: { effort: medium } }\n", "medium", 5, "assistant · claude-sonnet-5-5 · effort medium"},
		{"agents.assistant", "claude: { defaults: { effort: medium } }\nagents: { assistant: { effort: low, max_turns: 7 } }\n", "low", 7, "assistant · claude-sonnet-5-5 · effort low"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &fakeRunner{res: agent.Result{Text: "It is in main.go."}}
			mem, svc := setup(t, runner)
			if tt.project != "" {
				svc.Agents = forRepo(t, svc.Agents, projectYAML(t, tt.project))
			}
			mem.AddIssue(5, true)
			reply := command(t, mem, svc, "/ai ask where is main?")
			if len(runner.calls) != 1 {
				t.Fatalf("runs = %d, want 1", len(runner.calls))
			}
			a := runner.calls[0].Agent
			if a.Effort != tt.effort || a.MaxTurns != tt.turns {
				t.Errorf("assistant effort %q, turns %d; want %q, %d", a.Effort, a.MaxTurns, tt.effort, tt.turns)
			}
			args := agent.Args(runner.calls[0], agent.InputFiles{})
			if i := slices.Index(args, "--effort"); (tt.effort == "") != (i < 0) || (i >= 0 && args[i+1] != tt.effort) {
				t.Errorf("CLI args %v, want effort %q", args, tt.effort)
			}
			if !strings.Contains(reply, tt.footer) {
				t.Errorf("footer misses %q:\n%s", tt.footer, reply)
			}
		})
	}
}

// AC-8, AC-12, AC-13, AC-33: `--model` resolves against the repository's aliases, the flag help lists
// them, and an override recorded before they changed keeps its model id.
func TestModelFlagsUseTheRepositorysAliases(t *testing.T) {
	ctx := context.Background()
	mem, svc := setup(t, &fakeRunner{res: agent.Result{Text: "ok"}})
	svc.Agents = forRepo(t, svc.Agents, projectYAML(t, "claude: { models: { default: claude-sonnet-9, huge: claude-huge-1 } }\n"))
	for flag, want := range map[string]string{"--model default x": "claude-sonnet-9", "--model huge x": "claude-huge-1"} {
		if o, _, err := svc.parseOverride(flag); err != nil || o.Model != want {
			t.Errorf("parseOverride(%q) = %+v, %v; want model %s", flag, o, err, want)
		}
	}
	mem.AddIssue(5, true)
	reply := command(t, mem, svc, "/ai ask --model nope where is main?")
	if !strings.Contains(reply, "`huge`") || !strings.Contains(reply, "nothing was done") {
		t.Errorf("the flag help lists the repository's aliases:\n%s", reply)
	}

	// An override recorded with the id the alias had then.
	recorded := Override{Model: "claude-sonnet-5-5"}.note("assistant", Command{CommentID: 9, Author: "dev"})
	got, ok, err := svc.pendingOverride(ctx, forge.Issue{Number: 5}, []forge.Comment{{ID: 1, Author: "ai-bot", Body: recorded}}, "assistant")
	if err != nil || !ok || got.Model != "claude-sonnet-5-5" {
		t.Errorf("pendingOverride = %+v, %t, %v; want the recorded id", got, ok, err)
	}
}

// grantRecordRe finds the model and effort of a grant record.
var grantRecordRe = regexp.MustCompile(` model=\S* effort=\S*`)

// EC-13, AC-40, A-15: the first run of a fix part a grant opened uses the model id the grant recorded,
// whatever the aliases are by then; an edit of the part's body that swaps the id is ignored, and a
// grant record of an engine before the flags were recorded keeps the check that resolves `--model`.
func TestAFixPartKeepsTheGrantsModel(t *testing.T) {
	const harnessClaude = "auth: { mode: oauth_token }\nmodels: { default: claude-sonnet-5-5, strong: claude-opus-5-5 }\ndefaults: { model: default, max_turns: 5, timeout: 1m }\n"
	load := func(t *testing.T, claude string) agent.Config {
		t.Helper()
		cfg, err := agent.Load(fsys(map[string]string{
			"claude.yaml":             claude,
			"agents/refiner.yaml":     "name: refiner\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, refine: true }\n",
			"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
			"agents/reviewer.yaml":    "name: reviewer\nprompt: p.md\ntools: { allow: [Read] }\ncan: { review: true }\n",
		}))
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	replaced := func(t *testing.T, _ *forge.Memory, svc *Service) {
		svc.Agents = forRepo(t, load(t, harnessClaude), projectYAML(t, "claude: { models: { strong: claude-strong-9 } }\n"))
	}
	removed := func(t *testing.T, _ *forge.Memory, svc *Service) {
		svc.Agents = load(t, strings.Replace(harnessClaude, ", strong: claude-opus-5-5", "", 1))
	}
	swapped := func(t *testing.T, mem *forge.Memory, _ *Service) {
		part := onlyPart(t, mem)
		body := strings.Replace(part.Body, "model=claude-opus-5-5", "model=claude-fable-5-2", 1)
		if err := mem.EditIssueBody(context.Background(), part.Number, body); err != nil {
			t.Fatal(err)
		}
	}
	legacy := func(t *testing.T, mem *forge.Memory, _ *Service) {
		comments, _ := mem.ListComments(context.Background(), 5)
		for _, c := range comments {
			if e, ok := reviewRecord(c, mem.Bot, 5); ok && e.Kind == reviewEventGrant {
				if err := mem.EditComment(context.Background(), c.ID, grantRecordRe.ReplaceAllString(c.Body, "")); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	tests := []struct {
		name    string
		change  []func(*testing.T, *forge.Memory, *Service)
		model   string
		effort  string
		ignored bool
	}{
		{"the aliases as they were", nil, "claude-opus-5-5", "low", false},
		{"the alias replaced", []func(*testing.T, *forge.Memory, *Service){replaced}, "claude-opus-5-5", "low", false},
		{"the alias removed", []func(*testing.T, *forge.Memory, *Service){removed}, "claude-opus-5-5", "low", false},
		{"the body's id swapped", []func(*testing.T, *forge.Memory, *Service){swapped}, "claude-sonnet-5-5", "", true},
		{"an older grant record, the aliases as they were", []func(*testing.T, *forge.Memory, *Service){legacy}, "claude-opus-5-5", "low", false},
		{"an older grant record, the alias replaced", []func(*testing.T, *forge.Memory, *Service){legacy, replaced}, "claude-sonnet-5-5", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc, runner, _ := stoppedWithFixParts(t)
			svc.Agents = load(t, harnessClaude)
			if reply := command(t, mem, svc, "/ai retry --rounds 2 --model strong --effort low"); !strings.Contains(reply, "granted") {
				t.Fatalf("reply:\n%s", reply)
			}
			for _, change := range tt.change {
				change(t, mem, svc)
			}
			var logs bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
			part := onlyPart(t, mem)
			runs := len(runner.agents)
			_, _ = svc.RunState(ctx, part.Number)
			if len(runner.agents) != runs+1 {
				t.Fatalf("the implementer did not run on #%d", part.Number)
			}
			if a := runner.agents[runs]; a.Name != "implementer" || a.Model != tt.model || a.Effort != tt.effort {
				t.Errorf("run on #%d: %s, model %s, effort %q; want model %s, effort %q", part.Number, a.Name, a.Model, a.Effort, tt.model, tt.effort)
			}
			if got := strings.Contains(logs.String(), "no grant asked for"); got != tt.ignored {
				t.Errorf("logged the ignored override: %t, want %t:\n%s", got, tt.ignored, logs.String())
			}
		})
	}
}
