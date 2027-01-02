package digest

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/knowncauses"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
)

// The limits of the Problems section (#755, FR-7, FR-8): its rows, over every repository, and the runs
// a row links.
const (
	maxProblemRows  = 10
	maxProblemLinks = 3
)

// KnownCauses is what the problem lines of a repository are grouped with.
type KnownCauses struct {
	List knowncauses.List
	// Err is why the list could not be read; the lines are then grouped by exact text (EC-1).
	Err error
	// FixesURL is the web address of the repository that holds the fixes the list names, and Own tells
	// that it is the repository the digest reads: only then is the state of a fix read (EC-5).
	FixesURL string
	Own      bool
}

// ProblemState is what the digest knows of the cause of a problem row (FR-5).
type ProblemState int

const (
	ProblemUnknown    ProblemState = iota // no entry of the list matches the text
	ProblemOpen                           // the fix is not done, or the entry names none
	ProblemFixed                          // the ticket is closed, or the pull request merged
	ProblemNotChecked                     // the state of the fix could not be read
)

// Problem is a row of the Problems section: a known cause, or one exact text that no entry matches.
type Problem struct {
	// Cause is the name of the known cause, empty for an unmatched text.
	Cause string
	State ProblemState
	// Fix is the number of the cause's fix, 0 for none, and FixURL its address.
	Fix    int64
	FixURL string
	// Texts are the distinct texts of the row, and Agents the distinct agents, both sorted.
	Texts, Agents []string
	// Runs has each run that reported the row once, the latest first.
	Runs []ProblemRun
}

// ProblemRun is a run that reported a problem: when it ended and where it is recorded.
type ProblemRun struct {
	At    time.Time
	Place stats.Place
	// Engine is the engine version the run's comment names, empty when it names none, and Texts the texts
	// of the row the run reported, sorted.
	Engine string
	Texts  []string
}

// Label is the text the row is shown and sorted by: the cause's name, or the unmatched text.
func (p Problem) Label() string {
	if p.Cause != "" || len(p.Texts) == 0 {
		return p.Cause
	}
	return p.Texts[0]
}

// StateText is the row's state in words, with a link to the fix when the cause has one (FR-5). The
// number of a fix is only ever written in its link: bare, it would name an issue of the repository the
// digest is posted to (TD-6).
func (p Problem) StateText() string {
	link := ""
	if p.Fix != 0 {
		link = fmt.Sprintf(" ([#%d](%s))", p.Fix, p.FixURL)
	}
	switch p.State {
	case ProblemFixed:
		return fmt.Sprintf("fixed by [#%d](%s)", p.Fix, p.FixURL)
	case ProblemOpen:
		return "open" + link
	case ProblemNotChecked:
		return "not checked" + link
	default:
		return "no known cause"
	}
}

// compareProblems orders two rows: those not fixed first, then the most runs, then the text (FR-6). A
// cause and an unmatched text with the same wording stay in a fixed order.
func compareProblems(a, b Problem) int {
	rank := func(fixed bool) int {
		if fixed {
			return 1
		}
		return 0
	}
	return cmp.Or(
		cmp.Compare(rank(a.State == ProblemFixed), rank(b.State == ProblemFixed)),
		cmp.Compare(len(b.Runs), len(a.Runs)),
		cmp.Compare(a.Label(), b.Label()),
		cmp.Compare(b.Cause, a.Cause),
	)
}

// problemRows groups the problem texts of the runs from from to to by known cause, or by exact text
// when no entry of the list matches, in no order yet. A run counts once per row, whatever number of its
// texts fall in it (EC-2). A run marked Continues counts too: that mark can be on a run's own record,
// the only one that holds its problems.
func problemRows(tickets []stats.Ticket, list knowncauses.List, from, to time.Time) []*Problem {
	type key struct{ cause, text string }
	rows := map[key]*Problem{}
	var out []*Problem
	for _, t := range tickets {
		for _, run := range t.Runs {
			if run.At.Before(from) || run.At.After(to) {
				continue
			}
			var counted []*Problem // the rows this run is in
			for _, text := range run.Problems {
				k := key{text: text}
				cause, known := list.Match(text)
				if known {
					k = key{cause: cause.Name}
				}
				p := rows[k]
				if p == nil {
					p = &Problem{Cause: cause.Name, Fix: cause.Fix}
					rows[k] = p
					out = append(out, p)
				}
				p.Texts = addSorted(p.Texts, text)
				if !slices.Contains(counted, p) {
					counted = append(counted, p)
					p.Agents = addSorted(p.Agents, run.Agent)
					p.Runs = append(p.Runs, ProblemRun{At: run.At, Place: run.Place, Engine: run.Engine})
				}
				last := &p.Runs[len(p.Runs)-1] // this run's
				last.Texts = addSorted(last.Texts, text)
			}
		}
	}
	for _, p := range out {
		slices.SortStableFunc(p.Runs, func(a, b ProblemRun) int {
			// A record's end time has whole seconds: between two runs of one second, the later comment wins.
			return cmp.Or(b.At.Compare(a.At), cmp.Compare(b.Place.Comment, a.Place.Comment))
		})
	}
	return out
}

// addSorted adds s to a sorted list that does not hold it yet.
func addSorted(list []string, s string) []string {
	i, found := slices.BinarySearch(list, s)
	if found {
		return list
	}
	return slices.Insert(list, i, s)
}

// collectProblems groups the problems of the period and reads the state of each cause's fix from src,
// each fix once, and only for the causes reported (NFR-1). A state that cannot be read is logged, and
// its rows are not checked (EC-4).
func collectProblems(ctx context.Context, src stats.Source, tickets []stats.Ticket, causes KnownCauses, from, to time.Time, log *slog.Logger) []Problem {
	states := map[int64]ProblemState{}
	var out []Problem
	for _, p := range problemRows(tickets, causes.List, from, to) {
		switch {
		case p.Cause == "":
			p.State = ProblemUnknown
		case p.Fix == 0:
			p.State = ProblemOpen
		default:
			p.FixURL = fmt.Sprintf("%s/issues/%d", strings.TrimRight(causes.FixesURL, "/"), p.Fix)
			state, read := states[p.Fix]
			if !read {
				state = ProblemNotChecked
				if causes.Own {
					var err error
					if state, err = fixState(ctx, src, p.Fix); err != nil {
						log.Warn("fix of a known cause not read: its problems are shown as not checked", "fix", p.Fix, "error", err)
					}
				}
				states[p.Fix] = state
			}
			p.State = state
		}
		out = append(out, *p)
	}
	slices.SortFunc(out, compareProblems)
	return out
}

// fixState reads whether the ticket or pull request that fixes a cause is done (TD-5): a closed ticket
// is, and a closed pull request only when it was merged (EC-6).
func fixState(ctx context.Context, src stats.Source, number int64) (ProblemState, error) {
	is, err := src.GetIssue(ctx, number)
	if err != nil {
		return ProblemNotChecked, fmt.Errorf("read #%d: %w", number, err)
	}
	if is.Open {
		return ProblemOpen, nil
	}
	if !is.IsPull {
		return ProblemFixed, nil
	}
	merged, err := src.ListMergedPullRequests(ctx)
	if err != nil {
		return ProblemNotChecked, fmt.Errorf("list merged pull requests: %w", err)
	}
	for _, pr := range merged {
		if pr.Number == number {
			return ProblemFixed, nil
		}
	}
	return ProblemOpen, nil
}

// repoProblem is a row of the section with its repository.
type repoProblem struct {
	Problem
	repo string
}

// renderProblems writes the problems the agents of every repository reported, grouped by known cause,
// as one collapsed table of at most maxProblemRows rows, then what it left out; a repository that could
// not be read shows its error, beyond that limit (EC-9). Without a problem it says so, before the
// collapsed errors when there are some. Why the list of causes could not be read is never collapsed.
func renderProblems(b *strings.Builder, repos []Repo, serverURL string) {
	const intro = "What the agents reported about the harness on `PROBLEM:` lines. The lines of one known cause form one row, with the state of its fix; the lines with no known cause are grouped by exact text. `harness stats --by problem` lists the exact texts.\n\n"
	var rows []repoProblem
	var unread []Repo
	var listErr error
	for _, r := range repos {
		if listErr == nil {
			listErr = r.CausesErr // the repositories of one digest share the list
		}
		if r.Err != nil {
			unread = append(unread, r)
			continue
		}
		for _, p := range r.Problems {
			rows = append(rows, repoProblem{Problem: p, repo: r.Name})
		}
	}
	b.WriteString("\n## Problems\n\n")
	empty := len(rows)+len(unread) == 0
	if empty {
		b.WriteString(intro)
	}
	if listErr != nil {
		fmt.Fprintf(b, "The list of known causes could not be read, so every line is grouped by exact text: %s\n\n", stats.CodeSpan(listErr.Error()))
	}
	if empty {
		b.WriteString(stats.NoProblems + "\n")
		return
	}
	if len(rows) == 0 {
		b.WriteString(stats.NoProblems + "\n\n")
	}
	slices.SortStableFunc(rows, func(a, b repoProblem) int {
		return cmp.Or(compareProblems(a.Problem, b.Problem), cmp.Compare(a.repo, b.repo))
	})
	shown := min(len(rows), maxProblemRows)
	openRows(b, shown+len(unread))
	b.WriteString(intro + "| Repository | Problem | State | Runs | Agents | Recorded in |\n|---|---|---|---|---|---|\n")
	for _, p := range rows[:shown] {
		fmt.Fprintf(b, "| %s | %s | %s | %d | %s | %s |\n", p.repo, stats.CodeSpan(p.Label()), p.StateText(), len(p.Runs),
			strings.ReplaceAll(oneLine(strings.Join(p.Agents, ", ")), "|", `\|`), p.latestLinks(serverURL))
	}
	for _, r := range unread {
		fmt.Fprintf(b, "| %s | could not be read: %s | | | | |\n", r.Name, cell(r.Err.Error()))
	}
	renderLeftOut(b, rows[shown:], len(repos) > 1)
	closeRows(b)
}

// latestLinks links the latest runs of the row, then counts the others (FR-8).
func (p repoProblem) latestLinks(serverURL string) string {
	shown := min(len(p.Runs), maxProblemLinks)
	links := make([]string, 0, shown)
	for _, run := range p.Runs[:shown] {
		links = append(links, fmt.Sprintf("[#%d](%s)", run.Place.Number, run.Place.Link(serverURL, p.repo)))
	}
	out := strings.Join(links, " ")
	if more := len(p.Runs) - shown; more > 0 {
		out += fmt.Sprintf(" and %d more", more)
	}
	return out
}

// renderLeftOut writes the line below the table on the rows it left out, naming the fixed causes among
// them (FR-7), each with its repository when the digest covers several.
func renderLeftOut(b *strings.Builder, rows []repoProblem, several bool) {
	if len(rows) == 0 {
		return
	}
	var fixed []string
	for _, p := range rows {
		if p.State != ProblemFixed {
			continue
		}
		name := stats.CodeSpan(p.Label())
		if several {
			name += " in " + p.repo
		}
		fixed = append(fixed, fmt.Sprintf("%s (%s)", name, count(len(p.Runs), "run")))
	}
	of := "none of them fixed"
	if len(fixed) > 0 {
		of = fmt.Sprintf("%d of them fixed: %s", len(fixed), strings.Join(fixed, ", "))
	}
	fmt.Fprintf(b, "\n%s left out, %s. `harness stats --by problem` lists every text.\n", count(len(rows), "more row"), of)
}

// count is n with its noun, in the plural unless n is 1.
func count(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}
