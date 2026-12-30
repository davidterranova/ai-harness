package stats

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// findingEvent is a finding of class in a review at at, on pull request pull, whose engine is current.
func findingEvent(at time.Time, class string, pull int64, d *FindingDetail) Event {
	return Event{Kind: EventFinding, Agent: "reviewer", At: at, Class: class, Engine: "v0.23.0", Finding: d,
		Place: Place{Number: pull, URL: fmt.Sprintf("https://git/pulls/%d#review-%d", pull, at.Unix())}}
}

// findingTickets has two tickets and three reviews in the period, two of them at the same time: the
// finding "drops cards" is stated in both reviews of #7, one finding has no class for each engine age,
// one review has no readable finding, and two findings are outside the period.
func findingTickets() []Ticket {
	first, second := from.Add(time.Hour), from.Add(48*time.Hour)
	older := findingEvent(second, "", 902, &FindingDetail{Subject: "of an older engine"})
	older.Engine = "v0.14.1"
	drops := &FindingDetail{Subject: "drops cards", Anchor: "a.go:9", Discussion: "Keep them.\n\nSee \"FR-2\", then\n- AC-1", IDs: []string{"FR-2", "AC-1"}}
	return []Ticket{
		{Number: 7, Title: "Export", Events: []Event{
			findingEvent(second, "requirement", 902, drops),
			findingEvent(second, "test", 902, &FindingDetail{Subject: "a second, sorted by place"}),
			older,
			findingEvent(first, "requirement", 902, drops),
			findingEvent(from.Add(-time.Second), "bug", 902, &FindingDetail{Subject: "before the period"}),
			findingEvent(to.Add(time.Second), "bug", 902, &FindingDetail{Subject: "after the period"}),
			{Kind: EventReviewChanges, Agent: "reviewer", At: first},
		}},
		{Number: 4, Title: "Lint | all", Events: []Event{
			findingEvent(second, "bug", 901, &FindingDetail{Subject: "panics"}),
			findingEvent(second, "", 901, nil),
		}},
	}
}

// TestTheFindingsAddUpToTheOutcomes: the rows equal the blocking findings the outcomes count, in
// total and per class (AC-1).
func TestTheFindingsAddUpToTheOutcomes(t *testing.T) {
	r := Aggregate(findingTickets(), from, to)
	byClass := map[string]int{}
	for _, f := range r.Findings {
		byClass[f.Class]++
	}
	want := map[string]int{"requirement": 2, "test": 1, "bug": 1, NotRecorded: 1, OlderEngine: 1}
	if total := r.Outcomes.Total; len(r.Findings) != total.Findings || !reflect.DeepEqual(byClass, total.ByClass) || !reflect.DeepEqual(byClass, want) {
		t.Errorf("%d rows by class %v; outcomes %d, %v; want %v", len(r.Findings), byClass, total.Findings, total.ByClass, want)
	}
}

// TestTheFormatsCarryTheSameFindings: md, json and csv hold the same findings, by review time, ticket
// and place in the review, and json and csv hold the whole discussion (AC-4, AC-5).
func TestTheFormatsCarryTheSameFindings(t *testing.T) {
	r := Aggregate(findingTickets(), from, to)
	order := []string{"drops cards", "panics", UnreadableFinding, "drops cards", "a second, sorted by place", "of an older engine"}
	js, _ := decodeJSON(t, write(t, r, "finding", "json"))
	cs := csvTables(t, write(t, r, "finding", "csv"))
	var rows []string
	for _, line := range strings.Split(write(t, r, "finding", "md"), "\n") {
		if strings.HasPrefix(line, "| 2026") {
			rows = append(rows, line)
		}
	}
	if len(r.Findings) != len(order) || len(js["findings"]) != len(order) || len(cs["findings"]) != len(order) || len(rows) != len(order) {
		t.Fatalf("%d findings, %d json, %d csv, %d md rows; want %d", len(r.Findings), len(js["findings"]), len(cs["findings"]), len(rows), len(order))
	}
	for i, f := range r.Findings {
		if f.Subject != order[i] {
			t.Errorf("finding %d is %q, want %q", i, f.Subject, order[i])
		}
		j, c := js["findings"][i], cs["findings"][i]
		at := f.At.UTC().Format(time.RFC3339)
		if ids := fmt.Sprint(j["ids"]); j["reviewed_at"] != at || j["ticket"] != float64(f.Ticket) || j["title"] != f.Title || j["class"] != f.Class || ids != fmt.Sprint(f.IDs) ||
			j["subject"] != f.Subject || j["anchor"] != f.Anchor || j["discussion"] != f.Discussion || j["link"] != f.Place.URL {
			t.Errorf("json row %d = %v, want %+v", i, j, f)
		}
		if want := []string{"findings", at, fmt.Sprint(f.Ticket), f.Title, f.Class, strings.Join(f.IDs, " "), f.Subject, f.Anchor, f.Discussion, f.Place.URL}; !slices.Equal(c, want) {
			t.Errorf("csv row %d = %q, want %q", i, c, want)
		}
		if !strings.Contains(rows[i], fmt.Sprintf("| #%d | ", f.Ticket)) || !strings.Contains(rows[i], "`"+f.Subject+"`") || !strings.Contains(rows[i], "("+f.Place.URL+")") {
			t.Errorf("md row %d = %q, want %+v", i, rows[i], f)
		}
	}
	if d := js["findings"][0]["discussion"]; d != "Keep them.\n\nSee \"FR-2\", then\n- AC-1" {
		t.Errorf("discussion %q", d)
	}
}

// TestFindingsMarkdown: the cells of a full row, of a hostile subject without an ID, and of a review
// with no readable finding and no link (AC-2, AC-9, AC-10).
func TestFindingsMarkdown(t *testing.T) {
	at := time.Date(2026, 12, 15, 10, 30, 0, 0, time.FixedZone("CET", 3600))
	tests := []struct {
		name  string
		event Event
		want  string
	}{
		{"every cell, the time in UTC", Event{Kind: EventFinding, At: at, Class: "requirement", Place: Place{Number: 901, URL: "https://git/pulls/901#r1"},
			Finding: &FindingDetail{Subject: "AC-2 is not met", Anchor: "[pull-request] PR description", Discussion: "secret", IDs: []string{"AC-2", "FR-1", "UX-3"}}},
			"| 2026-12-15 09:30 | #4 | Lint \\| all | requirement | AC-2, FR-1, UX-3 | `AC-2 is not met` | `[pull-request] PR description` | [#901](https://git/pulls/901#r1) |"},
		{"a pipe, a backtick and a mention, no ID and no anchor", Event{Kind: EventFinding, At: at, Class: "bug", Place: Place{Number: 901, URL: "https://git/r"},
			Finding: &FindingDetail{Subject: "a | b ` c @someone"}},
			"| 2026-12-15 09:30 | #4 | Lint \\| all | bug | – | ``a \\| b ` c @someone`` | – | [#901](https://git/r) |"},
		{"a finding with an empty subject is not an unreadable review", Event{Kind: EventFinding, At: at, Class: "bug", Place: Place{Number: 901, URL: "https://git/r"},
			Finding: &FindingDetail{Anchor: "a.go:1"}},
			"| 2026-12-15 09:30 | #4 | Lint \\| all | bug | – | – | `a.go:1` | [#901](https://git/r) |"},
		{"no readable finding, no link", Event{Kind: EventFinding, At: at, Engine: "v0.23.0", Place: Place{Number: 901}},
			"| 2026-12-15 09:30 | #4 | Lint \\| all | (not recorded) | – | `" + UnreadableFinding + "` | – | [#901](https://git.example/homelab/cqrs/issues/901) |"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := Aggregate([]Ticket{{Number: 4, Title: "Lint | all", Events: []Event{tt.event}}}, from, to)
			md := write(t, r, "finding", "md")
			if !strings.Contains(md, "| Reviewed | Ticket | Title | Class | Cites | Finding | Anchor | Review |\n|---|---|---|---|---|---|---|---|\n"+tt.want+"\n") {
				t.Errorf("md misses %q:\n%s", tt.want, md)
			}
			if strings.Contains(md, "secret") {
				t.Errorf("md shows the discussion:\n%s", md)
			}
		})
	}
}

// TestFindingsOfAClass: a class keeps its findings only, "" all of them (AC-3, EC-4).
func TestFindingsOfAClass(t *testing.T) {
	all := Aggregate(findingTickets(), from, to).Findings
	for class, want := range map[string]int{"": 6, "requirement": 2, "test": 1, "design": 0} {
		got := FindingsOf(all, class)
		if len(got) != want || slices.ContainsFunc(got, func(f Finding) bool { return class != "" && f.Class != class }) {
			t.Errorf("FindingsOf(%q) = %+v, want %d", class, got, want)
		}
	}
}

// TestNoFindings: the empty form of each format (AC-8, EC-3), and the empty IDs of a finding (EC-6).
func TestNoFindings(t *testing.T) {
	r := Aggregate(nil, from, to)
	if md := write(t, r, "finding", "md"); !strings.HasSuffix(md, "\n\n"+NoFindings+"\n") || strings.Contains(md, "| Reviewed") {
		t.Errorf("md:\n%s", md)
	}
	if out := write(t, r, "finding", "json"); !strings.Contains(out, `"findings": []`) {
		t.Errorf("json:\n%s", out)
	}
	const header = "table,reviewed_at,ticket,title,class,ids,subject,anchor,discussion,link\n"
	if out := write(t, r, "finding", "csv"); out != header {
		t.Errorf("csv %q, want %q", out, header)
	}
	r = Aggregate([]Ticket{{Number: 4, Events: []Event{findingEvent(from, "bug", 901, &FindingDetail{Subject: "x"})}}}, from, to)
	if out := write(t, r, "finding", "json"); !strings.Contains(out, `"ids": []`) {
		t.Errorf("json without an ID:\n%s", out)
	}
	if row := csvTables(t, write(t, r, "finding", "csv"))["findings"][0]; row[5] != "" {
		t.Errorf("csv ids %q, want an empty cell", row[5])
	}
}

// TestAnEmptyByLeavesTheFindingsOut: a report with findings prints the listing in no format without
// --by finding (AC-12); TestByPrintsOneTable checks each other table.
func TestAnEmptyByLeavesTheFindingsOut(t *testing.T) {
	with := Aggregate(findingTickets(), from, to)
	without := with
	without.Findings = nil
	for _, format := range Formats {
		out := write(t, with, "", format)
		if out != write(t, without, "", format) {
			t.Errorf("%s: the findings change the output without --by", format)
		}
		if strings.Contains(out, "## Blocking findings") || strings.Contains(out, `"findings"`) || strings.Contains(out, "reviewed_at") {
			t.Errorf("%s holds the listing:\n%s", format, out)
		}
	}
}

// TestCollectPlacesTheFindings: a finding read by Collect has the place of its review and its engine.
func TestCollectPlacesTheFindings(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true)
	mem.AddComment(4, "ai-bot", "✅ done\n\n"+usage.Format(rec("r1", 4, now, 1)))
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "x", Head: "ai/4-lint", Base: "main"})
	if err != nil {
		t.Fatal(err)
	}
	mem.AddReview(pr.Number, "ai-bot", forge.ReviewComment, footer("reviewer", "v0.23.0")+"\nclass=test")
	tickets, err := CollectWith(ctx, mem, "ai-bot", budgets{}, &fakeSignals{}, now.Add(-time.Hour), discard)
	if err != nil || len(tickets) != 1 {
		t.Fatalf("tickets %+v, %v", tickets, err)
	}
	reviews, err := mem.ListReviews(ctx, pr.Number)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(tickets[0].Events, func(e Event) bool { return e.Kind == EventFinding })
	if i < 0 {
		t.Fatalf("events %+v", tickets[0].Events)
	}
	if e := tickets[0].Events[i]; e.Place != (Place{Number: pr.Number, URL: reviews[0].URL}) || e.Engine != "v0.23.0" {
		t.Errorf("finding event %+v, want the place of review %+v", e, reviews[0])
	}
}
