package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// stopped is #5 stopped at the review round cap: the reviewer's third counted review requested
// changes. It returns the forge, the service, the runner (one reviewer run so far) and the pull request.
type stopped func(t *testing.T) (*forge.Memory, *Service, *scriptRunner, forge.PullRequest)

// stoppedWithFixParts is #5 on feature@8, a split parent whose own pull request the reviewer reviews:
// a review below the cap opens a fix part.
func stoppedWithFixParts(t *testing.T) (*forge.Memory, *Service, *scriptRunner, forge.PullRequest) {
	t.Helper()
	runner := &scriptRunner{replies: []agent.Result{{Text: fixReview}}}
	mem, svc := v8Setup(t, runner, &fakeWork{})
	pr := splitParent(t, mem, parentBranchOf5)
	countedRounds(mem, 5, 2)
	stopAtTheCap(t, mem, svc)
	return mem, svc, runner, pr
}

// stoppedWithoutFixParts is #5 on feature@7 with a pull request of its own: a review below the cap
// sends the ticket back to In Progress.
func stoppedWithoutFixParts(t *testing.T) (*forge.Memory, *Service, *scriptRunner, forge.PullRequest) {
	t.Helper()
	runner := &scriptRunner{replies: []agent.Result{{Text: "**issue (blocking):** the export drops closed cards\n`export.go:12`\n\nKeep them.\n\nVERDICT: changes"}}}
	mem, svc := v7Setup(t, runner, "status/in-review", &fakeWork{changed: [][]string{{"export.go"}}})
	pr := ownPull(t, mem)
	countedRounds(mem, 5, 2)
	stopAtTheCap(t, mem, svc)
	return mem, svc, runner, pr
}

// ownPull is #5's pull request from its own branch.
func ownPull(t *testing.T, mem *forge.Memory) forge.PullRequest {
	t.Helper()
	ctx := context.Background()
	if err := mem.CreateBranch(ctx, "main", "ai/5-issue-5", "feat: x (#5)", map[string]string{"export.go": "x"}); err != nil {
		t.Fatal(err)
	}
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/5-issue-5", Base: "main", Title: "feat: x", Body: "Closes #5"})
	if err != nil {
		t.Fatal(err)
	}
	return pr
}

// stopAtTheCap runs the reviewer on #5, whose review is the last one the cap allows.
func stopAtTheCap(t *testing.T, mem *forge.Memory, svc *Service) {
	t.Helper()
	if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
		t.Fatalf("reviewer: %t %v", ran, err)
	}
	if is, _ := mem.GetIssue(context.Background(), 5); !is.HasLabel(labelNeedsInput) || status(mem, 5) != "status/in-review" {
		t.Fatalf("not stopped at the cap: status %s, labels %v", status(mem, 5), is.Labels)
	}
}

// recordsOf counts #5's review count records of a kind.
func recordsOf(mem *forge.Memory, kind string) int {
	comments, _ := mem.ListComments(context.Background(), 5)
	n := 0
	for _, c := range comments {
		if e, ok := reviewRecord(c, mem.Bot, 5); ok && e.Kind == kind {
			n++
		}
	}
	return n
}

// countOf is #5's review count.
func countOf(t *testing.T, svc *Service, mem *forge.Memory) reviewState {
	t.Helper()
	comments, _ := mem.ListComments(context.Background(), 5)
	st, err := svc.reviewCount(context.Background(), 5, comments)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// labelsOf is #5's labels, sorted.
func labelsOf(t *testing.T, mem *forge.Memory) string {
	t.Helper()
	is, err := mem.GetIssue(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	labels := slices.Clone(is.Labels)
	slices.Sort(labels)
	return strings.Join(labels, ",")
}

// markersOn counts the bot's comments on #5 that hold a marker.
func markersOn(mem *forge.Memory, marker string) int {
	comments, _ := mem.ListComments(context.Background(), 5)
	n := 0
	for _, c := range comments {
		if c.Author == mem.Bot && strings.Contains(c.Body, marker) {
			n++
		}
	}
	return n
}

// FR-5, FR-10 to FR-12, FR-18, TD-4, TD-6, NFR-4, NFR-6; AC-6 to AC-10, AC-14, AC-53: a grant on a
// ticket stopped at the cap, on the ticket and on its pull request, with and without fix parts.
func TestAGrantActsOnTheReviewAtTheCap(t *testing.T) {
	tests := []struct {
		name     string
		stop     stopped
		fixParts bool
		onPull   bool
		reply    []string
	}{
		{"fix parts, on the ticket", stoppedWithFixParts, true, false, []string{"fix part #", "**Split**", "this ticket"}},
		{"fix parts, on the pull request", stoppedWithFixParts, true, true, []string{"fix part #", "ticket #5"}},
		{"no fix parts, on the ticket", stoppedWithoutFixParts, false, false, []string{"goes back to **In Progress**", "this ticket"}},
		{"no fix parts, on the pull request", stoppedWithoutFixParts, false, true, []string{"goes back to **In Progress**", "ticket #5"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc, runner, pr := tt.stop(t)
			var logs bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
			on := int64(5)
			if tt.onPull {
				on = pr.Number
			}
			reply := commandOn(t, mem, svc, on, "/ai retry --rounds 2")

			for _, want := range append([]string{"@dev granted", "2 more review rounds"}, tt.reply...) {
				if !strings.Contains(reply, want) {
					t.Errorf("reply misses %q:\n%s", want, reply)
				}
			}
			if want := fmt.Sprintf("@dev granted 2 more review rounds by a command on #%d", on); !someComment(mem, 5, want) {
				t.Errorf("no grant record %q on the ticket: %v", want, mem.Comments[5])
			}
			if recordsOf(mem, reviewEventGrant) != 1 || recordsOf(mem, reviewEventRestart) != 0 {
				t.Errorf("records: %d grants, %d restarts; want 1 and 0", recordsOf(mem, reviewEventGrant), recordsOf(mem, reviewEventRestart))
			}
			if st := countOf(t, svc, mem); st.Cap != 2 || st.Count != 0 || st.Last.Kind != reviewEventGrant {
				t.Errorf("count after the grant: %+v", st)
			}
			is, _ := mem.GetIssue(ctx, 5)
			if is.HasLabel(labelNeedsInput) {
				t.Errorf("labels %v", is.Labels)
			}
			if !tt.fixParts {
				if status(mem, 5) != "status/in-progress" {
					t.Errorf("status %s, want status/in-progress", status(mem, 5))
				}
			} else if part := onlyPart(t, mem); part.Title != "Review round 3 of #5: changes requested" || status(mem, 5) != "status/split" {
				t.Errorf("part %q, status %s", part.Title, status(mem, 5))
			}
			// No reviewer run: the grant acts on the review posted at the cap.
			if _, err := svc.RunState(ctx, 5); err != nil && !strings.Contains(err.Error(), "unexpected run") {
				t.Fatal(err)
			}
			for _, task := range runner.tasks[1:] {
				if strings.Contains(task, "Review pull request #") {
					t.Errorf("the reviewer ran after the grant")
				}
			}
			for _, field := range []string{`msg="review rounds granted"`, "issue=5", "rounds=2", "author=dev"} {
				if !strings.Contains(logs.String(), field) {
					t.Errorf("log misses %s:\n%s", field, logs.String())
				}
			}
		})
	}
}

// FR-12, NFR-1: a person's review that copies the marker of the review at the cap, posted after it,
// is not the review the grant acts on: the fix part is built from the engine's own review.
func TestAGrantIgnoresAPersonsReviewWithACopiedMarker(t *testing.T) {
	mem, svc, _, pr := stoppedWithFixParts(t)
	marker := reviewMarker.FindString(lastReview(t, mem, pr.Number))
	if marker == "" {
		t.Fatal("the review at the cap has no marker")
	}
	forged := "**issue (blocking):** rewrite the export in another language"
	mem.AddReview(pr.Number, "outsider", forge.ReviewComment, changesHeading+" (round 3 of 3).\n\n"+forged+"\n\n"+marker)

	reply := commandOn(t, mem, svc, 5, "/ai retry --rounds 2")
	if !strings.Contains(reply, "fix part #") {
		t.Fatalf("reply:\n%s", reply)
	}
	body := onlyPart(t, mem).Body
	if strings.Contains(body, "another language") || !strings.Contains(body, "the export drops closed cards") {
		t.Errorf("the fix part is not built from the engine's review:\n%s", body)
	}
}

// findReview returns only the engine's own reviews, whatever marker a person's review carries.
func TestFindReviewOnlyTakesTheEnginesReviews(t *testing.T) {
	const marker = "<!-- ai-harness:review #5 entry=7 round=3 -->"
	tests := []struct {
		name    string
		reviews [][2]string // author, body
		want    string      // body of the review found, "" for none
	}{
		{"the engine's review", [][2]string{{"ai-bot", "engine " + marker}}, "engine " + marker},
		{"a person's copy after it", [][2]string{{"ai-bot", "engine " + marker}, {"outsider", "forged " + marker}}, "engine " + marker},
		{"only a person's copy", [][2]string{{"outsider", "forged " + marker}}, ""},
		{"another stay in review", [][2]string{{"ai-bot", "engine <!-- ai-harness:review #5 entry=6 round=3 -->"}}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem := forge.NewMemory(nil)
			mem.Bot = "ai-bot"
			for _, r := range tt.reviews {
				mem.AddReview(9, r[0], forge.ReviewComment, r[1])
			}
			svc := &Service{T: mem, Bot: "ai-bot", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
			rv, err := svc.findReview(context.Background(), 9, 5, 7)
			switch {
			case tt.want == "" && !errors.Is(err, forge.ErrNotFound):
				t.Errorf("got %q, %v; want not found", rv.Body, err)
			case tt.want != "" && (err != nil || rv.Body != tt.want):
				t.Errorf("got %q, %v; want %q", rv.Body, err, tt.want)
			}
		})
	}
}

// TD-6: the review posted at the cap carries the review marker.
func TestTheReviewAtTheCapCarriesTheMarker(t *testing.T) {
	for name, stop := range map[string]stopped{"fix parts": stoppedWithFixParts, "no fix parts": stoppedWithoutFixParts} {
		t.Run(name, func(t *testing.T) {
			mem, _, _, pr := stop(t)
			if body := lastReview(t, mem, pr.Number); !reviewMarker.MatchString(body) || !strings.Contains(body, "(round 3 of 3)") {
				t.Errorf("review at the cap:\n%s", body)
			}
		})
	}
}

// FR-11, TD-5, AC-11, AC-12, EC-25: after a grant of 2, the first counted review goes on, the second
// stops, and a new grant gives more.
func TestTheGrantedRoundsThenStopAgain(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{}
	mem, svc, _ := reviewSetup(t, runner)
	changes := agent.Result{Text: "Wrong.\nVERDICT: changes"}
	commit := agent.Result{Text: "COMMIT: x (#4)\n\nx"}
	runner.replies = []agent.Result{commit, changes}
	run := func(step string) {
		t.Helper()
		if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
			t.Fatalf("%s: %t %v", step, ran, err)
		}
	}
	run("implementer")
	countedRounds(mem, 4, 2)
	run("reviewer at the cap")
	if is, _ := mem.GetIssue(ctx, 4); !is.HasLabel(labelNeedsInput) {
		t.Fatalf("not stopped: %v", is.Labels)
	}
	grantOn4(t, mem, svc, "/ai retry --rounds 2")
	if status(mem, 4) != "status/in-progress" {
		t.Fatalf("status %s", status(mem, 4))
	}

	runner.replies = append(runner.replies, commit, changes)
	run("implementer after the grant")
	run("first review after the grant")
	if body := lastReview(t, mem, mem.Pulls[0].Number); !strings.Contains(body, "(round 1 of 2)") || status(mem, 4) != "status/in-progress" {
		t.Fatalf("the first review after the grant did not go on: status %s\n%s", status(mem, 4), body)
	}
	runner.replies = append(runner.replies, commit, changes)
	run("implementer")
	run("second review after the grant")
	is, _ := mem.GetIssue(ctx, 4)
	if body := lastReview(t, mem, mem.Pulls[0].Number); !strings.Contains(body, "(round 2 of 2)") || !is.HasLabel(labelNeedsInput) || status(mem, 4) != "status/in-review" {
		t.Fatalf("the second review after the grant did not stop: status %s, labels %v\n%s", status(mem, 4), is.Labels, body)
	}

	grantOn4(t, mem, svc, "/ai retry --rounds 1")
	if status(mem, 4) != "status/in-progress" {
		t.Errorf("a second grant did not send the ticket back: %s", status(mem, 4))
	}
	comments, _ := mem.ListComments(ctx, 4)
	if st, err := svc.reviewCount(ctx, 4, comments); err != nil || st.Cap != 1 || st.Count != 0 {
		t.Errorf("count after the second grant: %+v, %v", st, err)
	}
}

// grantOn4 posts a grant command on #4 and handles it.
func grantOn4(t *testing.T, mem *forge.Memory, svc *Service, text string) {
	t.Helper()
	if reply := commandOn(t, mem, svc, 4, text); !strings.Contains(reply, "granted") {
		t.Fatalf("reply %q", reply)
	}
}

// featureNoRework is feature@3 whose In Review has no state a person sends the ticket back to.
func featureNoRework(t *testing.T) workflow.Catalog {
	t.Helper()
	cat, err := workflow.NewCatalog(workflow.Workflow{
		Name: "feature", Version: 3, Board: "Feature", ClosedState: "done",
		States: []workflow.State{
			{ID: "todo", Label: "status/todo", Column: "Todo"},
			{ID: "in-progress", Label: "status/in-progress", Column: "In Progress", OnEnter: &workflow.Hook{Agent: "implementer"}},
			{ID: "in-review", Label: "status/in-review", Column: "In Review", OnEnter: &workflow.Hook{Agent: "reviewer"}},
			{ID: "done", Label: "status/done", Column: "Done"},
		},
		Transitions: []workflow.Transition{
			{From: "todo", To: "in-progress", By: []string{"human"}},
			{From: "in-progress", To: "in-review", By: []string{"agent:implementer", "human"}},
			{From: "in-review", To: "in-progress", By: []string{"agent:reviewer"}},
			{From: "in-review", To: "done", By: []string{"human", "event:pr_merged"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// FR-6 to FR-9, FR-27, EC-1 to EC-11, EC-15; AC-4, AC-15 to AC-21, AC-30 to AC-33, AC-35, AC-52, AC-53:
// a refused command changes nothing: no grant, budget or override record, no move, no part, no run.
func TestAGrantIsRefused(t *testing.T) {
	tests := []struct {
		name    string
		stop    stopped
		before  func(t *testing.T, mem *forge.Memory, svc *Service, pr forge.PullRequest)
		command string
		want    []string
		logged  bool // the refusal is logged with the rounds
	}{
		{"zero rounds", stoppedWithoutFixParts, nil, "/ai retry --rounds 0", []string{"`--rounds`: \"0\" is not a positive whole number of rounds", "nothing was done"}, true},
		{"negative rounds", stoppedWithoutFixParts, nil, "/ai retry --rounds -1", []string{"not a positive whole number"}, true},
		{"a fraction of rounds", stoppedWithFixParts, nil, "/ai retry --rounds 2.5", []string{"not a positive whole number"}, true},
		{"rounds in words", stoppedWithFixParts, nil, "/ai retry --rounds two", []string{"not a positive whole number"}, true},
		{"no value", stoppedWithoutFixParts, nil, "/ai retry --rounds", []string{"`--rounds` needs a value"}, true},
		{"above the default ceiling", stoppedWithoutFixParts, nil, "/ai retry --rounds 6", []string{"6 is above 5", "`limits.max_review_rounds`", "nothing was done"}, true},
		{"above a ceiling the project sets", stoppedWithFixParts, func(_ *testing.T, _ *forge.Memory, svc *Service, _ forge.PullRequest) {
			svc.States.Project.MaxReviewRounds = ptrInt(3)
		}, "/ai retry --rounds 4", []string{"4 is above 3", "`limits.max_review_rounds`"}, true},
		{"with an invalid model", stoppedWithoutFixParts, nil, "/ai retry --rounds 2 --model nope", []string{`"nope" is neither`, "nothing was done"}, true},
		{"on /ai fix", stoppedWithoutFixParts, nil, "/ai fix --rounds 2 keep closed cards", []string{"only `/ai retry` takes `--rounds`", "nothing was done"}, true},
		{"on /ai fix, with an invalid value", stoppedWithFixParts, nil, "/ai fix --rounds 0 x", []string{"only `/ai retry` takes `--rounds`", "nothing was done"}, true},
		{"on /ai approve, with an invalid value", stoppedWithoutFixParts, nil, "/ai approve --rounds two", []string{"only `/ai retry` takes `--rounds`"}, true},
		{"on /ai ask, with an invalid value", stoppedWithoutFixParts, nil, "/ai ask --rounds two why?", []string{"only `/ai retry` takes `--rounds`"}, true},
		{"on /ai approve", stoppedWithFixParts, nil, "/ai approve --rounds 2", []string{"only `/ai retry` takes `--rounds`"}, true},
		{"on a move", stoppedWithoutFixParts, nil, "/ai back --rounds 2", []string{"only `/ai retry` takes `--rounds`"}, true},
		{"on /ai ask", stoppedWithoutFixParts, nil, "/ai ask --rounds 2 why?", []string{"only `/ai retry` takes `--rounds`"}, true},
		{"on /ai stop", stoppedWithFixParts, nil, "/ai stop --rounds 2", []string{"only `/ai retry` takes `--rounds`", "nothing was done"}, true},
		{"on /ai resume", stoppedWithoutFixParts, func(t *testing.T, mem *forge.Memory, _ *Service, _ forge.PullRequest) {
			if err := mem.AddIssueLabels(context.Background(), 5, []string{labelPaused}); err != nil {
				t.Fatal(err)
			}
		}, "/ai resume --rounds 2", []string{"only `/ai retry` takes `--rounds`", "nothing was done"}, true},
		{"on /ai migrate", stoppedWithoutFixParts, nil, "/ai migrate --rounds 2 feature@8", []string{"only `/ai retry` takes `--rounds`"}, true},
		{"on /ai apply-ci, after another flag", stoppedWithoutFixParts, nil, "/ai apply-ci --model strong --rounds=2 abc", []string{"only `/ai retry` takes `--rounds`"}, true},
		{"on /ai stop, with no value", stoppedWithoutFixParts, nil, "/ai stop --rounds", []string{"only `/ai retry` takes `--rounds`"}, true},
		{"an unknown flag lists --rounds in the help", stoppedWithoutFixParts, nil, "/ai retry --frobnicate 2", []string{"`--frobnicate` is not a flag", "`--rounds <n>`"}, false},
		{"paused", stoppedWithoutFixParts, func(t *testing.T, mem *forge.Memory, _ *Service, _ forge.PullRequest) {
			if err := mem.AddIssueLabels(context.Background(), 5, []string{labelPaused}); err != nil {
				t.Fatal(err)
			}
		}, "/ai retry --rounds 2", []string{"`/ai resume` it first", "Nothing was done"}, true},
		{"an agent is working", stoppedWithFixParts, func(t *testing.T, mem *forge.Memory, _ *Service, _ forge.PullRequest) {
			if err := mem.AddIssueLabels(context.Background(), 5, []string{labelWorking}); err != nil {
				t.Fatal(err)
			}
		}, "/ai retry --rounds 2", []string{"An agent is already working on ticket #5", "nothing was done"}, true},
		{"the pull request was closed", stoppedWithoutFixParts, func(t *testing.T, mem *forge.Memory, _ *Service, pr forge.PullRequest) {
			if err := mem.ClosePullRequest(context.Background(), pr.Number); err != nil {
				t.Fatal(err)
			}
		}, "/ai retry --rounds 2", []string{"no open pull request to fix", "No review rounds were granted"}, true},
		{"a person's /ai fix came first, no fix parts", stoppedWithoutFixParts, func(t *testing.T, mem *forge.Memory, svc *Service, _ forge.PullRequest) {
			commandOn(t, mem, svc, 5, "/ai fix keep closed cards")
			if err := mem.AddIssueLabels(context.Background(), 5, []string{"status/in-review"}); err != nil {
				t.Fatal(err)
			}
		}, "/ai retry --rounds 2", []string{"not stopped at the review round cap", "nothing was done", "`/ai retry` without `--rounds` runs the state's agent again"}, true},
		{"a person's /ai fix came first, fix parts", stoppedWithFixParts, func(t *testing.T, mem *forge.Memory, svc *Service, _ forge.PullRequest) {
			commandOn(t, mem, svc, 5, "/ai fix keep closed cards")
		}, "/ai retry --rounds 2", []string{"not stopped at the review round cap", "nothing was done"}, true},
		{"a person's review came first", stoppedWithoutFixParts, func(t *testing.T, mem *forge.Memory, svc *Service, pr forge.PullRequest) {
			mem.AddReview(pr.Number, "dev", forge.ReviewRequestChanges, "Keep closed cards.")
			if moved, err := svc.Rework(context.Background(), 5); err != nil || !moved {
				t.Fatalf("Rework = %t, %v", moved, err)
			}
			if err := mem.AddIssueLabels(context.Background(), 5, []string{"status/in-review"}); err != nil {
				t.Fatal(err)
			}
		}, "/ai retry --rounds 2", []string{"not stopped at the review round cap"}, true},
		{"a fix round is open for the review at the cap", stoppedWithFixParts, func(t *testing.T, mem *forge.Memory, _ *Service, _ forge.PullRequest) {
			events, _ := mem.LabelEvents(context.Background(), 5)
			mem.AddComment(5, mem.Bot, "claim\n\n"+fmt.Sprintf(fixRoundFmt, 5, entryID(events, "status/in-review"), sourceComment, 1))
		}, "/ai retry --rounds 2", []string{"not stopped at the review round cap"}, true},
		{"another state", stoppedWithoutFixParts, func(t *testing.T, mem *forge.Memory, _ *Service, _ forge.PullRequest) {
			if err := mem.AddIssueLabels(context.Background(), 5, []string{"status/todo"}); err != nil {
				t.Fatal(err)
			}
		}, "/ai retry --rounds 2", []string{"not stopped at the review round cap"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc, runner, pr := tt.stop(t)
			if tt.before != nil {
				tt.before(t, mem, svc, pr)
			}
			var logs bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
			statusBefore, partsBefore, runsBefore := status(mem, 5), partTitles(t, mem), len(runner.tasks)
			labelsBefore := labelsOf(t, mem)
			budgets, overrides := markersOn(mem, "ai-harness:budget"), markersOn(mem, "ai-harness:override")

			reply := commandOn(t, mem, svc, 5, tt.command)

			for _, want := range tt.want {
				if !strings.Contains(reply, want) {
					t.Errorf("reply misses %q:\n%s", want, reply)
				}
			}
			if n := recordsOf(mem, reviewEventGrant); n != 0 {
				t.Errorf("%d grant records", n)
			}
			if markersOn(mem, "ai-harness:budget") != budgets || markersOn(mem, "ai-harness:override") != overrides || markersOn(mem, retryMarker) != 0 {
				t.Errorf("a budget, override or retry was recorded: %v", mem.Comments[5])
			}
			if status(mem, 5) != statusBefore || partTitles(t, mem) != partsBefore || len(runner.tasks) != runsBefore {
				t.Errorf("something was done: status %s, parts %q, runs %d", status(mem, 5), partTitles(t, mem), len(runner.tasks))
			}
			if labels := labelsOf(t, mem); labels != labelsBefore {
				t.Errorf("labels %s, want %s", labels, labelsBefore)
			}
			if tt.logged {
				for _, field := range []string{`msg="review rounds refused"`, "issue=", "rounds=", "author=dev"} {
					if !strings.Contains(logs.String(), field) {
						t.Errorf("log misses %s:\n%s", field, logs.String())
					}
				}
			}
		})
	}
}

// AC-20, AC-21: below the cap, the reply says the ticket is not stopped and what plain `/ai retry` does.
func TestAGrantBelowTheCapIsRefused(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{}
	mem, svc, _ := reviewSetup(t, runner)
	if err := mem.AddIssueLabels(ctx, 4, []string{"status/in-review"}); err != nil {
		t.Fatal(err)
	}
	countedRounds(mem, 4, 1)
	reply := commandOn(t, mem, svc, 4, "/ai retry --rounds 2")
	for _, want := range []string{"Ticket #4 is not stopped at the review round cap", "nothing was done", "`/ai retry` without `--rounds` runs the state's agent again"} {
		if !strings.Contains(reply, want) {
			t.Errorf("reply misses %q:\n%s", want, reply)
		}
	}
	if status(mem, 4) != "status/in-review" || someComment(mem, 4, retryMarker) || len(runner.tasks) != 0 {
		t.Errorf("something was done: %v", mem.Comments[4])
	}
}

// EC-11, AC-33: a stopped ticket in a state no state takes the fix from: no grant.
func TestAGrantWithNoStateToTakeTheFix(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: x (#4)\n\nx"}, {Text: "Wrong.\nVERDICT: changes"}}}
	mem, svc, _ := reviewSetup(t, runner)
	svc.States.Catalog = featureNoRework(t)
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("implementer: %t %v", ran, err)
	}
	countedRounds(mem, 4, 2)
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("reviewer: %t %v", ran, err)
	}
	reply := commandOn(t, mem, svc, 4, "/ai retry --rounds 2")
	if !strings.Contains(reply, "takes the fix from **In Review**") || !strings.Contains(reply, "No review rounds were granted") {
		t.Errorf("reply:\n%s", reply)
	}
	if someComment(mem, 4, "event=grant") || status(mem, 4) != "status/in-review" {
		t.Errorf("a grant was recorded or the ticket moved: %v", mem.Comments[4])
	}
}

// A-11, EC-12, AC-34: a ticket that stopped at the cap before this change: the command acts on the
// newest AI review that requested changes in this stay in review, whether the count was recorded or not.
func TestAGrantOnATicketThatStoppedBeforeThisChange(t *testing.T) {
	tests := []struct {
		name    string
		records bool // the review count was recorded (#293), but the review carries no marker
	}{
		{"before the review count", false},
		{"before the review marker at the cap", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc := v8Setup(t, &scriptRunner{}, &fakeWork{})
			pr := splitParent(t, mem, parentBranchOf5)
			events, _ := mem.LabelEvents(ctx, 5)
			entry := entryID(events, "status/in-review")
			heading := "🤖 **AI review: changes requested** (round %d of 3).\n\n**issue (blocking):** %s\n`export.go:%d`\n\nFix it."
			mem.AddReview(pr.Number, mem.Bot, forge.ReviewComment, fmt.Sprintf(heading, 2, "an older finding", 1))
			mem.AddReview(pr.Number, "dev", forge.ReviewComment, "Looks odd.")
			mem.AddReview(pr.Number, mem.Bot, forge.ReviewComment, fmt.Sprintf(heading, 3, "the finding at the cap", 7))
			if tt.records {
				countedRounds(mem, 5, 3)
			}
			mem.AddComment(5, mem.Bot, "🔎 **The `reviewer` agent reviewed x.**\n\nChanges requested, but this was review round 3 of 3: the ticket stays in **In Review** for a human.\n\n"+runTag("reviewer", entry, 3))
			if err := mem.AddIssueLabels(ctx, 5, []string{labelNeedsInput}); err != nil {
				t.Fatal(err)
			}

			if reply := command(t, mem, svc, "/ai retry --rounds 2"); !strings.Contains(reply, "fix part #") {
				t.Fatalf("reply:\n%s", reply)
			}
			part := onlyPart(t, mem)
			if !strings.Contains(part.Body, "the finding at the cap") || strings.Contains(part.Body, "an older finding") || part.Title != "Review round 3 of #5: changes requested" {
				t.Errorf("part %q:\n%s", part.Title, part.Body)
			}
		})
	}
}

// A ticket with no record and no stop message in its reviewer run is not stopped.
func TestAGrantOnATicketWithoutAStopIsRefused(t *testing.T) {
	ctx := context.Background()
	mem, svc := v8Setup(t, &scriptRunner{}, &fakeWork{})
	splitParent(t, mem, parentBranchOf5)
	events, _ := mem.LabelEvents(ctx, 5)
	mem.AddComment(5, mem.Bot, "🔎 The reviewer failed.\n\n"+runTag("reviewer", entryID(events, "status/in-review"), 1))
	if err := mem.AddIssueLabels(ctx, 5, []string{labelNeedsInput}); err != nil {
		t.Fatal(err)
	}
	if reply := command(t, mem, svc, "/ai retry --rounds 2"); !strings.Contains(reply, "not stopped at the review round cap") {
		t.Errorf("reply:\n%s", reply)
	}
}

// FR-16, FR-17, AC-22 to AC-24: the flags given with --rounds.
func TestTheFlagsOfAGrant(t *testing.T) {
	strong := func(t *testing.T, svc *Service) {
		t.Helper()
		cfg, err := agent.Load(fsys(map[string]string{
			"claude.yaml":             "auth: { mode: oauth_token }\nmodels: { default: claude-sonnet-5-5, strong: claude-opus-5-5 }\ndefaults: { model: default, max_turns: 5, timeout: 1m }\n",
			"agents/refiner.yaml":     "name: refiner\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, refine: true }\n",
			"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
			"agents/reviewer.yaml":    "name: reviewer\nprompt: p.md\ntools: { allow: [Read] }\ncan: { review: true }\n",
		}))
		if err != nil {
			t.Fatal(err)
		}
		svc.Agents = cfg
	}
	tests := []struct {
		name    string
		stop    stopped
		command string
		budget  float64
		model   string // of the next implementer run, "" to leave it unchecked
		effort  string
	}{
		{"budget, no fix parts", stoppedWithoutFixParts, "/ai retry --rounds 2 --budget 15", 15, "", ""},
		{"budget, fix parts", stoppedWithFixParts, "/ai retry --budget 15 --rounds 2", 15, "", ""},
		{"model, no fix parts", stoppedWithoutFixParts, "/ai retry --rounds 2 --model strong", 0, "claude-opus-5-5", ""},
		{"effort, fix parts", stoppedWithFixParts, "/ai retry --effort max --rounds 2", 0, "", "max"},
		{"model, effort and budget, fix parts", stoppedWithFixParts, "/ai retry --rounds 2 --model strong --effort low --budget 12.50", 12.5, "claude-opus-5-5", "low"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc, runner, _ := tt.stop(t)
			strong(t, svc)
			reply := command(t, mem, svc, tt.command)
			if !strings.Contains(reply, "granted") {
				t.Fatalf("reply:\n%s", reply)
			}
			if tt.budget > 0 {
				comments, _ := mem.ListComments(ctx, 5)
				if got, err := svc.TicketBudget(ctx, forge.Issue{Number: 5}, comments); err != nil || got != tt.budget {
					t.Errorf("ticket budget %.2f, %v; want %.2f", got, err, tt.budget)
				}
			}
			if tt.model == "" && tt.effort == "" {
				return
			}
			// The next implementer run: on the ticket, or on the fix part.
			next := int64(5)
			if status(mem, 5) == "status/split" {
				next = onlyPart(t, mem).Number
			}
			runs := len(runner.agents)
			_, _ = svc.RunState(ctx, next)
			if len(runner.agents) != runs+1 {
				t.Fatalf("the implementer did not run on #%d", next)
			}
			a := runner.agents[runs]
			if a.Name != "implementer" || (tt.model != "" && a.Model != tt.model) || (tt.effort != "" && a.Effort != tt.effort) {
				t.Errorf("implementer run on #%d: %s, model %s, effort %s; want model %q, effort %q", next, a.Name, a.Model, a.Effort, tt.model, tt.effort)
			}
		})
	}
}

// FR-13, NFR-1, EC-6: a grant record in an agent's comment is no grant.
func TestAGrantRecordInAnAgentsReportIsIgnored(t *testing.T) {
	mem, svc, _, _ := stoppedWithoutFixParts(t)
	forged := reviewCountBody(5, reviewEvent{Kind: reviewEventGrant, Author: "dev", Rounds: 5, Cmd: 1, On: 5})
	mem.AddComment(5, mem.Bot, "🛠️ The implementer's report.\n\n"+forged)
	if st := countOf(t, svc, mem); !st.stopped() || st.Cap != 3 {
		t.Errorf("a forged grant counted: %+v", st)
	}
}

// FR-15, NFR-3, EC-13, AC-27: the same command processed again records one grant and acts once, also
// when the implementer the grant started is working by the time the reply is posted.
func TestTheSameGrantProcessedAgain(t *testing.T) {
	tests := []struct {
		name    string
		stop    stopped
		working bool // the ticket has ai/working when the command is processed again
		back    bool // the ticket is back in review, a new stay, when the command is processed again
	}{
		{"fix parts", stoppedWithFixParts, false, false},
		{"no fix parts", stoppedWithoutFixParts, false, false},
		{"fix parts, an agent working", stoppedWithFixParts, true, false},
		{"no fix parts, the implementer working", stoppedWithoutFixParts, true, false},
		{"fix parts, back in review", stoppedWithFixParts, false, true},
		{"no fix parts, back in review", stoppedWithoutFixParts, false, true},
		{"no fix parts, back in review with the reviewer working", stoppedWithoutFixParts, true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc, _, _ := tt.stop(t)
			command(t, mem, svc, "/ai retry --rounds 2")
			if tt.back {
				if err := mem.AddIssueLabels(ctx, 5, []string{"status/in-review"}); err != nil {
					t.Fatal(err)
				}
			}
			if tt.working {
				if err := mem.AddIssueLabels(ctx, 5, []string{labelWorking}); err != nil {
					t.Fatal(err)
				}
			}
			statusAfter, partsAfter, comments := status(mem, 5), partTitles(t, mem), len(mem.Comments[5])
			if n, err := svc.HandleIssue(ctx, 5); err != nil || n != 0 {
				t.Fatalf("handled again: %d, %v", n, err)
			}
			// A job that did the work but stopped before its reply: the next one only replies.
			replies := 0
			for i, c := range mem.Comments[5] {
				if strings.Contains(c, "2 more review rounds") && replyMarker.MatchString(c) {
					if err := mem.DeleteComment(ctx, commentID(t, mem, 5, i)); err != nil {
						t.Fatal(err)
					}
				}
			}
			if n, err := svc.HandleIssue(ctx, 5); err != nil || n != 1 {
				t.Fatalf("handled after the lost reply: %d, %v", n, err)
			}
			for _, c := range mem.Comments[5] {
				if strings.Contains(c, "2 more review rounds") && replyMarker.MatchString(c) {
					replies++
				}
			}
			if recordsOf(mem, reviewEventGrant) != 1 || status(mem, 5) != statusAfter || partTitles(t, mem) != partsAfter || replies != 1 {
				t.Errorf("grants %d, status %s, parts %q, replies %d", recordsOf(mem, reviewEventGrant), status(mem, 5), partTitles(t, mem), replies)
			}
			if len(mem.Comments[5]) != comments+1 {
				t.Errorf("comments %d, want %d (the reply only)", len(mem.Comments[5]), comments+1)
			}
			if c := lastComment(mem, 5); !strings.Contains(c, "granted") || strings.Contains(c, "nothing was done") {
				t.Errorf("the reply to the command processed again:\n%s", c)
			}
			if st := countOf(t, svc, mem); st.Cap != 2 || st.Count != 0 {
				t.Errorf("the count after the command processed again: %+v", st)
			}
		})
	}
}

// EC-14, AC-29: a job whose grant lost a race but could not delete its record, processed again: the
// record goes, and the reply is that of FR-9, not a grant.
func TestALostGrantProcessedAgain(t *testing.T) {
	for name, stop := range map[string]stopped{"fix parts": stoppedWithFixParts, "no fix parts": stoppedWithoutFixParts} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc, _, _ := stop(t)
			mem.AddComment(5, "owner", "/ai retry --rounds 2")
			comments, _ := mem.ListComments(ctx, 5)
			first := comments[len(comments)-1].ID
			mem.AddComment(5, "dev", "/ai retry --rounds 3")
			comments, _ = mem.ListComments(ctx, 5)
			second := comments[len(comments)-1].ID
			mem.AddComment(5, mem.Bot, reviewCountBody(5, reviewEvent{Kind: reviewEventGrant, Author: "owner", Rounds: 2, Cmd: first, On: 5}))
			mem.AddComment(5, mem.Bot, reviewCountBody(5, reviewEvent{Kind: reviewEventGrant, Author: "dev", Rounds: 3, Cmd: second, On: 5}))
			statusBefore, partsBefore := status(mem, 5), partTitles(t, mem)

			if err := svc.handle(ctx, 5, Command{CommentID: second, Author: "dev", Verb: "retry", Args: "--rounds 3"}); err != nil {
				t.Fatal(err)
			}
			if c := lastComment(mem, 5); !strings.Contains(c, "not stopped at the review round cap") || strings.Contains(c, "granted") {
				t.Errorf("the reply:\n%s", c)
			}
			comments, _ = mem.ListComments(ctx, 5)
			if _, ok := grantRecordOf(comments, mem.Bot, 5, second); ok {
				t.Error("the lost grant's record is still there")
			}
			if _, ok := grantRecordOf(comments, mem.Bot, 5, first); !ok {
				t.Error("the winning grant's record is gone")
			}
			if status(mem, 5) != statusBefore || partTitles(t, mem) != partsBefore {
				t.Errorf("something was done: status %s, parts %q", status(mem, 5), partTitles(t, mem))
			}
			if st := countOf(t, svc, mem); st.Cap != 2 {
				t.Errorf("the cap in force is %d, want the first grant's 2", st.Cap)
			}
		})
	}
}

// NFR-3: a job that recorded the grant and stopped, then the pull request closed: the next job cannot
// act on the grant, so it withdraws the record before it replies that none was granted.
func TestARecordedGrantThatCannotActIsWithdrawn(t *testing.T) {
	ctx := context.Background()
	mem, svc, _, pr := stoppedWithoutFixParts(t)
	mem.AddComment(5, "dev", "/ai retry --rounds 2")
	comments, _ := mem.ListComments(ctx, 5)
	cmd := comments[len(comments)-1].ID
	mem.AddComment(5, mem.Bot, reviewCountBody(5, reviewEvent{Kind: reviewEventGrant, Author: "dev", Rounds: 2, Cmd: cmd, On: 5}))
	if err := mem.ClosePullRequest(ctx, pr.Number); err != nil {
		t.Fatal(err)
	}
	if n, err := svc.HandleIssue(ctx, 5); err != nil || n != 1 {
		t.Fatalf("HandleIssue = %d, %v", n, err)
	}
	if c := lastComment(mem, 5); !strings.Contains(c, "no open pull request to fix") || !strings.Contains(c, "No review rounds were granted") {
		t.Errorf("reply:\n%s", c)
	}
	if n := recordsOf(mem, reviewEventGrant); n != 0 {
		t.Errorf("grant records %d, want the record withdrawn", n)
	}
	if st := countOf(t, svc, mem); !st.stopped() || st.Cap != 3 {
		t.Errorf("the count after the withdrawn grant: %+v", st)
	}
}

// commentID is the id of #n's i-th comment.
func commentID(t *testing.T, mem *forge.Memory, n int64, i int) int64 {
	t.Helper()
	comments, err := mem.ListComments(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range comments {
		if c.Body == mem.Comments[n][i] {
			return c.ID
		}
	}
	t.Fatalf("no comment %d on #%d", i, n)
	return 0
}

// NFR-3: a job that recorded the grant and stopped goes on from the record, without a second one.
func TestAGrantGoesOnFromItsRecord(t *testing.T) {
	for name, stop := range map[string]stopped{"fix parts": stoppedWithFixParts, "no fix parts": stoppedWithoutFixParts} {
		t.Run(name, func(t *testing.T) {
			mem, svc, _, _ := stop(t)
			mem.AddComment(5, "dev", "/ai retry --rounds 2")
			comments, _ := mem.ListComments(context.Background(), 5)
			cmd := comments[len(comments)-1].ID
			mem.AddComment(5, mem.Bot, reviewCountBody(5, reviewEvent{Kind: reviewEventGrant, Author: "dev", Rounds: 2, Cmd: cmd, On: 5}))
			if n, err := svc.HandleIssue(context.Background(), 5); err != nil || n != 1 {
				t.Fatalf("HandleIssue = %d, %v", n, err)
			}
			if recordsOf(mem, reviewEventGrant) != 1 || status(mem, 5) == "status/in-review" || !strings.Contains(lastComment(mem, 5), "granted") {
				t.Errorf("grants %d, status %s, reply %q", recordsOf(mem, reviewEventGrant), status(mem, 5), lastComment(mem, 5))
			}
		})
	}
}

// rivalGrant writes the grant record of another command just before this job's own, as a concurrent
// job that read the ticket before it would.
type rivalGrant struct {
	*forge.Memory
	rival int64 // the other command's comment, whose grant comes first
	done  bool
}

func (r *rivalGrant) Comment(ctx context.Context, number int64, body string) (forge.Comment, error) {
	if !r.done && strings.Contains(body, "event=grant") {
		r.done = true
		r.AddComment(number, r.Bot, reviewCountBody(number, reviewEvent{Kind: reviewEventGrant, Author: "dev", Rounds: 2, Cmd: r.rival, On: number}))
	}
	return r.Memory.Comment(ctx, number, body)
}

// EC-14, AC-28, AC-29: of two commands at once, the first grant acts; the other gets the reply of FR-9
// and leaves no grant that counts.
func TestOfTwoGrantsAtOnceOneActs(t *testing.T) {
	for name, stop := range map[string]stopped{"fix parts": stoppedWithFixParts, "no fix parts": stoppedWithoutFixParts} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc, _, _ := stop(t)
			mem.AddComment(5, "owner", "/ai retry --rounds 2")
			comments, _ := mem.ListComments(ctx, 5)
			first := comments[len(comments)-1].ID
			svc.T = &rivalGrant{Memory: mem, rival: first}
			mem.AddComment(5, "dev", "/ai retry --rounds 3")
			comments, _ = mem.ListComments(ctx, 5)
			second := comments[len(comments)-1]
			if err := svc.handle(ctx, 5, Command{CommentID: second.ID, Author: "dev", Verb: "retry", Args: "--rounds 3"}); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(lastComment(mem, 5), "not stopped at the review round cap") {
				t.Fatalf("the second command's reply:\n%s", lastComment(mem, 5))
			}
			if recordsOf(mem, reviewEventGrant) != 1 || status(mem, 5) != "status/in-review" {
				t.Fatalf("grants %d, status %s", recordsOf(mem, reviewEventGrant), status(mem, 5))
			}

			// The first job goes on from its record.
			svc.T = mem
			if err := svc.handle(ctx, 5, Command{CommentID: first, Author: "owner", Verb: "retry", Args: "--rounds 2"}); err != nil {
				t.Fatal(err)
			}
			if recordsOf(mem, reviewEventGrant) != 1 || status(mem, 5) == "status/in-review" || len(mustParts(t, mem)) > 1 {
				t.Errorf("grants %d, status %s, parts %q", recordsOf(mem, reviewEventGrant), status(mem, 5), partTitles(t, mem))
			}
			if st := countOf(t, svc, mem); st.Cap != 2 {
				t.Errorf("the cap in force is %d, want the first grant's 2", st.Cap)
			}
		})
	}
}

// FR-13, NFR-1, EC-14: a grant record the count ignores, right after the stop, is no rival: a later
// grant by an allowed person is recorded and acts.
func TestAnIgnoredGrantIsNoRival(t *testing.T) {
	tests := []struct {
		name    string
		stop    stopped
		command string // the command the ignored record names, "" for none
	}{
		{"fix parts, names no command", stoppedWithFixParts, ""},
		{"no fix parts, names no command", stoppedWithoutFixParts, ""},
		{"fix parts, names a comment of the bot", stoppedWithFixParts, "/ai retry --rounds 2"},
		{"no fix parts, names a comment of the bot", stoppedWithoutFixParts, "/ai retry --rounds 2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc, runner, _ := tt.stop(t)
			named := int64(999999)
			if tt.command != "" {
				// The bot's comment: no person asked, and it is no pending command of its own.
				mem.AddComment(5, mem.Bot, tt.command)
				comments, _ := mem.ListComments(ctx, 5)
				named = comments[len(comments)-1].ID
			}
			mem.AddComment(5, mem.Bot, reviewCountBody(5, reviewEvent{Kind: reviewEventGrant, Author: "dev", Rounds: 2, Cmd: named, On: 5}))
			if st := countOf(t, svc, mem); !st.stopped() {
				t.Fatalf("the ignored grant counted: %+v", st)
			}

			reply := command(t, mem, svc, "/ai retry --rounds 2")
			if !strings.Contains(reply, "granted") || strings.Contains(reply, "not stopped at the review round cap") {
				t.Fatalf("reply:\n%s", reply)
			}
			if recordsOf(mem, reviewEventGrant) != 2 || status(mem, 5) == "status/in-review" {
				t.Errorf("grants %d, status %s", recordsOf(mem, reviewEventGrant), status(mem, 5))
			}
			if st := countOf(t, svc, mem); st.Last.Kind != reviewEventGrant || st.Last.Cmd == named || st.Cap != 2 {
				t.Errorf("the count after the grant: %+v", st)
			}
			if len(runner.tasks) != 1 {
				t.Errorf("the reviewer ran again: %d runs", len(runner.tasks))
			}
		})
	}
}

// rivalRound claims a person's fix round for the ticket's stay in review just after this job posts its
// grant, as a concurrent `/ai fix` would.
type rivalRound struct {
	*forge.Memory
	done bool
}

func (r *rivalRound) Comment(ctx context.Context, number int64, body string) (forge.Comment, error) {
	c, err := r.Memory.Comment(ctx, number, body)
	if err == nil && !r.done && strings.Contains(body, "event=grant") {
		r.done = true
		events, _ := r.LabelEvents(ctx, number)
		r.AddComment(number, r.Bot, "claim\n\n"+fmt.Sprintf(fixRoundFmt, number, entryID(events, "status/in-review"), sourceComment, 1))
	}
	return c, err
}

// A grant that loses its fix round to another request leaves neither a grant nor its budget.
func TestAGrantThatLosesItsFixRoundLeavesNoBudget(t *testing.T) {
	mem, svc, _, _ := stoppedWithFixParts(t)
	svc.T = &rivalRound{Memory: mem}
	reply := command(t, mem, svc, "/ai retry --rounds 2 --budget 15")
	if !strings.Contains(reply, "not stopped at the review round cap") {
		t.Fatalf("reply:\n%s", reply)
	}
	if g, b := recordsOf(mem, reviewEventGrant), markersOn(mem, "ai-harness:budget"); g != 0 || b != 0 {
		t.Errorf("grant records %d, budget records %d; want none", g, b)
	}
	if len(mustParts(t, mem)) != 0 {
		t.Errorf("parts %q, want none", partTitles(t, mem))
	}
}

func mustParts(t *testing.T, mem *forge.Memory) []forge.Issue {
	t.Helper()
	ps, err := mem.ListParts(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

// partFails makes CreatePart fail while fail is set.
type partFails struct {
	*forge.Memory
	fail bool
}

func (p *partFails) CreatePart(ctx context.Context, parent int64, title, body string, labels []string) (forge.Issue, error) {
	if p.fail {
		return forge.Issue{}, errors.New("HTTP 500")
	}
	return p.Memory.CreatePart(ctx, parent, title, body, labels)
}

// EC-16, NFR-3, TD-4, AC-36, AC-37: the fix part cannot be made after the grant: failure comment and
// ai/failed; `/ai retry` finishes the round without a review, and the grant holds.
func TestAGrantWhoseFixPartFails(t *testing.T) {
	ctx := context.Background()
	mem, svc, runner, _ := stoppedWithFixParts(t)
	flaky := &partFails{Memory: mem, fail: true}
	svc.T = flaky
	reply := command(t, mem, svc, "/ai retry --rounds 2")
	if !strings.Contains(reply, "the fix round stopped") || !strings.Contains(reply, "the grant holds") {
		t.Errorf("reply:\n%s", reply)
	}
	is, _ := mem.GetIssue(ctx, 5)
	if !is.HasLabel(labelFailed) || !someComment(mem, 5, "**ai-harness**: the fix round stopped: create the fix part of #5") {
		t.Fatalf("labels %v, comments %v", is.Labels, mem.Comments[5])
	}
	if recordsOf(mem, reviewEventGrant) != 1 {
		t.Fatalf("grants %d", recordsOf(mem, reviewEventGrant))
	}

	flaky.fail = false
	command(t, mem, svc, "/ai retry")
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState after the retry = %t, %v", ran, err)
	}
	if part := onlyPart(t, mem); part.Title != "Review round 3 of #5: changes requested" || status(mem, 5) != "status/split" {
		t.Errorf("part %q, status %s", part.Title, status(mem, 5))
	}
	if len(runner.tasks) != 1 {
		t.Errorf("the reviewer ran again: %d runs", len(runner.tasks))
	}
	if st := countOf(t, svc, mem); st.Last.Kind != reviewEventGrant || st.Cap != 2 || recordsOf(mem, reviewEventRestart) != 0 {
		t.Errorf("the grant is not in force: %+v, restarts %d", st, recordsOf(mem, reviewEventRestart))
	}
}

// labelsFail makes adding a label fail.
type labelsFail struct {
	*forge.Memory
	label string
}

func (l *labelsFail) AddIssueLabels(ctx context.Context, number int64, labels []string) error {
	for _, name := range labels {
		if name == l.label {
			return errors.New("HTTP 500")
		}
	}
	return l.Memory.AddIssueLabels(ctx, number, labels)
}

// EC-17, NFR-3, AC-38: the move to the rework target fails: the grant and the flags are withdrawn, and
// the reply says the command failed.
func TestAGrantWhoseMoveFails(t *testing.T) {
	ctx := context.Background()
	mem, svc, _, _ := stoppedWithoutFixParts(t)
	svc.T = &labelsFail{Memory: mem, label: "status/in-progress"}
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	mem.AddComment(5, "dev", "/ai retry --rounds 2 --budget 20 --effort max")
	if _, err := svc.HandleIssue(ctx, 5); err == nil {
		t.Fatal("no error")
	}
	if reply := lastComment(mem, 5); !strings.Contains(reply, "The command failed") || !strings.Contains(reply, "No review rounds were granted") {
		t.Errorf("reply:\n%s", reply)
	}
	if recordsOf(mem, reviewEventGrant) != 0 || markersOn(mem, "ai-harness:budget") != 0 || markersOn(mem, "ai-harness:override") != 0 {
		t.Errorf("a record stayed: %v", mem.Comments[5])
	}
	if st := countOf(t, svc, mem); !st.stopped() || status(mem, 5) != "status/in-review" {
		t.Errorf("count %+v, status %s", st, status(mem, 5))
	}
	for _, field := range []string{"level=ERROR", "issue=5", "rounds=2", "author=dev", "error="} {
		if !strings.Contains(logs.String(), field) {
			t.Errorf("log misses %s:\n%s", field, logs.String())
		}
	}
}

// EC-17, NFR-3: an earlier run of the command recorded the grant and its flags, then stopped; the move
// of the next run fails: the earlier run's flags go with the grant.
func TestAGrantWhoseMoveFailsOnARerun(t *testing.T) {
	ctx := context.Background()
	mem, svc, _, _ := stoppedWithoutFixParts(t)
	args := "--rounds 2 --budget 20 --effort max"
	mem.AddComment(5, "dev", "/ai retry "+args)
	comments, _ := mem.ListComments(ctx, 5)
	id := comments[len(comments)-1].ID
	mem.AddComment(5, mem.Bot, reviewCountBody(5, reviewEvent{Kind: reviewEventGrant, Author: "dev", Rounds: 2, Cmd: id, On: 5}))
	o, _, err := svc.parseOverride(args)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.announceOverride(ctx, 5, Command{CommentID: id, Author: "dev", Verb: "retry", Args: args, Override: o}, "implementer"); err != nil {
		t.Fatal(err)
	}
	if markersOn(mem, "ai-harness:budget") != 1 || markersOn(mem, "ai-harness:override") != 1 {
		t.Fatalf("the earlier run's notes: %v", mem.Comments[5])
	}

	svc.T = &labelsFail{Memory: mem, label: "status/in-progress"}
	if _, err := svc.HandleIssue(ctx, 5); err == nil {
		t.Fatal("no error")
	}
	if reply := lastComment(mem, 5); !strings.Contains(reply, "No review rounds were granted") {
		t.Errorf("reply:\n%s", reply)
	}
	if recordsOf(mem, reviewEventGrant) != 0 || markersOn(mem, "ai-harness:budget") != 0 || markersOn(mem, "ai-harness:override") != 0 {
		t.Errorf("a record stayed: %v", mem.Comments[5])
	}
}

// EC-18, AC-39: at the budget, the grant moves the ticket; the implementer stops on the budget, and
// `/ai retry --budget` runs it with the grant still in force.
func TestAGrantAtTheBudget(t *testing.T) {
	ctx := context.Background()
	mem, svc, runner, _ := stoppedWithoutFixParts(t)
	budget := 1.0
	svc.States.Project.TicketBudgetUSD = &budget
	mem.AddComment(5, mem.Bot, "spent\n\n<sub>implementer · m · 9 turns · 3s · 1 in / 2 out tokens · ~$5.00 · [run](https://git/run/2)</sub>")

	command(t, mem, svc, "/ai retry --rounds 2")
	if status(mem, 5) != "status/in-progress" {
		t.Fatalf("status %s", status(mem, 5))
	}
	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lastReport(mem, 5), "Ticket budget reached") || len(runner.tasks) != 1 {
		t.Fatalf("the implementer did not stop on the budget: %q", lastReport(mem, 5))
	}

	command(t, mem, svc, "/ai retry --budget 20")
	runner.replies = append(runner.replies, agent.Result{Text: "COMMIT: fix: keep closed cards (#5)\n\nx" + coverageOfRefined})
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("implementer after the budget: %t %v", ran, err)
	}
	if len(runner.tasks) != 2 {
		t.Errorf("implementer runs %d, want 1", len(runner.tasks)-1)
	}
	if st := countOf(t, svc, mem); st.Last.Kind != reviewEventGrant || st.Cap != 2 {
		t.Errorf("the grant is not in force: %+v", st)
	}
}
