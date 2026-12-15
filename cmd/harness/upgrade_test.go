package main

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
)

func TestUpgradeArguments(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"no repository", nil, []string{"usage: harness upgrade [flags] <owner>/<repository>"}},
		{"not owner/repo", []string{"cqrs"}, []string{"usage:"}},
		{"two repositories", []string{"o/a", "o/b"}, []string{"usage:"}},
		{"--all", []string{"--all"}, []string{"--all was removed", "docs/releases.md"}},
		{"--all with a repository", []string{"--all", "o/r"}, []string{"--all was removed"}},
		{"--registry", []string{"--registry", "projects", "o/r"}, []string{"--registry was removed", "harness upgrade <owner>/<repository>"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := runUpgrade(context.Background(), tt.args, io.Discard, io.Discard, func(string) string { return "" })
			for _, w := range tt.want {
				if err == nil || !strings.Contains(err.Error(), w) {
					t.Fatalf("err = %v, want %q", err, w)
				}
			}
		})
	}
}

func TestUpgradeVersionAndTheOldImageTag(t *testing.T) {
	var stderr bytes.Buffer
	_ = runUpgrade(context.Background(), []string{"--image-tag", "v0.14.1", "o/r"}, io.Discard, &stderr, func(string) string { return "" })
	if !strings.Contains(stderr.String(), "--image-tag is deprecated and will be removed: use --version") {
		t.Errorf("--image-tag is accepted with a note, stderr = %q", stderr.String())
	}

	err := runUpgrade(context.Background(), []string{"--version", "v0.14.0", "--image-tag", "v0.15.0", "o/r"}, io.Discard, io.Discard, func(string) string { return "" })
	if err == nil || !strings.Contains(err.Error(), "differ") {
		t.Errorf("err = %v, want the two flags to differ", err)
	}

	stderr.Reset()
	_ = runUpgrade(context.Background(), []string{"--version", "v0.14.1", "o/r"}, io.Discard, &stderr, func(string) string { return "" })
	if strings.Contains(stderr.String(), "deprecated") {
		t.Errorf("--version needs no note, stderr = %q", stderr.String())
	}
}
