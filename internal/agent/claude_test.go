package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A job deadline that stops the CLI must hand control back even when a child process of the CLI
// keeps its output open.
func TestClaudeCLIReturnsAtTheDeadlineDespiteAChildHoldingTheOutput(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\nsleep 5 &\nexec sleep 5\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cli := &ClaudeCLI{Bin: bin, WaitDelay: 100 * time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := cli.Run(ctx, Request{Agent: Agent{Name: "x", Timeout: time.Hour}, Task: "t", Dir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v, want a timeout", err)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("Run returned after %s, want it to stop at the deadline", took)
	}
}

// The CLI the engine starts holds the credential of the repository's mode and not the other one,
// which it would prefer (ANTHROPIC_API_KEY wins over a subscription token).
func TestClaudeCLIChildGetsOnlyTheChosenCredential(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\nprintf '{\"type\":\"result\",\"result\":\"oauth=%s key=%s\"}\\n' \"${CLAUDE_CODE_OAUTH_TOKEN-unset}\" \"${ANTHROPIC_API_KEY-unset}\"\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=/usr/bin:/bin", "CLAUDE_CODE_OAUTH_TOKEN=tok", "ANTHROPIC_API_KEY=key"}
	tests := map[string]struct{ auth, want string }{
		AuthOAuthToken: {AuthOAuthToken, "oauth=tok key=unset"},
		AuthAPIKey:     {AuthAPIKey, "oauth=unset key=key"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			res, err := (&ClaudeCLI{Bin: bin, Env: env, Auth: tc.auth}).Run(context.Background(), Request{Agent: Agent{Name: "x", Timeout: time.Minute}, Task: "t", Dir: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			if res.Text != tc.want {
				t.Errorf("child saw %q, want %q", res.Text, tc.want)
			}
		})
	}
}
