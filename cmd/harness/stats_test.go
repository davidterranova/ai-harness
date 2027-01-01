package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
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
		{"the findings of a class", []string{"--by", "finding", "--class", "ci-handoff"},
			statsFlags{since: now.AddDate(0, 0, -7), by: "finding", class: "ci-handoff", format: "md", harnessDir: "/opt/harness"}, ""},
		{"an empty class is no filter", []string{"--class", ""}, statsFlags{since: now.AddDate(0, 0, -7), format: "md", harnessDir: "/opt/harness"}, ""},
		{"an unknown class", []string{"--by", "finding", "--class", "foo"}, statsFlags{}, `--class: unknown class "foo"; use one of bug, test, requirement, check, design, ci-handoff, sandbox`},
		{"an unknown class without --by finding", []string{"--class", "foo"}, statsFlags{}, `--class: unknown class "foo"`},
		{"a class in upper case", []string{"--by", "finding", "--class", "Bug"}, statsFlags{}, `--class: unknown class "Bug"`},
		{"the key of a missing class", []string{"--by", "finding", "--class", stats.NotRecorded}, statsFlags{}, "--class: unknown class"},
		{"a class without --by", []string{"--class", "test"}, statsFlags{}, `--class: "test" needs --by finding`},
		{"a class with another table", []string{"--by", "outcome", "--class", "test"}, statsFlags{}, `--class: "test" needs --by finding`},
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

// statsServer is a Gitea with one ticket, #4, whose pull request #9 has a review of the bot that
// requested changes, with a finding of each class given ("" for none). It records the requests it gets.
type statsServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []string
}

func newStatsServer(t *testing.T, classes ...string) *statsServer {
	t.Helper()
	const at = "2026-12-15T09:00:00Z"
	bot := map[string]any{"login": "ai-bot"}
	review := "🤖 **AI review: changes requested** (round 1 of 3).\n\n"
	for _, c := range classes {
		tag := ""
		if c != "" {
			tag = "[" + c + "] "
		}
		review += "**issue (blocking):** " + tag + "FR-1 is not met\n`a.go:1`\n\nSee UX-3.\n\n"
	}
	review += "<!-- ai-harness:review #4 entry=3 round=1 -->\n\n<sub>reviewer · m · 1 turns · 1s · 1 in / 1 out tokens · ~$0.10 · v0.23.0 · [run](https://git/run/1)</sub>"
	comment := map[string]any{"id": 1, "user": bot, "created_at": at, "issue_url": "https://git/o/r/issues/4",
		"body": "✅ done\n\n<sub>implementer · m · 1 turns · 1s · 1 in / 1 out tokens · ~$0.10 · v0.23.0 · [run](https://git/run/2)</sub>"}
	answers := map[string]any{
		"/user":                        bot,
		"/repos/o/r":                   map[string]any{"default_branch": "main"},
		"/repos/o/r/issues/4":          map[string]any{"number": 4, "title": "Export", "state": "open"},
		"/repos/o/r/issues/comments":   []any{comment},
		"/repos/o/r/issues/4/comments": []any{comment},
		"/repos/o/r/issues/9/comments": []any{},
		"/repos/o/r/pulls/9/reviews": []any{map[string]any{"id": 7, "user": bot, "state": "COMMENT", "body": review, "submitted_at": at,
			"html_url": "https://git/o/r/pulls/9#issuecomment-7"}},
		"/repos/o/r/pulls/9/reviews/7/comments": []any{},
	}
	s := &statsServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.requests = append(s.requests, r.Method+" "+r.URL.String())
		s.mu.Unlock()
		path := strings.TrimPrefix(r.URL.Path, "/api/v1")
		answer, ok := answers[path]
		if path == "/repos/o/r/pulls" {
			pulls := []any{}
			if r.URL.Query().Get("state") == "open" {
				pulls = append(pulls, map[string]any{"number": 9, "state": "open", "title": "Export", "head": map[string]any{"ref": "ai/4-export"}, "base": map[string]any{"ref": "main"}})
			}
			answer, ok = pulls, true
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(answer); err != nil {
			t.Errorf("answer %s: %v", path, err)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// stats runs `harness stats` over the period of the review, and returns its output and its requests.
func (s *statsServer) stats(t *testing.T, args ...string) (string, []string, error) {
	t.Helper()
	s.mu.Lock()
	s.requests = nil
	s.mu.Unlock()
	env := map[string]string{"FORGE_KIND": "gitea", "FORGE_URL": s.URL, "FORGE_REPO": "o/r", "FORGE_TOKEN": "x"}
	var out strings.Builder
	err := run(t.Context(), append([]string{"stats", "--harness", "../../harness", "--since", "2026-12-14"}, args...), &out, io.Discard, func(k string) string { return env[k] })
	s.mu.Lock()
	defer s.mu.Unlock()
	return out.String(), slices.Clone(s.requests), err
}

// TestStatsListsTheFindings: the command lists the findings of the class asked for, or of every class
// (#754 AC-3); without a match it succeeds with the empty form (AC-8).
func TestStatsListsTheFindings(t *testing.T) {
	srv := newStatsServer(t, "requirement", "test", "")
	tests := []struct {
		name string
		args []string
		want []string // the classes listed
	}{
		{"every class", nil, []string{"requirement", "test", stats.NotRecorded}},
		{"one class", []string{"--class", "requirement"}, []string{"requirement"}},
		{"a class without a finding", []string{"--class", "design"}, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, _, err := srv.stats(t, append([]string{"--by", "finding", "--format", "json"}, tt.args...)...)
			if err != nil {
				t.Fatal(err)
			}
			var doc struct {
				Findings []struct {
					ReviewedAt string `json:"reviewed_at"`
					Ticket     int64
					Title      string
					Class      string
					IDs        []string
					Discussion string
					Link       string
				}
			}
			if err := json.Unmarshal([]byte(out), &doc); err != nil {
				t.Fatalf("%v:\n%s", err, out)
			}
			got := []string{}
			for _, f := range doc.Findings {
				got = append(got, f.Class)
				if f.ReviewedAt != "2026-12-15T09:00:00Z" || f.Ticket != 4 || f.Title != "Export" || !slices.Equal(f.IDs, []string{"FR-1", "UX-3"}) ||
					f.Discussion != "See UX-3." || f.Link != "https://git/o/r/pulls/9#issuecomment-7" {
					t.Errorf("finding %+v", f)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("classes %q, want %q:\n%s", got, tt.want, out)
			}
		})
	}
	for format, want := range map[string]string{"md": stats.NoFindings, "csv": "table,reviewed_at,"} {
		if out, _, err := srv.stats(t, "--by", "finding", "--class", "design", "--format", format); err != nil || !strings.Contains(out, want) {
			t.Errorf("no match in %s: %v, want %q:\n%s", format, err, want, out)
		}
	}
}

// TestTheFindingsNeedNoOtherRequest: --by finding makes the requests of --by outcome (#754 AC-11), and
// a refused --class makes none (AC-7).
func TestTheFindingsNeedNoOtherRequest(t *testing.T) {
	srv := newStatsServer(t, "requirement", "test")
	_, outcome, err := srv.stats(t, "--by", "outcome")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(outcome, func(r string) bool { return strings.Contains(r, "/pulls/9/reviews") }) {
		t.Fatalf("the reviews were not read: %q", outcome)
	}
	for _, args := range [][]string{{"--by", "finding"}, {"--by", "finding", "--class", "test"}} {
		if _, got, err := srv.stats(t, args...); err != nil || !slices.Equal(got, outcome) {
			t.Errorf("%v: %v, requests\n%q\nwant those of --by outcome\n%q", args, err, got, outcome)
		}
	}
	for _, args := range [][]string{{"--by", "finding", "--class", "foo"}, {"--class", "test"}} {
		if out, got, err := srv.stats(t, args...); err == nil || !strings.HasPrefix(err.Error(), "--class:") || len(got) != 0 || out != "" {
			t.Errorf("%v: %v, output %q, requests %q; want a --class error and no request", args, err, out, got)
		}
	}
}

// TestStatsMakesTheRequestsOfV0250: the durations, dates and causes need no request beyond the ones of
// v0.25.0 (#798 AC-14). Do not extend the list for a new figure of the report.
func TestStatsMakesTheRequestsOfV0250(t *testing.T) {
	want := []string{
		"GET /api/v1/user",
		"GET /api/v1/repos/o/r",
		"GET /api/v1/repos/o/r/contents/.ai-harness/project.yaml?ref=main",
		"GET /api/v1/repos/o/r/pulls?limit=50&page=1&state=open",
		"GET /api/v1/repos/o/r/pulls?limit=50&page=1&state=closed",
		"GET /api/v1/repos/o/r/issues/comments?limit=50&page=1&since=2026-12-14T00%3A00%3A00Z",
		"GET /api/v1/repos/o/r/pulls/9/reviews?limit=50&page=1",
		"GET /api/v1/repos/o/r/pulls/9/reviews/7/comments",
		"GET /api/v1/repos/o/r/issues/4",
		"GET /api/v1/repos/o/r/issues/4/comments?limit=50&page=1",
		"GET /api/v1/repos/o/r/issues/9/comments?limit=50&page=1",
		"GET /api/v1/repos/o/r/pulls/9/reviews?limit=50&page=1",
	}
	srv := newStatsServer(t, "requirement")
	for _, format := range stats.Formats {
		_, got, err := srv.stats(t, "--format", format)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: requests\n%s\nwant\n%s", format, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

// TestStatsHelpDescribesTheFindings: the help names --class, and says that an empty --by leaves the
// listing out (#754 AC-13).
func TestStatsHelpDescribesTheFindings(t *testing.T) {
	var help strings.Builder
	if _, err := parseStatsFlags([]string{"-h"}, &help, func(string) string { return "" }, time.Now()); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("parseStatsFlags(-h) = %v", err)
	}
	for _, want := range []string{"-class", "with --by finding", "every table except finding"} {
		if !strings.Contains(help.String(), want) {
			t.Errorf("the help misses %q:\n%s", want, help.String())
		}
	}
}
