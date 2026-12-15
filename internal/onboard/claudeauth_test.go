package onboard

import (
	"context"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func TestSecretsForFollowsThePlatformAndTheClaudeMode(t *testing.T) {
	tests := []struct {
		kind, auth string
		want       []string
	}{
		{forge.KindGitea, "", []string{"AI_BOT_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN"}},
		{forge.KindGitea, "oauth_token", []string{"AI_BOT_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN"}},
		{forge.KindGitea, "api_key", []string{"AI_BOT_TOKEN", "ANTHROPIC_API_KEY"}},
		{forge.KindGitHub, "", []string{"AI_BOT_APP_KEY", "CLAUDE_CODE_OAUTH_TOKEN", "HARNESS_REGISTRY_TOKEN"}},
		{forge.KindGitHub, "api_key", []string{"AI_BOT_APP_KEY", "ANTHROPIC_API_KEY", "HARNESS_REGISTRY_TOKEN"}},
	}
	for _, tc := range tests {
		t.Run(tc.kind+" "+tc.auth, func(t *testing.T) {
			if got := SecretsFor(tc.kind, tc.auth); !slices.Equal(got, tc.want) {
				t.Errorf("SecretsFor(%q, %q) = %v, want %v", tc.kind, tc.auth, got, tc.want)
			}
		})
	}
}

func TestRenderWritesTheClaudeModeAndItsSecret(t *testing.T) {
	cat := catalog(t)
	tests := []struct {
		name       string
		platform   forge.Platform
		dir        string
		auth       string
		wantAuth   string
		wantSecret string
		wantNot    string
	}{
		{"gitea default", forge.NewMemory(workflow.ExclusiveScopes), ".gitea", "", "oauth_token", "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY"},
		{"gitea api key", forge.NewMemory(workflow.ExclusiveScopes), ".gitea", "api_key", "api_key", "ANTHROPIC_API_KEY", "CLAUDE_CODE_OAUTH_TOKEN"},
		{"github default", githubLike{}, ".github", "", "oauth_token", "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY"},
		{"github api key", githubLike{}, ".github", "api_key", "api_key", "ANTHROPIC_API_KEY", "CLAUDE_CODE_OAUTH_TOKEN"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o := opts()
			o.ClaudeAuth = tc.auth
			proj, err := projectConfig(cat, o)
			if err != nil {
				t.Fatal(err)
			}
			files, err := Render(tc.platform, cat, proj, o, "main")
			if err != nil {
				t.Fatal(err)
			}
			got, err := project.Decode([]byte(files[".ai-harness/project.yaml"]))
			if err != nil || got.Claude.Auth != tc.wantAuth {
				t.Errorf("project.yaml claude.auth = %q, %v; want %q", got.Claude.Auth, err, tc.wantAuth)
			}
			agents := files[tc.dir+"/workflows/agents.yaml"]
			if want := "      " + tc.wantSecret + ": ${{ secrets." + tc.wantSecret + " }}\n"; !strings.Contains(agents, want) {
				t.Errorf("agents.yaml lacks %q:\n%s", want, agents)
			}
			if strings.Contains(agents, tc.wantNot) {
				t.Errorf("agents.yaml names %s, which this mode does not use:\n%s", tc.wantNot, agents)
			}
			// Only the agents job runs claude; board sync needs no credential.
			if h := files[tc.dir+"/workflows/harness.yaml"]; strings.Contains(h, "ANTHROPIC") || strings.Contains(h, "CLAUDE_CODE") {
				t.Errorf("harness.yaml carries a Claude credential:\n%s", h)
			}
		})
	}
}

// A repository whose project.yaml says nothing about claude is an oauth_token one, and an upgrade
// re-renders its workflow from that file, so rendering from a project config must follow it.
func TestRenderFollowsTheProjectConfig(t *testing.T) {
	cat := catalog(t)
	m := forge.NewMemory(workflow.ExclusiveScopes)
	base := project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 3}}
	for _, tc := range []struct{ auth, want string }{{"", "CLAUDE_CODE_OAUTH_TOKEN"}, {"api_key", "ANTHROPIC_API_KEY"}} {
		proj := base
		proj.Claude.Auth = tc.auth
		files, err := Render(m, cat, proj, opts(), "main")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(files[".gitea/workflows/agents.yaml"], "      "+tc.want+": ${{ secrets."+tc.want+" }}\n") {
			t.Errorf("claude.auth %q: agents.yaml does not pass %s", tc.auth, tc.want)
		}
	}
	bad := base
	bad.Claude.Auth = "bedrock"
	if _, err := Render(m, cat, bad, opts(), "main"); err == nil || !strings.Contains(err.Error(), "claude.auth") {
		t.Errorf("Render with claude.auth bedrock = %v, want a refusal", err)
	}
}

func TestOnboardingChecksTheSecretOfTheClaudeMode(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name, auth string
		have       []string
		want       map[string]string
		wantAbsent string
	}{
		{"default needs the token", "", []string{"AI_BOT_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN"}, map[string]string{"secret CLAUDE_CODE_OAUTH_TOKEN": "ok"}, "secret ANTHROPIC_API_KEY"},
		{"api key present", "api_key", []string{"AI_BOT_TOKEN", "ANTHROPIC_API_KEY"}, map[string]string{"secret ANTHROPIC_API_KEY": "ok"}, "secret CLAUDE_CODE_OAUTH_TOKEN"},
		{"api key missing, a token does not count", "api_key", []string{"AI_BOT_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN"}, map[string]string{"secret ANTHROPIC_API_KEY": "todo"}, "secret CLAUDE_CODE_OAUTH_TOKEN"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(true)
			f.repoSecrets = tc.have
			o := opts()
			o.ClaudeAuth = tc.auth
			rep, err := Run(ctx, f, catalog(t), o, "davidterranova")
			if err != nil {
				t.Fatal(err)
			}
			for name, want := range tc.want {
				if got := statusOf(rep, name); got != want {
					t.Errorf("%s: %s, want %s", name, got, want)
				}
			}
			if got := statusOf(rep, tc.wantAbsent); got != "missing" {
				t.Errorf("%s is checked (%s) although the mode does not use it", tc.wantAbsent, got)
			}
			var todo string
			for _, s := range rep.Steps {
				if s.Status == "todo" && strings.HasPrefix(s.Name, "secret ANTHROPIC") {
					todo = s.Detail
				}
			}
			if todo != "" && !strings.Contains(todo, "sk-ant-api03-") {
				t.Errorf("the API key help = %q", todo)
			}
		})
	}
}

func TestOnboardingRefusesAnUnknownClaudeMode(t *testing.T) {
	o := opts()
	o.ClaudeAuth = "bedrock"
	if _, err := Run(context.Background(), newFake(true), catalog(t), o, "davidterranova"); err == nil || !strings.Contains(err.Error(), "claude.auth") {
		t.Fatalf("Run = %v, want a refusal naming claude.auth", err)
	}
}
