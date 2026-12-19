package nextactions

import (
	"context"
	"errors"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// stopRun is the reviewer's run comment of a stop at the cap on ticket #4.
func stopRun(stop ReviewStop) string {
	return "🔎 Changes requested, but this was review round 3 of 3\n\n" + RunTagPrefix + "agent=reviewer entry=7 round=3 -->\n" + stop.Marker(4, 7)
}

func TestReviewStopMarkerRoundTrips(t *testing.T) {
	tests := []struct {
		name string
		stop ReviewStop
		cmd  string
	}{
		{"rounds only", ReviewStop{Rounds: 2}, "/ai retry --rounds 2"},
		{"one round", ReviewStop{Rounds: 1}, "/ai retry --rounds 1"},
		{"with a budget", ReviewStop{Rounds: 2, BudgetUSD: 13}, "/ai retry --rounds 2 --budget 13"},
		{"raise the ceiling", ReviewStop{Rounds: 2, RaiseCeiling: true}, "/ai retry --rounds 2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ReviewStopIn([]forge.Comment{{ID: 1, Author: "ai-bot", Body: stopRun(tt.stop)}}, "ai-bot", 4, "reviewer")
			if got == nil || *got != tt.stop {
				t.Fatalf("ReviewStopIn = %+v, want %+v", got, tt.stop)
			}
			if got.Command() != tt.cmd {
				t.Errorf("Command = %q, want %q", got.Command(), tt.cmd)
			}
		})
	}
}

func TestReviewStopIn(t *testing.T) {
	stop := stopRun(ReviewStop{Rounds: 2, BudgetUSD: 13})
	tests := []struct {
		name     string
		comments []forge.Comment
		want     bool
	}{
		{"the newest run comment records the stop", []forge.Comment{{ID: 1, Author: "ai-bot", Body: stop}}, true},
		{"a later comment without a run tag keeps it", []forge.Comment{
			{ID: 1, Author: "ai-bot", Body: stop},
			{ID: 2, Author: "ai-bot", Body: "**ai-harness**: review round 3 of 3 counted."},
			{ID: 3, Author: "dev", Body: "what now?"},
		}, true},
		{"a later run hides it", []forge.Comment{
			{ID: 1, Author: "ai-bot", Body: stop},
			{ID: 2, Author: "ai-bot", Body: "⏳ The `reviewer` agent is working\n\n" + RunTagPrefix + "agent=reviewer entry=7 round=4 -->"},
		}, false},
		{"the newest run is another agent's", []forge.Comment{{ID: 1, Author: "ai-bot", Body: strings.Replace(stop, "agent=reviewer", "agent=implementer", 1)}}, false},
		{"a marker for another ticket", []forge.Comment{{ID: 1, Author: "ai-bot", Body: strings.Replace(stop, "review-stop #4", "review-stop #9", 1)}}, false},
		{"a person's comment", []forge.Comment{{ID: 1, Author: "dev", Body: stop}}, false},
		{"a run comment without a marker", []forge.Comment{{ID: 1, Author: "ai-bot", Body: "🔎 report\n\n" + RunTagPrefix + "agent=reviewer entry=7 round=3 -->"}}, false},
		{"a malformed marker", []forge.Comment{{ID: 1, Author: "ai-bot", Body: strings.Replace(stop, "rounds=2", "rounds=0", 1)}}, false},
		{"no comment", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ReviewStopIn(tt.comments, "ai-bot", 4, "reviewer"); (got != nil) != tt.want {
				t.Errorf("ReviewStopIn = %+v, want found %t", got, tt.want)
			}
		})
	}
}

// commentsForge counts the comment reads and can fail them.
type commentsForge struct {
	*forge.Memory
	reads int
	fail  bool
}

func (f *commentsForge) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	f.reads++
	if f.fail {
		return nil, errors.New("forge unavailable")
	}
	return f.Memory.ListComments(ctx, n)
}

func TestFillReviewStop(t *testing.T) {
	w := decode(t, featureV6)
	review, _ := w.StateByID("in-review")
	todo, _ := w.StateByID("todo")
	tests := []struct {
		name      string
		state     string
		open      bool
		labels    []string
		fail      bool
		want      bool
		wantReads int
		wantErr   bool
	}{
		{"stopped at the cap", "in-review", true, []string{LabelNeedsInput}, false, true, 1, false},
		{"without ai/needs-input the comments are not read", "in-review", true, nil, false, false, 0, false},
		{"a closed ticket", "in-review", false, []string{LabelNeedsInput}, false, false, 0, false},
		{"a state without an agent", "todo", true, []string{LabelNeedsInput}, false, false, 0, false},
		{"a read error leaves the stop out", "in-review", true, []string{LabelNeedsInput}, true, false, 1, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &commentsForge{Memory: forge.NewMemory(nil), fail: tt.fail}
			f.AddIssue(4, true)
			f.AddComment(4, "ai-bot", stopRun(ReviewStop{Rounds: 2}))
			st := review
			if tt.state == "todo" {
				st = todo
			}
			tk := Ticket{Workflow: w, State: st, Open: tt.open, Labels: tt.labels, ReviewStop: &ReviewStop{Rounds: 9}}
			err := FillReviewStop(context.Background(), f, &tk, 4, "ai-bot")
			if (err != nil) != tt.wantErr || (tk.ReviewStop != nil) != tt.want || f.reads != tt.wantReads {
				t.Errorf("err %v, stop %+v, reads %d; want error %t, found %t, reads %d", err, tk.ReviewStop, f.reads, tt.wantErr, tt.want, tt.wantReads)
			}
		})
	}
}

// FR-25, FR-26, AC-48, AC-50, AC-51: the block of a ticket stopped at the cap lists the command and says
// the cap was reached.
func TestBuildWithAReviewStop(t *testing.T) {
	const plainAdvice = "Answer in a plain comment"
	tests := []struct {
		name    string
		raw     string
		stop    *ReviewStop
		labels  []string
		want    []string
		notWant []string
	}{
		{"no stop", featureV6, nil, []string{LabelNeedsInput},
			[]string{plainAdvice, "`/ai retry`: run the `reviewer` agent again."}, []string{"--rounds", "review round cap"}},
		{"rounds only", featureV6, &ReviewStop{Rounds: 2}, []string{LabelNeedsInput},
			[]string{"- `/ai retry --rounds 2`: the implementer fixes the last review's findings without a new review, then the reviewer and the implementer go on for up to 2 more rounds.",
				"`ai/needs-input`: the review round cap was reached", "`/ai retry`: run the `reviewer` agent again.", "`/ai fix <what to change>`"},
			[]string{plainAdvice, "--budget"}},
		{"one round", bugV1, &ReviewStop{Rounds: 1}, []string{LabelNeedsInput},
			[]string{"`/ai retry --rounds 1`", "up to 1 more round."}, nil},
		{"with a budget", featureV6, &ReviewStop{Rounds: 2, BudgetUSD: 13}, []string{LabelNeedsInput},
			[]string{"`/ai retry --rounds 2 --budget 13`"}, nil},
		{"raise the ceiling", featureV6, &ReviewStop{Rounds: 2, RaiseCeiling: true}, []string{LabelNeedsInput},
			[]string{"`/ai retry --rounds 2`", "raise `limits.max_ticket_budget_usd`"}, []string{"--budget 0"}},
		{"paused", featureV6, &ReviewStop{Rounds: 2}, []string{LabelNeedsInput, LabelPaused}, nil, []string{"--rounds 2"}},
		{"working", featureV6, &ReviewStop{Rounds: 2}, []string{LabelNeedsInput, LabelWorking}, nil, []string{"--rounds 2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := decode(t, tt.raw)
			st, _ := w.StateByID("in-review")
			got := Build(Ticket{Workflow: w, State: st, Open: true, Labels: tt.labels, Plans: planner, ReviewStop: tt.stop})
			for _, want := range tt.want {
				if !strings.Contains(got, want) {
					t.Errorf("block misses %q:\n%s", want, got)
				}
			}
			for _, bad := range tt.notWant {
				if strings.Contains(got, bad) {
					t.Errorf("block holds %q:\n%s", bad, got)
				}
			}
		})
	}
}

// FR-25, AC-49: the block of the ticket's pull request lists the command too.
func TestPullsSyncListsTheReviewStop(t *testing.T) {
	f, log := newPulls(t)
	f.open(t, forge.PullRequest{Head: "ai/4-x", Body: "Closes #4"})
	w := decode(t, featureV6)
	st, _ := w.StateByID("in-review")
	p := &Pulls{T: f, Bot: "ai-bot"}
	p.Sync(context.Background(), 4, Ticket{Workflow: w, State: st, Open: true, Labels: []string{LabelNeedsInput}, ReviewStop: &ReviewStop{Rounds: 2, BudgetUSD: 13}})
	if got := f.Pulls[0].Body; !strings.Contains(got, "`/ai retry --rounds 2 --budget 13`") || !strings.Contains(got, "review round cap was reached") {
		t.Errorf("description of the pull request:\n%s\nlog: %s", got, log)
	}
}
