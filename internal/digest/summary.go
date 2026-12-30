package digest

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
)

// notReadBefore stands for a figure of the period before that could not be read.
const notReadBefore = "the period before could not be read"

// totals are the figures of the summary, over the repositories that could be read. A nil one could not
// be read for one of them: a sum without it would be a false figure.
type totals struct {
	repos           int // the repositories that could be read
	waiting         int
	now             Figures
	before          *Figures
	closed, earlier *ClosedTickets
}

func totalsOf(repos []Repo) totals {
	t := totals{before: &Figures{}, closed: &ClosedTickets{}, earlier: &ClosedTickets{}}
	for _, r := range repos {
		if r.Err != nil {
			continue
		}
		t.repos++
		t.waiting += len(r.Attention) + len(r.Handoffs)
		t.now = t.now.add(Figures{AgentRuns: sum(r.Runs), Findings: r.Outcomes.Findings, ByClass: r.Outcomes.ByClass})
		t.before = addRead(t.before, r.Before, Figures.add)
		t.closed = addRead(t.closed, r.Closed, ClosedTickets.add)
		t.earlier = addRead(t.earlier, r.ClosedBefore, ClosedTickets.add)
	}
	return t
}

// addRead is the sum of a and b, nil when either could not be read.
func addRead[T any](a, b *T, add func(T, T) T) *T {
	if a == nil || b == nil {
		return nil
	}
	total := add(*a, *b)
	return &total
}

// renderSummary writes the list that opens the digest: one line per figure, with its value in the
// period, in the period before, and the difference. waitingBefore is what the previous digest counted,
// nil when that is not known.
func renderSummary(b *strings.Builder, t totals, waitingBefore *int) {
	if t.repos == 0 {
		b.WriteString("No repository could be read, so this digest has no figure to sum up.\n")
		return
	}
	line := func(label, text string) { fmt.Fprintf(b, "- **%s:** %s\n", label, text) }

	waiting := fmt.Sprintf("%d now; the earlier count is not known", t.waiting)
	if waitingBefore != nil {
		waiting = fmt.Sprintf("%d now, %d in the previous digest (%s)", t.waiting, *waitingBefore, signed(t.waiting-*waitingBefore, strconv.Itoa))
	}
	line("Waiting for a person", waiting)

	runs, failed, cost := strconv.Itoa(t.now.Runs), strconv.Itoa(t.now.Failed), dollars(cents(t.now.CostUSD))
	if t.before == nil {
		runs, failed, cost = runs+"; "+notReadBefore, failed+"; "+notReadBefore, cost+"; "+notReadBefore
	} else {
		runs = compared(runs, strconv.Itoa(t.before.Runs), signed(t.now.Runs-t.before.Runs, strconv.Itoa))
		failed = compared(failed, strconv.Itoa(t.before.Failed), signed(t.now.Failed-t.before.Failed, strconv.Itoa))
		was := cents(t.before.CostUSD)
		cost = compared(cost, dollars(was), signed(cents(t.now.CostUSD)-was, amount))
	}
	line("Runs", runs)
	line("Failed runs", failed)
	line("Cost", cost)
	line("Cost per closed ticket, over its whole life", closedText(t.closed, t.earlier))
	line("Blocking findings", findingsText(t.now, t.before))
}

// compared is a figure of the period, the one of the period before and their difference.
func compared(now, before, difference string) string {
	return fmt.Sprintf("%s, %s in the period before (%s)", now, before, difference)
}

// signed is a difference with its sign: + or − before the text of its absolute value, or ±0.
func signed(n int, text func(int) string) string {
	switch {
	case n > 0:
		return "+" + text(n)
	case n < 0:
		return "−" + text(-n)
	}
	return "±0"
}

// cents is a cost in the whole cents the digest shows it with (%.2f), so that a difference between two
// costs is that of the figures shown.
func cents(usd float64) int {
	shown, _ := strconv.ParseFloat(fmt.Sprintf("%.2f", usd), 64) // what %.2f writes always parses
	return int(math.Round(100 * shown))
}

func amount(cents int) string { return fmt.Sprintf("$%d.%02d", cents/100, cents%100) }

func dollars(cents int) string { return "~" + amount(cents) }

// average is the spend of a closed ticket, in cents.
func (c ClosedTickets) average() int { return cents(c.SpendUSD / float64(c.Tickets)) }

// closedText compares the average cost of the tickets closed in each period. A period without one, or
// that could not be read, says so, and there is then no difference.
func closedText(now, before *ClosedTickets) string {
	hasNow, hasBefore := now != nil && now.Tickets > 0, before != nil && before.Tickets > 0
	if hasNow && hasBefore {
		return compared(closedCount(*now), fmt.Sprintf("%s over %d", dollars(before.average()), before.Tickets), signed(now.average()-before.average(), amount))
	}
	var text, was string
	switch {
	case now == nil:
		text = "the period could not be read"
	case !hasNow:
		text = "no ticket with a run was closed in the period"
	default:
		text = closedCount(*now)
	}
	switch {
	case before == nil:
		was = notReadBefore
	case !hasBefore:
		was = "no ticket with a run was closed in the period before"
	default:
		was = closedCount(*before) + " in the period before"
	}
	return text + "; " + was
}

func closedCount(c ClosedTickets) string {
	if c.Tickets == 1 {
		return dollars(c.average()) + " over 1 closed ticket"
	}
	return fmt.Sprintf("%s over %d closed tickets", dollars(c.average()), c.Tickets)
}

// findingsText compares the blocking findings of each period, and the share of each class in them: the
// most frequent class of the period first. A period without a finding, or that could not be read, says
// so, and there is then no difference.
func findingsText(now Figures, before *Figures) string {
	switch {
	case before == nil:
		return aloneText(now) + "; " + notReadBefore
	case now.Findings == 0 && before.Findings == 0:
		return "none in the period; none in the period before"
	case before.Findings == 0:
		return aloneText(now) + "; none in the period before"
	case now.Findings == 0:
		return fmt.Sprintf("none in the period; %d in the period before: %s", before.Findings, shares(*before))
	}
	parts := make([]string, 0, len(now.ByClass))
	for _, class := range classesOf(now.ByClass, before.ByClass) {
		is, was := now.share(class), before.share(class)
		parts = append(parts, fmt.Sprintf("%s %d%%, %d%% before (%s)", stats.CodeSpan(class), is, was, points(is-was)))
	}
	return compared(strconv.Itoa(now.Findings), strconv.Itoa(before.Findings), signed(now.Findings-before.Findings, strconv.Itoa)) + ": " + strings.Join(parts, "; ")
}

// aloneText is the findings of the period when there is nothing to compare them with.
func aloneText(now Figures) string {
	if now.Findings == 0 {
		return "none in the period"
	}
	return fmt.Sprintf("%d: %s", now.Findings, shares(now))
}

// shares is the share of each class in the findings of one period.
func shares(f Figures) string {
	var parts []string
	for _, class := range classesOf(f.ByClass, nil) {
		parts = append(parts, fmt.Sprintf("%s %d%%", stats.CodeSpan(class), f.share(class)))
	}
	return strings.Join(parts, ", ")
}

// share is a class's part of the findings, a whole percentage; there is at least one finding.
func (f Figures) share(class string) int {
	return int(math.Round(100 * float64(f.ByClass[class]) / float64(f.Findings)))
}

func points(n int) string {
	if n == 1 || n == -1 {
		return signed(n, strconv.Itoa) + " point"
	}
	return signed(n, strconv.Itoa) + " points"
}

// classesOf are the classes of both periods, by their count in the period, then in the period before,
// then by name.
func classesOf(now, before map[string]int) []string {
	all := maps.Clone(now)
	if all == nil {
		all = map[string]int{}
	}
	maps.Copy(all, before)
	return slices.SortedFunc(maps.Keys(all), func(a, b string) int {
		return cmp.Or(cmp.Compare(now[b], now[a]), cmp.Compare(before[b], before[a]), cmp.Compare(a, b))
	})
}
