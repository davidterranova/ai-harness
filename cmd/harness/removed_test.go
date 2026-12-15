package main

import (
	"bytes"
	"context"
	"flag"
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

func TestRemovedToolchainAndRegistryUserFlags(t *testing.T) {
	env := map[string]string{"FORGE_URL": "http://forge.invalid", "FORGE_TOKEN": "t", "FORGE_REPO": "homelab/ai-harness"}
	getenv := func(k string) string { return env[k] }
	tests := []struct {
		name string
		run  func(context.Context, []string, io.Writer, io.Writer, func(string) string) error
		args []string
		flag string
		why  string
	}{
		{"onboard --toolchain", runOnboard, []string{"--toolchain", "go", "homelab/cqrs"}, "--toolchain was removed", "--agent-container"},
		{"onboard --toolchain=", runOnboard, []string{"--toolchain=base", "homelab/cqrs"}, "--toolchain was removed", "--setup"},
		{"onboard --registry-user", runOnboard, []string{"--registry-user", "ai-bot", "homelab/cqrs"}, "--registry-user was removed", "no registry token"},
		{"upgrade --toolchain", runUpgrade, []string{"--toolchain", "go", "homelab/cqrs"}, "--toolchain was removed", "--agent-container"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			err := tt.run(context.Background(), tt.args, &out, io.Discard, getenv)
			if err == nil {
				t.Fatal("the removed flag was accepted")
			}
			for _, want := range []string{tt.flag, tt.why, "docs/releases.md"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("err = %v, want it to contain %q", err, want)
				}
			}
			if out.Len() != 0 {
				t.Errorf("nothing may run: %q", out.String())
			}
		})
	}
}

func TestVersionFlagAcceptsTheOldImageTagWithANote(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		want     string
		wantNote bool
		wantErr  string
	}{
		{"neither", nil, "v0.13.0", false, ""},
		{"version", []string{"--version", "v0.14.0"}, "v0.14.0", false, ""},
		{"image-tag", []string{"--image-tag", "v0.14.1"}, "v0.14.1", true, ""},
		{"both, the same", []string{"--version", "v0.14.0", "--image-tag", "v0.14.0"}, "v0.14.0", true, ""},
		{"both, different", []string{"--version", "v0.14.0", "--image-tag", "v0.15.0"}, "", false, "differ"},
		{"image-tag with the default version", []string{"--image-tag", Version}, Version, true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs := flag.NewFlagSet("onboard", flag.ContinueOnError)
			version := fs.String("version", Version, "")
			imageTag := fs.String("image-tag", "", "")
			if err := fs.Parse(tt.args); err != nil {
				t.Fatal(err)
			}
			var note bytes.Buffer
			got, err := versionFlag(fs, *version, *imageTag, &note)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("version = %q, %v; want %q", got, err, tt.want)
			}
			if has := strings.Contains(note.String(), "--image-tag is deprecated"); has != tt.wantNote {
				t.Errorf("deprecation note = %t, want %t (%q)", has, tt.wantNote, note.String())
			}
		})
	}
}
