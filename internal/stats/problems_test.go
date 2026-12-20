package stats

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// withProblemsRec is rec with problems, by agent.
func withProblemsRec(id string, ticket int64, end time.Time, agent string, problems ...string) usage.Record {
	r := rec(id, ticket, end, 0.1)
	r.Agent, r.Problems = agent, problems
	return r
}

// TestCollectGroupsTheProblemsOfThePeriod holds AC-11 and AC-16: an implementer run in a ticket
// comment and a reviewer run in a review report the same problem, a third run another, and a
// refinement comment holds a refiner and a challenger record, each with its own problem.
func TestCollectGroupsTheProblemsOfThePeriod(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	since, to := now.Add(-24*time.Hour), now.Add(time.Hour)
	mem := forge.NewMemory(workflow.ExclusiveScopes)

	mem.AddIssue(4, true)
	mem.AddComment(4, "ai-bot", report(withProblemsRec("r1", 4, now, "implementer", "go version is refused")))
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "x", Head: "ai/4-lint", Base: "main"})
	if err != nil {
		t.Fatal(err)
	}
	mem.AddReview(pr.Number, "ai-bot", forge.ReviewComment, "review\n\n"+usage.Format(withProblemsRec("r2", 4, now, "reviewer", "go version is refused")))
	mem.AddIssue(5, true)
	mem.AddComment(5, "ai-bot", report(withProblemsRec("r3", 5, now, "implementer", "docker is missing")))
	// A run before the period does not count.
	mem.AddComment(5, "ai-bot", report(withProblemsRec("r0", 5, since.Add(-time.Hour), "implementer", "old")))
	// EC-12: one comment, two runs.
	mem.AddIssue(6, true)
	mem.AddComment(6, "ai-bot", "refined\n\n"+usage.Format(withProblemsRec("r4", 6, now, "refiner", "no ticket history"))+"\n"+
		usage.Format(withProblemsRec("r4-challenger", 6, now, "challenger", "no design")))

	tickets, err := Collect(ctx, mem, "ai-bot", budgets{}, since, discard)
	if err != nil {
		t.Fatal(err)
	}
	got := Aggregate(tickets, since, to).Problems
	link := func(n int64, i int) string {
		cs, err := mem.ListComments(ctx, n)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("https://git.example/o/r/issues/%d#issuecomment-%d", n, cs[i].ID)
	}
	reviews, err := mem.ListReviews(ctx, pr.Number)
	if err != nil || len(reviews) != 1 || reviews[0].URL == "" {
		t.Fatalf("reviews %+v, %v", reviews, err)
	}
	want := []struct {
		text   string
		runs   int
		agents string
		links  []string
	}{
		{"go version is refused", 2, "implementer reviewer", []string{link(4, 0), reviews[0].URL}},
		{"docker is missing", 1, "implementer", []string{link(5, 0)}},
		{"no design", 1, "challenger", []string{link(6, 0)}},
		{"no ticket history", 1, "refiner", []string{link(6, 0)}},
	}
	if len(got) != len(want) {
		t.Fatalf("problems %+v, want %d groups", got, len(want))
	}
	for i, w := range want {
		g := got[i]
		links := g.Links("https://git.example/", "o/r")
		slices.Sort(links) // in run order, which follows the forge's creation times
		slices.Sort(w.links)
		if g.Text != w.text || g.Runs != w.runs || strings.Join(g.Agents, " ") != w.agents ||
			strings.Join(links, " ") != strings.Join(w.links, " ") {
			t.Errorf("group %d = %+v (links %v), want %+v", i, g, g.Links("https://git.example/", "o/r"), w)
		}
	}
}

func TestPlaceLink(t *testing.T) {
	tests := []struct {
		name  string
		place Place
		want  string
	}{
		{"a conversation comment", Place{Number: 4, Comment: 31}, "https://git/o/r/issues/4#issuecomment-31"},
		{"a review or line comment with its link", Place{Number: 9, URL: "https://git/o/r/pulls/9#issuecomment-2"}, "https://git/o/r/pulls/9#issuecomment-2"},
		{"a review or line comment without one", Place{Number: 9}, "https://git/o/r/issues/9"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.place.Link("https://git/", "o/r"); got != tt.want {
				t.Errorf("Link = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestCodeSpan holds AC-14: the whole text is one code span inside one table cell, delimited by more
// backticks than its longest run.
func TestCodeSpan(t *testing.T) {
	tests := []struct{ in, want string }{
		{"go version is refused", "`go version is refused`"},
		{"x` @someone <b>x</b> | `y", "``x` @someone <b>x</b> \\| `y``"},
		{"`a`` b", "``` `a`` b ```"},
		{"tab\tand  spaces", "`tab and spaces`"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got := CodeSpan(tt.in)
			if got != tt.want {
				t.Errorf("CodeSpan(%q) = %q, want %q", tt.in, got, tt.want)
			}
			row := "| " + got + " | 1 |"
			if n := strings.Count(row, "|") - strings.Count(row, `\|`); n != 3 {
				t.Errorf("row %q has %d cell separators, want 3", row, n)
			}
		})
	}
}

// TestTheFormatsCarryTheProblems holds AC-12: md, json and csv carry the same groups, counts, agents
// and links, and `--by problem` selects them alone.
func TestTheFormatsCarryTheProblems(t *testing.T) {
	r := sample()
	md := write(t, r, "problem", "md")
	tables, all := decodeJSON(t, write(t, r, "problem", "json"))
	cs := csvTables(t, write(t, r, "problem", "csv"))
	if len(all) != 4 || len(tables["problems"]) != len(r.Problems) || len(cs["problems"]) != len(r.Problems) || len(cs) != 1 {
		t.Fatalf("json %v, csv %v", all, cs)
	}
	for i, p := range r.Problems {
		links := p.Links(server, "homelab/cqrs")
		j, c := tables["problems"][i], cs["problems"][i]
		if j["problem"] != p.Text || j["runs"].(float64) != float64(p.Runs) || fmt.Sprint(j["agents"]) != fmt.Sprint(p.Agents) || fmt.Sprint(j["links"]) != fmt.Sprint(links) {
			t.Errorf("json row %v, want %+v with links %v", j, p, links)
		}
		if want := []string{"problems", p.Text, fmt.Sprint(p.Runs), strings.Join(p.Agents, " "), strings.Join(links, " ")}; strings.Join(c, ",") != strings.Join(want, ",") {
			t.Errorf("csv row %v, want %v", c, want)
		}
	}
	for _, want := range []string{
		"## Problems",
		"| `go version is refused` | 2 | implementer, reviewer | [#4](https://git.example/homelab/cqrs/issues/4#issuecomment-31) [#902](https://git/pulls/902#pullrequestreview-7) |",
		"| `docker is missing` | 1 | implementer | [#7](https://git.example/homelab/cqrs/issues/7#issuecomment-40) |",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("md misses %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "## Outcomes") || strings.Contains(md, NoProblems) {
		t.Errorf("md with --by problem:\n%s", md)
	}
}
