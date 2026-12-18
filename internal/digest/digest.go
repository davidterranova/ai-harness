// Package digest builds the weekly report of the harness: for each onboarded repository, its open
// tickets by status, the agent runs of the period, their failures and their estimated cost, and the
// tickets waiting for a human, and the refiner's activity. It is the read-only, cross-repository view (D11); tickets and boards
// stay in their repositories.
package digest

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/boardsync"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// Source is one repository, read with the bot's token.
type Source interface {
	ListIssues(ctx context.Context, f forge.ListFilter) ([]forge.Issue, error)
	CommentsSince(ctx context.Context, since time.Time) ([]forge.Comment, error)
}

// Repo is the digest of one repository.
type Repo struct {
	Name      string
	ByStatus  map[string]int // open tickets per status label, without the status/ prefix
	Attention []Ticket       // open tickets that wait for a human
	Runs      map[string]AgentRuns
	Refining  Refinement
	Err       error // the repository could not be read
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
		if info, ok := dispatch.ParseRun(c.Body); ok && info.Agent == RefinerAgent {
			r.Runs++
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

// Ticket is an open ticket that needs a human.
type Ticket struct {
	Number int64
	Title  string
	Label  string
}

// AgentRuns adds up one agent's runs.
type AgentRuns struct {
	Runs, Failed int
	CostUSD      float64
}

// attentionLabels mark tickets that wait for a human.
var attentionLabels = []string{"ai/failed", "ai/needs-input", "ai/paused"}

// Collect reads one repository's tickets and the bot's comments since the given time.
func Collect(ctx context.Context, name string, src Source, bot string, since time.Time) Repo {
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
	comments, err := src.CommentsSince(ctx, since)
	if err != nil {
		r.Err = err
		return r
	}
	for _, c := range comments {
		if c.Author != bot {
			continue
		}
		info, ok := dispatch.ParseRun(c.Body)
		if !ok {
			continue
		}
		agent := info.Agent
		if agent == "" {
			agent = "(not recorded)"
		}
		a := r.Runs[agent]
		a.Runs++
		a.CostUSD += info.CostUSD
		if info.Failed {
			a.Failed++
		}
		r.Runs[agent] = a
	}
	r.Refining = CountRefinement(comments, bot)
	return r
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
	b.WriteString("| Repository | Open tickets | Runs | Failed | Cost |\n|---|---|---|---|---|\n")
	var total AgentRuns
	for _, r := range repos {
		if r.Err != nil {
			fmt.Fprintf(&b, "| %s | could not be read: %s | | | |\n", r.Name, oneLine(r.Err.Error()))
			continue
		}
		sum := r.sum()
		total.Runs, total.Failed, total.CostUSD = total.Runs+sum.Runs, total.Failed+sum.Failed, total.CostUSD+sum.CostUSD
		fmt.Fprintf(&b, "| %s | %s | %d | %d | ~$%.2f |\n", r.Name, r.statuses(), sum.Runs, sum.Failed, sum.CostUSD)
	}
	fmt.Fprintf(&b, "| **All** | | **%d** | **%d** | **~$%.2f** |\n", total.Runs, total.Failed, total.CostUSD)

	b.WriteString("\n## Waiting for a human\n\n")
	any := false
	for _, r := range repos {
		for _, t := range r.Attention {
			any = true
			fmt.Fprintf(&b, "- [%s#%d](%s/%s/issues/%d) %s: `%s`\n", r.Name, t.Number, strings.TrimRight(serverURL, "/"), r.Name, t.Number, t.Title, t.Label)
		}
	}
	if !any {
		b.WriteString("Nothing: no open ticket is failed, waiting for an answer or paused.\n")
	}

	renderRefinement(&b, repos)

	b.WriteString("\n## Runs by agent\n\n")
	agents := map[string]AgentRuns{}
	for _, r := range repos {
		for name, a := range r.Runs {
			t := agents[name]
			agents[name] = AgentRuns{Runs: t.Runs + a.Runs, Failed: t.Failed + a.Failed, CostUSD: t.CostUSD + a.CostUSD}
		}
	}
	if len(agents) == 0 {
		b.WriteString("No agent ran.\n")
		return b.String()
	}
	b.WriteString("| Agent | Runs | Failed | Cost |\n|---|---|---|---|\n")
	for _, name := range sortedKeys(agents) {
		a := agents[name]
		fmt.Fprintf(&b, "| %s | %d | %d | ~$%.2f |\n", name, a.Runs, a.Failed, a.CostUSD)
	}
	return b.String()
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
}

func (r Repo) sum() AgentRuns {
	var s AgentRuns
	for _, a := range r.Runs {
		s.Runs, s.Failed, s.CostUSD = s.Runs+a.Runs, s.Failed+a.Failed, s.CostUSD+a.CostUSD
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
