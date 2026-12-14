package main

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
)

func TestRemovedRegistryFlag(t *testing.T) {
	env := map[string]string{"FORGE_URL": "http://forge.invalid", "FORGE_TOKEN": "t", "FORGE_REPO": "homelab/ai-harness"}
	getenv := func(k string) string { return env[k] }
	tests := []struct {
		name string
		run  func(context.Context, []string, io.Writer, io.Writer, func(string) string) error
		args []string
	}{
		{"digest", runDigest, []string{"--registry", "projects", "--dry-run"}},
		{"digest, flag last", runDigest, []string{"--dry-run", "--registry=/tmp/repo/projects"}},
		{"workflows", runWorkflows, []string{"--registry", "projects"}},
		{"onboard", runOnboard, []string{"--registry", "projects", "homelab/cqrs"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			err := tt.run(context.Background(), tt.args, &out, io.Discard, getenv)
			if err == nil || !strings.Contains(err.Error(), "--registry was removed") || !strings.Contains(err.Error(), "docs/releases.md") {
				t.Fatalf("err = %v", err)
			}
			if out.Len() != 0 {
				t.Errorf("nothing may run: %q", out.String())
			}
		})
	}
}
