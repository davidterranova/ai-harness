package main

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestEnvWithout(t *testing.T) {
	got := envWithout([]string{"GITEA_TOKEN=x", "GITEA_TOKEN_EXTRA=y", "PATH=/bin", "CLAUDE_CODE_OAUTH_TOKEN=z"}, "GITEA_TOKEN")
	want := []string{"GITEA_TOKEN_EXTRA=y", "PATH=/bin", "CLAUDE_CODE_OAUTH_TOKEN=z"}
	if !slices.Equal(got, want) {
		t.Fatalf("envWithout = %v, want %v", got, want)
	}
}

// Agents and the checks they run get the environment without the platform token, whichever name
// the job set it under (D5): FORGE_TOKEN now, GITEA_TOKEN in repositories onboarded before Inc 9.
func TestAgentsNeverGetThePlatformToken(t *testing.T) {
	env := []string{"FORGE_TOKEN=f", "GITEA_TOKEN=g", "FORGE_URL=https://git", "PATH=/bin", "CLAUDE_CODE_OAUTH_TOKEN=c"}
	got := envWithout(env, forge.TokenVars...)
	want := []string{"FORGE_URL=https://git", "PATH=/bin", "CLAUDE_CODE_OAUTH_TOKEN=c"}
	if !slices.Equal(got, want) {
		t.Fatalf("agent environment = %v, want %v", got, want)
	}
}

func TestOpenForge(t *testing.T) {
	env := map[string]string{"GITEA_URL": "https://git.example.com", "GITEA_TOKEN": "t", "GITEA_REPO": "homelab/cqrs"}
	cfg, err := forgeConfig(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Exclusive, []string{"status", "workflow", "ai"}) {
		t.Errorf("exclusive scopes = %v", cfg.Exclusive)
	}
	f, err := openForge(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if f.Kind() != forge.KindGitea || f.Repo() != "homelab/cqrs" || f.RunURL("7") != "https://git.example.com/homelab/cqrs/actions/runs/7" {
		t.Errorf("forge = %s %s %s", f.Kind(), f.Repo(), f.RunURL("7"))
	}

	cfg.Kind, cfg.URL = forge.KindGitHub, "https://github.com"
	gh, err := openForge(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if gh.Kind() != forge.KindGitHub || gh.CIDir() != ".github" || gh.RunURL("7") != "https://github.com/homelab/cqrs/actions/runs/7" {
		t.Errorf("github forge = %s %s %s", gh.Kind(), gh.CIDir(), gh.RunURL("7"))
	}
	if _, ok := gh.Boards(); ok {
		t.Error("the github forge has boards")
	}
	admin, err := openAdmin(cfg)
	if err != nil || admin.CIDir() != ".github" {
		t.Errorf("a GitHub admin: %v", err)
	}
	if _, err := defaultBot(context.Background(), admin); err == nil {
		t.Error("a GitHub bot named without the App's id and key")
	}
}

// Only a job that asks for it installs the CLI: the runner image and a workstation have their own.
func TestClaudeRunnerInstallsTheCLIOnlyWhenAsked(t *testing.T) {
	tests := []struct {
		name, install, pin string
		wantVersion        string // of the installer; empty when there is none
		wantErr            string
	}{
		{"not asked", "", "2.1.339", "", ""},
		{"asked", "true", "2.1.339", "2.1.339", ""},
		{"asked, nothing pinned", "true", "", "", "pins no cli.version"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{"CLAUDE_CODE_OAUTH_TOKEN": "sk-ant-oat01-a", "HOME": "/home/x", "HARNESS_INSTALL_CLAUDE": tc.install}
			r := claudeRunner(agent.Claude{AuthMode: agent.AuthOAuthToken, CLIVersion: tc.pin}, "", []string{"FORGE_TOKEN=g", "A=b"},
				func(k string) string { return env[k] }, slog.New(slog.NewTextHandler(io.Discard, nil)))
			if tc.wantErr != "" {
				if f, ok := r.(agent.FailingRunner); !ok || !strings.Contains(f.Err.Error(), tc.wantErr) {
					t.Fatalf("runner = %#v, want a failing runner: %q", r, tc.wantErr)
				}
				return
			}
			in := r.(*agent.ClaudeCLI).Installer
			if tc.wantVersion == "" {
				if in != nil {
					t.Fatalf("installer = %+v, want none", in)
				}
				return
			}
			if in == nil || in.Version != tc.wantVersion || in.Home != "/home/x" || !slices.Equal(in.Env, []string{"A=b"}) {
				t.Fatalf("installer = %+v, want version %s, without the platform token", in, tc.wantVersion)
			}
		})
	}
}

// The repository's claude.auth wins over the harness's default, and the runner holds the secret of
// the mode that results.
func TestClaudeRunnerFollowsTheProjectsAuth(t *testing.T) {
	const oauth, apiKey = "sk-ant-oat01-a", "sk-ant-api03-a"
	catalog := agent.Claude{AuthMode: agent.AuthOAuthToken}
	tests := []struct {
		name, projectAuth string
		env               map[string]string
		wantAuth          string // the mode the runner is built for; empty when the runs must fail
		wantErr           string
	}{
		{"default mode, token set", "", map[string]string{"CLAUDE_CODE_OAUTH_TOKEN": oauth}, agent.AuthOAuthToken, ""},
		{"project asks for an api key", "api_key", map[string]string{"ANTHROPIC_API_KEY": apiKey, "CLAUDE_CODE_OAUTH_TOKEN": oauth}, agent.AuthAPIKey, ""},
		{"project asks for an api key, only a token is set", "api_key", map[string]string{"CLAUDE_CODE_OAUTH_TOKEN": oauth}, "", "ANTHROPIC_API_KEY variable is empty in this job"},
		{"default mode, an api key in the token's place", "", map[string]string{"CLAUDE_CODE_OAUTH_TOKEN": apiKey}, "", "does not start with sk-ant-oat01-"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			getenv := func(k string) string { return tc.env[k] }
			r := claudeRunner(catalog, tc.projectAuth, []string{"GITEA_TOKEN=g"}, getenv, slog.New(slog.NewTextHandler(io.Discard, nil)))
			if tc.wantErr != "" {
				f, ok := r.(agent.FailingRunner)
				if !ok || !strings.Contains(f.Err.Error(), tc.wantErr) {
					t.Fatalf("runner = %#v, want a failing runner: %q", r, tc.wantErr)
				}
				return
			}
			cli, ok := r.(*agent.ClaudeCLI)
			if !ok || cli.Auth != tc.wantAuth {
				t.Fatalf("runner = %#v, want a Claude CLI with auth %s", r, tc.wantAuth)
			}
			if slices.Contains(cli.Env, "GITEA_TOKEN=g") {
				t.Errorf("the platform token reaches the agent: %v", cli.Env)
			}
		})
	}
}
