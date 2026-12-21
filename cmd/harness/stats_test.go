package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func TestStatsFlags(t *testing.T) {
	now := time.Date(2026, 12, 18, 9, 30, 0, 0, time.UTC)
	getenv := func(k string) string {
		if k == "HARNESS_HOME" {
			return "/opt/harness"
		}
		return ""
	}
	tests := []struct {
		name  string
		args  []string
		want  statsFlags
		error string // the start of the error, "" for none
	}{
		{"the defaults", nil, statsFlags{since: now.AddDate(0, 0, -7), format: "md", harnessDir: "/opt/harness"}, ""},
		{"a date", []string{"--since", "2026-12-01", "--by", "agent", "--format", "csv"},
			statsFlags{since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), by: "agent", format: "csv", harnessDir: "/opt/harness"}, ""},
		{"an RFC 3339 time, in UTC", []string{"--since", "2026-12-01T10:00:00+02:00", "--format", "json", "--bot", "ai-bot", "--harness", "h"},
			statsFlags{since: time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC), format: "json", bot: "ai-bot", harnessDir: "h"}, ""},
		{"today", []string{"--since", "2026-12-18"}, statsFlags{since: time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC), format: "md", harnessDir: "/opt/harness"}, ""},
		{"an unknown format (AC-15)", []string{"--format", "xml"}, statsFlags{}, "--format:"},
		{"the outcome table", []string{"--by", "outcome"}, statsFlags{since: now.AddDate(0, 0, -7), by: "outcome", format: "md", harnessDir: "/opt/harness"}, ""},
		{"an unknown table", []string{"--by", "day"}, statsFlags{}, "--by:"},
		{"a since that is no time", []string{"--since", "last week"}, statsFlags{}, "--since:"},
		{"a since in the future", []string{"--since", "2026-12-19"}, statsFlags{}, "--since:"},
		{"an argument", []string{"homelab/cqrs"}, statsFlags{}, "stats: unexpected argument"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseStatsFlags(tt.args, io.Discard, getenv, now)
			if tt.error != "" {
				if err == nil || !strings.HasPrefix(err.Error(), tt.error) {
					t.Fatalf("error %v, want one starting %q", err, tt.error)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("flags %+v, %v; want %+v", got, err, tt.want)
			}
		})
	}
}

// TestBudgetResolver: the budgets of `harness stats` and the digest come from the repository's
// project.yaml, else claude.yaml (AC-14), and a `--budget` counts when its author is the owner or in
// HARNESS_ALLOWED_USERS, read from the environment (AC-6).
func TestBudgetResolver(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		project string // project.yaml on the default branch, "" for none
		command string // a command by "maintainer" on #4 that the bot recorded, "" for none
		allowed string // HARNESS_ALLOWED_USERS
		want    float64
		warn    bool
	}{
		{"the harness default, with a warning", "", "", "", 5, true},
		{"the repository's budget", "limits:\n  ticket_budget_usd: 7\n", "", "", 7, false},
		{"a --budget by an allowed user", "limits:\n  ticket_budget_usd: 7\n", "/ai retry --budget 20", "dev, maintainer", 20, false},
		{"a --budget by a user who is not allowed", "limits:\n  ticket_budget_usd: 7\n", "/ai retry --budget 20", "", 7, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			mem.PermissionErr = forge.ErrForbidden // the bot cannot look up permissions (spike F10)
			mem.AddIssue(4, true)
			if tt.project != "" {
				mem.SetFile("main", stats.ProjectFile, tt.project)
			}
			if tt.command != "" {
				mem.AddComment(4, "maintainer", tt.command)
				cmds, err := mem.ListComments(ctx, 4)
				if err != nil {
					t.Fatal(err)
				}
				mem.AddComment(4, "ai-bot", fmt.Sprintf("ok\n\n<!-- ai-harness:budget usd=20.00 cmd=%d on=4 -->", cmds[0].ID))
			}
			getenv := func(k string) string {
				if k == "HARNESS_ALLOWED_USERS" {
					return tt.allowed
				}
				return ""
			}
			var logs strings.Builder
			svc, err := budgetResolver(ctx, mem, "ai-bot", "../../harness", getenv, slog.New(slog.NewTextHandler(&logs, nil)))
			if err != nil {
				t.Fatal(err)
			}
			comments, err := mem.ListComments(ctx, 4)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := svc.TicketBudget(ctx, forge.Issue{Number: 4}, comments); err != nil || got != tt.want {
				t.Errorf("TicketBudget = %v, %v; want %v", got, err, tt.want)
			}
			if warned := strings.Contains(logs.String(), "level=WARN"); warned != tt.warn {
				t.Errorf("warned = %t, want %t:\n%s", warned, tt.warn, logs.String())
			}
		})
	}
}

// TestStatsChecksItsFlagsBeforeTheForge: an invalid flag fails before any forge is configured.
func TestStatsChecksItsFlagsBeforeTheForge(t *testing.T) {
	err := run(context.Background(), []string{"stats", "--format", "xml"}, io.Discard, io.Discard, func(string) string { return "" })
	if err == nil || !strings.Contains(err.Error(), "--format") {
		t.Errorf("run = %v, want the --format error", err)
	}
}
