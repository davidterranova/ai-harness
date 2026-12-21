package dispatch

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// The cost section of a ticket's description shows what agents have spent on the ticket, as the
// budget check counts it, against its budget; for a split ticket, each part's total too, and a total
// that includes them. It is computed only from the runs the bot reported (usage.Counter), never from
// the description, and refreshed after each run that reports its cost and when a split ticket
// closes; a part's refresh goes on up to its parent, and so on up to the top ticket.

// partCost is a part's line in its parent's cost section.
type partCost struct {
	number int64
	title  string
	total  float64
}

// costFigures is what a ticket's cost section shows.
type costFigures struct {
	own    *spend
	budget float64
	parts  []partCost
	// total adds the ticket's own spend and each part's total, each run once; runs is the number of
	// runs it counts.
	total float64
	runs  int
}

// RefreshCost brings the cost section of a ticket's description up to date, then that of its parent
// when it is a part, and so on up. number is the ticket, or a pull request linked to it; a pull
// request linked to no ticket changes nothing. Every figure is computed before anything is written,
// and a ticket whose figures cannot all be read is not written, nor any ticket above it. A problem is
// logged and never returned: the next refresh of the ticket corrects it.
func (s *Service) RefreshCost(ctx context.Context, number int64) {
	if s.States == nil || number <= 0 {
		return // no workflow, so no ticket: as for the next-actions block
	}
	src := s.newRunSource()
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		s.Log.Error("cannot refresh the cost section", "issue", number, "error", fmt.Errorf("read #%d: %w", number, err))
		return
	}
	if is.IsPull {
		if err := src.list(ctx); err != nil {
			s.Log.Error("cannot refresh the cost section", "issue", number, "error", err)
			return
		}
		ticket, ok := src.ticketOf[number]
		if !ok {
			return // a pull request linked to no ticket, or closed without merging
		}
		if is, err = s.T.GetIssue(ctx, ticket); err != nil {
			s.Log.Error("cannot refresh the cost section", "issue", ticket, "error", fmt.Errorf("read #%d: %w", ticket, err))
			return
		}
	}
	type pending struct {
		number  int64
		section string
	}
	var sections []pending
	seen := map[int64]bool{}
	for {
		n := is.Number
		seen[n] = true
		if is.IsPull || is.HasLabel(labelIgnore) {
			break
		}
		f, err := src.figures(ctx, is)
		if err != nil {
			s.Log.Error("cannot refresh the cost section", "issue", n, "error", err)
			break
		}
		if f.runs > 0 {
			sections = append(sections, pending{n, costSection(f)})
		}
		parent, err := s.T.PartOf(ctx, n)
		if errors.Is(err, forge.ErrNotFound) {
			break
		}
		if err != nil {
			s.Log.Error("cannot find the parent for the cost section", "issue", n, "error", err)
			break
		}
		if seen[parent] {
			break // part links that form a cycle
		}
		if is, err = s.T.GetIssue(ctx, parent); err != nil {
			if !errors.Is(err, forge.ErrNotFound) {
				s.Log.Error("cannot read the parent for the cost section", "issue", parent, "part", n, "error", err)
			}
			break
		}
	}
	for _, p := range sections {
		s.writeCost(ctx, p.number, p.section)
	}
}

// writeCost puts a cost section into a ticket's description: it reads the description right before it
// writes, with no other call in between, and writes only when the description changes.
func (s *Service) writeCost(ctx context.Context, number int64, section string) {
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		s.Log.Error("cannot update the cost section", "issue", number, "error", fmt.Errorf("read the description of #%d: %w", number, err))
		return
	}
	if is.IsPull || is.HasLabel(labelIgnore) {
		return
	}
	body, err := nextactions.ApplyCost(is.Body, section)
	switch {
	case errors.Is(err, nextactions.ErrCostMarkers):
		s.Log.Warn("the description has unbalanced or repeated cost-section markers; fix them by hand", "issue", number)
		return
	case errors.Is(err, nextactions.ErrMarkers):
		s.Log.Warn("the description has unbalanced or repeated next-actions markers; the cost section is not written", "issue", number)
		return
	case err != nil:
		s.Log.Error("cannot update the cost section", "issue", number, "error", err)
		return
	case body == is.Body:
		return
	}
	if err := s.T.EditIssueBody(ctx, number, body); err != nil {
		s.Log.Error("cannot update the cost section", "issue", number, "error", fmt.Errorf("write the description of #%d: %w", number, err))
		return
	}
	s.Log.Info("cost section updated", "issue", number)
}

// figures computes what the cost section of a ticket shows. Its own spend is counted as the budget
// check counts it; its total and each part's total count every issue of the tree under it once, and
// every run once.
func (src *runSource) figures(ctx context.Context, is forge.Issue) (costFigures, error) {
	ticket := is.Number
	comments, err := src.issueComments(ctx, ticket)
	if err != nil {
		return costFigures{}, err
	}
	f := costFigures{own: src.s.newSpend()}
	if err := src.addTicket(ctx, f.own, ticket, comments); err != nil {
		return costFigures{}, err
	}
	b, err := src.s.ticketBudgetFrom(ctx, is, comments, src.issueComments)
	if err != nil {
		return costFigures{}, fmt.Errorf("budget of #%d: %w", ticket, err)
	}
	f.budget = b.USD
	parts, err := src.partsOf(ctx, ticket, comments)
	if err != nil {
		return costFigures{}, err
	}
	for _, p := range parts {
		sp := src.s.newSpend()
		if err := src.addTree(ctx, sp, p.Number, map[int64]bool{ticket: true}); err != nil {
			return costFigures{}, err
		}
		f.parts = append(f.parts, partCost{number: p.Number, title: p.Title, total: sp.total})
	}
	all := src.s.newSpend()
	if err := src.addTree(ctx, all, ticket, map[int64]bool{}); err != nil {
		return costFigures{}, err
	}
	f.total, f.runs = all.total, all.count
	return f, nil
}

// addTree counts the runs done for an issue and for its parts at every level, each issue once (seen
// holds those already counted, so part links that form a cycle end) and each run once.
func (src *runSource) addTree(ctx context.Context, sp *spend, issue int64, seen map[int64]bool) error {
	if seen[issue] {
		return nil
	}
	seen[issue] = true
	comments, err := src.issueComments(ctx, issue)
	if err != nil {
		return err
	}
	if err := src.addTicket(ctx, sp, issue, comments); err != nil {
		return err
	}
	parts, err := src.partsOf(ctx, issue, comments)
	if err != nil {
		return err
	}
	for _, p := range parts {
		if err := src.addTree(ctx, sp, p.Number, seen); err != nil {
			return err
		}
	}
	return nil
}

// partsOf returns the parts of a ticket, open and closed, listed once. Only a ticket whose comments
// hold the bot's split message is listed: on Gitea a listing reads every issue of the repository.
func (src *runSource) partsOf(ctx context.Context, ticket int64, comments []forge.Comment) ([]forge.Issue, error) {
	if parts, ok := src.parts[ticket]; ok {
		return parts, nil
	}
	split := slices.ContainsFunc(comments, func(c forge.Comment) bool {
		return c.Author == src.s.Bot && strings.Contains(c.Body, splitMessageText)
	})
	var parts []forge.Issue
	if split {
		var err error
		if parts, err = src.s.T.ListParts(ctx, ticket); err != nil {
			return nil, fmt.Errorf("parts of #%d: %w", ticket, err)
		}
	}
	src.parts[ticket] = parts
	return parts, nil
}

// costSection is the cost section of a ticket, markers included: plain Markdown, every figure in
// words and digits. Amounts are in US dollars with two decimals, the share in whole percent.
func costSection(f costFigures) string {
	var b strings.Builder
	summary := fmt.Sprintf("Cost so far: %s", usd(f.own.total))
	if len(f.parts) > 0 {
		summary = fmt.Sprintf("Cost so far: %s with its parts", usd(f.total))
	}
	fmt.Fprintf(&b, "%s\n<details><summary>%s</summary>\n\n", nextactions.CostBegin, summary)
	fmt.Fprintf(&b, "**This ticket:** %s in %s, %s.\n\n", usd(f.own.total), plural(f.own.count, "run", "runs"), failedRuns(f.own.failed))
	if f.budget > 0 {
		fmt.Fprintf(&b, "**Budget:** %s, %.0f%% used.\n", usd(f.budget), math.Round(f.own.total/f.budget*100))
	} else {
		b.WriteString("**Budget:** none, this ticket has no budget.\n")
	}
	if len(f.own.byAgent) > 0 {
		b.WriteString("\n| Agent | Runs | Cost |\n| --- | ---: | ---: |\n")
		names := make([]string, 0, len(f.own.byAgent))
		for name := range f.own.byAgent {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			a := f.own.byAgent[name]
			if name == "" {
				name = "unknown"
			}
			fmt.Fprintf(&b, "| %s | %d | %s |\n", name, a.runs, usd(a.cost))
		}
	}
	if len(f.parts) > 0 {
		b.WriteString("\n**Parts** (each with its own parts and pull requests):\n\n")
		for _, p := range f.parts {
			fmt.Fprintf(&b, "- #%d %s: %s\n", p.number, partTitle(p.title), usd(p.total))
		}
		fmt.Fprintf(&b, "\n**Total with the parts:** %s.\n", usd(f.total))
	}
	b.WriteString("\nCounted from the runs the engine reported on this ticket and on its open or merged pull requests, each run once. The engine rewrites this section after each run.\n\n</details>\n")
	b.WriteString(nextactions.CostEnd)
	return b.String()
}

func usd(v float64) string { return fmt.Sprintf("$%.2f", v) }

func failedRuns(n int) string {
	if n == 0 {
		return "none failed"
	}
	return fmt.Sprintf("%d failed", n)
}

// partTitle is a part's title as its line shows it: on one line, and unable to close an HTML comment
// or open one, so it cannot end the section early.
func partTitle(title string) string {
	title = strings.Join(strings.Fields(title), " ")
	return strings.NewReplacer("<", "&lt;", ">", "&gt;").Replace(title)
}
