package digest

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/boardsync"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
)

// What the summary compares with (#756): the figures of the period before, computed again from the run
// and outcome records, the cost of the tickets closed in each period, and the number that waited for a
// person when the previous digest was posted. Each is read apart from the period's own figures: a
// failure is logged and leaves that comparison out, and the digest is still posted.

// Figures are what the summary compares of a period's runs and outcomes.
type Figures struct {
	AgentRuns
	// Findings are the reviewer's blocking findings, and ByClass the same by class.
	Findings int
	ByClass  map[string]int
}

func (f Figures) add(o Figures) Figures {
	by := map[string]int{}
	for _, m := range []map[string]int{f.ByClass, o.ByClass} {
		for class, n := range m {
			by[class] += n
		}
	}
	return Figures{AgentRuns: f.AgentRuns.add(o.AgentRuns), Findings: f.Findings + o.Findings, ByClass: by}
}

// figuresBefore are the figures of the period before, from before up to from, which is not in it: what
// happened exactly then belongs to the period (EC-9).
func figuresBefore(ctx context.Context, src stats.Source, bot string, budgets stats.Budgets, signals stats.Signals, before, from time.Time, log *slog.Logger) (*Figures, error) {
	tickets, err := stats.CollectWith(ctx, src, bot, budgets, signals, before, log)
	if err != nil {
		return nil, err
	}
	report := stats.Aggregate(tickets, before, justBefore(from))
	return &Figures{AgentRuns: sum(runsByAgent(report)), Findings: report.Outcomes.Total.Findings, ByClass: report.Outcomes.Total.ByClass}, nil
}

// justBefore is the last instant before t: the end of a period that t is not in, for the functions
// whose periods include both bounds.
func justBefore(t time.Time) time.Time { return t.Add(-time.Nanosecond) }

// ClosedTickets are the tickets with a run that were closed in a period, and what agents spent on them
// over their whole life, up to the end of that period.
type ClosedTickets struct {
	Tickets  int
	SpendUSD float64
}

func (c ClosedTickets) add(o ClosedTickets) ClosedTickets {
	return ClosedTickets{Tickets: c.Tickets + o.Tickets, SpendUSD: c.SpendUSD + o.SpendUSD}
}

// closedTickets reads the tickets closed in the period, and in the period before. Either is nil when it
// could not be read, which is logged: a failed listing hides both, a ticket that cannot be read only
// the period it was closed in (EC-16).
func closedTickets(ctx context.Context, src Source, bot string, before, from, to time.Time, log *slog.Logger) (now, earlier *ClosedTickets) {
	// An issue closed since then was also updated since then.
	issues, err := src.ListIssues(ctx, forge.ListFilter{Since: before})
	if err != nil {
		log.Warn("cost per closed ticket not read", "since", before, "error", fmt.Errorf("list the closed issues: %w", err))
		return nil, nil
	}
	read := func(start, end time.Time) *ClosedTickets {
		c, err := closedIn(ctx, src, bot, issues, start, end, log)
		if err != nil {
			log.Warn("cost per closed ticket not read", "since", start, "until", end, "error", err)
			return nil
		}
		return &c
	}
	return read(from, to), read(before, justBefore(from))
}

// closedIn adds up the issues closed from start to end, both included.
func closedIn(ctx context.Context, src Source, bot string, issues []forge.Issue, start, end time.Time, log *slog.Logger) (ClosedTickets, error) {
	var numbers []int64
	for _, is := range issues {
		if is.ClosedAt.IsZero() || is.HasLabel(boardsync.IgnoreLabel) || !within(is.ClosedAt, start, end) {
			continue
		}
		numbers = append(numbers, is.Number)
	}
	tickets, err := stats.CollectTickets(ctx, src, bot, numbers, log)
	if err != nil {
		return ClosedTickets{}, err
	}
	var out ClosedTickets
	for _, t := range tickets {
		ran := false
		for _, r := range t.Runs {
			if r.Refused || r.At.After(end) { // a refusal is no run, and a later run is the next period's
				continue
			}
			ran = true
			out.SpendUSD += r.Usage.CostUSD
		}
		if ran {
			out.Tickets++
		}
	}
	return out, nil
}

// within tells whether at is from start to end, both included.
func within(at, start, end time.Time) bool { return !at.Before(start) && !at.After(end) }

// WaitingBefore is how many entries waited for a person in the previous digest: the one posted at from,
// where the period starts, the latest when there are several, open or closed since. before is where the
// period before starts. It is nil when that count is not known: there is no such digest, its section
// cannot be read, or the listing failed, which is logged (EC-1, EC-2).
func WaitingBefore(ctx context.Context, src Source, before, from time.Time, log *slog.Logger) *int {
	var previous forge.Issue
	for _, f := range []forge.ListFilter{{Open: true, Label: boardsync.IgnoreLabel}, {Since: before, Label: boardsync.IgnoreLabel}} {
		issues, err := src.ListIssues(ctx, f)
		if err != nil {
			log.Warn("previous digest not read", "title", Title(from), "error", err)
			return nil
		}
		for _, is := range issues {
			if is.Title == Title(from) && is.Number > previous.Number {
				previous = is
			}
		}
	}
	if previous.Number == 0 {
		return nil
	}
	n, ok := parseWaiting(previous.Body)
	if !ok {
		log.Warn("the previous digest does not say how many entries waited for a person", "issue", previous.Number)
		return nil
	}
	return &n
}

// What parseWaiting reads of a digest, and Render writes. This is a contract between two digests: a
// change to the layout of the section must keep reading the layout before it, which the next digest
// meets (TD-5 of #756).
const (
	waitingHeading  = "## Waiting for a human"
	nothingWaits    = "Nothing: no open ticket"
	handoffsHeading = "**CI changes never applied**"
)

var (
	// unreadRow is a row of the repository table whose repository could not be read.
	unreadRow = regexp.MustCompile(`^\| [^|]* \| could not be read`)
	// handoffEnd ends the line of a waiting CI change; a pull request that could not be read ends
	// otherwise.
	handoffEnd = regexp.MustCompile("\\((digest `[0-9a-f]+`|too large to show)\\)$")
)

// parseWaiting counts the entries of a digest's section "Waiting for a human": its tickets and its CI
// changes, without the pull requests that could not be read. ok is false when the digest does not tell:
// it has no such section, the section holds neither an entry nor the sentence that nothing waits, or a
// repository could not be read, whose tickets the section then misses.
func parseWaiting(body string) (n int, ok bool) {
	inSection, handoffs := false, false
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimRight(line, " \t\r")
		switch {
		case !inSection:
			if unreadRow.MatchString(line) {
				return 0, false
			}
			inSection = line == waitingHeading
		case strings.HasPrefix(line, "## "):
			return n, ok
		case strings.HasPrefix(line, nothingWaits):
			ok = true
		case strings.HasPrefix(line, handoffsHeading):
			handoffs = true
		case strings.HasPrefix(line, "- "):
			ok = true
			if !handoffs || handoffEnd.MatchString(line) {
				n++
			}
		}
	}
	return n, ok
}
