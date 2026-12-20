package eval

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

const designBody = "Text.\n\n<!-- ai-harness:design -->\n## Technical design\n\nx\n<!-- /ai-harness:design -->\n"

// reviewedTickets is a memory forge with closed tickets 1…n, each with a merged pull request the
// engine reviewed twice: round 1 requested changes on two blocking findings (at $1 and 10 turns), and
// the approval that followed marks the first `resolved` and the second `open`. So each round 1 has
// one confirmed finding (TD-2). hasDesign gives the tickets whose description holds a design block,
// setDesigned those the set marks designed.
func reviewedTickets(t *testing.T, n int, hasDesign, setDesigned map[int64]bool) (*forge.Memory, Set) {
	t.Helper()
	ctx := context.Background()
	mem := forge.NewMemory(nil)
	mem.Bot = "ai-bot"
	set := Set{Version: 1}
	for i := int64(1); i <= int64(n); i++ {
		body := "body"
		if hasDesign[i] {
			body = designBody
		}
		is, err := mem.CreateIssue(ctx, fmt.Sprintf("ticket %d", i), body, nil)
		if err != nil || is.Number != i {
			t.Fatalf("issue %d: %v", is.Number, err)
		}
		if err := mem.CloseIssue(ctx, i); err != nil {
			t.Fatal(err)
		}
		set.Tickets = append(set.Tickets, Ticket{ID: i, Designed: setDesigned[i], Runs: []Run{{Agent: AgentReviewer, Round: 1}}})
	}
	end := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	for i := int64(1); i <= int64(n); i++ {
		pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: fmt.Sprintf("ai/%d-x", i), Base: "main", Title: "x"})
		if err != nil {
			t.Fatal(err)
		}
		record := usage.Format(usage.Record{Version: 1, RunID: fmt.Sprintf("%d-c1", i), Agent: "reviewer", Model: "claude-orig", Effort: "high",
			Turns: 10, DurationS: 60, Usage: usage.Usage{CostUSD: 1}, Outcome: usage.OK, End: end})
		mem.AddReview(pr.Number, "ai-bot", forge.ReviewComment, "🤖 **AI review: changes requested** (round 1 of 3).\n\n"+
			"**issue (blocking):** the export drops closed cards\n`export.go:12`\n\nKeep them.\n\n"+
			"**issue (blocking):** the import panics\n`import.go:4`\n\nGuard it.\n\n"+
			fmt.Sprintf("<!-- ai-harness:review #%d entry=3 round=1 head=%s -->\n\n", i, strings.Repeat("a", 40))+record)
		mem.AddReview(pr.Number, "ai-bot", forge.ReviewComment, "🤖 **AI review: no blocking issue found.** A human still approves and merges.\n\n"+
			"**Previous findings**\n- round 1: the export drops closed cards (`export.go:12`): resolved\n- round 1: the import panics (`import.go:4`): open\n")
	}
	for i := range mem.Pulls {
		mem.Pulls[i].Open, mem.Pulls[i].Merged = false, true
	}
	return mem, set
}

// realOptions are the options of an eval with the real reviewer scorer, a fake checkout and a replay
// that writes the ticket's number into the task.
func realOptions(mem *forge.Memory, set Set, r agent.Runner, dirs *[]string) Options {
	o := options(mem, set, Reviewer{}, r, dirs)
	o.Service = &dispatch.Service{Bot: "ai-bot", States: &dispatch.StateRunner{}}
	o.Tickets = nil
	fake := o.Replay
	o.Replay = func(ctx context.Context, svc *dispatch.Service, spec dispatch.ReplaySpec) (dispatch.Replay, error) {
		rp, err := fake(ctx, svc, spec)
		rp.Request.Task = fmt.Sprint(spec.Ticket)
		return rp, err
	}
	return o
}

// modelRunner answers as a candidate of the request's model: "strong" finds the confirmed finding on
// every ticket, "default" misses it on ticket 3. Both add a finding the original does not have.
type modelRunner struct{ calls int }

func (r *modelRunner) Run(_ context.Context, req agent.Request) (agent.Result, error) {
	r.calls++
	text := "**issue (blocking):** a new defect\n`new.go:1`\n"
	if req.Agent.Model == "strong" || req.Task != "3" {
		text = "**issue (blocking):** closed cards are lost\n`export.go:40`\n\n" + text
	}
	if req.Agent.Model == "strong" {
		return agent.Result{Text: text, CostUSD: 2, Turns: 8}, nil
	}
	return agent.Result{Text: text, CostUSD: 0.5, Turns: 5}, nil
}

// AC-1: five closed tickets of the set, evaluated with the real reviewer scorer on `default` and on
// `strong`; each report gives cost, turns and recall per ticket and in total.
func TestEvaluateReviewerOnTwoModels(t *testing.T) {
	cases := []struct {
		model            string
		cost             float64
		turns            int
		recall           string
		missOnThree      bool
		totalCost        float64
		totalTurns       int
		candidatePerLine string
	}{
		{"default", 0.5, 5, "4/5", true, 2.5, 25, "$0.50"},
		{"strong", 2, 8, "5/5", false, 10, 40, "$2.00"},
	}
	for _, c := range cases {
		t.Run(c.model, func(t *testing.T) {
			mem, set := reviewedTickets(t, 5, nil, nil)
			var dirs []string
			r := &modelRunner{}
			o := realOptions(mem, set, r, &dirs)
			o.Model = c.model
			rep, err := Evaluate(context.Background(), o)
			if err != nil {
				t.Fatal(err)
			}
			if r.calls != 5 || len(rep.Runs) != 5 {
				t.Fatalf("runner calls %d, lines %d", r.calls, len(rep.Runs))
			}
			for _, l := range rep.Runs {
				want := "1/1"
				if c.missOnThree && l.Ticket == 3 {
					want = "0/1"
				}
				if l.Outcome != OutcomeOK || l.score() != want {
					t.Errorf("#%d: %s %s (%s), want ok %s", l.Ticket, l.Outcome, l.score(), l.Reason, want)
				}
				if l.Original.Model != "claude-orig" || l.Original.Effort != "high" || l.Original.CostUSD != 1 || l.Original.Turns != 10 {
					t.Errorf("#%d original = %+v", l.Ticket, l.Original)
				}
				if l.Candidate.Model != c.model || l.Candidate.CostUSD != c.cost || l.Candidate.Turns != c.turns {
					t.Errorf("#%d candidate = %+v", l.Ticket, l.Candidate)
				}
				if l.Score == nil || len(l.Score.New) != 1 || !strings.Contains(l.Score.New[0], "a new defect") {
					t.Errorf("#%d new findings = %+v", l.Ticket, l.Score)
				}
			}
			tot := rep.Totals().All
			if tot.Display != c.recall || tot.CandidateUSD != c.totalCost || tot.CandTurns != c.totalTurns || tot.OriginalUSD != 5 || tot.OriginalTurns != 50 {
				t.Errorf("totals = %+v", tot)
			}
			md := rep.Markdown()
			for _, w := range []string{"Candidate: model " + c.model, "| #1 | 1 | no | claude-orig | high | $1.00 | 10 | $1.00 | " + c.model + " | default | " + c.candidatePerLine,
				fmt.Sprintf("| All | 5 | $5.00 | 50 | $5.00 | $%.2f | %d | %s |", c.totalCost, c.totalTurns, c.recall)} {
				if !strings.Contains(md, w) {
					t.Errorf("markdown misses %q:\n%s", w, md)
				}
			}
			if rep.Counts[CountUnparsed] != 0 {
				t.Errorf("unparsed = %d", rep.Counts[CountUnparsed])
			}
			gone(t, dirs)
		})
	}
}

// AC-2, FR-14: a ticket counts as designed by its description's design block, not by the set; the
// ticket the set marks wrongly is totalled with the designed ones and flagged, in Markdown and JSON.
func TestEvaluateGroupsByTheDesignBlock(t *testing.T) {
	// #1 designed and so marked; #2 designed, the set says not (the mismatch); #3 undesigned.
	mem, set := reviewedTickets(t, 3, map[int64]bool{1: true, 2: true}, map[int64]bool{1: true})
	var dirs []string
	rep, err := Evaluate(context.Background(), realOptions(mem, set, &modelRunner{}, &dirs))
	if err != nil {
		t.Fatal(err)
	}
	tot := rep.Totals()
	// The default candidate misses the confirmed finding of #3 only.
	if tot.Designed.Runs != 2 || tot.Undesigned.Runs != 1 || tot.Designed.Display != "2/2" || tot.Undesigned.Display != "0/1" {
		t.Errorf("totals = %+v", tot)
	}
	for _, l := range rep.Runs {
		mismatch := strings.Contains(strings.Join(l.Flags, ","), FlagDesignMismatch)
		if mismatch != (l.Ticket == 2) {
			t.Errorf("#%d flags = %v", l.Ticket, l.Flags)
		}
	}
	md := rep.Markdown()
	for _, w := range []string{"| #2 | 1 | yes |", "| Designed | 2 |", "| Undesigned | 1 |", FlagDesignMismatch} {
		if !strings.Contains(md, w) {
			t.Errorf("markdown misses %q:\n%s", w, md)
		}
	}
	var js bytes.Buffer
	if err := rep.Write(&js, FormatJSON); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Runs []struct {
			Ticket      int64    `json:"ticket"`
			Designed    bool     `json:"designed"`
			SetDesigned bool     `json:"set_designed"`
			Flags       []string `json:"flags"`
		} `json:"runs"`
		Totals struct {
			Designed, Undesigned struct {
				Runs int `json:"runs"`
			}
		} `json:"totals"`
	}
	if err := json.Unmarshal(js.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Runs) != 3 || !out.Runs[1].Designed || out.Runs[1].SetDesigned || len(out.Runs[1].Flags) != 1 || out.Runs[1].Flags[0] != FlagDesignMismatch {
		t.Errorf("json runs = %+v", out.Runs)
	}
	if out.Totals.Designed.Runs != 2 || out.Totals.Undesigned.Runs != 1 {
		t.Errorf("json totals = %+v", out.Totals)
	}
}

// AC-16, EC-9: a ticket pinned to a workflow version the catalog lacks is skipped with the reason the
// real ReplayRequest gives, and the others run.
func TestEvaluateSkipsAMissingPinnedVersion(t *testing.T) {
	mem, set := setup(t)
	ctx := context.Background()
	if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: "workflow/feature@99"}); err != nil {
		t.Fatal(err)
	}
	if err := mem.AddIssueLabels(ctx, 2, []string{"workflow/feature@99"}); err != nil {
		t.Fatal(err)
	}
	var dirs []string
	r := &fakeRunner{results: []agent.Result{{CostUSD: 1, Turns: 1}, {CostUSD: 1, Turns: 1}}}
	o := options(mem, set, fakeScorer{cost: map[int64]float64{1: 1, 2: 1, 3: 1}}, r, &dirs)
	fake := o.Replay
	o.Replay = func(ctx context.Context, svc *dispatch.Service, spec dispatch.ReplaySpec) (dispatch.Replay, error) {
		if spec.Ticket == 2 {
			return svc.ReplayRequest(ctx, spec) // an empty catalog
		}
		return fake(ctx, svc, spec)
	}
	rep, err := Evaluate(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	if r.calls != 2 {
		t.Errorf("runner calls = %d, want 2", r.calls)
	}
	want := map[int64]string{1: OutcomeOK, 2: OutcomeSkipped, 3: OutcomeOK}
	for _, l := range rep.Runs {
		if l.Outcome != want[l.Ticket] {
			t.Errorf("#%d: %s, want %s", l.Ticket, l.Outcome, want[l.Ticket])
		}
	}
	if reason := rep.Runs[1].Reason; !strings.Contains(reason, "workflow feature@99 is not in the catalog") {
		t.Errorf("reason = %q", reason)
	}
	gone(t, dirs)
}

// AC-22, NFR-1: with the forge tokens in the environment and credentials for the clone, no file of the
// scratch directory the real Prepare builds holds a token's value, as the runner reads it.
func TestNoTokenReachesTheScratchDirectory(t *testing.T) {
	origin := newSquashMerged(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	secrets := map[string]string{"FORGE_TOKEN": "forge-secret-1", "GITEA_TOKEN": "gitea-secret-2", "FORGE_APP_KEY": "app-secret-3"}
	for k, v := range secrets {
		t.Setenv(k, v)
	}
	mem, set := setup(t)
	var dirs []string
	read := 0
	runner := &fakeRunner{results: []agent.Result{{CostUSD: 1, Turns: 1}}, onCall: func(_ int, req agent.Request) {
		if req.Dir == "" {
			t.Error("the request has no scratch directory")
			return
		}
		err := filepath.WalkDir(req.Dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			read++
			for k, v := range secrets {
				if bytes.Contains(b, []byte(v)) {
					t.Errorf("%s holds the value of %s", path, k)
				}
			}
			if bytes.Contains(b, []byte("clone-secret")) {
				t.Errorf("%s holds the clone's credentials", path)
			}
			return nil
		})
		if err != nil {
			t.Error(err)
		}
	}}
	sc := fakeScorer{cost: map[int64]float64{1: 1}, checkout: CheckoutSpec{Pull: 7, Base: "main", Head: origin.p2,
		Submitted: t0.Add(2 * time.Hour), Started: t0.Add(2 * time.Hour)}}
	o := options(mem, set, sc, runner, &dirs)
	o.Tickets = []int64{1}
	o.Prepare = nil // the real one
	o.Checkout = CheckoutSpec{URL: origin.origin, Creds: func(context.Context) (string, string, error) { return "u", "clone-secret", nil }}
	o.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	rep, err := Evaluate(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if runner.calls != 1 || rep.Runs[0].Outcome != OutcomeOK {
		t.Fatalf("calls %d, runs %+v", runner.calls, rep.Runs)
	}
	if read == 0 {
		t.Error("the runner read no file of the scratch directory")
	}
	assertEmpty(t, tmp)
}
