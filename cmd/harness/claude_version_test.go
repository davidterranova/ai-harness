package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const claudeVersionFixture = "cli: { version: 9.8.7 }\nauth: { mode: oauth_token, secret: T }\nmodels: { default: claude-sonnet-5-5 }\ndefaults: { model: default, max_turns: 5, timeout: 1m }\n"

func TestRunClaudeVersion(t *testing.T) {
	pinned := t.TempDir()
	if err := os.WriteFile(filepath.Join(pinned, "claude.yaml"), []byte(claudeVersionFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	unpinned := t.TempDir()
	if err := os.WriteFile(filepath.Join(unpinned, "claude.yaml"), []byte(strings.Replace(claudeVersionFixture, "cli: { version: 9.8.7 }\n", "", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		args    []string
		home    string
		want    string
		wantErr string
	}{
		{name: "from --harness", args: []string{"claude-version", "--harness", pinned}, want: "9.8.7\n"},
		{name: "from HARNESS_HOME", args: []string{"claude-version"}, home: pinned, want: "9.8.7\n"},
		{name: "not pinned", args: []string{"claude-version", "--harness", unpinned}, wantErr: "cli.version is not set"},
		{name: "no catalog", args: []string{"claude-version", "--harness", filepath.Join(pinned, "missing")}, wantErr: "claude.yaml"},
		{name: "positional", args: []string{"claude-version", "x"}, wantErr: `"x"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			getenv := func(k string) string {
				if k == "HARNESS_HOME" {
					return tt.home
				}
				return ""
			}
			err := run(context.Background(), tt.args, &stdout, &stderr, getenv)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || stdout.Len() != 0 {
					t.Fatalf("err = %v, stdout = %q, want %q and no output", err, stdout.String(), tt.wantErr)
				}
				return
			}
			if err != nil || stdout.String() != tt.want {
				t.Fatalf("err = %v, stdout = %q, want %q", err, stdout.String(), tt.want)
			}
		})
	}
}

// The catalog this repository ships pins a version, so `harness validate` and install.sh work.
func TestPublishedCatalogPinsTheCLI(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := run(context.Background(), []string{"claude-version", "--harness", filepath.Join("..", "..", "harness")}, &stdout, &stderr, func(string) string { return "" })
	if err != nil || strings.Count(stdout.String(), ".") != 2 {
		t.Fatalf("err = %v, stdout = %q, want a version", err, stdout.String())
	}
}
