package eval

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// The formats `--format` takes.
const (
	FormatMarkdown = "md"
	FormatJSON     = "json"
)

// Report is an eval's result: one line per run, the totals and the notes.
type Report struct {
	Agent     string
	Candidate Candidate
	DryRun    bool
	Runs      []RunLine
	// Counts are the scorer's counts, such as unparsed lines and failed original runs.
	Counts map[string]int
	// CurrentText is set when a replay used the current description or comments (EC-2), Replayed when
	// at least one request was rebuilt (the checks ran again).
	CurrentText, Replayed bool
	// Spent is what the guard counted.
	Spent float64
}

// Candidate is the configuration the eval measures.
type Candidate struct {
	Model   string `json:"model"`
	Effort  string `json:"effort"`
	Harness string `json:"harness"`
}

// Side is one side of a run: the original's or the candidate's.
type Side struct {
	Model     string  `json:"model"`
	Effort    string  `json:"effort"`
	CostUSD   float64 `json:"cost_usd"`
	CostKnown bool    `json:"cost_known"`
	Turns     int     `json:"turns"`
	Resumed   int     `json:"resumed,omitempty"`
}

// RunLine is one run of the report.
type RunLine struct {
	Ticket int64
	Round  int
	// Designed is whether the ticket's description holds a design block (FR-14): it picks the totals'
	// group. SetDesigned is what the set says; a difference is flagged.
	Designed    bool
	SetDesigned bool
	// Size is the ticket's size as the set gives it, empty when none; with Designed, it picks the
	// run's cell in the totals.
	Size      string
	Original  Side
	Candidate Side
	Estimate  float64
	Outcome   string
	Reason    string
	Score     *Score
	Flags     []string
}

// Total is the sum of a group of runs.
type Total struct {
	Runs          int     `json:"runs"`
	OriginalUSD   float64 `json:"original_cost_usd"`
	OriginalTurns int     `json:"original_turns"`
	CandidateUSD  float64 `json:"candidate_cost_usd"`
	CandTurns     int     `json:"candidate_turns"`
	EstimateUSD   float64 `json:"estimate_usd"`
	Num           int     `json:"num"`
	Den           int     `json:"den"`
	Display       string  `json:"display"`
	// The implementer's (#402): the precision of the files changed (Num/Den being their recall), and
	// how many runs' checks ran and passed.
	PrecisionNum int `json:"precision_num,omitempty"`
	PrecisionDen int `json:"precision_den,omitempty"`
	ChecksRan    int `json:"checks_ran,omitempty"`
	ChecksPassed int `json:"checks_passed,omitempty"`
}

// Totals are the totals of all runs, of designed tickets and of undesigned ones (FR-12, FR-14), and
// of each cell of a `model_by_size` map (agent.Cells), every cell always present.
type Totals struct {
	All        Total            `json:"all"`
	Designed   Total            `json:"designed"`
	Undesigned Total            `json:"undesigned"`
	Cells      map[string]Total `json:"cells"`
}

// Totals sums the runs. A run not run, skipped or n/a adds nothing to the recall; the costs are those
// of the runs that ran (and, in a dry run, the estimates). A run counts in a cell only when its ticket
// has a size in the set: the cell of that size, designed when its description holds a design block.
func (r Report) Totals() Totals {
	t := Totals{Cells: map[string]Total{}}
	cells := map[string]*Total{}
	for _, c := range agent.Cells {
		cells[c] = &Total{}
	}
	for _, l := range r.Runs {
		group := &t.Undesigned
		if l.Designed {
			group = &t.Designed
		}
		groups := []*Total{&t.All, group}
		if cell, ok := cells[agent.CellName(l.Size, l.Designed)]; ok && agent.IsSize(l.Size) {
			groups = append(groups, cell)
		}
		for _, g := range groups {
			g.add(l)
		}
	}
	for _, g := range []*Total{&t.All, &t.Designed, &t.Undesigned} {
		g.Display = ratio(g.Num, g.Den)
	}
	for c, g := range cells {
		g.Display = ratio(g.Num, g.Den)
		t.Cells[c] = *g
	}
	return t
}

func (g *Total) add(l RunLine) {
	ran := l.Outcome == OutcomeOK || l.Outcome == OutcomeFailed || l.Outcome == OutcomeInterrupted
	if !ran && l.Outcome != OutcomeDryRun {
		return
	}
	g.Runs++
	g.OriginalUSD += l.Original.CostUSD
	g.OriginalTurns += l.Original.Turns
	g.EstimateUSD += l.Estimate
	g.CandidateUSD += l.Candidate.CostUSD
	g.CandTurns += l.Candidate.Turns
	if l.Score == nil {
		return
	}
	if l.Score.Den > 0 {
		g.Num += l.Score.Num
		g.Den += l.Score.Den
	}
	if f := l.Score.Files; f != nil {
		g.PrecisionNum += f.Shared
		g.PrecisionDen += f.Candidate
	}
	if c := l.Score.Checks; c != nil && c.Ran {
		g.ChecksRan++
		if c.Passed {
			g.ChecksPassed++
		}
	}
}

// ratio is a recall: n/a when nothing was confirmed (EC-7).
func ratio(num, den int) string {
	if den == 0 {
		return "n/a"
	}
	return fmt.Sprintf("%d/%d", num, den)
}

// Notes are the report's notes, each given once.
func (r Report) Notes() []string {
	var notes []string
	if r.CurrentText {
		notes = append(notes, "The descriptions and comments were read as they are now: an edit made after a run is in its replayed task.")
	}
	// The implementer's task holds no checks report, and a refinement runs no check.
	if r.Replayed && r.Agent != AgentImplementer && r.Agent != AgentRefiner {
		notes = append(notes, "The checks were run again on the scratch checkout: the candidate saw a fresh checks report, not the original one.")
	}
	if r.zeroSubstitute() {
		notes = append(notes, "No original run of the selection has a readable cost: the substituted estimates are $0, so --max-usd cannot stop those runs.")
	}
	if n := r.Counts[CountFailedOriginals]; n > 0 {
		notes = append(notes, fmt.Sprintf("At least %d failed original %s run(s) were left out: they posted no review to score against.", n, r.Agent))
	}
	return notes
}

// zeroSubstitute reports whether an estimate was substituted with no known cost to take (EC-12).
func (r Report) zeroSubstitute() bool {
	for _, l := range r.Runs {
		if l.Estimate == 0 && slices.Contains(l.Flags, FlagSubstituted) {
			return true
		}
	}
	return false
}

// Write prints the report in the format.
func (r Report) Write(w io.Writer, format string) error {
	switch format {
	case FormatJSON:
		return r.writeJSON(w)
	case FormatMarkdown, "":
		_, err := io.WriteString(w, r.Markdown())
		return err
	}
	return fmt.Errorf("unknown format %q (want md or json)", format)
}

// CheckFormat accepts the formats Write takes.
func CheckFormat(f string) error {
	if f == FormatMarkdown || f == FormatJSON {
		return nil
	}
	return fmt.Errorf("--format %q: want md or json", f)
}

func usd(v float64) string { return fmt.Sprintf("$%.2f", v) }

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

func (s Side) cost() string {
	if !s.CostKnown {
		return "unknown"
	}
	return usd(s.CostUSD)
}

func (l RunLine) outcome() string {
	if l.Reason == "" || l.Outcome == OutcomeOK {
		return l.Outcome
	}
	return l.Outcome + ": " + oneLine(l.Reason)
}

func (l RunLine) score() string {
	if l.Score == nil {
		return ""
	}
	if s := l.Score; s.Files != nil || s.Checks != nil {
		return s.implementer()
	}
	if q := l.Score.Questions; q != nil {
		return fmt.Sprintf("questions %d → %d, matched %s", q.Original, q.Candidate, ratio(l.Score.Num, l.Score.Den))
	}
	return ratio(l.Score.Num, l.Score.Den)
}

// implementer is an implementer's score in the report: the files' recall and precision, "k of n" of
// the merged pull request's files and "k of m" of the candidate's (O-12), and the checks' outcome.
func (s Score) implementer() string {
	var parts []string
	if f := s.Files; f != nil {
		parts = append(parts, fmt.Sprintf("files: %d of %d merged, %d of %d changed", f.Shared, f.Merged, f.Shared, f.Candidate))
	}
	if s.Checks != nil {
		parts = append(parts, "checks: "+s.Checks.String())
	}
	return strings.Join(parts, "; ")
}

// scoreName is the name of the totals' score: the refiner's matched questions, else the recall.
func (r Report) scoreName() string {
	if r.Agent == AgentRefiner {
		return "Matched questions"
	}
	return "Recall"
}

// matchedQuestions lists, for each scored refinement, which of the original round's questions the
// candidate's match (FR-4).
func (r Report) matchedQuestions() []string {
	var out []string
	for _, l := range r.Runs {
		if l.Score == nil || l.Score.Questions == nil {
			continue
		}
		q := l.Score.Questions
		line := fmt.Sprintf("- #%d: the original asked %d, the candidate %d", l.Ticket, q.Original, q.Candidate)
		switch {
		case l.Score.Den == 0:
			line += "; match n/a"
		case len(q.Matched) == 0:
			line += "; none of the original's matched"
		default:
			line += "; matched:"
		}
		out = append(out, line)
		for _, n := range q.Matched {
			text := ""
			if n-1 < len(q.Questions) {
				text = ": " + oneLine(q.Questions[n-1])
			}
			out = append(out, fmt.Sprintf("  - question %d%s", n, text))
		}
	}
	return out
}

func (l RunLine) candidateCost() string {
	switch {
	case l.Candidate.CostKnown:
		return usd(l.Candidate.CostUSD)
	case l.Outcome == OutcomeOK || l.Outcome == OutcomeFailed || l.Outcome == OutcomeInterrupted:
		return "unknown (estimate counted)"
	}
	return ""
}

func oneLine(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(s), "\n", " "), "|", "\\|")
}

// Markdown is the report as a Markdown table, its totals and its notes.
func (r Report) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Eval of the %s\n\nCandidate: model %s, effort %s, prompts from `%s`.\n\n", r.Agent,
		orDefault(r.Candidate.Model), orDefault(r.Candidate.Effort), r.Candidate.Harness)
	b.WriteString("| Ticket | Round | Designed | Original model | Original effort | Original cost | Original turns | Estimate | Candidate model | Candidate effort | Candidate cost | Candidate turns | Outcome | Score | Flags |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, l := range r.Runs {
		cturns := ""
		if l.Candidate.Turns > 0 || l.Candidate.CostKnown {
			cturns = fmt.Sprint(l.Candidate.Turns)
		}
		fmt.Fprintf(&b, "| #%d | %d | %s | %s | %s | %s | %d | %s | %s | %s | %s | %s | %s | %s | %s |\n",
			l.Ticket, l.Round, yesNo(l.Designed), orUnknown(l.Original.Model), orUnknown(l.Original.Effort), l.Original.cost(), l.Original.Turns,
			usd(l.Estimate), orDefault(l.Candidate.Model), orDefault(l.Candidate.Effort), l.candidateCost(), cturns, l.outcome(), l.score(), strings.Join(l.Flags, ", "))
	}
	t := r.Totals()
	impl := r.Agent == AgentImplementer
	if impl {
		b.WriteString("\n## Totals\n\n| Group | Runs | Original cost | Original turns | Estimate | Candidate cost | Candidate turns | Files recall | Files precision | Checks passed |\n|---|---|---|---|---|---|---|---|---|---|\n")
	} else {
		fmt.Fprintf(&b, "\n## Totals\n\n| Group | Runs | Original cost | Original turns | Estimate | Candidate cost | Candidate turns | %s |\n|---|---|---|---|---|---|---|---|\n", r.scoreName())
	}
	type group struct {
		name string
		t    Total
	}
	groups := []group{{"All", t.All}, {"Designed", t.Designed}, {"Undesigned", t.Undesigned}}
	for _, c := range agent.Cells {
		groups = append(groups, group{c, t.Cells[c]})
	}
	for _, g := range groups {
		fmt.Fprintf(&b, "| %s | %d | %s | %d | %s | %s | %d | %s |", g.name, g.t.Runs, usd(g.t.OriginalUSD), g.t.OriginalTurns, usd(g.t.EstimateUSD), usd(g.t.CandidateUSD), g.t.CandTurns, g.t.Display)
		if impl {
			fmt.Fprintf(&b, " %s | %d of %d |", ratio(g.t.PrecisionNum, g.t.PrecisionDen), g.t.ChecksPassed, g.t.ChecksRan)
		}
		b.WriteString("\n")
	}
	if !r.DryRun {
		fmt.Fprintf(&b, "\nSpent: %s.\n", usd(r.Spent))
	}
	var news []string
	for _, l := range r.Runs {
		if l.Score == nil {
			continue
		}
		for _, n := range l.Score.New {
			news = append(news, fmt.Sprintf("- #%d round %d: %s", l.Ticket, l.Round, n))
		}
	}
	if len(news) > 0 {
		b.WriteString("\n## New findings (unscored)\n\n" + strings.Join(news, "\n") + "\n")
	}
	if qs := r.matchedQuestions(); len(qs) > 0 {
		b.WriteString("\n## Questions\n\n" + strings.Join(qs, "\n") + "\n")
	}
	if n := r.Counts[CountUnparsed]; n > 0 {
		fmt.Fprintf(&b, "\n%d **Previous findings** line(s) could not be read or tied to an original finding: their findings count as unconfirmed.\n", n)
	}
	if notes := r.Notes(); len(notes) > 0 {
		b.WriteString("\n## Notes\n\n")
		for _, n := range notes {
			b.WriteString("- " + n + "\n")
		}
	}
	return b.String()
}

func orDefault(s string) string {
	if s == "" {
		return "default"
	}
	return s
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

type jsonScore struct {
	Num       int            `json:"num"`
	Den       int            `json:"den"`
	Display   string         `json:"display"`
	Files     *FileOverlap   `json:"files,omitempty"`
	Checks    *CheckOutcome  `json:"checks,omitempty"`
	Questions *QuestionScore `json:"questions,omitempty"`
}

type jsonRun struct {
	Ticket      int64      `json:"ticket"`
	Round       int        `json:"round"`
	Designed    bool       `json:"designed"`
	SetDesigned bool       `json:"set_designed"`
	Original    Side       `json:"original"`
	Candidate   Side       `json:"candidate"`
	EstimateUSD float64    `json:"estimate_usd"`
	Outcome     string     `json:"outcome"`
	Reason      string     `json:"reason,omitempty"`
	Score       *jsonScore `json:"score,omitempty"`
	NewFindings []string   `json:"new_findings"`
	Flags       []string   `json:"flags"`
}

type jsonReport struct {
	V               int       `json:"v"`
	Agent           string    `json:"agent"`
	DryRun          bool      `json:"dry_run"`
	Candidate       Candidate `json:"candidate"`
	Runs            []jsonRun `json:"runs"`
	NotRun          []jsonRun `json:"not_run"`
	Totals          Totals    `json:"totals"`
	SpentUSD        float64   `json:"spent_usd"`
	Notes           []string  `json:"notes"`
	UnparsedLines   int       `json:"unparsed_lines"`
	FailedOriginals int       `json:"failed_originals"`
}

func (r Report) writeJSON(w io.Writer) error {
	out := jsonReport{V: 1, Agent: r.Agent, DryRun: r.DryRun, Candidate: r.Candidate, Totals: r.Totals(), SpentUSD: r.Spent,
		Notes: r.Notes(), UnparsedLines: r.Counts[CountUnparsed], FailedOriginals: r.Counts[CountFailedOriginals],
		Runs: []jsonRun{}, NotRun: []jsonRun{}}
	if out.Notes == nil {
		out.Notes = []string{}
	}
	for _, l := range r.Runs {
		j := jsonRun{Ticket: l.Ticket, Round: l.Round, Designed: l.Designed, SetDesigned: l.SetDesigned, Original: l.Original, Candidate: l.Candidate,
			EstimateUSD: l.Estimate, Outcome: l.Outcome, Reason: l.Reason, NewFindings: []string{}, Flags: l.Flags}
		if j.Flags == nil {
			j.Flags = []string{}
		}
		if l.Score != nil {
			display := ratio(l.Score.Num, l.Score.Den)
			if l.Score.Files != nil || l.Score.Checks != nil {
				display = l.Score.implementer()
			}
			j.Score = &jsonScore{Num: l.Score.Num, Den: l.Score.Den, Display: display, Files: l.Score.Files, Checks: l.Score.Checks, Questions: l.Score.Questions}
			if l.Score.New != nil {
				j.NewFindings = l.Score.New
			}
		}
		if l.Outcome == OutcomeNotRun {
			out.NotRun = append(out.NotRun, j)
			continue
		}
		out.Runs = append(out.Runs, j)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}
