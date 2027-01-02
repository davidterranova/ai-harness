package stats

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// checksRec is rec with unstable checks, by agent.
func checksRec(id string, ticket int64, end time.Time, agent string, checks ...string) usage.Record {
	r := rec(id, ticket, end, 0.1)
	r.Agent, r.UnstableChecks = agent, checks
	return r
}

// #846 AC-22, FR-15, EC-6: a check unstable in three runs comes before one unstable in one run. A run that
// reports in two places counts once.
func TestCollectCountsTheUnstableChecksOfThePeriod(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	since := now.Add(-24 * time.Hour)
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true)
	mem.AddIssue(5, true)
	first := report(checksRec("r1", 4, now, "implementer", "make test", "a lint"))
	mem.AddComment(4, "ai-bot", first)
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Title: "x", Head: "ai/4-lint", Base: "main"})
	if err != nil {
		t.Fatal(err)
	}
	mem.AddComment(pr.Number, "ai-bot", first) // the same run, on its pull request
	mem.AddReview(pr.Number, "ai-bot", forge.ReviewComment, "review\n\n"+usage.Format(checksRec("r2", 4, now, "reviewer", "make test")))
	mem.AddComment(5, "ai-bot", report(checksRec("r3", 5, now, "implementer", "make test")))
	mem.AddComment(5, "ai-bot", report(checksRec("r0", 5, since.Add(-time.Hour), "implementer", "a lint"))) // before the period

	tickets, err := Collect(ctx, mem, "ai-bot", budgets{}, since, discard)
	if err != nil {
		t.Fatal(err)
	}
	got := Aggregate(tickets, since, now.Add(time.Hour)).UnstableChecks
	if len(got) != 2 || got[0].Text != "make test" || got[0].Runs != 3 || strings.Join(got[0].Agents, " ") != "implementer reviewer" || len(got[0].Links(server, "o/r")) != 3 ||
		got[1].Text != "a lint" || got[1].Runs != 1 || len(got[1].Places) != 1 {
		t.Errorf("unstable checks %+v", got)
	}
}

// #846 AC-22, FR-15, TD-11: the three formats carry the same checks, after every table printed before.
func TestTheFormatsCarryTheUnstableChecks(t *testing.T) {
	r := sample()
	md := write(t, r, "check", "md")
	js, all := decodeJSON(t, write(t, r, "check", "json"))
	cs := csvTables(t, write(t, r, "check", "csv"))
	if len(all) != 4 || len(js["unstable_checks"]) != 2 || len(cs) != 1 || len(cs["unstable_checks"]) != 2 {
		t.Fatalf("json %v, csv %v", all, cs)
	}
	for i, c := range r.UnstableChecks {
		links := c.Links(server, "homelab/cqrs")
		j := js["unstable_checks"][i]
		if len(j) != 4 || j["check"] != c.Text || j["runs"] != float64(c.Runs) || fmt.Sprint(j["agents"]) != fmt.Sprint(c.Agents) || fmt.Sprint(j["links"]) != fmt.Sprint(links) {
			t.Errorf("json row %v, want %+v", j, c)
		}
		if want := []string{"unstable_checks", c.Text, fmt.Sprint(c.Runs), strings.Join(c.Agents, " "), strings.Join(links, " ")}; fmt.Sprint(cs["unstable_checks"][i]) != fmt.Sprint(want) {
			t.Errorf("csv row %v, want %v", cs["unstable_checks"][i], want)
		}
	}
	first := "| `go test ./... \\| tee log` | 3 | implementer, reviewer | [#4](https://git.example/homelab/cqrs/issues/4#issuecomment-31) [#902](https://git/pulls/902#pullrequestreview-7) [#7](https://git.example/homelab/cqrs/issues/7#issuecomment-40) |\n"
	if !strings.HasSuffix(md, first+"| `make lint` | 1 | implementer | [#7](https://git.example/homelab/cqrs/issues/7#issuecomment-41) |\n") {
		t.Errorf("md:\n%s", md)
	}

	whole := map[string]string{}
	for _, f := range Formats {
		whole[f] = write(t, r, "", f)
	}
	if i := strings.LastIndex(whole["md"], "\n## "); !strings.HasPrefix(whole["md"][i:], "\n## Unstable checks\n") {
		t.Errorf("the section is not the last:\n%s", whole["md"])
	}
	if i := strings.LastIndex(whole["json"], "\n  \""); !strings.HasPrefix(whole["json"][i:], "\n  \"unstable_checks\": [") {
		t.Errorf("the field is not the last:\n%s", whole["json"])
	}
	if i := strings.LastIndex(whole["csv"], "\n\n"); !strings.HasPrefix(whole["csv"][i:], "\n\ntable,check,runs,agents,links\nunstable_checks,") {
		t.Errorf("the block is not the last:\n%s", whole["csv"])
	}
}

// #846 AC-23, NFR-3, EC-11: a period with only older records reads as one with no unstable check: the output is
// that of the other tables, then the empty one.
func TestOlderRecordsHaveNoUnstableCheck(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	old := usage.Format(rec("r1", 4, now, 0.5))
	if strings.Contains(old, "unstable") {
		t.Fatalf("a record without an unstable check holds the field: %s", old)
	}
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true)
	mem.AddComment(4, "ai-bot", "✅ done\n\n"+old)
	tickets, err := Collect(ctx, mem, "ai-bot", budgets{}, now.Add(-time.Hour), discard)
	if err != nil {
		t.Fatal(err)
	}
	r := Aggregate(tickets, now.Add(-time.Hour), now.Add(time.Hour))
	if len(r.Tickets) != 1 || r.Tickets[0].Runs != 1 || !near(r.Tickets[0].SpendUSD, 0.5) {
		t.Errorf("tickets %+v", r.Tickets)
	}
	if md := write(t, r, "", "md"); !strings.HasSuffix(md, "\n\n"+NoUnstableChecks+"\n") || strings.Contains(md, "| Check |") {
		t.Errorf("md:\n%s", md)
	}
	if out := write(t, r, "", "csv"); !strings.HasSuffix(out, "\n\ntable,problem,runs,agents,links\n\ntable,check,runs,agents,links\n") {
		t.Errorf("csv:\n%s", out)
	}
	// The fields of the document, in their order: those of the release before, then the new one.
	dec := json.NewDecoder(strings.NewReader(write(t, r, "", "json")))
	var keys []string
	if _, err := dec.Token(); err != nil {
		t.Fatal(err)
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			t.Fatal(err)
		}
		keys = append(keys, key.(string))
		if key == "unstable_checks" && string(value) != "[]" {
			t.Errorf("unstable_checks = %s, want an empty list", value)
		}
	}
	if got := strings.Join(keys, " "); got != "repo from to tickets over_budget by_agent by_model by_workflow by_week challenges outcomes problems unstable_checks" {
		t.Errorf("fields: %s", got)
	}
}
