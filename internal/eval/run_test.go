package eval

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// fakeScorer gives one original per listed run, at cost[ticket], and scores 1/1 on success.
type fakeScorer struct {
	cost     map[int64]float64
	skip     map[int64]string
	failRead map[int64]bool
	checkout CheckoutSpec
}

func (fakeScorer) Agent() string { return AgentReviewer }

func (f fakeScorer) Originals(_ context.Context, _ Source, t Ticket) ([]Original, map[string]int, error) {
	if f.failRead[t.ID] {
		return nil, nil, errors.New("list reviews: forge down")
	}
	var out []Original
	for _, r := range t.Runs {
		c, known := f.cost[t.ID]
		out = append(out, Original{Ticket: t.ID, Round: r.Round, Designed: t.Designed, HasDesign: t.Designed,
			CostUSD: c, CostKnown: known, Skip: f.skip[t.ID], Checkout: f.checkout, Spec: dispatch.ReplaySpec{Ticket: t.ID, Agent: AgentReviewer, Round: r.Round}})
	}
	return out, map[string]int{CountFailedOriginals: 1}, nil
}

func (fakeScorer) Score(_ context.Context, _ Original, a Attempt) Score {
	if a.Err != nil {
		return Score{Den: 1}
	}
	return Score{Num: 1, Den: 1}
}

type fakeRunner struct {
	calls   int
	results []agent.Result
	errs    []error
	onCall  func(n int, req agent.Request)
}

func (r *fakeRunner) Run(_ context.Context, req agent.Request) (agent.Result, error) {
	r.calls++
	if r.onCall != nil {
		r.onCall(r.calls, req)
	}
	i := r.calls - 1
	var res agent.Result
	var err error
	if i < len(r.results) {
		res = r.results[i]
	}
	if i < len(r.errs) {
		err = r.errs[i]
	}
	return res, err
}

// textScorer is fakeScorer, recording the reply text of each attempt it scores.
type textScorer struct {
	fakeScorer
	texts *[]string
}

func (s textScorer) Score(ctx context.Context, o Original, a Attempt) Score {
	*s.texts = append(*s.texts, a.Result.Text)
	return s.fakeScorer.Score(ctx, o, a)
}

// AC-17, FR-12: a candidate's problem lines are taken out before it is scored, so the scorer sees the
// same reply as without them.
func TestTheCandidatesProblemLinesAreNotScored(t *testing.T) {
	reply := "Looks right.\n\nVERDICT: approve"
	var texts []string
	for _, text := range []string{"PROBLEM: go version is refused\n" + reply, reply} {
		mem, set := setup(t)
		var dirs []string
		r := &fakeRunner{results: []agent.Result{{Text: text, CostUSD: 1}}}
		o := options(mem, set, textScorer{fakeScorer{cost: map[int64]float64{1: 1}}, &texts}, r, &dirs)
		o.Tickets = []int64{1}
		if _, err := Evaluate(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		gone(t, dirs)
	}
	if len(texts) != 2 || texts[0] != reply || texts[1] != reply {
		t.Errorf("scored texts = %q, want the reply without its problem line twice", texts)
	}
}

// setup is a memory forge with closed tickets 1, 2 and 3 in the set, and an open ticket 4.
func setup(t *testing.T) (*forge.Memory, Set) {
	t.Helper()
	ctx := context.Background()
	mem := forge.NewMemory(nil)
	for i := 1; i <= 4; i++ {
		is, err := mem.CreateIssue(ctx, "t", "body", nil)
		if err != nil {
			t.Fatal(err)
		}
		if i < 4 {
			if err := mem.CloseIssue(ctx, is.Number); err != nil {
				t.Fatal(err)
			}
		}
	}
	set := Set{Version: 1}
	for i := int64(1); i <= 4; i++ {
		set.Tickets = append(set.Tickets, Ticket{ID: i, Designed: i == 2, Runs: []Run{{Agent: AgentReviewer, Round: 1}}})
	}
	set.Tickets = append(set.Tickets, Ticket{ID: 9, Runs: []Run{{Agent: AgentRefiner, Round: 1}}})
	return mem, set
}

// options are the options of a test eval, with scratch directories it tracks.
func options(mem *forge.Memory, set Set, sc Scorer, r agent.Runner, dirs *[]string) Options {
	return Options{
		Forge: mem, Service: &dispatch.Service{States: &dispatch.StateRunner{}}, Runner: r, Scorer: sc, Set: set,
		Tickets: []int64{1, 2, 3},
		Prepare: func(_ context.Context, spec CheckoutSpec) (Scratch, func() error, error) {
			if spec.Pull == 404 {
				return Scratch{}, nil, errors.New("fetch refs/pull/404/head: commit not found")
			}
			dir, err := os.MkdirTemp("", "eval-test-*")
			if err != nil {
				return Scratch{}, nil, err
			}
			*dirs = append(*dirs, dir)
			return Scratch{Dir: dir}, func() error { return os.RemoveAll(dir) }, nil
		},
		Replay: func(_ context.Context, svc *dispatch.Service, spec dispatch.ReplaySpec) (dispatch.Replay, error) {
			if _, err := svc.T.Comment(context.Background(), spec.Ticket, "x"); !errors.Is(err, ErrReadOnly) {
				return dispatch.Replay{}, errors.New("the replay's forge is not read-only")
			}
			return dispatch.Replay{Request: agent.Request{Agent: agent.Agent{Name: "reviewer", Model: "claude-a"}, Dir: svc.Dir}, CurrentText: true}, nil
		},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func gone(t *testing.T, dirs []string) {
	t.Helper()
	for _, d := range dirs {
		if _, err := os.Stat(d); !os.IsNotExist(err) {
			t.Errorf("scratch directory %s remains", d)
		}
	}
}

// AC-15, AC-25, NFR-3: three runs estimated at $1 and a $2.5 ceiling; the first reports no cost (a
// timeout) and counts its estimate; the third is not run.
func TestGuardStopsBeforeTheCeiling(t *testing.T) {
	cases := []struct {
		name   string
		first  agent.Result
		err    error
		flag   string
		outcom string
	}{
		{"costs reported", agent.Result{CostUSD: 1, Turns: 3}, nil, "", OutcomeOK},
		{"a timeout with no cost", agent.Result{}, errors.New("agent timed out"), FlagEstimateCount, OutcomeFailed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mem, set := setup(t)
			var dirs []string
			r := &fakeRunner{results: []agent.Result{c.first, {CostUSD: 1, Turns: 2}}, errs: []error{c.err}}
			o := options(mem, set, fakeScorer{cost: map[int64]float64{1: 1, 2: 1, 3: 1}}, r, &dirs)
			o.MaxUSD = 2.5
			rep, err := Evaluate(context.Background(), o)
			if err != nil {
				t.Fatal(err)
			}
			if r.calls != 2 {
				t.Errorf("runner calls = %d, want 2", r.calls)
			}
			got := []string{rep.Runs[0].Outcome, rep.Runs[1].Outcome, rep.Runs[2].Outcome}
			if got[0] != c.outcom || got[1] != OutcomeOK || got[2] != OutcomeNotRun {
				t.Errorf("outcomes = %v", got)
			}
			if rep.Spent != 2 {
				t.Errorf("spent = %v, want 2", rep.Spent)
			}
			if c.flag != "" && !strings.Contains(strings.Join(rep.Runs[0].Flags, ","), c.flag) {
				t.Errorf("flags = %v", rep.Runs[0].Flags)
			}
			// AC-11: the failed run is in the totals, with its cost.
			if tot := rep.Totals(); tot.All.Runs != 2 || tot.All.CandidateUSD != 2 {
				t.Errorf("totals = %+v", tot.All)
			}
			gone(t, dirs)
		})
	}
}

// AC-9: an open ticket, a ticket not in the set and one with no reviewer run are refused, with three
// reasons, before any run.
func TestEvaluateRefusesBeforeAnyRun(t *testing.T) {
	mem, set := setup(t)
	var dirs []string
	r := &fakeRunner{}
	o := options(mem, set, fakeScorer{}, r, &dirs)
	o.Tickets = []int64{4, 7, 9}
	_, err := Evaluate(context.Background(), o)
	var ref *RefusalError
	if !errors.As(err, &ref) || len(ref.Reasons) != 3 {
		t.Fatalf("err = %v", err)
	}
	for _, w := range []string{"#4 is open", "#7 is not in the set", "#9 has no reviewer run"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("err = %v, want %q", err, w)
		}
	}
	if r.calls != 0 {
		t.Errorf("runner calls = %d", r.calls)
	}
}

// AC-3, AC-6, AC-23, AC-24, NFR-2, NFR-5: a successful, a failed, a skipped run (commit not found) and a
// ticket whose history cannot be read; the others run, the forge is unchanged, and each run is logged.
func TestEvaluateSkipsAndFailsWithoutStopping(t *testing.T) {
	mem, set := setup(t)
	set.Tickets = append(set.Tickets, Ticket{ID: 5, Runs: []Run{{Agent: AgentReviewer, Round: 1}}})
	if _, err := mem.CreateIssue(context.Background(), "t", "b", nil); err != nil {
		t.Fatal(err)
	}
	if err := mem.CloseIssue(context.Background(), 5); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, mem)
	var dirs []string
	r := &fakeRunner{results: []agent.Result{{CostUSD: 1, Turns: 1}, {CostUSD: 0.5, Turns: 9}}, errs: []error{nil, errors.New("max turns reached")}}
	sc := fakeScorer{cost: map[int64]float64{1: 1, 2: 1, 3: 1}, failRead: map[int64]bool{5: true}}
	var logs bytes.Buffer
	o := options(mem, set, sc, r, &dirs)
	o.Tickets = []int64{1, 2, 3, 5}
	o.Log = slog.New(slog.NewTextHandler(&logs, nil))
	prep := o.Prepare
	o.Prepare = func(ctx context.Context, spec CheckoutSpec) (Scratch, func() error, error) {
		if len(dirs) == 2 {
			spec.Pull = 404
		}
		return prep(ctx, spec)
	}
	rep, err := Evaluate(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int64]string{1: OutcomeOK, 2: OutcomeFailed, 3: OutcomeSkipped, 5: OutcomeSkipped}
	for _, l := range rep.Runs {
		if l.Outcome != want[l.Ticket] {
			t.Errorf("#%d: %s (%s), want %s", l.Ticket, l.Outcome, l.Reason, want[l.Ticket])
		}
	}
	if snapshot(t, mem) != before {
		t.Error("the eval changed the forge")
	}
	// AC-23: each run has a start record, then an end or a skip record; the failed and the skipped ones
	// carry the error.
	out := logs.String()
	for _, issue := range []string{"1", "2", "3", "5"} {
		if !strings.Contains(out, `msg="eval run started" issue=`+issue+` agent=reviewer round=1`) {
			t.Errorf("no start record for #%s:\n%s", issue, out)
		}
	}
	for _, w := range []string{
		`msg="eval run ended" issue=1 agent=reviewer round=1 model=claude-a effort="" outcome=ok cost_usd=1 turns=1` + "\n",
		`msg="eval run ended" issue=2 agent=reviewer round=1 model=claude-a effort="" outcome=failed cost_usd=0.5 turns=9 error="max turns reached"`,
		`msg="eval run skipped" issue=3 agent=reviewer round=1 error="fetch refs/pull/404/head: commit not found"`,
		`msg="eval run skipped" issue=5 agent=reviewer round=1 error="list reviews: forge down"`,
	} {
		if !strings.Contains(out, w) {
			t.Errorf("log misses %q:\n%s", w, out)
		}
	}
	md := rep.Markdown()
	if strings.Count(md, "read as they are now") != 1 || strings.Count(md, "checks were run again") != 1 {
		t.Errorf("each note must be given once (AC-8):\n%s", md)
	}
	gone(t, dirs)
}

// AC-14: a dry run lists the estimates, substitutes the highest known cost for a run without one, and
// calls no runner. It prepares each run's checkout and leaves none (#623 FR-5).
func TestDryRunCallsNoRunner(t *testing.T) {
	mem, set := setup(t)
	var dirs []string
	r := &fakeRunner{}
	o := options(mem, set, fakeScorer{cost: map[int64]float64{1: 1, 2: 3}}, r, &dirs)
	o.DryRun = true
	rep, err := Evaluate(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if r.calls != 0 || len(dirs) != 3 {
		t.Errorf("runner calls = %d, scratch dirs = %d, want 0 and 3", r.calls, len(dirs))
	}
	gone(t, dirs)
	last := rep.Runs[2]
	if last.Estimate != 3 || !strings.Contains(strings.Join(last.Flags, ","), FlagSubstituted) {
		t.Errorf("substituted run = %+v", last)
	}
	if tot := rep.Totals(); tot.All.EstimateUSD != 7 {
		t.Errorf("estimate total = %v, want 7", tot.All.EstimateUSD)
	}
}

// AC-19: an interruption during the second run removes every scratch directory, and the report holds
// the first run.
func TestInterruptionKeepsTheRunsDone(t *testing.T) {
	mem, set := setup(t)
	var dirs []string
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &fakeRunner{results: []agent.Result{{CostUSD: 1, Turns: 1}}, onCall: func(n int, _ agent.Request) {
		if n == 2 {
			cancel()
		}
	}}
	r.errs = []error{nil, context.Canceled}
	rep, err := Evaluate(ctx, options(mem, set, fakeScorer{cost: map[int64]float64{1: 1, 2: 1, 3: 1}}, r, &dirs))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if rep.Runs[0].Outcome != OutcomeOK || rep.Runs[1].Outcome != OutcomeInterrupted || rep.Runs[2].Outcome != OutcomeNotRun {
		t.Errorf("runs = %+v", rep.Runs)
	}
	gone(t, dirs)
}

// AC-2: designed and undesigned tickets are totalled apart, in Markdown and JSON, and a ticket the set
// marks wrongly is flagged.
func TestReportGroupsAndMismatch(t *testing.T) {
	rep := Report{Agent: AgentReviewer, Counts: map[string]int{CountFailedOriginals: 2}, Runs: []RunLine{
		{Ticket: 1, Round: 1, Designed: true, Outcome: OutcomeOK, Score: &Score{Num: 1, Den: 2}, Candidate: Side{CostUSD: 1, CostKnown: true}},
		{Ticket: 2, Round: 1, Outcome: OutcomeOK, Score: &Score{Num: 1, Den: 1}, Flags: []string{FlagDesignMismatch}},
		{Ticket: 3, Round: 1, Outcome: OutcomeOK, Score: &Score{}},
	}}
	tot := rep.Totals()
	if tot.Designed.Display != "1/2" || tot.Undesigned.Display != "1/1" || tot.All.Display != "2/3" {
		t.Errorf("totals = %+v", tot)
	}
	md := rep.Markdown()
	for _, w := range []string{"| Designed | 1 |", "| Undesigned | 2 |", FlagDesignMismatch, "n/a", "At least 2 failed original reviewer run(s)"} {
		if !strings.Contains(md, w) {
			t.Errorf("markdown misses %q:\n%s", w, md)
		}
	}
	var js bytes.Buffer
	if err := rep.Write(&js, FormatJSON); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{`"v": 1`, `"designed": {`, `"undesigned": {`, `"display": "1/2"`, FlagDesignMismatch, `"failed_originals": 2`} {
		if !strings.Contains(js.String(), w) {
			t.Errorf("json misses %q:\n%s", w, js.String())
		}
	}
}

// snapshot is the forge's issues and comments, to tell a change.
func snapshot(t *testing.T, mem *forge.Memory) string {
	t.Helper()
	var b strings.Builder
	ctx := context.Background()
	for n := int64(1); n <= 6; n++ {
		is, err := mem.GetIssue(ctx, n)
		if err != nil {
			continue
		}
		cs, _ := mem.ListComments(ctx, n)
		b.WriteString(is.Body + strings.Join(is.Labels, ",") + time.Duration(len(cs)).String())
	}
	return b.String()
}
