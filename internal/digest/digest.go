// Package digest builds the weekly report of the harness: for each onboarded repository, its open
// tickets by status, the agent runs of the period, their failures and their estimated cost, the
// tickets and the CI handoffs of merged pull requests waiting for a human, the entries waiting for a
// release and the last release (releases.go), the refiner's activity, and
// the spend against budget of each ticket with a run in the period. The runs come from the
// aggregation of `harness stats` (internal/stats).
// It is the read-only, cross-repository view (D11); tickets and boards stay in their repositories.
package digest

import (
	"context"
	"fmt"
	"log/slog"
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
	Err      error // the repository could not be read
}

// RefinerAgent names the agent whose activity Refinement counts.
const RefinerAgent = "refiner"

// Refinement adds up the refiner's activity: the baseline for judging how often it asks.
type Refinement struct {
	Runs      int // run reports and failures of the refiner
	Rounds    int // question rounds the refiner asked
	Questions int // the questions in those rounds
	Fixes     int // `/ai fix` comments that sent a ticket in Refinement back to the refiner
}

func (r Refinement) add(o Refinement) Refinement {
	return Refinement{Runs: r.Runs + o.Runs, Rounds: r.Rounds + o.Rounds, Questions: r.Questions + o.Questions, Fixes: r.Fixes + o.Fixes}
}

// CountRefinement counts the refiner's activity in the bot's comments; other authors' comments
// are left out.
func CountRefinement(comments []forge.Comment, bot string) Refinement {
	var r Refinement
	for _, c := range comments {
		if c.Author != bot {
			continue
		}
		for _, info := range dispatch.ParseRuns(c.Body) { // a challenged report also holds the challenger's run
			if info.Agent == RefinerAgent && !info.Segment && !info.Refused { // a resumed run is one run; a refusal is none
				r.Runs++
			}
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
// counted in the same comments of the period, and the outcomes with signals (stats.CollectWith). log
// gets the records that cannot be read.
func Collect(ctx context.Context, name string, src Source, bot string, budgets stats.Budgets, signals stats.Signals, since, to time.Time, log *slog.Logger) Repo {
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
	cached := &onceComments{Source: src}
	tickets, err := stats.CollectWith(ctx, cached, bot, budgets, signals, since, log)
	if err != nil {
		r.Err = err
		return r
	}
	report := stats.Aggregate(tickets, since, to)
	report.Outcomes.NameReviewer(signals)
	for _, a := range report.ByAgent {
		r.Runs[a.Key] = AgentRuns{Runs: a.Runs, Failed: a.Failed, Deferred: a.Deferred, CostUSD: a.CostUSD}
	}
	for name, n := range report.Refused { // an agent with only refusals gets a row too
		a := r.Runs[name]
		a.Refused = n
		r.Runs[name] = a
	}
	r.Spend = report.Tickets
	r.Outcomes = report.Outcomes.Total
	r.Reviewer = report.Outcomes.Reviewer
	r.Problems = report.Problems
	comments, err := cached.CommentsSince(ctx, since)
	if err != nil {
		r.Err = fmt.Errorf("list comments since %s: %w", since.UTC().Format(time.RFC3339), err)
		return r
	}
	r.Refining = CountRefinement(comments, bot)
	r.Challenges = CountChallenges(comments, bot)
	r.Failures = failures(tickets, comments, since, to)
	r.Fixes = fixComments(comments, bot, since, to)
	r.Handoffs, r.HandoffErrors = waitingHandoffs(ctx, cached, src, bot)
	return r
}

// CollectStats is the aggregation of `harness stats` (stats.Collect) with the challenger's counts,
// read from the comments of the period the runs were read from, without listing them again (FR-30),
// and the outcome events of signals (stats.CollectWith).
func CollectStats(ctx context.Context, src stats.Source, bot string, budgets stats.Budgets, signals stats.Signals, since time.Time, log *slog.Logger) ([]stats.Ticket, Challenges, error) {
	cached := &onceComments{Source: src}
	tickets, err := stats.CollectWith(ctx, cached, bot, budgets, signals, since, log)
	if err != nil {
		return nil, Challenges{}, err
	}
	comments, err := cached.CommentsSince(ctx, since)
	if err != nil {
		return nil, Challenges{}, fmt.Errorf("list comments since %s: %w", since.UTC().Format(time.RFC3339), err)
	}
	return tickets, CountChallenges(comments, bot), nil
}

// onceComments is the per-run cache of a source. It keeps the comments the first CommentsSince read,
// so that the refiner's counts read the comments the runs were read from instead of listing them
// again; and the merged pull requests and each issue's comments, so that the runs and the CI handoffs
// read them once.
type onceComments struct {
	stats.Source
	read     bool
	since    time.Time
	comments []forge.Comment

	merged    []forge.PullRequest
	hasMerged bool
	byNumber  map[int64][]forge.Comment
}

func (o *onceComments) ListMergedPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	if o.hasMerged {
		return o.merged, nil
	}
	merged, err := o.Source.ListMergedPullRequests(ctx)
	if err != nil {
		return nil, err
	}
	o.merged, o.hasMerged = merged, true
	return merged, nil
}

func (o *onceComments) ListComments(ctx context.Context, number int64) ([]forge.Comment, error) {
	if cs, ok := o.byNumber[number]; ok {
		return cs, nil
	}
	cs, err := o.Source.ListComments(ctx, number)
	if err != nil {
		return nil, err
	}
	if o.byNumber == nil {
		o.byNumber = map[int64][]forge.Comment{}
	}
	o.byNumber[number] = cs
	return cs, nil
}

func (o *onceComments) CommentsSince(ctx context.Context, since time.Time) ([]forge.Comment, error) {
	if o.read && o.since.Equal(since) {
		return o.comments, nil
	}
	comments, err := o.Source.CommentsSince(ctx, since)
	if err != nil {
		return nil, err
	}
	o.read, o.since, o.comments = true, since, comments
	return comments, nil
}

// Title names the digest of the period that ends at the given time.
func Title(end time.Time) string {
	return "Harness digest: week of " + end.AddDate(0, 0, -7).Format("2006-01-02")
}

// TitlePrefix starts the title of every digest issue.
const TitlePrefix = "Harness digest:"

// Render writes the digest in Markdown. serverURL links the tickets.
func Render(repos []Repo, from, to time.Time, serverURL string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Agent activity from %s to %s (UTC), for every onboarded repository. Costs are Claude Code's estimates.\n\n",
		from.UTC().Format("2006-01-02 15:04"), to.UTC().Format("2006-01-02 15:04"))
	b.WriteString("| Repository | Open tickets | Runs | Failed | Refused | Deferred | Cost |\n|---|---|---|---|---|---|---|\n")
	var total AgentRuns
	for _, r := range repos {
		if r.Err != nil {
			fmt.Fprintf(&b, "| %s | could not be read: %s | | | | | |\n", r.Name, oneLine(r.Err.Error()))
			continue
		}
		sum := r.sum()
		total = total.add(sum)
		fmt.Fprintf(&b, "| %s | %s | %d | %d | %d | %d | ~$%.2f |\n", r.Name, r.statuses(), sum.Runs, sum.Failed, sum.Refused, sum.Deferred, sum.CostUSD)
	}
	fmt.Fprintf(&b, "| **All** | | **%d** | **%d** | **%d** | **%d** | **~$%.2f** |\n", total.Runs, total.Failed, total.Refused, total.Deferred, total.CostUSD)
	b.WriteString("\nA run refused at the ticket's budget counts under Refused, not among the runs: no agent ran.\n")

	b.WriteString("\n## Waiting for a human\n\n")
	any := false
	for _, r := range repos {
		for _, t := range r.Attention {
			any = true
			fmt.Fprintf(&b, "- [%s#%d](%s/%s/issues/%d) %s: `%s`\n", r.Name, t.Number, strings.TrimRight(serverURL, "/"), r.Name, t.Number, t.Title, t.Label)
		}
	}
	if !renderHandoffs(&b, repos) && !any {
		b.WriteString("Nothing: no open ticket is failed, waiting for an answer or paused, and no merged pull request left a CI change unapplied.\n")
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
// ticket's whole life.
func renderSpend(b *strings.Builder, repos []Repo, serverURL string) {
	b.WriteString("\n## Spend against budget\n\n")
	ran := false
	for _, r := range repos {
		ran = ran || len(r.Spend) > 0
	}
	if !ran {
		b.WriteString("No ticket had a run.\n")
		return
	}
	b.WriteString("Each ticket with a run in the period, with what agents spent on it and its pull requests over its whole life. A pull request linked to no ticket has no budget.\n\n")
	b.WriteString("| Ticket | State | Spend | Budget | Used |\n|---|---|---|---|---|\n")
	for _, r := range repos {
		for _, t := range r.Spend {
			// The platforms send /issues/<n> of a pull request on to the pull request.
			fmt.Fprintf(b, "| [%s %s](%s/%s/issues/%d) %s | %s | ~$%.2f | %s | %s |\n", r.Name, t.Ref(), strings.TrimRight(serverURL, "/"), r.Name, t.Number,
				oneLine(strings.ReplaceAll(t.Title, "|", `\|`)), t.State(), t.SpendUSD, t.BudgetText(), t.ShareText())
		}
	}
}

// renderRefinement writes the refiner's activity per repository and in total; a repository that
// could not be read shows its error and stays out of the total.
func renderRefinement(b *strings.Builder, repos []Repo) {
	b.WriteString("\n## Refinement\n\n")
	b.WriteString("| Repository | Refiner runs | Question rounds | Questions | Refinement fixes |\n|---|---|---|---|---|\n")
	var total Refinement
	for _, r := range repos {
		if r.Err != nil {
			fmt.Fprintf(b, "| %s | could not be read: %s | | | |\n", r.Name, oneLine(r.Err.Error()))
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
			fmt.Fprintf(b, "| %s | could not be read: %s | | | | | |\n", r.Name, oneLine(r.Err.Error()))
			continue
		}
		total = total.Add(r.Challenges)
		fmt.Fprintf(b, "| %s | %s |\n", r.Name, r.Challenges.Cells())
	}
	fmt.Fprintf(b, "| **All** | %s |\n", total.Cells())
}

// renderOutcomes writes the outcomes per repository and in total, then the breakdown of the reviewer's
// runs of each repository; a repository that could not be read shows its error and stays out of the
// total.
func renderOutcomes(b *strings.Builder, repos []Repo, serverURL string) {
	b.WriteString("\n## Outcomes\n\nQuestion rounds and the ones a plain `ok` answered, budget raises and runs refused at the budget, the review count, the blocking findings of the reviewer's reviews by class, and the failed runs by cause, as the engine recorded them (see `harness stats --by outcome`).\n\n")
	b.WriteString("| Repository | " + stats.OutcomeColumns + " |\n|---|" + strings.Repeat("---|", strings.Count(stats.OutcomeColumns, "|")+1) + "\n")
	var total stats.Outcome
	for _, r := range repos {
		if r.Err != nil {
			fmt.Fprintf(b, "| %s | could not be read: %s |%s\n", r.Name, oneLine(r.Err.Error()), strings.Repeat(" |", strings.Count(stats.OutcomeColumns, "|")))
			continue
		}
		total = total.Add(r.Outcomes)
		fmt.Fprintf(b, "| %s | %s |\n", r.Name, r.Outcomes.Cells())
	}
	fmt.Fprintf(b, "| **All** | %s |\n", total.Cells())
	renderReviewerRuns(b, repos, serverURL)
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
// `harness stats` (FR-10); a repository that could not be read shows its error.
func renderProblems(b *strings.Builder, repos []Repo, serverURL string) {
	b.WriteString("\n## Problems\n\nWhat the agents reported about the harness on `PROBLEM:` lines, per repository: identical texts form one group (see `harness stats --by problem`).\n\n")
	cols := strings.Count(stats.ProblemColumns, "|") + 1
	reported, unread := false, false
	for _, r := range repos {
		reported, unread = reported || (r.Err == nil && len(r.Problems) > 0), unread || r.Err != nil
	}
	if !reported {
		b.WriteString(stats.NoProblems + "\n")
		if !unread {
			return
		}
		b.WriteString("\n")
	}
	b.WriteString("| Repository | " + stats.ProblemColumns + " |\n|---|" + strings.Repeat("---|", cols) + "\n")
	for _, r := range repos {
		if r.Err != nil {
			fmt.Fprintf(b, "| %s | could not be read: %s |%s\n", r.Name, oneLine(r.Err.Error()), strings.Repeat(" |", cols-1))
			continue
		}
		for _, p := range r.Problems {
			fmt.Fprintf(b, "| %s | %s |\n", r.Name, p.Cells(serverURL, r.Name))
		}
	}
}

func (r Repo) sum() AgentRuns {
	var s AgentRuns
	for _, a := range r.Runs {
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
	if err := ignoreLabel(ctx, sink); err != nil {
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

// ignoreLabel creates harness/ignore when it is missing, and leaves an existing one as it is.
func ignoreLabel(ctx context.Context, sink Sink) error {
	labels, err := sink.ListLabels(ctx)
	if err != nil {
		return err
	}
	for _, l := range labels {
		if l.Name == boardsync.IgnoreLabel {
			return nil
		}
	}
	_, err = sink.EnsureLabel(ctx, forge.LabelSpec{Name: boardsync.IgnoreLabel, Color: "#cccccc", Description: "Not a ticket: the harness leaves this issue alone"})
	return err
}
