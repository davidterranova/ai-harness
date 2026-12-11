package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/upgrade"
)

func TestUpgradeAll(t *testing.T) {
	opened := upgrade.Report{Opened: true, PullURL: "https://git/pr/1"}
	tests := []struct {
		name    string
		entries []upgrade.Entry
		results map[string]error
		reports map[string]upgrade.Report
		wantErr bool
		want    []string
		visited []string
	}{
		{
			name: "empty registry", wantErr: false, want: []string{"no registered repository"},
		},
		{
			name:    "all succeed, in order",
			entries: []upgrade.Entry{{File: "a.yaml", Repo: "o/a"}, {File: "b.yaml", Repo: "o/b"}},
			reports: map[string]upgrade.Report{"o/a": opened, "o/b": {}},
			want:    []string{"o/a", "pull request opened: https://git/pr/1", "o/b", "already up to date"},
			visited: []string{"o/a", "o/b"},
		},
		{
			name:    "a failure does not stop the others",
			entries: []upgrade.Entry{{File: "a.yaml", Repo: "o/a"}, {File: "b.yaml", Repo: "o/b"}, {File: "c.yaml", Repo: "o/c"}},
			results: map[string]error{"o/b": errors.New("not found")},
			reports: map[string]upgrade.Report{"o/a": opened, "o/c": opened},
			wantErr: true,
			want:    []string{"failed: not found", "1 of 3 repositories failed"},
			visited: []string{"o/a", "o/b", "o/c"},
		},
		{
			name:    "an unreadable registry file is reported by file and the run goes on",
			entries: []upgrade.Entry{{File: "bad.yaml", Err: errors.New("no repository field")}, {File: "b.yaml", Repo: "o/b"}},
			wantErr: true,
			want:    []string{"failed: bad.yaml: no repository field", "o/b"},
			visited: []string{"o/b"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var visited []string
			one := func(_ context.Context, repo string) (upgrade.Report, error) {
				visited = append(visited, repo)
				return tt.reports[repo], tt.results[repo]
			}
			var out bytes.Buffer
			err := upgradeAll(context.Background(), tt.entries, one, &out)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, want error %v", err, tt.wantErr)
			}
			for _, w := range tt.want {
				if !strings.Contains(out.String()+errString(err), w) {
					t.Errorf("output lacks %q:\n%s%v", w, out.String(), err)
				}
			}
			if strings.Join(visited, ",") != strings.Join(tt.visited, ",") {
				t.Errorf("visited %v, want %v", visited, tt.visited)
			}
		})
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestUpgradeArguments(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"both", []string{"--all", "o/r"}, "--all takes no repository"},
		{"neither", nil, "usage:"},
		{"toolchain with all", []string{"--all", "--toolchain", "go"}, "--toolchain cannot be used with --all"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := runUpgrade(context.Background(), tt.args, io.Discard, io.Discard, func(string) string { return "" })
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}
}
