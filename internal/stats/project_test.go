package stats

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// unreadable is a repository whose files cannot be read.
type unreadable struct{ *forge.Memory }

func (unreadable) FileContent(context.Context, string, string) (string, string, error) {
	return "", "", errors.New("HTTP 500")
}

// TestReadProject: the repository's budget comes from project.yaml on the default branch; without a
// valid one, the harness default applies and a warning says so (AC-14).
func TestReadProject(t *testing.T) {
	tests := []struct {
		name    string
		content string // "" for no file
		broken  bool
		budget  *float64
		warn    string
	}{
		{"a budget", "limits:\n  ticket_budget_usd: 12\n", false, ptr(12), ""},
		{"no budget", "workflows:\n  default: feature\n", false, nil, ""},
		{"no file", "", false, nil, "no project.yaml on the default branch"},
		{"an invalid file", "limits: [", false, nil, "project.yaml is invalid"},
		{"a file that cannot be read", "", true, nil, "project.yaml cannot be read"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			if tt.content != "" {
				mem.SetFile("main", ProjectFile, tt.content)
			}
			var f ProjectFiles = mem
			if tt.broken {
				f = unreadable{mem}
			}
			var logs strings.Builder
			cfg := ReadProject(context.Background(), f, slog.New(slog.NewTextHandler(&logs, nil)))
			if got := cfg.TicketBudgetUSD; (got == nil) != (tt.budget == nil) || (got != nil && *got != *tt.budget) {
				t.Errorf("budget %v, want %v", got, tt.budget)
			}
			if tt.warn == "" && logs.Len() > 0 || tt.warn != "" && (!strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), tt.warn)) {
				t.Errorf("log:\n%s\nwant %q", logs.String(), tt.warn)
			}
		})
	}
}

func ptr(v float64) *float64 { return &v }
