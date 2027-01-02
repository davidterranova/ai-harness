package stats

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// NoProblems is the Problems section of a period in which no run reported a problem.
const NoProblems = "No run of the period reported a problem. Only runs of an engine that knows problem lines, from the release that added them on, can report one."

// ProblemColumns are the Markdown columns of a problem group, after any column of the caller's.
const ProblemColumns = "Problem | Runs | Agents | Recorded in"

// Place is where a run is recorded: a conversation comment (Comment), or a review or line comment
// (URL, the platform's link, which may be empty), on issue or pull request Number.
type Place struct {
	Number  int64
	Comment int64
	URL     string
}

// Link is the place's link: the platform's own when it has one, else the conversation comment's
// anchor on the issue, else the issue or pull request itself.
func (p Place) Link(server, repo string) string {
	if p.URL != "" {
		return p.URL
	}
	base := fmt.Sprintf("%s/%s/issues/%d", strings.TrimRight(server, "/"), repo, p.Number)
	if p.Comment != 0 {
		return base + "#issuecomment-" + strconv.FormatInt(p.Comment, 10)
	}
	return base
}

// Problem is a problem text the runs of a period reported, with the runs that reported it. An unstable
// check has the same shape, with its command as the text (Report.UnstableChecks).
type Problem struct {
	Text string
	// Runs is how many runs reported it; Places has where each one is recorded, in run order.
	Runs int
	// Agents are the agents of those runs, distinct and sorted.
	Agents []string
	Places []Place
}

// Links are the links to the places of the runs that reported the problem.
func (p Problem) Links(server, repo string) []string {
	out := make([]string, 0, len(p.Places))
	for _, pl := range p.Places {
		out = append(out, pl.Link(server, repo))
	}
	return out
}

// Cells are the problem's Markdown cells, ProblemColumns: its text as inline code, so that nothing in
// it renders or mentions anyone (NFR-2), and a link to each run.
func (p Problem) Cells(server, repo string) string {
	links := make([]string, 0, len(p.Places))
	for _, pl := range p.Places {
		links = append(links, fmt.Sprintf("[#%d](%s)", pl.Number, pl.Link(server, repo)))
	}
	return fmt.Sprintf("%s | %d | %s | %s", CodeSpan(p.Text), p.Runs, cell(strings.Join(p.Agents, ", ")), strings.Join(links, " "))
}

// CodeSpan writes s as one Markdown code span that fits in a table cell: delimited by one backtick
// more than its longest run of backticks, padded with a space when it starts or ends with one, and
// with `|` escaped, which a GFM table cell reads back as `|` inside the span.
func CodeSpan(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	longest, run := 0, 0
	for _, r := range s {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", longest+1)
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") {
		s = " " + s + " "
	}
	return fence + strings.ReplaceAll(s, "|", `\|`) + fence
}

// byText groups what texts gives of each run from from to to by exact text: the one of the most runs
// first, then by text.
func byText(tickets []Ticket, from, to time.Time, texts func(Run) []string) []Problem {
	groups := map[string]*Problem{}
	for _, t := range tickets {
		for _, run := range t.Runs {
			if run.At.Before(from) || run.At.After(to) {
				continue
			}
			for _, text := range texts(run) {
				p := groups[text]
				if p == nil {
					p = &Problem{Text: text}
					groups[text] = p
				}
				p.Runs++
				p.Places = append(p.Places, run.Place)
				if !slices.Contains(p.Agents, run.Agent) {
					p.Agents = append(p.Agents, run.Agent)
				}
			}
		}
	}
	out := make([]Problem, 0, len(groups))
	for _, p := range groups {
		slices.Sort(p.Agents)
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Runs != out[j].Runs {
			return out[i].Runs > out[j].Runs
		}
		return out[i].Text < out[j].Text
	})
	return out
}

// withProblems tells whether the selection by shows the problems.
func withProblems(by string) bool { return by == "" || by == "problem" }

func problemsMarkdown(b *strings.Builder, server, repo string, ps []Problem) {
	b.WriteString("\n## Problems\n\nWhat the agents of the period reported about the harness on `PROBLEM:` lines: a tool or command they needed, context missing from their task, a false premise. Identical texts form one group.\n\n")
	if len(ps) == 0 {
		b.WriteString(NoProblems + "\n")
		return
	}
	fmt.Fprintf(b, "| %s |\n|---|---|---|---|\n", ProblemColumns)
	for _, p := range ps {
		fmt.Fprintf(b, "| %s |\n", p.Cells(server, repo))
	}
}

type problemJSON struct {
	Problem string   `json:"problem"`
	Runs    int      `json:"runs"`
	Agents  []string `json:"agents"`
	Links   []string `json:"links"`
}

func problemsJSON(server, repo string, ps []Problem) *[]problemJSON {
	out := make([]problemJSON, 0, len(ps))
	for _, p := range ps {
		out = append(out, problemJSON{Problem: p.Text, Runs: p.Runs, Agents: p.Agents, Links: p.Links(server, repo)})
	}
	return &out
}

func problemsCSV(server, repo string, ps []Problem) [][]string {
	out := [][]string{{"table", "problem", "runs", "agents", "links"}}
	for _, p := range ps {
		out = append(out, []string{"problems", p.Text, strconv.Itoa(p.Runs), strings.Join(p.Agents, " "), strings.Join(p.Links(server, repo), " ")})
	}
	return out
}
