// Package digest builds the weekly report of the harness: for each onboarded repository, its open
// tickets by status, the agent runs of the period, their failures and their estimated cost, the
// tickets and the CI handoffs of merged pull requests waiting for a human, the entries waiting for a
// release and the last release (releases.go), the refiner's activity, and
// the spend against budget of each ticket with a run in the period. The runs come from the
// aggregation of `harness stats` (internal/stats). It opens on a summary (summary.go) that compares the
// period with the one of the same length before it (before.go).
// It is the read-only, cross-repository view (D11); tickets and boards stay in their repositories.
package digest

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/boardsync"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// Source is one repository, read with the bot's token.
type Source interface {
	stats.Source
	ListIssues(ctx context.Context, f forge.ListFilter) ([]forge.Issue, error)
	DefaultBranch(ctx context.Context) (string, error)
	FileContent(ctx context.Context, branch, path string) (content, sha string, err error)
	ReleaseSource
}

// Repo is the digest of one repository.
type Repo struct {
	Name      string
	ByStatus  map[string]int // open tickets per status label, without the status/ prefix
	Attention []Ticket       // open tickets that wait for a human
	Runs      map[string]AgentRuns
	Refining  Refinement
	// Challenges counts the challenger's findings in the refinements of the period.
	Challenges Challenges
	// Outcomes adds up the outcomes of the period (stats.Outcomes.Total).
	Outcomes stats.Outcome
	// Reviewer is the breakdown of the reviewer's runs of the period (stats.Outcomes.Reviewer).
	Reviewer stats.ReviewerRuns
	// Spend is the spend against budget of each ticket with a run in the period.
	Spend []stats.TicketRow
	// Problems groups the problems the runs of the period reported (stats.Report.Problems).
	Problems []stats.Problem
	// Open are the open issues; Failures the failed and deferred runs of the period, and Fixes its
	// `/ai fix` comments: the retro's evidence (#435, FR-3).
	Open     []forge.Issue
	Failures []Failure
	Fixes    []forge.Comment
	// Handoffs are the CI handoffs of merged pull requests that wait for a human, by pull request
	// number, oldest first within one; HandoffErrors the pull requests that could not be read for them.
	Handoffs      []HandoffEntry
	HandoffErrors []HandoffError
	// Releases is the release section, read from the checkout the digest runs in (ReadReleases); nil
	// leaves the section out.
	Releases *Releases
	// Before are the figures of the period before; Closed and ClosedBefore the tickets closed in the
	// period and in the one before. Each is nil when it could not be read, which never sets Err.
	Before               *Figures
	Closed, ClosedBefore *ClosedTickets
	Err                  error // the repository could not be read
}

// RefinerAgent names the agent whose activity Refinement counts.
const RefinerAgent = "refiner"

// Refinement adds up the refiner's activity: the baseline for judging how often it asks.
type Refinement struct {
	Runs      int // the refiner's runs, as Runs by agent counts them
	Rounds    int // question rounds the refiner asked
	Questions int // the questions in those rounds
	Fixes     int // `/ai fix` comments that sent a ticket in Refinement back to the refiner
}

func (r Refinement) add(o Refinement) Refinement {
	return Refinement{Runs: r.Runs + o.Runs, Rounds: r.Rounds + o.Rounds, Questions: r.Questions + o.Questions, Fixes: r.Fixes + o.Fixes}
}

// CountRefinement counts the refiner's question rounds and refinement fixes in the bot's comments;
// other authors' comments are left out. It leaves Runs to the caller, which has the refiner's runs
// placed in the period by their records.
func CountRefinement(comments []forge.Comment, bot string) Refinement {
	var r Refinement
	for _, c := range comments {
		if c.Author != bot {
			continue
		}
		if q, ok := dispatch.ParseQuestion(c.Body); ok && q.Agent == RefinerAgent {
			r.Rounds++
			r.Questions += q.Questions
		}
		if name, ok := dispatch.ParseRefineAgain(c.Body); ok && name == RefinerAgent {
			r.Fixes++
		}
	}
	return r
}

// Challenges adds up what the challenger found in refined tickets (stats.Challenges).
type Challenges = stats.Challenges

// CountChallenges counts the challenges in the bot's comments, from the markers the round and the
// `/ai fix` answer write (FR-29); other authors' comments are left out. Only a challenge that ran to
// the end counts: one skipped, failed or stopped has no findings to count. `harness stats` uses it
// too, on the comments its runs were read from.
func CountChallenges(comments []forge.Comment, bot string) Challenges {
	var r Challenges
	for _, c := range comments {
		if c.Author != bot {
			continue
		}
		if ch, ok := dispatch.ParseChallenge(c.Body); ok && ch.Challenged() {
			r.Challenged++
			r.Amend, r.Cut, r.Escalate, r.Declined = r.Amend+ch.Amend, r.Cut+ch.Cut, r.Escalate+ch.Escalate, r.Declined+ch.Declined
		}
		if challenged, ok := dispatch.ParseFixAck(c.Body); ok && challenged {
			r.FixesAfter++
		}
	}
	return r
}

// Ticket is an open ticket that needs a human.
type Ticket struct {
	Number int64
	Title  string
	Label  string
}

// AgentRuns adds up one agent's runs. Deferred counts the runs the usage limit stopped and that run
// again after it resets, apart from Failed. Refused counts the runs refused at the ticket's budget,
// which are in neither Runs nor Failed: no agent ran.
type AgentRuns struct {
	Runs, Failed, Deferred, Refused int
	CostUSD                         float64
}

// add returns the sum of a and b.
func (a AgentRuns) add(b AgentRuns) AgentRuns {
	return AgentRuns{Runs: a.Runs + b.Runs, Failed: a.Failed + b.Failed, Deferred: a.Deferred + b.Deferred, Refused: a.Refused + b.Refused,
		CostUSD: a.CostUSD + b.CostUSD}
}

// attentionLabels mark tickets that wait for a human.
var attentionLabels = []string{"ai/failed", "ai/needs-input", "ai/paused"}

// Collect reads one repository's tickets, and its runs from since to to with the aggregation of
// `harness stats` (stats.Collect): each run counts once, however many comments report it, and each
// ticket with a run in the period gets its spend against its budget. The refiner's activity is
// counted in the same comments of the period, and the outcomes with signals (stats.CollectWith). What
// the summary compares with, from before on, is read apart: a failure there is logged and never sets
// Err. log also gets the records that cannot be read. Both periods are read through src, the cache that
// budgets and signals should read through too.
func Collect(ctx context.Context, name string, src *Cache, bot string, budgets stats.Budgets, signals stats.Signals, before, since, to time.Time, log *slog.Logger) Repo {
	r := Repo{Name: name, ByStatus: map[string]int{}, Runs: map[string]AgentRuns{}}
	issues, err := src.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		r.Err = err
		return r
	}
	for _, is := range issues {
		for _, l := range is.Labels {
			if s, ok := strings.CutPrefix(l, workflow.StatusPrefix); ok {
				r.ByStatus[s]++
			}
			for _, a := range attentionLabels {
				if l == a {
					r.Attention = append(r.Attention, Ticket{Number: is.Number, Title: is.Title, Label: a})
				}
			}
		}
	}
	r.Open = issues
	tickets, err := stats.CollectWith(ctx, src, bot, budgets, signals, since, log)
	if err != nil {
		r.Err = err
		return r
	}
	report := stats.Aggregate(tickets, since, to)
	report.Outcomes.NameReviewer(signals)
	r.Runs = runsByAgent(report)
	r.Spend = report.Tickets
	r.Outcomes = report.Outcomes.Total
	r.Reviewer = report.Outcomes.Reviewer
	r.Problems = report.Problems
	comments, err := src.CommentsSince(ctx, since)
	if err != nil {
		r.Err = fmt.Errorf("list comments since %s: %w", since.UTC().Format(time.RFC3339), err)
		return r
	}
	r.Failures = failures(tickets, comments, since, to)
	r.Fixes = fixComments(comments, bot, since, to)
	// The listing also returns the comments written earlier and edited in the period.
	written := slices.DeleteFunc(comments, func(c forge.Comment) bool { return !within(c.CreatedAt, since, to) })
	r.Refining = CountRefinement(written, bot)
	r.Refining.Runs = r.Runs[RefinerAgent].Runs
	r.Challenges = CountChallenges(written, bot)
	r.Handoffs, r.HandoffErrors = waitingHandoffs(ctx, src, bot)
	if r.Before, err = figuresBefore(ctx, src, bot, budgets, signals, before, since, log); err != nil {
		log.Warn("figures of the period before not read", "since", before, "until", since, "error", err)
	}
	r.Closed, r.ClosedBefore = closedTickets(ctx, src, bot, before, since, to, log)
	return r
}

// runsByAgent are the runs of a report's period by agent, with its refusals.
func runsByAgent(report stats.Report) map[string]AgentRuns {
	runs := map[string]AgentRuns{}
	for _, a := range report.ByAgent {
		runs[a.Key] = AgentRuns{Runs: a.Runs, Failed: a.Failed, Deferred: a.Deferred, CostUSD: a.CostUSD}
	}
	for name, n := range report.Refused { // an agent with only refusals gets a row too
		a := runs[name]
		a.Refused = n
		runs[name] = a
	}
	return runs
}

// CollectStats is the aggregation of `harness stats` (stats.Collect) with the challenger's counts,
// read from the comments of the period the runs were read from, without listing them again (FR-30),
// and the outcome events of signals (stats.CollectWith).
func CollectStats(ctx context.Context, f dispatch.Forge, bot string, budgets stats.Budgets, signals stats.Signals, since time.Time, log *slog.Logger) ([]stats.Ticket, Challenges, error) {
	src := NewCache(f)
	tickets, err := stats.CollectWith(ctx, src, bot, budgets, signals, since, log)
	if err != nil {
		return nil, Challenges{}, err
	}
	comments, err := src.CommentsSince(ctx, since)
	if err != nil {
		return nil, Challenges{}, fmt.Errorf("list comments since %s: %w", since.UTC().Format(time.RFC3339), err)
	}
	return tickets, CountChallenges(comments, bot), nil
}

// Title names the digest of the period that ends at the given time.
func Title(end time.Time) string {
	return "Harness digest: week of " + end.AddDate(0, 0, -7).Format("2006-01-02")
}

// TitlePrefix starts the title of every digest issue.
const TitlePrefix = "Harness digest:"

// Render writes the digest in Markdown: the summary, then the tables and lists, the long ones
// collapsed. waitingBefore is how many entries the previous digest listed (WaitingBefore), and
// serverURL links the tickets.
func Render(repos []Repo, waitingBefore *int, from, to time.Time, serverURL string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Agent activity from %s to %s (UTC), for every onboarded repository.\n\n",
		from.UTC().Format("2006-01-02 15:04"), to.UTC().Format("2006-01-02 15:04"))
	sums := totalsOf(repos)
	renderSummary(&b, sums, waitingBefore)
	b.WriteString("\nCosts are Claude Code's estimates.\n\n")
	b.WriteString("| Repository | Open tickets | Runs | Failed | Refused | Deferred | Cost |\n|---|---|---|---|---|---|---|\n")
	for _, r := range repos {
		if r.Err != nil {
			fmt.Fprintf(&b, "| %s | could not be read: %s | | | | | |\n", r.Name, cell(r.Err.Error()))
			continue
		}
		s := sum(r.Runs)
		fmt.Fprintf(&b, "| %s | %s | %d | %d | %d | %d | ~$%.2f |\n", r.Name, r.statuses(), s.Runs, s.Failed, s.Refused, s.Deferred, s.CostUSD)
	}
	total := sums.now
	fmt.Fprintf(&b, "| **All** | | **%d** | **%d** | **%d** | **%d** | **~$%.2f** |\n", total.Runs, total.Failed, total.Refused, total.Deferred, total.CostUSD)
	b.WriteString("\nA run refused at the ticket's budget counts under Refused, not among the runs: no agent ran.\n")

	b.WriteString("\n" + waitingHeading + "\n\n")
	any := false
	for _, r := range repos {
		for _, t := range r.Attention {
			any = true
			fmt.Fprintf(&b, "- [%s#%d](%s/%s/issues/%d) %s: `%s`\n", r.Name, t.Number, strings.TrimRight(serverURL, "/"), r.Name, t.Number, escape(t.Title), t.Label)
		}
	}
	if !renderHandoffs(&b, repos) && !any {
		b.WriteString(nothingWaits + " is failed, waiting for an answer or paused, and no merged pull request left a CI change unapplied.\n")
	}

	renderReleases(&b, repos)
	renderRefinement(&b, repos)
	renderOutcomes(&b, repos, serverURL)
	renderProblems(&b, repos, serverURL)

	b.WriteString("\n## Runs by agent\n\n")
	agents := map[string]AgentRuns{}
	for _, r := range repos {
		for name, a := range r.Runs {
			agents[name] = agents[name].add(a)
		}
	}
	if len(agents) == 0 {
		b.WriteString("No agent ran.\n")
	} else {
		b.WriteString("| Agent | Runs | Failed | Refused | Deferred | Cost |\n|---|---|---|---|---|---|\n")
		for _, name := range sortedKeys(agents) {
			a := agents[name]
			fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | ~$%.2f |\n", name, a.Runs, a.Failed, a.Refused, a.Deferred, a.CostUSD)
		}
	}
	renderSpend(&b, repos, serverURL)
	return b.String()
}

// renderSpend writes the spend against budget of each ticket with a run in the period, over the
// ticket's whole life, collapsed.
func renderSpend(b *strings.Builder, repos []Repo, serverURL string) {
	b.WriteString("\n## Spend against budget\n\n")
	rows := 0
	for _, r := range repos {
		rows += len(r.Spend)
	}
	if rows == 0 {
		b.WriteString("No ticket had a run.\n")
		return
	}
	openRows(b, rows)
	b.WriteString("Each ticket with a run in the period, with what agents spent on it and its pull requests over its whole life. A pull request linked to no ticket has no budget.\n\n")
	b.WriteString("| Ticket | State | Spend | Budget | Used |\n|---|---|---|---|---|\n")
	for _, r := range repos {
		for _, t := range r.Spend {
			// The platforms send /issues/<n> of a pull request on to the pull request.
			fmt.Fprintf(b, "| [%s %s](%s/%s/issues/%d) %s | %s | ~$%.2f | %s | %s |\n", r.Name, t.Ref(), strings.TrimRight(serverURL, "/"), r.Name, t.Number,
				cell(t.Title), t.State(), t.SpendUSD, t.BudgetText(), t.ShareText())
		}
	}
	closeRows(b)
}

// openRows starts a collapsed block labelled with the number of rows of its table, and closeRows ends
// it. The blank lines let the platform render the Markdown inside.
func openRows(b *strings.Builder, rows int) {
	label := "1 row"
	if rows != 1 {
		label = fmt.Sprintf("%d rows", rows)
	}
	b.WriteString("<details><summary>" + label + "</summary>\n\n")
}

func closeRows(b *strings.Builder) { b.WriteString("\n</details>\n") }

// renderRefinement writes the refiner's activity per repository and in total; a repository that
// could not be read shows its error and stays out of the total.
func renderRefinement(b *strings.Builder, repos []Repo) {
	b.WriteString("\n## Refinement\n\n")
	b.WriteString("| Repository | Refiner runs | Question rounds | Questions | Refinement fixes |\n|---|---|---|---|---|\n")
	var total Refinement
	for _, r := range repos {
		if r.Err != nil {
			fmt.Fprintf(b, "| %s | could not be read: %s | | | |\n", r.Name, cell(r.Err.Error()))
			continue
		}
		total = total.add(r.Refining)
		fmt.Fprintf(b, "| %s | %d | %d | %d | %d |\n", r.Name, r.Refining.Runs, r.Refining.Rounds, r.Refining.Questions, r.Refining.Fixes)
	}
	fmt.Fprintf(b, "| **All** | **%d** | **%d** | **%d** | **%d** |\n", total.Runs, total.Rounds, total.Questions, total.Fixes)
	renderChallenges(b, repos)
}

// renderChallenges writes the challenger's counts per repository and in total, after the refiner's
// baseline; a repository that could not be read shows its error and stays out of the total.
func renderChallenges(b *strings.Builder, repos []Repo) {
	b.WriteString("\n**Challenges** of refined tickets (`refinement.challenge: on` or `risky`): a `/ai fix` after a challenge is what the challenger missed.\n\n")
	b.WriteString("| Repository | " + stats.ChallengeColumns + " |\n|---|---|---|---|---|---|---|\n")
	var total Challenges
	for _, r := range repos {
		if r.Err != nil {
			fmt.Fprintf(b, "| %s | could not be read: %s | | | | | |\n", r.Name, cell(r.Err.Error()))
			continue
		}
		total = total.Add(r.Challenges)
		fmt.Fprintf(b, "| %s | %s |\n", r.Name, r.Challenges.Cells())
	}
	fmt.Fprintf(b, "| **All** | %s |\n", total.Cells())
}

// renderOutcomes writes the outcomes, collapsed: a row per measure and a column per repository, with one
// for all of them when there are several, then the breakdown of the reviewer's runs of each repository.
// The column of a repository that could not be read holds its error, and stays out of the total.
func renderOutcomes(b *strings.Builder, repos []Repo, serverURL string) {
	var total stats.Outcome
	names := []string{"Measure"}
	for _, r := range repos {
		names = append(names, r.Name)
		if r.Err == nil {
			total = total.Add(r.Outcomes)
		}
	}
	several := len(repos) > 1
	if several {
		names = append(names, "All")
	}
	measures := total.Measures()

	b.WriteString("\n## Outcomes\n\n")
	openRows(b, len(measures))
	b.WriteString("Question rounds and the ones a plain `ok` answered, budget raises and runs refused at the budget, the review count, the blocking findings of the reviewer's reviews by class, and the failed runs by cause, as the engine recorded them (see `harness stats --by outcome`).\n\n")
	fmt.Fprintf(b, "| %s |\n|%s\n", strings.Join(names, " | "), strings.Repeat("---|", len(names)))
	for i, m := range measures {
		cells := []string{m.Name}
		for _, r := range repos {
			switch {
			case r.Err == nil:
				cells = append(cells, r.Outcomes.Measures()[i].Value)
			case i == 0:
				cells = append(cells, "could not be read: "+cell(r.Err.Error()))
			default:
				cells = append(cells, "")
			}
		}
		if several {
			cells = append(cells, m.Value)
		}
		fmt.Fprintf(b, "| %s |\n", strings.Join(cells, " | "))
	}
	renderReviewerRuns(b, repos, serverURL)
	closeRows(b)
}

// renderReviewerRuns writes one line per repository with the breakdown of its reviewer's runs, each
// listed ticket linked in full; nothing when no repository has a breakdown.
func renderReviewerRuns(b *strings.Builder, repos []Repo, serverURL string) {
	server := strings.TrimRight(serverURL, "/")
	var lines []string
	for _, r := range repos {
		if r.Err != nil {
			continue
		}
		// The platforms send /issues/<n> of a pull request on to the pull request.
		link := func(g stats.ReviewerGap) string {
			return fmt.Sprintf("[%s %s](%s/%s/issues/%d)", r.Name, g.Ref(), server, r.Name, g.Number)
		}
		if text := r.Reviewer.Text(link); text != "" {
			lines = append(lines, fmt.Sprintf("- %s: %s\n", r.Name, text))
		}
	}
	if len(lines) == 0 {
		return
	}
	b.WriteString("\n")
	for _, l := range lines {
		b.WriteString(l)
	}
}

// renderProblems writes the problems the agents of each repository reported, grouped as in
// `harness stats` (FR-10), collapsed; a repository that could not be read shows its error. Without a
// problem it says so, before the collapsed errors when there are some.
func renderProblems(b *strings.Builder, repos []Repo, serverURL string) {
	const intro = "What the agents reported about the harness on `PROBLEM:` lines, per repository: identical texts form one group (see `harness stats --by problem`).\n\n"
	problems, unread := 0, 0
	for _, r := range repos {
		if r.Err != nil {
			unread++
		} else {
			problems += len(r.Problems)
		}
	}
	b.WriteString("\n## Problems\n\n")
	if problems+unread == 0 {
		b.WriteString(intro + stats.NoProblems + "\n")
		return
	}
	if problems == 0 {
		b.WriteString(stats.NoProblems + "\n\n")
	}
	openRows(b, problems+unread)
	cols := strings.Count(stats.ProblemColumns, "|") + 1
	b.WriteString(intro + "| Repository | " + stats.ProblemColumns + " |\n|---|" + strings.Repeat("---|", cols) + "\n")
	for _, r := range repos {
		if r.Err != nil {
			fmt.Fprintf(b, "| %s | could not be read: %s |%s\n", r.Name, cell(r.Err.Error()), strings.Repeat(" |", cols-1))
			continue
		}
		for _, p := range r.Problems {
			fmt.Fprintf(b, "| %s | %s |\n", r.Name, p.Cells(serverURL, r.Name))
		}
	}
	closeRows(b)
}

// sum adds up the runs of every agent.
func sum(runs map[string]AgentRuns) AgentRuns {
	var s AgentRuns
	for _, a := range runs {
		s = s.add(a)
	}
	return s
}

func (r Repo) statuses() string {
	if len(r.ByStatus) == 0 {
		return "none"
	}
	var parts []string
	for _, s := range sortedKeys(r.ByStatus) {
		parts = append(parts, fmt.Sprintf("%d %s", r.ByStatus[s], s))
	}
	return strings.Join(parts, " · ")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// markup is what escape neutralises. A backslash is escaped too, else one before a backtick would undo
// the backtick's own.
var markup = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `\`, `\\`, "`", "\\`")

// escape is a title or an error as text, on one line: no HTML in it can end a collapsed block, and no
// code span opens in it, where an entity would show as written.
func escape(s string) string { return markup.Replace(oneLine(s)) }

// cell is escape for a table cell.
func cell(s string) string { return strings.ReplaceAll(escape(s), "|", `\|`) }

// Sink is the repository the digest is posted to (ai-harness).
type Sink interface {
	ListIssues(ctx context.Context, f forge.ListFilter) ([]forge.Issue, error)
	ListLabels(ctx context.Context) ([]forge.Label, error)
	EnsureLabel(ctx context.Context, spec forge.LabelSpec) (forge.Label, error)
	CreateIssue(ctx context.Context, title, body string, labels []string) (forge.Issue, error)
	CloseIssue(ctx context.Context, number int64) error
}

// Publish opens the digest issue, marked harness/ignore so that no workflow picks it up, and
// closes the earlier digests still open: the latest one is the only open one.
func Publish(ctx context.Context, sink Sink, title, body string) (forge.Issue, error) {
	if err := boardsync.EnsureIgnoreLabel(ctx, sink); err != nil {
		return forge.Issue{}, err
	}
	open, err := sink.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		return forge.Issue{}, err
	}
	is, err := sink.CreateIssue(ctx, title, body, []string{boardsync.IgnoreLabel})
	if err != nil {
		return forge.Issue{}, fmt.Errorf("create the digest issue: %w", err)
	}
	for _, o := range open {
		if o.HasLabel(boardsync.IgnoreLabel) && strings.HasPrefix(o.Title, TitlePrefix) {
			if err := sink.CloseIssue(ctx, o.Number); err != nil {
				return is, fmt.Errorf("close the previous digest #%d: %w", o.Number, err)
			}
		}
	}
	return is, nil
}
