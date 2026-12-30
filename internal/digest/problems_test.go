package digest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/knowncauses"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

const fixesURL = "https://git/homelab/ai-harness"

// ownCauses are causes, read by a digest of the repository that holds their fixes.
func ownCauses(causes ...knowncauses.Cause) KnownCauses {
	return KnownCauses{List: knowncauses.List{Causes: causes}, FixesURL: fixesURL, Own: true}
}

// report adds a comment of the bot on issue number that records a run which ended at end.
func report(mem *forge.Memory, number int64, id, agent string, end time.Time, problems ...string) {
	mem.AddComment(number, "ai-bot", "✅ done\n\n"+usage.Format(usage.Record{Version: usage.Version, RunID: id, Agent: agent, Model: "m",
		Outcome: usage.OK, End: end, Ticket: number, Problems: problems}))
}

// collected is the digest of mem with causes, which must be readable.
func collected(t *testing.T, src dispatch.Forge, causes KnownCauses, log *slog.Logger) Repo {
	t.Helper()
	from, to := period()
	r := Collect(context.Background(), "homelab/ai-harness", NewCache(src), "ai-bot", budgets{}, nil, causes, from.Add(-to.Sub(from)), from, to, log)
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	return r
}

// problemsSection is the Problems section of the digest of repos.
func problemsSection(t *testing.T, repos ...Repo) string {
	t.Helper()
	from, to := period()
	_, after, ok := strings.Cut(renderAll(repos, from, to, "https://git/"), "\n## Problems\n\n")
	if !ok {
		t.Fatal("no Problems section")
	}
	section, _, _ := strings.Cut(after, "\n## ")
	return section
}

// tableRows are the rows of the section's table, without its header.
func tableRows(section string) []string {
	var out []string
	for _, l := range strings.Split(section, "\n") {
		if strings.HasPrefix(l, "| ") && !strings.HasPrefix(l, "| Repository |") {
			out = append(out, l)
		}
	}
	return out
}

func commentLink(t *testing.T, mem *forge.Memory, number int64, i int) string {
	t.Helper()
	cs, err := mem.ListComments(context.Background(), number)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("[#%d](https://git/homelab/ai-harness/issues/%d#issuecomment-%d)", number, number, cs[i].ID)
}

// #755 AC-1, AC-2, AC-3, AC-4: the lines of one cause are one row, whatever their wording, a run counts
// once in it, a text goes to the first entry only, and an unmatched text shows literally.
func TestTheDigestGroupsTheProblemsByCause(t *testing.T) {
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true, "status/in-progress")
	now := time.Now()
	report(mem, 4, "1-c1", "reviewer", now.Add(-3*time.Minute), "The scout has NO  tools")
	report(mem, 4, "2-c2", "implementer", now.Add(-2*time.Minute), "scout has no tools, so I ran the tests", "again: Scout has no tools")
	report(mem, 4, "3-c3", "reviewer", now.Add(-time.Minute), "x` @someone <b>x</b> | `y")
	r := collected(t, mem, ownCauses(
		knowncauses.Cause{Name: "Scout @team <i>|", Texts: []string{"scout has no tools"}},
		knowncauses.Cause{Name: "Broad", Texts: []string{"no tools"}},
	), discard)
	got := tableRows(problemsSection(t, r))
	want := []string{
		"| homelab/ai-harness | `Scout @team <i>\\|` | open | 2 | implementer, reviewer | " + commentLink(t, mem, 4, 1) + " " + commentLink(t, mem, 4, 0) + " |",
		"| homelab/ai-harness | ``x` @someone <b>x</b> \\| `y`` | no known cause | 1 | reviewer | " + commentLink(t, mem, 4, 2) + " |",
	}
	if !slices.Equal(got, want) {
		t.Errorf("rows\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if texts := r.Problems[0].Texts; len(texts) != 3 {
		t.Errorf("texts of the cause %q, want the 3 wordings", texts)
	}
}

// #755 TD-4: a run's own record marked as continuing a segment still holds its problems, a run outside
// the period does not count, and a cause and a text with the same wording are two rows.
func TestProblemRows(t *testing.T) {
	from := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 7)
	tickets := []stats.Ticket{{Number: 4, Runs: []stats.Run{
		{Agent: "a", At: from, Continues: true, Problems: []string{"no shell"}},
		{Agent: "a", At: to, Problems: []string{"Shell"}},
		{Agent: "b", At: from.Add(-time.Second), Problems: []string{"no shell"}},
		{Agent: "b", At: to.Add(time.Second), Problems: []string{"no shell"}},
	}}}
	list := knowncauses.List{Causes: []knowncauses.Cause{{Name: "Shell", Texts: []string{"no shell"}}}}
	rows := problemRows(tickets, list, from, to)
	if len(rows) != 2 || rows[0].Cause != "Shell" || len(rows[0].Runs) != 1 || rows[1].Cause != "" || rows[1].Label() != "Shell" {
		t.Errorf("rows %+v", rows)
	}
}

// #755 D-3: of two runs that ended in the same second, the later comment is the more recent.
func TestRunsThatEndedInTheSameSecond(t *testing.T) {
	from := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	tickets := []stats.Ticket{{Number: 4, Runs: []stats.Run{
		{Agent: "a", At: from, Place: stats.Place{Number: 4, Comment: 1}, Problems: []string{"no shell"}},
		{Agent: "a", At: from, Place: stats.Place{Number: 4, Comment: 2}, Problems: []string{"no shell"}},
	}}}
	rows := problemRows(tickets, knowncauses.List{}, from, from.AddDate(0, 0, 7))
	if len(rows) != 1 || len(rows[0].Runs) != 2 || rows[0].Runs[0].Place.Comment != 2 {
		t.Errorf("rows %+v, want one whose first run is of comment 2", rows)
	}
}

// #755 AC-5, AC-6: a closed ticket and a merged pull request are fixes done; an open ticket, a pull
// request closed without a merge and no fix are not, and neither is a ticket reopened since.
func TestTheStateOfAFix(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true)
	mem.AddIssue(20, false)
	mem.AddIssue(21, true)
	var pulls []int64
	for _, head := range []string{"merged", "closed"} {
		pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: head, Base: "main", Title: head})
		if err != nil {
			t.Fatal(err)
		}
		if err := mem.ClosePullRequest(ctx, pr.Number); err != nil {
			t.Fatal(err)
		}
		pulls = append(pulls, pr.Number)
	}
	mem.Pulls[0].Merged = true
	causes := ownCauses(
		knowncauses.Cause{Name: "closed ticket", Texts: []string{"p1"}, Fix: 20},
		knowncauses.Cause{Name: "merged pull", Texts: []string{"p2"}, Fix: pulls[0]},
		knowncauses.Cause{Name: "open ticket", Texts: []string{"p3"}, Fix: 21},
		knowncauses.Cause{Name: "closed pull", Texts: []string{"p4"}, Fix: pulls[1]},
		knowncauses.Cause{Name: "no fix", Texts: []string{"p5"}},
	)
	report(mem, 4, "1-c1", "reviewer", time.Now(), "p1", "p2", "p3", "p4", "p5")
	link := func(n int64) string { return fmt.Sprintf("[#%d](%s/issues/%d)", n, fixesURL, n) }
	check := func(want ...string) {
		t.Helper()
		rows := tableRows(problemsSection(t, collected(t, mem, causes, discard)))
		if len(rows) != len(want) {
			t.Fatalf("rows %q", rows)
		}
		for i, w := range want {
			if !strings.Contains(rows[i], "| "+w+" | 1 |") {
				t.Errorf("row %d %q misses %q", i, rows[i], w)
			}
		}
	}
	check("`closed pull` | open ("+link(pulls[1])+")", "`no fix` | open", "`open ticket` | open ("+link(21)+")",
		"`closed ticket` | fixed by "+link(20), "`merged pull` | fixed by "+link(pulls[0]))
	mem.SetOpen(20, true)
	check("`closed pull` | open ("+link(pulls[1])+")", "`closed ticket` | open ("+link(20)+")", "`no fix` | open", "`open ticket` | open ("+link(21)+")",
		"`merged pull` | fixed by "+link(pulls[0]))
}

// countingIssues counts the reads of each issue, and fails those of the issue fail.
type countingIssues struct {
	*forge.Memory
	reads map[int64]int
	fail  int64
}

func (c countingIssues) GetIssue(ctx context.Context, number int64) (forge.Issue, error) {
	c.reads[number]++
	if number == c.fail {
		return forge.Issue{}, errors.New("503 unavailable")
	}
	return c.Memory.GetIssue(ctx, number)
}

// #755 AC-11, AC-13, AC-14: a fix is read once, only when its cause is reported and only in the
// repository that holds it; one that cannot be read is logged once, and its rows are not checked.
func TestTheFixesRead(t *testing.T) {
	shared := []knowncauses.Cause{
		{Name: "one", Texts: []string{"p1"}, Fix: 20},
		{Name: "two", Texts: []string{"p2"}, Fix: 20},
		{Name: "not reported", Texts: []string{"p3"}, Fix: 21},
	}
	other := ownCauses(shared...)
	other.Own = false
	missing := ownCauses(knowncauses.Cause{Name: "one", Texts: []string{"p1"}, Fix: 99}, knowncauses.Cause{Name: "two", Texts: []string{"p2"}, Fix: 99})
	tests := []struct {
		name   string
		causes KnownCauses
		fail   int64
		reads  map[int64]int // of the fixes
		state  string
		warns  int
	}{
		{"read once", ownCauses(shared...), 0, map[int64]int{20: 1}, "fixed by [#20](" + fixesURL + "/issues/20)", 0},
		{"the platform fails", ownCauses(shared...), 20, map[int64]int{20: 1}, "not checked ([#20](" + fixesURL + "/issues/20))", 1},
		{"a number not found", missing, 0, map[int64]int{99: 1}, "not checked ([#99](" + fixesURL + "/issues/99))", 1},
		{"another repository", other, 0, map[int64]int{}, "not checked ([#20](" + fixesURL + "/issues/20))", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			mem.AddIssue(4, true)
			mem.AddIssue(20, false)
			mem.AddIssue(21, false)
			for _, n := range []int64{20, 21} { // before both periods, else the cost per closed ticket reads them too
				mem.SetClosed(n, time.Now().AddDate(0, -1, 0))
			}
			mem.SetFile("main", "docs/releases.md", "# Release notes\n")
			report(mem, 4, "1-c1", "reviewer", time.Now(), "p1", "p2")
			src := countingIssues{Memory: mem, reads: map[int64]int{}, fail: tt.fail}
			var logs bytes.Buffer
			r := collected(t, src, tt.causes, slog.New(slog.NewTextHandler(&logs, nil)))
			delete(src.reads, 4) // the ticket of the run
			if fmt.Sprint(src.reads) != fmt.Sprint(tt.reads) {
				t.Errorf("reads %v, want %v", src.reads, tt.reads)
			}
			section := problemsSection(t, r)
			if n := strings.Count(section, "| "+tt.state+" | 1 |"); n != 2 {
				t.Errorf("%d rows with %q, want 2:\n%s", n, tt.state, section)
			}
			if n := strings.Count(logs.String(), "level=WARN"); n != tt.warns || (n > 0 && !strings.Contains(logs.String(), "fix=")) {
				t.Errorf("%d warnings, want %d that name the fix:\n%s", n, tt.warns, logs.String())
			}
		})
	}
}

// row is a problem with n runs.
func row(cause, text string, state ProblemState, n int) Problem {
	p := Problem{Cause: cause, State: state, Texts: []string{text}, Agents: []string{"a"}, Runs: make([]ProblemRun, n)}
	if state == ProblemFixed {
		p.Fix, p.FixURL = 20, fixesURL+"/issues/20"
	}
	return p
}

// #755 AC-7, AC-8, AC-10: the rows not fixed come first, over every repository; at most 10 are shown, an
// unreadable repository aside, and the line below says what was left out.
func TestTheProblemsShown(t *testing.T) {
	texts := func(n int) []Problem {
		var out []Problem
		for i := range n {
			out = append(out, row("", fmt.Sprintf("text %02d", i), ProblemUnknown, 1))
		}
		return out
	}
	// The order by runs differs from the order by name: F4, F2, F3, F1.
	fixed := []Problem{row("F1", "f", ProblemFixed, 1), row("F2", "f", ProblemFixed, 5), row("F3", "f", ProblemFixed, 2), row("F4", "f", ProblemFixed, 9)}
	const command = "`harness stats --by problem` lists every text."
	tests := []struct {
		name  string
		repos []Repo
		rows  int
		first string // the first row holds it
		last  string // the last row holds it
		below string // the line below the table, "" for none
	}{
		{"a fixed cause comes last", []Repo{{Name: "o/r", Problems: append(texts(2), fixed[3])}}, 3, "`text 00`", "| `F4` | fixed by", ""},
		{"three fixed causes left out", []Repo{{Name: "o/r", Problems: append(texts(9), fixed...)}}, 10, "`text 00`", "`F4`",
			"3 more rows left out, 3 of them fixed: `F2` (5 runs), `F3` (2 runs), `F1` (1 run). " + command},
		{"one open row left out", []Repo{{Name: "o/r", Problems: texts(11)}}, 10, "`text 00`", "`text 09`", "1 more row left out, none of them fixed. " + command},
		{"the most runs come first", []Repo{{Name: "o/r", Problems: append(texts(10), row("", "zz", ProblemUnknown, 4))}}, 10, "`zz`", "`text 08`",
			"1 more row left out, none of them fixed. " + command},
		{"ten rows and an unreadable repository", []Repo{{Name: "o/gone", Err: errors.New("404 not found")}, {Name: "o/r", Problems: texts(10)}}, 11,
			"`text 00`", "| o/gone | could not be read: 404 not found | | | | |", ""},
		{"several repositories", []Repo{{Name: "o/a", Problems: append(texts(5), fixed[0])}, {Name: "o/b", Problems: append(texts(5), fixed[1])}}, 10,
			"| o/a | `text 00`", "| o/b | `text 04`", "2 more rows left out, 2 of them fixed: `F2` in o/b (5 runs), `F1` in o/a (1 run). " + command},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			section := problemsSection(t, tt.repos...)
			rows := tableRows(section)
			if len(rows) != tt.rows || !strings.Contains(rows[0], tt.first) || !strings.Contains(rows[len(rows)-1], tt.last) {
				t.Fatalf("%d rows, want %d, the first with %q and the last with %q:\n%s", len(rows), tt.rows, tt.first, tt.last, section)
			}
			_, below, _ := strings.Cut(section, rows[len(rows)-1]+"\n")
			below, closed := strings.CutSuffix(strings.TrimSpace(below), "</details>") // the section is collapsed (#756)
			if !closed || strings.TrimSpace(below) != tt.below {
				t.Errorf("below the table %q (block closed: %v), want %q", strings.TrimSpace(below), closed, tt.below)
			}
			if label := fmt.Sprintf("<details><summary>%d rows</summary>", tt.rows); !strings.HasPrefix(section, label) {
				t.Errorf("the section does not open on %q:\n%s", label, section)
			}
		})
	}
}

// #755 AC-9: a row links the 3 runs that ended last, whatever the order of their tickets.
func TestTheLatestRunsAreLinked(t *testing.T) {
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	now := time.Now()
	for i, n := range []int64{4, 5, 6, 7, 8} { // #4 ended last, then #8, #7, #6, #5
		mem.AddIssue(n, true)
		end := now.Add(time.Duration(i-10) * time.Minute)
		if n == 4 {
			end = now
		}
		report(mem, n, fmt.Sprintf("%d-c1", n), "reviewer", end, "no shell")
	}
	rows := tableRows(problemsSection(t, collected(t, mem, ownCauses(knowncauses.Cause{Name: "Shell", Texts: []string{"no shell"}}), discard)))
	want := "| 5 | reviewer | " + commentLink(t, mem, 4, 0) + " " + commentLink(t, mem, 8, 0) + " " + commentLink(t, mem, 7, 0) + " and 2 more |"
	if len(rows) != 1 || !strings.HasSuffix(rows[0], want) {
		t.Errorf("rows %q, want one ending %q", rows, want)
	}
}

// #755 AC-12, EC-1: without a list, the texts are grouped exactly, and the section and the retro's input
// say why, literally.
func TestTheDigestWithoutAList(t *testing.T) {
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true)
	report(mem, 4, "1-c1", "reviewer", time.Now(), "no shell", "No shell")
	r := collected(t, mem, KnownCauses{Err: errors.New("entry 2: <b>bad</b>\nentry 3: @team"), FixesURL: fixesURL, Own: true}, discard)
	section := problemsSection(t, r)
	if !strings.Contains(section, "could not be read, so every line is grouped by exact text: `entry 2: <b>bad</b> entry 3: @team`\n\n<details>") {
		t.Errorf("the section does not say why, above its collapsed table:\n%s", section)
	}
	if rows := tableRows(section); len(rows) != 2 || !strings.Contains(rows[0], "| `No shell` | no known cause |") || !strings.Contains(rows[1], "| `no shell` | no known cause |") {
		t.Errorf("rows %q", rows)
	}
	in := RetroInput(r, "", nil, "", "", "https://git")
	if !strings.Contains(in.CausesNote, "entry 2") || len(in.Causes) != 0 || len(in.Problems) != 2 {
		t.Errorf("retro input %+v", in)
	}
}

// #755 AC-15: the retro gets every row uncut, the causes apart from the unmatched texts.
func TestTheRetroGetsEveryProblem(t *testing.T) {
	r := Repo{Name: "o/r", Problems: []Problem{row("Open", "a", ProblemOpen, 12)}}
	for i := range 12 {
		r.Problems = append(r.Problems, row("", fmt.Sprintf("text %02d", i), ProblemUnknown, 1))
	}
	r.Problems = append(r.Problems, row("Done", "b", ProblemFixed, 5))
	in := RetroInput(r, "", nil, "", "", "https://git")
	if len(in.Causes) != 2 || len(in.Problems) != 12 {
		t.Fatalf("%d causes and %d texts, want 2 and 12", len(in.Causes), len(in.Problems))
	}
	if c := in.Causes[0]; c.Name != "Open" || c.State != "open" || len(c.Links) != 12 || !slices.Equal(c.Texts, []string{"a"}) {
		t.Errorf("cause %+v", c)
	}
	if c := in.Causes[1]; c.Name != "Done" || c.State != "fixed by [#20]("+fixesURL+"/issues/20)" || len(c.Links) != 5 {
		t.Errorf("cause %+v", c)
	}
	in.Problems = nil
	if in.Quiet() {
		t.Error("a week with a known cause only is quiet")
	}
}

// TestTheDigestSaysWhenNoRunReportedAProblem holds FR-11 of #421 and #755 AC-19.
func TestTheDigestSaysWhenNoRunReportedAProblem(t *testing.T) {
	section := problemsSection(t, Repo{Name: "homelab/cqrs"})
	if !strings.Contains(section, stats.NoProblems) || strings.Contains(section, "|") {
		t.Errorf("want the sentence and no table:\n%s", section)
	}
}

// #755 D-4: an unreadable list shows even in a period with no problem line, above the sentence.
func TestTheDigestSaysTheListIsUnreadableWithoutAProblem(t *testing.T) {
	section := problemsSection(t, Repo{Name: "o/r", CausesErr: errors.New("no such file")})
	_, after, ok := strings.Cut(section, "could not be read, so every line is grouped by exact text: `no such file`\n")
	if !ok || strings.TrimSpace(after) != stats.NoProblems {
		t.Errorf("want the reason, then the sentence and no table:\n%s", section)
	}
}
