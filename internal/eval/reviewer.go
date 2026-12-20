package eval

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// The counts the reviewer's scorer gives the report.
const (
	CountUnparsed        = "unparsed_lines"
	CountFailedOriginals = "failed_originals"
)

// Reviewer scores a replayed review by its recall of the original's confirmed blocking findings
// (FR-10), and lists the candidate's blocking findings that match no original one (FR-11).
type Reviewer struct{}

// reviewTruth is what a replayed review scores against.
type reviewTruth struct {
	blocking  []dispatch.Finding // every blocking finding of the original
	confirmed []dispatch.Finding
}

func (Reviewer) Agent() string { return AgentReviewer }

// Originals reads the ticket's review history and returns the reviews of the rounds the set lists.
func (Reviewer) Originals(ctx context.Context, src Source, t Ticket) ([]Original, map[string]int, error) {
	h, err := src.ReviewHistory(ctx, t.ID)
	if err != nil {
		return nil, nil, err
	}
	counts := map[string]int{CountFailedOriginals: h.FailedRuns}
	designed := dispatch.HasDesign(h.Ticket.Body)
	var out []Original
	for _, run := range t.Runs {
		if run.Agent != AgentReviewer {
			continue
		}
		o := Original{Ticket: t.ID, Round: run.Round, Designed: t.Designed, HasDesign: designed, Size: t.Size,
			Spec: dispatch.ReplaySpec{Ticket: t.ID, Agent: AgentReviewer, Round: run.Round}}
		i := slices.IndexFunc(h.Reviews, func(r dispatch.ReviewRecord) bool { return r.Round == run.Round })
		if i < 0 {
			o.Skip = fmt.Sprintf("no review of round %d", run.Round)
			out = append(out, o)
			continue
		}
		rec := h.Reviews[i]
		if n := countRound(h.Reviews, run.Round); n > 1 {
			o.Flags = append(o.Flags, fmt.Sprintf("%d reviews of round %d: the first, on #%d, is replayed", n, run.Round, rec.Pull.Number))
		}
		readCost(&o, rec.Runs, AgentReviewer, rec.Submitted)
		o.Checkout = CheckoutSpec{Pull: rec.Pull.Number, Base: rec.Pull.Base, Head: rec.Head, Submitted: rec.Submitted, Started: o.Cutoff}
		truth, unparsed := confirmed(rec)
		counts[CountUnparsed] += unparsed
		o.Truth = truth
		out = append(out, o)
	}
	return out, counts, nil
}

// countRound counts the reviews of a round: more than one when the ticket has several reviewed pull
// requests.
func countRound(rs []dispatch.ReviewRecord, round int) int {
	n := 0
	for _, r := range rs {
		if r.Round == round {
			n++
		}
	}
	return n
}

// readCost reads the original run's cost from the usage records its comment or review carries
// (readRuns), with the cutoff posted (the review's submission, the run comment's creation) unless the
// run's start is earlier.
func readCost(o *Original, runs []usage.Run, agentName string, posted time.Time) {
	o.Cutoff = posted
	readRuns(o, runs, agentName)
}

// readRuns reads the original run's model, effort, cost and turns from the usage records of its
// comment or review: the agent's own record and its resumed segments, summed (EC-15, #402 EC-1).
// Without a record, the footer gives the cost only (A-12). The run's start moves the cutoff earlier.
func readRuns(o *Original, runs []usage.Run, agentName string) {
	var own *usage.Run
	for i, r := range runs {
		if r.Agent == agentName && !r.Segment() {
			own = &runs[i]
		}
	}
	if own == nil {
		for i, r := range runs {
			if r.Agent == agentName {
				own = &runs[i]
				break
			}
		}
	}
	if own == nil {
		return
	}
	if own.Record == nil {
		o.CostUSD, o.CostKnown = own.CostUSD, own.CostUSD > 0
		return
	}
	o.Model, o.Effort = own.Record.Model, own.Record.Effort
	o.CostKnown = true
	for _, r := range runs {
		if r.Record == nil || r.Group != own.Group {
			continue
		}
		o.CostUSD += r.CostUSD
		o.Turns += r.Record.Turns
		if r.Segment() {
			o.Resumed++
		}
	}
	if start := own.Record.End.Add(-time.Duration(own.Record.DurationS * float64(time.Second))); !own.Record.End.IsZero() && (o.Cutoff.IsZero() || start.Before(o.Cutoff)) {
		o.Cutoff = start
	}
}

// confirmed returns the review's confirmed blocking findings (TD-2), and how many lines of the later
// round could not be tied to one (EC-8). A finding is confirmed when a later round's **Previous
// findings** line marks it `resolved`, or when a closed fix part opened from the review lists it, unless
// a later round's line marked it `open` (FR-10, O-9): the later round, which saw the code, wins.
func confirmed(rec dispatch.ReviewRecord) (reviewTruth, int) {
	const (
		unmarked = iota
		resolved
		open
	)
	mark := make([]int, len(rec.Blocking))
	unparsed := 0
	if rec.Followed {
		unparsed = rec.Unparsed
		used := make([]bool, len(rec.Blocking))
		for _, l := range rec.Previous {
			if l.Round != rec.Round {
				unparsed++
				continue
			}
			i := tie(rec.Blocking, used, l.Subject, l.Anchor, true)
			switch {
			case i < 0:
				unparsed++
			case l.Resolved:
				mark[i] = resolved
			default:
				mark[i] = open
			}
		}
	}
	fixed := make([]bool, len(rec.Blocking))
	used := make([]bool, len(rec.Blocking))
	for _, part := range rec.FixParts {
		for _, f := range part {
			if i := tie(rec.Blocking, used, f.Subject, f.Anchor, false); i >= 0 {
				fixed[i] = true
			}
		}
	}
	t := reviewTruth{blocking: rec.Blocking}
	for i, f := range rec.Blocking {
		if mark[i] == resolved || (fixed[i] && mark[i] != open) {
			t.confirmed = append(t.confirmed, f)
		}
	}
	return t, unparsed
}

// tie returns the first finding not yet used with that subject and anchor (the tagged anchor when
// tagged, as **Previous findings** lines cite it), and marks it used; -1 when none.
func tie(blocking []dispatch.Finding, used []bool, subject, anchor string, tagged bool) int {
	for i, f := range blocking {
		a := f.Anchor
		if tagged {
			a = f.TaggedAnchor()
		}
		if !used[i] && same(f.Subject, subject) && same(a, anchor) {
			used[i] = true
			return i
		}
	}
	return -1
}

func same(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }

// Score matches the candidate's blocking findings to the original's (A-5): the same anchor file, the
// line ignored, or both about the PR description and citing a shared ID; each original matches once.
// A failed run keeps its denominator and matches nothing.
func (Reviewer) Score(_ context.Context, o Original, a Attempt) Score {
	truth, _ := o.Truth.(reviewTruth)
	s := Score{Den: len(truth.confirmed)}
	if a.Err != nil {
		return s
	}
	var cand []dispatch.Finding
	for _, f := range dispatch.ParseFindings(a.Result.Text) {
		if f.Blocking {
			cand = append(cand, f)
		}
	}
	used := make([]bool, len(cand))
	for _, c := range truth.confirmed {
		for j, f := range cand {
			if !used[j] && matches(c, f) {
				used[j] = true
				s.Num++
				break
			}
		}
	}
	for _, f := range cand {
		if !slices.ContainsFunc(truth.blocking, func(b dispatch.Finding) bool { return matches(b, f) }) {
			s.New = append(s.New, describe(f))
		}
	}
	return s
}

// matches tells whether two findings are about the same thing (A-5).
func matches(a, b dispatch.Finding) bool {
	pa, pb := aboutDescription(a), aboutDescription(b)
	if pa || pb {
		return pa && pb && slices.ContainsFunc(a.IDs, func(id string) bool { return slices.Contains(b.IDs, id) })
	}
	fa, fb := anchorFile(a.Anchor), anchorFile(b.Anchor)
	return fa != "" && fa == fb
}

func aboutDescription(f dispatch.Finding) bool {
	return f.AboutPullRequest() || strings.EqualFold(strings.TrimSpace(f.Anchor), "PR description")
}

// anchorFile is the file of a `path:line` anchor.
func anchorFile(anchor string) string {
	path, _, _ := strings.Cut(strings.TrimSpace(anchor), ":")
	return strings.TrimSpace(path)
}

func describe(f dispatch.Finding) string {
	if f.Anchor == "" {
		return f.Subject
	}
	return fmt.Sprintf("%s (`%s`)", f.Subject, f.TaggedAnchor())
}
