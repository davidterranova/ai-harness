package digest

import (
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

func TestRetroEvidence(t *testing.T) {
	since := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	to := since.AddDate(0, 0, 7)
	in := since.Add(48 * time.Hour)
	comments := []forge.Comment{
		{ID: 5, Number: 12, Author: "ai-bot", Body: "\n**ai-harness**: the `implementer` agent timed out.\n\nmore"},
		{ID: 6, Number: 14, Author: "dev", Body: "/ai fix use they/them in the report"},
		{ID: 7, Number: 14, Author: "dev", Body: "/ai approve"},
		{ID: 8, Number: 14, Author: "ai-bot", Body: "/ai fix bots never command"},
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
		Fixes:    fixComments(comments, "ai-bot"),
		Problems: []stats.Problem{{Text: "no shell", Runs: 1, Places: []stats.Place{{Number: 12, Comment: 5}}}},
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
