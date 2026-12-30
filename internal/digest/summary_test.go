package digest

import (
	"errors"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
)

// busyRepo is a repository with figures in both periods.
func busyRepo(name string) Repo {
	return Repo{
		Name: name, ByStatus: map[string]int{},
		Runs: map[string]AgentRuns{
			"implementer": {Runs: 100, Failed: 9, Deferred: 4, Refused: 2, CostUSD: 80.054},
			"reviewer":    {Runs: 5, CostUSD: 4.05},
		},
		Outcomes: stats.Outcome{Findings: 4, ByClass: map[string]int{"bug": 3, stats.NotRecorded: 1}},
		Before: &Figures{AgentRuns: AgentRuns{Runs: 93, Failed: 12, Deferred: 1, Refused: 7, CostUSD: 77.9},
			Findings: 2, ByClass: map[string]int{"bug": 1, "test": 1}},
		Closed: &ClosedTickets{Tickets: 2, SpendUSD: 12}, ClosedBefore: &ClosedTickets{Tickets: 11, SpendUSD: 78.1},
	}
}

func unreadRepo(name string) Repo { return Repo{Name: name, Err: errors.New("404 not found")} }

// summaryOf renders repos and returns what comes after the sentence that gives the period, up to the
// next blank line.
func summaryOf(t *testing.T, repos []Repo, waitingBefore *int) string {
	t.Helper()
	from, to := period()
	parts := strings.Split(Render(repos, waitingBefore, from, to, "https://git"), "\n\n")
	if !strings.HasPrefix(parts[0], "Agent activity from ") || strings.Count(parts[0], ". ") != 0 {
		t.Fatalf("the digest opens on %q, want the sentence that gives the period only", parts[0])
	}
	return parts[1]
}

func ptr[T any](v T) *T { return &v }

// TestTheDigestOpensOnTheSummary holds AC-1, AC-2, AC-4, AC-7 and AC-10 of #756 for the text: six
// lines in order, each with both values and the signed difference, whose current values are those of
// the All row.
func TestTheDigestOpensOnTheSummary(t *testing.T) {
	r := busyRepo("homelab/cqrs")
	r.Attention = []Ticket{{Number: 1, Label: "ai/failed"}, {Number: 2, Label: "ai/paused"}, {Number: 3, Label: "ai/failed"}}
	want := strings.Join([]string{
		"- **Waiting for a person:** 3 now, 5 in the previous digest (−2)",
		"- **Runs:** 105, 93 in the period before (+12)",
		"- **Failed runs:** 9, 12 in the period before (−3)",
		"- **Cost:** ~$84.10, ~$77.90 in the period before (+$6.20)",
		"- **Cost per closed ticket, over its whole life:** ~$6.00 over 2 closed tickets, ~$7.10 over 11 in the period before (−$1.10)",
		"- **Blocking findings:** 4, 2 in the period before (+2): `bug` 75%, 50% before (+25 points); `(not recorded)` 25%, 0% before (+25 points); `test` 0%, 50% before (−50 points)",
	}, "\n")
	if got := summaryOf(t, []Repo{r}, ptr(5)); got != want {
		t.Errorf("summary:\n%s\nwant:\n%s", got, want)
	}
	from, to := period()
	if out, row := renderAll([]Repo{r}, from, to, "https://git"), "| **All** | | **105** | **9** | **2** | **4** | **~$84.10** |"; !strings.Contains(out, row) {
		t.Errorf("digest misses %q:\n%s", row, out)
	}
}

// TestTheSummaryOfMissingFigures: a value that is missing is said in words, with no difference and no
// zero that stands for a failure (AC-3, AC-5, AC-6, AC-11, AC-13, AC-24, AC-26 of #756).
func TestTheSummaryOfMissingFigures(t *testing.T) {
	with := func(edit func(*Repo)) []Repo {
		r := busyRepo("homelab/cqrs")
		edit(&r)
		return []Repo{r}
	}
	waiting := func(r *Repo) {
		r.Attention = []Ticket{{Number: 1}, {Number: 2}}
		r.Handoffs = []HandoffEntry{{Number: 3, Digest: "abc"}}
		r.HandoffErrors = []HandoffError{{Number: 4, Err: errors.New("HTTP 502")}}
	}
	const unread = "; the period before could not be read"
	tests := []struct {
		name          string
		repos         []Repo
		waitingBefore *int
		want          []string
	}{
		{"nothing waited", with(waiting), ptr(0), []string{"person:** 3 now, 0 in the previous digest (+3)"}},
		{"as many waited", with(waiting), ptr(3), []string{"person:** 3 now, 3 in the previous digest (±0)"}},
		{"no previous digest", with(waiting), nil, []string{"person:** 3 now; the earlier count is not known"}},
		{"a period before without anything", with(func(r *Repo) { r.Before, r.ClosedBefore = &Figures{}, &ClosedTickets{} }), nil, []string{
			"Runs:** 105, 0 in the period before (+105)",
			"Failed runs:** 9, 0 in the period before (+9)",
			"Cost:** ~$84.10, ~$0.00 in the period before (+$84.10)",
			"life:** ~$6.00 over 2 closed tickets; no ticket with a run was closed in the period before",
			"findings:** 4: `bug` 75%, `(not recorded)` 25%; none in the period before",
		}},
		{"a period without anything", with(func(r *Repo) { r.Runs, r.Outcomes, r.Closed = nil, stats.Outcome{}, &ClosedTickets{} }), nil, []string{
			"Runs:** 0, 93 in the period before (−93)",
			"Cost:** ~$0.00, ~$77.90 in the period before (−$77.90)",
			"life:** no ticket with a run was closed in the period; ~$7.10 over 11 closed tickets in the period before",
			"findings:** none in the period; 2 in the period before: `bug` 50%, `test` 50%",
		}},
		{"nothing in either period", []Repo{{Name: "x", Before: &Figures{}, Closed: &ClosedTickets{}, ClosedBefore: &ClosedTickets{}}}, ptr(0), []string{
			"person:** 0 now, 0 in the previous digest (±0)",
			"Cost:** ~$0.00, ~$0.00 in the period before (±0)",
			"life:** no ticket with a run was closed in the period; no ticket with a run was closed in the period before",
			"findings:** none in the period; none in the period before",
		}},
		{"the period before not read", with(func(r *Repo) { r.Before, r.ClosedBefore = nil, nil }), nil, []string{
			"Runs:** 105" + unread, "Failed runs:** 9" + unread, "Cost:** ~$84.10" + unread,
			"life:** ~$6.00 over 2 closed tickets" + unread, "findings:** 4: `bug` 75%, `(not recorded)` 25%" + unread,
		}},
		{"closed tickets not read", with(func(r *Repo) { r.Closed, r.ClosedBefore = nil, nil }), nil, []string{
			"Runs:** 105, 93 in the period before (+12)", "life:** the period could not be read" + unread,
		}},
		{"the closed tickets of the period not read", with(func(r *Repo) { r.Closed = nil }), nil, []string{
			"life:** the period could not be read; ~$7.10 over 11 closed tickets in the period before",
		}},
		{"one closed ticket", with(func(r *Repo) { r.Closed = &ClosedTickets{Tickets: 1, SpendUSD: 7.1} }), nil, []string{
			"life:** ~$7.10 over 1 closed ticket, ~$7.10 over 11 in the period before (±0)",
		}},
		{"an unreadable repository stays out", append(with(waiting), unreadRepo("homelab/gone")), nil, []string{
			"person:** 3 now", "Runs:** 105, 93 in the period before (+12)",
		}},
		{"two repositories, one without its period before", append(with(waiting), Repo{Name: "homelab/board", Runs: map[string]AgentRuns{"refiner": {Runs: 1}}}), nil, []string{
			"Runs:** 106" + unread, "life:** the period could not be read" + unread,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := summaryOf(t, tt.repos, tt.waitingBefore)
			if lines := strings.Split(got, "\n"); len(lines) != 6 {
				t.Errorf("%d lines, want 6:\n%s", len(lines), got)
			}
			for _, want := range tt.want {
				if !strings.Contains(got+"\n", want) {
					t.Errorf("summary misses %q:\n%s", want, got)
				}
			}
		})
	}
	t.Run("no repository could be read", func(t *testing.T) {
		got := summaryOf(t, []Repo{unreadRepo("homelab/gone")}, ptr(5))
		if !strings.HasPrefix(got, "No repository could be read") || strings.ContainsAny(got, "0123456789*") {
			t.Errorf("summary = %q, want a sentence without a figure", got)
		}
	})
}

// section is the section of a digest under a heading, without it.
func section(t *testing.T, out, heading string) string {
	t.Helper()
	_, rest, ok := strings.Cut(out, "\n## "+heading+"\n")
	if !ok {
		t.Fatalf("the digest has no section %q:\n%s", heading, out)
	}
	text, _, _ := strings.Cut(rest, "\n## ")
	return text
}

// TestTheLongSectionsAreCollapsed holds AC-14 and AC-16 of #756: each heading is outside its block,
// whose label gives the rows of its table, an unreadable repository's included.
func TestTheLongSectionsAreCollapsed(t *testing.T) {
	one, two := busyRepo("homelab/cqrs"), busyRepo("homelab/board")
	one.Problems = []Problem{row("", "no shell </details>", ProblemUnknown, 1), row("", "no network", ProblemUnknown, 1)}
	one.Spend = []stats.TicketRow{{Number: 2, Title: "Lint", Open: true, SpendUSD: 1, BudgetUSD: 5}}
	one.Reviewer = stats.ReviewerRuns{Agent: "reviewer", OK: 1, Reviews: 1}
	from, to := period()
	out := renderAll([]Repo{one, two, unreadRepo("homelab/gone")}, from, to, "https://git")
	for heading, label := range map[string]string{"Outcomes": "22 rows", "Problems": "3 rows", "Spend against budget": "1 row"} {
		text := section(t, out, heading)
		if !strings.HasPrefix(text, "\n<details><summary>"+label+"</summary>\n\n") || !strings.HasSuffix(strings.TrimRight(text, "\n"), "\n\n</details>") {
			t.Errorf("%s is not one block labelled %q:\n%s", heading, label, text)
		}
	}
	outcomes := section(t, out, "Outcomes")
	for _, want := range []string{
		"| Measure | homelab/cqrs | homelab/board | homelab/gone | All |\n|---|---|---|---|---|\n| Question rounds | 0 | 0 | could not be read: 404 not found | 0 |\n| Questions | 0 | 0 |  | 0 |\n",
		"| Blocking findings | 4 | 4 |  | 8 |\n",
		"- homelab/cqrs: **Reviewer runs**",
	} {
		if !strings.Contains(outcomes, want) {
			t.Errorf("Outcomes misses %q:\n%s", want, outcomes)
		}
	}
	last := -1
	for _, name := range strings.Split(stats.OutcomeColumns, " | ") {
		at := strings.Index(outcomes, "\n| "+name+" | ")
		if at <= last {
			t.Errorf("no row %q after the one before it:\n%s", name, outcomes)
		}
		last = at
	}

	alone := section(t, renderAll([]Repo{one}, from, to, "https://git"), "Outcomes")
	if !strings.Contains(alone, "| Measure | homelab/cqrs |\n|---|---|\n") {
		t.Errorf("one repository has more than its column:\n%s", alone)
	}
}

// TestASectionWithoutARowIsNotCollapsed holds AC-15 of #756, and the errors of a repository when no
// problem was reported.
func TestASectionWithoutARowIsNotCollapsed(t *testing.T) {
	from, to := period()
	out := renderAll([]Repo{busyRepo("homelab/cqrs")}, from, to, "https://git")
	for heading, sentence := range map[string]string{"Problems": stats.NoProblems, "Spend against budget": "No ticket had a run."} {
		if text := section(t, out, heading); !strings.Contains(text, sentence) || strings.Contains(text, "<details>") {
			t.Errorf("%s:\n%s\nwant its sentence, not collapsed", heading, text)
		}
	}
	out = renderAll([]Repo{busyRepo("homelab/cqrs"), unreadRepo("homelab/gone")}, from, to, "https://git")
	if text := section(t, out, "Problems"); !strings.HasPrefix(text, "\n"+stats.NoProblems+"\n\n<details><summary>1 row</summary>\n\n") {
		t.Errorf("Problems with only an unreadable repository:\n%s", text)
	}
}

// TestHTMLInATitleOrAnErrorIsText holds AC-17 of #756, in every section that shows one: no tag of a
// title is left, plain, between backticks or behind a backslash.
func TestHTMLInATitleOrAnErrorIsText(t *testing.T) {
	const title = "a </details> b `</details>` c \\`</details>\\` d | e & f"
	const text = "a &lt;/details&gt; b \\`&lt;/details&gt;\\` c \\\\\\`&lt;/details&gt;\\\\\\` d | e &amp; f"
	inTable := strings.ReplaceAll(text, "|", `\|`)
	r := busyRepo("homelab/cqrs")
	r.Attention = []Ticket{{Number: 1, Title: title, Label: "ai/failed"}}
	r.Handoffs = []HandoffEntry{{Number: 3, Title: title, Digest: "abc", Files: []string{"f"}}}
	r.HandoffErrors = []HandoffError{{Number: 4, Title: title, Err: errors.New(title)}, {Err: errors.New(title)}}
	r.Releases = &Releases{CountErr: errors.New(title), Err: errors.New(title)}
	r.Spend = []stats.TicketRow{{Number: 2, Title: title}}
	from, to := period()
	out := renderAll([]Repo{r, {Name: "homelab/gone", Err: errors.New(title)}}, from, to, "https://git")
	if got, want := strings.Count(out, "</details>"), 3; got != want {
		t.Errorf("%d closing tags, want %d, one per collapsed section:\n%s", got, want, out)
	}
	if got, want := strings.Count(section(t, out, "Waiting for a human"), text), 5; got != want {
		t.Errorf("Waiting for a human shows the text %d times, want %d:\n%s", got, want, out)
	}
	if got := section(t, out, "Spend against budget"); !strings.Contains(got, "issues/2) "+inTable+" | closed |") {
		t.Errorf("Spend against budget misses the title as text:\n%s", got)
	}
	if got, want := strings.Count(out, "could not be read: "+inTable+" |"), 5; got != want {
		t.Errorf("the unreadable repository's error shows %d times, want %d:\n%s", got, want, out)
	}
}
