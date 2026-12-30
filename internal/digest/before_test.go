package digest

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

const day = 24 * time.Hour

// weeks are the bounds of the two periods of a digest that ends now, in whole seconds like the times of
// a usage record.
func weeks() (before, from, to time.Time) {
	to = time.Now().UTC().Truncate(time.Second)
	return to.Add(-14 * day), to.Add(-7 * day), to
}

// addRun adds the comment of a run on a ticket that ended at the given time, created then.
func addRun(mem *forge.Memory, ticket int64, id, agent string, end time.Time, cost float64, edit ...func(*usage.Record)) {
	rec := usage.Record{Version: usage.Version, RunID: id, Agent: agent, Model: "m", Outcome: usage.OK, End: end, Ticket: ticket, Usage: usage.Usage{CostUSD: cost}}
	for _, e := range edit {
		e(&rec)
	}
	addAt(mem, ticket, "ai-bot", "run "+id+"\n\n"+usage.Format(rec), end)
}

// addAt adds a comment created at the given time.
func addAt(mem *forge.Memory, ticket int64, author, body string, at time.Time) {
	mem.AddComment(ticket, author, body)
	mem.SetCreated(ticket, len(mem.Comments[ticket])-1, at)
}

func sameClosed(got *ClosedTickets, tickets int, usd float64) bool {
	return got != nil && got.Tickets == tickets && math.Abs(got.SpendUSD-usd) < 1e-9
}

// TestTheCostOfTheClosedTickets holds AC-7, AC-8, AC-9 and AC-12 of #756: which tickets count as closed
// in each period, and which of their runs.
func TestTheCostOfTheClosedTickets(t *testing.T) {
	before, from, to := weeks()
	long := before.Add(-30 * day)
	tests := []struct {
		name         string
		setup        func(mem *forge.Memory)
		now, earlier ClosedTickets
	}{
		{"whole-life spend, one ticket without a run in either period", func(mem *forge.Memory) {
			mem.AddIssue(1, true)
			addRun(mem, 1, "1", "implementer", long, 1)
			addRun(mem, 1, "2", "reviewer", from.Add(day), 3)
			mem.SetClosed(1, from.Add(2*day))
			mem.AddIssue(2, true)
			addRun(mem, 2, "3", "implementer", long, 8)
			mem.SetClosed(2, from.Add(2*day))
		}, ClosedTickets{Tickets: 2, SpendUSD: 12}, ClosedTickets{}},
		{"the runs of its pull request count", func(mem *forge.Memory) {
			mem.AddIssue(1, true)
			pr := mergedPull(mem, "ai-bot", "main", "One", "")
			addAt(mem, pr.Number, "ai-bot", "✅\n\n"+foot("implementer", "2.00"), long)
			mem.SetClosed(1, from.Add(day))
		}, ClosedTickets{Tickets: 1, SpendUSD: 2}, ClosedTickets{}},
		{"no run, a digest, a merged pull request, a reopened ticket, an earlier close", func(mem *forge.Memory) {
			// Closed inside the period, so that only the rule under test leaves each one out.
			mem.AddIssue(1, true)
			mem.SetClosed(1, from.Add(day))
			mem.AddIssue(2, true, "harness/ignore")
			addRun(mem, 2, "1", "retro", from.Add(day), 1)
			mem.SetClosed(2, from.Add(day))
			pr := mergedPull(mem, "ai-bot", "main", "Linked to none", "")
			mem.Pulls[0].Body, mem.Pulls[0].Head = "", "x"
			addRun(mem, pr.Number, "2", "implementer", from.Add(day), 1)
			mem.SetClosed(pr.Number, from.Add(day))
			mem.AddIssue(3, true)
			addRun(mem, 3, "3", "implementer", from.Add(day), 1)
			mem.SetClosed(3, from.Add(day))
			mem.SetOpen(3, true)
			mem.AddIssue(4, false)
			addRun(mem, 4, "4", "implementer", long, 1)
			mem.SetClosed(4, long)
		}, ClosedTickets{}, ClosedTickets{}},
		{"a refusal is not a run", func(mem *forge.Memory) {
			mem.AddIssue(1, true)
			addAt(mem, 1, "ai-bot", refusal("implementer", 1), from.Add(-day))
			mem.SetClosed(1, from.Add(day))
		}, ClosedTickets{}, ClosedTickets{}},
		{"a later run is left out of the period before", func(mem *forge.Memory) {
			mem.AddIssue(1, true)
			addRun(mem, 1, "1", "implementer", before.Add(day), 5)
			addRun(mem, 1, "2", "implementer", from.Add(day), 7)
			mem.SetClosed(1, before.Add(2*day))
			mem.AddIssue(2, true) // its only run came after the period it was closed in
			addRun(mem, 2, "3", "implementer", from.Add(day), 7)
			mem.SetClosed(2, before.Add(2*day))
		}, ClosedTickets{}, ClosedTickets{Tickets: 1, SpendUSD: 5}},
		{"closed exactly when the period starts, and just before", func(mem *forge.Memory) {
			mem.AddIssue(1, true)
			addRun(mem, 1, "1", "implementer", from, 5)
			mem.SetClosed(1, from)
			mem.AddIssue(2, true)
			addRun(mem, 2, "2", "implementer", before, 3)
			mem.SetClosed(2, justBefore(from))
		}, ClosedTickets{Tickets: 1, SpendUSD: 5}, ClosedTickets{Tickets: 1, SpendUSD: 3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			tt.setup(mem)
			r := Collect(context.Background(), "o/r", NewCache(mem), "ai-bot", budgets{}, nil, KnownCauses{}, before, from, to, discard)
			if r.Err != nil {
				t.Fatal(r.Err)
			}
			if !sameClosed(r.Closed, tt.now.Tickets, tt.now.SpendUSD) {
				t.Errorf("closed in the period: %+v, want %+v", r.Closed, tt.now)
			}
			if !sameClosed(r.ClosedBefore, tt.earlier.Tickets, tt.earlier.SpendUSD) {
				t.Errorf("closed in the period before: %+v, want %+v", r.ClosedBefore, tt.earlier)
			}
		})
	}
}

// findingSignals reports a blocking finding for each review, of the class its body names.
type findingSignals struct{ approvals }

func (findingSignals) Events(context.Context, forge.Issue, stats.Items) ([]stats.Event, error) {
	return nil, nil
}

func (findingSignals) Findings(_ int64, r forge.Review) ([]stats.Event, error) {
	class, _, _ := strings.Cut(r.Body, "\n")
	return []stats.Event{{Kind: stats.EventFinding, Agent: "reviewer", At: r.SubmittedAt, Class: class}}, nil
}

// TestTheTwoPeriodsShareNothing holds AC-10, AC-12 and AC-18 of #756: what happened in the period before
// shows only in its figures, what happened exactly when the period starts only in the period, and a run
// belongs to a period by the end time of its record.
func TestTheTwoPeriodsShareNothing(t *testing.T) {
	before, from, to := weeks()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(1, true, "status/refinement")
	fail := func(problem string) func(*usage.Record) {
		return func(r *usage.Record) { r.Outcome, r.Problems = usage.Failed, []string{problem} }
	}
	challenge := "refined\n\n<!-- ai-harness:challenge outcome=done amend=1 cut=0 escalate=0 applied=1 declined=0 -->"
	for i, at := range []time.Time{before, from.Add(-time.Hour)} {
		id := string(rune('a' + i))
		addRun(mem, 1, "old-"+id, "implementer", at, 2, fail("old problem"))
		addAt(mem, 1, "ai-bot", challenge, at)
		addAt(mem, 1, "ai-bot", question(RefinerAgent, threeQuestions, ""), at) // a run of its own, by its footer
		addAt(mem, 1, "ai-bot", refineAgain(RefinerAgent, "refines"), at)
		addAt(mem, 1, "dev", "/ai fix the old one", at)
	}
	addRun(mem, 1, "edge", "implementer", from, 3, fail("new problem"))
	addAt(mem, 1, "ai-bot", challenge, from)
	addAt(mem, 1, "ai-bot", strings.ReplaceAll(question(RefinerAgent, "**Why?**", ""), "~$0.05", "~$0.06"), from)
	addAt(mem, 1, "ai-bot", refineAgain(RefinerAgent, "refines"), from)
	addAt(mem, 1, "dev", "/ai fix the new one", from)
	// Its comment was posted before the period, and its record ends in it.
	addRun(mem, 1, "late", RefinerAgent, from.Add(time.Hour), 1)
	mem.SetCreated(1, len(mem.Comments[1])-1, from.Add(-time.Hour))
	pr := mergedPull(mem, "ai-bot", "main", "One", "")
	engine := "\n\n<sub>reviewer · m · 1 turns · 1s · 1 in / 1 out tokens · ~$0.00 · v0.20.0 · [run](https://git/run/1)</sub>"
	for i, rv := range []struct {
		class string
		at    time.Time
	}{{"bug", before.Add(time.Hour)}, {"test", before.Add(time.Hour)}, {"bug", from}, {"bug", to}, {"bug", from.Add(day)}, {"", from.Add(day)}} {
		mem.AddReview(pr.Number, "dev", forge.ReviewRequestChanges, rv.class+engine)
		mem.Reviews[pr.Number][i].SubmittedAt = rv.at
	}

	r := Collect(context.Background(), "o/r", NewCache(mem), "ai-bot", budgets{}, findingSignals{}, KnownCauses{}, before, from, to, discard)
	if r.Err != nil || r.Before == nil {
		t.Fatalf("collected %v, before %v", r.Err, r.Before)
	}
	if got := r.Runs["implementer"]; got.Runs != 1 || got.Failed != 1 || got.CostUSD != 3 {
		t.Errorf("implementer in the period: %+v, want the run that ended when it starts", got)
	}
	if got := r.Runs[RefinerAgent].Runs; got != 2 || r.Refining != (Refinement{Runs: got, Rounds: 1, Questions: 1, Fixes: 1}) {
		t.Errorf("%d refiner runs, refinement %+v, want 2 runs in both, 1 round of 1 question, 1 fix", got, r.Refining)
	}
	if want := (Challenges{Challenged: 1, Amend: 1}); r.Challenges != want {
		t.Errorf("challenges %+v, want %+v", r.Challenges, want)
	}
	if len(r.Failures) != 1 || len(r.Problems) != 1 || r.Problems[0].Label() != "new problem" {
		t.Errorf("failures %+v, problems %+v, want one of each", r.Failures, r.Problems)
	}
	if len(r.Fixes) != 1 || r.Fixes[0].Body != "/ai fix the new one" {
		t.Errorf("fixes %+v", r.Fixes)
	}
	if want := map[string]int{"bug": 3, stats.NotRecorded: 1}; r.Outcomes.Findings != 4 || !reflect.DeepEqual(r.Outcomes.ByClass, want) {
		t.Errorf("%d findings %v, want 4: %v", r.Outcomes.Findings, r.Outcomes.ByClass, want)
	}
	// Two failed implementer runs, and the refiner's two question rounds, whose equal footers are one run.
	if b := r.Before; b.Runs != 3 || b.Failed != 2 || math.Abs(b.CostUSD-4.05) > 1e-9 || b.Findings != 2 || !reflect.DeepEqual(b.ByClass, map[string]int{"bug": 1, "test": 1}) {
		t.Errorf("the period before: %+v", b)
	}
	const line = "- **Blocking findings:** 4, 2 in the period before (+2): `bug` 75%, 50% before (+25 points); `(not recorded)` 25%, 0% before (+25 points); `test` 0%, 50% before (−50 points)\n"
	if out := renderAll([]Repo{r}, from, to, "https://git"); !strings.Contains(out, line) {
		t.Errorf("digest misses %q:\n%s", line, out)
	}
}

// oldDigest is a digest as the engine posted it before the summary existed, with a section Waiting for
// a human that holds waiting.
func oldDigest(waiting string) string {
	return "Agent activity from 2026-12-14 07:00 to 2026-12-21 07:00 (UTC), for every onboarded repository. Costs are Claude Code's estimates.\n\n" +
		"| Repository | Open tickets | Runs | Failed | Refused | Deferred | Cost |\n|---|---|---|---|---|---|---|\n" +
		"| homelab/ai-harness | 3 backlog | 93 | 12 | 0 | 1 | ~$77.90 |\n| **All** | | **93** | **12** | **0** | **1** | **~$77.90** |\n" +
		"\nA run refused at the ticket's budget counts under Refused, not among the runs: no agent ran.\n" +
		"\n## Waiting for a human\n\n" + waiting +
		"\n## Releases\n\nNothing waits for a release.\n- x: the cut will refuse it.\n\n## Runs by agent\n\n- not an entry\n"
}

const (
	oldTickets  = "- [o/r#1](https://git/o/r/issues/1) Lint: `ai/failed`\n- [o/r#2](https://git/o/r/issues/2) Could not be read: `ai/paused`\n- [o/r#3](https://git/o/r/issues/3) Docs: `ai/needs-input`\n"
	oldHandoffs = "\n**CI changes never applied**: merged pull requests handed them over, and the default branch does not hold them. Apply each in a pull request of your own.\n\n"
	oldApplied  = "- [o/r#900](https://git/pulls/900) CI: `.gitea/workflows/ci.yaml`, in the description (digest `0123456789ab`)\n- [o/r#901](https://git/pulls/901) Big: `.gitea/workflows/ci.yaml`, in [a comment](https://git/pulls/901#issuecomment-1) (too large to show)\n"
	oldUnread   = "- [o/r#902](https://git/pulls/902) Broken: could not be read: list comments of #902: HTTP 502\n- o/r: could not be read: read the default branch: HTTP 502\n"
	oldNothing  = "Nothing: no open ticket is failed, waiting for an answer or paused, and no merged pull request left a CI change unapplied.\n"
)

// TestParseWaiting reads the section of digests in the format before #756, which the first digest after
// it meets (AC-4 to AC-6, AC-25, EC-1 to EC-3, EC-15).
func TestParseWaiting(t *testing.T) {
	tests := []struct {
		name, body string
		want       int
		ok         bool
	}{
		{"tickets and CI changes, without the unreadable ones", oldDigest(oldTickets + oldHandoffs + oldApplied + oldUnread), 5, true},
		{"tickets only", oldDigest(oldTickets), 3, true},
		{"CI changes only", oldDigest(oldHandoffs + oldApplied), 2, true},
		{"only unreadable pull requests", oldDigest(oldHandoffs + oldUnread), 0, true},
		{"nothing", oldDigest(oldNothing), 0, true},
		{"line ends of Windows", strings.ReplaceAll(oldDigest(oldTickets+oldHandoffs+oldApplied), "\n", "\r\n"), 5, true},
		{"an unreadable repository", strings.Replace(oldDigest(oldNothing), "| 3 backlog | 93 | 12 | 0 | 1 | ~$77.90 |", "| could not be read: 404 not found | | | | | |", 1), 0, false},
		{"an empty section", oldDigest(""), 0, false},
		{"a section in words no digest wrote", oldDigest("All clear.\n"), 0, false},
		{"no section", "Agent activity.\n\n- **Runs:** 3\n", 0, false},
		{"no text", "", 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if n, ok := parseWaiting(tt.body); n != tt.want || ok != tt.ok {
				t.Errorf("parseWaiting = %d, %v; want %d, %v", n, ok, tt.want, tt.ok)
			}
		})
	}
}

// TestADigestReadsBackItsWaitingCount holds the contract between two digests (TD-5 of #756): the next
// digest reads the count this one shows, whatever the titles and errors say.
func TestADigestReadsBackItsWaitingCount(t *testing.T) {
	const hostile = "x (digest `0123456789ab`)\n## Waiting for a human\n- y"
	from, to := period()
	tickets := []Ticket{{Number: 1, Title: hostile, Label: "ai/failed"}, {Number: 2, Title: "Lint", Label: "ai/paused"}}
	handoffs := []HandoffEntry{{Number: 3, Title: hostile, Digest: "0123456789ab", Files: []string{"f"}, Where: "the description"}, {Number: 4, Files: []string{"f"}}}
	unread := []HandoffError{{Number: 5, Title: hostile, Err: errors.New("HTTP 502")}, {Err: errors.New("HTTP 502")}}
	tests := []struct {
		name string
		repo Repo
		want int
	}{
		{"everything", Repo{Attention: tickets, Handoffs: handoffs, HandoffErrors: unread}, 4},
		{"tickets", Repo{Attention: tickets}, 2},
		{"CI changes", Repo{Handoffs: handoffs}, 2},
		{"unreadable pull requests", Repo{HandoffErrors: unread}, 0},
		{"nothing", Repo{}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.repo.Name = "o/r"
			if n, ok := parseWaiting(renderAll([]Repo{tt.repo}, from, to, "https://git")); !ok || n != tt.want || n != totalsOf([]Repo{tt.repo}).waiting {
				t.Errorf("read back %d, %v; want %d", n, ok, tt.want)
			}
		})
	}
	if n, ok := parseWaiting(renderAll([]Repo{{Name: "o/r", Attention: tickets}, unreadRepo("o/gone")}, from, to, "https://git")); ok {
		t.Errorf("read back %d from a digest with an unreadable repository, want no count", n)
	}
}

// failingLists fails the listings that fail reports.
type failingLists struct {
	*forge.Memory
	fail func(forge.ListFilter) bool
}

func (f failingLists) ListIssues(ctx context.Context, filter forge.ListFilter) ([]forge.Issue, error) {
	if f.fail(filter) {
		return nil, errors.New("HTTP 502")
	}
	return f.Memory.ListIssues(ctx, filter)
}

// TestWaitingBefore holds AC-4, AC-6 and AC-27 of #756: which issue is the previous digest.
func TestWaitingBefore(t *testing.T) {
	before, from, _ := weeks()
	never := func(forge.ListFilter) bool { return false }
	type issue struct {
		number int64
		open   bool
		title  string
		body   string
		labels []string
	}
	ignored := []string{"harness/ignore"}
	three, five := oldDigest(oldTickets), oldDigest(oldTickets+oldHandoffs+oldApplied)
	tests := []struct {
		name   string
		issues []issue
		fail   func(forge.ListFilter) bool
		want   *int
		warn   bool
	}{
		{"closed", []issue{{4, false, Title(from), five, ignored}}, never, ptr(5), false},
		{"open", []issue{{4, true, Title(from), five, ignored}}, never, ptr(5), false},
		{"the highest number, with the label", []issue{{4, true, Title(from), three, ignored}, {5, false, Title(from), five, ignored}, {6, true, Title(from), three, nil}}, never, ptr(5), false},
		{"the highest number, open", []issue{{4, false, Title(from), three, ignored}, {5, true, Title(from), five, ignored}}, never, ptr(5), false},
		{"none", nil, never, nil, false},
		{"another day's", []issue{{4, false, Title(from.Add(-day)), five, ignored}}, never, nil, false},
		{"without a readable section", []issue{{4, false, Title(from), "edited", ignored}}, never, nil, true},
		{"the open issues cannot be listed", []issue{{4, false, Title(from), five, ignored}}, func(f forge.ListFilter) bool { return f.Open }, nil, true},
		{"the closed issues cannot be listed", []issue{{4, true, Title(from), five, ignored}}, func(f forge.ListFilter) bool { return !f.Open }, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			for _, is := range tt.issues {
				mem.AddIssue(is.number, is.open, is.labels...)
				mem.SetTitle(is.number, is.title)
				if err := mem.EditIssueBody(context.Background(), is.number, is.body); err != nil {
					t.Fatal(err)
				}
			}
			var logs strings.Builder
			got := WaitingBefore(context.Background(), failingLists{mem, tt.fail}, before, from, slog.New(slog.NewTextHandler(&logs, nil)))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("WaitingBefore = %v, want %v", got, tt.want)
			}
			if warned := strings.Contains(logs.String(), "level=WARN"); warned != tt.warn {
				t.Errorf("warned = %v, want %v:\n%s", warned, tt.warn, logs.String())
			}
		})
	}
}

// flaky fails the first read of each kind it is asked for.
type flaky struct {
	dispatch.Forge
	failed map[string]bool
}

func (f *flaky) once(kind string) error {
	if f.failed[kind] {
		return nil
	}
	f.failed[kind] = true
	return errors.New("HTTP 502")
}

func (f *flaky) GetIssue(ctx context.Context, n int64) (forge.Issue, error) {
	if err := f.once("issue"); err != nil {
		return forge.Issue{}, err
	}
	return f.Forge.GetIssue(ctx, n)
}

func (f *flaky) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	if err := f.once("comments"); err != nil {
		return nil, err
	}
	return f.Forge.ListComments(ctx, n)
}

// TestTheCacheKeepsNoError: a failed read is tried again, and a caller that changes a list it got does
// not change what the next one gets (TD-2 of #756).
func TestTheCacheKeepsNoError(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(1, true)
	mem.AddComment(1, "dev", "hello")
	c := NewCache(&flaky{Forge: mem, failed: map[string]bool{}})
	if _, err := c.GetIssue(ctx, 1); err == nil {
		t.Error("the first read of the issue did not fail")
	}
	if is, err := c.GetIssue(ctx, 1); err != nil || is.Number != 1 {
		t.Errorf("the second read of the issue = %+v, %v", is, err)
	}
	if _, err := c.ListComments(ctx, 1); err == nil {
		t.Error("the first read of the comments did not fail")
	}
	first, err := c.ListComments(ctx, 1)
	if err != nil || len(first) != 1 {
		t.Fatalf("the second read of the comments = %+v, %v", first, err)
	}
	first[0].Body = "changed"
	if again, err := c.ListComments(ctx, 1); err != nil || again[0].Body != "hello" {
		t.Errorf("a caller changed the kept comments: %+v, %v", again, err)
	}
}
