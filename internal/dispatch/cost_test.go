package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// agentRun is a bot comment that reports a run of the named agent at the given cost.
func agentRun(id, name string, cost float64, failed bool) string {
	o := usage.OK
	if failed {
		o = usage.Failed
	}
	return "report\n\n" + usage.Format(usage.Record{Version: usage.Version, RunID: id, Agent: name, Outcome: o, Usage: usage.Usage{CostUSD: cost}})
}

// splitMessage is the bot's comment that tells a ticket was split.
const splitMessage = splitMessageText + ":\n\n- #8 a part"

// costForge counts the reads and writes a refresh makes, and fails the ones a test asks for.
type costForge struct {
	*forge.Memory
	calls map[string]int
	// failReviews fails the listing of that pull request's reviews; failWrite fails every write of a
	// description that holds a cost section.
	failReviews int64
	failWrite   error
}

func newCostForge(mem *forge.Memory) *costForge {
	return &costForge{Memory: mem, calls: map[string]int{}}
}

func (f *costForge) ListPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	f.calls["open"]++
	return f.Memory.ListPullRequests(ctx)
}

func (f *costForge) ListMergedPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	f.calls["merged"]++
	return f.Memory.ListMergedPullRequests(ctx)
}

func (f *costForge) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	f.calls[fmt.Sprintf("comments #%d", n)]++
	return f.Memory.ListComments(ctx, n)
}

func (f *costForge) ListReviews(ctx context.Context, n int64) ([]forge.Review, error) {
	f.calls[fmt.Sprintf("reviews #%d", n)]++
	if n == f.failReviews {
		return nil, errRead
	}
	return f.Memory.ListReviews(ctx, n)
}

func (f *costForge) ListLineComments(ctx context.Context, n int64) ([]forge.LineComment, error) {
	f.calls[fmt.Sprintf("lines #%d", n)]++
	return f.Memory.ListLineComments(ctx, n)
}

func (f *costForge) ListParts(ctx context.Context, n int64) ([]forge.Issue, error) {
	f.calls[fmt.Sprintf("parts #%d", n)]++
	return f.Memory.ListParts(ctx, n)
}

func (f *costForge) EditIssueBody(ctx context.Context, n int64, body string) error {
	if strings.Contains(body, nextactions.CostBegin) {
		f.calls[fmt.Sprintf("write #%d", n)]++
		if f.failWrite != nil {
			return f.failWrite
		}
	}
	return f.Memory.EditIssueBody(ctx, n, body)
}

func (f *costForge) writes() int {
	n := 0
	for k, v := range f.calls {
		if strings.HasPrefix(k, "write ") {
			n += v
		}
	}
	return n
}

// costSetup is ticket #4 of workSetup, behind a costForge, with a logger the test can read.
func costSetup(t *testing.T) (*forge.Memory, *Service, *costForge, *bytes.Buffer) {
	t.Helper()
	mem, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
	f := newCostForge(mem)
	svc.T = f
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	return mem, svc, f, &logs
}

// sectionOf is the cost section of an issue's description, "" when it has none.
func sectionOf(t *testing.T, mem *forge.Memory, n int64) string {
	t.Helper()
	s, _ := nextactions.CurrentCost(rawBody(t, mem, n))
	return s
}

func budgetOf(usd float64) *float64 { return &usd }

// ignore labels an issue harness/ignore.
func ignore(t *testing.T, mem *forge.Memory, n int64) {
	t.Helper()
	ctx := context.Background()
	if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: labelIgnore}); err != nil {
		t.Fatal(err)
	}
	if err := mem.AddIssueLabels(ctx, n, []string{labelIgnore}); err != nil {
		t.Fatal(err)
	}
}

func TestCostSectionShowsTheTicketsSpend(t *testing.T) {
	tests := []struct {
		name   string
		budget *float64
		runs   []string
		want   []string
		absent []string
	}{
		{"the budget and its share (AC-3)", budgetOf(5),
			[]string{agentRun("r1", "refiner", 1.25, false), agentRun("r2", "refiner", 1.25, false)},
			[]string{"**This ticket:** $2.50 in 2 runs, none failed.", "**Budget:** $5.00, 50% used."}, nil},
		{"no budget (AC-26, EC-2)", nil,
			[]string{agentRun("r1", "refiner", 2, false)},
			[]string{"**Budget:** none, this ticket has no budget."}, []string{"% used"}},
		{"over the budget (AC-27, EC-3)", budgetOf(5),
			[]string{agentRun("r1", "implementer", 6, false)},
			[]string{"**Budget:** $5.00, 120% used."}, nil},
		{"each agent's runs and cost (AC-4)", nil,
			[]string{agentRun("r1", "refiner", 1, false), agentRun("r2", "refiner", 2, false), agentRun("r3", "implementer", 0.5, false)},
			[]string{"| implementer | 1 | $0.50 |", "| refiner | 2 | $3.00 |", "**This ticket:** $3.50 in 3 runs"}, nil},
		{"the failed runs (AC-5)", nil,
			[]string{agentRun("r1", "implementer", 1, false), agentRun("r2", "implementer", 1, true), agentRun("r3", "reviewer", 1, false)},
			[]string{"in 3 runs, 1 failed."}, nil},
		{"a refusal is no run (AC-26)", nil,
			[]string{
				"💸 **Ticket budget reached**: agents have spent about $6.00 on this ticket and its pull requests, and its budget is $5.00, so the `implementer` agent did not start.\n\n" + runTag("implementer", 3, 1),
				"report\n\n" + usage.Format(usage.Record{Version: usage.Version, RunID: "r2", Agent: "implementer", Outcome: usage.Failed, Cause: usage.CauseTurnLimit, Usage: usage.Usage{CostUSD: 1}}),
			},
			[]string{"**This ticket:** $1.00 in 1 run, 1 failed.", "| implementer | 1 | $1.00 |"}, nil}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc, f, _ := costSetup(t)
			svc.States.Project.TicketBudgetUSD = tt.budget
			for _, r := range tt.runs {
				mem.AddComment(4, "ai-bot", r)
			}
			svc.RefreshCost(ctx, 4)
			sec := sectionOf(t, mem, 4)
			// AC-1: between its markers, collapsed.
			if !strings.HasPrefix(sec, nextactions.CostBegin+"\n<details><summary>Cost so far: ") || !strings.HasSuffix(sec, "</details>\n"+nextactions.CostEnd) {
				t.Fatalf("no collapsed section:\n%s", rawBody(t, mem, 4))
			}
			for _, w := range tt.want {
				if !strings.Contains(sec, w) {
					t.Errorf("the section misses %q:\n%s", w, sec)
				}
			}
			for _, a := range tt.absent {
				if strings.Contains(sec, a) {
					t.Errorf("the section holds %q:\n%s", a, sec)
				}
			}
			// AC-20: current figures are not written again.
			before := f.writes()
			svc.RefreshCost(ctx, 4)
			if f.writes() != before {
				t.Errorf("a refresh with the same figures wrote the description")
			}
		})
	}
}

// TestCostSectionCountsAsTheBudgetCheck: the own spend is ticketSpend, to the cent (AC-2, AC-23,
// AC-34, AC-37).
func TestCostSectionCountsAsTheBudgetCheck(t *testing.T) {
	ctx := context.Background()
	mem, svc, _, _ := costSetup(t)
	mem.AddComment(4, "ai-bot", agentRun("r1", "implementer", 1, false))
	mem.AddComment(4, "dev", agentRun("forged", "implementer", 7, false)) // a person's: not counted
	open := openPull(t, mem, "ai/4-x", "")
	mem.AddComment(open, "ai-bot", agentRun("r2", "assistant", 0.755, false))
	mem.AddReview(open, "ai-bot", forge.ReviewComment, agentRun("r1", "implementer", 1, false)) // the same run: once
	first := mem.AddLineComment(open, forge.LineComment{Author: "dev", Body: "/ai ask why?", Path: "a.go", Line: 3})
	mem.AddLineComment(open, forge.LineComment{Author: "ai-bot", Body: agentRun("r3", "assistant", 0.5, false), Path: "a.go", Line: 3, ThreadID: first.ID})
	merged := openPull(t, mem, "ai/4-y", "")
	mem.AddComment(merged, "ai-bot", agentRun("r4", "reviewer", 0.25, false))
	closePull(mem, merged, true)
	dropped := openPull(t, mem, "ai/4-z", "")
	mem.AddComment(dropped, "ai-bot", agentRun("r5", "reviewer", 9, false))
	closePull(mem, dropped, false)

	svc.RefreshCost(ctx, 4)
	comments, err := mem.ListComments(ctx, 4)
	if err != nil {
		t.Fatal(err)
	}
	spent, err := svc.ticketSpend(ctx, 4, comments)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("**This ticket:** $%.2f in 4 runs", spent)
	if sec := sectionOf(t, mem, 4); !strings.Contains(sec, want) || spent < 2.50 || spent > 2.51 {
		t.Errorf("ticketSpend %v; the section misses %q:\n%s", spent, want, sec)
	}
}

// splitTree is ticket #4 split into #8 (open) and #9 (closed), #9 split in turn into #10:
// #4 spent $1, #8 $2 through its pull request and one run of #4 reported again, #9 $1 and #10 $2.
func splitTree(t *testing.T, mem *forge.Memory) {
	t.Helper()
	mem.AddComment(4, "ai-bot", agentRun("p4", "refiner", 1, false))
	mem.AddComment(4, "ai-bot", splitMessage)
	for _, n := range []int64{8, 9, 10} {
		mem.AddIssue(n, n != 9)
		mem.SetTitle(n, fmt.Sprintf("part %d", n))
	}
	mem.LinkPart(8, 4)
	mem.LinkPart(9, 4)
	mem.LinkPart(10, 9)
	pr := openPull(t, mem, "ai/8-x", "")
	mem.AddComment(pr, "ai-bot", agentRun("p8", "implementer", 2, false))
	mem.AddComment(8, "ai-bot", agentRun("p4", "refiner", 1, false)) // the parent's run, again
	mem.AddComment(9, "ai-bot", agentRun("p9", "refiner", 1, false))
	mem.AddComment(9, "ai-bot", splitMessage)
	mem.AddComment(10, "ai-bot", agentRun("p10", "implementer", 2, false))
}

func TestCostSectionRollsUpTheParts(t *testing.T) {
	ctx := context.Background()
	mem, svc, f, _ := costSetup(t)
	splitTree(t, mem)

	svc.RefreshCost(ctx, 10) // a run on the part of a part (AC-11)

	top := sectionOf(t, mem, 4)
	for _, w := range []string{
		"**This ticket:** $1.00 in 1 run",
		"- #8 part 8: $3.00",               // its own run and the parent's, each once (AC-6)
		"- #9 part 9: $3.00",               // closed, with its own part (AC-6, AC-8, EC-11)
		"**Total with the parts:** $6.00.", // the parent's run counts once (AC-7, EC-14)
		"Cost so far: $6.00 with its parts",
	} {
		if !strings.Contains(top, w) {
			t.Errorf("#4's section misses %q:\n%s", w, top)
		}
	}
	if mid := sectionOf(t, mem, 9); !strings.Contains(mid, "- #10 part 10: $2.00") || !strings.Contains(mid, "**Total with the parts:** $3.00.") {
		t.Errorf("#9's section:\n%s", mid)
	}
	if low := sectionOf(t, mem, 10); !strings.Contains(low, "**This ticket:** $2.00") || strings.Contains(low, "Parts") {
		t.Errorf("#10's section:\n%s", low)
	}
	// AC-22, AC-45, AC-43: one listing of the pull requests, one read of each issue and pull request,
	// and the parts listed only for the split tickets.
	for key, want := range map[string]int{
		"open": 1, "merged": 1,
		"comments #4": 1, "comments #8": 1, "comments #9": 1, "comments #10": 1,
		"parts #4": 1, "parts #9": 1, "parts #8": 0, "parts #10": 0,
	} {
		if got := f.calls[key]; got != want {
			t.Errorf("%s: %d calls, want %d", key, got, want)
		}
	}
	for key, got := range f.calls {
		if strings.HasPrefix(key, "reviews ") && got != 1 {
			t.Errorf("%s: %d calls, want 1", key, got)
		}
	}
	if f.calls["write #4"] != 1 || f.calls["write #9"] != 1 || f.calls["write #10"] != 1 {
		t.Errorf("writes: %v", f.calls)
	}
}

// TestAStaleSectionIsCorrectedAtTheNextRefresh: two parts refresh their parent, and the write of an
// older computation wins; the parent's next refresh shows both runs (AC-38, EC-15).
func TestAStaleSectionIsCorrectedAtTheNextRefresh(t *testing.T) {
	ctx := context.Background()
	mem, svc, _, _ := costSetup(t)
	mem.AddComment(4, "ai-bot", splitMessage)
	for _, n := range []int64{8, 9} {
		mem.AddIssue(n, true)
		mem.LinkPart(n, 4)
	}
	mem.AddComment(8, "ai-bot", agentRun("r8", "implementer", 1, false))
	svc.RefreshCost(ctx, 8)
	stale := sectionOf(t, mem, 4)
	mem.AddComment(9, "ai-bot", agentRun("r9", "implementer", 2, false))
	svc.RefreshCost(ctx, 9)
	// #8's job computed before #9's run and wrote last.
	body, err := nextactions.ApplyCost(rawBody(t, mem, 4), stale)
	if err != nil {
		t.Fatal(err)
	}
	if err := mem.EditIssueBody(ctx, 4, body); err != nil {
		t.Fatal(err)
	}
	svc.RefreshCost(ctx, 8)
	if sec := sectionOf(t, mem, 4); !strings.Contains(sec, "**Total with the parts:** $3.00.") {
		t.Errorf("the parent's section:\n%s", sec)
	}
}

func TestCostSectionChainEnds(t *testing.T) {
	tests := []struct {
		name    string
		prepare func(t *testing.T, mem *forge.Memory)
		want    map[int64]string // what each section holds, "" for none
	}{
		{"part links that form a cycle (AC-36, AC-50, EC-13)", func(_ *testing.T, mem *forge.Memory) {
			mem.AddIssue(8, true)
			mem.LinkPart(8, 4)
			mem.LinkPart(4, 8)
			mem.AddComment(4, "ai-bot", splitMessage)
			mem.AddComment(8, "ai-bot", splitMessage)
			mem.AddComment(4, "ai-bot", agentRun("c4", "refiner", 1, false))
			mem.AddComment(8, "ai-bot", agentRun("c8", "refiner", 2, false))
		}, map[int64]string{4: "**Total with the parts:** $3.00.", 8: "**Total with the parts:** $3.00."}},
		{"a parent that is not found (AC-35, AC-49, EC-12)", func(_ *testing.T, mem *forge.Memory) {
			mem.AddIssue(8, true)
			mem.LinkPart(8, 99)
			mem.AddComment(8, "ai-bot", agentRun("c8", "refiner", 2, false))
		}, map[int64]string{8: "**This ticket:** $2.00"}},
		{"an ignored parent (EC-12)", func(t *testing.T, mem *forge.Memory) {
			mem.AddIssue(8, true)
			mem.LinkPart(8, 4)
			mem.AddComment(4, "ai-bot", splitMessage)
			mem.AddComment(8, "ai-bot", agentRun("c8", "refiner", 2, false))
			ignore(t, mem, 4)
		}, map[int64]string{8: "**This ticket:** $2.00", 4: ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc, _, _ := costSetup(t)
			tt.prepare(t, mem)
			svc.RefreshCost(context.Background(), 8)
			for n, want := range tt.want {
				sec := sectionOf(t, mem, n)
				if (want == "") != (sec == "") || !strings.Contains(sec, want) {
					t.Errorf("#%d: want %q in:\n%s", n, want, sec)
				}
			}
		})
	}
}

func TestCostSectionIsNotWritten(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		prepare func(t *testing.T, mem *forge.Memory, f *costForge) int64 // returns what the run was on
		log     string
	}{
		{"no run yet (AC-25, EC-1)", func(*testing.T, *forge.Memory, *costForge) int64 { return 4 }, ""},
		{"an ignored ticket (AC-21)", func(t *testing.T, mem *forge.Memory, _ *costForge) int64 {
			mem.AddComment(4, "ai-bot", agentRun("r1", "refiner", 1, false))
			ignore(t, mem, 4)
			return 4
		}, ""},
		{"two begin markers (AC-28, AC-47)", func(t *testing.T, mem *forge.Memory, _ *costForge) int64 {
			mem.AddComment(4, "ai-bot", agentRun("r1", "refiner", 1, false))
			if err := mem.EditIssueBody(ctx, 4, "Text.\n"+nextactions.CostBegin+"\n"+nextactions.CostBegin+"\n"+nextactions.CostEnd); err != nil {
				t.Fatal(err)
			}
			return 4
		}, `level=WARN msg="the description has unbalanced or repeated cost-section markers; fix them by hand" issue=4`},
		{"a pull request's reviews cannot be read (AC-32, EC-8)", func(t *testing.T, mem *forge.Memory, f *costForge) int64 {
			mem.AddComment(4, "ai-bot", agentRun("r1", "refiner", 1, false))
			f.failReviews = openPull(t, mem, "ai/4-x", "")
			return 4
		}, `level=ERROR msg="cannot refresh the cost section" issue=4 error=`},
		{"a pull request linked to no ticket (AC-33, EC-9)", func(t *testing.T, mem *forge.Memory, _ *costForge) int64 {
			pr := openPull(t, mem, "feature/x", "")
			mem.AddComment(pr, "ai-bot", agentRun("r1", "assistant", 1, false))
			return pr
		}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc, f, logs := costSetup(t)
			on := tt.prepare(t, mem, f)
			before := rawBody(t, mem, 4)
			svc.RefreshCost(ctx, on)
			if f.writes() != 0 || rawBody(t, mem, 4) != before {
				t.Errorf("the description was written: %v\n%s", f.calls, rawBody(t, mem, 4))
			}
			if !strings.Contains(logs.String(), tt.log) {
				t.Errorf("the log misses %q:\n%s", tt.log, logs.String())
			}
		})
	}
}

// TestARunOnAMergedPullRequestRefreshesItsClosedTicket: AC-41, EC-18.
func TestARunOnAMergedPullRequestRefreshesItsClosedTicket(t *testing.T) {
	ctx := context.Background()
	mem, svc, _, _ := costSetup(t)
	mem.SetOpen(4, false)
	pr := openPull(t, mem, "ai/4-x", "")
	closePull(mem, pr, true)
	posted := agentRun("r1", "assistant", 0.5, false)
	mem.AddComment(pr, "ai-bot", posted)

	svc.afterReport(ctx, pr, posted)
	if sec := sectionOf(t, mem, 4); !strings.Contains(sec, "| assistant | 1 | $0.50 |") {
		t.Errorf("the closed ticket's section:\n%s", sec)
	}
}

// TestALineAskRefreshesItsTicketsSection: an `/ai ask` answered on a line of a pull request, or the
// failure posted in its place, is counted in the linked ticket's section (AC-10, FR-8).
func TestALineAskRefreshesItsTicketsSection(t *testing.T) {
	tests := []struct {
		name    string
		threads bool
		err     error
		want    string
	}{
		{"answered in the thread", true, nil, "in 1 run, none failed."},
		{"answered in the conversation", false, nil, "in 1 run, none failed."},
		{"the answer failed", true, errors.New("boom"), "in 1 run, 1 failed."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &fakeRunner{res: agent.Result{Text: "Because b is new.", CostUSD: 0.3}, err: tt.err}
			mem, svc, pr := linePull(t, runner, tt.threads)
			svc.States = &StateRunner{Catalog: featureV2(t)}
			addLine(mem, pr, "dev", "/ai ask why b?")

			if n := handle(t, svc, pr); n != 1 {
				t.Fatalf("answered %d, want 1", n)
			}
			sec := sectionOf(t, mem, 7)
			if !strings.Contains(sec, "| assistant | 1 | $0.30 |") || !strings.Contains(sec, tt.want) {
				t.Errorf("the ticket's section does not count the answer's run:\n%s", rawBody(t, mem, 7))
			}
		})
	}
}

// TestABudgetRaisedOnAPullRequestIsReadOnce: a budget record that names a linked pull request is
// checked against that pull request's comments read for the spend, not read again (NFR-1).
func TestABudgetRaisedOnAPullRequestIsReadOnce(t *testing.T) {
	ctx := context.Background()
	mem, svc, f, _ := costSetup(t)
	pr := openPull(t, mem, "ai/4-x", "")
	mem.AddComment(pr, "dev", "/ai retry --budget 8")
	comments, err := mem.ListComments(ctx, pr)
	if err != nil {
		t.Fatal(err)
	}
	cmd := comments[len(comments)-1].ID
	mem.AddComment(4, "ai-bot", fmt.Sprintf("report\n\n<!-- ai-harness:budget usd=8.00 cmd=%d on=%d -->", cmd, pr))
	mem.AddComment(pr, "ai-bot", agentRun("r1", "implementer", 2, false))

	svc.RefreshCost(ctx, pr)
	if sec := sectionOf(t, mem, 4); !strings.Contains(sec, "**Budget:** $8.00, 25% used.") {
		t.Errorf("the section misses the raised budget:\n%s", rawBody(t, mem, 4))
	}
	if got := f.calls[fmt.Sprintf("comments #%d", pr)]; got != 1 {
		t.Errorf("the pull request's comments were read %d times, want 1", got)
	}
}

// TestAStateRunRefreshesTheCostSection: the report of a state run is followed by the section, and a
// failed write changes nothing for the run (AC-1, AC-24, AC-46).
func TestAStateRunRefreshesTheCostSection(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("write fails: %t", fail), func(t *testing.T) {
			ctx := context.Background()
			mem, svc, f, logs := costSetup(t)
			svc.Runner = &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: add a Makefile (#4)\n\nAdds targets.", CostUSD: 0.42}}}
			svc.States.Work = &fakeWork{changed: [][]string{{"Makefile"}}}
			if fail {
				f.failWrite = errors.New("HTTP 500")
			}
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			is, _ := mem.GetIssue(ctx, 4)
			if !is.HasLabel("status/in-review") || is.HasLabel("ai/failed") || !strings.Contains(lastComment(mem, 4), "✅") {
				t.Fatalf("labels %v, report %q", is.Labels, lastComment(mem, 4))
			}
			sec := sectionOf(t, mem, 4)
			if fail {
				want := `level=ERROR msg="cannot update the cost section" issue=4 error=`
				if sec != "" || !strings.Contains(logs.String(), want) {
					t.Errorf("section %q; the log misses %q:\n%s", sec, want, logs.String())
				}
				return
			}
			if !strings.Contains(sec, "| implementer | 1 | $0.42 |") {
				t.Errorf("the section counts the run:\n%s", rawBody(t, mem, 4))
			}
			if !strings.Contains(logs.String(), `msg="cost section updated" issue=4`) {
				t.Errorf("the write is not logged:\n%s", logs.String())
			}
		})
	}
}

// TestABudgetRefusalWritesNoSection: no run is reported, so no section is written (AC-40, EC-17).
func TestABudgetRefusalWritesNoSection(t *testing.T) {
	ctx := context.Background()
	mem, svc, f, _ := costSetup(t)
	svc.States.Project.TicketBudgetUSD = budgetOf(5)
	mem.AddComment(4, "ai-bot", agentRun("r1", "implementer", 6, false))
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran || !strings.Contains(lastComment(mem, 4), "Ticket budget reached") {
		t.Fatalf("RunState = %t, %v: %q", ran, err, lastComment(mem, 4))
	}
	if f.writes() != 0 {
		t.Errorf("a refused start wrote the section:\n%s", rawBody(t, mem, 4))
	}
}

// TestASplitTicketThatClosesRefreshesItsSection: AC-12, FR-10.
func TestASplitTicketThatClosesRefreshesItsSection(t *testing.T) {
	ctx := context.Background()
	mem, pd := splitFixture(t)
	svc := &Service{T: mem, Bot: "ai-bot", States: &StateRunner{Catalog: pd.Catalog}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	pd.Cost = svc.RefreshCost
	mem.AddComment(5, "ai-bot", agentRun("r5", "architect", 1, false))
	mem.AddComment(5, "ai-bot", splitMessageText+":\n\n- #6 part 6")
	addPart(t, mem, 6, 5, false)
	mem.AddComment(6, "ai-bot", agentRun("r6", "implementer", 2, false))

	if err := pd.AfterClose(ctx, 6); err != nil {
		t.Fatal(err)
	}
	if open, _ := state(t, mem, 5); open {
		t.Fatal("the split ticket is still open")
	}
	if sec := sectionOf(t, mem, 5); !strings.Contains(sec, "- #6 part 6: $2.00") || !strings.Contains(sec, "**Total with the parts:** $3.00.") {
		t.Errorf("the section of the closed ticket:\n%s", rawBody(t, mem, 5))
	}
}

// withCost puts a cost section and the next-actions block into a description, as the engine keeps them.
func withCost(t *testing.T, body string) string {
	t.Helper()
	out, err := nextactions.Apply(body, nextactions.Build(nextactions.Ticket{}))
	if err != nil {
		t.Fatal(err)
	}
	if out, err = nextactions.ApplyCost(out, costSection(costFigures{own: &spend{total: 9, count: 1}})); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestTheRefinerKeepsTheCostSectionOutOfTheOriginal: on a ticket not refined yet, whose description
// holds a section, the refined ticket holds one section, above the block, and the original request
// holds none; the section counts the refiner's run (AC-15, AC-39, AC-42, AC-51, AC-52).
func TestTheRefinerKeepsTheCostSectionOutOfTheOriginal(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "SUMMARY: Done.\n\nTICKET:\n" + ticket("v1"), CostUSD: 0.5}}}
	mem, svc := nextSetup(t, runner)
	mem.AddComment(5, "ai-bot", agentRun("earlier", "assistant", 1, false))
	if err := mem.EditIssueBody(ctx, 5, withCost(t, originalRequest)); err != nil {
		t.Fatal(err)
	}
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("refiner: %t %v", ran, err)
	}
	raw := rawBody(t, mem, 5)
	if _, original := splitBody(raw); original != originalRequest {
		t.Errorf("original request = %q", original)
	}
	start, end := strings.Index(raw, originalBegin), strings.Index(raw, originalEnd)
	if strings.Count(raw, nextactions.CostBegin) != 1 || strings.Contains(raw[start:end], nextactions.CostBegin) {
		t.Errorf("one section, outside the original request:\n%s", raw)
	}
	if !strings.Contains(raw, nextactions.CostEnd+"\n\n"+nextactions.Begin) {
		t.Errorf("the section is directly above the block:\n%s", raw)
	}
	if sec := sectionOf(t, mem, 5); !strings.Contains(sec, "**This ticket:** $1.50 in 2 runs") {
		t.Errorf("the section counts the refiner's run:\n%s", sec)
	}
}

// TestTheArchitectKeepsTheCostSection: AC-16.
func TestTheArchitectKeepsTheCostSection(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "SUMMARY: Designed.\n\nDESIGN:\n" + designDoc("v1", noOptions, oneDecision, allCovered)}}}
	mem, svc := designSetup(t, runner, "status/architecture")
	if err := mem.EditIssueBody(ctx, 5, withCost(t, rawBody(t, mem, 5))); err != nil {
		t.Fatal(err)
	}
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("architect: %t %v", ran, err)
	}
	if raw := rawBody(t, mem, 5); strings.Count(raw, nextactions.CostBegin) != 1 || !strings.Contains(raw, designBegin) {
		t.Errorf("the design and one section:\n%s", raw)
	}
}

// TestASplitNeverCopiesTheCostSection: AC-18.
func TestASplitNeverCopiesTheCostSection(t *testing.T) {
	mem, svc := nextSetup(t, &scriptRunner{})
	if err := mem.EditIssueBody(context.Background(), 5, withCost(t, splitBody2())); err != nil {
		t.Fatal(err)
	}
	command(t, mem, svc, "/ai approve")
	got := parts(t, mem)
	if len(got) != 2 {
		t.Fatalf("parts: %d", len(got))
	}
	for title, part := range got {
		if strings.Contains(part.Body, nextactions.CostBegin) || strings.Contains(part.Body, "Cost so far") {
			t.Errorf("part %q holds the parent's section:\n%s", title, part.Body)
		}
	}
}

// TestEditDetectionIgnoresTheCostSection: AC-19.
func TestEditDetectionIgnoresTheCostSection(t *testing.T) {
	ctx := context.Background()
	mem, svc := nextSetup(t, &scriptRunner{})
	written := refinedBody(refinement{Ticket: ticket("v1")}, originalRequest)
	if err := mem.EditIssueBody(ctx, 5, withCost(t, written)); err != nil {
		t.Fatal(err)
	}
	r := &stateRun{s: svc, is: forge.Issue{Number: 5}}
	if _, edited, err := r.editedSince(ctx, written); err != nil || edited {
		t.Errorf("editedSince = %t, %v; want no edit", edited, err)
	}
}
