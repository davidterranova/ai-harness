package eval

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

var originalQuestions = []string{
	"**Which separator does the CSV use?**",
	"**Are closed cards exported (FR-2)?**",
	"**Does the file start with a header row?**",
}

func asks(qs ...string) string {
	var b strings.Builder
	b.WriteString("I read the code.\n\nNEEDS_INPUT:\n")
	for i, q := range qs {
		fmt.Fprintf(&b, "%d. %s\n\n   Recommendation: (a).\n\n", i+1, q)
	}
	return b.String()
}

func TestRefinerScore(t *testing.T) {
	cases := []struct {
		name          string
		orig          []string
		reply         string
		err           error
		cand          int
		matched       []int
		num, den      int
		display, cell string
	}{
		{"AC-1: three asked, two asked, one matches", originalQuestions,
			asks("**Does the CSV file start with the header row?**", "**Should the export run nightly?**"), nil, 2, []int{3}, 1, 3, "1/3", "questions 3 → 2, matched 1/3"},
		{"AC-3: the candidate asks none", originalQuestions, "SUMMARY: done\n\nTICKET:\n## Summary", nil, 0, []int{}, 0, 0, "n/a", "questions 3 → 0, matched n/a"},
		{"EC-2: the original asked none", nil, asks("**Which separator?**"), nil, 1, []int{}, 0, 0, "n/a", "questions 0 → 1, matched n/a"},
		{"a cited ID matches whatever the words", originalQuestions, asks("**What of FR-2?**"), nil, 1, []int{2}, 1, 3, "1/3", "questions 3 → 1, matched 1/3"},
		{"one candidate matches one original only", []string{"**Which CSV separator?**", "**Which CSV separator, really?**"},
			asks("**Which CSV separator?**"), nil, 1, []int{1}, 1, 2, "1/2", "questions 2 → 1, matched 1/2"},
		{"a failed run keeps the denominator", originalQuestions, "", errors.New("timed out"), 0, []int{}, 0, 3, "0/3", "questions 3 → 0, matched 0/3"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := Refiner{}.Score(context.Background(), Original{Truth: c.orig}, Attempt{Result: agent.Result{Text: c.reply}, Err: c.err})
			q := s.Questions
			if q == nil || q.Original != len(c.orig) || q.Candidate != c.cand || !slices.Equal(q.Matched, c.matched) || s.Num != c.num || s.Den != c.den {
				t.Fatalf("score = %+v, questions %+v", s, q)
			}
			l := RunLine{Score: &s}
			if got := ratio(s.Num, s.Den); got != c.display {
				t.Errorf("display = %q, want %q", got, c.display)
			}
			if got := l.score(); got != c.cell {
				t.Errorf("cell = %q, want %q", got, c.cell)
			}
		})
	}
}

func TestSameQuestion(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"**Is A-1 right?**", "**Do you agree with A-1?**", true},
		{"**Is A-1 still right?**", "**Is A-2 still right?**", true}, // no shared ID: the words decide, 2 of 4
		{"**Is A-1 right?**", "**Is A-2 right?**", false},            // 1 of 3
		{"**Which separator does the CSV use?**", "**Which CSV separator should we use?**", true},
		{"**Which separator does the CSV use?**", "**Should the export run nightly?**", false},
		{"**Is NFR-1 met?**", "**Is the export fast enough for FR-1?**", false},
		{"**The?**", "**A?**", false}, // only stop words: nothing in common
	}
	for _, c := range cases {
		if got := sameQuestion(c.a, c.b); got != c.want {
			t.Errorf("sameQuestion(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

// refinedTicket is a memory forge with closed ticket 1, refined after its refiner asked
// originalQuestions; the run's comment, made at t0+2h, records $1 and 6 turns. Comments before it
// are the discussion the replay sees.
func refinedTicket(t *testing.T) (*forge.Memory, time.Time) {
	t.Helper()
	ctx := context.Background()
	mem := forge.NewMemory(nil)
	mem.Bot = "ai-bot"
	if _, err := mem.CreateIssue(ctx, "export", "## Summary\nx\n\n<!-- ai-harness:original -->\n<details><summary>Original request</summary>\n\nExport the board.\n\n</details>\n<!-- /ai-harness:original -->\n", nil); err != nil {
		t.Fatal(err)
	}
	if err := mem.CloseIssue(ctx, 1); err != nil {
		t.Fatal(err)
	}
	started := t0.Add(2 * time.Hour)
	record := usage.Format(usage.Record{Version: 1, RunID: "1-c1", Agent: "refiner", Model: "claude-orig", Effort: "high",
		Turns: 6, DurationS: 60, Usage: usage.Usage{CostUSD: 1}, Outcome: usage.OK, End: started.Add(time.Minute)})
	var qs strings.Builder
	for i, q := range originalQuestions {
		fmt.Fprintf(&qs, "%d. %s\n\n", i+1, q)
	}
	mem.AddComment(1, "dev", "Spreadsheets read it.")
	mem.AddComment(1, "ai-bot", "❓ **The `refiner` agent needs an answer before it can continue.**\n\n"+qs.String()+
		"Reply in a comment; the agent resumes with your answer.\n\n"+record+"\n\n<!-- ai-harness:run agent=refiner entry=3 round=1 -->\n<!-- ai-harness:question -->")
	mem.AddComment(1, "dev", "ok")
	mem.SetCreated(1, 0, t0.Add(time.Hour))
	mem.SetCreated(1, 1, started)
	mem.SetCreated(1, 2, t0.Add(3*time.Hour))
	return mem, started
}

// AC-1, FR-1 to FR-4: the refiner's eval replays the first refinement on the history before it, and
// reports 3 and 2 questions and the one match, in Markdown and JSON.
func TestEvaluateRefiner(t *testing.T) {
	mem, started := refinedTicket(t)
	set := Set{Version: 1, Tickets: []Ticket{{ID: 1, Runs: []Run{{Agent: AgentRefiner, Round: 1}}}}}
	var dirs []string
	r := &fakeRunner{results: []agent.Result{{Text: asks("**Does the CSV file start with the header row?**", "**Should the export run nightly?**"), CostUSD: 0.5, Turns: 4}}}
	o := options(mem, set, Refiner{}, r, &dirs)
	o.Service = &dispatch.Service{Bot: "ai-bot", States: &dispatch.StateRunner{}}
	o.Tickets = nil
	var prepared CheckoutSpec
	prepare := o.Prepare
	o.Prepare = func(ctx context.Context, spec CheckoutSpec) (Scratch, func() error, error) {
		prepared = spec
		return prepare(ctx, spec)
	}
	var seen []forge.Comment
	o.Replay = func(ctx context.Context, svc *dispatch.Service, spec dispatch.ReplaySpec) (dispatch.Replay, error) {
		if spec.Agent != AgentRefiner || spec.Round != 1 {
			t.Errorf("spec = %+v", spec)
		}
		cs, err := svc.T.ListComments(ctx, spec.Ticket)
		seen = cs
		return dispatch.Replay{Request: agent.Request{Agent: agent.Agent{Name: "refiner"}}, CurrentText: true}, err
	}
	rep, err := Evaluate(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Runs) != 1 || rep.Runs[0].Outcome != OutcomeOK {
		t.Fatalf("runs = %+v", rep.Runs)
	}
	if len(seen) != 1 || seen[0].Body != "Spreadsheets read it." {
		t.Errorf("the replay saw %d comments, want the one before the run: %+v", len(seen), seen)
	}
	if prepared.Pull != 0 || prepared.Base != "main" || !prepared.Started.Equal(started) {
		t.Errorf("checkout = %+v, want main as at %s", prepared, started)
	}
	l := rep.Runs[0]
	if l.Original.Model != "claude-orig" || l.Original.CostUSD != 1 || l.Original.Turns != 6 || l.Candidate.CostUSD != 0.5 {
		t.Errorf("line = %+v", l)
	}
	md := rep.Markdown()
	for _, w := range []string{"# Eval of the refiner", "| questions 3 → 2, matched 1/3 |", "| Matched questions |", "| All | 1 |",
		"## Questions", "- #1: the original asked 3, the candidate 2; matched:", "  - question 3: **Does the file start with a header row?**"} {
		if !strings.Contains(md, w) {
			t.Errorf("markdown misses %q:\n%s", w, md)
		}
	}
	if strings.Contains(md, "checks were run again") {
		t.Errorf("a refinement runs no check:\n%s", md)
	}
	var js bytes.Buffer
	if err := rep.Write(&js, FormatJSON); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Runs []struct {
			Score struct {
				Display   string        `json:"display"`
				Questions QuestionScore `json:"questions"`
			} `json:"score"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(js.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if q := out.Runs[0].Score.Questions; out.Runs[0].Score.Display != "1/3" || q.Original != 3 || q.Candidate != 2 || !slices.Equal(q.Matched, []int{3}) {
		t.Errorf("json score = %+v", out.Runs[0].Score)
	}
	gone(t, dirs)
}

// AC-3, EC-2: a candidate that asks no question scores 0 and n/a, and the report says so.
func TestEvaluateRefinerWithoutQuestions(t *testing.T) {
	mem, _ := refinedTicket(t)
	set := Set{Version: 1, Tickets: []Ticket{{ID: 1, Runs: []Run{{Agent: AgentRefiner, Round: 1}}}}}
	var dirs []string
	r := &fakeRunner{results: []agent.Result{{Text: "SUMMARY: done\n\nTICKET:\n## Summary\nx", CostUSD: 0.5, Turns: 4}}}
	o := options(mem, set, Refiner{}, r, &dirs)
	o.Service = &dispatch.Service{Bot: "ai-bot", States: &dispatch.StateRunner{}}
	o.Tickets = nil
	rep, err := Evaluate(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	md := rep.Markdown()
	for _, w := range []string{"| questions 3 → 0, matched n/a |", "| All | 1 | $1.00 | 6 | $1.00 | $0.50 | 4 | n/a |", "- #1: the original asked 3, the candidate 0; match n/a"} {
		if !strings.Contains(md, w) {
			t.Errorf("markdown misses %q:\n%s", w, md)
		}
	}
	gone(t, dirs)
}

// AC-2, EC-1: a set that names a second refinement is refused before any run, with the reason; and a
// ticket with no refinement to replay is refused too.
func TestEvaluateRefinerRefuses(t *testing.T) {
	mem, _ := refinedTicket(t)
	if _, err := mem.CreateIssue(context.Background(), "never refined", "body", nil); err != nil {
		t.Fatal(err)
	}
	if err := mem.CloseIssue(context.Background(), 2); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		set  []Ticket
		want string
	}{
		{"a second refinement", []Ticket{{ID: 1, Runs: []Run{{Agent: AgentRefiner, Round: 2}}}}, "#1: refiner round 2 is not the ticket's first refinement"},
		{"no refinement", []Ticket{{ID: 2, Runs: []Run{{Agent: AgentRefiner, Round: 1}}}}, "#2 has no refiner run"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var dirs []string
			r := &fakeRunner{}
			o := options(mem, Set{Version: 1, Tickets: c.set}, Refiner{}, r, &dirs)
			o.Service = &dispatch.Service{Bot: "ai-bot", States: &dispatch.StateRunner{}}
			o.Tickets = nil
			_, err := Evaluate(context.Background(), o)
			var ref *RefusalError
			if !errors.As(err, &ref) || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
			if r.calls != 0 || len(dirs) != 0 {
				t.Errorf("runner calls %d, checkouts %d", r.calls, len(dirs))
			}
		})
	}
	// The set file refuses it too.
	if _, err := DecodeSet([]byte("version: 1\ntickets:\n  - id: 1\n    runs: [{agent: refiner, round: 2}]\n")); err == nil || !strings.Contains(err.Error(), "only the first refinement") {
		t.Errorf("DecodeSet: %v", err)
	}
}

// #403: a refinement's checkout is the default branch as at the run, detached, with origin/main there.
func TestPrepareChecksOutTheDefaultBranchAtTheRun(t *testing.T) {
	o := newSquashMerged(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	sc, cleanup, err := Prepare(t.Context(), CheckoutSpec{URL: o.origin, Base: "main", Started: t0.Add(2 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if got := git(t, sc.Dir, t0, "rev-parse", "HEAD"); got != o.m0 || sc.Commit != o.m0 || sc.BaseCommit != o.m0 {
		t.Errorf("HEAD %s, scratch %+v; want %s", got, sc, o.m0)
	}
	if got := git(t, sc.Dir, t0, "rev-parse", "origin/main"); got != o.m0 {
		t.Errorf("origin/main = %s, want %s", got, o.m0)
	}
	if err := cleanup(); err != nil {
		t.Fatal(err)
	}
	assertEmpty(t, tmp)
}
