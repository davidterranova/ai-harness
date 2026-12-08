package main

import (
	"slices"
	"testing"
)

func TestEnvWithout(t *testing.T) {
	got := envWithout([]string{"GITEA_TOKEN=x", "GITEA_TOKEN_EXTRA=y", "PATH=/bin", "CLAUDE_CODE_OAUTH_TOKEN=z"}, "GITEA_TOKEN")
	want := []string{"GITEA_TOKEN_EXTRA=y", "PATH=/bin", "CLAUDE_CODE_OAUTH_TOKEN=z"}
	if !slices.Equal(got, want) {
		t.Fatalf("envWithout = %v, want %v", got, want)
	}
}
