package main

import (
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
