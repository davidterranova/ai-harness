package main

import (
	"context"
	"slices"
	"testing"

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
