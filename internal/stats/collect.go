package stats

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// Source is the repository, read with the bot's token.
type Source interface {
	GetIssue(ctx context.Context, number int64) (forge.Issue, error)
	ListComments(ctx context.Context, number int64) ([]forge.Comment, error)
	CommentsSince(ctx context.Context, since time.Time) ([]forge.Comment, error)
	ListPullRequests(ctx context.Context) ([]forge.PullRequest, error)
	ListMergedPullRequests(ctx context.Context) ([]forge.PullRequest, error)
	ListReviews(ctx context.Context, number int64) ([]forge.Review, error)
	ListLineComments(ctx context.Context, number int64) ([]forge.LineComment, error)
}

// Budgets resolves a ticket's budget as the budget check does, from the ticket (its description gives
// its size) and its comments; 0 means no limit.
type Budgets interface {
	TicketBudget(ctx context.Context, is forge.Issue, comments []forge.Comment) (float64, error)
}

// Collect reads the tickets with a run since the given time, and every run done for each of them over
// its whole life: in its comments, and in the conversation, the reviews and the line threads of its
// open and merged pull requests, as the budget check reads them. A pull request linked to no ticket
// is a ticket of its own, without a budget. Each run counts once (usage.Counter); log gets the records
// that cannot be read.
func Collect(ctx context.Context, src Source, bot string, budgets Budgets, since time.Time, log *slog.Logger) ([]Ticket, error) {
	return CollectWith(ctx, src, bot, budgets, nil, since, log)
}

// CollectWith is Collect, with the outcome events of each ticket it reads (Signals; nil reads none).
// It also reads the tickets that a comment of the bot in the period names with an outcome record
// (Signals.HasEvent), after the others, so that their runs never move from a ticket Collect reads
// anyway: those tickets have no run in the period, so no row of the tables of runs.
func CollectWith(ctx context.Context, src Source, bot string, budgets Budgets, signals Signals, since time.Time, log *slog.Logger) ([]Ticket, error) {
	links, err := readLinks(ctx, src)
	if err != nil {
		return nil, err
	}
	recent, err := recentItems(ctx, src, since, links)
	if err != nil {
		return nil, err
	}
	found := discover(recent, bot, since, links)
	owners := make([]int64, 0, len(found))
	for n := range found {
		owners = append(owners, n)
	}
	slices.Sort(owners)
	owners = append(owners, withEvents(recent, bot, since, links, signals, found)...)
	c := collector{src: src, budgets: budgets, signals: signals, links: links, log: log, runs: usage.Counter{Bot: bot, Log: log}}
	out := make([]Ticket, 0, len(owners))
	for _, n := range owners {
		t, err := c.ticket(ctx, n, found[n])
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// CollectTickets reads the given tickets with every run done for each of them over its whole life, as
// Collect reads them, whether they had a run in a period or not. It reads neither their budgets nor
// their outcome events, so that a failure to read one of those cannot hide their spend. The tickets
// come back by number.
func CollectTickets(ctx context.Context, src Source, bot string, numbers []int64, log *slog.Logger) ([]Ticket, error) {
	if len(numbers) == 0 {
		return nil, nil
	}
	links, err := readLinks(ctx, src)
	if err != nil {
		return nil, err
	}
	c := collector{src: src, links: links, log: log, runs: usage.Counter{Bot: bot, Log: log}}
	out := make([]Ticket, 0, len(numbers))
	for _, n := range slices.Sorted(slices.Values(numbers)) {
		t, err := c.ticket(ctx, n, nil)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// links ties pull requests to the tickets they implement (nextactions.LinkedIssue).
type links struct {
	ticketOf map[int64]int64   // pull request -> ticket
	pullsOf  map[int64][]int64 // ticket -> its pull requests
	open     []int64           // every open pull request, linked or not
}

// readLinks reads the open and merged pull requests; a closed, unmerged one is not listed by the port.
// Both are linked to their tickets, but only the open ones are kept in open: the listing of every
// merged pull request's line comments would grow with the repository's history (NFR-1).
func readLinks(ctx context.Context, src Source) (links, error) {
	open, err := src.ListPullRequests(ctx)
	if err != nil {
		return links{}, fmt.Errorf("list open pull requests: %w", err)
	}
	merged, err := src.ListMergedPullRequests(ctx)
	if err != nil {
		return links{}, fmt.Errorf("list merged pull requests: %w", err)
	}
	l := links{ticketOf: map[int64]int64{}, pullsOf: map[int64][]int64{}}
	for _, pr := range open {
		if !slices.Contains(l.open, pr.Number) {
			l.open = append(l.open, pr.Number)
		}
	}
	for _, pr := range append(open, merged...) {
		if n, ok := nextactions.LinkedIssue(pr); ok && !slices.Contains(l.pullsOf[n], pr.Number) {
			l.ticketOf[pr.Number] = n
			l.pullsOf[n] = append(l.pullsOf[n], pr.Number)
		}
	}
	return l, nil
}

// recentItems reads what may report a run of the period: the comments written or edited since then
// and, because that listing has no line comments, the line comments of the open pull requests, where
// an /ai ask on a diff line reports its run on a platform whose threads take replies. A merged pull
// request's line threads are not listed here (NFR-1): a run in one is found by its ticket's whole-life
// read, when the ticket has another run in the period.
func recentItems(ctx context.Context, src Source, since time.Time, l links) ([]item, error) {
	comments, err := src.CommentsSince(ctx, since)
	if err != nil {
		return nil, fmt.Errorf("list comments since %s: %w", since.UTC().Format(time.RFC3339), err)
	}
	items := commentItems(comments)
	for _, p := range l.open {
		lines, err := src.ListLineComments(ctx, p)
		if err != nil {
			return nil, fmt.Errorf("list line comments of pull request #%d: %w", p, err)
		}
		items = append(items, lineItems(p, lines)...)
	}
	return items, nil
}

// discover finds the runs of the period among the given items, by the ticket they were done for: the
// one their record names, else the one their pull request is linked to, else the issue or pull
// request they are on.
func discover(items []item, bot string, since time.Time, l links) map[int64][]item {
	found := map[int64][]item{}
	for _, c := range items {
		if c.author != bot {
			continue
		}
		run, ok, _ := usage.Read(c.body) // a malformed record is logged when the run is counted
		if !ok || runTime(run, c.created).Before(since) {
			continue
		}
		owner := c.number
		if t, ok := l.ticketOf[c.number]; ok {
			owner = t
		}
		if run.Record != nil && run.Record.Ticket != 0 {
			owner = run.Record.Ticket
		}
		found[owner] = append(found[owner], c)
	}
	return found
}

// withEvents are the tickets, not in found, that a comment of the bot written since then names with an
// outcome record: the issue it is on, or the ticket its pull request is linked to. Sorted.
func withEvents(items []item, bot string, since time.Time, l links, signals Signals, found map[int64][]item) []int64 {
	if signals == nil {
		return nil
	}
	var out []int64
	for _, c := range items {
		if c.author != bot || c.created.Before(since) || !signals.HasEvent(c.body) {
			continue
		}
		owner := c.number
		if t, ok := l.ticketOf[c.number]; ok {
			owner = t
		}
		if _, ok := found[owner]; !ok && !slices.Contains(out, owner) {
			out = append(out, owner)
		}
	}
	slices.Sort(out)
	return out
}

// runTime is the end time of a run's record, else the creation time of the comment that reports it.
func runTime(run usage.Run, created time.Time) time.Time {
	if run.Record != nil && !run.Record.End.IsZero() {
		return run.Record.End
	}
	return created
}

// collector reads the whole-life runs of tickets, counting each run once across all of them. Nil
// budgets or signals leave a ticket's budget or its outcome events unread.
type collector struct {
	src     Source
	budgets Budgets
	signals Signals
	links   links
	log     *slog.Logger
	runs    usage.Counter
}

// item is a comment, review or line comment that may report a run.
type item struct {
	number, id   int64
	author, body string
	created      time.Time
	// url is the platform's link to a review or a line comment, which may be empty; conversation is
	// set on a conversation comment, which has none.
	url          string
	conversation bool
}

// place is where the item is, for the link to a run it records.
func (it item) place() Place {
	p := Place{Number: it.number, URL: it.url}
	if it.conversation {
		p.Comment = it.id
	}
	return p
}

// ticket reads ticket n, its budget and every run done for it. recent are the items of the period
// that named it: those on the ticket or one of its pull requests that it does not read otherwise (a
// ticket not found) still count. An item on another issue or pull request, a pull request closed
// without merging for one, does not: the budget check does not count it either (EC-12, A-5).
func (c *collector) ticket(ctx context.Context, n int64, recent []item) (Ticket, error) {
	is, err := c.src.GetIssue(ctx, n)
	missing := errors.Is(err, forge.ErrNotFound)
	if err != nil && !missing {
		return Ticket{}, fmt.Errorf("read #%d: %w", n, err)
	}
	if missing { // deleted, or moved to another repository
		c.log.Warn("ticket not found: counting its runs of the period only", "issue", n, "error", err)
		is = forge.Issue{Number: n, Title: "(not found)"}
	}
	t := Ticket{Number: n, Title: is.Title, Open: is.Open, Pull: is.IsPull, OpenedAt: is.OpenedAt, ClosedAt: is.ClosedAt}
	if c.signals != nil {
		t.Reviewer = c.signals.Reviewer()
	}
	var items []item
	var read []int64
	if !missing {
		var err error
		if items, read, err = c.wholeLife(ctx, is, &t); err != nil {
			return Ticket{}, err
		}
	}
	for _, rc := range recent {
		if c.counts(n, rc.number) && !slices.Contains(read, rc.number) {
			items = append(items, rc)
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].created.Before(items[j].created) })
	wf := workflowOf(is)
	var parsed []usage.Run
	for _, it := range items {
		for _, run := range c.runs.Add(it.number, it.id, it.author, it.body) {
			t.Runs = append(t.Runs, toRun(run, it, wf))
			parsed = append(parsed, run)
		}
	}
	segmentStarts(t.Runs, parsed)
	unknownDurations(t.Runs, parsed)
	return t, nil
}

// unknownDurations marks the runs whose duration is unknown or may be incomplete (Run.UnknownDuration),
// each once, on the record that counts as the run, whichever record of the run (usage.Run.Group) tells
// it. runs and read are parallel, as for segmentStarts.
func unknownDurations(runs []Run, read []usage.Run) {
	unknown := map[string]bool{}
	for _, u := range read {
		if lacksTime(u) {
			unknown[u.Group] = true
		}
	}
	for i, u := range read {
		runs[i].UnknownDuration = unknown[u.Group] && !u.Continues && !u.Refused
	}
}

// lacksTime tells whether a record may lack the time of a call of its run: there is no readable
// record, or the run was stopped by a time limit or a stall, or ran short of memory, which most often ends
// at one, or the record holds 0 seconds though an agent worked (a call that ends without a result reports
// no figures). Every record of a run carries its cause.
func lacksTime(u usage.Run) bool {
	switch {
	case u.Record == nil, u.Cause == usage.CauseTimeout, u.Cause == usage.CauseJobDeadline, u.Cause == usage.CauseStalled, u.Cause == usage.CauseMemory:
		return true
	}
	return u.Record.DurationS == 0 && u.Cause != usage.CauseCannotStart
}

// counts tells whether a run reported on issue or pull request number counts for ticket n: it is on
// the ticket itself or on one of its open or merged pull requests.
func (c *collector) counts(n, number int64) bool {
	return number == n || slices.Contains(c.links.pullsOf[n], number)
}

// wholeLife reads what may report the runs done for an issue: its comments and, for a ticket, those of
// its pull requests, or for a pull request its own reviews and line comments. It returns them with
// the numbers it read, and sets the ticket's budget (none for a pull request) and outcome events
// (read from a ticket's own comments, where the engine records them, from the reviews of its pull
// requests, for their blocking findings, and for a pull request linked to no ticket, from the replies
// to the commands in its conversation and line comments).
func (c *collector) wholeLife(ctx context.Context, is forge.Issue, t *Ticket) (items []item, read []int64, err error) {
	comments, err := c.src.ListComments(ctx, is.Number)
	if err != nil {
		return nil, nil, fmt.Errorf("list comments of #%d: %w", is.Number, err)
	}
	items, read = commentItems(comments), []int64{is.Number}
	pulls := c.links.pullsOf[is.Number]
	if is.IsPull {
		pulls = []int64{is.Number}
	} else if c.budgets != nil {
		if t.Budget, err = c.budgets.TicketBudget(ctx, is, comments); err != nil {
			return nil, nil, fmt.Errorf("budget of #%d: %w", is.Number, err)
		}
	}
	whole := Items{Comments: comments}
	if is.IsPull {
		// A pull request read as a ticket of its own is linked to no ticket: its conversation holds
		// replies to commands only, not a ticket's records (FR-8, FR-9).
		whole = Items{PullComments: comments}
	}
	for _, p := range pulls {
		pr, err := c.pullItems(ctx, p, p != is.Number)
		if err != nil {
			return nil, nil, err
		}
		items, read = append(items, pr.items...), append(read, p)
		whole.PullComments = append(whole.PullComments, pr.comments...)
		whole.Lines = append(whole.Lines, pr.lines...)
		if !is.IsPull && c.signals != nil {
			if err := c.findings(is.Number, p, pr.reviews, t); err != nil {
				return nil, nil, err
			}
		}
	}
	if c.signals != nil {
		events, err := c.signals.Events(ctx, is, whole)
		if err != nil {
			return nil, nil, fmt.Errorf("outcomes of #%d: %w", is.Number, err)
		}
		t.Events = append(events, t.Events...)
	}
	return items, read, nil
}

// findings adds to the ticket's events the blocking findings of the reviews of its pull request pull,
// each with the engine version its review's footer names and the place of the review.
func (c *collector) findings(ticket, pull int64, reviews []forge.Review, t *Ticket) error {
	for _, r := range reviews {
		events, err := c.signals.Findings(ticket, r)
		if err != nil {
			return fmt.Errorf("findings of review %d on pull request #%d: %w", r.ID, pull, err)
		}
		engine := usage.Engine(r.Body)
		for i := range events {
			if events[i].Kind == EventFinding {
				events[i].Engine = engine
				events[i].Place = Place{Number: pull, URL: r.URL}
			}
		}
		t.Events = append(t.Events, events...)
	}
	return nil
}

// pullRead is what pullItems read of a pull request: the items that may report a run, and the
// comments, reviews and line comments themselves, whose outcomes the events count.
type pullRead struct {
	items    []item
	comments []forge.Comment
	reviews  []forge.Review
	lines    []forge.LineComment
}

// pullItems reads a pull request's reviews and line comments, and its conversation when withComments
// is set.
func (c *collector) pullItems(ctx context.Context, pull int64, withComments bool) (pullRead, error) {
	var out pullRead
	if withComments {
		comments, err := c.src.ListComments(ctx, pull)
		if err != nil {
			return pullRead{}, fmt.Errorf("list comments of pull request #%d: %w", pull, err)
		}
		out.comments, out.items = comments, commentItems(comments)
	}
	reviews, err := c.src.ListReviews(ctx, pull)
	if err != nil {
		return pullRead{}, fmt.Errorf("list reviews of pull request #%d: %w", pull, err)
	}
	out.reviews = reviews
	for _, r := range reviews {
		out.items = append(out.items, item{number: pull, id: r.ID, author: r.Author, body: r.Body, created: r.SubmittedAt, url: r.URL})
	}
	if out.lines, err = c.src.ListLineComments(ctx, pull); err != nil {
		return pullRead{}, fmt.Errorf("list line comments of pull request #%d: %w", pull, err)
	}
	out.items = append(out.items, lineItems(pull, out.lines)...)
	return out, nil
}

func lineItems(pull int64, lines []forge.LineComment) []item {
	out := make([]item, 0, len(lines))
	for _, l := range lines {
		out = append(out, item{number: pull, id: l.ID, author: l.Author, body: l.Body, created: l.CreatedAt, url: l.URL})
	}
	return out
}

func commentItems(comments []forge.Comment) []item {
	out := make([]item, 0, len(comments))
	for _, c := range comments {
		out = append(out, item{number: c.Number, id: c.ID, author: c.Author, body: c.Body, created: c.CreatedAt, conversation: true})
	}
	return out
}

// workflowOf is the workflow a ticket's label pins, or NotRecorded.
func workflowOf(is forge.Issue) string {
	for _, l := range is.Labels {
		if name, version, ok := workflow.ParseLabel(l); ok {
			return workflow.Ref{Name: name, Version: version}.String()
		}
	}
	return NotRecorded
}

// toRun is the run an item reports. A run without a record, or whose record names no workflow, takes
// the ticket's workflow.
func toRun(r usage.Run, it item, ticketWorkflow string) Run {
	out := Run{Agent: r.Agent, Workflow: ticketWorkflow, At: runTime(r, it.created), Failed: r.Failed, Deferred: r.Deferred, Refused: r.Refused, Continues: r.Continues, Cause: r.Cause,
		Engine: r.Engine, NeverReported: r.NeverReported, Place: it.place(), Budget: r.Budget}
	if out.Agent == "" {
		out.Agent = NotRecorded
	}
	rec := r.Record
	if rec == nil {
		out.Usage = usage.Usage{CostUSD: r.CostUSD}
		out.Models = []usage.Model{{Model: NotRecorded, Usage: out.Usage}}
		return out
	}
	out.Usage = rec.Usage
	out.DurationS = rec.DurationS
	out.Memory = memoryOf(*rec)
	out.Problems = rec.Problems
	out.UnstableChecks = rec.UnstableChecks
	if rec.Workflow != "" {
		out.Workflow = rec.Workflow
		if rec.WorkflowVersion > 0 {
			out.Workflow = workflow.Ref{Name: rec.Workflow, Version: rec.WorkflowVersion}.String()
		}
	}
	out.Models = rec.Models
	if len(out.Models) == 0 {
		model := rec.Model
		if model == "" {
			model = NotRecorded
		}
		out.Models = []usage.Model{{Model: model, Usage: rec.Usage}}
	}
	return out
}
