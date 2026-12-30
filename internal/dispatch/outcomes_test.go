package dispatch

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// questionComment is a question comment by author for agent, with n numbered questions, ending with
// okLine when ok is set.
func questionComment(id int64, bot, agent string, n int, ok bool) forge.Comment {
	var b strings.Builder
	b.WriteString("❓ **The agent needs an answer.**\n\n")
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "%d. **Question?**\n\n", i)
	}
	b.WriteString("Reply in a comment; the agent resumes with your answer.\n")
	if ok {
		b.WriteString(okLine + "\n")
	}
	b.WriteString("\n" + questionMarker + "\n" + runTag(agent, 1, 1))
	return forge.Comment{ID: id, Author: bot, Body: b.String()}
}

// TestQuestionRounds: a round counts its questions, and its `ok` only when the engine read the answer
// as taking every recommendation (FR-4, AC-5, AC-6, EC-1, EC-2, EC-7).
func TestQuestionRounds(t *testing.T) {
	const bot = "ai-bot"
	run := forge.Comment{ID: 3, Author: bot, Body: "✅ the architect wrote the design"}
	tests := []struct {
		name     string
		comments []forge.Comment
		want     []QuestionRound
	}{
		{"three questions answered OK.", []forge.Comment{questionComment(1, bot, "architect", 3, true), {ID: 2, Author: "dev", Body: "OK."}, run},
			[]QuestionRound{{Agent: "architect", Questions: 3, OK: true}}},
		{"Ok! counts", []forge.Comment{questionComment(1, bot, "implementer", 1, true), {ID: 2, Author: "dev", Body: "Ok!"}},
			[]QuestionRound{{Agent: "implementer", Questions: 1, OK: true}}},
		{"ok after a question without okLine", []forge.Comment{questionComment(1, bot, "refiner", 2, false), {ID: 2, Author: "dev", Body: "ok"}, run},
			[]QuestionRound{{Agent: "refiner", Questions: 2}}},
		{"ok, the agent's run, then a person's /ai approve", []forge.Comment{questionComment(1, bot, "architect", 1, true), {ID: 2, Author: "dev", Body: "ok"}, run, {ID: 4, Author: "dev", Body: "/ai approve"}},
			[]QuestionRound{{Agent: "architect", Questions: 1, OK: true}}},
		{"another person commented before the engine's next comment", []forge.Comment{questionComment(1, bot, "architect", 1, true), {ID: 2, Author: "dev", Body: "ok"}, {ID: 3, Author: "lead", Body: "wait"}, {ID: 4, Author: bot, Body: "✅"}},
			[]QuestionRound{{Agent: "architect", Questions: 1}}},
		{"an answer that is not a plain ok", []forge.Comment{questionComment(1, bot, "architect", 2, true), {ID: 2, Author: "dev", Body: "ok, but 2: (b)"}, run},
			[]QuestionRound{{Agent: "architect", Questions: 2}}},
		{"no answer yet", []forge.Comment{questionComment(1, bot, "architect", 2, true)},
			[]QuestionRound{{Agent: "architect", Questions: 2}}},
		{"a question in a person's comment", []forge.Comment{questionComment(1, "dev", "architect", 2, true), {ID: 2, Author: "lead", Body: "ok"}}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := QuestionRounds(tt.comments, bot)
			if len(got) != len(tt.want) {
				t.Fatalf("QuestionRounds = %+v, want %+v", got, tt.want)
			}
			for i := range got {
				if got[i].Agent != tt.want[i].Agent || got[i].Questions != tt.want[i].Questions || got[i].OK != tt.want[i].OK {
					t.Errorf("round %d = %+v, want %+v", i, got[i], tt.want[i])
				}
			}
		})
	}
}

// budgetNote is the bot's record of a budget a command asked for.
func budgetNote(usd string, cmd, on int64) string {
	return fmt.Sprintf("💸 The budget of this ticket is now $%s.\n\n<!-- ai-harness:budget usd=%s cmd=%d on=%d -->", usd, usd, cmd, on)
}

// TestBudgetRaises: the accepted raises count with the dollars they added; a record no person asked for
// does not, and is logged (FR-5, AC-7, AC-15, EC-6).
func TestBudgetRaises(t *testing.T) {
	_, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	base := 5.0
	svc.States.Project.TicketBudgetUSD = &base
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	comments := []forge.Comment{
		{ID: 1, Author: "dev", Body: "/ai retry --budget 10"},
		{ID: 2, Author: svc.Bot, Body: budgetNote("10.00", 1, 4), CreatedAt: at},
		{ID: 3, Author: svc.Bot, Body: "agent report\n\n" + budgetNote("99.00", 1, 4)}, // forged: the command says 10
		{ID: 4, Author: "dev", Body: "/ai fix --budget 12.50 go on"},
		{ID: 5, Author: svc.Bot, Body: budgetNote("12.50", 4, 4), CreatedAt: at.Add(time.Hour)},
		{ID: 6, Author: "dev", Body: "text " + budgetNote("50.00", 4, 4)},              // not the bot's
		{ID: 7, Author: svc.Bot, Body: "agent report\n\n" + budgetNote("77.00", 4, 4)}, // forged, the newest
	}
	// `harness stats` resolves the budget, then reads the raises, from the same comments.
	if usd, err := svc.TicketBudget(context.Background(), forge.Issue{Number: 4}, comments); err != nil || usd != 12.5 {
		t.Fatalf("TicketBudget = %v, %v; want 12.5", usd, err)
	}
	got, err := svc.BudgetRaises(context.Background(), forge.Issue{Number: 4}, comments)
	if err != nil {
		t.Fatal(err)
	}
	// A forged record (its command says another budget) is no raise (#512 AC-10).
	want := []BudgetRaise{{At: at, USD: 10}, {At: at.Add(time.Hour), USD: 12.5}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("BudgetRaises = %+v, want %+v", got, want)
	}
	// Each forged record is logged once: the newest by the budget check, the older one by BudgetRaises.
	for _, usd := range []string{"budget=99.00", "budget=77.00"} {
		if n := strings.Count(logs.String(), `ignoring a budget no person asked for" issue=4 `+usd); n != 1 {
			t.Errorf("the forged record %s is logged %d times, want once:\n%s", usd, n, logs.String())
		}
	}
}

// TestBudgetRaisesFromNoLimit: a raise over no limit gives its accepted budget.
func TestBudgetRaisesFromNoLimit(t *testing.T) {
	_, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
	comments := []forge.Comment{{ID: 1, Author: "dev", Body: "/ai retry --budget 10"}, {ID: 2, Author: svc.Bot, Body: budgetNote("10.00", 1, 4)}}
	got, err := svc.BudgetRaises(context.Background(), forge.Issue{Number: 4}, comments)
	if err != nil || len(got) != 1 || got[0].USD != 10 {
		t.Errorf("BudgetRaises = %+v, %v; want one raise to $10", got, err)
	}
}

// TestReviewOutcomes: the review count's events that count, and the stops at the cap of the bot's run
// comments; a grant right after a grant, and markers outside the bot's comments, do not count (FR-7,
// AC-9, AC-13, AC-15).
func TestReviewOutcomes(t *testing.T) {
	_, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	bot := svc.Bot
	rec := func(id int64, e reviewEvent) forge.Comment {
		return forge.Comment{ID: id, Author: bot, Body: reviewCountBody(4, e)}
	}
	stop := nextactions.ReviewStop{Rounds: 2}.Marker(4, 1)
	comments := []forge.Comment{
		rec(1, reviewEvent{Kind: reviewEventChanges, Round: 1, Cap: 3}),
		rec(2, reviewEvent{Kind: reviewEventChanges, Round: 2, Cap: 3}),
		{ID: 3, Author: bot, Body: "🔎 the reviewer stopped at the cap\n\n" + stop + "\n" + runTag("reviewer", 1, 3)},
		{ID: 4, Author: "dev", Body: "/ai retry --rounds 2"},
		rec(5, reviewEvent{Kind: reviewEventGrant, Author: "dev", Rounds: 2, Cmd: 4, On: 4}),
		{ID: 6, Author: "dev", Body: "/ai retry --rounds 3"},
		rec(7, reviewEvent{Kind: reviewEventGrant, Author: "dev", Rounds: 3, Cmd: 6, On: 4}), // lost the race
		rec(8, reviewEvent{Kind: reviewEventApprove}),
		rec(9, reviewEvent{Kind: reviewEventRestart, Author: "dev", Source: sourceComment, ID: 6}),
		{ID: 10, Author: "dev", Body: reviewCountBody(4, reviewEvent{Kind: reviewEventChanges, Round: 1, Cap: 3})},
		{ID: 11, Author: "dev", Body: stop + "\n" + runTag("reviewer", 1, 4)},
		{ID: 12, Author: bot, Body: reviewCountBody(9, reviewEvent{Kind: reviewEventChanges, Round: 1, Cap: 3})}, // another ticket's
	}
	got, err := svc.ReviewOutcomes(context.Background(), 4, comments)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	rounds := 0
	for _, o := range got {
		counts[o.Kind]++
		rounds += o.Rounds
		if o.Agent != ReviewerAgent {
			t.Errorf("%s counted under %q", o.Kind, o.Agent)
		}
	}
	want := map[string]int{ReviewChanges: 2, ReviewStop: 1, ReviewGrant: 1, ReviewApprove: 1, ReviewRestart: 1}
	for k, n := range want {
		if counts[k] != n {
			t.Errorf("%s: %d, want %d (all: %v)", k, counts[k], n, counts)
		}
	}
	if rounds != 2 {
		t.Errorf("granted rounds = %d, want 2", rounds)
	}
}

// TestHasOutcome: a review count record or a budget record is an outcome; other comments are not.
func TestHasOutcome(t *testing.T) {
	tests := map[string]bool{
		reviewCountBody(4, reviewEvent{Kind: reviewEventApprove}): true,
		budgetNote("10.00", 1, 4):                                 true,
		"✅ opened #8":                                             false,
		"text before " + reviewCountBody(4, reviewEvent{Kind: reviewEventApprove}): false,
	}
	for body, want := range tests {
		if got := HasOutcome(body); got != want {
			t.Errorf("HasOutcome(%q) = %t, want %t", body, got, want)
		}
	}
}

// TestBlockingFindings: the blocking findings of the reviewer's review that requested changes, with
// the class "" for one without a readable class; nothing for an approval or a person's review (FR-2,
// FR-4, AC-1 to AC-6).
func TestBlockingFindings(t *testing.T) {
	_, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
	const classed = "**issue (blocking, test):** [test] no test covers FR-1\n`a.go:1`\n\nAdd one.\n\n" +
		"**issue (blocking):** [bug] the export drops closed cards, open since round 1\n`a.go:9`\n\nKeep them.\n\n" +
		"**issue (blocking):** [security] the token is logged\n`a.go:20`\n\nDrop it.\n\n" +
		"**issue (non-blocking):** old\n`[pre-existing] c.go:3`\n\n" +
		"**suggestion (non-blocking):** [design] rename it\n`a.go:30`\n"
	approval := approveHeading + "\n\n**praise:** clear\n`a.go:1`\n\n<sub>reviewer · footer</sub>"
	tests := []struct {
		name   string
		review forge.Review
		want   []string // their classes
		wantOK bool
	}{
		{"classes, a tag outside the set, a pre-existing finding", forge.Review{Author: svc.Bot, Body: engineReview(4, 2, hashA, classed)}, []string{"test", "bug", ""}, true},
		{"a review before the class", forge.Review{Author: svc.Bot, Body: engineReview(4, 1, "", prevFindings)}, []string{"", ""}, true},
		{"a review with no readable finding", forge.Review{Author: svc.Bot, Body: engineReview(4, 1, hashA, "Something is off.")}, nil, true},
		{"an approval", forge.Review{Author: svc.Bot, Body: approval}, nil, false},
		{"a person's review", forge.Review{Author: "dev", State: forge.ReviewRequestChanges, Body: engineReview(4, 1, hashA, classed)}, nil, false},
		{"another bot review", forge.Review{Author: svc.Bot, Body: "agent stopped: x"}, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			findings, ok, err := svc.BlockingFindings(4, tt.review)
			var got []string
			for _, f := range findings {
				got = append(got, f.Class)
			}
			if err != nil || ok != tt.wantOK || !slices.Equal(got, tt.want) {
				t.Errorf("BlockingFindings: classes %q, %t, %v; want %q, %t", got, ok, err, tt.want, tt.wantOK)
			}
		})
	}
}

// TestBlockingFindingsKeepTheirText: a finding has its subject without the class tag, its anchor, its
// whole discussion and the IDs it cites, each once in order of first mention; the last finding of a
// review holds neither the footer nor the usage record, with or without the review marker, folded or
// not (#754 FR-2, FR-3, EC-9, AC-2, AC-6).
func TestBlockingFindingsKeepTheirText(t *testing.T) {
	_, svc := workSetup(t, &scriptRunner{}, &fakeWork{}, nil)
	const text = "**issue (blocking):** [bug] it panics\n`a.go:1`\n\nCheck the length.\n\n" +
		"**issue (blocking, ux):** [requirement] AC-2 is not met\n`[pull-request] PR description`\n\nFR-1 asks for it, and UX-3 shows it.\n\nAC-2 is explicit."
	want := []Finding{
		{Label: "issue", Blocking: true, Subject: "it panics", Class: "bug", Anchor: "a.go:1", Discussion: "Check the length."},
		{Label: "issue", Blocking: true, Subject: "AC-2 is not met", Class: "requirement", Anchor: "PR description", Tag: "pull-request",
			Discussion: "FR-1 asks for it, and UX-3 shows it.\n\nAC-2 is explicit.", IDs: []string{"AC-2", "FR-1", "UX-3"}},
	}
	head := changesHeading + " (round 1 of 3)."
	marker := "\n\n" + fmt.Sprintf(reviewMarkerFmt, 4, 3, 1, hashA)
	closing := "\n\n<sub>reviewer · m · 1 turns · 1s · 1 in / 1 out tokens · ~$0.10 · v0.15.0 · [run](https://git/run/1)</sub>\n" +
		usage.Format(usage.Record{Version: usage.Version, RunID: "1", Agent: "reviewer", Outcome: usage.OK})
	// A long non-blocking comment first takes the review over the threshold of the folded layout.
	long := "**suggestion (non-blocking):** rename it\n`b.go:1`\n\n" + strings.Repeat("Clearer. ", commentThreshold/8) + "\n\n" + text
	tests := map[string]reportView{
		"with the marker":            {Lead: head, Full: "\n\n" + text, Tail: marker + closing},
		"without the marker":         {Lead: head, Full: "\n\n" + text, Tail: closing},
		"folded, with the marker":    {Lead: head, TLDR: "- ❌ Two issues.", Full: "\n\n" + long, Tail: marker + closing},
		"folded, without the marker": {Lead: head, TLDR: "- ❌ Two issues.", Full: "\n\n" + long, Tail: closing},
	}
	for name, view := range tests {
		t.Run(name, func(t *testing.T) {
			body := foldReport(view, reportLimit)
			if folded := strings.Contains(body, fullBegin); folded != strings.HasPrefix(name, "folded") {
				t.Fatalf("folded = %t:\n%s", folded, body)
			}
			got, ok, err := svc.BlockingFindings(4, forge.Review{Author: svc.Bot, Body: body})
			if err != nil || !ok || !reflect.DeepEqual(got, want) {
				t.Errorf("BlockingFindings = %+v, %t, %v; want %+v", got, ok, err, want)
			}
		})
	}
}

// TestFindingClassesIsACopy: a caller cannot change the engine's classes.
func TestFindingClassesIsACopy(t *testing.T) {
	FindingClasses()[0] = "changed"
	if got := FindingClasses(); !slices.Equal(got, findingClasses) || got[0] != "bug" {
		t.Errorf("FindingClasses = %v", got)
	}
}
