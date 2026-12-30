package digest

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

func TestPlanOverview(t *testing.T) {
	tests := []struct {
		name, md, want string
		ok             bool
	}{
		{"section", "# Plan\n\n## Evidence\nx\n\n## Overview\n\n| 18 | retro |\n\n### Sub\nkept\n## Tier 1\nnot kept\n", "| 18 | retro |\n\n### Sub\nkept", true},
		{"last section", "## Overview\nonly\n", "only", true},
		{"missing", "# Plan\n## Evidence\n", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := PlanOverview(tt.md)
			if got != tt.want || ok != tt.ok {
				t.Errorf("PlanOverview = %q, %t", got, ok)
			}
		})
	}
}

// TestClosedSince holds the listing the duplicate check reads: closed issues only, updated in the
// RecentDays before to (FR-3, FR-7, A-12). The in-memory forge stamps an issue's update with the wall
// clock, so the cases move to instead.
func TestClosedSince(t *testing.T) {
	tests := []struct {
		name  string
		after time.Duration // to, after the issues were last updated
		want  []int64
	}{
		{"updated 10 days before", 10 * 24 * time.Hour, []int64{2}},
		{"updated 29 days before", 29 * 24 * time.Hour, []int64{2}},
		{"updated 40 days before", 40 * 24 * time.Hour, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem := forge.NewMemory(nil)
			mem.AddIssue(1, true)  // open: never listed
			mem.AddIssue(2, false) // closed
			to := time.Now().Add(tt.after)
			got, err := ClosedSince(context.Background(), mem, to)
			if err != nil {
				t.Fatalf("ClosedSince: %v", err)
			}
			var numbers []int64
			for _, is := range got {
				numbers = append(numbers, is.Number)
			}
			if !slices.Equal(numbers, tt.want) {
				t.Errorf("ClosedSince = %v, want %v", numbers, tt.want)
			}
		})
	}
}

// failingList fails every listing of issues.
type failingList struct{ *forge.Memory }

func (failingList) ListIssues(context.Context, forge.ListFilter) ([]forge.Issue, error) {
	return nil, errors.New("503")
}

func TestClosedSinceError(t *testing.T) {
	_, err := ClosedSince(context.Background(), failingList{forge.NewMemory(nil)}, time.Now())
	if err == nil || !strings.Contains(err.Error(), "closed in the last 30 days") || !strings.Contains(err.Error(), "503") {
		t.Errorf("ClosedSince error = %v", err)
	}
}

func TestRetroEvidence(t *testing.T) {
	since := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	to := since.AddDate(0, 0, 7)
	in := since.Add(48 * time.Hour)
	comments := []forge.Comment{
		{ID: 5, Number: 12, Author: "ai-bot", Body: "\n**ai-harness**: the `implementer` agent timed out.\n\nmore"},
		{ID: 6, Number: 14, Author: "dev", Body: "/ai fix use they/them in the report", CreatedAt: in},
		{ID: 7, Number: 14, Author: "dev", Body: "/ai approve", CreatedAt: in},
		{ID: 8, Number: 14, Author: "ai-bot", Body: "/ai fix bots never command", CreatedAt: in},
		{ID: 9, Number: 14, Author: "dev", Body: "/ai fix written before the week, edited in it", CreatedAt: since.Add(-time.Hour)},
		{ID: 10, Number: 14, Author: "dev", Body: "/ai fix written after the period", CreatedAt: to.Add(time.Hour)},
	}
	tickets := []stats.Ticket{
		{Number: 12, Runs: []stats.Run{
			{Agent: "implementer", Failed: true, Cause: usage.Cause("timeout"), At: in, Place: stats.Place{Number: 12, Comment: 5}},
			{Agent: "implementer", Failed: true, At: since.Add(-time.Hour)}, // before the period
			{Agent: "reviewer", At: in},                                   // not failed
			{Agent: "implementer", Failed: true, Continues: true, At: in}, // a segment
		}},
		{Number: 13, Runs: []stats.Run{{Agent: "refiner", Deferred: true, At: in, Place: stats.Place{Number: 13, URL: "https://git/review/1"}}}},
	}
	r := Repo{
		Name:     "o/r",
		Open:     []forge.Issue{{Number: 3, Title: "Trim the reviewer prompt"}},
		Failures: failures(tickets, comments, since, to),
		Fixes:    fixComments(comments, "ai-bot", since, to),
		Problems: []Problem{{Texts: []string{"no shell"}, Runs: []ProblemRun{{Place: stats.Place{Number: 12, Comment: 5}}}}},
	}
	if len(r.Failures) != 2 || r.Failures[0].FirstLine != "**ai-harness**: the `implementer` agent timed out." || r.Failures[1].FirstLine != "" {
		t.Fatalf("failures %+v", r.Failures)
	}
	if len(r.Fixes) != 1 || r.Fixes[0].ID != 6 {
		t.Fatalf("fixes %+v", r.Fixes)
	}
	got := RetroInput(r, "digest body", []forge.Issue{{Number: 4, Title: "Cache the catalog"}}, "", "missing", "https://git/")
	if got.Quiet() || got.Digest != "digest body" || got.OverviewNote != "missing" {
		t.Errorf("input %+v", got)
	}
	if run := got.Runs[0]; run.Ticket != 12 || run.Cause != "timeout" || run.Link != "https://git/o/r/issues/12#issuecomment-5" {
		t.Errorf("run %+v", run)
	}
	if run := got.Runs[1]; !run.Deferred || run.Link != "https://git/review/1" {
		t.Errorf("deferred run %+v", run)
	}
	if f := got.Fixes[0]; f.Ticket != 14 || f.Author != "dev" || f.Text != "use they/them in the report" || f.Link != "https://git/o/r/issues/14#issuecomment-6" {
		t.Errorf("fix %+v", f)
	}
	if len(got.Problems) != 1 || !strings.Contains(got.Problems[0].Links[0], "issuecomment-5") {
		t.Errorf("problems %+v", got.Problems)
	}
	if len(got.Issues) != 2 || !got.Issues[0].Open || got.Issues[1].Open || got.Issues[1].Number != 4 {
		t.Errorf("issues %+v", got.Issues)
	}
	if !RetroInput(Repo{Name: "o/r", Open: r.Open}, "", nil, "", "", "").Quiet() {
		t.Error("a week without evidence is not quiet")
	}
}
