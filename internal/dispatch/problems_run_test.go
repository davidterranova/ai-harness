package dispatch

import (
	"context"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// withText is a step whose reply is text.
func withText(s runStep, text string) runStep {
	s.res.Text = text
	return s
}

// stateRunOutcome is what a state run of the implementer leaves, for comparing two runs.
type stateRunOutcome struct {
	outcome usage.Outcome
	cause   usage.Cause
	report  string // the ticket comment before its footer
	commits string
	pull    string
	records []usage.Record
}

func runImplementer(t *testing.T, steps []runStep, work *fakeWork, checks CheckRunner) stateRunOutcome {
	t.Helper()
	runner := &stepRunner{steps: steps}
	mem, svc := workSetup(t, runner, work, checks)
	if _, err := svc.RunState(context.Background(), 4); err != nil {
		t.Fatal(err)
	}
	report := lastComment(mem, 4)
	recs := usageRecordsOf(t, report)
	out := stateRunOutcome{outcome: recs[0].Outcome, cause: recs[0].Cause, report: strings.Split(report, "<sub>")[0],
		commits: strings.Join(work.commits, "\n---\n"), records: recs}
	if len(mem.Pulls) > 0 {
		out.pull = mem.Pulls[0].Body
	}
	return out
}

// TestProblemLinesOfAStateRun: the problems an implementer run reports land on its own record, on
// every outcome, and never in what the engine posts or commits; the run is the same without them.
func TestProblemLinesOfAStateRun(t *testing.T) {
	sevenLong := "PROBLEM: 1\nPROBLEM: " + strings.Repeat("x", 400) + "\nPROBLEM: 3\nPROBLEM: 4\nPROBLEM: 5\nPROBLEM: 6\nPROBLEM: 7\n"
	tests := []struct {
		name     string
		steps    []runStep // with problem lines
		without  []runStep // the same run without them
		work     func() *fakeWork
		checks   func() CheckRunner
		problems []string
		outcome  usage.Outcome
		cause    usage.Cause
		records  int
	}{
		{
			name:     "AC-1, AC-2, AC-3: a problem and a valid report",
			steps:    []runStep{finished("PROBLEM: go version is refused\n"+implementerReport+"\nPROBLEM: go version is refused", sess1, 5, 1)},
			without:  []runStep{finished(implementerReport+"\n", sess1, 5, 1)},
			problems: []string{"go version is refused"}, outcome: usage.OK, records: 1,
		},
		{
			name:     "AC-5: seven problems, a long one among the first five",
			steps:    []runStep{finished(sevenLong+implementerReport, sess1, 5, 1)},
			without:  []runStep{finished(implementerReport, sess1, 5, 1)},
			problems: []string{"1", strings.Repeat("x", 300), "3", "4", "5"}, outcome: usage.OK, records: 1,
		},
		{
			name: "AC-6: a repeat, again after a turn-limit resume",
			steps: []runStep{withText(atTurnLimit("implementer", sess1, 5, 1), "PROBLEM: a\nPROBLEM: a\nerror_max_turns"),
				finished("PROBLEM: a\n"+implementerReport, sess1, 3, 0.5)},
			without:  []runStep{withText(atTurnLimit("implementer", sess1, 5, 1), "error_max_turns"), finished(implementerReport, sess1, 3, 0.5)},
			problems: []string{"a"}, outcome: usage.OK, records: 2,
		},
		{
			name:     "AC-19: a check retry",
			steps:    []runStep{finished("PROBLEM: a\n"+implementerReport, sess1, 5, 1), finished("PROBLEM: b\n"+implementerReport, sess1, 3, 1)},
			without:  []runStep{finished(implementerReport, sess1, 5, 1), finished(implementerReport, sess1, 3, 1)},
			checks:   func() CheckRunner { return checksFailing(1) },
			problems: []string{"a", "b"}, outcome: usage.OK, records: 2,
		},
		{
			name:     "AC-8, EC-7: problem lines only fail the run on its missing report",
			steps:    []runStep{finished("PROBLEM: a", sess1, 5, 1), finished("PROBLEM: b\n", sess1, 3, 1)},
			without:  []runStep{finished("", sess1, 5, 1), finished("", sess1, 3, 1)},
			problems: []string{"a", "b"}, outcome: usage.Failed, cause: usage.CauseReport, records: 2,
		},
		{
			name:     "a check that still fails keeps the problems",
			steps:    []runStep{finished("PROBLEM: a\n"+implementerReport, sess1, 5, 1), finished("PROBLEM: b\n"+implementerReport, sess1, 3, 1)},
			without:  []runStep{finished(implementerReport, sess1, 5, 1), finished(implementerReport, sess1, 3, 1)},
			checks:   func() CheckRunner { return checksFailing(2) },
			problems: []string{"a", "b"}, outcome: usage.Failed, cause: usage.CauseChecks, records: 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checks := func() CheckRunner { return nil }
			if tt.checks != nil {
				checks = tt.checks
			}
			work := func() *fakeWork { return &fakeWork{changed: [][]string{{"x.go"}}} }
			got := runImplementer(t, tt.steps, work(), checks())
			want := runImplementer(t, tt.without, work(), checks())

			own := got.records[0]
			if strings.Join(own.Problems, "\x00") != strings.Join(tt.problems, "\x00") {
				t.Errorf("own record problems = %q, want %q", own.Problems, tt.problems)
			}
			if len(got.records) != tt.records {
				t.Fatalf("%d records, want %d", len(got.records), tt.records)
			}
			for _, seg := range got.records[1:] {
				if seg.Problems != nil {
					t.Errorf("segment record %s carries problems %q", seg.RunID, seg.Problems)
				}
			}
			if got.outcome != tt.outcome || got.cause != tt.cause || got.outcome != want.outcome || got.cause != want.cause {
				t.Errorf("outcome %s %q, without the lines %s %q; want %s %q", got.outcome, got.cause, want.outcome, want.cause, tt.outcome, tt.cause)
			}
			for what, pair := range map[string][2]string{"report": {got.report, want.report}, "commits": {got.commits, want.commits}, "pull request": {got.pull, want.pull}} {
				if strings.Contains(pair[0], "PROBLEM:") {
					t.Errorf("the %s holds a problem line:\n%s", what, pair[0])
				}
				if pair[0] != pair[1] {
					t.Errorf("the %s differs from the run without problem lines:\n%s\n---\n%s", what, pair[0], pair[1])
				}
			}
		})
	}
}

// TestProblemLinesNeverReachWhatOtherAgentsPost holds AC-4 for the refiner's question, the reviewer's
// review and the task of the implementer's next round, and the assistant's answer.
func TestProblemLinesNeverReachWhatOtherAgentsPost(t *testing.T) {
	ctx := context.Background()
	noProblem := func(t *testing.T, what, text string) {
		t.Helper()
		if strings.Contains(text, "PROBLEM:") {
			t.Errorf("the %s holds a problem line:\n%s", what, text)
		}
	}
	t.Run("the refiner's question", func(t *testing.T) {
		runner := &scriptRunner{replies: []agent.Result{{Text: "PROBLEM: the harness refused git log\nNEEDS_INPUT: 1. **Closed cards?**\nPROBLEM: no history"}}}
		mem, svc := refineSetup(t, runner, &fakeWork{})
		if _, err := svc.RunState(ctx, 5); err != nil {
			t.Fatal(err)
		}
		q := lastComment(mem, 5)
		noProblem(t, "question", q)
		if !strings.Contains(q, "Closed cards?") {
			t.Errorf("question = %s", q)
		}
		if rec := recordOf(t, q); strings.Join(rec.Problems, "|") != "the harness refused git log|no history" {
			t.Errorf("problems = %q", rec.Problems)
		}
	})
	t.Run("the reviewer's review and the next task", func(t *testing.T) {
		runner := &scriptRunner{replies: []agent.Result{
			{Text: "COMMIT: build: add a Makefile (#4)\n\nAdds the targets."},
			{Text: "The `lint` target ignores BASE.\nPROBLEM: the harness refused make lint\n\nVERDICT: changes"},
			{Text: "COMMIT: build: pass BASE to lint (#4)\n\nAddressed the review."},
		}}
		mem, svc, _ := reviewSetup(t, runner)
		for range 3 {
			if _, err := svc.RunState(ctx, 4); err != nil {
				t.Fatal(err)
			}
		}
		reviews, _ := mem.ListReviews(ctx, mem.Pulls[0].Number)
		if len(reviews) != 1 || !strings.Contains(reviews[0].Body, "ignores BASE") {
			t.Fatalf("reviews = %+v", reviews)
		}
		noProblem(t, "review", reviews[0].Body)
		if rec := recordOf(t, reviews[0].Body); strings.Join(rec.Problems, "|") != "the harness refused make lint" {
			t.Errorf("problems = %q", rec.Problems)
		}
		if len(runner.tasks) != 3 || !strings.Contains(runner.tasks[2], "ignores BASE") {
			t.Fatalf("tasks = %q", runner.tasks)
		}
		noProblem(t, "implementer's next task", runner.tasks[2])
	})
	t.Run("the assistant's answer", func(t *testing.T) {
		mem, svc := setup(t, &scriptRunner{replies: []agent.Result{{Text: "PROBLEM: the harness refused grep\nThe answer is 42."}}})
		mem.AddComment(7, "dev", "/ai ask what?")
		if _, err := svc.HandleIssue(ctx, 7); err != nil {
			t.Fatal(err)
		}
		answer := lastComment(mem, 7)
		noProblem(t, "answer", answer)
		if !strings.Contains(answer, "The answer is 42.") {
			t.Errorf("answer = %s", answer)
		}
		if rec := recordOf(t, answer); strings.Join(rec.Problems, "|") != "the harness refused grep" {
			t.Errorf("problems = %q", rec.Problems)
		}
	})
}

// TestADeferredRunKeepsItsProblems: the records of a run the usage limit stopped carry its problems
// on its own record only.
func TestADeferredRunKeepsItsProblems(t *testing.T) {
	r := twoSegments()
	r.Problems = []string{"a"}
	recs := usageRecordsOf(t, botService().closingUntil(runUsage{id: "7-c3"}, agent.Agent{Name: "a", Model: "m"}, r, usage.Failed, jobStart))
	if len(recs) != 2 || strings.Join(recs[0].Problems, "|") != "a" || recs[1].Problems != nil {
		t.Errorf("records = %+v", recs)
	}
}
