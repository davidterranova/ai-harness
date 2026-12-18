package main

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"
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

// TestStatsChecksItsFlagsBeforeTheForge: an invalid flag fails before any forge is configured.
func TestStatsChecksItsFlagsBeforeTheForge(t *testing.T) {
	err := run(context.Background(), []string{"stats", "--format", "xml"}, io.Discard, io.Discard, func(string) string { return "" })
	if err == nil || !strings.Contains(err.Error(), "--format") {
		t.Errorf("run = %v, want the --format error", err)
	}
}
