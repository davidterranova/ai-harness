package dispatch

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// countedRounds writes n changes records on the ticket, as n reviews that requested changes leave
// under the default cap.
func countedRounds(mem *forge.Memory, ticket int64, n int) {
	for i := 1; i <= n; i++ {
		mem.AddComment(ticket, mem.Bot, reviewCountBody(ticket, reviewEvent{Kind: reviewEventChanges, Round: i, Cap: DefaultReviewRounds}))
	}
}

// withReviewRounds sets limits.review_rounds of the service's project; 0 leaves it unset.
func withReviewRounds(svc *Service, n int) {
	if n > 0 {
		svc.States.Project.ReviewRounds = &n
	}
}

// lastReport is the last comment on the issue that is not a review count record: the report of the
// latest run, or the latest reply.
func lastReport(mem *forge.Memory, n int64) string {
	c := mem.Comments[n]
	for i := len(c) - 1; i >= 0; i-- {
		if !reviewCountTag.MatchString(c[i]) {
			return c[i]
		}
	}
	return ""
}

// lastReview is the body of the engine's latest review of the pull request.
func lastReview(t *testing.T, mem *forge.Memory, pull int64) string {
	t.Helper()
	reviews, err := mem.ListReviews(context.Background(), pull)
	if err != nil {
		t.Fatal(err)
	}
	for i := len(reviews) - 1; i >= 0; i-- {
		if reviews[i].Author == mem.Bot {
			return reviews[i].Body
		}
	}
	t.Fatalf("no review by the engine in %+v", reviews)
	return ""
}

func TestReviewRound(t *testing.T) {
	const bot, ticket = "ai-bot", int64(4)
	rec := func(e reviewEvent) string { return reviewCountBody(ticket, e) }
	changes := func(r int) string {
		return rec(reviewEvent{Kind: reviewEventChanges, Round: r, Cap: DefaultReviewRounds})
	}
	approve := rec(reviewEvent{Kind: reviewEventApprove})
	restart := rec(reviewEvent{Kind: reviewEventRestart, Author: "dev", Source: sourceComment, ID: 9})
	tests := []struct {
		name     string
		comments []forge.Comment
		want     int
	}{
		{"no record", nil, 1},
		{"refusals and failures carry a run tag but no record", []forge.Comment{
			{ID: 1, Author: bot, Body: "💸 **Ticket budget reached**\n\n" + runTag("reviewer", 1, 1)},
			{ID: 2, Author: bot, Body: "⏱️ **The job ran out of time**\n\n" + runTag("reviewer", 1, 2)},
			{ID: 3, Author: bot, Body: "**ai-harness**: the `reviewer` agent stopped: no VERDICT\n\n" + runTag("reviewer", 1, 3)},
		}, 1},
		{"comments of older versions", []forge.Comment{
			{ID: 1, Author: bot, Body: "🔎 **The `reviewer` agent reviewed x.**\n\nChanges requested (round 1 of 3).\n\n" + runTag("reviewer", 1, 1)},
			{ID: 2, Author: bot, Body: "🔎 Changes requested, but this was review round 5 of 3\n\n" + runTag("reviewer", 2, 1)},
		}, 1},
		{"one changes record", []forge.Comment{{ID: 1, Author: bot, Body: changes(1)}}, 2},
		{"two changes records", []forge.Comment{{ID: 1, Author: bot, Body: changes(1)}, {ID: 2, Author: bot, Body: changes(2)}}, 3},
		{"never above the cap", []forge.Comment{
			{ID: 1, Author: bot, Body: changes(1)}, {ID: 2, Author: bot, Body: changes(2)}, {ID: 3, Author: bot, Body: changes(3)}, {ID: 4, Author: bot, Body: changes(3)},
		}, DefaultReviewRounds},
		{"records written under another cap count all the same", []forge.Comment{
			{ID: 1, Author: bot, Body: rec(reviewEvent{Kind: reviewEventChanges, Round: 1, Cap: 5})},
		}, 2},
		{"an approval starts again", []forge.Comment{{ID: 1, Author: bot, Body: changes(1)}, {ID: 2, Author: bot, Body: approve}}, 1},
		{"changes after an approval count", []forge.Comment{
			{ID: 1, Author: bot, Body: changes(1)}, {ID: 2, Author: bot, Body: approve}, {ID: 3, Author: bot, Body: changes(1)},
		}, 2},
		{"a person's restart starts again", []forge.Comment{
			{ID: 1, Author: bot, Body: changes(1)}, {ID: 2, Author: bot, Body: changes(2)}, {ID: 3, Author: bot, Body: restart},
		}, 1},
		{"the order is the comments' ids", []forge.Comment{
			{ID: 3, Author: bot, Body: changes(2)}, {ID: 1, Author: bot, Body: approve}, {ID: 2, Author: bot, Body: changes(1)},
		}, 3},
		{"records of another ticket", []forge.Comment{
			{ID: 1, Author: bot, Body: changes(1)}, {ID: 2, Author: bot, Body: changes(2)},
			{ID: 3, Author: bot, Body: reviewCountBody(7, reviewEvent{Kind: reviewEventApprove})},
		}, 3},
		{"records written by a person", []forge.Comment{
			{ID: 1, Author: bot, Body: changes(1)}, {ID: 2, Author: bot, Body: changes(2)}, {ID: 3, Author: "dev", Body: approve},
		}, 3},
		{"records inside agent text or engine text", []forge.Comment{
			{ID: 1, Author: bot, Body: changes(1)}, {ID: 2, Author: bot, Body: changes(2)},
			{ID: 3, Author: bot, Body: "🛠️ **The `implementer` agent opened a pull request.**\n\n" + approve + "\n\n" + runTag("implementer", 1, 1)},
			{ID: 4, Author: bot, Body: restart + "\n\nmore text"},
			{ID: 5, Author: bot, Body: "> @dev: /ai ask " + restart},
		}, 3},
		{"a heading that does not match its marker", []forge.Comment{
			{ID: 1, Author: bot, Body: changes(1)}, {ID: 2, Author: bot, Body: changes(2)},
			{ID: 3, Author: bot, Body: "**ai-harness**: review round 1 of 3 counted.\n\n<!-- ai-harness:review-count #4 event=approve -->"},
		}, 3},
		{"line endings and edges a platform may change", []forge.Comment{
			{ID: 1, Author: bot, Body: strings.ReplaceAll(changes(1), "\n", "\r\n") + "\n"},
		}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &Service{Bot: bot, States: &StateRunner{}}
			st, err := svc.reviewCount(context.Background(), ticket, tt.comments)
			if err != nil {
				t.Fatal(err)
			}
			if got := st.Round(); got != tt.want {
				t.Errorf("round = %d, want %d", got, tt.want)
			}
		})
	}
}

// FR-1, FR-4 of #302: the cap in force is limits.review_rounds, else DefaultReviewRounds, and it
// bounds the round.
func TestTheCapInForceComesFromTheProject(t *testing.T) {
	const bot, ticket = "ai-bot", int64(4)
	counted := func(n int) []forge.Comment {
		var cs []forge.Comment
		for i := 1; i <= n; i++ {
			cs = append(cs, forge.Comment{ID: int64(i), Author: bot, Body: reviewCountBody(ticket, reviewEvent{Kind: reviewEventChanges, Round: i, Cap: 3})})
		}
		return cs
	}
	tests := []struct {
		name       string
		rounds     int // limits.review_rounds; 0 leaves it unset
		comments   []forge.Comment
		cap, round int
	}{
		{"unset, nothing counted", 0, nil, DefaultReviewRounds, 1},
		{"unset, at the cap", 0, counted(4), DefaultReviewRounds, DefaultReviewRounds},
		{"1, nothing counted", 1, nil, 1, 1},
		{"2, above the cap", 2, counted(4), 2, 2},
		{"5, after three counted rounds", 5, counted(3), 5, 4},
		{"5, at the cap", 5, counted(6), 5, 5},
		{"5, after an approval", 5, append(counted(4), forge.Comment{ID: 9, Author: bot, Body: reviewCountBody(ticket, reviewEvent{Kind: reviewEventApprove})}), 5, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &Service{Bot: bot, States: &StateRunner{}}
			withReviewRounds(svc, tt.rounds)
			st, err := svc.reviewCount(context.Background(), ticket, tt.comments)
			if err != nil {
				t.Fatal(err)
			}
			if st.Cap != tt.cap || st.Round() != tt.round {
				t.Errorf("cap %d, round %d; want %d, %d", st.Cap, st.Round(), tt.cap, tt.round)
			}
		})
	}
}

// FR-2 of #302: the ceiling of a grant is limits.max_review_rounds, else DefaultMaxGrantedRounds, and
// it has nothing to do with the cap.
func TestTheGrantCeilingComesFromTheProject(t *testing.T) {
	tests := []struct {
		name            string
		svc             *Service
		ceiling, rounds int
	}{
		{"no project", &Service{}, DefaultMaxGrantedRounds, DefaultReviewRounds},
		{"unset", &Service{States: &StateRunner{}}, DefaultMaxGrantedRounds, DefaultReviewRounds},
		{"set, the cap unset", &Service{States: &StateRunner{Project: project.Config{MaxReviewRounds: ptrInt(2)}}}, 2, DefaultReviewRounds},
		{"both set, the ceiling below the cap", &Service{States: &StateRunner{Project: project.Config{ReviewRounds: ptrInt(6), MaxReviewRounds: ptrInt(1)}}}, 1, 6},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.svc.grantCeiling(); got != tt.ceiling {
				t.Errorf("grantCeiling = %d, want %d", got, tt.ceiling)
			}
			if got := tt.svc.reviewRounds(); got != tt.rounds {
				t.Errorf("reviewRounds = %d, want %d", got, tt.rounds)
			}
		})
	}
}

func ptrInt(n int) *int { return &n }

// nextRound is the round of the ticket's next review.
func nextRound(t *testing.T, svc *Service, comments []forge.Comment, ticket int64) int {
	t.Helper()
	st, err := svc.reviewCount(context.Background(), ticket, comments)
	if err != nil {
		t.Fatal(err)
	}
	return st.Round()
}

// Every record the writer makes is read back as its own kind.
func TestReviewCountBodiesReadBack(t *testing.T) {
	for _, e := range []reviewEvent{
		{Kind: reviewEventChanges, Round: 1, Cap: DefaultReviewRounds},
		{Kind: reviewEventChanges, Round: DefaultReviewRounds, Cap: DefaultReviewRounds},
		{Kind: reviewEventChanges, Round: 12, Cap: 12},
		{Kind: reviewEventApprove},
		{Kind: reviewEventRestart, Author: "dev", Source: sourceComment, ID: 12},
		{Kind: reviewEventRestart, Author: "a.b-c_d", Source: sourceReview, ID: 34},
		{Kind: reviewEventRestart, Author: "some-app[bot]", Source: sourceComment, ID: 56},
		{Kind: reviewEventGrant, Author: "dev", Rounds: 2, Cmd: 6900, On: 41, Flags: true},
		{Kind: reviewEventGrant, Author: "a.b-c_d", Rounds: 1, Cmd: 7, On: 4, Flags: true},
		{Kind: reviewEventGrant, Author: "dev", Rounds: 2, Cmd: 8, On: 4, Model: "claude-opus-5-5", Effort: "max", Flags: true},
		{Kind: reviewEventGrant, Author: "dev", Rounds: 2, Cmd: 8, On: 4, Effort: "low", Flags: true},
	} {
		c := forge.Comment{ID: 1, Author: "ai-bot", Body: reviewCountBody(4, e)}
		got, ok := reviewRecord(c, "ai-bot", 4)
		if !ok || got.Kind != e.Kind {
			t.Errorf("reviewRecord(%q) = %+v, %t, want %q", c.Body, got, ok, e.Kind)
		}
		if e.Kind == reviewEventGrant && got != e {
			t.Errorf("grant read back as %+v, want %+v", got, e)
		}
	}
}

// FR-10, TD-2: the grant record names the person, the rounds and the command, says "round" for one.
func TestTheGrantRecordReads(t *testing.T) {
	two := reviewCountBody(4, reviewEvent{Kind: reviewEventGrant, Author: "alice", Rounds: 2, Cmd: 6900, On: 41})
	want := "**ai-harness**: @alice granted 2 more review rounds by a command on #41; the review count starts again.\n\n<!-- ai-harness:review-count #4 event=grant rounds=2 cmd=6900 on=41 model= effort= -->"
	if two != want {
		t.Errorf("record:\n%s\nwant:\n%s", two, want)
	}
	// A record of an engine before the model and effort were recorded still reads, without them.
	legacy := strings.Replace(want, " model= effort=", "", 1)
	if e, ok := reviewRecord(forge.Comment{ID: 1, Author: "ai-bot", Body: legacy}, "ai-bot", 4); !ok || e.Kind != reviewEventGrant || e.Flags || e.Rounds != 2 || e.Cmd != 6900 || e.On != 41 {
		t.Errorf("legacy record read as %+v, %t", e, ok)
	}
	if one := reviewCountBody(4, reviewEvent{Kind: reviewEventGrant, Author: "alice", Rounds: 1, Cmd: 1, On: 4}); !strings.Contains(one, "1 more review round by") {
		t.Errorf("record of one round: %s", one)
	}
	for name, c := range map[string]forge.Comment{
		"quoted":           {ID: 1, Author: "ai-bot", Body: "> " + two},
		"inside a report":  {ID: 1, Author: "ai-bot", Body: "report\n\n" + two},
		"neutralised":      {ID: 1, Author: "ai-bot", Body: neutralise(two)},
		"by a person":      {ID: 1, Author: "dev", Body: two},
		"of another issue": {ID: 1, Author: "ai-bot", Body: reviewCountBody(7, reviewEvent{Kind: reviewEventGrant, Author: "alice", Rounds: 2, Cmd: 6900, On: 41})},
	} {
		if e, ok := reviewRecord(c, "ai-bot", 4); ok {
			t.Errorf("%s: read as a record %+v", name, e)
		}
	}
}

// FR-11, FR-13, FR-14, TD-5, AC-11 to AC-13, AC-25, AC-26: the cap in force after a grant.
func TestTheCapInForceAfterAGrant(t *testing.T) {
	const ticket = int64(4)
	changes := func(r int) string {
		return reviewCountBody(ticket, reviewEvent{Kind: reviewEventChanges, Round: r, Cap: 3})
	}
	grant := func(n int, cmd int64) string {
		return reviewCountBody(ticket, reviewEvent{Kind: reviewEventGrant, Author: "dev", Rounds: n, Cmd: cmd, On: ticket})
	}
	stop := []string{changes(1), changes(2), changes(3)}
	tests := []struct {
		name      string
		commands  []string // dev's comments, before the records
		records   []string
		ceiling   int // limits.max_review_rounds; 0 leaves it unset
		cap, cnt  int
		stopped   bool
		forgedLog bool
	}{
		{"stopped at the default cap", nil, stop, 0, 3, 3, true, false},
		{"a grant of 2 starts the count with 2 as the cap", []string{"/ai retry --rounds 2"}, append(stop, grant(2, 1)), 0, 2, 0, false, false},
		{"the first counted review after it goes on", []string{"/ai retry --rounds 2"}, append(stop, grant(2, 1), changes(1)), 0, 2, 1, false, false},
		{"the second stops", []string{"/ai retry --rounds 2"}, append(stop, grant(2, 1), changes(1), changes(2)), 0, 2, 2, true, false},
		{"a restart brings back the repository's cap", []string{"/ai retry --rounds 2"},
			append(stop, grant(2, 1), changes(1), reviewCountBody(ticket, reviewEvent{Kind: reviewEventRestart, Author: "dev", Source: sourceComment, ID: 9})), 0, 3, 0, false, false},
		{"an approval brings back the repository's cap", []string{"/ai retry --rounds 2"},
			append(stop, grant(2, 1), reviewCountBody(ticket, reviewEvent{Kind: reviewEventApprove})), 0, 3, 0, false, false},
		{"a grant above a lowered ceiling counts as the ceiling", []string{"/ai retry --rounds 5"}, append(stop, grant(5, 1)), 3, 3, 0, false, false},
		{"a grant whose command gives other rounds is ignored", []string{"/ai retry --rounds 1"}, append(stop, grant(4, 1)), 0, 3, 3, true, true},
		{"a grant whose command is no retry is ignored", []string{"/ai fix --rounds 2 x"}, append(stop, grant(2, 1)), 0, 3, 3, true, true},
		{"a grant naming no comment is ignored", nil, append(stop, grant(2, 77)), 0, 3, 3, true, true},
		{"a second grant in a row does not count", []string{"/ai retry --rounds 2", "/ai retry --rounds 4"}, append(stop, grant(2, 1), grant(4, 2)), 0, 2, 0, false, false},
		{"a grant after a forged one counts", []string{"/ai retry --rounds 2"}, append(stop, grant(4, 77), grant(2, 1)), 0, 2, 0, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, svc := setup(t, &fakeRunner{})
			svc.States = &StateRunner{}
			if tt.ceiling > 0 {
				svc.States.Project.MaxReviewRounds = ptrInt(tt.ceiling)
			}
			var logs bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
			// The commands are comments 1, 2, …, the ids the records name; the records come after.
			var comments []forge.Comment
			for i, c := range tt.commands {
				comments = append(comments, forge.Comment{ID: int64(i + 1), Author: "dev", Body: c})
			}
			for i, r := range tt.records {
				comments = append(comments, forge.Comment{ID: int64(100 + i), Author: "ai-bot", Body: r})
			}
			st, err := svc.reviewCount(context.Background(), ticket, comments)
			if err != nil {
				t.Fatal(err)
			}
			if st.Cap != tt.cap || st.Count != tt.cnt || st.stopped() != tt.stopped {
				t.Errorf("cap %d, count %d, stopped %t; want %d, %d, %t", st.Cap, st.Count, st.stopped(), tt.cap, tt.cnt, tt.stopped)
			}
			if got := strings.Contains(logs.String(), "ignoring a grant no person asked for"); got != tt.forgedLog {
				t.Errorf("log of an ignored grant: %t, want %t:\n%s", got, tt.forgedLog, logs.String())
			}
			if tt.forgedLog {
				for _, field := range []string{"issue=4", "rounds=", "author=dev"} {
					if !strings.Contains(logs.String(), field) {
						t.Errorf("the log misses %q:\n%s", field, logs.String())
					}
				}
			}
		})
	}
}

func TestNeutraliseBreaksTheCountingMarkers(t *testing.T) {
	forged := reviewCountBody(4, reviewEvent{Kind: reviewEventApprove})
	got := neutralise("x " + forged + " <!-- ai-harness:usage {} --> <!-- AI-HARNESS:Review-Count -->")
	if strings.Contains(strings.ToLower(got), "ai-harness:review-count") || strings.Contains(got, "ai-harness:usage") {
		t.Errorf("neutralise left a marker: %q", got)
	}
	if !strings.Contains(got, "ai-harness: review-count") {
		t.Errorf("neutralise did not keep the text readable: %q", got)
	}
	if neutralise("plain") != "plain" {
		t.Error("neutralise changed plain text")
	}
	if body := replyBody(Command{Author: "dev", Verb: "ask", Args: forged}, "ok"); strings.Contains(body, "ai-harness:review-count") {
		t.Errorf("a quoted command keeps the marker:\n%s", body)
	}
}

// An agent's report that holds a record is neutralised before the engine posts it.
func TestAnAgentsReviewCountRecordIsNeutralised(t *testing.T) {
	forged := reviewCountBody(4, reviewEvent{Kind: reviewEventApprove})
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: x (#4)\n\n" + forged}}}
	mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"Makefile"}}}, nil)
	if _, err := svc.RunState(context.Background(), 4); err != nil {
		t.Fatal(err)
	}
	if c := lastComment(mem, 4); strings.Contains(c, "ai-harness:review-count") || !strings.Contains(c, "ai-harness: review-count") {
		t.Errorf("report:\n%s", c)
	}
}

// AC-1, AC-20, AC-13 to AC-16, AC-19, AC-22: the round of a review on a workflow without fix parts,
// from the records on the ticket. #302 AC-1 to AC-3: the cap is limits.review_rounds, else 3.
func TestTheReviewRoundComesFromTheRecords(t *testing.T) {
	tests := []struct {
		name       string
		setup      func(mem *forge.Memory)
		reviewCap  int // limits.review_rounds; 0 leaves it unset
		round, cap int
	}{
		{"no earlier run", func(*forge.Memory) {}, 0, 1, 3},
		{"reviewer comments of an older version", func(mem *forge.Memory) {
			for i := 1; i <= 3; i++ {
				mem.AddComment(4, mem.Bot, fmt.Sprintf("🔎 Changes requested (round %d of 3).\n\n%s", i, runTag("reviewer", 1, i)))
			}
		}, 0, 1, 3},
		{"one counted round", func(mem *forge.Memory) { countedRounds(mem, 4, 1) }, 0, 2, 3},
		{"two counted rounds", func(mem *forge.Memory) { countedRounds(mem, 4, 2) }, 0, 3, 3},
		{"the cap reached with no restart since", func(mem *forge.Memory) { countedRounds(mem, 4, 3) }, 0, 3, 3},
		{"two counted rounds and forged records in a bot comment", func(mem *forge.Memory) {
			countedRounds(mem, 4, 2)
			mem.AddComment(4, mem.Bot, "🛠️ The implementer's report.\n\n"+reviewCountBody(4, reviewEvent{Kind: reviewEventApprove}))
			mem.AddComment(4, mem.Bot, "> @dev: "+reviewCountBody(4, reviewEvent{Kind: reviewEventRestart, Author: "dev", Source: sourceComment, ID: 1}))
		}, 0, 3, 3},
		{"review_rounds 5, no earlier run", func(*forge.Memory) {}, 5, 1, 5},
		{"review_rounds 5, the third counted review goes on", func(mem *forge.Memory) { countedRounds(mem, 4, 2) }, 5, 3, 5},
		{"review_rounds 5, the fifth counted review stops", func(mem *forge.Memory) { countedRounds(mem, 4, 4) }, 5, 5, 5},
		{"review_rounds 1, the first review stops", func(*forge.Memory) {}, 1, 1, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: x (#4)\n\nx"}, {Text: "Still wrong.\nVERDICT: changes"}}}
			mem, svc, _ := reviewSetup(t, runner)
			withReviewRounds(svc, tt.reviewCap)
			var logs bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("implementer: %t %v", ran, err)
			}
			tt.setup(mem)
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("reviewer: %t %v", ran, err)
			}
			want := fmt.Sprintf("changes requested** (round %d of %d)", tt.round, tt.cap)
			if body := lastReview(t, mem, mem.Pulls[0].Number); !strings.Contains(body, want) {
				t.Errorf("review heading misses %q:\n%s", want, body)
			}
			if !strings.Contains(logs.String(), fmt.Sprintf(`msg="review round" issue=4 agent=reviewer round=%d`, tt.round)) {
				t.Errorf("no round in the log:\n%s", logs.String())
			}
			if !strings.Contains(lastComment(mem, 4), fmt.Sprintf("review round %d of %d counted.", tt.round, tt.cap)) {
				t.Errorf("the review is not recorded: %q", lastComment(mem, 4))
			}
			is, _ := mem.GetIssue(ctx, 4)
			atCap := tt.round == tt.cap
			if atCap != (status(mem, 4) == "status/in-review" && is.HasLabel("ai/needs-input")) {
				t.Errorf("round %d: status %s, labels %v", tt.round, status(mem, 4), is.Labels)
			}
			if !atCap && status(mem, 4) != "status/in-progress" {
				t.Errorf("round %d of %d: the loop did not go on, status %s", tt.round, tt.cap, status(mem, 4))
			}
			if atCap {
				report := lastReport(mem, 4)
				for _, w := range []string{fmt.Sprintf("review round %d of %d", tt.round, tt.cap), "`/ai fix <what to do>`", "starts the review count again"} {
					if !strings.Contains(report, w) {
						t.Errorf("the stop message misses %q:\n%s", w, report)
					}
				}
			}
		})
	}
}

// AC-2, AC-3, AC-4: a reviewer run that posted no review spends no round.
func TestAReviewerRunWithoutAReviewIsNoRound(t *testing.T) {
	tests := []struct {
		name    string
		replies []agent.Result
		refuse  func(t *testing.T, mem *forge.Memory, svc *Service) (undo func())
	}{
		{"ticket budget refusal", nil, func(_ *testing.T, mem *forge.Memory, svc *Service) func() {
			budget := 1.0
			svc.States.Project.TicketBudgetUSD = &budget
			mem.AddComment(4, mem.Bot, "spent\n\n<sub>implementer · m · 9 turns · 3s · 1 in / 2 out tokens · ~$5.00 · [run](https://git/run/2)</sub>")
			return func() { budget = 100 }
		}},
		{"job out of time", nil, func(_ *testing.T, _ *forge.Memory, svc *Service) func() {
			clock := withJobDeadline(svc)
			clock.t = jobStart.Add(51 * time.Minute)
			return func() { svc.Deadline = clock.t.Add(50 * time.Minute) }
		}},
		{"no verdict", []agent.Result{{Text: "I have thoughts."}}, func(*testing.T, *forge.Memory, *Service) func() { return func() {} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			replies := append([]agent.Result{{Text: "COMMIT: x (#4)\n\nx"}}, tt.replies...)
			runner := &scriptRunner{replies: append(replies, agent.Result{Text: "Still wrong.\nVERDICT: changes"})}
			mem, svc, _ := reviewSetup(t, runner)
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("implementer: %t %v", ran, err)
			}
			undo := tt.refuse(t, mem, svc)
			if _, err := svc.RunState(ctx, 4); err != nil {
				t.Fatal(err)
			}
			if is, _ := mem.GetIssue(ctx, 4); !is.HasLabel("ai/failed") {
				t.Fatalf("the first reviewer run did not stop: labels %v", is.Labels)
			}
			undo()
			mem.AddComment(4, "dev", "/ai retry")
			if _, err := svc.HandleIssue(ctx, 4); err != nil {
				t.Fatal(err)
			}
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("reviewer after the retry: %t %v", ran, err)
			}
			if body := lastReview(t, mem, mem.Pulls[0].Number); !strings.Contains(body, "round 1 of 3") {
				t.Errorf("review:\n%s", body)
			}
		})
	}
}

// AC-6: an approval starts the count again.
func TestAnApprovalStartsTheCountAgain(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "COMMIT: x (#4)\n\nx"}, {Text: "Wrong.\nVERDICT: changes"},
		{Text: "COMMIT: y (#4)\n\ny"}, {Text: "Fine.\nVERDICT: approve"},
		{Text: "Wrong again.\nVERDICT: changes"},
	}}
	mem, svc, _ := reviewSetup(t, runner)
	for i := 0; i < 4; i++ {
		if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
			t.Fatalf("run %d: %t %v", i, ran, err)
		}
	}
	if !strings.Contains(lastComment(mem, 4), "the reviewer approved; the review count starts again") {
		t.Fatalf("the approval is not recorded: %q", lastComment(mem, 4))
	}
	mem.AddComment(4, "dev", "/ai retry")
	if _, err := svc.HandleIssue(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("reviewer after the retry: %t %v", ran, err)
	}
	if body := lastReview(t, mem, mem.Pulls[0].Number); !strings.Contains(body, "round 1 of 3") {
		t.Errorf("review:\n%s", body)
	}
}

// AC-9, AC-10, AC-18: on a workflow without fix parts, a person who sends the ticket back starts the
// count again; a person's review from before the ticket entered review does not.
func TestAPersonWhoSendsTheTicketBackStartsTheCountAgain(t *testing.T) {
	tests := []struct {
		name  string
		send  func(t *testing.T, mem *forge.Memory, svc *Service, pr forge.PullRequest)
		round int
	}{
		{"/ai fix", func(t *testing.T, mem *forge.Memory, svc *Service, _ forge.PullRequest) {
			mem.AddComment(4, "dev", "/ai fix rename the target")
			if _, err := svc.HandleIssue(context.Background(), 4); err != nil {
				t.Fatal(err)
			}
		}, 1},
		{"a request-changes review", func(t *testing.T, mem *forge.Memory, svc *Service, pr forge.PullRequest) {
			mem.AddReview(pr.Number, "dev", forge.ReviewRequestChanges, "Rename the target.")
			if moved, err := svc.Rework(context.Background(), 4); err != nil || !moved {
				t.Fatalf("Rework = %t, %v", moved, err)
			}
		}, 1},
		{"a review from before the ticket entered review", func(t *testing.T, mem *forge.Memory, svc *Service, pr forge.PullRequest) {
			ctx := context.Background()
			if err := mem.AddIssueLabels(ctx, 4, []string{"status/in-progress"}); err != nil {
				t.Fatal(err)
			}
			mem.AddReview(pr.Number, "dev", forge.ReviewRequestChanges, "Too early.")
			if err := mem.AddIssueLabels(ctx, 4, []string{"status/in-review"}); err != nil {
				t.Fatal(err)
			}
			if moved, err := svc.Rework(ctx, 4); err != nil || moved {
				t.Fatalf("Rework = %t, %v", moved, err)
			}
		}, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{replies: []agent.Result{
				{Text: "COMMIT: x (#4)\n\nx"}, {Text: "Wrong.\nVERDICT: changes"},
				{Text: "COMMIT: y (#4)\n\ny"}, {Text: "Wrong.\nVERDICT: changes"},
				{Text: "COMMIT: z (#4)\n\nz"},
			}}
			mem, svc, _ := reviewSetup(t, runner)
			for i := 0; i < 5; i++ { // two counted rounds, and the ticket back in review
				if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
					t.Fatalf("run %d: %t %v", i, ran, err)
				}
			}
			tt.send(t, mem, svc, mem.Pulls[0])
			if status(mem, 4) == "status/in-progress" {
				runner.replies = append(runner.replies, agent.Result{Text: "COMMIT: w (#4)\n\nw"})
				if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
					t.Fatalf("implementer: %t %v", ran, err)
				}
			}
			runner.replies = append(runner.replies, agent.Result{Text: "Wrong.\nVERDICT: changes"})
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("reviewer: %t %v", ran, err)
			}
			want := fmt.Sprintf("round %d of 3", tt.round)
			if body := lastReview(t, mem, mem.Pulls[0].Number); !strings.Contains(body, want) {
				t.Errorf("review misses %q:\n%s", want, body)
			}
		})
	}
}

// backInReview moves #5 back to In Review, as the engine does once the fix part is done.
func backInReview(t *testing.T, mem *forge.Memory) {
	t.Helper()
	if err := mem.AddIssueLabels(context.Background(), 5, []string{"status/in-review"}); err != nil {
		t.Fatal(err)
	}
}

// partTitled reports whether #5 has a part with the title.
func partTitled(mem *forge.Memory, title string) bool {
	parts, _ := mem.ListParts(context.Background(), 5)
	for _, p := range parts {
		if p.Title == title {
			return true
		}
	}
	return false
}

// AC-7, AC-8, AC-17: on a workflow with fix parts, a person's request that opened a fix part starts
// the count again; one that an open fix round turned away does not.
func TestAPersonsFixPartStartsTheCountAgain(t *testing.T) {
	tests := []struct {
		name  string
		send  func(t *testing.T, mem *forge.Memory, svc *Service, pr forge.PullRequest)
		round int
	}{
		{"/ai fix", func(t *testing.T, mem *forge.Memory, svc *Service, _ forge.PullRequest) {
			command(t, mem, svc, "/ai fix export closed cards too")
		}, 1},
		{"a request-changes review", func(t *testing.T, mem *forge.Memory, svc *Service, pr forge.PullRequest) {
			mem.AddReview(pr.Number, "dev", forge.ReviewRequestChanges, "The export is wrong.")
			if moved, err := svc.Rework(context.Background(), 5); err != nil || !moved {
				t.Fatalf("Rework = %t, %v", moved, err)
			}
		}, 1},
		{"/ai fix turned away by an open fix round", func(t *testing.T, mem *forge.Memory, svc *Service, _ forge.PullRequest) {
			events, _ := mem.LabelEvents(context.Background(), 5)
			mem.AddComment(5, mem.Bot, "claim\n\n"+fmt.Sprintf(fixRoundFmt, 5, entryID(events, "status/in-review"), sourceReview, 999))
			if reply := command(t, mem, svc, "/ai fix export closed cards too"); !strings.Contains(reply, "already open") {
				t.Fatalf("reply %q", reply)
			}
			if err := mem.AddIssueLabels(context.Background(), 5, []string{"status/split"}); err != nil {
				t.Fatal(err)
			}
		}, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc := v8Setup(t, &scriptRunner{replies: []agent.Result{{Text: fixReview}}}, &fakeWork{})
			pr := splitParent(t, mem, parentBranchOf5)
			countedRounds(mem, 5, 2)

			tt.send(t, mem, svc, pr)
			backInReview(t, mem)
			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("reviewer: %t %v", ran, err)
			}
			want := fmt.Sprintf("round %d of 3", tt.round)
			if body := lastReview(t, mem, pr.Number); !strings.Contains(body, want) {
				t.Errorf("review misses %q:\n%s", want, body)
			}
		})
	}
}

// AC-11, AC-12: below the cap a changes review opens a fix part titled with its round; at the cap none.
func TestTheFixPartTitleCarriesTheRound(t *testing.T) {
	ctx := context.Background()
	mem, svc := v8Setup(t, &scriptRunner{replies: []agent.Result{{Text: fixReview}}}, &fakeWork{})
	splitParent(t, mem, parentBranchOf5)
	countedRounds(mem, 5, 1)
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("reviewer: %t %v", ran, err)
	}
	if part := onlyPart(t, mem); part.Title != "Review round 2 of #5: changes requested" {
		t.Errorf("part title %q", part.Title)
	}
}

// #302 AC-1 to AC-3 on a workflow with fix parts: the third counted review stops at the default cap,
// and opens a fix part titled with its round under limits.review_rounds: 5.
func TestTheCapFromTheProjectOnAWorkflowWithFixParts(t *testing.T) {
	tests := []struct {
		name      string
		reviewCap int // limits.review_rounds; 0 leaves it unset
		counted   int
		heading   string
		part      string // the fix part's title; "" when the ticket stops
	}{
		{"unset: the third review stops", 0, 2, "(round 3 of 3)", ""},
		{"5: the third review goes on", 5, 2, "(round 3 of 5)", "Review round 3 of #5: changes requested"},
		{"5: the fifth review stops", 5, 4, "(round 5 of 5)", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc := v8Setup(t, &scriptRunner{replies: []agent.Result{{Text: fixReview}}}, &fakeWork{})
			withReviewRounds(svc, tt.reviewCap)
			pr := splitParent(t, mem, parentBranchOf5)
			countedRounds(mem, 5, tt.counted)
			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("reviewer: %t %v", ran, err)
			}
			if body := lastReview(t, mem, pr.Number); !strings.Contains(body, tt.heading) {
				t.Errorf("review heading misses %q:\n%s", tt.heading, body)
			}
			is, _ := mem.GetIssue(ctx, 5)
			if tt.part == "" {
				if !is.HasLabel("ai/needs-input") || partTitles(t, mem) != "" {
					t.Errorf("did not stop: labels %v, parts %q", is.Labels, partTitles(t, mem))
				}
				return
			}
			if is.HasLabel("ai/needs-input") || !partTitled(mem, tt.part) {
				t.Errorf("did not go on: labels %v, parts %q", is.Labels, partTitles(t, mem))
			}
		})
	}
}

// AC-5, EC-4: a review that requested changes counts once even when the run fails after it, and
// `/ai retry` finishes the fix round without spending a round.
func TestAChangesReviewCountsWhenTheRunFailsAfterIt(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: fixReview}}}
	mem, svc := v8Setup(t, runner, &fakeWork{})
	splitParent(t, mem, parentBranchOf5)
	flaky := &blockFails{Memory: mem, fail: true}
	svc.T = flaky

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if is, _ := mem.GetIssue(ctx, 5); !is.HasLabel("ai/failed") {
		t.Fatalf("labels %v", is.Labels)
	}
	comments, _ := mem.ListComments(ctx, 5)
	if got := nextRound(t, svc, comments, 5); got != 2 {
		t.Errorf("after the failed run, the next round is %d, want 2", got)
	}

	flaky.fail = false
	command(t, mem, svc, "/ai retry")
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState after the retry = %t, %v", ran, err)
	}
	comments, _ = mem.ListComments(ctx, 5)
	if got := nextRound(t, svc, comments, 5); got != 2 || len(runner.tasks) != 1 {
		t.Errorf("after the retry: next round %d, reviewer runs %d; want 2 and 1", got, len(runner.tasks))
	}
}

// FR-5, EC-4: a person's fix round that stopped midway starts the count again once `/ai retry`
// finishes it, and only then.
func TestAPersonsFixRoundFinishedByRetryStartsTheCountAgain(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: fixReview}}}
	mem, svc := v8Setup(t, runner, &fakeWork{})
	pr := splitParent(t, mem, parentBranchOf5)
	countedRounds(mem, 5, 2)
	flaky := &blockFails{Memory: mem, fail: true}
	svc.T = flaky

	if reply := command(t, mem, svc, "/ai fix export closed cards too"); !strings.Contains(reply, "The fix round stopped") {
		t.Fatalf("reply %q", reply)
	}
	restarts := func() int {
		comments, _ := mem.ListComments(ctx, 5)
		n := 0
		for _, c := range comments {
			if e, ok := reviewRecord(c, mem.Bot, 5); ok && e.Kind == reviewEventRestart {
				n++
			}
		}
		return n
	}
	if got := restarts(); got != 0 {
		t.Fatalf("a stopped fix round recorded %d restarts, want 0", got)
	}

	flaky.fail = false
	command(t, mem, svc, "/ai retry")
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState after the retry = %t, %v", ran, err)
	}
	if got := restarts(); got != 1 {
		t.Fatalf("the finished fix round recorded %d restarts, want 1", got)
	}
	if len(runner.tasks) != 0 {
		t.Fatalf("the reviewer ran %d times to finish the round", len(runner.tasks))
	}

	backInReview(t, mem)
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("reviewer: %t %v", ran, err)
	}
	if body := lastReview(t, mem, pr.Number); !strings.Contains(body, "round 1 of 3") {
		t.Errorf("review misses %q:\n%s", "round 1 of 3", body)
	}
}

// AC-21: the history of #249, as the engine records it now: changes with a part, changes with a part,
// a budget refusal, an approval, then a person's `/ai fix` that opened a part. The next changes review
// is round 1, and its fix part opens.
func TestTheHistoryOf249EndsInRoundOne(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: fixReview}, {Text: fixReview}, {Text: "Fine.\nVERDICT: approve"}, {Text: fixReview},
	}}
	mem, svc := v8Setup(t, runner, &fakeWork{})
	splitParent(t, mem, parentBranchOf5)
	run := func(step string) {
		t.Helper()
		if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
			t.Fatalf("%s: %t %v", step, ran, err)
		}
	}

	run("round 1")
	backInReview(t, mem)
	run("round 2")
	backInReview(t, mem)
	if !partTitled(mem, "Review round 1 of #5: changes requested") || !partTitled(mem, "Review round 2 of #5: changes requested") {
		t.Fatal("the first two rounds did not open their parts")
	}

	budget := 1.0
	svc.States.Project.TicketBudgetUSD = &budget
	mem.AddComment(5, mem.Bot, "spent\n\n<sub>implementer · m · 9 turns · 3s · 1 in / 2 out tokens · ~$5.00 · [run](https://git/run/2)</sub>")
	run("budget refusal")
	if len(runner.tasks) != 2 {
		t.Fatalf("the reviewer ran past the budget: %d runs", len(runner.tasks))
	}
	budget = 100
	command(t, mem, svc, "/ai retry")
	run("approval")
	command(t, mem, svc, "/ai fix one more change")
	if !partTitled(mem, "Changes requested on #5 by @dev") {
		t.Fatal("the person's fix part did not open")
	}
	backInReview(t, mem)
	run("the review that hit the cap before")

	if !partTitled(mem, "Review round 1 of #5: changes requested") || strings.Count(partTitles(t, mem), "Review round 1 of #5") != 2 {
		t.Errorf("the last review did not open a round-1 fix part")
	}
	if is, _ := mem.GetIssue(ctx, 5); is.HasLabel("ai/needs-input") {
		t.Errorf("labels %v", is.Labels)
	}
}

// partTitles joins the titles of #5's parts, one a line.
func partTitles(t *testing.T, mem *forge.Memory) string {
	t.Helper()
	parts, err := mem.ListParts(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Title + "\n")
	}
	return b.String()
}
